package docscheck

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// docs/theme-tokens.md is generated from web/theme.css: every custom
// property the sheet defines, with its value in Night (the sheet's :root),
// in Day and in the other blocks that set it, and the comment beside it. A
// token that isn't on the page doesn't exist, so "does --bx-x exist" is one
// docs search (GET /api/xbin/docs/search ranks the table row a name keys
// first). This test fails when the page and the sheet disagree;
// UPDATE_DOCS=1 rewrites the page.
func TestThemeTokensDoc(t *testing.T) {
	css, err := os.ReadFile(filepath.Join(repo, "web", "theme.css"))
	if err != nil {
		t.Fatal(err)
	}
	rules := parseThemeCSS(string(css))
	want, names := renderThemeTokens(rules)
	// the parser misses nothing: every "--x:" the sheet declares, comments
	// aside, is a row
	declared := map[string]bool{}
	for _, m := range cssDeclName.FindAllStringSubmatch(cssComment.ReplaceAllString(string(css), " "), -1) {
		declared[m[1]] = true
	}
	for n := range declared {
		if !names[n] {
			t.Errorf("web/theme.css declares %s, which the generator did not read (internal/docscheck/themetokens_test.go)", n)
		}
	}
	for _, n := range []string{"--bx-info", "--bx-info-bg", "--bx-warn-bg", "--bx-ok-bg"} {
		if !names[n] {
			t.Errorf("no %s among the sheet's tokens: is web/theme.css the Base Two sheet still?", n)
		}
	}
	if len(names) != len(declared) || t.Failed() {
		t.Fatalf("the generator read %d tokens, the sheet declares %d", len(names), len(declared))
	}
	path := filepath.Join(repo, "docs", "theme-tokens.md")
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		if os.Getenv("UPDATE_DOCS") != "" {
			if err := os.WriteFile(path, []byte(want), 0o644); err != nil {
				t.Fatal(err)
			}
			return
		}
		t.Fatalf("docs/theme-tokens.md is stale (or missing): it is generated from web/theme.css — run\n  UPDATE_DOCS=1 go test ./internal/docscheck -run TestThemeTokensDoc")
	}
}

var (
	cssComment  = regexp.MustCompile(`(?s)/\*.*?\*/`)
	cssDeclName = regexp.MustCompile(`(?:^|[;{\s])(--[A-Za-z0-9_-]+)\s*:`)
)

type cssDecl struct{ name, value, note string }

// cssItem is one thing in a rule's body, in order: a declaration of a
// custom property, or a comment on lines of its own (a group's heading).
type cssItem struct {
	group string
	decl  *cssDecl
}

type cssRule struct {
	media, selector string
	markers         []string // the bx-…:start comments inside (bx-day, bx-compat)
	items           []cssItem
}

// parseThemeCSS reads the rules of a stylesheet and, in each, the custom
// properties it sets with the comment that ends each one's line, and the
// comments on lines of their own between them. Enough CSS for theme.css:
// comments, quoted strings, at-rules around rules, one level of rules.
func parseThemeCSS(src string) []cssRule {
	var (
		rules    []cssRule
		depth    int      // open blocks
		media    []string // the @media preludes open, outermost first
		mdepth   []int    // the depth each was opened at
		cur      *cssRule // the rule being read
		curDepth int
		buf      strings.Builder
		lastDecl = -1 // just past the last custom property's ';', for the comment on its line
	)
	flush := func() {
		decl := strings.TrimSpace(buf.String())
		buf.Reset()
		lastDecl = -1
		name, value, ok := strings.Cut(decl, ":")
		if name = strings.TrimSpace(name); !ok || !strings.HasPrefix(name, "--") {
			return
		}
		cur.items = append(cur.items, cssItem{decl: &cssDecl{name: name, value: strings.Join(strings.Fields(value), " ")}})
	}
	for i := 0; i < len(src); i++ {
		switch c := src[i]; {
		case strings.HasPrefix(src[i:], "/*"):
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				end = len(src) - i - 2
			}
			text := strings.Join(strings.Fields(src[i+2:i+2+end]), " ")
			at := i
			i += end + 3
			if cur == nil {
				continue
			}
			n := len(cur.items)
			switch {
			case strings.HasPrefix(text, "bx-") && strings.HasSuffix(text, ":start"):
				cur.markers = append(cur.markers, strings.TrimSuffix(text, ":start"))
			case strings.HasPrefix(text, "bx-") && strings.HasSuffix(text, ":end"):
			case lastDecl >= 0 && n > 0 && cur.items[n-1].decl != nil && !strings.Contains(src[lastDecl:at], "\n"):
				cur.items[n-1].decl.note = text
			case strings.TrimSpace(buf.String()) == "":
				cur.items = append(cur.items, cssItem{group: text})
			}
		case c == '"' || c == '\'':
			j := strings.IndexByte(src[i+1:], c)
			if j < 0 {
				j = len(src) - i - 1
			}
			buf.WriteString(src[i:min(i+j+2, len(src))])
			i += j + 1
		case c == '{':
			prelude := strings.Join(strings.Fields(buf.String()), " ")
			buf.Reset()
			depth++
			switch {
			case strings.HasPrefix(prelude, "@media"):
				media, mdepth = append(media, prelude), append(mdepth, depth)
			case !strings.HasPrefix(prelude, "@") && cur == nil:
				cur, curDepth = &cssRule{media: strings.Join(media, " "), selector: prelude}, depth
			}
		case c == '}':
			if cur != nil {
				flush()
				if depth == curDepth {
					rules, cur = append(rules, *cur), nil
				}
			}
			if n := len(mdepth); n > 0 && mdepth[n-1] == depth {
				media, mdepth = media[:n-1], mdepth[:n-1]
			}
			depth--
			buf.Reset()
		case c == ';':
			if cur == nil {
				buf.Reset()
				continue
			}
			before := len(cur.items)
			flush()
			if len(cur.items) > before {
				lastDecl = i + 1
			}
		default:
			buf.WriteByte(c)
		}
	}
	return rules
}

// The blocks other than Night and Day, by what selects them; any other
// block is named by its selector.
var cssContexts = []struct{ match, label, what string }{
	{"bx-compat", "not opted in", "a document without `data-bx-theme=\"auto\"`: the old names keep their values from before Base Two and the status colours follow them"},
	{`content="comfortable"`, "comfortable", "an opted-in document whose person chose comfortable density"},
	{"prefers-contrast: more", "more contrast", "an opted-in document while the system asks for more contrast"},
	{"prefers-reduced-motion: reduce", "reduced motion", "any document while the system asks for reduced motion"},
}

func cssContextOf(r cssRule) (label, what string) {
	where := strings.Join(r.markers, " ") + " " + r.media + " " + r.selector
	for _, c := range cssContexts {
		if strings.Contains(where, c.match) {
			return c.label, c.what
		}
	}
	sel := strings.TrimSpace(r.media + " " + r.selector)
	return "`" + sel + "`", "the rule `" + sel + "`"
}

// groupName is a group comment's first clause: "status: always with an
// icon…" is status.
func groupName(comment string) string {
	if i := strings.IndexAny(comment, ":,("); i > 0 {
		comment = comment[:i]
	}
	return strings.TrimSpace(comment)
}

// mdWrap is text as lines of at most 76 columns, the ones after the first
// indented.
func mdWrap(text, indent string) string {
	var b strings.Builder
	line := ""
	for _, w := range strings.Fields(text) {
		if line != "" && len(line)+1+len(w) > 76 {
			b.WriteString(line + "\n")
			line = indent + w
			continue
		}
		if line != "" && line != indent {
			line += " "
		}
		line += w
	}
	return b.String() + line + "\n"
}

func mdCode(s string) string {
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "|", `\|`)
	if strings.Contains(s, "`") {
		return "`` " + s + " ``"
	}
	return "`" + s + "`"
}

func renderThemeTokens(rules []cssRule) (string, map[string]bool) {
	type row struct {
		name, group, night, day, note string
		elsewhere                     []string
	}
	var (
		order  []string
		rows   = map[string]*row{}
		groups []string // the groups' comments
		used   []string // the contexts' explanations, in the order they first appear
		seen   = map[string]bool{}
		night  = false
		day    = false
	)
	get := func(name string) *row {
		if rows[name] == nil {
			rows[name] = &row{name: name}
			order = append(order, name)
		}
		return rows[name]
	}
	for _, r := range rules {
		switch {
		case !night && r.media == "" && r.selector == ":root":
			night = true
			group := ""
			for _, it := range r.items {
				if it.decl == nil {
					group, groups = groupName(it.group), append(groups, it.group)
					continue
				}
				w := get(it.decl.name)
				w.group, w.night, w.note = group, it.decl.value, it.decl.note
			}
		case len(r.markers) > 0 && r.markers[0] == "bx-day":
			if day { // the same block again (the system's light): theme-fallbacks checks they are one text
				continue
			}
			day = true
			for _, it := range r.items {
				if it.decl != nil {
					get(it.decl.name).day = it.decl.value
				}
			}
		default:
			label, what := cssContextOf(r)
			for _, it := range r.items {
				if it.decl == nil {
					continue
				}
				w := get(it.decl.name)
				w.elsewhere = append(w.elsewhere, label+": "+mdCode(it.decl.value))
				if !seen[label] {
					seen[label] = true
					used = append(used, "*"+strings.Trim(label, "`")+"* is "+what)
				}
			}
		}
	}
	var b strings.Builder
	b.WriteString("# The `--bx-*` custom properties\n\n")
	b.WriteString("<!-- Generated from web/theme.css by TestThemeTokensDoc (internal/docscheck/themetokens_test.go):\n" +
		"     edit the sheet, then UPDATE_DOCS=1 go test ./internal/docscheck -run TestThemeTokensDoc -->\n\n")
	fmt.Fprintf(&b, `Every custom property `+"`/vendor/theme.css`"+` defines — %d of them — with its
values. The page is generated from the sheet (`+"`web/theme.css`"+` in the xbin
repo; `+"`make check`"+` fails when the two disagree), so a name that isn't in
the list below is not a token of the theme. What the tokens are for, how a
document opts in to Day, and the rules for using them:
[frontend-kit.md](/docs/frontend-kit.md) §Theme; how a tile should look:
[design.md](/docs/design.md).

- **Night** is the sheet's `+"`:root`"+`: every document that links the sheet,
  and an opted-in document (`+"`<html data-bx-theme=\"auto\">`"+`) in dark. A
  `+"`var()`"+` fallback, where you write one, is this value as a literal —
  for a value written from other tokens, the literal in its note
  ([frontend-kit.md](/docs/frontend-kit.md) §Tokens).
- **Day** is an opted-in document in light: the person chose light, or chose
  nothing on a light system. Empty where Day doesn't set the token: it then
  keeps Night's value, or Night's formula over Day's values of the tokens it
  is written from.
`, len(order))
	if len(used) > 0 {
		b.WriteString(mdWrap("- **Elsewhere** is what the sheet's other blocks set: "+strings.Join(used, "; ")+".", "  "))
	}
	b.WriteString("- **Note** is the sheet's comment beside the token; for a value written\n" +
		"  from other tokens, the literal it computes to in Night.\n\n")
	b.WriteString("## The list\n\n| Token | Group | Night | Day | Elsewhere | Note |\n|---|---|---|---|---|---|\n")
	for _, n := range order {
		w := rows[n]
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s |\n", mdCode(w.name), strings.ReplaceAll(w.group, "|", `\|`),
			mdCode(w.night), mdCode(w.day), strings.Join(w.elsewhere, "; "), strings.ReplaceAll(w.note, "|", `\|`))
	}
	if len(groups) > 0 {
		b.WriteString("\n## The groups\n\nIn the sheet's order, each as its comment in the sheet says it:\n\n")
		for _, g := range groups {
			b.WriteString(mdWrap("- "+g, "  "))
		}
	}
	names := map[string]bool{}
	for _, n := range order {
		names[n] = true
	}
	return b.String(), names
}
