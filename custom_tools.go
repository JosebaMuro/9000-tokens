package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

// Herramientas propias: la IA (o el usuario) puede crear herramientas nuevas.
// Cada una vive en su carpeta dentro de toolsDir():
//
//	herramientas/<nombre>/herramienta.json   descripción y parámetros
//	herramientas/<nombre>/main.py|main.js|main.sh|main.ps1
//
// Al llamarla, los argumentos llegan como JSON por la entrada estándar y en
// la variable INFINITO_ARGS; lo que el programa escribe es el resultado.

const maxCustomTools = 40

func toolsDir() string {
	if d := os.Getenv("INFINITO_TOOLS"); d != "" {
		return d
	}
	return filepath.Join(configDir(), "herramientas")
}

type customTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"` // propiedades (JSON Schema)
	Required    []string       `json:"required,omitempty"`
	Runtime     string         `json:"runtime"` // python, node, shell, powershell
	Entry       string         `json:"entry"`
	Timeout     int            `json:"timeout,omitempty"`
	Created     string         `json:"created,omitempty"`
	Updated     string         `json:"updated,omitempty"`

	dir string
}

var toolNameRe = regexp.MustCompile(`^[a-z][a-z0-9_]{1,47}$`)

var runtimeEntry = map[string]string{"python": "main.py", "node": "main.js", "shell": "main.sh", "powershell": "main.ps1"}

func normRuntime(r string) string {
	switch strings.ToLower(strings.TrimSpace(r)) {
	case "python", "python3", "py":
		return "python"
	case "node", "nodejs", "javascript", "js":
		return "node"
	case "shell", "sh", "bash":
		return "shell"
	case "powershell", "pwsh", "ps1", "ps":
		return "powershell"
	}
	return ""
}

func builtinTool(name string) bool {
	for _, t := range agentTools {
		if t.Name == name {
			return true
		}
	}
	return false
}

// loadCustomTools lee las herramientas propias (las que estén bien formadas).
func loadCustomTools() []*customTool {
	ents, err := os.ReadDir(toolsDir())
	if err != nil {
		return nil
	}
	var out []*customTool
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		t, err := readCustomTool(filepath.Join(toolsDir(), e.Name()))
		if err != nil || builtinTool(t.Name) {
			continue
		}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if len(out) > maxCustomTools {
		out = out[:maxCustomTools]
	}
	return out
}

func readCustomTool(dir string) (*customTool, error) {
	b, err := os.ReadFile(filepath.Join(dir, "herramienta.json"))
	if err != nil {
		return nil, err
	}
	t := &customTool{}
	if err := json.Unmarshal(b, t); err != nil {
		return nil, fmt.Errorf("herramienta.json no es válido: %v", err)
	}
	t.dir = dir
	if t.Name == "" {
		t.Name = filepath.Base(dir)
	}
	if !toolNameRe.MatchString(t.Name) {
		return nil, fmt.Errorf("nombre no válido: %s", t.Name)
	}
	if t.Runtime = normRuntime(t.Runtime); t.Runtime == "" {
		return nil, fmt.Errorf("%s: runtime desconocido", t.Name)
	}
	if t.Entry == "" {
		t.Entry = runtimeEntry[t.Runtime]
	}
	if t.Parameters == nil {
		t.Parameters = map[string]any{}
	}
	return t, nil
}

func findCustomTool(name string) *customTool {
	if !toolNameRe.MatchString(name) {
		return nil
	}
	t, err := readCustomTool(filepath.Join(toolsDir(), name))
	if err != nil || t.Name != name || builtinTool(name) {
		return nil
	}
	return t
}

func (t *customTool) def() map[string]any {
	req := t.Required
	if req == nil {
		req = []string{}
	}
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        t.Name,
			"description": "[Herramienta propia] " + t.Description,
			"parameters":  map[string]any{"type": "object", "properties": t.Parameters, "required": req},
		},
	}
}

// interpreter devuelve el programa que ejecuta el archivo de la herramienta.
func (t *customTool) interpreter() (string, []string, error) {
	entry := filepath.Join(t.dir, t.Entry)
	switch t.Runtime {
	case "python":
		if p := lookTool("python3", "python"); p != "" {
			return p, []string{entry}, nil
		}
		if runtime.GOOS == "windows" {
			if p := lookTool("py"); p != "" {
				return p, []string{"-3", entry}, nil
			}
		}
		hint := "instálalo (Termux: pkg install -y python; Linux: apt install python3; Windows: winget install Python.Python.3.12)"
		if isTermuxRuntime() && !isTermux() {
			hint = "en la app de Android no hay Python: rehaz la herramienta con runtime node"
		}
		return "", nil, fmt.Errorf("no hay Python en este equipo: %s", hint)
	case "node":
		if nodeInstalled() {
			return nodeBin(), []string{entry}, nil
		}
		if p := lookTool("node"); p != "" {
			return p, []string{entry}, nil
		}
		return "", nil, fmt.Errorf("no hay Node.js en este equipo")
	case "shell":
		if runtime.GOOS == "windows" {
			return "", nil, fmt.Errorf("en Windows usa runtime powershell")
		}
		prog, _, _ := shellCmd("")
		return prog, []string{entry}, nil
	case "powershell":
		if p := lookTool("pwsh", "powershell.exe", "powershell"); p != "" {
			return p, []string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", entry}, nil
		}
		return "", nil, fmt.Errorf("no hay PowerShell en este equipo")
	}
	return "", nil, fmt.Errorf("runtime desconocido %q", t.Runtime)
}

// run ejecuta la herramienta en la carpeta del proyecto con los argumentos.
func (t *customTool) run(ctx context.Context, ws string, args map[string]any) (string, bool) {
	prog, pargs, err := t.interpreter()
	if err != nil {
		return err.Error(), false
	}
	secs := t.Timeout
	if secs <= 0 {
		secs = cmdDefaultSecs
	}
	secs = min(secs, cmdMaxSecs)
	ctx, cancel := context.WithTimeout(ctx, time.Duration(secs)*time.Second)
	defer cancel()
	js, _ := json.Marshal(args)
	cmd := exec.Command(prog, pargs...)
	cmd.Dir = ws
	cmd.Env = append(cmdEnv(ws), "INFINITO_ARGS="+string(js), "INFINITO_TOOL_DIR="+t.dir,
		"INFINITO_TOOL_NAME="+t.Name, "PYTHONIOENCODING=utf-8", "PYTHONUTF8=1")
	cmd.Stdin = strings.NewReader(string(js))
	out := &limitedBuf{max: toolOutMax}
	cmd.Stdout, cmd.Stderr = out, out
	procGroup(cmd)
	if err := cmd.Start(); err != nil {
		return "No se pudo ejecutar la herramienta: " + err.Error(), false
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	timedOut := false
	select {
	case <-done:
	case <-ctx.Done():
		killTree(cmd)
		timedOut = true
		select {
		case <-done:
		case <-time.After(6 * time.Second):
		}
	}
	res := strings.TrimRight(out.String(), "\n")
	if strings.TrimSpace(res) == "" {
		res = "(sin salida)"
	}
	code := 0
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	}
	if timedOut {
		return res + fmt.Sprintf("\n[detenida: superó %d s]", secs), false
	}
	if code != 0 {
		return res + fmt.Sprintf("\n[la herramienta terminó con código %d]", code), false
	}
	return res, true
}

// ---------- Herramientas para gestionarlas ----------

func init() {
	agentTools = append(agentTools,
		toolSpec{Name: "create_tool", Risky: true,
			Desc: "Crea (o reemplaza) una herramienta propia que tendrás disponible desde ahora en todas las conversaciones. Úsala cuando te falte una capacidad que vas a necesitar más de una vez. Antes consulta knowledge_search(\"crear herramienta\") para ver el formato, las plantillas y los ejemplos. Si das test_args, se prueba al crearla.",
			Params: map[string]any{
				"name":        str("Nombre en snake_case, en minúsculas (por ejemplo convertir_moneda). No puede coincidir con una herramienta integrada."),
				"description": str("Qué hace y cuándo usarla, en una o dos frases. Es lo que verás para decidir si llamarla."),
				"parameters":  map[string]any{"type": "object", "description": "Propiedades de los argumentos en JSON Schema, por ejemplo {\"texto\": {\"type\": \"string\", \"description\": \"…\"}}."},
				"required":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Argumentos obligatorios."},
				"runtime":     str("Lenguaje: python, node, shell (bash/sh) o powershell. Mira system_info para saber cuál hay."),
				"code":        str("Código completo del programa. Lee los argumentos JSON de la entrada estándar (o de la variable INFINITO_ARGS) y escribe el resultado en la salida estándar. Termina con código distinto de 0 si falla."),
				"timeout":     num("Segundos máximos por llamada (por defecto 120)."),
				"test_args":   map[string]any{"type": "object", "description": "Argumentos para probarla nada más crearla (recomendado)."},
			}, Req: []string{"name", "description", "runtime", "code"}},
		toolSpec{Name: "manage_tools",
			Desc: "Gestiona tus herramientas propias: list (lista), show (enseña su definición y código), test (la ejecuta con args) o delete (la borra).",
			Params: map[string]any{
				"action": str("list, show, test o delete."),
				"name":   str("Nombre de la herramienta (para show, test y delete)."),
				"args":   map[string]any{"type": "object", "description": "Argumentos para test."},
			}, Req: []string{"action"},
			RiskyFn: func(a map[string]any) bool {
				act := argStr(a, "action")
				return act == "delete" || act == "test"
			}},
	)
}

func (c *Core) createToolTool(ctx context.Context, a map[string]any) (string, bool) {
	name := strings.TrimSpace(argStr(a, "name"))
	if !toolNameRe.MatchString(name) {
		return "Nombre no válido: usa minúsculas, números y _ (de 2 a 48 caracteres, empezando por letra).", false
	}
	if builtinTool(name) {
		return name + " ya es una herramienta integrada: elige otro nombre.", false
	}
	rt := normRuntime(argStr(a, "runtime"))
	if rt == "" {
		return "runtime tiene que ser python, node, shell o powershell.", false
	}
	code := argStr(a, "code")
	if strings.TrimSpace(code) == "" {
		return "Falta el código.", false
	}
	params := map[string]any{}
	switch p := a["parameters"].(type) {
	case map[string]any:
		params = p
	case string:
		if strings.TrimSpace(p) != "" {
			if err := json.Unmarshal([]byte(p), &params); err != nil {
				return "parameters no es un objeto JSON válido: " + err.Error(), false
			}
		}
	}
	// Si mandan el esquema completo ({type: object, properties: …}) nos quedamos con las propiedades.
	var req []string
	if props, ok := params["properties"].(map[string]any); ok && params["type"] == "object" {
		if r, ok := params["required"].([]any); ok {
			for _, x := range r {
				req = append(req, fmt.Sprint(x))
			}
		}
		params = props
	}
	for k, v := range params {
		if _, ok := v.(map[string]any); !ok {
			return fmt.Sprintf("El parámetro %q tiene que ser un objeto JSON Schema, por ejemplo {\"type\": \"string\", \"description\": \"…\"}.", k), false
		}
	}
	switch r := a["required"].(type) {
	case []any:
		req = nil
		for _, x := range r {
			req = append(req, fmt.Sprint(x))
		}
	case string:
		if r != "" {
			req = strings.Split(strings.ReplaceAll(r, " ", ""), ",")
		}
	}
	for _, k := range req {
		if _, ok := params[k]; !ok {
			return fmt.Sprintf("El argumento obligatorio %q no está en parameters.", k), false
		}
	}
	dir := filepath.Join(toolsDir(), name)
	existed := false
	if _, err := os.Stat(dir); err == nil {
		existed = true
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err.Error(), false
	}
	now := time.Now().Format(time.RFC3339)
	t := &customTool{Name: name, Description: strings.TrimSpace(argStr(a, "description")), Parameters: params, Required: req,
		Runtime: rt, Entry: runtimeEntry[rt], Timeout: argInt(a, "timeout"), Created: now, Updated: now, dir: dir}
	if old, err := readCustomTool(dir); err == nil && old.Created != "" {
		t.Created = old.Created
		if old.Entry != t.Entry {
			os.Remove(filepath.Join(dir, old.Entry))
		}
	}
	if rt == "shell" && !strings.HasPrefix(code, "#!") {
		code = "#!/bin/sh\n" + code
	}
	if !strings.HasSuffix(code, "\n") {
		code += "\n"
	}
	if err := os.WriteFile(filepath.Join(dir, t.Entry), []byte(code), 0o755); err != nil {
		return err.Error(), false
	}
	js, _ := json.MarshalIndent(t, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "herramienta.json"), js, 0o644); err != nil {
		return err.Error(), false
	}
	verb := "Creada"
	if existed {
		verb = "Actualizada"
	}
	msg := fmt.Sprintf("%s la herramienta %s (%s) en %s. Ya puedes llamarla como %s.", verb, name, rt, dir, name)
	if _, _, err := t.interpreter(); err != nil {
		return msg + "\nOjo: " + err.Error(), false
	}
	if ta, ok := a["test_args"].(map[string]any); ok {
		res, ok := t.run(ctx, c.Workspace(), ta)
		if !ok {
			return msg + "\n\nLa prueba FALLÓ:\n" + res + "\n\nCorrige el código y vuelve a llamar a create_tool con el mismo nombre.", false
		}
		return msg + "\n\nPrueba correcta. Salida:\n" + res, true
	}
	return msg + "\n(No la has probado: llama a manage_tools con action test.)", true
}

func (c *Core) manageToolsTool(ctx context.Context, a map[string]any) (string, bool) {
	name := strings.TrimSpace(argStr(a, "name"))
	switch argStr(a, "action") {
	case "", "list":
		ts := loadCustomTools()
		if len(ts) == 0 {
			return "Todavía no hay herramientas propias. Puedes crearlas con create_tool (consulta knowledge_search(\"crear herramienta\")).", true
		}
		var sb strings.Builder
		fmt.Fprintf(&sb, "Herramientas propias en %s:\n", toolsDir())
		for _, t := range ts {
			fmt.Fprintf(&sb, "- %s (%s): %s\n", t.Name, t.Runtime, t.Description)
		}
		return sb.String(), true
	case "show":
		t := findCustomTool(name)
		if t == nil {
			return "No hay ninguna herramienta propia llamada " + name + ".", false
		}
		js, _ := json.MarshalIndent(t, "", "  ")
		code, _ := os.ReadFile(filepath.Join(t.dir, t.Entry))
		return fmt.Sprintf("Carpeta: %s\n\nherramienta.json:\n%s\n\n%s:\n%s", t.dir, js, t.Entry, code), true
	case "test":
		t := findCustomTool(name)
		if t == nil {
			return "No hay ninguna herramienta propia llamada " + name + ".", false
		}
		args, _ := a["args"].(map[string]any)
		if args == nil {
			args = map[string]any{}
		}
		return t.run(ctx, c.Workspace(), args)
	case "delete":
		t := findCustomTool(name)
		if t == nil {
			return "No hay ninguna herramienta propia llamada " + name + ".", false
		}
		if err := os.RemoveAll(t.dir); err != nil {
			return err.Error(), false
		}
		return "Borrada la herramienta " + name + ".", true
	}
	return "action tiene que ser list, show, test o delete.", false
}

// CustomToolsInfo es lo que muestran la GUI y la TUI.
type CustomToolInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Runtime     string `json:"runtime"`
	Dir         string `json:"dir"`
}

func CustomTools() []CustomToolInfo {
	out := []CustomToolInfo{}
	for _, t := range loadCustomTools() {
		out = append(out, CustomToolInfo{t.Name, t.Description, t.Runtime, t.dir})
	}
	return out
}

func DeleteCustomTool(name string) error {
	t := findCustomTool(name)
	if t == nil {
		return fmt.Errorf("no existe la herramienta %s", name)
	}
	return os.RemoveAll(t.dir)
}
