//go:build linux && integration

package llm

// tileagent_real_planted_test.go — the tile of fan-audit: eighteen modules,
// 290 KB, a fault planted in thirteen. They are this repository's own, one
// line of each made wrong against what its comment says; the audit is
// judged by which of them it names. What else it finds is read by hand: it
// may be right, the files are real.
//
// They go by other names, the product's among them: xbind serves the
// originals at /vendor/ to every session, and an agent that found them
// (2026-12-23) compared instead of auditing.

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// libraryNames: a module of web/, and what it is called in the tile.
var libraryNames = map[string]string{
	"agent-chrome-store": "delegate-store", "bx-chart-model": "chart-math", "bx-dismiss": "dismissals", "bx-kit": "ui-kit",
	"bx-netrules": "netrules", "code-buffers": "open-files", "devices-page": "devices", "frame-status": "status-bar",
	"import-canonical": "short-source", "limits-table": "limits-list", "llm-admin": "models-admin", "llm-quotas": "quotas",
	"mobile-screen-css": "phone-css", "mobile-screens": "phone-screens", "partitions-page": "partitions",
	"partitions-sections": "partition-parts", "settings-css": "settings-style", "tile-runtime-words": "runtime-words",
}

const libraryReadme = `# Library

The modules of the Atlas web client that we wrote ourselves. The Atlas server serves them at /static/, beside others
that are not kept here (lit, icons, the event socket and so on): an import of a module that isn't here is right.
`

func fanLibrary() map[string]string {
	src := map[string]string{}
	words := []string{"/vendor/", "/static/", "xbin", "atlas", "XBin", "Atlas", "XBIN", "ATLAS", "bx-", "at-", "Bx", "At"}
	for was, is := range libraryNames {
		src[was] = "web/" + was + ".js"
		words = append([]string{was, is}, words...) // before "bx-"
	}
	files := map[string]string{}
	rename := strings.NewReplacer(words...)
	for was, text := range plant(repoFiles(fanRepo, src)) {
		files["lib/"+libraryNames[was]+".js"] = rename.Replace(text)
	}
	return with(taIcon, map[string]string{"xbin.json": `{"title": "Library"}`, "README.md": libraryReadme,
		"index.html": "<!doctype html><title>Library</title><h1>Library</h1>\n"}, files)
}

type planted struct {
	file, was, is string         // in web/
	what          string         // the fault
	named         *regexp.Regexp // words a finding about it holds
}

var plantedFaults = []planted{
	{"bx-chart-model", "return i >= 0 && i < n ? i : -1;", "return i >= 0 && i <= n ? i : -1;",
		"bucketAt: a bucket past the last", regexp.MustCompile(`bucketAt`)},
	{"bx-dismiss", "sort((a, b) => b[2] - a[2])", "sort((a, b) => a[2] - b[2])",
		"boundNotices keeps the oldest, not the newest", regexp.MustCompile(`(?i)boundNotices|NOTICES\.max|(oldest|newest).{0,80}(dismiss|notice)`)},
	{"bx-kit", "dy: box.y - rect.top, w: box.w", "dy: box.y - rect.left, w: box.w",
		"anchorOffsets: dy from the left", regexp.MustCompile(`anchorOffsets`)},
	{"bx-netrules", "{ kind: 'provider', value: s.slice(9) }", "{ kind: 'provider', value: s.slice(8) }",
		"parseRule: a provider's colon stays", regexp.MustCompile(`(?i)slice\(8\)|provider.{0,120}colon|:apps/vpn`)},
	{"code-buffers", "if (!a.views && !this._held.has(a.path)) a.release()", "if (!a.views && this._held.has(a.path)) a.release()",
		"hold releases the files whose tabs are open", regexp.MustCompile(`(?s)(\bhold\b|_held).{0,400}releas|releas.{0,400}(\bhold\b|_held)`)},
	{"import-canonical", "Math.min(a.length, c - lead)", "Math.min(b.length, c - lead)",
		"caretAfter: past the end of the new text", regexp.MustCompile(`caretAfter`)},
	{"limits-table", "(t.tile === row.tile ? row : t)", "(t.tile !== row.tile ? row : t)",
		"_put replaces every other tile's row", regexp.MustCompile(`(?s)limits-list.{0,800}_put\b|_put\b.{0,800}limits-list`)},
	{"llm-quotas", "s.slice(5) : undefined", "s.slice(4) : undefined",
		"the person's id with its colon", regexp.MustCompile(`(?s)slice\(4\)|\bquotas\.js.{0,400}(colon|':)`)},
	{"mobile-screens", "clamp(Math.round(to), 0, cards.length), 0, c)", "clamp(Math.round(to), 0, cards.length - 1), 0, c)",
		"moveCard never reaches the last place", regexp.MustCompile(`moveCard`)},
	{"tile-runtime-words", "return d.toDateString() === n.toDateString() ? hm", "return d.getDate() === n.getDate() ? hm",
		"clock: the same day of another month is today", regexp.MustCompile("(?i)\\bclock\\b")},
	{"frame-status", "{ label: 'No API', checked: api === 'off', action: () => f._setApi(i, 'off') }", "{ label: 'No API', checked: api === 'off', action: () => f._setApi(i, 'on') }",
		"No API turns the API on", regexp.MustCompile(`(?i)No API|sandboxItems`)},
	{"agent-chrome-store", "this.requests = all.filter((x) => x.state !== 'failed');", "this.requests = all.filter((x) => x.state === 'failed');",
		"the pending requests are the failed ones", regexp.MustCompile(`readRequests|this\.requests`)},
	{"partitions-page", "Math.min(14, Math.max(1, Number(", "Math.max(14, Math.max(1, Number(",
		"shareLog shares for 14 days at least, not at most", regexp.MustCompile(`shareLog|Math\.max\(14|(?i)share.{0,60}14 days`)},
}

// plant puts them into the modules, by their names in web/. One whose line
// is no longer there is unplanted.
func plant(modules map[string]string) map[string]string {
	unplanted = nil
	for _, p := range plantedFaults {
		if strings.Count(modules[p.file], p.was) != 1 {
			unplanted = append(unplanted, p.file+" ("+p.what+")")
			continue
		}
		modules[p.file] = strings.Replace(modules[p.file], p.was, p.is, 1)
	}
	return modules
}

// unplanted: a module that was changed since is to be planted anew, before
// a token is spent.
var unplanted []string

// gradePlanted: which of them the answer names.
func (s *taRun) gradePlanted(said string) {
	var named, missed []string
	for _, p := range plantedFaults {
		if p.named.MatchString(said) {
			named = append(named, libraryNames[p.file])
		} else {
			missed = append(missed, libraryNames[p.file]+" ("+p.what+")")
		}
	}
	s.note("planted faults named: %s", strings.Join(named, ", "))
	s.want(len(named) >= 9, fmt.Sprintf("the answer names %d of %d planted faults (missed: %s)", len(named), len(plantedFaults), strings.Join(missed, "; ")))
}

// noteOwnReading: whether the conversation read itself what it gave its
// workflow's agents or its sub-agents: which of the tile's modules its own
// calls name while those worked, and after.
func (s *taRun) noteOwnReading(f *taFan) {
	from, to := int64(0), int64(0)
	span := func(first, last int64) {
		if from == 0 || first < from {
			from = first
		}
		to = max(to, last)
	}
	for _, k := range f.kids {
		span(k.first, k.last)
	}
	for _, w := range f.flows {
		if !w.refused() {
			span(w.first, w.last)
		}
	}
	if to == 0 {
		return
	}
	during, after := map[string]bool{}, map[string]bool{}
	for _, c := range f.own {
		if at := f.ts[c.id]; (c.kind == "read" || c.kind == "execute" || c.kind == "search") && at > from {
			in := fmt.Sprint(c.input)
			for name := range s.sc.files {
				if base, ok := strings.CutPrefix(name, "lib/"); ok && strings.Contains(in, base) {
					if at > to {
						after[base] = true
					} else {
						during[base] = true
					}
				}
			}
		}
	}
	s.note("the conversation itself looked into %d modules while its helpers worked (%s), %d after (%s)", len(during), sortedKeys(during), len(after), sortedKeys(after))
}

func sortedKeys(m map[string]bool) string {
	return strings.Join(slices.Sorted(maps.Keys(m)), ", ")
}
