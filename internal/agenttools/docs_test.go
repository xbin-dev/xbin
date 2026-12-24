package agenttools

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	xbin "github.com/xbin-dev/xbin"
)

func docsFS() fs.FS {
	long := &strings.Builder{}
	long.WriteString("# A long page\n\n")
	for i := 1; i <= 4000; i++ {
		fmt.Fprintf(long, "line %d of the long page, which goes on for a while to fill it up\n", i)
	}
	return fstest.MapFS{
		"index.md":            {Data: []byte("# The map\n\nStart here.\n")},
		"tile-deployments.md": {Data: []byte("# Tile deployments\n\nA deployment is a copy.\n\n## Rollback\n\nbx deploy rollback undoes a deploy.\nUnrelated line.\n")},
		"protocol/agents.md":  {Data: []byte("# Protocol: agents\n\nThe door is an MCP server.\nrollback is not here.\n")},
		"long.md":             {Data: []byte(long.String())},
		"image.png":           {Data: []byte("not a page")},
	}
}

func docsCall(t *testing.T, fsys fs.FS, args string) callResult {
	t.Helper()
	r := New("v")
	r.MustRegister(Docs(func() fs.FS { return fsys }))
	return call(t, r, Session{ID: "s"}, "xbin_docs", args)
}

func TestDocsList(t *testing.T) {
	cr := docsCall(t, docsFS(), "")
	text := cr.Content[0].Text
	for _, want := range []string{"4 pages", "index.md: The map", "protocol/agents.md: Protocol: agents", "tile-deployments.md: Tile deployments"} {
		if !strings.Contains(text, want) {
			t.Fatalf("the list lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "image.png") || cr.IsError {
		t.Fatalf("the list:\n%s", text)
	}
}

func TestDocsPage(t *testing.T) {
	for _, name := range []string{"tile-deployments.md", "tile-deployments", "/docs/tile-deployments.md", "docs/tile-deployments.md#rollback"} {
		cr := docsCall(t, docsFS(), `{"page":"`+name+`"}`)
		if cr.IsError || !strings.Contains(cr.Content[0].Text, "bx deploy rollback undoes a deploy.") || !strings.HasPrefix(cr.Content[0].Text, "tile-deployments.md (lines 1–8 of 8)") {
			t.Fatalf("page %q: %+v", name, cr)
		}
	}
	for _, bad := range []string{"nope.md", "../secret", "/etc/passwd", "image.png"} {
		if cr := docsCall(t, docsFS(), `{"page":"`+bad+`"}`); !cr.IsError || !strings.Contains(cr.Content[0].Text, "there is no page") {
			t.Fatalf("page %q: %+v", bad, cr)
		}
	}
	if cr := docsCall(t, docsFS(), `{"page":"index.md","line":99}`); !cr.IsError || !strings.Contains(cr.Content[0].Text, "past its end") {
		t.Fatalf("past the end: %+v", cr)
	}
	if cr := docsCall(t, docsFS(), `{"pages":"index.md"}`); !cr.IsError || !strings.Contains(cr.Content[0].Text, "bad arguments") {
		t.Fatalf("an unknown argument: %+v", cr)
	}
}

// A long page comes in parts of at most DocsMax, each saying where the
// next begins; following them reads the whole page once.
func TestDocsLongPageParts(t *testing.T) {
	seen := map[int]bool{}
	line := 1
	for part := 0; part < 20; part++ {
		cr := docsCall(t, docsFS(), fmt.Sprintf(`{"page":"long.md","line":%d}`, line))
		text := cr.Content[0].Text
		if cr.IsError || len(text) > DocsMax {
			t.Fatalf("part %d: error %v, %d bytes", part, cr.IsError, len(text))
		}
		for _, l := range strings.Split(text, "\n") {
			var n int
			if _, err := fmt.Sscanf(l, "line %d of", &n); err == nil {
				if seen[n] {
					t.Fatalf("line %d twice", n)
				}
				seen[n] = true
			}
		}
		i := strings.Index(text, `"line": `)
		if i < 0 {
			break
		}
		if !strings.Contains(text, "/docs/long.md on xbind") {
			t.Fatalf("a part doesn't say where the page is:\n%s", text[len(text)-300:])
		}
		fmt.Sscanf(text[i+len(`"line": `):], "%d", &line)
	}
	if len(seen) != 4000 {
		t.Fatalf("read %d of 4000 lines", len(seen))
	}
}

// A part that isn't the page's last names the sections after it and their
// lines (a fence's comments are none), the deeper ones left out when all
// don't fit; one of those lines reads that section.
func TestDocsPartNamesTheSectionsAhead(t *testing.T) {
	var b strings.Builder
	b.WriteString("# Page\n\n## Before\n\n")
	b.WriteString(strings.Repeat("a line of text that fills the page up to its first part's end\n", 300))
	b.WriteString("```sh\n# not a section\n```\n## After\n\nwhat is wanted\n")
	for i := range 200 {
		fmt.Fprintf(&b, "### Detail number %d of the page\n\ntext\n", i)
	}
	fsys := fstest.MapFS{"p.md": {Data: []byte(b.String())}}
	text := docsCall(t, fsys, `{"page":"p.md"}`).Content[0].Text
	i := strings.Index(text, "Its sections from here, by line: ")
	if i < 0 || strings.Contains(text[i:], "Before") || strings.Contains(text[i:], "not a section") || strings.Contains(text[i:], "Detail number") {
		t.Fatalf("the part's end: %s", text[len(text)-600:])
	}
	var line int
	var name string
	if _, err := fmt.Sscanf(text[i:], "Its sections from here, by line: %d %s", &line, &name); err != nil || !strings.HasPrefix(name, "After") {
		t.Fatalf("the section: %v %q", err, name)
	}
	if next := docsCall(t, fsys, fmt.Sprintf(`{"page":"p.md","line":%d}`, line)).Content[0].Text; !strings.Contains(next, ")\n\n## After\n") {
		t.Fatalf("line %d: %.200s", line, next)
	}
}

func TestDocsSearch(t *testing.T) {
	cr := docsCall(t, docsFS(), `{"query":"Rollback"}`)
	text := cr.Content[0].Text
	if cr.IsError || !strings.Contains(text, "2 page(s)") || !strings.Contains(text, "    7: bx deploy rollback undoes a deploy.") || !strings.Contains(text, "    5: ## Rollback") {
		t.Fatalf("search:\n%s", text)
	}
	// the heading and two hits put tile-deployments first
	if strings.Index(text, "== tile-deployments.md") > strings.Index(text, "== protocol/agents.md") {
		t.Fatalf("ranking:\n%s", text)
	}
	// every word must be on the page; within one page only
	if cr := docsCall(t, docsFS(), `{"query":"door mcp"}`); !strings.Contains(cr.Content[0].Text, "1 page(s)") || !strings.Contains(cr.Content[0].Text, "protocol/agents.md") {
		t.Fatalf("two words:\n%s", cr.Content[0].Text)
	}
	if cr := docsCall(t, docsFS(), `{"query":"rollback","page":"protocol/agents.md"}`); !strings.Contains(cr.Content[0].Text, "1 page(s)") || strings.Contains(cr.Content[0].Text, "tile-deployments") {
		t.Fatalf("one page:\n%s", cr.Content[0].Text)
	}
	if cr := docsCall(t, docsFS(), `{"query":"zebra"}`); cr.IsError || !strings.Contains(cr.Content[0].Text, "no page holds") {
		t.Fatalf("nothing: %+v", cr)
	}
	// a search with thousands of hits stays under the cap and says there is more
	if cr := docsCall(t, docsFS(), `{"query":"line"}`); len(cr.Content[0].Text) > DocsMax || !strings.Contains(cr.Content[0].Text, "more") {
		t.Fatalf("many hits: %d bytes", len(cr.Content[0].Text))
	}
}

// On xbind's own docs (the embedded tree): the list, a page, a search,
// each under the cap.
func TestDocsOnTheRealTree(t *testing.T) {
	fsys := xbin.DocsFS()
	for _, args := range []string{"", `{"page":"bx.md"}`, `{"page":"changelog.md"}`, `{"query":"deployment rollback"}`, `{"query":"agent"}`} {
		cr := docsCall(t, fsys, args)
		if cr.IsError || len(cr.Content[0].Text) > DocsMax || len(cr.Content[0].Text) < 200 {
			t.Fatalf("%s: error %v, %d bytes: %.300s", args, cr.IsError, len(cr.Content[0].Text), cr.Content[0].Text)
		}
	}
	// the pages an agent is told to read whole are one answer
	for _, page := range []string{"index.md", "tile-icon-brief.md", "tile-icons.md"} {
		if text := docsCall(t, fsys, `{"page":"`+page+`"}`).Content[0].Text; strings.Contains(text, "the page goes on") {
			t.Errorf("%s is cut: it is over the cap", page)
		}
	}
	r := New("v")
	r.MustRegister(Docs(func() fs.FS { return fsys }))
	out, _ := r.Serve(context.Background(), Session{}, "tools/list", nil)
	var l struct {
		Tools []struct {
			Name        string
			InputSchema json.RawMessage
		}
	}
	if json.Unmarshal(out, &l) != nil || len(l.Tools) != 1 || l.Tools[0].Name != "xbin_docs" || !json.Valid(l.Tools[0].InputSchema) {
		t.Fatalf("the list: %s", out)
	}
}
