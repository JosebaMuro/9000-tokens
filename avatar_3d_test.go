package main

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"os"
	"testing"
)

// TestAvatarGLB: el modelo 3D es un GLB válido (cabecera, trozos JSON y BIN,
// accesores dentro del búfer, índices dentro de los vértices) con la foto como
// textura y un sólido cerrado (delante, detrás y borde).
func TestAvatarGLB(t *testing.T) {
	b, err := os.ReadFile("testdata/cara.jpg")
	if err != nil {
		t.Fatal(err)
	}
	src, err := decodeImage(b)
	if err != nil {
		t.Fatal(err)
	}
	glb, err := BuildAvatarGLB(src, detectFace(src), "Prueba")
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("GLB_OUT") != "" {
		_ = os.WriteFile(os.Getenv("GLB_OUT"), glb, 0o644)
	}
	le := binary.LittleEndian
	if le.Uint32(glb) != 0x46546C67 || le.Uint32(glb[4:]) != 2 || int(le.Uint32(glb[8:])) != len(glb) {
		t.Fatal("cabecera GLB incorrecta")
	}
	jl := int(le.Uint32(glb[12:]))
	if le.Uint32(glb[16:]) != 0x4E4F534A || jl%4 != 0 {
		t.Fatal("trozo JSON incorrecto")
	}
	var doc struct {
		Accessors []struct {
			BufferView, ComponentType, Count int
			Type                             string
			Min, Max                         []float64
		}
		BufferViews []struct{ ByteOffset, ByteLength int }
		Buffers     []struct{ ByteLength int }
		Images      []struct{ MimeType string }
		Materials   []json.RawMessage
	}
	if err := json.Unmarshal(glb[20:20+jl], &doc); err != nil {
		t.Fatal(err)
	}
	bo := 20 + jl
	bl := int(le.Uint32(glb[bo:]))
	if le.Uint32(glb[bo+4:]) != 0x004E4942 || bo+8+bl != len(glb) || doc.Buffers[0].ByteLength != bl {
		t.Fatal("trozo BIN incorrecto")
	}
	bin := glb[bo+8:]
	for _, v := range doc.BufferViews {
		if v.ByteOffset%4 != 0 || v.ByteOffset+v.ByteLength > bl {
			t.Fatalf("bufferView fuera del búfer: %+v", v)
		}
	}
	nv := doc.Accessors[0].Count
	if nv < 1000 {
		t.Fatalf("muy pocos vértices: %d", nv)
	}
	for _, k := range []int{3, 4} {
		a := doc.Accessors[k]
		v := doc.BufferViews[a.BufferView]
		if a.Count%3 != 0 || a.Count*4 != v.ByteLength {
			t.Fatalf("índices mal: %+v", a)
		}
		for i := 0; i < a.Count; i++ {
			if int(le.Uint32(bin[v.ByteOffset+4*i:])) >= nv {
				t.Fatal("índice fuera de los vértices")
			}
		}
	}
	// Sólido cerrado: cada arista la comparten exactamente dos triángulos.
	edges := map[[2]uint32]int{}
	for _, k := range []int{3, 4} {
		a := doc.Accessors[k]
		v := doc.BufferViews[a.BufferView]
		for i := 0; i < a.Count; i += 3 {
			var tr [3]uint32
			for j := 0; j < 3; j++ {
				tr[j] = le.Uint32(bin[v.ByteOffset+4*(i+j):])
			}
			for j := 0; j < 3; j++ {
				x, y := tr[j], tr[(j+1)%3]
				if x > y {
					x, y = y, x
				}
				edges[[2]uint32{x, y}]++
			}
		}
	}
	for e, n := range edges {
		if n != 2 {
			t.Fatalf("el modelo no está cerrado: arista %v en %d triángulos", e, n)
		}
	}
	// Proporciones reales: una cabeza (con algo de cuello) a tamaño de
	// persona, apoyada en el suelo, centrada y tan profunda como una cabeza.
	mn, mx := doc.Accessors[0].Min, doc.Accessors[0].Max
	w, h, dp := mx[0]-mn[0], mx[1]-mn[1], mx[2]-mn[2]
	if math.Abs(mn[1]) > 1e-4 || math.Abs(mx[0]+mn[0]) > 1e-3 {
		t.Fatalf("no está apoyado en el suelo ni centrado: min %v max %v", mn, mx)
	}
	if h < .2 || h > .4 || w < .12 || w > .25 || dp < .15 || dp > .3 {
		t.Fatalf("medidas de una cabeza fuera de lo humano: %.3f×%.3f×%.3f m", w, h, dp)
	}
	if len(doc.Images) != 3 || doc.Images[0].MimeType != "image/jpeg" || len(doc.Materials) != 2 {
		t.Fatal("faltan las texturas o los materiales")
	}
}
