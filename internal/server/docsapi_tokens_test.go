package server

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"

	xbin "github.com/xbin-dev/xbin"
	"github.com/xbin-dev/xbin/internal/auth"
)

type docsHit struct {
	Path, Section, Snippet string
	Score                  int
}

func docsSearchFor(t *testing.T, s *Server, q string) []docsHit {
	t.Helper()
	r := httptest.NewRequest("GET", "/docs/search?q="+url.QueryEscape(q)+"&limit=8", nil)
	r = r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{UserID: "alice"}))
	w := httptest.NewRecorder()
	s.apiDocsSearch(w, r)
	var out struct{ Results []docsHit }
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 {
		t.Fatalf("%q: %d %s", q, w.Code, w.Body.String())
	}
	return out.Results
}

func docsPaths(hits []docsHit) string {
	var p []string
	for _, h := range hits {
		p = append(p, h.Path+"#"+h.Section)
	}
	return strings.Join(p, " ")
}

// A model asks "does --bx-info exist" by searching for the name as it would
// write it in CSS. The name is one term matched as a token: the row of a
// table it keys (the generated token list) first, then a section that names
// it exactly, then one that has only a longer name it begins (--bx-info-bg),
// then — for a name a table defines — prose that shortens it on one line
// ("`--bx-info`, each with a `-bg` tint"); a name nothing defines finds
// nothing, however its parts read.
func TestDocsSearchCSSTokens(t *testing.T) {
	s := &Server{DocsFS: fstest.MapFS{
		"guide.md": {Data: []byte("# Guide\n\n## Badges\n\n```css\n.badge { color: var(--bx-info-bg); background: var(--bx-info-bg); }\n```\n\nUse --bx-info-bg, --bx-info-bg and --bx-info-bg.\n\n## Flags\n\n| Flag | What |\n|---|---|\n| `--tile-deployments` | on |\n")},
		"kit.md": {Data: []byte("# The kit\n\n## Tokens\n\n| Group | Tokens |\n|---|---|\n" +
			"| Status | `--bx-ok`, `--bx-warn`, `--bx-danger`, `--bx-info`, each with a `-bg` tint |\n" +
			"| Text | `--bx-text`, `--bx-muted` |\n" +
			"| Code | `--bx-syn-keyword`, `-string` |\n\nA fill is a `-bg` tint, tint, tint.\n\n## Deploying\n\nRead tile-deployments.md.\n\n## Palette\n\n| Token | How |\n|---|---|\n| `--bx-ok` | the green |\n| `--bx-warn-bg`, `-danger-bg` | 12% |\n")},
		"tokens.md": {Data: []byte("# Theme tokens\n\n## Status\n\n| Token | Night |\n|---|---|\n" +
			"| `--bx-ok` | `#A3CF5E` |\n" +
			"| `--bx-info` | `#A9B4C6` |\n" +
			"| `--bx-info-bg` | `color-mix(in srgb, var(--bx-info) 12%, var(--bx-panel))` |\n" +
			"| `--bx-warn-bg` | `#382F2C` |\n" +
			"| `--bx-syn-string` | `#7BE0B0` |\n" +
			"| `--bx-muted-bg` | `#30323B` |\n")},
	}}
	order := map[string]string{
		"--bx-info":        "tokens.md#status kit.md#tokens guide.md#badges", // definition, exact, longer
		"bx-info":          "tokens.md#status kit.md#tokens guide.md#badges", // a bare name a table defines is read as the property
		"var(--bx-info)":   "tokens.md#status kit.md#tokens guide.md#badges", // as it is written in a rule
		"--bx-info:":       "tokens.md#status kit.md#tokens guide.md#badges",
		"--bx-info-bg":     "tokens.md#status guide.md#badges kit.md#tokens", // definition, exact, shortened (`--bx-info`, each with a `-bg` tint)
		"--bx-warn-bg":     "tokens.md#status kit.md#palette kit.md#tokens",  // a list in a first cell is no definition; shortened: `--bx-warn` … a `-bg` tint, on one line
		"--bx-syn-string":  "tokens.md#status kit.md#tokens",                 // shortened: `--bx-syn-keyword`, `-string`
		"--bx-muted-bg":    "tokens.md#status",                               // `--bx-muted` and `-bg` on different lines: not shortened
		"--bx-danger-bg":   "",                                               // reads like the Status row, but no table defines it
		"--bx-nonexistent": "",
		"tint":             "kit.md#tokens", // an ordinary word: counted as before
		"bx":               "guide.md#badges kit.md#tokens tokens.md#status kit.md#palette",
		"tile-deployments": "guide.md#flags kit.md#deploying", // a word, though a table defines --tile-deployments: only bx-… names are read as properties
	}
	for q, want := range order {
		if got := docsPaths(docsSearchFor(t, s, q)); got != want {
			t.Errorf("search %q: %q, want %q", q, got, want)
		}
	}
	// the definition's snippet begins at its row, so the hit shows the value
	hits := docsSearchFor(t, s, "--bx-info")
	if len(hits) == 0 || !strings.HasPrefix(hits[0].Snippet, "…| `--bx-info` | `#A9B4C6` |") {
		t.Errorf("the definition's snippet: %+v", hits)
	}
	// two tables key --bx-ok, a tie: the one that defines more names first;
	// an exact name outranks a section that only has longer names it begins
	if hits := docsSearchFor(t, s, "--bx-ok"); docsPaths(hits) != "tokens.md#status kit.md#palette kit.md#tokens" {
		t.Errorf("--bx-ok: %q", docsPaths(hits))
	}
}

// The workspace agent's docs_search, end to end: over the docs this xbind
// embeds, through the route with the agent's credential, "does --bx-info
// exist" lands on the generated token list (docs/theme-tokens.md) first,
// its snippet the token's row; a name theme.css doesn't define finds no
// row there. The list is one read, too.
func TestDocsSearchFindsThemeTokens(t *testing.T) {
	w := delegateWorld(t)
	w.s.DocsFS = xbin.DocsFS()
	bob := delegateCredBare("d-bob")
	search := func(q string) []docsHit {
		t.Helper()
		rec := w.do(w.full, "GET", "/api/xbin/docs/search?q="+url.QueryEscape(q)+"&limit=6", "", bob)
		return decode[struct{ Results []docsHit }](t, rec).Results
	}
	for q, name := range map[string]string{
		"--bx-info": "--bx-info", "bx-info": "--bx-info", "var(--bx-info)": "--bx-info", "--bx-info token": "--bx-info",
		"--bx-warn-bg": "--bx-warn-bg", "--bx-ok-bg": "--bx-ok-bg", "--bx-info-bg": "--bx-info-bg",
		"--bx-syn-string": "--bx-syn-string", "--bx-term-bright-red": "--bx-term-bright-red", "--bx-scheme": "--bx-scheme",
	} {
		hits := search(q)
		if len(hits) == 0 || hits[0].Path != "theme-tokens.md" || !strings.HasPrefix(hits[0].Snippet, "…| `"+name+"` |") {
			t.Errorf("docs_search %q: first %+v, want theme-tokens.md at the row of %s", q, hits, name)
		}
	}
	for _, q := range []string{"--bx-nonexistent", "--bx-text-bg", "--bx-yellow", "bx-nonexistent"} {
		for _, h := range search(q) {
			if h.Path == "theme-tokens.md" {
				t.Errorf("docs_search %q found the token list: %+v", q, h)
			}
		}
	}
	if hits := search("--bx-nonexistent"); len(hits) != 0 {
		t.Errorf("--bx-nonexistent: %+v", hits)
	}
	rec := w.do(w.full, "GET", "/api/xbin/docs/page?path=theme-tokens.md&section=the-list", "", bob)
	page := decode[struct {
		Markdown  string
		Truncated bool
	}](t, rec)
	if rec.Code != 200 || page.Truncated || !strings.Contains(page.Markdown, "| `--bx-info` |") || !strings.Contains(page.Markdown, "| `--bx-scheme` |") {
		t.Errorf("the list as one read: %d, truncated %v, %d bytes", rec.Code, page.Truncated, len(page.Markdown))
	}
}
