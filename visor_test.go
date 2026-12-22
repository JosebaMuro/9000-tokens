package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func visorTest(t *testing.T) (*GUIServer, string) {
	t.Setenv("INFINITO_PC", filepath.Join(t.TempDir(), "pc"))
	cfg, core := testCore(t)
	ws := core.Workspace()
	for _, d := range []string{filepath.Join(ws, "web"), filesDir()} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return &GUIServer{cfg: cfg, core: core, token: "tok", viewKey: "clave"}, ws
}

func put(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestVisorTipos(t *testing.T) {
	g, ws := visorTest(t)
	c := g.core
	put(t, filepath.Join(ws, "web", "index.html"), "<h1>hola</h1>")
	put(t, filepath.Join(ws, "notas.md"), "# Título")
	put(t, filepath.Join(ws, "a.py"), "print(1)")
	put(t, filepath.Join(ws, "latin.txt"), "ma\xf1ana")
	put(t, filepath.Join(ws, "raro.dat"), "a\x00b")
	put(t, filepath.Join(ws, "v.csv"), "Mes;Total\nEnero;\"1;5\"\n")
	put(t, filepath.Join(ws, "roto.docx"), "no soy un zip")
	put(t, filepath.Join(ws, "roto.pdf"), "%PDF-1.4 roto")
	put(t, filepath.Join(ws, "largo.txt"), strings.Repeat("ñ", viewMaxText))
	if err := markdownToDocx(filepath.Join(ws, "i.docx"), "T", "# Uno\n\nCon **negrita** y <script>x</script>\n\n- punto\n"); err != nil {
		t.Fatal(err)
	}
	if err := rowsToXlsx(filepath.Join(ws, "h.xlsx"), []string{"A", "B"}, [][][]string{{{"x", "y"}}, {{"z"}}}); err != nil {
		t.Fatal(err)
	}
	for p, kind := range map[string]string{"": "dir", "web": "dir", "web/index.html": "html", "notas.md": "markdown", "a.py": "code",
		"latin.txt": "text", "raro.dat": "binary", "v.csv": "table", "roto.docx": "binary", "i.docx": "doc", "h.xlsx": "table", "roto.pdf": "pdf"} {
		v, err := c.View("ws", p)
		if err != nil {
			t.Errorf("%s: %v", p, err)
			continue
		}
		if v.Kind != kind {
			t.Errorf("%s: %s, quería %s", p, v.Kind, kind)
		}
	}
	if v, _ := c.View("ws", "latin.txt"); v.Text != "mañana" {
		t.Errorf("latin1: %q", v.Text)
	}
	if v, _ := c.View("ws", "largo.txt"); !v.Truncated || strings.Trim(v.Text, "ñ") != "" {
		t.Error("el texto largo no se corta bien")
	}
	if v, _ := c.View("ws", "v.csv"); len(v.Sheets) != 1 || v.Sheets[0].Rows[1][1] != "1;5" {
		t.Errorf("csv: %+v", v.Sheets)
	}
	if v, _ := c.View("ws", "h.xlsx"); len(v.Sheets) != 2 || v.Sheets[0].Rows[0][1] != "y" {
		t.Errorf("xlsx: %+v", v.Sheets)
	}
	if v, _ := c.View("ws", "i.docx"); !strings.Contains(v.Doc, "<b>negrita</b>") || !strings.Contains(v.Doc, "<li>punto</li>") ||
		!strings.Contains(v.Doc, "<h1>") || strings.Contains(v.Doc, "<script") {
		t.Errorf("docx: %s", v.Doc)
	}
	if _, err := c.ViewPDFText("ws", "roto.pdf"); err == nil {
		t.Error("un PDF roto debería dar error")
	}
	for _, p := range []string{"../x", "/etc/passwd", "no-existe"} {
		if _, err := c.View("ws", p); err == nil {
			t.Errorf("%s: debería fallar", p)
		}
	}
	if _, err := c.View("otro", ""); err == nil {
		t.Error("sitio desconocido aceptado")
	}
}

func TestVisorBuscaRutas(t *testing.T) {
	g, ws := visorTest(t)
	put(t, filepath.Join(ws, "web", "index.html"), "x")
	put(t, filepath.Join(filesDir(), "imagen.png"), "x")
	abs := filepath.Join(ws, "web", "index.html")
	f := g.core.FindPaths([]string{"web/index.html", "web/", "imagen.png", abs, "nada.txt", "../..", "/etc/passwd", ""})
	if len(f) != 4 || f["web/index.html"].Src != "ws" || !f["web/"].Dir || f["imagen.png"].Src != "files" || f[abs].Path != "web/index.html" {
		t.Fatalf("%+v", f)
	}
}

func TestVisorSirve(t *testing.T) {
	g, ws := visorTest(t)
	put(t, filepath.Join(ws, "web", "index.html"), "<h1>hola</h1>")
	put(t, filepath.Join(ws, "web", "a b.css"), "x{}")
	put(t, filepath.Join(ws, "i.pdf"), "<script>alert(1)</script>")
	get := func(host, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.Host = host
		w := httptest.NewRecorder()
		g.serveView(w, r)
		return w
	}
	h := "127.0.0.1:8686"
	for path, want := range map[string]int{"/app/vista/clave/ws/web/index.html": 200, "/app/vista/clave/ws/web/a%20b.css": 200, "/app/vista/clave/ws/i.pdf": 200,
		"/app/vista/mal/ws/web/index.html": 401, "/app/vista//ws/web/index.html": 401, "/app/vista/clave/ws/web": 404, "/app/vista/clave/ws/": 404,
		"/app/vista/clave/ws/..%2F..%2Fc%2Fconfig.json": 404, "/app/vista/clave/x/i.pdf": 404} {
		if w := get(h, path); w.Code != want {
			t.Errorf("%s: %d, quería %d", path, w.Code, want)
		}
	}
	if w := get("evil.example", "/app/vista/clave/ws/i.pdf"); w.Code != 401 {
		t.Errorf("otro host: %d", w.Code)
	}
	// La página de la IA corre en una caja y sin poder llamar a la app.
	csp := get(h, "/app/vista/clave/ws/web/index.html").Header().Get("Content-Security-Policy")
	if !strings.HasPrefix(csp, "sandbox ") || strings.Contains(csp, "allow-same-origin") || !strings.Contains(csp, "connect-src https:;") {
		t.Errorf("CSP: %s", csp)
	}
	if ct := get(h, "/app/vista/clave/ws/i.pdf").Header().Get("Content-Type"); ct != "application/pdf" {
		t.Errorf("pdf: %s", ct)
	}
	// La API no filtra la clave sin token y da la URL para enseñarlo.
	r := httptest.NewRequest("GET", "/app/api/view?path=web/index.html", nil)
	r.Host = h
	w := httptest.NewRecorder()
	g.auth(g.viewAPI)(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("sin token: %d", w.Code)
	}
	r.Header.Set("X-Token", "tok")
	w = httptest.NewRecorder()
	g.auth(g.viewAPI)(w, r)
	var v viewInfo
	_ = json.Unmarshal(w.Body.Bytes(), &v)
	if v.URL != "/app/vista/clave/ws/web/index.html" || v.Text != "<h1>hola</h1>" {
		t.Errorf("api: %+v", v)
	}
}
