package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "golang.org/x/image/webp"
)

// Crear un avatar animado a partir de una imagen, como hace Muse, pero sin IA:
// la imagen se anima en local con movimientos distintos para cada estado
// (respirar en reposo, balanceo al pensar, chispas al crear, salto y confeti
// al terminar…). Si hay ffmpeg los clips salen en MP4 H.264 como los de Muse;
// si no, en GIF animado. La IA (FreeLLMAPI) solo se usa si se pide: para crear
// una pose distinta por estado a partir de la misma imagen.

type AvatarCreateOpts struct {
	Name string
	// AI: pedir a FreeLLMAPI una pose distinta para algunos estados.
	AI bool
	// Style: si no está vacío (y AI), primero se pide a la IA la imagen en ese estilo.
	Style string
	// Format: "mp4", "gif" o "" (MP4 si hay ffmpeg, si no GIF).
	Format string
	// Progress recibe mensajes de lo que se está haciendo.
	Progress func(string)
}

func decodeImage(b []byte) (image.Image, error) {
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("no puedo leer la imagen (usa PNG, JPG, WebP o GIF): %v", err)
	}
	return img, nil
}

func writePNG(p string, img image.Image) error {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return err
	}
	return os.WriteFile(p, buf.Bytes(), 0o644)
}

// ffmpegPath: INFINITO_FFMPEG, el ffmpeg del sistema (salvo en la app de
// Android, que no ve ninguno) o el que viene en el paquete de Infinito.
func ffmpegPath() string {
	if p := os.Getenv("INFINITO_FFMPEG"); p != "" {
		return p
	}
	if !isTermuxRuntime() || isTermux() {
		if p, _ := exec.LookPath("ffmpeg"); p != "" {
			return p
		}
	}
	return bundledFFmpeg()
}

// ffmpegCommand prepara una llamada a ffmpeg. El de Termux incluido en la
// app de Android necesita sus bibliotecas (LD_LIBRARY_PATH del paquete).
func ffmpegCommand(ctx context.Context, ff string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, ff, args...)
	if ff != "" && ff == bundledFFmpeg() && isTermuxRuntime() {
		cmd.Env = nodeEnv()
	}
	return cmd
}

func runQuiet(name string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := ffmpegCommand(ctx, name, args...)
	var errb bytes.Buffer
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%v: %s", err, short(errb.String(), 300))
	}
	return nil
}

// ---------- Imagen base ----------

// squareBase recorta la imagen a un cuadrado (en retratos, centrado un poco
// hacia arriba, donde suele estar la cara) y la escala a size×size.
func squareBase(src image.Image, size int) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	side := min(w, h)
	x0 := b.Min.X + (w-side)/2
	y0 := b.Min.Y + (h-side)/5
	if h <= w {
		y0 = b.Min.Y
	}
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	sc := float64(side) / float64(size)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			c := bilinear(src, x0, y0, side, side, (float64(x)+.5)*sc-.5, (float64(y)+.5)*sc-.5)
			dst.SetRGBA(x, y, c)
		}
	}
	return dst
}

func bilinear(src image.Image, x0, y0, w, h int, fx, fy float64) color.RGBA {
	fx = math.Max(0, math.Min(float64(w-1), fx))
	fy = math.Max(0, math.Min(float64(h-1), fy))
	ix, iy := int(fx), int(fy)
	ax, ay := fx-float64(ix), fy-float64(iy)
	ix2, iy2 := min(ix+1, w-1), min(iy+1, h-1)
	var out [4]float64
	for k, p := range [4][3]float64{{float64(ix), float64(iy), (1 - ax) * (1 - ay)}, {float64(ix2), float64(iy), ax * (1 - ay)}, {float64(ix), float64(iy2), (1 - ax) * ay}, {float64(ix2), float64(iy2), ax * ay}} {
		_ = k
		r, g, b, a := src.At(x0+int(p[0]), y0+int(p[1])).RGBA()
		out[0] += float64(r>>8) * p[2]
		out[1] += float64(g>>8) * p[2]
		out[2] += float64(b>>8) * p[2]
		out[3] += float64(a>>8) * p[2]
	}
	return color.RGBA{uint8(out[0] + .5), uint8(out[1] + .5), uint8(out[2] + .5), uint8(out[3] + .5)}
}

// borderColor: color del fondo de los clips, la mediana del borde de arriba y
// de los lados (abajo suele estar el cuerpo).
func borderColor(img *image.RGBA) color.RGBA {
	b := img.Bounds()
	var rs, gs, bs []int
	add := func(x, y int) {
		c := img.RGBAAt(x, y)
		if c.A < 128 {
			return
		}
		rs, gs, bs = append(rs, int(c.R)), append(gs, int(c.G)), append(bs, int(c.B))
	}
	for x := b.Min.X; x < b.Max.X; x++ {
		add(x, b.Min.Y)
	}
	for y := b.Min.Y; y < b.Min.Y+b.Dy()*2/3; y++ {
		add(b.Min.X, y)
		add(b.Max.X-1, y)
	}
	if len(rs) == 0 {
		return color.RGBA{0xe7, 0xde, 0xff, 0xff}
	}
	med := func(v []int) uint8 { sort.Ints(v); return uint8(v[len(v)/2]) }
	return color.RGBA{med(rs), med(gs), med(bs), 255}
}

// featherEdges difumina el borde de la imagen para que, al moverse, no se vea
// el recuadro sobre el fondo.
func featherEdges(img *image.RGBA) {
	n := img.Bounds().Dx()
	f := float64(n) * .07
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			d := math.Min(math.Min(float64(x)+.5, float64(n-x)-.5), math.Min(float64(y)+.5, float64(n-y)-.5))
			if d >= f {
				continue
			}
			k := ease(d / f)
			i := y*img.Stride + x*4
			for c := 0; c < 4; c++ {
				img.Pix[i+c] = uint8(float64(img.Pix[i+c]) * k)
			}
		}
	}
}

// ---------- Movimientos por estado ----------

type pose struct {
	scale, rot, dx, dy, alpha float64 // rot en radianes; dx, dy en fracción del lado
}

type motion struct {
	seconds float64
	pose    func(t float64) pose // t en [0,1)
	overlay func(dst *image.RGBA, t float64, accent color.RGBA)
}

func ease(t float64) float64 { return t * t * (3 - 2*t) }

var motions = map[string]motion{
	// Reposo: respira despacio y se balancea un poco.
	"idle": {seconds: 4, pose: func(t float64) pose {
		s := math.Sin(2 * math.Pi * t)
		return pose{scale: 1 + .018*s, rot: .012 * math.Sin(2*math.Pi*t+1), dy: -.008 * s, alpha: 1}
	}},
	// Despertando: aparece, crece con un pequeño rebote y se asienta.
	"waking": {seconds: 2.4, pose: func(t float64) pose {
		if t < .55 {
			u := ease(t / .55)
			return pose{scale: .82 + .22*u, dy: .06 * (1 - u), alpha: u}
		}
		u := (t - .55) / .45
		return pose{scale: 1.04 - .04*ease(u) + .01*math.Sin(2*math.Pi*u), alpha: 1}
	}, overlay: func(d *image.RGBA, t float64, ac color.RGBA) {
		if t < .5 {
			ring(d, .5, .5, .30+.25*t, 1-2*t, ac)
		}
	}},
	// Pensando: se mece de lado a lado y aparecen tres puntos.
	"working": {seconds: 2, pose: func(t float64) pose {
		s := math.Sin(2 * math.Pi * t)
		return pose{scale: 1, rot: .045 * s, dx: .012 * s, dy: -.012 * math.Abs(math.Cos(2*math.Pi*t)), alpha: 1}
	}, overlay: func(d *image.RGBA, t float64, ac color.RGBA) {
		bubbleDots(d, t, ac)
	}},
	// Esperando a sus ayudantes: tres satélites dan vueltas alrededor.
	"waiting_for_subagents": {seconds: 3, pose: func(t float64) pose {
		return pose{scale: .97 + .01*math.Sin(4*math.Pi*t), rot: .02 * math.Sin(2*math.Pi*t), alpha: 1}
	}, overlay: func(d *image.RGBA, t float64, ac color.RGBA) {
		for k := 0; k < 3; k++ {
			a := 2*math.Pi*t + float64(k)*2*math.Pi/3
			disc(d, .5+.42*math.Cos(a), .5+.42*math.Sin(a)*.35+.08, .035, 1, ac)
		}
	}},
	// Creando algo: se inclina hacia delante y salen chispas.
	"making_something": {seconds: 2.5, pose: func(t float64) pose {
		s := math.Sin(2 * math.Pi * t)
		return pose{scale: 1.02 + .02*math.Sin(4*math.Pi*t), rot: .03 * s, dy: .01 * s, alpha: 1}
	}, overlay: func(d *image.RGBA, t float64, ac color.RGBA) {
		for k := 0; k < 5; k++ {
			ph := math.Mod(t+float64(k)/5, 1)
			a := float64(k)*1.9 + ph*1.2
			r := .25 + .22*ph
			star(d, .5+r*math.Cos(a), .55-r*math.Sin(a)*.9, .05*(1-ph)+.015, 1-ph, color.RGBA{255, 214, 90, 255})
		}
	}},
	// ¡Hecho!: salta, crece y cae confeti.
	"milestone_level_up": {seconds: 2.4, pose: func(t float64) pose {
		jump := 0.0
		if t < .5 {
			jump = math.Sin(math.Pi * t / .5)
		}
		return pose{scale: 1 + .06*jump, rot: .05 * math.Sin(6*math.Pi*t) * (1 - t), dy: -.09 * jump, alpha: 1}
	}, overlay: func(d *image.RGBA, t float64, ac color.RGBA) {
		cols := []color.RGBA{{255, 99, 132, 255}, {255, 205, 86, 255}, {75, 192, 192, 255}, {54, 162, 235, 255}, {153, 102, 255, 255}, ac}
		for k := 0; k < 26; k++ {
			x := math.Mod(float64(k)*.381966+.05, 1)
			y := math.Mod(t*1.3+float64(k)*.137, 1.2) - .1
			rect(d, x+.02*math.Sin(10*t+float64(k)), y, .018, .03, cols[k%len(cols)])
		}
		if t < .45 {
			ring(d, .5, .5, .2+.6*t, 1-t/.45, color.RGBA{255, 214, 90, 255})
		}
	}},
}

// clipStates: estados que llevan clip propio (connecting usa idle y
// waiting_for_subagents tiene el suyo aunque Muse reutilice working).
var clipStates = []string{"waking", "idle", "working", "waiting_for_subagents", "making_something", "milestone_level_up"}

// renderFrame dibuja un fotograma: fondo, la imagen transformada y los adornos.
func renderFrame(dst, base *image.RGBA, bg color.RGBA, p pose) {
	n := dst.Bounds().Dx()
	bs := base.Bounds().Dx()
	draw.Draw(dst, dst.Bounds(), &image.Uniform{bg}, image.Point{}, draw.Src)
	// El personaje ocupa el 90 % para dejar sitio al movimiento.
	sc := p.scale * .9 * float64(n) / float64(bs)
	cos, sin := math.Cos(-p.rot), math.Sin(-p.rot)
	cx := float64(n)/2 + p.dx*float64(n)
	cy := float64(n)/2 + p.dy*float64(n)
	half := float64(bs) / 2
	pix := dst.Pix
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			ux, uy := (float64(x)+.5-cx)/sc, (float64(y)+.5-cy)/sc
			sx, sy := ux*cos-uy*sin+half-.5, ux*sin+uy*cos+half-.5
			if sx < -1 || sy < -1 || sx > float64(bs) || sy > float64(bs) {
				continue
			}
			c := bilinearRGBA(base, sx, sy)
			a := float64(c.A) / 255 * p.alpha
			if a <= 0 {
				continue
			}
			i := y*dst.Stride + x*4
			pix[i] = uint8(float64(c.R)*a + float64(pix[i])*(1-a) + .5)
			pix[i+1] = uint8(float64(c.G)*a + float64(pix[i+1])*(1-a) + .5)
			pix[i+2] = uint8(float64(c.B)*a + float64(pix[i+2])*(1-a) + .5)
		}
	}
}

func bilinearRGBA(src *image.RGBA, fx, fy float64) color.RGBA {
	w := src.Bounds().Dx()
	in := func(x, y int) (float64, float64, float64, float64) {
		if x < 0 || y < 0 || x >= w || y >= w {
			return 0, 0, 0, 0
		}
		i := y*src.Stride + x*4
		return float64(src.Pix[i]), float64(src.Pix[i+1]), float64(src.Pix[i+2]), float64(src.Pix[i+3])
	}
	x0, y0 := int(math.Floor(fx)), int(math.Floor(fy))
	ax, ay := fx-float64(x0), fy-float64(y0)
	var r, g, b, a float64
	for _, q := range [4][3]float64{{0, 0, (1 - ax) * (1 - ay)}, {1, 0, ax * (1 - ay)}, {0, 1, (1 - ax) * ay}, {1, 1, ax * ay}} {
		cr, cg, cb, ca := in(x0+int(q[0]), y0+int(q[1]))
		// image.RGBA guarda el color premultiplicado por el alfa.
		r += cr * q[2]
		g += cg * q[2]
		b += cb * q[2]
		a += ca * q[2]
	}
	if a <= 0 {
		return color.RGBA{}
	}
	return color.RGBA{uint8(math.Min(255, r*255/a+.5)), uint8(math.Min(255, g*255/a+.5)), uint8(math.Min(255, b*255/a+.5)), uint8(a + .5)}
}

// ---------- Adornos (coordenadas en fracción del lado) ----------

func blend(d *image.RGBA, x, y int, c color.RGBA, a float64) {
	if !(image.Point{x, y}.In(d.Bounds())) || a <= 0 {
		return
	}
	a = math.Min(1, a)
	i := y*d.Stride + x*4
	d.Pix[i] = uint8(float64(c.R)*a + float64(d.Pix[i])*(1-a))
	d.Pix[i+1] = uint8(float64(c.G)*a + float64(d.Pix[i+1])*(1-a))
	d.Pix[i+2] = uint8(float64(c.B)*a + float64(d.Pix[i+2])*(1-a))
}

func disc(d *image.RGBA, fx, fy, fr, alpha float64, c color.RGBA) {
	n := float64(d.Bounds().Dx())
	cx, cy, r := fx*n, fy*n, fr*n
	for y := int(cy - r - 1); y <= int(cy+r+1); y++ {
		for x := int(cx - r - 1); x <= int(cx+r+1); x++ {
			dd := math.Hypot(float64(x)+.5-cx, float64(y)+.5-cy)
			blend(d, x, y, c, alpha*math.Max(0, math.Min(1, r-dd+.5)))
		}
	}
}

func ring(d *image.RGBA, fx, fy, fr, alpha float64, c color.RGBA) {
	n := float64(d.Bounds().Dx())
	cx, cy, r := fx*n, fy*n, fr*n
	wdt := math.Max(2, n/90)
	for y := int(cy - r - wdt); y <= int(cy+r+wdt); y++ {
		for x := int(cx - r - wdt); x <= int(cx+r+wdt); x++ {
			dd := math.Abs(math.Hypot(float64(x)+.5-cx, float64(y)+.5-cy) - r)
			blend(d, x, y, c, alpha*math.Max(0, math.Min(1, wdt/2-dd+.5)))
		}
	}
}

func star(d *image.RGBA, fx, fy, fr, alpha float64, c color.RGBA) {
	n := float64(d.Bounds().Dx())
	cx, cy, r := fx*n, fy*n, fr*n
	for y := int(cy - r - 1); y <= int(cy+r+1); y++ {
		for x := int(cx - r - 1); x <= int(cx+r+1); x++ {
			ux, uy := math.Abs(float64(x)+.5-cx)/r, math.Abs(float64(y)+.5-cy)/r
			// Estrella de cuatro puntas: |x|^.5 + |y|^.5 <= 1.
			v := math.Sqrt(ux) + math.Sqrt(uy)
			blend(d, x, y, c, alpha*math.Max(0, math.Min(1, (1-v)*r/2+.5)))
		}
	}
}

func rect(d *image.RGBA, fx, fy, fw, fh float64, c color.RGBA) {
	n := float64(d.Bounds().Dx())
	for y := int(fy * n); y < int((fy+fh)*n); y++ {
		for x := int(fx * n); x < int((fx+fw)*n); x++ {
			blend(d, x, y, c, 1)
		}
	}
}

func bubbleDots(d *image.RGBA, t float64, ac color.RGBA) {
	disc(d, .80, .17, .085, .92, color.RGBA{255, 255, 255, 255})
	for k := 0; k < 3; k++ {
		ph := math.Max(0, math.Sin(2*math.Pi*(t-float64(k)*.15)))
		disc(d, .745+float64(k)*.055, .17-.02*ph, .018, .5+.5*ph, ac)
	}
}

// ---------- Codificación ----------

// buildPalette: 256 colores por corte de mediana sobre los fotogramas.
func buildPalette(frames []*image.RGBA) color.Palette {
	type px struct{ r, g, b uint8 }
	var pts []px
	for _, f := range frames {
		p := f.Pix
		step := max(4, len(p)/4/12000*4)
		for i := 0; i+3 < len(p); i += step {
			pts = append(pts, px{p[i], p[i+1], p[i+2]})
		}
	}
	boxes := [][]px{pts}
	for len(boxes) < 256 {
		// Partir la caja con más rango.
		bi, bc, br := -1, 0, -1
		for i, b := range boxes {
			if len(b) < 2 {
				continue
			}
			var lo, hi [3]int
			lo = [3]int{255, 255, 255}
			for _, p := range b {
				for c, v := range [3]int{int(p.r), int(p.g), int(p.b)} {
					lo[c], hi[c] = min(lo[c], v), max(hi[c], v)
				}
			}
			for c := 0; c < 3; c++ {
				if hi[c]-lo[c] > br {
					bi, bc, br = i, c, hi[c]-lo[c]
				}
			}
		}
		if bi < 0 || br == 0 {
			break
		}
		b := boxes[bi]
		sort.Slice(b, func(i, j int) bool {
			return [3]uint8{b[i].r, b[i].g, b[i].b}[bc] < [3]uint8{b[j].r, b[j].g, b[j].b}[bc]
		})
		m := len(b) / 2
		boxes[bi] = b[:m]
		boxes = append(boxes, b[m:])
	}
	pal := color.Palette{}
	for _, b := range boxes {
		if len(b) == 0 {
			continue
		}
		var r, g, bl int
		for _, p := range b {
			r += int(p.r)
			g += int(p.g)
			bl += int(p.b)
		}
		n := len(b)
		pal = append(pal, color.RGBA{uint8(r / n), uint8(g / n), uint8(bl / n), 255})
	}
	if len(pal) == 0 {
		pal = append(pal, color.RGBA{0, 0, 0, 255})
	}
	return pal
}

func encodeGIF(frames []*image.RGBA, fps int) ([]byte, error) {
	pal := buildPalette(frames)
	// Tabla de 15 bits → índice, para no buscar el color más cercano en cada píxel.
	var lut [1 << 15]uint8
	var done [1 << 15]bool
	g := &gif.GIF{LoopCount: 0}
	delay := int(math.Round(100 / float64(fps)))
	for _, f := range frames {
		b := f.Bounds()
		pi := image.NewPaletted(b, pal)
		for y := 0; y < b.Dy(); y++ {
			for x := 0; x < b.Dx(); x++ {
				i := y*f.Stride + x*4
				k := int(f.Pix[i]>>3)<<10 | int(f.Pix[i+1]>>3)<<5 | int(f.Pix[i+2]>>3)
				if !done[k] {
					lut[k] = uint8(pal.Index(color.RGBA{f.Pix[i] | 4, f.Pix[i+1] | 4, f.Pix[i+2] | 4, 255}))
					done[k] = true
				}
				pi.Pix[y*pi.Stride+x] = lut[k]
			}
		}
		g.Image = append(g.Image, pi)
		g.Delay = append(g.Delay, delay)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func encodeMP4(ff string, frames []*image.RGBA, fps int, out string) error {
	n := frames[0].Bounds().Dx()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := ffmpegCommand(ctx, ff, "-y", "-loglevel", "error", "-f", "rawvideo", "-pix_fmt", "rgba",
		"-s", fmt.Sprintf("%dx%d", n, n), "-r", fmt.Sprint(fps), "-i", "-",
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-pix_fmt", "yuv420p", "-movflags", "+faststart", "-an", out)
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
		for _, f := range frames {
			if _, err := stdin.Write(f.Pix); err != nil {
				break
			}
		}
		stdin.Close()
	}()
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("ffmpeg: %v %s", err, short(errb.String(), 300))
	}
	return nil
}

// clipSetup decide el formato de los clips (mp4 si hay ffmpeg, si no gif),
// su tamaño y sus fotogramas por segundo.
func clipSetup(format string) (string, string, int, int, error) {
	ff := ffmpegPath()
	if format == "" {
		format = "gif"
		if ff != "" {
			format = "mp4"
		}
	}
	if format != "mp4" && format != "gif" {
		return "", "", 0, 0, errors.New("formato no válido: usa mp4 o gif")
	}
	if format == "mp4" && ff == "" {
		return "", "", 0, 0, errors.New("para MP4 hace falta ffmpeg (viene en el paquete completo de Infinito; en Termux también vale pkg install ffmpeg); elige GIF")
	}
	if format == "gif" {
		return format, ff, 320, 15, nil
	}
	return format, ff, 480, 25, nil
}

// writeClipFile codifica los fotogramas y los guarda en dir/rel (sin dejar
// archivos a medias si algo falla).
func writeClipFile(dir, rel, format, ff string, frames []*image.RGBA, fps int) error {
	out := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	if format == "mp4" {
		if err := encodeMP4(ff, frames, fps, out+".tmp.mp4"); err != nil {
			return err
		}
	} else {
		b, err := encodeGIF(frames, fps)
		if err != nil {
			return err
		}
		if err := os.WriteFile(out+".tmp.mp4", b, 0o644); err != nil {
			return err
		}
	}
	return os.Rename(out+".tmp.mp4", out)
}

func renderClip(base *image.RGBA, state string, size, fps int, bg, accent color.RGBA, face *FaceMarks) []*image.RGBA {
	m := motions[state]
	return renderMotion(base, m, size, fps, bg, accent, face, func(t float64) (float64, float64) { return expressionAt(state, t, m.seconds) })
}

// renderMotion dibuja los fotogramas de un movimiento; si se conoce la cara,
// además parpadea y mueve la boca según expr (segundos → ojos, boca).
func renderMotion(base *image.RGBA, m motion, size, fps int, bg, accent color.RGBA, face *FaceMarks, expr func(float64) (float64, float64)) []*image.RGBA {
	nf := int(m.seconds * float64(fps))
	frames := make([]*image.RGBA, nf)
	var work *image.RGBA
	if face.valid() {
		work = image.NewRGBA(base.Bounds())
	}
	for i := range frames {
		t := float64(i) / float64(nf)
		f := image.NewRGBA(image.Rect(0, 0, size, size))
		src := base
		if work != nil {
			open, mouth := expr(t * m.seconds)
			faceFrame(work, base, face, open, mouth)
			src = work
		}
		renderFrame(f, src, bg, m.pose(t))
		if m.overlay != nil {
			m.overlay(f, t, accent)
		}
		frames[i] = f
	}
	return frames
}

// CreateAvatarFromImage crea un avatar animado (paquete Muse) desde una imagen.
func (c *Core) CreateAvatarFromImage(ctx context.Context, img []byte, o AvatarCreateOpts) (*Avatar, []string, error) {
	src, err := decodeImage(img)
	if err != nil {
		return nil, nil, err
	}
	name := strings.TrimSpace(o.Name)
	if name == "" {
		name = "Mi avatar"
	}
	var notes []string
	if o.AI && strings.TrimSpace(o.Style) != "" {
		if err := c.ensureFreeLLMAPI(ctx, o.Progress); err != nil {
			return nil, nil, err
		}
		o.say("La IA está redibujando la imagen en el estilo pedido…")
		if s, err := c.aiEditImage(ctx, img, "Redraw this exact character as an avatar portrait in this style: "+o.Style+". Keep the identity, centered, head and shoulders, plain simple background."); err != nil {
			notes = append(notes, "Estilo con IA: "+err.Error()+" (uso la imagen original)")
		} else {
			src = s
		}
	}
	if err := os.MkdirAll(avatarsDir(), 0o755); err != nil {
		return nil, nil, err
	}
	a := &Avatar{ID: newAvatarID(name), Name: short(name, 60), States: map[string]string{}, Source: "creado en local (sin IA)", Created: time.Now()}
	if o.AI {
		a.Source = "creado con poses de IA (FreeLLMAPI)"
	}
	dir := filepath.Join(avatarsDir(), a.ID)
	if err := os.MkdirAll(filepath.Join(dir, "animations"), 0o755); err != nil {
		return nil, nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(dir)
		}
	}()
	if err := writePNG(filepath.Join(dir, "avatar.png"), squareBase(src, 720)); err != nil {
		return nil, nil, err
	}
	a.Still = "avatar.png"
	n, err := c.animateStates(ctx, a, src, clipStates, o)
	notes = append(notes, n...)
	if err != nil {
		return nil, nil, err
	}
	if err := a.save(); err != nil {
		return nil, nil, err
	}
	ok = true
	return a, notes, nil
}

func (o AvatarCreateOpts) say(s string) {
	if o.Progress != nil {
		o.Progress(s)
	}
}

// animateStates crea (o rehace) los clips de los estados pedidos a partir de
// src. Con o.AI, la IA dibuja antes la pose de los estados que la tienen.
func (c *Core) animateStates(ctx context.Context, a *Avatar, src image.Image, states []string, o AvatarCreateOpts) ([]string, error) {
	var notes []string
	c.waitInstall(ctx, o.say)
	format, ff, size, fps, err := clipSetup(o.Format)
	if err != nil {
		return nil, err
	}
	poses := map[string]image.Image{}
	if o.AI {
		var srcPNG []byte
		for _, st := range states {
			prompt, ok := aiPosePrompt[st]
			if !ok {
				continue
			}
			if srcPNG == nil {
				if err := c.ensureFreeLLMAPI(ctx, o.Progress); err != nil {
					return nil, err
				}
				srcPNG, _ = pngBytes(squareBase(src, 768))
			}
			o.say("La IA está creando la pose «" + avatarStateLabel[st] + "»…")
			p, err := c.aiEditImage(ctx, srcPNG, prompt)
			if err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				notes = append(notes, "Pose «"+avatarStateLabel[st]+"» con IA: "+err.Error()+" (uso la imagen original)")
				continue
			}
			poses[st] = p
		}
	}
	dir := filepath.Join(avatarsDir(), a.ID)
	if err := os.MkdirAll(filepath.Join(dir, "animations"), 0o755); err != nil {
		return nil, err
	}
	var plain *image.RGBA
	ensureFace(a, src, false)
	bg := borderColor(squareBase(src, 128))
	accent := color.RGBA{0x5b, 0x3f, 0xd6, 255}
	for _, st := range states {
		if _, ok := motions[st]; !ok {
			continue
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		o.say("Animando «" + avatarStateLabel[st] + "»…")
		var base *image.RGBA
		face := a.Face
		if p, ok := poses[st]; ok {
			base = squareBase(p, size)
			featherEdges(base)
			face = detectFace(p) // la pose de la IA tiene la cara en otro sitio
		} else {
			if plain == nil {
				plain = squareBase(src, size)
				featherEdges(plain)
			}
			base = plain
		}
		frames := renderClip(base, st, size, fps, bg, accent, face)
		rel := "animations/" + strings.ReplaceAll(st, "_", "-") + "." + format
		if old := a.States[st]; old != "" && old != rel {
			_ = removeIfUnused(a, old, st)
		}
		if err := writeClipFile(dir, rel, format, ff, frames, fps); err != nil {
			return nil, err
		}
		a.States[st] = rel
	}
	return notes, nil
}

// ---------- Editor ----------

// stillImage carga la imagen fija del avatar (o, si no se puede leer, el
// primer fotograma del clip idle).
func stillImage(a *Avatar) (image.Image, error) {
	for _, rel := range []string{a.Still, a.Clip("idle", false)} {
		if rel == "" {
			continue
		}
		p, err := AvatarFile(a.ID, rel)
		if err != nil {
			continue
		}
		if b, err := os.ReadFile(p); err == nil {
			if im, err := decodeImage(b); err == nil {
				return im, nil
			}
		}
		if l := clipImagesSize(p, 1, 720); len(l) > 0 {
			return l[0], nil
		}
	}
	return nil, errors.New("no puedo leer la imagen de este avatar: cámbiala por una PNG, JPG o WebP")
}

// ReanimateAvatar rehace en local (o con poses de IA) los clips de unos estados
// a partir de la imagen fija. states vacío = todos.
func (c *Core) ReanimateAvatar(ctx context.Context, id string, states []string, o AvatarCreateOpts) ([]string, error) {
	a, err := LoadAvatar(id)
	if err != nil {
		return nil, err
	}
	if len(states) == 0 {
		states = clipStates
	}
	for _, s := range states {
		if _, ok := motions[s]; !ok {
			return nil, fmt.Errorf("estado desconocido: %s", s)
		}
	}
	src, err := stillImage(a)
	if err != nil {
		return nil, err
	}
	notes, err := c.animateStates(ctx, a, src, states, o)
	if err != nil {
		return nil, err
	}
	return notes, a.save()
}

// SetAvatarClip pone un archivo propio como clip de un estado (dark = variante oscura).
func SetAvatarClip(id, state string, dark bool, name string, data []byte) error {
	a, err := LoadAvatar(id)
	if err != nil {
		return err
	}
	if !contains(avatarStates, state) {
		return fmt.Errorf("estado desconocido: %s", state)
	}
	ext := strings.ToLower(filepath.Ext(name))
	if !clipExts[ext] && !imageExts[ext] {
		return errors.New("usa un vídeo (.mp4, .webm) o una imagen animada (.gif, .webp)")
	}
	rel := "animations/" + strings.ReplaceAll(state, "_", "-")
	m := a.States
	if dark {
		rel += "-dark"
		if a.Dark == nil {
			a.Dark = map[string]string{}
		}
		m = a.Dark
	}
	rel += ext
	p, _ := AvatarFile(id, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if old := m[state]; old != "" && old != rel {
		m[state] = ""
		_ = removeIfUnused(a, old, "")
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		return err
	}
	m[state] = rel
	return a.save()
}

// RemoveAvatarClip quita el clip de un estado (pasa a usar el de respaldo).
func RemoveAvatarClip(id, state string, dark bool) error {
	a, err := LoadAvatar(id)
	if err != nil {
		return err
	}
	m := a.States
	if dark {
		m = a.Dark
	}
	old := m[state]
	if old == "" {
		return nil
	}
	delete(m, state)
	_ = removeIfUnused(a, old, "")
	return a.save()
}

// SetAvatarStill cambia la imagen fija.
func SetAvatarStill(id, name string, data []byte) error {
	a, err := LoadAvatar(id)
	if err != nil {
		return err
	}
	im, err := decodeImage(data)
	if err != nil {
		return err
	}
	p, _ := AvatarFile(id, "avatar.png")
	if err := writePNG(p+".tmp", squareBase(im, 720)); err != nil {
		return err
	}
	if a.Still != "" && a.Still != "avatar.png" {
		old := a.Still
		a.Still = ""
		_ = removeIfUnused(a, old, "")
	}
	if err := os.Rename(p+".tmp", p); err != nil {
		return err
	}
	a.Still = "avatar.png"
	a.Face, a.FaceChecked = nil, false // otra imagen: otra cara
	ensureFace(a, nil, true)
	_ = name
	return a.save()
}

// removeIfUnused borra un archivo del avatar si ningún otro estado lo usa.
func removeIfUnused(a *Avatar, rel, except string) error {
	if a.Still == rel {
		return nil
	}
	for s, f := range a.States {
		if f == rel && s != except {
			return nil
		}
	}
	for _, f := range a.Dark {
		if f == rel {
			return nil
		}
	}
	p, err := AvatarFile(a.ID, rel)
	if err != nil {
		return err
	}
	return os.Remove(p)
}

// ensureFreeLLMAPI instala (si hace falta) y arranca FreeLLMAPI para usar la IA.
func (c *Core) ensureFreeLLMAPI(ctx context.Context, progress func(string)) error {
	say := func(s string) {
		if progress != nil {
			progress(s)
		}
	}
	base, key := c.endpoint()
	quick := func() bool {
		cx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		_, err := listModels(cx, base, key)
		return err == nil
	}
	if quick() {
		return nil
	}
	if c.apps == nil {
		return errors.New("FreeLLMAPI no responde")
	}
	if !c.apps.Installed("freellmapi") {
		if !hasPack() {
			return errors.New("FreeLLMAPI no está instalado y esta versión no lo lleva dentro: usa la versión completa o crea el avatar sin IA")
		}
		say("Instalando FreeLLMAPI (solo la primera vez)…")
		c.Install()
	}
	deadline := time.Now().Add(6 * time.Minute)
	started := false
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		c.mu.Lock()
		installing, ierr := c.installing, c.installErr
		c.mu.Unlock()
		if ierr != "" {
			return errors.New("no se pudo instalar FreeLLMAPI: " + ierr)
		}
		if !installing {
			if !c.apps.Running("freellmapi") && !started {
				say("Arrancando FreeLLMAPI…")
				if err := c.apps.Start("freellmapi"); err != nil {
					return err
				}
				started = true
			}
			base, key = c.endpoint() // la clave se rellena al arrancar
			if quick() {
				return nil
			}
		}
		time.Sleep(2 * time.Second)
	}
	return errors.New("FreeLLMAPI no arrancó a tiempo")
}

var aiPosePrompt = map[string]string{
	"working":            "Same character, same art style and colors, thinking with a hand on the chin, looking slightly up, centered, plain simple background.",
	"making_something":   "Same character, same art style and colors, happily crafting something glowing in their hands, centered, plain simple background.",
	"milestone_level_up": "Same character, same art style and colors, celebrating with both arms raised and a big smile, centered, plain simple background.",
}

func pngBytes(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	err := png.Encode(&buf, img)
	return buf.Bytes(), err
}

// aiEditImage pide a FreeLLMAPI una variación de la imagen (edición por
// /images/generations con el campo image, que FreeLLMAPI acepta en base64).
func (c *Core) aiEditImage(ctx context.Context, img []byte, prompt string) (image.Image, error) {
	// Las imágenes grandes se reducen para no pasar del límite de la petición.
	if len(img) > 3<<20 {
		if im, err := decodeImage(img); err == nil {
			img, _ = pngBytes(squareBase(im, 768))
		}
	}
	base, key := c.endpoint()
	mt := http.DetectContentType(img)
	body, _ := json.Marshal(map[string]any{"prompt": prompt, "n": 1, "image": "data:" + mt + ";base64," + base64.StdEncoding.EncodeToString(img), "response_format": "b64_json"})
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "POST", base+"/images/generations", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := httpc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		return nil, apiError(resp.StatusCode, data)
	}
	var r struct {
		Data []struct {
			URL     string `json:"url"`
			B64JSON string `json:"b64_json"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &r); err != nil || len(r.Data) == 0 {
		return nil, fmt.Errorf("respuesta no válida: %s", short(string(data), 200))
	}
	b, _, err := fetchImage(ctx, r.Data[0].URL, r.Data[0].B64JSON)
	if err != nil {
		return nil, err
	}
	return decodeImage(b)
}
