package main

import (
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

var (
	reDrop    = regexp.MustCompile(`(?is)<(script|style|noscript|svg|template|iframe|head)\b.*?</(script|style|noscript|svg|template|iframe|head)\s*>`)
	reComment = regexp.MustCompile(`(?s)<!--.*?-->`)
	reLink    = regexp.MustCompile(`(?is)<a\b[^>]*\bhref\s*=\s*["']([^"']+)["'][^>]*>(.*?)</a\s*>`)
	reBlock   = regexp.MustCompile(`(?i)</?(p|div|br|li|ul|ol|tr|table|section|article|header|footer|nav|main|aside|h[1-6]|pre|blockquote|dt|dd|figure|figcaption|form|hr)\b[^>]*>`)
	reHead    = regexp.MustCompile(`(?is)<h([1-6])\b[^>]*>(.*?)</h[1-6]\s*>`)
	reLi      = regexp.MustCompile(`(?i)<li\b[^>]*>`)
	reCell    = regexp.MustCompile(`(?i)</t[dh]\s*>`)
	reTag     = regexp.MustCompile(`(?s)<[^>]*>`)
	reSpaces  = regexp.MustCompile(`[ \t\x{00a0}]+`)
	reBlank   = regexp.MustCompile(`\n\s*\n\s*\n+`)
	reTitle   = regexp.MustCompile(`(?is)<title\b[^>]*>(.*?)</title\s*>`)
)

// htmlToText convierte una página HTML en texto legible (con enlaces).
func htmlToText(s string) string {
	title := ""
	if m := reTitle.FindStringSubmatch(s); m != nil {
		title = strings.TrimSpace(html.UnescapeString(reTag.ReplaceAllString(m[1], "")))
	}
	s = reComment.ReplaceAllString(s, "")
	s = reDrop.ReplaceAllString(s, "")
	s = reHead.ReplaceAllStringFunc(s, func(h string) string {
		m := reHead.FindStringSubmatch(h)
		return "\n\n" + strings.Repeat("#", int(m[1][0]-'0')) + " " + m[2] + "\n\n"
	})
	s = reLink.ReplaceAllStringFunc(s, func(a string) string {
		m := reLink.FindStringSubmatch(a)
		txt := strings.TrimSpace(reTag.ReplaceAllString(m[2], ""))
		href := m[1]
		if txt == "" || strings.HasPrefix(href, "#") || strings.HasPrefix(strings.ToLower(href), "javascript:") {
			return txt
		}
		return "[" + txt + "](" + href + ")"
	})
	s = reLi.ReplaceAllString(s, "\n- ")
	s = reCell.ReplaceAllString(s, " | ")
	s = reBlock.ReplaceAllString(s, "\n")
	s = reTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = reSpaces.ReplaceAllString(s, " ")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSpace(l)
	}
	s = strings.TrimSpace(reBlank.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
	if title != "" {
		s = "Título: " + title + "\n\n" + s
	}
	return s
}

var (
	reDDGResult  = regexp.MustCompile(`(?is)<a[^>]+class="[^"]*result__a[^"]*"[^>]*href="([^"]+)"[^>]*>(.*?)</a>`)
	reDDGSnippet = regexp.MustCompile(`(?is)class="[^"]*result__snippet[^"]*"[^>]*>(.*?)</(?:a|div|td)>`)
	reDDGLite    = regexp.MustCompile(`(?is)<a[^>]+href="([^"]+)"[^>]*class=['"]result-link['"][^>]*>(.*?)</a>`)
	reDDGLiteSn  = regexp.MustCompile(`(?is)class=['"]result-snippet['"][^>]*>(.*?)</td>`)
)

// ddgURL saca la dirección real de los enlaces de DuckDuckGo (/l/?uddg=…).
func ddgURL(h string) string {
	h = html.UnescapeString(h)
	if strings.HasPrefix(h, "//") {
		h = "https:" + h
	}
	if u, err := url.Parse(h); err == nil {
		if q := u.Query().Get("uddg"); q != "" {
			return q
		}
	}
	return h
}

func clean(s string) string {
	return strings.TrimSpace(html.UnescapeString(reTag.ReplaceAllString(s, "")))
}

// Direcciones de DuckDuckGo (las pruebas las cambian).
var ddgHTML, ddgLite = "https://html.duckduckgo.com/html/", "https://lite.duckduckgo.com/lite/"

// searchDDG busca en DuckDuckGo (versión HTML, sin clave).
func searchDDG(ctx context.Context, q string, n int) ([]searchHit, error) {
	try := func(endpoint string, rRes, rSn *regexp.Regexp) ([]searchHit, error) {
		form := url.Values{"q": {q}, "kl": {"es-es"}}
		req, _ := http.NewRequestWithContext(ctx, "POST", endpoint, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("User-Agent", userAgent)
		req.Header.Set("Accept-Language", "es-ES,es;q=0.9,en;q=0.8")
		resp, err := webc.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		if resp.StatusCode/100 != 2 {
			return nil, fmt.Errorf("DuckDuckGo respondió HTTP %d", resp.StatusCode)
		}
		page := string(b)
		links := rRes.FindAllStringSubmatch(page, -1)
		snips := rSn.FindAllStringSubmatch(page, -1)
		var out []searchHit
		for i, l := range links {
			u := ddgURL(l[1])
			if strings.Contains(u, "duckduckgo.com/y.js") || strings.Contains(u, "ad_provider") {
				continue // anuncios
			}
			h := searchHit{Title: clean(l[2]), URL: u}
			if i < len(snips) {
				h.Content = clean(snips[i][1])
			}
			out = append(out, h)
			if len(out) >= n {
				break
			}
		}
		return out, nil
	}
	hits, err := try(ddgHTML, reDDGResult, reDDGSnippet)
	if len(hits) == 0 {
		var err2 error
		hits, err2 = try(ddgLite, reDDGLite, reDDGLiteSn)
		if err == nil {
			err = err2
		}
	}
	if len(hits) == 0 && err == nil {
		err = fmt.Errorf("DuckDuckGo no devolvió resultados (puede que esté limitando las búsquedas)")
	}
	return hits, err
}
