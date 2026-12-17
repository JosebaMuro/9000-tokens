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
// cuerpo. No cambia entre fotogramas, así que se calcula una vez por clip y
// cada fotograma solo combina los pesos (en el móvil, calcularlo en cada
// fotograma dejaba la CPU al máximo el doble de tiempo).
type bodyField struct {
	n          int
	d          float64
	idx        []int32   // puntos que se mueven (el resto se copia tal cual)
	up, wide   []float32 // respirar: subir y ensanchar el pecho
	sway, head []float32 // mecerse y peso de la cabeza
	px, py     []float32 // posición respecto al cuello
}

func newBodyField(n int, f *FaceMarks) *bodyField {
	hx, hy, d, ny, sy := bodyGeom(f)
	bf := &bodyField{n: n, d: d}
	fn := float64(n)
	for y := 0; y < n; y++ {
		v := (float64(y) + .5) / fn
		edgeY := smoothstep(.02, .1, v) * smoothstep(.02, .1, 1-v)
		if edgeY <= 0 {
			continue
		}
		body := smoothstep(1, sy, v)                            // del borde de abajo a los hombros
		chest := smoothstep(1, sy+d, v) * smoothstep(hy, sy, v) // la zona del pecho
		hv := smoothstep(ny+.5*d, ny-.1*d, v)
		for x := 0; x < n; x++ {
			u := (float64(x) + .5) / fn
			e := edgeY * smoothstep(.02, .1, u) * smoothstep(.02, .1, 1-u)
			if e <= 0 {
				continue
			}
			wx := smoothstep(3.4*d, 2.2*d, math.Abs(u-hx)) // ancho del cuerpo
			wh := 0.0
			if hv > 0 {
				wh = smoothstep(1.9*d, 1.05*d, math.Hypot(u-hx, (v-hy)*.85)) * hv
			}
			if wx <= 0 && wh <= 0 {
				continue
			}
			bf.idx = append(bf.idx, int32(y*n+x))
			bf.up = append(bf.up, float32(bodyBreath*body*wx*e))
			bf.wide = append(bf.wide, float32(bodyChest*(u-hx)*chest*wx*e))
			bf.sway = append(bf.sway, float32(bodySway*body*wx*e))
			bf.head = append(bf.head, float32(wh*e))
			bf.px = append(bf.px, float32(u-hx))
			bf.py = append(bf.py, float32(v-ny))
		}
	}
	return bf
}

// bodyWarp deforma src en dst según bp. Toma cada punto de dst del sitio de
// src del que viene; fuera del personaje y en los bordes no se mueve nada.
func bodyWarp(dst, src *image.RGBA, f *FaceMarks, bp bodyPose) {
	newBodyField(src.Bounds().Dx(), f).warp(dst, src, bp)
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
	for k, id := range bf.idx {
		x, y := int(id)%n, int(id)/n
		px, py, wh := float64(bf.px[k]), float64(bf.py[k]), float64(bf.head[k])
		// Respirar (sube y se ensancha), mecerse, y la cabeza asiente y se
		// inclina alrededor del cuello.
		dx := float64(bf.wide[k])*bp.breath + float64(bf.sway[k])*bp.sway + wh*(px*cosT-py*sinT-px)
		dy := -float64(bf.up[k])*bp.breath + wh*(px*sinT+py*cosT-py+nod)
		u, v := (float64(x)+.5)/fn, (float64(y)+.5)/fn
		fx, fy := (u-dx)*fn-.5, (v-dy)*fn-.5
		x0, y0 := int(math.Floor(fx)), int(math.Floor(fy))
		if x0 < 0 || y0 < 0 || x0+1 >= n || y0+1 >= n {
			r, g, b, a := pmSample(src, fx, fy)
			setPM(dst, x, y, r, g, b, a)
			continue
		}
		// Muestreo bilineal directo (lo normal: el punto cae dentro).
		ax, ay := fx-float64(x0), fy-float64(y0)
		w00, w10, w01, w11 := (1-ax)*(1-ay), ax*(1-ay), (1-ax)*ay, ax*ay
		i0 := y0*src.Stride + x0*4
		i1 := i0 + src.Stride
		sp, o := src.Pix, y*dst.Stride+x*4
		for c := 0; c < 4; c++ {
			dst.Pix[o+c] = uint8(float64(sp[i0+c])*w00 + float64(sp[i0+4+c])*w10 + float64(sp[i1+c])*w01 + float64(sp[i1+4+c])*w11 + .5)
		}
	}
}
