package server

// docsapi.go — the embedded docs on /api/ (D228 part C0): a person's
// workspace agent can't read /docs/ (its credential resolves on /api/
// only), and a search beats fetching pages whole into a model's context.
//
//	GET /docs/search?q=&limit=    ranked sections: {results: [{path, title,
//	                              section, heading, score, snippet}]}
//	GET /docs/page?path=&section= one page, or one section of it, capped
//
// For any signed-in person, their agent and a tile's own principals: the
// docs are what every builder reads. The index is built once, in memory,
// from s.DocsFS: each page cut at its headings. Nothing here reads a path
// from the request — a page is looked up in the index by name.

import (
	"io/fs"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/xbin-dev/xbin/internal/auth"
)

// Bounds of the docs reads.
const (
	docsMaxQuery   = 200
	docsMaxTerms   = 8
	docsMaxResults = 20
	docsSnippet    = 240
	docsMaxPage    = 64 << 10
	docsMaxFile    = 2 << 20
)

type docSection struct {
	path, title           string // the page, its first heading
	slug, heading         string // "" for the page's lead
	body                  string
	lower, hlower, tlower string
	defs                  int // the table rows keyed by a custom property (| `--bx-info` | …)
}

type docsIndex struct {
	once     sync.Once
	sections []docSection
	pages    map[string][]int // path → its sections, in order
	defs     map[string]bool  // the custom properties a table row is keyed by
}

func (s *Server) registerDocsAPI() {
	s.RegisterAPI("GET /docs/search", s.apiDocsSearch)
	s.RegisterAPI("GET /docs/page", s.apiDocsPage)
}

func slugOf(heading string) string {
	var b strings.Builder
	for _, c := range strings.ToLower(heading) {
		switch {
		case unicode.IsLetter(c) || unicode.IsDigit(c):
			b.WriteRune(c)
		case c == ' ' || c == '-' || c == '_':
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

func (s *Server) docs() *docsIndex {
	ix := &s.docsIx
	ix.once.Do(func() {
		ix.pages, ix.defs = map[string][]int{}, map[string]bool{}
		if s.DocsFS == nil {
			return
		}
		_ = fs.WalkDir(s.DocsFS, ".", func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".md") {
				return nil
			}
			if fi, err := d.Info(); err != nil || fi.Size() > docsMaxFile {
				return nil
			}
			raw, err := fs.ReadFile(s.DocsFS, p)
			if err != nil {
				return nil
			}
			title, cur := "", docSection{path: p}
			var lines []string
			flush := func() {
				cur.body = strings.TrimSpace(strings.Join(lines, "\n"))
				if cur.body != "" || cur.heading != "" {
					cur.title, cur.lower, cur.hlower = title, strings.ToLower(cur.body), strings.ToLower(cur.heading)
					ix.pages[p] = append(ix.pages[p], len(ix.sections))
					ix.sections = append(ix.sections, cur)
				}
				lines = nil
			}
			fence := false
			for _, line := range strings.Split(string(raw), "\n") {
				if strings.HasPrefix(line, "```") {
					fence = !fence
				}
				if h := strings.TrimLeft(line, "#"); !fence && len(h) < len(line) && strings.HasPrefix(h, " ") {
					h = strings.TrimSpace(h)
					if title == "" {
						title = h
					}
					flush()
					cur = docSection{path: p, heading: h, slug: slugOf(h)}
					continue
				}
				if name, ok := strings.CutPrefix(line, "| `--"); ok && !fence {
					if name, rest, ok := strings.Cut(name, "`"); ok && strings.HasPrefix(rest, " |") && isProp("--"+strings.ToLower(name)) {
						ix.defs["--"+strings.ToLower(name)] = true
						cur.defs++
					}
				}
				lines = append(lines, line)
			}
			flush()
			for _, i := range ix.pages[p] { // the title, known only once the page is read
				ix.sections[i].title, ix.sections[i].tlower = title, strings.ToLower(title)
			}
			return nil
		})
	})
	return ix
}

func docsReader(w http.ResponseWriter, r *http.Request) bool {
	if p := auth.PrincipalOf(r); p.UserID == "" && p.Component == "" && !p.Owner {
		WriteError(w, http.StatusUnauthorized, "sign in to read the docs here")
		return false
	}
	return true
}

// snippetOf is the section's text around at (a definition: from its row).
func snippetOf(sec docSection, at int, def bool) string {
	body := sec.body
	at = min(max(at, 0), len(body))
	start := at
	if !def {
		start = max(0, at-docsSnippet/3)
	}
	for start > 0 && start < len(body) && !utf8Start(body[start]) {
		start--
	}
	end := min(len(body), start+docsSnippet)
	for end < len(body) && !utf8Start(body[end]) {
		end--
	}
	out := strings.Join(strings.Fields(body[start:end]), " ")
	if start > 0 {
		out = "…" + out
	}
	if end < len(body) {
		out += "…"
	}
	return out
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

// isProp: a CSS custom property's name (--bx-info), or a flag's (--dev).
func isProp(t string) bool {
	if len(t) < 3 || !strings.HasPrefix(t, "--") || t[2] < 'a' || t[2] > 'z' {
		return false
	}
	for i := range len(t) {
		if !isNameByte(t[i]) {
			return false
		}
	}
	return true
}

func isNameByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_'
}

// propHits counts name in s as a token: exact (--bx-info) and the start of
// a longer name (--bx-info-bg); first is where the first exact one is.
func propHits(s, name string) (exact, longer, first int) {
	first = -1
	for i := 0; ; {
		j := strings.Index(s[i:], name)
		if j < 0 {
			return
		}
		j += i
		i = j + len(name)
		if i < len(s) && isNameByte(s[i]) {
			longer++
			continue
		}
		if exact++; first < 0 {
			first = j
		}
	}
}

// propDef is where the table row keyed by name begins (| `--bx-info` | …,
// the name alone in its first cell: its definition, as docs/theme-tokens.md
// lists every token), or -1.
func propDef(s, name string) int {
	key := "| `" + name + "` |"
	for at := 0; ; {
		i := strings.Index(s[at:], key)
		if i < 0 {
			return -1
		}
		if i += at; i == 0 || s[i-1] == '\n' {
			return i
		}
		at = i + len(key)
	}
}

// propShort is where a line begins that names name the way prose shortens
// a family — "`--bx-syn-keyword`, `-string`", "`--bx-info`, each with a
// `-bg` tint": the name's first segments and the rest as "`-rest`" on one
// line — or -1.
func propShort(s, name string) int {
	for k := 2; ; k++ {
		d := strings.IndexByte(name[k:], '-')
		if d < 0 {
			return -1
		}
		k += d
		family, rest := name[:k], "`"+name[k:]+"`"
		for at := 0; ; {
			i := strings.Index(s[at:], rest)
			if i < 0 {
				break
			}
			i += at
			start, end := strings.LastIndexByte(s[:i], '\n')+1, strings.IndexByte(s[i:], '\n')
			if end < 0 {
				end = len(s) - i
			}
			if strings.Contains(s[start:i+end], family) {
				return start
			}
			at = i + len(rest)
		}
	}
}

// match scores term t in one section: 0 when it isn't there, and where its
// snippet starts (def: at the row that defines it). Prose that shortens a
// name counts only for a name a table defines (defined): a name nothing
// defines must find nothing, not a line that might be read as it.
func (sec *docSection) match(t string, defined bool) (n, at int, def bool) {
	if strings.Contains(sec.tlower, t) {
		n += 10
	}
	if strings.Contains(sec.hlower, t) {
		n += 5
	}
	if !isProp(t) {
		return n + min(strings.Count(sec.lower, t), 5), strings.Index(sec.lower, t), false
	}
	switch exact, longer, first := propHits(sec.lower, t); {
	case exact > 0:
		n, at = n+5+min(exact, 5), first
	case longer > 0:
		n, at = n+min(longer, 5), strings.Index(sec.lower, t)
	case defined:
		if at = propShort(sec.lower, t); at >= 0 {
			n++
		}
	}
	if d := propDef(sec.lower, t); d >= 0 {
		n, at, def = n+10, d, true
	}
	return n, at, def
}

// apiDocsSearch — GET /docs/search?q=&limit=: the sections that match
// best. q is at most 200 bytes and 8 words (more are dropped); limit at
// most 20 (default 8). A word in a page's title scores 10, in a section's
// heading 5, each time in its body 1 (at most 5); every word must match
// somewhere in the section or its headings.
//
// A CSS custom property (--bx-info; var(--bx-info), and a bare bx-… name a
// table defines, are read as it) is one term matched as a token, so "does
// --bx-info exist" is one search: the table row keyed by it (its
// definition: docs/theme-tokens.md lists every token theme.css defines)
// scores 10 more, and of two such rows the table of more names ranks first; a section that names it exactly 5 more and 1 each time
// (at most 5); one that has only longer names it begins (--bx-info-bg) 1
// each (at most 5); for a name a table defines, prose that shortens it on
// one line ("`--bx-info`, each with a `-bg` tint") 1. A name nothing
// defines or names finds nothing.
func (s *Server) apiDocsSearch(w http.ResponseWriter, r *http.Request) {
	if !docsReader(w, r) {
		return
	}
	q := r.URL.Query().Get("q")
	if len(q) > docsMaxQuery {
		WriteError(w, http.StatusBadRequest, "a query is at most "+strconv.Itoa(docsMaxQuery)+" bytes")
		return
	}
	terms := strings.FieldsFunc(strings.ReplaceAll(strings.ToLower(q), "var(--", " --"), func(c rune) bool {
		return !unicode.IsLetter(c) && !unicode.IsDigit(c) && c != '-' && c != '_' && c != '/' && c != '.'
	})
	if len(terms) > docsMaxTerms {
		terms = terms[:docsMaxTerms]
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 8
	}
	limit = min(limit, docsMaxResults)
	type hit struct {
		i, score, at int
		def          bool
		defs         int // a definition's table: how many names it defines
	}
	var hits []hit
	ix := s.docs()
	for k, t := range terms { // bx-info is --bx-info; tile-deployments stays a word, though a flag of that name exists
		if strings.HasPrefix(t, "bx") && ix.defs["--"+t] {
			terms[k] = "--" + t
		}
	}
	for i := range ix.sections {
		h := hit{i: i}
		for k, t := range terms {
			n, at, def := ix.sections[i].match(t, ix.defs[t])
			if n == 0 {
				h.score = 0
				break
			}
			if h.score += n; k == 0 {
				h.at, h.def = at, def
			}
			if def {
				h.defs = ix.sections[i].defs
			}
		}
		if h.score > 0 {
			hits = append(hits, h)
		}
	}
	sort.SliceStable(hits, func(a, b int) bool { // a tie between definitions: the table of the most names (the token list)
		return hits[a].score > hits[b].score || hits[a].score == hits[b].score && hits[a].defs > hits[b].defs
	})
	out := []map[string]any{}
	for _, h := range hits[:min(len(hits), limit)] {
		sec := ix.sections[h.i]
		out = append(out, map[string]any{"path": sec.path, "title": sec.title, "section": sec.slug, "heading": sec.heading, "score": h.score, "snippet": snippetOf(sec, h.at, h.def)})
	}
	WriteJSON(w, http.StatusOK, map[string]any{"q": q, "results": out, "total": len(hits)})
}

// apiDocsPage — GET /docs/page?path=&section=: one page as markdown, or
// one section (by the slug search answers) with what is under its heading
// up to the next one. At most 64 KiB: {path, title, section?, markdown,
// truncated?, sections: [{section, heading}]}. 404 for a path or section
// that isn't in the index.
func (s *Server) apiDocsPage(w http.ResponseWriter, r *http.Request) {
	if !docsReader(w, r) {
		return
	}
	ix := s.docs()
	path, section := r.URL.Query().Get("path"), r.URL.Query().Get("section")
	path = strings.TrimPrefix(strings.TrimPrefix(path, "/"), "docs/")
	idx, ok := ix.pages[path]
	if !ok || len(path) > 300 {
		WriteError(w, http.StatusNotFound, "no such docs page (GET /api/xbin/docs/search finds them)")
		return
	}
	var b strings.Builder
	toc := []map[string]string{}
	found := section == ""
	for _, i := range idx {
		sec := ix.sections[i]
		if sec.heading != "" {
			toc = append(toc, map[string]string{"section": sec.slug, "heading": sec.heading})
		}
		if section != "" && sec.slug != section {
			continue
		}
		found = true
		if sec.heading != "" {
			b.WriteString("## " + sec.heading + "\n\n")
		}
		b.WriteString(sec.body + "\n\n")
	}
	if !found {
		WriteError(w, http.StatusNotFound, "no such section on this page")
		return
	}
	md, truncated := b.String(), false
	if len(md) > docsMaxPage {
		cut := docsMaxPage
		for cut > 0 && !utf8Start(md[cut]) {
			cut--
		}
		md, truncated = md[:cut], true
	}
	out := map[string]any{"path": path, "title": ix.sections[idx[0]].title, "markdown": md, "sections": toc}
	if section != "" {
		out["section"] = section
	}
	if truncated {
		out["truncated"] = true // read it section by section
	}
	WriteJSON(w, http.StatusOK, out)
}
