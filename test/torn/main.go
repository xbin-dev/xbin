// torn judges what a power cut leaves of encrypted SQLite databases.
//
// It runs databases on a volume of gocryptfs, writes down every call that
// reaches the ciphertext folder, makes the folders that a power cut at any
// moment could have left, opens each with the real program and SQLite, and
// says for each whether the database is right, refused, or wrong. README.md
// says what is assumed and how to read the answer.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

func main() {
	if otherSelf() {
		return
	}
	bin := flag.String("gocryptfs", os.Getenv("XBIN_GOCRYPTFS"), "the program to judge (XBIN_GOCRYPTFS)")
	old := flag.String("old", os.Getenv("XBIN_GOCRYPTFS_STOCK"), "a program that must still be able to read the volumes, such as the last release's (XBIN_GOCRYPTFS_STOCK)")
	full := flag.Bool("full", false, "all workloads with all settings, some 400,000 states")
	want := flag.String("expect", "auto", "what the program must do: \"safe\" (no state is refused or wrong), \"today\" (some are refused, none is wrong), \"wrong\" (some are wrong: a check of this judge), \"auto\" (safe if it keeps an undo log, today otherwise)")
	tenant := flag.Bool("single-tenant", false, "mount the volumes with -xbin-single-tenant, as for tiles that run containers")
	pattern := flag.String("only", "", "only the tasks this regular expression matches, such as \"^small, WAL FULL 4096\"")
	states := flag.Int("states", 0, "about so many states of each task (0: 70, with -full 1000)")
	mixes := flag.Int("mixtures", 3, "random mixtures at each moment")
	seed := flag.Uint64("seed", 1, "for the random mixtures")
	twice := flag.Int("again", -1, "of each task so many states get a second power cut, while they are being put right (-1: 1, with -full 6)")
	jobs := flag.Int("jobs", 0, "so many states at once (0: as the machine has processors)")
	oldEvery := flag.Int("old-every", 1, "every so many-th state is given to the old program as well")
	keep := flag.String("keep", "", "keep the first bad states of each kind in this folder")
	keepEach := flag.Int("keep-each", 2, "so many of each kind and task")
	again := flag.String("state", "", "judge one kept state again, and nothing else")
	plain := flag.Bool("plain", false, "no encryption: what SQLite does by itself with the same power cuts")
	sqlite := flag.String("sqlite", "go", "which SQLite: \"go\" (the one our tiles use) or \"python\" (python3's, the C library)")
	calls := flag.Bool("calls", false, "print the recordings, judge nothing")
	list := flag.Bool("list", false, "list the tasks")
	verbose := flag.Bool("v", false, "show every kind of bad state, and the table by workload")
	flag.Parse()
	if flag.NArg() > 0 {
		fail(2, "what is %q?", flag.Args())
	}
	tasks := chosen(*full || *pattern != "", *pattern)
	if *list {
		for _, t := range tasks {
			fmt.Println(t)
		}
		return
	}
	if !inside() {
		if m := missing(); m != "" {
			fail(77, "this machine lacks %s", m)
		}
		if es, err := os.ReadDir(*keep); *keep != "" && err == nil && len(es) > 0 {
			fail(2, "-keep %s: there is something in it already", *keep)
		}
		for _, p := range []*string{bin, old, keep, again} { // the namespaces have another working folder
			if *p != "" {
				if a, err := filepath.Abs(*p); err == nil {
					*p = a
				}
			}
		}
		os.Exit(goApart())
	}
	dir, err := settle()
	if err != nil {
		fail(2, "%v", err)
	}
	// as few collections of garbage as there is memory for: each of them may
	// take a minute (environ)
	debug.SetGCPercent(-1)
	debug.SetMemoryLimit(map[bool]int64{false: 768 << 20, true: min(8<<30, memory()/4)}[*full])
	o := &options{kind: helperKind(*sqlite), jobs: *jobs, most: *states, mixes: *mixes, seed: *seed, oldEvery: *oldEvery, keep: *keep, keepEach: *keepEach, dir: dir}
	if o.jobs <= 0 {
		o.jobs = runtime.NumCPU()
	}
	if o.most <= 0 {
		o.most = map[bool]int{false: 70, true: 1000}[*full]
	}
	if o.again = *twice; o.again < 0 {
		o.again = map[bool]int{false: 1, true: 6}[*full]
	}
	if *plain {
		*want = "safe"
		fmt.Println("no encryption: SQLite by itself")
	} else {
		if *bin == "" {
			fail(2, "no program: -gocryptfs or XBIN_GOCRYPTFS")
		}
		if o.prog, err = look(*bin, dir, *tenant); err != nil {
			fail(2, "%v", err)
		}
		if *want == "auto" {
			*want = map[bool]string{false: "today", true: "safe"}[o.prog.undo]
		}
		fmt.Printf("judged:  %s\n         %s\n         ends with its starter (-xbin-stop-fd): %s, says what it mended (-xbin-event-fd): %s, keeps an undo log (-xbin-no-undo): %s\n", o.prog.bin, o.prog.version, yes(o.prog.stopFD), yes(o.prog.eventFD), yes(o.prog.undo))
		if *old != "" {
			if o.old, err = look(*old, dir, *tenant); err != nil {
				fail(2, "%v", err)
			}
			fmt.Printf("old one: %s\n         %s\n", o.old.bin, o.old.version)
			o.compare = *want == "safe" && o.old.bin != o.prog.bin
		}
		if *tenant {
			fmt.Println("volumes: those of tiles that run containers", singleTenant)
		}
	}
	if *again != "" {
		v, err := judgeAgain(o, *again)
		if err != nil {
			fail(2, "%v", err)
		}
		if v.kind != right && v.kind != alone {
			os.Exit(1)
		}
		return
	}
	if *calls {
		for i, t := range tasks {
			if err := printCalls(o, t, filepath.Join(dir, fmt.Sprintf("c%d", i))); err != nil {
				fail(2, "%v", err)
			}
		}
		return
	}
	fmt.Printf("expected: %s\n%d tasks, about %d states each, %d at once, SQLite: %s\n\n", *want, len(tasks), o.most, o.jobs, *sqlite)
	began := time.Now()
	rs, err := run(o, tasks)
	if err != nil {
		fail(2, "%v", err)
	}
	for _, r := range rs {
		if r.err != nil {
			fail(2, "%v", r.err)
		}
	}
	took := time.Since(began)
	var faults []string
	if o.prog != nil && *pattern == "" {
		times, pairs := 400, 2
		if *full {
			times, pairs = 3000, 8
		}
		if faults, err = o.uncut(times, pairs); err != nil {
			fail(2, "without a cut: %v", err)
		}
	}
	olds, err := o.oldSyncs(tasks)
	if err != nil {
		fail(2, "%v", err)
	}
	over := tables(rs, olds, *full || *verbose, *verbose)
	if err := allGone(); err != nil {
		fail(2, "%v", err)
	}
	fmt.Printf("%d states in %.1f s on %d processors\n", total(rs).states, took.Seconds(), runtime.NumCPU())
	for _, f := range faults {
		fmt.Printf("Without any cut: %s\n", f)
	}
	if why := meets(*want, rs, faults, over); why != "" {
		fmt.Printf("NOT as expected (%s): %s\n", *want, why)
		os.Exit(1)
	}
	fmt.Printf("as expected (%s)\n", *want)
}

// tables prints all that was found. It answers how many kinds of steps made
// more syncs than promised.
func tables(rs []*result, olds map[string][]stepSyncs, byWorkload, verbose bool) (over int) {
	mine, atOnce := apartFrom(rs, goBackAtOnce)
	mine, backs := apartFrom(mine, goBack)
	byTask(os.Stdout, "By setting, all workloads together", mine, byWorkload)
	if len(backs) > 0 {
		no, why := 0, map[string]int{}
		for _, r := range slices.Concat(backs, atOnce) {
			if r.useless != nil {
				no++
				why[numbers.ReplaceAllString(r.useless.Error(), "N")]++
			}
		}
		n := len(backs) + len(atOnce)
		fmt.Printf("The old program was given %d states after a cut, and could go on from %d of them.\n", n, n-no)
		if verbose {
			for w, n := range why {
				fmt.Printf("  %d: %s\n", n, w)
			}
		}
		byTask(os.Stdout, "After a cut the old program was used ten minutes later, and the power went again; then this one had it (it may refuse)", backs, false)
		byTask(os.Stdout, "The same, but the old program was used at once (this doesn't count)", atOnce, false)
	}
	byCut(os.Stdout, mine)
	if len(rs) > 0 && rs[0].encrypted {
		byBroken(os.Stdout, mine, false)
		byBroken(os.Stdout, mine, true)
	}
	over = bySyncs(os.Stdout, mine, olds)
	badOnes(slices.Concat(mine, backs), verbose)
	badOnes(atOnce, verbose)
	return over
}

func fail(code int, format string, args ...any) {
	fmt.Fprintf(os.Stderr, "torn: "+format+"\n", args...)
	os.Exit(code)
}

// memory is what the machine has, in bytes.
func memory() int64 {
	var i unix.Sysinfo_t
	if err := unix.Sysinfo(&i); err != nil {
		return 4 << 30
	}
	return int64(i.Totalram) * int64(i.Unit)
}

func yes(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// chosen is the tasks of a run.
func chosen(full bool, pattern string) (ts []task) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		fail(2, "%v", err)
	}
	for _, w := range workloads {
		sets := w.quick
		if full {
			sets = w.sets()
		}
		for _, s := range sets {
			if t := (task{w, s}); re.MatchString(t.String()) {
				ts = append(ts, t)
			}
		}
	}
	if len(ts) == 0 {
		fail(2, "no task matches %q", pattern)
	}
	return ts
}

func total(rs []*result) (t tally) {
	for _, r := range rs {
		t.plus(r.tally())
	}
	return t
}

// meets says in what way the results aren't what was expected. faults is what
// went wrong without any cut, over how many kinds of steps made more syncs than
// promised.
func meets(want string, rs []*result, faults []string, over int) string {
	var large, small tally
	for _, r := range rs {
		t := r.tally()
		switch r.w {
		case goBack:
			t.refused = 0 // the old one's writes were never protected
		case goBackAtOnce:
			continue // see there
		}
		if n := t.wrong + t.broken - t.stuck; want == "today" && r.w.today != "" && n > 0 {
			fmt.Printf("%v: %d states are wrong or broken. This is known of the programs up to now: %s.\n", r.task, n, r.w.today)
			t.wrong, t.broken = t.stuck, 0
		}
		if r.set.Page < plainBlock {
			if r.w.known != "" {
				if t.broken > 0 {
					fmt.Printf("%v: %d states are broken. This is known: %s.\n", r.task, t.broken, r.w.known)
				}
				t.broken = 0
			}
			small.plus(t)
		} else {
			large.plus(t)
		}
	}
	var why []string
	say := func(bad bool, format string, args ...any) {
		if bad {
			why = append(why, fmt.Sprintf(format, args...))
		}
	}
	n := large.wrong + small.wrong + large.broken + small.broken
	switch want {
	case "safe":
		say(n > 0, "%d states are wrong or broken", n)
		say(large.refused > 0, "%d states with pages of 4,096 bytes and more are refused", large.refused)
		say(len(faults) > 0, "files are lost without any cut")
		say(over > 0, "%d kinds of steps make more syncs than promised (NO in the table of syncs)", over)
	case "today":
		say(n > 0, "%d states are wrong or broken", n)
		say(large.refused+small.refused == 0, "no state is refused: either this program is a safe one (-expect safe) or this judge is blind")
	case "wrong":
		say(n == 0, "no state is wrong or broken: this judge doesn't see what it is for")
	default:
		return "-expect is safe, today, wrong or auto"
	}
	say(large.told+small.told == 0, "no state is right")
	if n := large.stuck + small.stuck; n > 0 {
		say(true, "%d of them had no answer in %v: either the program hangs, and what the program said tells where, or this machine had far too much to do", n, patience)
	}
	return strings.Join(why, "; ")
}

// badOnes lists the bad states by what is bad about them, the first of each.
// Those without an answer come first, for they say the most.
func badOnes(rs []*result, all bool) {
	type kind struct{ kind, where, broken, text string }
	type group struct {
		k     kind
		n     int
		first *outcome
		task  task
	}
	groups := map[kind]*group{}
	for _, r := range rs {
		for i := range r.outs {
			o := &r.outs[i]
			if o.v.kind == right {
				continue
			}
			small := ""
			if r.set.Page < plainBlock {
				small = "small pages: "
			}
			k := kind{o.v.kind, o.v.where, small + o.broken, numbers.ReplaceAllString(o.v.text, "N")}
			if groups[k] == nil {
				groups[k] = &group{k: k, first: o, task: r.task}
			}
			groups[k].n++
			if groups[k].first.kept == "" && o.kept != "" {
				groups[k].first, groups[k].task = o, r.task
			}
		}
	}
	var gs []*group
	for _, g := range groups {
		gs = append(gs, g)
	}
	slices.SortFunc(gs, func(a, b *group) int {
		if a.k.kind != b.k.kind {
			return -strings.Compare(a.k.kind, b.k.kind) // the wrong ones first
		}
		return b.n - a.n
	})
	most := 12
	if all {
		most = len(gs)
	}
	for i, g := range gs {
		if i == most {
			fmt.Printf("and %d more kinds (-v shows them)\n", len(gs)-i)
			break
		}
		fmt.Printf("%d %s\n  can't be read: %s\n  the first: %v, %s\n", g.n, g.first.v, g.first.broken, g.task, g.first.how)
		if g.first.kept != "" {
			fmt.Printf("  again: -state %s\n", quote(g.first.kept))
		}
		if g.first.v.kind == stuck {
			ls := strings.Split(g.first.v.said, "\n")
			fmt.Printf("  what the program and SQLite were doing (the first lines; -keep has all):\n%s\n", indent(strings.Join(ls[:min(len(ls), 150)], "\n")))
		}
	}
	if len(gs) > 0 {
		fmt.Println()
	}
}

var numbers = regexp.MustCompile(`[0-9a-f]*[0-9][0-9a-f]*`)

// printCalls shows a recording.
func printCalls(o *options, t task, dir string) error {
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	r, err := record(o.prog, o.kind, t.w, t.set, dir, nil)
	if err != nil {
		return err
	}
	roles := r.rolesOf()
	fmt.Println(t)
	k := 0
	for i := range r.ops {
		for ; k < len(r.stmts) && r.stmts[k].begin <= i; k++ {
			fmt.Printf("  %s\n", r.stmts[k].what)
		}
		c := &r.ops[i]
		s := fmt.Sprintf("%6d %v of %s", i, c.kind, roles[c.file].name)
		switch c.kind {
		case opWrite:
			s += fmt.Sprintf(": %d bytes at %d", len(c.data), c.off)
		case opAlloc:
			s += fmt.Sprintf(": %d bytes at %d", c.size, c.off)
		case opSetSize:
			s += fmt.Sprintf(": %d", c.size)
		}
		fmt.Println(s)
	}
	return nil
}
