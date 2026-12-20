package main

// Voz local (1.16.0): hablar y escuchar en el propio equipo, sin internet y
// sin FreeLLMAPI.
//
//   - Escuchar (voz a texto): whisper.cpp (whisper-cli) con un modelo Whisper.
//   - Hablar (texto a voz): sherpa-onnx con una voz Piper; si no está, la voz
//     del sistema (espeak-ng, Windows SAPI o «say» de macOS).
//
// El paquete offline trae los motores y los modelos en <datos>/runtime/voz
// (scripts/build-voz.sh). Se pueden añadir otros modelos en <config>/voz/
// whisper/ggml-*.bin y <config>/voz/piper/<voz>.onnx (+ tokens.txt y
// espeak-ng-data), que tienen preferencia.
//
// Para la TUI y la línea de órdenes también hace falta grabar del micrófono y
// reproducir audio: se usa lo que haya en cada sistema (PipeWire, PulseAudio,
// ALSA, ffmpeg, PowerShell en Windows, Termux:API) y, dentro del APK, la propia
// app de Android a través de un archivo que vigila (INFINITO_VOZ_FILE).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// VoiceInfo resume qué voz local hay en este equipo.
type VoiceInfo struct {
	Motor  string `json:"motor"`       // "local" (por defecto) o "freellmapi"
	Idioma string `json:"idioma"`      // idioma para escuchar ("es", "en"… o "auto")
	TTS    string `json:"tts"`         // motor local para hablar ("" = ninguno)
	STT    string `json:"stt"`         // motor local para escuchar ("" = ninguno)
	Rec    string `json:"grabadora"`   // cómo graba la TUI ("" = no puede)
	Play   string `json:"reproductor"` // cómo reproduce la TUI ("" = no puede)
}

func vozDir() string { return filepath.Join(dataDir(), "runtime", "voz") }

// vozModelDirs: primero los modelos del usuario y luego los del paquete.
func vozModelDirs() []string {
	return []string{filepath.Join(configDir(), "voz"), filepath.Join(vozDir(), "modelos")}
}

func exeName(n string) string {
	if runtime.GOOS == "windows" {
		return n + ".exe"
	}
	return n
}

// vozBin busca un motor en el paquete y, si no, en el PATH.
func vozBin(names ...string) string {
	for _, n := range names {
		if p := filepath.Join(vozDir(), "bin", exeName(n)); isFile(p) {
			return p
		}
	}
	// En la app de Android no hay PATH útil: solo lo del paquete.
	if os.Getenv("INFINITO_ANDROID_APP") != "" {
		return ""
	}
	for _, n := range names {
		if p := which(n); p != "" {
			return p
		}
	}
	return ""
}

func whisperBin() string { return vozBin("whisper-cli", "whisper-cpp") }
func sherpaTTSBin() string {
	return vozBin("sherpa-onnx-offline-tts")
}

// whisperModel: el primer ggml-*.bin (los más pequeños primero dentro de
// cada carpeta, porque van más rápido).
func whisperModel() string {
	for _, d := range vozModelDirs() {
		m, _ := filepath.Glob(filepath.Join(d, "whisper", "ggml-*.bin"))
		if len(m) > 0 {
			sort.Slice(m, func(i, j int) bool { return fileSize(m[i]) < fileSize(m[j]) })
			return m[0]
		}
	}
	return ""
}

func fileSize(p string) int64 {
	st, err := os.Stat(p)
	if err != nil {
		return 0
	}
	return st.Size()
}

// piperVoice devuelve el modelo, sus tokens y los datos de espeak-ng.
func piperVoice() (model, tokens, data string) {
	for _, d := range vozModelDirs() {
		m, _ := filepath.Glob(filepath.Join(d, "piper", "*.onnx"))
		sort.Strings(m)
		for _, x := range m {
			dir := filepath.Dir(x)
			t, e := filepath.Join(dir, "tokens.txt"), filepath.Join(dir, "espeak-ng-data")
			if isFile(t) && dirExists(e) {
				return x, t, e
			}
		}
	}
	return "", "", ""
}

// vozEnv: los motores del paquete necesitan sus bibliotecas (y, en Android,
// la libc++ de Termux que trae el paquete).
func vozEnv() []string {
	var out []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(e), "LD_LIBRARY_PATH=") {
			out = append(out, e)
		}
	}
	if runtime.GOOS == "windows" {
		return out
	}
	libs := []string{filepath.Join(vozDir(), "lib")}
	if isTermuxRuntime() {
		libs = append(libs, filepath.Join(termuxUsr(), "lib"))
	}
	if p := os.Getenv("LD_LIBRARY_PATH"); p != "" {
		libs = append(libs, p)
	}
	return append(out, "LD_LIBRARY_PATH="+strings.Join(libs, ":"))
}

func vozCmd(ctx context.Context, bin string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = vozEnv()
	hideConsole(cmd)
	return cmd
}

func vozThreads() string {
	n := runtime.NumCPU()
	if n > 4 {
		n = 4
	}
	if n < 1 {
		n = 1
	}
	return strconv.Itoa(n)
}

func runCapture(cmd *exec.Cmd) (string, error) {
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
		}
		return "", fmt.Errorf("%s: %v %s", filepath.Base(cmd.Path), err, short(lastLines(msg, 4), 400))
	}
	return out.String(), nil
}

func lastLines(s string, n int) string {
	l := strings.Split(strings.TrimSpace(s), "\n")
	if len(l) > n {
		l = l[len(l)-n:]
	}
	return strings.Join(l, " · ")
}

// ---------- Hablar ----------

// localTTSEngine dice qué motor local hablaría ("" = ninguno).
func localTTSEngine() string {
	if m, _, _ := piperVoice(); m != "" && sherpaTTSBin() != "" {
		return "Piper (" + strings.TrimSuffix(filepath.Base(m), ".onnx") + ")"
	}
	if os.Getenv("INFINITO_ANDROID_APP") == "" {
		if p := vozBin("espeak-ng", "espeak"); p != "" {
			return filepath.Base(strings.TrimSuffix(p, ".exe"))
		}
	}
	switch runtime.GOOS {
	case "windows":
		return "Windows (SAPI)"
	case "darwin":
		if which("say") != "" {
			return "macOS (say)"
		}
	}
	return ""
}

// localSpeak convierte el texto en un WAV con la voz local.
func localSpeak(ctx context.Context, text string) ([]byte, string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, "", errors.New("no hay nada que decir")
	}
	engine := localTTSEngine()
	if engine == "" {
		return nil, "", errors.New("no hay voz local en este equipo (la versión completa de Infinito la trae)")
	}
	f, err := os.CreateTemp("", "infinito-voz-*.wav")
	if err != nil {
		return nil, "", err
	}
	out := f.Name()
	f.Close()
	defer os.Remove(out)
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	switch {
	case strings.HasPrefix(engine, "Piper"):
		m, t, d := piperVoice()
		// El texto va como último argumento: que no empiece por «-».
		cmd := vozCmd(ctx, sherpaTTSBin(), "--vits-model="+m, "--vits-tokens="+t, "--vits-data-dir="+d,
			"--num-threads="+vozThreads(), "--output-filename="+out, " "+text)
		_, err = runCapture(cmd)
	case engine == "espeak-ng" || engine == "espeak":
		cmd := vozCmd(ctx, vozBin("espeak-ng", "espeak"), "-v", "es", "-w", out, "--stdin")
		cmd.Stdin = strings.NewReader(text)
		_, err = runCapture(cmd)
	case engine == "Windows (SAPI)":
		err = sapiSpeak(ctx, text, out)
	case engine == "macOS (say)":
		tf, e := writeTemp("infinito-voz-*.txt", text)
		if e != nil {
			return nil, "", e
		}
		defer os.Remove(tf)
		_, err = runCapture(vozCmd(ctx, "say", "-o", out, "--file-format=WAVE", "--data-format=LEI16@22050", "-f", tf))
	}
	if err != nil {
		return nil, engine, err
	}
	data, err := os.ReadFile(out)
	if err != nil {
		return nil, engine, err
	}
	if len(data) < 100 {
		return nil, engine, errors.New("la voz local no ha generado audio")
	}
	return data, engine, nil
}

func writeTemp(pattern, text string) (string, error) {
	f, err := os.CreateTemp("", pattern)
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(text)
	f.Close()
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// psScript lanza un guion de PowerShell sin ventana; los datos van en
// variables de entorno para no tener que escapar nada.
func psScript(ctx context.Context, script string, env ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	cmd.Env = append(os.Environ(), env...)
	hideConsole(cmd)
	return cmd
}

// sapiSpeak usa la voz de Windows (en español si hay alguna instalada).
func sapiSpeak(ctx context.Context, text, out string) error {
	tf, err := writeTemp("infinito-voz-*.txt", text)
	if err != nil {
		return err
	}
	defer os.Remove(tf)
	const ps = `Add-Type -AssemblyName System.Speech
$s = New-Object System.Speech.Synthesis.SpeechSynthesizer
$v = $s.GetInstalledVoices() | Where-Object { $_.Enabled -and $_.VoiceInfo.Culture.Name -like 'es*' } | Select-Object -First 1
if ($v) { $s.SelectVoice($v.VoiceInfo.Name) }
$s.SetOutputToWaveFile($env:INFINITO_VOZ_OUT)
$s.Speak([IO.File]::ReadAllText($env:INFINITO_VOZ_TXT, [Text.Encoding]::UTF8))
$s.Dispose()`
	_, err = runCapture(psScript(ctx, ps, "INFINITO_VOZ_OUT="+out, "INFINITO_VOZ_TXT="+tf))
	return err
}

// ---------- Escuchar ----------

func localSTTEngine() string {
	if whisperBin() != "" && whisperModel() != "" {
		return "Whisper (" + strings.TrimSuffix(strings.TrimPrefix(filepath.Base(whisperModel()), "ggml-"), ".bin") + ")"
	}
	return ""
}

var reNoise = regexp.MustCompile(`(?i)\[[^\]]*\]|\((m[uú]sica|music|risas|aplausos|silencio|inaudible)[^)]*\)|\*[^*]*\*`)

// whisperReads: formatos que whisper-cli abre sin ayuda.
var whisperReads = map[string]bool{".wav": true, ".mp3": true, ".flac": true, ".ogg": true}

// localTranscribe pasa a texto un archivo de audio (o vídeo, con ffmpeg).
func localTranscribe(ctx context.Context, path, lang string) (string, error) {
	bin, model := whisperBin(), whisperModel()
	if bin == "" || model == "" {
		return "", errors.New("no hay reconocimiento de voz local en este equipo (la versión completa de Infinito lo trae)")
	}
	if lang == "" {
		lang = "es"
	}
	in := path
	if !whisperReads[strings.ToLower(filepath.Ext(path))] {
		ff := ffmpegPath()
		if ff == "" {
			return "", errors.New("para este formato hace falta ffmpeg (graba en WAV, MP3, FLAC u OGG)")
		}
		f, err := os.CreateTemp("", "infinito-oido-*.wav")
		if err != nil {
			return "", err
		}
		in = f.Name()
		f.Close()
		defer os.Remove(in)
		cctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		_, err = runCapture(ffmpegCommand(cctx, ff, "-y", "-loglevel", "error", "-i", path, "-vn", "-ac", "1", "-ar", "16000", in))
		cancel()
		if err != nil {
			return "", err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	out, err := runCapture(vozCmd(ctx, bin, "-m", model, "-l", lang, "-t", vozThreads(), "-nt", "-np", "-f", in))
	if err != nil {
		return "", err
	}
	text := reNoise.ReplaceAllString(out, " ")
	text = strings.Join(strings.Fields(text), " ")
	return text, nil
}

// ---------- Opciones ----------

// VoiceMotor: "local" (por defecto) o "freellmapi".
func (c *Core) VoiceMotor() string {
	c.cfg.mu.RLock()
	defer c.cfg.mu.RUnlock()
	if c.cfg.VoiceEngine == "freellmapi" {
		return "freellmapi"
	}
	return "local"
}

func (c *Core) voiceLang() string {
	c.cfg.mu.RLock()
	defer c.cfg.mu.RUnlock()
	if c.cfg.VoiceLang == "" {
		return "es"
	}
	return c.cfg.VoiceLang
}

var reLang = regexp.MustCompile(`^([a-z]{2,3}|auto)$`)

// SetVoiceOptions elige el motor ("local" o "freellmapi") y el idioma para
// escuchar ("es", "en"… o "auto"). Un valor vacío deja el que había.
func (c *Core) SetVoiceOptions(motor, lang string) error {
	motor, lang = strings.ToLower(strings.TrimSpace(motor)), strings.ToLower(strings.TrimSpace(lang))
	if motor != "" && motor != "local" && motor != "freellmapi" {
		return errors.New("motor de voz desconocido: usa local o freellmapi")
	}
	if lang != "" && !reLang.MatchString(lang) {
		return errors.New("idioma no válido: usa un código como es, en, fr o auto")
	}
	c.cfg.mu.Lock()
	if motor == "local" {
		c.cfg.VoiceEngine = ""
	} else if motor != "" {
		c.cfg.VoiceEngine = motor
	}
	if lang == "es" {
		c.cfg.VoiceLang = ""
	} else if lang != "" {
		c.cfg.VoiceLang = lang
	}
	c.cfg.mu.Unlock()
	return c.cfg.Save()
}

// VoiceInfo: estado de la voz local para las interfaces.
func (c *Core) VoiceInfo() VoiceInfo {
	return VoiceInfo{Motor: c.VoiceMotor(), Idioma: c.voiceLang(), TTS: localTTSEngine(), STT: localSTTEngine(),
		Rec: recorderName(), Play: playerName()}
}

func (v VoiceInfo) String() string {
	or := func(s, no string) string {
		if s == "" {
			return no
		}
		return s
	}
	motor := "local (en este equipo)"
	if v.Motor == "freellmapi" {
		motor = "FreeLLMAPI (la voz local queda de reserva)"
	}
	return fmt.Sprintf("Voz: %s · hablar: %s · escuchar: %s · idioma: %s · micrófono: %s · altavoz: %s",
		motor, or(v.TTS, "no hay"), or(v.STT, "no hay"), v.Idioma, or(v.Rec, "no hay"), or(v.Play, "no hay"))
}

// Listen pasa a texto lo que se ha grabado (audio con su extensión). Usa
// Whisper local y, si no hay o falla, FreeLLMAPI (o al revés, según el motor).
func (c *Core) Listen(ctx context.Context, audio []byte, ext string) (string, string, error) {
	if len(audio) < 64 {
		return "", "", errors.New("no se ha grabado nada")
	}
	if ext == "" {
		ext = ".wav"
	}
	f, err := os.CreateTemp("", "infinito-oido-*"+ext)
	if err != nil {
		return "", "", err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(audio)
	f.Close()
	if err != nil {
		return "", "", err
	}
	return c.TranscribeFile(ctx, f.Name(), "")
}

// TranscribeFile pasa a texto un archivo. Devuelve también quién lo hizo.
func (c *Core) TranscribeFile(ctx context.Context, path, lang string) (string, string, error) {
	if lang == "" {
		lang = c.voiceLang()
	}
	local := func() (string, string, error) {
		t, err := localTranscribe(ctx, path, lang)
		return t, localSTTEngine(), err
	}
	remote := func() (string, string, error) {
		rl := lang
		if rl == "auto" {
			rl = ""
		}
		t, err := c.remoteTranscribe(ctx, path, rl)
		return t, "FreeLLMAPI", err
	}
	first, second := local, remote
	if c.VoiceMotor() == "freellmapi" || localSTTEngine() == "" {
		first, second = remote, local
	}
	t, via, err := first()
	if err == nil {
		return t, via, nil
	}
	if ctx.Err() != nil {
		return "", "", err
	}
	if t2, via2, err2 := second(); err2 == nil {
		return t2, via2, nil
	}
	return "", "", err
}

// speakLocalFirst: según el motor, la voz local o la de FreeLLMAPI primero.
func (c *Core) speakLocalFirst() bool { return c.VoiceMotor() == "local" && localTTSEngine() != "" }

// ---------- Grabar (TUI y línea de órdenes) ----------

// Recording es una grabación del micrófono en marcha.
type Recording struct {
	Via   string
	path  string // archivo final (WAV o, en Termux, M4A)
	cmd   *exec.Cmd
	stdin io.WriteCloser
	done  chan error
	stop  func() error // para grabadoras que se paran con otra orden
	start time.Time
}

type recMethod struct {
	name string
	ok   func() bool
	run  func(out string) (*Recording, error)
}

func recCmd(name, out string, args ...string) (*Recording, error) {
	cmd := exec.Command(name, args...)
	hideConsole(cmd)
	var errb bytes.Buffer
	cmd.Stderr = &errb
	stdin, _ := cmd.StdinPipe()
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	r := &Recording{path: out, cmd: cmd, stdin: stdin, done: make(chan error, 1), start: time.Now()}
	go func() {
		err := cmd.Wait()
		if err != nil && errb.Len() > 0 {
			err = fmt.Errorf("%v: %s", err, short(lastLines(errb.String(), 3), 300))
		}
		r.done <- err
	}()
	// Si la grabadora se cierra enseguida es que no puede usar el micrófono.
	select {
	case err := <-r.done:
		if err == nil {
			err = errors.New("la grabadora se ha cerrado sin grabar")
		}
		return nil, err
	case <-time.After(400 * time.Millisecond):
	}
	return r, nil
}

func recMethods() []recMethod {
	has := func(n string) func() bool { return func() bool { return which(n) != "" } }
	ff := func(format, input string) func(out string) (*Recording, error) {
		return func(out string) (*Recording, error) {
			return recCmd(ffmpegPath(), out, "-y", "-loglevel", "error", "-f", format, "-i", input, "-ac", "1", "-ar", "16000", out)
		}
	}
	if os.Getenv("INFINITO_VOZ_FILE") != "" {
		return []recMethod{{"micrófono de Android", func() bool { return true }, androidRecord}}
	}
	switch {
	case runtime.GOOS == "windows":
		return []recMethod{{"micrófono de Windows", func() bool { return which("powershell") != "" }, winRecord}}
	case isTermux():
		return []recMethod{{"Termux:API", has("termux-microphone-record"), termuxRecord}}
	case runtime.GOOS == "darwin":
		return []recMethod{
			{"sox", has("rec"), func(out string) (*Recording, error) {
				return recCmd("rec", out, "-q", "-c", "1", "-r", "16000", "-b", "16", out)
			}},
			{"ffmpeg", func() bool { return ffmpegPath() != "" }, ff("avfoundation", ":0")},
		}
	}
	return []recMethod{
		{"PipeWire", has("pw-record"), func(out string) (*Recording, error) {
			return recCmd("pw-record", out, "--rate", "16000", "--channels", "1", "--format", "s16", out)
		}},
		{"PulseAudio", has("parecord"), func(out string) (*Recording, error) {
			return recCmd("parecord", out, "--rate=16000", "--channels=1", "--format=s16le", "--file-format=wav", out)
		}},
		{"ALSA", has("arecord"), func(out string) (*Recording, error) {
			return recCmd("arecord", out, "-q", "-f", "S16_LE", "-r", "16000", "-c", "1", "-t", "wav", out)
		}},
		{"ffmpeg", func() bool { return ffmpegPath() != "" }, ff("pulse", "default")},
		{"sox", has("rec"), func(out string) (*Recording, error) {
			return recCmd("rec", out, "-q", "-c", "1", "-r", "16000", "-b", "16", out)
		}},
	}
}

func recorderName() string {
	for _, m := range recMethods() {
		if m.ok() {
			return m.name
		}
	}
	return ""
}

// StartRecording empieza a grabar del micrófono.
func StartRecording() (*Recording, error) {
	dir := filepath.Join(os.TempDir(), "infinito-voz")
	_ = os.MkdirAll(dir, 0o755)
	var errs []string
	for _, m := range recMethods() {
		if !m.ok() {
			continue
		}
		out := filepath.Join(dir, fmt.Sprintf("grabacion-%d.wav", time.Now().UnixNano()))
		r, err := m.run(out)
		if err == nil {
			r.Via = m.name
			return r, nil
		}
		errs = append(errs, m.name+": "+err.Error())
	}
	if len(errs) == 0 {
		return nil, errors.New(noRecorderHelp())
	}
	return nil, errors.New("no he podido usar el micrófono (" + strings.Join(errs, "; ") + ")")
}

func noRecorderHelp() string {
	switch {
	case isTermux():
		return "para grabar en Termux instala Termux:API (pkg install termux-api y la app Termux:API)"
	case runtime.GOOS == "linux":
		return "no encuentro con qué grabar: instala pipewire, pulseaudio-utils, alsa-utils o ffmpeg"
	case runtime.GOOS == "darwin":
		return "no encuentro con qué grabar: instala sox o ffmpeg (brew install sox)"
	}
	return "no encuentro con qué grabar del micrófono"
}

// Elapsed: cuánto lleva grabando.
func (r *Recording) Elapsed() time.Duration { return time.Since(r.start) }

// Stop termina la grabación y devuelve el archivo grabado.
func (r *Recording) Stop() (string, error) {
	if r.stop != nil {
		if err := r.stop(); err != nil {
			return "", err
		}
	} else if r.cmd != nil {
		if runtime.GOOS == "windows" && r.stdin != nil {
			io.WriteString(r.stdin, "fin\n")
			r.stdin.Close()
		} else {
			interrupt(r.cmd)
		}
		select {
		case <-r.done:
		case <-time.After(8 * time.Second):
			_ = r.cmd.Process.Kill()
			<-r.done
		}
	}
	if fileSize(r.path) < 1000 {
		os.Remove(r.path)
		return "", errors.New("no se ha grabado sonido: revisa el micrófono y sus permisos")
	}
	return r.path, nil
}

// Cancel para la grabación y la tira.
func (r *Recording) Cancel() {
	p, _ := r.Stop()
	if p != "" {
		os.Remove(p)
	}
}

// winRecord graba con el MCI de Windows (winmm) desde PowerShell: no hace
// falta instalar nada. Para al recibir una línea por la entrada estándar.
func winRecord(out string) (*Recording, error) {
	const ps = `$sig = '[DllImport("winmm.dll", CharSet = CharSet.Unicode)] public static extern int mciSendString(string c, System.Text.StringBuilder r, int l, IntPtr h);'
$w = Add-Type -MemberDefinition $sig -Name Mci -Namespace InfinitoVoz -PassThru
$e = $w::mciSendString('open new type waveaudio alias infrec', $null, 0, [IntPtr]::Zero)
if ($e -ne 0) { [Console]::Error.WriteLine("no se puede abrir el micrófono ($e)"); exit 3 }
$null = $w::mciSendString('set infrec bitspersample 16 channels 1 samplespersec 16000 bytespersec 32000 alignment 2', $null, 0, [IntPtr]::Zero)
$e = $w::mciSendString('record infrec', $null, 0, [IntPtr]::Zero)
if ($e -ne 0) { [Console]::Error.WriteLine("no se puede grabar ($e)"); exit 4 }
$null = [Console]::In.ReadLine()
$null = $w::mciSendString('stop infrec', $null, 0, [IntPtr]::Zero)
$e = $w::mciSendString('save infrec "' + $env:INFINITO_VOZ_OUT + '"', $null, 0, [IntPtr]::Zero)
$null = $w::mciSendString('close infrec', $null, 0, [IntPtr]::Zero)
if ($e -ne 0) { [Console]::Error.WriteLine("no se puede guardar ($e)"); exit 5 }`
	cmd := psScript(context.Background(), ps, "INFINITO_VOZ_OUT="+out)
	var errb bytes.Buffer
	cmd.Stderr = &errb
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	r := &Recording{path: out, cmd: cmd, stdin: stdin, done: make(chan error, 1), start: time.Now()}
	go func() {
		err := cmd.Wait()
		if err != nil {
			err = fmt.Errorf("%v %s", err, strings.TrimSpace(errb.String()))
		}
		r.done <- err
	}()
	select {
	case err := <-r.done:
		return nil, err
	case <-time.After(1500 * time.Millisecond):
	}
	return r, nil
}

// termuxRecord usa Termux:API (graba en M4A; whisper lo lee con ffmpeg).
func termuxRecord(out string) (*Recording, error) {
	m4a := strings.TrimSuffix(out, ".wav") + ".m4a"
	o, err := exec.Command("termux-microphone-record", "-f", m4a, "-l", "0").CombinedOutput()
	if err != nil || strings.Contains(strings.ToLower(string(o)), "error") {
		return nil, fmt.Errorf("%v %s", err, strings.TrimSpace(string(o)))
	}
	r := &Recording{path: m4a, start: time.Now()}
	r.stop = func() error {
		_ = exec.Command("termux-microphone-record", "-q").Run()
		time.Sleep(600 * time.Millisecond)
		return nil
	}
	return r, nil
}

// ---------- Puente con la app de Android ----------

// La app de Android vigila INFINITO_VOZ_FILE: Infinito escribe en él una
// petición en JSON y la app contesta en <archivo>.<id>.ok o .error.
var androidSeq struct {
	sync.Mutex
	n int
}

func androidVoice(op, path string, wait time.Duration) error {
	f := os.Getenv("INFINITO_VOZ_FILE")
	if f == "" {
		return errors.New("sin puente de voz con Android")
	}
	androidSeq.Lock()
	androidSeq.n++
	id := strconv.Itoa(androidSeq.n) + "-" + strconv.FormatInt(time.Now().UnixNano()%1e9, 10)
	androidSeq.Unlock()
	reply := f + "." + id
	os.Remove(reply + ".ok")
	os.Remove(reply + ".error")
	b, _ := json.Marshal(map[string]string{"op": op, "archivo": path, "id": id})
	if err := os.WriteFile(f, b, 0o600); err != nil {
		return err
	}
	if wait <= 0 {
		return nil
	}
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		if isFile(reply + ".ok") {
			os.Remove(reply + ".ok")
			return nil
		}
		if b, err := os.ReadFile(reply + ".error"); err == nil {
			os.Remove(reply + ".error")
			return errors.New(strings.TrimSpace(string(b)))
		}
		time.Sleep(80 * time.Millisecond)
	}
	return errors.New("la app de Android no contesta")
}

func androidRecord(out string) (*Recording, error) {
	// La primera vez Android pregunta por el permiso del micrófono.
	if err := androidVoice("grabar", out, 60*time.Second); err != nil {
		return nil, err
	}
	r := &Recording{path: out, start: time.Now()}
	r.stop = func() error { return androidVoice("parar", out, 10*time.Second) }
	return r, nil
}

// ---------- Reproducir ----------

// Playback es un audio que suena.
type Playback struct {
	cmd  *exec.Cmd
	done chan struct{}
	stop func()
	path string
	once sync.Once
}

type playMethod struct {
	name string
	ok   func() bool
	args func(path string) (string, []string)
}

func playMethods() []playMethod {
	has := func(n string) func() bool { return func() bool { return which(n) != "" } }
	fixed := func(n string, pre ...string) func(string) (string, []string) {
		return func(p string) (string, []string) { return n, append(append([]string{}, pre...), p) }
	}
	if os.Getenv("INFINITO_VOZ_FILE") != "" {
		return []playMethod{{"altavoz de Android", func() bool { return true }, nil}}
	}
	switch {
	case runtime.GOOS == "windows":
		return []playMethod{{"Windows", has("powershell"), nil}}
	case runtime.GOOS == "darwin":
		return []playMethod{{"afplay", has("afplay"), fixed("afplay")}}
	case isTermux():
		return []playMethod{
			{"play-audio", has("play-audio"), fixed("play-audio")},
			{"Termux:API", has("termux-media-player"), nil},
		}
	}
	return []playMethod{
		{"PipeWire", has("pw-play"), fixed("pw-play")},
		{"PulseAudio", has("paplay"), fixed("paplay")},
		{"ffplay", has("ffplay"), fixed("ffplay", "-nodisp", "-autoexit", "-loglevel", "quiet")},
		{"ALSA", has("aplay"), fixed("aplay", "-q")},
	}
}

func playerName() string {
	for _, m := range playMethods() {
		if m.ok() {
			return m.name
		}
	}
	return ""
}

// PlayAudio reproduce un archivo de audio sin esperar a que termine.
func PlayAudio(path string) (*Playback, error) {
	for _, m := range playMethods() {
		if !m.ok() {
			continue
		}
		pb := &Playback{done: make(chan struct{}), path: path}
		switch {
		case m.name == "altavoz de Android":
			if err := androidVoice("reproducir", path, 0); err != nil {
				return nil, err
			}
			pb.stop = func() { _ = androidVoice("callar", path, 0) }
			go func() {
				// La app escribe .fin al terminar; si no, se da por acabado al rato.
				for i := 0; i < 3000 && !isFile(path+".fin"); i++ {
					time.Sleep(100 * time.Millisecond)
				}
				os.Remove(path + ".fin")
				pb.finish()
			}()
			return pb, nil
		case m.name == "Termux:API":
			if err := exec.Command("termux-media-player", "play", path).Run(); err != nil {
				continue
			}
			pb.stop = func() { _ = exec.Command("termux-media-player", "stop").Run() }
			go func() {
				for i := 0; i < 3000; i++ {
					time.Sleep(300 * time.Millisecond)
					o, _ := exec.Command("termux-media-player", "info").Output()
					if !strings.Contains(strings.ToLower(string(o)), "playing") {
						break
					}
				}
				pb.finish()
			}()
			return pb, nil
		case m.name == "Windows":
			pb.cmd = psScript(context.Background(), `(New-Object Media.SoundPlayer $env:INFINITO_VOZ_WAV).PlaySync()`, "INFINITO_VOZ_WAV="+path)
		default:
			name, args := m.args(path)
			pb.cmd = exec.Command(name, args...)
		}
		if err := pb.cmd.Start(); err != nil {
			continue
		}
		go func() { pb.cmd.Wait(); pb.finish() }()
		return pb, nil
	}
	return nil, errors.New("no encuentro con qué reproducir audio en este equipo")
}

func (p *Playback) finish() { p.once.Do(func() { close(p.done) }) }

// Done se cierra cuando termina de sonar.
func (p *Playback) Done() <-chan struct{} { return p.done }

// Stop corta el audio.
func (p *Playback) Stop() {
	if p.stop != nil {
		p.stop()
	}
	if p.cmd != nil && p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
	p.finish()
}

// SpeakAloud dice el texto por el altavoz (TUI y línea de órdenes). Usa el
// mismo orden que Speak (voz local o FreeLLMAPI).
func (c *Core) SpeakAloud(ctx context.Context, text string) (*Playback, error) {
	data, ct, err := c.Speak(ctx, text)
	if err != nil {
		return nil, err
	}
	ext := ".wav"
	if strings.Contains(ct, "mpeg") || strings.Contains(ct, "mp3") {
		ext = ".mp3"
	}
	dir := filepath.Join(os.TempDir(), "infinito-voz")
	if f := os.Getenv("INFINITO_VOZ_FILE"); f != "" {
		dir = filepath.Join(filepath.Dir(f), "voz-audio") // la app de Android tiene que poder leerlo
	}
	_ = os.MkdirAll(dir, 0o755)
	old, _ := filepath.Glob(filepath.Join(dir, "habla-*"))
	for _, o := range old {
		if st, err := os.Stat(o); err == nil && time.Since(st.ModTime()) > 10*time.Minute {
			os.Remove(o)
		}
	}
	p := filepath.Join(dir, fmt.Sprintf("habla-%d%s", time.Now().UnixNano(), ext))
	if err := os.WriteFile(p, data, 0o644); err != nil {
		return nil, err
	}
	return PlayAudio(p)
}
