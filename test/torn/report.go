package main

// What a run found, as tables.

import (
	"cmp"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"text/tabwriter"
)

// tally counts verdicts.
type tally struct {
	states, told, under, earlier, refused, broken, wrong, alone int
	stuck                                                       int // of the wrong ones
}

func (t *tally) add(v verdict) {
	t.states++
	switch v.kind {
	case refused:
		t.refused++
	case broken:
		t.broken++
	case wrong:
		t.wrong++
	case stuck:
		t.wrong++
		t.stuck++
	case alone:
		t.alone++
	default:
		switch v.found {
		case "the one under way":
			t.under++
		case "earlier":
			t.earlier++
		default:
			t.told++
		}
	}
}

func (t *tally) plus(o tally) {
	t.states, t.told, t.under, t.earlier = t.states+o.states, t.told+o.told, t.under+o.under, t.earlier+o.earlier
	t.refused, t.broken, t.wrong, t.alone, t.stuck = t.refused+o.refused, t.broken+o.broken, t.wrong+o.wrong, t.alone+o.alone, t.stuck+o.stuck
}

func (t tally) row() string {
	return fmt.Sprintf("%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t", t.states, t.told, t.under, t.earlier, t.refused, t.broken, t.wrong, t.alone)
}

const tallyHead = "states\tas told\tunder way\tearlier\trefused\tbroken\twrong\tSQLite alone\t"

func (r *result) tally() (t tally) {
	for _, o := range r.outs {
		t.add(o.v)
	}
	return t
}

func indent(s string) string {
	return "    " + strings.ReplaceAll(strings.TrimSpace(s), "\n", "\n    ")
}

func table(w io.Writer, f func(t *tabwriter.Writer)) {
	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', tabwriter.AlignRight)
	f(t)
	t.Flush()
	fmt.Fprintln(w)
}

// left makes the first cells of a row line up on the left.
func left(cells ...string) string {
	widths := []int{16, 18, 7}
	for i := range cells {
		if i < len(widths) {
			cells[i] = fmt.Sprintf("%-*s", widths[i], cells[i])
		}
	}
	return strings.Join(cells, " ") + "\t"
}

func (s setting) cells() (journal, sync string) {
	switch {
	case s.Exclusive:
		return s.Journal + ", exclusive", s.Sync
	case s.Limit > 0:
		return s.Journal + ", limited", s.Sync
	}
	return s.Journal, s.Sync
}

// apartFrom takes the results of a workload out of all.
func apartFrom(rs []*result, w *workload) (others, its []*result) {
	for _, r := range rs {
		if r.w == w {
			its = append(its, r)
		} else {
			others = append(others, r)
		}
	}
	return others, its
}

// byTask is the main table; without all, only the sums over the workloads.
func byTask(w io.Writer, title string, rs []*result, all bool) {
	if all {
		fmt.Fprintln(w, "By workload:")
		table(w, func(t *tabwriter.Writer) {
			fmt.Fprintln(t, left("workload", "journal", "sync")+"page\t"+tallyHead)
			var order []task
			sums := map[task]*tally{}
			for _, r := range rs {
				if sums[r.task] == nil {
					sums[r.task] = &tally{}
					order = append(order, r.task)
				}
				sums[r.task].plus(r.tally())
			}
			for _, k := range order {
				j, s := k.set.cells()
				fmt.Fprintln(t, left(k.w.name, j, s)+fmt.Sprintf("%d\t", k.set.Page)+sums[k].row())
			}
		})
	}
	sums := map[setting]*tally{}
	var total tally
	for _, r := range rs {
		if sums[r.set] == nil {
			sums[r.set] = &tally{}
		}
		sums[r.set].plus(r.tally())
		total.plus(r.tally())
	}
	keys := slices.SortedFunc(maps.Keys(sums), func(a, b setting) int {
		return cmp.Or(strings.Compare(a.Journal, b.Journal), strings.Compare(fmt.Sprint(a.Exclusive), fmt.Sprint(b.Exclusive)), a.Limit-b.Limit, strings.Compare(a.Sync, b.Sync), a.Page-b.Page)
	})
	fmt.Fprintf(w, "%s:\n", title)
	table(w, func(t *tabwriter.Writer) {
		fmt.Fprintln(t, left("", "journal", "sync")+"page\t"+tallyHead)
		for _, k := range keys {
			j, s := k.cells()
			fmt.Fprintln(t, left("", j, s)+fmt.Sprintf("%d\t", k.Page)+sums[k].row())
		}
		fmt.Fprintln(t, left("all", "", "")+"\t"+total.row())
	})
}

// cutKinds is the kinds of cuts, in the order of the report.
var cutKinds = []struct{ kind, text string }{
	{"all there", "all of it is there, as after a kill between two calls"},
	{"write cut", "all, and part of the next write: a kill in the middle of it"},
	{"nothing there", "nothing of what wasn't synced is there"},
	{"names cut", "the journal of names ends earlier"},
	{"file old", "all but one file's data"},
	{"file new", "one file's data only"},
	{"length old", "all but one file's length"},
	{"length new", "one file's length only"},
	{"page old", "all but one page"},
	{"page between", "all, one page in a version in between"},
	{"page torn", "all, of one page only some sectors"},
	{"page new", "one page only"},
	{"mixture", "random mixtures"},
}

// byCut says what came of the states by how the power went.
func byCut(w io.Writer, rs []*result) {
	sums := map[string]*tally{}
	for _, r := range rs {
		for _, o := range r.outs {
			if sums[o.kind] == nil {
				sums[o.kind] = &tally{}
			}
			sums[o.kind].add(o.v)
		}
	}
	fmt.Fprintln(w, "By how the power went, or the program was killed:")
	table(w, func(t *tabwriter.Writer) {
		fmt.Fprintln(t, fmt.Sprintf("%-64s\t", "")+tallyHead)
		for _, k := range cutKinds {
			if sums[k.kind] != nil {
				fmt.Fprintln(t, fmt.Sprintf("%-64s\t", k.text)+sums[k.kind].row())
			}
		}
	})
}

// byBroken says what came of the states by what can't be read in them.
func byBroken(w io.Writer, rs []*result, small bool) {
	sums := map[string]*tally{}
	for _, r := range rs {
		if (r.set.Page < plainBlock) != small {
			continue
		}
		for _, o := range r.outs {
			if sums[o.broken] == nil {
				sums[o.broken] = &tally{}
			}
			sums[o.broken].add(o.v)
		}
	}
	if len(sums) == 0 {
		return
	}
	what := "4,096 bytes and more"
	if small {
		what = "under 4,096 bytes"
	}
	fmt.Fprintf(w, "By what can't be read, databases with pages of %s:\n", what)
	table(w, func(t *tabwriter.Writer) {
		fmt.Fprintln(t, fmt.Sprintf("%-64s\t", "")+tallyHead)
		for _, k := range slices.SortedFunc(maps.Keys(sums), func(a, b string) int { return sums[b].states - sums[a].states }) {
			fmt.Fprintln(t, fmt.Sprintf("%-64s\t", k)+sums[k].row())
		}
	})
}

// parts is the order in which syncs are listed.
var parts = []string{"journal", "log", "database", "folder", "program", "other", "volume", "shm", "everything"}

func sumOf(n map[string]int) (total int) {
	for _, v := range n {
		total += v
	}
	return total
}

func syncText(n map[string]int) string {
	var s []string
	for _, p := range parts {
		if n[p] > 0 {
			s = append(s, fmt.Sprintf("%s %d", p, n[p]))
		}
	}
	if len(s) == 0 {
		return "none"
	}
	return strings.Join(s, ", ")
}

// promised is how many syncs more than the old program a safe one may take for
// all steps of a kind together. old is those of the old program. (The undo log
// itself is made at the first step that needs it, and removed at the end:
// bySyncs.)
func promised(w *workload, s setting, old *kindOfStep) (n int) {
	switch {
	case w.name == "new folder", w.name == "long name":
		n = 4 * old.times // the key file of each new folder or long name, and the folder it is in
	case old.what == "mount":
		n = 2 // that of a new volume
	case w.name == "shrinking" && (old.what == "shrinking commit" || old.what == "VACUUM"):
		n = old.times // the end of the journal, before the database gets its new one
	}
	journal, log := old.sum["journal"], old.sum["log"]
	switch {
	case s.Journal == "WAL" && s.Sync == "NORMAL":
		n += 2 * log // one for each sync of the log, and one each time it begins, which is one of them
	case s.Journal == "WAL":
		n += max(0, 2*log-old.times) // the same; here each commit is one of them
		if strings.HasSuffix(old.what, "after the kill") {
			n += old.times // each second one: nobody had the log open, so nothing is known of it any more
		}
	case w.spills:
		n += journal // SQLite's memory is full: as often as it syncs the journal then,
		if strings.HasPrefix(old.what, "rollback") || strings.HasPrefix(old.what, "a kill") {
			n += 2 // and once more where it has just begun with the next part
		}
	case s.Sync == "NORMAL":
		n += min(old.times, journal) // before the journal counts
	}
	return n
}

// kindOfStep is all steps of a recording that are called the same.
type kindOfStep struct {
	what  string
	usual map[string]int // the most common count, the first of them where several are
	times int
	sum   map[string]int // of all of them
}

func kindsOf(steps []stepSyncs) (kinds []*kindOfStep) {
	counts := map[string]map[string]int{}
	by := map[string]*kindOfStep{}
	for _, s := range steps {
		k := by[s.what]
		if k == nil {
			k = &kindOfStep{what: s.what, usual: s.count, sum: map[string]int{}}
			by[s.what], counts[s.what] = k, map[string]int{}
			kinds = append(kinds, k)
		}
		k.times++
		for part, n := range s.count {
			k.sum[part] += n
		}
		c := counts[s.what]
		if c[syncText(s.count)]++; c[syncText(s.count)] > c[syncText(k.usual)] {
			k.usual = s.count
		}
	}
	return kinds
}

// bySyncs lists the syncs of each kind of step; old is the same workload with
// the old program, where there is one. It answers how often there were more
// than promised, all steps of the kind together.
func bySyncs(w io.Writer, rs []*result, old map[string][]stepSyncs) (over int) {
	fmt.Fprintln(w, "Syncs of files, for each kind of step (the most common count; pages of 4,096 bytes):")
	table(w, func(t *tabwriter.Writer) {
		head := left("workload", "journal", "sync") + fmt.Sprintf("%-32s\t%-44s\t", "step", "syncs")
		if len(old) > 0 {
			head += "in all\told program\tpromised\t"
		} else {
			head += "in all\t"
		}
		fmt.Fprintln(t, head)
		for _, r := range rs {
			if r.set.Page != plainBlock || r.from != nil {
				continue
			}
			before := map[string]*kindOfStep{}
			for _, k := range kindsOf(old[r.String()]) {
				before[k.what] = k
			}
			made := false // the undo log is there
			for _, k := range kindsOf(r.steps) {
				own := 0
				if made && k.what == "unmount" {
					own = 1 // its folder, when it is gone
				} else if !made && k.sum["program"] > 0 {
					made, own = true, 2 // the file and its folder
				}
				n := sumOf(k.usual)
				if n == 0 && !strings.Contains(k.what, "commit") {
					continue
				}
				j, y := r.set.cells()
				row := left(r.w.name, j, y) + fmt.Sprintf("%-32s\t%-44s\t%d\t", k.what, syncText(k.usual), n)
				if b := before[k.what]; b != nil {
					more := sumOf(k.sum) > sumOf(b.sum)+promised(r.w, r.set, b)+own
					row += fmt.Sprintf("%d\t%s\t", sumOf(b.usual), map[bool]string{false: "yes", true: "NO"}[more])
					if more {
						over++
					}
				}
				fmt.Fprintln(t, row)
			}
		}
	})
	return over
}
