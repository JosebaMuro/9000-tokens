package main

import (
	"archive/zip"
	"bufio"
	"context"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/emersion/go-imap/backend/memory"
	"github.com/emersion/go-imap/server"
)

func TestCron(t *testing.T) {
	loc := time.Local
	base := time.Date(2026, 12, 10, 12, 34, 50, 0, loc) // jueves
	for _, c := range []struct {
		spec, want string
	}{
		{"0 8 * * 1-5", "2026-12-11 08:00"},
		{"*/15 * * * *", "2026-12-10 12:45"},
		{"@daily", "2026-12-11 00:00"},
		{"30 18 * * fri", "2026-12-11 18:30"},
		{"0 9 1 * *", "2027-01-01 09:00"},
		{"0 0 * * 7", "2026-12-13 00:00"},
		{"0 10 24 dec *", "2026-12-24 10:00"},
		{"5 4 * * sun", "2026-12-13 04:05"},
		{"0 12 15 * 1", "2026-12-14 12:00"}, // día 15 O lunes
	} {
		cs, err := parseCron(c.spec)
		if err != nil {
			t.Fatalf("%s: %v", c.spec, err)
		}
		if got := cs.next(base).Format("2006-01-02 15:04"); got != c.want {
			t.Errorf("%s: %s, quería %s", c.spec, got, c.want)
		}
	}
	for _, bad := range []string{"* * *", "61 * * * *", "0 25 * * *", "a b c d e"} {
		if _, err := parseCron(bad); err == nil {
			t.Errorf("%q debería fallar", bad)
		}
	}
	if d, _ := parseEvery("1d"); d != 24*time.Hour {
		t.Error("1d")
	}
	if d, _ := parseEvery("90"); d != 90*time.Minute {
		t.Error("90")
	}
	if at, _ := parseAt("08:00", base); at.Format("2006-01-02 15:04") != "2026-12-11 08:00" {
		t.Errorf("08:00 → %v", at)
	}
	if at, _ := parseAt("+30m", base); !at.Equal(base.Add(30 * time.Minute)) {
		t.Error("+30m")
	}
}

func TestSecrets(t *testing.T) {
	testCore(t)
	if out, ok := secretsTool(map[string]any{"action": "set", "name": "mi-clave", "value": "s3cr3t-valor"}); !ok {
		t.Fatal(out)
	}
	s, err := expandSecrets("curl -H 'X: {{secret:MI_CLAVE}}'")
	if err != nil || !strings.Contains(s, "s3cr3t-valor") {
		t.Fatalf("expand: %q %v", s, err)
	}
	if _, err := expandSecrets("{{secret:NO_EXISTE}}"); err == nil {
		t.Fatal("debería fallar")
	}
	if r := redactSecrets("la clave es s3cr3t-valor."); strings.Contains(r, "s3cr3t") {
		t.Fatalf("no tapa: %q", r)
	}
	out, _ := secretsTool(map[string]any{"action": "list"})
	if !strings.Contains(out, "MI_CLAVE") || strings.Contains(out, "s3cr3t") {
		t.Fatalf("list: %q", out)
	}
	found := false
	for _, e := range cmdEnv(t.TempDir()) {
		found = found || e == "MI_CLAVE=s3cr3t-valor"
	}
	if !found {
		t.Fatal("no va en el entorno")
	}
	if st, _ := os.Stat(secretsPath()); st.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Fatalf("permisos %v", st.Mode())
	}
}

func TestPlanAndArchive(t *testing.T) {
	ws := t.TempDir()
	planTool(ws, map[string]any{"action": "set", "items": []any{"uno", "dos"}})
	out, _ := planTool(ws, map[string]any{"action": "update", "index": float64(1), "status": "done"})
	if !strings.Contains(out, "1. [x] uno") || !strings.Contains(out, "(1 de 2") {
		t.Fatalf("plan: %s", out)
	}
	if !strings.Contains(planPrompt(ws), "dos") {
		t.Fatal("el plan no va en las instrucciones")
	}
	os.MkdirAll(filepath.Join(ws, "src", "sub"), 0o755)
	os.WriteFile(filepath.Join(ws, "src", "a.txt"), []byte("hola"), 0o644)
	os.WriteFile(filepath.Join(ws, "src", "sub", "b.txt"), []byte("adiós"), 0o644)
	for _, arc := range []string{"x.zip", "x.tar.gz"} {
		if out, ok := archiveTool(ws, map[string]any{"action": "create", "archive": arc, "paths": []any{"src"}}); !ok {
			t.Fatal(out)
		}
		if out, ok := archiveTool(ws, map[string]any{"action": "extract", "archive": arc, "dest": "out-" + arc}); !ok {
			t.Fatal(out)
		}
		b, _ := os.ReadFile(filepath.Join(ws, "out-"+arc, "src", "sub", "b.txt"))
		if string(b) != "adiós" {
			t.Fatalf("%s: %q", arc, b)
		}
	}
	// zip-slip
	f, _ := os.Create(filepath.Join(ws, "malo.zip"))
	zw := newZipWith(f, "../../fuera.txt")
	zw.Close()
	f.Close()
	if out, ok := archiveTool(ws, map[string]any{"action": "extract", "archive": "malo.zip"}); ok {
		t.Fatalf("zip-slip: %s", out)
	}
}

func TestDocuments(t *testing.T) {
	ws := t.TempDir()
	md := "# Informe ñ\n\nTexto con **negrita** y [enlace](https://x.es).\n\n- uno\n- dos\n\n| a | b |\n|---|---|\n| 1 | 2 |\n"
	for _, f := range []string{"i.docx", "i.pdf", "i.html"} {
		if out, ok := createDocumentTool(ws, map[string]any{"path": f, "content": md}); !ok {
			t.Fatalf("%s: %s", f, out)
		}
	}
	if out, ok := createDocumentTool(ws, map[string]any{"path": "t.xlsx", "rows": []any{[]any{"nombre", "precio"}, []any{"pan", 1.5}, []any{"código", "007"}}}); !ok {
		t.Fatal(out)
	}
	for f, want := range map[string]string{"i.docx": "negrita", "i.pdf": "Informe", "i.html": "negrita", "t.xlsx": "1.5"} {
		out, ok := readDocumentTool(ws, map[string]any{"path": f})
		if !ok || !strings.Contains(out, want) {
			t.Errorf("%s: %q", f, out)
		}
	}
	out, _ := readDocumentTool(ws, map[string]any{"path": "t.xlsx"})
	if !strings.Contains(out, "código,007") {
		t.Errorf("xlsx: %q", out)
	}
}

func TestScrape(t *testing.T) {
	ws := t.TempDir()
	os.WriteFile(filepath.Join(ws, "p.html"), []byte(`<html><head><title>Tienda</title></head><body>
<h1>Ofertas</h1><div class="p"><span class="n">Pan</span><b class="price">1,20 €</b></div>
<div class="p"><span class="n">Leche</span><b class="price">0,99 €</b></div><a href="/mas">Más</a>
<table><tr><th>a</th><th>b</th></tr><tr><td>1</td><td>2</td></tr></table></body></html>`), 0o644)
	out, ok := scrapeTool(context.Background(), ws, map[string]any{"path": "p.html", "selector": ".price"})
	if !ok || !strings.Contains(out, "1,20 €") || !strings.Contains(out, "0,99 €") {
		t.Fatalf("selector: %s", out)
	}
	out, _ = scrapeTool(context.Background(), ws, map[string]any{"path": "p.html", "extract": "tables"})
	if !strings.Contains(out, "a,b\n1,2") {
		t.Fatalf("tablas: %s", out)
	}
	out, _ = scrapeTool(context.Background(), ws, map[string]any{"path": "p.html"})
	if !strings.Contains(out, "Tienda") || !strings.Contains(out, "# Ofertas") {
		t.Fatalf("resumen: %s", out)
	}
}

func TestRunCodeAndWait(t *testing.T) {
	testCore(t)
	ws := t.TempDir()
	if lookTool("node") != "" {
		out, ok := runCodeTool(context.Background(), ws, map[string]any{"language": "javascript", "code": "console.log(6*7)"})
		if !ok || !strings.Contains(out, "42") {
			t.Fatalf("node: %s", out)
		}
	}
	if lookTool("python3", "python") != "" {
		out, ok := runCodeTool(context.Background(), ws, map[string]any{"language": "python", "code": "import sys; print(sys.stdin.read().upper())", "stdin": "hola"})
		if !ok || !strings.Contains(out, "HOLA") {
			t.Fatalf("python: %s", out)
		}
	}
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	defer l.Close()
	out, ok := waitForTool(context.Background(), ws, map[string]any{"port": l.Addr().String(), "seconds": float64(5)})
	if !ok {
		t.Fatal(out)
	}
	go func() {
		time.Sleep(1500 * time.Millisecond)
		os.WriteFile(filepath.Join(ws, "listo.txt"), []byte("x"), 0o644)
	}()
	if out, ok := waitForTool(context.Background(), ws, map[string]any{"file": "listo.txt", "seconds": float64(10)}); !ok {
		t.Fatal(out)
	}
	if lookTool("git") != "" {
		gitTool(context.Background(), ws, map[string]any{"args": []any{"init", "-q"}})
		out, ok := gitTool(context.Background(), ws, map[string]any{"args": []any{"status", "--short"}})
		if !ok || !strings.Contains(out, "listo.txt") {
			t.Fatalf("git: %s", out)
		}
		spec := toolSpecByName("git")
		if !spec.RiskyFn(map[string]any{"args": []any{"push"}}) || spec.RiskyFn(map[string]any{"args": []any{"status"}}) {
			t.Fatal("permisos de git")
		}
	}
}

func TestNotifyNtfy(t *testing.T) {
	testCore(t)
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, 100)
		n, _ := r.Body.Read(b)
		got = r.URL.Path + "|" + r.Header.Get("Title") + "|" + string(b[:n])
	}))
	defer srv.Close()
	secretsTool(map[string]any{"action": "set", "name": "NTFY_SERVER", "value": srv.URL})
	secretsTool(map[string]any{"action": "set", "name": "NTFY_TOPIC", "value": "mi-tema"})
	out, ok := notifyAll(context.Background(), "Hecho", "La copia terminó", "ntfy")
	if !ok || got != "/mi-tema|Hecho|La copia terminó" {
		t.Fatalf("%s · %q", out, got)
	}
	if l := Notices(); len(l) == 0 || l[len(l)-1].Title != "Hecho" {
		t.Fatal("no se guardó el aviso")
	}
}

// Servidor SMTP mínimo para la prueba.
func fakeSMTP(t *testing.T) (string, *string) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var data string
	var mu sync.Mutex
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		r := bufio.NewReader(c)
		say := func(s string) { fmt.Fprintf(c, "%s\r\n", s) }
		say("220 prueba")
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			cmd := strings.ToUpper(strings.TrimSpace(line))
			switch {
			case strings.HasPrefix(cmd, "EHLO"):
				say("250-prueba")
				say("250 AUTH PLAIN")
			case strings.HasPrefix(cmd, "AUTH PLAIN"):
				dec, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(line[11:]))
				if string(dec) == "\x00yo@ejemplo.com\x00clave" {
					say("235 ok")
				} else {
					say("535 mal")
				}
			case strings.HasPrefix(cmd, "DATA"):
				say("354 adelante")
				var sb strings.Builder
				for {
					l, _ := r.ReadString('\n')
					if l == ".\r\n" {
						break
					}
					sb.WriteString(l)
				}
				mu.Lock()
				data = sb.String()
				mu.Unlock()
				say("250 ok")
			case strings.HasPrefix(cmd, "QUIT"):
				say("221 adiós")
				return
			default:
				say("250 ok")
			}
		}
	}()
	t.Cleanup(func() { l.Close() })
	return l.Addr().String(), &data
}

func TestEmail(t *testing.T) {
	testCore(t)
	ws := t.TempDir()
	os.WriteFile(filepath.Join(ws, "informe.txt"), []byte("contenido adjunto"), 0o644)
	addr, data := fakeSMTP(t)
	host, port, _ := net.SplitHostPort(addr)
	for k, v := range map[string]string{"EMAIL_ADDRESS": "yo@ejemplo.com", "EMAIL_PASSWORD": "clave", "SMTP_HOST": host, "SMTP_PORT": port} {
		secretsTool(map[string]any{"action": "set", "name": k, "value": v})
	}
	c := &Core{}
	out, ok := c.sendEmailTool(ws, map[string]any{"to": "tu@ejemplo.com", "subject": "Informe ñ", "body": "Hola", "attachments": []any{"informe.txt"}})
	if !ok {
		t.Fatal(out)
	}
	time.Sleep(200 * time.Millisecond)
	if !strings.Contains(*data, "informe.txt") || !strings.Contains(*data, "Subject: =?utf-8?q?Informe_=C3=B1?=") {
		t.Fatalf("correo: %s", *data)
	}

	// IMAP con el servidor de memoria de go-imap (usuario «username», clave «password»).
	s := server.New(memory.New())
	s.AllowInsecureAuth = true
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	go s.Serve(l)
	defer s.Close()
	h, p, _ := net.SplitHostPort(l.Addr().String())
	for k, v := range map[string]string{"IMAP_HOST": h, "IMAP_PORT": p, "IMAP_USER": "username", "IMAP_PASSWORD": "password"} {
		secretsTool(map[string]any{"action": "set", "name": k, "value": v})
	}
	out, ok = readEmailTool(ws, map[string]any{})
	if !ok || !strings.Contains(out, "uid 6") || !strings.Contains(out, "A little message, just for you") {
		t.Fatalf("list: %s", out)
	}
	out, ok = readEmailTool(ws, map[string]any{"action": "read", "uid": float64(6)})
	if !ok || !strings.Contains(out, "Hi there :)") {
		t.Fatalf("read: %s", out)
	}
}

func TestBrowser(t *testing.T) {
	testCore(t)
	if findBrowser() == "" {
		t.Skip("no hay navegador")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/hola" {
			fmt.Fprintf(w, "<html><body><h1>Hola %s</h1></body></html>", r.URL.Query().Get("n"))
			return
		}
		fmt.Fprint(w, `<html><head><title>Formulario</title></head><body><div id="app"></div>
<script>document.getElementById('app').innerHTML='<form action="/hola"><input name="n" placeholder="Tu nombre"><button>Enviar</button></form>'</script></body></html>`)
	}))
	defer srv.Close()
	t.Cleanup(closeBrowser)
	ws := t.TempDir()
	c := &Core{}
	out, ok := c.browserTool(context.Background(), ws, map[string]any{"action": "open", "url": srv.URL})
	if !ok || !strings.Contains(out, `input[text] "Tu nombre" name=n`) {
		t.Fatalf("open: %s", out)
	}
	if out, ok := c.browserTool(context.Background(), ws, map[string]any{"action": "type", "ref": float64(1), "text": "Joseba"}); !ok {
		t.Fatal(out)
	}
	if out, ok := c.browserTool(context.Background(), ws, map[string]any{"action": "click", "text": "Enviar"}); !ok {
		t.Fatal(out)
	}
	out, ok = c.browserTool(context.Background(), ws, map[string]any{"action": "text"})
	if !ok || !strings.Contains(out, "Hola Joseba") {
		t.Fatalf("text: %s", out)
	}
	out, ok = c.browserTool(context.Background(), ws, map[string]any{"action": "screenshot", "path": "cap"})
	if st, err := os.Stat(filepath.Join(ws, "cap.png")); !ok || err != nil || st.Size() < 1000 {
		t.Fatalf("captura: %s %v", out, err)
	}
}

// Subagente y tarea programada con el FreeLLMAPI de mentira.
func TestDelegateAndTask(t *testing.T) {
	cfg, core := agentCore(t)
	f := &fakeLLM{turns: [][]toolCall{
		{mkCall("d1", "delegate_task", map[string]any{"task": "escribe sub.txt"})},
		{mkCall("s1", "write_file", map[string]any{"path": "sub.txt", "content": "del subagente"})},
	}}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	defer srv.Close()
	cfg.FreeLLMAPI.URL = srv.URL
	var titles []string
	runChat(t, core, "reparte", func(ev ToolEvent) {
		if ev.Phase == "end" {
			titles = append(titles, ev.Title)
		}
	})
	if b, _ := os.ReadFile(filepath.Join(core.Workspace(), "sub.txt")); string(b) != "del subagente" {
		t.Fatalf("el subagente no escribió: %q", b)
	}
	if !strings.Contains(strings.Join(titles, "|"), "↳ Escribir sub.txt") {
		t.Fatalf("pasos: %v", titles)
	}
	// El subagente no ve delegate_task.
	f.mu.Lock()
	sub := f.reqs[1]
	f.mu.Unlock()
	for _, tl := range sub["tools"].([]any) {
		if strings.Contains(fmt.Sprint(tl), "delegate_task") {
			t.Fatal("el subagente puede delegar")
		}
	}

	// Tarea programada sin permiso: run_command se niega; con permiso, se hace.
	out, ok := core.scheduleTaskTool(context.Background(), map[string]any{"name": "eco", "prompt": "ejecuta eco", "every": "1h", "auto": false, "notify": false})
	if !ok {
		t.Fatal(out)
	}
	task := LoadTasks()[0]
	f.mu.Lock()
	f.turns = [][]toolCall{{mkCall("r1", "run_command", map[string]any{"command": "echo hecho > eco.txt"})}}
	f.mu.Unlock()
	core.RunTask(context.Background(), task, "prueba")
	if _, err := os.Stat(filepath.Join(core.Workspace(), "eco.txt")); err == nil {
		t.Fatal("ejecutó sin permiso")
	}
	task.Auto = true
	f.mu.Lock()
	f.turns = [][]toolCall{{mkCall("r2", "run_command", map[string]any{"command": "echo hecho > eco.txt"})}}
	f.mu.Unlock()
	res, ok := core.RunTask(context.Background(), task, "prueba")
	if _, err := os.Stat(filepath.Join(core.Workspace(), "eco.txt")); err != nil || !ok || res != "Todo listo." {
		t.Fatalf("no ejecutó con permiso: %v %q", err, res)
	}
	if tt := LoadTasks()[0]; tt.Runs != 2 || tt.NextRun.IsZero() || !strings.Contains(taskLogTail(tt.ID, 4000), "Escribir") && !strings.Contains(taskLogTail(tt.ID, 4000), "Ejecutar") {
		t.Fatalf("registro: %+v\n%s", tt, taskLogTail(tt.ID, 4000))
	}
	if out, _ := core.manageTasksTool(map[string]any{"action": "list"}); !strings.Contains(out, "eco") {
		t.Fatal(out)
	}
}

func TestWatcher(t *testing.T) {
	_, core := agentCore(t)
	ws := core.Workspace()
	os.MkdirAll(filepath.Join(ws, "entrada"), 0o755)
	tk := &Task{ID: "w1", Watch: "entrada"}
	s := &scheduler{c: core, running: map[string]bool{"w1": true}, snaps: map[string]map[string]fileSig{}, pending: map[string][]string{}}
	s.checkWatch(tk, false) // primera foto
	os.WriteFile(filepath.Join(ws, "entrada", "nuevo.csv"), []byte("a"), 0o644)
	s.checkWatch(tk, false) // ve el cambio, espera
	if len(s.pending["w1"]) != 1 || s.pending["w1"][0] != "nuevo: nuevo.csv" {
		t.Fatalf("pendientes: %v", s.pending)
	}
	// running[w1] = true hace que launch no lance nada: solo comprobamos que vacía la cola.
	s.checkWatch(tk, false)
	if len(s.pending["w1"]) != 0 {
		t.Fatal("no lanzó")
	}
}

func TestToolNamesUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, tl := range agentTools {
		if seen[tl.Name] {
			t.Fatalf("repetida: %s", tl.Name)
		}
		seen[tl.Name] = true
		if toolTitle(tl.Name, map[string]any{}) == "" {
			t.Errorf("sin título: %s", tl.Name)
		}
	}
	if len(agentTools) < 45 {
		t.Fatalf("solo %d herramientas", len(agentTools))
	}
	_ = exec.Command
}

func newZipWith(f *os.File, name string) *zip.Writer {
	z := zip.NewWriter(f)
	w, _ := z.Create(name)
	w.Write([]byte("x"))
	return z
}
