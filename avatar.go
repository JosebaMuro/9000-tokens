package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// avatarVersion es la versión de la app Infinito Avatares. Regla de Joseba:
// la versión de Infinito manda en el release; cuando cambia algo de los
// avatares, avatarVersion pasa a ser «versión de Infinito + letra»
// (1.9.0 → 1.9.0.a; en la 1.10.0, si se toca: 1.10.0.a, y otra vez: 1.10.0.b).
// Si no cambia, se deja igual y el release lleva una copia de la misma app.
var avatarVersion = "1.16.0.a"

// Avatares animados al estilo de Meta Muse.
//
// Cómo lo hace Meta (documentado en docs/avatares-muse.md): el avatar de Muse
// es una imagen fija (WebP) y un clip de vídeo corto por cada estado del
// asistente (MP4 H.264, cuadrado, 5-8 s, en bucle). Los estados son waking,
// idle, connecting, working, waiting_for_subagents, making_something y
// milestone_level_up; connecting reutiliza el clip de idle y
// waiting_for_subagents el de working, y puede haber variantes oscuras.
//
// Infinito guarda cada avatar como un «paquete Muse»: una carpeta con
// avatar.json (este manifiesto), la imagen fija y animations/<estado>.<ext>.
// Importa paquetes Muse (ZIP o carpeta, también los de la comunidad, que
// nombran los clips idle.mp4, making-something.mp4, idle-and-connecting.mp4…)
// y exporta en el mismo formato.

// Estados del avatar, en el orden de Muse.
var avatarStates = []string{"waking", "idle", "connecting", "working", "waiting_for_subagents", "making_something", "milestone_level_up"}

// avatarFallback: qué clip se usa si falta el de un estado (como hace Muse).
var avatarFallback = map[string]string{
	"connecting":            "idle",
	"waking":                "idle",
	"waiting_for_subagents": "working",
	"working":               "idle",
	"making_something":      "working",
	"milestone_level_up":    "idle",
}

var avatarStateLabel = map[string]string{
	"waking": "despertando", "idle": "en reposo", "connecting": "conectando", "working": "pensando",
	"waiting_for_subagents": "esperando a sus ayudantes", "making_something": "creando algo", "milestone_level_up": "¡hecho!",
}

type Avatar struct {
	Format  string            `json:"format"` // "muse-avatar"
	Version int               `json:"version"`
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Still   string            `json:"still,omitempty"` // ruta relativa de la imagen fija
	States  map[string]string `json:"states"`          // estado → ruta relativa del clip
	Dark    map[string]string `json:"dark,omitempty"`  // variantes para el modo oscuro
	Source  string            `json:"source,omitempty"`
	Created time.Time         `json:"created"`
	// Rev cambia cada vez que se guarda (para que la GUI no use clips viejos de la caché).
	Rev int64 `json:"rev,omitempty"`
	// Custom: escenas, situaciones, estados de ánimo y sentimientos propios,
	// además de los estados fijos de Muse (avatar_custom.go).
	Custom []CustomState `json:"custom_states,omitempty"`
	// Face: ojos y boca (avatar_face.go) para parpadear y mover los labios.
	Face        *FaceMarks `json:"face,omitempty"`
	FaceChecked bool       `json:"face_checked,omitempty"`
	// Model: el modelo 3D (GLB con textura) hecho desde la imagen (avatar_3d.go).
	Model string `json:"model,omitempty"`
	// Original: la imagen entera de la que salió (sin recortar a cuadrado),
	// para que el modelo 3D tenga las proporciones de la figura completa.
	Original string `json:"original,omitempty"`
	// Piezas del paquete y su estado (avatar_flow.go, 1.16.0) y variantes
	// hechas en local: imágenes alpha/dark/keyed, clips sobre verde croma y
	// con transparencia, y poses de IA por estado.
	Pieces []AvatarPiece     `json:"pieces,omitempty"`
	Images map[string]string `json:"images,omitempty"`
	Keyed  map[string]string `json:"keyed,omitempty"`
	RGBA   map[string]string `json:"rgba,omitempty"`
	Poses  map[string]string `json:"poses,omitempty"`
}

const avatarFormat = "muse-avatar"

func avatarsDir() string { return filepath.Join(configDir(), "avatares") }

// Clip devuelve el archivo del clip para un estado, con los respaldos de Muse.
func (a *Avatar) Clip(state string, dark bool) string {
	if cs := a.custom(state); cs != nil {
		return cs.Clip
	}
	for s, n := state, 0; s != "" && n < 5; s, n = avatarFallback[s], n+1 {
		if dark {
			if f := a.Dark[s]; f != "" {
				return f
			}
		}
		if f := a.States[s]; f != "" {
			return f
		}
	}
	return ""
}

func validAvatarID(id string) bool {
	return id != "" && len(id) <= 64 && regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`).MatchString(id)
}

func LoadAvatar(id string) (*Avatar, error) {
	if !validAvatarID(id) {
		return nil, fmt.Errorf("avatar no válido: %q", id)
	}
	mp := filepath.Join(avatarsDir(), id, "avatar.json")
	b, err := os.ReadFile(mp)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("no existe el avatar %q", id)
		}
		return nil, err
	}
	var a Avatar
	if err := json.Unmarshal(b, &a); err != nil {
		return nil, fmt.Errorf("avatar.json de %s no es válido: %v", id, err)
	}
	a.ID = id
	if st, err := os.Stat(mp); err == nil {
		a.Rev = st.ModTime().UnixNano()
	}
	if a.States == nil {
		a.States = map[string]string{}
	}
	return &a, nil
}

func ListAvatars() []*Avatar {
	ents, _ := os.ReadDir(avatarsDir())
	out := []*Avatar{}
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		if a, err := LoadAvatar(e.Name()); err == nil {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
	return out
}

// AvatarFile da la ruta de un archivo de un avatar, sin salir de su carpeta.
func AvatarFile(id, rel string) (string, error) {
	if !validAvatarID(id) {
		return "", errors.New("avatar no válido")
	}
	rel = path.Clean("/" + strings.ReplaceAll(rel, "\\", "/"))[1:]
	if rel == "" || strings.HasPrefix(rel, ".") || strings.Contains(rel, "/.") {
		return "", errors.New("ruta no válida")
	}
	return filepath.Join(avatarsDir(), id, filepath.FromSlash(rel)), nil
}

func DeleteAvatar(id string) error {
	if _, err := LoadAvatar(id); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(avatarsDir(), id))
}

func RenameAvatar(id, name string) error {
	a, err := LoadAvatar(id)
	if err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("escribe un nombre")
	}
	a.Name = short(name, 60)
	return a.save()
}

func (a *Avatar) save() error {
	a.Format, a.Version, a.Rev = avatarFormat, 1, 0
	b, _ := json.MarshalIndent(a, "", "  ")
	// Se escribe aparte y se renombra: mientras se generan piezas en segundo
	// plano la interfaz lee avatar.json a menudo y no debe verlo a medias.
	p := filepath.Join(avatarsDir(), a.ID, "avatar.json")
	tmp := p + ".tmp" + strconv.FormatInt(time.Now().UnixNano(), 36)
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func newAvatarID(name string) string {
	slug := strings.Trim(regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(asciiFold(name)), "-"), "-")
	if len(slug) > 40 {
		slug = strings.Trim(slug[:40], "-")
	}
	if slug == "" {
		slug = "avatar"
	}
	id := slug
	for i := 2; ; i++ {
		if _, err := os.Stat(filepath.Join(avatarsDir(), id)); os.IsNotExist(err) {
			return id
		}
		id = fmt.Sprintf("%s-%d", slug, i)
	}
}

func asciiFold(s string) string {
	r := strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n",
		"Á", "a", "É", "e", "Í", "i", "Ó", "o", "Ú", "u", "Ñ", "n")
	return r.Replace(s)
}

// ---------- Reconocer los archivos de un paquete ----------

var imageExts = map[string]bool{".webp": true, ".png": true, ".jpg": true, ".jpeg": true, ".gif": true}
var clipExts = map[string]bool{".mp4": true, ".apng": true, ".webm": true, ".m4v": true, ".mov": true, ".gif": true, ".webp": true}

// statesFromName reconoce los estados que nombra un archivo: «idle.mp4»,
// «making-something.mp4», «idle-and-connecting.mp4», «working_dark.mp4»…
func statesFromName(name string) (states []string, dark bool) {
	n := strings.ToLower(strings.TrimSuffix(path.Base(name), path.Ext(name)))
	n = regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(n, "_")
	words := map[string]bool{}
	for _, w := range strings.Split(n, "_") {
		words[w] = true
	}
	dark = words["dark"] || words["night"] || words["oscuro"]
	add := func(s string) {
		if !contains(states, s) {
			states = append(states, s)
		}
	}
	has := func(ws ...string) bool {
		for _, w := range ws {
			if words[w] || strings.Contains(n, w) && len(w) > 6 {
				return true
			}
		}
		return false
	}
	if has("milestone", "levelup", "level_up", "celebrate", "celebration", "logro") || words["level"] && words["up"] {
		add("milestone_level_up")
	}
	if has("making", "something", "creating", "creando", "making_something") {
		add("making_something")
	}
	if has("working", "thinking", "pensando", "trabajando") {
		add("working")
	}
	if has("waiting", "subagents", "subagent", "esperando") {
		add("waiting_for_subagents")
	}
	if has("waking", "wake", "wakeup", "despertando", "intro") {
		add("waking")
	}
	if has("connecting", "conectando") {
		add("connecting")
	}
	if has("idle", "reposo", "loop", "default") {
		add("idle")
	}
	return states, dark
}

type packFile struct {
	rel  string // ruta dentro del paquete (con /)
	data func() ([]byte, error)
	size int64
}

// groupKey decide a qué avatar pertenece un archivo: su carpeta, saltando las
// subcarpetas de clips (animations/, states/, clips/…).
func groupKey(rel string) string {
	dir := path.Dir(rel)
	if dir == "." {
		return ""
	}
	switch strings.ToLower(path.Base(dir)) {
	case "animations", "animaciones", "states", "estados", "clips", "videos", "vídeos", "dark", "oscuro":
		d := path.Dir(dir)
		if d == "." {
			return ""
		}
		return d
	}
	return dir
}

// importPack crea uno o varios avatares con los archivos de un paquete. Un ZIP
// con varias carpetas de temas (como los repositorios de la comunidad) da un
// avatar por carpeta.
func importPack(files []packFile, name string) ([]*Avatar, error) {
	groups := map[string][]packFile{}
	var keys []string
	// Un paquete exportado por Infinito (avatar.json en la raíz) es un solo
	// avatar aunque tenga subcarpetas (variants/, animations/keyed/…).
	single := false
	for _, f := range files {
		if f.rel == "avatar.json" {
			single = true
		}
	}
	for _, f := range files {
		base := path.Base(f.rel)
		if strings.HasPrefix(base, ".") || strings.Contains(f.rel, "__MACOSX") {
			continue
		}
		ext := strings.ToLower(path.Ext(base))
		if !imageExts[ext] && !clipExts[ext] && ext != ".glb" && base != "avatar.json" {
			continue
		}
		k := groupKey(f.rel)
		if single {
			k = ""
		}
		if _, ok := groups[k]; !ok {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], f)
	}
	sort.Strings(keys)
	var out []*Avatar
	var errs []string
	for _, k := range keys {
		n := name
		if n == "" || len(keys) > 1 {
			n = path.Base(k)
			if k == "" || n == "." {
				n = name
			}
		}
		if n == "" {
			n = "Avatar"
		}
		a, err := importGroup(groups[k], k, n)
		if err != nil {
			if k != "" {
				err = fmt.Errorf("%s: %v", k, err)
			}
			errs = append(errs, err.Error())
			continue
		}
		out = append(out, a)
	}
	if len(out) == 0 {
		if len(errs) > 0 {
			return nil, errors.New(strings.Join(errs, "; "))
		}
		return nil, errors.New("no encontré imágenes ni clips de avatar (.webp, .png, .jpg, .gif, .mp4, .webm)")
	}
	return out, nil
}

func importGroup(files []packFile, prefix, name string) (*Avatar, error) {
	rel := func(f packFile) string {
		r := f.rel
		if prefix != "" {
			r = strings.TrimPrefix(r, prefix+"/")
		}
		return r
	}
	// Un avatar.json (paquete exportado por Infinito) manda.
	var man *Avatar
	for _, f := range files {
		if path.Base(f.rel) == "avatar.json" && !strings.Contains(rel(f), "/") {
			if b, err := f.data(); err == nil {
				var a Avatar
				if json.Unmarshal(b, &a) == nil && a.Format == avatarFormat {
					man = &a
				}
			}
		}
	}
	a := &Avatar{Name: name, States: map[string]string{}, Dark: map[string]string{}, Source: "importado", Created: time.Now()}
	byRel := map[string]packFile{}
	for _, f := range files {
		byRel[rel(f)] = f
	}
	if man != nil {
		if man.Name != "" {
			a.Name = man.Name
		}
		a.Still = man.Still
		for s, f := range man.States {
			if contains(avatarStates, s) {
				a.States[s] = f
			}
		}
		for s, f := range man.Dark {
			if contains(avatarStates, s) {
				a.Dark[s] = f
			}
		}
		if man.Face.valid() {
			a.Face = man.Face
		}
		if man.Model != "" && byRel[man.Model].rel != "" {
			a.Model = man.Model
		}
		if man.Original != "" && byRel[man.Original].rel != "" {
			a.Original = man.Original
		}
		for _, cs := range man.Custom {
			if validCustomID(cs.ID) && (cs.Clip == "" || byRel[cs.Clip].rel != "") {
				a.Custom = append(a.Custom, cs)
			}
		}
		keep := func(m map[string]string) map[string]string {
			var out map[string]string
			for k, f := range m {
				if byRel[f].rel != "" {
					if out == nil {
						out = map[string]string{}
					}
					out[k] = f
				}
			}
			return out
		}
		a.Images, a.Keyed, a.RGBA, a.Poses = keep(man.Images), keep(man.Keyed), keep(man.RGBA), keep(man.Poses)
		// Las piezas que no vienen en el paquete quedan pendientes y se
		// generan al importarlo (avatar_flow.go).
		for _, p := range man.Pieces {
			if p.Status == pieceReady && (p.File == "" || byRel[p.File].rel == "") {
				p.Status, p.File, p.Tries = pieceWaiting, "", 0
			}
			if p.Status == pieceRunning {
				p.Status = pieceWaiting
			}
			a.Pieces = append(a.Pieces, p)
		}
	} else {
		var stills, unnamed []string
		for r := range byRel {
			if path.Base(r) == "avatar.json" {
				continue
			}
			ext := strings.ToLower(path.Ext(r))
			if ext == ".glb" {
				if a.Model == "" || len(r) < len(a.Model) {
					a.Model = r
				}
				continue
			}
			states, dark := statesFromName(r)
			inClips := strings.Contains(r, "/") // en animations/, states/…
			isImage := imageExts[ext] && ext != ".gif"
			if len(states) == 0 {
				if isImage && !inClips || ext == ".gif" && !inClips && strings.Contains(strings.ToLower(r), "avatar") {
					stills = append(stills, r)
				} else if clipExts[ext] {
					unnamed = append(unnamed, r)
				}
				continue
			}
			if isImage && !inClips && !isAnimatedImage(byRel[r]) {
				// Una imagen fija con nombre de estado: sirve de imagen fija.
				stills = append(stills, r)
				continue
			}
			for _, s := range states {
				m := a.States
				if dark {
					m = a.Dark
				}
				if old, ok := m[s]; !ok || len(r) < len(old) {
					m[s] = r
				}
			}
		}
		sort.Strings(stills)
		sort.Strings(unnamed)
		// La imagen fija: la que se llame avatar/main/still/portrait, si no la primera.
		for _, r := range stills {
			b := strings.ToLower(path.Base(r))
			if strings.Contains(b, "avatar") || strings.Contains(b, "main") || strings.Contains(b, "still") || strings.Contains(b, "portrait") {
				a.Still = r
				break
			}
		}
		if a.Still == "" && len(stills) > 0 {
			a.Still = stills[0]
		}
		// Un clip sin nombre de estado hace de idle (o del primer estado libre).
		for _, r := range unnamed {
			for _, s := range []string{"idle", "working", "making_something", "milestone_level_up", "waking"} {
				if a.States[s] == "" {
					a.States[s] = r
					break
				}
			}
		}
	}
	if a.Still == "" && len(a.States) == 0 {
		return nil, errors.New("no tiene imagen ni clips")
	}
	// Copiar a la carpeta del avatar con nombres normalizados.
	if err := os.MkdirAll(avatarsDir(), 0o755); err != nil {
		return nil, err
	}
	a.ID = newAvatarID(a.Name)
	dir := filepath.Join(avatarsDir(), a.ID)
	if err := os.MkdirAll(filepath.Join(dir, "animations"), 0o755); err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(dir)
		}
	}()
	copied := map[string]string{}
	put := func(src, dst string) (string, error) {
		if d, ok := copied[src]; ok {
			return d, nil
		}
		f, found := byRel[src]
		if !found {
			return "", fmt.Errorf("falta %s", src)
		}
		b, err := f.data()
		if err != nil {
			return "", err
		}
		dst += strings.ToLower(path.Ext(src))
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(dst)), b, 0o644); err != nil {
			return "", err
		}
		copied[src] = dst
		return dst, nil
	}
	var err error
	if a.Still != "" {
		if a.Still, err = put(a.Still, "avatar"); err != nil {
			return nil, err
		}
	}
	for _, m := range []struct {
		m    map[string]string
		suff string
	}{{a.States, ""}, {a.Dark, "-dark"}} {
		for s, src := range m.m {
			if m.m[s], err = put(src, "animations/"+strings.ReplaceAll(s, "_", "-")+m.suff); err != nil {
				return nil, err
			}
		}
	}
	if a.Model != "" {
		if a.Model, err = put(a.Model, "modelo"); err != nil {
			return nil, err
		}
	}
	if a.Original != "" {
		if a.Original, err = put(a.Original, "original"); err != nil {
			return nil, err
		}
	}
	if len(a.Custom) > 0 {
		_ = os.MkdirAll(filepath.Join(dir, "poses"), 0o755)
	}
	for i := range a.Custom {
		cs := &a.Custom[i]
		if cs.Clip != "" {
			if cs.Clip, err = put(cs.Clip, "animations/x-"+cs.ID); err != nil {
				return nil, err
			}
		}
		if cs.Pose != "" {
			if byRel[cs.Pose].rel == "" {
				cs.Pose = ""
			} else if cs.Pose, err = put(cs.Pose, "poses/"+cs.ID); err != nil {
				return nil, err
			}
		}
	}
	// Variantes y poses (1.16.0), con los mismos nombres que al generarlas.
	for _, m := range []struct {
		m      map[string]string
		prefix string
	}{{a.Images, "variants/avatar-"}, {a.Keyed, "animations/keyed/"}, {a.RGBA, "animations/rgba/"}, {a.Poses, "poses/"}} {
		for k, src := range m.m {
			dst := m.prefix + strings.ReplaceAll(k, "_", "-")
			_ = os.MkdirAll(filepath.Dir(filepath.Join(dir, filepath.FromSlash(dst))), 0o755)
			if m.m[k], err = put(src, dst); err != nil {
				return nil, err
			}
		}
	}
	if a.Still == "" {
		a.Still = firstFrameStill(dir, a)
	}
	// Cada pieza apunta al archivo copiado; las que no vienen, pendientes.
	for i := range a.Pieces {
		p := &a.Pieces[i]
		if p.Status == pieceSkipped {
			continue
		}
		if f := pieceFile(a, p.ID); f != "" {
			p.Status, p.File, p.Error = pieceReady, f, ""
		} else if p.Status == pieceReady {
			p.Status, p.File, p.Tries = pieceWaiting, "", 0
		}
	}
	if a.Face == nil || a.Face.Source != "manual" {
		a.Face, a.FaceChecked = nil, false
		ensureFace(a, nil, false)
	}
	if err := a.save(); err != nil {
		return nil, err
	}
	ok = true
	return a, nil
}

// firstFrameStill saca una imagen fija del clip idle si el paquete no traía
// ninguna (solo si hay ffmpeg o el clip es un GIF).
func firstFrameStill(dir string, a *Avatar) string {
	clip := a.Clip("idle", false)
	if clip == "" {
		return ""
	}
	src := filepath.Join(dir, filepath.FromSlash(clip))
	if strings.HasSuffix(clip, ".gif") {
		if b, err := os.ReadFile(src); err == nil {
			if img, err := decodeImage(b); err == nil {
				if err := writePNG(filepath.Join(dir, "avatar.png"), img); err == nil {
					return "avatar.png"
				}
			}
		}
		return ""
	}
	if ff := ffmpegPath(); ff != "" {
		if err := runQuiet(ff, "-y", "-loglevel", "error", "-i", src, "-frames:v", "1", filepath.Join(dir, "avatar.png")); err == nil {
			return "avatar.png"
		}
	}
	return ""
}

func isAnimatedImage(f packFile) bool {
	b, err := f.data()
	if err != nil {
		return false
	}
	switch {
	case bytes.HasPrefix(b, []byte("GIF8")):
		return bytes.Count(b, []byte{0x21, 0xF9, 0x04}) > 1
	case len(b) > 30 && string(b[0:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return bytes.Contains(b[:min(len(b), 4096)], []byte("ANIM"))
	}
	return false
}

const (
	maxAvatarFile  = 200 << 20
	maxAvatarTotal = 1 << 30
)

// ImportAvatarPath importa un ZIP, una carpeta o un archivo suelto.
func ImportAvatarPath(p, name string) ([]*Avatar, error) {
	st, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
	}
	if st.IsDir() {
		var files []packFile
		var total int64
		err := filepath.WalkDir(p, func(fp string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			info, err := d.Info()
			if err != nil || info.Size() > maxAvatarFile {
				return nil
			}
			total += info.Size()
			if total > maxAvatarTotal {
				return errors.New("la carpeta es demasiado grande")
			}
			r, _ := filepath.Rel(p, fp)
			fp2 := fp
			files = append(files, packFile{rel: filepath.ToSlash(r), size: info.Size(), data: func() ([]byte, error) { return os.ReadFile(fp2) }})
			return nil
		})
		if err != nil {
			return nil, err
		}
		return importPack(files, name)
	}
	if strings.EqualFold(filepath.Ext(p), ".zip") {
		zr, err := zip.OpenReader(p)
		if err != nil {
			return nil, err
		}
		defer zr.Close()
		return importZip(&zr.Reader, name)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	return ImportAvatarFiles(map[string][]byte{filepath.Base(p): b}, name, "")
}

func importZip(zr *zip.Reader, name string) ([]*Avatar, error) {
	var files []packFile
	var total uint64
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || f.UncompressedSize64 > maxAvatarFile {
			continue
		}
		rel := path.Clean("/" + strings.ReplaceAll(f.Name, "\\", "/"))[1:]
		total += f.UncompressedSize64
		if total > maxAvatarTotal {
			return nil, errors.New("el ZIP es demasiado grande")
		}
		f := f
		files = append(files, packFile{rel: rel, size: int64(f.UncompressedSize64), data: func() ([]byte, error) {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(io.LimitReader(rc, maxAvatarFile))
		}})
	}
	return importPack(files, name)
}

// ImportAvatarFiles importa archivos subidos (desde la GUI). Si hay un ZIP se
// importa su contenido. hint marca un estado para un único clip suelto.
func ImportAvatarFiles(in map[string][]byte, name, hint string) ([]*Avatar, error) {
	var files []packFile
	var out []*Avatar
	for n, b := range in {
		b := b
		if strings.EqualFold(path.Ext(n), ".zip") {
			zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
			if err != nil {
				return nil, fmt.Errorf("%s no es un ZIP válido: %v", n, err)
			}
			nn := name
			if nn == "" {
				nn = strings.TrimSuffix(n, path.Ext(n))
			}
			l, err := importZip(zr, nn)
			if err != nil {
				return nil, err
			}
			out = append(out, l...)
			continue
		}
		rel := path.Clean("/" + strings.ReplaceAll(n, "\\", "/"))[1:]
		files = append(files, packFile{rel: rel, size: int64(len(b)), data: func() ([]byte, error) { return b, nil }})
	}
	if len(files) > 0 {
		if name == "" {
			name = "Avatar"
		}
		l, err := importPack(files, name)
		if err != nil {
			return nil, err
		}
		out = append(out, l...)
	}
	if len(out) == 0 {
		return nil, errors.New("no has elegido archivos")
	}
	return out, nil
}

// ExportAvatar guarda el avatar como paquete Muse (.zip) en la carpeta de
// archivos y devuelve su nombre. Solo lleva lo que existe de verdad; si
// faltan piezas el ZIP se llama «…-incompleto.zip» y su manifest.json dice
// qué falta (avatar_flow.go).
func ExportAvatar(id string) (string, error) {
	a, err := LoadAvatar(id)
	if err != nil {
		return "", err
	}
	b, man, err := writePackZip(a)
	if err != nil {
		return "", err
	}
	name := "avatar-" + a.ID
	if !man.Complete {
		name += "-incompleto"
	}
	return saveFile(name, ".zip", b)
}

// ---------- Avatar elegido ----------

func (c *Core) avatarIDs() (bot, user string) {
	c.cfg.mu.RLock()
	defer c.cfg.mu.RUnlock()
	return c.cfg.AvatarBot, c.cfg.AvatarUser
}

// UseAvatar asigna un avatar a la IA ("bot") o al usuario ("user"); id vacío lo quita.
func (c *Core) UseAvatar(id, who string) error {
	if id != "" {
		if _, err := LoadAvatar(id); err != nil {
			return err
		}
	}
	c.cfg.mu.Lock()
	switch who {
	case "", "bot", "ia":
		c.cfg.AvatarBot = id
	case "user", "yo", "usuario":
		c.cfg.AvatarUser = id
	default:
		c.cfg.mu.Unlock()
		return errors.New("¿para quién? «ia» o «yo»")
	}
	c.cfg.mu.Unlock()
	return c.cfg.Save()
}

func avatarContentType(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".webp":
		return "image/webp"
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".mov":
		return "video/quicktime"
	case ".webm":
		return "video/webm"
	case ".gif":
		return "image/gif"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".json":
		return "application/json"
	case ".glb":
		return "model/gltf-binary"
	}
	return http.DetectContentType(nil)
}
