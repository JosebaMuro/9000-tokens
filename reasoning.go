package main

import (
	"fmt"
	"strings"
)

// Niveles de razonamiento. Con el modelo «auto» cada nivel usa una estrategia
// de enrutado de FreeLLMAPI (ver «Routing strategies» en su documentación):
//
//	bajo  → auto:fast      (los modelos más rápidos)       + reasoning_effort low
//	medio → auto:balanced  (equilibrio fiabilidad/velocidad/inteligencia) + medium
//	alto  → auto:smart     (los modelos más inteligentes)  + high
//
// Con un modelo concreto se respeta ese modelo y solo se envía reasoning_effort,
// que FreeLLMAPI pasa a los proveedores que lo admiten.
var reasoningLevels = []string{"bajo", "medio", "alto"}

var levelRoutes = map[string][2]string{
	"bajo":  {"auto:fast", "low"},
	"medio": {"auto:balanced", "medium"},
	"alto":  {"auto:smart", "high"},
}

// normLevel acepta el nivel en español o inglés; devuelve "" si no lo reconoce.
func normLevel(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "bajo", "b", "low", "l", "rápido", "rapido", "fast":
		return "bajo"
	case "medio", "m", "medium", "med", "normal", "balanced":
		return "medio"
	case "alto", "a", "high", "h", "max", "smart", "listo":
		return "alto"
	}
	return ""
}

// levelDesc describe un nivel para la interfaz.
func levelDesc(l string) string {
	switch l {
	case "bajo":
		return "rápido: modelos veloces, piensa poco"
	case "alto":
		return "a fondo: los modelos más inteligentes"
	}
	return "equilibrado: buena calidad sin esperar mucho"
}

// isAutoModel indica si el modelo configurado deja la elección a FreeLLMAPI.
func isAutoModel(m string) bool {
	m = strings.ToLower(strings.TrimSpace(m))
	return m == "" || m == "auto"
}

// Reasoning devuelve el nivel de razonamiento en uso.
func (c *Core) Reasoning() string {
	c.cfg.mu.RLock()
	defer c.cfg.mu.RUnlock()
	if l := normLevel(c.cfg.Reasoning); l != "" {
		return l
	}
	return "medio"
}

// SetReasoning cambia el nivel de razonamiento y lo guarda.
func (c *Core) SetReasoning(l string) error {
	n := normLevel(l)
	if n == "" {
		return fmt.Errorf("nivel no válido: usa bajo, medio o alto")
	}
	c.cfg.mu.Lock()
	c.cfg.Reasoning = n
	c.cfg.mu.Unlock()
	return c.cfg.Save()
}

// requestModel da el modelo y el reasoning_effort que se envían a FreeLLMAPI.
func (c *Core) requestModel() (model, effort string) {
	r := levelRoutes[c.Reasoning()]
	m := c.model()
	if isAutoModel(m) {
		return r[0], r[1]
	}
	return m, r[1]
}

// modelLabel es el texto corto del modelo para la interfaz.
func (c *Core) modelLabel() string {
	if c.iaMotor("chat") == "local" {
		if u, mdl := c.ownServer(); u != "" {
			return "IA local · " + orDash(mdl)
		}
		if m := findLocalModel(c.localModelID("chat")); m != nil {
			return "IA local · " + m.Name
		}
	}
	m := c.model()
	if isAutoModel(m) {
		return "auto · " + c.Reasoning()
	}
	return m
}
