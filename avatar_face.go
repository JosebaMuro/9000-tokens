package main

// Cara del avatar: dónde están los ojos y la boca, para que parpadee y mueva
// los labios como los avatares de Muse. Se detecta en local, sin IA, con el
// detector de caras y pupilas de pigo (third_party/pigo); si no la encuentra
// (dibujos muy estilizados), se puede marcar a mano en el editor.
//
// Las coordenadas van en fracción del lado de la imagen cuadrada que usan
// las animaciones (squareBase), así sirven a cualquier tamaño.

import (
	"image"
	"math"

	"infinito/third_party/pigo"
)

type FaceMarks struct {
	LX     float64 `json:"lx"` // ojo izquierdo (en la imagen)
	LY     float64 `json:"ly"`
	RX     float64 `json:"rx"` // ojo derecho
	RY     float64 `json:"ry"`
	MX     float64 `json:"mx"` // centro de la boca
	MY     float64 `json:"my"`
	Source string  `json:"source"` // detectada, manual
}

func (f *FaceMarks) iod() float64 { return math.Hypot(f.RX-f.LX, f.RY-f.LY) }

func (f *FaceMarks) valid() bool {
	if f == nil {
		return false
	}
	for _, v := range []float64{f.LX, f.LY, f.RX, f.RY, f.MX, f.MY} {
		if math.IsNaN(v) || v < 0 || v > 1 {
			return false
		}
	}
	d := f.iod()
	return d > .03 && d < .8 && f.MY > math.Min(f.LY, f.RY)
}

var (
	faceFinder *pigo.Pigo
	pupFinder  *pigo.PuplocCascade
)

// detectFace busca la cara más grande de la imagen (ya recortada en cuadrado).
func detectFace(src image.Image) *FaceMarks {
	const n = 512
	sq := squareBase(src, n)
	px := make([]uint8, n*n)
	for i := 0; i < n*n; i++ {
		p := sq.Pix[i*4 : i*4+4]
		// Sobre fondo blanco donde sea transparente.
		a := float64(p[3]) / 255
		r := float64(p[0]) + 255*(1-a)
		g := float64(p[1]) + 255*(1-a)
		b := float64(p[2]) + 255*(1-a)
		px[i] = uint8(math.Min(255, .299*r+.587*g+.114*b))
	}
	if faceFinder == nil {
		faceFinder = pigo.UnpackCascade()
		pupFinder, _ = pigo.UnpackPlc()
	}
	cp := &pigo.CascadeParams{MinSize: 48, MaxSize: n, ShiftFactor: .08, ScaleFactor: 1.08,
		ImageParams: pigo.ImageParams{Pixels: px, Rows: n, Cols: n, Dim: n}}
	dets := faceFinder.ClusterDetections(faceFinder.RunClassifier(cp, 0), .2)
	best := -1
	for i, d := range dets {
		if d.Q < 4 {
			continue
		}
		if best < 0 || float64(d.Q)*float64(d.Scale) > float64(dets[best].Q)*float64(dets[best].Scale) {
			best = i
		}
	}
	if best < 0 {
		return nil
	}
	d := dets[best]
	s := float64(d.Scale)
	// Posición típica de los ojos en la caja de la cara (como en pigo).
	elx, ely := float64(d.Col)-.175*s, float64(d.Row)-.075*s
	erx, ery := float64(d.Col)+.185*s, ely
	if pupFinder != nil {
		l := pupFinder.RunClassifier(&pigo.Puploc{Row: int(ely), Col: int(elx), Scale: float32(s * .25), Perturbs: 63}, &cp.ImageParams, 0, false)
		r := pupFinder.RunClassifier(&pigo.Puploc{Row: int(ery), Col: int(erx), Scale: float32(s * .25), Perturbs: 63}, &cp.ImageParams, 0, false)
		// Solo si las pupilas caen cerca de donde se esperan.
		near := func(px, py, ex, ey float64) bool { return math.Hypot(px-ex, py-ey) < .12*s }
		if l != nil && r != nil && near(float64(l.Col), float64(l.Row), elx, ely) && near(float64(r.Col), float64(r.Row), erx, ery) {
			elx, ely, erx, ery = float64(l.Col), float64(l.Row), float64(r.Col), float64(r.Row)
		}
	}
	f := &FaceMarks{LX: elx / n, LY: ely / n, RX: erx / n, RY: ery / n, Source: "detectada"}
	// La boca, por proporciones: algo más de una distancia entre ojos por
	// debajo del punto medio, en perpendicular a la línea de los ojos.
	dx, dy := f.RX-f.LX, f.RY-f.LY
	iod := math.Hypot(dx, dy)
	nx, ny := -dy/iod, dx/iod
	f.MX = (f.LX+f.RX)/2 + nx*1.0*iod
	f.MY = (f.LY+f.RY)/2 + ny*1.0*iod
	if math.Abs(nx) < .2 {
		mouthLine(sq, f)
	}
	if !f.valid() {
		return nil
	}
	return f
}

// ensureFace detecta la cara del avatar si no tiene marcas (las manuales no se tocan).
func ensureFace(a *Avatar, src image.Image, force bool) {
	if a.Face != nil && a.Face.Source == "manual" && !force {
		return
	}
	if src == nil {
		var err error
		if src, err = stillImage(a); err != nil {
			return
		}
	}
	a.Face = detectFace(src)
	a.FaceChecked = true
}

// ---------- Deformación de la cara ----------

func smoothstep(e0, e1, x float64) float64 {
	t := math.Max(0, math.Min(1, (x-e0)/(e1-e0)))
	return t * t * (3 - 2*t)
}

// pmSample: muestra bilineal premultiplicada (r, g, b, a en 0–255).
func pmSample(src *image.RGBA, fx, fy float64) (float64, float64, float64, float64) {
	w := src.Bounds().Dx()
	x0, y0 := int(math.Floor(fx)), int(math.Floor(fy))
	ax, ay := fx-float64(x0), fy-float64(y0)
	var r, g, b, a float64
	for _, q := range [4][3]float64{{0, 0, (1 - ax) * (1 - ay)}, {1, 0, ax * (1 - ay)}, {0, 1, (1 - ax) * ay}, {1, 1, ax * ay}} {
		x, y := x0+int(q[0]), y0+int(q[1])
		if x < 0 || y < 0 || x >= w || y >= w {
			continue
		}
		i := y*src.Stride + x*4
		r += float64(src.Pix[i]) * q[2]
		g += float64(src.Pix[i+1]) * q[2]
		b += float64(src.Pix[i+2]) * q[2]
		a += float64(src.Pix[i+3]) * q[2]
	}
	return r, g, b, a
}

func setPM(dst *image.RGBA, x, y int, r, g, b, a float64) {
	i := y*dst.Stride + x*4
	c := func(v float64) uint8 { return uint8(math.Max(0, math.Min(255, v+.5))) }
	dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = c(r), c(g), c(b), c(a)
}

func mixPM(dst *image.RGBA, x, y int, r, g, b, a, k float64) {
	if k <= 0 {
		return
	}
	i := y*dst.Stride + x*4
	or, og, ob, oa := float64(dst.Pix[i]), float64(dst.Pix[i+1]), float64(dst.Pix[i+2]), float64(dst.Pix[i+3])
	setPM(dst, x, y, or+(r-or)*k, og+(g-og)*k, ob+(b-ob)*k, oa+(a-oa)*k)
}

// faceFrame copia base en dst con los ojos abiertos en la fracción open
// (1 = abiertos, 0 = cerrados) y la boca abierta en la fracción mouth.
func faceFrame(dst, base *image.RGBA, f *FaceMarks, open, mouth float64) {
	copy(dst.Pix, base.Pix)
	if !f.valid() {
		return
	}
	n := float64(base.Bounds().Dx())
	d := f.iod() * n
	if open < .98 {
		for _, e := range [][2]float64{{f.LX, f.LY}, {f.RX, f.RY}} {
			blinkEye(dst, base, e[0]*n, e[1]*n, d, open)
		}
	}
	if mouth > .02 {
		openMouth(dst, base, f.MX*n, f.MY*n, d, mouth)
	}
}

func blinkEye(dst, base *image.RGBA, cx, cy, d, open float64) {
	ew, eh := .26*d, .115*d
	up := .35 * eh // piel del párpado superior que baja a tapar el ojo
	w := dst.Bounds().Dx()
	for x := int(cx - ew - 1); x <= int(cx+ew+1); x++ {
		if x < 0 || x >= w {
			continue
		}
		u := (float64(x) + .5 - cx) / ew
		if math.Abs(u) >= 1 {
			continue
		}
		prof := math.Sqrt(1 - u*u)
		top := cy - eh*prof
		bot := cy + eh*.75*prof
		lid := top + (1-open)*(bot-top)
		a0 := top - up
		edge := smoothstep(1, .7, math.Abs(u)) // suaviza los lados
		for y := int(a0); y <= int(lid+2); y++ {
			if y < 0 || y >= w {
				continue
			}
			fy := float64(y) + .5
			if fy > lid+1 {
				break
			}
			// El párpado (la piel de encima del ojo) se estira hacia abajo
			// hasta lid: conserva su textura y su maquillaje.
			sy := a0 + (fy-a0)*(top-a0)/math.Max(1, lid-a0)
			r, g, b, a := pmSample(base, float64(x)+.0, sy-.5)
			// Un poco más oscuro al acercarse al borde, como la sombra del párpado.
			sh := 1 - .18*smoothstep(top-up*.3, lid, fy)*(1-open)
			k := edge * (1 - smoothstep(lid-.3, lid+1, fy))
			mixPM(dst, x, y, r*sh, g*sh, b*sh, a, k)
			// Pestañas: línea oscura en el borde cuando está casi cerrado.
			if open < .8 {
				lash := (1 - smoothstep(0, math.Max(1, .035*d), math.Abs(fy-lid))) * edge * smoothstep(.8, .3, open)
				mixPM(dst, x, y, r*.2, g*.18, b*.18, a, lash*.8)
			}
		}
	}
}

// mouthLine busca la línea de los labios (la fila más oscura) cerca de donde
// la ponen las proporciones; las caras dibujadas varían mucho.
func mouthLine(sq *image.RGBA, f *FaceMarks) {
	n := float64(sq.Bounds().Dx())
	d := f.iod() * n
	cx, ey := (f.LX+f.RX)/2*n, (f.LY+f.RY)/2*n
	row := func(y float64) float64 {
		var sum, cnt float64
		for x := cx - .2*d; x <= cx+.2*d; x++ {
			r, g, b, a := pmSample(sq, x, y)
			if a < 10 {
				continue
			}
			sum += (.299*r + .587*g + .114*b) * 255 / a
			cnt++
		}
		if cnt == 0 {
			return 255
		}
		return sum / cnt
	}
	best, bestY := math.Inf(1), f.MY*n
	for y := ey + .65*d; y <= ey+1.35*d && y < n-1; y++ {
		// Preferencia suave por la posición típica (~1 distancia entre ojos).
		if v := row(y) + 25*math.Abs((y-ey)/d-1); v < best {
			best, bestY = v, y
		}
	}
	// Si los labios son una banda oscura (pintados), la boca se abre por el medio.
	lum := row(bestY)
	top, bot := bestY, bestY
	for top > bestY-.25*d && row(top-1) < lum+18 {
		top--
	}
	for bot < bestY+.25*d && row(bot+1) < lum+18 {
		bot++
	}
	f.MY = (top + bot) / 2 / n
	f.MX = cx / n
}

func openMouth(dst, base *image.RGBA, mx, my, d, m float64) {
	mw := .32 * d       // media anchura de la boca
	drop := m * .17 * d // cuánto baja el labio inferior
	lift := m * .04 * d // y cuánto sube el superior
	reach := 1.1 * d    // hasta dónde llega la mandíbula
	w := dst.Bounds().Dx()
	for x := int(mx - mw*1.9); x <= int(mx+mw*1.9); x++ {
		if x < 0 || x >= w {
			continue
		}
		u := (float64(x) + .5 - mx) / mw
		lip := 0.0
		if math.Abs(u) < 1 {
			lip = math.Pow(1-u*u, .8)
		}
		jaw := smoothstep(1.9, .8, math.Abs(u))
		cav := drop * .7 * lip // alto del hueco de la boca
		low := cav + drop*.3*jaw
		upm := lift * lip
		for y := int(my - .3*d); y <= int(my+reach); y++ {
			if y < 0 || y >= w {
				continue
			}
			fy := float64(y) + .5
			if fy < my {
				if upm <= 0 {
					continue
				}
				sy := fy + upm*(1-smoothstep(0, .3*d, my-fy))
				if sy > my {
					sy = my
				}
				r, g, b, a := pmSample(base, float64(x), sy-.5)
				setPM(dst, x, y, r, g, b, a)
				continue
			}
			if cav > .5 && fy < my+cav {
				// Hueco de la boca: oscuro, con un poco de dientes arriba si se abre mucho.
				t := (fy - my) / cav
				r, g, b := 26.0, 12.0, 13.0
				if m > .45 && t < .28 && math.Abs(u) < .6 {
					k := smoothstep(.28, .1, t) * smoothstep(.6, .3, math.Abs(u)) * .45
					r, g, b = r+(225-r)*k, g+(220-g)*k, b+(215-b)*k
				}
				_, _, _, a := pmSample(base, float64(x), my-.5)
				k := smoothstep(0, .2, lip) * smoothstep(0, .08, t) * smoothstep(1, .85, t)
				mixPM(dst, x, y, r*a/255, g*a/255, b*a/255, a, math.Max(k, .0))
				// El borde del hueco se funde con el labio.
				if k < 1 {
					sy := my - .5
					rr, gg, bb, aa := pmSample(base, float64(x), sy)
					if t > .5 {
						sy = my + .5
						rr, gg, bb, aa = pmSample(base, float64(x), sy)
					}
					mixPM(dst, x, y, rr, gg, bb, aa, 1-k)
				}
				continue
			}
			sy := fy - low*(1-smoothstep(0, reach, fy-my-low))
			if sy < my {
				sy = my // las comisuras se estiran
			}
			if sy == fy {
				continue
			}
			r, g, b, a := pmSample(base, float64(x), sy-.5)
			setPM(dst, x, y, r, g, b, a)
		}
	}
}

// ---------- Expresiones por estado ----------

// blinkAt: apertura de los ojos en el segundo t con parpadeos en times.
func blinkAt(t float64, times ...float64) float64 {
	o := 1.0
	for _, c := range times {
		dt := math.Abs(t - c)
		if dt < .09 {
			o = math.Min(o, smoothstep(0, .09, dt))
		}
	}
	return o
}

// talkAt: boca al hablar (sílabas irregulares con pausas).
func talkAt(t, level float64) float64 {
	s := math.Abs(math.Sin(2*math.Pi*3.7*t))*.6 + math.Abs(math.Sin(2*math.Pi*5.3*t+1.3))*.4
	pause := smoothstep(.15, .35, math.Abs(math.Sin(2*math.Pi*.45*t+.4)))
	return level * s * pause
}

// expressionAt: ojos y boca para un estado en el segundo t de un clip de
// duración dur. Los parpadeos caen en sitios distintos según el estado para
// que no parezcan mecánicos.
func expressionAt(state string, t, dur float64) (open, mouth float64) {
	switch state {
	case "waking":
		// Abre los ojos al despertar y sonríe un poco.
		open = smoothstep(.2, .9, t)
		if t > 1.6 {
			open = blinkAt(t, 1.9)
		}
		mouth = .25 * smoothstep(1.1, 1.5, t) * (1 - smoothstep(2.0, 2.4, t))
	case "idle":
		open = blinkAt(t, .9, dur*.62, dur*.62+.28)
	case "working":
		open = blinkAt(t, .55, 1.6)
		mouth = talkAt(t, .55)
	case "waiting_for_subagents":
		open = blinkAt(t, 1.1, 2.4)
	case "making_something":
		open = blinkAt(t, .7, 1.9)
		mouth = talkAt(t, .25)
	case "milestone_level_up":
		open = blinkAt(t, 1.8)
		mouth = .55 * smoothstep(.05, .3, t) * (1 - smoothstep(1.4, 1.9, t))
	default:
		open = blinkAt(t, .8, dur*.7)
	}
	return
}

// customExpression: lo mismo para los estados propios, según su movimiento.
func customExpression(motion string, t, dur float64) (open, mouth float64) {
	open = blinkAt(t, .8, dur*.68)
	switch motion {
	case "alegria":
		mouth = .3 + .15*math.Abs(math.Sin(2*math.Pi*t/dur*2))
	case "fiesta":
		mouth = .25 + talkAt(t, .6)*.5
	case "tristeza":
		open = .55 * blinkAt(t, 1.4, dur*.75)
	case "calma":
		open = blinkAt(t, dur*.5)
	case "amor":
		open = .85 * blinkAt(t, .9, dur*.6)
		mouth = .18
	case "miedo":
		open = blinkAt(t, .3, .7, 1.2, 1.6)
	case "orgullo":
		open = .85 * blinkAt(t, 1.2)
		mouth = .15
	case "sorpresa":
		mouth = .7 * smoothstep(.05, .25, t) * (1 - smoothstep(dur-.5, dur-.1, t))
		open = 1
	case "cansancio":
		open = .45 + .2*math.Sin(2*math.Pi*t/dur)
		if t > dur*.4 && t < dur*.6 {
			open = .1
		}
	case "enfado":
		open = .8
	case "pensativo":
		mouth = 0
	}
	return
}
