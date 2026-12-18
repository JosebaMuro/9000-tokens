package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"sync"
)

// Silueta del personaje (Joseba, 2026-12-17: «la respiración parece que estén
// estirando la imagen, y la selección de contornos imprecisa»). Antes el
// cuerpo se movía con una zona geométrica alrededor de la cara que también
// arrastraba el fondo. Ahora se separa el personaje del fondo siguiendo sus
// bordes reales: solo se mueve el personaje y el fondo queda quieto detrás.
//
// Cómo (sin IA y rápido, también en el móvil):
//  1. Semillas: la cara y el cuello son personaje; las franjas de arriba y de
//     los lados (por encima de la cara) son fondo.
//  2. Modelo de color de cada parte (histogramas) combinado con la forma
//     esperada de un retrato, repetido tres veces afinando cada vez.
//  3. Se queda la parte unida a la cara más las piezas sueltas claramente
//     del personaje que estén cerca (adornos, borlas), se rellenan los
//     huecos rodeados de personaje (pelo oscuro sobre fondo oscuro) y un
//     filtro guiado por la propia imagen ajusta el contorno a sus bordes
//     (pelo, hombros) a resolución completa.
//  4. Si el resultado no es creíble, se usa una silueta de retrato estándar.

const maskWork = 160 // resolución de trabajo para separar fondo y personaje

// figureMask devuelve, para cada punto de img (n×n), cuánto es personaje (0–1).
func figureMask(img *image.RGBA, f *FaceMarks) []float32 {
	n := img.Bounds().Dx()
	hx, hy, d, _, _ := bodyGeom(f)
	if !f.valid() {
		return geomMask(n, f)
	}
	W := maskWork
	if n < W {
		W = n
	}
	r, g, b, al := downRGB(img, W)
	// Si la imagen ya trae transparencia por dentro, esa es la silueta.
	if m := alphaMask(img); m != nil {
		return m
	}
	prior := make([]float64, W*W)
	seed := make([]int8, W*W) // 1 personaje, −1 fondo
	for y := 0; y < W; y++ {
		v := (float64(y) + .5) / float64(W)
		for x := 0; x < W; x++ {
			u := (float64(x) + .5) / float64(W)
			i := y*W + x
			prior[i] = .17 + .68*geomAt(u, v, hx, hy, d, f)
			if math.Hypot((u-hx)/(.75*d), (v-hy)/(.95*d)) < 1 ||
				(math.Abs(u-hx) < .3*d && v > f.MY && v < f.MY+2.2*d) {
				seed[i] = 1
				continue
			}
			// Bordes del encuadre lejos de donde se espera el personaje.
			band := func(t float64) bool { return t > .025 && t < .075 }
			// (no encima de la cabeza: en los primeros planos el pelo toca
			// el borde de arriba).
			above := v < hy && math.Abs(u-hx) < 1.7*d
			if (band(v) || band(u) || band(1-u) || band(1-v)) && prior[i] < .18 && !above {
				seed[i] = -1
			}
			if al[i] < .4 { // transparente: fondo
				seed[i] = -1
			}
		}
	}
	fg := make([]float64, W*W)
	for i := range fg {
		fg[i] = prior[i]
	}
	gray := make([]float64, W*W)
	for i := range gray {
		gray[i] = (.3*r[i] + .59*g[i] + .11*b[i]) / 255
	}
	// Textura: el fondo suele ser liso o desenfocado y el personaje tiene
	// detalle (pelo, tela, dibujos). Desviación local del gris, en 8 niveles.
	mg, mg2 := boxMean(gray, W, 2), make([]float64, W*W)
	for i, v := range gray {
		mg2[i] = v * v
	}
	mg2 = boxMean(mg2, W, 2)
	tex := make([]int, W*W)
	for i := range tex {
		sd := math.Sqrt(math.Max(0, mg2[i]-mg[i]*mg[i]))
		tex[i] = min(texN-1, int(math.Sqrt(sd/.25)*texN))
	}
	var bin []bool
	for it := 0; it < 3; it++ {
		hf, hb := colorHists(r, g, b, seed, fg, prior, it == 0)
		tf, tb := texHists(tex, seed, fg, prior, it == 0)
		post := make([]float64, W*W)
		for i := range post {
			if seed[i] != 0 {
				post[i] = float64(seed[i]+1) / 2
				continue
			}
			k := histBin(r[i], g[i], b[i])
			pf, pb := hf[k]*tf[tex[i]], hb[k]*tb[tex[i]]
			l := pf / (pf + pb)
			p := prior[i]
			post[i] = l * p / (l*p + (1-l)*(1-p))
		}
		post = guidedFilter(gray, post, W, 2, .01)
		bin = keepFigure(post, openMask(post, W), seed, W, int(d*float64(W)))
		for i := range fg {
			if bin[i] {
				fg[i] = 1
			} else {
				fg[i] = 0
			}
		}
	}
	area := 0
	for _, v := range bin {
		if v {
			area++
		}
	}
	if fr := float64(area) / float64(W*W); fr < .04 || fr > .97 {
		return geomMask(n, f)
	}
	// A resolución completa: el contorno se ajusta a los bordes de la imagen.
	m := make([]float64, n*n)
	gfull := make([]float64, n*n)
	sc := float64(W) / float64(n)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			fx, fy := (float64(x)+.5)*sc-.5, (float64(y)+.5)*sc-.5
			m[y*n+x] = bilinearF(fg, W, fx, fy)
			i := y*img.Stride + x*4
			gfull[y*n+x] = (.3*float64(img.Pix[i]) + .59*float64(img.Pix[i+1]) + .11*float64(img.Pix[i+2])) / 255
		}
	}
	rad := max(2, n/150)
	m = guidedFilter(gfull, m, n, rad, .002)
	out := make([]float32, n*n)
	for i, v := range m {
		out[i] = float32(smoothstep(.25, .75, v))
	}
	return out
}

// alphaMask: si la imagen es transparente por dentro (no solo el difuminado
// del borde), la silueta es el propio alfa.
func alphaMask(img *image.RGBA) []float32 {
	n := img.Bounds().Dx()
	lo, hi := n/8, n-n/8
	clear := 0
	for y := lo; y < hi; y++ {
		for x := lo; x < hi; x++ {
			if img.Pix[y*img.Stride+x*4+3] < 40 {
				clear++
			}
		}
	}
	if clear < (hi-lo)*(hi-lo)/20 {
		return nil
	}
	out := make([]float32, n*n)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			out[y*n+x] = float32(img.Pix[y*img.Stride+x*4+3]) / 255 / float32(math.Max(.05, featherK(n, x, y)))
			if out[y*n+x] > 1 {
				out[y*n+x] = 1
			}
		}
	}
	return out
}

// featherK: cuánto apaga featherEdges el borde en (x, y).
func featherK(n, x, y int) float64 {
	f := float64(n) * .07
	d := math.Min(math.Min(float64(x)+.5, float64(n-x)-.5), math.Min(float64(y)+.5, float64(n-y)-.5))
	if d >= f {
		return 1
	}
	return ease(d / f)
}

// downRGB reduce la imagen a W×W (media de cada caja), con el color sin
// premultiplicar y el alfa original (descontando el difuminado del borde).
func downRGB(img *image.RGBA, W int) (r, g, b, a []float64) {
	n := img.Bounds().Dx()
	r, g, b, a = make([]float64, W*W), make([]float64, W*W), make([]float64, W*W), make([]float64, W*W)
	for y := 0; y < W; y++ {
		y0, y1 := y*n/W, max(y*n/W+1, (y+1)*n/W)
		for x := 0; x < W; x++ {
			x0, x1 := x*n/W, max(x*n/W+1, (x+1)*n/W)
			var sr, sg, sb, sa, sk float64
			for yy := y0; yy < y1; yy++ {
				for xx := x0; xx < x1; xx++ {
					i := yy*img.Stride + xx*4
					sr += float64(img.Pix[i])
					sg += float64(img.Pix[i+1])
					sb += float64(img.Pix[i+2])
					sa += float64(img.Pix[i+3])
					sk += featherK(n, xx, yy)
				}
			}
			i := y*W + x
			if sa > 0 {
				r[i], g[i], b[i] = sr*255/sa, sg*255/sa, sb*255/sa
			}
			a[i] = math.Min(1, sa/255/math.Max(.05, sk))
		}
	}
	return
}

const histN = 20 // niveles por canal en los histogramas de color

func histBin(r, g, b float64) int {
	q := func(v float64) int { return min(histN-1, max(0, int(v*histN/256))) }
	return (q(r)*histN+q(g))*histN + q(b)
}

// colorHists: histogramas de color del personaje y del fondo. El fondo se
// aprende de los bordes (y de lo que ya se vio que es fondo lejos del
// personaje); un color que no aparece en el fondo cuenta como personaje.
func colorHists(r, g, b []float64, seed []int8, fg, prior []float64, first bool) (hf, hb []float64) {
	K := histN * histN * histN
	hf, hb = make([]float64, K), make([]float64, K)
	for i := range r {
		k := histBin(r[i], g[i], b[i])
		switch {
		case seed[i] > 0:
			hf[k] += 3
		case seed[i] < 0:
			hb[k] += 3
		case !first && fg[i] > .5:
			hf[k]++
		case !first && prior[i] < .18:
			hb[k]++
		}
	}
	return smoothHist(hf, .3), smoothHist(hb, .05)
}

const texN = 8

func texHists(tex []int, seed []int8, fg, prior []float64, first bool) (tf, tb []float64) {
	tf, tb = make([]float64, texN), make([]float64, texN)
	for i, t := range tex {
		switch {
		case seed[i] > 0:
			tf[t] += 3
		case seed[i] < 0:
			tb[t] += 3
		case !first && fg[i] > .5:
			tf[t]++
		case !first && prior[i] < .18:
			tb[t]++
		}
	}
	norm := func(h []float64, u float64) []float64 {
		s := 0.0
		for _, v := range h {
			s += v
		}
		for i := range h {
			h[i] = (1-u)*h[i]/math.Max(1, s) + u/texN
		}
		return h
	}
	return norm(tf, .3), norm(tb, .1)
}

// smoothHist normaliza (suma 1), suaviza entre vecinos y mezcla un poco de
// histograma uniforme (u) para los colores que no se han visto.
func smoothHist(h []float64, u float64) []float64 {
	tot := 0.0
	for _, v := range h {
		tot += v
	}
	K := float64(len(h))
	out := make([]float64, len(h))
	at := func(a, b, c int) float64 {
		if a < 0 || b < 0 || c < 0 || a >= histN || b >= histN || c >= histN {
			return 0
		}
		return h[(a*histN+b)*histN+c]
	}
	for a := 0; a < histN; a++ {
		for b := 0; b < histN; b++ {
			for c := 0; c < histN; c++ {
				s := 2 * at(a, b, c)
				s += .5 * (at(a-1, b, c) + at(a+1, b, c) + at(a, b-1, c) + at(a, b+1, c) + at(a, b, c-1) + at(a, b, c+1))
				out[(a*histN+b)*histN+c] = (1-u)*s/5/math.Max(1, tot) + u/K
			}
		}
	}
	return out
}

// openMask quita hilos finos pegados al personaje (un halo, un reflejo):
// encoge y vuelve a crecer la zona de personaje (apertura morfológica).
func openMask(post []float64, W int) []float64 {
	b := make([]float64, len(post))
	for i, v := range post {
		if v > .5 {
			b[i] = 1
		}
	}
	er := boxMean(b, W, 1)
	for i, v := range er {
		if v > .99 {
			er[i] = 1
		} else {
			er[i] = 0
		}
	}
	di := boxMean(er, W, 1)
	out := make([]float64, len(post))
	for i := range out {
		if di[i] > 0 && b[i] > 0 {
			out[i] = post[i]
		} else {
			out[i] = math.Min(post[i], .4)
		}
	}
	return out
}

// keepFigure: se queda con lo que está unido a la cara (sin los hilos finos
// que quita la apertura, op) y rescata las piezas sueltas claramente del
// personaje que quedan cerca (adornos del pelo, borlas, flores colgando de
// horquillas finas); luego rellena los huecos que el color confundió con
// fondo (ojos oscuros, brillos, pelo oscuro sobre fondo oscuro rodeado de
// personaje).
func keepFigure(post, op []float64, seed []int8, W, near int) []bool {
	fgc := make([]bool, W*W)
	var q []int
	for i, s := range seed {
		if s > 0 && op[i] > .5 {
			fgc[i] = true
			q = append(q, i)
		}
	}
	nb := [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}
	for len(q) > 0 {
		i := q[len(q)-1]
		q = q[:len(q)-1]
		x, y := i%W, i/W
		for _, d := range nb {
			xx, yy := x+d[0], y+d[1]
			if xx < 0 || yy < 0 || xx >= W || yy >= W {
				continue
			}
			j := yy*W + xx
			if !fgc[j] && op[j] > .5 && seed[j] >= 0 {
				fgc[j] = true
				q = append(q, j)
			}
		}
	}
	// Distancia (en puntos) a lo ya elegido, hasta «near».
	dist := make([]int, W*W)
	for i := range dist {
		dist[i] = -1
		if fgc[i] {
			dist[i] = 0
			q = append(q, i)
		}
	}
	for h := 0; h < len(q); h++ {
		i := q[h]
		if dist[i] >= near {
			continue
		}
		x, y := i%W, i/W
		for _, d := range nb {
			xx, yy := x+d[0], y+d[1]
			if xx < 0 || yy < 0 || xx >= W || yy >= W {
				continue
			}
			if j := yy*W + xx; dist[j] < 0 {
				dist[j] = dist[i] + 1
				q = append(q, j)
			}
		}
	}
	seenP := make([]bool, W*W)
	for s0 := range post {
		if fgc[s0] || seenP[s0] || post[s0] <= .5 || seed[s0] < 0 {
			continue
		}
		comp := []int{s0}
		seenP[s0] = true
		close, sum := false, 0.0
		for k := 0; k < len(comp); k++ {
			i := comp[k]
			sum += post[i]
			if dist[i] >= 0 {
				close = true
			}
			x, y := i%W, i/W
			for _, d := range nb {
				xx, yy := x+d[0], y+d[1]
				if xx < 0 || yy < 0 || xx >= W || yy >= W {
					continue
				}
				j := yy*W + xx
				if !seenP[j] && !fgc[j] && post[j] > .5 && seed[j] >= 0 {
					seenP[j] = true
					comp = append(comp, j)
				}
			}
		}
		if close && sum/float64(len(comp)) > .78 && len(comp) >= 3 {
			for _, i := range comp {
				fgc[i] = true
			}
		}
	}
	// Huecos: zonas de fondo pequeñas rodeadas de personaje.
	seen := make([]bool, W*W)
	limit := W * W / 20
	for s := range fgc {
		if fgc[s] || seen[s] {
			continue
		}
		comp := []int{s}
		seen[s] = true
		edge := false
		for k := 0; k < len(comp); k++ {
			i := comp[k]
			x, y := i%W, i/W
			if x == 0 || y == 0 || x == W-1 || y == W-1 || seed[i] < 0 {
				edge = true
			}
			for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
				xx, yy := x+d[0], y+d[1]
				if xx < 0 || yy < 0 || xx >= W || yy >= W {
					continue
				}
				j := yy*W + xx
				if !fgc[j] && !seen[j] {
					seen[j] = true
					comp = append(comp, j)
				}
			}
		}
		if !edge && len(comp) < limit {
			for _, i := range comp {
				fgc[i] = true
			}
		}
	}
	return fgc
}

// geomAt: silueta de retrato estándar (cabeza con pelo, cuello y hombros),
// 0–1 con el borde suave, en fracciones del lado.
func geomAt(u, v, hx, hy, d float64, f *FaceMarks) float64 {
	my := hy + .25*d
	if f.valid() {
		my = f.MY
	}
	// La cabeza con sitio para el pelo, moños y adornos por encima.
	head := smoothstep(1.15, .85, math.Hypot((u-hx)/(1.45*d), (v-hy+.45*d)/(2.1*d)))
	chin := my + .55*d
	t := smoothstep(chin-.1*d, chin+1.1*d, v)
	half := .45*d + t*2.6*d + .8*math.Max(0, v-chin-1.1*d) // brazos y piernas se abren hacia abajo
	body := smoothstep(chin-.3*d, chin, v) * smoothstep(half+.25*d, half-.25*d, math.Abs(u-hx))
	return math.Max(head, body)
}

func geomMask(n int, f *FaceMarks) []float32 {
	hx, hy, d, _, _ := bodyGeom(f)
	out := make([]float32, n*n)
	for y := 0; y < n; y++ {
		v := (float64(y) + .5) / float64(n)
		for x := 0; x < n; x++ {
			out[y*n+x] = float32(geomAt((float64(x)+.5)/float64(n), v, hx, hy, d, f))
		}
	}
	return out
}

func bilinearF(a []float64, w int, fx, fy float64) float64 {
	fx = math.Max(0, math.Min(float64(w-1), fx))
	fy = math.Max(0, math.Min(float64(w-1), fy))
	x0, y0 := int(fx), int(fy)
	x1, y1 := min(x0+1, w-1), min(y0+1, w-1)
	ax, ay := fx-float64(x0), fy-float64(y0)
	return a[y0*w+x0]*(1-ax)*(1-ay) + a[y0*w+x1]*ax*(1-ay) + a[y1*w+x0]*(1-ax)*ay + a[y1*w+x1]*ax*ay
}

// boxMean: media en una caja de radio r (bordes recortados), en O(n).
func boxMean(src []float64, w, r int) []float64 {
	tmp := make([]float64, len(src))
	out := make([]float64, len(src))
	for y := 0; y < w; y++ {
		row := src[y*w : (y+1)*w]
		s := 0.0
		for x := 0; x <= r && x < w; x++ {
			s += row[x]
		}
		for x := 0; x < w; x++ {
			lo, hi := max(0, x-r), min(w-1, x+r)
			tmp[y*w+x] = s / float64(hi-lo+1)
			if x+r+1 < w {
				s += row[x+r+1]
			}
			if x-r >= 0 {
				s -= row[x-r]
			}
		}
	}
	for x := 0; x < w; x++ {
		s := 0.0
		for y := 0; y <= r && y < w; y++ {
			s += tmp[y*w+x]
		}
		for y := 0; y < w; y++ {
			lo, hi := max(0, y-r), min(w-1, y+r)
			out[y*w+x] = s / float64(hi-lo+1)
			if y+r+1 < w {
				s += tmp[(y+r+1)*w+x]
			}
			if y-r >= 0 {
				s -= tmp[(y-r)*w+x]
			}
		}
	}
	return out
}

// guidedFilter (He et al.): suaviza p siguiendo los bordes de la guía I.
func guidedFilter(I, p []float64, w, r int, eps float64) []float64 {
	n := len(I)
	ip, ii := make([]float64, n), make([]float64, n)
	for k := range I {
		ip[k], ii[k] = I[k]*p[k], I[k]*I[k]
	}
	mI, mp, mIp, mII := boxMean(I, w, r), boxMean(p, w, r), boxMean(ip, w, r), boxMean(ii, w, r)
	a, b := make([]float64, n), make([]float64, n)
	for k := range a {
		v := mII[k] - mI[k]*mI[k]
		a[k] = (mIp[k] - mI[k]*mp[k]) / (v + eps)
		b[k] = mp[k] - a[k]*mI[k]
	}
	ma, mb := boxMean(a, w, r), boxMean(b, w, r)
	out := make([]float64, n)
	for k := range out {
		out[k] = math.Max(0, math.Min(1, ma[k]*I[k]+mb[k]))
	}
	return out
}

// backPlate: el fondo sin el personaje (para que no quede un hueco cuando el
// personaje se mueve). Rellena la silueta con los colores del fondo de
// alrededor, de lo grueso a lo fino (push-pull). Premultiplicado, como img.
func backPlate(img *image.RGBA, mask []float32) *image.RGBA {
	n := img.Bounds().Dx()
	// Un poco más ancho que la silueta, para no arrastrar su halo.
	grow := make([]float64, n*n)
	for i, v := range mask {
		grow[i] = float64(v)
	}
	grow = boxMean(grow, n, max(2, n/120))
	type lvl struct {
		w   int
		c   [][4]float64
		wgt []float64
	}
	cur := lvl{w: n, c: make([][4]float64, n*n), wgt: make([]float64, n*n)}
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			k := y*n + x
			i := y*img.Stride + x*4
			wt := 1 - math.Min(1, 4*grow[k])
			cur.wgt[k] = wt
			for c := 0; c < 4; c++ {
				cur.c[k][c] = float64(img.Pix[i+c]) * wt
			}
		}
	}
	levels := []lvl{cur}
	for cur.w > 1 {
		w := (cur.w + 1) / 2
		nx := lvl{w: w, c: make([][4]float64, w*w), wgt: make([]float64, w*w)}
		for y := 0; y < cur.w; y++ {
			for x := 0; x < cur.w; x++ {
				k, j := y*cur.w+x, (y/2)*w+x/2
				nx.wgt[j] += cur.wgt[k]
				for c := 0; c < 4; c++ {
					nx.c[j][c] += cur.c[k][c]
				}
			}
		}
		// Normalizar a «color medio con peso» (peso como máximo 1).
		for j := range nx.wgt {
			if nx.wgt[j] > 0 {
				s := math.Min(1, nx.wgt[j]) / nx.wgt[j]
				for c := 0; c < 4; c++ {
					nx.c[j][c] *= s
				}
				nx.wgt[j] = math.Min(1, nx.wgt[j])
			}
		}
		levels = append(levels, nx)
		cur = nx
	}
	if top := levels[len(levels)-1]; top.wgt[0] > 0 {
		for c := 0; c < 4; c++ {
			top.c[0][c] /= top.wgt[0]
		}
		top.wgt[0] = 1
	}
	// De lo grueso a lo fino: lo que falta se toma del nivel de arriba.
	for l := len(levels) - 2; l >= 0; l-- {
		up, lv := levels[l+1], levels[l]
		for y := 0; y < lv.w; y++ {
			for x := 0; x < lv.w; x++ {
				k := y*lv.w + x
				wt := lv.wgt[k]
				if wt >= 1 {
					continue
				}
				fx, fy := (float64(x)+.5)/2-.5, (float64(y)+.5)/2-.5
				var pc [4]float64
				for c := 0; c < 4; c++ {
					pc[c] = bilinear4(up.c, up.w, fx, fy, c) // ya normalizado
				}
				for c := 0; c < 4; c++ {
					lv.c[k][c] = lv.c[k][c] + (1-wt)*pc[c]
				}
				lv.wgt[k] = 1
			}
		}
		// Cada nivel queda normalizado (peso 1) para el siguiente.
	}
	out := image.NewRGBA(img.Bounds())
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			c := levels[0].c[y*n+x]
			i := y*out.Stride + x*4
			for k := 0; k < 4; k++ {
				out.Pix[i+k] = uint8(math.Max(0, math.Min(255, c[k]+.5)))
			}
		}
	}
	return out
}

func bilinear4(a [][4]float64, w int, fx, fy float64, c int) float64 {
	fx = math.Max(0, math.Min(float64(w-1), fx))
	fy = math.Max(0, math.Min(float64(w-1), fy))
	x0, y0 := int(fx), int(fy)
	x1, y1 := min(x0+1, w-1), min(y0+1, w-1)
	ax, ay := fx-float64(x0), fy-float64(y0)
	return a[y0*w+x0][c]*(1-ax)*(1-ay) + a[y0*w+x1][c]*ax*(1-ay) + a[y1*w+x0][c]*(1-ax)*ay + a[y1*w+x1][c]*ax*ay
}

// ---------- Caché y GUI ----------

// El mismo personaje se anima en varios estados: la silueta y el fondo se
// calculan una vez (el último que se pidió) en lugar de una vez por clip.
var bodyCache struct {
	sync.Mutex
	base *image.RGBA
	face FaceMarks
	ok   bool
	bf   *bodyField
}

func cachedBodyField(base *image.RGBA, f *FaceMarks) *bodyField {
	var fv FaceMarks
	if f != nil {
		fv = *f
	}
	bodyCache.Lock()
	defer bodyCache.Unlock()
	if bodyCache.base == base && bodyCache.face == fv && bodyCache.ok == f.valid() && bodyCache.bf != nil {
		return bodyCache.bf
	}
	bf := newBodyFieldFor(base, f)
	bodyCache.base, bodyCache.face, bodyCache.ok, bodyCache.bf = base, fv, f.valid(), bf
	return bf
}

var bodyPNGCache sync.Map // id|rev|cara|S → []byte

// AvatarBodyPNG: para el avatar en vivo de la GUI, el fondo sin el personaje
// (arriba) y su silueta en gris (abajo), en una imagen S×2S opaca.
func AvatarBodyPNG(id string, S int) ([]byte, error) {
	a, err := LoadAvatar(id)
	if err != nil {
		return nil, err
	}
	if !a.Face.valid() {
		return nil, errors.New("sin cara")
	}
	key := fmt.Sprintf("%s|%d|%v|%d", a.ID, a.Rev, *a.Face, S)
	if b, ok := bodyPNGCache.Load(key); ok {
		return b.([]byte), nil
	}
	src, err := stillImage(a)
	if err != nil {
		return nil, err
	}
	base := squareBase(src, S)
	mask := figureMask(base, a.Face)
	plate := backPlate(base, mask)
	out := image.NewRGBA(image.Rect(0, 0, S, 2*S))
	for y := 0; y < S; y++ {
		for x := 0; x < S; x++ {
			i, o, o2 := y*plate.Stride+x*4, y*out.Stride+x*4, (y+S)*out.Stride+x*4
			copy(out.Pix[o:o+3], plate.Pix[i:i+3])
			out.Pix[o+3] = 255
			m := uint8(mask[y*S+x]*255 + .5)
			out.Pix[o2], out.Pix[o2+1], out.Pix[o2+2], out.Pix[o2+3] = m, m, m, 255
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, out); err != nil {
		return nil, err
	}
	bodyPNGCache.Store(key, buf.Bytes())
	return buf.Bytes(), nil
}
