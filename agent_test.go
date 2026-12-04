package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func agentCore(t *testing.T) (*Config, *Core) {
	t.Setenv("INFINITO_PC", filepath.Join(t.TempDir(), "pc"))
	return testCore(t)
}

func TestProjects(t *testing.T) {
	_, core := agentCore(t)
	core.append(storedMsg{chatMsg: chatMsg{Role: "user", Content: "en general"}})
	p, err := core.CreateProject("Web de la Tienda ñ")
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != "web-de-la-tienda-n" {
		t.Fatalf("id: %q", p.ID)
	}
	if core.Project().ID != p.ID || len(core.History()) != 0 {
		t.Fatalf("no se abrió el proyecto nuevo con chat vacío")
	}
	if st, err := os.Stat(core.Workspace()); err != nil || !st.IsDir() {
		t.Fatalf("sin carpeta: %v", err)
	}
	core.append(storedMsg{chatMsg: chatMsg{Role: "user", Content: "en tienda"}})
	if _, err := core.CreateProject("web de la tienda Ñ"); err == nil {
		t.Fatal("permite nombres repetidos")
	}
	if err := core.SwitchProject(defaultProject); err != nil {
		t.Fatal(err)
	}
	if h := core.History(); len(h) != 1 || h[0].Content != "en general" {
		t.Fatalf("historia de general: %+v", h)
	}
	if err := core.RenameProject(p.ID, "Tienda"); err != nil {
		t.Fatal(err)
	}
	l := core.Projects()
	if len(l) != 2 || l[0].ID != defaultProject || l[1].Name != "Tienda" || l[1].Messages != 1 {
		t.Fatalf("lista: %+v", l)
	}
	ws := p.Workspace()
	if err := core.DeleteProject(p.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ws); !os.IsNotExist(err) {
		t.Fatal("no borró la carpeta")
	}
	if err := core.DeleteProject(defaultProject, false); err == nil {
		t.Fatal("deja borrar General")
	}
}

func TestInsideDir(t *testing.T) {
	root := t.TempDir()
	for _, bad := range []string{"..", "../x", "a/../../x", filepath.Join(filepath.Dir(root), "otro")} {
		if _, err := insideDir(root, bad); err == nil {
			t.Errorf("acepta %q", bad)
		}
	}
	for _, ok := range []string{"", "a/b.txt", "./c", filepath.Join(root, "d")} {
		if _, err := insideDir(root, ok); err != nil {
			t.Errorf("rechaza %q: %v", ok, err)
		}
	}
	if runtime.GOOS != "windows" {
		_ = os.Symlink("/", filepath.Join(root, "raiz"))
		if _, err := insideDir(root, "raiz/etc"); err == nil {
			t.Error("deja salir por un enlace")
		}
	}
}

func TestHTMLToText(t *testing.T) {
	s := htmlToText(`<html><head><title>Hola &amp; adiós</title><style>x{}</style></head><body><script>bad()</script>
<h1>Título</h1><p>Uno <a href="https://a.es/x">enlace</a></p><ul><li>a</li><li>b</li></ul></body></html>`)
	for _, want := range []string{"Título: Hola & adiós", "# Título", "[enlace](https://a.es/x)", "- a", "- b"} {
		if !strings.Contains(s, want) {
			t.Errorf("falta %q en:\n%s", want, s)
		}
	}
	if strings.Contains(s, "bad()") || strings.Contains(s, "x{}") {
		t.Errorf("deja scripts o estilos:\n%s", s)
	}
}

func TestMergeCall(t *testing.T) {
	var calls []toolCall
	for _, d := range []string{
		`{"index":0,"id":"c1","function":{"name":"run_command","arguments":""}}`,
		`{"index":0,"function":{"arguments":"{\"command\":"}}`,
		`{"index":0,"function":{"arguments":"\"ls\"}"}}`,
		`{"index":1,"id":"c2","function":{"name":"list_files"}}`,
	} {
		var x toolDelta
		_ = json.Unmarshal([]byte(d), &x)
		calls = mergeCall(calls, x)
	}
	calls = fixCalls(calls)
	if len(calls) != 2 || calls[0].Function.Arguments != `{"command":"ls"}` || calls[1].Function.Arguments != "{}" {
		t.Fatalf("%+v", calls)
	}
}

func TestBuildMessages(t *testing.T) {
	var call toolCall
	call.ID, call.Type, call.Function.Name = "c1", "function", "list_files"
	var call2 = call
	call2.ID = "c2"
	h := []storedMsg{
		{chatMsg: chatMsg{Role: "user", Content: "hola"}},
		{chatMsg: chatMsg{Role: "assistant", ToolCalls: []toolCall{call, call2}}},
		{chatMsg: chatMsg{Role: "tool", ToolCallID: "c1", Content: strings.Repeat("x", 5000)}, Kind: "tool"},
		{chatMsg: chatMsg{Role: "assistant", Content: "hecho"}},
		{chatMsg: chatMsg{Role: "assistant", Content: "fallo"}, Kind: "error"},
		{chatMsg: chatMsg{Role: "user", Content: "otra"}},
	}
	m := buildMessages("sys", h, true)
	if len(m) != 7 || m[3].Role != "tool" || m[4].ToolCallID != "c2" || !strings.Contains(m[4].Content, "cancel") {
		t.Fatalf("con agente: %+v", m)
	}
	if len([]rune(m[3].Content)) > toolOutStored+40 {
		t.Fatal("no recorta salidas antiguas")
	}
	m = buildMessages("", h, false)
	if len(m) != 3 {
		t.Fatalf("sin agente: %+v", m)
	}
}

// fakeLLM imita FreeLLMAPI: primero pide herramientas y luego contesta.
type fakeLLM struct {
	mu    sync.Mutex
	turns [][]toolCall
	reqs  []map[string]any
}

func (f *fakeLLM) handler(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var req map[string]any
	_ = json.Unmarshal(b, &req)
	f.mu.Lock()
	f.reqs = append(f.reqs, req)
	var calls []toolCall
	if len(f.turns) > 0 {
		calls, f.turns = f.turns[0], f.turns[1:]
	}
	f.mu.Unlock()
	w.Header().Set("Content-Type", "text/event-stream")
	send := func(v any) {
		j, _ := json.Marshal(v)
		fmt.Fprintf(w, "data: %s\n\n", j)
	}
	if calls == nil {
		send(map[string]any{"model": "fake", "choices": []any{map[string]any{"delta": map[string]any{"content": "Todo listo."}}}})
	} else {
		send(map[string]any{"model": "fake", "choices": []any{map[string]any{"delta": map[string]any{"content": "Voy."}}}})
		for i, c := range calls {
			// Los argumentos llegan partidos en dos trozos.
			a := c.Function.Arguments
			h := len(a) / 2
			send(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"tool_calls": []any{
				map[string]any{"index": i, "id": c.ID, "type": "function", "function": map[string]any{"name": c.Function.Name, "arguments": a[:h]}}}}}}})
			send(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"tool_calls": []any{
				map[string]any{"index": i, "function": map[string]any{"arguments": a[h:]}}}}}}})
		}
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
}

func mkCall(id, name string, args map[string]any) toolCall {
	var c toolCall
	b, _ := json.Marshal(args)
	c.ID, c.Type, c.Function.Name, c.Function.Arguments = id, "function", name, string(b)
	return c
}

func runChat(t *testing.T, core *Core, text string, onTool func(ToolEvent)) {
	ch, err := core.Chat(text)
	if err != nil {
		t.Fatal(err)
	}
	timeout := time.After(60 * time.Second)
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if ev.Err != nil {
				t.Fatalf("error: %v", ev.Err)
			}
			if ev.Tool != nil && onTool != nil {
				onTool(*ev.Tool)
			}
		case <-timeout:
			t.Fatal("el chat no terminó")
		}
	}
}

func TestAgentLoop(t *testing.T) {
	cfg, core := agentCore(t)
	f := &fakeLLM{turns: [][]toolCall{
		{mkCall("c1", "write_file", map[string]any{"path": "src/hola.txt", "content": "hola mundo\n"}),
			mkCall("c2", "read_file", map[string]any{"path": "src/hola.txt"})},
		{mkCall("c3", "run_command", map[string]any{"command": "echo desde-la-shell"})},
		{mkCall("c4", "run_command", map[string]any{"command": "echo no-deberia"})},
		{mkCall("c5", "read_file", map[string]any{"path": "../../fuera.txt"})},
	}}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	defer srv.Close()
	cfg.FreeLLMAPI.URL = srv.URL
	answers := []string{"yes", "no"}
	runChat(t, core, "haz cosas", func(ev ToolEvent) {
		if ev.Phase == "ask" {
			a := answers[0]
			answers = answers[1:]
			go func() { _ = core.Approve(ev.ID, a) }()
		}
	})
	b, err := os.ReadFile(filepath.Join(core.Workspace(), "src", "hola.txt"))
	if err != nil || string(b) != "hola mundo\n" {
		t.Fatalf("write_file: %q %v", b, err)
	}
	tools := map[string]storedMsg{}
	for _, h := range core.History() {
		if h.Kind == "tool" {
			tools[h.ToolCallID] = h
		}
	}
	if !strings.Contains(tools["c2"].Content, "hola mundo") {
		t.Errorf("read_file: %q", tools["c2"].Content)
	}
	if !strings.Contains(tools["c3"].Content, "desde-la-shell") || tools["c3"].Failed {
		t.Errorf("run_command: %+v", tools["c3"])
	}
	if !tools["c4"].Failed || strings.Contains(tools["c4"].Content, "no-deberia") {
		t.Errorf("se ejecutó sin permiso: %+v", tools["c4"])
	}
	if !tools["c5"].Failed || !strings.Contains(tools["c5"].Content, "fuera") {
		t.Errorf("salió de la carpeta: %+v", tools["c5"])
	}
	h := core.History()
	if last := h[len(h)-1]; last.Content != "Todo listo." {
		t.Errorf("última: %+v", last)
	}
	// La primera petición lleva las herramientas y las instrucciones del PC.
	r0 := f.reqs[0]
	if _, ok := r0["tools"]; !ok {
		t.Error("no envía tools")
	}
	if sys := r0["messages"].([]any)[0].(map[string]any)["content"].(string); !strings.Contains(sys, core.Workspace()) {
		t.Errorf("instrucciones sin carpeta: %s", sys)
	}
	// Las peticiones siguientes llevan los resultados emparejados con sus llamadas.
	last := f.reqs[len(f.reqs)-1]["messages"].([]any)
	n := 0
	for _, m := range last {
		if m.(map[string]any)["role"] == "tool" {
			n++
		}
	}
	if n != 5 {
		t.Errorf("resultados enviados: %d", n)
	}

	// Sin agente no se mandan herramientas.
	cfg.AgentOff = true
	runChat(t, core, "solo hablar", nil)
	if _, ok := f.reqs[len(f.reqs)-1]["tools"]; ok {
		t.Error("manda tools con el agente apagado")
	}
}

func TestFetchTool(t *testing.T) {
	_, core := agentCore(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<html><body><p>Precio: 10 €</p></body></html>")
	}))
	defer srv.Close()
	out, ok := core.fetchTool(t.Context(), srv.URL, 0)
	if !ok || !strings.Contains(out, "Precio: 10 €") {
		t.Fatalf("%v %s", ok, out)
	}
	if _, ok := core.fetchTool(t.Context(), "file:///etc/passwd", 0); ok {
		t.Fatal("acepta file://")
	}
	out, ok = core.downloadTool(t.Context(), srv.URL, filepath.Join(core.Workspace(), "p.html"))
	if !ok {
		t.Fatal(out)
	}
}

func TestSearchDDGParse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("q") != "go 1.26" {
			t.Errorf("q: %q", r.Form.Get("q"))
		}
		fmt.Fprint(w, `<div class="result results_links results_links_deep web-result ">
<h2 class="result__title"><a rel="nofollow" class="result__a" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fgo.dev%2Fdoc%2Fgo1.26&amp;rut=abc">Go 1.26 <b>Release</b> Notes</a></h2>
<a class="result__snippet" href="//duckduckgo.com/l/?uddg=x">The latest Go <b>release</b>, version 1.26 &amp; more.</a></div>
<div class="result"><h2 class="result__title"><a rel="nofollow" class="result__a" href="https://example.com/b">Segundo</a></h2>
<a class="result__snippet" href="https://example.com/b">Otro extracto</a></div>`)
	}))
	defer srv.Close()
	old := ddgHTML
	ddgHTML = srv.URL
	defer func() { ddgHTML = old }()
	h, err := searchDDG(t.Context(), "go 1.26", 5)
	if err != nil || len(h) != 2 || h[0].URL != "https://go.dev/doc/go1.26" || h[0].Title != "Go 1.26 Release Notes" ||
		h[0].Content != "The latest Go release, version 1.26 & more." || h[1].URL != "https://example.com/b" {
		t.Fatalf("%v %+v", err, h)
	}
}

func TestAgentNoStepLimit(t *testing.T) {
	cfg, core := agentCore(t)
	cfg.AgentAuto = true
	// 40 pasos distintos: antes se paraba en el 24 y preguntaba.
	var turns [][]toolCall
	for i := 0; i < 40; i++ {
		turns = append(turns, []toolCall{mkCall(fmt.Sprintf("s%d", i), "write_file",
			map[string]any{"path": fmt.Sprintf("f%d.txt", i), "content": "x"})})
	}
	f := &fakeLLM{turns: turns}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	defer srv.Close()
	cfg.FreeLLMAPI.URL = srv.URL
	runChat(t, core, "haz 40 archivos", nil)
	h := core.History()
	if last := h[len(h)-1]; last.Content != "Todo listo." {
		t.Fatalf("no terminó la tarea: %+v", last)
	}
	if _, err := os.Stat(filepath.Join(core.Workspace(), "f39.txt")); err != nil {
		t.Fatalf("falta el último archivo: %v", err)
	}
}

func TestAgentLoopDetection(t *testing.T) {
	cfg, core := agentCore(t)
	cfg.AgentAuto = true
	var turns [][]toolCall
	for i := 0; i < 20; i++ {
		turns = append(turns, []toolCall{mkCall(fmt.Sprintf("r%d", i), "read_file", map[string]any{"path": "nada.txt"})})
	}
	f := &fakeLLM{turns: turns}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	defer srv.Close()
	cfg.FreeLLMAPI.URL = srv.URL
	runChat(t, core, "lee", nil)
	h := core.History()
	last := h[len(h)-1]
	if !strings.Contains(last.Content, "repitiendo") || len(f.reqs) != agentLoopRepeats {
		t.Fatalf("no detectó el bucle: %d peticiones, %+v", len(f.reqs), last)
	}

	// Tope opcional de la configuración.
	f2 := &fakeLLM{turns: turns}
	srv2 := httptest.NewServer(http.HandlerFunc(f2.handler))
	defer srv2.Close()
	cfg.FreeLLMAPI.URL = srv2.URL
	cfg.AgentMaxSteps = 2
	runChat(t, core, "lee", nil)
	h = core.History()
	if last := h[len(h)-1]; !strings.Contains(last.Content, "2 pasos") || len(f2.reqs) != 2 {
		t.Fatalf("tope: %d peticiones, %+v", len(f2.reqs), last)
	}
}
