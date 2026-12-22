package main

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// Visor del chat (1.17.0): lo que se enseña a la derecha de la conversación
// al pulsar un archivo o una carpeta, sin descargarlo. Mira en dos sitios:
// "ws" (la carpeta del proyecto) y "files" (Archivos: lo que guarda el chat).

const (
	viewMaxText = 512 << 10 // lo que se manda de un archivo de texto
	viewMaxDoc  = 64 << 20  // documentos más grandes no se abren
	viewMaxRows = 500
	viewMaxCols = 60
	viewMaxList = 2000
)

type viewSheet struct {
	Name string     `json:"name"`
	Rows [][]string `json:"rows"`
}

// viewInfo es la respuesta de /app/api/view.
type viewInfo struct {
	Src  string `json:"src"`
	Path string `json:"path"`
	Name string `json:"name"`
	Root string `json:"root"` // nombre del sitio: el proyecto o «Archivos»
	// Kind: dir, image, video, audio, pdf, html, markdown, code, text, table,
	// doc (HTML ya limpio en Doc), zip, model o binary.
	Kind      string      `json:"kind"`
	Size      int64       `json:"size"`
	Time      time.Time   `json:"time"`
	URL       string      `json:"url,omitempty"` // para <img>, <video>, <iframe>…
	Text      string      `json:"text,omitempty"`
	Doc       string      `json:"doc,omitempty"`
	Sheets    []viewSheet `json:"sheets,omitempty"`
	Entries   []WSEntry   `json:"entries,omitempty"`
	Truncated bool        `json:"truncated,omitempty"`
	Note      string      `json:"note,omitempty"`
}

func (c *Core) viewRoot(src string) (root, name string, err error) {
	switch src {
	case "ws", "":
		return c.Workspace(), c.Project().Name, nil
	case "files":
		return filesDir(), "Archivos", nil
	}
	return "", "", errors.New("sitio desconocido")
}

// viewPath resuelve una ruta dentro de uno de los dos sitios.
func (c *Core) viewPath(src, rel string) (full, clean string, err error) {
	root, _, err := c.viewRoot(src)
	if err != nil {
		return "", "", err
	}
	full, err = insideDir(root, rel)
	if err != nil {
		return "", "", err
	}
	r, err := filepath.Rel(root, full)
	if err != nil {
		return "", "", err
	}
	if clean = filepath.ToSlash(r); clean == "." {
		clean = ""
	}
	return full, clean, nil
}

var viewCode = map[string]bool{}

func init() {
	for _, e := range strings.Fields("py js mjs cjs ts tsx jsx go rs c h cc cpp hpp cs java kt kts swift rb php pl lua r sh bash zsh fish ps1 bat cmd sql css scss less json jsonl yaml yml toml ini cfg conf env xml gradle cmake dart scala vue svelte asm s diff patch tex proto graphql") {
		viewCode["."+e] = true
	}
}

func viewKind(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".svg", ".bmp", ".ico", ".avif":
		return "image"
	case ".mov", ".m4v":
		return "video"
	case ".m4a", ".opus", ".oga":
		return "audio"
	case ".pdf":
		return "pdf"
	case ".html", ".htm":
		return "html"
	case ".md", ".markdown":
		return "markdown"
	case ".csv", ".tsv", ".xlsx", ".xlsm":
		return "table"
	case ".docx", ".docm", ".dotx", ".pptx", ".odt", ".ods", ".odp", ".odg", ".epub", ".rtf":
		return "doc"
	case ".zip", ".jar", ".apk":
		return "zip"
	case ".glb":
		return "model"
	}
	if k := fileKind(name); k != "text" {
		return k
	}
	if viewCode[ext] || name == "Dockerfile" || name == "Makefile" {
		return "code"
	}
	return "text"
}

func listDir(root, dir string) ([]WSEntry, bool, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, false, err
	}
	out := []WSEntry{}
	for _, e := range ents {
		full := filepath.Join(dir, e.Name())
		info, err := os.Stat(full) // sigue los enlaces
		if err != nil {
			continue
		}
		r, _ := filepath.Rel(root, full)
		k := "dir"
		if !info.IsDir() {
			k = viewKind(e.Name())
		}
		out = append(out, WSEntry{Name: e.Name(), Path: filepath.ToSlash(r), Dir: info.IsDir(), Size: info.Size(), Time: info.ModTime(), Kind: k})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	if len(out) > viewMaxList {
		return out[:viewMaxList], true, nil
	}
	return out, false, nil
}

// View lee un archivo o una carpeta para enseñarlo en el visor.
func (c *Core) View(src, rel string) (*viewInfo, error) {
	if src == "" {
		src = "ws"
	}
	root, rootName, err := c.viewRoot(src)
	if err != nil {
		return nil, err
	}
	p, clean, err := c.viewPath(src, rel)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(p)
	if err != nil {
		if os.IsNotExist(err) {
			if clean == "" { // la carpeta todavía no se ha creado
				return &viewInfo{Src: src, Root: rootName, Name: rootName, Kind: "dir", Entries: []WSEntry{}}, nil
			}
			return nil, fmt.Errorf("«%s» ya no existe", clean)
		}
		return nil, err
	}
	v := &viewInfo{Src: src, Path: clean, Name: filepath.Base(p), Root: rootName, Size: st.Size(), Time: st.ModTime()}
	if st.IsDir() {
		if clean == "" {
			v.Name = rootName
		}
		v.Kind = "dir"
		v.Entries, v.Truncated, err = listDir(root, p)
		return v, err
	}
	if !st.Mode().IsRegular() {
		v.Kind = "binary"
		return v, nil
	}
	v.Kind = viewKind(v.Name)
	switch v.Kind {
	case "image", "video", "audio", "model":
		return v, nil
	case "pdf":
		return v, nil // el texto se pide aparte (ViewPDFText)
	case "table", "doc", "zip":
		if st.Size() > viewMaxDoc {
			v.Kind, v.Note = "binary", "Es demasiado grande para abrirlo aquí."
			return v, nil
		}
		if err := v.readDocument(p); err != nil {
			v.Kind, v.Note = "binary", "No he podido leerlo: "+err.Error()
		}
		return v, nil
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, viewMaxText+1))
	if err != nil {
		return nil, err
	}
	if len(b) > viewMaxText {
		b, v.Truncated = b[:viewMaxText], true
	}
	if bytes.IndexByte(b[:min(len(b), 8000)], 0) >= 0 {
		v.Kind = "binary"
		return v, nil
	}
	v.Text = cleanText(b)
	return v, nil
}

// cleanText deja UTF-8 válido: si no lo es, lo toma como Latin-1.
func cleanText(b []byte) string {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	// Al cortar por tamaño puede quedar medio carácter al final.
	for i := 0; i < 3 && len(b) > 0 && !utf8.Valid(b); i++ {
		if r, n := utf8.DecodeLastRune(b); r == utf8.RuneError && n == 1 {
			b = b[:len(b)-1]
			continue
		}
		break
	}
	if utf8.Valid(b) {
		return string(b)
	}
	r := make([]rune, len(b))
	for i, x := range b {
		r[i] = rune(x)
	}
	return string(r)
}

// ViewPDFText saca el texto de un PDF, para donde el navegador no sabe
// enseñarlos (el WebView de Android).
func (c *Core) ViewPDFText(src, rel string) (string, error) {
	p, _, err := c.viewPath(src, rel)
	if err != nil {
		return "", err
	}
	text, err := pdfText(p)
	return strings.TrimSpace(text), err
}

var docSection = regexp.MustCompile(`(?m)^--- (Hoja|Diapositiva|Página) (\d+) ---$`)

func (v *viewInfo) readDocument(p string) error {
	ext := strings.ToLower(filepath.Ext(p))
	switch v.Kind {
	case "zip":
		z, err := zip.OpenReader(p)
		if err != nil {
			return err
		}
		defer z.Close()
		v.Entries = []WSEntry{}
		for _, f := range z.File {
			if len(v.Entries) >= viewMaxList {
				v.Truncated = true
				break
			}
			v.Entries = append(v.Entries, WSEntry{Name: f.Name, Path: f.Name, Dir: f.FileInfo().IsDir(), Size: int64(f.UncompressedSize64), Time: f.Modified})
		}
		return nil
	case "table":
		if ext == ".csv" || ext == ".tsv" {
			f, err := os.Open(p)
			if err != nil {
				return err
			}
			defer f.Close()
			b, err := io.ReadAll(io.LimitReader(f, 8<<20))
			if err != nil {
				return err
			}
			text := cleanText(b)
			rows, cut := csvRows(text, csvComma(text, ext))
			v.Truncated = cut || v.Size > int64(len(b))
			v.Sheets = []viewSheet{{Rows: rows}}
			return nil
		}
		text, err := documentText(p)
		if err != nil {
			return err
		}
		v.Sheets = []viewSheet{}
		loc := docSection.FindAllStringSubmatchIndex(text, -1)
		for i, l := range loc {
			end := len(text)
			if i+1 < len(loc) {
				end = loc[i+1][0]
			}
			rows, cut := csvRows(text[l[1]:end], ',')
			v.Truncated = v.Truncated || cut
			v.Sheets = append(v.Sheets, viewSheet{Name: "Hoja " + text[l[4]:l[5]], Rows: rows})
		}
		return nil
	}
	if ext == ".docx" || ext == ".docm" || ext == ".dotx" {
		h, err := docxHTML(p)
		v.Doc = h
		return err
	}
	text, err := documentText(p)
	if err != nil {
		return err
	}
	v.Doc, v.Truncated = textHTML(text)
	return nil
}

// textHTML convierte el texto de un documento en párrafos HTML.
func textHTML(text string) (string, bool) {
	cut := false
	if len(text) > viewMaxText {
		text, cut = cleanText([]byte(text[:viewMaxText])), true
	}
	var sb strings.Builder
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l == "" {
			continue
		}
		if m := docSection.FindStringSubmatch(l); m != nil {
			fmt.Fprintf(&sb, "<h3 class=\"docsec\">%s %s</h3>", m[1], m[2])
			continue
		}
		sb.WriteString("<p>" + html.EscapeString(l) + "</p>")
	}
	return sb.String(), cut
}

func csvComma(text, ext string) rune {
	if ext == ".tsv" {
		return '\t'
	}
	line, _, _ := strings.Cut(text, "\n")
	best, n := ',', strings.Count(line, ",")
	for _, r := range []rune{';', '\t'} {
		if k := strings.Count(line, string(r)); k > n {
			best, n = r, k
		}
	}
	return best
}

func csvRows(text string, comma rune) ([][]string, bool) {
	r := csv.NewReader(strings.NewReader(strings.TrimLeft(text, "\r\n")))
	r.Comma, r.FieldsPerRecord, r.LazyQuotes = comma, -1, true
	rows, cut := [][]string{}, false
	for {
		row, err := r.Read()
		if err != nil {
			return rows, cut
		}
		if len(rows) >= viewMaxRows {
			return rows, true
		}
		if len(row) > viewMaxCols {
			row, cut = row[:viewMaxCols], true
		}
		rows = append(rows, row)
	}
}

// docxHTML pasa un Word a HTML sencillo: títulos, listas, tablas, negrita y
// cursiva. Todo el texto va escapado, así que se puede meter en la página.
func docxHTML(p string) (string, error) {
	z, err := zip.OpenReader(p)
	if err != nil {
		return "", err
	}
	defer z.Close()
	f, err := z.Open("word/document.xml")
	if err != nil {
		return "", errors.New("no parece un documento de Word")
	}
	defer f.Close()
	d := xml.NewDecoder(io.LimitReader(f, viewMaxDoc))
	d.Strict = false
	var out, par strings.Builder
	tag, bold, ital, inText, inRun, list := "p", false, false, false, false, false
	attr := func(t xml.StartElement) string {
		for _, a := range t.Attr {
			if a.Name.Local == "val" {
				return a.Value
			}
		}
		return ""
	}
	setList := func(on bool) {
		if on != list {
			out.WriteString(map[bool]string{true: "<ul>", false: "</ul>"}[on])
			list = on
		}
	}
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "p":
				tag = "p"
				par.Reset()
			case "pStyle":
				s := strings.ToLower(attr(t))
				if s == "title" || s == "ttulo" || s == "puesto" {
					tag = "h1"
				} else if strings.HasPrefix(s, "heading") || strings.HasPrefix(s, "ttulo") || strings.HasPrefix(s, "título") {
					n := s[len(s)-1]
					if n < '1' || n > '4' {
						n = '4'
					}
					tag = "h" + string(n)
				} else if strings.HasPrefix(s, "list") || strings.HasPrefix(s, "prrafodelista") {
					tag = "li"
				}
			case "numPr":
				if tag == "p" {
					tag = "li"
				}
			case "r":
				bold, ital, inRun = false, false, true
			case "b":
				bold = inRun && attr(t) != "0" && attr(t) != "false"
			case "i":
				ital = inRun && attr(t) != "0" && attr(t) != "false"
			case "t":
				inText = true
			case "tab":
				if inRun {
					par.WriteString("&emsp;")
				}
			case "br":
				par.WriteString("<br>")
			case "tbl":
				setList(false)
				out.WriteString("<table>")
			case "tr":
				out.WriteString("<tr>")
			case "tc":
				out.WriteString("<td>")
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inText = false
			case "r":
				inRun = false
			case "p":
				if strings.TrimSpace(par.String()) != "" {
					setList(tag == "li")
					body := par.String()
					if tag == "li" { // algunos Word llevan la viñeta escrita
						body = strings.TrimPrefix(body, "• ")
					}
					out.WriteString("<" + tag + ">" + body + "</" + tag + ">")
				}
				par.Reset()
			case "tbl":
				out.WriteString("</table>")
			case "tr":
				out.WriteString("</tr>")
			case "tc":
				setList(false)
				out.WriteString("</td>")
			}
		case xml.CharData:
			if !inText {
				continue
			}
			s := html.EscapeString(string(t))
			if ital {
				s = "<i>" + s + "</i>"
			}
			if bold {
				s = "<b>" + s + "</b>"
			}
			par.WriteString(s)
		}
	}
	setList(false)
	return out.String(), nil
}

// ---------- HTTP ----------

func escPath(p string) string {
	l := strings.Split(p, "/")
	for i := range l {
		l[i] = url.PathEscape(l[i])
	}
	return strings.Join(l, "/")
}

// viewAPI atiende /app/api/view:
//
//	GET ?src=ws|files&path=…          lo que hay que enseñar
//	GET ?src=…&path=…&text=1          el texto de un PDF
//	POST {"paths":["informe.docx"]}   cuáles existen y en qué sitio
func (g *GUIServer) viewAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var in struct {
			Paths []string `json:"paths"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, map[string]any{"found": g.core.FindPaths(in.Paths)})
		return
	}
	q := r.URL.Query()
	src, rel := q.Get("src"), q.Get("path")
	if q.Get("text") == "1" {
		t, err := g.core.ViewPDFText(src, rel)
		if err != nil {
			writeErr(w, err)
			return
		}
		doc, cut := textHTML(t)
		writeJSON(w, map[string]any{"doc": doc, "truncated": cut})
		return
	}
	v, err := g.core.View(src, rel)
	if err != nil {
		writeErr(w, err)
		return
	}
	if v.Kind != "dir" {
		v.URL = "/app/vista/" + g.viewKey + "/" + v.Src + "/" + escPath(v.Path)
	}
	writeJSON(w, v)
}

type foundPath struct {
	Src  string `json:"src"`
	Path string `json:"path"`
	Dir  bool   `json:"dir,omitempty"`
}

// FindPaths dice cuáles de los textos son archivos o carpetas de verdad, para
// convertirlos en enlaces dentro del chat.
func (c *Core) FindPaths(l []string) map[string]foundPath {
	out := map[string]foundPath{}
	for i, s := range l {
		if i >= 400 {
			break
		}
		if s == "" || len(s) > 600 || strings.ContainsAny(s, "\n\x00") {
			continue
		}
		for _, src := range []string{"ws", "files"} {
			p, clean, err := c.viewPath(src, s)
			if err != nil || clean == "" {
				continue
			}
			if st, err := os.Stat(p); err == nil {
				out[s] = foundPath{Src: src, Path: clean, Dir: st.IsDir()}
				break
			}
		}
	}
	return out
}

// serveView sirve /app/vista/<clave>/<sitio>/<ruta>. La clave va en la ruta (y
// no es el token de la API) para que una página HTML del proyecto encuentre
// sus estilos, imágenes y scripts con rutas relativas. Esa página corre en
// una caja: sin acceso a la app, a su token ni a otros servicios del equipo.
func (g *GUIServer) serveView(w http.ResponseWriter, r *http.Request) {
	key, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/app/vista/"), "/")
	src, rel, _ := strings.Cut(rest, "/")
	if !localHost(r.Host) || g.viewKey == "" || key != g.viewKey {
		http.Error(w, "no autorizado", http.StatusUnauthorized)
		return
	}
	p, clean, err := g.core.viewPath(src, rel)
	if err != nil || clean == "" {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(p)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	ext := strings.ToLower(filepath.Ext(p))
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Type", viewContentType(ext))
	switch ext {
	case ".pdf":
		// Sin caja: el visor de PDF del navegador no arranca dentro de una.
	case ".html", ".htm":
		own := "http://" + r.Host
		h.Set("Content-Security-Policy", "sandbox allow-scripts allow-forms; default-src "+own+" https: data: blob: 'unsafe-inline' 'unsafe-eval'; connect-src https:; frame-src https:; form-action 'none'")
	default:
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	}
	if r.URL.Query().Get("dl") == "1" {
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filepath.Base(p)}))
	}
	http.ServeContent(w, r, st.Name(), st.ModTime(), f)
}

func viewContentType(ext string) string {
	// Los tipos importantes, fijos: el registro de Windows a veces miente.
	switch ext {
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json":
		return "application/json"
	case ".pdf":
		return "application/pdf"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".mp4", ".m4v", ".mov":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mp3":
		return "audio/mpeg"
	case ".wav":
		return "audio/wav"
	case ".ogg", ".oga", ".opus":
		return "audio/ogg"
	case ".m4a":
		return "audio/mp4"
	}
	if t := mime.TypeByExtension(ext); t != "" && !strings.Contains(t, "html") && !strings.Contains(t, "xml") {
		return t
	}
	return "application/octet-stream"
}
