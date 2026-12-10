package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/andybalholm/cascadia"
	"golang.org/x/net/html"
)

// scrape_page: saca datos concretos de una página (sin navegador): lo que
// encaje con un selector CSS, los enlaces, las tablas (como CSV) o los
// metadatos. Sirve para vigilar precios, extraer listados, etc.

func loadHTML(ctx context.Context, ws string, a map[string]any) (*html.Node, string, error) {
	if p := argStr(a, "path"); p != "" {
		fp, err := insideDir(ws, p)
		if err != nil {
			return nil, "", err
		}
		b, err := os.ReadFile(fp)
		if err != nil {
			return nil, "", err
		}
		n, err := html.Parse(bytes.NewReader(b))
		return n, "", err
	}
	u := strings.TrimSpace(argStr(a, "url"))
	if err := checkURL(u); err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml;q=0.9,*/*;q=0.5")
	req.Header.Set("Accept-Language", "es-ES,es;q=0.9,en;q=0.8")
	resp, err := webc.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	n, err := html.Parse(io.LimitReader(resp.Body, 16<<20))
	return n, resp.Request.URL.String(), err
}

func nodeText(n *html.Node) string {
	var sb strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style" || n.Data == "noscript") {
			return
		}
		if n.Type == html.TextNode {
			sb.WriteString(n.Data)
			sb.WriteByte(' ')
		}
		if n.Type == html.ElementNode && (n.Data == "br" || n.Data == "p" || n.Data == "div" || n.Data == "li" || n.Data == "tr") {
			sb.WriteByte('\n')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	var lines []string
	for _, l := range strings.Split(sb.String(), "\n") {
		if l = strings.Join(strings.Fields(l), " "); l != "" {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, "\n")
}

func attr(n *html.Node, k string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, k) {
			return a.Val
		}
	}
	return ""
}

func absURL(base, ref string) string {
	if base == "" {
		return ref
	}
	b, err := url.Parse(base)
	if err != nil {
		return ref
	}
	r, err := b.Parse(ref)
	if err != nil {
		return ref
	}
	return r.String()
}

func scrapeTool(ctx context.Context, ws string, a map[string]any) (string, bool) {
	doc, base, err := loadHTML(ctx, ws, a)
	if err != nil {
		return "No se pudo leer la página: " + err.Error(), false
	}
	max := argInt(a, "max_results")
	if max <= 0 {
		max = 100
	}
	max = min(max, 1000)
	mode := strings.ToLower(argStr(a, "extract"))
	sel := strings.TrimSpace(argStr(a, "selector"))
	if sel == "" && mode == "" {
		mode = "summary"
	}
	var sb strings.Builder
	switch mode {
	case "links":
		s := "a[href]"
		if sel != "" {
			s = sel + " a[href], " + sel + "[href]"
		}
		m, err := cascadia.ParseGroup(s)
		if err != nil {
			return "Selector no válido: " + err.Error(), false
		}
		n := 0
		seen := map[string]bool{}
		for _, e := range cascadia.QueryAll(doc, m) {
			h := absURL(base, attr(e, "href"))
			if seen[h] || strings.HasPrefix(h, "javascript:") {
				continue
			}
			seen[h] = true
			fmt.Fprintf(&sb, "%s → %s\n", short(strings.Join(strings.Fields(nodeText(e)), " "), 120), h)
			if n++; n >= max {
				break
			}
		}
		if n == 0 {
			return "No hay enlaces.", true
		}
	case "tables":
		s := "table"
		if sel != "" {
			s = sel
		}
		m, err := cascadia.ParseGroup(s)
		if err != nil {
			return "Selector no válido: " + err.Error(), false
		}
		tables := cascadia.QueryAll(doc, m)
		if len(tables) == 0 {
			return "No hay tablas.", true
		}
		rowM := cascadia.MustCompile("tr")
		cellM := cascadia.MustCompile("th, td")
		for i, t := range tables {
			if i >= 10 {
				sb.WriteString("… (hay más tablas; usa selector)\n")
				break
			}
			fmt.Fprintf(&sb, "### Tabla %d\n", i+1)
			w := csv.NewWriter(&sb)
			for j, r := range cascadia.QueryAll(t, rowM) {
				if j >= max {
					break
				}
				var row []string
				for _, c := range cascadia.QueryAll(r, cellM) {
					row = append(row, strings.Join(strings.Fields(nodeText(c)), " "))
				}
				if len(row) > 0 {
					w.Write(row)
				}
			}
			w.Flush()
			sb.WriteString("\n")
		}
	case "summary", "meta":
		if t := cascadia.Query(doc, cascadia.MustCompile("title")); t != nil {
			fmt.Fprintf(&sb, "Título: %s\n", strings.TrimSpace(nodeText(t)))
		}
		for _, e := range cascadia.QueryAll(doc, cascadia.MustCompile("meta[name=description], meta[property^='og:'], link[rel=canonical]")) {
			k := attr(e, "name") + attr(e, "property") + attr(e, "rel")
			v := attr(e, "content") + attr(e, "href")
			fmt.Fprintf(&sb, "%s: %s\n", k, short(v, 300))
		}
		sb.WriteString("\nEncabezados:\n")
		for i, e := range cascadia.QueryAll(doc, cascadia.MustCompile("h1, h2, h3")) {
			if i >= 60 {
				break
			}
			fmt.Fprintf(&sb, "%s %s\n", strings.Repeat("#", int(e.Data[1]-'0')), short(strings.Join(strings.Fields(nodeText(e)), " "), 160))
		}
		fmt.Fprintf(&sb, "\nEnlaces: %d · Tablas: %d · Formularios: %d · Imágenes: %d\n",
			len(cascadia.QueryAll(doc, cascadia.MustCompile("a[href]"))), len(cascadia.QueryAll(doc, cascadia.MustCompile("table"))),
			len(cascadia.QueryAll(doc, cascadia.MustCompile("form"))), len(cascadia.QueryAll(doc, cascadia.MustCompile("img"))))
		sb.WriteString("(Usa selector para sacar datos concretos, extract=links para los enlaces o extract=tables para las tablas.)\n")
	default: // selector
		if sel == "" {
			return "Falta selector (por ejemplo «.precio», «h2 a», «table tr»).", false
		}
		m, err := cascadia.ParseGroup(sel)
		if err != nil {
			return "Selector no válido: " + err.Error(), false
		}
		at := argStr(a, "attribute")
		els := cascadia.QueryAll(doc, m)
		if len(els) == 0 {
			return "Nada encaja con «" + sel + "». Si la página se construye con JavaScript, usa browser.", true
		}
		fmt.Fprintf(&sb, "%d elementos encajan con «%s»:\n", len(els), sel)
		for i, e := range els {
			if i >= max {
				fmt.Fprintf(&sb, "… (%d más)\n", len(els)-max)
				break
			}
			v := ""
			switch at {
			case "":
				v = strings.Join(strings.Fields(nodeText(e)), " ")
			case "html":
				var buf bytes.Buffer
				html.Render(&buf, e)
				v = buf.String()
			default:
				v = attr(e, at)
				if at == "href" || at == "src" {
					v = absURL(base, v)
				}
			}
			fmt.Fprintf(&sb, "%d. %s\n", i+1, short(v, 1000))
		}
	}
	out := sb.String()
	if save := argStr(a, "save_to"); save != "" {
		p, err := insideDir(ws, save)
		if err != nil {
			return err.Error(), false
		}
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(out), 0o644); err != nil {
			return err.Error(), false
		}
		out = "Guardado en " + save + ".\n\n" + out
	}
	return short(out, fetchMaxChars), true
}
