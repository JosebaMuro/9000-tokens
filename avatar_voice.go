package main

// Voz del avatar (1.12.0): la IA lee sus respuestas en voz alta con la voz de
// FreeLLMAPI (/audio/speech) y el avatar mueve los labios al ritmo del audio
// (eso lo hace la interfaz con los puntos de la cara, ver avatar_face.go).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Voces de OpenAI que FreeLLMAPI entiende; los proveedores que no las tienen
// usan su voz por defecto.
var avatarVoices = []string{"alloy", "ash", "coral", "echo", "fable", "nova", "onyx", "sage", "shimmer"}

var (
	reCodeBlock = regexp.MustCompile("(?s)```.*?```")
	reInline    = regexp.MustCompile("`([^`]*)`")
	reSpLink    = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	reURL       = regexp.MustCompile(`https?://\S+`)
	reMarks     = regexp.MustCompile(`(?m)^\s{0,3}(#{1,6}\s+|>\s?|[-*+]\s+|\d+[.)]\s+)`)
	reEmph      = regexp.MustCompile(`[*_~|]{1,3}`)
	reSpSpaces  = regexp.MustCompile(`[ \t]+`)
	reLines     = regexp.MustCompile(`\n{2,}`)
)

// cleanSpeech deja solo lo que tiene sentido decir en voz alta: sin bloques
// de código, enlaces, marcas de Markdown ni tablas, y como mucho unos 1200
// caracteres, cortando al final de una frase.
func cleanSpeech(s string) string {
	s = reCodeBlock.ReplaceAllString(s, " (te dejo el código escrito) ")
	s = reInline.ReplaceAllString(s, "$1")
	s = reSpLink.ReplaceAllString(s, "$1")
	s = reURL.ReplaceAllString(s, "")
	s = reMarks.ReplaceAllString(s, "")
	s = reEmph.ReplaceAllString(s, "")
	s = reSpSpaces.ReplaceAllString(s, " ")
	s = strings.TrimSpace(reLines.ReplaceAllString(s, "\n"))
	const max = 1200
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)[:max]
	cut := string(r)
	if i := strings.LastIndexAny(cut, ".!?…\n"); i > max/3 {
		cut = cut[:i+1]
	}
	return strings.TrimSpace(cut)
}

// AvatarVoice dice si la IA habla y con qué voz ("" = la del proveedor).
func (c *Core) AvatarVoice() (bool, string) {
	c.cfg.mu.RLock()
	defer c.cfg.mu.RUnlock()
	return !c.cfg.AvatarMute, c.cfg.AvatarVoiceName
}

// SetAvatarVoice activa o quita la voz y elige cuál.
func (c *Core) SetAvatarVoice(on bool, name string) error {
	name = strings.TrimSpace(name)
	if len(name) > 40 {
		return errors.New("nombre de voz demasiado largo")
	}
	c.cfg.mu.Lock()
	c.cfg.AvatarMute, c.cfg.AvatarVoiceName = !on, name
	c.cfg.mu.Unlock()
	return c.cfg.Save()
}

// Speak convierte el texto en voz (local o FreeLLMAPI). Devuelve el audio y su tipo.
func (c *Core) Speak(ctx context.Context, text string) ([]byte, string, error) {
	text = cleanSpeech(text)
	if text == "" {
		return nil, "", errors.New("no hay nada que decir")
	}
	// 1.16.0: voz local primero (sin internet); FreeLLMAPI de reserva, o al
	// revés si el usuario lo ha elegido así.
	if c.speakLocalFirst() {
		if data, _, err := localSpeak(ctx, text); err == nil {
			return data, "audio/wav", nil
		} else if ctx.Err() != nil {
			return nil, "", err
		}
	}
	data, ct, err := c.speakRemote(ctx, text)
	if err != nil && !c.speakLocalFirst() && localTTSEngine() != "" && ctx.Err() == nil {
		if d, _, e := localSpeak(ctx, text); e == nil {
			return d, "audio/wav", nil
		}
	}
	return data, ct, err
}

// speakRemote: la voz de FreeLLMAPI.
func (c *Core) speakRemote(ctx context.Context, text string) ([]byte, string, error) {
	if err := c.ensureFreeLLMAPI(ctx, nil); err != nil {
		return nil, "", err
	}
	_, voice := c.AvatarVoice()
	body := map[string]any{"input": text, "response_format": "mp3"}
	if voice != "" {
		body["voice"] = voice
	}
	b, _ := json.Marshal(body)
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	base, key := c.endpoint()
	req, _ := http.NewRequestWithContext(ctx, "POST", base+"/audio/speech", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := httpc.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, "", err
	}
	if resp.StatusCode/100 != 2 {
		return nil, "", apiError(resp.StatusCode, data)
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "audio/") {
		ct = "audio/mpeg"
	}
	return data, ct, nil
}

// SetAvatarFace guarda los puntos de ojos y boca marcados a mano, o, con f
// nil, los vuelve a detectar en la imagen.
func SetAvatarFace(id string, f *FaceMarks) error {
	a, err := LoadAvatar(id)
	if err != nil {
		return err
	}
	if f == nil {
		src, err := stillImage(a)
		if err != nil {
			return err
		}
		a.Face = nil
		ensureFace(a, src, true)
		if a.Face == nil {
			return errors.New("no he encontrado una cara en la imagen: marca los ojos y la boca a mano")
		}
		return a.save()
	}
	f.Source = "manual"
	if !f.valid() {
		return errors.New("los puntos no parecen una cara: marca el ojo izquierdo, el derecho y la boca")
	}
	a.Face, a.FaceChecked = f, true
	if a.Model != "" {
		_ = makeAvatarModel(a, nil) // la cara cambia el relieve del modelo
	}
	return a.save()
}
