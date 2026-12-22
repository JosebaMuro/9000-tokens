package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// Backend es el servidor de FreeLLMAPI.
type Backend struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	URL       string `json:"url"` // sin /v1
	APIKey    string `json:"api_key"`
	Dashboard string `json:"dashboard"`
}

type Config struct {
	// GUIPort: puerto local donde se sirve la interfaz gráfica.
	GUIPort    int     `json:"gui_port"`
	FreeLLMAPI Backend `json:"freellmapi"`
	ChatModel  string  `json:"chat_model"`
	ChatSystem string  `json:"chat_system"`
	// Reasoning: nivel de razonamiento "bajo", "medio" o "alto". Con el modelo
	// «auto» elige la estrategia de FreeLLMAPI (auto:fast/balanced/smart).
	Reasoning        string `json:"reasoning"`
	FreeLLMAPIEncKey string `json:"freellmapi_encryption_key"`
	// FreeLLMAPIProviders: proveedores sin clave que Infinito ya activó en
	// FreeLLMAPI (no se vuelven a activar si el usuario los quita).
	FreeLLMAPIProviders []string `json:"freellmapi_proveedores,omitempty"`
	// FreeLLMAPIManual: no arrancar FreeLLMAPI solo al abrir Infinito.
	FreeLLMAPIManual bool `json:"freellmapi_manual,omitempty"`
	// StartMode: "gui", "tui" o "" (preguntar al abrir).
	StartMode string `json:"start_mode,omitempty"`
	// Project: proyecto abierto ("" = general).
	Project string `json:"project,omitempty"`
	// AgentOff: el chat no usa herramientas (ordenador propio, internet).
	AgentOff bool `json:"agent_off,omitempty"`
	// AgentAuto: no pedir permiso antes de ejecutar comandos o borrar.
	AgentAuto bool `json:"agent_auto,omitempty"`
	// AgentMaxSteps: tope de pasos del agente por mensaje. 0 (por defecto) =
	// sin tope: sigue hasta terminar (se para con Detener/Esc o si se atasca
	// repitiendo la misma acción).
	AgentMaxSteps int `json:"agent_max_pasos,omitempty"`
	// AvatarBot y AvatarUser: avatares animados (paquetes Muse) de la IA y
	// del usuario; vacío = sin avatar.
	AvatarBot  string `json:"avatar_ia,omitempty"`
	AvatarUser string `json:"avatar_usuario,omitempty"`
	// AvatarMute: la IA no lee sus respuestas en voz alta (por defecto sí
	// habla cuando tiene avatar). AvatarVoiceName: voz de FreeLLMAPI.
	AvatarMute      bool   `json:"avatar_sin_voz,omitempty"`
	AvatarVoiceName string `json:"avatar_voz,omitempty"`
	// VoiceEngine: "" = voz local (en el equipo) primero; "freellmapi" =
	// FreeLLMAPI primero. VoiceLang: idioma para escuchar ("" = es).
	VoiceEngine string `json:"voz_motor,omitempty"`
	VoiceLang   string `json:"voz_idioma,omitempty"`
	// Aislamiento de los comandos de la IA (1.8.0): "" = automático (si hay
	// una caja lista), "si" = siempre (se prepara si hace falta), "no".
	Sandbox string `json:"aislamiento,omitempty"`
	// SandboxKind: caja preferida (bwrap, contenedor, proot, windows).
	SandboxKind string `json:"aislamiento_tipo,omitempty"`
	// SandboxAsk: pedir permiso para los comandos aunque estén aislados.
	SandboxAsk bool `json:"aislamiento_preguntar,omitempty"`
	// SandboxNoNet: la caja no tiene internet.
	SandboxNoNet bool `json:"aislamiento_sin_red,omitempty"`
	// SandboxImage: imagen del contenedor (por defecto debian:stable-slim).
	SandboxImage string `json:"aislamiento_imagen,omitempty"`
	// SnapshotsOff: no guardar instantáneas antes de los cambios de la IA.
	SnapshotsOff bool `json:"instantaneas_no,omitempty"`
	// IA local (1.16.0): IAChat e IAImage = "" (FreeLLMAPI) o "local" (modelos
	// del equipo, ia_local.go). IALocalURL: servidor local propio compatible
	// con la API de OpenAI (Ollama, LM Studio…) en lugar de los motores incluidos.
	IAChat            string `json:"ia_chat,omitempty"`
	IAImage           string `json:"ia_imagen,omitempty"`
	IALocalChatModel  string `json:"ia_local_modelo_chat,omitempty"`
	IALocalImageModel string `json:"ia_local_modelo_imagen,omitempty"`
	IALocalURL        string `json:"ia_local_url,omitempty"`
	IALocalURLModel   string `json:"ia_local_url_modelo,omitempty"`

	mu   sync.RWMutex
	path string
}

func defaultConfig() *Config {
	c := &Config{
		GUIPort:    8686,
		FreeLLMAPI: Backend{ID: "freellmapi", Name: "FreeLLMAPI", URL: "http://localhost:3001", Dashboard: "http://localhost:3001"},
		ChatModel:  "auto",
		Reasoning:  "medio",
		ChatSystem: "Eres un asistente útil. Responde en español.",
	}
	// El APK de avatares usa su propio FreeLLMAPI en otro puerto para poder
	// funcionar a la vez que el APK principal.
	if p := os.Getenv("INFINITO_FREELLMAPI_PORT"); p != "" {
		c.FreeLLMAPI.URL, c.FreeLLMAPI.Dashboard = "http://localhost:"+p, "http://localhost:"+p
	}
	return c
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func configDir() string {
	if d := os.Getenv("INFINITO_HOME"); d != "" {
		return d
	}
	d, err := os.UserConfigDir()
	if err != nil || d == "" {
		h, _ := os.UserHomeDir()
		d = filepath.Join(h, ".config")
	}
	return filepath.Join(d, "infinito")
}

func loadConfig() (*Config, error) {
	dir := configDir()
	path := filepath.Join(dir, "config.json")
	c := defaultConfig()
	c.path = path
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return c, c.Save()
		}
		return c, err
	}
	if err := json.Unmarshal(data, c); err != nil {
		return c, err
	}
	if c.GUIPort == 0 {
		c.GUIPort = 8686
	}
	if c.Reasoning = normLevel(c.Reasoning); c.Reasoning == "" {
		c.Reasoning = "medio"
	}
	if c.FreeLLMAPI.URL == "" {
		c.FreeLLMAPI = defaultConfig().FreeLLMAPI
	}
	return c, nil
}

func (c *Config) Save() error {
	c.mu.RLock()
	data, err := json.MarshalIndent(c, "", "  ")
	c.mu.RUnlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o700); err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}

func (c *Config) guiURL() string {
	return "http://127.0.0.1:" + itoa(c.GUIPort)
}
