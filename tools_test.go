package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestKnowledgeSearch(t *testing.T) {
	testCore(t)
	out, ok := knowledgeSearchTool("plantilla python leer argumentos", 3)
	if !ok || !strings.Contains(out, "Plantilla Python") || !strings.Contains(out, "INFINITO_ARGS") {
		t.Fatalf("no encuentra la plantilla:\n%s", out)
	}
	out, _ = knowledgeSearchTool("cómo crear herramientas nuevas", 2)
	if !strings.Contains(out, "create_tool") {
		t.Fatalf("no encuentra la guía:\n%s", out)
	}
	list, _ := knowledgeSearchTool("", 0)
	if !strings.Contains(list, "Herramientas integradas del agente") {
		t.Fatalf("lista: %s", list)
	}
	if _, ok := knowledgeAddTool("API de la tienda", "## Pedidos\nLa API de pedidos de Zapatería Iñaki necesita la cabecera X-Tienda-Token."); !ok {
		t.Fatal("knowledge_add")
	}
	out, _ = knowledgeSearchTool("cabecera pedidos zapateria", 1)
	if !strings.Contains(out, "X-Tienda-Token") || !strings.Contains(out, "tuyo") {
		t.Fatalf("no encuentra lo añadido:\n%s", out)
	}
	// Las herramientas propias de toolDefs y las integradas no se mezclan.
	for _, n := range []string{"knowledge_search", "create_tool", "search_files", "http_request", "start_process"} {
		if !builtinTool(n) {
			t.Errorf("falta %s", n)
		}
	}
}

func TestCreateToolAndUse(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("usa sh")
	}
	cfg, core := agentCore(t)
	code := "#!/bin/sh\nARGS=\"${INFINITO_ARGS:-$(cat)}\"\nn=$(printf '%s' \"$ARGS\" | sed -n 's/.*\"nombre\"[[:space:]]*:[[:space:]]*\"\\([^\"]*\\)\".*/\\1/p')\n[ -z \"$n\" ] && { echo falta nombre; exit 1; }\necho \"Hola, $n\"\n"
	f := &fakeLLM{turns: [][]toolCall{
		{mkCall("c1", "knowledge_search", map[string]any{"query": "crear herramienta plantilla shell"})},
		{mkCall("c2", "create_tool", map[string]any{
			"name": "saludar", "description": "Saluda a alguien", "runtime": "shell", "code": code,
			"parameters": map[string]any{"nombre": map[string]any{"type": "string", "description": "A quién"}},
			"required":   []any{"nombre"}, "test_args": map[string]any{"nombre": "Prueba"}})},
		{mkCall("c3", "saludar", map[string]any{"nombre": "Joseba"}),
			mkCall("c4", "remember", map[string]any{"note": "Al usuario le gusta que le saluden"})},
		{mkCall("c5", "search_files", map[string]any{"pattern": "saluden"}),
			mkCall("c6", "system_info", map[string]any{}),
			mkCall("c7", "manage_tools", map[string]any{"action": "list"})},
	}}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	defer srv.Close()
	cfg.FreeLLMAPI.URL = srv.URL
	var asks []string
	runChat(t, core, "crea una herramienta para saludar", func(ev ToolEvent) {
		if ev.Phase == "ask" {
			asks = append(asks, ev.Name)
			if ev.Name == "create_tool" && !strings.Contains(ev.Result, "Hola, $n") {
				t.Errorf("el permiso no enseña el código: %q", ev.Result)
			}
			go func() { _ = core.Approve(ev.ID, "yes") }()
		}
	})
	if strings.Join(asks, ",") != "create_tool,saludar" {
		t.Errorf("permisos pedidos: %v", asks)
	}
	res := map[string]storedMsg{}
	for _, h := range core.History() {
		if h.Kind == "tool" {
			res[h.ToolCallID] = h
		}
	}
	if !strings.Contains(res["c1"].Content, "Plantilla shell") {
		t.Errorf("knowledge_search: %s", short(res["c1"].Content, 300))
	}
	if r := res["c2"]; r.Failed || !strings.Contains(r.Content, "Prueba correcta") || !strings.Contains(r.Content, "Hola, Prueba") {
		t.Errorf("create_tool: %+v", r)
	}
	if r := res["c3"]; r.Failed || strings.TrimSpace(r.Content) != "Hola, Joseba" || r.Title != "Herramienta saludar" {
		t.Errorf("herramienta propia: %+v", r)
	}
	if r := res["c5"]; !strings.Contains(r.Content, ".infinito/memoria.md:1:") {
		t.Errorf("search_files: %+v", r)
	}
	if r := res["c6"]; !strings.Contains(r.Content, "Programas:") {
		t.Errorf("system_info: %+v", r)
	}
	if r := res["c7"]; !strings.Contains(r.Content, "saludar (shell)") {
		t.Errorf("manage_tools: %+v", r)
	}
	// Desde el paso siguiente a crearla, la herramienta va en tools.
	has := func(req map[string]any) bool {
		for _, x := range req["tools"].([]any) {
			if x.(map[string]any)["function"].(map[string]any)["name"] == "saludar" {
				return true
			}
		}
		return false
	}
	if has(f.reqs[0]) || !has(f.reqs[2]) {
		t.Error("la herramienta nueva no se añade a tools al momento")
	}
	// La memoria del proyecto y las herramientas propias van en las instrucciones.
	runChat(t, core, "otra cosa", nil)
	sys := f.reqs[len(f.reqs)-1]["messages"].([]any)[0].(map[string]any)["content"].(string)
	if !strings.Contains(sys, "le gusta que le saluden") || !strings.Contains(sys, "Tus herramientas propias: saludar") {
		t.Errorf("instrucciones sin memoria o herramientas:\n%s", sys)
	}
	// También está en la base de conocimiento.
	if out, _ := knowledgeSearchTool("saludar", 2); !strings.Contains(out, "herramienta propia") {
		t.Errorf("no indexa la herramienta: %s", out)
	}
	if err := DeleteCustomTool("saludar"); err != nil || len(CustomTools()) != 0 {
		t.Fatalf("borrar: %v", err)
	}
}

func TestCreateToolValidation(t *testing.T) {
	_, core := agentCore(t)
	for _, a := range []map[string]any{
		{"name": "run_command", "description": "x", "runtime": "node", "code": "1"},
		{"name": "Mal Nombre", "description": "x", "runtime": "node", "code": "1"},
		{"name": "bien", "description": "x", "runtime": "cobol", "code": "1"},
		{"name": "bien", "description": "x", "runtime": "node", "code": "1", "parameters": map[string]any{"a": "string"}},
		{"name": "bien", "description": "x", "runtime": "node", "code": "1", "required": []any{"b"}},
	} {
		if out, ok := core.createToolTool(context.Background(), a); ok {
			t.Errorf("acepta %v: %s", a, out)
		}
	}
	// El esquema completo también vale.
	out, _ := core.createToolTool(context.Background(), map[string]any{"name": "esquema", "description": "x", "runtime": "node", "code": "console.log(1)",
		"parameters": map[string]any{"type": "object", "properties": map[string]any{"q": map[string]any{"type": "string"}}, "required": []any{"q"}}})
	tl := findCustomTool("esquema")
	if tl == nil || tl.Required[0] != "q" || tl.Parameters["q"] == nil {
		t.Fatalf("esquema completo: %s %+v", out, tl)
	}
}

func TestBackgroundProcess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("usa sh")
	}
	ws := t.TempDir()
	out, ok := startProcess(ws, "echo arrancado; sleep 60", 1)
	if !ok || !strings.Contains(out, "arrancado") || !strings.Contains(out, "en marcha") {
		t.Fatalf("start: %s", out)
	}
	id := strings.Fields(strings.TrimPrefix(out, "Proceso "))[0]
	if l, _ := processOutput(""); !strings.Contains(l, id) {
		t.Fatalf("lista: %s", l)
	}
	if o, ok := stopProcess(id); !ok {
		t.Fatal(o)
	}
	if l, _ := processOutput(""); strings.Contains(l, id) {
		t.Fatalf("sigue en la lista: %s", l)
	}
}

func TestHTTPRequestAndFiles(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"method": r.Method, "body": string(b), "auth": r.Header.Get("Authorization"), "ct": r.Header.Get("Content-Type")})
	}))
	defer srv.Close()
	out, ok := httpRequestTool(context.Background(), map[string]any{"method": "post", "url": srv.URL,
		"headers": map[string]any{"Authorization": "Bearer x"}, "json": map[string]any{"a": 1}})
	if !ok || !strings.Contains(out, `"method": "POST"`) || !strings.Contains(out, `{\"a\":1}`) || !strings.Contains(out, "Bearer x") || !strings.Contains(out, `"ct": "application/json"`) {
		t.Fatalf("http_request: %s", out)
	}
	spec := toolSpecByName("http_request")
	if spec.RiskyFn(map[string]any{"method": "GET"}) || !spec.RiskyFn(map[string]any{"method": "DELETE"}) {
		t.Error("permiso de http_request")
	}

	ws := t.TempDir()
	os.MkdirAll(filepath.Join(ws, "src", "node_modules"), 0o755)
	os.WriteFile(filepath.Join(ws, "src", "app.js"), []byte("const x = 1\nfunction Saludo() {}\n"), 0o644)
	os.WriteFile(filepath.Join(ws, "src", "node_modules", "dep.js"), []byte("function Saludo() {}\n"), 0o644)
	out, _ = searchFilesTool(ws, ws, "function \\w+\\(", true, "*.{js,ts}", 0)
	if !strings.Contains(out, "src/app.js:2:") || strings.Contains(out, "node_modules") {
		t.Errorf("search_files: %s", out)
	}
	out, _ = findFilesTool(ws, ws, "app")
	if strings.TrimSpace(out) != "src/app.js" {
		t.Errorf("find_files: %q", out)
	}
	if !globMatch("*.{js,ts}", "A.TS") || globMatch("*.{js,ts}", "a.py") {
		t.Error("globMatch")
	}
	if err := copyTree(filepath.Join(ws, "src"), filepath.Join(ws, "copia")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(ws, "copia", "app.js")); err != nil {
		t.Error("copyTree")
	}
}
