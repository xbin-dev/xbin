package agenttools

// docs.go — xbin_docs (D343): xbind's own builder docs (the pages served at
// /docs/, embedded in the binary — never the workspace's files) for every
// agent session, in every network scope: the list of pages, one page (from
// a line on), or a search with the lines around each hit.

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"path"
	"sort"
	"strings"
)

// DocsMax caps one xbin_docs answer; past it the answer says where the
// rest is. An agent is sent every answer again with each later call of its
// turn: one that read 37 of them at up to 50 KiB carried 115 000 tokens of
// pages it had wanted a section of.
const DocsMax = 16 << 10

const docsSchema = `{"type":"object","properties":{` +
	`"page":{"type":"string","description":"A page's path as the list names it, e.g. \"tile-deployments.md\" or \"protocol/agents.md\". With query: search this page only."},` +
	`"query":{"type":"string","description":"Words to search for (case does not matter): the pages holding all of them, best first, each with the lines around its hits."},` +
	`"line":{"type":"integer","minimum":1,"description":"With page: the line to start at (a long page is answered in parts; each part says where the next begins)."}` +
	`},"additionalProperties":false}`

// Docs is the xbin_docs tool over docs, the tree served at /docs/ (a nil
// func, or one that answers nil, has no pages).
func Docs(docs func() fs.FS) Tool {
	return Tool{
		Name:  "xbin_docs",
		Title: "xbin docs",
		Description: "Read xbin's builder documentation, the version this workspace runs: with no arguments the list of pages; " +
			"query searches them (the matching pages with the lines around each hit); page reads one (line: from that line on).",
		Schema: json.RawMessage(docsSchema),
		Rules: "xbin_docs is xbin's documentation for this workspace's version (the pages served at /docs/). Before you build " +
			"or change something xbin-specific — a manifest, grants, deployments, the SDK, bx — search it or read the page, " +
			"and trust it over what you remember.",
		Handle: func(ctx context.Context, s Session, args json.RawMessage) (Result, error) {
			var a struct {
				Page  string `json:"page"`
				Query string `json:"query"`
				Line  int    `json:"line"`
			}
			if err := DecodeArgs(args, &a); err != nil {
				return Result{}, err
			}
			var fsys fs.FS
			if docs != nil {
				fsys = docs()
			}
			if fsys == nil {
				return Errorf("this xbind has no docs to read"), nil
			}
			return docsAnswer(fsys, strings.TrimSpace(a.Page), strings.TrimSpace(a.Query), a.Line), nil
		},
	}
}

func docsAnswer(fsys fs.FS, page, query string, line int) Result {
	if page != "" {
		name, body, ok := docsPage(fsys, page)
		if !ok {
			return Errorf("there is no page %q (xbin_docs with no arguments lists them)", clip(page, 120))
		}
		if query != "" {
			return docsSearch(fsys, query, []string{name})
		}
		return docsRead(name, body, line)
	}
	if query != "" {
		return docsSearch(fsys, query, nil)
	}
	return docsList(fsys)
}

// docsPages is every page's path (the .md files), sorted.
func docsPages(fsys fs.FS) []string {
	var out []string
	_ = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".md") {
			out = append(out, p)
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// docsPage finds a page by what an agent may call it: "bx.md", "bx",
// "/docs/bx.md", "docs/protocol/agents.md".
func docsPage(fsys fs.FS, page string) (string, string, bool) {
	p := strings.TrimPrefix(page, "/")
	p = strings.TrimPrefix(p, "docs/")
	if i := strings.IndexAny(p, "#?"); i >= 0 {
		p = p[:i]
	}
	if !strings.HasSuffix(p, ".md") {
		p += ".md"
	}
	p = path.Clean(p)
	if !fs.ValidPath(p) {
		return "", "", false
	}
	b, err := fs.ReadFile(fsys, p)
	if err != nil {
		return "", "", false
	}
	return p, string(b), true
}

// docsTitle is a page's first heading.
func docsTitle(body string) string {
	for _, l := range strings.SplitN(body, "\n", 40) {
		if strings.HasPrefix(l, "# ") {
			return strings.TrimSpace(l[2:])
		}
	}
	return ""
}

func docsList(fsys fs.FS) Result {
	var b strings.Builder
	pages := docsPages(fsys)
	fmt.Fprintf(&b, "xbin's docs: %d pages (read one with {\"page\": \"<path>\"}, search with {\"query\": \"…\"}). index.md is the map.\n\n", len(pages))
	for _, p := range pages {
		body, _ := fs.ReadFile(fsys, p)
		if t := docsTitle(string(body)); t != "" {
			fmt.Fprintf(&b, "%s: %s\n", p, t)
		} else {
			fmt.Fprintf(&b, "%s\n", p)
		}
	}
	return capped(b.String(), "the list goes on: search with {\"query\": \"…\"}, or read index.md")
}

// docsRead is a page from line on, at most DocsMax of it, ending on a
// whole line; the footer says where the rest begins.
func docsRead(name, body string, from int) Result {
	lines := strings.SplitAfter(body, "\n")
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n-1]
	}
	if from < 1 {
		from = 1
	}
	if from > len(lines) {
		return Errorf("%s has %d lines; line %d is past its end", name, len(lines), from)
	}
	var b strings.Builder
	head := fmt.Sprintf("%s (lines %d–", name, from)
	i, rest := from-1, 0
	for _, l := range lines[from-1:] {
		rest += len(l)
	}
	room := DocsMax - docsFooter
	if rest <= DocsMax-256 { // all of it fits, and needs no footer
		room = rest
	}
	for ; i < len(lines); i++ {
		if b.Len()+len(lines[i]) > room && i > from-1 {
			break
		}
		b.WriteString(lines[i])
	}
	head += fmt.Sprintf("%d of %d)\n\n", i, len(lines))
	text := head + b.String()
	if i < len(lines) {
		text += fmt.Sprintf("\n[xbin_docs: the page goes on — {\"page\": %q, \"line\": %d} reads the next part, {\"page\": %q, \"query\": \"…\"} searches it; the whole page is also at /docs/%s on xbind, where this session can reach it%s]",
			name, i+1, name, name, docsAhead(lines, i))
	}
	return Result{Text: text}
}

// docsAhead names the sections of a page after its line from (0-based),
// each with the line to read it at: the way to the one that is wanted
// without what is before it. Where they don't fit, the deeper ones are left
// out first.
func docsAhead(lines []string, from int) string {
	type section struct {
		line, depth int
		name        string
	}
	var all []section
	fence := false
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fence = !fence
			continue
		}
		if depth := len(l) - len(strings.TrimLeft(l, "#")); i >= from && !fence && depth > 0 && strings.HasPrefix(l[depth:], " ") {
			all = append(all, section{i + 1, depth, clip(strings.TrimSpace(l[depth:]), 80)})
		}
	}
	for depth := 6; depth > 0; depth-- {
		var names []string
		n := 0
		for _, s := range all {
			if s.depth <= depth {
				names = append(names, fmt.Sprintf("%d %s", s.line, s.name))
				n += len(names[len(names)-1]) + 2
			}
		}
		if len(names) > 0 && n <= docsFooter-600 {
			return ". Its sections from here, by line: " + strings.Join(names, "; ")
		}
	}
	return ""
}

// docsHit is a page that matched a search.
type docsHit struct {
	page, title string
	score       float64
	lines       []int // 0-based lines holding a term
	best        []int // the ones shown: those with the most of the words, in page order
	all         []string
}

// docsSearch finds the pages (of only, when given) holding every word of
// query, best first, each with the six of its hits that hold the most of
// the words and a line around each. A page is about the words when its title, its path or its
// headings name them, or they stand together; how often they occur counts
// less (damped), and the history pages (changelog, changes) count half.
func docsSearch(fsys fs.FS, query string, only []string) Result {
	terms := strings.Fields(strings.ToLower(query))
	if len(terms) == 0 {
		return Errorf("an empty query")
	}
	phrase := strings.Join(terms, " ")
	pages := only
	if pages == nil {
		pages = docsPages(fsys)
	}
	var hits []docsHit
	for _, p := range pages {
		raw, err := fs.ReadFile(fsys, p)
		if err != nil {
			continue
		}
		body := string(raw)
		low := strings.ToLower(body)
		every := true
		for _, t := range terms {
			if !strings.Contains(low, t) {
				every = false
				break
			}
		}
		if !every {
			continue
		}
		h := docsHit{page: p, title: docsTitle(body), all: strings.Split(body, "\n")}
		title, lowPath := strings.ToLower(h.title), strings.ToLower(p)
		headings, together := 0, 0
		var count []int // per hit line: how many of the words it holds
		for i, l := range h.all {
			ll := strings.ToLower(l)
			n := 0
			for _, t := range terms {
				if strings.Contains(ll, t) {
					n++
				}
			}
			if n == 0 {
				continue
			}
			h.lines = append(h.lines, i)
			count = append(count, n)
			if strings.HasPrefix(l, "#") {
				headings++
			}
			if len(terms) > 1 && strings.Contains(ll, phrase) {
				together++
			}
		}
		for _, t := range terms {
			h.score += 1 + math.Log(float64(1+strings.Count(low, t)))
			if strings.Contains(title, t) {
				h.score += 8
			}
			if strings.Contains(lowPath, t) {
				h.score += 4
			}
		}
		h.score += 3*math.Min(float64(headings), 4) + 4*math.Min(float64(together), 3)
		if strings.HasPrefix(p, "changelog") || strings.HasPrefix(p, "changes/") {
			h.score /= 2
		}
		order := make([]int, len(h.lines))
		for k := range order {
			order[k] = k
		}
		sort.SliceStable(order, func(a, b int) bool { return count[order[a]] > count[order[b]] })
		for _, k := range order[:min(len(order), docsHitsShown)] {
			h.best = append(h.best, h.lines[k])
		}
		sort.Ints(h.best)
		hits = append(hits, h)
	}
	if len(hits) == 0 {
		return Result{Text: fmt.Sprintf("no page holds all of %q; try fewer or other words, or xbin_docs with no arguments for the list", query)}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	var b strings.Builder
	fmt.Fprintf(&b, "%d page(s) hold all of %q (best first; read one with {\"page\": \"<path>\", \"line\": N}):\n", len(hits), query)
	shown := 0
	for _, h := range hits {
		var part strings.Builder
		fmt.Fprintf(&part, "\n== %s", h.page)
		if h.title != "" {
			fmt.Fprintf(&part, ": %s", h.title)
		}
		fmt.Fprintf(&part, " (%d matching lines)\n", len(h.lines))
		last := -2
		for _, i := range h.best {
			lo, hi := max(i-1, 0), min(i+1, len(h.all)-1)
			if lo <= last {
				lo = last + 1
			} else if last >= 0 {
				part.WriteString("   …\n")
			}
			for j := lo; j <= hi; j++ {
				fmt.Fprintf(&part, "%5d: %s\n", j+1, clip(h.all[j], 400))
			}
			last = hi
		}
		if more := len(h.lines) - len(h.best); more > 0 {
			fmt.Fprintf(&part, "   … %d more\n", more)
		}
		if b.Len()+part.Len() > DocsMax-docsFooter {
			break
		}
		b.WriteString(part.String())
		shown++
	}
	if shown < len(hits) {
		var rest []string
		for _, h := range hits[shown:] {
			rest = append(rest, h.page)
		}
		fmt.Fprintf(&b, "\n[xbin_docs: %d more page(s) match: %s — add words to narrow the search, or read a page]", len(rest), clip(strings.Join(rest, ", "), docsFooter-200))
	}
	return Result{Text: b.String()}
}

const (
	docsFooter    = 2048 // the room an answer keeps for saying where the rest is
	docsHitsShown = 6    // a page's hits shown in a search
)

// capped is text at most DocsMax, cut on a line, with where the rest is.
func capped(text, rest string) Result {
	if len(text) <= DocsMax {
		return Result{Text: text}
	}
	cut := strings.LastIndexByte(text[:DocsMax-docsFooter], '\n')
	if cut < 0 {
		cut = DocsMax - docsFooter
	}
	return Result{Text: text[:cut] + "\n[xbin_docs: " + rest + "]"}
}
