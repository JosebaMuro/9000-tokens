package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// Navegador: la IA maneja un Chrome/Chromium/Edge sin ventana (o con ella si
// lo pide) por el protocolo DevTools: abre páginas que necesitan JavaScript,
// pulsa, escribe, rellena formularios, hace capturas y guarda PDF. Usa un
// perfil propio en <config>/navegador, así las sesiones iniciadas se
// conservan entre usos. En Windows siempre hay Edge; en Linux hace falta
// chromium o google-chrome; en Termux, `pkg install x11-repo && pkg install
// chromium`. Sin navegador, la IA puede usar fetch_url y scrape_page.

type cdpBrowser struct {
	cmd     *exec.Cmd
	conn    *websocket.Conn
	ctx     context.Context
	cancel  context.CancelFunc
	nextID  atomic.Int64
	mu      sync.Mutex
	pending map[int64]chan cdpReply
	dead    chan struct{}
	visible bool
	exe     string
	exited  chan struct{}
}

type cdpReply struct {
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

var browserState struct {
	sync.Mutex
	b *cdpBrowser
}

func browserDataDir() string { return filepath.Join(configDir(), "navegador") }

func findBrowser() string {
	if p := os.Getenv("INFINITO_BROWSER"); p != "" {
		return p
	}
	if p := secret("BROWSER_PATH"); p != "" {
		return p
	}
	// Chrome antes que chromium: en Ubuntu, chromium es un snap que no
	// arranca con perfiles fuera de su caja.
	names := []string{"google-chrome", "google-chrome-stable", "chrome", "chromium", "chromium-browser", "microsoft-edge", "microsoft-edge-stable", "brave-browser", "msedge"}
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	var cands []string
	switch runtime.GOOS {
	case "windows":
		for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "LocalAppData"} {
			base := os.Getenv(env)
			if base == "" {
				continue
			}
			cands = append(cands,
				filepath.Join(base, `Google\Chrome\Application\chrome.exe`),
				filepath.Join(base, `Microsoft\Edge\Application\msedge.exe`),
				filepath.Join(base, `BraveSoftware\Brave-Browser\Application\brave.exe`),
				filepath.Join(base, `Chromium\Application\chrome.exe`))
		}
	case "darwin":
		cands = []string{"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge", "/Applications/Chromium.app/Contents/MacOS/Chromium"}
	default:
		cands = []string{"/data/data/com.termux/files/usr/bin/chromium-browser", "/snap/bin/chromium", "/usr/lib/chromium/chromium", "/opt/google/chrome/chrome", "/opt/pw-browsers/chromium"}
		// Chromium de Playwright (~/.cache/ms-playwright/chromium-*/chrome-linux/chrome).
		h, _ := os.UserHomeDir()
		if m, _ := filepath.Glob(filepath.Join(h, ".cache/ms-playwright/chromium-*/chrome-linux*/chrome")); len(m) > 0 {
			cands = append(cands, m[len(m)-1])
		}
		if m, _ := filepath.Glob("/opt/pw-browsers/chromium-*/chrome-linux*/chrome"); len(m) > 0 {
			cands = append(cands, m[len(m)-1])
		}
	}
	for _, c := range cands {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

func browserMissing() string {
	switch {
	case isTermux():
		return "No hay navegador. Instálalo con: pkg install -y x11-repo && pkg install -y chromium (o usa fetch_url y scrape_page)."
	case isTermuxRuntime() || runtime.GOOS == "android":
		return "En la app de Android no hay navegador para la IA: usa fetch_url y scrape_page."
	case runtime.GOOS == "windows":
		return "No encuentro Edge ni Chrome. Instala uno (winget install Google.Chrome) o guarda su ruta con secrets BROWSER_PATH."
	}
	return "No hay navegador. Instala chromium (sudo apt install chromium, o el de tu distribución) o guarda su ruta con secrets BROWSER_PATH; mientras, usa fetch_url y scrape_page."
}

func startBrowser(visible bool) (*cdpBrowser, error) {
	exe := findBrowser()
	if exe == "" {
		return nil, fmt.Errorf("%s", browserMissing())
	}
	b, err := launchBrowser(exe, visible, false)
	if err != nil && errors.Is(err, errBrowserExited) && runtime.GOOS != "windows" {
		// Ubuntu 23.10+ y otros limitan el sandbox de Chrome (AppArmor):
		// se prueba otra vez sin él.
		b, err = launchBrowser(exe, visible, true)
	}
	return b, err
}

var errBrowserExited = errors.New("el navegador se cerró al abrirse")

func launchBrowser(exe string, visible, noSandbox bool) (*cdpBrowser, error) {
	dir := browserDataDir()
	_ = os.MkdirAll(dir, 0o700)
	portFile := filepath.Join(dir, "DevToolsActivePort")
	os.Remove(portFile)
	args := []string{"--remote-debugging-port=0", "--user-data-dir=" + dir, "--no-first-run",
		"--no-default-browser-check", "--disable-dev-shm-usage", "--remote-allow-origins=*",
		"--window-size=1280,900", "--disable-features=Translate,MediaRouter", "--lang=es-ES"}
	if !visible {
		args = append(args, "--headless=new", "--disable-gpu", "--hide-scrollbars", "--mute-audio")
	}
	if noSandbox || os.Geteuid() == 0 || isTermux() {
		args = append(args, "--no-sandbox")
	}
	args = append(args, "about:blank")
	cmd := exec.Command(exe, args...)
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	procGroup(cmd)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("no pude abrir %s: %v", exe, err)
	}
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	var port string
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(portFile); err == nil {
			if l := strings.SplitN(string(b), "\n", 2); len(l) > 0 && strings.TrimSpace(l[0]) != "" {
				port = strings.TrimSpace(l[0])
				break
			}
		}
		select {
		case <-exited:
			return nil, fmt.Errorf("%w (%s); puede que otro Infinito lo esté usando o que falten bibliotecas", errBrowserExited, filepath.Base(exe))
		case <-time.After(200 * time.Millisecond):
		}
	}
	if port == "" {
		killTree(cmd)
		return nil, fmt.Errorf("el navegador no respondió a tiempo")
	}
	wsURL, err := pageTarget("http://127.0.0.1:" + port)
	if err != nil {
		killTree(cmd)
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		cancel()
		killTree(cmd)
		return nil, fmt.Errorf("no pude conectar con el navegador: %v", err)
	}
	conn.SetReadLimit(256 << 20)
	b := &cdpBrowser{cmd: cmd, conn: conn, ctx: ctx, cancel: cancel, pending: map[int64]chan cdpReply{}, dead: make(chan struct{}), visible: visible, exe: exe, exited: exited}
	go b.readLoop(exited)
	cctx, ccancel := context.WithTimeout(ctx, 20*time.Second)
	defer ccancel()
	for _, m := range []string{"Page.enable", "Runtime.enable"} {
		if _, err := b.call(cctx, m, nil); err != nil {
			b.close()
			return nil, err
		}
	}
	_, _ = b.call(cctx, "Network.setUserAgentOverride", map[string]any{"userAgent": strings.Replace(userAgent, " Infinito", "", 1), "acceptLanguage": "es-ES,es;q=0.9,en;q=0.8"})
	return b, nil
}

func pageTarget(base string) (string, error) {
	var targets []struct {
		Type string `json:"type"`
		WS   string `json:"webSocketDebuggerUrl"`
	}
	for i := 0; i < 25; i++ {
		resp, err := http.Get(base + "/json/list")
		if err == nil {
			_ = json.NewDecoder(resp.Body).Decode(&targets)
			resp.Body.Close()
			for _, t := range targets {
				if t.Type == "page" && t.WS != "" {
					return t.WS, nil
				}
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	req, _ := http.NewRequest("PUT", base+"/json/new?about:blank", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var t struct {
		WS string `json:"webSocketDebuggerUrl"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&t); err != nil || t.WS == "" {
		return "", fmt.Errorf("el navegador no tiene pestañas")
	}
	return t.WS, nil
}

func (b *cdpBrowser) readLoop(exited chan struct{}) {
	defer close(b.dead)
	go func() {
		select {
		case <-exited:
			b.cancel()
		case <-b.ctx.Done():
		}
	}()
	for {
		_, data, err := b.conn.Read(b.ctx)
		if err != nil {
			b.mu.Lock()
			for id, ch := range b.pending {
				close(ch)
				delete(b.pending, id)
			}
			b.mu.Unlock()
			return
		}
		var msg struct {
			ID int64 `json:"id"`
			cdpReply
		}
		if json.Unmarshal(data, &msg) != nil || msg.ID == 0 {
			continue // eventos
		}
		b.mu.Lock()
		ch := b.pending[msg.ID]
		delete(b.pending, msg.ID)
		b.mu.Unlock()
		if ch != nil {
			ch <- msg.cdpReply
		}
	}
}

func (b *cdpBrowser) alive() bool {
	select {
	case <-b.dead:
		return false
	default:
		return true
	}
}

func (b *cdpBrowser) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := b.nextID.Add(1)
	ch := make(chan cdpReply, 1)
	b.mu.Lock()
	b.pending[id] = ch
	b.mu.Unlock()
	msg := map[string]any{"id": id, "method": method}
	if params != nil {
		msg["params"] = params
	}
	data, _ := json.Marshal(msg)
	if err := b.conn.Write(ctx, websocket.MessageText, data); err != nil {
		b.mu.Lock()
		delete(b.pending, id)
		b.mu.Unlock()
		return nil, fmt.Errorf("el navegador no responde: %v", err)
	}
	select {
	case r, ok := <-ch:
		if !ok {
			return nil, fmt.Errorf("el navegador se cerró")
		}
		if r.Error != nil {
			return nil, fmt.Errorf("%s: %s", method, r.Error.Message)
		}
		return r.Result, nil
	case <-ctx.Done():
		b.mu.Lock()
		delete(b.pending, id)
		b.mu.Unlock()
		return nil, fmt.Errorf("%s: se agotó el tiempo", method)
	}
}

// eval ejecuta JavaScript en la página y devuelve el valor (como JSON).
func (b *cdpBrowser) eval(ctx context.Context, js string) (any, error) {
	raw, err := b.call(ctx, "Runtime.evaluate", map[string]any{"expression": js, "returnByValue": true, "awaitPromise": true, "userGesture": true})
	if err != nil {
		return nil, err
	}
	var r struct {
		Result struct {
			Value any    `json:"value"`
			Type  string `json:"type"`
			Desc  string `json:"description"`
		} `json:"result"`
		Exception *struct {
			Text      string `json:"text"`
			Exception struct {
				Desc string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, err
	}
	if r.Exception != nil {
		msg := r.Exception.Exception.Desc
		if msg == "" {
			msg = r.Exception.Text
		}
		return nil, fmt.Errorf("error de JavaScript: %s", short(msg, 600))
	}
	if r.Result.Value == nil && r.Result.Desc != "" {
		return r.Result.Desc, nil
	}
	return r.Result.Value, nil
}

// markPage deja una marca en la página para saber luego si se cambió de página.
func (b *cdpBrowser) markPage(ctx context.Context) {
	_, _ = b.eval(ctx, "window.__infMark = 1")
}

// settle espera a que, tras pulsar o enviar, se cambie de página (si se
// cambia) y a que la nueva termine de cargar.
func (b *cdpBrowser) settle(ctx context.Context, max time.Duration) {
	for i := 0; i < 12; i++ {
		v, err := b.eval(ctx, "window.__infMark === 1")
		if err != nil || v != true {
			break // ya es otra página (o se está cargando)
		}
		time.Sleep(150 * time.Millisecond)
	}
	b.waitLoad(ctx, max)
}

func (b *cdpBrowser) waitLoad(ctx context.Context, max time.Duration) {
	deadline := time.Now().Add(max)
	time.Sleep(300 * time.Millisecond)
	for time.Now().Before(deadline) {
		v, err := b.eval(ctx, "document.readyState")
		if err == nil && v == "complete" {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	time.Sleep(400 * time.Millisecond) // deja que el JavaScript pinte
}

func (b *cdpBrowser) close() {
	defer b.cancel()
	if b.cmd != nil && b.cmd.Process != nil {
		// Primero se le pide que cierre (guarda el perfil); si no, se mata.
		cctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = b.callRaw(cctx, "Browser.close")
		cancel()
		select {
		case <-b.exited:
		case <-time.After(3 * time.Second):
			killTree(b.cmd)
			select {
			case <-b.exited:
			case <-time.After(3 * time.Second):
			}
		}
	}
}

// callRaw manda una orden sin esperar respuesta (para cerrar).
func (b *cdpBrowser) callRaw(ctx context.Context, method string) (bool, error) {
	data, _ := json.Marshal(map[string]any{"id": b.nextID.Add(1), "method": method})
	return true, b.conn.Write(ctx, websocket.MessageText, data)
}

func closeBrowser() {
	browserState.Lock()
	defer browserState.Unlock()
	if browserState.b != nil {
		browserState.b.close()
		browserState.b = nil
	}
}

func getBrowser(visible bool) (*cdpBrowser, error) {
	browserState.Lock()
	defer browserState.Unlock()
	if b := browserState.b; b != nil && b.alive() && b.visible == visible {
		return b, nil
	}
	if browserState.b != nil {
		browserState.b.close()
		browserState.b = nil
	}
	b, err := startBrowser(visible)
	if err != nil {
		return nil, err
	}
	browserState.b = b
	return b, nil
}

// jsElements marca los elementos con los que se puede interactuar
// (data-inf-ref) y devuelve una lista corta para la IA.
const jsElements = `(() => {
  const out = []; let n = 0;
  document.querySelectorAll('[data-inf-ref]').forEach(e => e.removeAttribute('data-inf-ref'));
  const sel = 'a[href],button,input,textarea,select,[role=button],[role=link],[role=tab],[role=menuitem],[role=checkbox],[contenteditable=true],summary,label[for]';
  for (const e of document.querySelectorAll(sel)) {
    const r = e.getBoundingClientRect(), st = getComputedStyle(e);
    if (r.width < 2 || r.height < 2 || st.visibility === 'hidden' || st.display === 'none') continue;
    if (e.type === 'hidden') continue;
    n++; e.setAttribute('data-inf-ref', n);
    const tag = e.tagName.toLowerCase();
    let d = tag;
    if (e.type && tag === 'input') d += '[' + e.type + ']';
    const txt = (e.innerText || e.value || e.getAttribute('aria-label') || e.getAttribute('placeholder') || e.getAttribute('title') || e.getAttribute('alt') || '').trim().replace(/\s+/g,' ').slice(0, 80);
    if (txt) d += ' "' + txt + '"';
    if (e.name) d += ' name=' + e.name;
    if (tag === 'input' && e.placeholder && !txt.includes(e.placeholder)) d += ' placeholder="' + e.placeholder + '"';
    if (tag === 'a') d += ' → ' + (e.getAttribute('href') || '').slice(0, 120);
    if (e.disabled) d += ' (desactivado)';
    if (e.checked) d += ' (marcado)';
    out.push('[' + n + '] ' + d);
    if (n >= 150) { out.push('… (hay más)'); break; }
  }
  return out.join('\n');
})()`

func refSelector(a map[string]any) string {
	if r := argInt(a, "ref"); r > 0 {
		return fmt.Sprintf(`[data-inf-ref="%d"]`, r)
	}
	return argStr(a, "selector")
}

// jsFind devuelve JS que busca el elemento por selector o por su texto.
func jsFind(sel, text string) string {
	s, _ := json.Marshal(sel)
	t, _ := json.Marshal(strings.ToLower(strings.TrimSpace(text)))
	return fmt.Sprintf(`(() => {
  const sel = %s, txt = %s;
  if (sel) return document.querySelector(sel);
  if (!txt) return null;
  const pass = (q) => {
    let best = null;
    for (const e of document.querySelectorAll(q)) {
      const v = (e.innerText || e.value || e.getAttribute('aria-label') || e.getAttribute('title') || '').trim().toLowerCase();
      if (!v) continue;
      if (v === txt) return e;
      if (!best && v.includes(txt) && v.length < txt.length + 60) best = e;
    }
    return best;
  };
  // Primero lo que se puede pulsar; luego cualquier cosa (el más interior).
  return pass('a,button,input[type=submit],input[type=button],input[type=reset],[role=button],[role=link],[role=tab],[role=menuitem],[role=option],summary,label')
    || pass('li,span,td,div,p,h1,h2,h3,h4');
})()`, s, t)
}

func pageSummary(ctx context.Context, b *cdpBrowser, withText bool) string {
	var sb strings.Builder
	if v, err := b.eval(ctx, `JSON.stringify({t: document.title, u: location.href})`); err == nil {
		var x struct{ T, U string }
		_ = json.Unmarshal([]byte(fmt.Sprint(v)), &x)
		fmt.Fprintf(&sb, "Página: %s\nDirección: %s\n", x.T, x.U)
	}
	if withText {
		if v, err := b.eval(ctx, `document.body ? document.body.innerText : ''`); err == nil {
			txt := strings.TrimSpace(fmt.Sprint(v))
			fmt.Fprintf(&sb, "\nTexto (principio):\n%s\n", short(txt, 3500))
		}
	}
	if v, err := b.eval(ctx, jsElements); err == nil {
		if s := strings.TrimSpace(fmt.Sprint(v)); s != "" {
			sb.WriteString("\nElementos (usa ref para pulsar o escribir):\n" + s + "\n")
		}
	}
	return sb.String()
}

func (c *Core) browserTool(ctx context.Context, ws string, a map[string]any) (string, bool) {
	act := strings.ToLower(argStr(a, "action"))
	if act == "close" {
		closeBrowser()
		return "Navegador cerrado.", true
	}
	b, err := getBrowser(argBool(a, "show"))
	if err != nil {
		return err.Error(), false
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	switch act {
	case "open", "goto", "navigate", "":
		u := strings.TrimSpace(argStr(a, "url"))
		if eu, err := expandSecrets(u); err == nil {
			u = eu
		}
		if !strings.Contains(u, "://") && !strings.HasPrefix(u, "about:") {
			if strings.HasPrefix(u, "file:") || u == "" {
				return "Falta url.", false
			}
			u = "https://" + u
		}
		b.markPage(ctx)
		raw, err := b.call(ctx, "Page.navigate", map[string]any{"url": u})
		if err != nil {
			return err.Error(), false
		}
		var nav struct {
			ErrorText string `json:"errorText"`
		}
		_ = json.Unmarshal(raw, &nav)
		if nav.ErrorText != "" {
			return "No se pudo abrir " + u + ": " + nav.ErrorText, false
		}
		b.settle(ctx, 30*time.Second)
		return pageSummary(ctx, b, true), true
	case "elements", "look", "state":
		return pageSummary(ctx, b, false), true
	case "text":
		sel, _ := json.Marshal(argStr(a, "selector"))
		v, err := b.eval(ctx, fmt.Sprintf(`(() => { const s = %s; const e = s ? document.querySelector(s) : document.body; return e ? e.innerText : null })()`, sel))
		if err != nil {
			return err.Error(), false
		}
		if v == nil {
			return "No hay ningún elemento con ese selector.", false
		}
		r := []rune(fmt.Sprint(v))
		start := argInt(a, "start")
		if start < 0 || start > len(r) {
			start = 0
		}
		end := min(len(r), start+fetchMaxChars)
		out := string(r[start:end])
		if end < len(r) {
			out += fmt.Sprintf("\n\n… (%d caracteres; sigue con start=%d)", len(r), end)
		}
		return out, true
	case "html":
		sel, _ := json.Marshal(argStr(a, "selector"))
		v, err := b.eval(ctx, fmt.Sprintf(`(() => { const s = %s; const e = s ? document.querySelector(s) : document.documentElement; return e ? e.outerHTML : null })()`, sel))
		if err != nil {
			return err.Error(), false
		}
		if v == nil {
			return "No hay ningún elemento con ese selector.", false
		}
		return short(fmt.Sprint(v), fetchMaxChars), true
	case "click":
		find := jsFind(refSelector(a), argStr(a, "text"))
		b.markPage(ctx)
		v, err := b.eval(ctx, `(() => { const e = `+find+`; if (!e) return false; e.scrollIntoView({block:'center'}); e.click(); return true })()`)
		if err != nil {
			return err.Error(), false
		}
		if v != true {
			return "No encontré ese elemento. Mira la lista con action=elements.", false
		}
		b.settle(ctx, 15*time.Second)
		return "Pulsado.\n\n" + pageSummary(ctx, b, false), true
	case "type", "fill":
		find := jsFind(refSelector(a), "")
		if refSelector(a) == "" {
			return "Falta ref o selector del campo.", false
		}
		text, err := expandSecrets(argStr(a, "text"))
		if err != nil {
			return err.Error(), false
		}
		v, err := b.eval(ctx, `(() => { const e = `+find+`; if (!e) return false; e.scrollIntoView({block:'center'}); e.focus();
  if ('value' in e) { const p = Object.getPrototypeOf(e); const d = Object.getOwnPropertyDescriptor(p, 'value'); if (d && d.set) d.set.call(e, ''); else e.value=''; e.dispatchEvent(new Event('input', {bubbles:true})); }
  else if (e.isContentEditable) e.textContent = '';
  return true })()`)
		if err != nil {
			return err.Error(), false
		}
		if v != true {
			return "No encontré ese campo. Mira la lista con action=elements.", false
		}
		if _, err := b.call(ctx, "Input.insertText", map[string]any{"text": text}); err != nil {
			return err.Error(), false
		}
		_, _ = b.eval(ctx, `(() => { const e = document.activeElement; if (e) e.dispatchEvent(new Event('change', {bubbles:true})); })()`)
		msg := "Escrito."
		if argBool(a, "submit") {
			b.markPage(ctx)
			for _, typ := range []string{"keyDown", "keyUp"} {
				_, _ = b.call(ctx, "Input.dispatchKeyEvent", map[string]any{"type": typ, "key": "Enter", "code": "Enter", "windowsVirtualKeyCode": 13, "nativeVirtualKeyCode": 13, "text": "\r"})
			}
			b.settle(ctx, 20*time.Second)
			msg = "Escrito y enviado.\n\n" + pageSummary(ctx, b, false)
		}
		return msg, true
	case "press":
		key := argStr(a, "key")
		if key == "" {
			key = "Enter"
		}
		codes := map[string]int{"Enter": 13, "Tab": 9, "Escape": 27, "Backspace": 8, "ArrowDown": 40, "ArrowUp": 38, "ArrowLeft": 37, "ArrowRight": 39, "PageDown": 34, "PageUp": 33, "Space": 32}
		p := map[string]any{"key": key, "code": key, "windowsVirtualKeyCode": codes[key]}
		if key == "Enter" {
			p["text"] = "\r"
		}
		b.markPage(ctx)
		for _, typ := range []string{"keyDown", "keyUp"} {
			p["type"] = typ
			if _, err := b.call(ctx, "Input.dispatchKeyEvent", p); err != nil {
				return err.Error(), false
			}
		}
		b.settle(ctx, 10*time.Second)
		return "Pulsada la tecla " + key + ".", true
	case "select":
		find := jsFind(refSelector(a), "")
		val, _ := json.Marshal(argStr(a, "text"))
		v, err := b.eval(ctx, `(() => { const e = `+find+`; if (!e || !e.options) return false; const t = `+string(val)+`.toLowerCase();
  for (const o of e.options) if (o.value.toLowerCase() === t || o.text.trim().toLowerCase() === t) { e.value = o.value; e.dispatchEvent(new Event('change', {bubbles:true})); return o.text; }
  return false })()`)
		if err != nil {
			return err.Error(), false
		}
		if v == false || v == nil {
			return "No encontré esa lista o esa opción.", false
		}
		return fmt.Sprintf("Elegido «%v».", v), true
	case "scroll":
		px := argInt(a, "pixels")
		js := "window.scrollBy(0, innerHeight * 0.9)"
		switch {
		case argStr(a, "text") == "bottom" || argStr(a, "text") == "final":
			js = "window.scrollTo(0, document.body.scrollHeight)"
		case argStr(a, "text") == "top" || argStr(a, "text") == "inicio":
			js = "window.scrollTo(0, 0)"
		case px != 0:
			js = fmt.Sprintf("window.scrollBy(0, %d)", px)
		}
		if _, err := b.eval(ctx, js); err != nil {
			return err.Error(), false
		}
		time.Sleep(700 * time.Millisecond)
		return "Hecho scroll.\n\n" + pageSummary(ctx, b, false), true
	case "wait":
		secs := argInt(a, "seconds")
		if secs <= 0 {
			secs = 15
		}
		secs = min(secs, 85)
		find := jsFind(argStr(a, "selector"), argStr(a, "text"))
		if argStr(a, "selector") == "" && argStr(a, "text") == "" {
			time.Sleep(time.Duration(secs) * time.Second)
			return "Esperado.", true
		}
		deadline := time.Now().Add(time.Duration(secs) * time.Second)
		for time.Now().Before(deadline) {
			if v, err := b.eval(ctx, `!!(`+find+`)`); err == nil && v == true {
				return "Ya está en la página.", true
			}
			time.Sleep(500 * time.Millisecond)
		}
		return "No apareció en " + fmt.Sprint(secs) + " s.", false
	case "eval", "js":
		js := argStr(a, "script")
		if js == "" {
			return "Falta script.", false
		}
		v, err := b.eval(ctx, js)
		if err != nil {
			return err.Error(), false
		}
		out, _ := json.MarshalIndent(v, "", "  ")
		return short(string(out), fetchMaxChars), true
	case "back", "forward", "reload":
		js := map[string]string{"back": "history.back()", "forward": "history.forward()", "reload": "location.reload()"}[act]
		b.markPage(ctx)
		if _, err := b.eval(ctx, js); err != nil {
			return err.Error(), false
		}
		b.settle(ctx, 20*time.Second)
		return pageSummary(ctx, b, false), true
	case "screenshot", "pdf":
		def := filepath.Join("capturas", time.Now().Format("20060102-150405"))
		ext := map[string]string{"screenshot": ".png", "pdf": ".pdf"}[act]
		p := argStr(a, "path")
		if p == "" {
			p = def + ext
		} else if filepath.Ext(p) == "" {
			p += ext
		}
		dst, err := insideDir(ws, p)
		if err != nil {
			return err.Error(), false
		}
		var raw json.RawMessage
		if act == "pdf" {
			raw, err = b.call(ctx, "Page.printToPDF", map[string]any{"printBackground": true, "preferCSSPageSize": true})
		} else {
			raw, err = b.call(ctx, "Page.captureScreenshot", map[string]any{"format": "png", "captureBeyondViewport": argBool(a, "full_page")})
		}
		if err != nil {
			return err.Error(), false
		}
		var r struct {
			Data string `json:"data"`
		}
		_ = json.Unmarshal(raw, &r)
		data, err := base64.StdEncoding.DecodeString(r.Data)
		if err != nil || len(data) == 0 {
			return "El navegador no devolvió la imagen.", false
		}
		_ = os.MkdirAll(filepath.Dir(dst), 0o755)
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return err.Error(), false
		}
		rel, _ := filepath.Rel(ws, dst)
		return fmt.Sprintf("Guardado %s (%s).", filepath.ToSlash(rel), humanSize(int64(len(data)))), true
	}
	return "action no válida: usa open, elements, text, html, click, type, press, select, scroll, wait, eval, back, forward, reload, screenshot, pdf o close.", false
}
