package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Memoria por proyecto (1.8.0): además de las notas de remember, cada
// proyecto guarda un historial de lo que ha hecho la IA (qué se le pidió y
// qué herramientas usó) en <proyecto>/.infinito/historial.jsonl. La IA ve
// lo último al empezar y puede buscar en todo con project_history.

const (
	historyMaxBytes  = 4 << 20 // al pasar de aquí se recorta a la mitad
	historyPromptN   = 14      // entradas que ve la IA en sus instrucciones
	historyResultLen = 240
)

// HistoryEntry es una línea del historial del proyecto.
type HistoryEntry struct {
	Time   time.Time `json:"time"`
	Kind   string    `json:"kind"` // "pedido", "herramienta", "respuesta", "tarea"
	Tool   string    `json:"tool,omitempty"`
	Title  string    `json:"title"`
	Result string    `json:"result,omitempty"`
	Failed bool      `json:"failed,omitempty"`
	Turn   string    `json:"turn,omitempty"`
}

var historyMu sync.Mutex

func historyPath(ws string) string { return filepath.Join(ws, ".infinito", "historial.jsonl") }

func appendHistory(ws string, e HistoryEntry) {
	if ws == "" {
		return
	}
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	e.Title = short(strings.ReplaceAll(e.Title, "\n", " "), 300)
	e.Result = short(strings.TrimSpace(redactSecrets(e.Result)), historyResultLen)
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	historyMu.Lock()
	defer historyMu.Unlock()
	p := historyPath(ws)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return
	}
	if st, err := os.Stat(p); err == nil && st.Size() > historyMaxBytes {
		trimHistory(p)
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	f.Write(append(b, '\n'))
	f.Close()
}

// trimHistory deja la segunda mitad del archivo.
func trimHistory(p string) {
	b, err := os.ReadFile(p)
	if err != nil {
		return
	}
	half := b[len(b)/2:]
	if i := strings.IndexByte(string(half), '\n'); i >= 0 {
		half = half[i+1:]
	}
	_ = os.WriteFile(p, half, 0o644)
}

// ReadHistory devuelve las entradas del historial (las últimas n si n > 0).
func ReadHistory(ws string, n int) []HistoryEntry {
	historyMu.Lock()
	defer historyMu.Unlock()
	f, err := os.Open(historyPath(ws))
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []HistoryEntry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var e HistoryEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			out = append(out, e)
		}
	}
	if n > 0 && len(out) > n {
		out = out[len(out)-n:]
	}
	return out
}

func (e HistoryEntry) line() string {
	mark := ""
	switch e.Kind {
	case "pedido":
		mark = "Pedido: "
	case "respuesta":
		mark = "Respuesta: "
	case "tarea":
		mark = "Tarea: "
	}
	if e.Failed {
		mark = "✗ " + mark
	}
	s := e.Time.Format("02/01 15:04") + " · " + mark + e.Title
	if e.Kind == "herramienta" && e.Result != "" && e.Failed {
		s += " → " + short(strings.ReplaceAll(e.Result, "\n", " "), 120)
	}
	return s
}

// historyPrompt es el resumen que ve la IA al empezar.
func historyPrompt(ws string) string {
	l := ReadHistory(ws, 0)
	if len(l) == 0 {
		return ""
	}
	// Prioridad a los pedidos: los últimos pedidos y lo último que se hizo.
	var picked []HistoryEntry
	for i := len(l) - 1; i >= 0 && len(picked) < historyPromptN; i-- {
		e := l[i]
		if e.Kind == "herramienta" && !e.Failed && len(picked) > historyPromptN/2 {
			continue
		}
		picked = append(picked, e)
	}
	var sb strings.Builder
	for i := len(picked) - 1; i >= 0; i-- {
		sb.WriteString("- " + picked[i].line() + "\n")
	}
	fmt.Fprintf(&sb, "(%d entradas en total; busca en todas con project_history)", len(l))
	return sb.String()
}

// logToolHistory apunta una herramienta en el historial del proyecto.
func logToolHistory(ctx context.Context, ws string, ev ToolEvent, out string) {
	switch ev.Name {
	case "project_history", "read_file", "list_files", "process_output", "knowledge_search", "plan":
		// Solo lectura y muy frecuentes: no aportan al historial.
		if !ev.Failed {
			return
		}
	}
	appendHistory(ws, HistoryEntry{Kind: "herramienta", Tool: ev.Name, Title: ev.Title, Result: out, Failed: ev.Failed, Turn: turnOf(ctx)})
}

// ---------- Memoria: ver y olvidar notas ----------

func memoryNotes(p string) []string {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(l) != "" {
			out = append(out, l)
		}
	}
	return out
}

// SetProjectMemory reemplaza la memoria del proyecto (editor de la GUI).
func SetProjectMemory(ws, text string) error {
	p := memoryPath(ws)
	if strings.TrimSpace(text) == "" {
		err := os.Remove(p)
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(strings.TrimSpace(text)+"\n"), 0o644)
}

var historyTools = []toolSpec{
	{Name: "project_history",
		Desc: "Historial de este proyecto: lo que te han pedido y lo que has hecho en conversaciones anteriores (comandos, archivos, errores). Úsalo para retomar un trabajo o saber cómo se hizo algo. Sin query devuelve lo último.",
		Params: map[string]any{
			"query": str("Palabras a buscar (vacío = lo más reciente)."),
			"limit": num("Entradas como mucho (por defecto 40)."),
		}},
	{Name: "memory",
		Desc: "Gestiona la memoria del proyecto (las notas de remember): action=list las enumera, forget borra la nota número n, replace cambia la nota n por text. scope=global para la memoria general.",
		Params: map[string]any{
			"action": str("list, forget o replace."),
			"n":      num("Número de la nota (como sale en list)."),
			"text":   str("Texto nuevo (replace)."),
			"scope":  str("«proyecto» (por defecto) o «global»."),
		}, Req: []string{"action"}},
}

func init() { agentTools = append(agentTools, historyTools...) }

func projectHistoryTool(ws string, a map[string]any) (string, bool) {
	limit := argInt(a, "limit")
	if limit <= 0 {
		limit = 40
	}
	limit = min(limit, 200)
	l := ReadHistory(ws, 0)
	if len(l) == 0 {
		return "El historial de este proyecto está vacío.", true
	}
	q := strings.ToLower(strings.TrimSpace(argStr(a, "query")))
	var words []string
	if q != "" {
		words = strings.Fields(q)
	}
	var hits []HistoryEntry
	for i := len(l) - 1; i >= 0 && len(hits) < limit; i-- {
		e := l[i]
		if len(words) > 0 {
			hay := strings.ToLower(e.Title + " " + e.Result + " " + e.Tool)
			ok := true
			for _, w := range words {
				if !strings.Contains(hay, w) {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
		}
		hits = append(hits, e)
	}
	if len(hits) == 0 {
		return "Nada en el historial con «" + q + "».", true
	}
	var sb strings.Builder
	for i := len(hits) - 1; i >= 0; i-- {
		e := hits[i]
		sb.WriteString(e.line())
		if e.Kind == "herramienta" && e.Result != "" && !e.Failed && q != "" {
			sb.WriteString(" → " + short(strings.ReplaceAll(e.Result, "\n", " "), 160))
		}
		sb.WriteString("\n")
	}
	return sb.String(), true
}

func memoryTool(ws string, a map[string]any) (string, bool) {
	p, where := memoryPath(ws), "del proyecto"
	if argStr(a, "scope") == "global" {
		p, where = globalMemoryPath(), "general"
	}
	notes := memoryNotes(p)
	switch argStr(a, "action") {
	case "list", "":
		if len(notes) == 0 {
			return "La memoria " + where + " está vacía.", true
		}
		var sb strings.Builder
		for i, n := range notes {
			sb.WriteString(strconv.Itoa(i+1) + ". " + strings.TrimPrefix(n, "- ") + "\n")
		}
		return sb.String(), true
	case "forget", "replace":
		n := argInt(a, "n")
		if n < 1 || n > len(notes) {
			return fmt.Sprintf("No hay nota %d (hay %d). Usa action=list.", n, len(notes)), false
		}
		old := notes[n-1]
		if argStr(a, "action") == "forget" {
			notes = append(notes[:n-1], notes[n:]...)
		} else {
			t := strings.TrimSpace(argStr(a, "text"))
			if t == "" {
				return "Falta text.", false
			}
			notes[n-1] = fmt.Sprintf("- %s (%s)", strings.ReplaceAll(t, "\n", " "), time.Now().Format("02/01/2006"))
		}
		body := strings.Join(notes, "\n")
		if body != "" {
			body += "\n"
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			return err.Error(), false
		}
		return "Hecho. La nota era: " + strings.TrimPrefix(old, "- "), true
	}
	return "Acción desconocida: usa list, forget o replace.", false
}
