package main

// Voz local en la TUI (1.16.0): dictar con el micrófono (/escuchar o el botón
// 🎙 Dictar), oír respuestas (/hablar) y elegir el motor (/vozlocal).

import (
	"context"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

type voiceTextMsg struct {
	text, via string
	err       error
}

type voiceSpokenMsg struct {
	pb  *Playback
	err error
}

type voiceEndMsg struct{ pb *Playback }

// toggleListen empieza a grabar o, si ya graba, termina y lo pasa a texto.
func (m *model) toggleListen() tea.Cmd {
	if m.listening {
		m.setFlash("Pasando a texto lo que has dicho…")
		return nil
	}
	if m.rec != nil {
		return m.stopListen()
	}
	m.stopSpeaking()
	rec, err := StartRecording()
	if err != nil {
		m.setFlash("🎙 " + short(err.Error(), 220))
		return nil
	}
	m.rec = rec
	m.setFlash("🎙 Te escucho (" + rec.Via + ")… pulsa Enter o 🎙 Terminar cuando acabes · Esc cancela")
	return nil
}

func (m *model) stopListen() tea.Cmd {
	rec := m.rec
	m.rec = nil
	if rec == nil {
		return nil
	}
	m.listening = true
	m.setFlash("Pasando a texto lo que has dicho…")
	c := m.core
	return func() tea.Msg {
		p, err := rec.Stop()
		if err != nil {
			return voiceTextMsg{err: err}
		}
		defer os.Remove(p)
		text, via, err := c.TranscribeFile(context.Background(), p, "")
		return voiceTextMsg{text: text, via: via, err: err}
	}
}

func (m *model) cancelListen() bool {
	if m.rec == nil {
		return false
	}
	go m.rec.Cancel()
	m.rec = nil
	m.setFlash("Grabación cancelada")
	return true
}

func (m *model) onVoiceText(msg voiceTextMsg) tea.Cmd {
	m.listening = false
	if msg.err != nil {
		m.setFlash("🎙 " + short(msg.err.Error(), 220))
		return nil
	}
	t := strings.TrimSpace(msg.text)
	if t == "" {
		m.setFlash("🎙 No he entendido nada. Prueba a hablar más cerca del micrófono")
		return nil
	}
	if cur := strings.TrimSpace(m.ta.Value()); cur != "" {
		t = cur + " " + t
	}
	m.ta.SetValue(t)
	m.ta.CursorEnd()
	m.setFlash("🎙 Listo (" + msg.via + "): revisa el texto y pulsa Enter para enviarlo")
	return m.ta.Focus()
}

// speak lee un texto en voz alta (voz local o FreeLLMAPI, según el motor).
func (m *model) speak(text string) tea.Cmd {
	text = strings.TrimSpace(text)
	if text == "" {
		m.setFlash("No hay nada que leer")
		return nil
	}
	m.stopSpeaking()
	c := m.core
	return func() tea.Msg {
		pb, err := c.SpeakAloud(context.Background(), text)
		return voiceSpokenMsg{pb: pb, err: err}
	}
}

func (m *model) stopSpeaking() bool {
	if m.voicePlay == nil {
		return false
	}
	m.voicePlay.Stop()
	m.voicePlay = nil
	return true
}

func (m *model) onVoiceSpoken(msg voiceSpokenMsg) tea.Cmd {
	if msg.err != nil {
		m.setFlash("🔊 " + short(msg.err.Error(), 220))
		return nil
	}
	m.stopSpeaking()
	m.voicePlay = msg.pb
	pb := msg.pb
	return func() tea.Msg { <-pb.Done(); return voiceEndMsg{pb: pb} }
}

// lastAnswer: la última respuesta de texto de la IA.
func (m *model) lastAnswer() string {
	h := m.core.History()
	for i := len(h) - 1; i >= 0; i-- {
		if h[i].Role == "assistant" && h[i].Kind == "" && strings.TrimSpace(h[i].Content) != "" {
			return h[i].Content
		}
	}
	return ""
}

// autoSpeak: como en la GUI, la IA lee su respuesta si tiene avatar y la voz
// está activada.
func (m *model) autoSpeak() tea.Cmd {
	on, _ := m.core.AvatarVoice()
	m.cfg.mu.RLock()
	bot := m.cfg.AvatarBot
	m.cfg.mu.RUnlock()
	if !on || bot == "" || playerName() == "" {
		return nil
	}
	return m.speak(m.lastAnswer())
}

func (m *model) voiceCommand(cmd, rest string) tea.Cmd {
	switch cmd {
	case "/escuchar", "/dictar", "/mic", "/micro":
		return m.toggleListen()
	case "/hablar", "/leer", "/say":
		if rest == "" {
			rest = m.lastAnswer()
		}
		return m.speak(rest)
	case "/callar", "/silencio":
		if !m.stopSpeaking() {
			m.setFlash("No está hablando")
		}
	case "/vozlocal", "/voz-local", "/vozmotor":
		f := strings.Fields(strings.ToLower(rest))
		var err error
		switch {
		case len(f) == 1 && (f[0] == "local" || f[0] == "freellmapi"):
			err = m.core.SetVoiceOptions(f[0], "")
		case len(f) == 2 && f[0] == "idioma":
			err = m.core.SetVoiceOptions("", f[1])
		case len(f) > 0:
			m.setFlash("Uso: /vozlocal [local|freellmapi|idioma es]")
			return nil
		}
		if err != nil {
			m.setFlash(err.Error())
			return nil
		}
		m.setFlash(m.core.VoiceInfo().String())
	}
	return nil
}
