package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

var httpc = &http.Client{Timeout: 0}

func v1(base string) string {
	base = strings.TrimRight(base, "/")
	if strings.HasSuffix(base, "/v1") {
		return base
	}
	return base + "/v1"
}

// listModels pide /models a una URL base ya completa (…/v1).
func listModels(ctx context.Context, base, key string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(base, "/")+"/models", nil)
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("x-api-key", key)
	}
	resp, err := httpc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, short(string(b), 160))
	}
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
		Models []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		var arr []struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(b, &arr) == nil {
			for _, m := range arr {
				out.Data = append(out.Data, struct {
					ID string `json:"id"`
				}{m.ID})
			}
		} else {
			return nil, fmt.Errorf("respuesta no válida: %v", err)
		}
	}
	var ids []string
	for _, m := range out.Data {
		ids = append(ids, m.ID)
	}
	for _, m := range out.Models {
		id := m.ID
		if id == "" {
			id = m.Name
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids, nil
}

type chatMsg struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []toolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

// toolCall es una llamada a herramienta en el formato de OpenAI.
type toolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type chatEvent struct {
	Delta string
	Route string
	Err   error
	Done  bool
	// Calls: herramientas que pide el modelo (al final de su turno).
	Calls []toolCall
	// Tool: un paso del agente (para mostrarlo en la GUI y la TUI).
	Tool *ToolEvent
}

type toolDelta struct {
	Index    int    `json:"index"`
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// chatStream envía una conversación y emite los trozos por el canal. Si se
// pasan herramientas (tools), al final emite las llamadas que pida el modelo.
// effort es el reasoning_effort de OpenAI ("low", "medium", "high"); vacío no
// lo envía. Si el modelo elegido no admite ese campo (HTTP 400 que lo nombra),
// se repite una vez sin él.
func chatStream(ctx context.Context, base, key, model, effort string, msgs []chatMsg, tools ...any) <-chan chatEvent {
	ch := make(chan chatEvent, 64)
	go func() {
		defer close(ch)
		send := func(effort string) (*http.Response, error) {
			req := map[string]any{"model": model, "messages": msgs, "stream": true}
			if effort != "" {
				req["reasoning_effort"] = effort
			}
			if len(tools) > 0 {
				req["tools"] = tools
				req["tool_choice"] = "auto"
			}
			body, _ := json.Marshal(req)
			hr, _ := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(base, "/")+"/chat/completions", bytes.NewReader(body))
			hr.Header.Set("Content-Type", "application/json")
			if key != "" {
				hr.Header.Set("Authorization", "Bearer "+key)
			}
			return httpc.Do(hr)
		}
		resp, err := send(effort)
		if err != nil {
			ch <- chatEvent{Err: err}
			return
		}
		var msg string
		if resp.StatusCode/100 != 2 {
			msg = errBody(resp)
			if effort != "" && resp.StatusCode == http.StatusBadRequest && strings.Contains(strings.ToLower(msg), "reasoning") {
				if resp, err = send(""); err != nil {
					ch <- chatEvent{Err: err}
					return
				}
				if resp.StatusCode/100 != 2 {
					msg = errBody(resp)
				}
			}
		}
		defer resp.Body.Close()
		route := resp.Header.Get("X-Infinito-Route")
		if resp.StatusCode/100 != 2 {
			ch <- chatEvent{Err: fmt.Errorf("HTTP %d: %s", resp.StatusCode, short(msg, 400))}
			return
		}
		if route != "" {
			ch <- chatEvent{Route: route}
		}
		ct := resp.Header.Get("Content-Type")
		if !strings.Contains(ct, "event-stream") {
			// Respuesta no streaming.
			b, _ := io.ReadAll(resp.Body)
			var r struct {
				Model   string `json:"model"`
				Choices []struct {
					Message struct {
						Content   string     `json:"content"`
						ToolCalls []toolCall `json:"tool_calls"`
					} `json:"message"`
				} `json:"choices"`
			}
			if err := json.Unmarshal(b, &r); err != nil || len(r.Choices) == 0 {
				ch <- chatEvent{Err: fmt.Errorf("respuesta no válida: %s", short(string(b), 200))}
				return
			}
			ch <- chatEvent{Delta: r.Choices[0].Message.Content}
			if calls := fixCalls(r.Choices[0].Message.ToolCalls); len(calls) > 0 {
				ch <- chatEvent{Calls: calls}
			}
			ch <- chatEvent{Done: true}
			return
		}
		var calls []toolCall
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			p := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if p == "[DONE]" {
				break
			}
			var c struct {
				Model   string `json:"model"`
				Choices []struct {
					Delta struct {
						Content   string      `json:"content"`
						ToolCalls []toolDelta `json:"tool_calls"`
					} `json:"delta"`
					Message *struct {
						ToolCalls []toolCall `json:"tool_calls"`
					} `json:"message"`
				} `json:"choices"`
				Error *struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if json.Unmarshal([]byte(p), &c) != nil {
				continue
			}
			if c.Error != nil {
				ch <- chatEvent{Err: fmt.Errorf("%s", c.Error.Message)}
				return
			}
			if route == "" && c.Model != "" {
				route = c.Model
				ch <- chatEvent{Route: route}
			}
			for _, x := range c.Choices {
				for _, d := range x.Delta.ToolCalls {
					calls = mergeCall(calls, d)
				}
				if x.Message != nil && len(x.Message.ToolCalls) > 0 && len(calls) == 0 {
					calls = append(calls, x.Message.ToolCalls...)
				}
				if x.Delta.Content != "" {
					select {
					case ch <- chatEvent{Delta: x.Delta.Content}:
					case <-ctx.Done():
						return
					}
				}
			}
		}
		if err := sc.Err(); err != nil && ctx.Err() == nil {
			ch <- chatEvent{Err: err}
			return
		}
		if calls = fixCalls(calls); len(calls) > 0 {
			ch <- chatEvent{Calls: calls}
		}
		ch <- chatEvent{Done: true}
	}()
	return ch
}

// mergeCall junta los trozos de una llamada a herramienta que llegan en streaming.
func mergeCall(calls []toolCall, d toolDelta) []toolCall {
	i := d.Index
	// Algunos proveedores no mandan index: una llamada nueva trae id.
	if i < 0 || i > len(calls) {
		i = len(calls)
	}
	if d.ID != "" && i < len(calls) && calls[i].ID != "" && calls[i].ID != d.ID {
		i = len(calls)
	}
	for len(calls) <= i {
		calls = append(calls, toolCall{Type: "function"})
	}
	c := &calls[i]
	if d.ID != "" {
		c.ID = d.ID
	}
	if d.Function.Name != "" && !strings.HasSuffix(c.Function.Name, d.Function.Name) {
		c.Function.Name += d.Function.Name
	}
	c.Function.Arguments += d.Function.Arguments
	return calls
}

// fixCalls rellena lo que falte (id, tipo, argumentos vacíos).
func fixCalls(calls []toolCall) []toolCall {
	var out []toolCall
	for i, c := range calls {
		if c.Function.Name == "" {
			continue
		}
		if c.ID == "" {
			c.ID = fmt.Sprintf("call_%d_%d", time.Now().UnixNano()%1e9, i)
		}
		c.Type = "function"
		if strings.TrimSpace(c.Function.Arguments) == "" {
			c.Function.Arguments = "{}"
		}
		out = append(out, c)
	}
	return out
}

// errBody lee el mensaje de error de una respuesta fallida y la cierra.
func errBody(resp *http.Response) string {
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(b, &e) == nil && e.Error.Message != "" {
		return e.Error.Message
	}
	return string(b)
}

// short recorta un texto largo para mensajes de error.
func short(s string, n int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
