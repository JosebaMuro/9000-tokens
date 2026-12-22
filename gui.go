package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Interfaz gráfica: una app web local (estilo app Android moderna) que sirve
// el propio binario. En el PC se abre en el navegador; en el APK, a pantalla
// completa dentro de la app. Comparte la conversación con la TUI.

//go:embed gui/index.html gui/avatares-icono.png
var guiFS embed.FS

type GUIServer struct {
	cfg   *Config
	core  *Core
	token string
	// viewKey abre /app/vista/ (visor.go): solo lectura de archivos.
	viewKey string
	srv     *http.Server
	// Editor: solo el editor de avatares («infinito avatares», APK de avatares).
	Editor bool
	// Port: puerto propio (0 = el de la configuración).
	Port int
}

func (g *GUIServer) port() int {
	if g.Port > 0 {
		return g.Port
	}
	return g.cfg.GUIPort
}

func NewGUIServer(cfg *Config, core *Core) *GUIServer {
	tok := os.Getenv("INFINITO_GUI_TOKEN")
	if tok == "" {
		tok = randHex(16)
	}
	return &GUIServer{cfg: cfg, core: core, token: tok, viewKey: randHex(16)}
}

// Start escucha en 127.0.0.1 y devuelve la URL que hay que abrir.
func (g *GUIServer) Start() (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:"+itoa(g.port()))
	if err != nil {
		return "", err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, "/app/", http.StatusFound)
	})
	mux.HandleFunc("/app/avatares-icono.png", func(w http.ResponseWriter, r *http.Request) {
		b, _ := guiFS.ReadFile("gui/avatares-icono.png")
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "max-age=86400")
		w.Write(b)
	})
	mux.HandleFunc("/app/", g.index)
	mux.HandleFunc("/app/files/", g.auth(g.serveFile))
	mux.HandleFunc("/app/ws/", g.auth(g.serveWS))
	mux.HandleFunc("/app/vista/", g.serveView)
	mux.HandleFunc("/app/api/view", g.auth(g.viewAPI))
	mux.HandleFunc("/app/api/computer", g.auth(g.computerAPI))
	mux.HandleFunc("/app/api/", g.auth(g.api))
	mux.HandleFunc("/app/avatars/", g.auth(g.serveAvatar))
	mux.HandleFunc("/app/avatar-body/", g.auth(g.serveAvatarBody))
	mux.HandleFunc("/app/upload/avatar", g.auth(g.uploadAvatar))
	mux.HandleFunc("/app/avatar-cand/", g.auth(g.serveCandidate))
	mux.HandleFunc("/app/voz/escuchar", g.auth(g.listen))
	g.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = g.srv.Serve(ln) }()
	u := "http://127.0.0.1:" + itoa(g.port()) + "/app/#t=" + g.token
	if g.Editor {
		u += "&editor=1"
	}
	return u, nil
}

func (g *GUIServer) Stop() {
	if g.srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = g.srv.Shutdown(ctx)
	}
}

func localHost(h string) bool {
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return h == "127.0.0.1" || h == "localhost" || h == "::1" || h == "[::1]"
}

func (g *GUIServer) index(w http.ResponseWriter, r *http.Request) {
	if !localHost(r.Host) {
		http.Error(w, "solo local", http.StatusForbidden)
		return
	}
	b, _ := guiFS.ReadFile("gui/index.html")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; media-src 'self' blob:; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'")
	_, _ = w.Write(b)
}

func (g *GUIServer) auth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		t := r.Header.Get("X-Token")
		if t == "" {
			t = r.URL.Query().Get("t")
		}
		if !localHost(r.Host) || t != g.token {
			http.Error(w, "no autorizado", http.StatusUnauthorized)
			return
		}
		h(w, r)
	}
}

func (g *GUIServer) serveFile(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/app/files/")
	p, err := FilePath(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if r.URL.Query().Get("dl") == "1" {
		w.Header().Set("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(name, `"`, "")+`"`)
	}
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, p)
}

// serveWS sirve un archivo de la carpeta del proyecto abierto.
func (g *GUIServer) serveWS(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/app/ws/")
	p, err := g.core.wsPath(rel)
	if err != nil || rel == "" {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(p)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		http.NotFound(w, r)
		return
	}
	if r.URL.Query().Get("dl") == "1" {
		w.Header().Set("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(filepath.Base(p), `"`, "")+`"`)
	}
	// Nunca se interpreta como página: podría ser HTML creado por la IA.
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	if k := fileKind(p); k == "text" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	}
	// ServeContent y no ServeFile: ServeFile redirige los index.html.
	http.ServeContent(w, r, st.Name(), st.ModTime(), f)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error(), "hint": errHint(err.Error())})
}

type settingsJSON struct {
	StartMode string `json:"start_mode"`
	Autostart bool   `json:"autostart"`
	URL       string `json:"url"`
	APIKey    string `json:"api_key"`
	Model     string `json:"model"`
	System    string `json:"system"`
	GUIPort   int    `json:"gui_port"`
	Agent     bool   `json:"agent"`
	AgentAuto bool   `json:"agent_auto"`
}

func (g *GUIServer) api(w http.ResponseWriter, r *http.Request) {
	what := strings.TrimPrefix(r.URL.Path, "/app/api/")
	var in struct {
		Text   string           `json:"text"`
		Kind   string           `json:"kind"`
		Prompt string           `json:"prompt"`
		Idx    *int             `json:"idx"`
		Name   string           `json:"name"`
		Model  string           `json:"model"`
		Level  string           `json:"level"`
		What   string           `json:"what"`
		Set    *settingsJSON    `json:"settings"`
		ID     string           `json:"id"`
		Answer string           `json:"answer"`
		Files  bool             `json:"files"`
		Path   string           `json:"path"`
		Who    string           `json:"who"`
		On     *bool            `json:"on"`
		Face   *FaceMarks       `json:"face"`
		Motor  string           `json:"motor"`
		Idioma string           `json:"idioma"`
		IA     *IALocalSettings `json:"ia"`
		Custom *struct {
			ID          string   `json:"id"`
			Name        string   `json:"name"`
			Kind        string   `json:"kind"`
			Description string   `json:"description"`
			Action      string   `json:"action"`
			Motion      string   `json:"motion"`
			Triggers    []string `json:"triggers"`
		} `json:"custom"`
	}
	if r.Method == http.MethodPost {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&in); err != nil && !errors.Is(err, context.Canceled) && err.Error() != "EOF" {
			writeErr(w, err)
			return
		}
	} else if what != "state" && what != "history" && what != "files" && what != "models" && what != "settings" && what != "log" && what != "projects" && what != "ws" && what != "tools" && what != "tasks" && what != "avatars" {
		http.Error(w, "usa POST", http.StatusMethodNotAllowed)
		return
	}
	c := g.core
	switch what {
	case "state":
		go c.Refresh()
		st := c.Status()
		st.Editor = g.Editor
		st.AvatarVersion = avatarVersion
		if g.Editor {
			st.Version = avatarVersion
		}
		writeJSON(w, st)
	case "history":
		h := c.History()
		if h == nil {
			h = []storedMsg{}
		}
		writeJSON(w, h)
	case "chat":
		g.chat(w, r, in.Text)
	case "stop":
		c.Stop()
		writeJSON(w, map[string]bool{"ok": true})
	case "approve":
		if err := c.Approve(in.ID, in.Answer); err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	case "projects":
		writeJSON(w, map[string]any{"projects": c.Projects(), "pc": pcDir()})
	case "tools":
		writeJSON(w, map[string]any{"tools": CustomTools(), "dir": toolsDir(), "knowledge": knowledgeDir()})
	case "tasks":
		tasks := LoadTasks()
		if tasks == nil {
			tasks = []*Task{}
		}
		writeJSON(w, map[string]any{"tasks": tasks, "notices": Notices(), "channels": notifyChannels()})
	case "task":
		var err error
		switch in.What {
		case "run":
			err = c.RunTaskNow(in.ID)
		case "pause", "resume", "delete":
			out, ok := c.manageTasksTool(map[string]any{"action": in.What, "id": in.ID})
			if !ok {
				err = errors.New(out)
			}
		default:
			err = errors.New("acción desconocida")
		}
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	case "avatars":
		writeJSON(w, avatarsJSON(c))
	case "voz":
		// Voz local (1.16.0): estado y opciones.
		if in.What == "set" {
			if err := c.SetVoiceOptions(in.Motor, in.Idioma); err != nil {
				writeErr(w, err)
				return
			}
		}
		writeJSON(w, c.VoiceInfo())
	case "ialocal":
		// IA local (1.16.0): info, set, download, cancel, delete.
		var err error
		switch in.What {
		case "set":
			if in.IA != nil {
				err = c.SetIALocal(*in.IA)
			}
		case "download":
			err = DownloadLocalModel(in.ID)
		case "cancel":
			CancelLocalDownload(in.ID)
		case "delete":
			err = DeleteLocalModel(in.ID)
		}
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, c.IALocalInfo())
	case "speak":
		data, ct, err := c.Speak(r.Context(), in.Text)
		if err != nil {
			writeErr(w, err)
			return
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Cache-Control", "no-store")
		w.Write(data)
	case "avatar":
		var err error
		switch in.What {
		case "use":
			err = c.UseAvatar(in.ID, in.Who)
		case "rename":
			err = RenameAvatar(in.ID, in.Name)
		case "face":
			err = SetAvatarFace(in.ID, in.Face)
		case "voice":
			on, _ := c.AvatarVoice()
			if in.On != nil {
				on = *in.On
			}
			err = c.SetAvatarVoice(on, in.Name)
		case "removeclip":
			err = RemoveAvatarClip(in.ID, in.Kind, in.Files)
		case "reanimate":
			var st []string
			if in.Kind != "" {
				st = []string{in.Kind}
			}
			var notes []string
			notes, err = c.ReanimateAvatar(r.Context(), in.ID, st, AvatarCreateOpts{Format: in.Level, AI: in.Answer == "ia"})
			if err == nil {
				res := avatarsJSON(c)
				if notes == nil {
					notes = []string{}
				}
				res["notes"] = notes
				writeJSON(w, res)
				return
			}
		case "custom":
			if in.Custom == nil {
				err = errors.New("falta el estado")
				break
			}
			cu := in.Custom
			var notes []string
			_, notes, err = c.GenerateCustomState(r.Context(), in.ID, CustomStateSpec{ID: cu.ID, Name: cu.Name, Kind: cu.Kind, Description: cu.Description, Action: cu.Action, Motion: cu.Motion, Triggers: cu.Triggers}, AvatarCreateOpts{Format: in.Level, AI: in.Answer == "ia"})
			if err == nil {
				res := avatarsJSON(c)
				if notes == nil {
					notes = []string{}
				}
				res["notes"] = notes
				writeJSON(w, res)
				return
			}
		case "delcustom":
			err = RemoveCustomState(in.ID, in.Kind)
		case "choose":
			// Elegir una de las candidatas (in.ID = las candidatas, in.Kind = 1..4).
			n, _ := strconv.Atoi(in.Kind)
			var a *Avatar
			if a, err = c.ChooseCandidate(in.ID, n, AvatarCreateOpts{Name: in.Name, Format: in.Level, AI: in.Answer == "ia"}); err == nil {
				if in.Who != "" {
					_ = c.UseAvatar(a.ID, in.Who)
				}
				res := avatarsJSON(c)
				res["created"] = []*Avatar{a}
				writeJSON(w, res)
				return
			}
		case "retry":
			// Repetir una pieza (in.Kind) o todas las fallidas (vacío).
			err = c.RetryPiece(in.ID, in.Kind)
		case "complete":
			err = c.CompleteForEditing(in.ID)
		case "delete":
			if err = DeleteAvatar(in.ID); err == nil {
				if b, u := c.avatarIDs(); b == in.ID || u == in.ID {
					if b == in.ID {
						_ = c.UseAvatar("", "bot")
					}
					if u == in.ID {
						_ = c.UseAvatar("", "user")
					}
				}
			}
		case "model3d":
			// kind: "" lo crea si falta, "rebuild" lo rehace, "save" lo copia a Archivos.
			var n string
			if n, err = AvatarModel3D(in.ID, in.Kind == "rebuild", in.Kind == "save"); err == nil {
				res := avatarsJSON(c)
				if n != "" {
					res["exported"] = n
					res["dir"] = filesDir()
				}
				writeJSON(w, res)
				return
			}
		case "export":
			var n string
			if n, err = ExportAvatar(in.ID); err == nil {
				res := avatarsJSON(c)
				res["exported"] = n
				res["dir"] = filesDir()
				writeJSON(w, res)
				return
			}
		default:
			err = errors.New("acción desconocida")
		}
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, avatarsJSON(c))
	case "tooldel":
		if err := DeleteCustomTool(in.Name); err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	case "project":
		var err error
		switch in.What {
		case "create":
			_, err = c.CreateProject(in.Name)
		case "switch":
			err = c.SwitchProject(in.ID)
		case "rename":
			err = c.RenameProject(in.ID, in.Name)
		case "delete":
			err = c.DeleteProject(in.ID, in.Files)
		case "open":
			err = openURL(c.Workspace())
		default:
			err = errors.New("acción desconocida")
		}
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, map[string]any{"projects": c.Projects(), "pc": pcDir()})
	case "ws":
		rel := r.URL.Query().Get("path")
		if r.Method == http.MethodPost {
			rel = in.Path
		}
		l, err := c.WorkspaceList(rel)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, map[string]any{"entries": l, "path": rel, "root": c.Workspace(), "project": c.Project().Name})
	case "new":
		c.NewChat()
		writeJSON(w, map[string]bool{"ok": true})
	case "media":
		m, err := c.Media(in.Kind, in.Prompt)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, m)
	case "save":
		idx := -1
		if in.Idx != nil {
			idx = *in.Idx
		}
		n, err := c.SaveAnswer(idx)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, map[string]any{"names": []string{n}, "dir": filesDir()})
	case "code":
		ns, err := c.SaveCode()
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, map[string]any{"names": ns, "dir": filesDir()})
	case "export":
		n, err := c.ExportChat()
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, map[string]any{"names": []string{n}, "dir": filesDir()})
	case "files":
		l := ListFiles()
		if l == nil {
			l = []FileInfo{}
		}
		writeJSON(w, map[string]any{"files": l, "dir": filesDir()})
	case "delete":
		if err := DeleteFile(in.Name); err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	case "open":
		p := filesDir()
		if in.Name != "" {
			var err error
			if p, err = FilePath(in.Name); err != nil {
				writeErr(w, err)
				return
			}
		}
		if err := openURL(p); err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	case "models":
		l, err := c.Models()
		if err != nil {
			writeErr(w, err)
			return
		}
		if !contains(l, "auto") {
			l = append([]string{"auto"}, l...)
		}
		writeJSON(w, map[string]any{"models": l, "current": c.model()})
	case "model":
		m := strings.TrimSpace(in.Model)
		if m == "" {
			m = "auto"
		}
		c.SetModel(m)
		writeJSON(w, map[string]bool{"ok": true})
	case "reasoning":
		if err := c.SetReasoning(in.Level); err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	case "settings":
		if r.Method == http.MethodPost && in.Set != nil {
			if err := g.saveSettings(*in.Set); err != nil {
				writeErr(w, err)
				return
			}
		}
		g.cfg.mu.RLock()
		s := settingsJSON{StartMode: g.cfg.StartMode, Autostart: !g.cfg.FreeLLMAPIManual, URL: g.cfg.FreeLLMAPI.URL,
			APIKey: g.cfg.FreeLLMAPI.APIKey, Model: g.cfg.ChatModel, System: g.cfg.ChatSystem, GUIPort: g.cfg.GUIPort,
			Agent: !g.cfg.AgentOff, AgentAuto: g.cfg.AgentAuto}
		g.cfg.mu.RUnlock()
		writeJSON(w, s)
	case "action":
		var err error
		switch in.What {
		case "install":
			if !hasPack() {
				err = errors.New("este binario no lleva el paquete offline: descarga la versión completa del release")
			} else {
				c.Install()
			}
		case "start":
			err = c.apps.Start("freellmapi")
		case "stop":
			c.apps.Stop("freellmapi")
		case "web":
			u := g.cfg.FreeLLMAPI.Dashboard
			if u == "" {
				u = g.cfg.FreeLLMAPI.URL
			}
			err = openURL(u)
		default:
			err = errors.New("acción desconocida")
		}
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	case "log":
		l := c.apps.Log("freellmapi", 300)
		if l == nil {
			l = []string{}
		}
		writeJSON(w, map[string]any{"lines": l})
	default:
		http.NotFound(w, r)
	}
}

func (g *GUIServer) saveSettings(s settingsJSON) error {
	if s.GUIPort < 1 || s.GUIPort > 65535 {
		return errors.New("puerto no válido")
	}
	switch s.StartMode {
	case "", "gui", "tui":
	default:
		return errors.New("modo de inicio no válido")
	}
	c := g.cfg
	c.mu.Lock()
	c.StartMode = s.StartMode
	c.FreeLLMAPIManual = !s.Autostart
	u := strings.TrimSuffix(strings.TrimRight(strings.TrimSpace(s.URL), "/"), "/v1")
	if u == "" {
		u = defaultConfig().FreeLLMAPI.URL
	}
	c.FreeLLMAPI.URL, c.FreeLLMAPI.Dashboard = u, u
	c.FreeLLMAPI.APIKey = strings.TrimSpace(s.APIKey)
	c.ChatModel = strings.TrimSpace(s.Model)
	if c.ChatModel == "" {
		c.ChatModel = "auto"
	}
	c.ChatSystem = s.System
	c.GUIPort = s.GUIPort
	c.AgentOff = !s.Agent
	c.AgentAuto = s.AgentAuto
	c.mu.Unlock()
	return c.Save()
}

// chat responde en NDJSON: una línea por trozo de texto.
func (g *GUIServer) chat(w http.ResponseWriter, r *http.Request, text string) {
	ch, err := g.core.Chat(text)
	if err != nil {
		writeErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	fl, _ := w.(http.Flusher)
	enc := json.NewEncoder(w)
	gone := r.Context().Done()
	for {
		select {
		case <-gone:
			g.core.Stop()
			for range ch {
			}
			return
		case ev, ok := <-ch:
			if !ok {
				_ = enc.Encode(map[string]bool{"done": true})
				if fl != nil {
					fl.Flush()
				}
				return
			}
			if ev.Tool != nil {
				_ = enc.Encode(map[string]any{"tool": ev.Tool})
				if fl != nil {
					fl.Flush()
				}
				continue
			}
			o := map[string]string{}
			if ev.Delta != "" {
				o["delta"] = ev.Delta
			}
			if ev.Route != "" {
				o["route"] = ev.Route
			}
			if ev.Err != nil {
				o["error"] = ev.Err.Error()
				o["hint"] = errHint(ev.Err.Error())
			}
			if len(o) == 0 {
				continue
			}
			_ = enc.Encode(o)
			if fl != nil {
				fl.Flush()
			}
		}
	}
}

// ---------- Avatares ----------

var resumeOnce sync.Once

func avatarsJSON(c *Core) map[string]any {
	if c != nil {
		// Si se cerró Infinito con piezas a medias, se retoman.
		resumeOnce.Do(func() { go c.resumePieces() })
	}
	running := map[string]bool{}
	for _, a := range ListAvatars() {
		if PiecesRunning(a.ID) {
			running[a.ID] = true
		}
	}
	b, u := c.avatarIDs()
	on, voice := c.AvatarVoice()
	return map[string]any{"avatars": ListAvatars(), "bot": b, "user": u, "ffmpeg": ffmpegPath() != "" || (c != nil && c.runtimePending()), "states": avatarStates, "fallback": avatarFallback, "motions": customMotionList(), "kinds": customKinds,
		"voice": map[string]any{"on": on, "name": voice, "voices": avatarVoices}, "running": running, "ia_imagen": c.iaMotor("imagen")}
}

// serveAvatar sirve /app/avatars/<id>/<archivo>.
func (g *GUIServer) serveAvatar(w http.ResponseWriter, r *http.Request) {
	id, rel, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/app/avatars/"), "/")
	p, err := AvatarFile(id, rel)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(p)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", avatarContentType(p))
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, st.Name(), st.ModTime(), f)
}

// serveAvatarBody sirve /app/avatar-body/<id>?s=256: el fondo sin el
// personaje y su silueta, para que el avatar en vivo respire sin estirar el
// fondo (avatar_mask.go).
func (g *GUIServer) serveAvatarBody(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/app/avatar-body/")
	S, _ := strconv.Atoi(r.URL.Query().Get("s"))
	if S < 64 || S > 720 {
		S = 256
	}
	b, err := AvatarBodyPNG(id, S)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(b)
}

// serveCandidate sirve /app/avatar-cand/<candidatas>/<n>.
func (g *GUIServer) serveCandidate(w http.ResponseWriter, r *http.Request) {
	id, ns, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/app/avatar-cand/"), "/")
	n, _ := strconv.Atoi(strings.TrimSuffix(ns, ".png"))
	p, err := CandidateFile(id, n)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeFile(w, r, p)
}

// uploadAvatar recibe archivos (multipart) para importar un paquete o crear un
// avatar desde una imagen: mode=import|create, name, ai=1, style, format.
func (g *GUIServer) uploadAvatar(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "usa POST", http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxAvatarTotal)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, err)
		return
	}
	defer r.MultipartForm.RemoveAll()
	files := map[string][]byte{}
	var order []string
	for _, fh := range r.MultipartForm.File["file"] {
		if fh.Size > maxAvatarFile {
			writeErr(w, errors.New(fh.Filename+" es demasiado grande"))
			return
		}
		f, err := fh.Open()
		if err != nil {
			writeErr(w, err)
			return
		}
		b, err := io.ReadAll(f)
		f.Close()
		if err != nil {
			writeErr(w, err)
			return
		}
		files[fh.Filename] = b
		order = append(order, fh.Filename)
	}
	if r.FormValue("mode") == "candidates" {
		// Cuatro candidatas desde una imagen, una petición o las dos (1.16.0).
		var ref []byte
		if len(order) > 0 {
			ref = files[order[0]]
		}
		set, err := g.core.AvatarCandidates(r.Context(), ref, r.FormValue("prompt"), nil)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, set)
		return
	}
	if len(files) == 0 {
		writeErr(w, errors.New("no has elegido archivos"))
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	res := avatarsJSON(g.core)
	switch r.FormValue("mode") {
	case "clip":
		if err := SetAvatarClip(r.FormValue("id"), r.FormValue("state"), r.FormValue("dark") == "1", order[0], files[order[0]]); err != nil {
			writeErr(w, err)
			return
		}
		res = avatarsJSON(g.core)
	case "still":
		if err := SetAvatarStill(r.FormValue("id"), order[0], files[order[0]]); err != nil {
			writeErr(w, err)
			return
		}
		res = avatarsJSON(g.core)
	case "create":
		a, notes, err := g.core.CreateAvatarFromImage(r.Context(), files[order[0]], AvatarCreateOpts{
			Name: name, AI: r.FormValue("ai") == "1", Style: r.FormValue("style"), Format: r.FormValue("format")})
		if err != nil {
			writeErr(w, err)
			return
		}
		if r.FormValue("use") != "" {
			_ = g.core.UseAvatar(a.ID, r.FormValue("use"))
		}
		res = avatarsJSON(g.core)
		res["created"] = []*Avatar{a}
		if notes == nil {
			notes = []string{}
		}
		res["notes"] = notes
	default:
		l, err := ImportAvatarFiles(files, name, "")
		if err != nil {
			writeErr(w, err)
			return
		}
		if r.FormValue("use") != "" && len(l) > 0 {
			_ = g.core.UseAvatar(l[0].ID, r.FormValue("use"))
		}
		res = avatarsJSON(g.core)
		res["created"] = l
	}
	writeJSON(w, res)
}

// listen recibe lo grabado con el micrófono (audio tal cual en el cuerpo) y
// devuelve el texto (Whisper local o FreeLLMAPI).
func (g *GUIServer) listen(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "usa POST", http.StatusMethodNotAllowed)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<20))
	if err != nil {
		writeErr(w, err)
		return
	}
	ext := ".wav"
	switch ct := r.Header.Get("Content-Type"); {
	case strings.Contains(ct, "webm"):
		ext = ".webm"
	case strings.Contains(ct, "ogg"):
		ext = ".ogg"
	case strings.Contains(ct, "mp4"), strings.Contains(ct, "m4a"):
		ext = ".m4a"
	case strings.Contains(ct, "mpeg"):
		ext = ".mp3"
	}
	text, via, err := g.core.Listen(r.Context(), data, ext)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, map[string]string{"text": text, "via": via})
}
