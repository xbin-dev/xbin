package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// A local run (`make integration` without SHARD; docs/maintenance.md →
// "Integration shards"):
//
//  1. builds every suite's test binary once (go test -c, all at once) and
//     the helpers the suites run — xbind, bx, xbin-vmagent, the fakes —
//     once, into a directory the tests find through XBIN_TEST_PREBUILT
//     (test/prebuilt) instead of building their own;
//  2. groups the tests into processes (sched.go) and runs them longest
//     first, as many at once as there are tokens: the machine's CPUs,
//     shared with every other local run through the pool (pool.go), a
//     process holding its suite's cpu of them, its mem within the RAM
//     that was available at the start;
//  3. pins the alone tests (the latency budgets) to CPU blocks of their own
//     and every other process off the blocks held, so the rest's load is
//     not in their samples — or, on a machine too small to spare the
//     CPUs, runs them after everything else, by themselves;
//  4. checks every test it planned reported a result, keeps the logs of
//     the processes that failed, and prints what failed in lines to grep
//     for (`build failed`, `^FAIL`, `--- FAIL`, `panic:`), exiting non-zero.
//
// JOBS caps the tokens this run holds at once (the pool still bounds the
// machine); CHANGED=<rev> runs only the suites the changes since rev can
// affect (affected.go).

// prebuilt are the helpers a run builds once (test/prebuilt reads them):
// name → package, static where the tests build them static.
var prebuilt = []struct {
	name, pkg string
	static    bool
}{
	{"xbind", "./cmd/xbind", true},
	{"bx", "./cmd/bx", true},
	{"xbin-vmagent", "./cmd/xbin-vmagent", true},
	{"fakeacp", "./hack/fakeacp", true},
	{"fakeopenai", "./hack/fakeopenai", false},
	{"fakeiroh", "./hack/fakeiroh", true},
}

// the results a test binary's -test.v output gives for a top-level test
var (
	topResult = regexp.MustCompile(`^--- (PASS|FAIL|SKIP): (\S+) \(([0-9.]+)s\)`)
	panicLine = regexp.MustCompile(`^panic: `)
)

type itemResult struct {
	it       *item
	log      string
	elapsed  time.Duration
	cpu      time.Duration // user+sys of the process and what it waited for
	err      error
	results  map[string]string  // test → PASS, FAIL, SKIP
	secs     map[string]float64 // test → its own reported time
	missing  []string           // planned, never reported
	extra    []string           // reported, never planned
	panicked bool
	buildErr string // the suite's binary didn't build
	noRoom   bool   // it ran out of scratch: ENOSPC or EDQUOT in its log
	tmp      string // its scratch tree, while kept
	leftover string // what of a passed process's tree couldn't be removed
}

func (r *itemResult) failed() bool {
	if r.err != nil || r.buildErr != "" || r.panicked || len(r.missing) > 0 || len(r.extra) > 0 {
		return true
	}
	for _, v := range r.results {
		if v == "FAIL" {
			return true
		}
	}
	return false
}

// machine is what a local run may use.
type machine struct {
	allowed  []int // the CPUs this process may run on
	memAvail int   // MiB available at the start
	memTotal int
}

func probeMachine() machine {
	var m machine
	var set unix.CPUSet
	if unix.SchedGetaffinity(0, &set) == nil {
		for c := 0; c < len(set)*64; c++ {
			if set.IsSet(c) {
				m.allowed = append(m.allowed, c)
			}
		}
	}
	if len(m.allowed) == 0 {
		for c := 0; c < runtime.NumCPU(); c++ {
			m.allowed = append(m.allowed, c)
		}
	}
	if b, err := os.ReadFile("/proc/meminfo"); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			f := strings.Fields(l)
			if len(f) < 2 {
				continue
			}
			kb, _ := strconv.Atoi(f[1])
			switch f[0] {
			case "MemAvailable:":
				m.memAvail = kb / 1024
			case "MemTotal:":
				m.memTotal = kb / 1024
			}
		}
	}
	return m
}

func runLocal(root string, p *plan, tm timings, f shardFlags) error {
	start := time.Now()
	m := probeMachine()
	lists, err := listSuites(root, p)
	if err != nil {
		return err
	}
	if f.changed != "" {
		keep, why, err := affectedSuites(root, p, f.changed)
		if err != nil {
			return err
		}
		for _, s := range p.Suites {
			if !keep[s.Name] {
				delete(lists, s.Name)
			}
		}
		fmt.Printf("make integration CHANGED=%s: %s\n", f.changed, why)
	}

	if f.only != "" {
		re, err := regexp.Compile(f.only)
		if err != nil {
			return fmt.Errorf("-only: %w", err)
		}
		for s, names := range lists {
			var keep []string
			for _, n := range names {
				if re.MatchString(s + "/" + n) {
					keep = append(keep, n)
				}
			}
			if len(keep) == 0 {
				delete(lists, s)
			} else {
				lists[s] = keep
			}
		}
	}
	slots := len(m.allowed)
	if f.jobs > 0 {
		slots = f.jobs
	}
	pinAlone := p.Local.AloneCPUs > 0 && len(m.allowed) >= max(p.Local.AloneMinCPUs, 1) && f.jobs == 0
	w := floor(tm["local"])
	for k, v := range loadTimingCache() {
		w[k] = max(v, 0.05)
	}
	items := localItems(p, lists, w, slots)
	if err := checkItems(p, lists, items); err != nil {
		return err
	}
	nAlone := 0
	for _, it := range items {
		if it.alone {
			nAlone++
		}
	}
	var blocks [][]int
	if pinAlone {
		blocks = aloneBlocks(m.allowed, p.Local.AloneCPUs, nAlone)
		if len(blocks) == 0 {
			pinAlone = false
		}
	}
	pl, err := openPool(poolDir(), len(m.allowed), p.Local.MaxProcs, blocks)
	if err != nil {
		return err
	}
	defer pl.close()

	// the scratch: picked for room, checked, then every process's tree in it
	var needMiB, needInodes int64
	for i, it := range items {
		if i == slots {
			break
		}
		needMiB += int64(it.suite.tmpMiB())
		needInodes += int64(it.suite.tmpInodes())
	}
	override := f.scratch
	if override == "" {
		override = os.Getenv("XBIN_TEST_SCRATCH")
	}
	scratch, sroom, why, err := pickScratch(override, needMiB, needInodes)
	if err != nil {
		return fmt.Errorf("scratch: %w", err)
	}
	fmt.Printf("  scratch %s — %s\n    %s\n", scratch, why, sroom)
	if sroom.freeMiB < needMiB || sroom.freeInodes < needInodes {
		fmt.Printf("    short of room for %d processes at once (%d GiB and %d inodes declared): the run will hold processes back until there is (SCRATCH=<dir> elsewhere; hack/dev-setup.sh --check)\n",
			min(len(items), slots), needMiB>>10, needInodes)
	}
	run, err := shortDir(scratch)
	if err != nil {
		return err
	}
	if n := len(run) + 4; n > maxScratchPath {
		fmt.Printf("    a process's TMPDIR is %d bytes long here (over %d): a test that binds a unix socket in its TempDir can pass the kernel's 108; pick a shorter SCRATCH\n", n, maxScratchPath)
	}
	logs, keep := f.logs, f.logs != ""
	if keep {
		if err := os.MkdirAll(logs, 0o755); err != nil {
			return err
		}
	} else {
		logs = filepath.Join(run, "logs")
		if err := os.Mkdir(logs, 0o755); err != nil {
			return err
		}
	}
	tests := 0
	for _, it := range items {
		tests += len(it.tests)
	}
	fmt.Printf("make integration: %d tests of %d suites in %d processes; %d CPUs (%d tokens for this run), %d GiB available; logs in %s\n",
		tests, len(lists), len(items), len(m.allowed), slots, m.memAvail/1024, logs)

	// 1. the binaries
	bstart := time.Now()
	bins, helpers, buildErrs, err := buildAll(root, p, lists, run)
	if err != nil {
		return err
	}
	fmt.Printf("  built %d test binaries and %d helpers in %.1fs\n", len(bins), len(prebuilt), time.Since(bstart).Seconds())

	// 2. the processes
	var (
		mu      sync.Mutex
		results []*itemResult
		done    = make(chan *itemResult, len(items))
	)
	// what a process may take besides tokens: RAM, and its share of
	// TMPDIR's filesystem (space and inodes: a tmpfs /tmp has a million;
	// the logs and binaries live there too). Each is budgeted from what was
	// free at the start, by the suites' declared peaks, and checked live
	// before a start (other users fill them too).
	liveRoom := func() room { r, _ := probeRoom(scratch); return r }
	budgets := []*budget{
		{name: "RAM (MiB)", free: m.memAvail, reserve: max(4096, m.memTotal/20)},
		{name: "scratch space (MiB)", free: int(sroom.freeMiB), reserve: int(max(4096, sroom.totalMiB/50)), live: func() int { return int(liveRoom().freeMiB) }},
		{name: "scratch inodes", free: int(min(sroom.freeInodes, 1<<40)), reserve: int(min(max(50_000, sroom.totalInodes/50), 1<<30)), live: func() int { return int(min(liveRoom().freeInodes, 1<<40)) }},
	}
	needs := func(it *item) []int { return []int{it.suite.mem(), it.suite.tmpMiB(), it.suite.tmpInodes()} }
	type runningItem struct {
		it    *item
		toks  tokens // its CPU tokens and its process slot
		cpu   int    // how many of them are CPU tokens
		block *os.File
		need  []int
	}
	pending := append([]*item(nil), items...)
	var deferred []*item // alone, when they can't be pinned: after the rest
	if !pinAlone {
		var rest []*item
		for _, it := range pending {
			if it.alone {
				deferred = append(deferred, it)
			} else {
				rest = append(rest, it)
			}
		}
		pending = rest
	}
	running := map[*item]*runningItem{}
	used, peakRunning := 0, 0
	var starved time.Time // since when nothing could start for a budget, nothing of ours running
	lastProgress := time.Now()
	allCPUs := m.allowed
	launch := func(it *item, r *runningItem, cpus []int) {
		running[it] = r
		peakRunning = max(peakRunning, len(running))
		used += r.cpu
		for i, b := range budgets {
			b.used += r.need[i]
		}
		go func() {
			res := runItem(root, it, bins, buildErrs, helpers, logs, run, f.execWrap, cpus)
			done <- res
		}()
	}
	finish := func(res *itemResult) {
		r := running[res.it]
		delete(running, res.it)
		used -= r.cpu
		for i, b := range budgets {
			b.used -= r.need[i]
		}
		r.toks.release()
		if r.block != nil {
			_ = r.block.Close()
		}
		mu.Lock()
		results = append(results, res)
		mu.Unlock()
		if res.failed() {
			fmt.Printf("  FAIL %s (%.0fs) — %s\n", res.it, res.elapsed.Seconds(), res.log)
		}
	}
	phase := func(queue []*item, capTokens int) {
		for len(queue) > 0 || len(running) > 0 {
			nRuns, othersWant := pl.runs()
			share, procShare := capTokens, len(queue)+len(running)
			if nRuns > 1 && othersWant { // an equal share each while another run waits
				share = min(capTokens, max(1, pl.size/nRuns))
				if pl.procs > 0 {
					procShare = max(1, pl.procs/nRuns)
				}
			}
			wanted := false
			var next []*item
			full := false
			for _, b := range budgets {
				b.refresh()
			}
			short := ""
			// the alone tests' quiet: they start once every other process of
			// this run has started and at most alone_quiet of them (and of
			// the other runs') still run; while one runs anywhere — a block
			// is held — no run starts more than alone_quiet others
			others, aloneRunning, aloneQueued := 0, 0, 0
			for it := range running {
				if it.alone {
					aloneRunning++
				} else {
					others++
				}
			}
			for _, it := range queue {
				if it.alone {
					aloneQueued++
				}
			}
			quiet := max(p.Local.AloneQuiet, 1)
			blocksHeld := pinAlone && len(pl.heldCPUs()) > 0
			othersElsewhere := 0
			if pinAlone && aloneQueued > 0 {
				othersElsewhere = max(0, pl.procsHeld()-len(running))
			}
			for _, it := range queue {
				need := min(it.suite.cpu(), capTokens)
				if it.alone && pinAlone {
					need = min(p.Local.AloneCPUs, capTokens)
					if len(queue) > aloneQueued || others+othersElsewhere > quiet {
						next = append(next, it)
						continue
					}
				} else if pinAlone && (aloneRunning > 0 || blocksHeld) && others >= quiet {
					next = append(next, it)
					continue
				}
				nd := needs(it)
				if why := fits(budgets, nd); why != "" && (len(running) > 0 || time.Since(starved) < time.Minute) {
					// over a budget: wait for our own processes to end; with
					// none running, a minute for others' to — then start it
					// anyway, and its failure will say what ran out
					if len(running) == 0 && starved.IsZero() {
						starved = time.Now()
					}
					short = why
					next = append(next, it)
					continue
				}
				if full || used+need > share || len(running) >= procShare {
					next = append(next, it)
					wanted = true
					continue
				}
				var cpus []int
				var block *os.File
				if it.alone && pinAlone {
					cpus, block = pl.takeBlock()
					if block == nil {
						next = append(next, it)
						wanted = true
						continue
					}
				}
				toks := pl.take(need)
				if toks == nil {
					if block != nil {
						_ = block.Close()
					}
					next = append(next, it)
					wanted, full = true, true
					continue
				}
				if cpus == nil && pinAlone {
					heldCPUs := pl.heldCPUs()
					for _, c := range allCPUs {
						if !heldCPUs[c] {
							cpus = append(cpus, c)
						}
					}
				}
				starved = time.Time{}
				launch(it, &runningItem{it: it, toks: toks, cpu: need, block: block, need: nd}, cpus)
				if it.alone {
					aloneRunning++
				} else {
					others++
				}
			}
			if short != "" && len(running) == 0 {
				fmt.Printf("  waiting: %s\n", short)
			}
			queue = next
			pl.setWant(wanted)
			if len(running) == 0 && len(queue) > 0 {
				// nothing of ours runs and nothing could start: the pool
				// is full of other runs' work; wait for it
				time.Sleep(200 * time.Millisecond)
				continue
			}
			select {
			case res := <-done:
				finish(res)
			case <-time.After(200 * time.Millisecond):
			}
			if time.Since(lastProgress) > 15*time.Second {
				lastProgress = time.Now()
				mu.Lock()
				nf := 0
				for _, r := range results {
					if r.failed() {
						nf++
					}
				}
				fmt.Printf("  [%4.0fs] %d/%d processes done, %d running (%d tokens), %d failed\n",
					time.Since(start).Seconds(), len(results), len(items), len(running), used, nf)
				mu.Unlock()
			}
		}
	}
	phase(pending, slots)
	if len(deferred) > 0 {
		why := fmt.Sprintf("this machine's %d CPUs can't spare them CPUs of their own", len(m.allowed))
		if f.jobs > 0 {
			why = "JOBS is set: the run doesn't pin"
		}
		fmt.Printf("  then %d tests by themselves (the plan's alone: latency budgets; %s)\n", len(deferred), why)
		for _, it := range deferred {
			phase([]*item{it}, slots)
		}
	}
	pl.setWant(false)

	// 3. the summary
	if b := budgets[1]; b.low > 0 {
		fmt.Printf("  scratch at its fullest: %d MiB and %d inodes more in use than at the start, with up to %d processes running (everyone's use of %s)\n",
			b.free-b.low, budgets[2].free-budgets[2].low, peakRunning, scratch)
	}
	return summarize(results, items, start, run, logs, keep, scratch)
}

// listLocal prints the processes a local run on this machine would start,
// in their order, with their command lines.
func listLocal(root string, p *plan, tm timings, f shardFlags) error {
	m := probeMachine()
	lists, err := listSuites(root, p)
	if err != nil {
		return err
	}
	if f.changed != "" {
		keep, why, err := affectedSuites(root, p, f.changed)
		if err != nil {
			return err
		}
		for _, s := range p.Suites {
			if !keep[s.Name] {
				delete(lists, s.Name)
			}
		}
		fmt.Printf("# CHANGED=%s: %s\n", f.changed, why)
	}
	slots := len(m.allowed)
	if f.jobs > 0 {
		slots = f.jobs
	}
	w := floor(tm["local"])
	for k, v := range loadTimingCache() {
		w[k] = max(v, 0.05)
	}
	items := localItems(p, lists, w, slots)
	if err := checkItems(p, lists, items); err != nil {
		return err
	}
	total := 0.0
	for _, it := range items {
		total += it.cost
	}
	fmt.Printf("# a local run on %d tokens: %d processes, ~%.0fs of process time (chunks of ~%.0fs)\n", slots, len(items), total, chunkSeconds(total, slots))
	for _, it := range items {
		pin := ""
		if it.alone {
			pin = " (alone: CPUs of its own)"
		}
		fmt.Printf("%5.0fs %s%s: (cd %s && %s%s.test %s)\n", it.cost, it.suite.Name, pin, it.suite.Pkg, strings.Join(append(append([]string{}, it.suite.Env...), ""), " "),
			filepath.Base(strings.TrimSuffix(it.suite.Pkg, "/")), strings.Join(itemArgs(it), " "))
	}
	return nil
}

// budget is one resource the processes share besides tokens: what was
// free at the start (less a reserve) and what the running ones declared;
// live, when set, says what is free now.
type budget struct {
	name                string
	free, reserve, used int
	live                func() int
	now                 int // live's last answer
	low                 int // live's lowest answer: the run's peak (everyone's, on a shared filesystem)
}

func (b *budget) refresh() {
	if b.live != nil {
		b.now = b.live()
		if b.low == 0 || b.now < b.low {
			b.low = b.now
		}
	}
}

// fits says why need doesn't fit the budgets ("" when it does).
func fits(budgets []*budget, need []int) string {
	for i, b := range budgets {
		if b.used+need[i] > b.free-b.reserve {
			return fmt.Sprintf("%s: %d declared by running processes + %d > %d free at the start - %d reserved", b.name, b.used, need[i], b.free, b.reserve)
		}
		if b.live != nil && b.now-need[i] < b.reserve {
			return fmt.Sprintf("%s: %d free now, %d needed, %d reserved", b.name, b.now, need[i], b.reserve)
		}
	}
	return ""
}

// buildAll builds every suite package's test binary and the helpers, all at
// once. A test binary that doesn't build fails its suite's processes (its
// error, by package); a helper that doesn't build fails the run.
func buildAll(root string, p *plan, lists map[string][]string, run string) (bins map[string]string, helpers string, buildErrs map[string]string, err error) {
	bins, buildErrs = map[string]string{}, map[string]string{}
	binDir, helpers := filepath.Join(run, "bin"), filepath.Join(run, "prebuilt")
	for _, d := range []string{binDir, helpers} {
		if err := os.Mkdir(d, 0o755); err != nil {
			return nil, "", nil, err
		}
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	var helperErrs []string
	pkgs := map[string]bool{}
	for _, s := range p.Suites {
		if len(lists[s.Name]) > 0 {
			pkgs[s.Pkg] = true
		}
	}
	for pkg := range pkgs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out := filepath.Join(binDir, strings.ReplaceAll(strings.Trim(pkg, "./"), "/", "_")+".test")
			cmd := exec.Command("go", "test", "-c", "-tags=integration", "-o", out, pkg)
			cmd.Dir, cmd.Env = root, append(os.Environ(), "GOTMPDIR="+run)
			b, err := cmd.CombinedOutput()
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				buildErrs[pkg] = fmt.Sprintf("%v\n%s", err, b)
				return
			}
			if _, err := os.Stat(out); err != nil { // a package without tests for this tag: nothing written
				buildErrs[pkg] = "go test -c wrote no test binary (no tests?)"
				return
			}
			bins[pkg] = out
		}()
	}
	for _, h := range prebuilt {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cmd := exec.Command("go", "build", "-o", filepath.Join(helpers, h.name), h.pkg)
			cmd.Dir = root
			cmd.Env = append(os.Environ(), "GOTMPDIR="+run)
			if h.static {
				cmd.Env = append(cmd.Env, "CGO_ENABLED=0")
			}
			if b, err := cmd.CombinedOutput(); err != nil {
				mu.Lock()
				helperErrs = append(helperErrs, fmt.Sprintf("build failed: helper %s (%s): %v\n%s", h.name, h.pkg, err, b))
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	for pkg, e := range buildErrs {
		fmt.Printf("build failed: %s: %s\n", pkg, strings.TrimSpace(e))
	}
	if len(helperErrs) > 0 {
		sort.Strings(helperErrs)
		return nil, "", nil, errors.New(strings.Join(helperErrs, "\n"))
	}
	return bins, helpers, buildErrs, nil
}

// itemArgs is the test binary's command line for it (after the binary).
func itemArgs(it *item) []string {
	timeout := it.suite.Timeout
	if timeout == "" {
		timeout = "10m" // go test's default
	}
	quoted := make([]string, len(it.tests))
	for i, t := range it.tests {
		quoted[i] = regexp.QuoteMeta(t)
	}
	args := []string{"-test.paniconexit0", "-test.v=true", "-test.count=1", "-test.timeout=" + timeout,
		"-test.run=^(" + strings.Join(quoted, "|") + ")$"}
	if it.suite.Skip != "" {
		args = append(args, "-test.skip="+it.suite.Skip)
	}
	return args
}

// runItem runs one test process into a log of its own and reads what its
// tests reported.
func runItem(root string, it *item, bins, buildErrs map[string]string, helpers, logs, run, execWrap string, cpus []int) *itemResult {
	name := fmt.Sprintf("%s.%03d.log", it.suite.Name, it.id)
	res := &itemResult{it: it, log: filepath.Join(logs, name), results: map[string]string{}, secs: map[string]float64{}}
	lf, err := os.Create(res.log)
	if err != nil {
		res.err = err
		return res
	}
	defer lf.Close()
	bin, ok := bins[it.suite.Pkg]
	if !ok {
		res.buildErr = buildErrs[it.suite.Pkg]
		if res.buildErr == "" {
			res.buildErr = "no test binary"
		}
		fmt.Fprintf(lf, "build failed: %s: %s\n", it.suite.Pkg, res.buildErr)
		res.missing = it.tests
		return res
	}
	var argv []string
	if len(cpus) > 0 {
		self, err := os.Executable()
		if err != nil {
			res.err = err
			return res
		}
		argv = append(argv, self, pinArg, cpuList(cpus))
	}
	if it.suite.Delegated && execWrap != "" {
		argv = append(argv, strings.Fields(execWrap)...)
	}
	argv = append(argv, bin)
	argv = append(argv, itemArgs(it)...)
	dir := filepath.Join(root, filepath.FromSlash(it.suite.Pkg))
	// its own scratch tree: TMPDIR, and GOTMPDIR (go test's TempDir and go
	// build's work dirs) — removed once it passed, kept when it failed
	res.tmp = filepath.Join(run, strconv.FormatInt(int64(it.id), 36))
	if err := os.Mkdir(res.tmp, 0o700); err != nil {
		res.err = err
		return res
	}
	env := append(os.Environ(), "PWD="+dir, "XBIN_TEST_PREBUILT="+helpers, "TMPDIR="+res.tmp, "GOTMPDIR="+res.tmp)
	env = append(env, it.suite.Env...)
	q := make([]string, 0, len(argv))
	for _, a := range argv {
		if strings.ContainsAny(a, " |()[]^$*?\\'\"") {
			a = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
		q = append(q, a)
	}
	fmt.Fprintf(lf, "=== testshard: suite %s (%d tests, ~%.0fs): (cd %s && %s %s)\n", it.suite.Name, len(it.tests), it.cost,
		it.suite.Pkg, strings.Join(it.suite.Env, " "), strings.Join(q, " "))
	// the binary's own timeout, then go test's grace on top: a hung
	// process is killed (SIGQUIT first, for its goroutines' stacks)
	limit := 10 * time.Minute
	if d, err := time.ParseDuration(it.suite.Timeout); err == nil {
		limit = d
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit+time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGQUIT) }
	cmd.WaitDelay = 10 * time.Second
	cmd.Dir, cmd.Env = dir, env
	cmd.Stdout, cmd.Stderr = lf, lf
	t0 := time.Now()
	res.err = cmd.Run()
	res.elapsed = time.Since(t0)
	if ps := cmd.ProcessState; ps != nil {
		res.cpu = ps.UserTime() + ps.SystemTime()
	}
	if ctx.Err() != nil {
		res.err = fmt.Errorf("killed after %s: past its -test.timeout (%s) and a minute's grace", res.elapsed.Round(time.Second), limit)
	}
	verdict := "ok"
	if res.err != nil {
		verdict = "FAIL (" + res.err.Error() + ")"
	}
	fmt.Fprintf(lf, "=== testshard: suite %s: %s in %.0fs\n", it.suite.Name, verdict, res.elapsed.Seconds())
	_ = lf.Sync()
	readItemLog(res)
	if !res.failed() {
		if err := removeTree(res.tmp); err != nil {
			res.leftover = fmt.Sprintf("%s: %v", res.tmp, err)
		} else {
			res.tmp = ""
		}
	}
	return res
}

// readItemLog reads the top-level results and panics out of res's log.
func readItemLog(res *itemResult) {
	f, err := os.Open(res.log)
	if err != nil {
		res.err = errors.Join(res.err, err)
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<26)
	for sc.Scan() {
		l := sc.Text()
		if m := topResult.FindStringSubmatch(l); m != nil {
			res.results[m[2]] = m[1]
			if v, err := strconv.ParseFloat(m[3], 64); err == nil {
				res.secs[m[2]] = v
			}
		} else if panicLine.MatchString(l) {
			res.panicked = true
		}
		if !res.noRoom && ranOutOfRoom(l) {
			res.noRoom = true
		}
	}
	planned := map[string]bool{}
	for _, t := range res.it.tests {
		planned[t] = true
		if _, ok := res.results[t]; !ok {
			res.missing = append(res.missing, t)
		}
	}
	for t := range res.results {
		if !planned[t] {
			res.extra = append(res.extra, t)
		}
	}
	sort.Strings(res.extra)
}

// summarize prints the run's outcome and the failures' details, records
// the times this machine measured, and removes the run's directory (the
// logs too when green and not asked to keep them; a failed process's
// scratch tree stays, named).
func summarize(results []*itemResult, items []*item, start time.Time, run, logs string, keep bool, scratch string) error {
	sort.Slice(results, func(i, j int) bool { return results[i].it.id < results[j].it.id })
	var failedItems, noRoom []*itemResult
	var leftovers []string
	measured := map[string]float64{}
	type agg struct {
		procs, tests int
		wall, cpu    time.Duration
	}
	bySuite := map[string]*agg{}
	var order []string
	var longest *itemResult
	totalCPU := time.Duration(0)
	counts := map[string]int{}
	for _, r := range results {
		a := bySuite[r.it.suite.Name]
		if a == nil {
			a = &agg{}
			bySuite[r.it.suite.Name] = a
			order = append(order, r.it.suite.Name)
		}
		a.procs++
		a.tests += len(r.it.tests)
		a.wall += r.elapsed
		a.cpu += r.cpu
		totalCPU += r.cpu
		if longest == nil || r.elapsed > longest.elapsed {
			longest = r
		}
		for t, v := range r.results {
			counts[v]++
			if s, ok := r.secs[t]; ok && v == "PASS" && !r.noRoom { // a failure's time says little of the next run's
				if len(r.it.tests) == 1 {
					// a test whose subtests are parallel reports 0.00s: its
					// process's time is the one to plan by
					s = max(s, r.elapsed.Seconds()-r.it.suite.startup())
				}
				measured[r.it.suite.Name+"/"+t] = s
			}
		}
		if r.failed() {
			failedItems = append(failedItems, r)
			if r.noRoom {
				noRoom = append(noRoom, r)
			}
		}
		if r.leftover != "" {
			leftovers = append(leftovers, r.leftover)
		}
	}
	saveTimingCache(measured)
	wall := time.Since(start)
	fmt.Printf("  %-18s %6s %6s %9s %9s %6s\n", "suite", "procs", "tests", "proc-s", "cpu-s", "cores")
	sort.Strings(order)
	for _, s := range order {
		a := bySuite[s]
		fmt.Printf("  %-18s %6d %6d %9.0f %9.0f %6.1f\n", s, a.procs, a.tests, a.wall.Seconds(), a.cpu.Seconds(), a.cpu.Seconds()/max(a.wall.Seconds(), 0.001))
	}
	if longest != nil {
		fmt.Printf("  the longest process: %s, %.0fs\n", longest.it, longest.elapsed.Seconds())
	}
	fmt.Printf("  %d passed, %d skipped, %d failed; %.0f CPU-seconds in the test processes (%.1f cores on average)\n",
		counts["PASS"], counts["SKIP"], counts["FAIL"], totalCPU.Seconds(), totalCPU.Seconds()/wall.Seconds())
	for _, l := range leftovers {
		fmt.Printf("  left in scratch by a process that passed: %s\n", l)
	}
	if len(results) != len(items) {
		failedItems = append(failedItems, &itemResult{it: &item{suite: &suite{Name: "testshard"}}, err: fmt.Errorf("%d of %d processes reported", len(results), len(items))})
	}
	cleanRun := func() {
		removeAll(filepath.Join(run, "bin"))
		removeAll(filepath.Join(run, "prebuilt"))
	}
	if len(failedItems) == 0 {
		fmt.Printf("make integration: green in %.0fs\n", wall.Seconds())
		cleanRun()
		if !keep {
			removeAll(filepath.Join(run, "logs"))
		}
		_ = os.Remove(run) // empty unless a tree was left: then it stays, named above
		return nil
	}
	if len(noRoom) > 0 {
		// first: these failures say the scratch was full, not that a test is broken
		fmt.Printf("\nSCRATCH FULL: %d of the %d failed processes ran out of room in %s (no space left on device / disk quota exceeded) — free room there or set SCRATCH=<dir>; their results say nothing about the tests:\n",
			len(noRoom), len(failedItems), scratch)
		for _, r := range noRoom {
			fmt.Printf("  %s — %s\n", r.it, r.log)
		}
	}
	for _, r := range failedItems {
		fmt.Printf("\n===== %s (%s): failures and tail\n", r.it, r.log)
		switch {
		case r.buildErr != "":
			fmt.Printf("build failed: %s: %s\n", r.it.suite.Pkg, strings.TrimSpace(r.buildErr))
		case r.log != "":
			printFailures(r.log)
		default:
			fmt.Println(r.err)
		}
		for _, t := range r.missing {
			fmt.Printf("--- FAIL: %s (never reported a result: the process ended first, or its -run filter missed it)\n", t)
		}
		for _, t := range r.extra {
			fmt.Printf("--- FAIL: %s (ran, but this process wasn't given it)\n", t)
		}
		if r.tmp != "" {
			fmt.Printf("its scratch tree, kept: %s\n", r.tmp)
		}
	}
	fmt.Println()
	for _, r := range failedItems {
		bad := 0
		tag := ""
		if r.noRoom {
			tag = " (scratch full)"
		}
		for _, t := range r.it.tests {
			if r.results[t] == "FAIL" || slicesContains(r.missing, t) {
				fmt.Printf("FAIL %s/%s%s — %s\n", r.it.suite.Name, t, tag, r.log)
				bad++
			}
		}
		if bad == 0 {
			fmt.Printf("FAIL %s%s — %v — %s\n", r.it, tag, r.err, r.log)
		}
	}
	cleanRun()
	what := ""
	if len(noRoom) > 0 {
		what = fmt.Sprintf(", %d of them out of scratch", len(noRoom))
	}
	return fmt.Errorf("failed after %.0fs: %d of %d processes%s (logs in %s)", wall.Seconds(), len(failedItems), len(items), what, logs)
}

func slicesContains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func removeAll(dir string) {
	if dir == "" || dir == "/" {
		return
	}
	_ = removeTree(dir)
}

// The times a local run measured, by key, in the user's cache: the next
// run on this machine balances by them (over the committed local profile),
// so a test added since the profile's refresh is planned at its own time.
func timingCachePath() string {
	d, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "xbin-testshard", "local-timings.json")
}

func loadTimingCache() map[string]float64 {
	out := map[string]float64{}
	p := timingCachePath()
	if p == "" {
		return out
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return out
	}
	_ = json.Unmarshal(b, &out)
	return out
}

func saveTimingCache(measured map[string]float64) {
	p := timingCachePath()
	if p == "" || len(measured) == 0 {
		return
	}
	all := loadTimingCache()
	for k, v := range measured {
		all[k] = v
	}
	b, err := json.MarshalIndent(all, "", " ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return
	}
	tmp := p + ".tmp" + strconv.Itoa(os.Getpid())
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, p)
	}
}

// pinArg is testshard's own hidden subcommand: pin <cpus> <argv…> sets its
// CPU affinity to cpus and execs argv, which inherits it (so do its
// children: a test's xbind, its sandboxes, its builds).
const pinArg = "__pin"

func pinAndExec(args []string) {
	if len(args) < 2 {
		fatal(errors.New("__pin <cpus> <argv…>"))
	}
	cpus, err := parseCPUList(args[0])
	if err != nil {
		fatal(err)
	}
	runtime.LockOSThread() // the thread that sets its affinity is the one that execs
	var set unix.CPUSet
	for _, c := range cpus {
		set.Set(c)
	}
	if err := unix.SchedSetaffinity(0, &set); err != nil {
		fatal(fmt.Errorf("sched_setaffinity %s: %w", args[0], err))
	}
	path, err := exec.LookPath(args[1])
	if err != nil {
		fatal(err)
	}
	fatal(syscall.Exec(path, args[1:], os.Environ()))
}
