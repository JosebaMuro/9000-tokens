package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Flujo de creación de avatares (1.16.0), el que Joseba usa con Claude:
//
//  1. Referencia y petición: una imagen, una descripción o las dos. La
//     petición se pasa tal cual, sin reescribirla.
//  2. Cuatro candidatas. Con petición, las dibuja la IA elegida (FreeLLMAPI o
//     la IA local); con solo una imagen y sin IA, salen cuatro encuadres
//     distintos hechos en el equipo.
//  3. Nada queda activo hasta que se elige una.
//  4. Al elegir, el avatar existe ya (con la imagen fija se puede usar desde
//     el primer momento) y el resto de piezas se generan en segundo plano,
//     cada una con su estado: pendiente, generando, lista, fallida u omitida.
//     Si una falla se reintenta sola y, si sigue fallando, se puede repetir a
//     mano solo esa pieza.
//  5. Al exportar se comprueba qué archivos existen de verdad; el ZIP lleva
//     manifest.json (completo o no, y qué falta), README.txt y SHA256SUMS, y
//     se verifica después de escribirlo.
//
// Las variantes alpha, darkmode, keyed y rgba se derivan en local, sin IA,
// a partir de la silueta del personaje (avatar_mask.go).

// Estados de una pieza.
const (
	pieceWaiting = "pendiente"
	pieceRunning = "generando"
	pieceReady   = "lista"
	pieceFailed  = "fallida"
	pieceSkipped = "omitida"
)

// onDemand: motivo de las piezas que solo sirven para editar vídeo fuera de
// Infinito (clips sobre verde croma y con transparencia). Pensando en el uso
// (Joseba): la app nunca las reproduce y en el móvil gastan batería, así que
// no se hacen solas; se hacen al pulsar «Completar para edición».
const onDemand = "bajo demanda: para editar vídeo"

// Cuántas veces se intenta una pieza sola antes de darla por fallida.
const pieceAutoTries = 3

type AvatarPiece struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Status string `json:"status"`
	File   string `json:"file,omitempty"`
	Error  string `json:"error,omitempty"`
	Tries  int    `json:"tries,omitempty"`
}

// Colores de fondo de las variantes.
var (
	darkBG  = color.RGBA{0x12, 0x13, 0x16, 255} // modo oscuro
	keyedBG = color.RGBA{0x00, 0xb1, 0x40, 255} // verde croma
)

var variantLabel = map[string]string{"alpha": "fondo transparente", "dark": "modo oscuro", "keyed": "fondo verde (croma)", "rgba": "con transparencia"}

// piecePlan: las piezas de un avatar, en el orden en que se generan. Primero
// lo rápido y lo que más se ve (variantes de la imagen y el clip de reposo),
// después las poses de IA si se pidieron, el resto de clips, sus variantes y
// el modelo 3D.
func piecePlan(ai bool) []AvatarPiece {
	var l []AvatarPiece
	add := func(id, label string) { l = append(l, AvatarPiece{ID: id, Label: label, Status: pieceWaiting}) }
	add("still", "Imagen principal")
	for _, v := range []string{"alpha", "dark", "keyed"} {
		add("image:"+v, "Imagen, "+variantLabel[v])
	}
	add("clip:idle", "Animación «"+avatarStateLabel["idle"]+"»")
	if ai {
		for _, st := range clipStates {
			if _, ok := aiPosePrompt[st]; ok {
				add("pose:"+st, "Pose con IA «"+avatarStateLabel[st]+"»")
			}
		}
	}
	for _, st := range clipStates {
		if st != "idle" {
			add("clip:"+st, "Animación «"+avatarStateLabel[st]+"»")
		}
	}
	// Las de modo oscuro se usan en la app; croma y rgba, solo para editar.
	for _, st := range clipStates {
		add("dark:"+st, "Animación «"+avatarStateLabel[st]+"», "+variantLabel["dark"])
	}
	add("model3d", "Modelo 3D (GLB)")
	for _, st := range clipStates {
		for _, v := range []string{"keyed", "rgba"} {
			add(v+":"+st, "Animación «"+avatarStateLabel[st]+"», "+variantLabel[v])
			l[len(l)-1].Status, l[len(l)-1].Error = pieceSkipped, onDemand
		}
	}
	return l
}

// CompleteForEditing pone en cola las piezas bajo demanda (croma y rgba) y
// las fallidas, para tener el paquete entero.
func (c *Core) CompleteForEditing(id string) error { return c.RetryPiece(id, "") }

func (a *Avatar) piece(id string) *AvatarPiece {
	for i := range a.Pieces {
		if a.Pieces[i].ID == id {
			return &a.Pieces[i]
		}
	}
	return nil
}

// PiecesDone dice cuántas piezas están listas (u omitidas) de cuántas.
func (a *Avatar) PiecesDone() (done, total int) {
	for _, p := range a.Pieces {
		if p.Status == pieceReady || p.Status == pieceSkipped {
			done++
		}
	}
	return done, len(a.Pieces)
}

func (a *Avatar) piecesPending() bool {
	for _, p := range a.Pieces {
		if p.Status == pieceWaiting || p.Status == pieceRunning || (p.Status == pieceFailed && p.Tries < pieceAutoTries) {
			return true
		}
	}
	return false
}

// ---------- Cerrojo por avatar ----------

var avatarLocks sync.Map // id → *sync.Mutex

func lockAvatar(id string) func() {
	m, _ := avatarLocks.LoadOrStore(id, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// updateAvatar vuelve a leer el avatar, aplica f y lo guarda (así no se
// pisan los cambios del editor mientras se generan piezas).
func updateAvatar(id string, f func(a *Avatar)) (*Avatar, error) {
	unlock := lockAvatar(id)
	defer unlock()
	a, err := LoadAvatar(id)
	if err != nil {
		return nil, err
	}
	f(a)
	return a, a.save()
}

// ---------- Candidatas ----------

type CandidateSet struct {
	ID      string    `json:"id"`
	Prompt  string    `json:"prompt,omitempty"`
	Files   []string  `json:"files"`
	Labels  []string  `json:"labels"`
	Via     string    `json:"via"`
	Notes   []string  `json:"notes,omitempty"`
	Created time.Time `json:"created"`
}

func candidatesDir() string { return filepath.Join(configDir(), "avatares-candidatas") }

const nCandidates = 4

// AvatarCandidates crea cuatro candidatas para un avatar a partir de una
// imagen de referencia (ref), una petición (prompt) o las dos. La petición se
// manda tal cual. Nada se activa: las candidatas esperan a que se elija una.
func (c *Core) AvatarCandidates(ctx context.Context, ref []byte, prompt string, say func(string)) (*CandidateSet, error) {
	prompt = strings.TrimSpace(prompt)
	if len(ref) == 0 && prompt == "" {
		return nil, errors.New("da una imagen de referencia, una descripción o las dos")
	}
	var src image.Image
	if len(ref) > 0 {
		var err error
		if src, err = decodeImage(ref); err != nil {
			return nil, err
		}
	}
	cleanCandidates(24 * time.Hour)
	set := &CandidateSet{ID: strconv.FormatInt(time.Now().UnixNano(), 36), Prompt: prompt, Created: time.Now()}
	dir := filepath.Join(candidatesDir(), set.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	var imgs []image.Image
	if prompt != "" {
		set.Via = "FreeLLMAPI"
		if c.iaMotor("imagen") == "local" {
			set.Via = "IA local"
		}
		for i := 0; i < nCandidates; i++ {
			if ctx.Err() != nil {
				_ = os.RemoveAll(dir)
				return nil, ctx.Err()
			}
			if say != nil {
				say(fmt.Sprintf("%s está dibujando la candidata %d de %d…", set.Via, i+1, nCandidates))
			}
			b, err := c.aiImage(ctx, ref, prompt, say)
			if err == nil {
				var im image.Image
				if im, err = decodeImage(b); err == nil {
					imgs = append(imgs, im)
					set.Labels = append(set.Labels, fmt.Sprintf("Opción %d", len(imgs)))
					continue
				}
			}
			set.Notes = append(set.Notes, fmt.Sprintf("Candidata %d: %v", i+1, err))
			if len(imgs) == 0 && i == 0 && src == nil {
				// Sin referencia y la primera ya falla: no tiene sentido seguir.
				_ = os.RemoveAll(dir)
				return nil, err
			}
			if len(imgs) == 0 && i == 0 {
				break // con referencia: hago las candidatas en local
			}
		}
	}
	if len(imgs) == 0 {
		if src == nil {
			_ = os.RemoveAll(dir)
			return nil, errors.New("no se pudo crear ninguna candidata")
		}
		if prompt != "" {
			set.Notes = append(set.Notes, "La IA no respondió: te propongo cuatro encuadres hechos en tu equipo")
		}
		set.Via = "en tu equipo (sin IA)"
		imgs, set.Labels = localCandidates(src)
	}
	for i, im := range imgs {
		name := fmt.Sprintf("%d.png", i+1)
		if err := writePNG(filepath.Join(dir, name), im); err != nil {
			_ = os.RemoveAll(dir)
			return nil, err
		}
		set.Files = append(set.Files, name)
	}
	// La referencia también se guarda: el avatar elegido conserva la imagen
	// entera para el modelo 3D cuando la candidata es un encuadre suyo.
	if len(ref) > 0 {
		_ = os.WriteFile(filepath.Join(dir, "referencia"), ref, 0o644)
	}
	b, _ := json.MarshalIndent(set, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "candidatas.json"), b, 0o644); err != nil {
		return nil, err
	}
	return set, nil
}

// localCandidates: cuatro encuadres sin IA de la misma imagen.
func localCandidates(src image.Image) ([]image.Image, []string) {
	const S = 720
	out := []image.Image{squareBase(src, S)}
	labels := []string{"Tal cual"}
	// La cara se busca en el cuadrado de squareBase (coordenadas de 0 a 1) y
	// se pasa a píxeles de la imagen entera para recortar desde el original.
	b := src.Bounds()
	f := detectFace(squareBase(src, S))
	if f.valid() {
		w, h := b.Dx(), b.Dy()
		side := float64(min(w, h))
		ox, oy := float64(b.Min.X+(w-min(w, h))/2), float64(b.Min.Y+(h-min(w, h))/5)
		if h <= w {
			oy = float64(b.Min.Y)
		}
		cx := ox + side*(f.LX+f.RX)/2
		cy := oy + side*(f.LY+f.RY+f.MY)/3
		d := side * f.iod()
		// Primer plano: la cara llena el cuadro.
		out = append(out, cropSquare(src, cx, cy, d*4.2, S))
		labels = append(labels, "Primer plano")
		// Busto: cabeza y hombros.
		out = append(out, cropSquare(src, cx, cy+d*1.6, d*7.5, S))
		labels = append(labels, "Busto")
	} else {
		w, h := float64(b.Dx()), float64(b.Dy())
		side := math.Min(w, h)
		out = append(out, cropSquare(src, float64(b.Min.X)+w/2, float64(b.Min.Y)+h*.4, side*.62, S))
		labels = append(labels, "Más cerca")
		out = append(out, cropSquare(src, float64(b.Min.X)+w/2, float64(b.Min.Y)+h*.5, side*.8, S))
		labels = append(labels, "Centrada")
	}
	// Recortada sobre blanco: solo el personaje (sin IA, avatar_mask.go).
	base := squareBase(src, S)
	out = append(out, composeOver(cutout(base, detectFace(base)), color.RGBA{255, 255, 255, 255}))
	labels = append(labels, "Recortada sobre blanco")
	return out, labels
}

// cropSquare recorta un cuadrado de lado side centrado (si cabe) en (cx, cy).
func cropSquare(src image.Image, cx, cy, side float64, size int) *image.RGBA {
	b := src.Bounds()
	// El cuadrado no se sale de la imagen (si no, los bordes se estiran).
	side = math.Max(8, math.Min(side, float64(min(b.Dx(), b.Dy()))))
	x0 := math.Max(float64(b.Min.X), math.Min(cx-side/2, float64(b.Max.X)-side))
	y0 := math.Max(float64(b.Min.Y), math.Min(cy-side/2, float64(b.Max.Y)-side))
	sc := side / float64(size)
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	w, h := b.Dx(), b.Dy()
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			fx := x0 + (float64(x)+.5)*sc - .5 - float64(b.Min.X)
			fy := y0 + (float64(y)+.5)*sc - .5 - float64(b.Min.Y)
			dst.SetRGBA(x, y, bilinear(src, b.Min.X, b.Min.Y, w, h, fx, fy))
		}
	}
	return dst
}

func cleanCandidates(age time.Duration) {
	ents, _ := os.ReadDir(candidatesDir())
	for _, e := range ents {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > age {
			_ = os.RemoveAll(filepath.Join(candidatesDir(), e.Name()))
		}
	}
}

func validSetID(id string) bool {
	if id == "" || len(id) > 20 {
		return false
	}
	for _, r := range id {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z') {
			return false
		}
	}
	return true
}

func loadCandidates(id string) (*CandidateSet, error) {
	if !validSetID(id) {
		return nil, errors.New("candidatas no válidas")
	}
	b, err := os.ReadFile(filepath.Join(candidatesDir(), id, "candidatas.json"))
	if err != nil {
		return nil, errors.New("esas candidatas ya no existen: vuelve a generarlas")
	}
	var s CandidateSet
	return &s, json.Unmarshal(b, &s)
}

// CandidateFile da la ruta de la imagen n (1..4) de unas candidatas.
func CandidateFile(id string, n int) (string, error) {
	s, err := loadCandidates(id)
	if err != nil {
		return "", err
	}
	if n < 1 || n > len(s.Files) {
		return "", errors.New("no hay esa opción")
	}
	return filepath.Join(candidatesDir(), id, s.Files[n-1]), nil
}

// ChooseCandidate activa la candidata n: crea el avatar con ella (se puede
// usar al momento) y deja el resto de piezas generándose en segundo plano.
func (c *Core) ChooseCandidate(setID string, n int, o AvatarCreateOpts) (*Avatar, error) {
	p, err := CandidateFile(setID, n)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	src, err := decodeImage(b)
	if err != nil {
		return nil, err
	}
	set, _ := loadCandidates(setID)
	if strings.TrimSpace(o.Name) == "" && set != nil && set.Prompt != "" {
		o.Name = short(set.Prompt, 40)
	}
	a, err := c.newAvatarBase(src, o)
	if err != nil {
		return nil, err
	}
	if set != nil && strings.HasPrefix(set.Via, "en tu equipo") {
		// Un encuadre de la referencia: el modelo 3D sale mejor de la imagen entera.
		if rb, err := os.ReadFile(filepath.Join(candidatesDir(), setID, "referencia")); err == nil {
			if im, err := decodeImage(rb); err == nil {
				saveOriginal(a, im)
				_ = a.save()
			}
		}
	}
	_ = os.RemoveAll(filepath.Join(candidatesDir(), setID))
	c.StartPieces(a.ID, o)
	return a, nil
}

// newAvatarBase crea el paquete con la imagen principal y la lista de piezas
// por hacer. Tarda menos de un segundo: el avatar se puede usar ya (sin clip,
// la interfaz enseña la imagen fija).
func (c *Core) newAvatarBase(src image.Image, o AvatarCreateOpts) (*Avatar, error) {
	name := strings.TrimSpace(o.Name)
	if name == "" {
		name = "Mi avatar"
	}
	if err := os.MkdirAll(avatarsDir(), 0o755); err != nil {
		return nil, err
	}
	a := &Avatar{Format: avatarFormat, Version: 1, ID: newAvatarID(name), Name: short(name, 60), States: map[string]string{}, Source: "creado en local (sin IA)", Created: time.Now()}
	if o.AI {
		a.Source = "creado con poses de IA"
	}
	dir := filepath.Join(avatarsDir(), a.ID)
	if err := os.MkdirAll(filepath.Join(dir, "animations"), 0o755); err != nil {
		return nil, err
	}
	if err := writePNG(filepath.Join(dir, "avatar.png"), squareBase(src, 720)); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	a.Still = "avatar.png"
	saveOriginal(a, src)
	ensureFace(a, src, false)
	a.Pieces = piecePlan(o.AI)
	a.piece("still").Status, a.piece("still").File = pieceReady, a.Still
	a.Format = avatarFormat
	if err := a.save(); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	return a, nil
}

// ---------- Generación en segundo plano ----------

var pieceRuns sync.Map // id del avatar → struct{} mientras se generan sus piezas

// piecesInBackground: las pruebas lo apagan y generan las piezas a mano.
var piecesInBackground = true

// StartPieces genera en segundo plano las piezas que falten de un avatar
// (si ya se están generando, no hace nada).
func (c *Core) StartPieces(id string, o AvatarCreateOpts) {
	if !piecesInBackground {
		return
	}
	if _, busy := pieceRuns.LoadOrStore(id, struct{}{}); busy {
		return
	}
	o.Progress = nil
	go func() {
		defer pieceRuns.Delete(id)
		_ = c.runPieces(context.Background(), id, o, nil)
	}()
}

// PiecesRunning dice si se están generando piezas de ese avatar.
func PiecesRunning(id string) bool {
	_, ok := pieceRuns.Load(id)
	return ok
}

// resumePieces retoma las piezas pendientes de todos los avatares (por
// ejemplo, si se cerró Infinito a medias).
func (c *Core) resumePieces() {
	for _, a := range ListAvatars() {
		if a.piecesPending() && !PiecesRunning(a.ID) {
			c.StartPieces(a.ID, AvatarCreateOpts{AI: a.piece("pose:working") != nil})
		}
	}
}

// RetryPiece vuelve a poner en cola una pieza ("" = todas las fallidas) y
// arranca la generación.
func (c *Core) RetryPiece(id, piece string) error {
	_, err := updateAvatar(id, func(a *Avatar) {
		if len(a.Pieces) == 0 {
			a.Pieces = planForExisting(a)
		}
		for i := range a.Pieces {
			p := &a.Pieces[i]
			if piece == "" && (p.Status == pieceFailed || p.Status == pieceSkipped) || p.ID == piece {
				p.Status, p.Error, p.Tries = pieceWaiting, "", 0
			}
		}
	})
	if err != nil {
		return err
	}
	if piece != "" {
		if a, _ := LoadAvatar(id); a != nil && a.piece(piece) == nil {
			return fmt.Errorf("ese avatar no tiene la pieza %q", piece)
		}
	}
	c.StartPieces(id, AvatarCreateOpts{AI: strings.HasPrefix(piece, "pose:")})
	return nil
}

// planForExisting: piezas de un avatar creado antes de la 1.16.0 o importado,
// marcando como listas las que ya tiene.
func planForExisting(a *Avatar) []AvatarPiece {
	l := piecePlan(false)
	for i := range l {
		p := &l[i]
		if f := pieceFile(a, p.ID); f != "" {
			if fp, err := AvatarFile(a.ID, f); err == nil && isFile(fp) {
				p.Status, p.File = pieceReady, f
			}
		}
	}
	return l
}

// pieceFile: el archivo que corresponde a una pieza en el manifiesto.
func pieceFile(a *Avatar, id string) string {
	kind, st, _ := strings.Cut(id, ":")
	switch kind {
	case "still":
		return a.Still
	case "model3d":
		return a.Model
	case "image":
		return a.Images[st]
	case "clip":
		return a.States[st]
	case "dark":
		return a.Dark[st]
	case "keyed":
		return a.Keyed[st]
	case "rgba":
		return a.RGBA[st]
	case "pose":
		return a.Poses[st]
	}
	return ""
}

// runPieces genera, una tras otra, las piezas pendientes. Cada pieza se
// guarda en cuanto está lista, así que la interfaz la ve aparecer.
func (c *Core) runPieces(ctx context.Context, id string, o AvatarCreateOpts, only func(string) bool) error {
	c.waitInstall(ctx, nil)
	for round := 0; ; round++ {
		a, err := LoadAvatar(id)
		if err != nil {
			return err // lo han borrado
		}
		var next *AvatarPiece
		for i := range a.Pieces {
			p := a.Pieces[i]
			if only != nil && !only(p.ID) {
				continue
			}
			if p.Status == pieceWaiting || p.Status == pieceRunning || p.Status == pieceFailed && p.Tries < pieceAutoTries {
				next = &p
				break
			}
		}
		if next == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		pid := next.ID
		tries := next.Tries + 1
		if next.Status == pieceFailed {
			// Reintento automático: una pausa corta (más larga si es de IA).
			wait := time.Duration(tries) * time.Second
			if strings.HasPrefix(pid, "pose:") {
				wait *= 10
			}
			time.Sleep(wait)
		}
		if _, err := updateAvatar(id, func(a *Avatar) {
			if p := a.piece(pid); p != nil {
				p.Status, p.Tries = pieceRunning, tries
			}
		}); err != nil {
			return err
		}
		o.say("Generando: " + next.Label + "…")
		file, skip, perr := c.makePiece(ctx, a, pid, o)
		if _, err := LoadAvatar(id); err != nil {
			// Lo borraron mientras se hacía la pieza: no dejar archivos sueltos.
			dir := filepath.Join(avatarsDir(), id)
			if !isFile(filepath.Join(dir, "avatar.json")) {
				_ = os.RemoveAll(dir)
			}
			return err
		}
		if _, err := updateAvatar(id, func(a *Avatar) {
			p := a.piece(pid)
			if p == nil {
				return
			}
			switch {
			case perr != nil:
				p.Status, p.Error = pieceFailed, perr.Error()
			case skip != "":
				p.Status, p.Error, p.File = pieceSkipped, skip, ""
			default:
				p.Status, p.Error, p.File = pieceReady, "", file
				setPieceFile(a, pid, file)
				if strings.HasPrefix(pid, "pose:") {
					// La pose cambia la animación de ese estado: se rehace.
					st := strings.TrimPrefix(pid, "pose:")
					for _, v := range []string{"clip", "dark", "keyed", "rgba"} {
						if q := a.piece(v + ":" + st); q != nil && q.Status == pieceReady {
							q.Status, q.Tries = pieceWaiting, 0
						}
					}
				}
			}
		}); err != nil {
			return err
		}
	}
}

func setPieceFile(a *Avatar, id, file string) {
	kind, st, _ := strings.Cut(id, ":")
	set := func(m *map[string]string) {
		if *m == nil {
			*m = map[string]string{}
		}
		(*m)[st] = file
	}
	switch kind {
	case "model3d":
		a.Model = file
	case "image":
		set(&a.Images)
	case "clip":
		set(&a.States)
	case "dark":
		set(&a.Dark)
	case "keyed":
		set(&a.Keyed)
	case "rgba":
		set(&a.RGBA)
	case "pose":
		set(&a.Poses)
	}
}

// pieceSource: la imagen de la que sale una pieza de un estado (la pose de
// IA si la hay, si no la imagen fija).
func pieceSource(a *Avatar, st string) (image.Image, *FaceMarks, error) {
	if rel := a.Poses[st]; rel != "" {
		if p, err := AvatarFile(a.ID, rel); err == nil {
			if b, err := os.ReadFile(p); err == nil {
				if im, err := decodeImage(b); err == nil {
					return im, detectFace(im), nil
				}
			}
		}
	}
	src, err := stillImage(a)
	if err != nil {
		return nil, nil, err
	}
	if a.Face == nil && !a.FaceChecked {
		ensureFace(a, src, false)
	}
	return src, a.Face, nil
}

// makePiece hace una pieza y devuelve su archivo (relativo al paquete), o un
// motivo para omitirla.
func (c *Core) makePiece(ctx context.Context, a *Avatar, id string, o AvatarCreateOpts) (file, skip string, err error) {
	kind, st, _ := strings.Cut(id, ":")
	dir := filepath.Join(avatarsDir(), a.ID)
	switch kind {
	case "still":
		if a.Still == "" {
			return "", "", errors.New("falta la imagen principal")
		}
		return a.Still, "", nil
	case "model3d":
		if err := makeAvatarModel(a, nil); err != nil {
			return "", "", err
		}
		return a.Model, "", nil
	case "image":
		src, face, err := pieceSource(a, "")
		if err != nil {
			return "", "", err
		}
		base := squareBase(src, 720)
		layer := cutout(base, face)
		rel := "variants/avatar-" + st + ".png"
		var out image.Image = layer
		switch st {
		case "dark":
			out = composeOver(layer, darkBG)
		case "keyed":
			out = composeOver(layer, keyedBG)
		}
		if err := os.MkdirAll(filepath.Join(dir, "variants"), 0o755); err != nil {
			return "", "", err
		}
		return rel, "", writePNG(filepath.Join(dir, filepath.FromSlash(rel)), out)
	case "pose":
		prompt, ok := aiPosePrompt[st]
		if !ok {
			return "", "estado sin pose", nil
		}
		src, err := stillImage(a)
		if err != nil {
			return "", "", err
		}
		ref, _ := pngBytes(squareBase(src, 768))
		b, err := c.aiImage(ctx, ref, prompt+noEffects, o.Progress)
		if err != nil {
			return "", "", err
		}
		im, err := decodeImage(b)
		if err != nil {
			return "", "", err
		}
		rel := "poses/" + strings.ReplaceAll(st, "_", "-") + ".png"
		if err := os.MkdirAll(filepath.Join(dir, "poses"), 0o755); err != nil {
			return "", "", err
		}
		return rel, "", writePNG(filepath.Join(dir, filepath.FromSlash(rel)), im)
	case "clip", "dark", "keyed", "rgba":
		if _, ok := motions[st]; !ok {
			return "", "estado sin animación", nil
		}
		format, ff, size, fps, err := clipSetup(o.Format)
		if err != nil {
			return "", "", err
		}
		src, face, err := pieceSource(a, st)
		if err != nil {
			return "", "", err
		}
		name := strings.ReplaceAll(st, "_", "-")
		if kind == "clip" {
			base := squareBase(src, size)
			featherEdges(base)
			bg := borderColor(squareBase(src, 128))
			frames := renderClip(base, st, size, fps, bg, color.RGBA{0x5b, 0x3f, 0xd6, 255}, face)
			rel := "animations/" + name + "." + format
			if old := a.States[st]; old != "" && old != rel {
				_ = removeIfUnused(a, old, st)
			}
			return rel, "", writeClipFile(dir, rel, format, ff, frames, fps)
		}
		layers := renderLayerClip(squareBase(src, size), st, size, fps, face)
		if kind == "rgba" {
			if ff == "" {
				return "", "hace falta ffmpeg para los clips con transparencia", nil
			}
			ext := "webm"
			if !ffmpegHasEncoder(ff, "libvpx-vp9") {
				ext = "apng"
			}
			rel := "animations/rgba/" + name + "." + ext
			return rel, "", writeAlphaClip(dir, rel, ff, layers, fps)
		}
		bg := darkBG
		if kind == "keyed" {
			bg = keyedBG
		}
		for i, l := range layers {
			layers[i] = composeOver(l, bg)
		}
		rel := "animations/" + kind + "/" + name + "." + format
		return rel, "", writeClipFile(dir, rel, format, ff, layers, fps)
	}
	return "", "", fmt.Errorf("pieza desconocida: %s", id)
}

// ---------- Variantes sin IA ----------

// cutout: el personaje con el fondo transparente (alfa premultiplicado).
func cutout(base *image.RGBA, face *FaceMarks) *image.RGBA {
	m := figureMask(base, face)
	n := base.Bounds().Dx()
	out := image.NewRGBA(base.Bounds())
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			k := float64(m[y*n+x])
			i := y*base.Stride + x*4
			for ch := 0; ch < 4; ch++ {
				out.Pix[i+ch] = uint8(float64(base.Pix[i+ch])*k + .5)
			}
		}
	}
	return out
}

// composeOver pone una capa (alfa premultiplicado) sobre un color liso.
func composeOver(layer *image.RGBA, bg color.RGBA) *image.RGBA {
	out := image.NewRGBA(layer.Bounds())
	p, q := layer.Pix, out.Pix
	for i := 0; i < len(p); i += 4 {
		k := 1 - float64(p[i+3])/255
		q[i] = uint8(math.Min(255, float64(p[i])+float64(bg.R)*k+.5))
		q[i+1] = uint8(math.Min(255, float64(p[i+1])+float64(bg.G)*k+.5))
		q[i+2] = uint8(math.Min(255, float64(p[i+2])+float64(bg.B)*k+.5))
		q[i+3] = 255
	}
	return out
}

// renderLayerClip: los mismos movimientos que renderClip (ojos, boca y
// cuerpo), pero solo el personaje, sin fondo, para las variantes.
func renderLayerClip(base *image.RGBA, state string, size, fps int, face *FaceMarks) []*image.RGBA {
	m := motions[state]
	nf := int(m.seconds * float64(fps))
	field := cachedBodyField(base, face)
	frames := make([]*image.RGBA, nf)
	var work *image.RGBA
	if face.valid() {
		work = image.NewRGBA(base.Bounds())
	}
	for i := range frames {
		t := float64(i) / float64(nf) * m.seconds
		src := base
		if work != nil {
			open, mouth := expressionAt(state, t, m.seconds)
			faceFrame(work, base, face, open, mouth)
			src = work
		}
		f := image.NewRGBA(base.Bounds())
		field.warpLayer(f, src, bodyAt(state, t, m.seconds))
		frames[i] = f
	}
	return frames
}

// warpLayer es como warp, pero deja solo el personaje movido (alfa
// premultiplicado) y transparente el fondo.
func (bf *bodyField) warpLayer(dst, src *image.RGBA, bp bodyPose) {
	n := bf.n
	m := bf.mask
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			k := float64(m[y*n+x])
			i := y*src.Stride + x*4
			for c := 0; c < 4; c++ {
				dst.Pix[i+c] = uint8(float64(src.Pix[i+c])*k + .5)
			}
		}
	}
	if bp == (bodyPose{}) {
		return
	}
	fn := float64(n)
	cosT, sinT := math.Cos(bp.tilt), math.Sin(bp.tilt)
	nod := bodyNod * bf.d * bp.nod
	for k, id := range bf.idx {
		x, y := int(id)%n, int(id)/n
		px, py, wh := float64(bf.px[k]), float64(bf.py[k]), float64(bf.head[k])
		dx := float64(bf.wide[k])*bp.breath + float64(bf.sway[k])*bp.sway + wh*(px*cosT-py*sinT-px)
		dy := -float64(bf.up[k])*bp.breath + wh*(px*sinT+py*cosT-py+nod)
		fx, fy := (float64(x)+.5-dx*fn)-.5, (float64(y)+.5-dy*fn)-.5
		x0, y0 := int(math.Floor(fx)), int(math.Floor(fy))
		ax, ay := fx-float64(x0), fy-float64(y0)
		var acc [4]float64
		for q := 0; q < 4; q++ {
			xx, yy := x0+q&1, y0+q>>1
			w := (1 - ax) * (1 - ay)
			switch q {
			case 1:
				w = ax * (1 - ay)
			case 2:
				w = (1 - ax) * ay
			case 3:
				w = ax * ay
			}
			xx, yy = min(n-1, max(0, xx)), min(n-1, max(0, yy))
			mv := float64(m[yy*n+xx])
			if mv <= 0 {
				continue
			}
			i := yy*src.Stride + xx*4
			for c := 0; c < 4; c++ {
				acc[c] += w * mv * float64(src.Pix[i+c])
			}
		}
		o := y*dst.Stride + x*4
		for c := 0; c < 4; c++ {
			dst.Pix[o+c] = uint8(math.Max(0, math.Min(255, acc[c]+.5)))
		}
	}
}

var encoderCache sync.Map // ffmpeg|encoder → bool

func ffmpegHasEncoder(ff, enc string) bool {
	k := ff + "|" + enc
	if v, ok := encoderCache.Load(k); ok {
		return v.(bool)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, _ := ffmpegCommand(ctx, ff, "-hide_banner", "-encoders").Output()
	has := bytes.Contains(out, []byte(" "+enc+" "))
	encoderCache.Store(k, has)
	return has
}

// writeAlphaClip guarda un clip con transparencia: WebM VP9 con alfa si
// ffmpeg tiene libvpx, si no PNG animado (APNG), que ffmpeg siempre sabe hacer.
func writeAlphaClip(dir, rel, ff string, frames []*image.RGBA, fps int) error {
	out := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	n := frames[0].Bounds().Dx()
	tmp := out + ".tmp" + filepath.Ext(out)
	args := []string{"-y", "-loglevel", "error", "-f", "rawvideo", "-pix_fmt", "rgba", "-s", fmt.Sprintf("%dx%d", n, n), "-r", fmt.Sprint(fps), "-i", "-"}
	if strings.HasSuffix(rel, ".webm") {
		args = append(args, "-c:v", "libvpx-vp9", "-pix_fmt", "yuva420p", "-b:v", "0", "-crf", "34", "-deadline", "good", "-cpu-used", "5", "-auto-alt-ref", "0", "-an", tmp)
	} else {
		args = append(args, "-f", "apng", "-plays", "0", tmp)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := ffmpegCommand(ctx, ff, args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	var errb bytes.Buffer
	cmd.Stderr = &errb
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		// ffmpeg espera RGBA sin premultiplicar.
		buf := make([]byte, len(frames[0].Pix))
		for _, f := range frames {
			unpremultiply(buf, f.Pix)
			if _, err := stdin.Write(buf); err != nil {
				break
			}
		}
		stdin.Close()
	}()
	if err := cmd.Wait(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("ffmpeg: %v %s", err, short(errb.String(), 300))
	}
	return os.Rename(tmp, out)
}

func unpremultiply(dst, src []byte) {
	for i := 0; i+3 < len(src); i += 4 {
		a := src[i+3]
		if a == 0 {
			dst[i], dst[i+1], dst[i+2], dst[i+3] = 0, 0, 0, 0
			continue
		}
		for c := 0; c < 3; c++ {
			dst[i+c] = uint8(math.Min(255, float64(src[i+c])*255/float64(a)+.5))
		}
		dst[i+3] = a
	}
}

// ---------- Exportar con manifiesto ----------

type packManifest struct {
	Format   string    `json:"format"`
	Avatar   string    `json:"avatar"`
	Name     string    `json:"name"`
	App      string    `json:"app"`
	Exported time.Time `json:"exported"`
	Complete bool      `json:"complete"`
	Missing  []string  `json:"missing,omitempty"`
	// Editing: están también los clips para editar vídeo (croma y rgba).
	Editing   bool            `json:"editing_variants"`
	Omitted   []string        `json:"omitted,omitempty"`
	Pieces    []manifestPiece `json:"pieces"`
	Algorithm string          `json:"checksum"`
}

type manifestPiece struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Status string `json:"status"`
	File   string `json:"file,omitempty"`
	Size   int64  `json:"size,omitempty"`
	SHA256 string `json:"sha256,omitempty"`
	Error  string `json:"error,omitempty"`
}

// packEntries comprueba qué archivos existen de verdad y arma el manifiesto.
func packEntries(a *Avatar) (files []string, man packManifest) {
	pieces := a.Pieces
	if len(pieces) == 0 {
		pieces = planForExisting(a)
	}
	man = packManifest{Format: "infinito-avatar-pack", Avatar: a.ID, Name: a.Name, App: "Infinito Avatares " + avatarVersion, Exported: time.Now().UTC(), Complete: true, Algorithm: "sha256"}
	man.Editing = true
	seen := map[string]bool{}
	add := func(rel string) bool {
		if rel == "" {
			return false
		}
		p, err := AvatarFile(a.ID, rel)
		if err != nil || !isFile(p) {
			return false
		}
		if !seen[rel] {
			seen[rel] = true
			files = append(files, rel)
		}
		return true
	}
	for _, p := range pieces {
		mp := manifestPiece{ID: p.ID, Label: p.Label, Status: p.Status, Error: p.Error}
		f := pieceFile(a, p.ID)
		if f == "" {
			f = p.File
		}
		switch {
		case p.Status == pieceSkipped:
			man.Omitted = append(man.Omitted, p.Label+" ("+p.Error+")")
			if p.Error == onDemand {
				man.Editing = false
			}
		case add(f):
			mp.File, mp.Status = f, pieceReady
		default:
			if mp.Status == pieceReady {
				mp.Status, mp.Error = pieceFailed, "el archivo no está"
			}
			man.Complete = false
			man.Missing = append(man.Missing, p.Label)
		}
		man.Pieces = append(man.Pieces, mp)
	}
	// Lo demás del paquete que no es una pieza (original, clips propios…).
	extra := []string{a.Original}
	for _, s := range avatarStates {
		extra = append(extra, a.States[s], a.Dark[s])
	}
	for _, cs := range a.Custom {
		extra = append(extra, cs.Clip, cs.Pose)
	}
	for _, f := range extra {
		add(f)
	}
	return files, man
}

// writePackZip escribe el paquete: archivos, avatar.json, manifest.json,
// README.txt y SHA256SUMS. Después lo vuelve a abrir y comprueba cada suma.
func writePackZip(a *Avatar) ([]byte, packManifest, error) {
	files, man := packEntries(a)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	sums := map[string]string{}
	put := func(name string, b []byte, method uint16) error {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: method, Modified: time.Now()})
		if err != nil {
			return err
		}
		h := sha256.Sum256(b)
		sums[name] = hex.EncodeToString(h[:])
		_, err = w.Write(b)
		return err
	}
	for _, rel := range files {
		p, _ := AvatarFile(a.ID, rel)
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, man, err
		}
		if err := put(rel, b, zip.Store); err != nil {
			return nil, man, err
		}
	}
	for i := range man.Pieces {
		if f := man.Pieces[i].File; f != "" {
			man.Pieces[i].SHA256 = sums[f]
			p, _ := AvatarFile(a.ID, f)
			man.Pieces[i].Size = fileSize(p)
		}
	}
	aj, _ := json.MarshalIndent(a, "", "  ")
	mj, _ := json.MarshalIndent(man, "", "  ")
	if err := put("avatar.json", aj, zip.Deflate); err != nil {
		return nil, man, err
	}
	if err := put("manifest.json", mj, zip.Deflate); err != nil {
		return nil, man, err
	}
	if err := put("README.txt", []byte(packReadme(a, man)), zip.Deflate); err != nil {
		return nil, man, err
	}
	names := make([]string, 0, len(sums))
	for n := range sums {
		names = append(names, n)
	}
	sort.Strings(names)
	var sb strings.Builder
	for _, n := range names {
		fmt.Fprintf(&sb, "%s  %s\n", sums[n], n)
	}
	w, err := zw.Create("SHA256SUMS")
	if err != nil {
		return nil, man, err
	}
	_, _ = w.Write([]byte(sb.String()))
	if err := zw.Close(); err != nil {
		return nil, man, err
	}
	if err := verifyPackZip(buf.Bytes()); err != nil {
		return nil, man, fmt.Errorf("el ZIP no ha pasado la comprobación: %v", err)
	}
	return buf.Bytes(), man, nil
}

// verifyPackZip abre el ZIP y comprueba cada archivo con SHA256SUMS.
func verifyPackZip(b []byte) error {
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return err
	}
	want := map[string]string{}
	byName := map[string]*zip.File{}
	for _, f := range zr.File {
		byName[f.Name] = f
	}
	sf := byName["SHA256SUMS"]
	if sf == nil {
		return errors.New("falta SHA256SUMS")
	}
	rc, err := sf.Open()
	if err != nil {
		return err
	}
	var sb bytes.Buffer
	_, _ = sb.ReadFrom(rc)
	rc.Close()
	for _, line := range strings.Split(strings.TrimSpace(sb.String()), "\n") {
		sum, name, ok := strings.Cut(line, "  ")
		if ok {
			want[name] = sum
		}
	}
	for name, sum := range want {
		f := byName[name]
		if f == nil {
			return fmt.Errorf("falta %s", name)
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		h := sha256.New()
		_, err = bytes.NewBuffer(nil).ReadFrom(teeReader{rc, h})
		rc.Close()
		if err != nil {
			return err
		}
		if hex.EncodeToString(h.Sum(nil)) != sum {
			return fmt.Errorf("%s no coincide con su SHA-256", name)
		}
	}
	if len(want) != len(zr.File)-1 {
		return errors.New("hay archivos sin suma en SHA256SUMS")
	}
	return nil
}

type teeReader struct {
	r interface{ Read([]byte) (int, error) }
	w interface{ Write([]byte) (int, error) }
}

func (t teeReader) Read(p []byte) (int, error) {
	n, err := t.r.Read(p)
	if n > 0 {
		_, _ = t.w.Write(p[:n])
	}
	return n, err
}

func packReadme(a *Avatar, man packManifest) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Avatar «%s» (%s)\n", a.Name, a.ID)
	fmt.Fprintf(&b, "Exportado con %s el %s.\n\n", man.App, man.Exported.Format("2006-01-02 15:04 UTC"))
	if man.Complete && man.Editing {
		b.WriteString("Paquete COMPLETO: están todas las piezas.\n")
	} else if man.Complete {
		b.WriteString("Paquete COMPLETO para usar el avatar. No lleva los clips para editar vídeo\n(verde croma y con transparencia): se hacen con «Completar para edición».\n")
	} else {
		b.WriteString("Paquete INCOMPLETO. Faltan estas piezas:\n")
		for _, m := range man.Missing {
			fmt.Fprintf(&b, "  - %s\n", m)
		}
	}
	b.WriteString(`
Contenido
  avatar.png             imagen principal
  variants/              imagen con fondo transparente (alpha), modo oscuro (dark) y verde croma (keyed)
  animations/            un clip por estado (waking, idle, working, waiting-for-subagents,
                         making-something, milestone-level-up); connecting usa idle
  animations/dark/       los clips para el modo oscuro
  animations/keyed/      los clips sobre verde croma
  animations/rgba/       los clips con transparencia (WebM VP9 con alfa o PNG animado)
  poses/                 poses dibujadas por la IA (si se pidieron)
  modelo.glb             modelo 3D con textura
  avatar.json            manifiesto de Infinito (para volver a importarlo)
  manifest.json          estado de cada pieza, tamaño y SHA-256
  SHA256SUMS             sumas de todos los archivos (sha256sum -c SHA256SUMS)
`)
	return b.String()
}
