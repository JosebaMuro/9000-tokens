package main

import (
	"image"
	"math"
)

// Cuerpo vivo (Joseba, 2026-12-17): además de ojos y boca, el cuerpo respira,
// la cabeza asiente o se inclina y los hombros se mecen un poco. Es una
// deformación suave de la propia imagen alrededor del personaje: los bordes
// del encuadre no se mueven nunca (ni zoom, ni giros de cámara, ni
// desplazamientos) y no se añade nada que no esté en la imagen.

// bodyPose: cuánto respira (−1…1), asiente (+ baja la cabeza, − la levanta),
// inclina la cabeza (radianes) y mece los hombros (−1…1) en un instante.
type bodyPose struct {
	breath, nod, tilt, sway float64
}

const (
	bodyBreath = .008 // subida del pecho y la cabeza al respirar (fracción del lado)
	bodyChest  = .012 // el pecho se ensancha un poco al inspirar
	bodyNod    = .14  // asentir, en distancias entre ojos
	bodySway   = .010 // vaivén de hombros (fracción del lado)
)

func wave(t, dur, k, ph float64) float64 { return math.Sin(2*math.Pi*k*t/dur + ph) }

// bodyAt: cómo se mueve el cuerpo en cada estado de Muse.
func bodyAt(state string, t, dur float64) bodyPose {
	switch state {
	case "waking":
		// Levanta la cabeza al despertar y respira hondo.
		return bodyPose{breath: .8 * wave(t, dur, 1, -math.Pi/2), nod: .9 * (1 - smoothstep(.1, 1.3, t))}
	case "idle":
		return bodyPose{breath: wave(t, dur, 1, 0), tilt: .012 * wave(t, dur, 1, 1)}
	case "working":
		return bodyPose{breath: .6 * wave(t, dur, 2, 0), tilt: .035 * wave(t, dur, 1, 0), nod: .15 * wave(t, dur, 2, .5)}
	case "waiting_for_subagents":
		return bodyPose{breath: .8 * wave(t, dur, 1, 0), tilt: .02 * wave(t, dur, 1, 2)}
	case "making_something":
		return bodyPose{breath: .6 * wave(t, dur, 2, 0), nod: .35 + .2*wave(t, dur, 4, 0), sway: .25 * wave(t, dur, 1, 0)}
	case "milestone_level_up":
		return bodyPose{breath: 1.4 * wave(t, dur, 2, 0), nod: -.6 * (1 - smoothstep(1.2, 2.2, t)), sway: .7 * wave(t, dur, 2, 0)}
	}
	return bodyPose{breath: wave(t, dur, 1, 0)}
}

// customBody: lo mismo para los estados propios, según su movimiento.
func customBody(motion string, t, dur float64) bodyPose {
	switch motion {
	case "alegria":
		return bodyPose{breath: wave(t, dur, 2, 0), sway: .6 * wave(t, dur, 2, 0), tilt: .02 * wave(t, dur, 2, 1)}
	case "tristeza":
		return bodyPose{breath: .6 * wave(t, dur, 1, 0), nod: .8, tilt: -.02}
	case "enfado":
		return bodyPose{breath: 1.5 * wave(t, dur, 3, 0)}
	case "sorpresa":
		return bodyPose{breath: 1.2 * smoothstep(0, .25, t) * (1 - smoothstep(dur-.6, dur, t)), nod: -.7 * smoothstep(0, .2, t) * (1 - smoothstep(dur-.6, dur, t))}
	case "calma":
		return bodyPose{breath: 1.2 * wave(t, dur, 1, 0)}
	case "amor":
		return bodyPose{breath: .7 * wave(t, dur, 1, 0), tilt: .04, nod: .15}
	case "miedo":
		return bodyPose{breath: .9 * wave(t, dur, 4, 0), tilt: .008 * wave(t, dur, 15, 0), nod: .3}
	case "orgullo":
		return bodyPose{breath: 1.1 * wave(t, dur, 1, 0), nod: -.45}
	case "cansancio":
		return bodyPose{breath: .9 * wave(t, dur, 1, 0), nod: .5 + .35*wave(t, dur, 1, -math.Pi/2), tilt: .03}
	case "fiesta":
		return bodyPose{breath: wave(t, dur, 2, 0), sway: wave(t, dur, 1, 0), tilt: .04 * wave(t, dur, 1, 0), nod: .2 * wave(t, dur, 4, 0)}
	case "pensativo":
		return bodyPose{breath: .7 * wave(t, dur, 1, 0), tilt: .05, nod: -.15}
	}
	return bodyPose{breath: wave(t, dur, 1, 0)}
}

// bodyGeom: dónde están la cabeza, el cuello y los hombros (fracciones del
// lado). Sin cara marcada se supone un retrato centrado.
func bodyGeom(f *FaceMarks) (hx, hy, d, ny, sy float64) {
	ex, ey, my := .5, .4, .52
	d = .2
	if f.valid() {
		ex, ey, my, d = (f.LX+f.RX)/2, (f.LY+f.RY)/2, f.MY, f.iod()
	}
	hx, hy = ex, (ey+my)/2
	chin := my + .55*d
	// En los primeros planos los hombros quedan fuera: el cuerpo que respira
	// empieza un poco antes del borde de abajo.
	return hx, hy, d, chin + .2*d, math.Min(chin+.6*d, .88)
}

// bodyField guarda, para cada punto, cuánto le afecta cada movimiento del
// cuerpo, la silueta del personaje y el fondo sin él. No cambia entre
// fotogramas, así que se calcula una vez por clip y cada fotograma solo
// combina los pesos (en el móvil, calcularlo en cada fotograma dejaba la CPU
// al máximo el doble de tiempo).
//
// Joseba (2026-12-17): «la respiración parece que estén estirando la imagen».
// Ahora solo se mueve el personaje (su silueta, avatar_mask.go) sobre el fondo
// quieto, y al respirar suben los hombros y el pecho como un bloque: la
// cabeza los acompaña algo menos y de cintura para abajo no se mueve nada.
type bodyField struct {
	n          int
	d          float64
	idx        []int32   // puntos que se mueven (el resto se copia tal cual)
	up, wide   []float32 // respirar: subir y ensanchar el pecho
	sway, head []float32 // mecerse y peso de la cabeza
	px, py     []float32 // posición respecto al cuello
	mask       []float32 // cuánto es personaje cada punto (n×n)
	plate      *image.RGBA
}

func newBodyField(n int, f *FaceMarks) *bodyField {
	hx, hy, d, ny, sy := bodyGeom(f)
	bf := &bodyField{n: n, d: d}
	fn := float64(n)
	// Hasta dónde llega la respiración por abajo: el pecho y el vientre; las
	// piernas y lo que esté más abajo se quedan quietos.
	low := math.Min(1.02, sy+2.6*d)
	for y := 0; y < n; y++ {
		v := (float64(y) + .5) / fn
		edgeY := smoothstep(.02, .1, v) * smoothstep(.02, .1, 1-v)
		if edgeY <= 0 {
			continue
		}
		lift := smoothstep(low, sy, v)                               // 0 abajo, 1 de los hombros para arriba
		chest := smoothstep(low, sy+.4*d, v) * smoothstep(hy, sy, v) // la zona del pecho
		hv := smoothstep(ny+.5*d, ny-.1*d, v)                        // por encima del cuello: cabeza
		for x := 0; x < n; x++ {
			u := (float64(x) + .5) / fn
			e := edgeY * smoothstep(.02, .1, u) * smoothstep(.02, .1, 1-u)
			if e <= 0 || lift <= 0 {
				continue
			}
			// Por encima del cuello todo es cabeza (pelo y adornos incluidos).
			wh := hv * smoothstep(3.6*d, 2.6*d, math.Abs(u-hx))
			up := lift * (1 - .4*wh) // la cabeza sube algo menos que los hombros
			bf.idx = append(bf.idx, int32(y*n+x))
			bf.up = append(bf.up, float32(bodyBreath*up*e))
			bf.wide = append(bf.wide, float32(bodyChest*(u-hx)*chest*(1-wh)*e))
			bf.sway = append(bf.sway, float32(bodySway*lift*e))
			bf.head = append(bf.head, float32(wh*e))
			bf.px = append(bf.px, float32(u-hx))
			bf.py = append(bf.py, float32(v-ny))
		}
	}
	return bf
}

// newBodyFieldFor: el campo más la silueta y el fondo de esta imagen.
func newBodyFieldFor(img *image.RGBA, f *FaceMarks) *bodyField {
	bf := newBodyField(img.Bounds().Dx(), f)
	bf.mask = figureMask(img, f)
	bf.plate = backPlate(img, bf.mask)
	return bf
}

// bodyWarp deforma src en dst según bp: el personaje se mueve y el fondo no.
func bodyWarp(dst, src *image.RGBA, f *FaceMarks, bp bodyPose) {
	newBodyFieldFor(src, f).warp(dst, src, bp)
}

func (bf *bodyField) warp(dst, src *image.RGBA, bp bodyPose) {
	copy(dst.Pix, src.Pix)
	if bp == (bodyPose{}) {
		return
	}
	n := bf.n
	fn := float64(n)
	cosT, sinT := math.Cos(bp.tilt), math.Sin(bp.tilt)
	nod := bodyNod * bf.d * bp.nod
	m, pl := bf.mask, bf.plate
	for k, id := range bf.idx {
		x, y := int(id)%n, int(id)/n
		px, py, wh := float64(bf.px[k]), float64(bf.py[k]), float64(bf.head[k])
		// Respirar (sube y se ensancha), mecerse, y la cabeza asiente y se
		// inclina alrededor del cuello.
		dx := float64(bf.wide[k])*bp.breath + float64(bf.sway[k])*bp.sway + wh*(px*cosT-py*sinT-px)
		dy := -float64(bf.up[k])*bp.breath + wh*(px*sinT+py*cosT-py+nod)
		fx, fy := (float64(x)+.5-dx*fn)-.5, (float64(y)+.5-dy*fn)-.5
		o := y*dst.Stride + x*4
		if m == nil {
			r, g, b, a := pmSample(src, fx, fy)
			setPM(dst, x, y, r, g, b, a)
			continue
		}
		// Personaje movido sobre el fondo quieto:
		//   salida = P·m movido + fondo·(1 − m movido) + (1 − m)·(src − fondo)
		// (el último término deja la imagen idéntica donde no hay movimiento).
		x0, y0 := int(math.Floor(fx)), int(math.Floor(fy))
		ax, ay := fx-float64(x0), fy-float64(y0)
		var acc [4]float64
		wm := 0.0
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
			wm += w * mv
		}
		m0 := float64(m[y*n+x])
		if wm == 0 && m0 == 0 {
			continue // fondo puro: no cambia
		}
		for c := 0; c < 4; c++ {
			p, s := float64(pl.Pix[o+c]), float64(src.Pix[o+c])
			v := acc[c] + p*(1-wm) + (1-m0)*(s-p)
			dst.Pix[o+c] = uint8(math.Max(0, math.Min(255, v+.5)))
		}
	}
}
