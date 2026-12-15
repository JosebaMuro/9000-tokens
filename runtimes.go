package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Entornos listos para usar (1.8.0): el paquete offline trae, además de
// Node.js, Python y git (Windows: Python embebible + MinGit; Linux: Python
// de python-build-standalone; Android: los paquetes de Termux). Se añaden
// al final del PATH de los comandos de la IA, así que si el usuario tiene
// los suyos se usan esos. Si no hay ningún git, `infinito git` hace de git
// (con go-git) a través de un pequeño lanzador en <datos>/shims.

// Runtime describe un entorno para las interfaces y system_info.
type Runtime struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Bundled bool   `json:"bundled"` // viene con Infinito
	Version string `json:"version,omitempty"`
}

func termuxUsr() string { return filepath.Join(dataDir(), "runtime", "termux", "usr") }

func bundledPython() string {
	r := filepath.Join(dataDir(), "runtime")
	var cands []string
	switch {
	case isTermuxRuntime():
		cands = []string{filepath.Join(termuxUsr(), "bin", "python3"), filepath.Join(termuxUsr(), "bin", "python")}
	case runtime.GOOS == "windows":
		cands = []string{filepath.Join(r, "python", "python.exe")}
	default:
		cands = []string{filepath.Join(r, "python", "bin", "python3")}
	}
	for _, c := range cands {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

func bundledGit() string {
	r := filepath.Join(dataDir(), "runtime")
	var c string
	switch {
	case isTermuxRuntime():
		c = filepath.Join(termuxUsr(), "bin", "git")
	case runtime.GOOS == "windows":
		c = filepath.Join(r, "git", "cmd", "git.exe")
	default:
		c = filepath.Join(r, "git", "bin", "git")
	}
	if _, err := os.Stat(c); err == nil {
		return c
	}
	return ""
}

// bundledFFmpeg: el ffmpeg de Termux que viene en el paquete de Android
// (lo usa el generador de avatares para los clips MP4).
func bundledFFmpeg() string {
	if !isTermuxRuntime() {
		return ""
	}
	if c := filepath.Join(termuxUsr(), "bin", "ffmpeg"); isFile(c) {
		return c
	}
	return ""
}

// runtimeBinDirs son las carpetas que se añaden al final del PATH.
func runtimeBinDirs() []string {
	var out []string
	add := func(p string) {
		if p != "" && dirExists(p) {
			out = append(out, p)
		}
	}
	if nodeInstalled() && !isTermuxRuntime() {
		add(filepath.Dir(nodeBin()))
	}
	r := filepath.Join(dataDir(), "runtime")
	if runtime.GOOS == "windows" {
		add(filepath.Join(r, "python"))
		add(filepath.Join(r, "python", "Scripts"))
		add(filepath.Join(r, "git", "cmd"))
	} else if !isTermuxRuntime() {
		add(filepath.Join(r, "python", "bin"))
		add(filepath.Join(r, "git", "bin"))
	}
	if ensureGitShim() {
		add(shimDir())
	}
	return out
}

// runtimeEnv: variables que necesitan los entornos incluidos.
func runtimeEnv() []string {
	var env []string
	if isTermuxRuntime() && !isTermux() {
		usr := termuxUsr()
		if bundledPython() != "" {
			env = append(env, "PYTHONHOME="+usr, "PYTHONDONTWRITEBYTECODE=1")
		}
		if bundledGit() != "" {
			env = append(env, "GIT_EXEC_PATH="+filepath.Join(usr, "libexec", "git-core"),
				"GIT_TEMPLATE_DIR="+filepath.Join(usr, "share", "git-core", "templates"),
				"GIT_CONFIG_NOSYSTEM=1")
			if cert := filepath.Join(usr, "etc", "tls", "cert.pem"); isFile(cert) {
				env = append(env, "GIT_SSL_CAINFO="+cert)
			}
		}
	}
	if runtime.GOOS != "windows" && bundledPython() != "" {
		// pip install --user va a la carpeta personal (la de la caja si está aislado).
		env = append(env, "PIP_DISABLE_PIP_VERSION_CHECK=1")
	}
	return env
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func shimDir() string { return filepath.Join(dataDir(), "shims") }

// ensureGitShim crea el lanzador de `infinito git` si no hay ningún git.
// Devuelve si hace falta añadirlo al PATH.
func ensureGitShim() bool {
	if lookTool("git") != "" || bundledGit() != "" {
		return false
	}
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	dir := shimDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false
	}
	var name, body string
	if runtime.GOOS == "windows" {
		name, body = "git.cmd", "@\""+exe+"\" git %*\r\n"
	} else {
		sh := "/bin/sh"
		if !isFile(sh) {
			sh = "/system/bin/sh"
		}
		name, body = "git", "#!"+sh+"\nexec "+shQuote(exe)+" git \"$@\"\n"
	}
	p := filepath.Join(dir, name)
	if b, err := os.ReadFile(p); err == nil && string(b) == body {
		return true
	}
	return os.WriteFile(p, []byte(body), 0o755) == nil
}

// Runtimes lista los lenguajes y herramientas que tiene la IA.
func Runtimes() []Runtime {
	var out []Runtime
	add := func(name, sys, bundled string) {
		r := Runtime{Name: name}
		switch {
		case sys != "":
			r.Path = sys
		case bundled != "":
			r.Path, r.Bundled = bundled, true
		}
		out = append(out, r)
	}
	nb := ""
	if nodeInstalled() {
		nb = nodeBin()
	}
	pyBundled := bundledPython()
	gitBundled := bundledGit()
	sysNode, sysPy, sysGit := "", "", ""
	if !isTermuxRuntime() || isTermux() {
		sysNode = lookTool("node")
		sysPy = lookTool("python3", "python", "py")
		sysGit = lookTool("git")
	}
	add("Node.js", sysNode, nb)
	add("Python", sysPy, pyBundled)
	if sysGit == "" && gitBundled == "" {
		out = append(out, Runtime{Name: "git", Path: "infinito git (integrado, go-git)", Bundled: true})
	} else {
		add("git", sysGit, gitBundled)
	}
	if ff := ffmpegPath(); ff != "" {
		out = append(out, Runtime{Name: "ffmpeg", Path: ff, Bundled: ff == bundledFFmpeg()})
	}
	return out
}

// runtimesPrompt dice a la IA qué lenguajes tiene a mano.
func runtimesPrompt() string {
	var parts []string
	for _, r := range Runtimes() {
		if r.Path == "" {
			continue
		}
		s := r.Name
		if r.Bundled {
			s += " (incluido con Infinito)"
		}
		parts = append(parts, s)
	}
	if len(parts) == 0 {
		return ""
	}
	s := " Tienes listos: " + strings.Join(parts, ", ") + "."
	if isTermuxRuntime() && !isTermux() && bundledPython() != "" {
		s += " Usa `python3 -m pip install --user PAQUETE` (no el comando pip suelto)."
	}
	return s
}

// computerPrompt explica las capacidades de la 1.8.0.
func computerPrompt() string {
	return `

## Trabajar como en tu ordenador
- Procesos largos o servidores: arráncalos con start_process (o run_command con background=true), sigue trabajando y consulta process_output (puede esperar a un texto con wait_for_text). No bloquees el chat esperando a un servidor.
- Comprueba lo que haces con screenshot: abre la web o el HTML que has creado y mira si se ve bien (o captura el escritorio).
- Antes de cada cambio en la carpeta se guarda una instantánea: si rompes algo, mira snapshots (diff/restore). El usuario también puede deshacer con un botón.
- Historial: project_history te dice lo que se hizo en conversaciones anteriores de este proyecto; guarda con remember lo que convenga recordar y ordénalo con memory.`
}

func runtimesInfo() string {
	var sb strings.Builder
	for _, r := range Runtimes() {
		p := r.Path
		if p == "" {
			p = "no"
		} else if r.Bundled {
			p += " (incluido)"
		}
		fmt.Fprintf(&sb, "- %s: %s\n", r.Name, p)
	}
	return sb.String()
}
