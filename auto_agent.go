package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Herramientas de la 1.6.0 para que el agente trabaje solo: subagentes,
// plan de trabajo, tareas programadas y vigilantes (scheduler.go), navegador
// (browser.go), avisos, secretos, correo, documentos, comprimidos, código…
// Este archivo tiene la parte común: el «ámbito» de una ejecución sin chat
// (tareas y subagentes) y el bucle del agente que no escribe en el chat.

// agentScope cambia cómo se ejecutan las herramientas fuera del chat normal.
type agentScope struct {
	ws       string // carpeta de trabajo (vacío = la del proyecto abierto)
	headless bool   // no hay nadie delante (tarea programada)
	auto     bool   // headless: puede hacer lo que normalmente pide permiso
	depth    int    // 1 = subagente
}

type scopeKey struct{}

func withScope(ctx context.Context, s *agentScope) context.Context {
	return context.WithValue(ctx, scopeKey{}, s)
}

func scopeOf(ctx context.Context) *agentScope {
	s, _ := ctx.Value(scopeKey{}).(*agentScope)
	return s
}

func (c *Core) wsFor(ctx context.Context) string {
	if s := scopeOf(ctx); s != nil && s.ws != "" {
		_ = os.MkdirAll(s.ws, 0o755)
		return s.ws
	}
	return c.Workspace()
}

var diasES = []string{"domingo", "lunes", "martes", "miércoles", "jueves", "viernes", "sábado"}

func nowES() string {
	t := time.Now()
	return fmt.Sprintf("%s %s (hora local; zona %s)", diasES[t.Weekday()], t.Format("02/01/2006 15:04"), t.Format("-07:00"))
}

// ---------- Bucle sin chat ----------

type loopResult struct {
	Final string
	Steps []string // títulos de los pasos, con ✗ si fallaron
}

// localAgentTools: las herramientas que se dan a un modelo local pequeño.
var localAgentTools = []string{"run_command", "read_file", "write_file", "edit_file", "list_files", "web_search", "fetch_url", "generate_image"}

// toolDefsOnly son solo las herramientas indicadas.
func toolDefsOnly(names ...string) []any {
	var out []any
	for _, d := range toolDefs() {
		m, _ := d.(map[string]any)
		f, _ := m["function"].(map[string]any)
		name, _ := f["name"].(string)
		for _, s := range names {
			if s == name {
				out = append(out, d)
			}
		}
	}
	return out
}

// toolDefsExcept son las herramientas menos las indicadas.
func toolDefsExcept(skip ...string) []any {
	var out []any
	for _, d := range toolDefs() {
		m, _ := d.(map[string]any)
		f, _ := m["function"].(map[string]any)
		name, _ := f["name"].(string)
		drop := false
		for _, s := range skip {
			if s == name {
				drop = true
			}
		}
		if !drop {
			out = append(out, d)
		}
	}
	return out
}

// agentLoop hace trabajar al agente con su propia conversación en memoria
// hasta que da una respuesta sin herramientas. emit recibe solo los pasos
// (para enseñarlos); idPrefix y titlePrefix los distinguen de los del chat.
func (c *Core) agentLoop(ctx context.Context, msgs []chatMsg, skip []string, maxSteps int,
	emit func(chatEvent), idPrefix, titlePrefix string) (loopResult, error) {
	var res loopResult
	if emit == nil {
		emit = func(chatEvent) {}
	}
	toolsEmit := func(ev chatEvent) {
		if ev.Tool == nil {
			return // el texto del subagente no va al chat
		}
		t := *ev.Tool
		t.Title = titlePrefix + t.Title
		emit(chatEvent{Tool: &t})
	}
	be, err := c.backend(ctx, "chat", nil)
	if err != nil {
		return res, err
	}
	lastSig, repeats := "", 0
	for step := 0; maxSteps <= 0 || step < maxSteps; step++ {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		tools := toolDefsExcept(skip...)
		if be.Local {
			tools = toolDefsOnly(localAgentTools...)
		}
		text, _, calls, err := c.oneTurn(ctx, be, msgs, tools, func(chatEvent) {})
		if err != nil {
			res.Final = strings.TrimSpace(text)
			return res, err
		}
		if len(calls) == 0 {
			res.Final = strings.TrimSpace(text)
			return res, nil
		}
		if sig := callsSignature(calls); sig == lastSig {
			repeats++
		} else {
			lastSig, repeats = sig, 1
		}
		if repeats >= agentLoopRepeats {
			res.Final = strings.TrimSpace(text + "\n\n(Me paré: repetía la misma acción sin avanzar: " + callsNames(calls) + ")")
			return res, nil
		}
		msgs = append(msgs, chatMsg{Role: "assistant", Content: strings.TrimSpace(text), ToolCalls: calls})
		for _, call := range calls {
			if ctx.Err() != nil {
				return res, ctx.Err()
			}
			cc := call
			cc.ID = idPrefix + call.ID
			ev, out := c.runTool(ctx, cc, toolsEmit)
			mark := ""
			if ev.Failed {
				mark = " ✗"
			}
			res.Steps = append(res.Steps, short(ev.Title, 160)+mark)
			shown := ev
			shown.Title = titlePrefix + ev.Title
			shown.Result = short(out, 4000)
			emit(chatEvent{Tool: &shown})
			msgs = append(msgs, chatMsg{Role: "tool", ToolCallID: call.ID, Content: redactSecrets(out)})
		}
		trimOldToolOutputs(msgs, 8)
	}
	res.Final = fmt.Sprintf("Me paré tras %d pasos sin terminar.", maxSteps)
	return res, nil
}

// trimOldToolOutputs recorta las salidas de herramientas antiguas para no
// llenar el contexto en trabajos largos (deja enteras las últimas keep).
func trimOldToolOutputs(msgs []chatMsg, keep int) {
	n := 0
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role != "tool" {
			continue
		}
		if n++; n > keep {
			if r := []rune(msgs[i].Content); len(r) > toolOutStored {
				msgs[i].Content = string(r[:toolOutStored]) + "\n… (recortado)"
			}
		}
	}
}

// ---------- Subagentes ----------

var subagentN atomic.Int64

const subagentMaxSteps = 80

func (c *Core) delegateTool(ctx context.Context, a map[string]any, ws string, emit func(chatEvent)) (string, bool) {
	if s := scopeOf(ctx); s != nil && s.depth >= 1 {
		return "Un subagente no puede crear más subagentes: hazlo tú mismo.", false
	}
	var tasks []string
	if t := strings.TrimSpace(argStr(a, "task")); t != "" {
		tasks = append(tasks, t)
	}
	if l, ok := a["tasks"].([]any); ok {
		for _, x := range l {
			if t := strings.TrimSpace(fmt.Sprint(x)); t != "" {
				tasks = append(tasks, t)
			}
		}
	}
	if len(tasks) == 0 {
		return "Falta task (o tasks).", false
	}
	if len(tasks) > 6 {
		return "Como mucho 6 subagentes a la vez.", false
	}
	maxSteps := argInt(a, "max_steps")
	if maxSteps <= 0 || maxSteps > 300 {
		maxSteps = subagentMaxSteps
	}
	ctxText := strings.TrimSpace(argStr(a, "context"))
	parent := scopeOf(ctx)
	sc := &agentScope{ws: ws, depth: 1}
	if parent != nil {
		sc.headless, sc.auto = parent.headless, parent.auto
	}
	sctx := withScope(ctx, sc)
	c.cfg.mu.RLock()
	sys := c.cfg.ChatSystem
	auto := c.cfg.AgentAuto
	c.cfg.mu.RUnlock()
	p := c.Project()
	sys = strings.TrimSpace(sys + c.agentPromptFor(p, ws) + `

## Eres un subagente
Otro agente te ha encargado una parte de su trabajo. Hazla entera tú solo con tus herramientas (no puedes preguntar a nadie) y termina con un resumen claro y completo de lo que has hecho y de lo que has encontrado: ese resumen es lo único que verá quien te lo encargó.`)
	results := make([]string, len(tasks))
	oks := make([]bool, len(tasks))
	run := func(i int) {
		n := subagentN.Add(1)
		user := tasks[i]
		if ctxText != "" {
			user = "Contexto: " + ctxText + "\n\nTarea: " + user
		}
		msgs := []chatMsg{{Role: "system", Content: sys}, {Role: "user", Content: user}}
		label := "↳ "
		if len(tasks) > 1 {
			label = fmt.Sprintf("↳%d ", i+1)
		}
		r, err := c.agentLoop(sctx, msgs, []string{"delegate_task", "schedule_task", "manage_tasks"}, maxSteps, emit, fmt.Sprintf("sub%d-", n), label)
		var sb strings.Builder
		if len(tasks) > 1 {
			fmt.Fprintf(&sb, "### Subagente %d: %s\n", i+1, short(tasks[i], 200))
		}
		if err != nil {
			fmt.Fprintf(&sb, "Error: %v\n", err)
		}
		if r.Final != "" {
			sb.WriteString(r.Final + "\n")
		}
		if len(r.Steps) > 0 {
			fmt.Fprintf(&sb, "\n(%d pasos: %s)\n", len(r.Steps), short(strings.Join(r.Steps, " · "), 1500))
		}
		results[i], oks[i] = sb.String(), err == nil
	}
	// En paralelo solo si no hay que pedir permisos (las preguntas son de una en una).
	if len(tasks) > 1 && (auto || sc.headless) {
		var wg sync.WaitGroup
		for i := range tasks {
			wg.Add(1)
			go func(i int) { defer wg.Done(); run(i) }(i)
		}
		wg.Wait()
	} else {
		for i := range tasks {
			run(i)
		}
	}
	ok := true
	for _, o := range oks {
		ok = ok && o
	}
	return strings.TrimSpace(strings.Join(results, "\n")), ok
}

// ---------- Plan de trabajo ----------

type planItem struct {
	Text   string `json:"text"`
	Status string `json:"status"` // pendiente, en curso, hecho, descartado
}

func planPath(ws string) string { return filepath.Join(ws, ".infinito", "plan.json") }

func loadPlan(ws string) []planItem {
	var l []planItem
	if b, err := os.ReadFile(planPath(ws)); err == nil {
		_ = json.Unmarshal(b, &l)
	}
	return l
}

func savePlan(ws string, l []planItem) error {
	if err := os.MkdirAll(filepath.Dir(planPath(ws)), 0o755); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(l, "", " ")
	return os.WriteFile(planPath(ws), b, 0o644)
}

func renderPlan(l []planItem) string {
	var sb strings.Builder
	done := 0
	for i, it := range l {
		mark := "[ ]"
		switch it.Status {
		case "en curso":
			mark = "[~]"
		case "hecho":
			mark = "[x]"
			done++
		case "descartado":
			mark = "[-]"
			done++
		}
		fmt.Fprintf(&sb, "%d. %s %s\n", i+1, mark, it.Text)
	}
	fmt.Fprintf(&sb, "(%d de %d terminados)", done, len(l))
	return sb.String()
}

// planPrompt: el plan va en las instrucciones mientras quede algo pendiente.
func planPrompt(ws string) string {
	l := loadPlan(ws)
	for _, it := range l {
		if it.Status == "pendiente" || it.Status == "en curso" || it.Status == "" {
			return renderPlan(l)
		}
	}
	return ""
}

func normStatus(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "hecho", "hecha", "done", "completed", "completado", "terminado", "ok":
		return "hecho"
	case "en curso", "en_curso", "in_progress", "doing", "empezado":
		return "en curso"
	case "descartado", "cancelado", "skipped", "cancelled":
		return "descartado"
	}
	return "pendiente"
}

func planTool(ws string, a map[string]any) (string, bool) {
	l := loadPlan(ws)
	switch act := argStr(a, "action"); act {
	case "set", "":
		items, _ := a["items"].([]any)
		if len(items) == 0 {
			if len(l) == 0 {
				return "No hay plan. Usa action=set con items.", true
			}
			return renderPlan(l), true
		}
		l = nil
		for _, x := range items {
			if t := strings.TrimSpace(fmt.Sprint(x)); t != "" {
				l = append(l, planItem{Text: t, Status: "pendiente"})
			}
		}
	case "add":
		t := strings.TrimSpace(argStr(a, "text"))
		if t == "" {
			return "Falta text.", false
		}
		l = append(l, planItem{Text: t, Status: "pendiente"})
	case "update":
		i := argInt(a, "index")
		if i < 1 || i > len(l) {
			return fmt.Sprintf("index tiene que estar entre 1 y %d.", len(l)), false
		}
		l[i-1].Status = normStatus(argStr(a, "status"))
		if t := strings.TrimSpace(argStr(a, "text")); t != "" {
			l[i-1].Text = t
		}
	case "show":
		if len(l) == 0 {
			return "No hay plan.", true
		}
		return renderPlan(l), true
	case "clear":
		os.Remove(planPath(ws))
		return "Plan borrado.", true
	default:
		return "action tiene que ser set, add, update, show o clear.", false
	}
	if err := savePlan(ws, l); err != nil {
		return err.Error(), false
	}
	return renderPlan(l), true
}

// ---------- Memoria general ----------

func globalMemoryPath() string { return filepath.Join(configDir(), "memoria.md") }

func globalMemory() string {
	b, err := os.ReadFile(globalMemoryPath())
	if err != nil {
		return ""
	}
	s := strings.TrimSpace(string(b))
	if r := []rune(s); len(r) > memoryMax {
		s = "…" + string(r[len(r)-memoryMax:])
	}
	return s
}

func automationPrompt() string {
	return `

## Trabajar solo
- Para trabajos largos, haz primero un plan con la herramienta plan y ve marcando cada punto; si te paran, el plan te dice por dónde ibas.
- Reparte partes independientes con delegate_task (subagentes con su propio contexto) y junta sus resúmenes.
- Si algo tiene que repetirse o hacerse más tarde (cada día, cada hora, a una hora, cuando cambie un archivo), créalo con schedule_task en vez de pedir al usuario que vuelva; avisa del resultado con notify.
- Guarda claves y contraseñas con secrets (nunca en archivos ni en la memoria) y úsalas como {{secret:NOMBRE}}.
- Para webs que necesitan JavaScript, iniciar sesión, pulsar o rellenar formularios usa browser; para sacar datos concretos de una página usa scrape_page.`
}
