package main

import (
	"image"
	"image/color"
	"testing"
)

type motionCase struct {
	name string
	m    motion
	body func(float64) bodyPose
}

func allMotions() []motionCase {
	var l []motionCase
	for name, m := range motions {
		name, m := name, m
		l = append(l, motionCase{name, m, func(t float64) bodyPose { return bodyAt(name, t, m.seconds) }})
	}
	for name, cm := range customMotions {
		name, cm := name, cm
		l = append(l, motionCase{"x-" + name, cm.m, func(t float64) bodyPose { return customBody(name, t, cm.m.seconds) }})
	}
	return l
}

// Joseba (2026-12-16): las animaciones no añaden estrellas, confeti ni otros
// adornos. Con un personaje transparente, cada fotograma tiene que ser solo
// el fondo.
func TestAnimationsAddNoEffects(t *testing.T) {
	base := image.NewRGBA(image.Rect(0, 0, 64, 64)) // todo transparente
	bg := color.RGBA{20, 20, 30, 255}
	for _, c := range allMotions() {
		for i, f := range renderMotion(base, c.m, 48, 8, bg, color.RGBA{255, 0, 0, 255}, nil, nil, c.body) {
			for p := 0; p < len(f.Pix); p += 4 {
				if f.Pix[p] != bg.R || f.Pix[p+1] != bg.G || f.Pix[p+2] != bg.B {
					t.Fatalf("%s: el fotograma %d tiene algo además del personaje en el byte %d", c.name, i, p)
				}
			}
		}
	}
}

func patterned(n int) *image.RGBA {
	base := image.NewRGBA(image.Rect(0, 0, n, n))
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			base.Set(x, y, color.RGBA{uint8(x * 4), uint8(y * 4), uint8((x ^ y) * 4), 255})
		}
	}
	return base
}

// Joseba (2026-12-17): el encuadre no se mueve (ni zoom, ni giros, ni
// desplazamientos). El cuerpo puede moverse por dentro, pero los bordes del
// fotograma tienen que quedarse siempre igual.
func TestAnimationsKeepFrameStill(t *testing.T) {
	base := patterned(64)
	bg := color.RGBA{20, 20, 30, 255}
	const n = 48
	for _, c := range allMotions() {
		fr := renderMotion(base, c.m, n, 8, bg, bg, nil, nil, c.body)
		for i, f := range fr[1:] {
			for k := 0; k < n; k++ {
				for _, q := range [][2]int{{k, 0}, {k, n - 1}, {0, k}, {n - 1, k}} {
					p := q[1]*f.Stride + q[0]*4
					if f.Pix[p] != fr[0].Pix[p] || f.Pix[p+1] != fr[0].Pix[p+1] || f.Pix[p+2] != fr[0].Pix[p+2] {
						t.Fatalf("%s: el borde se mueve en el fotograma %d (%d,%d)", c.name, i+1, q[0], q[1])
					}
				}
			}
		}
	}
}

// Joseba (2026-12-17): también se anima el cuerpo. En cada estado la zona del
// cuerpo cambia entre fotogramas (respira), aunque el borde no se mueva.
func TestAnimationsMoveBody(t *testing.T) {
	base := patterned(128)
	face := &FaceMarks{LX: .42, LY: .38, RX: .58, RY: .38, MX: .5, MY: .5}
	bg := color.RGBA{}
	for _, c := range allMotions() {
		fr := renderMotion(base, c.m, 96, 10, bg, bg, face, nil, c.body)
		moved := false
		for _, f := range fr[1:] {
			for y := 50; y < 90 && !moved; y++ {
				for x := 30; x < 66; x++ {
					p := y*f.Stride + x*4
					if f.Pix[p] != fr[0].Pix[p] || f.Pix[p+1] != fr[0].Pix[p+1] {
						moved = true
						break
					}
				}
			}
		}
		if !moved {
			t.Errorf("%s: el cuerpo no se mueve", c.name)
		}
	}
}
