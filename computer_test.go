package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Pruebas de la 1.8.0: instantáneas, historial y memoria, procesos en
// segundo plano, aislamiento, git integrado y capturas.

func TestSnapshotsRestore(t *testing.T) {
	ws := t.TempDir()
	write := func(rel, s string) {
		p := filepath.Join(ws, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(rel string) string {
		b, err := os.ReadFile(filepath.Join(ws, filepath.FromSlash(rel)))
		if err != nil {
			return "<no existe>"
		}
		return string(b)
	}
	write("a.txt", "uno")
	write("src/b.txt", "dos")
	write("node_modules/x/y.js", "dependencia")
	s1, created, err := TakeSnapshot(ws, "inicio", "t1", true)
	if err != nil || !created || s1.Count != 2 {
		t.Fatalf("primera: %+v %v %v", s1, created, err)
	}
	if _, created, _ := TakeSnapshot(ws, "igual", "t1", true); created {
		t.Fatal("creó una instantánea sin cambios")
	}
	// La IA cambia cosas.
	write("a.txt", "UNO CAMBIADO")
	os.RemoveAll(filepath.Join(ws, "src"))
	write("nuevo/c.txt", "tres")
	write("node_modules/x/y.js", "otra dependencia")
	d, err := SnapshotDiff(ws, s1.ID)
	if err != nil || !strings.Contains(d, "nuevo/c.txt") || !strings.Contains(d, "src/b.txt") || !strings.Contains(d, "a.txt") {
		t.Fatalf("diff: %v\n%s", err, d)
	}
	msg, err := RestoreSnapshot(ws, s1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if read("a.txt") != "uno" || read("src/b.txt") != "dos" || read("nuevo/c.txt") != "<no existe>" {
		t.Fatalf("no restauró: %s | %q %q %q", msg, read("a.txt"), read("src/b.txt"), read("nuevo/c.txt"))
	}
	if _, err := os.Stat(filepath.Join(ws, "nuevo")); !os.IsNotExist(err) {
		t.Error("dejó la carpeta nueva vacía")
	}
	if read("node_modules/x/y.js") != "otra dependencia" {
		t.Error("tocó node_modules")
	}
	// Restaurar también se puede deshacer.
	l := ListSnapshots(ws)
	if len(l) < 2 || !strings.HasPrefix(l[0].Label, "antes de volver") {
		t.Fatalf("lista: %+v", l)
	}
	if _, err := RestoreSnapshot(ws, l[0].ID); err != nil {
		t.Fatal(err)
	}
	if read("a.txt") != "UNO CAMBIADO" || read("nuevo/c.txt") != "tres" {
		t.Fatal("no deshizo la restauración")
	}
	if _, err := loadSnapshot(ws, "../x"); err == nil {
		t.Fatal("acepta ids con rutas")
	}
}

func TestSnapshotsPrune(t *testing.T) {
	ws := t.TempDir()
	for i := 0; i < snapKeep+5; i++ {
		os.WriteFile(filepath.Join(ws, "f.txt"), []byte(strings.Repeat("x", i+1)), 0o644)
		if _, _, err := TakeSnapshot(ws, "v", "", true); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	if n := len(ListSnapshots(ws)); n != snapKeep {
		t.Fatalf("quedan %d", n)
	}
	n := 0
	filepath.WalkDir(filepath.Join(snapDir(ws), "objetos"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return nil
	})
	if n != snapKeep {
		t.Fatalf("objetos: %d", n)
	}
}

// El agente guarda instantáneas antes de cambiar archivos y «Deshacer» vuelve
// al estado anterior al último mensaje; el historial apunta lo que hizo.
func TestAgentUndoAndHistory(t *testing.T) {
	cfg, core := agentCore(t)
	cfg.AgentAuto = true
	ws := core.Workspace()
	os.WriteFile(filepath.Join(ws, "notas.txt"), []byte("original\n"), 0o644)
	f := &fakeLLM{turns: [][]toolCall{
		{mkCall("c1", "write_file", map[string]any{"path": "notas.txt", "content": "estropeado\n"}),
			mkCall("c2", "write_file", map[string]any{"path": "extra.txt", "content": "nuevo\n"})},
		{mkCall("c3", "remember", map[string]any{"note": "El proyecto usa tabuladores"}),
			mkCall("c4", "remember", map[string]any{"note": "Nota que sobra"})},
		{mkCall("c5", "memory", map[string]any{"action": "forget", "n": 2})},
		{mkCall("c6", "project_history", map[string]any{"query": "notas"})},
	}}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	defer srv.Close()
	cfg.FreeLLMAPI.URL = srv.URL
	runChat(t, core, "cambia las notas", nil)
	if b, _ := os.ReadFile(filepath.Join(ws, "notas.txt")); string(b) != "estropeado\n" {
		t.Fatalf("no escribió: %q", b)
	}
	mem := projectMemoryAt(ws)
	if !strings.Contains(mem, "tabuladores") || strings.Contains(mem, "sobra") {
		t.Fatalf("memoria: %q", mem)
	}
	var hist string
	for _, h := range core.History() {
		if h.ToolCallID == "c6" {
			hist = h.Content
		}
	}
	if !strings.Contains(hist, "Escribir notas.txt") {
		t.Fatalf("project_history: %q", hist)
	}
	if p := historyPrompt(ws); !strings.Contains(p, "Pedido: cambia las notas") {
		t.Fatalf("historial en las instrucciones: %q", p)
	}
	if p := core.agentPrompt(); !strings.Contains(p, "Pedido: cambia las notas") || !strings.Contains(p, "screenshot") {
		t.Fatalf("instrucciones sin historial: %q", p[len(p)-800:])
	}
	if _, err := core.UndoLastTurn(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(ws, "notas.txt")); string(b) != "original\n" {
		t.Fatalf("no deshizo: %q", b)
	}
	if _, err := os.Stat(filepath.Join(ws, "extra.txt")); !os.IsNotExist(err) {
		t.Fatal("dejó el archivo nuevo")
	}
	// La memoria (.infinito) no se toca al deshacer.
	if !strings.Contains(projectMemoryAt(ws), "tabuladores") {
		t.Fatal("deshacer borró la memoria")
	}
}

func TestBackgroundProcesses(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("usa sh")
	}
	ws := t.TempDir()
	out, ok := startProcessOpts(context.Background(), ws,
		`echo arrancando; sleep 1; echo "servidor listo en 8080"; while read l; do echo "eco: $l"; done`, "eco", 10, "listo en")
	if !ok || !strings.Contains(out, "servidor listo") || !strings.Contains(out, "eco (") {
		t.Fatalf("start: %s", out)
	}
	id := ""
	for _, p := range Processes() {
		if p.Name == "eco" {
			id = p.ID
		}
	}
	if id == "" {
		t.Fatal("no está en la lista")
	}
	out, ok = processInput(id, "hola", true)
	if !ok || !strings.Contains(out, "eco: hola") {
		t.Fatalf("input: %s", out)
	}
	out, _ = processOutputOpts(context.Background(), id, 1, "no aparece nunca", 2)
	if !strings.Contains(out, "Todavía no ha aparecido") {
		t.Fatalf("wait_for_text: %s", out)
	}
	if b, err := os.ReadFile(procLogPath(ws, id)); err != nil || !strings.Contains(string(b), "eco: hola") {
		t.Fatalf("log: %q %v", b, err)
	}
	if out, ok := stopProcess(id); !ok {
		t.Fatal(out)
	}
	// run_command con background=true deja el comando en marcha.
	cfg, core := agentCore(t)
	cfg.AgentAuto = true
	ev, res := core.runTool(context.Background(), mkCall("b1", "run_command", map[string]any{"command": "sleep 30", "background": true}), func(chatEvent) {})
	_ = ev
	if !strings.Contains(res, "en marcha") {
		t.Fatalf("background: %s", res)
	}
	StopProcesses()
	if len(Processes()) != 0 {
		t.Fatal("quedan procesos")
	}
}

func TestSandboxBwrap(t *testing.T) {
	if runtime.GOOS != "linux" || which("bwrap") == "" || exec.Command("bwrap", "--ro-bind", "/", "/", "--dev", "/dev", "true").Run() != nil {
		t.Skip("sin bubblewrap")
	}
	cfg, core := agentCore(t)
	cfg.Sandbox = sbAuto
	forgetSandboxProbe()
	st := SandboxState()
	if !st.Active || st.Kind != "bwrap" {
		t.Fatalf("estado: %+v", st)
	}
	if !sandboxSkipsAsk("run_command") || sandboxSkipsAsk("delete_path") {
		t.Fatal("permisos con caja")
	}
	ws := core.Workspace()
	home, _ := os.UserHomeDir()
	secret := filepath.Join(home, ".infinito-prueba-secreta")
	os.WriteFile(secret, []byte("secreto"), 0o600)
	defer os.Remove(secret)
	out, ok := runCommand(context.Background(), ws, "echo dentro > hecho.txt; cat "+secret+"; touch /etc/infinito-prueba 2>&1 || echo solo-lectura; echo $HOME", 30)
	if !ok && !strings.Contains(out, "solo-lectura") {
		t.Logf("salida: %s", out)
	}
	if b, _ := os.ReadFile(filepath.Join(ws, "hecho.txt")); string(b) != "dentro\n" {
		t.Fatalf("no escribe en el proyecto: %q\n%s", b, out)
	}
	if strings.Contains(out, "secreto") {
		t.Fatalf("ve la carpeta personal del usuario:\n%s", out)
	}
	if !strings.Contains(out, "solo-lectura") {
		t.Fatalf("puede escribir en /etc:\n%s", out)
	}
	if _, err := os.Stat("/etc/infinito-prueba"); err == nil {
		os.Remove("/etc/infinito-prueba")
		t.Fatal("escribió en /etc")
	}
	if p := sandboxPrompt(); !strings.Contains(p, "bubblewrap") {
		t.Fatalf("prompt: %q", p)
	}
	cfg.Sandbox = sbOff
	if SandboxState().Active || sandboxSkipsAsk("run_command") {
		t.Fatal("sigue activa con el ajuste en no")
	}
}

func TestGitLite(t *testing.T) {
	dir := t.TempDir()
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	os.Chdir(dir)
	git := func(args ...string) string {
		var o, e bytes.Buffer
		if rc := runGitLite(args, &o, &e); rc != 0 {
			t.Fatalf("git %v: %s", args, e.String())
		}
		return o.String()
	}
	git("init")
	os.WriteFile("a.txt", []byte("hola\n"), 0o644)
	git("add", ".")
	git("config", "user.name", "Prueba")
	if out := git("commit", "-m", "primero"); !strings.Contains(out, "primero") {
		t.Fatal(out)
	}
	os.WriteFile("a.txt", []byte("hola\nadios\n"), 0o644)
	if out := git("status"); !strings.Contains(out, "a.txt") {
		t.Fatal(out)
	}
	if out := git("diff"); !strings.Contains(out, "+adios") {
		t.Fatal(out)
	}
	git("commit", "-am", "segundo")
	if out := git("log", "--oneline"); !strings.Contains(out, "segundo") || !strings.Contains(out, "primero") {
		t.Fatal(out)
	}
	if out := git("log", "-n", "1"); !strings.Contains(out, "Author: Prueba") || strings.Contains(out, "primero") {
		t.Fatal(out)
	}
	git("checkout", "-b", "dev")
	if out := git("branch"); !strings.Contains(out, "* dev") {
		t.Fatal(out)
	}
	if out := git("rev-parse", "--abbrev-ref", "HEAD"); strings.TrimSpace(out) != "dev" {
		t.Fatal(out)
	}
	var e bytes.Buffer
	if rc := runGitLite([]string{"rebase", "main"}, &bytes.Buffer{}, &e); rc == 0 || !strings.Contains(e.String(), "instala git") {
		t.Fatalf("rebase: %d %s", rc, e.String())
	}
}

func TestScreenshotBrowser(t *testing.T) {
	if findBrowser() == "" {
		t.Skip("sin navegador")
	}
	_, core := agentCore(t)
	ws := core.Workspace()
	os.WriteFile(filepath.Join(ws, "index.html"), []byte("<h1 style='color:red'>Hola captura</h1>"), 0o644)
	defer closeBrowser()
	out, ok := core.screenshotTool(context.Background(), ws, map[string]any{"file": "index.html", "path": "capturas/prueba", "look": false})
	if !ok || !strings.Contains(out, "capturas/prueba.png") {
		t.Fatalf("captura: %s", out)
	}
	small, err := visionCopy(filepath.Join(ws, "capturas", "prueba.png"))
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(small)
	if _, ok := core.screenshotTool(context.Background(), ws, map[string]any{"file": "../fuera.html"}); ok {
		t.Fatal("abrió un archivo de fuera")
	}
}

func TestRuntimesAndShim(t *testing.T) {
	_, core := agentCore(t)
	rs := Runtimes()
	if len(rs) > 0 && rs[len(rs)-1].Name == "ffmpeg" { // solo si hay ffmpeg
		rs = rs[:len(rs)-1]
	}
	if len(rs) != 3 {
		t.Fatalf("entornos: %+v", rs)
	}
	if !strings.Contains(runtimesInfo(), "git") {
		t.Fatal(runtimesInfo())
	}
	_ = core
	if runtime.GOOS == "windows" {
		return
	}
	// Sin git en el PATH, el lanzador de `infinito git` entra en el PATH.
	t.Setenv("PATH", t.TempDir())
	found := false
	for _, d := range runtimeBinDirs() {
		if d == shimDir() {
			found = true
		}
	}
	if !found || !isFile(filepath.Join(shimDir(), "git")) {
		t.Fatalf("sin lanzador de git: %v", runtimeBinDirs())
	}
}

func TestTUIComputerCommands(t *testing.T) {
	_, core := agentCore(t)
	os.WriteFile(filepath.Join(core.Workspace(), "x.txt"), []byte("1"), 0o644)
	if out := core.computerCommand("/instantaneas", "guardar a mano"); !strings.Contains(out, "Instantánea guardada") {
		t.Fatal(out)
	}
	if out := core.computerCommand("/instantaneas", ""); !strings.Contains(out, "a mano") {
		t.Fatal(out)
	}
	if out := core.computerCommand("/memoria", "usar tabuladores"); !strings.Contains(out, "Guardado") {
		t.Fatal(out)
	}
	if out := core.computerCommand("/entornos", ""); !strings.Contains(out, "Python") {
		t.Fatal(out)
	}
	if out := core.computerCommand("/aislamiento", "no"); !strings.Contains(out, "guardado") {
		t.Fatal(out)
	}
	if out := core.computerCommand("/aislamiento", ""); !strings.Contains(out, "sin aislar") {
		t.Fatal(out)
	}
}
