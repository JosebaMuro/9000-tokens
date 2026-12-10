package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// Herramientas de la 1.4.0: buscar dentro de los archivos, copiar y mover,
// peticiones HTTP a APIs, información del sistema, procesos en segundo plano
// (servidores), multimedia con FreeLLMAPI y memoria del proyecto.

func init() {
	agentTools = append(agentTools, moreTools...)
}

var moreTools = []toolSpec{
	{Name: "search_files",
		Desc: "Busca un texto (o una expresión regular) dentro de los archivos del proyecto, como grep. Devuelve archivo:línea: texto.",
		Params: map[string]any{
			"pattern":     str("Texto a buscar (sin distinguir mayúsculas), o una expresión regular si regex es true."),
			"path":        str("Carpeta o archivo donde buscar, relativo al proyecto (vacío = todo el proyecto)."),
			"regex":       boolean("true si pattern es una expresión regular (sintaxis de Go/RE2)."),
			"glob":        str("Solo archivos cuyo nombre encaje, por ejemplo *.py o *.{js,ts}."),
			"max_results": num("Coincidencias como mucho (por defecto 100)."),
		}, Req: []string{"pattern"}},
	{Name: "find_files",
		Desc: "Busca archivos y carpetas por nombre en el proyecto (comodines * y ?). Útil para encontrar dónde está algo.",
		Params: map[string]any{
			"name": str("Nombre o patrón, por ejemplo *.json, informe*, main.go."),
			"path": str("Carpeta donde buscar, relativa al proyecto (vacío = todo)."),
		}, Req: []string{"name"}},
	{Name: "copy_path",
		Desc: "Copia un archivo o una carpeta entera dentro del proyecto.",
		Params: map[string]any{
			"from": str("Origen, relativo al proyecto."),
			"to":   str("Destino, relativo al proyecto."),
		}, Req: []string{"from", "to"}},
	{Name: "move_path",
		Desc: "Mueve o renombra un archivo o una carpeta dentro del proyecto.",
		Params: map[string]any{
			"from": str("Origen, relativo al proyecto."),
			"to":   str("Destino, relativo al proyecto."),
		}, Req: []string{"from", "to"}},
	{Name: "http_request",
		Desc: "Hace una petición HTTP a una API (GET, POST, PUT, PATCH, DELETE…) con cabeceras y cuerpo, y devuelve el estado, las cabeceras principales y la respuesta. Para leer páginas web normales usa fetch_url.",
		Params: map[string]any{
			"method":  str("Método HTTP (por defecto GET)."),
			"url":     str("Dirección http o https."),
			"headers": map[string]any{"type": "object", "description": "Cabeceras, por ejemplo {\"Authorization\": \"Bearer …\"}.", "additionalProperties": map[string]any{"type": "string"}},
			"body":    str("Cuerpo de la petición (texto o JSON)."),
			"json":    map[string]any{"type": "object", "description": "Cuerpo como objeto JSON (pone Content-Type: application/json)."},
		}, Req: []string{"url"},
		RiskyFn: func(a map[string]any) bool {
			m := strings.ToUpper(strings.TrimSpace(argStr(a, "method")))
			return m != "" && m != "GET" && m != "HEAD" && m != "OPTIONS"
		}},
	{Name: "system_info",
		Desc:   "Dice qué sistema tienes: sistema operativo, arquitectura, shell, carpetas, espacio libre y qué programas hay instalados (python, node, git, pip, npm, etc.). Úsala antes de instalar cosas o de crear una herramienta.",
		Params: map[string]any{}},
	{Name: "start_process", Risky: true,
		Desc: "Arranca un programa en segundo plano que sigue funcionando (un servidor web, un vigilante de archivos…) y devuelve su identificador y lo primero que escribe. Luego usa process_output para ver su salida y stop_process para pararlo.",
		Params: map[string]any{
			"command":      str("El comando completo."),
			"wait_seconds": num("Segundos que esperar antes de devolver la primera salida (por defecto 3, máximo 30)."),
		}, Req: []string{"command"}},
	{Name: "process_output",
		Desc: "Muestra la salida reciente de un proceso en segundo plano y si sigue vivo. Sin id, lista los procesos.",
		Params: map[string]any{
			"id": str("Identificador que dio start_process (vacío = listar todos)."),
		}},
	{Name: "stop_process",
		Desc: "Para un proceso en segundo plano.",
		Params: map[string]any{
			"id": str("Identificador que dio start_process."),
		}, Req: []string{"id"}},
	{Name: "generate_image",
		Desc: "Crea una imagen con IA (FreeLLMAPI) a partir de una descripción y la guarda en la carpeta del proyecto.",
		Params: map[string]any{
			"prompt": str("Descripción detallada de la imagen (mejor en inglés)."),
			"path":   str("Dónde guardarla, relativo al proyecto (por defecto imagenes/<nombre>)."),
		}, Req: []string{"prompt"}},
	{Name: "text_to_speech",
		Desc: "Convierte un texto en voz (mp3) con FreeLLMAPI y lo guarda en la carpeta del proyecto.",
		Params: map[string]any{
			"text": str("Texto que se leerá."),
			"path": str("Dónde guardarlo, relativo al proyecto (por defecto audio/<nombre>.mp3)."),
		}, Req: []string{"text"}},
	{Name: "remember",
		Desc: "Guarda una nota en la memoria del proyecto para recordarla en futuras conversaciones (preferencias del usuario, decisiones, datos importantes, cómo se arranca el proyecto…). La memoria se te muestra siempre al empezar.",
		Params: map[string]any{
			"note":  str("La nota, corta y concreta."),
			"clear": boolean("true para vaciar la memoria antes de guardar (úsalo solo si el usuario lo pide)."),
			"scope": str("«proyecto» (por defecto) o «global»: la memoria global se ve en todos los proyectos (gustos del usuario, sus datos, cómo quiere las cosas)."),
		}, Req: []string{"note"}},
}

func extraTitle(name string, a map[string]any) string {
	switch name {
	case "search_files":
		return "Buscar «" + short(argStr(a, "pattern"), 80) + "» en los archivos"
	case "find_files":
		return "Buscar archivos " + argStr(a, "name")
	case "copy_path":
		return "Copiar " + argStr(a, "from") + " → " + argStr(a, "to")
	case "move_path":
		return "Mover " + argStr(a, "from") + " → " + argStr(a, "to")
	case "http_request":
		m := strings.ToUpper(argStr(a, "method"))
		if m == "" {
			m = "GET"
		}
		return "Petición " + m + " " + argStr(a, "url")
	case "system_info":
		return "Ver el sistema"
	case "start_process":
		return "Arrancar en segundo plano: " + short(argStr(a, "command"), 300)
	case "process_output":
		if id := argStr(a, "id"); id != "" {
			return "Ver el proceso " + id
		}
		return "Ver los procesos"
	case "stop_process":
		return "Parar el proceso " + argStr(a, "id")
	case "generate_image":
		return "Crear imagen: " + short(argStr(a, "prompt"), 120)
	case "text_to_speech":
		return "Crear voz: " + short(argStr(a, "text"), 120)
	case "remember":
		return "Recordar: " + short(argStr(a, "note"), 160)
	case "knowledge_search":
		if q := argStr(a, "query"); q != "" {
			return "Consultar conocimiento: " + q
		}
		return "Ver la base de conocimiento"
	case "knowledge_add":
		return "Añadir al conocimiento: " + argStr(a, "title")
	case "create_tool":
		return "Crear la herramienta " + argStr(a, "name")
	case "manage_tools":
		act := argStr(a, "action")
		switch act {
		case "delete":
			return "Borrar la herramienta " + argStr(a, "name")
		case "show":
			return "Ver la herramienta " + argStr(a, "name")
		case "test":
			return "Probar la herramienta " + argStr(a, "name")
		}
		return "Ver mis herramientas"
	}
	if t := autoTitle(name, a); t != "" {
		return t
	}
	if t := findCustomTool(name); t != nil {
		return "Herramienta " + name
	}
	return name
}

// runExtraTool ejecuta las herramientas que no están en agent.go.
func (c *Core) runExtraTool(ctx context.Context, name string, a map[string]any, ws string) (string, bool) {
	path := func(k string) (string, error) { return insideDir(ws, argStr(a, k)) }
	switch name {
	case "search_files":
		p, err := path("path")
		if err != nil {
			return err.Error(), false
		}
		return searchFilesTool(ws, p, argStr(a, "pattern"), argBool(a, "regex"), argStr(a, "glob"), argInt(a, "max_results"))
	case "find_files":
		p, err := path("path")
		if err != nil {
			return err.Error(), false
		}
		return findFilesTool(ws, p, argStr(a, "name"))
	case "copy_path", "move_path":
		from, err := path("from")
		if err != nil {
			return err.Error(), false
		}
		to, err := path("to")
		if err != nil {
			return err.Error(), false
		}
		if from == ws {
			return "No se puede copiar ni mover la carpeta del proyecto entera.", false
		}
		if st, err := os.Stat(to); err == nil && st.IsDir() {
			to = filepath.Join(to, filepath.Base(from))
		}
		if r, err := filepath.Rel(from, to); err == nil && !strings.HasPrefix(r, "..") {
			return "El destino no puede estar dentro del origen.", false
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err.Error(), false
		}
		rel, _ := filepath.Rel(ws, to)
		if name == "move_path" {
			if err := os.Rename(from, to); err != nil {
				if err2 := copyTree(from, to); err2 != nil {
					return err.Error(), false
				}
				os.RemoveAll(from)
			}
			return "Movido a " + filepath.ToSlash(rel), true
		}
		if err := copyTree(from, to); err != nil {
			return err.Error(), false
		}
		return "Copiado a " + filepath.ToSlash(rel), true
	case "http_request":
		return httpRequestTool(ctx, a)
	case "system_info":
		return c.systemInfo(ws), true
	case "start_process":
		cmdText, err := expandSecrets(argStr(a, "command"))
		if err != nil {
			return err.Error(), false
		}
		return startProcess(ws, cmdText, argInt(a, "wait_seconds"))
	case "process_output":
		return processOutput(argStr(a, "id"))
	case "stop_process":
		return stopProcess(argStr(a, "id"))
	case "generate_image", "text_to_speech", "generate_video":
		kind, prompt, dir := "image", argStr(a, "prompt"), "imagenes"
		if name == "text_to_speech" {
			kind, prompt, dir = "audio", argStr(a, "text"), "audio"
		}
		if name == "generate_video" {
			kind, dir = "video", "videos"
		}
		files, via, err := c.generate(ctx, kind, prompt)
		if err != nil {
			return "No se pudo generar: " + err.Error(), false
		}
		var out []string
		for i, f := range files {
			src := filepath.Join(filesDir(), f)
			dst := ""
			if p := argStr(a, "path"); p != "" {
				if i > 0 {
					ext := filepath.Ext(p)
					p = strings.TrimSuffix(p, ext) + fmt.Sprintf("-%d", i+1) + ext
				}
				if filepath.Ext(p) == "" {
					p += filepath.Ext(f)
				}
				if dst, err = insideDir(ws, p); err != nil {
					return err.Error(), false
				}
			} else {
				dst = filepath.Join(ws, dir, f)
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err.Error(), false
			}
			if err := copyFile(src, dst); err != nil {
				return err.Error(), false
			}
			rel, _ := filepath.Rel(ws, dst)
			out = append(out, filepath.ToSlash(rel))
		}
		return fmt.Sprintf("Guardado en el proyecto: %s (también en Archivos: %s) · %s", strings.Join(out, ", "), strings.Join(files, ", "), via), true
	case "remember":
		return c.rememberTool(ws, argStr(a, "note"), argBool(a, "clear"), argStr(a, "scope") == "global")
	case "knowledge_search":
		return knowledgeSearchTool(argStr(a, "query"), argInt(a, "max_results"))
	case "knowledge_add":
		return knowledgeAddTool(argStr(a, "title"), argStr(a, "content"))
	case "create_tool":
		return c.createToolTool(ctx, a)
	case "manage_tools":
		return c.manageToolsTool(ctx, a)
	}
	if out, ok, handled := c.runAutoTool(ctx, name, a, ws); handled {
		return out, ok
	}
	if t := findCustomTool(name); t != nil {
		return t.run(ctx, ws, a)
	}
	return "No existe la herramienta " + name + ".", false
}

// ---------- Buscar ----------

var skipDirs = map[string]bool{".git": true, "node_modules": true, "__pycache__": true, ".venv": true, "venv": true, ".cache": true, "dist": true, "build": true}

// globMatch admite *, ? y llaves {a,b}.
func globMatch(pat, name string) bool {
	pat, name = strings.ToLower(pat), strings.ToLower(name)
	if i := strings.IndexByte(pat, '{'); i >= 0 {
		if j := strings.IndexByte(pat[i:], '}'); j > 0 {
			for _, alt := range strings.Split(pat[i+1:i+j], ",") {
				if globMatch(pat[:i]+alt+pat[i+j+1:], name) {
					return true
				}
			}
			return false
		}
	}
	ok, _ := path.Match(pat, name)
	return ok
}

func searchFilesTool(ws, root, pattern string, isRe bool, glob string, max int) (string, bool) {
	if pattern == "" {
		return "Falta pattern.", false
	}
	if max <= 0 {
		max = 100
	}
	max = min(max, 500)
	var re *regexp.Regexp
	if isRe {
		var err error
		if re, err = regexp.Compile("(?i)" + pattern); err != nil {
			return "Expresión regular no válida: " + err.Error(), false
		}
	}
	low := strings.ToLower(pattern)
	var sb strings.Builder
	n, files := 0, 0
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != root && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if n >= max {
			return filepath.SkipAll
		}
		if glob != "" && !globMatch(glob, d.Name()) {
			return nil
		}
		if info, err := d.Info(); err != nil || info.Size() > 8<<20 {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil || bytes.IndexByte(b[:min(len(b), 8000)], 0) >= 0 {
			return nil
		}
		files++
		rel, _ := filepath.Rel(ws, p)
		sc := bufio.NewScanner(bytes.NewReader(b))
		sc.Buffer(make([]byte, 64<<10), 4<<20)
		for ln := 1; sc.Scan(); ln++ {
			line := sc.Text()
			hit := false
			if re != nil {
				hit = re.MatchString(line)
			} else {
				hit = strings.Contains(strings.ToLower(line), low)
			}
			if hit {
				fmt.Fprintf(&sb, "%s:%d: %s\n", filepath.ToSlash(rel), ln, short(strings.TrimSpace(line), 240))
				if n++; n >= max {
					break
				}
			}
		}
		return nil
	})
	if err != nil {
		return err.Error(), false
	}
	if n == 0 {
		return fmt.Sprintf("Sin coincidencias (%d archivos revisados).", files), true
	}
	if n >= max {
		sb.WriteString("… (hay más; afina la búsqueda)\n")
	}
	return sb.String(), true
}

func findFilesTool(ws, root, pat string) (string, bool) {
	if !strings.ContainsAny(pat, "*?{") {
		pat = "*" + pat + "*"
	}
	var sb strings.Builder
	n := 0
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || p == root {
			return nil
		}
		if n >= 300 {
			return filepath.SkipAll
		}
		if globMatch(pat, d.Name()) {
			rel, _ := filepath.Rel(ws, p)
			rel = filepath.ToSlash(rel)
			if d.IsDir() {
				rel += "/"
			}
			sb.WriteString(rel + "\n")
			n++
		}
		if d.IsDir() && skipDirs[d.Name()] {
			return filepath.SkipDir
		}
		return nil
	})
	if n == 0 {
		return "No hay nada con ese nombre.", true
	}
	if n >= 300 {
		sb.WriteString("… (hay más)\n")
	}
	return sb.String(), true
}

// ---------- Copiar ----------

func copyTree(src, dst string) error {
	st, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return copyFile(src, dst)
	}
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		t := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(t, 0o755)
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		return copyFile(p, t)
	})
}

// ---------- HTTP ----------

func httpRequestTool(ctx context.Context, a map[string]any) (string, bool) {
	ea, err := expandSecretsAny(a)
	if err != nil {
		return err.Error(), false
	}
	a = ea.(map[string]any)
	u := strings.TrimSpace(argStr(a, "url"))
	if err := checkURL(u); err != nil {
		return err.Error(), false
	}
	method := strings.ToUpper(strings.TrimSpace(argStr(a, "method")))
	if method == "" {
		method = "GET"
	}
	var body io.Reader
	ctype := ""
	if j, ok := a["json"]; ok && j != nil {
		b, _ := json.Marshal(j)
		body, ctype = bytes.NewReader(b), "application/json"
	} else if s := argStr(a, "body"); s != "" {
		body = strings.NewReader(s)
		if t := strings.TrimSpace(s); strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[") {
			ctype = "application/json"
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err.Error(), false
	}
	req.Header.Set("User-Agent", "Infinito/"+version)
	req.Header.Set("Accept", "application/json, text/plain;q=0.9, */*;q=0.5")
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	if h, ok := a["headers"].(map[string]any); ok {
		for k, v := range h {
			req.Header.Set(k, fmt.Sprint(v))
		}
	}
	resp, err := webc.Do(req)
	if err != nil {
		return "La petición falló: " + err.Error(), false
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	var sb strings.Builder
	fmt.Fprintf(&sb, "HTTP %d %s\n", resp.StatusCode, http.StatusText(resp.StatusCode))
	for _, k := range []string{"Content-Type", "Location", "Retry-After", "X-RateLimit-Remaining"} {
		if v := resp.Header.Get(k); v != "" {
			fmt.Fprintf(&sb, "%s: %s\n", k, v)
		}
	}
	sb.WriteString("\n")
	ct := resp.Header.Get("Content-Type")
	switch {
	case bytes.IndexByte(b[:min(len(b), 4000)], 0) >= 0:
		fmt.Fprintf(&sb, "(respuesta binaria de %s: usa download_file para guardarla)", humanSize(int64(len(b))))
	case strings.Contains(ct, "json"):
		var v any
		if json.Unmarshal(b, &v) == nil {
			pretty, _ := json.MarshalIndent(v, "", "  ")
			b = pretty
		}
		sb.WriteString(short(string(b), fetchMaxChars))
	case strings.Contains(ct, "html"):
		sb.WriteString(short(htmlToText(string(b)), fetchMaxChars))
	default:
		sb.WriteString(short(strings.ToValidUTF8(string(b), "�"), fetchMaxChars))
	}
	return sb.String(), resp.StatusCode < 400
}

// ---------- Sistema ----------

func lookTool(names ...string) string {
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	return ""
}

func (c *Core) systemInfo(ws string) string {
	var sb strings.Builder
	_, _, sh := shellCmd("")
	osName := runtime.GOOS
	switch {
	case isTermux():
		osName = "Android (Termux)"
	case runtime.GOOS == "android" || isTermuxRuntime():
		osName = "Android (app)"
	}
	fmt.Fprintf(&sb, "Sistema: %s %s · shell: %s · CPUs: %d\n", osName, runtime.GOARCH, sh, runtime.NumCPU())
	fmt.Fprintf(&sb, "Carpeta del proyecto: %s\n", ws)
	if free := diskFree(ws); free > 0 {
		fmt.Fprintf(&sb, "Espacio libre: %s\n", humanSize(free))
	}
	fmt.Fprintf(&sb, "Herramientas propias: %s\n", toolsDir())
	fmt.Fprintf(&sb, "Base de conocimiento del usuario: %s\n", knowledgeDir())
	fmt.Fprintf(&sb, "Archivos de Infinito: %s\n\nProgramas:\n", filesDir())
	if nodeInstalled() {
		fmt.Fprintf(&sb, "- node (incluido con Infinito): %s\n", nodeBin())
	}
	for _, p := range []struct {
		label string
		names []string
	}{
		{"python", []string{"python3", "python", "py"}}, {"pip", []string{"pip3", "pip"}},
		{"node", []string{"node"}}, {"npm", []string{"npm"}}, {"git", []string{"git"}},
		{"curl", []string{"curl"}}, {"wget", []string{"wget"}}, {"go", []string{"go"}},
		{"java", []string{"java"}}, {"gcc/clang", []string{"gcc", "clang", "cc"}},
		{"ffmpeg", []string{"ffmpeg"}}, {"zip", []string{"zip"}}, {"unzip", []string{"unzip"}},
		{"tar", []string{"tar"}}, {"sqlite3", []string{"sqlite3"}}, {"pkg (Termux)", []string{"pkg"}},
		{"apt", []string{"apt-get"}}, {"winget", []string{"winget"}},
	} {
		if f := lookTool(p.names...); f != "" {
			fmt.Fprintf(&sb, "- %s: %s\n", p.label, f)
		} else {
			fmt.Fprintf(&sb, "- %s: no\n", p.label)
		}
	}
	return sb.String()
}

// ---------- Procesos en segundo plano ----------

type bgProc struct {
	id      string
	command string
	cmd     *exec.Cmd
	out     *limitedBuf
	started time.Time
	done    chan struct{}
	code    int
}

var bgProcs = struct {
	sync.Mutex
	m map[string]*bgProc
	n int
}{m: map[string]*bgProc{}}

func startProcess(ws, command string, wait int) (string, bool) {
	if strings.TrimSpace(command) == "" {
		return "Falta el comando.", false
	}
	if wait <= 0 {
		wait = 3
	}
	wait = min(wait, 30)
	prog, args, _ := shellCmd(command)
	cmd := exec.Command(prog, args...)
	cmd.Dir = ws
	cmd.Env = cmdEnv(ws)
	out := &limitedBuf{max: 64000}
	cmd.Stdout, cmd.Stderr = out, out
	procGroup(cmd)
	if err := cmd.Start(); err != nil {
		return "No se pudo arrancar: " + err.Error(), false
	}
	bgProcs.Lock()
	bgProcs.n++
	p := &bgProc{id: fmt.Sprintf("p%d", bgProcs.n), command: command, cmd: cmd, out: out, started: time.Now(), done: make(chan struct{})}
	bgProcs.m[p.id] = p
	bgProcs.Unlock()
	go func() {
		cmd.Wait()
		if cmd.ProcessState != nil {
			p.code = cmd.ProcessState.ExitCode()
		}
		close(p.done)
	}()
	select {
	case <-p.done:
	case <-time.After(time.Duration(wait) * time.Second):
	}
	res, _ := processOutput(p.id)
	return res, true
}

func processOutput(id string) (string, bool) {
	bgProcs.Lock()
	defer bgProcs.Unlock()
	if id == "" {
		if len(bgProcs.m) == 0 {
			return "No hay procesos en segundo plano.", true
		}
		var ids []string
		for k := range bgProcs.m {
			ids = append(ids, k)
		}
		sort.Strings(ids)
		var sb strings.Builder
		for _, k := range ids {
			p := bgProcs.m[k]
			fmt.Fprintf(&sb, "%s · %s · %s\n", p.id, p.state(), short(p.command, 160))
		}
		return sb.String(), true
	}
	p := bgProcs.m[id]
	if p == nil {
		return "No hay ningún proceso " + id + ".", false
	}
	o := p.out.String()
	if strings.TrimSpace(o) == "" {
		o = "(sin salida todavía)"
	}
	if r := []rune(o); len(r) > 6000 {
		o = "…" + string(r[len(r)-6000:])
	}
	return fmt.Sprintf("Proceso %s (%s): %s\n\n%s", p.id, p.state(), p.command, o), true
}

func (p *bgProc) state() string {
	select {
	case <-p.done:
		return fmt.Sprintf("terminado, código %d", p.code)
	default:
		return "en marcha desde hace " + time.Since(p.started).Round(time.Second).String()
	}
}

func stopProcess(id string) (string, bool) {
	bgProcs.Lock()
	p := bgProcs.m[id]
	bgProcs.Unlock()
	if p == nil {
		return "No hay ningún proceso " + id + ".", false
	}
	select {
	case <-p.done:
	default:
		killTree(p.cmd)
		select {
		case <-p.done:
		case <-time.After(6 * time.Second):
		}
	}
	bgProcs.Lock()
	delete(bgProcs.m, id)
	bgProcs.Unlock()
	return "Parado " + id + ".", true
}

// StopProcesses para todos los procesos en segundo plano (al salir), el
// navegador de la IA y el planificador de tareas.
func StopProcesses() {
	closeBrowser()
	StopScheduler()
	bgProcs.Lock()
	var ids []string
	for k := range bgProcs.m {
		ids = append(ids, k)
	}
	bgProcs.Unlock()
	for _, id := range ids {
		stopProcess(id)
	}
}

// ---------- Memoria del proyecto ----------

const memoryMax = 6000

func memoryPath(ws string) string { return filepath.Join(ws, ".infinito", "memoria.md") }

func (c *Core) projectMemory() string { return projectMemoryAt(c.Workspace()) }

func projectMemoryAt(ws string) string {
	b, err := os.ReadFile(memoryPath(ws))
	if err != nil {
		return ""
	}
	s := strings.TrimSpace(string(b))
	if r := []rune(s); len(r) > memoryMax {
		s = "…" + string(r[len(r)-memoryMax:])
	}
	return s
}

func (c *Core) rememberTool(ws, note string, clear, global bool) (string, bool) {
	note = strings.TrimSpace(note)
	if note == "" {
		return "La nota está vacía.", false
	}
	p := memoryPath(ws)
	where := "la memoria del proyecto"
	if global {
		p, where = globalMemoryPath(), "la memoria general (todos los proyectos)"
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err.Error(), false
	}
	flag := os.O_APPEND | os.O_CREATE | os.O_WRONLY
	if clear {
		flag = os.O_TRUNC | os.O_CREATE | os.O_WRONLY
	}
	f, err := os.OpenFile(p, flag, 0o644)
	if err != nil {
		return err.Error(), false
	}
	defer f.Close()
	fmt.Fprintf(f, "- %s (%s)\n", strings.ReplaceAll(note, "\n", " "), time.Now().Format("02/01/2006"))
	return "Guardado en " + where + ".", true
}
