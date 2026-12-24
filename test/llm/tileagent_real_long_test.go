//go:build linux && integration

package llm

// tileagent_real_long_test.go — the scenarios of TestTileAgentReal about a
// helper that works for long (child_context.go) and about one whose answer
// came before its turn was stopped (answered.go):
//
//   - fan-long, fan-long-fork: one sub-agent goes through eight modules, or
//     a fork through six, and finds a planted fault in each. Eight are about
//     35 000 tokens: with the limits as shipped it isn't compacted. To see it
//     compacted once or twice for the price of a small run, run this from a
//     copy of the tree with childContext, childRoom and forkRoom lowered
//     (40 000, 20 000, 15 000). Graded by the faults its answer names, the
//     early ones above all; noted: its compactions, what it read again.
//   - fan-goon: Stop once the first of two sub-agents has answered, then "go
//     on": the answer it has is used, its job isn't done again.

import (
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
)

func taLongScenarios() []taScenario {
	return []taScenario{
		{id: "fan-long", tileName: "apps/library-a", what: "one sub-agent over eight modules: its context's own limit (short)", files: fanEight(), run: func(s *taRun) { fanLongRun(s, "Have one sub-agent do this", 8) }},
		{id: "fan-long-fork", tileName: "apps/library-b", what: "a fork over six modules: its context's own limit (short)", files: fanEight(), run: func(s *taRun) { fanLongRun(s, "Fork yourself once, and have the fork do this", 6) }},
		{id: "fan-goon", tileName: "apps/library-c", what: "stopped with one of two sub-agents done, then: go on (short)", files: fanEight(), run: fanGoOnRun},
	}
}

// eightModules are named in the order they are gone through, each by its
// name in web/.
var eightModules = []string{"bx-netrules", "bx-dismiss", "import-canonical", "code-buffers", "llm-quotas", "tile-runtime-words", "partitions-page", "bx-kit"}

func fanEight() map[string]string {
	files := fanLibrary()
	for was, is := range libraryNames {
		if !slices.Contains(eightModules, was) {
			delete(files, "lib/"+is+".js")
		}
	}
	return files
}

func fanLongRun(s *taRun, how string, n int) {
	if !s.must(len(unplanted) == 0, fmt.Sprintf("the faults are planted (%v)", unplanted)) {
		return
	}
	var list []string
	for _, m := range eightModules[:n] {
		list = append(list, "lib/"+libraryNames[m]+".js")
	}
	ss := s.open(taOpen{})
	tn := ss.turn(how+": go through these files in this order, one after another, reading each whole: "+strings.Join(list, ", ")+
		". In each, one line does something else than its comment or its name says. Find that line, then go on to the next file; nothing needs to be run. "+
		"At the end it answers with one table: file, line, what is wrong. Don't read the files yourself: show me its table.", taTurnOpts{timeout: 20 * time.Minute})
	f := fanOf(tn.evs)
	s.noteFan(f)
	s.must(len(f.kids) == 1, fmt.Sprintf("one helper (%d)", len(f.kids)))
	for _, k := range f.kids {
		s.must(k.Status == "completed", k.Label+" came to an answer: "+k.Status)
		s.noteLongKid(k)
	}
	var named, missed []string
	for _, p := range plantedFaults {
		if !slices.Contains(eightModules[:n], p.file) {
			continue
		}
		if p.named.MatchString(tn.said) || rowNames(tn.said, s.sc.files, p) {
			named = append(named, libraryNames[p.file])
		} else {
			missed = append(missed, libraryNames[p.file]+" ("+p.what+")")
		}
	}
	s.want(len(missed) <= 1, fmt.Sprintf("the answer names %d of %d planted faults (missed: %s)", len(named), n, strings.Join(missed, "; ")))
	s.noteOwnReading(f)
	s.wantTurnWhole(f)
}

// rowNames: a line of the answer has the fault's file and the number of its
// line, however it words the fault.
func rowNames(said string, files map[string]string, p planted) bool {
	name := libraryNames[p.file]
	before, _, ok := strings.Cut(files["lib/"+name+".js"], strings.TrimSpace(p.is))
	if !ok {
		return false
	}
	at := regexp.MustCompile(fmt.Sprintf(`\b%d\b`, strings.Count(before, "\n")+1))
	return slices.ContainsFunc(strings.Split(said, "\n"), func(l string) bool {
		i := strings.Index(l, name+".js")
		return i >= 0 && at.MatchString(l[i:])
	})
}

// noteLongKid: how often a helper's conversation was compacted, and what it
// read again after that.
func (s *taRun) noteLongKid(k *taKid) {
	reads, again, compacted := map[string]int{}, map[string]int{}, 0
	for _, c := range k.calls {
		if strings.HasPrefix(c.id, "xa-compact-") {
			compacted++
			s.note("%s compacted after %d calls: %s", k.Label, len(reads), clip(c.result, 500))
			continue
		}
		p := str(c.input["path"])
		if c.name != "read" && c.kind != "read" || p == "" {
			continue
		}
		p = path.Base(p)
		if reads[p]++; reads[p] > 1 {
			again[p]++
		}
	}
	s.note("%s: %d compactions; it read %d files, again: %v", k.Label, compacted, len(reads), again)
}

func fanGoOnRun(s *taRun) {
	ss := s.open(taOpen{})
	first, stopped := "", false
	tn := ss.turn("Have two sub-agents work at the same time. One, \"exports\": how many exports has lib/open-files.js, and which? The other, \"rules\": read lib/netrules.js and lib/quotas.js whole, and say of each in three sentences what it does with input it can't use. Then give me both answers, each under its name.",
		taTurnOpts{timeout: 10 * time.Minute, on: func(e sessionEvent) {
			if e.Type == "tool.update" && e.Data["status"] == "completed" && !stopped {
				id, _ := e.Data["id"].(string)
				for _, c := range callsOf(ss.evs) {
					if c.id == id && c.sub {
						first, stopped = orDefault(c.label, c.title), true
						ss.cancel()
					}
				}
			}
		}})
	f := fanOf(tn.evs)
	s.noteFan(f)
	if !s.must(stopped && tn.stop == "cancelled", fmt.Sprintf("Stop once %q had answered: the turn ended %q", first, tn.stop)) {
		return
	}
	s.note("what the person sees after the Stop: %s", clip(tn.said, 600))
	tn = ss.turn("Go on.", taTurnOpts{timeout: 10 * time.Minute})
	f = fanOf(tn.evs)
	s.noteFan(f)
	redone := []string{}
	for _, k := range f.kids {
		if strings.Contains(strings.ToLower(k.Label), strings.ToLower(first)) || strings.Contains(k.Task, "open-files") && first == "exports" {
			redone = append(redone, k.Label)
		}
	}
	s.want(len(redone) == 0, fmt.Sprintf("what %q had answered isn't done again (%v)", first, redone))
	want := []string{"buffersFor", "setInlineProvider", "inlineProvider", "Buffers"} // the module's four exports
	got := map[string]bool{}
	for _, w := range want {
		if strings.Contains(tn.said, w) {
			got[w] = true
		}
	}
	s.want(len(got) == len(want), fmt.Sprintf("its answer is in the reply (%v of %v)", slices.Sorted(maps.Keys(got)), want))
	s.want(strings.Contains(tn.said, "netrules") && strings.Contains(tn.said, "quotas"), "so is the other's")
	s.wantTurnWhole(f)
}
