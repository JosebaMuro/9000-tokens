package main

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/go-pdf/fpdf"
	"github.com/ledongthuc/pdf"
)

// Documentos: leer el texto de PDF, Word, Excel, PowerPoint, OpenDocument,
// EPUB, HTML y CSV, y crear documentos Word (.docx), Excel (.xlsx), PDF,
// HTML o CSV a partir de Markdown o de filas. Todo en Go, sin programas
// externos, así funciona igual en Windows, Linux, Termux y la app.

const docMaxChars = 60000

func readDocumentTool(ws string, a map[string]any) (string, bool) {
	p, err := insideDir(ws, argStr(a, "path"))
	if err != nil {
		return err.Error(), false
	}
	text, err := documentText(p)
	if err != nil {
		return "No pude leerlo: " + err.Error(), false
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "El documento no tiene texto (¿es un PDF escaneado? Entonces es una imagen: prueba analyze_image con una captura).", true
	}
	r := []rune(text)
	start := argInt(a, "start")
	if start < 0 || start > len(r) {
		start = 0
	}
	end := min(len(r), start+docMaxChars)
	out := string(r[start:end])
	if end < len(r) {
		out += fmt.Sprintf("\n\n… (%d caracteres en total; sigue con start=%d)", len(r), end)
	}
	return out, true
}

func documentText(p string) (string, error) {
	ext := strings.ToLower(filepath.Ext(p))
	switch ext {
	case ".pdf":
		return pdfText(p)
	case ".docx", ".docm", ".dotx":
		return ooxmlText(p, "word/document.xml", nil)
	case ".pptx":
		return pptxText(p)
	case ".xlsx", ".xlsm":
		return xlsxText(p)
	case ".odt", ".ods", ".odp", ".odg":
		return ooxmlText(p, "content.xml", nil)
	case ".epub":
		return epubText(p)
	case ".html", ".htm", ".xhtml":
		b, err := os.ReadFile(p)
		return htmlToText(string(b)), err
	case ".rtf":
		b, err := os.ReadFile(p)
		return rtfText(string(b)), err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	if bytes.IndexByte(b[:min(len(b), 8000)], 0) >= 0 {
		return "", fmt.Errorf("formato no admitido (%s)", ext)
	}
	return string(b), nil
}

func pdfText(p string) (text string, err error) {
	// La librería puede entrar en pánico con archivos dañados o protegidos.
	defer func() {
		if r := recover(); r != nil {
			text, err = "", fmt.Errorf("el PDF está dañado o protegido")
		}
	}()
	f, r, err := pdf.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var sb strings.Builder
	n := r.NumPage()
	for i := 1; i <= n; i++ {
		pg := r.Page(i)
		if pg.V.IsNull() {
			continue
		}
		fmt.Fprintf(&sb, "\n--- Página %d ---\n%s\n", i, pdfLines(pg.Content().Text))
		if sb.Len() > docMaxChars*4 {
			fmt.Fprintf(&sb, "\n… (quedan %d páginas)\n", n-i)
			break
		}
	}
	return sb.String(), nil
}

// pdfLines junta las letras de una página según su sitio: otra altura es otra
// línea y un hueco a lo ancho es un espacio.
func pdfLines(l []pdf.Text) string {
	var sb strings.Builder
	space := true
	n := 0 // letras del trozo (hay PDF que dan la misma X a todo el trozo)
	for i, t := range l {
		if i > 0 {
			p := l[i-1]
			size := math.Max(math.Max(p.FontSize, t.FontSize), 4)
			end := p.X + p.W
			if p.W == 0 {
				end = p.X + float64(n)*size*0.6
			}
			switch {
			case math.Abs(t.Y-p.Y) > size*0.5:
				sb.WriteByte('\n')
				space, n = true, 0
			case t.X != p.X:
				if gap := t.X - end; !space && (gap > size*0.18 || t.X < p.X-size) {
					sb.WriteByte(' ')
				}
				n = 0
			}
		}
		n++
		sb.WriteString(t.S)
		space = strings.HasSuffix(t.S, " ")
	}
	return sb.String()
}

// xmlText saca el texto de un XML de Office: un salto por cada párrafo.
func xmlText(r io.Reader) string {
	d := xml.NewDecoder(r)
	d.Strict = false
	var sb strings.Builder
	for {
		tok, err := d.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "tab":
				sb.WriteByte('\t')
			case "br", "line-break":
				sb.WriteByte('\n')
			case "s":
				sb.WriteByte(' ')
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "p", "h", "tr":
				sb.WriteByte('\n')
			case "tc", "table-cell":
				sb.WriteByte('\t')
			}
		case xml.CharData:
			sb.Write(t)
		}
	}
	return sb.String()
}

func ooxmlText(p, inner string, _ any) (string, error) {
	z, err := zip.OpenReader(p)
	if err != nil {
		return "", err
	}
	defer z.Close()
	for _, f := range z.File {
		if f.Name == inner {
			rc, err := f.Open()
			if err != nil {
				return "", err
			}
			defer rc.Close()
			return xmlText(io.LimitReader(rc, 64<<20)), nil
		}
	}
	return "", fmt.Errorf("no encuentro %s dentro", inner)
}

var numRe = regexp.MustCompile(`\d+`)

func zipNumSort(names []string) {
	sort.Slice(names, func(i, j int) bool {
		a, _ := strconv.Atoi(numRe.FindString(filepath.Base(names[i])))
		b, _ := strconv.Atoi(numRe.FindString(filepath.Base(names[j])))
		return a < b
	})
}

func pptxText(p string) (string, error) {
	z, err := zip.OpenReader(p)
	if err != nil {
		return "", err
	}
	defer z.Close()
	files := map[string]*zip.File{}
	var slides []string
	for _, f := range z.File {
		files[f.Name] = f
		if strings.HasPrefix(f.Name, "ppt/slides/slide") && strings.HasSuffix(f.Name, ".xml") {
			slides = append(slides, f.Name)
		}
	}
	zipNumSort(slides)
	var sb strings.Builder
	for i, s := range slides {
		rc, err := files[s].Open()
		if err != nil {
			continue
		}
		fmt.Fprintf(&sb, "\n--- Diapositiva %d ---\n%s", i+1, xmlText(rc))
		rc.Close()
	}
	return sb.String(), nil
}

func xlsxText(p string) (string, error) {
	z, err := zip.OpenReader(p)
	if err != nil {
		return "", err
	}
	defer z.Close()
	var shared []string
	var sheets []string
	files := map[string]*zip.File{}
	for _, f := range z.File {
		files[f.Name] = f
		if strings.HasPrefix(f.Name, "xl/worksheets/sheet") && strings.HasSuffix(f.Name, ".xml") {
			sheets = append(sheets, f.Name)
		}
	}
	if f := files["xl/sharedStrings.xml"]; f != nil {
		rc, err := f.Open()
		if err == nil {
			var sst struct {
				SI []struct {
					T string `xml:"t"`
					R []struct {
						T string `xml:"t"`
					} `xml:"r"`
				} `xml:"si"`
			}
			_ = xml.NewDecoder(rc).Decode(&sst)
			rc.Close()
			for _, si := range sst.SI {
				s := si.T
				for _, r := range si.R {
					s += r.T
				}
				shared = append(shared, s)
			}
		}
	}
	zipNumSort(sheets)
	var sb strings.Builder
	for i, s := range sheets {
		rc, err := files[s].Open()
		if err != nil {
			continue
		}
		var ws struct {
			Rows []struct {
				C []struct {
					R  string `xml:"r,attr"`
					T  string `xml:"t,attr"`
					V  string `xml:"v"`
					IS struct {
						T string `xml:"t"`
					} `xml:"is"`
				} `xml:"c"`
			} `xml:"sheetData>row"`
		}
		_ = xml.NewDecoder(rc).Decode(&ws)
		rc.Close()
		fmt.Fprintf(&sb, "\n--- Hoja %d ---\n", i+1)
		w := csv.NewWriter(&sb)
		for _, row := range ws.Rows {
			var cells []string
			for _, c := range row.C {
				col := colIndex(c.R)
				for len(cells) < col {
					cells = append(cells, "")
				}
				v := c.V
				switch c.T {
				case "s":
					if n, err := strconv.Atoi(c.V); err == nil && n < len(shared) {
						v = shared[n]
					}
				case "inlineStr":
					v = c.IS.T
				}
				cells = append(cells, v)
			}
			w.Write(cells)
		}
		w.Flush()
	}
	return sb.String(), nil
}

// colIndex: «C7» → 2.
func colIndex(ref string) int {
	n := 0
	for _, r := range ref {
		if r < 'A' || r > 'Z' {
			break
		}
		n = n*26 + int(r-'A'+1)
	}
	if n == 0 {
		return 0
	}
	return n - 1
}

func epubText(p string) (string, error) {
	z, err := zip.OpenReader(p)
	if err != nil {
		return "", err
	}
	defer z.Close()
	var names []string
	files := map[string]*zip.File{}
	for _, f := range z.File {
		ext := strings.ToLower(filepath.Ext(f.Name))
		if ext == ".xhtml" || ext == ".html" || ext == ".htm" {
			names = append(names, f.Name)
			files[f.Name] = f
		}
	}
	sort.Strings(names)
	var sb strings.Builder
	for _, n := range names {
		rc, err := files[n].Open()
		if err != nil {
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(rc, 8<<20))
		rc.Close()
		sb.WriteString(htmlToText(string(b)) + "\n\n")
	}
	return sb.String(), nil
}

var rtfCtl = regexp.MustCompile(`\\[a-z]+-?\d* ?|[{}]`)

func rtfText(s string) string {
	s = strings.ReplaceAll(s, `\par`, "\n")
	s = regexp.MustCompile(`\\'([0-9a-f]{2})`).ReplaceAllStringFunc(s, func(m string) string {
		n, _ := strconv.ParseUint(m[2:], 16, 8)
		return string(rune(n)) // Windows-1252 ≈ Latin-1 para lo habitual
	})
	return rtfCtl.ReplaceAllString(s, "")
}

// ---------- Crear ----------

type mdBlock struct {
	kind  string // h1..h6, p, li, ol, code, hr, quote
	text  string
	level int
}

func parseMarkdown(md string) []mdBlock {
	var out []mdBlock
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	var para []string
	flush := func() {
		if len(para) > 0 {
			out = append(out, mdBlock{kind: "p", text: strings.Join(para, " ")})
			para = nil
		}
	}
	olRe := regexp.MustCompile(`^\d+[.)]\s+`)
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(t, "```"):
			flush()
			var code []string
			for i++; i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```"); i++ {
				code = append(code, lines[i])
			}
			out = append(out, mdBlock{kind: "code", text: strings.Join(code, "\n")})
		case t == "":
			flush()
		case strings.HasPrefix(t, "#"):
			flush()
			n := len(t) - len(strings.TrimLeft(t, "#"))
			out = append(out, mdBlock{kind: "h", level: min(n, 6), text: strings.TrimSpace(t[n:])})
		case t == "---" || t == "***" || t == "___":
			flush()
			out = append(out, mdBlock{kind: "hr"})
		case strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* ") || strings.HasPrefix(t, "+ "):
			flush()
			out = append(out, mdBlock{kind: "li", text: strings.TrimSpace(t[2:]), level: (len(l) - len(strings.TrimLeft(l, " "))) / 2})
		case olRe.MatchString(t):
			flush()
			out = append(out, mdBlock{kind: "ol", text: olRe.ReplaceAllString(t, ""), level: (len(l) - len(strings.TrimLeft(l, " "))) / 2})
		case strings.HasPrefix(t, ">"):
			flush()
			out = append(out, mdBlock{kind: "quote", text: strings.TrimSpace(strings.TrimLeft(t, ">"))})
		case strings.HasPrefix(t, "|") && strings.HasSuffix(t, "|"):
			flush()
			if !regexp.MustCompile(`^\|[\s:|-]+\|$`).MatchString(t) {
				out = append(out, mdBlock{kind: "row", text: t})
			}
		default:
			para = append(para, t)
		}
	}
	flush()
	return out
}

// inline: trozos con negrita/cursiva/código.
type span struct {
	text         string
	bold, italic bool
	code         bool
	link         string
}

var inlineRe = regexp.MustCompile(`\*\*(.+?)\*\*|__(.+?)__|\*(.+?)\*|_(.+?)_|` + "`([^`]+)`" + `|\[([^\]]+)\]\(([^)]+)\)`)

func parseInline(s string) []span {
	var out []span
	last := 0
	for _, m := range inlineRe.FindAllStringSubmatchIndex(s, -1) {
		if m[0] > last {
			out = append(out, span{text: s[last:m[0]]})
		}
		g := func(i int) string {
			if m[2*i] < 0 {
				return ""
			}
			return s[m[2*i]:m[2*i+1]]
		}
		switch {
		case g(1) != "" || g(2) != "":
			out = append(out, span{text: g(1) + g(2), bold: true})
		case g(3) != "" || g(4) != "":
			out = append(out, span{text: g(3) + g(4), italic: true})
		case g(5) != "":
			out = append(out, span{text: g(5), code: true})
		case g(6) != "":
			out = append(out, span{text: g(6), link: g(7)})
		}
		last = m[1]
	}
	if last < len(s) {
		out = append(out, span{text: s[last:]})
	}
	return out
}

func plainInline(s string) string {
	var sb strings.Builder
	for _, sp := range parseInline(s) {
		sb.WriteString(sp.text)
		if sp.link != "" {
			sb.WriteString(" (" + sp.link + ")")
		}
	}
	return sb.String()
}

func tableCells(row string) []string {
	row = strings.Trim(strings.TrimSpace(row), "|")
	var c []string
	for _, x := range strings.Split(row, "|") {
		c = append(c, strings.TrimSpace(x))
	}
	return c
}

func markdownToHTML(title, md string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "<!DOCTYPE html>\n<html lang=\"es\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><title>%s</title>\n<style>body{font-family:system-ui,sans-serif;max-width:860px;margin:2em auto;padding:0 1em;line-height:1.55;color:#222}pre{background:#f4f4f4;padding:1em;overflow:auto;border-radius:6px}code{background:#f4f4f4;padding:0 .25em;border-radius:3px}table{border-collapse:collapse}td,th{border:1px solid #ccc;padding:.3em .6em}blockquote{border-left:4px solid #ccc;margin:0;padding-left:1em;color:#555}</style></head><body>\n", html.EscapeString(title))
	inl := func(s string) string {
		var b strings.Builder
		for _, sp := range parseInline(s) {
			t := html.EscapeString(sp.text)
			switch {
			case sp.bold:
				t = "<strong>" + t + "</strong>"
			case sp.italic:
				t = "<em>" + t + "</em>"
			case sp.code:
				t = "<code>" + t + "</code>"
			case sp.link != "":
				t = "<a href=\"" + html.EscapeString(sp.link) + "\">" + t + "</a>"
			}
			b.WriteString(t)
		}
		return b.String()
	}
	blocks := parseMarkdown(md)
	for i := 0; i < len(blocks); i++ {
		b := blocks[i]
		switch b.kind {
		case "h":
			fmt.Fprintf(&sb, "<h%d>%s</h%d>\n", b.level, inl(b.text), b.level)
		case "p":
			fmt.Fprintf(&sb, "<p>%s</p>\n", inl(b.text))
		case "code":
			fmt.Fprintf(&sb, "<pre><code>%s</code></pre>\n", html.EscapeString(b.text))
		case "hr":
			sb.WriteString("<hr>\n")
		case "quote":
			fmt.Fprintf(&sb, "<blockquote>%s</blockquote>\n", inl(b.text))
		case "li", "ol":
			tag := map[string]string{"li": "ul", "ol": "ol"}[b.kind]
			sb.WriteString("<" + tag + ">\n")
			for ; i < len(blocks) && blocks[i].kind == b.kind; i++ {
				fmt.Fprintf(&sb, "<li>%s</li>\n", inl(blocks[i].text))
			}
			i--
			sb.WriteString("</" + tag + ">\n")
		case "row":
			sb.WriteString("<table>\n")
			first := true
			for ; i < len(blocks) && blocks[i].kind == "row"; i++ {
				cell := "td"
				if first {
					cell = "th"
				}
				sb.WriteString("<tr>")
				for _, c := range tableCells(blocks[i].text) {
					fmt.Fprintf(&sb, "<%s>%s</%s>", cell, inl(c), cell)
				}
				sb.WriteString("</tr>\n")
				first = false
			}
			i--
			sb.WriteString("</table>\n")
		}
	}
	sb.WriteString("</body></html>\n")
	return sb.String()
}

func xmlEsc(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func writeZip(path string, files [][2]string) error {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, f := range files {
		w, err := z.Create(f[0])
		if err != nil {
			return err
		}
		if _, err := w.Write([]byte(f[1])); err != nil {
			return err
		}
	}
	if err := z.Close(); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

func markdownToDocx(path, title, md string) error {
	var body strings.Builder
	runs := func(s string, extra string) string {
		var b strings.Builder
		for _, sp := range parseInline(s) {
			rpr := extra
			if sp.bold {
				rpr += "<w:b/>"
			}
			if sp.italic {
				rpr += "<w:i/>"
			}
			if sp.code {
				rpr += `<w:rFonts w:ascii="Consolas" w:hAnsi="Consolas"/>`
			}
			t := sp.text
			if sp.link != "" {
				t += " (" + sp.link + ")"
				rpr += `<w:color w:val="1F5FBF"/><w:u w:val="single"/>`
			}
			if rpr != "" {
				rpr = "<w:rPr>" + rpr + "</w:rPr>"
			}
			fmt.Fprintf(&b, `<w:r>%s<w:t xml:space="preserve">%s</w:t></w:r>`, rpr, xmlEsc(t))
		}
		return b.String()
	}
	para := func(style, content string) {
		ppr := ""
		if style != "" {
			ppr = `<w:pPr><w:pStyle w:val="` + style + `"/></w:pPr>`
		}
		body.WriteString("<w:p>" + ppr + content + "</w:p>")
	}
	n := 0
	for _, b := range parseMarkdown(md) {
		switch b.kind {
		case "h":
			para(fmt.Sprintf("Heading%d", b.level), runs(b.text, ""))
		case "p":
			para("", runs(b.text, ""))
		case "li":
			para("ListParagraph", runs(strings.Repeat("    ", b.level)+"• "+b.text, ""))
		case "ol":
			n++
			para("ListParagraph", runs(fmt.Sprintf("%s%d. %s", strings.Repeat("    ", b.level), n, b.text), ""))
			continue
		case "quote":
			para("Quote", runs(b.text, "<w:i/>"))
		case "code":
			for _, l := range strings.Split(b.text, "\n") {
				para("", fmt.Sprintf(`<w:r><w:rPr><w:rFonts w:ascii="Consolas" w:hAnsi="Consolas"/><w:sz w:val="18"/></w:rPr><w:t xml:space="preserve">%s</w:t></w:r>`, xmlEsc(l)))
			}
		case "hr":
			body.WriteString(`<w:p><w:pPr><w:pBdr><w:bottom w:val="single" w:sz="6" w:space="1" w:color="999999"/></w:pBdr></w:pPr></w:p>`)
		case "row":
			para("", runs(strings.Join(tableCells(b.text), "  |  "), ""))
		}
		n = 0
	}
	doc := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>` + body.String() +
		`<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1417" w:right="1417" w:bottom="1417" w:left="1417" w:header="708" w:footer="708" w:gutter="0"/></w:sectPr></w:body></w:document>`
	styles := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
<w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Calibri" w:hAnsi="Calibri" w:eastAsia="Calibri" w:cs="Calibri"/><w:sz w:val="22"/><w:lang w:val="es-ES"/></w:rPr></w:rPrDefault><w:pPrDefault><w:pPr><w:spacing w:after="120" w:line="276" w:lineRule="auto"/></w:pPr></w:pPrDefault></w:docDefaults>
<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/></w:style>`
	for i, sz := range []int{36, 30, 26, 24, 22, 22} {
		styles += fmt.Sprintf(`<w:style w:type="paragraph" w:styleId="Heading%d"><w:name w:val="heading %d"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/><w:pPr><w:keepNext/><w:spacing w:before="240" w:after="120"/><w:outlineLvl w:val="%d"/></w:pPr><w:rPr><w:b/><w:color w:val="1F3864"/><w:sz w:val="%d"/></w:rPr></w:style>`, i+1, i+1, i, sz)
	}
	styles += `<w:style w:type="paragraph" w:styleId="ListParagraph"><w:name w:val="List Paragraph"/><w:basedOn w:val="Normal"/><w:pPr><w:ind w:left="360"/><w:spacing w:after="60"/></w:pPr></w:style>
<w:style w:type="paragraph" w:styleId="Quote"><w:name w:val="Quote"/><w:basedOn w:val="Normal"/><w:pPr><w:ind w:left="720"/></w:pPr><w:rPr><w:color w:val="555555"/></w:rPr></w:style></w:styles>`
	return writeZip(path, [][2]string{
		{"[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/><Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/><Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/></Types>`},
		{"_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/></Relationships>`},
		{"word/_rels/document.xml.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`},
		{"docProps/core.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>` + xmlEsc(title) + `</dc:title><dc:creator>Infinito</dc:creator></cp:coreProperties>`},
		{"word/document.xml", doc},
		{"word/styles.xml", styles},
	})
}

func colName(i int) string {
	s := ""
	for i++; i > 0; i = (i - 1) / 26 {
		s = string(rune('A'+(i-1)%26)) + s
	}
	return s
}

// rowsToXlsx escribe una o varias hojas. sheets: nombre → filas.
func rowsToXlsx(path string, names []string, sheets [][][]string) error {
	files := [][2]string{}
	var ctOver, wbSheets, wbRels strings.Builder
	for i, name := range names {
		var sd strings.Builder
		for r, row := range sheets[i] {
			fmt.Fprintf(&sd, `<row r="%d">`, r+1)
			for cIdx, v := range row {
				ref := fmt.Sprintf("%s%d", colName(cIdx), r+1)
				style := ""
				if r == 0 && len(sheets[i]) > 1 {
					style = ` s="1"`
				}
				if isNumberCell(v) {
					fmt.Fprintf(&sd, `<c r="%s"%s><v>%s</v></c>`, ref, style, v)
				} else if v != "" {
					fmt.Fprintf(&sd, `<c r="%s" t="inlineStr"%s><is><t xml:space="preserve">%s</t></is></c>`, ref, style, xmlEsc(v))
				}
			}
			sd.WriteString("</row>")
		}
		files = append(files, [2]string{fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1),
			`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>` + sd.String() + `</sheetData></worksheet>`})
		fmt.Fprintf(&ctOver, `<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, i+1)
		fmt.Fprintf(&wbSheets, `<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, xmlEsc(short(name, 31)), i+1, i+1)
		fmt.Fprintf(&wbRels, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet%d.xml"/>`, i+1, i+1)
	}
	n := len(names)
	files = append(files,
		[2]string{"[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>` + ctOver.String() + `</Types>`},
		[2]string{"_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		[2]string{"xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets>` + wbSheets.String() + `</sheets></workbook>`},
		[2]string{"xl/_rels/workbook.xml.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` + wbRels.String() + fmt.Sprintf(`<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>`, n+1) + `</Relationships>`},
		[2]string{"xl/styles.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font></fonts><fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills><borders count="1"><border/></borders><cellStyleXfs count="1"><xf/></cellStyleXfs><cellXfs count="2"><xf fontId="0"/><xf fontId="1" applyFont="1"/></cellXfs></styleSheet>`},
	)
	return writeZip(path, files)
}

func markdownToPDF(path, title, md string) error {
	p := fpdf.New("P", "mm", "A4", "")
	p.SetTitle(title, true)
	p.SetCreator("Infinito", true)
	p.SetMargins(18, 18, 18)
	p.SetAutoPageBreak(true, 18)
	tr := p.UnicodeTranslatorFromDescriptor("")
	clean := func(s string) string {
		// Las fuentes base solo tienen Windows-1252: lo demás se cambia.
		s = strings.NewReplacer("→", "->", "←", "<-", "•", "-", "✓", "v", "✗", "x", "…", "...", "—", "-", "–", "-", "“", "\"", "”", "\"", "‘", "'", "’", "'").Replace(s)
		return tr(s)
	}
	p.SetHeaderFuncMode(func() {}, false)
	p.SetFooterFunc(func() {
		p.SetY(-12)
		p.SetFont("Helvetica", "", 8)
		p.SetTextColor(140, 140, 140)
		p.CellFormat(0, 8, fmt.Sprintf("%d", p.PageNo()), "", 0, "C", false, 0, "")
	})
	p.AddPage()
	p.SetTextColor(30, 30, 30)
	write := func(s string, size float64, lh float64) {
		for _, sp := range parseInline(s) {
			style := ""
			if sp.bold {
				style += "B"
			}
			if sp.italic {
				style += "I"
			}
			font := "Helvetica"
			if sp.code {
				font = "Courier"
			}
			p.SetFont(font, style, size)
			t := sp.text
			if sp.link != "" {
				p.SetTextColor(31, 95, 191)
				p.WriteLinkString(lh, clean(t), sp.link)
				p.SetTextColor(30, 30, 30)
				continue
			}
			p.Write(lh, clean(t))
		}
		p.Ln(lh)
	}
	n := 0
	for _, b := range parseMarkdown(md) {
		switch b.kind {
		case "h":
			size := []float64{20, 16, 14, 12.5, 11.5, 11}[b.level-1]
			p.Ln(3)
			p.SetTextColor(31, 56, 100)
			p.SetFont("Helvetica", "B", size)
			p.MultiCell(0, size*0.5, clean(plainInline(b.text)), "", "L", false)
			p.SetTextColor(30, 30, 30)
			p.Ln(1.5)
		case "p":
			write(b.text, 11, 5.6)
			p.Ln(2)
		case "li", "ol":
			mark := "- "
			if b.kind == "ol" {
				n++
				mark = fmt.Sprintf("%d. ", n)
			}
			p.SetX(18 + 5 + float64(b.level)*5)
			write(mark+b.text, 11, 5.6)
			if b.kind == "ol" {
				continue
			}
		case "quote":
			p.SetTextColor(90, 90, 90)
			p.SetX(26)
			write(b.text, 11, 5.6)
			p.SetTextColor(30, 30, 30)
		case "code":
			p.SetFont("Courier", "", 9)
			p.SetFillColor(244, 244, 244)
			p.MultiCell(0, 4.4, clean(b.text), "", "L", true)
			p.Ln(2)
		case "hr":
			y := p.GetY() + 2
			p.SetDrawColor(180, 180, 180)
			p.Line(18, y, 192, y)
			p.Ln(5)
		case "row":
			cells := tableCells(b.text)
			w := 174.0 / float64(max(1, len(cells)))
			p.SetFont("Helvetica", "", 9.5)
			for _, c := range cells {
				p.CellFormat(w, 6.5, clean(short(plainInline(c), int(w/1.9))), "1", 0, "L", false, 0, "")
			}
			p.Ln(-1)
		}
		n = 0
	}
	return p.OutputFileAndClose(path)
}

func createDocumentTool(ws string, a map[string]any) (string, bool) {
	p, err := insideDir(ws, argStr(a, "path"))
	if err != nil {
		return err.Error(), false
	}
	format := strings.ToLower(strings.TrimPrefix(argStr(a, "format"), "."))
	if format == "" {
		format = strings.TrimPrefix(strings.ToLower(filepath.Ext(p)), ".")
	}
	if filepath.Ext(p) == "" {
		p += "." + format
	}
	title := argStr(a, "title")
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
	}
	content := argStr(a, "content")
	if src := argStr(a, "source"); src != "" && content == "" {
		sp, err := insideDir(ws, src)
		if err != nil {
			return err.Error(), false
		}
		b, err := os.ReadFile(sp)
		if err != nil {
			return err.Error(), false
		}
		content = string(b)
	}
	// Filas para hojas de cálculo: rows (lista de listas), o CSV/Markdown en content.
	rows := func() [][]string {
		var out [][]string
		if l, ok := a["rows"].([]any); ok {
			for _, r := range l {
				var row []string
				if cells, ok := r.([]any); ok {
					for _, c := range cells {
						if f, ok := c.(float64); ok {
							row = append(row, strconv.FormatFloat(f, 'f', -1, 64))
						} else if c == nil {
							row = append(row, "")
						} else if s, ok := c.(string); ok {
							row = append(row, s)
						} else {
							j, _ := json.Marshal(c)
							row = append(row, string(j))
						}
					}
				}
				out = append(out, row)
			}
			return out
		}
		if strings.Contains(content, "|") && strings.HasPrefix(strings.TrimSpace(content), "|") {
			for _, b := range parseMarkdown(content) {
				if b.kind == "row" {
					out = append(out, tableCells(b.text))
				}
			}
			return out
		}
		r := csv.NewReader(strings.NewReader(content))
		r.FieldsPerRecord = -1
		r.LazyQuotes = true
		if strings.Count(strings.SplitN(content, "\n", 2)[0], ";") > strings.Count(strings.SplitN(content, "\n", 2)[0], ",") {
			r.Comma = ';'
		}
		out, _ = r.ReadAll()
		return out
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err.Error(), false
	}
	switch format {
	case "docx":
		err = markdownToDocx(p, title, content)
	case "pdf":
		err = markdownToPDF(p, title, content)
	case "html", "htm":
		err = os.WriteFile(p, []byte(markdownToHTML(title, content)), 0o644)
	case "md", "txt":
		err = os.WriteFile(p, []byte(content), 0o644)
	case "xlsx":
		rs := rows()
		if len(rs) == 0 {
			return "Faltan los datos: pasa rows o un CSV/tabla en content.", false
		}
		sheet := argStr(a, "sheet")
		if sheet == "" {
			sheet = "Hoja1"
		}
		err = rowsToXlsx(p, []string{sheet}, [][][]string{rs})
	case "csv":
		rs := rows()
		var buf bytes.Buffer
		w := csv.NewWriter(&buf)
		w.WriteAll(rs)
		err = os.WriteFile(p, buf.Bytes(), 0o644)
	case "json":
		err = os.WriteFile(p, []byte(content), 0o644)
	default:
		return "Formato no admitido: usa docx, xlsx, pdf, html, csv o md.", false
	}
	if err != nil {
		return "No se pudo crear: " + err.Error(), false
	}
	st, _ := os.Stat(p)
	rel, _ := filepath.Rel(ws, p)
	size := int64(0)
	if st != nil {
		size = st.Size()
	}
	return fmt.Sprintf("Creado %s (%s).", filepath.ToSlash(rel), humanSize(size)), true
}

// isNumberCell: «12», «3.5», «-7», «0.25» son números; «007» o «1e5x» no.
func isNumberCell(v string) bool {
	if v == "" || len(v) > 15 {
		return false
	}
	if _, err := strconv.ParseFloat(v, 64); err != nil {
		return false
	}
	t := strings.TrimPrefix(v, "-")
	return !(len(t) > 1 && t[0] == '0' && t[1] != '.') && !strings.ContainsAny(v, "eEx+")
}
