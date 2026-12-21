package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Prueba de punta a punta con los motores y modelos de verdad. Solo corre con
// INFINITO_IA_LOCAL_E2E=<carpeta> que tenga bin/{llama-server,sd-server} y
// modelos/{qwen2.5-0.5b…gguf,taesd.safetensors,sd_turbo…gguf} (scripts/build-ia-local.sh).
func TestIALocalEndToEnd(t *testing.T) {
	root := os.Getenv("INFINITO_IA_LOCAL_E2E")
	if root == "" {
		t.Skip("sin INFINITO_IA_LOCAL_E2E")
	}
	c := flowCore(t)
	data := t.TempDir()
	t.Setenv("INFINITO_DATA", data)
	_ = os.MkdirAll(filepath.Join(iaLocalDir(), "bin"), 0o755)
	for _, b := range []string{"llama-server", "sd-server"} {
		if err := os.Symlink(filepath.Join(root, "bin", b), filepath.Join(iaLocalDir(), "bin", b)); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.MkdirAll(iaLocalModelDir(), 0o755)
	for _, id := range []string{"qwen2.5-0.5b", "taesd", "sd-turbo"} {
		m := findLocalModel(id)
		if err := os.Symlink(filepath.Join(root, "modelos", m.File), m.path()); err != nil {
			t.Fatal(err)
		}
		if !m.installed() {
			t.Fatalf("%s no cuadra de tamaño", id)
		}
	}
	defer stopLocalAI()
	l, small := "local", "qwen2.5-0.5b"
	if err := c.SetIALocal(IALocalSettings{Chat: &l, Imagen: &l, ChatModel: &small}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	// Chat
	be, err := c.backend(ctx, "chat", func(s string) { t.Log(s) })
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Now()
	var sb strings.Builder
	for ev := range chatStream(ctx, be.Base, "", be.Model, "", []chatMsg{{Role: "user", Content: "¿Cuál es la capital de Francia? Responde con una palabra."}}) {
		if ev.Err != nil {
			t.Fatal(ev.Err)
		}
		sb.WriteString(ev.Delta)
	}
	t.Logf("chat (%s): %q en %s", be.Via, sb.String(), time.Since(t0))
	if strings.TrimSpace(sb.String()) == "" {
		t.Fatal("la IA local no ha contestado")
	}
	// Con herramientas (las básicas): tiene que pedir una.
	var calls []toolCall
	for ev := range chatStream(ctx, be.Base, "", be.Model, "", []chatMsg{{Role: "user", Content: "Lista los archivos de la carpeta actual."}}, toolDefsOnly(localAgentTools...)...) {
		if ev.Err != nil {
			t.Fatal(ev.Err)
		}
		calls = append(calls, ev.Calls...)
	}
	t.Logf("herramientas pedidas: %s", callsNames(calls))

	// Candidatas con imagen de referencia y petición, por la IA local.
	t0 = time.Now()
	set, err := c.AvatarCandidates(ctx, testFace(t, 256, 256), "a smiling cartoon portrait, white background", func(s string) { t.Log(s) })
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("candidatas %d vía %s en %s; notas %v", len(set.Files), set.Via, time.Since(t0), set.Notes)
	if set.Via != "IA local" || len(set.Files) != nCandidates {
		t.Fatalf("%+v", set)
	}
	if out := os.Getenv("INFINITO_IA_LOCAL_E2E_OUT"); out != "" {
		for i := range set.Files {
			p, _ := CandidateFile(set.ID, i+1)
			b, _ := os.ReadFile(p)
			_ = os.WriteFile(filepath.Join(out, "candidata-"+set.Files[i]), b, 0o644)
		}
	}
}
