package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
)

func TestParseTileFlags(t *testing.T) {
	tf, err := parseTileFlags(strings.Fields("-race -count=1 -run TestX/y -skip=TestZ -v --cpu 1,2 -timeout 30m -short=false -tags a,b -vet=off ./..."))
	if err != nil {
		t.Fatal(err)
	}
	want := &tileFlags{
		build: []string{"-race=true", "-tags=a,b"},
		test:  []string{"-test.count=1", "-test.cpu=1,2", "-test.short=false"},
		run:   "TestX/y", skip: "TestZ", timeout: "30m", tags: "a,b", verbose: true, race: true, pkgs: []string{"./..."},
		again: []string{"-race", "-count=1", "-skip=TestZ", "-v", "-cpu=1,2", "-timeout=30m", "-short=false", "-tags=a,b", "-vet=off"},
	}
	if !reflect.DeepEqual(tf, want) {
		t.Errorf("got %+v\nwant %+v", tf, want)
	}
	if tf, _ := parseTileFlags(nil); tf.timeout != "10m0s" || !reflect.DeepEqual(tf.pkgs, []string{"./..."}) {
		t.Errorf("no flags: go test's 10m and ./..., got %+v", tf)
	}
	for _, bad := range []string{"-cover", "-bench .", "-json", "-run"} {
		if _, err := parseTileFlags(strings.Fields(bad)); err == nil {
			t.Errorf("%s: a sharded run doesn't take it, yet no error", bad)
		}
	}
}

// As the testing package splits -run: the first slash outside brackets
// and parentheses; alternatives that each carry a subtest part are no
// single top-level pattern.
func TestSplitRun(t *testing.T) {
	for _, c := range []struct {
		in, top, rest string
		simple        bool
	}{
		{"TestA", "TestA", "", true},
		{"TestA|TestB", "TestA|TestB", "", true},
		{"TestA/sub", "TestA", "sub", true},
		{"TestA/x/y", "TestA", "x/y", true},
		{"[/]x/y", "[/]x", "y", true},
		{"(a/b)/c", "(a/b)", "c", true},
		{`a\/b/c`, `a\/b`, "c", true},
		{"TestA/x|TestB/y", "TestA", "x|TestB/y", false},
	} {
		top, rest, simple := splitRun(c.in)
		if top != c.top || rest != c.rest || simple != c.simple {
			t.Errorf("%q: got %q %q %v, want %q %q %v", c.in, top, rest, simple, c.top, c.rest, c.simple)
		}
	}
}

// A shard that names its tests: one it never finished, and one that ran
// there without being its own, are each its failure.
func TestShardAccounting(t *testing.T) {
	x := newPkgRun("p", &invocation{names: []string{"TestA", "TestB", "TestC"}})
	x.tests["TestA"] = &testState{result: "pass"}
	x.tests["TestA/sub"] = &testState{result: "pass"}
	x.tests["TestB"] = &testState{} // started, never ended
	x.tests["TestD"] = &testState{result: "pass"}
	x.order = []string{"TestA", "TestA/sub", "TestB", "TestD"}
	if u := x.unfinished(); !reflect.DeepEqual(u, []string{"TestB", "TestC"}) {
		t.Errorf("unfinished %v", u)
	}
	if s := x.strays(); !reflect.DeepEqual(s, []string{"TestD"}) {
		t.Errorf("strays %v", s)
	}
	if u, s := newPkgRun("p", &invocation{}).unfinished(), newPkgRun("p", &invocation{}).strays(); u != nil || s != nil {
		t.Errorf("an invocation that names no tests owes none: %v %v", u, s)
	}
}

// A name's runs each count: one that failed fails it whatever came after,
// its time is the runs' mean, it counts once among the tests (and the
// failed ones), and a test with fewer runs than its shard's others did not
// finish.
func TestRepeatedRunsAccounting(t *testing.T) {
	x := newPkgRun("p", &invocation{names: []string{"TestA", "TestB", "TestC"}})
	for _, ev := range []testEvent{
		{Action: "run", Test: "TestA"}, {Action: "output", Test: "TestA", Output: "a1\n"}, {Action: "fail", Test: "TestA", Elapsed: 3},
		{Action: "run", Test: "TestB"}, {Action: "pass", Test: "TestB", Elapsed: 1},
		{Action: "run", Test: "TestC"}, {Action: "run", Test: "TestC/x"}, {Action: "skip", Test: "TestC/x"}, {Action: "pass", Test: "TestC", Elapsed: 2},
		{Action: "run", Test: "TestA"}, {Action: "output", Test: "TestA", Output: "a2\n"}, {Action: "pass", Test: "TestA", Elapsed: 1},
		{Action: "run", Test: "TestB"}, {Action: "output", Test: "TestB", Output: "b2, then the process died\n"},
	} {
		x.see(ev)
	}
	a := x.tests["TestA"]
	if a.result != "fail" || len(a.failed) != 1 || a.failed[0].n != 1 || !reflect.DeepEqual(a.failed[0].out, []string{"a1\n"}) {
		t.Errorf("TestA failed in run 1 of 2: result %q, failed runs %+v", a.result, a.failed)
	}
	if want := map[string]float64{"TestA": 2, "TestB": 1, "TestC": 2}; !reflect.DeepEqual(x.topTimes, want) {
		t.Errorf("times %v, want each test's mean per run %v", x.topTimes, want)
	}
	if x.nTests != 3 || x.testFails != 1 {
		t.Errorf("nTests %d testFails %d, want 3 tests, 1 failed", x.nTests, x.testFails)
	}
	if u := x.unfinished(); !reflect.DeepEqual(u, []string{"TestB", "TestC"}) {
		t.Errorf("unfinished %v: TestB was in its second run, TestC never had one", u)
	}
	var b strings.Builder
	(&gotestRun{}).writeFailure(&b, x)
	if want := "    (TestA: run 1 of 2)\na1\n    (TestB: run 2 of 2)\nb2, then the process died\n"; !strings.HasPrefix(b.String(), want) {
		t.Errorf("shown:\n%s\nwant first:\n%s", b.String(), want)
	}
}

// tinyModule writes a module of one package with these test files' bodies
// (after the package clause and a mark helper) and chdirs into it; each
// test calls mark(name), which appends to the file it returns.
func tinyModule(t *testing.T, tests string) (marks string) {
	t.Helper()
	dir := t.TempDir()
	marks = filepath.Join(dir, "marks")
	files := map[string]string{
		"go.mod": "module example.com/tt\n\ngo 1.24\n",
		"tt.go":  "package tt\n",
		"tt_test.go": `package tt

import (
	"fmt"
	"os"
	"testing"
	"time"
)

var _ = time.Second

func mark(name string) {
	f, err := os.OpenFile(os.Getenv("TT_MARKS"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		panic(err)
	}
	fmt.Fprintln(f, name)
	f.Close()
}
` + tests,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TT_MARKS", marks)
	t.Setenv("GOWORK", "off")
	t.Chdir(dir)
	return marks
}

func readMarks(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	m := strings.Fields(string(b))
	sort.Strings(m)
	return m
}

const passingTests = `
func TestA(t *testing.T) { mark("TestA") }
func TestB(t *testing.T) { mark("TestB") }
func TestC(t *testing.T) { mark("TestC") }
func TestD(t *testing.T) { mark("TestD") }
func TestE(t *testing.T) { mark("TestE"); time.Sleep(50 * time.Millisecond) }
func TestSub(t *testing.T) {
	t.Run("x", func(t *testing.T) { mark("TestSub/x") })
	t.Run("y", func(t *testing.T) { mark("TestSub/y") })
}
func ExampleG() {
	mark("ExampleG")
	fmt.Println("g")
	// Output: g
}
func FuzzH(f *testing.F) {
	f.Add(1)
	f.Fuzz(func(t *testing.T, n int) { mark("FuzzH") })
}
func BenchmarkI(b *testing.B) { mark("BenchmarkI") }
`

// Every test, example and fuzz seed of the package runs once, in one of
// the shards of one binary; benchmarks don't (no -bench). The tests' times
// are kept, and the next run places the tests by them.
func TestTileShardsRunEveryTestOnce(t *testing.T) {
	marks := tinyModule(t, passingTests)
	stPath := filepath.Join(t.TempDir(), "times.json")
	var out bytes.Buffer
	if rc := tileTestMain([]string{"-shards", "3", "-store", stPath, "--", "./..."}, &out); rc != 0 {
		t.Fatalf("exit %d:\n%s", rc, out.String())
	}
	if secs := loadStore(stPath).Times["example.com/tt"]["TestE"]; secs < 0.05 {
		t.Errorf("TestE's time kept as %v, want its 50 ms", secs)
	}
	if !strings.Contains(out.String(), "(by name where a test has no recorded time)") {
		t.Errorf("a first run has no times:\n%s", out.String())
	}
	out.Reset()
	if rc := tileTestMain([]string{"-shards", "3", "-store", stPath, "--", "./..."}, &out); rc != 0 ||
		!strings.Contains(out.String(), "(by the tests' recorded times)") {
		t.Errorf("a second run places the tests by their times (exit %d):\n%s", rc, out.String())
	}
	os.Remove(marks)
	out.Reset()
	if rc := tileTestMain([]string{"-shards", "3", "--", "./..."}, &out); rc != 0 {
		t.Fatalf("exit %d:\n%s", rc, out.String())
	}
	want := []string{"ExampleG", "FuzzH", "TestA", "TestB", "TestC", "TestD", "TestE", "TestSub/x", "TestSub/y"}
	if got := readMarks(t, marks); !reflect.DeepEqual(got, want) {
		t.Errorf("ran %v, want each of %v once", got, want)
	}
	for _, s := range []string{"example.com/tt: 8 tests in 3 shards of one test binary", "ok  \texample.com/tt\t", "[3 shards]"} {
		if !strings.Contains(out.String(), s) {
			t.Errorf("no %q in:\n%s", s, out.String())
		}
	}
}

// -run narrows the list (a subtest part rides along), -skip drops what it
// skips whole, -count reaches the binary.
func TestTileShardsTakeGoTestFlags(t *testing.T) {
	marks := tinyModule(t, passingTests)
	var out bytes.Buffer
	if rc := tileTestMain([]string{"--", "-run", "TestSub/x|TestA", "-count=2", "./..."}, &out); rc != 0 {
		t.Fatalf("exit %d:\n%s", rc, out.String())
	}
	if got, want := readMarks(t, marks), []string{"TestA", "TestA", "TestSub/x", "TestSub/x"}; !reflect.DeepEqual(got, want) {
		t.Errorf("-run TestSub/x|TestA -count=2 ran %v, want %v", got, want)
	}
	os.Remove(marks)
	out.Reset()
	if rc := tileTestMain([]string{"-shards", "2", "--", "-run", "Test", "-skip", "TestB|TestSub", "./..."}, &out); rc != 0 {
		t.Fatalf("exit %d:\n%s", rc, out.String())
	}
	if got, want := readMarks(t, marks), []string{"TestA", "TestC", "TestD", "TestE"}; !reflect.DeepEqual(got, want) {
		t.Errorf("-run Test -skip TestB|TestSub ran %v, want %v", got, want)
	}
	if !strings.Contains(out.String(), "example.com/tt: 4 tests in 2 shards") {
		t.Errorf("the skipped tests are in no shard's list:\n%s", out.String())
	}
}

// A failing test fails the run with its shard's output; a shard whose
// binary dies (a panic) names the tests it never finished, and the other
// shard's output stays out of it.
func TestTileShardFailures(t *testing.T) {
	tinyModule(t, `
func TestA(t *testing.T) { mark("TestA"); t.Log("A's quiet log") }
func TestBoom(t *testing.T) { panic("boom") }
func TestC(t *testing.T) { t.Error("C failed, as told") }
func TestFail(t *testing.T) { mark("TestFail") }
`)
	var out bytes.Buffer
	// equal weights, by name: shard 1 TestA TestC, shard 2 TestBoom TestFail
	rc := tileTestMain([]string{"-shards", "2", "--", "./..."}, &out)
	o := out.String()
	if rc == 0 {
		t.Fatalf("a failing and a panicking test, exit 0:\n%s", o)
	}
	for _, s := range []string{"C failed, as told", "panic: boom", "shard 2/2 ended before 1 of its tests had finished: TestFail",
		"again: TILE_TEST_SHARDS=1 TILE_TEST_FLAGS='-run ^(TestBoom|TestFail)$' hack/tile-check.sh", "FAIL\texample.com/tt\t"} {
		if !strings.Contains(o, s) {
			t.Errorf("no %q in:\n%s", s, o)
		}
	}
	if strings.Contains(o, "A's quiet log") {
		t.Errorf("a passing test's output shown:\n%s", o)
	}
}

// A test and a subtest that fail in the first of two runs (-count=2) and
// pass in the second, beside one that passes both.
const failsInRunOne = `
var flaky, sub int
func TestFlaky(t *testing.T) {
	flaky++
	t.Logf("flaky log %d", flaky)
	if flaky == 1 {
		t.Error("the first run fails")
	}
}
func TestSub(t *testing.T) {
	sub++
	t.Run("x", func(t *testing.T) {
		t.Logf("sub log %d", sub)
		if sub == 1 {
			t.Error("the subtest's first run fails")
		}
	})
}
func TestOK(t *testing.T) { t.Log("OK's quiet log") }
`

// A name that runs more than once in a process (-count=N, -cpu 1,2) failed
// when any of its runs did, and the report shows the run that failed,
// saying which of how many — not the later run that passed, not nothing.
// Both consumers of the event stream: tile-check's shards (test2json over
// a test binary) and make check's go test -json.
func TestAFailedRunOfManyIsShown(t *testing.T) {
	dir := filepath.Dir(tinyModule(t, failsInRunOne))
	want := []string{"    (TestFlaky: run 1 of 2)\n", "the first run fails", "flaky log 1", "--- FAIL: TestFlaky",
		"    (TestSub/x: run 1 of 2)\n", "the subtest's first run fails", "sub log 1", "FAIL\texample.com/tt\t"}
	notWant := []string{"flaky log 2", "sub log 2", "OK's quiet log", "--- PASS"}
	check := func(how, o string) {
		t.Helper()
		for _, s := range want {
			if !strings.Contains(o, s) {
				t.Errorf("%s: no %q in:\n%s", how, s, o)
			}
		}
		for _, s := range notWant {
			if strings.Contains(o, s) {
				t.Errorf("%s: a passing run's %q shown:\n%s", how, s, o)
			}
		}
	}

	var out bytes.Buffer
	if rc := tileTestMain([]string{"-shards", "2", "--", "-count=2", "./..."}, &out); rc == 0 {
		t.Errorf("tile-check: a run failed, exit 0:\n%s", out.String())
	}
	check("tile-check", out.String())

	out.Reset()
	g := &gotestRun{root: dir, env: os.Environ(), store: &store{Splits: map[string]*pkgSplit{}, Times: map[string]map[string]float64{}},
		out: &out, mu: &sync.Mutex{}, scratch: &scratchWatch{dir: dir}, runs: map[string][]*pkgRun{}, build: map[string][]string{}}
	g.run(&invocation{label: "light", pkgs: []string{"example.com/tt"}, pass: []string{"-count=2"}, parts: 1})
	if ok, _, _, _ := g.summary(); ok {
		t.Errorf("make check: a run failed, yet passed:\n%s", out.String())
	}
	check("make check", out.String())
}

// A shard whose process died in a later run of -count=2 names the test
// that had not had that run yet as unfinished, though an earlier run of it
// ended: TestBoom panics in the second run, so TestC ran once, not twice.
func TestTileShardUnfinishedUnderCount(t *testing.T) {
	tinyModule(t, `
var runsA int
func TestA(t *testing.T) { runsA++ }
func TestBoom(t *testing.T) {
	if runsA == 2 {
		panic("boom in the second run")
	}
}
func TestC(t *testing.T) {}
`)
	var out bytes.Buffer
	rc := tileTestMain([]string{"-shards", "1", "--", "-count=2", "./..."}, &out)
	o := out.String()
	if rc == 0 {
		t.Fatalf("a panicking run, exit 0:\n%s", o)
	}
	for _, s := range []string{"panic: boom in the second run", "    (TestBoom: run 2 of 2)\n", "shard 1/1 ended before 1 of its tests had finished: TestC)"} {
		if !strings.Contains(o, s) {
			t.Errorf("no %q in:\n%s", s, o)
		}
	}
}

// An example runs once whatever -count and -cpu say (go test repeats tests
// and fuzz seeds, not examples), so its one run beside the others' two is
// all of its runs: a shard that holds one passes under -count=2 and under
// -cpu 1,2 — "fewer runs than the others" would name it unfinished.
func TestTileShardExampleRunsOnceUnderCount(t *testing.T) {
	for _, flag := range []string{"-count=2", "-cpu=1,2"} {
		marks := tinyModule(t, passingTests)
		var out bytes.Buffer
		if rc := tileTestMain([]string{"-shards", "1", "--", flag, "./..."}, &out); rc != 0 {
			t.Fatalf("%s: every test passed, exit %d:\n%s", flag, rc, out.String())
		}
		b, _ := os.ReadFile(marks)
		if n := strings.Count(string(b), "ExampleG\n"); n != 1 {
			t.Errorf("%s: the example ran %d times, want 1 (go test's rule changed?)", flag, n)
		}
		if n := strings.Count(string(b), "TestA\n"); n != 2 {
			t.Errorf("%s: TestA ran %d times, want 2", flag, n)
		}
	}
}

// Three shards per CPU (the ones taskset leaves) from four CPUs, one per
// CPU below four, at most maxShards and never more than the tests; -race,
// one per four CPUs (shardCount says why).
func TestShardCount(t *testing.T) {
	for _, c := range []struct {
		n, cpus int
		race    bool
		want    int
	}{
		{1298, 192, false, 48}, {1298, 16, false, 48}, {1298, 8, false, 24}, {1298, 4, false, 12}, {1298, 3, false, 3},
		{1298, 2, false, 2}, {1298, 1, false, 1}, {3, 192, false, 3}, {5, 4, false, 5},
		{1298, 192, true, 48}, {1298, 16, true, 4}, {1298, 4, true, 1}, {1298, 2, true, 1},
	} {
		if got := shardCount(c.n, c.cpus, c.race); got != c.want {
			t.Errorf("shardCount(%d tests, %d CPUs, race %v) = %d, want %d", c.n, c.cpus, c.race, got, c.want)
		}
	}
}
