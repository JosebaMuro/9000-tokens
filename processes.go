package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Procesos en segundo plano (1.4.0, ampliados en la 1.8.0): servidores y
// tareas largas que siguen funcionando mientras la IA hace otras cosas. Se
// puede ver su salida (también esperando a que aparezca un texto), mandarles
// texto por la entrada y pararlos; la salida completa queda en
// <proyecto>/.infinito/procesos/<id>.log. Se ejecutan dentro del
// aislamiento si está activo.

type bgProc struct {
	id      string
	name    string
	command string
	ws      string
	box     string // caja en la que corre ("" = sistema)
	cmd     *exec.Cmd
	wsbID   string // trabajo de Windows Sandbox
	out     *limitedBuf
	log     *os.File
	stdin   io.WriteCloser
	started time.Time
	done    chan struct{}
	code    int
}

// ProcInfo es lo que ven las interfaces.
type ProcInfo struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Command string    `json:"command"`
	Project string    `json:"project"`
	Running bool      `json:"running"`
	Code    int       `json:"code"`
	State   string    `json:"state"`
	Started time.Time `json:"started"`
	Log     string    `json:"log"`
	Box     string    `json:"box,omitempty"`
}

var bgProcs = struct {
	sync.Mutex
	m map[string]*bgProc
	n int
}{m: map[string]*bgProc{}}

type teeLog struct {
	buf *limitedBuf
	f   *os.File
}

func (t teeLog) Write(p []byte) (int, error) {
	t.buf.Write(p)
	if t.f != nil {
		t.f.Write(p)
	}
	return len(p), nil
}

func procLogPath(ws, id string) string {
	return filepath.Join(ws, ".infinito", "procesos", id+".log")
}

func startProcess(ws, command string, wait int) (string, bool) {
	return startProcessOpts(context.Background(), ws, command, "", wait, "")
}

func startProcessOpts(ctx context.Context, ws, command, name string, wait int, waitText string) (string, bool) {
	if strings.TrimSpace(command) == "" {
		return "Falta el comando.", false
	}
	if wait <= 0 {
		wait = 3
		if waitText != "" {
			wait = 60
		}
	}
	wait = min(wait, 300)
	bgProcs.Lock()
	bgProcs.n++
	id := fmt.Sprintf("p%d", bgProcs.n)
	bgProcs.Unlock()
	p := &bgProc{id: id, name: strings.TrimSpace(name), command: command, ws: ws, out: &limitedBuf{max: 64000},
		started: time.Now(), done: make(chan struct{})}
	if err := os.MkdirAll(filepath.Dir(procLogPath(ws, id)), 0o755); err == nil {
		if f, err := os.Create(procLogPath(ws, id)); err == nil {
			p.log = f
		}
	}
	cmd, box, err := sandboxedCmd(ctx, ws, command)
	if err != nil {
		p.closeLog()
		return err.Error(), false
	}
	p.box = box
	if box == "windows" {
		id2, err := wsbSubmit(ctx, ws, command)
		if err != nil {
			p.closeLog()
			return "No se pudo usar Windows Sandbox: " + err.Error(), false
		}
		p.wsbID = id2
		go p.followWSB()
	} else {
		w := teeLog{p.out, p.log}
		cmd.Stdout, cmd.Stderr = w, w
		if in, err := cmd.StdinPipe(); err == nil {
			p.stdin = in
		}
		procGroup(cmd)
		if err := cmd.Start(); err != nil {
			p.closeLog()
			return "No se pudo arrancar: " + err.Error(), false
		}
		p.cmd = cmd
		go func() {
			cmd.Wait()
			if cmd.ProcessState != nil {
				p.code = cmd.ProcessState.ExitCode()
			}
			if p.box == "contenedor" {
				fixOwnership(ws)
			}
			p.closeLog()
			close(p.done)
		}()
	}
	bgProcs.Lock()
	bgProcs.m[id] = p
	bgProcs.Unlock()
	p.waitFor(ctx, time.Duration(wait)*time.Second, waitText)
	res, _ := processOutput(id)
	if waitText != "" && !strings.Contains(p.out.String(), waitText) {
		res = fmt.Sprintf("(todavía no ha aparecido «%s» tras %d s)\n", waitText, wait) + res
	}
	return res, true
}

func (p *bgProc) closeLog() {
	if p.log != nil {
		p.log.Close()
	}
}

// followWSB copia la salida de un trabajo de Windows Sandbox.
func (p *bgProc) followWSB() {
	seen := 0
	for {
		out, code, done := wsbOutput(p.wsbID)
		if len(out) > seen {
			teeLog{p.out, p.log}.Write([]byte(out[seen:]))
			seen = len(out)
		}
		if done || !wsbAlive() {
			p.code = code
			p.closeLog()
			wsbCleanup(p.wsbID)
			close(p.done)
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// waitFor espera a que el proceso termine, a que pase el tiempo o a que su
// salida contenga text.
func (p *bgProc) waitFor(ctx context.Context, d time.Duration, text string) {
	deadline := time.After(d)
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-p.done:
			return
		case <-deadline:
			return
		case <-ctx.Done():
			return
		case <-tick.C:
			if text != "" && strings.Contains(p.out.String(), text) {
				return
			}
		}
	}
}

func (p *bgProc) running() bool {
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

func (p *bgProc) state() string {
	if !p.running() {
		return fmt.Sprintf("terminado, código %d", p.code)
	}
	return "en marcha desde hace " + time.Since(p.started).Round(time.Second).String()
}

func (p *bgProc) label() string {
	if p.name != "" {
		return p.name + " (" + short(p.command, 120) + ")"
	}
	return short(p.command, 160)
}

func processOutput(id string) (string, bool) {
	return processOutputOpts(context.Background(), id, 0, "", 0)
}

func processOutputOpts(ctx context.Context, id string, wait int, waitText string, tail int) (string, bool) {
	bgProcs.Lock()
	if id == "" {
		defer bgProcs.Unlock()
		if len(bgProcs.m) == 0 {
			return "No hay procesos en segundo plano.", true
		}
		var ids []string
		for k := range bgProcs.m {
			ids = append(ids, k)
		}
		sort.Slice(ids, func(i, j int) bool { return len(ids[i]) < len(ids[j]) || len(ids[i]) == len(ids[j]) && ids[i] < ids[j] })
		var sb strings.Builder
		for _, k := range ids {
			p := bgProcs.m[k]
			fmt.Fprintf(&sb, "%s · %s · %s\n", p.id, p.state(), p.label())
		}
		return sb.String(), true
	}
	p := bgProcs.m[id]
	bgProcs.Unlock()
	if p == nil {
		return "No hay ningún proceso " + id + ". Usa process_output sin id para ver la lista.", false
	}
	if wait > 0 || waitText != "" {
		if wait <= 0 {
			wait = 60
		}
		p.waitFor(ctx, time.Duration(min(wait, 600))*time.Second, waitText)
	}
	o := p.out.String()
	if strings.TrimSpace(o) == "" {
		o = "(sin salida todavía)"
	}
	if tail > 0 {
		l := strings.Split(strings.TrimRight(o, "\n"), "\n")
		if len(l) > tail {
			o = "…\n" + strings.Join(l[len(l)-tail:], "\n")
		}
	} else if r := []rune(o); len(r) > 6000 {
		o = "…" + string(r[len(r)-6000:])
	}
	res := fmt.Sprintf("Proceso %s (%s): %s\n", p.id, p.state(), p.label())
	if waitText != "" {
		if strings.Contains(p.out.String(), waitText) {
			res += fmt.Sprintf("Ya ha aparecido «%s».\n", waitText)
		} else {
			res += fmt.Sprintf("Todavía no ha aparecido «%s».\n", waitText)
		}
	}
	rel, _ := filepath.Rel(p.ws, procLogPath(p.ws, p.id))
	return res + "Salida completa en " + filepath.ToSlash(rel) + "\n\n" + o, true
}

// processInput escribe texto en la entrada de un proceso.
func processInput(id, text string, enter bool) (string, bool) {
	bgProcs.Lock()
	p := bgProcs.m[id]
	bgProcs.Unlock()
	if p == nil {
		return "No hay ningún proceso " + id + ".", false
	}
	if !p.running() {
		return "El proceso " + id + " ya ha terminado.", false
	}
	if p.stdin == nil {
		return "No se puede escribir en este proceso.", false
	}
	if enter {
		text += "\n"
	}
	if _, err := io.WriteString(p.stdin, text); err != nil {
		return "No se pudo escribir: " + err.Error(), false
	}
	time.Sleep(700 * time.Millisecond)
	out, _ := processOutputOpts(context.Background(), id, 0, "", 15)
	return fmt.Sprintf("Enviado (%d caracteres).\n%s", len(text), out), true
}

func stopProcess(id string) (string, bool) {
	bgProcs.Lock()
	p := bgProcs.m[id]
	bgProcs.Unlock()
	if p == nil {
		return "No hay ningún proceso " + id + ".", false
	}
	if p.running() {
		if p.wsbID != "" {
			wsbStop(p.wsbID)
		} else if p.cmd != nil {
			if p.stdin != nil {
				p.stdin.Close()
			}
			killTree(p.cmd)
		}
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

// Processes lista los procesos en segundo plano (para la GUI y la TUI).
func Processes() []ProcInfo {
	bgProcs.Lock()
	defer bgProcs.Unlock()
	out := []ProcInfo{}
	for _, p := range bgProcs.m {
		out = append(out, ProcInfo{ID: p.id, Name: p.name, Command: p.command, Project: filepath.Base(p.ws),
			Running: p.running(), Code: p.code, State: p.state(), Started: p.started,
			Log: short(p.out.String(), 3000), Box: p.box})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Started.After(out[j].Started) })
	return out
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

var processTools = []toolSpec{
	{Name: "process_input",
		Desc: "Escribe texto en la entrada de un proceso en segundo plano (por ejemplo, responder a una pregunta de un programa interactivo o mandar una orden a una consola).",
		Params: map[string]any{
			"id":    str("Identificador que dio start_process."),
			"text":  str("Texto a enviar."),
			"enter": boolean("Añadir Intro al final (por defecto true)."),
		}, Req: []string{"id", "text"}},
}

func init() { agentTools = append(agentTools, processTools...) }
