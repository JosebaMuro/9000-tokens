package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Tareas programadas: la IA deja trabajo para más tarde o para repetirlo
// (cada día a las 8, cada 15 minutos, el viernes a las 18:00, cuando cambie un
// archivo…). Mientras Infinito esté abierto (GUI, TUI o `infinito tareas`, que
// no tiene interfaz) un planificador las lanza: cada ejecución es el agente
// trabajando solo en la carpeta del proyecto de la tarea, sin escribir en el
// chat. El resultado queda en el historial de la tarea y, si se pidió, se avisa
// con notify. Solo un Infinito a la vez lanza tareas (tareas.lock).

type Task struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Prompt  string `json:"prompt"`
	Project string `json:"project"`
	// Disparador: exactamente uno.
	Cron  string    `json:"cron,omitempty"`
	Every string    `json:"every,omitempty"` // 15m, 2h, 1d
	At    time.Time `json:"at,omitempty"`    // una sola vez
	Watch string    `json:"watch,omitempty"` // ruta del proyecto que vigilar
	// Auto: puede hacer sin preguntar lo que normalmente pide permiso.
	Auto       bool      `json:"auto"`
	Notify     bool      `json:"notify"`
	MaxMinutes int       `json:"max_minutes,omitempty"`
	Paused     bool      `json:"paused,omitempty"`
	Done       bool      `json:"done,omitempty"` // tarea de una vez ya hecha
	Created    time.Time `json:"created"`
	NextRun    time.Time `json:"next_run,omitempty"`
	LastRun    time.Time `json:"last_run,omitempty"`
	LastOK     bool      `json:"last_ok,omitempty"`
	LastResult string    `json:"last_result,omitempty"`
	Runs       int       `json:"runs,omitempty"`
}

var tasksMu sync.Mutex

func tasksPath() string     { return filepath.Join(configDir(), "tareas.json") }
func tasksLogDir() string   { return filepath.Join(configDir(), "tareas") }
func tasksLockPath() string { return filepath.Join(configDir(), "tareas.lock") }

func loadTasksLocked() []*Task {
	var l []*Task
	if b, err := os.ReadFile(tasksPath()); err == nil {
		_ = json.Unmarshal(b, &l)
	}
	return l
}

func saveTasksLocked(l []*Task) error {
	if err := os.MkdirAll(configDir(), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(l, "", " ")
	tmp := tasksPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, tasksPath())
}

// LoadTasks devuelve las tareas (para la GUI, la TUI y la línea de órdenes).
func LoadTasks() []*Task {
	tasksMu.Lock()
	defer tasksMu.Unlock()
	return loadTasksLocked()
}

// updateTask cambia una tarea guardada (releyendo el archivo).
func updateTask(id string, f func(t *Task)) (*Task, error) {
	tasksMu.Lock()
	defer tasksMu.Unlock()
	l := loadTasksLocked()
	for _, t := range l {
		if t.ID == id {
			f(t)
			return t, saveTasksLocked(l)
		}
	}
	return nil, fmt.Errorf("no hay ninguna tarea %s", id)
}

func findTask(key string) *Task {
	key = strings.TrimSpace(key)
	for _, t := range LoadTasks() {
		if t.ID == key || strings.EqualFold(t.Name, key) {
			return t
		}
	}
	return nil
}

// ---------- Cuándo toca ----------

// parseEvery admite 30s, 15m, 2h, 1d, 1w o un número de minutos.
func parseEvery(s string) (time.Duration, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if n, err := strconv.Atoi(s); err == nil {
		return time.Duration(n) * time.Minute, nil
	}
	mult := time.Duration(0)
	switch {
	case strings.HasSuffix(s, "d"):
		mult = 24 * time.Hour
	case strings.HasSuffix(s, "w"):
		mult = 7 * 24 * time.Hour
	}
	if mult > 0 {
		n, err := strconv.ParseFloat(strings.TrimSpace(s[:len(s)-1]), 64)
		if err != nil {
			return 0, fmt.Errorf("intervalo no válido: %s", s)
		}
		return time.Duration(n * float64(mult)), nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("intervalo no válido: %s (usa 30s, 15m, 2h, 1d…)", s)
	}
	return d, nil
}

// parseAt entiende «2026-12-24 18:00», «18:00» (hoy o mañana), «+30m» y RFC 3339.
func parseAt(s string, now time.Time) (time.Time, error) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "+") {
		d, err := parseEvery(s[1:])
		if err != nil {
			return time.Time{}, err
		}
		return now.Add(d), nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	for _, f := range []string{"2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02 15:04:05", "02/01/2006 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(f, s, time.Local); err == nil {
			return t, nil
		}
	}
	if t, err := time.ParseInLocation("15:04", s, time.Local); err == nil {
		at := time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, time.Local)
		if !at.After(now) {
			at = at.AddDate(0, 0, 1)
		}
		return at, nil
	}
	return time.Time{}, fmt.Errorf("fecha no válida: %s (usa «2026-12-24 18:00», «18:00» o «+30m»)", s)
}

// nextRun calcula la siguiente vez que toca a partir de after.
func (t *Task) nextRun(after time.Time) (time.Time, error) {
	switch {
	case t.Cron != "":
		cs, err := parseCron(t.Cron)
		if err != nil {
			return time.Time{}, err
		}
		return cs.next(after), nil
	case t.Every != "":
		d, err := parseEvery(t.Every)
		if err != nil {
			return time.Time{}, err
		}
		if d < time.Minute {
			d = time.Minute
		}
		return after.Add(d), nil
	case !t.At.IsZero():
		return t.At, nil
	}
	return time.Time{}, nil // vigilante: no tiene hora
}

func (t *Task) trigger() string {
	switch {
	case t.Cron != "":
		return "cron «" + t.Cron + "»"
	case t.Every != "":
		return "cada " + t.Every
	case !t.At.IsZero():
		return "el " + t.At.Local().Format("02/01/2006 15:04")
	case t.Watch != "":
		w := t.Watch
		if w == "." || w == "" {
			w = "la carpeta del proyecto"
		}
		return "cuando cambie " + w
	}
	return "?"
}

func (t *Task) state() string {
	switch {
	case t.Done:
		return "hecha"
	case t.Paused:
		return "en pausa"
	}
	return "activa"
}

// ---------- cron ----------

type cronSpec struct {
	min, hour, dom, mon, dow uint64 // bits
	domStar, dowStar         bool
}

var cronAlias = map[string]string{
	"@hourly": "0 * * * *", "@daily": "0 0 * * *", "@midnight": "0 0 * * *",
	"@weekly": "0 0 * * 0", "@monthly": "0 0 1 * *", "@yearly": "0 0 1 1 *", "@annually": "0 0 1 1 *",
}

var cronNames = map[string]int{
	"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6,
	"dom": 0, "lun": 1, "mar": 2, "mie": 3, "jue": 4, "vie": 5, "sab": 6,
	"jan": 1, "feb": 2, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12,
	"ene": 1, "abr": 4, "ago": 8, "dic": 12,
}

func parseCronField(f string, lo, hi int, names bool) (uint64, error) {
	var bits uint64
	for _, part := range strings.Split(f, ",") {
		step := 1
		if i := strings.IndexByte(part, '/'); i >= 0 {
			n, err := strconv.Atoi(part[i+1:])
			if err != nil || n <= 0 {
				return 0, fmt.Errorf("paso no válido en %q", f)
			}
			step, part = n, part[:i]
		}
		a, b := lo, hi
		if part != "*" {
			val := func(s string) (int, error) {
				if names {
					if n, ok := cronNames[strings.ToLower(s)]; ok {
						return n, nil
					}
				}
				return strconv.Atoi(s)
			}
			if i := strings.IndexByte(part, '-'); i > 0 {
				var err1, err2 error
				a, err1 = val(part[:i])
				b, err2 = val(part[i+1:])
				if err1 != nil || err2 != nil {
					return 0, fmt.Errorf("rango no válido en %q", f)
				}
			} else {
				n, err := val(part)
				if err != nil {
					return 0, fmt.Errorf("valor no válido en %q", f)
				}
				a, b = n, n
				if step > 1 {
					b = hi
				}
			}
		}
		if hi == 7 { // día de la semana: 7 = domingo
			if a == 7 && b == 7 {
				a, b = 0, 0
			} else if b == 7 {
				bits |= 1
				b = 6
			}
		}
		if a < lo || b > hi || a > b {
			return 0, fmt.Errorf("fuera de rango en %q (%d-%d)", f, lo, hi)
		}
		for i := a; i <= b; i += step {
			bits |= 1 << uint(i)
		}
	}
	return bits, nil
}

func parseCron(s string) (*cronSpec, error) {
	s = strings.TrimSpace(s)
	if a, ok := cronAlias[strings.ToLower(s)]; ok {
		s = a
	}
	f := strings.Fields(s)
	if len(f) != 5 {
		return nil, fmt.Errorf("cron necesita 5 campos: minuto hora día-del-mes mes día-de-la-semana (por ejemplo «0 8 * * 1-5»)")
	}
	var c cronSpec
	var err error
	if c.min, err = parseCronField(f[0], 0, 59, false); err != nil {
		return nil, err
	}
	if c.hour, err = parseCronField(f[1], 0, 23, false); err != nil {
		return nil, err
	}
	if c.dom, err = parseCronField(f[2], 1, 31, false); err != nil {
		return nil, err
	}
	if c.mon, err = parseCronField(f[3], 1, 12, true); err != nil {
		return nil, err
	}
	if c.dow, err = parseCronField(f[4], 0, 7, true); err != nil {
		return nil, err
	}
	c.domStar, c.dowStar = f[2] == "*", f[4] == "*"
	return &c, nil
}

func (c *cronSpec) matchDay(t time.Time) bool {
	dom := c.dom&(1<<uint(t.Day())) != 0
	dow := c.dow&(1<<uint(t.Weekday())) != 0
	switch {
	case c.domStar && c.dowStar:
		return true
	case c.domStar:
		return dow
	case c.dowStar:
		return dom
	}
	return dom || dow // como cron: basta con uno de los dos
}

// next es el primer minuto después de after que encaja.
func (c *cronSpec) next(after time.Time) time.Time {
	t := after.Truncate(time.Minute).Add(time.Minute)
	limit := t.AddDate(5, 0, 0)
	for t.Before(limit) {
		if c.mon&(1<<uint(t.Month())) == 0 {
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, t.Location())
			continue
		}
		if !c.matchDay(t) {
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, t.Location())
			continue
		}
		if c.hour&(1<<uint(t.Hour())) == 0 {
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, t.Location())
			continue
		}
		if c.min&(1<<uint(t.Minute())) == 0 {
			t = t.Add(time.Minute)
			continue
		}
		return t
	}
	return time.Time{}
}

// ---------- Vigilantes ----------

type fileSig struct {
	size int64
	mod  time.Time
}

func snapshot(root string) map[string]fileSig {
	m := map[string]fileSig{}
	st, err := os.Stat(root)
	if err != nil {
		return m
	}
	if !st.IsDir() {
		m[filepath.Base(root)] = fileSig{st.Size(), st.ModTime()}
		return m
	}
	n := 0
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != root && (skipDirs[d.Name()] || d.Name() == ".infinito") {
				return filepath.SkipDir
			}
			return nil
		}
		if n++; n > 20000 {
			return filepath.SkipAll
		}
		if info, err := d.Info(); err == nil {
			rel, _ := filepath.Rel(root, p)
			m[filepath.ToSlash(rel)] = fileSig{info.Size(), info.ModTime()}
		}
		return nil
	})
	return m
}

func diffSnap(old, cur map[string]fileSig) []string {
	var ch []string
	for k, v := range cur {
		if o, ok := old[k]; !ok {
			ch = append(ch, "nuevo: "+k)
		} else if o != v {
			ch = append(ch, "cambiado: "+k)
		}
	}
	for k := range old {
		if _, ok := cur[k]; !ok {
			ch = append(ch, "borrado: "+k)
		}
	}
	sort.Strings(ch)
	return ch
}

// ---------- Planificador ----------

type scheduler struct {
	c       *Core
	mu      sync.Mutex
	running map[string]bool
	snaps   map[string]map[string]fileSig
	pending map[string][]string // cambios vistos esperando a que se calmen
	stop    chan struct{}
	owner   bool
}

var sched struct {
	sync.Mutex
	s *scheduler
}

const schedTick = 15 * time.Second

// StartScheduler arranca el planificador de tareas (una vez por proceso).
func (c *Core) StartScheduler() {
	sched.Lock()
	defer sched.Unlock()
	if sched.s != nil {
		return
	}
	s := &scheduler{c: c, running: map[string]bool{}, snaps: map[string]map[string]fileSig{}, pending: map[string][]string{}, stop: make(chan struct{})}
	sched.s = s
	go s.loop()
}

func StopScheduler() {
	sched.Lock()
	defer sched.Unlock()
	if sched.s != nil {
		close(sched.s.stop)
		if sched.s.owner {
			os.Remove(tasksLockPath())
		}
		sched.s = nil
	}
}

func (s *scheduler) loop() {
	t := time.NewTicker(schedTick)
	defer t.Stop()
	s.tick()
	for {
		select {
		case <-s.stop:
			return
		case <-t.C:
			s.tick()
		}
	}
}

// lock: solo un Infinito lanza tareas. El dueño renueva el archivo en cada
// vuelta; si lleva más de 75 s sin renovarse, otro puede quedárselo.
func (s *scheduler) lock() bool {
	p := tasksLockPath()
	me := strconv.Itoa(os.Getpid())
	if b, err := os.ReadFile(p); err == nil && strings.TrimSpace(string(b)) != me {
		if st, err := os.Stat(p); err == nil && time.Since(st.ModTime()) < 75*time.Second {
			return false
		}
	}
	_ = os.MkdirAll(configDir(), 0o700)
	if err := os.WriteFile(p, []byte(me), 0o600); err != nil {
		return false
	}
	now := time.Now()
	_ = os.Chtimes(p, now, now)
	s.owner = true
	return true
}

func (s *scheduler) tick() {
	if !s.lock() {
		return
	}
	now := time.Now()
	for _, t := range LoadTasks() {
		if t.Paused || t.Done {
			continue
		}
		s.mu.Lock()
		busy := s.running[t.ID]
		s.mu.Unlock()
		if t.Watch != "" {
			s.checkWatch(t, busy)
			continue
		}
		if busy {
			continue
		}
		if t.NextRun.IsZero() {
			nr, err := t.nextRun(now)
			if err == nil {
				updateTask(t.ID, func(x *Task) { x.NextRun = nr })
			}
			continue
		}
		if !now.Before(t.NextRun) {
			s.launch(t, "le tocaba a las "+t.NextRun.Local().Format("15:04 del 02/01"))
		}
	}
}

func (s *scheduler) watchRoot(t *Task) string {
	p, ok := s.c.projectByID(t.Project)
	if !ok {
		p, _ = s.c.projectByID(defaultProject)
	}
	root, err := insideDir(p.Workspace(), t.Watch)
	if err != nil {
		return ""
	}
	return root
}

func (s *scheduler) checkWatch(t *Task, busy bool) {
	root := s.watchRoot(t)
	if root == "" {
		return
	}
	cur := snapshot(root)
	s.mu.Lock()
	old, seen := s.snaps[t.ID]
	if !seen || busy {
		// Primera vez, o la tarea está trabajando (sus propios cambios no cuentan).
		s.snaps[t.ID] = cur
		s.mu.Unlock()
		return
	}
	ch := diffSnap(old, cur)
	s.snaps[t.ID] = cur
	if len(ch) > 0 {
		// Espera una vuelta sin cambios antes de lanzar (copias a medias).
		s.pending[t.ID] = append(s.pending[t.ID], ch...)
		s.mu.Unlock()
		return
	}
	pend := s.pending[t.ID]
	delete(s.pending, t.ID)
	s.mu.Unlock()
	if len(pend) == 0 {
		return
	}
	pend = uniq(pend)
	if len(pend) > 60 {
		pend = append(pend[:60], fmt.Sprintf("… y %d más", len(pend)-60))
	}
	s.launch(t, "han cambiado estos archivos:\n"+strings.Join(pend, "\n"))
}

func uniq(l []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range l {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

func (s *scheduler) launch(t *Task, reason string) {
	s.mu.Lock()
	if s.running[t.ID] {
		s.mu.Unlock()
		return
	}
	s.running[t.ID] = true
	s.mu.Unlock()
	// La siguiente vez se calcula ya, para no lanzarla dos veces.
	now := time.Now()
	updateTask(t.ID, func(x *Task) {
		if !x.At.IsZero() && x.Cron == "" && x.Every == "" {
			x.Done = true
			x.NextRun = time.Time{}
		} else if nr, err := x.nextRun(now); err == nil {
			x.NextRun = nr
		}
	})
	go func() {
		defer func() {
			s.mu.Lock()
			delete(s.running, t.ID)
			s.mu.Unlock()
			if t.Watch != "" {
				if root := s.watchRoot(t); root != "" {
					s.mu.Lock()
					s.snaps[t.ID] = snapshot(root)
					s.mu.Unlock()
				}
			}
		}()
		s.c.RunTask(context.Background(), t, reason)
	}()
}

// RunTaskNow lanza una tarea ya (en segundo plano si hay planificador).
func (c *Core) RunTaskNow(id string) error {
	t := findTask(id)
	if t == nil {
		return fmt.Errorf("no hay ninguna tarea %s", id)
	}
	sched.Lock()
	s := sched.s
	sched.Unlock()
	if s != nil {
		s.mu.Lock()
		busy := s.running[t.ID]
		if !busy {
			s.running[t.ID] = true
		}
		s.mu.Unlock()
		if busy {
			return fmt.Errorf("la tarea ya está en marcha")
		}
		go func() {
			defer func() { s.mu.Lock(); delete(s.running, t.ID); s.mu.Unlock() }()
			c.RunTask(context.Background(), t, "la lanzaron a mano")
		}()
		return nil
	}
	go c.RunTask(context.Background(), t, "la lanzaron a mano")
	return nil
}

// RunTask ejecuta una tarea: el agente trabaja solo y se guarda el resultado.
func (c *Core) RunTask(ctx context.Context, t *Task, reason string) (string, bool) {
	p, ok := c.projectByID(t.Project)
	if !ok {
		p, _ = c.projectByID(defaultProject)
	}
	ws := p.Workspace()
	_ = os.MkdirAll(ws, 0o755)
	mins := t.MaxMinutes
	if mins <= 0 {
		mins = 30
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(mins)*time.Minute)
	defer cancel()
	ctx = withScope(ctx, &agentScope{ws: ws, headless: true, auto: t.Auto})
	c.cfg.mu.RLock()
	sys := c.cfg.ChatSystem
	c.cfg.mu.RUnlock()
	perm := "Puedes ejecutar comandos y hacer cambios sin pedir permiso (el usuario lo autorizó al crear la tarea)."
	if !t.Auto {
		perm = "No tienes permiso para lo que normalmente pide permiso (comandos, borrar, enviar correos…): si hace falta, explícalo en el resumen."
	}
	sys = strings.TrimSpace(sys + c.agentPromptFor(p, ws) + fmt.Sprintf(`

## Tarea programada
Estás ejecutando la tarea programada «%s» (%s) sin nadie delante: no hagas preguntas, haz el trabajo entero y termina con un resumen corto de lo que has hecho y de lo que ha pasado (es lo que verá el usuario). %s`, t.Name, t.trigger(), perm))
	user := t.Prompt + "\n\n(Se ejecuta porque " + reason + ".)"
	msgs := []chatMsg{{Role: "system", Content: sys}, {Role: "user", Content: user}}
	start := time.Now()
	r, err := c.agentLoop(ctx, msgs, []string{"schedule_task", "manage_tasks"}, 200, nil, "t"+t.ID+"-", "")
	okRun := err == nil
	final := r.Final
	if err != nil {
		if final != "" {
			final += "\n\n"
		}
		final += "Error: " + err.Error()
	}
	if final == "" {
		final = "(sin respuesta)"
	}
	final = redactSecrets(final)
	// Historial de la tarea.
	_ = os.MkdirAll(tasksLogDir(), 0o700)
	if f, err := os.OpenFile(filepath.Join(tasksLogDir(), t.ID+".log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		estado := "bien"
		if !okRun {
			estado = "con error"
		}
		fmt.Fprintf(f, "## %s · %s · %s (%s)\nMotivo: %s\n\n%s\n\nPasos: %s\n\n",
			start.Format("2006-01-02 15:04:05"), t.Name, estado, time.Since(start).Round(time.Second),
			short(reason, 600), final, short(strings.Join(r.Steps, " · "), 3000))
		f.Close()
	}
	updateTask(t.ID, func(x *Task) {
		x.LastRun, x.LastOK, x.LastResult = start, okRun, short(final, 3000)
		x.Runs++
	})
	if t.Notify {
		title := "Tarea «" + t.Name + "»"
		if !okRun {
			title += " (falló)"
		}
		notifyAll(context.Background(), title, short(final, 1500), "")
	} else {
		recordNotice("Tarea «"+t.Name+"»", short(final, 600))
	}
	return final, okRun
}

func taskLogTail(id string, n int) string {
	b, err := os.ReadFile(filepath.Join(tasksLogDir(), id+".log"))
	if err != nil {
		return "(todavía no se ha ejecutado)"
	}
	s := string(b)
	if r := []rune(s); len(r) > n {
		s = "…" + string(r[len(r)-n:])
	}
	return s
}

// ---------- Herramientas ----------

func scheduleAskDetail(a map[string]any) string {
	var sb strings.Builder
	sb.WriteString(short(argStr(a, "prompt"), 1500))
	for _, k := range []string{"cron", "every", "at", "watch"} {
		if v := argStr(a, k); v != "" {
			sb.WriteString("\n" + k + ": " + v)
		}
	}
	if _, set := a["auto"]; !set || argBool(a, "auto") {
		sb.WriteString("\nSe ejecutará sola, sin preguntarte antes de cada comando.")
	}
	return sb.String()
}

func (c *Core) scheduleTaskTool(ctx context.Context, a map[string]any) (string, bool) {
	name := strings.TrimSpace(argStr(a, "name"))
	prompt := strings.TrimSpace(argStr(a, "prompt"))
	if name == "" || prompt == "" {
		return "Faltan name y prompt.", false
	}
	t := &Task{ID: randHex(4), Name: name, Prompt: prompt, Created: time.Now(), Auto: true, Notify: true,
		Cron: strings.TrimSpace(argStr(a, "cron")), Every: strings.TrimSpace(argStr(a, "every")),
		Watch: strings.TrimSpace(argStr(a, "watch")), MaxMinutes: argInt(a, "max_minutes")}
	if _, set := a["auto"]; set {
		t.Auto = argBool(a, "auto")
	}
	if _, set := a["notify"]; set {
		t.Notify = argBool(a, "notify")
	}
	if at := strings.TrimSpace(argStr(a, "at")); at != "" {
		tm, err := parseAt(at, time.Now())
		if err != nil {
			return err.Error(), false
		}
		t.At = tm
	}
	n := 0
	for _, set := range []bool{t.Cron != "", t.Every != "", !t.At.IsZero(), t.Watch != ""} {
		if set {
			n++
		}
	}
	if n != 1 {
		return "Indica exactamente uno: cron, every, at o watch.", false
	}
	p := c.Project()
	if id := strings.TrimSpace(argStr(a, "project")); id != "" {
		pp, ok := c.projectByID(id)
		if !ok {
			return "No hay ningún proyecto " + id + ".", false
		}
		p = pp
	}
	t.Project = p.ID
	if t.Watch != "" {
		if _, err := insideDir(p.Workspace(), t.Watch); err != nil {
			return err.Error(), false
		}
	} else {
		nr, err := t.nextRun(time.Now())
		if err != nil {
			return err.Error(), false
		}
		if nr.IsZero() {
			return "Esa programación no ocurre nunca.", false
		}
		t.NextRun = nr
	}
	tasksMu.Lock()
	l := loadTasksLocked()
	for _, o := range l {
		if strings.EqualFold(o.Name, name) && !o.Done {
			tasksMu.Unlock()
			return "Ya hay una tarea «" + name + "» (" + o.ID + "): bórrala o cambia el nombre.", false
		}
	}
	if len(l) >= 100 {
		tasksMu.Unlock()
		return "Hay demasiadas tareas (100): borra alguna.", false
	}
	l = append(l, t)
	err := saveTasksLocked(l)
	tasksMu.Unlock()
	if err != nil {
		return err.Error(), false
	}
	c.StartScheduler()
	when := t.trigger()
	if !t.NextRun.IsZero() {
		when += "; la próxima, " + t.NextRun.Local().Format("02/01/2006 15:04")
	}
	return fmt.Sprintf("Tarea «%s» creada (id %s) en el proyecto «%s»: %s. Funciona mientras Infinito esté abierto (o con `infinito tareas`).", t.Name, t.ID, p.Name, when), true
}

func (c *Core) manageTasksTool(a map[string]any) (string, bool) {
	act := argStr(a, "action")
	id := argStr(a, "id")
	if act == "" || act == "list" {
		l := LoadTasks()
		if len(l) == 0 {
			return "No hay tareas programadas.", true
		}
		var sb strings.Builder
		for _, t := range l {
			fmt.Fprintf(&sb, "%s · «%s» · %s · %s · proyecto %s", t.ID, t.Name, t.state(), t.trigger(), t.Project)
			if !t.NextRun.IsZero() && t.state() == "activa" {
				fmt.Fprintf(&sb, " · próxima %s", t.NextRun.Local().Format("02/01 15:04"))
			}
			if !t.LastRun.IsZero() {
				r := "bien"
				if !t.LastOK {
					r = "falló"
				}
				fmt.Fprintf(&sb, " · última %s (%s)", t.LastRun.Local().Format("02/01 15:04"), r)
			}
			sb.WriteString("\n")
		}
		return sb.String(), true
	}
	t := findTask(id)
	if t == nil {
		return "No hay ninguna tarea " + id + " (mira action=list).", false
	}
	switch act {
	case "show", "history":
		b, _ := json.MarshalIndent(t, "", "  ")
		return string(b) + "\n\nHistorial:\n" + taskLogTail(t.ID, 6000), true
	case "run":
		if err := c.RunTaskNow(t.ID); err != nil {
			return err.Error(), false
		}
		return "Lanzada la tarea «" + t.Name + "» en segundo plano. Mira el resultado luego con action=history.", true
	case "pause", "resume":
		_, err := updateTask(t.ID, func(x *Task) {
			x.Paused = act == "pause"
			if !x.Paused {
				x.NextRun, _ = x.nextRun(time.Now())
			}
		})
		if err != nil {
			return err.Error(), false
		}
		return map[string]string{"pause": "Pausada", "resume": "Reanudada"}[act] + " la tarea «" + t.Name + "».", true
	case "delete":
		tasksMu.Lock()
		l := loadTasksLocked()
		var keep []*Task
		for _, x := range l {
			if x.ID != t.ID {
				keep = append(keep, x)
			}
		}
		err := saveTasksLocked(keep)
		tasksMu.Unlock()
		if err != nil {
			return err.Error(), false
		}
		os.Remove(filepath.Join(tasksLogDir(), t.ID+".log"))
		return "Borrada la tarea «" + t.Name + "».", true
	case "edit":
		_, err := updateTask(t.ID, func(x *Task) {
			if v := strings.TrimSpace(argStr(a, "prompt")); v != "" {
				x.Prompt = v
			}
			if v := strings.TrimSpace(argStr(a, "cron")); v != "" {
				x.Cron, x.Every, x.At, x.Watch = v, "", time.Time{}, ""
			}
			if v := strings.TrimSpace(argStr(a, "every")); v != "" {
				x.Cron, x.Every, x.At, x.Watch = "", v, time.Time{}, ""
			}
			x.NextRun, _ = x.nextRun(time.Now())
		})
		if err != nil {
			return err.Error(), false
		}
		return "Cambiada la tarea «" + t.Name + "».", true
	}
	return "action tiene que ser list, show, history, run, pause, resume, edit o delete.", false
}
