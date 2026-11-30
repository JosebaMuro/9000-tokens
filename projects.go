package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Gestor de proyectos. Cada proyecto tiene su propia conversación y su propia
// carpeta de trabajo dentro del «PC» de la IA (pcDir). El proyecto «general»
// existe siempre y usa el chat.json de siempre, así no se pierde nada al
// actualizar desde la 1.2.

type Project struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
	// Dir: carpeta de trabajo propia (vacío = pcDir()/ID).
	Dir string `json:"dir,omitempty"`
}

const defaultProject = "general"

// pcDir es el ordenador propio de la IA: una carpeta en tu usuario donde
// cada proyecto tiene su espacio de trabajo. No va en el almacenamiento
// compartido de Android porque allí no se pueden ejecutar programas.
func pcDir() string {
	if d := os.Getenv("INFINITO_PC"); d != "" {
		return d
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, "InfinitoPC")
}

func projectsPath() string { return filepath.Join(configDir(), "projects.json") }

func loadProjects() []Project {
	var l []Project
	if b, err := os.ReadFile(projectsPath()); err == nil {
		_ = json.Unmarshal(b, &l)
	}
	has := false
	for _, p := range l {
		if p.ID == defaultProject {
			has = true
		}
	}
	if !has {
		l = append([]Project{{ID: defaultProject, Name: "General", Created: time.Now(), Updated: time.Now()}}, l...)
	}
	return l
}

func saveProjects(l []Project) error {
	b, _ := json.MarshalIndent(l, "", " ")
	if err := os.MkdirAll(configDir(), 0o700); err != nil {
		return err
	}
	return os.WriteFile(projectsPath(), b, 0o600)
}

// Workspace es la carpeta de trabajo del proyecto.
func (p Project) Workspace() string {
	if p.Dir != "" {
		return p.Dir
	}
	return filepath.Join(pcDir(), p.ID)
}

func (p Project) chatPath() string {
	if p.ID == defaultProject {
		return filepath.Join(configDir(), "chat.json")
	}
	return filepath.Join(configDir(), "projects", p.ID, "chat.json")
}

var slugBad = regexp.MustCompile(`[^a-z0-9]+`)

// slug convierte un nombre en un nombre de carpeta seguro en todos los sistemas.
func slug(name string) string {
	var sb strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(name)) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if r == 'ñ' {
			r = 'n'
		}
		sb.WriteRune(r)
	}
	s := strings.Trim(slugBad.ReplaceAllString(sb.String(), "-"), "-")
	if len(s) > 40 {
		s = strings.Trim(s[:40], "-")
	}
	if s == "" {
		s = "proyecto"
	}
	return s
}

// ProjectInfo es lo que ven la GUI y la TUI.
type ProjectInfo struct {
	Project
	Workspace string `json:"workspace"`
	Messages  int    `json:"messages"`
	Current   bool   `json:"current"`
}

func (c *Core) projectByID(id string) (Project, bool) {
	for _, p := range loadProjects() {
		if p.ID == id {
			return p, true
		}
	}
	return Project{}, false
}

// Project devuelve el proyecto abierto.
func (c *Core) Project() Project {
	c.cfg.mu.RLock()
	id := c.cfg.Project
	c.cfg.mu.RUnlock()
	if p, ok := c.projectByID(id); ok {
		return p
	}
	p, _ := c.projectByID(defaultProject)
	return p
}

// Workspace es la carpeta de trabajo del proyecto abierto (se crea si falta).
func (c *Core) Workspace() string {
	d := c.Project().Workspace()
	_ = os.MkdirAll(d, 0o755)
	return d
}

func (c *Core) Projects() []ProjectInfo {
	cur := c.Project().ID
	var out []ProjectInfo
	for _, p := range loadProjects() {
		n := 0
		if b, err := os.ReadFile(p.chatPath()); err == nil {
			var h []storedMsg
			if json.Unmarshal(b, &h) == nil {
				for _, m := range h {
					if m.Role == "user" {
						n++
					}
				}
			}
		}
		out = append(out, ProjectInfo{Project: p, Workspace: p.Workspace(), Messages: n, Current: p.ID == cur})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ID == defaultProject || out[j].ID == defaultProject {
			return out[i].ID == defaultProject
		}
		return out[i].Updated.After(out[j].Updated)
	})
	return out
}

// CreateProject crea un proyecto con su carpeta y lo abre.
func (c *Core) CreateProject(name string) (Project, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Project{}, fmt.Errorf("ponle un nombre al proyecto")
	}
	if len([]rune(name)) > 60 {
		return Project{}, fmt.Errorf("el nombre es demasiado largo (máximo 60 letras)")
	}
	l := loadProjects()
	for _, p := range l {
		if strings.EqualFold(p.Name, name) {
			return Project{}, fmt.Errorf("ya hay un proyecto llamado %q", p.Name)
		}
	}
	id := slug(name)
	taken := func(id string) bool {
		for _, p := range l {
			if p.ID == id {
				return true
			}
		}
		_, err := os.Stat(filepath.Join(pcDir(), id))
		return err == nil
	}
	base := id
	for i := 2; taken(id); i++ {
		id = fmt.Sprintf("%s-%d", base, i)
	}
	p := Project{ID: id, Name: name, Created: time.Now(), Updated: time.Now()}
	if err := os.MkdirAll(p.Workspace(), 0o755); err != nil {
		return Project{}, fmt.Errorf("no pude crear la carpeta del proyecto: %v", err)
	}
	l = append(l, p)
	if err := saveProjects(l); err != nil {
		return Project{}, err
	}
	return p, c.SwitchProject(id)
}

// SwitchProject abre otro proyecto: cambia la conversación y la carpeta.
func (c *Core) SwitchProject(id string) error {
	p, ok := c.projectByID(id)
	if !ok {
		return fmt.Errorf("no existe el proyecto %q", id)
	}
	if b := c.Busy(); b != "" {
		return fmt.Errorf("espera a que termine: %s", b)
	}
	c.cfg.mu.Lock()
	c.cfg.Project = p.ID
	c.cfg.mu.Unlock()
	_ = c.cfg.Save()
	_ = os.MkdirAll(p.Workspace(), 0o755)
	c.loadHistory()
	return nil
}

func (c *Core) RenameProject(id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("ponle un nombre al proyecto")
	}
	l := loadProjects()
	found := false
	for i := range l {
		if l[i].ID != id && strings.EqualFold(l[i].Name, name) {
			return fmt.Errorf("ya hay un proyecto llamado %q", l[i].Name)
		}
		if l[i].ID == id {
			l[i].Name, l[i].Updated, found = name, time.Now(), true
		}
	}
	if !found {
		return fmt.Errorf("no existe el proyecto %q", id)
	}
	return saveProjects(l)
}

// DeleteProject quita el proyecto y su conversación. Si withFiles es true
// también borra su carpeta de trabajo; si no, la carpeta se queda en el PC.
func (c *Core) DeleteProject(id string, withFiles bool) error {
	if id == defaultProject {
		return fmt.Errorf("el proyecto General no se puede borrar")
	}
	p, ok := c.projectByID(id)
	if !ok {
		return fmt.Errorf("no existe el proyecto %q", id)
	}
	if c.Project().ID == id {
		if err := c.SwitchProject(defaultProject); err != nil {
			return err
		}
	}
	var l []Project
	for _, x := range loadProjects() {
		if x.ID != id {
			l = append(l, x)
		}
	}
	if err := saveProjects(l); err != nil {
		return err
	}
	_ = os.RemoveAll(filepath.Dir(p.chatPath()))
	if withFiles {
		ws := p.Workspace()
		// Solo borramos carpetas que están dentro del PC de la IA.
		if rel, err := filepath.Rel(pcDir(), ws); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			return os.RemoveAll(ws)
		}
	}
	return nil
}

// touchProject marca el proyecto como usado ahora (para ordenarlos).
func (c *Core) touchProject() {
	id := c.Project().ID
	l := loadProjects()
	for i := range l {
		if l[i].ID == id {
			l[i].Updated = time.Now()
		}
	}
	_ = saveProjects(l)
}

// ---------- Archivos del espacio de trabajo (para la GUI y la TUI) ----------

type WSEntry struct {
	Name string    `json:"name"`
	Path string    `json:"path"` // relativa al espacio de trabajo, con /
	Dir  bool      `json:"dir"`
	Size int64     `json:"size"`
	Time time.Time `json:"time"`
	Kind string    `json:"kind"`
}

// WorkspaceList lista una carpeta del espacio de trabajo del proyecto abierto.
func (c *Core) WorkspaceList(rel string) ([]WSEntry, error) {
	p, err := c.wsPath(rel)
	if err != nil {
		return nil, err
	}
	ents, err := os.ReadDir(p)
	if err != nil {
		return nil, err
	}
	root := c.Workspace()
	out := []WSEntry{}
	for _, e := range ents {
		info, err := e.Info()
		if err != nil {
			continue
		}
		full := filepath.Join(p, e.Name())
		r, _ := filepath.Rel(root, full)
		k := ""
		if !e.IsDir() {
			k = fileKind(e.Name())
		}
		out = append(out, WSEntry{Name: e.Name(), Path: filepath.ToSlash(r), Dir: e.IsDir(), Size: info.Size(), Time: info.ModTime(), Kind: k})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// wsPath resuelve una ruta dentro del espacio de trabajo y no deja salir de él.
func (c *Core) wsPath(rel string) (string, error) {
	return insideDir(c.Workspace(), rel)
}

func insideDir(root, rel string) (string, error) {
	rel = strings.TrimSpace(rel)
	if rel == "" || rel == "." || rel == "/" || rel == "~" {
		return root, nil
	}
	var p string
	if filepath.IsAbs(rel) || (len(rel) > 0 && (rel[0] == '/' || rel[0] == '\\')) {
		p = filepath.Clean(rel)
	} else {
		p = filepath.Join(root, filepath.FromSlash(rel))
	}
	r, err := filepath.Rel(root, p)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("la ruta %q está fuera de la carpeta del proyecto (%s)", rel, root)
	}
	// Tampoco dejamos salir con enlaces simbólicos.
	if real, err := filepath.EvalSymlinks(p); err == nil {
		rr, _ := filepath.EvalSymlinks(root)
		if rr == "" {
			rr = root
		}
		if r2, err := filepath.Rel(rr, real); err != nil || r2 == ".." || strings.HasPrefix(r2, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("la ruta %q apunta fuera de la carpeta del proyecto", rel)
		}
	}
	return p, nil
}
