package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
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
