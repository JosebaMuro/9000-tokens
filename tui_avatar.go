package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Avatar animado en la TUI: una carita que cambia con el estado en la barra
// del chat y, con /avatar grande, el propio clip dibujado con medios bloques
// de color (los GIF se leen directamente; los MP4, si hay ffmpeg).

type avTickMsg time.Time
type avatarDoneMsg struct {
	text  string
	err   error
	cands string // candidatas nuevas (/avatar opciones)
}

// piecesText: el estado de cada pieza de un avatar, para la TUI y la CLI.
func piecesText(a *Avatar) string {
	if len(a.Pieces) == 0 {
		a.Pieces = planForExisting(a)
	}
	done, total := a.PiecesDone()
	var b strings.Builder
	fmt.Fprintf(&b, "Piezas de %s: %d de %d listas", a.ID, done, total)
	if PiecesRunning(a.ID) {
		b.WriteString(" · generando…")
	}
	for _, p := range a.Pieces {
		fmt.Fprintf(&b, "\n  %-10s %-14s %s", p.Status, p.ID, p.Label)
		if p.Error != "" && p.Status != pieceReady {
			b.WriteString(" (" + p.Error + ")")
		}
	}
	return b.String()
}

const avCols, avRows = 16, 8 // 16×16 píxeles con «▀»

var avMakeTools = map[string]bool{"write_file": true, "edit_file": true, "generate_image": true, "generate_video": true,
	"text_to_speech": true, "create_document": true, "create_tool": true, "run_code": true, "archive": true, "download_file": true}

// Caritas por estado (se van alternando).
var avFaces = map[string][]string{
	"waking":                {"(-_-)", "(-.-)", "(o.o)", "(^‿^)"},
	"idle":                  {"(^‿^)", "(^‿^)", "(^‿^)", "(-‿-)"},
	"connecting":            {"(o_o)  ", "(o_o). ", "(o_o)..", "(o_o)..."},
	"working":               {"(•_•)   ", "(•_•).  ", "(•_•).. ", "(•_•)..."},
	"waiting_for_subagents": {"(^_^)o  ", "(^_^) o ", "(^_^)  o", "(^_^) o "},
	"making_something":      {"(•ᴗ•)*", "(•ᴗ•)+", "(•ᴗ•)x", "(•ᴗ•)+"},
	"milestone_level_up":    {"\\(^o^)/", "-(^o^)-", "\\(^o^)/", "/(^o^)\\"},
}

func (m *model) avState() string {
	if time.Since(m.avDone) < 2500*time.Millisecond {
		return "milestone_level_up"
	}
	if b := m.core.Busy(); b != "" && !m.streaming {
		return "making_something"
	}
	if m.streaming {
		if t := m.liveTool; t != nil && t.Phase != "end" {
			if t.Phase == "ask" || t.Name == "delegate_task" {
				return "waiting_for_subagents"
			}
			if avMakeTools[t.Name] {
				return "making_something"
			}
		}
		return "working"
	}
	if time.Since(m.avStart) < 2500*time.Millisecond {
		return "waking"
	}
	if !m.st.OK {
		return "connecting"
	}
	return "idle"
}

func (m *model) botAvatar() *Avatar {
	id, _ := m.core.avatarIDs()
	if id == "" {
		return nil
	}
	if m.avCache != nil && m.avCache.ID == id {
		return m.avCache
	}
	a, err := LoadAvatar(id)
	if err != nil {
		return nil
	}
	m.avCache = a
	return a
}

// avatarBadge: la carita, el nombre y lo que está haciendo.
func (m *model) avatarBadge() string {
	a := m.botAvatar()
	if a == nil {
		return ""
	}
	st := m.avState()
	f := avFaces[st]
	face := f[(m.avFrame/2)%len(f)]
	return m.mark("chat:avatar:", sBot.Render(face)+" "+truncate(a.Name, 14)+sDim.Render(" · "+avatarStateLabel[st]))
}

// avatarPanel: el clip del estado en medios bloques (con /avatar grande).
func (m *model) avatarPanel() string {
	a := m.botAvatar()
	if a == nil || !m.avBig {
		return ""
	}
	frames := avatarFrames(a, m.avState())
	if len(frames) == 0 {
		return ""
	}
	return frames[m.avFrame%len(frames)]
}

var avFrameCache sync.Map // id|estado → []string

// avatarFrames convierte el clip de un estado en fotogramas de texto.
func avatarFrames(a *Avatar, state string) []string {
	clip := a.Clip(state, false)
	key := a.ID + "|" + clip + "|" + a.Still
	if v, ok := avFrameCache.Load(key); ok {
		return v.([]string)
	}
	var imgs []image.Image
	if clip != "" {
		p, err := AvatarFile(a.ID, clip)
		if err == nil {
			imgs = clipImages(p, 16)
		}
	}
	if len(imgs) == 0 && a.Still != "" {
		if p, err := AvatarFile(a.ID, a.Still); err == nil {
			if b, err := os.ReadFile(p); err == nil {
				if im, err := decodeImage(b); err == nil {
					imgs = []image.Image{im}
				}
			}
		}
	}
	out := make([]string, 0, len(imgs))
	for _, im := range imgs {
		out = append(out, halfBlocks(im, avCols, avRows*2))
	}
	avFrameCache.Store(key, out)
	return out
}

// clipImages saca hasta n fotogramas de un GIF o (con ffmpeg) de un vídeo.
func clipImages(p string, n int) []image.Image { return clipImagesSize(p, n, 32) }

// clipImagesSize: como clipImages, con fotogramas de side×side (vídeos).
func clipImagesSize(p string, n, side int) []image.Image {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	if bytes.HasPrefix(b, []byte("GIF8")) {
		g, err := gif.DecodeAll(bytes.NewReader(b))
		if err != nil || len(g.Image) == 0 {
			return nil
		}
		canvas := image.NewRGBA(image.Rect(0, 0, g.Config.Width, g.Config.Height))
		step := max(1, len(g.Image)/n)
		var out []image.Image
		for i, fr := range g.Image {
			draw.Draw(canvas, fr.Bounds(), fr, fr.Bounds().Min, draw.Over)
			if i%step == 0 {
				c := image.NewRGBA(canvas.Bounds())
				copy(c.Pix, canvas.Pix)
				out = append(out, c)
			}
		}
		return out
	}
	ff := ffmpegPath()
	if ff == "" {
		if im, err := decodeImage(b); err == nil { // WebP fijo u otra imagen
			return []image.Image{im}
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := ffmpegCommand(ctx, ff, "-loglevel", "error", "-i", p, "-vf", fmt.Sprintf("fps=6,scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d", side, side, side, side),
		"-frames:v", fmt.Sprint(n), "-f", "rawvideo", "-pix_fmt", "rgba", "-")
	raw, err := cmd.Output()
	if err != nil {
		return nil
	}
	var out []image.Image
	fs := side * side * 4
	for off := 0; off+fs <= len(raw); off += fs {
		im := image.NewRGBA(image.Rect(0, 0, side, side))
		copy(im.Pix, raw[off:off+fs])
		out = append(out, im)
	}
	return out
}

// halfBlocks dibuja una imagen en w columnas × h/2 filas con «▀».
func halfBlocks(im image.Image, w, h int) string {
	sq := squareBase(im, max(w, h))
	px := func(x, y int) color.RGBA {
		return sq.RGBAAt(x*sq.Bounds().Dx()/w, y*sq.Bounds().Dy()/h)
	}
	hex := func(c color.RGBA) lipgloss.Color { return lipgloss.Color(fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)) }
	var sb strings.Builder
	for y := 0; y < h; y += 2 {
		if y > 0 {
			sb.WriteByte('\n')
		}
		for x := 0; x < w; x++ {
			sb.WriteString(lipgloss.NewStyle().Foreground(hex(px(x, y))).Background(hex(px(x, y+1))).Render("▀"))
		}
	}
	return sb.String()
}

func avTick() tea.Cmd {
	return tea.Tick(180*time.Millisecond, func(t time.Time) tea.Msg { return avTickMsg(t) })
}

// ---------- /avatar ----------

const avatarHelp = "/avatar: lista · /avatar opciones RUTA_IMAGEN|- [petición] (4 opciones, nada cambia hasta elegir) · /avatar elegir N [nombre] · /avatar piezas ID · /avatar reintentar ID [pieza] · /avatar completar ID (clips para editar vídeo) · /avatar crear RUTA_IMAGEN [nombre] [ia] [estilo TEXTO] · /avatar importar RUTA(.zip/carpeta) · /avatar usar ID [ia|yo] · /avatar quitar [ia|yo] · /avatar exportar ID · /avatar 3d ID [rehacer] · /avatar borrar ID · /avatar grande"

// splitArgs separa por espacios respetando "comillas".
func splitArgs(s string) []string {
	var out []string
	var cur strings.Builder
	q := rune(0)
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		switch {
		case q != 0 && r == q:
			q = 0
		case q == 0 && (r == '"' || r == '\''):
			q = r
		case q == 0 && (r == ' ' || r == '\t'):
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") || p == "~" {
		h, _ := os.UserHomeDir()
		return filepath.Join(h, strings.TrimPrefix(p, "~"))
	}
	return p
}

func (m *model) avatarCommand(rest string) tea.Cmd {
	f := splitArgs(rest)
	if len(f) == 0 {
		l := ListAvatars()
		if len(l) == 0 {
			m.setFlash("Aún no tienes avatares. " + avatarHelp)
			return nil
		}
		bot, user := m.core.avatarIDs()
		var lines []string
		for _, a := range l {
			tag := ""
			if a.ID == bot {
				tag += " [IA]"
			}
			if a.ID == user {
				tag += " [tú]"
			}
			lines = append(lines, fmt.Sprintf("%s (%s)%s · %d estados · %s", a.ID, a.Name, tag, len(a.States), a.Source))
		}
		m.setFlash(strings.Join(lines, "\n") + "\n" + avatarHelp)
		return nil
	}
	sub, args := strings.ToLower(f[0]), f[1:]
	who := func(def string) string {
		for _, a := range args {
			switch strings.ToLower(a) {
			case "yo", "mi", "mío", "usuario", "user":
				return "user"
			case "ia", "bot", "asistente":
				return "bot"
			}
		}
		return def
	}
	need := func(what string) bool {
		if len(args) == 0 {
			m.setFlash("Falta " + what + ". " + avatarHelp)
			return false
		}
		return true
	}
	c := m.core
	switch sub {
	case "crear", "create", "nuevo":
		if !need("la ruta de la imagen") {
			return nil
		}
		o := AvatarCreateOpts{}
		var name []string
		for i := 1; i < len(args); i++ {
			switch strings.ToLower(args[i]) {
			case "ia", "--ia", "ai":
				o.AI = true
			case "gif", "mp4":
				o.Format = strings.ToLower(args[i])
			case "estilo", "--estilo":
				if i+1 < len(args) {
					o.Style = strings.Join(args[i+1:], " ")
					o.AI = true
					i = len(args)
				}
			default:
				name = append(name, args[i])
			}
		}
		p := expandHome(args[0])
		o.Name = strings.Join(name, " ")
		if o.Name == "" {
			o.Name = strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
		}
		if o.AI {
			m.setFlash("Creando el avatar: la IA dibuja las poses y luego se animan… (puede tardar minutos)")
		} else {
			m.setFlash("Animando la imagen en local (sin IA)…")
		}
		return func() tea.Msg {
			b, err := os.ReadFile(p)
			if err != nil {
				return avatarDoneMsg{err: err}
			}
			a, notes, err := c.CreateAvatarFromImage(context.Background(), b, o)
			if err != nil {
				return avatarDoneMsg{err: err}
			}
			if bot, _ := c.avatarIDs(); bot == "" {
				_ = c.UseAvatar(a.ID, "bot")
			}
			t := fmt.Sprintf("Avatar «%s» creado (%s). Úsalo con /avatar usar %s", a.Name, a.ID, a.ID)
			if len(notes) > 0 {
				t += " · " + strings.Join(notes, " · ")
			}
			return avatarDoneMsg{text: t}
		}
	case "importar", "import":
		if !need("la ruta del .zip, la carpeta o el archivo") {
			return nil
		}
		p := expandHome(args[0])
		name := strings.Join(args[1:], " ")
		m.setFlash("Importando " + p + "…")
		return func() tea.Msg {
			l, err := ImportAvatarPath(p, name)
			if err != nil {
				return avatarDoneMsg{err: err}
			}
			if bot, _ := c.avatarIDs(); bot == "" && len(l) > 0 {
				_ = c.UseAvatar(l[0].ID, "bot")
			}
			var ids []string
			for _, a := range l {
				ids = append(ids, a.ID)
			}
			return avatarDoneMsg{text: "Importado: " + strings.Join(ids, ", ") + " · /avatar usar ID"}
		}
	case "usar", "use":
		if !need("el ID del avatar") {
			return nil
		}
		w := who("bot")
		if err := c.UseAvatar(args[0], w); err != nil {
			m.setFlash(err.Error())
			return nil
		}
		m.avCache, m.avStart = nil, time.Now()
		if w == "bot" {
			m.setFlash("La IA usa ahora el avatar " + args[0])
		} else {
			m.setFlash("Tu avatar es ahora " + args[0])
		}
		return m.avTickCmd()
	case "quitar", "none", "ninguno":
		w := who("bot")
		_ = c.UseAvatar("", w)
		m.avCache = nil
		m.setFlash("Avatar quitado")
	case "exportar", "export":
		if !need("el ID del avatar") {
			return nil
		}
		n, err := ExportAvatar(args[0])
		if err != nil {
			m.setFlash(err.Error())
		} else {
			m.setFlash("Exportado en formato Muse: " + filepath.Join(filesDir(), n))
		}
	case "3d", "glb", "modelo":
		if !need("el ID del avatar") {
			return nil
		}
		rebuild := len(args) > 1 && (strings.EqualFold(args[1], "rehacer") || strings.EqualFold(args[1], "rebuild"))
		n, err := AvatarModel3D(args[0], rebuild, true)
		if err != nil {
			m.setFlash(err.Error())
		} else {
			m.setFlash("Modelo 3D (GLB con textura): " + filepath.Join(filesDir(), n))
		}
	case "opciones", "candidatas", "options":
		// Referencia (o «-» sin imagen) y petición tal cual: 4 candidatas.
		if !need("la ruta de la imagen (o - sin imagen) y la petición") {
			return nil
		}
		var ref []byte
		if args[0] != "-" {
			b, err := os.ReadFile(expandHome(args[0]))
			if err != nil {
				m.setFlash(err.Error())
				return nil
			}
			ref = b
		}
		// La petición, tal cual la escribió (sin partirla por espacios).
		prompt := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rest), f[0]))
		prompt = strings.TrimSpace(strings.TrimPrefix(prompt, args[0]))
		prompt = strings.Trim(prompt, "\"")
		if prompt == "" {
			m.setFlash("Preparando 4 encuadres de la imagen en tu equipo…")
		} else {
			m.setFlash("Dibujando 4 opciones (" + c.iaMotor("imagen") + ")… puede tardar unos minutos")
		}
		return func() tea.Msg {
			set, err := c.AvatarCandidates(context.Background(), ref, prompt, nil)
			if err != nil {
				return avatarDoneMsg{err: err}
			}
			lines := []string{"Opciones (" + set.Via + "). Nada cambia hasta que elijas con /avatar elegir N [nombre]:"}
			for i := range set.Files {
				p, _ := CandidateFile(set.ID, i+1)
				lines = append(lines, fmt.Sprintf("  %d. %s · %s", i+1, set.Labels[i], p))
			}
			lines = append(lines, set.Notes...)
			return avatarDoneMsg{text: strings.Join(lines, "\n"), cands: set.ID}
		}
	case "elegir", "choose", "usar-opcion":
		if !need("el número de la opción") {
			return nil
		}
		n, err := strconv.Atoi(args[0])
		if err != nil || m.avCands == "" {
			m.setFlash("Primero pide opciones con /avatar opciones; luego /avatar elegir 1..4")
			return nil
		}
		a, err := c.ChooseCandidate(m.avCands, n, AvatarCreateOpts{Name: strings.Join(args[1:], " ")})
		if err != nil {
			m.setFlash(err.Error())
			return nil
		}
		m.avCands = ""
		if bot, _ := c.avatarIDs(); bot == "" {
			_ = c.UseAvatar(a.ID, "bot")
		}
		m.avCache = nil
		m.setFlash(fmt.Sprintf("Elegida la opción %d: avatar «%s» (%s). Ya se puede usar; el resto se genera en segundo plano (/avatar piezas %s)", n, a.Name, a.ID, a.ID))
		return m.avTickCmd()
	case "piezas", "pieces", "estado":
		if !need("el ID del avatar") {
			return nil
		}
		a, err := LoadAvatar(args[0])
		if err != nil {
			m.setFlash(err.Error())
			return nil
		}
		m.setFlash(piecesText(a))
	case "reintentar", "retry", "repetir":
		if !need("el ID del avatar") {
			return nil
		}
		piece := ""
		if len(args) > 1 {
			piece = args[1]
		}
		if err := c.RetryPiece(args[0], piece); err != nil {
			m.setFlash(err.Error())
		} else if piece == "" {
			m.setFlash("Reintentando las piezas fallidas en segundo plano")
		} else {
			m.setFlash("Repitiendo " + piece + " en segundo plano")
		}
	case "completar", "complete":
		if !need("el ID del avatar") {
			return nil
		}
		if err := c.CompleteForEditing(args[0]); err != nil {
			m.setFlash(err.Error())
		} else {
			m.setFlash("Generando los clips para editar vídeo (croma y con transparencia) en segundo plano")
		}
	case "borrar", "delete":
		if !need("el ID del avatar") {
			return nil
		}
		if err := DeleteAvatar(args[0]); err != nil {
			m.setFlash(err.Error())
			return nil
		}
		bot, user := c.avatarIDs()
		if bot == args[0] {
			_ = c.UseAvatar("", "bot")
		}
		if user == args[0] {
			_ = c.UseAvatar("", "user")
		}
		m.avCache = nil
		m.setFlash("Avatar " + args[0] + " borrado")
	case "grande", "big", "ver":
		m.avBig = !m.avBig
		if m.avBig {
			if m.botAvatar() == nil {
				m.avBig = false
				m.setFlash("Primero elige un avatar: /avatar usar ID")
				return nil
			}
			m.setFlash("Avatar grande activado (/avatar grande para quitarlo)")
			return m.avTickCmd()
		}
		m.setFlash("Avatar grande desactivado")
	default:
		m.setFlash(avatarHelp)
	}
	return nil
}

// avTickCmd arranca el reloj rápido de la animación si hace falta.
func (m *model) avTickCmd() tea.Cmd {
	if m.avTicking || m.botAvatar() == nil {
		return nil
	}
	m.avTicking = true
	return avTick()
}

func (m *model) onAvTick() tea.Cmd {
	m.avFrame++
	if m.botAvatar() == nil {
		m.avTicking = false
		return nil
	}
	return avTick()
}
