package main

// Modelo 3D del avatar en formato GLB (glTF 2.0 binario).
//
// Joseba (2026-12-19): «añade que el modelo lo genere también en modelo 3d
// glb con textura realista». Se hace en local, sin IA (FreeLLMAPI no crea
// modelos 3D), a partir de la imagen fija del avatar:
//
//  1. La silueta del personaje (figureMask, avatar_mask.go) recorta la malla.
//  2. El volumen sale de la propia silueta: cuanto más lejos del borde, más
//     grueso (un perfil redondeado, como un cuerpo), más una cabeza ovalada
//     y la nariz, las cuencas de los ojos y los labios donde están las
//     marcas de la cara (avatar_face.go).
//  3. Textura realista: la foto original va como color (baseColor) y un mapa
//     de normales calculado de sus detalles (pelo, telas, arrugas) da relieve
//     fino a la luz. La espalda usa la misma imagen muy suavizada, sin la
//     cara, con el color del pelo en la cabeza.
//  4. Delante, detrás y un borde que los une forman un sólido cerrado.
//
// El archivo es estándar: se abre en Blender, Windows (Visor 3D), Android
// (Scene Viewer), three.js, Unity o Godot. Unidades en metros, Y arriba, el
// personaje mira hacia +Z.

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
)

const (
	model3DFile = "modelo.glb"
	model3DGrid = 192  // celdas por lado de la malla
	model3DTex  = 1024 // lado de la textura de color
)

// BuildAvatarGLB crea el modelo 3D (GLB) de una imagen con su cara marcada
// (face puede ser nil: se supone un retrato centrado). Las marcas de la cara
// van, como en todo el avatar, en fracciones del cuadrado de squareBase(src).
func BuildAvatarGLB(src image.Image, face *FaceMarks, name string) ([]byte, error) {
	if src == nil || src.Bounds().Dx() < 8 || src.Bounds().Dy() < 8 {
		return nil, errors.New("la imagen es demasiado pequeña para el modelo 3D")
	}
	// La imagen entera, centrada en un cuadrado (sin recortarla), para que no
	// se pierdan las piernas de un cuerpo entero ni los lados de un apaisado.
	tex, toPad := padSquare(src, model3DTex)
	const M = 384 // resolución de la silueta y del relieve
	small, _ := padSquare(src, M)
	if face.valid() {
		face = toPad(face)
	} else if f := detectFace(small); f.valid() {
		face = f
	} else {
		face = nil
	}
	mask := figureMask(small, face)
	front, back := avatarDepth(mask, M, face)
	m := buildReliefMesh(mask, front, back, M, model3DGrid)
	if len(m.idx) == 0 {
		return nil, errors.New("no encuentro el personaje en la imagen")
	}
	m.realScale(face)
	colorJPG, err := jpegBytes(opaque(tex), 90)
	if err != nil {
		return nil, err
	}
	normPNG, err := pngBytes(detailNormalMap(tex, 512))
	if err != nil {
		return nil, err
	}
	backJPG, err := jpegBytes(squareBase(backTexture(small, mask, face), 512), 85)
	if err != nil {
		return nil, err
	}
	return writeGLB(m, name, colorJPG, normPNG, backJPG)
}

// padSquare pone la imagen entera en el centro de un cuadrado size×size
// (los márgenes repiten el borde, que el recorte toma por fondo) y devuelve
// cómo pasar unas marcas de la cara del cuadrado de squareBase a este.
func padSquare(src image.Image, size int) (*image.RGBA, func(*FaceMarks) *FaceMarks) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	S := float64(max(w, h))
	padX, padY := (S-float64(w))/2, (S-float64(h))/2
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	sc := S / float64(size)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dst.SetRGBA(x, y, bilinear(src, b.Min.X, b.Min.Y, w, h, (float64(x)+.5)*sc-.5-padX, (float64(y)+.5)*sc-.5-padY))
		}
	}
	// El cuadrado de squareBase: el lado corto, centrado (en vertical, a 1/5).
	side := float64(min(w, h))
	x0, y0 := (float64(w)-side)/2, (float64(h)-side)/5
	if h <= w {
		y0 = 0
	}
	conv := func(f *FaceMarks) *FaceMarks {
		g := *f
		mp := func(fx, fy float64) (float64, float64) {
			return (x0 + fx*side + padX) / S, (y0 + fy*side + padY) / S
		}
		g.LX, g.LY = mp(f.LX, f.LY)
		g.RX, g.RY = mp(f.RX, f.RY)
		g.MX, g.MY = mp(f.MX, f.MY)
		return &g
	}
	return dst, conv
}

// ---------- Volumen ----------

// Proporciones de una cabeza humana, en distancias entre pupilas (d): ancho
// 2,5 d, alto de la barbilla a la coronilla 3,7 d, del plano de las orejas a
// la punta de la nariz unos 1,9 d y a la nuca 1,6 d. Los ojos quedan a media
// altura de la cabeza.
const (
	headHalfW    = 1.25
	headHalfH    = 1.85
	headFront    = 1.55 // hasta la mejilla y la frente (la nariz va aparte)
	headBack     = 1.6
	headCenterUp = .2   // el centro de la cabeza, por encima de la línea de los ojos
	headMeters   = .235 // alto real de una cabeza adulta (barbilla a coronilla)
)

// avatarDepth: grosor (en fracciones del lado) de cada punto del personaje,
// por delante y por detrás. Cada parte tiene la sección de un cuerpo: casi
// redonda en lo estrecho (brazos, cuello, piernas, borlas) y más plana en lo
// ancho (el torso es la mitad de profundo que de ancho); la cabeza, las
// medidas de una cabeza humana; la cara, sus rasgos solo por delante.
func avatarDepth(mask []float32, n int, f *FaceMarks) (front, back []float64) {
	in := make([]bool, n*n)
	for i, v := range mask {
		in[i] = v >= .5
	}
	dist := distanceInside(in, n)
	// Suavizado: el esqueleto de la distancia hace crestas; un cuerpo es liso.
	dist = boxMean(dist, n, max(2, n/96))
	R := localRadius(dist, in, n)
	R = boxMean(boxMean(R, n, max(2, n/48)), n, max(2, n/48))
	hx, hy, d, _, _ := bodyGeom(f)
	ey := hy - .55*d // sin cara: bodyGeom supone los ojos por encima de hy
	if f.valid() {
		ey = (f.LY + f.RY) / 2
	}
	valid := f.valid()
	out := make([]float64, n*n)
	bk := make([]float64, n*n)
	fn := float64(n)
	cy := ey - headCenterUp*d
	for y := 0; y < n; y++ {
		v := (float64(y) + .5) / fn
		for x := 0; x < n; x++ {
			i := y*n + x
			if !in[i] {
				continue
			}
			u := (float64(x) + .5) / fn
			r := math.Max(R[i], dist[i]) / fn
			t := math.Min(dist[i]/fn, r)
			// Sección elíptica: media anchura r, profundidad k·r.
			sec := math.Sqrt(math.Max(0, t*(2*r-t)))
			w := smoothstep(.7*d, 2*d, r) // 0 estrecho (redondo), 1 ancho (torso)
			zf := (1 - .45*w) * sec
			zb := (1 - .55*w) * sec
			// Cabeza: un elipsoide con medidas humanas, unido sin aristas.
			yy := (v - cy) / (headHalfH * d)
			hw := headHalfW * d * (1 - .28*smoothstep(.15, 1, yy)) // la mandíbula se estrecha
			e := 1 - sq((u-hx)/hw) - sq(yy)
			if e > 0 {
				k := .3 * d
				zf = smoothUnion(zf, headFront*d*math.Sqrt(e), k)
				zb = smoothUnion(zb, headBack*d*math.Sqrt(e), k)
			}
			bk[i] = zb
			if valid {
				zf += faceRelief(u, v, f)
			}
			out[i] = zf
		}
	}
	return out, bk
}

// smoothUnion: el mayor de a y b, con una transición suave de anchura k.
func smoothUnion(a, b, k float64) float64 {
	h := math.Max(0, math.Min(1, .5+.5*(b-a)/k))
	return a*(1-h) + b*h + k*h*(1-h)*.5
}

// localRadius: la media anchura de la parte a la que pertenece cada punto
// (el radio del mayor círculo dentro de la silueta que lo contiene). Se
// calcula a menor resolución pintando, desde cada punto de la cresta de la
// distancia, su círculo con su radio.
func localRadius(dist []float64, in []bool, n int) []float64 {
	const W = 128
	f := float64(n) / W
	dw := make([]float64, W*W)
	for y := 0; y < W; y++ {
		for x := 0; x < W; x++ {
			dw[y*W+x] = bilinearF(dist, n, (float64(x)+.5)*f-.5, (float64(y)+.5)*f-.5) / f
		}
	}
	rw := make([]float64, W*W)
	for y := 0; y < W; y++ {
		for x := 0; x < W; x++ {
			r := dw[y*W+x]
			if r < .5 {
				continue
			}
			ridge := true
			for dy := -1; dy <= 1 && ridge; dy++ {
				for dx := -1; dx <= 1; dx++ {
					xx, yy := x+dx, y+dy
					if xx >= 0 && yy >= 0 && xx < W && yy < W && dw[yy*W+xx] > r+1e-9 {
						ridge = false
						break
					}
				}
			}
			if !ridge {
				continue
			}
			ri := int(r) + 1
			for yy := max(0, y-ri); yy <= min(W-1, y+ri); yy++ {
				for xx := max(0, x-ri); xx <= min(W-1, x+ri); xx++ {
					if float64((xx-x)*(xx-x)+(yy-y)*(yy-y)) <= r*r && rw[yy*W+xx] < r {
						rw[yy*W+xx] = r
					}
				}
			}
		}
	}
	out := make([]float64, n*n)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if in[y*n+x] {
				out[y*n+x] = bilinearF(rw, W, (float64(x)+.5)/f-.5, (float64(y)+.5)/f-.5) * f
			}
		}
	}
	return out
}

// faceRelief: nariz, cuencas de los ojos, labios, cejas y barbilla.
func faceRelief(u, v float64, f *FaceMarks) float64 {
	d := f.iod()
	ex, ey := (f.LX+f.RX)/2, (f.LY+f.RY)/2
	// Eje de la cara (puede estar algo inclinada).
	ax, ay := f.MX-ex, f.MY-ey
	l := math.Hypot(ax, ay)
	if l < 1e-6 {
		return 0
	}
	ax, ay = ax/l, ay/l
	px, py := u-ex, v-ey
	along := px*ax + py*ay  // hacia la boca
	across := px*ay - py*ax // de lado
	g := func(a, c, sa, sc float64) float64 {
		return math.Exp(-sq((along-a)/sa) - sq((across-c)/sc))
	}
	z := 0.0
	// Nariz: del entrecejo a la punta, con la punta más alta.
	t := along / l
	if t > -.1 && t < .85 {
		ridge := smoothstep(-.1, .7, t) * smoothstep(.85, .65, t)
		z += .38 * d * ridge * math.Exp(-sq(across/(.12*d+.12*d*t)))
	}
	z += .06 * d * g(.68*l, 0, .12*d, .22*d) // aletas de la nariz
	// Cuencas de los ojos y cejas encima.
	for _, s := range []float64{-.5, .5} {
		z -= .14 * d * g(0, s*d, .17*d, .22*d)
		z += .04 * d * g(-.28*d, s*d, .1*d, .28*d)
	}
	z += .05 * d * g(l, 0, .1*d, .3*d)       // labios
	z += .06 * d * g(l+.45*d, 0, .2*d, .3*d) // barbilla
	return z
}

func sq(x float64) float64 { return x * x }

// distanceInside: distancia (en píxeles) de cada punto del personaje al borde
// (chaflán 3-4, dos pasadas).
func distanceInside(in []bool, n int) []float64 {
	const inf = 1 << 30
	d := make([]int, n*n)
	for i, v := range in {
		if v {
			d[i] = inf
		}
	}
	at := func(x, y int) int {
		if x < 0 || y < 0 || x >= n || y >= n {
			return 0 // fuera de la imagen cuenta como borde
		}
		return d[y*n+x]
	}
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			i := y*n + x
			if d[i] == 0 {
				continue
			}
			d[i] = min(d[i], at(x-1, y)+3, at(x, y-1)+3, at(x-1, y-1)+4, at(x+1, y-1)+4)
		}
	}
	for y := n - 1; y >= 0; y-- {
		for x := n - 1; x >= 0; x-- {
			i := y*n + x
			if d[i] == 0 {
				continue
			}
			d[i] = min(d[i], at(x+1, y)+3, at(x, y+1)+3, at(x+1, y+1)+4, at(x-1, y+1)+4)
		}
	}
	out := make([]float64, n*n)
	for i, v := range d {
		out[i] = float64(v) / 3
	}
	return out
}

// ---------- Malla ----------

type reliefMesh struct {
	pos, nrm, uv []float32
	tan          []float32 // tangentes (para el mapa de normales)
	idx          []uint32  // delante y borde (material de la foto)
	back         []uint32  // espalda (material suavizado)
}

// buildReliefMesh: rejilla G×G sobre el personaje, delante y detrás, con un
// borde que cierra el sólido. Los puntos del contorno se ajustan a la
// silueta para que no quede en escalera.
func buildReliefMesh(mask []float32, depth, backDepth []float64, n, G int) *reliefMesh {
	md := make([]float64, n*n)
	for i, v := range mask {
		md[i] = float64(v)
	}
	sample := func(a []float64, u, v float64) float64 {
		return bilinearF(a, n, u*float64(n)-.5, v*float64(n)-.5)
	}
	N := G + 1
	keep := make([]bool, N*N)
	mv := make([]float64, N*N)
	for j := 0; j < N; j++ {
		for i := 0; i < N; i++ {
			u, v := float64(i)/float64(G), float64(j)/float64(G)
			mv[j*N+i] = sample(md, u, v)
			keep[j*N+i] = mv[j*N+i] >= .5
		}
	}
	// Celdas: un triángulo entra si sus tres puntos son personaje.
	type tri [3]int
	var tris []tri
	for j := 0; j < G; j++ {
		for i := 0; i < G; i++ {
			tl, tr, bl, br := j*N+i, j*N+i+1, (j+1)*N+i, (j+1)*N+i+1
			if keep[tl] && keep[bl] && keep[br] {
				tris = append(tris, tri{tl, bl, br})
			}
			if keep[tl] && keep[br] && keep[tr] {
				tris = append(tris, tri{tl, br, tr})
			}
		}
	}
	// Aristas del contorno: las que solo tienen un triángulo.
	type edge struct{ a, b int }
	count := map[edge]int{}
	for _, t := range tris {
		for k := 0; k < 3; k++ {
			a, b := t[k], t[(k+1)%3]
			if a > b {
				a, b = b, a
			}
			count[edge{a, b}]++
		}
	}
	var rim []edge // en el sentido del triángulo (personaje a la izquierda)
	onRim := map[int]bool{}
	for _, t := range tris {
		for k := 0; k < 3; k++ {
			a, b := t[k], t[(k+1)%3]
			x, y := a, b
			if x > y {
				x, y = y, x
			}
			if count[edge{x, y}] == 1 {
				rim = append(rim, edge{a, b})
				onRim[a], onRim[b] = true, true
			}
		}
	}
	// Posiciones (u, v) de los puntos usados; los del contorno se acercan a
	// donde la silueta vale 0,5 mirando a sus vecinos de fuera.
	used := make([]int, N*N)
	for i := range used {
		used[i] = -1
	}
	cell := 1 / float64(G)
	var us, vs []float64
	order := []int{}
	for _, t := range tris {
		for _, p := range t {
			if used[p] < 0 {
				used[p] = len(order)
				order = append(order, p)
				i, j := p%N, p/N
				u, v := float64(i)*cell, float64(j)*cell
				if onRim[p] {
					var sx, sy, w float64
					for _, o := range [][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
						ii, jj := i+o[0], j+o[1]
						if ii < 0 || jj < 0 || ii >= N || jj >= N || keep[jj*N+ii] {
							continue
						}
						a, b := mv[p], mv[jj*N+ii]
						if a-b > 1e-6 {
							t := math.Min(.95, (a-.5)/(a-b))
							sx += float64(o[0]) * t
							sy += float64(o[1]) * t
							w++
						}
					}
					if w > 0 {
						u += sx / w * cell
						v += sy / w * cell
					}
				}
				us, vs = append(us, u), append(vs, v)
			}
		}
	}
	nv := len(order)
	m := &reliefMesh{}
	push := func(u, v, z float64) {
		m.pos = append(m.pos, float32(u-.5), float32(.5-v), float32(z))
		m.uv = append(m.uv, float32(u), float32(v))
	}
	for k := 0; k < nv; k++ {
		z := 0.0
		if !onRim[order[k]] {
			z = sample(depth, us[k], vs[k])
		}
		push(us[k], vs[k], z+.004) // un poco de grosor también en el borde
	}
	for k := 0; k < nv; k++ {
		z := 0.0
		if !onRim[order[k]] {
			z = sample(backDepth, us[k], vs[k])
		}
		push(us[k], vs[k], -z-.004)
	}
	for _, t := range tris {
		a, b, c := uint32(used[t[0]]), uint32(used[t[1]]), uint32(used[t[2]])
		m.idx = append(m.idx, a, b, c)
		m.back = append(m.back, a+uint32(nv), c+uint32(nv), b+uint32(nv))
	}
	for _, e := range rim {
		fa, fb := uint32(used[e.a]), uint32(used[e.b])
		ba, bb := fa+uint32(nv), fb+uint32(nv)
		m.idx = append(m.idx, fa, ba, bb, fa, bb, fb)
	}
	m.nrm = vertexNormals(m.pos, m.idx, m.back)
	// Tangentes: la u de la textura crece hacia +X en las dos caras; la v
	// hacia −Y, así que la espalda (que mira a −Z) tiene la otra mano.
	for k := 0; k < 2*nv; k++ {
		nx, ny, nz := float64(m.nrm[3*k]), float64(m.nrm[3*k+1]), float64(m.nrm[3*k+2])
		tx, ty, tz := 1-nx*nx, -nx*ny, -nx*nz
		l := math.Sqrt(tx*tx + ty*ty + tz*tz)
		if l < 1e-6 {
			tx, ty, tz, l = 0, 0, 1, 1
		}
		w := float32(1)
		if k >= nv {
			w = -1
		}
		m.tan = append(m.tan, float32(tx/l), float32(ty/l), float32(tz/l), w)
	}
	return m
}

// realScale pasa el modelo a metros con el tamaño de una persona real (la
// cabeza mide lo que una cabeza), centrado y apoyado en el suelo (y = 0),
// para que en realidad aumentada salga a su tamaño. Sin cara, la figura
// mide 1 m de alto.
func (m *reliefMesh) realScale(f *FaceMarks) {
	minX, maxX, minY, maxY := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for i := 0; i+2 < len(m.pos); i += 3 {
		x, y := float64(m.pos[i]), float64(m.pos[i+1])
		minX, maxX = math.Min(minX, x), math.Max(maxX, x)
		minY, maxY = math.Min(minY, y), math.Max(maxY, y)
	}
	h := maxY - minY
	if h <= 0 {
		return
	}
	s := 1 / h
	if f.valid() {
		s = headMeters / (2 * headHalfH * f.iod())
	}
	// Ni una miniatura ni un gigante (una cara sola mide lo que una cara).
	s = math.Max(.15/h, math.Min(2.2/h, s))
	cx := (minX + maxX) / 2
	for i := 0; i+2 < len(m.pos); i += 3 {
		m.pos[i] = float32((float64(m.pos[i]) - cx) * s)
		m.pos[i+1] = float32((float64(m.pos[i+1]) - minY) * s)
		m.pos[i+2] = float32(float64(m.pos[i+2]) * s)
	}
}

func vertexNormals(pos []float32, lists ...[]uint32) []float32 {
	acc := make([]float64, len(pos))
	for _, idx := range lists {
		for t := 0; t+2 < len(idx); t += 3 {
			a, b, c := int(idx[t])*3, int(idx[t+1])*3, int(idx[t+2])*3
			e1 := [3]float64{float64(pos[b] - pos[a]), float64(pos[b+1] - pos[a+1]), float64(pos[b+2] - pos[a+2])}
			e2 := [3]float64{float64(pos[c] - pos[a]), float64(pos[c+1] - pos[a+1]), float64(pos[c+2] - pos[a+2])}
			nx := e1[1]*e2[2] - e1[2]*e2[1]
			ny := e1[2]*e2[0] - e1[0]*e2[2]
			nz := e1[0]*e2[1] - e1[1]*e2[0]
			for _, p := range []int{a, b, c} {
				acc[p] += nx
				acc[p+1] += ny
				acc[p+2] += nz
			}
		}
	}
	out := make([]float32, len(pos))
	for i := 0; i+2 < len(acc); i += 3 {
		l := math.Sqrt(acc[i]*acc[i] + acc[i+1]*acc[i+1] + acc[i+2]*acc[i+2])
		if l < 1e-12 {
			out[i+2] = 1
			continue
		}
		out[i], out[i+1], out[i+2] = float32(acc[i]/l), float32(acc[i+1]/l), float32(acc[i+2]/l)
	}
	return out
}

// ---------- Texturas ----------

// opaque quita la transparencia (la textura de color va en JPG).
func opaque(img *image.RGBA) *image.RGBA {
	out := image.NewRGBA(img.Bounds())
	copy(out.Pix, img.Pix)
	for i := 0; i+3 < len(out.Pix); i += 4 {
		out.Pix[i+3] = 255
	}
	return out
}

func jpegBytes(img image.Image, q int) ([]byte, error) {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: q}); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// detailNormalMap: mapa de normales (espacio tangente) de los detalles finos
// de la foto: lo claro sobresale un poco y lo oscuro se hunde (pelo, pliegues
// de la ropa, poros), quitando antes las formas grandes.
func detailNormalMap(src *image.RGBA, S int) *image.RGBA {
	img := squareBase(src, S)
	lum := make([]float64, S*S)
	for i := range lum {
		p := img.Pix[i*4:]
		lum[i] = (.299*float64(p[0]) + .587*float64(p[1]) + .114*float64(p[2])) / 255
	}
	fine := boxMean(lum, S, 1)
	coarse := boxMean(boxMean(lum, S, max(3, S/48)), S, max(3, S/48))
	h := make([]float64, S*S)
	for i := range h {
		h[i] = fine[i] - coarse[i]
	}
	out := image.NewRGBA(image.Rect(0, 0, S, S))
	at := func(x, y int) float64 {
		x = max(0, min(S-1, x))
		y = max(0, min(S-1, y))
		return h[y*S+x]
	}
	const k = 6.0 // fuerza del relieve
	for y := 0; y < S; y++ {
		for x := 0; x < S; x++ {
			dx := (at(x+1, y) - at(x-1, y)) * k
			dy := (at(x, y+1) - at(x, y-1)) * k
			// v de la textura crece hacia abajo y la Y del modelo hacia arriba.
			nx, ny, nz := -dx, dy, 1.0
			l := math.Sqrt(nx*nx + ny*ny + nz*nz)
			o := y*out.Stride + x*4
			out.Pix[o] = uint8(math.Round((nx/l*.5 + .5) * 255))
			out.Pix[o+1] = uint8(math.Round((ny/l*.5 + .5) * 255))
			out.Pix[o+2] = uint8(math.Round((nz/l*.5 + .5) * 255))
			out.Pix[o+3] = 255
		}
	}
	return out
}

// backTexture: la espalda. Los colores del personaje muy suavizados (sin cara
// ni detalles de delante) y, en la cabeza, el color del pelo.
func backTexture(img *image.RGBA, mask []float32, f *FaceMarks) *image.RGBA {
	n := img.Bounds().Dx()
	ch := make([][]float64, 3)
	wgt := make([]float64, n*n)
	for i := range wgt {
		wgt[i] = float64(mask[i])
	}
	for c := 0; c < 3; c++ {
		ch[c] = make([]float64, n*n)
		for i := range wgt {
			ch[c][i] = float64(img.Pix[i*4+c]) * wgt[i]
		}
	}
	r := max(3, n/40)
	wb := boxMean(boxMean(wgt, n, r), n, r)
	for c := 0; c < 3; c++ {
		ch[c] = boxMean(boxMean(ch[c], n, r), n, r)
	}
	hx, hy, d, _, _ := bodyGeom(f)
	// Color del pelo: lo primero que hay de personaje por encima de la cabeza,
	// columna a columna.
	var hair [3]float64
	var hw float64
	band := max(2, n/50)
	for x := 0; x < n; x++ {
		u := (float64(x) + .5) / float64(n)
		if math.Abs(u-hx) > .6*d {
			continue
		}
		top := -1
		for y := 0; y < n && float64(y)/float64(n) < hy; y++ {
			if mask[y*n+x] >= .5 {
				top = y
				break
			}
		}
		if top < 0 {
			continue
		}
		for y := top; y < min(n, top+band); y++ {
			for c := 0; c < 3; c++ {
				hair[c] += float64(img.Pix[(y*n+x)*4+c])
			}
			hw++
		}
	}
	out := image.NewRGBA(image.Rect(0, 0, n, n))
	for y := 0; y < n; y++ {
		v := (float64(y) + .5) / float64(n)
		for x := 0; x < n; x++ {
			u := (float64(x) + .5) / float64(n)
			i := y*n + x
			var col [3]float64
			for c := 0; c < 3; c++ {
				if wb[i] > 1e-4 {
					col[c] = ch[c][i] / wb[i]
				} else {
					col[c] = float64(img.Pix[i*4+c])
				}
			}
			if hw > 0 {
				k := .9 * smoothstep(1.35, .6, math.Hypot((u-hx)/(1.2*d), (v-hy+.3*d)/(1.75*d)))
				for c := 0; c < 3; c++ {
					col[c] = col[c]*(1-k) + hair[c]/hw*k
				}
			}
			for c := 0; c < 3; c++ {
				out.Pix[i*4+c] = uint8(math.Max(0, math.Min(255, col[c]*.85)))
			}
			out.Pix[i*4+3] = 255
		}
	}
	return out
}

// ---------- GLB ----------

func writeGLB(m *reliefMesh, name string, colorJPG, normPNG, backJPG []byte) ([]byte, error) {
	var bin bytes.Buffer
	type view struct {
		Buffer     int `json:"buffer"`
		ByteOffset int `json:"byteOffset"`
		ByteLength int `json:"byteLength"`
		Target     int `json:"target,omitempty"`
	}
	var views []view
	addView := func(data any, target int) int {
		for bin.Len()%4 != 0 {
			bin.WriteByte(0)
		}
		off := bin.Len()
		switch d := data.(type) {
		case []byte:
			bin.Write(d)
		default:
			_ = binary.Write(&bin, binary.LittleEndian, d)
		}
		views = append(views, view{0, off, bin.Len() - off, target})
		return len(views) - 1
	}
	nv := len(m.pos) / 3
	mn := []float32{math.MaxFloat32, math.MaxFloat32, math.MaxFloat32}
	mx := []float32{-math.MaxFloat32, -math.MaxFloat32, -math.MaxFloat32}
	for i := 0; i < nv; i++ {
		for c := 0; c < 3; c++ {
			mn[c] = min(mn[c], m.pos[i*3+c])
			mx[c] = max(mx[c], m.pos[i*3+c])
		}
	}
	vPos := addView(m.pos, 34962)
	vNrm := addView(m.nrm, 34962)
	vUV := addView(m.uv, 34962)
	vTan := addView(m.tan, 34962)
	vIdx := addView(m.idx, 34963)
	vBack := addView(m.back, 34963)
	vCol := addView(colorJPG, 0)
	vNor := addView(normPNG, 0)
	vBk := addView(backJPG, 0)
	for bin.Len()%4 != 0 {
		bin.WriteByte(0)
	}
	if name == "" {
		name = "Avatar"
	}
	doc := map[string]any{
		"asset":  map[string]any{"version": "2.0", "generator": "Infinito Avatares " + avatarVersion},
		"scene":  0,
		"scenes": []any{map[string]any{"name": name, "nodes": []int{0}}},
		"nodes":  []any{map[string]any{"name": name, "mesh": 0}},
		"meshes": []any{map[string]any{"name": name, "primitives": []any{
			map[string]any{"attributes": map[string]int{"POSITION": 0, "NORMAL": 1, "TEXCOORD_0": 2, "TANGENT": 5}, "indices": 3, "material": 0, "mode": 4},
			map[string]any{"attributes": map[string]int{"POSITION": 0, "NORMAL": 1, "TEXCOORD_0": 2, "TANGENT": 5}, "indices": 4, "material": 1, "mode": 4},
		}}},
		"accessors": []any{
			map[string]any{"bufferView": vPos, "componentType": 5126, "count": nv, "type": "VEC3", "min": mn, "max": mx},
			map[string]any{"bufferView": vNrm, "componentType": 5126, "count": nv, "type": "VEC3"},
			map[string]any{"bufferView": vUV, "componentType": 5126, "count": nv, "type": "VEC2"},
			map[string]any{"bufferView": vIdx, "componentType": 5125, "count": len(m.idx), "type": "SCALAR"},
			map[string]any{"bufferView": vBack, "componentType": 5125, "count": len(m.back), "type": "SCALAR"},
			map[string]any{"bufferView": vTan, "componentType": 5126, "count": nv, "type": "VEC4"},
		},
		"materials": []any{
			map[string]any{"name": "Foto", "pbrMetallicRoughness": map[string]any{
				"baseColorTexture": map[string]int{"index": 0}, "metallicFactor": 0, "roughnessFactor": .72},
				"normalTexture": map[string]any{"index": 1, "scale": 1}},
			map[string]any{"name": "Espalda", "pbrMetallicRoughness": map[string]any{
				"baseColorTexture": map[string]int{"index": 2}, "metallicFactor": 0, "roughnessFactor": .85}},
		},
		"textures": []any{
			map[string]int{"sampler": 0, "source": 0},
			map[string]int{"sampler": 0, "source": 1},
			map[string]int{"sampler": 0, "source": 2},
		},
		"samplers": []any{map[string]int{"magFilter": 9729, "minFilter": 9987, "wrapS": 33071, "wrapT": 33071}},
		"images": []any{
			map[string]any{"bufferView": vCol, "mimeType": "image/jpeg", "name": "foto"},
			map[string]any{"bufferView": vNor, "mimeType": "image/png", "name": "relieve"},
			map[string]any{"bufferView": vBk, "mimeType": "image/jpeg", "name": "espalda"},
		},
		"bufferViews": views,
		"buffers":     []any{map[string]int{"byteLength": bin.Len()}},
	}
	js, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	for len(js)%4 != 0 {
		js = append(js, ' ')
	}
	var out bytes.Buffer
	total := 12 + 8 + len(js) + 8 + bin.Len()
	w := func(v uint32) { _ = binary.Write(&out, binary.LittleEndian, v) }
	w(0x46546C67) // "glTF"
	w(2)
	w(uint32(total))
	w(uint32(len(js)))
	w(0x4E4F534A) // "JSON"
	out.Write(js)
	w(uint32(bin.Len()))
	w(0x004E4942) // "BIN\0"
	out.Write(bin.Bytes())
	return out.Bytes(), nil
}

// ---------- En el paquete del avatar ----------

// makeAvatarModel crea (o rehace) modelo.glb dentro del paquete del avatar
// desde src (la imagen entera; nil = la guardada en el paquete).
func makeAvatarModel(a *Avatar, src image.Image) error {
	if src == nil {
		var err error
		if src, err = modelSource(a); err != nil {
			return err
		}
	}
	ensureFace(a, src, false)
	b, err := BuildAvatarGLB(src, a.Face, a.Name)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(avatarsDir(), a.ID, model3DFile), b, 0o644); err != nil {
		return err
	}
	a.Model = model3DFile
	return nil
}

// saveOriginal guarda la imagen entera (como mucho 1600 px de lado) en el
// paquete: la imagen fija va recortada a cuadrado y el modelo 3D necesita la
// figura completa (un cuerpo entero no cabe en el cuadrado de la cara).
func saveOriginal(a *Avatar, src image.Image) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 8 || h < 8 {
		return
	}
	sc := math.Min(1, 1600/float64(max(w, h)))
	W, H := max(1, int(float64(w)*sc+.5)), max(1, int(float64(h)*sc+.5))
	img := image.NewRGBA(image.Rect(0, 0, W, H))
	solid := true
	for y := 0; y < H; y++ {
		for x := 0; x < W; x++ {
			c := bilinear(src, b.Min.X, b.Min.Y, w, h, (float64(x)+.5)/sc-.5, (float64(y)+.5)/sc-.5)
			img.SetRGBA(x, y, c)
			solid = solid && c.A == 255
		}
	}
	name, data := "original.png", []byte(nil)
	var err error
	if solid {
		name = "original.jpg"
		data, err = jpegBytes(img, 92)
	} else {
		data, err = pngBytes(img)
	}
	if err != nil {
		return
	}
	if a.Original != "" && a.Original != name {
		if p, err := AvatarFile(a.ID, a.Original); err == nil {
			_ = os.Remove(p)
		}
	}
	if os.WriteFile(filepath.Join(avatarsDir(), a.ID, name), data, 0o644) == nil {
		a.Original = name
	}
}

// modelSource: la imagen entera del avatar o, en los que no la tienen
// (creados antes de la 1.15.0 o importados), la imagen fija.
func modelSource(a *Avatar) (image.Image, error) {
	if a.Original != "" {
		if p, err := AvatarFile(a.ID, a.Original); err == nil {
			if b, err := os.ReadFile(p); err == nil {
				if im, err := decodeImage(b); err == nil {
					return im, nil
				}
			}
		}
	}
	return stillImage(a)
}

// AvatarModel3D asegura el modelo 3D de un avatar (lo hace desde la imagen
// fija si falta o si rebuild) y, con save, guarda una copia en la carpeta de
// archivos y devuelve su nombre.
func AvatarModel3D(id string, rebuild, save bool) (string, error) {
	a, err := LoadAvatar(id)
	if err != nil {
		return "", err
	}
	p := filepath.Join(avatarsDir(), a.ID, model3DFile)
	if a.Model != "" {
		p = filepath.Join(avatarsDir(), a.ID, filepath.FromSlash(a.Model))
	}
	if _, err := os.Stat(p); rebuild || a.Model == "" || err != nil {
		if err := makeAvatarModel(a, nil); err != nil {
			return "", err
		}
		if err := a.save(); err != nil {
			return "", err
		}
		p = filepath.Join(avatarsDir(), a.ID, model3DFile)
	}
	if !save {
		return "", nil
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	return saveFile("avatar-"+a.ID, ".glb", b)
}
