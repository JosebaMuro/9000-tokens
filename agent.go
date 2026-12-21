package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Agente: el chat puede usar herramientas para trabajar en su propio «PC»
// (la carpeta del proyecto), ejecutar comandos y usar internet. FreeLLMAPI
// habla el formato de herramientas de OpenAI y elige solo modelos que lo
// soportan cuando se le pasan herramientas.

const (
	// agentLoopRepeats: si el modelo pide exactamente las mismas acciones
	// tantas veces seguidas, está atascado en un bucle y el agente se para.
	agentLoopRepeats = 4
	toolOutMax       = 16000 // caracteres de salida que ve el modelo
	toolOutStored    = 1500  // lo que queda de salidas antiguas al reenviar la charla
	cmdDefaultSecs   = 120
	cmdMaxSecs       = 900
	fetchMaxChars    = 20000
	downloadMaxSize  = 512 << 20
)

// ToolEvent es un paso del agente que muestran la GUI y la TUI.
type ToolEvent struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Title  string `json:"title"`
	Phase  string `json:"phase"` // "start", "ask", "end"
	Result string `json:"result,omitempty"`
	Failed bool   `json:"failed,omitempty"`
}

// ---------- Definición de las herramientas ----------

type toolSpec struct {
	Name   string
	Desc   string
	Params map[string]any
	Req    []string
	Risky  bool // pide permiso si el usuario no ha elegido «sin preguntar»
	// RiskyFn: pide permiso según los argumentos (por ejemplo, POST sí y GET no).
	RiskyFn func(a map[string]any) bool
}

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
func num(desc string) map[string]any { return map[string]any{"type": "integer", "description": desc} }
func boolean(desc string) map[string]any {
	return map[string]any{"type": "boolean", "description": desc}
}

var agentTools = []toolSpec{
	{Name: "run_command", Risky: true,
		Desc: "Ejecuta un comando en la terminal de tu ordenador, dentro de la carpeta del proyecto. Sirve para instalar paquetes, compilar, ejecutar scripts, usar git, etc. Devuelve la salida y el código de salida. No es interactivo: no uses programas que esperen que alguien escriba.",
		Params: map[string]any{
			"command":         str("El comando completo, en la sintaxis de la shell indicada en las instrucciones."),
			"timeout_seconds": num("Tiempo máximo en segundos (por defecto 120, máximo 900)."),
			"background":      boolean("true para dejarlo en segundo plano (servidores, tareas largas) en vez de esperar: igual que start_process."),
		}, Req: []string{"command"}},
	{Name: "read_file",
		Desc: "Lee un archivo de texto de la carpeta del proyecto. Devuelve las líneas numeradas.",
		Params: map[string]any{
			"path":       str("Ruta relativa a la carpeta del proyecto."),
			"start_line": num("Primera línea a leer (empieza en 1)."),
			"max_lines":  num("Cuántas líneas leer como mucho (por defecto 400)."),
		}, Req: []string{"path"}},
	{Name: "write_file",
		Desc: "Crea o reemplaza un archivo de texto en la carpeta del proyecto (crea las carpetas que falten).",
		Params: map[string]any{
			"path":    str("Ruta relativa a la carpeta del proyecto."),
			"content": str("Contenido completo del archivo."),
			"append":  boolean("true para añadir al final en vez de reemplazar."),
		}, Req: []string{"path", "content"}},
	{Name: "edit_file",
		Desc: "Cambia un trozo exacto de un archivo por otro. old_text tiene que aparecer una sola vez en el archivo.",
		Params: map[string]any{
			"path":     str("Ruta relativa a la carpeta del proyecto."),
			"old_text": str("Texto exacto que hay ahora."),
			"new_text": str("Texto que lo sustituye."),
		}, Req: []string{"path", "old_text", "new_text"}},
	{Name: "list_files",
		Desc: "Lista los archivos y carpetas de una carpeta del proyecto.",
		Params: map[string]any{
			"path":      str("Carpeta relativa a la del proyecto (vacío = la raíz)."),
			"recursive": boolean("true para incluir subcarpetas (máximo 500 entradas)."),
		}},
	{Name: "delete_path", Risky: true,
		Desc: "Borra un archivo o una carpeta (con todo su contenido) de la carpeta del proyecto.",
		Params: map[string]any{
			"path": str("Ruta relativa a la carpeta del proyecto."),
		}, Req: []string{"path"}},
	{Name: "web_search",
		Desc: "Busca en internet. Devuelve títulos, direcciones y extractos. Úsala para datos actuales o que no conozcas.",
		Params: map[string]any{
			"query":       str("Lo que quieres buscar."),
			"max_results": num("Cuántos resultados (por defecto 6, máximo 10)."),
		}, Req: []string{"query"}},
	{Name: "fetch_url",
		Desc: "Descarga una página web o una API y devuelve su texto (las páginas HTML se convierten a texto legible).",
		Params: map[string]any{
			"url":   str("Dirección http o https."),
			"start": num("Carácter desde el que seguir leyendo si la página es larga."),
		}, Req: []string{"url"}},
	{Name: "download_file",
		Desc: "Descarga un archivo de internet y lo guarda en la carpeta del proyecto.",
		Params: map[string]any{
			"url":  str("Dirección http o https."),
			"path": str("Dónde guardarlo, relativo a la carpeta del proyecto."),
		}, Req: []string{"url", "path"}},
}

func toolSpecByName(n string) *toolSpec {
	for i := range agentTools {
		if agentTools[i].Name == n {
			return &agentTools[i]
		}
	}
	// Herramientas propias: ejecutan código, así que piden permiso.
	if t := findCustomTool(n); t != nil {
		return &toolSpec{Name: t.Name, Desc: t.Description, Params: t.Parameters, Req: t.Required, Risky: true}
	}
	return nil
}

func toolDefs() []any {
	var out []any
	for _, t := range agentTools {
		req := t.Req
		if req == nil {
			req = []string{}
		}
		out = append(out, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        t.Name,
				"description": t.Desc,
				"parameters":  map[string]any{"type": "object", "properties": t.Params, "required": req},
			},
		})
	}
	for _, t := range loadCustomTools() {
		out = append(out, t.def())
	}
	return out
}

// ---------- Shell ----------

// shellCmd devuelve el programa y los argumentos para ejecutar un comando.
func shellCmd(command string) (string, []string, string) {
	if runtime.GOOS == "windows" {
		if p, err := exec.LookPath("powershell.exe"); err == nil {
			return p, []string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", command}, "PowerShell"
		}
		return "cmd.exe", []string{"/C", command}, "cmd"
	}
	for _, sh := range []string{"bash", "sh"} {
		if p, err := exec.LookPath(sh); err == nil {
			return p, []string{"-c", command}, sh
		}
	}
	return "/system/bin/sh", []string{"-c", command}, "sh"
}

// cmdEnv es el entorno de los comandos: el del usuario y, al final del PATH,
// el Node.js incluido con Infinito (si está instalado).
func cmdEnv(ws string) []string {
	var env []string
	if isTermuxRuntime() && !isTermux() {
		// App de Android: Node, Python y git necesitan sus bibliotecas.
		env = nodeEnv()
	} else {
		env = os.Environ()
	}
	// Node, Python y git incluidos con Infinito, al final del PATH.
	if dirs := runtimeBinDirs(); len(dirs) > 0 {
		extra := strings.Join(dirs, string(os.PathListSeparator))
		found := false
		for i, e := range env {
			if k := strings.SplitN(e, "=", 2); strings.EqualFold(k[0], "PATH") && len(k) == 2 {
				env[i] = k[0] + "=" + k[1] + string(os.PathListSeparator) + extra
				found = true
			}
		}
		if !found {
			env = append(env, "PATH="+extra)
		}
	}
	env = append(env, runtimeEnv()...)
	env = append(env, secretEnv()...)
	return append(env, "INFINITO_PROJECT_DIR="+ws, "PAGER=cat", "GIT_PAGER=cat", "GIT_TERMINAL_PROMPT=0",
		"DEBIAN_FRONTEND=noninteractive", "CI=1", "NO_COLOR=1", "TERM=dumb")
}

// limitedBuf guarda el principio y el final de una salida larga.
type limitedBuf struct {
	mu    sync.Mutex
	head  bytes.Buffer
	tail  []byte
	total int
	max   int
}

func (b *limitedBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n0 := len(p)
	b.total += n0
	if room := b.max/2 - b.head.Len(); room > 0 {
		n := min(room, len(p))
		b.head.Write(p[:n])
		p = p[n:]
	}
	if len(p) > 0 {
		b.tail = append(b.tail, p...)
		if len(b.tail) > b.max/2 {
			b.tail = b.tail[len(b.tail)-b.max/2:]
		}
	}
	return n0, nil
}

func (b *limitedBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.head.String()
	if b.total > b.head.Len()+len(b.tail) {
		s += fmt.Sprintf("\n… [%d caracteres omitidos] …\n", b.total-b.head.Len()-len(b.tail))
	}
	return strings.ToValidUTF8(s+string(b.tail), "�")
}

func runCommand(ctx context.Context, ws, command string, secs int) (string, bool) {
	if secs <= 0 {
		secs = cmdDefaultSecs
	}
	secs = min(secs, cmdMaxSecs)
	ctx, cancel := context.WithTimeout(ctx, time.Duration(secs)*time.Second)
	defer cancel()
	cmd, box, err := sandboxedCmd(ctx, ws, command)
	if err != nil {
		return err.Error(), false
	}
	if box == "windows" {
		return wsbRun(ctx, ws, command, secs)
	}
	if box == "contenedor" {
		defer fixOwnership(ws)
	}
	cmd.Stdin = nil
	out := &limitedBuf{max: toolOutMax}
	cmd.Stdout, cmd.Stderr = out, out
	procGroup(cmd)
	if err := cmd.Start(); err != nil {
		return "No se pudo ejecutar: " + err.Error(), false
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	timedOut := false
	select {
	case err = <-done:
	case <-ctx.Done():
		killTree(cmd)
		timedOut = true
		select {
		case err = <-done:
		case <-time.After(6 * time.Second):
		}
	}
	res := out.String()
	if strings.TrimSpace(res) == "" {
		res = "(sin salida)"
	}
	code := 0
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	}
	switch {
	case timedOut && ctx.Err() == context.DeadlineExceeded:
		return res + fmt.Sprintf("\n[detenido: superó %d s]", secs), false
	case timedOut:
		return res + "\n[detenido por el usuario]", false
	case err != nil && code == 0:
		return res + "\n[error: " + err.Error() + "]", false
	}
	return res + fmt.Sprintf("\n[código de salida: %d]", code), code == 0
}

// ---------- Archivos ----------

func readFileTool(path string, start, maxLines int) (string, bool) {
	st, err := os.Stat(path)
	if err != nil {
		return err.Error(), false
	}
	if st.IsDir() {
		return "Es una carpeta: usa list_files.", false
	}
	if st.Size() > 50<<20 {
		return fmt.Sprintf("El archivo es muy grande (%s): léelo con un comando.", humanSize(st.Size())), false
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err.Error(), false
	}
	if bytes.IndexByte(b[:min(len(b), 8000)], 0) >= 0 {
		return fmt.Sprintf("Es un archivo binario (%s, %s).", fileKind(path), humanSize(st.Size())), true
	}
	lines := strings.Split(strings.ToValidUTF8(string(b), "�"), "\n")
	if start < 1 {
		start = 1
	}
	if maxLines <= 0 {
		maxLines = 400
	}
	var sb strings.Builder
	end := min(len(lines), start-1+maxLines)
	for i := start - 1; i < end; i++ {
		fmt.Fprintf(&sb, "%5d  %s\n", i+1, lines[i])
		if sb.Len() > toolOutMax {
			end = i + 1
			break
		}
	}
	if end < len(lines) {
		fmt.Fprintf(&sb, "… (%d líneas en total; sigue con start_line=%d)\n", len(lines), end+1)
	}
	if sb.Len() == 0 {
		return "(archivo vacío)", true
	}
	return sb.String(), true
}

func listFilesTool(root, dir string, recursive bool) (string, bool) {
	var sb strings.Builder
	n := 0
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || p == dir {
			return nil
		}
		if n >= 500 {
			return filepath.SkipAll
		}
		r, _ := filepath.Rel(root, p)
		r = filepath.ToSlash(r)
		if d.IsDir() {
			sb.WriteString(r + "/\n")
			n++
			if !recursive || d.Name() == ".git" || d.Name() == "node_modules" || d.Name() == "__pycache__" || d.Name() == ".venv" {
				return filepath.SkipDir
			}
			return nil
		}
		info, _ := d.Info()
		sz := int64(0)
		if info != nil {
			sz = info.Size()
		}
		fmt.Fprintf(&sb, "%s  (%s)\n", r, humanSize(sz))
		n++
		return nil
	})
	if err != nil {
		return err.Error(), false
	}
	if n == 0 {
		return "(carpeta vacía)", true
	}
	if n >= 500 {
		sb.WriteString("… (hay más; lista una subcarpeta)\n")
	}
	return sb.String(), true
}

// ---------- Internet ----------

const userAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36 Infinito"

var webc = &http.Client{Timeout: 60 * time.Second}

func checkURL(u string) error {
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return fmt.Errorf("la dirección tiene que empezar por http:// o https://")
	}
	return nil
}

func (c *Core) fetchTool(ctx context.Context, u string, start int) (string, bool) {
	if err := checkURL(u); err != nil {
		return err.Error(), false
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return err.Error(), false
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/json,text/plain;q=0.9,*/*;q=0.5")
	req.Header.Set("Accept-Language", "es-ES,es;q=0.9,en;q=0.8")
	resp, err := webc.Do(req)
	if err != nil {
		return "No se pudo descargar: " + err.Error(), false
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	ct := resp.Header.Get("Content-Type")
	text := string(b)
	if strings.Contains(ct, "html") || (ct == "" && strings.Contains(strings.ToLower(text[:min(len(text), 512)]), "<html")) {
		text = htmlToText(text)
	} else if !strings.HasPrefix(ct, "text/") && !strings.Contains(ct, "json") && !strings.Contains(ct, "xml") && !strings.Contains(ct, "javascript") && bytes.IndexByte(b[:min(len(b), 4000)], 0) >= 0 {
		return fmt.Sprintf("HTTP %d · %s · %s: no es texto. Usa download_file para guardarlo.", resp.StatusCode, ct, humanSize(int64(len(b)))), resp.StatusCode < 400
	}
	text = strings.ToValidUTF8(text, "�")
	r := []rune(text)
	if start < 0 || start > len(r) {
		start = 0
	}
	end := min(len(r), start+fetchMaxChars)
	out := fmt.Sprintf("HTTP %d · %s\n\n%s", resp.StatusCode, resp.Request.URL.String(), string(r[start:end]))
	if end < len(r) {
		out += fmt.Sprintf("\n\n… (%d caracteres en total; sigue con start=%d)", len(r), end)
	}
	return out, resp.StatusCode < 400
}

func (c *Core) downloadTool(ctx context.Context, u, dest string) (string, bool) {
	if err := checkURL(u); err != nil {
		return err.Error(), false
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return err.Error(), false
	}
	req.Header.Set("User-Agent", userAgent)
	cl := &http.Client{Timeout: 30 * time.Minute}
	resp, err := cl.Do(req)
	if err != nil {
		return "No se pudo descargar: " + err.Error(), false
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 400))
		return fmt.Sprintf("HTTP %d: %s", resp.StatusCode, short(string(b), 300)), false
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err.Error(), false
	}
	f, err := os.Create(dest)
	if err != nil {
		return err.Error(), false
	}
	n, err := io.Copy(f, io.LimitReader(resp.Body, downloadMaxSize+1))
	f.Close()
	if err != nil {
		os.Remove(dest)
		return "Falló la descarga: " + err.Error(), false
	}
	if n > downloadMaxSize {
		os.Remove(dest)
		return "El archivo pasa de 512 MB: descárgalo con un comando.", false
	}
	return fmt.Sprintf("Guardado %s (%s, %s)", filepath.Base(dest), humanSize(n), resp.Header.Get("Content-Type")), true
}

type searchHit struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Content string `json:"content"`
}

// searchTool busca primero con FreeLLMAPI (si tiene buscadores) y si no, en
// DuckDuckGo, que no necesita clave.
func (c *Core) searchTool(ctx context.Context, q string, n int) (string, bool) {
	if n <= 0 {
		n = 6
	}
	n = min(n, 10)
	hits, src, err := c.searchFreeLLMAPI(ctx, q, n)
	if err != nil || len(hits) == 0 {
		var err2 error
		hits, err2 = searchDDG(ctx, q, n)
		src = "DuckDuckGo"
		if err2 != nil && len(hits) == 0 {
			msg := "La búsqueda falló: " + err2.Error()
			if err != nil {
				msg += " (FreeLLMAPI: " + short(err.Error(), 160) + ")"
			}
			return msg, false
		}
	}
	if len(hits) == 0 {
		return "Sin resultados.", true
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Resultados de %q (%s):\n\n", q, src)
	for i, h := range hits {
		if i >= n {
			break
		}
		fmt.Fprintf(&sb, "%d. %s\n   %s\n   %s\n\n", i+1, strings.TrimSpace(h.Title), h.URL, short(strings.Join(strings.Fields(h.Content), " "), 400))
	}
	return sb.String(), true
}

func (c *Core) searchFreeLLMAPI(ctx context.Context, q string, n int) ([]searchHit, string, error) {
	base, key := c.endpoint()
	body, _ := json.Marshal(map[string]any{"query": q, "max_results": n})
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "POST", base+"/search", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := httpc.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode/100 != 2 {
		return nil, "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, short(string(b), 200))
	}
	var r struct {
		Results  []searchHit `json:"results"`
		Provider string      `json:"provider"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, "", err
	}
	return r.Results, "FreeLLMAPI · " + r.Provider, nil
}

// ---------- Permisos ----------

type approval struct {
	ev ToolEvent
	ch chan string
}

// ApprovalInfo es el permiso pendiente que muestran las interfaces.
func (c *Core) PendingApproval() *ToolEvent {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.approval == nil {
		return nil
	}
	ev := c.approval.ev
	return &ev
}

// Approve responde a un permiso: "yes", "always" o "no".
func (c *Core) Approve(id, answer string) error {
	c.mu.Lock()
	a := c.approval
	c.mu.Unlock()
	if a == nil || (id != "" && a.ev.ID != id) {
		return fmt.Errorf("no hay nada esperando permiso")
	}
	if answer == "always" {
		c.cfg.mu.Lock()
		c.cfg.AgentAuto = true
		c.cfg.mu.Unlock()
		_ = c.cfg.Save()
	}
	select {
	case a.ch <- answer:
	default:
	}
	return nil
}

func (c *Core) askPermission(ctx context.Context, ev ToolEvent, emit func(chatEvent)) bool {
	c.cfg.mu.RLock()
	auto := c.cfg.AgentAuto
	c.cfg.mu.RUnlock()
	if auto {
		return true
	}
	a := &approval{ev: ev, ch: make(chan string, 1)}
	a.ev.Phase = "ask"
	c.mu.Lock()
	c.approval = a
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		if c.approval == a {
			c.approval = nil
		}
		c.mu.Unlock()
	}()
	emit(chatEvent{Tool: &a.ev})
	select {
	case ans := <-a.ch:
		return ans == "yes" || ans == "always"
	case <-ctx.Done():
		return false
	}
}

// ---------- Ejecutar una llamada ----------

func argStr(a map[string]any, k string) string {
	if v, ok := a[k]; ok && v != nil {
		switch x := v.(type) {
		case string:
			return x
		default:
			b, _ := json.Marshal(x)
			return string(b)
		}
	}
	return ""
}

func argInt(a map[string]any, k string) int {
	switch x := a[k].(type) {
	case float64:
		return int(x)
	case string:
		var n int
		fmt.Sscan(x, &n)
		return n
	}
	return 0
}

func argBool(a map[string]any, k string) bool {
	switch x := a[k].(type) {
	case bool:
		return x
	case string:
		return x == "true" || x == "1"
	}
	return false
}

// toolTitle es la descripción corta de una llamada, en español.
func toolTitle(name string, a map[string]any) string {
	switch name {
	case "run_command":
		return "Ejecutar: " + short(argStr(a, "command"), 300)
	case "read_file":
		return "Leer " + argStr(a, "path")
	case "write_file":
		if argBool(a, "append") {
			return "Añadir a " + argStr(a, "path")
		}
		return "Escribir " + argStr(a, "path")
	case "edit_file":
		return "Editar " + argStr(a, "path")
	case "list_files":
		p := argStr(a, "path")
		if p == "" {
			p = "la carpeta del proyecto"
		}
		return "Ver " + p
	case "delete_path":
		return "Borrar " + argStr(a, "path")
	case "web_search":
		return "Buscar en internet: " + argStr(a, "query")
	case "fetch_url":
		return "Leer la web " + argStr(a, "url")
	case "download_file":
		return "Descargar " + argStr(a, "url") + " → " + argStr(a, "path")
	}
	return extraTitle(name, a)
}

// askDetail es lo que se enseña al pedir permiso además del título: el código
// de una herramienta nueva o los argumentos de una herramienta propia.
func askDetail(name string, a map[string]any) string {
	switch name {
	case "run_command", "delete_path", "start_process":
		return ""
	case "run_code":
		return short(argStr(a, "code"), 2500)
	case "schedule_task":
		return scheduleAskDetail(a)
	case "create_tool":
		return short(argStr(a, "description"), 300) + "\n\n" + short(argStr(a, "code"), 2500)
	case "http_request":
		d := argStr(a, "body")
		if j, ok := a["json"]; ok && j != nil {
			b, _ := json.Marshal(j)
			d = string(b)
		}
		return short(d, 1500)
	}
	if len(a) == 0 {
		return ""
	}
	b, _ := json.MarshalIndent(a, "", "  ")
	return short(string(b), 1500)
}

// AskWhat describe en pocas palabras lo que la IA pide hacer.
func AskWhat(name string) string {
	switch name {
	case "run_command":
		return "quiere ejecutar este comando"
	case "delete_path":
		return "quiere borrar"
	case "start_process":
		return "quiere dejar en marcha este programa"
	case "create_tool":
		return "quiere crear una herramienta nueva"
	case "http_request":
		return "quiere enviar esta petición"
	case "manage_tools":
		return "quiere usar sus herramientas"
	}
	if w := autoAskWhat(name); w != "" {
		return w
	}
	if findCustomTool(name) != nil {
		return "quiere usar su herramienta " + name
	}
	return "quiere hacer esto"
}

func parseArgs(s string) (map[string]any, error) {
	a := map[string]any{}
	s = strings.TrimSpace(s)
	if s == "" || s == "null" {
		return a, nil
	}
	if err := json.Unmarshal([]byte(s), &a); err != nil {
		// Algunos modelos mandan el JSON dentro de una cadena.
		var inner string
		if json.Unmarshal([]byte(s), &inner) == nil && json.Unmarshal([]byte(inner), &a) == nil {
			return a, nil
		}
		return a, fmt.Errorf("los argumentos no son JSON válido: %v", err)
	}
	return a, nil
}

func (c *Core) runTool(ctx context.Context, call toolCall, emit func(chatEvent)) (ToolEvent, string) {
	name := call.Function.Name
	a, perr := parseArgs(call.Function.Arguments)
	ev := ToolEvent{ID: call.ID, Name: name, Title: toolTitle(name, a), Phase: "start"}
	spec := toolSpecByName(name)
	if spec == nil {
		ev.Phase, ev.Failed = "end", true
		return ev, "No existe la herramienta " + name + ". Usa solo las que tienes."
	}
	if perr != nil {
		ev.Phase, ev.Failed = "end", true
		return ev, perr.Error()
	}
	for _, k := range spec.Req {
		if _, ok := a[k]; !ok {
			ev.Phase, ev.Failed = "end", true
			return ev, "Falta el argumento obligatorio " + k
		}
	}
	ws := c.wsFor(ctx)
	path := func(k string) (string, error) { return insideDir(ws, argStr(a, k)) }
	if (spec.Risky || (spec.RiskyFn != nil && spec.RiskyFn(a))) && !sandboxSkipsAsk(name) {
		ask := ev
		ask.Result = askDetail(name, a)
		if s := scopeOf(ctx); s != nil && s.headless && !s.auto {
			ev.Phase, ev.Failed = "end", true
			return ev, "Esta tarea se ejecuta sin nadie delante y no tiene permiso para acciones que lo piden (" + name + "). Hazlo de otra forma o explica en el resumen qué haría falta."
		}
		if s := scopeOf(ctx); s != nil && s.headless {
			// Tarea programada con permiso: no hay nadie a quien preguntar.
		} else if !c.askPermission(ctx, ask, emit) {
			ev.Phase, ev.Failed = "end", true
			if ctx.Err() != nil {
				return ev, "Cancelado."
			}
			return ev, "El usuario no ha dado permiso para esto. No lo intentes de otra forma: pregúntale qué prefiere."
		}
	}
	started := ev
	emit(chatEvent{Tool: &started})
	c.snapshotBefore(ctx, ws, name, a)
	var out string
	ok := true
	switch name {
	case "run_command":
		if cmdText, err := expandSecrets(argStr(a, "command")); err != nil {
			out, ok = err.Error(), false
		} else if argBool(a, "background") {
			out, ok = startProcessOpts(ctx, ws, cmdText, "", 0, "")
		} else {
			out, ok = runCommand(ctx, ws, cmdText, argInt(a, "timeout_seconds"))
		}
	case "read_file":
		p, err := path("path")
		if err != nil {
			out, ok = err.Error(), false
		} else {
			out, ok = readFileTool(p, argInt(a, "start_line"), argInt(a, "max_lines"))
		}
	case "write_file":
		p, err := path("path")
		if err == nil {
			err = os.MkdirAll(filepath.Dir(p), 0o755)
		}
		if err == nil {
			content := argStr(a, "content")
			if argBool(a, "append") {
				var f *os.File
				if f, err = os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
					_, err = f.WriteString(content)
					f.Close()
				}
			} else {
				err = os.WriteFile(p, []byte(content), 0o644)
			}
			if err == nil {
				out = fmt.Sprintf("Guardado %s (%d bytes)", argStr(a, "path"), len(content))
			}
		}
		if err != nil {
			out, ok = err.Error(), false
		}
	case "edit_file":
		p, err := path("path")
		var b []byte
		if err == nil {
			b, err = os.ReadFile(p)
		}
		if err != nil {
			out, ok = err.Error(), false
			break
		}
		old, nw := argStr(a, "old_text"), argStr(a, "new_text")
		switch n := strings.Count(string(b), old); {
		case old == "":
			out, ok = "old_text no puede estar vacío", false
		case n == 0:
			out, ok = "No encontré old_text en el archivo. Léelo con read_file y copia el texto exacto.", false
		case n > 1:
			out, ok = fmt.Sprintf("old_text aparece %d veces: añade más contexto para que sea único.", n), false
		default:
			if err := os.WriteFile(p, []byte(strings.Replace(string(b), old, nw, 1)), 0o644); err != nil {
				out, ok = err.Error(), false
			} else {
				out = "Editado " + argStr(a, "path")
			}
		}
	case "list_files":
		p, err := path("path")
		if err != nil {
			out, ok = err.Error(), false
		} else {
			out, ok = listFilesTool(ws, p, argBool(a, "recursive"))
		}
	case "delete_path":
		p, err := path("path")
		if err == nil && p == ws {
			err = fmt.Errorf("no se puede borrar la carpeta del proyecto entera")
		}
		if err == nil {
			if _, err = os.Lstat(p); err == nil {
				err = os.RemoveAll(p)
			}
		}
		if err != nil {
			out, ok = err.Error(), false
		} else {
			out = "Borrado " + argStr(a, "path")
		}
	case "web_search":
		out, ok = c.searchTool(ctx, argStr(a, "query"), argInt(a, "max_results"))
	case "fetch_url":
		out, ok = c.fetchTool(ctx, strings.TrimSpace(argStr(a, "url")), argInt(a, "start"))
	case "download_file":
		p, err := path("path")
		if err != nil {
			out, ok = err.Error(), false
		} else {
			out, ok = c.downloadTool(ctx, strings.TrimSpace(argStr(a, "url")), p)
		}
	case "delegate_task":
		out, ok = c.delegateTool(ctx, a, ws, emit)
	default:
		out, ok = c.runExtraTool(ctx, name, a, ws)
	}
	out = redactSecrets(out)
	if r := []rune(out); len(r) > toolOutMax+2000 {
		out = string(r[:toolOutMax]) + "\n… (salida recortada)"
	}
	ev.Phase, ev.Result, ev.Failed = "end", out, !ok
	logToolHistory(ctx, ws, ev, out)
	return ev, out
}

// ---------- Instrucciones ----------

func (c *Core) agentPrompt() string { return c.agentPromptFor(c.Project(), c.Workspace()) }

func (c *Core) agentPromptFor(p Project, ws string) string {
	_, _, sh := shellCmd("")
	osName := map[string]string{"windows": "Windows", "linux": "Linux", "darwin": "macOS", "android": "Android"}[runtime.GOOS]
	if osName == "" {
		osName = runtime.GOOS
	}
	extra := ""
	switch {
	case isTermux():
		osName = "Android (Termux)"
		extra = " Instala programas con `pkg install -y NOMBRE` (por ejemplo python, git, clang)."
	case runtime.GOOS == "android" || (isTermuxRuntime() && !isTermux()):
		osName = "Android (app, sin gestor de paquetes)"
		extra = " Solo tienes las órdenes básicas de Android y Node.js; no puedes instalar paquetes del sistema."
	case runtime.GOOS == "windows":
		extra = " Usa la sintaxis de PowerShell."
	}
	extra += runtimesPrompt()
	return fmt.Sprintf(`

## Tu ordenador
Tienes un ordenador propio para trabajar: %s %s, shell %s. Estás en el proyecto «%s» y tu carpeta de trabajo es %s (las rutas relativas parten de ahí; los archivos que crees se quedan en ella).%s
Con tus herramientas puedes ejecutar comandos, crear, leer y editar archivos, buscar en internet y leer páginas web. Úsalas cuando ayuden a cumplir lo que te piden (no para charlar); trabaja paso a paso, comprueba lo que haces (ejecuta lo que escribas) y corrige los errores. Para datos actuales, busca en internet y cita las fuentes. Al terminar, explica brevemente qué has hecho y qué archivos has creado. Hoy es %s.`,
		osName, runtime.GOARCH, sh, p.Name, ws, extra, nowES()) + c.agentPromptMore(ws)
}

// agentPromptMore explica la base de conocimiento, las herramientas propias y
// la memoria del proyecto.
func (c *Core) agentPromptMore(ws string) string {
	var sb strings.Builder
	sb.WriteString(`

## Conocimiento y herramientas nuevas
Tienes una base de conocimiento local (knowledge_search) con guías para crear herramientas nuevas, notas de cada sistema y los documentos del usuario. Si te falta una capacidad que vas a necesitar más de una vez (convertir formatos, consultar una API concreta, procesar ciertos archivos…), consulta knowledge_search("crear herramienta"), comprueba con system_info qué lenguajes hay y créala con create_tool probándola con test_args. Para algo de una sola vez basta con run_command. Guarda con knowledge_add lo que aprendas que sirva más adelante y con remember lo importante de este proyecto.`)
	if ts := loadCustomTools(); len(ts) > 0 {
		sb.WriteString("\nTus herramientas propias: ")
		for i, t := range ts {
			if i > 0 {
				sb.WriteString(", ")
			}
			sb.WriteString(t.Name)
		}
		sb.WriteString(".")
	}
	sb.WriteString(automationPrompt())
	sb.WriteString(sandboxPrompt())
	sb.WriteString(computerPrompt())
	if m := globalMemory(); m != "" {
		sb.WriteString("\n\n## Memoria general (notas guardadas con remember scope=global)\n" + m)
	}
	if m := projectMemoryAt(ws); m != "" {
		sb.WriteString("\n\n## Memoria de este proyecto (notas guardadas con remember)\n" + m)
	}
	if h := historyPrompt(ws); h != "" {
		sb.WriteString("\n\n## Historial de este proyecto (lo último que se ha hecho)\n" + h)
	}
	if pl := planPrompt(ws); pl != "" {
		sb.WriteString("\n\n## Plan en curso (herramienta plan)\n" + pl)
	}
	return sb.String()
}

func (c *Core) agentOn() bool {
	c.cfg.mu.RLock()
	defer c.cfg.mu.RUnlock()
	return !c.cfg.AgentOff
}

// ---------- Conversación que se envía ----------

// buildMessages prepara la charla para el modelo. Sin agente, quita los pasos
// de herramientas; con agente, se asegura de que cada llamada tenga respuesta
// y recorta las salidas antiguas para no gastar contexto.
func buildMessages(sys string, hist []storedMsg, agent bool) []chatMsg {
	var msgs []chatMsg
	if sys != "" {
		msgs = append(msgs, chatMsg{Role: "system", Content: sys})
	}
	lastUser := -1
	for i, h := range hist {
		if h.Role == "user" {
			lastUser = i
		}
	}
	for i := 0; i < len(hist); i++ {
		h := hist[i]
		if h.Kind == "error" {
			continue
		}
		if h.Role == "tool" {
			continue // se añaden junto a su llamada
		}
		m := h.chatMsg
		if len(m.ToolCalls) == 0 {
			if m.Content == "" {
				continue
			}
			msgs = append(msgs, chatMsg{Role: m.Role, Content: m.Content})
			continue
		}
		if !agent {
			if m.Content != "" {
				msgs = append(msgs, chatMsg{Role: m.Role, Content: m.Content})
			}
			continue
		}
		msgs = append(msgs, m)
		results := map[string]string{}
		for j := i + 1; j < len(hist) && hist[j].Role == "tool"; j++ {
			r := hist[j].Content
			if j < lastUser {
				if rr := []rune(r); len(rr) > toolOutStored {
					r = string(rr[:toolOutStored]) + "\n… (recortado)"
				}
			}
			results[hist[j].ToolCallID] = r
		}
		for _, call := range m.ToolCalls {
			r, ok := results[call.ID]
			if !ok {
				r = "(no se ejecutó: se canceló)"
			}
			msgs = append(msgs, chatMsg{Role: "tool", ToolCallID: call.ID, Content: r})
		}
	}
	return msgs
}

// ---------- Bucle del agente ----------

// Chat envía el texto y emite la respuesta a trozos (y los pasos del agente).
// Todo lo que pasa se va guardando en la conversación del proyecto.
func (c *Core) Chat(text string) (<-chan chatEvent, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, fmt.Errorf("escribe algo")
	}
	ctx, err := c.begin("respuesta")
	if err != nil {
		return nil, err
	}
	c.append(storedMsg{chatMsg: chatMsg{Role: "user", Content: text}})
	go c.touchProject()
	turn := "t" + time.Now().Format("20060102150405") + randHex(2)
	ctx = withTurn(ctx, turn)
	turnWS := c.Workspace()
	if c.agentOn() {
		appendHistory(turnWS, HistoryEntry{Kind: "pedido", Title: text, Turn: turn})
	}
	out := make(chan chatEvent, 64)
	emit := func(ev chatEvent) {
		select {
		case out <- ev:
		case <-ctx.Done():
		}
	}
	go func() {
		defer close(out)
		defer c.end()
		agent := c.agentOn()
		c.cfg.mu.RLock()
		sys := c.cfg.ChatSystem
		c.cfg.mu.RUnlock()
		if agent {
			sys = strings.TrimSpace(sys + c.agentPrompt())
		}
		// FreeLLMAPI o la IA local (ia_local.go), según los ajustes.
		be, berr := c.backend(ctx, "chat", nil)
		if berr != nil {
			c.append(storedMsg{chatMsg: chatMsg{Role: "assistant", Content: berr.Error()}, Kind: "error"})
			emit(chatEvent{Err: berr})
			return
		}
		var tools []any
		// Sin tope de pasos por defecto: el agente sigue hasta terminar. Se
		// puede parar con «Detener» (GUI) o Esc (TUI); además se para solo si
		// repite las mismas acciones o llega al tope opcional agent_max_pasos.
		maxSteps := c.agentMaxSteps()
		lastSig, repeats := "", 0
		for step := 0; maxSteps <= 0 || step < maxSteps; step++ {
			if agent {
				// Se recalculan en cada paso: create_tool añade herramientas al momento.
				tools = toolDefs()
				if be.Local {
					// Pensando en el uso: un modelo pequeño en el móvil no
					// puede leer 50 herramientas (≈10 000 tokens) en cada
					// mensaje; se le dan las básicas del ordenador.
					tools = toolDefsOnly(localAgentTools...)
				}
			}
			msgs := buildMessages(sys, c.History(), agent)
			text, route, calls, err := c.oneTurn(ctx, be, msgs, tools, emit)
			if err != nil && len(tools) > 0 && step == 0 && text == "" && ctx.Err() == nil && toolsUnsupported(err) {
				// El proveedor no acepta herramientas: seguimos sin ellas.
				tools = nil
				agent = false
				c.cfg.mu.RLock()
				plain := strings.TrimSpace(c.cfg.ChatSystem)
				c.cfg.mu.RUnlock()
				msgs = buildMessages(plain, c.History(), false)
				text, route, calls, err = c.oneTurn(ctx, be, msgs, nil, emit)
			}
			via := be.Via
			if route != "" && !be.Local { // el motor local da la ruta del archivo
				via += " · " + route
			}
			if err != nil {
				if ctx.Err() == nil {
					if text != "" {
						c.append(storedMsg{chatMsg: chatMsg{Role: "assistant", Content: strings.TrimSpace(text)}, Via: via})
					}
					c.append(storedMsg{chatMsg: chatMsg{Role: "assistant", Content: err.Error()}, Kind: "error"})
					emit(chatEvent{Err: err})
				} else if text != "" {
					c.append(storedMsg{chatMsg: chatMsg{Role: "assistant", Content: strings.TrimSpace(text)}, Via: via})
				}
				return
			}
			if len(calls) == 0 || !agent {
				if strings.TrimSpace(text) != "" {
					c.append(storedMsg{chatMsg: chatMsg{Role: "assistant", Content: strings.TrimSpace(text)}, Via: via})
					if agent && step > 0 {
						appendHistory(turnWS, HistoryEntry{Kind: "respuesta", Title: short(strings.TrimSpace(text), 300), Turn: turn})
					}
				}
				return
			}
			if sig := callsSignature(calls); sig == lastSig {
				repeats++
			} else {
				lastSig, repeats = sig, 1
			}
			if repeats >= agentLoopRepeats {
				if strings.TrimSpace(text) != "" {
					c.append(storedMsg{chatMsg: chatMsg{Role: "assistant", Content: strings.TrimSpace(text)}, Via: via})
				}
				c.append(storedMsg{chatMsg: chatMsg{Role: "assistant", Content: fmt.Sprintf("Me he parado porque estaba repitiendo la misma acción (%s) %d veces seguidas sin avanzar. Dime cómo sigo.", callsNames(calls), repeats)}, Via: "Infinito"})
				return
			}
			c.append(storedMsg{chatMsg: chatMsg{Role: "assistant", Content: strings.TrimSpace(text), ToolCalls: calls}, Via: via})
			for _, call := range calls {
				if ctx.Err() != nil {
					return
				}
				ev, res := c.runTool(ctx, call, emit)
				c.append(storedMsg{chatMsg: chatMsg{Role: "tool", ToolCallID: call.ID, Content: res}, Kind: "tool",
					Tool: ev.Name, Title: ev.Title, Failed: ev.Failed})
				shown := ev
				shown.Result = short(res, 4000)
				emit(chatEvent{Tool: &shown})
			}
		}
		c.append(storedMsg{chatMsg: chatMsg{Role: "assistant", Content: fmt.Sprintf("Me he detenido tras %d pasos (tope «agent_max_pasos» de la configuración). Dime si sigo.", maxSteps)}, Via: "Infinito"})
	}()
	return out, nil
}

// agentMaxSteps: tope de pasos del agente; 0 = sin tope.
func (c *Core) agentMaxSteps() int {
	c.cfg.mu.RLock()
	defer c.cfg.mu.RUnlock()
	return c.cfg.AgentMaxSteps
}

// callsSignature resume las acciones pedidas (herramienta y argumentos, sin
// los identificadores) para detectar si el modelo repite lo mismo.
func callsSignature(calls []toolCall) string {
	var b strings.Builder
	for _, call := range calls {
		var args any
		a := call.Function.Arguments
		if json.Unmarshal([]byte(a), &args) == nil {
			if j, err := json.Marshal(args); err == nil {
				a = string(j) // mismo orden de claves y sin espacios
			}
		}
		b.WriteString(call.Function.Name)
		b.WriteByte('(')
		b.WriteString(a)
		b.WriteString(")\n")
	}
	return b.String()
}

func callsNames(calls []toolCall) string {
	names := make([]string, 0, len(calls))
	for _, call := range calls {
		names = append(names, call.Function.Name)
	}
	return strings.Join(names, ", ")
}

func toolsUnsupported(err error) bool {
	e := strings.ToLower(err.Error())
	return strings.Contains(e, "tool") || strings.Contains(e, "function")
}

// oneTurn pide una respuesta al modelo y reenvía el texto según llega.
func (c *Core) oneTurn(ctx context.Context, be aiBackend, msgs []chatMsg, tools []any, emit func(chatEvent)) (string, string, []toolCall, error) {
	mdl, effort := c.requestModel()
	if be.Local {
		mdl, effort = be.Model, ""
	}
	in := chatStream(ctx, be.Base, be.Key, mdl, effort, msgs, tools...)
	var sb strings.Builder
	var calls []toolCall
	route := ""
	var err error
	for ev := range in {
		if ev.Route != "" {
			route = ev.Route
			emit(chatEvent{Route: ev.Route})
		}
		if ev.Delta != "" {
			sb.WriteString(ev.Delta)
			emit(chatEvent{Delta: ev.Delta})
		}
		if len(ev.Calls) > 0 {
			calls = ev.Calls
		}
		if ev.Err != nil {
			err = ev.Err
		}
	}
	if err == nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	return sb.String(), route, calls, err
}
