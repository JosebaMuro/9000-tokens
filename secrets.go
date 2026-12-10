package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Secretos: claves de API, contraseñas y tokens que la IA necesita para
// automatizar (correo, Telegram, APIs…). Se guardan aparte, en
// <config>/secretos.json con permisos solo para el usuario, nunca se le
// enseñan a la IA y se quitan de lo que devuelven las herramientas. Se usan
// escribiendo {{secret:NOMBRE}} en comandos, peticiones HTTP o código, y los
// programas los tienen también como variables de entorno con su nombre.

var secretsMu sync.Mutex

var secretNameRe = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)
var secretRefRe = regexp.MustCompile(`\{\{\s*secret:([A-Za-z0-9_]+)\s*\}\}`)

func secretsPath() string { return filepath.Join(configDir(), "secretos.json") }

func loadSecrets() map[string]string {
	secretsMu.Lock()
	defer secretsMu.Unlock()
	return loadSecretsLocked()
}

func loadSecretsLocked() map[string]string {
	m := map[string]string{}
	if b, err := os.ReadFile(secretsPath()); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func saveSecretsLocked(m map[string]string) error {
	if err := os.MkdirAll(configDir(), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(m, "", " ")
	return os.WriteFile(secretsPath(), b, 0o600)
}

func normSecretName(n string) string {
	return strings.ToUpper(strings.TrimSpace(strings.ReplaceAll(n, "-", "_")))
}

// secret devuelve un secreto (o la variable de entorno con ese nombre).
func secret(name string) string {
	name = normSecretName(name)
	if v := loadSecrets()[name]; v != "" {
		return v
	}
	return os.Getenv(name)
}

// expandSecrets cambia {{secret:NOMBRE}} por su valor.
func expandSecrets(s string) (string, error) {
	if !strings.Contains(s, "{{") {
		return s, nil
	}
	m := loadSecrets()
	var missing []string
	out := secretRefRe.ReplaceAllStringFunc(s, func(ref string) string {
		n := normSecretName(secretRefRe.FindStringSubmatch(ref)[1])
		if v, ok := m[n]; ok {
			return v
		}
		if v := os.Getenv(n); v != "" {
			return v
		}
		missing = append(missing, n)
		return ref
	})
	if len(missing) > 0 {
		return out, fmt.Errorf("no hay ningún secreto %s: pídeselo al usuario y guárdalo con secrets (action=set)", strings.Join(missing, ", "))
	}
	return out, nil
}

// expandSecretsAny expande dentro de cadenas de un JSON cualquiera.
func expandSecretsAny(v any) (any, error) {
	switch x := v.(type) {
	case string:
		return expandSecrets(x)
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			r, err := expandSecretsAny(e)
			if err != nil {
				return nil, err
			}
			out[k] = r
		}
		return out, nil
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			r, err := expandSecretsAny(e)
			if err != nil {
				return nil, err
			}
			out[i] = r
		}
		return out, nil
	}
	return v, nil
}

// redactSecrets quita los valores de los secretos de un texto.
func redactSecrets(s string) string {
	m := loadSecrets()
	if len(m) == 0 {
		return s
	}
	names := make([]string, 0, len(m))
	for k := range m {
		names = append(names, k)
	}
	// Los más largos primero, por si uno contiene a otro.
	sort.Slice(names, func(i, j int) bool { return len(m[names[i]]) > len(m[names[j]]) })
	for _, k := range names {
		if v := m[k]; len(v) >= 4 {
			s = strings.ReplaceAll(s, v, "{{secret:"+k+"}}")
		}
	}
	return s
}

// secretEnv son los secretos como variables de entorno.
func secretEnv() []string {
	var env []string
	for k, v := range loadSecrets() {
		env = append(env, k+"="+v)
	}
	sort.Strings(env)
	return env
}

func secretsTool(a map[string]any) (string, bool) {
	secretsMu.Lock()
	defer secretsMu.Unlock()
	m := loadSecretsLocked()
	name := normSecretName(argStr(a, "name"))
	switch act := argStr(a, "action"); act {
	case "list", "":
		if len(m) == 0 {
			return "No hay secretos guardados.", true
		}
		var names []string
		for k := range m {
			names = append(names, k)
		}
		sort.Strings(names)
		return "Secretos guardados (los valores no se enseñan): " + strings.Join(names, ", ") +
			"\nÚsalos como {{secret:NOMBRE}} o como variable de entorno $NOMBRE en comandos y código.", true
	case "set":
		if !secretNameRe.MatchString(name) {
			return "El nombre tiene que ser en mayúsculas, con letras, números y _ (por ejemplo TELEGRAM_BOT_TOKEN).", false
		}
		v := argStr(a, "value")
		if v == "" {
			return "Falta value.", false
		}
		m[name] = v
		if err := saveSecretsLocked(m); err != nil {
			return err.Error(), false
		}
		return "Guardado el secreto " + name + ". Úsalo como {{secret:" + name + "}}.", true
	case "delete":
		if _, ok := m[name]; !ok {
			return "No hay ningún secreto " + name + ".", false
		}
		delete(m, name)
		if err := saveSecretsLocked(m); err != nil {
			return err.Error(), false
		}
		return "Borrado el secreto " + name + ".", true
	case "check":
		if _, ok := m[name]; ok {
			return name + ": guardado.", true
		}
		if os.Getenv(name) != "" {
			return name + ": está como variable de entorno.", true
		}
		return name + ": no está.", true
	}
	return "action tiene que ser list, set, delete o check.", false
}
