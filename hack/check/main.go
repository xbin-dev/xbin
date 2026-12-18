// Command check runs make check — every guard and the unit tests — at once,
// sized to the machine (docs/maintenance.md → "Definition of done"):
//
//	go run ./hack/check [-changed REV] [-name check] [-pkgs PATTERNS] [-run RE] [-testflags FLAGS] guard… test
//
// Each guard is its own Makefile target, run as `make <guard>` beside the
// others, its output held until it ends and printed as one block under a
// line naming it. The unit tests (`test`) are go test over make test's
// packages in several processes (gotest.go), the long packages split into
// parts (split.go). The scratch directory is chosen (scratch.go). The last
// line is `>> make <name>: green` only when everything passed.
//
// -changed REV narrows the run to what changed since REV (committed or
// not, and untracked files): gofmt and go vet over the changed packages,
// shellcheck only if a script changed, the unit tests of the packages a
// change reaches through their imports or their files (go list); every
// other guard runs whole. When in doubt (go.mod, the Makefile, this tool
// changed, or git can't say) it runs everything.
//
// -pkgs, -run and -testflags (make test PKGS=… RUN=… TESTFLAGS=…) narrow
// the unit tests to some packages and, of their tests, those -run matches,
// run as the whole check runs them — tags, scratch, parts, the split store
// (filter.go); a pattern that names no package, or a -run that picks no
// test, fails. A checkout's first run takes the test times of the newest
// store beside its own (split.go: seed).
//
// `check tiletest …` is hack/tile-check.sh's test runner instead
// (tiletest.go): a tile backend's tests as shards of one test binary.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

type guardResult struct {
	name    string
	err     error
	elapsed time.Duration
	skipped string
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "tiletest" { // hack/tile-check.sh's tests (tiletest.go)
		os.Exit(tileTestMain(os.Args[2:], os.Stdout))
	}
	changed := flag.String("changed", "", "only what changed since this git revision")
	name := flag.String("name", "check", "the make target this is, for the last line")
	minPart := flag.Float64("min-part", 4, "seconds: a package's tests split into parts no shorter than this")
	vetFlag := flag.String("vet", "auto", "go test's own vet: on, off, or auto (off when the vet guard runs)")
	showPlan := flag.Bool("plan", false, "print the unit tests' processes and exit")
	eventsTo := flag.String("events", "", "write every go test -json line here (timings, comparisons)")
	pkgsFlag := flag.String("pkgs", "", "the unit tests of these package patterns only (make test PKGS=…)")
	runFlag := flag.String("run", "", "of their tests, those this go test -run regexp matches (make test RUN=…)")
	testFlags := flag.String("testflags", "", "more go test flags: -count, -race, -cpu, -timeout, -short, -failfast, -shuffle, -parallel (make test TESTFLAGS=…)")
	flag.Parse()
	start := time.Now()

	root, err := os.Getwd()
	if err != nil {
		fatal(err)
	}
	threads := runtime.NumCPU()
	filt, err := newFilter(*pkgsFlag, *runFlag, *testFlags)
	if err != nil {
		fatal(err)
	}
	st := loadStore(storePath(root))
	if from := st.seed(); from != "" {
		fmt.Printf(">> %s: this checkout's first run: the test times and splits of %s (the newest store beside it)\n", *name, from)
	}
	dir, sroot, why, err := pickScratch(st.Scratch)
	if err != nil {
		fatal(fmt.Errorf("scratch: %v", err))
	}
	if sroot != "" {
		st.Scratch = sroot
	}
	watch := &scratchWatch{dir: dir}
	env := childEnv(dir)

	var guards []string
	tests := false
	for _, a := range flag.Args() {
		if a == "test" {
			tests = true
		} else {
			guards = append(guards, a)
		}
	}
	vet := *vetFlag == "on" || *vetFlag == "auto" && !contains(guards, "vet")
	if filt.narrows() && !tests {
		fatal(fmt.Errorf("-pkgs, -run and -testflags narrow the unit tests: name test"))
	}

	var ch *changeSet
	if *changed != "" {
		if ch, err = changes(root, env, *changed); err != nil {
			fmt.Printf(">> %s: -changed %s: %v — checking everything\n", *name, *changed, err)
			ch = nil
		} else if ch.all != "" {
			fmt.Printf(">> %s: -changed %s: %s — checking everything\n", *name, *changed, ch.all)
			ch = nil
		} else if err := ch.affected(root, env); err != nil {
			fatal(err)
		}
	}

	var up *unitPlan
	if tests {
		// every package, -changed or not: Go's test cache re-runs what a
		// change reaches (changed.go); -pkgs and -run narrow (filter.go)
		if up, err = plan(root, env, st, threads, *minPart, filt); err != nil {
			fatal(err)
		}
		if *showPlan {
			printPlan(up, vet)
			_ = st.save()
			return
		}
	}

	scope := "everything"
	if ch != nil {
		scope = fmt.Sprintf("changes since %s (%d files)", *changed, len(ch.files))
	}
	if filt.narrows() {
		scope = filt.describe(up)
	}
	fmt.Printf(">> %s: %s — %d guards%s on %d threads; scratch %s (%s)\n", *name, scope, len(guards),
		map[bool]string{true: " + unit tests", false: ""}[tests], threads, dir, why)

	var mu sync.Mutex
	var wg sync.WaitGroup
	results := make([]guardResult, len(guards))
	for i, g := range guards {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = runGuard(root, env, g, ch, &mu, watch)
		}()
	}
	var gr *gotestRun
	var testElapsed time.Duration
	if tests {
		gr = &gotestRun{root: root, env: env, vet: vet, store: st, out: os.Stdout, mu: &mu, scratch: watch,
			runs: map[string][]*pkgRun{}, build: map[string][]string{}, noTimes: !filt.timing()}
		if *eventsTo != "" {
			f, err := os.Create(*eventsTo)
			if err != nil {
				fatal(err)
			}
			defer f.Close()
			gr.events = f
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			t0 := time.Now()
			gr.runUnit(up, filepath.Join(dir, "bin"))
			testElapsed = time.Since(t0)
		}()
	}
	wg.Wait()
	if err := st.save(); err != nil {
		fmt.Printf(">> %s: the split store %s: %v\n", *name, st.path, err)
	}

	// the summary: what ran, how long, what failed
	var failed []string
	sort.Slice(results, func(i, j int) bool { return results[i].elapsed > results[j].elapsed })
	var times []string
	for _, r := range results {
		switch {
		case r.skipped != "":
			times = append(times, fmt.Sprintf("%s skipped", r.name))
		case r.err != nil:
			failed = append(failed, r.name)
			times = append(times, fmt.Sprintf("%s FAIL %.1fs", r.name, r.elapsed.Seconds()))
		default:
			times = append(times, fmt.Sprintf("%s %.1fs", r.name, r.elapsed.Seconds()))
		}
	}
	fmt.Printf(">> %s: %.1fs in all\n", *name, time.Since(start).Seconds())
	if len(times) > 0 {
		fmt.Printf(">>   guards: %s\n", strings.Join(times, ", "))
	}
	if gr != nil {
		ok, bad, pkgs, cached := gr.summary()
		u, sy := gr.cpu()
		fmt.Printf(">>   test %.1fs: %d packages (%d cached), %d top-level tests, %d go test processes (%d packages split), CPU %.0fs user %.0fs sys\n",
			testElapsed.Seconds(), pkgs, cached, up.tests, gr.invocations, len(up.split), u.Seconds(), sy.Seconds())
		if sl := gr.slowest(6); len(sl) > 0 {
			fmt.Printf(">>   slowest tests: %s\n", strings.Join(sl, ", "))
		}
		if sl := gr.slowestProcs(4); len(sl) > 0 {
			fmt.Printf(">>   slowest processes: %s (prebuild %.1fs)\n", strings.Join(sl, ", "), gr.prebuild.Seconds())
		}
		for _, e := range gr.errs {
			fmt.Printf(">>   go: %s\n", e)
		}
		if !ok {
			failed = append(failed, "test ("+strings.Join(bad, " ")+")")
		}
	}
	if s := watch.report(); s != "" {
		fmt.Printf(">> %s\n", s)
	}
	if len(failed) > 0 {
		fmt.Printf(">> make %s: FAILED: %s\n", *name, strings.Join(failed, ", "))
		os.Exit(1)
	}
	fmt.Printf(">> make %s: green\n", *name)
}

// runGuard runs `make <g>` and prints its output as one block.
func runGuard(root string, env []string, g string, ch *changeSet, mu *sync.Mutex, watch *scratchWatch) guardResult {
	t0 := time.Now()
	args := []string{"-s", "--no-print-directory", g}
	if ch != nil {
		vars, skip := ch.guardVars(g)
		if skip != "" {
			mu.Lock()
			fmt.Printf(">> %s: skipped (%s)\n", g, skip)
			mu.Unlock()
			return guardResult{name: g, skipped: skip}
		}
		args = append(args, vars...)
	}
	cmd := exec.Command("make", args...)
	cmd.Dir, cmd.Env = root, env
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	el := time.Since(t0)
	watch.see(out.String())
	mu.Lock()
	defer mu.Unlock()
	os.Stdout.Write(out.Bytes())
	if out.Len() > 0 && !bytes.HasSuffix(out.Bytes(), []byte("\n")) {
		fmt.Println()
	}
	if err != nil {
		fmt.Printf(">> %s: FAIL (%v, %.1fs)\n", g, err, el.Seconds())
	} else {
		fmt.Printf(">> %s: ok (%.1fs)\n", g, el.Seconds())
	}
	return guardResult{name: g, err: err, elapsed: el}
}

// childEnv is the environment of everything the check runs: the scratch
// directory as TMPDIR and GOTMPDIR, and no make jobserver of an outer make
// (each guard is its own make).
func childEnv(scratch string) []string {
	var env []string
	for _, e := range os.Environ() {
		k, _, _ := strings.Cut(e, "=")
		switch k {
		case "TMPDIR", "GOTMPDIR", "MAKEFLAGS", "MFLAGS", "MAKELEVEL", "MAKEOVERRIDES":
			continue
		}
		env = append(env, e)
	}
	return append(env, "TMPDIR="+scratch, "GOTMPDIR="+scratch)
}

func printPlan(up *unitPlan, vet bool) {
	fmt.Printf("light: %d packages in one process\n", len(up.light.pkgs))
	fmt.Printf("prebuilt: %s\n", strings.Join(up.prebuild, " "))
	for _, iv := range up.parts {
		a := iv.args(vet)
		for i, s := range a {
			if len(s) > 120 {
				a[i] = s[:117] + "..."
			}
		}
		fmt.Printf("%s: go %s\n", iv.label, strings.Join(a, " "))
	}
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func fatal(err error) {
	fmt.Fprintf(os.Stderr, ">> check: %v\n", err)
	os.Exit(2)
}
