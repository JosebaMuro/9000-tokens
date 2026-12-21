package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// IA local (1.16.0): modelos que funcionan en el propio equipo, sin internet,
// para alternar con FreeLLMAPI.
//
//   - Chat: llama.cpp (llama-server) con un modelo GGUF pequeño (Qwen2.5).
//   - Imágenes (candidatas y poses de los avatares): stable-diffusion.cpp
//     (sd-server) con SD-Turbo, que hace una imagen en 1 paso.
//
// Los dos motores hablan la API de OpenAI, así que Infinito los usa igual que
// a FreeLLMAPI: solo cambia la dirección. Los programas vienen en el paquete
// (<datos>/runtime/ia-local/bin, scripts/build-ia-local.sh); los modelos pesan
// demasiado para meterlos en el binario y se descargan la primera vez, con su
// SHA-256 comprobado. También se puede usar un servidor local propio que hable
// la API de OpenAI (Ollama, LM Studio, LocalAI…) poniendo su dirección.

type localModel struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"` // "chat" o "imagen"
	Name    string   `json:"name"`
	Note    string   `json:"note"`
	File    string   `json:"file"`
	URL     string   `json:"-"`
	SHA256  string   `json:"-"`
	Size    int64    `json:"size"`
	License string   `json:"license"`
	Args    []string `json:"-"` // argumentos extra del servidor
	// With: piezas que van con el modelo y se descargan con él (flag → id).
	With map[string]string `json:"-"`
}

const hfBase = "https://huggingface.co"

var localModels = []localModel{
	{ID: "qwen2.5-1.5b", Kind: "chat", Name: "Qwen2.5 1.5B", Note: "Equilibrado: responde bien en español y sabe usar herramientas. Unos 2 GB de memoria.",
		File: "qwen2.5-1.5b-instruct-q4_k_m.gguf", Size: 1117320736, License: "Apache-2.0",
		URL:    hfBase + "/Qwen/Qwen2.5-1.5B-Instruct-GGUF/resolve/91cad51170dc346986eccefdc2dd33a9da36ead9/qwen2.5-1.5b-instruct-q4_k_m.gguf",
		SHA256: "6a1a2eb6d15622bf3c96857206351ba97e1af16c30d7a74ee38970e434e9407e"},
	{ID: "qwen2.5-0.5b", Kind: "chat", Name: "Qwen2.5 0.5B", Note: "El más ligero: para móviles y equipos con poca memoria (menos de 1 GB).",
		File: "qwen2.5-0.5b-instruct-q4_k_m.gguf", Size: 491400032, License: "Apache-2.0",
		URL:    hfBase + "/Qwen/Qwen2.5-0.5B-Instruct-GGUF/resolve/9217f5db79a29953eb74d5343926648285ec7e67/qwen2.5-0.5b-instruct-q4_k_m.gguf",
		SHA256: "74a4da8c9fdbcd15bd1f6d01d621410d31c6fc00986f5eb687824e7b93d7a9db"},
	{ID: "sd-turbo", Kind: "imagen", Name: "SD-Turbo", Note: "Imágenes de 512×512 en un solo paso; también rehace una imagen de referencia. Unos 3 GB de memoria.",
		File: "sd_turbo-f16-q8_0.gguf", Size: 2023745376, License: "Stability AI Community License (gratis para uso personal y empresas de menos de 1 M$ al año)",
		URL:    hfBase + "/Green-Sky/SD-Turbo-GGUF/resolve/19a31586d02d64a73b4419bc193b3ecfaf38e1f0/sd_turbo-f16-q8_0.gguf",
		SHA256: "d50be7655f0a554cf8041c145d88b210bd5f3c545423119dee62ae08cae51580",
		// --seed -1: semilla nueva en cada petición; con la fija las cuatro
		// opciones salían casi iguales.
		Args: []string{"--steps", "1", "--cfg-scale", "1.0", "--strength", "0.6", "--sampling-method", "euler_a", "--seed", "-1"},
		// TAESD: decodifica la imagen en ~4 s en vez de ~40 s en la CPU, con
		// una calidad casi igual (medido en el PC de pruebas: 54 s → 15 s).
		With: map[string]string{"--taesd": "taesd"}},
	{ID: "taesd", Kind: "pieza", Name: "TAESD (decodificador rápido)", File: "taesd.safetensors", Size: 9793292, License: "MIT",
		URL:    hfBase + "/madebyollin/taesd/resolve/614f76814bbe30edbe2e627ace1c2234c81a2c0e/diffusion_pytorch_model.safetensors",
		SHA256: "db169d69145ec4ff064e49d99c95fa05d3eb04ee453de35824a6d0f325513549"},
}

func findLocalModel(id string) *localModel {
	for i := range localModels {
		if localModels[i].ID == id {
			return &localModels[i]
		}
	}
	return nil
}

// defaultLocalModel: pensando en el uso, en el móvil (APK o Termux) el modelo
// de chat más ligero; en el PC, el equilibrado.
func defaultLocalModel(kind string) string {
	if kind == "chat" && (os.Getenv("INFINITO_ANDROID_APP") != "" || isTermuxRuntime() || runtime.GOOS == "android") {
		return "qwen2.5-0.5b"
	}
	for _, m := range localModels {
		if m.Kind == kind {
			return m.ID
		}
	}
	return ""
}

func iaLocalDir() string      { return filepath.Join(dataDir(), "runtime", "ia-local") }
func iaLocalModelDir() string { return filepath.Join(configDir(), "ia-local", "modelos") }

func (m *localModel) path() string { return filepath.Join(iaLocalModelDir(), m.File) }

// installed: el modelo (y lo que va con él) está descargado entero.
func (m *localModel) installed() bool {
	if fileSize(m.path()) != m.Size {
		return false
	}
	for _, id := range m.With {
		if w := findLocalModel(id); w == nil || !w.installed() {
			return false
		}
	}
	return true
}

// totalSize: lo que ocupa con sus piezas.
func (m *localModel) totalSize() int64 {
	n := m.Size
	for _, id := range m.With {
		if w := findLocalModel(id); w != nil {
			n += w.Size
		}
	}
	return n
}

// iaLocalBin busca un motor en el paquete y, si no, en el PATH.
func iaLocalBin(name string) string {
	if p := filepath.Join(iaLocalDir(), "bin", exeName(name)); isFile(p) {
		return p
	}
	if os.Getenv("INFINITO_ANDROID_APP") != "" {
		return ""
	}
	return which(name)
}

func engineFor(kind string) string {
	if kind == "imagen" {
		return "sd-server"
	}
	return "llama-server"
}

func iaLocalEnv() []string {
	var out []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(e), "LD_LIBRARY_PATH=") {
			out = append(out, e)
		}
	}
	if runtime.GOOS == "windows" {
		return out
	}
	libs := []string{filepath.Join(iaLocalDir(), "lib")}
	if isTermuxRuntime() {
		libs = append(libs, filepath.Join(termuxUsr(), "lib"))
	}
	if p := os.Getenv("LD_LIBRARY_PATH"); p != "" {
		libs = append(libs, p)
	}
	return append(out, "LD_LIBRARY_PATH="+strings.Join(libs, ":"))
}

// ---------- Ajustes ----------

// IA: "" o "freellmapi" = FreeLLMAPI; "local" = modelos del equipo.
func (c *Core) iaMotor(kind string) string {
	c.cfg.mu.RLock()
	defer c.cfg.mu.RUnlock()
	v := c.cfg.IAChat
	if kind == "imagen" {
		v = c.cfg.IAImage
	}
	if v == "local" {
		return "local"
	}
	return "freellmapi"
}

func (c *Core) localModelID(kind string) string {
	c.cfg.mu.RLock()
	id := c.cfg.IALocalChatModel
	if kind == "imagen" {
		id = c.cfg.IALocalImageModel
	}
	c.cfg.mu.RUnlock()
	if m := findLocalModel(id); m != nil && m.Kind == kind {
		return id
	}
	// Sin elegir: el predeterminado, o el que ya esté descargado.
	def := defaultLocalModel(kind)
	if m := findLocalModel(def); m != nil && !m.installed() {
		for _, o := range localModels {
			if o.Kind == kind && o.installed() {
				return o.ID
			}
		}
	}
	return def
}

func (c *Core) ownServer() (url, model string) {
	c.cfg.mu.RLock()
	defer c.cfg.mu.RUnlock()
	return strings.TrimRight(strings.TrimSpace(c.cfg.IALocalURL), "/"), strings.TrimSpace(c.cfg.IALocalURLModel)
}

// IALocalSettings: lo que cambia la GUI o la TUI (campos vacíos = sin cambio,
// salvo URL, que se puede borrar con Clear).
type IALocalSettings struct {
	Chat       *string `json:"chat,omitempty"`   // "freellmapi" | "local"
	Imagen     *string `json:"imagen,omitempty"` // "freellmapi" | "local"
	ChatModel  *string `json:"chat_model,omitempty"`
	ImageModel *string `json:"image_model,omitempty"`
	URL        *string `json:"url,omitempty"`
	URLModel   *string `json:"url_model,omitempty"`
}

func normMotor(s string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "freellmapi", "free", "nube":
		return "", nil
	case "local", "equipo":
		return "local", nil
	}
	return "", fmt.Errorf("motor desconocido %q: usa «local» o «freellmapi»", s)
}

func (c *Core) SetIALocal(s IALocalSettings) error {
	c.cfg.mu.Lock()
	defer func() { c.cfg.mu.Unlock(); _ = c.cfg.Save() }()
	if s.Chat != nil {
		v, err := normMotor(*s.Chat)
		if err != nil {
			return err
		}
		c.cfg.IAChat = v
	}
	if s.Imagen != nil {
		v, err := normMotor(*s.Imagen)
		if err != nil {
			return err
		}
		c.cfg.IAImage = v
	}
	if s.ChatModel != nil {
		if m := findLocalModel(*s.ChatModel); m == nil || m.Kind != "chat" {
			return fmt.Errorf("modelo de chat desconocido: %s", *s.ChatModel)
		}
		c.cfg.IALocalChatModel = *s.ChatModel
	}
	if s.ImageModel != nil {
		if m := findLocalModel(*s.ImageModel); m == nil || m.Kind != "imagen" {
			return fmt.Errorf("modelo de imagen desconocido: %s", *s.ImageModel)
		}
		c.cfg.IALocalImageModel = *s.ImageModel
	}
	if s.URL != nil {
		u := strings.TrimSpace(*s.URL)
		if u != "" && !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
			return errors.New("la dirección del servidor propio empieza por http:// o https://")
		}
		c.cfg.IALocalURL = u
	}
	if s.URLModel != nil {
		c.cfg.IALocalURLModel = strings.TrimSpace(*s.URLModel)
	}
	return nil
}

// IALocalInfo: estado para la interfaz.
type IALocalInfo struct {
	Chat       string             `json:"chat"`
	Imagen     string             `json:"imagen"`
	ChatModel  string             `json:"chat_model"`
	ImageModel string             `json:"image_model"`
	URL        string             `json:"url"`
	URLModel   string             `json:"url_model"`
	Engines    map[string]bool    `json:"engines"` // llama-server / sd-server disponibles
	Models     []localModelStatus `json:"models"`
	Dir        string             `json:"dir"`
}

type localModelStatus struct {
	localModel
	Installed bool   `json:"installed"`
	Done      int64  `json:"done"`
	Running   bool   `json:"downloading"`
	Error     string `json:"error,omitempty"`
}

func (c *Core) IALocalInfo() IALocalInfo {
	url, um := c.ownServer()
	in := IALocalInfo{Chat: c.iaMotor("chat"), Imagen: c.iaMotor("imagen"), ChatModel: c.localModelID("chat"), ImageModel: c.localModelID("imagen"),
		URL: url, URLModel: um, Dir: iaLocalModelDir(),
		Engines: map[string]bool{"llama-server": iaLocalBin("llama-server") != "", "sd-server": iaLocalBin("sd-server") != ""}}
	for _, m := range localModels {
		if m.Kind == "pieza" {
			continue
		}
		st := localModelStatus{localModel: m, Installed: m.installed()}
		st.Size = m.totalSize()
		if d := downloads.get(m.ID); d != nil {
			st.Done, st.Running, st.Error = d.done, d.running, d.err
		}
		in.Models = append(in.Models, st)
	}
	return in
}

func (in IALocalInfo) String() string {
	var b strings.Builder
	name := func(v string) string {
		if v == "local" {
			return "IA local (en este equipo)"
		}
		return "FreeLLMAPI"
	}
	fmt.Fprintf(&b, "Chat: %s · Imágenes: %s\n", name(in.Chat), name(in.Imagen))
	if in.URL != "" {
		fmt.Fprintf(&b, "Servidor local propio: %s (modelo %s)\n", in.URL, orDash(in.URLModel))
	}
	for _, m := range in.Models {
		st := "sin descargar"
		switch {
		case m.Installed:
			st = "descargado"
		case m.Running:
			st = fmt.Sprintf("descargando %d%%", pct(m.Done, m.Size))
		case m.Error != "":
			st = "falló: " + m.Error
		}
		sel := " "
		if m.ID == in.ChatModel || m.ID == in.ImageModel {
			sel = "•"
		}
		fmt.Fprintf(&b, " %s %-13s %-7s %5.1f GB  %s\n", sel, m.ID, m.Kind, float64(m.totalSize())/1e9, st)
	}
	for _, e := range []string{"llama-server", "sd-server"} {
		if !in.Engines[e] {
			fmt.Fprintf(&b, "Falta el motor %s en esta versión (usa la versión completa o un servidor propio).\n", e)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func pct(done, total int64) int {
	if total <= 0 {
		return 0
	}
	return int(done * 100 / total)
}

// ---------- Descargas de modelos ----------

type dlState struct {
	done    int64
	running bool
	err     string
	cancel  context.CancelFunc
}

type dlTable struct {
	mu sync.Mutex
	m  map[string]*dlState
}

var downloads = &dlTable{m: map[string]*dlState{}}

func (t *dlTable) get(id string) *dlState {
	t.mu.Lock()
	defer t.mu.Unlock()
	if d := t.m[id]; d != nil {
		cp := *d
		return &cp
	}
	return nil
}

// downloadURL se puede cambiar en las pruebas.
var downloadURL = func(m *localModel) string { return m.URL }

// DownloadLocalModel empieza (en segundo plano) la descarga de un modelo.
func DownloadLocalModel(id string) error {
	m := findLocalModel(id)
	if m == nil {
		return fmt.Errorf("modelo desconocido: %s", id)
	}
	if m.installed() {
		return nil
	}
	downloads.mu.Lock()
	if d := downloads.m[id]; d != nil && d.running {
		downloads.mu.Unlock()
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	d := &dlState{running: true, cancel: cancel}
	downloads.m[id] = d
	downloads.mu.Unlock()
	go func() {
		var base int64
		var err error
		var parts []*localModel
		for _, id := range m.With {
			if w := findLocalModel(id); w != nil && !w.installed() {
				parts = append(parts, w)
			}
		}
		parts = append(parts, m)
		for _, p := range parts {
			if fileSize(p.path()) == p.Size {
				base += p.Size
				continue
			}
			b := base
			err = fetchModel(ctx, p, func(n int64) {
				downloads.mu.Lock()
				d.done = b + n
				downloads.mu.Unlock()
			})
			if err != nil {
				break
			}
			base += p.Size
		}
		downloads.mu.Lock()
		d.running = false
		if err != nil {
			d.err = err.Error()
			if ctx.Err() != nil {
				d.err = "cancelada"
			}
		}
		downloads.mu.Unlock()
	}()
	return nil
}

func CancelLocalDownload(id string) {
	downloads.mu.Lock()
	defer downloads.mu.Unlock()
	if d := downloads.m[id]; d != nil && d.cancel != nil {
		d.cancel()
	}
}

func DeleteLocalModel(id string) error {
	m := findLocalModel(id)
	if m == nil {
		return fmt.Errorf("modelo desconocido: %s", id)
	}
	CancelLocalDownload(id)
	stopLocalServer(m.Kind)
	_ = os.Remove(m.path() + ".part")
	if err := os.Remove(m.path()); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// fetchModel descarga el modelo (sigue donde lo dejó si hay un .part) y
// comprueba su SHA-256 antes de darlo por bueno.
func fetchModel(ctx context.Context, m *localModel, progress func(int64)) error {
	if err := os.MkdirAll(iaLocalModelDir(), 0o755); err != nil {
		return err
	}
	if free := diskFree(iaLocalModelDir()); free > 0 && free < m.Size+50<<20 {
		return fmt.Errorf("no hay espacio: hacen falta %.1f GB libres", float64(m.Size)/1e9)
	}
	part := m.path() + ".part"
	var have int64
	if st, err := os.Stat(part); err == nil && st.Size() < m.Size {
		have = st.Size()
	} else {
		_ = os.Remove(part)
	}
	for try := 0; ; try++ {
		n, err := fetchRange(ctx, downloadURL(m), part, have, progress)
		have = n
		if err == nil {
			break
		}
		if ctx.Err() != nil || try >= 4 {
			return err
		}
		select {
		case <-time.After(time.Duration(try+1) * 3 * time.Second):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if have != m.Size {
		_ = os.Remove(part)
		return fmt.Errorf("tamaño distinto (%d de %d bytes)", have, m.Size)
	}
	sum, err := fileSHA256(part)
	if err != nil {
		return err
	}
	if sum != m.SHA256 {
		_ = os.Remove(part)
		return errors.New("la descarga está dañada (SHA-256 distinto); vuelve a intentarlo")
	}
	return os.Rename(part, m.path())
}

func fetchRange(ctx context.Context, url, part string, have int64, progress func(int64)) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return have, err
	}
	if have > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(have, 10)+"-")
	}
	resp, err := httpc.Do(req)
	if err != nil {
		return have, err
	}
	defer resp.Body.Close()
	flag := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	switch resp.StatusCode {
	case http.StatusPartialContent:
	case http.StatusOK:
		have = 0
		flag = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	default:
		return have, fmt.Errorf("HTTP %d al descargar", resp.StatusCode)
	}
	f, err := os.OpenFile(part, flag, 0o644)
	if err != nil {
		return have, err
	}
	defer f.Close()
	buf := make([]byte, 1<<20)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := f.Write(buf[:n]); err != nil {
				return have, err
			}
			have += int64(n)
			progress(have)
		}
		if rerr == io.EOF {
			return have, nil
		}
		if rerr != nil {
			return have, rerr
		}
	}
}

func fileSHA256(p string) (string, error) {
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

// ---------- Servidores locales ----------

type localServer struct {
	mu    sync.Mutex
	cmd   *exec.Cmd
	model string
	base  string
	done  chan struct{}
	log   *tailBuffer
}

var localServers = map[string]*localServer{"chat": {}, "imagen": {}}

func freeLocalPort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// ensureLocalServer arranca (si hace falta) el motor local de un tipo con su
// modelo y espera a que responda. Devuelve la base /v1.
func ensureLocalServer(ctx context.Context, kind, modelID string, say func(string)) (string, error) {
	m := findLocalModel(modelID)
	if m == nil || m.Kind != kind {
		return "", fmt.Errorf("modelo local desconocido: %s", modelID)
	}
	if !m.installed() {
		return "", fmt.Errorf("el modelo %s no está descargado: descárgalo en Ajustes → IA local (%.1f GB)", m.Name, float64(m.totalSize())/1e9)
	}
	eng := engineFor(kind)
	bin := iaLocalBin(eng)
	if bin == "" {
		return "", fmt.Errorf("esta versión no trae el motor %s: usa la versión completa o pon un servidor local propio", eng)
	}
	s := localServers[kind]
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cmd != nil && s.model == modelID {
		select {
		case <-s.done:
		default:
			if err := waitLocal(ctx, s, 3*time.Second); err == nil {
				return s.base, nil
			}
		}
	}
	s.stopLocked()
	port, err := freeLocalPort()
	if err != nil {
		return "", err
	}
	var args []string
	if kind == "imagen" {
		args = []string{"-m", m.path(), "--listen-ip", "127.0.0.1", "--listen-port", strconv.Itoa(port), "-t", vozThreads()}
	} else {
		args = []string{"-m", m.path(), "--host", "127.0.0.1", "--port", strconv.Itoa(port), "-t", vozThreads(), "-c", "8192", "--jinja", "--no-webui"}
	}
	args = append(args, m.Args...)
	for flag, id := range m.With {
		if w := findLocalModel(id); w != nil {
			args = append(args, flag, w.path())
		}
	}
	if say != nil {
		say("Arrancando la IA local (" + m.Name + ")…")
	}
	cmd := exec.Command(bin, args...)
	cmd.Env = iaLocalEnv()
	s.log = &tailBuffer{max: 8 << 10}
	cmd.Stdout, cmd.Stderr = s.log, s.log
	procGroup(cmd)
	hideConsole(cmd)
	if err := cmd.Start(); err != nil {
		return "", err
	}
	s.cmd, s.model, s.base, s.done = cmd, modelID, fmt.Sprintf("http://127.0.0.1:%d/v1", port), make(chan struct{})
	done := s.done
	go func() { _ = cmd.Wait(); close(done) }()
	// Cargar el modelo tarda (más en el móvil): hasta 5 minutos.
	if err := waitLocal(ctx, s, 5*time.Minute); err != nil {
		msg := lastLines(s.log.String(), 4)
		s.stopLocked()
		if msg != "" {
			return "", fmt.Errorf("la IA local no arrancó: %v\n%s", err, msg)
		}
		return "", fmt.Errorf("la IA local no arrancó: %v", err)
	}
	return s.base, nil
}

func waitLocal(ctx context.Context, s *localServer, max time.Duration) error {
	deadline := time.Now().Add(max)
	for {
		cx, cancel := context.WithTimeout(ctx, 3*time.Second)
		req, _ := http.NewRequestWithContext(cx, "GET", s.base+"/models", nil)
		resp, err := httpc.Do(req)
		cancel()
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 {
				return nil
			}
		}
		select {
		case <-s.done:
			return errors.New("el motor se cerró")
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			return errors.New("no responde")
		}
	}
}

func (s *localServer) stopLocked() {
	if s.cmd != nil && s.cmd.Process != nil {
		killTree(s.cmd)
		select {
		case <-s.done:
		case <-time.After(5 * time.Second):
		}
	}
	s.cmd, s.model, s.base = nil, "", ""
}

func stopLocalServer(kind string) {
	if s := localServers[kind]; s != nil {
		s.mu.Lock()
		s.stopLocked()
		s.mu.Unlock()
	}
}

// stopLocalAI cierra los motores locales (al salir de Infinito).
func stopLocalAI() {
	for k := range localServers {
		stopLocalServer(k)
	}
}

type tailBuffer struct {
	mu  sync.Mutex
	b   []byte
	max int
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if len(t.b) > t.max {
		t.b = t.b[len(t.b)-t.max:]
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.b)
}

// ---------- Elegir motor ----------

// aiBackend: a quién se le pide una respuesta o una imagen.
type aiBackend struct {
	Base, Key, Model string
	Via              string // texto para la interfaz
	Local            bool
	Edits            bool // imágenes con referencia por /images/edits (API de OpenAI)
}

// backend da el motor para chat ("chat") o imágenes ("imagen") según los
// ajustes, arrancando lo que haga falta.
func (c *Core) backend(ctx context.Context, kind string, say func(string)) (aiBackend, error) {
	if c.iaMotor(kind) != "local" {
		if kind == "imagen" {
			if err := c.ensureFreeLLMAPI(ctx, say); err != nil {
				return aiBackend{}, err
			}
		}
		base, key := c.endpoint()
		return aiBackend{Base: base, Key: key, Via: "FreeLLMAPI"}, nil
	}
	if url, mdl := c.ownServer(); url != "" {
		return aiBackend{Base: v1(url), Model: mdl, Via: "IA local · " + orDash(mdl), Local: true, Edits: true}, nil
	}
	id := c.localModelID(kind)
	base, err := ensureLocalServer(ctx, kind, id, say)
	if err != nil {
		return aiBackend{}, err
	}
	name := id
	if m := findLocalModel(id); m != nil {
		name = m.Name
	}
	return aiBackend{Base: base, Model: id, Via: "IA local · " + name, Local: true, Edits: true}, nil
}

// ---------- Imágenes ----------

// aiImage pide una imagen al motor elegido: con referencia (ref) la rehace a
// partir de ella; sin referencia la crea desde el texto. El texto se pasa tal
// cual, sin reescribirlo.
func (c *Core) aiImage(ctx context.Context, ref []byte, prompt string, say func(string)) ([]byte, error) {
	be, err := c.backend(ctx, "imagen", say)
	if err != nil {
		return nil, err
	}
	if len(ref) > 3<<20 {
		if im, err := decodeImage(ref); err == nil {
			ref, _ = pngBytes(squareBase(im, 768))
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	var req *http.Request
	if len(ref) > 0 && be.Edits {
		// Los motores locales trabajan a 512×512: la referencia va ya cuadrada.
		if im, err := decodeImage(ref); err == nil {
			ref, _ = pngBytes(squareBase(im, 512))
		}
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		_ = mw.WriteField("prompt", prompt)
		_ = mw.WriteField("n", "1")
		_ = mw.WriteField("response_format", "b64_json")
		if be.Model != "" {
			_ = mw.WriteField("model", be.Model)
		}
		fw, _ := mw.CreateFormFile("image", "referencia.png")
		_, _ = fw.Write(ref)
		_ = mw.Close()
		req, _ = http.NewRequestWithContext(ctx, "POST", be.Base+"/images/edits", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
	} else {
		in := map[string]any{"prompt": prompt, "n": 1, "response_format": "b64_json"}
		if be.Model != "" {
			in["model"] = be.Model
		}
		if be.Local {
			in["size"] = "512x512"
		}
		if len(ref) > 0 {
			in["image"] = "data:" + http.DetectContentType(ref) + ";base64," + base64.StdEncoding.EncodeToString(ref)
		}
		js, _ := json.Marshal(in)
		req, _ = http.NewRequestWithContext(ctx, "POST", be.Base+"/images/generations", bytes.NewReader(js))
		req.Header.Set("Content-Type", "application/json")
	}
	if be.Key != "" {
		req.Header.Set("Authorization", "Bearer "+be.Key)
	}
	resp, err := httpc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		return nil, apiError(resp.StatusCode, data)
	}
	var r struct {
		Data []struct {
			URL     string `json:"url"`
			B64JSON string `json:"b64_json"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &r); err != nil || len(r.Data) == 0 {
		return nil, fmt.Errorf("respuesta no válida: %s", short(string(data), 200))
	}
	b, _, err := fetchImage(ctx, r.Data[0].URL, r.Data[0].B64JSON)
	return b, err
}
