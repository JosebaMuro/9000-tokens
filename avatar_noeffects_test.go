package main

import (
	"image"
	"image/color"
	"testing"
)

// Joseba (2026-12-16): las animaciones no añaden estrellas, confeti ni otros
// adornos. Con un personaje transparente, cada fotograma tiene que ser solo
// el fondo.
func TestAnimationsAddNoEffects(t *testing.T) {
	base := image.NewRGBA(image.Rect(0, 0, 64, 64)) // todo transparente
	bg := color.RGBA{20, 20, 30, 255}
	check := func(name string, m motion) {
		for i, f := range renderMotion(base, m, 48, 8, bg, color.RGBA{255, 0, 0, 255}, nil, nil) {
			for p := 0; p < len(f.Pix); p += 4 {
				if f.Pix[p] != bg.R || f.Pix[p+1] != bg.G || f.Pix[p+2] != bg.B {
					t.Fatalf("%s: el fotograma %d tiene algo además del personaje en el byte %d", name, i, p)
				}
			}
		}
	}
	for name, m := range motions {
		check(name, m)
	}
	for name, cm := range customMotions {
		check("x-"+name, cm.m)
	}
}
