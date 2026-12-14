package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Aislamiento (1.8.0): los comandos de la IA se ejecutan dentro de una
// «caja» para que pueda instalar paquetes y romper cosas sin tocar el
// sistema del usuario. Según el sistema:
//
//   - bwrap (Linux): bubblewrap. Todo el sistema se ve en solo lectura, la
//     carpeta del proyecto se puede escribir y la carpeta personal se cambia
//     por una propia de la caja (pip install --user, npm -g… van ahí).
//   - contenedor (Linux): un contenedor de podman o docker por proyecto
//     (Debian), con la carpeta del proyecto montada. Puede usar apt.
//   - proot (Termux): un Debian con proot-distro, aislado de Termux.
//   - windows: Windows Sandbox, una máquina virtual desechable de Windows
//     10/11 Pro con la carpeta de proyectos compartida.
//   - android: la app de Android ya está aislada por el sistema.
//
// Con el aislamiento activo, la IA no pide permiso para ejecutar comandos
// (salvo que el usuario lo quiera así en Ajustes).

const (
	sbAuto = ""   // usar la caja si hay una lista sin preparar nada
	sbOn   = "si" // usar siempre una caja (se prepara si hace falta)
	sbOff  = "no" // nunca

	defaultSandboxImage = "debian:stable-slim"
	prootDistro         = "debian"
)

var activeCfg atomic.Pointer[Config]

// SandboxOption es una forma de aislar disponible (o no) en este equipo.
type SandboxOption struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Available bool   `json:"available"` // se puede usar en este equipo
	Ready     bool   `json:"ready"`     // ya está preparada
	Detail    string `json:"detail"`
}

// SandboxStatus es lo que ven las interfaces.
type SandboxStatus struct {
	Mode      string          `json:"mode"` // "", "si", "no"
	Kind      string          `json:"kind"` // la que se usa ahora ("" = ninguna)
	Name      string          `json:"name"`
	Active    bool            `json:"active"`
	Ask       bool            `json:"ask"`     // pedir permiso aunque esté aislado
	Network   bool            `json:"network"` // la caja tiene internet
	Note      string          `json:"note"`
	Options   []SandboxOption `json:"options"`
	Preparing bool            `json:"preparing"`
}

var sbNames = map[string]string{
	"bwrap":      "Caja de Linux (bubblewrap)",
	"contenedor": "Contenedor (podman/docker)",
	"proot":      "Debian aislado (proot-distro)",
	"windows":    "Windows Sandbox",
	"android":    "Aislamiento de Android",
}

func sandboxHome() string { return filepath.Join(dataDir(), "aislamiento", "home") }

// ---------- Qué hay en este equipo ----------

var sbProbe struct {
	sync.Mutex
	at   time.Time
	opts []SandboxOption
}

func isAndroidApp() bool {
	return isTermuxRuntime() && !isTermux() || runtime.GOOS == "android" && !isTermux()
}

func sandboxOptions() []SandboxOption {
	sbProbe.Lock()
	defer sbProbe.Unlock()
	if time.Since(sbProbe.at) < 30*time.Second && sbProbe.opts != nil {
		return sbProbe.opts
	}
	var out []SandboxOption
	switch {
	case isAndroidApp():
		out = append(out, SandboxOption{Kind: "android", Available: true, Ready: true,
			Detail: "La app ya vive en su propia caja de Android: los comandos no pueden tocar el sistema ni otras apps."})
	case isTermux():
		o := SandboxOption{Kind: "proot"}
		if which("proot-distro") != "" {
			o.Available = true
			o.Ready = prootReady()
			o.Detail = "Debian dentro de Termux: puede usar apt sin tocar Termux."
			if !o.Ready {
				o.Detail += " Falta descargarlo (unos 100 MB): pulsa Preparar."
			}
		} else {
			o.Available = true
			o.Detail = "Se instala con pkg install proot-distro y luego Debian (unos 100 MB): pulsa Preparar."
		}
		out = append(out, o)
	case runtime.GOOS == "linux":
		b := SandboxOption{Kind: "bwrap"}
		if p := which("bwrap"); p != "" {
			if err := exec.Command(p, "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc", "true").Run(); err == nil {
				b.Available, b.Ready = true, true
				b.Detail = "Ligera e instantánea: el sistema se ve en solo lectura y solo se escribe en la carpeta del proyecto."
			} else {
				b.Detail = "bubblewrap está instalado pero el sistema no le deja crear cajas (espacios de nombres de usuario desactivados)."
			}
		} else {
			b.Detail = "Instala bubblewrap (sudo apt install bubblewrap, dnf install bubblewrap…)."
		}
		out = append(out, b)
		out = append(out, containerOption())
	case runtime.GOOS == "darwin":
		out = append(out, containerOption())
	case runtime.GOOS == "windows":
		o := SandboxOption{Kind: "windows"}
		if wsbExe() != "" {
			o.Available, o.Ready = true, true
			o.Detail = "Máquina virtual desechable de Windows: se abre en una ventana y comparte solo la carpeta de proyectos."
		} else {
			o.Detail = "Activa «Espacio aislado de Windows» (Windows 10/11 Pro o Enterprise): en PowerShell como administrador, Enable-WindowsOptionalFeature -Online -FeatureName Containers-DisposableClientVM, y reinicia."
		}
		out = append(out, o)
	}
	for i := range out {
		out[i].Name = sbNames[out[i].Kind]
	}
	sbProbe.opts, sbProbe.at = out, time.Now()
	return out
}

func forgetSandboxProbe() {
	sbProbe.Lock()
	sbProbe.opts = nil
	sbProbe.Unlock()
}

func containerRuntime() string {
	for _, n := range []string{"podman", "docker"} {
		if p := which(n); p != "" {
			return p
		}
	}
	return ""
}

func containerOption() SandboxOption {
	o := SandboxOption{Kind: "contenedor"}
	rt := containerRuntime()
	if rt == "" {
		o.Detail = "Instala podman (recomendado) o docker."
		return o
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, rt, "info").Run(); err != nil {
		o.Detail = filepath.Base(rt) + " está instalado pero no responde (¿el servicio está parado o falta permiso?)."
		return o
	}
	o.Available = true
	img := sandboxImage()
	o.Ready = exec.CommandContext(ctx, rt, "image", "inspect", img).Run() == nil
	o.Detail = "Un " + img + " por proyecto con " + filepath.Base(rt) + ": puede instalar paquetes con apt."
	if !o.Ready {
		o.Detail += " Falta descargar la imagen: pulsa Preparar."
	}
	return o
}

func sandboxImage() string {
	if c := activeCfg.Load(); c != nil {
		c.mu.RLock()
		defer c.mu.RUnlock()
		if c.SandboxImage != "" {
			return c.SandboxImage
		}
	}
	return defaultSandboxImage
}

func sandboxCfg() (mode, kind string, ask, noNet bool) {
	c := activeCfg.Load()
	if c == nil {
		return sbOff, "", false, false // sin Core (pruebas, herramientas sueltas): sin caja
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.Sandbox, c.SandboxKind, c.SandboxAsk, c.SandboxNoNet
}

// chooseSandbox decide qué caja se usa con la configuración actual.
func chooseSandbox() (SandboxOption, bool) {
	mode, want, _, _ := sandboxCfg()
	if mode == sbOff {
		return SandboxOption{}, false
	}
	opts := sandboxOptions()
	pick := func(ok func(SandboxOption) bool) (SandboxOption, bool) {
		if want != "" {
			for _, o := range opts {
				if o.Kind == want && ok(o) {
					return o, true
				}
			}
		}
		for _, o := range opts {
			if ok(o) {
				return o, true
			}
		}
		return SandboxOption{}, false
	}
	if mode == sbOn {
		return pick(func(o SandboxOption) bool { return o.Available })
	}
	// Automático: solo las que no hay que preparar ni abren ventanas.
	return pick(func(o SandboxOption) bool {
		return o.Ready && (o.Kind == "bwrap" || o.Kind == "android" || o.Kind == "proot" || o.Kind == want && want != "")
	})
}

// SandboxState es el estado del aislamiento para las interfaces.
func SandboxState() SandboxStatus {
	mode, _, ask, noNet := sandboxCfg()
	st := SandboxStatus{Mode: mode, Ask: ask, Network: !noNet, Options: sandboxOptions()}
	sbSetup.Lock()
	st.Preparing = sbSetup.running
	sbSetup.Unlock()
	if o, ok := chooseSandbox(); ok {
		st.Kind, st.Name, st.Active = o.Kind, o.Name, true
		if !o.Ready {
			st.Note = "Se preparará la primera vez que la IA ejecute un comando (o pulsa Preparar)."
		}
	} else if mode == sbOff {
		st.Note = "Los comandos de la IA se ejecutan directamente en tu sistema."
	} else if mode == sbOn {
		st.Note = "No hay ninguna forma de aislar disponible en este equipo: los comandos no se ejecutarán hasta que haya una o cambies el ajuste."
	} else {
		st.Note = "No hay una caja lista en este equipo: los comandos se ejecutan en tu sistema (pidiendo permiso)."
	}
	return st
}

// sandboxSkipsAsk: con una caja de verdad activa, ejecutar comandos no pide permiso.
func sandboxSkipsAsk(name string) bool {
	switch name {
	case "run_command", "start_process", "run_code":
	default:
		return false
	}
	_, _, ask, _ := sandboxCfg()
	if ask {
		return false
	}
	o, ok := chooseSandbox()
	return ok && o.Kind != "android"
}

// ---------- Preparar ----------

var sbSetup struct {
	sync.Mutex
	running bool
	log     string
}

// PrepareSandbox deja lista la caja elegida (descargas incluidas).
func PrepareSandbox(ctx context.Context, ws string) (string, error) {
	o, ok := chooseSandbox()
	if !ok {
		// «Preparar» desde la interfaz con el modo automático: la primera disponible.
		for _, x := range sandboxOptions() {
			if x.Available || x.Kind == "proot" {
				o, ok = x, true
				break
			}
		}
	}
	if !ok {
		return "", errors.New("no hay ninguna forma de aislar disponible en este equipo")
	}
	sbSetup.Lock()
	if sbSetup.running {
		sbSetup.Unlock()
		return "", errors.New("ya se está preparando")
	}
	sbSetup.running = true
	sbSetup.Unlock()
	defer func() {
		sbSetup.Lock()
		sbSetup.running = false
		sbSetup.Unlock()
		forgetSandboxProbe()
	}()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	run := func(name string, args ...string) error {
		out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("%s %s: %v\n%s", filepath.Base(name), strings.Join(args, " "), err, short(strings.TrimSpace(string(out)), 800))
		}
		return nil
	}
	switch o.Kind {
	case "bwrap", "android", "windows":
		return o.Name + " no necesita preparación.", nil
	case "proot":
		if which("proot-distro") == "" {
			if err := run("pkg", "install", "-y", "proot-distro"); err != nil {
				return "", err
			}
		}
		if !prootReady() {
			if err := run("proot-distro", "install", prootDistro); err != nil {
				return "", err
			}
		}
		return "Debian aislado listo (proot-distro).", nil
	case "contenedor":
		rt := containerRuntime()
		if err := run(rt, "pull", sandboxImage()); err != nil {
			return "", err
		}
		if ws != "" {
			if _, err := ensureContainer(ctx, ws); err != nil {
				return "", err
			}
		}
		return "Contenedor listo (" + sandboxImage() + ").", nil
	}
	return "", errors.New("forma de aislar desconocida: " + o.Kind)
}

func prootReady() bool {
	pfx := os.Getenv("PREFIX")
	if pfx == "" {
		pfx = "/data/data/com.termux/files/usr"
	}
	for _, d := range []string{
		filepath.Join(pfx, "var", "lib", "proot-distro", "installed-rootfs", prootDistro),
	} {
		if st, err := os.Stat(filepath.Join(d, "bin")); err == nil && st.IsDir() {
			return true
		}
		if _, err := os.Lstat(filepath.Join(d, "usr", "bin")); err == nil {
			return true
		}
	}
	return false
}

// ---------- Ejecutar dentro de la caja ----------

// sandboxedCmd prepara el comando (sin arrancarlo) dentro de la caja activa.
// kind = "" si se ejecuta directamente en el sistema; "windows" devuelve cmd
// nil (lo ejecuta el puente de Windows Sandbox).
func sandboxedCmd(ctx context.Context, ws, command string) (*exec.Cmd, string, error) {
	env := cmdEnv(ws)
	o, ok := chooseSandbox()
	mode, _, _, noNet := sandboxCfg()
	if !ok {
		if mode == sbOn {
			return nil, "", errors.New("el aislamiento está activado en Ajustes pero no hay ninguna caja disponible en este equipo. Pide al usuario que instale una (Ajustes → Ordenador de la IA) o que lo desactive")
		}
		return directCmd(ws, command, env), "", nil
	}
	if !o.Ready && o.Kind != "android" {
		if _, err := PrepareSandbox(ctx, ws); err != nil {
			return nil, "", fmt.Errorf("no se pudo preparar el aislamiento (%s): %v", o.Name, err)
		}
	}
	switch o.Kind {
	case "android":
		return directCmd(ws, command, env), "android", nil
	case "bwrap":
		return bwrapCmd(ws, command, env, noNet), "bwrap", nil
	case "contenedor":
		name, err := ensureContainer(ctx, ws)
		if err != nil {
			return nil, "", err
		}
		args := []string{"exec", "-i", "-w", ws}
		for _, e := range sandboxPassEnv(env) {
			args = append(args, "-e", e)
		}
		args = append(args, name, "sh", "-c", command)
		cmd := exec.Command(containerRuntime(), args...)
		cmd.Env = os.Environ()
		cmd.Dir = ws
		return cmd, "contenedor", nil
	case "proot":
		var sb strings.Builder
		for _, e := range sandboxPassEnv(env) {
			k, v, _ := strings.Cut(e, "=")
			sb.WriteString("export " + k + "=" + shQuote(v) + "; ")
		}
		script := sb.String() + "cd " + shQuote(ws) + " && " + command
		args := []string{"login", prootDistro, "--isolated", "--bind", ws + ":" + ws, "--", "/bin/sh", "-c", script}
		cmd := exec.Command(which("proot-distro"), args...)
		cmd.Env = os.Environ()
		cmd.Dir = ws
		return cmd, "proot", nil
	case "windows":
		return nil, "windows", nil
	}
	return directCmd(ws, command, env), "", nil
}

func directCmd(ws, command string, env []string) *exec.Cmd {
	prog, args, _ := shellCmd(command)
	cmd := exec.Command(prog, args...)
	cmd.Dir = ws
	cmd.Env = env
	return cmd
}

// sandboxPassEnv: variables que se pasan a una caja con su propio sistema
// (contenedor, proot): las del proyecto y los secretos, no el PATH del host.
func sandboxPassEnv(env []string) []string {
	var out []string
	for _, e := range env {
		k, _, _ := strings.Cut(e, "=")
		switch {
		case k == "INFINITO_PROJECT_DIR", k == "PAGER", k == "GIT_PAGER", k == "GIT_TERMINAL_PROMPT",
			k == "DEBIAN_FRONTEND", k == "CI", k == "NO_COLOR", k == "TERM":
			out = append(out, e)
		}
	}
	return append(out, secretEnv()...)
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func bwrapCmd(ws, command string, env []string, noNet bool) *exec.Cmd {
	home, _ := os.UserHomeDir()
	sbHome := sandboxHome()
	_ = os.MkdirAll(sbHome, 0o755)
	args := []string{"--die-with-parent", "--new-session", "--unshare-pid", "--unshare-ipc", "--unshare-uts",
		"--hostname", "infinito",
		"--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc", "--tmpfs", "/tmp"}
	if noNet {
		args = append(args, "--unshare-net")
	}
	if home != "" && home != "/" {
		// La carpeta personal del usuario no se ve: la caja tiene la suya.
		args = append(args, "--bind", sbHome, home)
	}
	// Lo que Infinito trae (Node, Python, git) y la carpeta del proyecto.
	if rt := filepath.Join(dataDir(), "runtime"); dirExists(rt) {
		args = append(args, "--ro-bind", rt, rt)
	}
	if sh := shimDir(); dirExists(sh) {
		args = append(args, "--ro-bind", sh, sh)
	}
	args = append(args, "--bind", ws, ws, "--chdir", ws)
	if tmp := os.Getenv("TMPDIR"); tmp != "" && tmp != "/tmp" {
		args = append(args, "--setenv", "TMPDIR", "/tmp")
	}
	prog, sargs, _ := shellCmd(command)
	args = append(append(args, prog), sargs...)
	cmd := exec.Command(which("bwrap"), args...)
	cmd.Dir = ws
	cmd.Env = env
	return cmd
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// ---------- Contenedor ----------

func containerName(ws string) string {
	h := sha256.Sum256([]byte(ws))
	return "infinito-" + hex.EncodeToString(h[:])[:12]
}

var containerMu sync.Mutex

// ensureContainer arranca (o crea) el contenedor del proyecto.
func ensureContainer(ctx context.Context, ws string) (string, error) {
	containerMu.Lock()
	defer containerMu.Unlock()
	rt := containerRuntime()
	if rt == "" {
		return "", errors.New("no hay podman ni docker")
	}
	name := containerName(ws)
	out, err := exec.CommandContext(ctx, rt, "inspect", "-f", "{{.State.Running}}", name).Output()
	if err == nil {
		if strings.TrimSpace(string(out)) == "true" {
			return name, nil
		}
		if o, err := exec.CommandContext(ctx, rt, "start", name).CombinedOutput(); err != nil {
			return "", fmt.Errorf("no arranca el contenedor: %v %s", err, short(string(o), 300))
		}
		return name, nil
	}
	_, _, _, noNet := sandboxCfg()
	args := []string{"run", "-d", "--name", name, "--hostname", "infinito", "--init",
		"-v", ws + ":" + ws, "-w", ws, "--label", "infinito=1"}
	if noNet {
		args = append(args, "--network", "none")
	}
	if strings.Contains(filepath.Base(rt), "podman") {
		args = append(args, "--userns=keep-id:uid=0,gid=0")
	}
	args = append(args, sandboxImage(), "sleep", "infinity")
	if o, err := exec.CommandContext(ctx, rt, args...).CombinedOutput(); err != nil {
		// Podman antiguo no entiende keep-id con uid: sin él.
		if strings.Contains(string(o), "keep-id") {
			for i, a := range args {
				if strings.HasPrefix(a, "--userns=") {
					args = append(args[:i], args[i+1:]...)
					break
				}
			}
			o, err = exec.CommandContext(ctx, rt, args...).CombinedOutput()
		}
		if err != nil {
			return "", fmt.Errorf("no se pudo crear el contenedor: %v %s", err, short(string(o), 400))
		}
	}
	return name, nil
}

// fixOwnership: con docker «de root», lo que crea el contenedor queda a
// nombre de root; se devuelve al usuario para que pueda tocarlo después.
func fixOwnership(ws string) {
	rt := containerRuntime()
	if runtime.GOOS != "linux" || os.Getuid() == 0 || !strings.Contains(filepath.Base(rt), "docker") {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	_ = exec.CommandContext(ctx, rt, "exec", containerName(ws), "chown", "-R",
		strconv.Itoa(os.Getuid())+":"+strconv.Itoa(os.Getgid()), ws).Run()
}

// RemoveSandboxContainer borra el contenedor de un proyecto (al borrarlo o
// para empezar de cero).
func RemoveSandboxContainer(ws string) {
	rt := containerRuntime()
	if rt == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, rt, "rm", "-f", containerName(ws)).Run()
}

// sandboxPrompt explica a la IA dónde se ejecutan sus comandos.
func sandboxPrompt() string {
	o, ok := chooseSandbox()
	if !ok {
		return ""
	}
	_, _, ask, noNet := sandboxCfg()
	s := "\n\n## Aislamiento\nTus comandos (run_command, start_process, run_code) se ejecutan dentro de una caja aislada: " + o.Name + ". "
	switch o.Kind {
	case "bwrap":
		s += "Todo el sistema se ve en solo lectura; solo puedes escribir en la carpeta del proyecto y en tu propia carpeta personal ($HOME de la caja, que se conserva). No puedes usar sudo ni apt: instala con pip install --user, npm install (local o con prefix en $HOME), o descarga binarios a la carpeta del proyecto."
	case "contenedor":
		s += "Es un Debian (" + sandboxImage() + ") propio de este proyecto, con la carpeta del proyecto montada en la misma ruta. Eres root dentro: instala lo que necesites con apt-get install -y (haz apt-get update la primera vez). Los programas del sistema del usuario no están ahí."
	case "proot":
		s += "Es un Debian dentro de Termux (proot-distro) con la carpeta del proyecto montada en la misma ruta: instala con apt-get install -y (apt-get update la primera vez)."
	case "windows":
		s += "Es Windows Sandbox: una máquina virtual de Windows desechable. La carpeta del proyecto está compartida (lo que escribas ahí se queda); el resto se pierde al cerrarla. Usa sintaxis de PowerShell. Puedes instalar programas sin miedo."
	case "android":
		s += "Es la propia caja de Android de la app: no puedes tocar el sistema ni otras apps."
	}
	if o.Kind != "android" {
		s += " Fuera de la carpeta del proyecto no puedes cambiar nada del usuario: si te pide trabajar con sus archivos de otra carpeta, pídele que los copie al proyecto o que desactive el aislamiento en Ajustes."
	}
	if noNet {
		s += " La caja no tiene internet (usa web_search, fetch_url y download_file, que sí lo tienen)."
	}
	if !ask && o.Kind != "android" {
		s += " Por estar aislado, no necesitas pedir permiso para ejecutar comandos."
	}
	return s
}
