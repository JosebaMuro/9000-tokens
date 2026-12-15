package main

// Escenas, situaciones, estados de ánimo y sentimientos propios de un avatar,
// además de los siete estados fijos de Muse. Cada uno tiene una descripción
// (lo que el usuario quiere ver), un movimiento y, si se pide, una pose
// dibujada por la IA a partir de esa descripción. Se animan en local, igual
// que los estados de Muse. La app los reproduce cuando la conversación
// menciona alguna de sus palabras clave.

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type CustomState struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"` // animo, sentimiento, situacion, escena
	Description string `json:"description,omitempty"`
	// Action: la acción que tiene que representar (prompt para la IA y para
	// elegir el movimiento), p. ej. «saluda con la mano mientras sonríe».
	Action   string   `json:"action,omitempty"`
	Motion   string   `json:"motion"`             // clave de customMotions
	Triggers []string `json:"triggers,omitempty"` // palabras que lo activan en el chat
	Clip     string   `json:"clip,omitempty"`
	Pose     string   `json:"pose,omitempty"` // imagen dibujada por la IA (poses/<id>.png)
}

// CustomStateSpec es lo que pide el usuario al crear o rehacer uno.
type CustomStateSpec struct {
	ID          string // vacío = nuevo
	Name        string
	Kind        string
	Description string
	Action      string // al rehacer, "" = se queda la de antes
	Motion      string // vacío o "auto" = elegido por la descripción
	Triggers    []string
}

var customKinds = map[string]string{"animo": "Estado de ánimo", "sentimiento": "Sentimiento", "situacion": "Situación", "escena": "Escena"}

var customIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,40}$`)

func validCustomID(id string) bool { return customIDRe.MatchString(id) }

// custom devuelve el estado propio con ese nombre de estado («x-<id>»).
func (a *Avatar) custom(state string) *CustomState {
	id, ok := strings.CutPrefix(state, "x-")
	if !ok {
		return nil
	}
	for i := range a.Custom {
		if a.Custom[i].ID == id {
			return &a.Custom[i]
		}
	}
	return nil
}

// ---------- Movimientos ----------

type customMotion struct {
	label string
	words []string // para elegirlo solo a partir de la descripción
	m     motion
}

func tint(d *image.RGBA, c color.RGBA, a float64) {
	for y := d.Rect.Min.Y; y < d.Rect.Max.Y; y++ {
		for x := d.Rect.Min.X; x < d.Rect.Max.X; x++ {
			blend(d, x, y, c, a)
		}
	}
}

// heart dibuja un corazón con la curva (x²+y²-1)³ - x²y³ <= 0.
func heart(d *image.RGBA, fx, fy, fr, alpha float64, c color.RGBA) {
	n := float64(d.Bounds().Dx())
	cx, cy, r := fx*n, fy*n, fr*n
	for y := int(cy - r*1.3); y <= int(cy+r*1.3); y++ {
		for x := int(cx - r*1.3); x <= int(cx+r*1.3); x++ {
			ux, uy := (float64(x)+.5-cx)/r, -(float64(y)+.5-cy)/r
			q := ux*ux + uy*uy - 1
			if q*q*q-ux*ux*uy*uy*uy <= 0 {
				blend(d, x, y, c, alpha)
			}
		}
	}
}

var customMotions = map[string]customMotion{
	"alegria": {"Alegría (bota y brilla)", []string{"feliz", "alegr", "content", "happy", "joy", "risa", "rie", "sonri", "smile", "diver", "fun", "ilusion", "entusias", "exito", "gan"}, motion{seconds: 2, pose: func(t float64) pose {
		b := math.Abs(math.Sin(2 * math.Pi * t))
		return pose{scale: 1 + .03*b, rot: .03 * math.Sin(2*math.Pi*t), dy: -.05 * b, alpha: 1}
	}, overlay: func(d *image.RGBA, t float64, _ color.RGBA) {
		for k := 0; k < 4; k++ {
			ph := math.Mod(t+float64(k)/4, 1)
			star(d, .2+.6*float64(k%2), .25+.12*float64(k/2), .04*(1-ph)+.01, 1-ph, color.RGBA{255, 214, 90, 255})
		}
	}}},
	"tristeza": {"Tristeza (se encoge, tono azul y lluvia)", []string{"trist", "sad", "pena", "llor", "cry", "melanc", "nostalg", "solo", "lonely", "decepc", "perd", "dolor", "duelo"}, motion{seconds: 4, pose: func(t float64) pose {
		s := math.Sin(2 * math.Pi * t)
		return pose{scale: .97 + .01*s, rot: -.03, dy: .03 + .01*s, alpha: 1}
	}, overlay: func(d *image.RGBA, t float64, _ color.RGBA) {
		tint(d, color.RGBA{40, 70, 140, 255}, .18)
		for k := 0; k < 14; k++ {
			x := math.Mod(float64(k)*.381966+.03, 1)
			y := math.Mod(t*1.6+float64(k)*.173, 1.1) - .1
			rect(d, x, y, .006, .05, color.RGBA{170, 200, 255, 255})
		}
	}}},
	"enfado": {"Enfado (tiembla, tono rojo)", []string{"enfad", "enoj", "ira", "rabia", "furi", "angry", "mad", "molest", "frustr", "odio", "hate"}, motion{seconds: 1.6, pose: func(t float64) pose {
		return pose{scale: 1.02, rot: .015 * math.Sin(14*math.Pi*t), dx: .012 * math.Sin(18*math.Pi*t), alpha: 1}
	}, overlay: func(d *image.RGBA, t float64, _ color.RGBA) {
		tint(d, color.RGBA{200, 30, 30, 255}, .12+.08*math.Abs(math.Sin(2*math.Pi*t)))
	}}},
	"sorpresa": {"Sorpresa (salto hacia delante)", []string{"sorpr", "surpr", "asombr", "wow", "increib", "impact", "shock", "inesper"}, motion{seconds: 2, pose: func(t float64) pose {
		k := 0.0
		if t < .3 {
			k = math.Sin(math.Pi * t / .3)
		}
		return pose{scale: 1 + .1*k, dy: -.03 * k, alpha: 1}
	}, overlay: func(d *image.RGBA, t float64, ac color.RGBA) {
		if t < .5 {
			ring(d, .5, .5, .25+.5*t, 1-2*t, color.RGBA{255, 255, 255, 255})
		}
	}}},
	"calma": {"Calma (respira lento, halo suave)", []string{"calm", "tranquil", "paz", "peace", "relaj", "relax", "seren", "medit", "zen", "descans"}, motion{seconds: 6, pose: func(t float64) pose {
		s := math.Sin(2 * math.Pi * t)
		return pose{scale: 1 + .015*s, dy: -.006 * s, alpha: 1}
	}, overlay: func(d *image.RGBA, t float64, _ color.RGBA) {
		ring(d, .5, .5, .44+.02*math.Sin(2*math.Pi*t), .35, color.RGBA{190, 230, 255, 255})
	}}},
	"amor": {"Amor (late y salen corazones)", []string{"amor", "love", "quier", "enamor", "cariñ", "carin", "ternur", "romant", "beso", "kiss", "gracias", "agradec"}, motion{seconds: 2, pose: func(t float64) pose {
		b := math.Max(0, math.Sin(4*math.Pi*t))
		return pose{scale: 1 + .035*b, alpha: 1}
	}, overlay: func(d *image.RGBA, t float64, _ color.RGBA) {
		for k := 0; k < 5; k++ {
			ph := math.Mod(t+float64(k)/5, 1)
			heart(d, .15+.7*math.Mod(float64(k)*.618, 1), .9-.8*ph, .045, 1-ph, color.RGBA{235, 60, 110, 255})
		}
	}}},
	"miedo": {"Miedo (tiembla y se oscurece)", []string{"miedo", "asust", "scared", "fear", "terror", "pánico", "panico", "nervi", "ansie", "anxi", "preocup", "worr"}, motion{seconds: 2, pose: func(t float64) pose {
		return pose{scale: .95, dx: .008 * math.Sin(30*math.Pi*t), dy: .02, alpha: 1}
	}, overlay: func(d *image.RGBA, t float64, _ color.RGBA) {
		tint(d, color.RGBA{10, 10, 30, 255}, .28)
	}}},
	"orgullo": {"Orgullo (se yergue, destello)", []string{"orgull", "proud", "logr", "victor", "campe", "valient", "brave", "confian", "segur"}, motion{seconds: 2.4, pose: func(t float64) pose {
		u := ease(math.Min(1, t/.4))
		return pose{scale: 1 + .05*u, dy: -.03 * u, rot: 0, alpha: 1}
	}, overlay: func(d *image.RGBA, t float64, _ color.RGBA) {
		star(d, .78, .2, .07*math.Abs(math.Sin(math.Pi*t)), 1, color.RGBA{255, 240, 160, 255})
	}}},
	"cansancio": {"Cansancio (se adormece)", []string{"cansa", "tired", "sueñ", "suen", "sleep", "dormi", "agota", "aburr", "bored", "noche"}, motion{seconds: 5, pose: func(t float64) pose {
		s := math.Sin(2 * math.Pi * t)
		return pose{scale: .98, rot: .05 + .03*s, dy: .03 + .015*s, alpha: 1}
	}, overlay: func(d *image.RGBA, t float64, _ color.RGBA) {
		tint(d, color.RGBA{20, 20, 40, 255}, .15)
		for k := 0; k < 3; k++ {
			ph := math.Mod(t+float64(k)/3, 1)
			disc(d, .72+.12*ph, .3-.2*ph, .012+.02*ph, 1-ph, color.RGBA{230, 230, 255, 255})
		}
	}}},
	"fiesta": {"Fiesta (baila con confeti)", []string{"fiesta", "party", "bail", "danc", "celebr", "cumple", "birthday", "music", "músic", "canta", "salt", "jump", "brind", "aplaud"}, motion{seconds: 2, pose: func(t float64) pose {
		return pose{scale: 1.02, rot: .08 * math.Sin(2*math.Pi*t), dx: .03 * math.Sin(2*math.Pi*t), dy: -.03 * math.Abs(math.Sin(4*math.Pi*t)), alpha: 1}
	}, overlay: motions["milestone_level_up"].overlay}},
	"pensativo": {"Pensativo (mira de lado)", []string{"pens", "reflex", "think", "duda", "doubt", "curios", "pregunt", "misteri", "intrig"}, motion{seconds: 4, pose: func(t float64) pose {
		s := math.Sin(2 * math.Pi * t)
		return pose{scale: 1, rot: .04 + .015*s, dx: .015 * s, alpha: 1}
	}, overlay: func(d *image.RGBA, t float64, ac color.RGBA) { bubbleDots(d, t, ac) }}},
	"escena": {"Escena (cámara lenta, acercamiento)", []string{"escena", "scene", "paisaje", "playa", "bosque", "ciudad", "espacio", "viaje", "lluvia", "nieve", "mar", "camin", "pase", "walk", "mira", "observ", "contempl"}, motion{seconds: 6, pose: func(t float64) pose {
		u := .5 - .5*math.Cos(2*math.Pi*t)
		return pose{scale: 1 + .08*u, dx: .03*u - .015, dy: -.02 * u, alpha: 1}
	}}},
}

// guessMotion elige el movimiento que mejor encaja con el texto.
func guessMotion(kind, text string) string {
	t := asciiFold(strings.ToLower(text))
	best, bestN := "", 0
	keys := make([]string, 0, len(customMotions))
	for k := range customMotions {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		n := 0
		for _, w := range customMotions[k].words {
			if strings.Contains(t, asciiFold(w)) {
				n++
			}
		}
		if n > bestN {
			best, bestN = k, n
		}
	}
	if best != "" {
		return best
	}
	if kind == "escena" || kind == "situacion" {
		return "escena"
	}
	return "calma"
}

// customPrompt: lo que se le pide a la IA para dibujar la pose.
func customPrompt(cs CustomState) string {
	what := cs.Description
	if what == "" {
		what = cs.Name
	}
	act := ""
	if a := strings.TrimSpace(cs.Action); a != "" {
		act = " The character is doing this action, make it clearly visible: " + a + "."
	}
	switch cs.Kind {
	case "escena":
		return "Same character, same art style and colors, shown in this scene: " + what + "." + act + " Character clearly visible and centered."
	case "situacion":
		return "Same character, same art style and colors, in this situation: " + what + "." + act + " Character centered, simple background."
	default:
		return "Same character, same art style and colors, clearly expressing this emotion: " + what + "." + act + " Expressive face, centered, plain simple background."
	}
}

func cleanTriggers(l []string, name string) []string {
	seen := map[string]bool{}
	var out []string
	for _, w := range append(l, name) {
		w = strings.ToLower(strings.TrimSpace(w))
		if w == "" || len([]rune(w)) < 3 || seen[w] || len(out) >= 20 {
			continue
		}
		seen[w] = true
		out = append(out, short(w, 40))
	}
	return out
}

// GenerateCustomState crea (o rehace) un estado propio del avatar id. Sin
// IA anima la imagen fija con el movimiento elegido; con o.AI la IA dibuja
// antes la pose a partir de la descripción.
func (c *Core) GenerateCustomState(ctx context.Context, id string, sp CustomStateSpec, o AvatarCreateOpts) (*CustomState, []string, error) {
	a, err := LoadAvatar(id)
	if err != nil {
		return nil, nil, err
	}
	var cs *CustomState
	if sp.ID != "" {
		if cs = a.custom("x-" + sp.ID); cs == nil {
			return nil, nil, fmt.Errorf("no existe el estado %s", sp.ID)
		}
	} else {
		if len(a.Custom) >= 40 {
			return nil, nil, errors.New("este avatar ya tiene 40 estados propios: borra alguno")
		}
		name := strings.TrimSpace(sp.Name)
		if name == "" {
			return nil, nil, errors.New("ponle un nombre (por ejemplo «Alegre» o «En la playa»)")
		}
		nid := strings.Trim(customIDSan.ReplaceAllString(strings.ToLower(asciiFold(name)), "-"), "-")
		if len(nid) > 30 {
			nid = strings.Trim(nid[:30], "-")
		}
		if nid == "" {
			nid = "estado"
		}
		base := nid
		for i := 2; a.custom("x-"+nid) != nil; i++ {
			nid = fmt.Sprintf("%s-%d", base, i)
		}
		a.Custom = append(a.Custom, CustomState{ID: nid})
		cs = &a.Custom[len(a.Custom)-1]
	}
	if n := strings.TrimSpace(sp.Name); n != "" {
		cs.Name = short(n, 60)
	}
	if _, ok := customKinds[sp.Kind]; ok {
		cs.Kind = sp.Kind
	} else if cs.Kind == "" {
		cs.Kind = "animo"
	}
	if sp.ID == "" || sp.Description != "" {
		cs.Description = short(strings.TrimSpace(sp.Description), 400)
	}
	if sp.ID == "" || sp.Action != "" {
		cs.Action = short(strings.TrimSpace(sp.Action), 600)
	}
	switch {
	case sp.Motion != "" && sp.Motion != "auto":
		if _, ok := customMotions[sp.Motion]; !ok {
			return nil, nil, fmt.Errorf("movimiento desconocido: %s", sp.Motion)
		}
		cs.Motion = sp.Motion
	case sp.Motion == "auto" || cs.Motion == "":
		cs.Motion = guessMotion(cs.Kind, cs.Name+" "+cs.Description+" "+cs.Action)
	}
	if sp.Triggers != nil || sp.ID == "" {
		cs.Triggers = cleanTriggers(sp.Triggers, cs.Name)
	}

	c.waitInstall(ctx, o.say)
	format, ff, size, fps, err := clipSetup(o.Format)
	if err != nil {
		return nil, nil, err
	}
	dir := filepath.Join(avatarsDir(), a.ID)
	var notes []string
	var src image.Image
	if o.AI {
		still, err := stillImage(a)
		if err != nil {
			return nil, nil, err
		}
		if err := c.ensureFreeLLMAPI(ctx, o.Progress); err != nil {
			return nil, nil, err
		}
		o.say("La IA está dibujando «" + cs.Name + "»…")
		srcPNG, _ := pngBytes(squareBase(still, 768))
		p, err := c.aiEditImage(ctx, srcPNG, customPrompt(*cs))
		if err != nil {
			if ctx.Err() != nil {
				return nil, nil, ctx.Err()
			}
			notes = append(notes, "Pose con IA: "+err.Error()+" (uso la imagen del avatar)")
		} else {
			rel := "poses/" + cs.ID + ".png"
			if err := os.MkdirAll(filepath.Join(dir, "poses"), 0o755); err == nil {
				if writePNG(filepath.Join(dir, filepath.FromSlash(rel)), squareBase(p, 720)) == nil {
					cs.Pose = rel
				}
			}
			src = p
		}
	} else if cs.Pose != "" {
		// Al rehacer sin IA se conserva la pose que ya dibujó la IA.
		if pp, err := AvatarFile(a.ID, cs.Pose); err == nil {
			if b, err := os.ReadFile(pp); err == nil {
				src, _ = decodeImage(b)
			}
		}
	}
	if src == nil {
		if src, err = stillImage(a); err != nil {
			return nil, nil, err
		}
	}
	o.say("Animando «" + cs.Name + "»…")
	base := squareBase(src, size)
	featherEdges(base)
	bg := borderColor(squareBase(src, 128))
	m := customMotions[cs.Motion].m
	face := a.Face
	if cs.Pose != "" || o.AI {
		face = detectFace(src)
	} else if !a.FaceChecked {
		ensureFace(a, src, false)
		face = a.Face
	}
	frames := renderMotion(base, m, size, fps, bg, color.RGBA{0x5b, 0x3f, 0xd6, 255}, face, func(t float64) (float64, float64) { return customExpression(cs.Motion, t, m.seconds) })
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	rel := "animations/x-" + cs.ID + "." + format
	if err := writeClipFile(dir, rel, format, ff, frames, fps); err != nil {
		return nil, nil, err
	}
	if cs.Clip != "" && cs.Clip != rel {
		if p, err := AvatarFile(a.ID, cs.Clip); err == nil {
			_ = os.Remove(p)
		}
	}
	cs.Clip = rel
	out := *cs
	return &out, notes, a.save()
}

var customIDSan = regexp.MustCompile(`[^a-z0-9]+`)

// RemoveCustomState borra un estado propio y sus archivos.
func RemoveCustomState(id, csid string) error {
	a, err := LoadAvatar(id)
	if err != nil {
		return err
	}
	for i, cs := range a.Custom {
		if cs.ID != csid {
			continue
		}
		for _, rel := range []string{cs.Clip, cs.Pose} {
			if rel == "" {
				continue
			}
			if p, err := AvatarFile(a.ID, rel); err == nil {
				_ = os.Remove(p)
			}
		}
		a.Custom = append(a.Custom[:i], a.Custom[i+1:]...)
		return a.save()
	}
	return fmt.Errorf("no existe el estado %s", csid)
}

// customMotionList: para la GUI (clave y nombre, en orden).
func customMotionList() []map[string]string {
	keys := make([]string, 0, len(customMotions))
	for k := range customMotions {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := []map[string]string{}
	for _, k := range keys {
		out = append(out, map[string]string{"id": k, "label": customMotions[k].label})
	}
	return out
}
