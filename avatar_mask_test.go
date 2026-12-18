package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// synthPortrait: un retrato de prueba (cabeza, pelo, cuello y hombros con
// textura) sobre un fondo liso con un degradado suave. Devuelve también qué
// puntos son personaje.
func synthPortrait(n int) (*image.RGBA, []bool, *FaceMarks) {
	img := image.NewRGBA(image.Rect(0, 0, n, n))
	in := make([]bool, n*n)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			u, v := (float64(x)+.5)/float64(n), (float64(y)+.5)/float64(n)
			c := color.RGBA{uint8(200 + 30*v), uint8(215 + 20*v), 235, 255} // fondo
			head := math.Hypot((u-.5)/.2, (v-.4)/.25) < 1
			hair := math.Hypot((u-.5)/.23, (v-.33)/.25) < 1 && v < .36
			neck := math.Abs(u-.5) < .08 && v > .6 && v < .72
			body := v > .7 && math.Abs(u-.5) < .12+.6*(v-.7)
			switch {
			case hair:
				c = color.RGBA{60 + uint8((x*7+y*3)%23), 40, 30, 255}
			case head || neck:
				c = color.RGBA{225, 180, 150, 255}
			case body:
				c = color.RGBA{40, 70, 150 + uint8((x/3+y/3)%2*40), 255}
			}
			in[y*n+x] = hair || head || neck || body
			img.SetRGBA(x, y, c)
		}
	}
	return img, in, &FaceMarks{LX: .43, LY: .38, RX: .57, RY: .38, MX: .5, MY: .52}
}

// Joseba (2026-12-17): «la selección de contornos imprecisa». La silueta tiene
// que seguir el contorno real del personaje (pelo y hombros incluidos).
func TestFigureMaskFollowsOutline(t *testing.T) {
	const n = 240
	img, in, face := synthPortrait(n)
	m := figureMask(img, face)
	inter, union := 0, 0
	for i, v := range m {
		a, b := v > .5, in[i]
		if a && b {
			inter++
		}
		if a || b {
			union++
		}
	}
	if iou := float64(inter) / float64(union); iou < .93 {
		t.Fatalf("la silueta no sigue al personaje: IoU %.2f", iou)
	}
}

// Joseba (2026-12-17): «la respiración parece que estén estirando la imagen».
// Al respirar se mueve el personaje; el fondo de alrededor queda quieto.
func TestBreathingKeepsBackgroundStill(t *testing.T) {
	const n = 200
	img, in, face := synthPortrait(n)
	bf := newBodyFieldFor(img, face)
	a, b := image.NewRGBA(img.Bounds()), image.NewRGBA(img.Bounds())
	bf.warp(a, img, bodyPose{breath: 1})
	bf.warp(b, img, bodyPose{breath: -1})
	moved, bgMoved := 0, 0
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			o := y*a.Stride + x*4
			diff := math.Abs(float64(a.Pix[o])-float64(b.Pix[o])) + math.Abs(float64(a.Pix[o+2])-float64(b.Pix[o+2]))
			near := false // a menos de 4 puntos del personaje
			for dy := -4; dy <= 4 && !near; dy++ {
				for dx := -4; dx <= 4; dx++ {
					xx, yy := x+dx, y+dy
					if xx >= 0 && yy >= 0 && xx < n && yy < n && in[yy*n+xx] {
						near = true
						break
					}
				}
			}
			if !near && diff > 6 {
				bgMoved++
			}
			if in[y*n+x] && diff > 6 {
				moved++
			}
		}
	}
	if bgMoved > 0 {
		t.Errorf("el fondo se mueve al respirar en %d puntos", bgMoved)
	}
	if moved < 50 {
		t.Errorf("el personaje apenas respira (%d puntos cambian)", moved)
	}
}

// La GUI pide el fondo y la silueta para el avatar en vivo.
func TestAvatarBodyPNG(t *testing.T) {
	avatarEnv(t)
	c := &Core{cfg: defaultConfig()}
	c.cfg.path = filepath.Join(os.Getenv("INFINITO_HOME"), "config.json")
	img, _, face := synthPortrait(300)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	a, _, err := c.CreateAvatarFromImage(context.Background(), buf.Bytes(), AvatarCreateOpts{Name: "Silueta", Format: "gif"})
	if err != nil {
		t.Fatal(err)
	}
	if err := SetAvatarFace(a.ID, face); err != nil {
		t.Fatal(err)
	}
	b, err := AvatarBodyPNG(a.ID, 128)
	if err != nil {
		t.Fatal(err)
	}
	im, err := png.Decode(bytes.NewReader(b))
	if err != nil || im.Bounds().Dx() != 128 || im.Bounds().Dy() != 256 {
		t.Fatalf("imagen del cuerpo: %v %v", err, im.Bounds())
	}
	// Abajo, la silueta: blanca en la cara, negra en la esquina.
	if r, _, _, _ := im.At(64, 128+50).RGBA(); r < 0xe000 {
		t.Errorf("la cara no está en la silueta (%x)", r)
	}
	if r, _, _, _ := im.At(5, 128+5).RGBA(); r > 0x2000 {
		t.Errorf("la esquina del fondo está en la silueta (%x)", r)
	}
	if _, err := AvatarBodyPNG("../x", 128); err == nil {
		t.Error("acepta un id no válido")
	}
}
