package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestVoiceOptions(t *testing.T) {
	_, core := testCore(t)
	if core.VoiceMotor() != "local" || core.voiceLang() != "es" {
		t.Fatalf("por defecto: %s %s", core.VoiceMotor(), core.voiceLang())
	}
	if err := core.SetVoiceOptions("freellmapi", "en"); err != nil {
		t.Fatal(err)
	}
	if core.VoiceMotor() != "freellmapi" || core.voiceLang() != "en" {
		t.Fatalf("tras cambiar: %s %s", core.VoiceMotor(), core.voiceLang())
	}
	if err := core.SetVoiceOptions("otro", ""); err == nil {
		t.Error("aceptó un motor desconocido")
	}
	if err := core.SetVoiceOptions("", "español; rm -rf"); err == nil {
		t.Error("aceptó un idioma raro")
	}
	if err := core.SetVoiceOptions("local", "es"); err != nil {
		t.Fatal(err)
	}
	if core.cfg.VoiceEngine != "" || core.cfg.VoiceLang != "" {
		t.Error("los valores por defecto deberían quedar vacíos en config.json")
	}
}

// fakeVoice instala motores de mentira (guiones de shell) en <datos>/runtime/voz.
func fakeVoice(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("los motores de prueba son guiones de shell")
	}
	v := vozDir()
	for _, d := range []string{"bin", "lib", "modelos/whisper", "modelos/piper/espeak-ng-data"} {
		os.MkdirAll(filepath.Join(v, d), 0o755)
	}
	os.WriteFile(filepath.Join(v, "modelos/whisper/ggml-base-q5_1.bin"), []byte("m"), 0o644)
	os.WriteFile(filepath.Join(v, "modelos/piper/es_ES-prueba.onnx"), []byte("m"), 0o644)
	os.WriteFile(filepath.Join(v, "modelos/piper/tokens.txt"), []byte("a 1"), 0o644)
	// sherpa: escribe en --output-filename un WAV con el texto dentro.
	os.WriteFile(filepath.Join(v, "bin/sherpa-onnx-offline-tts"), []byte(`#!/bin/sh
out=""; for a in "$@"; do case "$a" in --output-filename=*) out="${a#--output-filename=}";; esac; last="$a"; done
case "$LD_LIBRARY_PATH" in *runtime/voz/lib*) ;; *) echo "sin LD_LIBRARY_PATH" >&2; exit 3;; esac
printf 'RIFF....WAVEfmt ' > "$out"; printf '%0200d' 0 >> "$out"; printf '%s' "$last" >> "$out"
`), 0o755)
	// whisper: «entiende» lo que hay al final del WAV.
	os.WriteFile(filepath.Join(v, "bin/whisper-cli"), []byte(`#!/bin/sh
f=""; l=""; while [ $# -gt 0 ]; do case "$1" in -f) f="$2"; shift;; -l) l="$2"; shift;; esac; shift; done
echo "[BLANK_AUDIO]"; printf ' (%s) ' "$l"; tail -c 40 "$f" | tr -d '0'; echo " (música)"
`), 0o755)
}

func TestLocalVoiceRoundTrip(t *testing.T) {
	_, core := testCore(t)
	fakeVoice(t)
	info := core.VoiceInfo()
	if !strings.HasPrefix(info.TTS, "Piper (es_ES-prueba") || !strings.HasPrefix(info.STT, "Whisper (base-q5_1") {
		t.Fatalf("no ve los motores del paquete: %+v", info)
	}
	data, ct, err := core.Speak(context.Background(), "**Hola** desde [aquí](http://x)")
	if err != nil || ct != "audio/wav" {
		t.Fatalf("Speak: %v %s", err, ct)
	}
	if !bytes.HasSuffix(data, []byte(" Hola desde aquí")) {
		t.Fatalf("el texto no llegó limpio a Piper: %q", data[len(data)-30:])
	}
	text, via, err := core.Listen(context.Background(), data, ".wav")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(via, "Whisper") || text != "(es) Hola desde aquí" {
		t.Fatalf("Listen: %q por %s (sin ruido como [BLANK_AUDIO] ni (música))", text, via)
	}
	// La voz que se genera desde el chat también es local.
	files, via, err := core.generate(context.Background(), "audio", "Prueba")
	if err != nil || len(files) != 1 || !strings.HasSuffix(files[0], ".wav") || !strings.HasPrefix(via, "Voz local") {
		t.Fatalf("generate audio: %v %v %s", files, err, via)
	}
}

func TestGUIListen(t *testing.T) {
	cfg, core := testCore(t)
	fakeVoice(t)
	g := &GUIServer{cfg: cfg, core: core, token: "tok"}
	body := append([]byte("RIFF....WAVEfmt "), bytes.Repeat([]byte{'0'}, 100)...)
	body = append(body, []byte("buenos días")...)
	r := httptest.NewRequest("POST", "/app/voz/escuchar", bytes.NewReader(body))
	r.Host = "127.0.0.1:8686"
	r.Header.Set("X-Token", "tok")
	r.Header.Set("Content-Type", "audio/wav")
	w := httptest.NewRecorder()
	g.auth(g.listen)(w, r)
	var out struct{ Text, Via, Error string }
	json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != 200 || out.Text != "(es) buenos días" {
		t.Fatalf("%d %+v", w.Code, out)
	}
	// Opciones desde la GUI.
	r = httptest.NewRequest("POST", "/app/api/voz", strings.NewReader(`{"what":"set","motor":"freellmapi","idioma":"auto"}`))
	r.Host = "127.0.0.1:8686"
	r.Header.Set("X-Token", "tok")
	w = httptest.NewRecorder()
	g.auth(g.api)(w, r)
	var vi VoiceInfo
	json.Unmarshal(w.Body.Bytes(), &vi)
	if vi.Motor != "freellmapi" || vi.Idioma != "auto" || vi.STT == "" {
		t.Fatalf("api voz: %s", w.Body.String())
	}
}

func TestNoLocalVoice(t *testing.T) {
	_, core := testCore(t)
	t.Setenv("PATH", t.TempDir())
	if _, _, err := localSpeak(context.Background(), "hola"); err == nil && runtime.GOOS == "linux" {
		t.Error("sin motores no debería poder hablar en Linux")
	}
	if _, err := localTranscribe(context.Background(), "x.wav", "es"); err == nil {
		t.Error("sin whisper no debería poder escuchar")
	}
	if core.VoiceInfo().STT != "" {
		t.Error("no hay Whisper y dice que sí")
	}
}
