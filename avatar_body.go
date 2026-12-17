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

// bodyWarp deforma src en dst según bp. Toma cada punto de dst del sitio de
// src del que viene; fuera del personaje y en los bordes no se mueve nada.
func bodyWarp(dst, src *image.RGBA, f *FaceMarks, bp bodyPose) {
	if bp == (bodyPose{}) {
		copy(dst.Pix, src.Pix)
		return
	}
	n := float64(src.Bounds().Dx())
	hx, hy, d, ny, sy := bodyGeom(f)
	cosT, sinT := math.Cos(bp.tilt), math.Sin(bp.tilt)
	w := int(n)
	for y := 0; y < w; y++ {
		v := (float64(y) + .5) / n
		edgeY := smoothstep(.02, .1, v) * smoothstep(.02, .1, 1-v)
		body := smoothstep(1, sy, v)                            // del borde de abajo a los hombros
		chest := smoothstep(1, sy+d, v) * smoothstep(hy, sy, v) // la zona del pecho
		for x := 0; x < w; x++ {
			u := (float64(x) + .5) / n
			e := edgeY * smoothstep(.02, .1, u) * smoothstep(.02, .1, 1-u)
			var dx, dy float64
			if e > 0 {
				wx := smoothstep(3.4*d, 2.2*d, math.Abs(u-hx)) // ancho del cuerpo
				// Respirar: pecho y cabeza suben y el pecho se ensancha.
				dy -= bodyBreath * bp.breath * body * wx
				dx += bodyChest * bp.breath * (u - hx) * chest * wx
				// Hombros que se mecen (y la cabeza con ellos).
				dx += bodySway * bp.sway * body * wx
				// Cabeza: asiente y se inclina alrededor del cuello.
				hd := math.Hypot(u-hx, (v-hy)*.85)
				wh := smoothstep(1.9*d, 1.05*d, hd) * smoothstep(ny+.5*d, ny-.1*d, v)
				if wh > 0 {
					px, py := u-hx, v-ny
					dx += wh * (px*cosT - py*sinT - px)
					dy += wh * (px*sinT + py*cosT - py + bodyNod*d*bp.nod)
				}
				dx, dy = dx*e, dy*e
			}
			r, g, b, a := pmSample(src, (u-dx)*n-.5, (v-dy)*n-.5)
			setPM(dst, x, y, r, g, b, a)
		}
	}
}
