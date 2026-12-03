package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"time"
)

// Proveedores gratuitos de FreeLLMAPI que funcionan sin clave ni cuenta (Kilo,
// OVH, AI Horde, Halx, Tanod, AISense, Keenable, Parallel...). FreeLLMAPI solo
// los activa él mismo en una instalación nueva y solo los que ya trae su
// catálogo gratuito; si la primera sincronización falla (sin internet al
// instalar) o la instalación es anterior, se quedan apagados y el chat se
// queda con muy pocos modelos. Infinito los activa todos al arrancar
// FreeLLMAPI, también los que traigan versiones futuras.
//
// Cada proveedor se activa una sola vez: los que ya activó Infinito se
// guardan en la configuración, así uno que el usuario quite en el panel de
// FreeLLMAPI no vuelve a aparecer.

type freeProvider struct {
	Platform   string `json:"platform"`
	Name       string `json:"name"`
	Keyless    bool   `json:"keyless"`
	Configured bool   `json:"configured"`
}

// freeSession abre una sesión del panel de FreeLLMAPI (modo escritorio, solo
// desde este equipo) y devuelve su token.
func freeSession(port string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "POST", "http://127.0.0.1:"+port+"/api/auth/desktop-session", bytes.NewReader([]byte("{}")))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return ""
	}
	var r struct {
		Token string `json:"token"`
	}
	if json.NewDecoder(resp.Body).Decode(&r) != nil {
		return ""
	}
	return r.Token
}

func freeAPI(method, port, token, path string, body any, out any) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, _ := http.NewRequestWithContext(ctx, method, "http://127.0.0.1:"+port+path, rd)
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if out != nil && resp.StatusCode/100 == 2 {
		err = json.NewDecoder(resp.Body).Decode(out)
	}
	return resp.StatusCode, err
}

// keylessToEnable elige qué proveedores sin clave hay que activar: los que no
// están configurados y que Infinito no activó ya antes.
func keylessToEnable(ps []freeProvider, done []string) []string {
	seen := map[string]bool{}
	for _, p := range done {
		seen[p] = true
	}
	var out []string
	for _, p := range ps {
		if p.Keyless && !p.Configured && p.Platform != "" && !seen[p.Platform] {
			out = append(out, p.Platform)
			seen[p.Platform] = true
		}
	}
	sort.Strings(out)
	return out
}

// enableFreeProviders activa en FreeLLMAPI todos los proveedores gratuitos que
// no necesitan clave. Devuelve false si FreeLLMAPI aún no responde.
func (a *AppManager) enableFreeProviders() bool {
	port := a.freePort()
	token := freeSession(port)
	if token == "" {
		return false
	}
	var list struct {
		Providers []freeProvider `json:"providers"`
	}
	if code, err := freeAPI("GET", port, token, "/api/keys/providers", nil, &list); err != nil || code != 200 {
		return false
	}
	c := a.cfg
	c.mu.RLock()
	prev := append([]string(nil), c.FreeLLMAPIProviders...)
	c.mu.RUnlock()
	done := append([]string(nil), prev...)
	// Los que ya están configurados también cuentan como hechos: si el
	// usuario los quita después, no se vuelven a poner.
	for _, p := range list.Providers {
		if p.Keyless && p.Configured {
			done = append(done, p.Platform)
		}
	}
	for _, platform := range keylessToEnable(list.Providers, prev) {
		code, err := freeAPI("POST", port, token, "/api/keys", map[string]string{"platform": platform}, nil)
		if err == nil && code/100 == 2 {
			done = append(done, platform)
		}
	}
	done = keylessDedup(done)
	c.mu.Lock()
	changed := len(done) != len(c.FreeLLMAPIProviders)
	c.FreeLLMAPIProviders = done
	c.mu.Unlock()
	if changed {
		_ = c.Save()
	}
	return true
}

func keylessDedup(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}
