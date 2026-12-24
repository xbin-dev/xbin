//go:build linux && integration

package llm

// tileagent_real_planted_test.go — the faults planted in the eighteen
// modules of fan-audit: this repository's own files, each with one line
// made wrong against what its comment says, five left as they are. An audit
// is judged by which of them it names; what else it finds is read by hand
// (it may be right: the files are real).

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

type planted struct {
	file, was, is string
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
		"hold releases the files whose tabs are open", regexp.MustCompile(`(?s)\bhold\b.{0,400}releas|releas.{0,400}\bhold\b`)},
	{"import-canonical", "Math.min(a.length, c - lead)", "Math.min(b.length, c - lead)",
		"caretAfter: past the end of the new text", regexp.MustCompile(`caretAfter`)},
	{"limits-table", "(t.tile === row.tile ? row : t)", "(t.tile !== row.tile ? row : t)",
		"_put replaces every other tile's row", regexp.MustCompile(`(?s)limits-table.{0,800}_put\b|_put\b.{0,800}limits-table`)},
	{"llm-quotas", "s.slice(5) : undefined", "s.slice(4) : undefined",
		"the person's id with its colon", regexp.MustCompile(`(?s)slice\(4\)|llm-quotas.{0,400}(colon|':)`)},
	{"mobile-screens", "clamp(Math.round(to), 0, cards.length), 0, c)", "clamp(Math.round(to), 0, cards.length - 1), 0, c)",
		"moveCard never reaches the last place", regexp.MustCompile(`moveCard`)},
	{"tile-runtime-words", "return d.toDateString() === n.toDateString() ? hm", "return d.getDate() === n.getDate() ? hm",
		"clock: the same day of another month is today", regexp.MustCompile("(?i)\\bclock\\b")},
	{"frame-status", "{ label: 'No API', checked: api === 'off', action: () => f._setApi(i, 'off') }", "{ label: 'No API', checked: api === 'off', action: () => f._setApi(i, 'on') }",
		"No API turns the API on", regexp.MustCompile(`(?i)No API|sandboxItems`)},
	{"agent-chrome-store", "this.requests = all.filter((x) => x.state !== 'failed');", "this.requests = all.filter((x) => x.state === 'failed');",
		"the pending requests are the failed ones", regexp.MustCompile(`readRequests|this\.requests`)},
	{"partitions-page", "Math.min(14, Math.max(1, Number(", "Math.max(14, Math.max(1, Number(",
		"shareLog shares for 14 days at least, not at most", regexp.MustCompile(`shareLog|(?i)share.{0,60}14 days`)},
}

// plant puts them into a tile's files.
func plant(files map[string]string) map[string]string {
	for _, p := range plantedFaults {
		name := "lib/" + p.file + ".js"
		if strings.Count(files[name], p.was) == 1 {
			files[name] = strings.Replace(files[name], p.was, p.is, 1)
		}
	}
	return files
}

// unplanted are those whose line is no longer in its module, which was
// changed since: they are to be planted anew.
func unplanted(files map[string]string) (out []string) {
	for _, p := range plantedFaults {
		if !strings.Contains(files["lib/"+p.file+".js"], p.is) {
			out = append(out, p.file+" ("+p.what+")")
		}
	}
	return out
}

// gradePlanted: which of them the answer names.
func (s *taRun) gradePlanted(said string) {
	var named, missed []string
	for _, p := range plantedFaults {
		if p.named.MatchString(said) {
			named = append(named, p.file)
		} else {
			missed = append(missed, p.file+" ("+p.what+")")
		}
	}
	s.note("planted faults named: %s", strings.Join(named, ", "))
	s.want(len(named) >= 9, fmt.Sprintf("the answer names %d of %d planted faults (missed: %s)", len(named), len(plantedFaults), strings.Join(missed, "; ")))
}

// noteOwnReading: whether the conversation read itself what its workflow's
// agents were given: which of the tile's modules its own calls name while
// the workflow ran, and after.
func (s *taRun) noteOwnReading(f *taFan) {
	if len(f.flows) == 0 {
		return
	}
	w := f.flows[len(f.flows)-1]
	during, after := []string{}, []string{}
	for _, c := range f.own {
		if c.kind != "read" && c.kind != "execute" && c.kind != "search" {
			continue
		}
		in := fmt.Sprint(c.input)
		for name := range s.sc.files {
			base := name[strings.LastIndexByte(name, '/')+1:]
			if !strings.HasPrefix(name, "lib/") || !strings.Contains(in, base) {
				continue
			}
			switch at := f.ts[c.id]; {
			case at > w.last && !slices.Contains(after, base):
				after = append(after, base)
			case at > w.first && at <= w.last && !slices.Contains(during, base):
				during = append(during, base)
			}
		}
	}
	slices.Sort(during)
	slices.Sort(after)
	s.note("the conversation itself looked into %d modules while the workflow ran %v and %d after it %v", len(during), during, len(after), after)
}
