package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Instantáneas (1.8.0): antes de que la IA cambie la carpeta del proyecto se
// guarda su estado, y se puede volver atrás con un botón («Deshacer») o con
// la herramienta snapshots. Los archivos se guardan una sola vez por
// contenido (como git), en <proyecto>/.infinito/instantaneas.

const (
	snapKeep      = 40       // instantáneas que se conservan por proyecto
	snapFileMax   = 50 << 20 // archivos más grandes no se guardan (ni se tocan al restaurar)
	snapNewMax    = 600 << 20
	snapFilesMax  = 30000
	snapAutoLabel = "antes de "
)

// Carpetas que no se guardan ni se tocan al restaurar: se pueden regenerar
// (dependencias, cachés) o son muy grandes.
var snapSkipDirs = map[string]bool{
	".infinito": true, ".git": true, "node_modules": true, ".venv": true, "venv": true,
	"__pycache__": true, ".cache": true, ".pytest_cache": true, ".mypy_cache": true,
	".gradle": true, ".next": true, "target": true,
}

type snapFile struct {
	Hash  string `json:"h"`
	Size  int64  `json:"s"`
	Mode  uint32 `json:"m"`
	MTime int64  `json:"t"`
}

// Snapshot es una instantánea de la carpeta del proyecto.
type Snapshot struct {
	ID     string              `json:"id"`
	Time   time.Time           `json:"time"`
	Label  string              `json:"label"`
	Turn   string              `json:"turn,omitempty"` // mensaje del chat en el que se hizo
	Auto   bool                `json:"auto,omitempty"`
	Files  map[string]snapFile `json:"files,omitempty"`
	Dirs   []string            `json:"dirs,omitempty"`
	Count  int                 `json:"count"`
	Bytes  int64               `json:"bytes"`
	Skips  int                 `json:"skipped,omitempty"` // archivos demasiado grandes
	Digest string              `json:"digest"`
}

// SnapshotInfo es lo que ven las interfaces (sin la lista de archivos).
type SnapshotInfo struct {
	ID    string    `json:"id"`
	Time  time.Time `json:"time"`
	Label string    `json:"label"`
	Turn  string    `json:"turn,omitempty"`
	Auto  bool      `json:"auto,omitempty"`
	Count int       `json:"count"`
	Bytes int64     `json:"bytes"`
}

var snapMu sync.Mutex

func snapDir(ws string) string { return filepath.Join(ws, ".infinito", "instantaneas") }

func snapObj(ws, h string) string { return filepath.Join(snapDir(ws), "objetos", h[:2], h[2:]) }

func snapSkip(rel string, d fs.DirEntry) bool {
	return d.IsDir() && snapSkipDirs[d.Name()]
}

// scanWorkspace recorre la carpeta y calcula el hash de cada archivo,
// reutilizando el de la instantánea anterior si no cambió tamaño ni fecha.
func scanWorkspace(ws string, prev *Snapshot) (files map[string]snapFile, dirs []string, skipped int, err error) {
	files = map[string]snapFile{}
	n := 0
	err = filepath.WalkDir(ws, func(p string, d fs.DirEntry, e error) error {
		if e != nil {
			if p == ws {
				return e
			}
			return nil
		}
		if p == ws {
			return nil
		}
		rel := filepath.ToSlash(strings.TrimPrefix(p, ws+string(filepath.Separator)))
		if snapSkip(rel, d) {
			return filepath.SkipDir
		}
		if d.IsDir() {
			dirs = append(dirs, rel)
			return nil
		}
		if !d.Type().IsRegular() {
			return nil // enlaces y dispositivos: no se guardan
		}
		info, e := d.Info()
		if e != nil {
			return nil
		}
		if info.Size() > snapFileMax {
			skipped++
			return nil
		}
		if n++; n > snapFilesMax {
			return fmt.Errorf("la carpeta tiene más de %d archivos: no se puede guardar una instantánea", snapFilesMax)
		}
		f := snapFile{Size: info.Size(), Mode: uint32(info.Mode().Perm()), MTime: info.ModTime().UnixNano()}
		if prev != nil {
			if o, ok := prev.Files[rel]; ok && o.Size == f.Size && o.MTime == f.MTime {
				f.Hash = o.Hash
			}
		}
		if f.Hash == "" {
			h, e := hashFile(p)
			if e != nil {
				return nil
			}
			f.Hash = h
		}
		files[rel] = f
		return nil
	})
	sort.Strings(dirs)
	return
}

func hashFile(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func snapDigest(files map[string]snapFile, dirs []string) string {
	keys := make([]string, 0, len(files))
	for k := range files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := sha256.New()
	for _, k := range keys {
		f := files[k]
		fmt.Fprintf(h, "%s\x00%s\x00%o\n", k, f.Hash, f.Mode)
	}
	for _, d := range dirs {
		fmt.Fprintf(h, "d %s\n", d)
	}
	return hex.EncodeToString(h.Sum(nil))[:24]
}

func loadSnapshot(ws, id string) (*Snapshot, error) {
	if strings.ContainsAny(id, `/\.`) || id == "" {
		return nil, fmt.Errorf("instantánea no válida: %q", id)
	}
	b, err := os.ReadFile(filepath.Join(snapDir(ws), id+".json"))
	if err != nil {
		return nil, fmt.Errorf("no existe la instantánea %s", id)
	}
	var s Snapshot
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// ListSnapshots devuelve las instantáneas, la más reciente primero.
func ListSnapshots(ws string) []SnapshotInfo {
	ents, _ := os.ReadDir(snapDir(ws))
	var out []SnapshotInfo
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(snapDir(ws), e.Name()))
		if err != nil {
			continue
		}
		var s SnapshotInfo
		if json.Unmarshal(b, &s) == nil && s.ID != "" {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out
}

func latestSnapshot(ws string) *Snapshot {
	l := ListSnapshots(ws)
	if len(l) == 0 {
		return nil
	}
	s, _ := loadSnapshot(ws, l[0].ID)
	return s
}

// TakeSnapshot guarda el estado de la carpeta. Si nada cambió desde la última
// instantánea, no crea otra y devuelve la última (created = false).
func TakeSnapshot(ws, label, turn string, auto bool) (*Snapshot, bool, error) {
	snapMu.Lock()
	defer snapMu.Unlock()
	return takeSnapshotLocked(ws, label, turn, auto)
}

func takeSnapshotLocked(ws, label, turn string, auto bool) (*Snapshot, bool, error) {
	if st, err := os.Stat(ws); err != nil || !st.IsDir() {
		return nil, false, fmt.Errorf("no existe la carpeta del proyecto")
	}
	prev := latestSnapshot(ws)
	files, dirs, skipped, err := scanWorkspace(ws, prev)
	if err != nil {
		return nil, false, err
	}
	dg := snapDigest(files, dirs)
	if prev != nil && prev.Digest == dg {
		return prev, false, nil
	}
	var newBytes, total int64
	for _, f := range files {
		total += f.Size
		if _, err := os.Stat(snapObj(ws, f.Hash)); err != nil {
			newBytes += f.Size
		}
	}
	if newBytes > snapNewMax {
		return nil, false, fmt.Errorf("hay %s nuevos en la carpeta: demasiado para una instantánea", humanSize(newBytes))
	}
	for rel, f := range files {
		obj := snapObj(ws, f.Hash)
		if _, err := os.Stat(obj); err == nil {
			continue
		}
		if err := copyFileAtomic(filepath.Join(ws, filepath.FromSlash(rel)), obj, 0o644); err != nil {
			return nil, false, fmt.Errorf("no se pudo guardar %s: %v", rel, err)
		}
	}
	now := time.Now()
	s := &Snapshot{ID: snapshotID(ws, now), Time: now, Label: label, Turn: turn, Auto: auto,
		Files: files, Dirs: dirs, Count: len(files), Bytes: total, Skips: skipped, Digest: dg}
	b, _ := json.Marshal(s)
	if err := os.MkdirAll(snapDir(ws), 0o755); err != nil {
		return nil, false, err
	}
	if err := os.WriteFile(filepath.Join(snapDir(ws), s.ID+".json"), b, 0o644); err != nil {
		return nil, false, err
	}
	pruneSnapshots(ws)
	return s, true, nil
}

// snapshotID da un identificador que ordena por tiempo y no pisa otra
// instantánea: con el reloj de Windows dos instantáneas seguidas pueden caer
// en el mismo microsegundo y la segunda borraba la primera (deshacer volvía
// entonces al estado equivocado).
func snapshotID(ws string, now time.Time) string {
	base := strings.ReplaceAll(now.Format("20060102-150405.000000"), ".", "-")
	id := base
	for n := 1; ; n++ {
		if _, err := os.Stat(filepath.Join(snapDir(ws), id+".json")); err != nil {
			return id
		}
		id = fmt.Sprintf("%s-%03d", base, n)
	}
}

func copyFileAtomic(src, dst string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp-" + randHex(3)
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// pruneSnapshots deja las últimas snapKeep y borra los objetos huérfanos.
func pruneSnapshots(ws string) {
	l := ListSnapshots(ws)
	if len(l) <= snapKeep {
		return
	}
	for _, s := range l[snapKeep:] {
		os.Remove(filepath.Join(snapDir(ws), s.ID+".json"))
	}
	used := map[string]bool{}
	for _, s := range l[:snapKeep] {
		if full, err := loadSnapshot(ws, s.ID); err == nil {
			for _, f := range full.Files {
				used[f.Hash] = true
			}
		}
	}
	root := filepath.Join(snapDir(ws), "objetos")
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		h := filepath.Base(filepath.Dir(p)) + d.Name()
		if !used[h] {
			os.Remove(p)
		}
		return nil
	})
}

// RestoreSnapshot deja la carpeta como estaba en la instantánea. Antes guarda
// el estado actual, así que restaurar también se puede deshacer.
func RestoreSnapshot(ws, id string) (string, error) {
	snapMu.Lock()
	defer snapMu.Unlock()
	s, err := loadSnapshot(ws, id)
	if err != nil {
		return "", err
	}
	before, _, err := takeSnapshotLocked(ws, "antes de volver a «"+short(s.Label, 60)+"»", "", true)
	if err != nil {
		return "", fmt.Errorf("no se pudo guardar el estado actual antes de restaurar: %v", err)
	}
	cur, curDirs, _, err := scanWorkspace(ws, before)
	if err != nil {
		return "", err
	}
	var changed, created, removed int
	// Archivos que no estaban: fuera.
	for rel := range cur {
		if _, ok := s.Files[rel]; !ok {
			if os.Remove(filepath.Join(ws, filepath.FromSlash(rel))) == nil {
				removed++
			}
		}
	}
	// Archivos que estaban: se recuperan si cambiaron.
	for rel, f := range s.Files {
		dst := filepath.Join(ws, filepath.FromSlash(rel))
		if c, ok := cur[rel]; ok && c.Hash == f.Hash {
			if c.Mode != f.Mode {
				_ = os.Chmod(dst, os.FileMode(f.Mode))
			}
			continue
		}
		obj := snapObj(ws, f.Hash)
		// Si había una carpeta donde iba el archivo, se quita.
		if st, err := os.Lstat(dst); err == nil && st.IsDir() {
			if err := os.RemoveAll(dst); err != nil {
				return "", err
			}
		}
		if err := copyFileAtomic(obj, dst, os.FileMode(f.Mode)); err != nil {
			return "", fmt.Errorf("no se pudo recuperar %s: %v", rel, err)
		}
		_ = os.Chmod(dst, os.FileMode(f.Mode))
		if t := f.MTime; t > 0 {
			_ = os.Chtimes(dst, time.Now(), time.Unix(0, t))
		}
		if _, ok := cur[rel]; ok {
			changed++
		} else {
			created++
		}
	}
	// Carpetas: se crean las que faltan y se quitan las nuevas que quedaron vacías.
	keep := map[string]bool{}
	for _, d := range s.Dirs {
		keep[d] = true
		_ = os.MkdirAll(filepath.Join(ws, filepath.FromSlash(d)), 0o755)
	}
	for i := len(curDirs) - 1; i >= 0; i-- {
		if !keep[curDirs[i]] {
			_ = os.Remove(filepath.Join(ws, filepath.FromSlash(curDirs[i]))) // solo si está vacía
		}
	}
	msg := fmt.Sprintf("Carpeta como en «%s» (%s): %d archivos recuperados, %d cambiados de vuelta, %d borrados.",
		s.Label, s.Time.Format("02/01 15:04:05"), created, changed, removed)
	if before != nil {
		msg += " El estado anterior quedó guardado como instantánea " + before.ID + "."
	}
	return msg, nil
}

// SnapshotDiff dice qué ha cambiado desde una instantánea.
func SnapshotDiff(ws, id string) (string, error) {
	s, err := loadSnapshot(ws, id)
	if err != nil {
		return "", err
	}
	cur, _, _, err := scanWorkspace(ws, s)
	if err != nil {
		return "", err
	}
	var add, mod, del []string
	for rel, f := range cur {
		if o, ok := s.Files[rel]; !ok {
			add = append(add, rel)
		} else if o.Hash != f.Hash {
			mod = append(mod, rel)
		}
	}
	for rel := range s.Files {
		if _, ok := cur[rel]; !ok {
			del = append(del, rel)
		}
	}
	sort.Strings(add)
	sort.Strings(mod)
	sort.Strings(del)
	if len(add)+len(mod)+len(del) == 0 {
		return "Nada ha cambiado desde la instantánea " + id + ".", nil
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Cambios desde «%s» (%s):\n", s.Label, s.Time.Format("02/01 15:04:05"))
	list := func(title string, l []string) {
		if len(l) == 0 {
			return
		}
		fmt.Fprintf(&sb, "%s (%d):\n", title, len(l))
		for i, x := range l {
			if i == 60 {
				fmt.Fprintf(&sb, "  … y %d más\n", len(l)-60)
				break
			}
			sb.WriteString("  " + x + "\n")
		}
	}
	list("Nuevos", add)
	list("Cambiados", mod)
	list("Borrados", del)
	return sb.String(), nil
}

// ---------- Integración con el agente ----------

// mutatingTools cambian (o pueden cambiar) la carpeta del proyecto: antes de
// ejecutarlas se guarda una instantánea.
var mutatingTools = map[string]bool{
	"run_command": true, "write_file": true, "edit_file": true, "delete_path": true,
	"copy_path": true, "move_path": true, "download_file": true, "run_code": true,
	"git": true, "archive": true, "create_document": true, "generate_image": true,
	"text_to_speech": true, "generate_video": true, "start_process": true,
}

type turnKey struct{}

func withTurn(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, turnKey{}, id)
}

func turnOf(ctx context.Context) string {
	s, _ := ctx.Value(turnKey{}).(string)
	return s
}

// snapshotBefore guarda una instantánea antes de una herramienta que cambia
// archivos (si algo cambió desde la última). Nunca impide ejecutarla.
func (c *Core) snapshotBefore(ctx context.Context, ws, name string, a map[string]any) {
	if !mutatingTools[name] || !c.snapshotsOn() {
		return
	}
	_, _, _ = TakeSnapshot(ws, snapAutoLabel+toolTitle(name, a), turnOf(ctx), true)
}

func (c *Core) snapshotsOn() bool {
	c.cfg.mu.RLock()
	defer c.cfg.mu.RUnlock()
	return !c.cfg.SnapshotsOff
}

// UndoLastTurn devuelve la carpeta al estado anterior al último mensaje en el
// que la IA cambió algo.
func (c *Core) UndoLastTurn() (string, error) {
	ws := c.Workspace()
	l := ListSnapshots(ws)
	if len(l) == 0 {
		return "", errors.New("todavía no hay instantáneas en este proyecto")
	}
	// Mensaje más reciente con instantáneas: la primera (la más antigua) de ese mensaje.
	turn := ""
	for _, s := range l {
		if s.Turn != "" {
			turn = s.Turn
			break
		}
	}
	target := l[0].ID
	if turn != "" {
		for _, s := range l {
			if s.Turn == turn {
				target = s.ID
			}
		}
	}
	return RestoreSnapshot(ws, target)
}

var snapshotTools = []toolSpec{
	{Name: "snapshots",
		Desc: "Instantáneas de la carpeta del proyecto: antes de cada cambio que haces se guarda su estado automáticamente. action=list las enseña, diff dice qué ha cambiado desde una, create guarda una ahora (con label), restore deja la carpeta como estaba en una (pide permiso; el estado actual también se guarda, así que se puede deshacer). Úsalas si rompes algo.",
		Params: map[string]any{
			"action": str("list, diff, create o restore."),
			"id":     str("Identificador de la instantánea (diff y restore; vacío en diff = la última)."),
			"label":  str("Nombre de la instantánea (create)."),
		}, Req: []string{"action"},
		RiskyFn: func(a map[string]any) bool { return argStr(a, "action") == "restore" }},
}

func init() { agentTools = append(agentTools, snapshotTools...) }

func (c *Core) snapshotsTool(ctx context.Context, ws string, a map[string]any) (string, bool) {
	switch argStr(a, "action") {
	case "list", "":
		l := ListSnapshots(ws)
		if len(l) == 0 {
			return "No hay instantáneas todavía.", true
		}
		var sb strings.Builder
		for i, s := range l {
			if i == 25 {
				fmt.Fprintf(&sb, "… y %d más\n", len(l)-25)
				break
			}
			fmt.Fprintf(&sb, "%s · %s · %s · %d archivos\n", s.ID, s.Time.Format("02/01 15:04:05"), s.Label, s.Count)
		}
		return sb.String(), true
	case "diff":
		id := argStr(a, "id")
		if id == "" {
			l := ListSnapshots(ws)
			if len(l) == 0 {
				return "No hay instantáneas todavía.", false
			}
			id = l[0].ID
		}
		out, err := SnapshotDiff(ws, id)
		if err != nil {
			return err.Error(), false
		}
		return out, true
	case "create":
		label := firstNonEmpty(argStr(a, "label"), "guardada por la IA")
		s, created, err := TakeSnapshot(ws, label, turnOf(ctx), false)
		if err != nil {
			return err.Error(), false
		}
		if !created {
			return "Nada ha cambiado desde la última instantánea (" + s.ID + "): no hace falta otra.", true
		}
		return fmt.Sprintf("Instantánea %s guardada (%d archivos).", s.ID, s.Count), true
	case "restore":
		out, err := RestoreSnapshot(ws, argStr(a, "id"))
		if err != nil {
			return err.Error(), false
		}
		return out, true
	}
	return "Acción desconocida: usa list, diff, create o restore.", false
}
