package main

// The unit tests: what `make test` ran as `go test ./...` plus the sdk,
// relay and examples/mcp-server modules, as several go test processes at
// once — the packages that take long split into parts (split.go), the rest
// in one process of their own — with Go's test cache left to work: the
// flags of a run that nothing touched are the flags of the run before.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// unitPatterns are make test's packages: the main module and the three
// modules go.work adds that CI's unit shards also run (hack/testshard).
var unitPatterns = []string{"./...", "./sdk/...", "./relay/...", "./examples/mcp-server/..."}

// testTags are the unit tests' build tags: the cheap password hashing and
// key derivation (internal/users, internal/vault: argon_cheapkdf.go).
const testTags = "xbin_cheapkdf"

type goPkg struct {
	ImportPath   string
	Dir          string
	Name         string
	TestGoFiles  []string
	XTestGoFiles []string
	Error        *struct{ Err string }
}

func (p *goPkg) hasTests() bool { return len(p.TestGoFiles)+len(p.XTestGoFiles) > 0 }

// listPackages lists patterns as go test -tags tags would build them.
func listPackages(root string, env []string, tags string, patterns []string) ([]*goPkg, error) {
	args := append([]string{"list", "-e", "-tags", tags, "-json=ImportPath,Dir,Name,TestGoFiles,XTestGoFiles,Error"}, patterns...)
	cmd := exec.Command("go", args...)
	cmd.Dir, cmd.Env = root, env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %v\n%s", err, stderr.String())
	}
	var pkgs []*goPkg
	dec := json.NewDecoder(bytes.NewReader(out))
	for dec.More() {
		p := new(goPkg)
		if err := dec.Decode(p); err != nil {
			return nil, fmt.Errorf("go list: %v", err)
		}
		pkgs = append(pkgs, p)
	}
	return pkgs, nil
}

// testNames are the top-level Test functions of p's test files, sorted: the
// names go test -run matches.
func testNames(p *goPkg) ([]string, error) {
	fset := token.NewFileSet()
	seen := map[string]bool{}
	for _, f := range append(append([]string{}, p.TestGoFiles...), p.XTestGoFiles...) {
		file, err := parser.ParseFile(fset, filepath.Join(p.Dir, f), nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		for _, d := range file.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || !isTestFunc(fn) {
				continue
			}
			seen[fn.Name.Name] = true
		}
	}
	names := make([]string, 0, len(seen))
	for n := range seen {
		names = append(names, n)
	}
	sort.Strings(names)
	return names, nil
}

// isTestFunc: TestXxx(t *testing.T) as go test finds them (Xxx not
// starting with a lower-case letter), TestMain aside.
func isTestFunc(fn *ast.FuncDecl) bool {
	name := fn.Name.Name
	if !strings.HasPrefix(name, "Test") || name == "TestMain" {
		return false
	}
	if rest := name[len("Test"):]; rest != "" {
		if r, _ := utf8.DecodeRuneInString(rest); unicode.IsLower(r) {
			return false
		}
	}
	ps := fn.Type.Params.List
	if len(ps) != 1 || len(ps[0].Names) > 1 {
		return false
	}
	star, ok := ps[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	sel, ok := star.X.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "T"
}

// invocation is one go test process: its packages and flags.
type invocation struct {
	label string   // "light", or pkg#i/K
	pkgs  []string // import paths
	flags []string // -run/-skip, each with its value
	pass  []string // TESTFLAGS (filter.go): -count=…, -race…
	part  int      // part index within a split package (0 when light)
	parts int      // 1 when light

	// A shard of a test binary built beforehand (tiletest.go): the command
	// in place of go test (test2json running the binary), its directory,
	// the tests it alone runs, and the command that runs it again.
	cmd   []string
	dir   string
	names []string
	again string
}

func (iv *invocation) args(vet bool) []string {
	a := []string{"test", "-json", "-tags", testTags}
	if !vet {
		a = append(a, "-vet=off")
	}
	a = append(a, iv.pass...)
	a = append(a, iv.flags...)
	return append(a, iv.pkgs...)
}

// repro is the command that runs this invocation's share of pkg again.
func (iv *invocation) repro(pkg string) string {
	if iv.again != "" {
		return iv.again
	}
	s := "go test -tags " + testTags
	for _, f := range iv.pass {
		s += " " + f
	}
	for i := 0; i < len(iv.flags); i += 2 {
		s += fmt.Sprintf(" %s '%s'", iv.flags[i], iv.flags[i+1])
	}
	return s + " " + pkg
}

// testEvent is a line of go test -json (cmd/test2json), with the build
// events go test -json adds.
type testEvent struct {
	Time        time.Time
	Action      string
	Package     string
	ImportPath  string
	Test        string
	Elapsed     float64
	Output      string
	FailedBuild string
}

// testState is one test name's events in one process. A name runs more
// than once there under -count=N or -cpu 1,2 (a subtest's, once per run of
// its parent): each run has its own result and output, and the name failed
// when any of its runs did — the last run's result standing for all of them
// hid a run that failed behind a later one that passed.
type testState struct {
	cur     *testRun   // its latest run; nil before any
	failed  []*testRun // its runs that failed, in order
	result  string     // "fail" when any run failed, else the last run's; "" until one ended
	runs    int        // runs started
	done    int        // runs ended
	secs    float64    // the ended runs' wall seconds, summed
	started time.Time  // its latest run event's, or its cont event's when it ran in parallel
}

// testRun is one run of a test: which (from 1) and its output.
type testRun struct {
	n   int
	out []string
}

// open: a run of it has not ended — running when the process ended, or
// none ever ended.
func (ts *testState) open() bool { return ts.result == "" || ts.runs > ts.done }

// run is its latest run, made when output comes before any run event.
func (ts *testState) run() *testRun {
	if ts.cur == nil {
		ts.cur = &testRun{n: ts.runs}
	}
	return ts.cur
}

// wallSecs is how long a top-level test held its process: from its run (or
// cont) event to its end. A test whose subtests call t.Parallel reports an
// Elapsed without them (they run after its function returned), and the
// split deals by what a test costs its part.
func wallSecs(ts *testState, ev testEvent) float64 {
	secs := ev.Elapsed
	if !ts.started.IsZero() && !ev.Time.IsZero() {
		secs = max(secs, ev.Time.Sub(ts.started).Seconds())
	}
	return secs
}

// pkgRun is one package's result in one invocation.
type pkgRun struct {
	pkg       string
	iv        *invocation
	result    string // pass, fail, skip; "" until reported
	elapsed   float64
	cached    bool
	noTests   bool
	build     string // FailedBuild
	pkgOut    []string
	tests     map[string]*testState
	order     []string           // each test name once, as it first appeared
	topTimes  map[string]float64 // a top-level test's mean seconds per run (see)
	nTests    int                // top-level tests that ended, each once however many runs it had
	testFails int                // of them, the ones that failed in any run
	raw       []string           // every output line in order, when the run is verbose
}

// see takes in an event of one of r's tests.
//
// The time kept for a test that ran more than once is its runs' mean: the
// store's times are what one run of a test costs, which the split deals by
// (lpt) — a later run is mostly a -count=1 one, and in a -count=N run every
// test of a shard runs N times, so the shares stay as dealt. The runs' sum
// would make a test N times heavier in the next plain run's split, the
// last run alone is one sample picked by order, and the slowest would let
// one starved moment decide.
func (r *pkgRun) see(ev testEvent) {
	ts := r.tests[ev.Test]
	if ts == nil {
		ts = &testState{}
		r.tests[ev.Test] = ts
		r.order = append(r.order, ev.Test)
	}
	top := !strings.Contains(ev.Test, "/")
	switch ev.Action {
	case "run":
		ts.runs++
		ts.cur = &testRun{n: ts.runs}
		ts.started = ev.Time
	case "cont": // a parallel test's time starts when it goes on, not while it waits paused
		ts.started = ev.Time
	case "output":
		ts.run().out = append(ts.run().out, ev.Output)
	case "pass", "fail", "skip":
		ts.done++
		ts.secs += wallSecs(ts, ev)
		if top && ts.done == 1 {
			r.nTests++
		}
		switch {
		case ev.Action == "fail":
			if top && ts.result != "fail" {
				r.testFails++
			}
			ts.result = "fail"
			// (the run itself, not a copy: output test2json gives it after
			// its end, before its next run, is that run's)
			ts.failed = append(ts.failed, ts.run())
		case ts.result != "fail":
			ts.result = ev.Action
		}
		if top {
			r.topTimes[ev.Test] = ts.secs / float64(ts.done)
		}
	}
}

func newPkgRun(pkg string, iv *invocation) *pkgRun {
	return &pkgRun{pkg: pkg, iv: iv, tests: map[string]*testState{}, topTimes: map[string]float64{}}
}

// gotestRun is the unit tests' whole run.
type gotestRun struct {
	root    string
	env     []string
	vet     bool
	store   *store
	out     io.Writer // the shared console, under mu
	mu      *sync.Mutex
	scratch *scratchWatch

	runsMu sync.Mutex
	runs   map[string][]*pkgRun // package → one per invocation that ran it
	build  map[string][]string  // ImportPath → build output
	errs   []string             // go command failures outside any package

	invocations int
	split       map[string]int // package → parts
	walls       []wall         // each go test process's wall time
	prebuild    time.Duration
	events      io.Writer // every go test -json line, when -events asked for them
	noTimes     bool      // the run's times are not a check's (-race, -cpu, -short): the store keeps its own
	verbose     bool      // print every package's whole output (go test -v), part by part
	word        string    // what a part is called in the output: "part" ("" too), "shard"
}

// partWord is what the output calls one of a package's processes.
func (g *gotestRun) partWord() string {
	if g.word == "" {
		return "part"
	}
	return g.word
}

type wall struct {
	label     string
	d         time.Duration
	user, sys time.Duration // the go test process's, its children's included
}

func (g *gotestRun) run(iv *invocation) {
	t0 := time.Now()
	cmd := exec.Command("go", iv.args(g.vet)...)
	if iv.cmd != nil {
		cmd = exec.Command(iv.cmd[0], iv.cmd[1:]...)
	}
	defer func() {
		w := wall{label: iv.label, d: time.Since(t0)}
		if ps := cmd.ProcessState; ps != nil {
			w.user, w.sys = ps.UserTime(), ps.SystemTime()
		}
		g.runsMu.Lock()
		g.walls = append(g.walls, w)
		g.runsMu.Unlock()
	}()
	cmd.Dir, cmd.Env = g.root, g.env
	if iv.dir != "" { // as go test runs a test binary: in its directory, PWD saying so
		cmd.Dir, cmd.Env = iv.dir, append(g.env[:len(g.env):len(g.env)], "PWD="+iv.dir)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		g.fail(iv, err.Error())
		return
	}
	if err := cmd.Start(); err != nil {
		g.fail(iv, err.Error())
		return
	}
	runs := map[string]*pkgRun{}
	get := func(pkg string) *pkgRun {
		r := runs[pkg]
		if r == nil {
			r = newPkgRun(pkg, iv)
			runs[pkg] = r
		}
		return r
	}
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if g.events != nil {
			g.runsMu.Lock()
			g.events.Write(append(line, '\n'))
			g.runsMu.Unlock()
		}
		var ev testEvent
		if len(line) == 0 || line[0] != '{' || json.Unmarshal(line, &ev) != nil {
			g.scratch.see(string(line))
			g.addErr(iv, string(line))
			continue
		}
		g.scratch.see(ev.Output)
		switch ev.Action {
		case "build-output":
			g.runsMu.Lock()
			g.build[ev.ImportPath] = append(g.build[ev.ImportPath], ev.Output)
			g.runsMu.Unlock()
			continue
		case "build-fail":
			continue
		}
		if ev.Package == "" {
			continue
		}
		r := get(ev.Package)
		if g.verbose && ev.Action == "output" {
			r.raw = append(r.raw, ev.Output)
		}
		if ev.Test == "" {
			switch ev.Action {
			case "output":
				r.pkgOut = append(r.pkgOut, ev.Output)
				if strings.Contains(ev.Output, "(cached)") {
					r.cached = true
				}
				if strings.Contains(ev.Output, "[no test files]") {
					r.noTests = true
				}
			case "pass", "fail", "skip":
				r.result, r.elapsed, r.build = ev.Action, ev.Elapsed, ev.FailedBuild
				if iv.cmd != nil && r.elapsed == 0 { // (a test binary run by itself prints no "ok pkg 1.2s")
					r.elapsed = time.Since(t0).Seconds()
				}
				g.report(r)
			}
			continue
		}
		r.see(ev)
	}
	err = cmd.Wait()
	g.scratch.see(stderr.String())
	// a package go test never reported (killed, setup failure): failed
	for _, p := range iv.pkgs {
		if r := runs[p]; r == nil || r.result == "" {
			r = get(p)
			r.result = "fail"
			if s := strings.TrimSpace(stderr.String()); s != "" {
				r.pkgOut = append(r.pkgOut, s+"\n")
			}
			g.report(r)
		}
	}
	if err != nil && stderr.Len() > 0 {
		g.addErr(iv, stderr.String())
	}
}

func (g *gotestRun) addErr(iv *invocation, s string) {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return
	}
	g.runsMu.Lock()
	g.errs = append(g.errs, fmt.Sprintf("[%s] %s", iv.label, s))
	g.runsMu.Unlock()
}

func (g *gotestRun) fail(iv *invocation, msg string) {
	for _, p := range iv.pkgs {
		r := newPkgRun(p, iv)
		r.result = "fail"
		r.pkgOut = []string{msg + "\n"}
		g.report(r)
	}
}

// report takes in one invocation's result for a package and, once every
// invocation of the package has reported, prints the package's line — the
// lines go test prints: ok/FAIL/? with the package and its time, a failed
// test's output, a build's errors.
func (g *gotestRun) report(r *pkgRun) {
	g.runsMu.Lock()
	g.runs[r.pkg] = append(g.runs[r.pkg], r)
	all := g.runs[r.pkg]
	want := max(1, g.split[r.pkg])
	for name, secs := range r.topTimes {
		if !g.noTimes {
			g.store.record(r.pkg, name, secs)
		}
	}
	g.runsMu.Unlock()
	if len(all) < want {
		return
	}
	var b strings.Builder
	all = append([]*pkgRun(nil), all...)
	sort.SliceStable(all, func(i, j int) bool { return all[i].iv.part < all[j].iv.part })
	result, cached, noTests := "pass", true, true
	var elapsed float64
	for _, x := range all {
		// a part that names its tests passes only when each of them ran
		// there and nothing else did (unfinished, strays)
		if x.result != "fail" && len(x.unfinished())+len(x.strays()) > 0 {
			x.result = "fail"
		}
		if x.result == "fail" {
			result = "fail"
		}
		cached = cached && x.cached
		noTests = noTests && x.noTests
		elapsed = max(elapsed, x.elapsed)
		if g.verbose {
			for _, l := range x.raw {
				b.WriteString(l)
			}
		}
	}
	if result == "fail" {
		for _, x := range all {
			if x.result == "fail" {
				g.writeFailure(&b, x)
			}
		}
	}
	parts := ""
	if want > 1 {
		parts = fmt.Sprintf("\t[%d %ss]", want, g.partWord())
	}
	switch {
	case result == "fail":
		fmt.Fprintf(&b, "FAIL\t%s\t%.3fs%s\n", r.pkg, elapsed, parts)
	case noTests:
		fmt.Fprintf(&b, "?   \t%s\t[no test files]\n", r.pkg)
	case cached:
		fmt.Fprintf(&b, "ok  \t%s\t(cached)%s\n", r.pkg, parts)
	default:
		fmt.Fprintf(&b, "ok  \t%s\t%.3fs%s\n", r.pkg, elapsed, parts)
	}
	g.mu.Lock()
	io.WriteString(g.out, b.String())
	g.mu.Unlock()
}

// writeFailure writes what go test (without -v) shows of a failed run: the
// build's errors, each failed test's output without the -v framing — of
// the runs that failed and the one the process ended in, each said by
// number when the test ran more than once — and the package's own output
// (a panic, TestMain, FAIL lines) — a verbose run has printed all that
// already — then which tests the part left unfinished and how to run it
// again.
func (g *gotestRun) writeFailure(b *strings.Builder, x *pkgRun) {
	if x.build != "" {
		g.runsMu.Lock()
		for _, l := range g.build[x.build] {
			b.WriteString(l)
		}
		g.runsMu.Unlock()
	}
	for _, name := range x.order {
		if g.verbose {
			break
		}
		ts := x.tests[name]
		shown := ts.failed
		if ts.open() && ts.cur != nil {
			shown = append(shown[:len(shown):len(shown)], ts.cur)
		}
		for _, run := range shown {
			if ts.runs > 1 {
				fmt.Fprintf(b, "    (%s: run %d of %d)\n", name, run.n, ts.runs)
			}
			for _, l := range run.out {
				if !strings.HasPrefix(l, "=== ") {
					b.WriteString(l)
				}
			}
		}
	}
	for _, l := range x.pkgOut {
		if g.verbose || l == "PASS\n" || strings.HasPrefix(l, "=== ") {
			continue
		}
		b.WriteString(l)
	}
	if u := x.unfinished(); len(u) > 0 {
		fmt.Fprintf(b, "    (%s %d/%d ended before %d of its tests had finished: %s)\n",
			g.partWord(), x.iv.part+1, x.iv.parts, len(u), strings.Join(u, " "))
	}
	if s := x.strays(); len(s) > 0 {
		fmt.Fprintf(b, "    (%s %d/%d ran tests another %s owns: %s)\n", g.partWord(), x.iv.part+1, x.iv.parts, g.partWord(), strings.Join(s, " "))
	}
	if x.iv.parts > 1 || x.iv.again != "" {
		fmt.Fprintf(b, "    (%s %d/%d — again: %s)\n", g.partWord(), x.iv.part+1, x.iv.parts, x.iv.repro(x.pkg))
	}
}

// unfinished are the tests the invocation names that did not end every
// run in it: never started, running when the process ended (a panic, a
// timeout, a kill), or, under -count=N or -cpu 1,2, with fewer runs ended
// than another of its tests (the process ended before their turn came
// round again; every test and fuzz target runs as often as the others —
// an example does not: runsOnce). Nil for an invocation that names none.
func (x *pkgRun) unfinished() []string {
	most := 0
	for _, n := range x.iv.names {
		if ts := x.tests[n]; ts != nil && !runsOnce(n) {
			most = max(most, ts.done)
		}
	}
	var u []string
	for _, n := range x.iv.names {
		if ts := x.tests[n]; ts == nil || ts.open() || !runsOnce(n) && ts.done < most {
			u = append(u, n)
		}
	}
	return u
}

// runsOnce: go test runs an example once whatever -count and -cpu say
// (it repeats tests and fuzz seeds), so its one run is all of its runs.
func runsOnce(name string) bool { return strings.HasPrefix(name, "Example") }

// strays are the top-level tests that ran in an invocation that names its
// tests without being among them: a -run that matched more than it owns
// (order holds a name once, however many runs it had).
func (x *pkgRun) strays() []string {
	if x.iv.names == nil {
		return nil
	}
	own := make(map[string]bool, len(x.iv.names))
	for _, n := range x.iv.names {
		own[n] = true
	}
	var s []string
	for _, n := range x.order {
		if !strings.Contains(n, "/") && !own[n] {
			s = append(s, n)
		}
	}
	return s
}

// unitPlan is what the unit tests will run.
type unitPlan struct {
	prebuild []string // split packages built once before their parts start
	light    *invocation
	parts    []*invocation
	split    map[string]int
	pkgs     int
	tests    int      // top-level tests that run (RUN's picks)
	allTests int      // top-level tests of the packages chosen
	selected []string // the packages chosen, sorted
	race     bool     // the binaries build with -race (TESTFLAGS)
}

// plan lists the unit packages and splits the ones that take long; f
// (filter.go; nil: none) narrows the packages and their tests.
func plan(root string, env []string, st *store, threads int, minPart float64, f *filter) (*unitPlan, error) {
	pkgs, err := listPackages(root, env, testTags, unitPatterns)
	if err != nil {
		return nil, err
	}
	unit := map[string]bool{}
	for _, p := range pkgs {
		unit[p.ImportPath] = true
	}
	only, err := f.packages(root, env, unit)
	if err != nil {
		return nil, err
	}
	type cand struct {
		p     *goPkg
		tests []string // the top-level tests that run
	}
	var cands []cand
	var total float64
	up := &unitPlan{light: &invocation{label: "light", parts: 1}, split: map[string]int{}, race: f.race()}
	for _, p := range pkgs {
		if only != nil && !only[p.ImportPath] {
			continue
		}
		var tests []string
		if p.hasTests() && p.Error == nil {
			if tests, err = testNames(p); err != nil {
				tests = nil // go test reports the syntax error
			}
		}
		up.allTests += len(tests)
		if f != nil && f.first != nil {
			var picked []string
			for _, n := range tests {
				if f.picks(n) {
					picked = append(picked, n)
				}
			}
			tests = picked
		}
		cands = append(cands, cand{p, tests})
		up.selected = append(up.selected, p.ImportPath)
		total += st.estimate(p.ImportPath, tests)
	}
	sort.Strings(up.selected)
	var run, rest string
	var pass []string
	if f != nil {
		run, rest, pass = f.run, f.rest, f.flags
	}
	up.light.pass = pass
	if run != "" {
		up.light.flags = []string{"-run", run}
	}
	tgt := target(total, threads, minPart)
	names := map[string]int{}
	for _, c := range cands {
		names[c.p.Name]++
	}
	for _, c := range cands {
		up.pkgs++
		up.tests += len(c.tests)
		// split or not is the store's call too: a package that went from
		// parts to one process (or back) would change its flags, and Go's
		// test cache would run it again for nothing. RUN's picks are dealt
		// afresh (adhoc): a share of a package is no split to keep.
		var parts [][]string
		switch {
		case len(c.tests) < 2:
		case run != "":
			parts = st.adhoc(c.p.ImportPath, c.tests, tgt)
		default:
			parts = st.split(c.p.ImportPath, c.tests, threads, tgt)
		}
		if len(parts) <= 1 {
			up.light.pkgs = append(up.light.pkgs, c.p.ImportPath)
			continue
		}
		up.split[c.p.ImportPath] = len(parts)
		if names[c.p.Name] == 1 { // go test -c -o dir/ names binaries by package name
			up.prebuild = append(up.prebuild, c.p.ImportPath)
		}
		for i := range parts {
			up.parts = append(up.parts, &invocation{
				label: fmt.Sprintf("%s#%d/%d", c.p.ImportPath, i+1, len(parts)),
				pkgs:  []string{c.p.ImportPath}, flags: partFlags(parts, i, run, rest), pass: pass, part: i, parts: len(parts),
			})
		}
	}
	if run != "" && up.tests == 0 {
		return nil, fmt.Errorf("RUN %q picks none of the %d top-level tests of %d package(s)", run, up.allTests, up.pkgs)
	}
	return up, nil
}

// runUnit runs the plan: the light packages at once, the split packages'
// parts once their binaries' packages are compiled (one go invocation
// compiles each package once; parts started cold would each compile the
// whole tree again).
func (g *gotestRun) runUnit(up *unitPlan, binDir string) {
	g.split = up.split
	var wg sync.WaitGroup
	if len(up.light.pkgs) > 0 {
		g.invocations++
		wg.Add(1)
		go func() { defer wg.Done(); g.run(up.light) }()
	}
	if len(up.prebuild) > 0 {
		args := []string{"test", "-c", "-o", binDir + string(os.PathSeparator), "-tags", testTags}
		if !g.vet {
			args = append(args, "-vet=off")
		}
		if up.race {
			args = append(args, "-race") // compiled once, as the parts will build
		}
		cmd := exec.Command("go", append(args, up.prebuild...)...)
		cmd.Dir, cmd.Env = g.root, g.env
		t0 := time.Now()
		out, _ := cmd.CombinedOutput() // a build error: each part reports its own
		g.prebuild = time.Since(t0)
		g.scratch.see(string(out))
	}
	g.invocations += len(up.parts)
	for _, iv := range up.parts {
		wg.Add(1)
		go func() { defer wg.Done(); g.run(iv) }()
	}
	wg.Wait()
}

// summary: whether every package passed, and the failed ones.
func (g *gotestRun) summary() (ok bool, failed []string, pkgs, cached int) {
	g.runsMu.Lock()
	defer g.runsMu.Unlock()
	ok = true
	for pkg, rs := range g.runs {
		pkgs++
		c := true
		for _, r := range rs {
			if r.result == "fail" {
				ok = false
				failed = append(failed, pkg)
				break
			}
			c = c && r.cached
		}
		if c {
			cached++
		}
	}
	sort.Strings(failed)
	return ok, failed, pkgs, cached
}

// slowestProcs are the go test processes that took longest (build, run,
// and Go's own bookkeeping of the test cache), for the summary.
func (g *gotestRun) slowestProcs(n int) []string {
	g.runsMu.Lock()
	ws := append([]wall(nil), g.walls...)
	g.runsMu.Unlock()
	sort.Slice(ws, func(i, j int) bool { return ws[i].d > ws[j].d })
	var out []string
	for _, w := range ws[:min(n, len(ws))] {
		out = append(out, fmt.Sprintf("%s %.1fs", strings.TrimPrefix(w.label, "github.com/xbin-dev/xbin/"), w.d.Seconds()))
	}
	return out
}

// cpu is the CPU time of every go test process, theirs and their children's.
func (g *gotestRun) cpu() (user, sys time.Duration) {
	g.runsMu.Lock()
	defer g.runsMu.Unlock()
	for _, w := range g.walls {
		user += w.user
		sys += w.sys
	}
	return user, sys
}

// slowest are the package runs that took longest, for the summary.
func (g *gotestRun) slowest(n int) []string {
	type pe struct {
		label string
		secs  float64
	}
	var all []pe
	g.runsMu.Lock()
	for _, rs := range g.runs {
		for _, r := range rs {
			if !r.cached {
				l := r.pkg
				if r.iv.parts > 1 {
					l = fmt.Sprintf("%s#%d/%d", r.pkg, r.iv.part+1, r.iv.parts)
				}
				all = append(all, pe{l, r.elapsed})
			}
		}
	}
	g.runsMu.Unlock()
	sort.Slice(all, func(i, j int) bool { return all[i].secs > all[j].secs })
	var out []string
	for _, x := range all[:min(n, len(all))] {
		out = append(out, fmt.Sprintf("%s %.1fs", strings.TrimPrefix(x.label, "github.com/xbin-dev/xbin/"), x.secs))
	}
	return out
}
