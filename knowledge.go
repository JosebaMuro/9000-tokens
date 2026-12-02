package main

import (
	"embed"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Base de conocimiento (RAG local): documentos en Markdown que el agente
// consulta con knowledge_search. Vienen de tres sitios:
//   - conocimiento/*.md, dentro del programa (cómo crear herramientas, etc.)
//   - knowledgeDir(): los que añade el usuario o la propia IA (knowledge_add)
//   - las herramientas propias (su descripción y su código)
// Se trocean por secciones y se buscan con BM25, sin internet ni modelos de
// embeddings, así que funciona igual en Termux, Android y Windows.

//go:embed conocimiento/*.md
var knowledgeFS embed.FS

func knowledgeDir() string {
	if d := os.Getenv("INFINITO_KNOWLEDGE"); d != "" {
		return d
	}
	return filepath.Join(configDir(), "conocimiento")
}

type kChunk struct {
	Doc     string // título del documento
	Source  string // de dónde viene
	Heading string
	Text    string
	terms   map[string]int
	length  int
}

type kIndex struct {
	chunks []*kChunk
	df     map[string]int
	avgLen float64
	docs   []string
}

var kCache struct {
	sync.Mutex
	idx *kIndex
	sig string
}

const chunkMax = 1800

// splitMarkdown parte un documento por sus apartados (## y ###) y trocea los
// apartados largos por párrafos.
func splitMarkdown(doc, source, body string) []*kChunk {
	var out []*kChunk
	heading := ""
	var cur strings.Builder
	inCode := false
	flush := func() {
		t := strings.TrimSpace(cur.String())
		cur.Reset()
		if t == "" {
			return
		}
		for len(t) > chunkMax {
			cut := strings.LastIndex(t[:chunkMax], "\n\n")
			if cut < chunkMax/3 {
				cut = strings.LastIndex(t[:chunkMax], "\n")
			}
			if cut < chunkMax/3 {
				cut = chunkMax
			}
			out = append(out, &kChunk{Doc: doc, Source: source, Heading: heading, Text: strings.TrimSpace(t[:cut])})
			t = strings.TrimSpace(t[cut:])
		}
		if t != "" {
			out = append(out, &kChunk{Doc: doc, Source: source, Heading: heading, Text: t})
		}
	}
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inCode = !inCode
		}
		if !inCode && (strings.HasPrefix(line, "## ") || strings.HasPrefix(line, "### ")) {
			flush()
			heading = strings.TrimSpace(strings.TrimLeft(line, "#"))
			continue
		}
		cur.WriteString(line + "\n")
	}
	flush()
	return out
}

func docTitle(name, body string) (string, string) {
	title := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	if strings.HasPrefix(body, "# ") {
		nl := strings.IndexByte(body, '\n')
		if nl < 0 {
			nl = len(body)
		}
		title = strings.TrimSpace(body[2:nl])
		body = body[nl:]
	}
	return title, body
}

// knowledgeSig cambia cuando cambian los documentos del usuario o las herramientas.
func knowledgeSig() string {
	var sb strings.Builder
	for _, d := range []string{knowledgeDir(), toolsDir()} {
		filepath.WalkDir(d, func(p string, e os.DirEntry, err error) error {
			if err == nil && !e.IsDir() {
				if info, err := e.Info(); err == nil {
					fmt.Fprintf(&sb, "%s|%d|%d;", p, info.Size(), info.ModTime().UnixNano())
				}
			}
			return nil
		})
	}
	return sb.String()
}

func knowledgeIndex() *kIndex {
	sig := knowledgeSig()
	kCache.Lock()
	defer kCache.Unlock()
	if kCache.idx != nil && kCache.sig == sig {
		return kCache.idx
	}
	idx := &kIndex{df: map[string]int{}}
	add := func(name, source, body string) {
		title, body := docTitle(name, body)
		idx.docs = append(idx.docs, title+" ("+source+")")
		idx.chunks = append(idx.chunks, splitMarkdown(title, source, body)...)
	}
	ents, _ := fs.ReadDir(knowledgeFS, "conocimiento")
	for _, e := range ents {
		b, _ := knowledgeFS.ReadFile("conocimiento/" + e.Name())
		add(e.Name(), "integrado", string(b))
	}
	filepath.WalkDir(knowledgeDir(), func(p string, e os.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		if ext != ".md" && ext != ".txt" && ext != ".markdown" {
			return nil
		}
		if info, err := e.Info(); err != nil || info.Size() > 2<<20 {
			return nil
		}
		b, err := os.ReadFile(p)
		if err == nil {
			rel, _ := filepath.Rel(knowledgeDir(), p)
			add(rel, "tuyo: "+filepath.ToSlash(rel), string(b))
		}
		return nil
	})
	for _, t := range loadCustomTools() {
		code, _ := os.ReadFile(filepath.Join(t.dir, t.Entry))
		var sb strings.Builder
		fmt.Fprintf(&sb, "# Herramienta propia %s\n\n## %s\n\n%s\n\nLenguaje: %s. Carpeta: %s.\n\nParámetros: ", t.Name, t.Name, t.Description, t.Runtime, t.dir)
		for k, v := range t.Parameters {
			if m, ok := v.(map[string]any); ok {
				fmt.Fprintf(&sb, "%s (%v): %v. ", k, m["type"], m["description"])
			}
		}
		fmt.Fprintf(&sb, "\n\n## Código de %s\n\n```\n%s\n```\n", t.Name, short(string(code), 3000))
		add(t.Name+".md", "herramienta propia", sb.String())
	}
	total := 0
	for _, c := range idx.chunks {
		c.terms = map[string]int{}
		toks := tokenize(c.Doc + " " + c.Heading + " " + c.Heading + " " + c.Text)
		for _, t := range toks {
			c.terms[t]++
		}
		c.length = len(toks)
		total += c.length
		for t := range c.terms {
			idx.df[t]++
		}
	}
	if len(idx.chunks) > 0 {
		idx.avgLen = float64(total) / float64(len(idx.chunks))
	}
	kCache.idx, kCache.sig = idx, sig
	return idx
}

var stopWords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`de la el en y a los las un una que por con para del al se lo es su sus como o
		mas pero si no le les ya muy esta este esto eso son ser hay me mi tu te nos the of and to in is for on it
		with as be by an or are this that from at como cuando donde cual qué`) {
		stopWords[w] = true
	}
}

// fold quita tildes y pasa a minúsculas.
func fold(r rune) rune {
	switch r {
	case 'á', 'à', 'ä', 'â', 'Á', 'À', 'Ä', 'Â':
		return 'a'
	case 'é', 'è', 'ë', 'ê', 'É', 'È', 'Ë', 'Ê':
		return 'e'
	case 'í', 'ì', 'ï', 'î', 'Í', 'Ì', 'Ï', 'Î':
		return 'i'
	case 'ó', 'ò', 'ö', 'ô', 'Ó', 'Ò', 'Ö', 'Ô':
		return 'o'
	case 'ú', 'ù', 'ü', 'û', 'Ú', 'Ù', 'Ü', 'Û':
		return 'u'
	case 'ñ', 'Ñ':
		return 'n'
	}
	return unicode.ToLower(r)
}

// stem es un recorte muy simple de plurales y terminaciones verbales
// frecuentes, suficiente para que «herramientas» encuentre «herramienta».
func stem(w string) string {
	for _, suf := range []string{"aciones", "iciones", "amiento", "imiento", "mente", "acion", "icion", "ando", "iendo", "ados", "idos", "adas", "idas", "ar", "er", "ir", "es", "s"} {
		if len(w) > len(suf)+3 && strings.HasSuffix(w, suf) {
			return w[:len(w)-len(suf)]
		}
	}
	return w
}

func tokenize(s string) []string {
	var out []string
	var cur []rune
	emit := func() {
		if len(cur) == 0 {
			return
		}
		w := string(cur)
		cur = cur[:0]
		if len(w) < 2 || stopWords[w] {
			return
		}
		out = append(out, stem(w))
		// Las palabras compuestas con _ (create_tool) también cuentan por partes.
		if strings.Contains(w, "_") {
			for _, p := range strings.Split(w, "_") {
				if len(p) > 1 && !stopWords[p] {
					out = append(out, stem(p))
				}
			}
		}
	}
	for _, r := range s {
		r = fold(r)
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			cur = append(cur, r)
		} else {
			emit()
		}
	}
	emit()
	return out
}

type kHit struct {
	c     *kChunk
	score float64
}

func (idx *kIndex) search(q string, n int) []kHit {
	const k1, b = 1.2, 0.75
	qt := map[string]bool{}
	for _, t := range tokenize(q) {
		qt[t] = true
	}
	N := float64(len(idx.chunks))
	var hits []kHit
	for _, c := range idx.chunks {
		s := 0.0
		for t := range qt {
			f := float64(c.terms[t])
			if f == 0 {
				continue
			}
			df := float64(idx.df[t])
			idf := math.Log(1 + (N-df+0.5)/(df+0.5))
			s += idf * f * (k1 + 1) / (f + k1*(1-b+b*float64(c.length)/idx.avgLen))
		}
		if s > 0 {
			hits = append(hits, kHit{c, s})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	if len(hits) > n {
		hits = hits[:n]
	}
	return hits
}

// KnowledgeSearch devuelve los trozos más parecidos a la pregunta.
func KnowledgeSearch(q string, n int) []kHit {
	return knowledgeIndex().search(q, n)
}

func knowledgeSearchTool(q string, n int) (string, bool) {
	idx := knowledgeIndex()
	if strings.TrimSpace(q) == "" {
		var sb strings.Builder
		sb.WriteString("Documentos de la base de conocimiento:\n")
		for _, d := range idx.docs {
			sb.WriteString("- " + d + "\n")
		}
		sb.WriteString("\nBusca con query para leer su contenido.")
		return sb.String(), true
	}
	if n <= 0 {
		n = 4
	}
	n = min(n, 8)
	hits := idx.search(q, n)
	if len(hits) == 0 {
		return "No encontré nada sobre eso en la base de conocimiento. Prueba con otras palabras o deja query vacío para ver los documentos.", true
	}
	var sb strings.Builder
	for i, h := range hits {
		head := h.c.Doc
		if h.c.Heading != "" {
			head += " › " + h.c.Heading
		}
		fmt.Fprintf(&sb, "### [%d] %s (%s)\n%s\n\n", i+1, head, h.c.Source, h.c.Text)
	}
	return sb.String(), true
}

func knowledgeAddTool(title, content string) (string, bool) {
	title, content = strings.TrimSpace(title), strings.TrimSpace(content)
	if title == "" || content == "" {
		return "Faltan title o content.", false
	}
	if err := os.MkdirAll(knowledgeDir(), 0o755); err != nil {
		return err.Error(), false
	}
	name := slug(title)
	if name == "" {
		name = "nota-" + time.Now().Format("20060102-150405")
	}
	p := filepath.Join(knowledgeDir(), name+".md")
	if !strings.HasPrefix(content, "# ") {
		content = "# " + title + "\n\n" + content
	}
	if err := os.WriteFile(p, []byte(content+"\n"), 0o644); err != nil {
		return err.Error(), false
	}
	return "Guardado en la base de conocimiento: " + p, true
}

func init() {
	agentTools = append(agentTools,
		toolSpec{Name: "knowledge_search",
			Desc: "Consulta tu base de conocimiento local (RAG): guías sobre cómo crear herramientas nuevas (formato, plantillas en Python/Node/shell/PowerShell, ejemplos, pruebas y errores típicos), notas de cada sistema (Termux, Android, Windows, Linux), las herramientas que ya tienes y los documentos que haya guardado el usuario. Consúltala ANTES de crear una herramienta y cuando dudes de cómo hacer algo en este equipo.",
			Params: map[string]any{
				"query":       str("Qué buscas, con palabras clave (por ejemplo «plantilla python leer argumentos»). Vacío = lista los documentos."),
				"max_results": num("Fragmentos a devolver (por defecto 4, máximo 8)."),
			}},
		toolSpec{Name: "knowledge_add",
			Desc: "Guarda un documento en la base de conocimiento para consultarlo después (lo que aprendas al resolver un problema, instrucciones del usuario, documentación de una API…). Si ya existe uno con el mismo título, lo reemplaza.",
			Params: map[string]any{
				"title":   str("Título corto del documento."),
				"content": str("Contenido en Markdown; usa apartados ## para que se encuentre mejor."),
			}, Req: []string{"title", "content"}},
	)
}
