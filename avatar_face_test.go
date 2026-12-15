package main

import (
	"image"
	"os"
	"strings"
	"testing"
)

func TestDetectFace(t *testing.T) {
	b, err := os.ReadFile("testdata/cara.jpg")
	if err != nil {
		t.Fatal(err)
	}
	src, err := decodeImage(b)
	if err != nil {
		t.Fatal(err)
	}
	f := detectFace(src)
	if !f.valid() {
		t.Fatalf("no detecta la cara: %+v", f)
	}
	// Ojos a la misma altura, a ambos lados del centro, y la boca debajo.
	if f.LX > .45 || f.RX < .55 || f.LY < .4 || f.LY > .65 || abs(f.LY-f.RY) > .05 || f.MY < f.LY+.15 || f.MY > .95 {
		t.Fatalf("puntos raros: %+v", f)
	}
	base := squareBase(src, 160)
	work := image.NewRGBA(base.Bounds())
	diff := func() int {
		n := 0
		for i := range work.Pix {
			if work.Pix[i] != base.Pix[i] {
				n++
			}
		}
		return n
	}
	faceFrame(work, base, f, 1, 0)
	if diff() != 0 {
		t.Fatal("con los ojos abiertos y la boca cerrada la imagen no debe cambiar")
	}
	faceFrame(work, base, f, 0, 0)
	if diff() < 50 {
		t.Fatal("el parpadeo no cambia la imagen")
	}
	faceFrame(work, base, f, 1, .8)
	if diff() < 50 {
		t.Fatal("la boca no se abre")
	}
	// Una imagen sin cara no da puntos.
	plain := image.NewRGBA(image.Rect(0, 0, 200, 200))
	for i := range plain.Pix {
		plain.Pix[i] = 200
	}
	if g := detectFace(plain); g != nil {
		t.Fatalf("cara inventada: %+v", g)
	}
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

func TestExpressions(t *testing.T) {
	blinks, talks := 0, 0
	for i := 0; i < 120; i++ {
		tt := float64(i) / 24
		o, m := expressionAt("working", tt, 5)
		if o < .5 {
			blinks++
		}
		if m > .1 {
			talks++
		}
	}
	if blinks == 0 || talks == 0 {
		t.Fatalf("working debe parpadear y hablar: %d %d", blinks, talks)
	}
	if o, m := expressionAt("idle", 3, 6); o != 1 || m != 0 {
		t.Fatalf("idle en reposo: %v %v", o, m)
	}
}

func TestCleanSpeech(t *testing.T) {
	got := cleanSpeech("## Hola\n\n**Mira** esto: `ls -la` y [la web](https://x.y).\n```go\nfmt.Println()\n```\nVisita https://ejemplo.com ya.")
	for _, bad := range []string{"#", "*", "`", "https", "Println", "("} {
		if strings.Contains(got, bad) && !strings.Contains(got, "(te dejo") {
			t.Fatalf("queda %q en %q", bad, got)
		}
	}
	if !strings.Contains(got, "Mira esto: ls -la y la web") {
		t.Fatalf("texto: %q", got)
	}
	long := strings.Repeat("Frase corta de prueba. ", 100)
	if c := cleanSpeech(long); len([]rune(c)) > 1200 || !strings.HasSuffix(c, ".") {
		t.Fatalf("recorte: %d %q", len(c), c[len(c)-20:])
	}
}
