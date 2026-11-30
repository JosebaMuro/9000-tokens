package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRequestModelByLevel(t *testing.T) {
	_, core := testCore(t)
	if core.Reasoning() != "medio" {
		t.Fatalf("nivel por defecto %q", core.Reasoning())
	}
	for _, c := range []struct{ in, model, effort string }{
		{"bajo", "auto:fast", "low"}, {"medium", "auto:balanced", "medium"}, {"ALTO", "auto:smart", "high"},
	} {
		if err := core.SetReasoning(c.in); err != nil {
			t.Fatal(err)
		}
		if m, e := core.requestModel(); m != c.model || e != c.effort {
			t.Errorf("%s: %s/%s", c.in, m, e)
		}
	}
	if core.SetReasoning("muchísimo") == nil {
		t.Error("aceptó un nivel no válido")
	}
	core.SetModel("groq/llama-3.3-70b")
	if m, e := core.requestModel(); m != "groq/llama-3.3-70b" || e != "high" {
		t.Errorf("modelo fijo: %s/%s", m, e)
	}
	// El nivel se guarda en la configuración.
	cfg2, _ := loadConfig()
	if cfg2.Reasoning != "alto" {
		t.Errorf("guardado %q", cfg2.Reasoning)
	}
}

// Un modelo que no admite reasoning_effort responde 400: se repite sin él.
func TestChatStreamRetriesWithoutEffort(t *testing.T) {
	var got []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		got = append(got, b)
		if _, ok := b["reasoning_effort"]; ok {
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":{"message":"reasoning_effort is not supported with this model"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"model\":\"x\",\"choices\":[{\"delta\":{\"content\":\"hola\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	var text strings.Builder
	for ev := range chatStream(context.Background(), srv.URL, "", "auto:smart", "high", []chatMsg{{Role: "user", Content: "hi"}}) {
		if ev.Err != nil {
			t.Fatal(ev.Err)
		}
		text.WriteString(ev.Delta)
	}
	if text.String() != "hola" || len(got) != 2 || got[0]["model"] != "auto:smart" || got[0]["reasoning_effort"] != "high" {
		t.Fatalf("texto %q, peticiones %v", text.String(), got)
	}
}
