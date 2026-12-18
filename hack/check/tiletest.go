package main

// tiletest: the tests hack/tile-check.sh runs in a builtin tile's or
// template's scratch module — what `go test <flags> ./...` ran there — with
// each package's test binary built once (go test -c) and run as shards:
// several processes of that one binary at once, each with its own share of
// the tests (-test.run ^(…)$). The agent template's 1,300 tests mostly
// wait (timers, subprocesses, sockets), so one process doing them one
// after another took six minutes on any machine.
//
//	check tiletest [-name tile] [-root checkout] [-shards K] [--] [go test flags…] [packages]
//
// Every test runs exactly once. The shards' lists are the binary's own
// -test.list — tests, examples with output, fuzz targets (their seeds);
// not benchmarks, which go test runs only with -bench — dealt out by lpt
// (split.go): by the times this checkout's earlier runs recorded (a store
// beside make check's), by name (round-robin) for tests without one. A
// shard passes only when each of its tests reported a result there and no
// other test ran in it (gotest.go: unfinished, strays); a shard that died
// names the tests it had not finished.
//
// The flags go test takes for a run (-run, -skip, -count, -cpu, -v,
// -timeout, -short, -failfast, -shuffle, -parallel, -fullpath) go to every
// shard, -run narrowing the list first; the build's (-race, -tags,
// -gcflags, -ldflags, -asmflags, -pgo, -p, -msan, -asan, -trimpath) to
// go test -c. Any other flag runs plain go test, unsharded.
//
// No result caching: Go's test cache is keyed on what a test reads, but a
// stamp of our own keyed on the binary would miss the testdata and the
// environment the tests read — every run runs every test.

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The go test flags a shard takes (as -test.<name>), and the build's.
var (
	shardValueFlags = map[string]bool{"count": true, "cpu": true, "run": true, "skip": true, "timeout": true, "parallel": true, "shuffle": true}
	shardBoolFlags  = map[string]bool{"v": true, "short": true, "failfast": true, "fullpath": true}
	buildValueFlags = map[string]bool{"tags": true, "gcflags": true, "ldflags": true, "asmflags": true, "pgo": true, "p": true}
	buildBoolFlags  = map[string]bool{"race": true, "msan": true, "asan": true, "trimpath": true}
)

// tileFlags are a go test command line, sorted for a sharded run.
type tileFlags struct {
	build   []string // go test -c's
	test    []string // every shard's, as -test.<name>=<value>
	run     string   // -run
	skip    string   // -skip
	timeout string   // each shard's, go test's 10m when not given
	tags    string
	verbose bool
	race    bool
	pkgs    []string
	again   []string // the flags as given but -run: a shard's TILE_TEST_FLAGS to run it again
}

// parseTileFlags sorts go test's command line; an error names a flag a
// sharded run doesn't take.
func parseTileFlags(argv []string) (*tileFlags, error) {
	tf := &tileFlags{timeout: "10m0s"}
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		if a == "--" {
			continue
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			tf.pkgs = append(tf.pkgs, a)
			continue
		}
		name, val, hasVal := strings.Cut(strings.TrimLeft(a, "-"), "=")
		switch {
		case shardValueFlags[name] || buildValueFlags[name] || name == "vet":
			if !hasVal {
				if i+1 >= len(argv) {
					return nil, fmt.Errorf("%s needs a value", a)
				}
				i++
				val = argv[i]
			}
			if name != "run" {
				tf.again = append(tf.again, "-"+name+"="+val)
			}
			switch {
			case name == "vet": // tile-check runs go vet itself
			case name == "run":
				tf.run = val
			case name == "skip":
				tf.skip = val
			case name == "timeout":
				tf.timeout = val
			case buildValueFlags[name]:
				tf.build = append(tf.build, "-"+name+"="+val)
				if name == "tags" {
					tf.tags = val
				}
			default:
				tf.test = append(tf.test, "-test."+name+"="+val)
			}
		case shardBoolFlags[name] || buildBoolFlags[name]:
			on := true
			if hasVal {
				var err error
				if on, err = strconv.ParseBool(val); err != nil {
					return nil, fmt.Errorf("%s: %v", a, err)
				}
			}
			tf.again = append(tf.again, a)
			switch {
			case name == "v":
				tf.verbose = on
			case buildBoolFlags[name]:
				tf.build = append(tf.build, "-"+name+"="+strconv.FormatBool(on))
				if name == "race" {
					tf.race = on
				}
			default:
				tf.test = append(tf.test, "-test."+name+"="+strconv.FormatBool(on))
			}
		default:
			return nil, fmt.Errorf("%s is not a flag a sharded run takes", a)
		}
	}
	if len(tf.pkgs) == 0 {
		tf.pkgs = []string{"./..."}
	}
	return tf, nil
}

// splitRun splits a -run (or -skip) pattern as the testing package does:
// at its first slash outside brackets and parentheses, into the part the
// top-level tests match and the part their subtests do. simple is false
// for a pattern whose alternatives carry subtest parts of their own
// (A/x|B/y): no single top-level part says which tests it runs.
func splitRun(s string) (top, rest string, simple bool) {
	cs, cp, slash, bar := 0, 0, -1, false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '[':
			cs++
		case ']':
			if cs--; cs < 0 {
				cs = 0
			}
		case '(':
			if cs == 0 {
				cp++
			}
		case ')':
			if cs == 0 {
				cp--
			}
		case '\\':
			i++
		case '/':
			if cs == 0 && cp == 0 && slash < 0 {
				slash = i
			}
		case '|':
			if cs == 0 && cp == 0 {
				bar = true
			}
		}
	}
	if slash < 0 {
		return s, "", true
	}
	return s[:slash], s[slash+1:], !bar
}

// tileStorePath is tile-check's store of test times for the checkout at
// root: beside make check's, a file of its own (each saves the whole store).
func tileStorePath(root string) string {
	return strings.TrimSuffix(storePath(root), ".json") + "-tiles.json"
}

// shardCount is how many shards a package of n tests gets on cpus CPUs
// (the ones this process may use: taskset counts) when -shards doesn't say
// (hack/tile-check.sh, TILE_TEST_SHARDS): three per CPU on a machine of
// four or more, one per CPU on fewer, at most maxShards; with -race one
// per four CPUs.
//
// Measured on the agent template (1,308 tests; about 100 s of CPU in some
// 390 s of mostly waiting, whatever the split), five runs of each count,
// hack/tile-check.sh agent, after the starved-only failures found on the
// way were fixed (agent_backend: the takeover's settle look, a cancel that
// answered before its stop, hosted looks out of turn, a trace read ahead
// of its writer, a question parked before its prompt's "sent", rest read
// across two moments, …). On 4 CPUs 4, 6, 8, 12 and 16 shards ran their
// tests in 97–98, 67–69, 54–55, 39–42 and 34–37 s (wall with the build and
// vet: 112, 82, 69, 55, 50 s): green 5/5 up to 12; 16 was red once, on a
// failure still open (TestHarnessTask) for 5 s more. On 2 CPUs one process
// took 390–398 s wall, 2 shards 209–214 s (tests 191–193 s, green 5/5), 4
// shards 124–150 s, red once on one still open
// (TestHarnessDeviceSignInHandoff). The two-core pass
// exists to find tests that fail only when starved: one shard per CPU keeps
// it at least as starved as one process was — two processes' tests run at
// once on its two CPUs where one process's ran one after another, each
// with its goroutines and its GC — at half the time. On 192 threads 8, 16,
// 24, 32, 48 shards ran in 49, 25, 19, 12, 9 s: at 48 the longest test
// (8.4 s) is the bound. -race multiplies the CPU a test takes.
func shardCount(n, cpus int, race bool) int {
	k := 3 * cpus
	if cpus < 4 {
		k = cpus
	}
	if race {
		k = cpus / 4
	}
	return max(1, min(k, maxShards, n))
}

// maxShards caps a package's shards (shardCount).
const maxShards = 48

func tileTestMain(args []string, out io.Writer) int {
	fs := flag.NewFlagSet("check tiletest", flag.ContinueOnError)
	fs.SetOutput(out)
	name := fs.String("name", "", "the tile (for the command that runs a shard again)")
	root := fs.String("root", "", "the checkout, whose recorded test times place the tests")
	storeAt := fs.String("store", "", "the store of test times (default: the checkout's, by -root; neither: none kept)")
	shards := fs.Int("shards", 0, "shards per package (0: by the CPUs and the tests)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	tf, err := parseTileFlags(fs.Args())
	if err != nil {
		fmt.Fprintf(out, "tiletest: %v — plain go test, unsharded\n", err)
		cmd := exec.Command("go", append([]string{"test"}, fs.Args()...)...)
		cmd.Stdout, cmd.Stderr = out, out
		if err := cmd.Run(); err != nil {
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				return ee.ExitCode()
			}
			fmt.Fprintln(out, err)
			return 1
		}
		return 0
	}
	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(out, "tiletest:", err)
		return 2
	}
	env := os.Environ()
	if *storeAt == "" && *root != "" {
		*storeAt = tileStorePath(*root)
	}
	st := &store{Splits: map[string]*pkgSplit{}, Times: map[string]map[string]float64{}}
	if *storeAt != "" {
		st = loadStore(*storeAt)
	}
	pkgs, err := listPackages(wd, env, tf.tags, tf.pkgs)
	if err != nil {
		fmt.Fprintln(out, "tiletest:", err)
		return 1
	}
	// (go builds test2json on demand: -n says where its binary is)
	t2j, err := exec.Command("go", "tool", "-n", "test2json").Output()
	if err != nil {
		fmt.Fprintln(out, "tiletest: go tool -n test2json:", err)
		return 1
	}
	test2json := strings.TrimSpace(string(t2j))
	bins := filepath.Join(wd, ".tiletest") // (a dot: not one of ./...'s packages)
	if err := os.MkdirAll(bins, 0o755); err != nil {
		fmt.Fprintln(out, "tiletest:", err)
		return 1
	}
	defer os.RemoveAll(bins)

	g := &gotestRun{root: wd, env: env, store: st, out: out, mu: &sync.Mutex{}, scratch: &scratchWatch{dir: wd},
		runs: map[string][]*pkgRun{}, build: map[string][]string{}, split: map[string]int{}, verbose: tf.verbose, word: "shard"}
	var ivs []*invocation
	ok := true
	for i, p := range pkgs {
		if p.Error != nil {
			fmt.Fprintf(out, "FAIL\t%s\t%s\n", p.ImportPath, p.Error.Err)
			ok = false
			continue
		}
		if !p.hasTests() {
			fmt.Fprintf(out, "?   \t%s\t[no test files]\n", p.ImportPath)
			continue
		}
		bin := filepath.Join(bins, strconv.Itoa(i)+".test")
		build := exec.Command("go", append(append([]string{"test", "-c", "-vet=off", "-o", bin}, tf.build...), p.ImportPath)...)
		build.Dir, build.Env = wd, env
		if bout, err := build.CombinedOutput(); err != nil {
			fmt.Fprintf(out, "%sFAIL\t%s\t[build failed]\n", bout, p.ImportPath)
			ok = false
			continue
		}
		pv, err := tf.shards(out, p, bin, test2json, *shards, st, *name)
		if err != nil {
			fmt.Fprintf(out, "FAIL\t%s\t%v\n", p.ImportPath, err)
			ok = false
			continue
		}
		g.split[p.ImportPath] = len(pv)
		ivs = append(ivs, pv...)
	}
	var wg sync.WaitGroup
	t0 := time.Now()
	for _, iv := range ivs {
		wg.Add(1)
		go func() { defer wg.Done(); g.run(iv) }()
	}
	wg.Wait()
	if len(ivs) > 1 { // what the shards cost: wait-bound tests use little of the CPU they wait beside
		u, sy := g.cpu()
		fmt.Fprintf(out, "tiletest: %d shards in %.1fs on %d CPUs, CPU %.0fs user %.0fs sys; slowest: %s\n",
			len(ivs), time.Since(t0).Seconds(), runtime.NumCPU(), u.Seconds(), sy.Seconds(), strings.Join(g.slowestProcs(3), ", "))
	}
	if *storeAt != "" {
		if err := st.save(); err != nil {
			fmt.Fprintf(out, "tiletest: the store of test times %s: %v\n", st.path, err)
		}
	}
	for _, e := range g.errs {
		fmt.Fprintf(out, "tiletest: %s\n", e)
	}
	if s := g.scratch.report(); s != "" {
		fmt.Fprintln(out, "tiletest:", s)
	}
	if passed, _, _, _ := g.summary(); !passed || !ok {
		return 1
	}
	return 0
}

// shards lists p's tests from its binary and deals them into shards: the
// invocations that run them, each a test2json over the binary.
func (tf *tileFlags) shards(out io.Writer, p *goPkg, bin, test2json string, k int, st *store, tile string) ([]*invocation, error) {
	top, rest, simple := splitRun(tf.run)
	var names []string
	if simple {
		var err error
		if names, err = listTests(bin, p.Dir, top); err != nil {
			return nil, err
		}
		names = tf.dropSkipped(names)
	}
	how := "by the tests' recorded times"
	var parts [][]string
	switch {
	case !simple: // the whole pattern in one shard, as go test would run it
		parts, how = [][]string{nil}, "-run has subtest alternatives: one shard"
	case len(names) == 0:
		parts, how = [][]string{nil}, "no test matches"
	default:
		if k <= 0 {
			k = shardCount(len(names), runtime.NumCPU(), tf.race)
		}
		var provisional bool
		parts, provisional = lpt(names, max(1, min(k, len(names))), func(n string) (float64, bool) { return st.weight(p.ImportPath, n) })
		if provisional {
			how = "by name where a test has no recorded time"
		}
	}
	fmt.Fprintf(out, "%s: %s in %s of one test binary (%s)\n", p.ImportPath, plural(len(names), "test"), plural(len(parts), "shard"), how)
	var ivs []*invocation
	for i, part := range parts {
		re := tf.run
		if part != nil {
			re = anchored(part)
			if rest != "" {
				re += "/" + rest
			}
		}
		cmd := []string{test2json, "-t", "-p", p.ImportPath, bin, // (-t: the tests' times too)
			"-test.paniconexit0", "-test.timeout=" + tf.timeout, "-test.v=test2json"}
		if re != "" {
			cmd = append(cmd, "-test.run="+re)
		}
		if tf.skip != "" {
			cmd = append(cmd, "-test.skip="+tf.skip)
		}
		cmd = append(cmd, tf.test...)
		// (the run's own flags but -run, then the shard's, in one shard)
		again := strings.Join(tf.again, " ")
		if re != "" {
			again = strings.TrimSpace(again + " -run " + re)
		}
		ivs = append(ivs, &invocation{
			label: fmt.Sprintf("%s#%d/%d", p.ImportPath, i+1, len(parts)),
			pkgs:  []string{p.ImportPath}, part: i, parts: len(parts),
			cmd: cmd, dir: p.Dir, names: part,
			again: fmt.Sprintf("TILE_TEST_SHARDS=1 TILE_TEST_FLAGS='%s' hack/tile-check.sh %s", again, tile),
		})
	}
	return ivs, nil
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// listTests are the top-level tests, examples and fuzz targets of a test
// binary whose names match re, as it lists them (-test.list); benchmarks
// aside (no -bench: they don't run).
func listTests(bin, dir, re string) ([]string, error) {
	if re == "" {
		re = ".*"
	}
	cmd := exec.Command(bin, "-test.list", re)
	cmd.Dir, cmd.Env = dir, append(os.Environ(), "PWD="+dir)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%s -test.list: %v\n%s%s", filepath.Base(bin), err, out, stderr.String())
	}
	var names []string
	for _, l := range strings.Split(string(out), "\n") {
		l = strings.TrimSpace(l)
		for _, pre := range []string{"Test", "Example", "Fuzz"} {
			if strings.HasPrefix(l, pre) && !strings.ContainsAny(l, " \t/") {
				names = append(names, l)
				break
			}
		}
	}
	sort.Strings(names)
	return names, nil
}

// dropSkipped leaves out the tests a -skip without a subtest part skips
// whole: they run nowhere, so no shard owns them.
func (tf *tileFlags) dropSkipped(names []string) []string {
	if tf.skip == "" {
		return names
	}
	top, rest, simple := splitRun(tf.skip)
	if !simple || rest != "" {
		return names
	}
	re, err := regexp.Compile(top)
	if err != nil {
		return names // the binary says so
	}
	var kept []string
	for _, n := range names {
		if !re.MatchString(n) {
			kept = append(kept, n)
		}
	}
	return kept
}
