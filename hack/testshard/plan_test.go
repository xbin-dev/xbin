package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func testRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// The guard: with the committed plan and timings, CI's integration shards
// and its jobs run every integration test exactly once, its unit shards
// every package exactly once — under either profile, so a local
// `make integration` covers the same — and ci.yml runs each shard and job
// once, never an unsharded run beside them.
func TestShardsRunEveryTestOnce(t *testing.T) {
	root := testRoot(t)
	p, err := loadPlan(root)
	if err != nil {
		t.Fatal(err)
	}
	tm, err := loadTimings(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, profile := range []string{"ci", "local"} {
		if err := checkPartition(root, p, tm, profile, p.Shards); err != nil {
			t.Error(err)
		}
		if err := checkUnitPartition(root, tm, profile, p.UnitShards); err != nil {
			t.Error(err)
		}
		if err := checkAlone(root, p, tm, profile); err != nil {
			t.Error(err)
		}
	}
	if err := checkCI(root, p); err != nil {
		t.Error(err)
	}
}

// Every suite's tests come from its package (the plan lists real ones),
// and a suite's run filter keeps only what it matches.
func TestSuitesList(t *testing.T) {
	root := testRoot(t)
	p, err := loadPlan(root)
	if err != nil {
		t.Fatal(err)
	}
	lists, err := listSuites(root, p)
	if err != nil {
		t.Fatal(err)
	}
	if got := lists["term"]; len(got) == 0 {
		t.Fatal("suite term lists nothing")
	} else {
		for _, n := range got {
			if !slices.ContainsFunc([]string{"TestConfined", "TestTermMountPoints", "TestPartitionLayer", "TestFreshHome", "TestSessionDirSw", "TestAgentDiffStays", "TestReadableTileSwap", "TestTermHome", "TestRefusedStart", "TestEncHome", "TestTermHarness", "TestAgentDoorIsolated"},
				func(prefix string) bool { return strings.HasPrefix(n, prefix) }) {
				t.Errorf("suite term holds %s, which its run filter excludes", n)
			}
		}
	}
	if got := lists["isolated-emulate"]; !reflect.DeepEqual(got, []string{"TestVM"}) {
		t.Errorf("isolated-emulate = %v, want [TestVM]", got)
	}
}

// What go test runs and lists: Test/Fuzz with the testing signature (also
// under a renamed import), examples with output; not TestMain, Testing…, a
// wrong signature, a method, or an example without output.
func TestTestNames(t *testing.T) {
	dir := t.TempDir()
	write := func(name, src string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a_test.go", `package a
import "testing"
func TestMain(m *testing.M) {}
func TestA(t *testing.T) {}
func Test(t *testing.T) {}
func Test_b(t *testing.T) {}
func Testing(t *testing.T) {}
func TestWrong(b *testing.B) {}
func TestTwo(t *testing.T, x int) {}
func FuzzF(f *testing.F) {}
func BenchmarkX(b *testing.B) {}
type s struct{}
func (s) TestMethod(t *testing.T) {}
func ExampleRuns() {
	// Output: x
}
func ExampleSilent() {}
`)
	write("b_test.go", `package a_test
import tt "testing"
func TestRenamed(t *tt.T) {}
func ExampleEmpty() {
	// Output:
}
`)
	got, err := testNames(dir, []string{"a_test.go", "b_test.go"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"ExampleEmpty", "ExampleRuns", "FuzzF", "Test", "TestA", "TestRenamed", "Test_b"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("testNames = %v, want %v", got, want)
	}
}

// The split is deterministic, balances the measured, and a test without a
// time lands by its hash without moving any other.
func TestAssign(t *testing.T) {
	var units []unit
	w := map[string]float64{}
	for i := 0; i < 20; i++ {
		u := unit{"s", fmt.Sprintf("Test%02d", i)}
		units = append(units, u)
		w[u.key()] = float64(i + 1)
	}
	a := assign(units, 4, w, map[string]float64{"s": 5})
	if b := assign(units, 4, w, map[string]float64{"s": 5}); !reflect.DeepEqual(a, b) {
		t.Fatal("two splits of the same input differ")
	}
	loads := make([]float64, 4)
	for i, sh := range a {
		for _, u := range sh {
			loads[i] += w[u.key()]
		}
	}
	lo, hi := loads[0], loads[0]
	for _, l := range loads {
		lo, hi = min(lo, l), max(hi, l)
	}
	if hi-lo > 20 { // the largest single test
		t.Errorf("unbalanced: %v", loads)
	}
	more := append(append([]unit(nil), units...), unit{"s", "TestNew"}, unit{"t", "TestOther"})
	c := assign(more, 4, w, map[string]float64{"s": 5})
	for i := range a {
		var kept []unit
		for _, u := range c[i] {
			if _, ok := w[u.key()]; ok {
				kept = append(kept, u)
			}
		}
		if !reflect.DeepEqual(kept, a[i]) {
			t.Errorf("shard %d changed when unmeasured tests were added: %v → %v", i+1, a[i], kept)
		}
	}
}

// Timings read the shard headers and top-level results, raw or in
// `gh run view --log`'s form, and unit packages' ok lines.
func TestReadTimings(t *testing.T) {
	log := strings.Join([]string{
		"integration 1/4\tRun make integration SHARD=1/4\t\ufeff2026-10-01T09:24:36.1602455Z === testshard: suite test (3 tests, ~40s): go test -tags=integration ./test/",
		"integration 1/4\tRun make integration SHARD=1/4\t2026-10-01T09:24:40.0000000Z --- PASS: TestA (12.50s)",
		"integration 1/4\tRun make integration SHARD=1/4\t2026-10-01T09:24:40.0000000Z     --- PASS: TestA/sub (2.00s)",
		"2026-10-01T09:24:41.0000000Z --- SKIP: TestB (0.00s)",
		"=== testshard: suite broker (1 tests, ~5s): go test ./internal/broker/",
		"--- FAIL: TestC (3.25s)",
		"=== testshard: suite unit (2 tests, ~0s): go test a b",
		"ok  \tgithub.com/xbin-dev/xbin/internal/auth\t12.188s",
		"--- PASS: TestIgnoredInUnit (1.00s)",
		"=== testshard: suite test (1 tests, ~80s): (cd ./test/ &&  /x/test.test -test.v=true '-test.run=^(TestPar)$')",
		"--- PASS: TestPar (0.00s)",
		"=== testshard: suite test: ok in 82s",
	}, "\n")
	got := map[string]float64{}
	if err := readTimings(strings.NewReader(log), got); err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{"test/TestA": 12.5, "test/TestB": 0, "broker/TestC": 3.25, "unit/github.com/xbin-dev/xbin/internal/auth": 12.188, "test/TestPar": 81}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("readTimings = %v, want %v", got, want)
	}
}

func TestSplitTop(t *testing.T) {
	for _, c := range []struct{ in, top, rest string }{
		{"^(A|B)$/^(x|y)$", "^(A|B)$", "^(x|y)$"},
		{"^A$", "^A$", ""},
		{"[/]x/y", "[/]x", "y"},
		{`a\/b/c`, `a\/b`, "c"},
	} {
		top, rest, _ := splitTop(c.in)
		if top != c.top || rest != c.rest {
			t.Errorf("splitTop(%q) = %q, %q; want %q, %q", c.in, top, rest, c.top, c.rest)
		}
	}
}

// A local run's processes (sched.go) run every test of every suite exactly
// once — whatever the machine's size, under either profile, with or without
// times — and an alone test is a process of its own.
func TestLocalItemsRunEveryTestOnce(t *testing.T) {
	root := testRoot(t)
	p, err := loadPlan(root)
	if err != nil {
		t.Fatal(err)
	}
	tm, err := loadTimings(root)
	if err != nil {
		t.Fatal(err)
	}
	lists, err := listSuites(root, p)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []map[string]float64{floor(tm["local"]), floor(tm["ci"]), {}} {
		for _, slots := range []int{1, 4, 16, 192, 1000} {
			items := localItems(p, lists, w, slots)
			if err := checkItems(p, lists, items); err != nil {
				t.Errorf("%d slots: %v", slots, err)
			}
			for _, it := range items {
				for _, n := range it.tests {
					if !slices.Contains(lists[it.suite.Name], n) {
						t.Errorf("%d slots: item %s holds %s, not its suite's", slots, it, n)
					}
				}
			}
		}
	}
}

// Grouping: long tests and unmeasured ones alone, short ones packed into
// chunks within their suite, longest first, deterministic; checkItems
// catches a test run twice or never.
func TestLocalItems(t *testing.T) {
	p := &plan{Suites: []suite{{Name: "a", Startup: 1}, {Name: "b", Startup: -1}}, Alone: []string{"^a/TestSlowAlone$"}}
	lists := map[string][]string{
		"a": {"TestSlowAlone", "TestLong", "TestS1", "TestS2", "TestS3", "TestNew"},
		"b": {"TestB1", "TestB2"},
	}
	w := map[string]float64{"a/TestSlowAlone": 30, "a/TestLong": 50, "a/TestS1": 1, "a/TestS2": 1, "a/TestS3": 1, "b/TestB1": 0.5, "b/TestB2": 0.5}
	items := localItems(p, lists, w, 4) // total 89 s: chunks of max(3, 89/4/3) ≈ 7.4 s
	if err := checkItems(p, lists, items); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, it := range items {
		got = append(got, fmt.Sprintf("%s:%s:%v", it.suite.Name, strings.Join(it.tests, "+"), it.alone))
	}
	want := []string{"a:TestSlowAlone:true", "a:TestLong:false", "a:TestNew:false", "a:TestS1+TestS2+TestS3:false", "b:TestB1+TestB2:false"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("items = %v, want %v", got, want)
	}
	if again := localItems(p, lists, w, 4); !reflect.DeepEqual(fmt.Sprint(again), fmt.Sprint(items)) {
		t.Error("two groupings of the same input differ")
	}
	twice := append(items, &item{id: 99, suite: &p.Suites[1], tests: []string{"TestB1"}})
	if err := checkItems(p, lists, twice); err == nil || !strings.Contains(err.Error(), "b/TestB1 runs 2 times") {
		t.Errorf("a test in two processes: %v", err)
	}
	if err := checkItems(p, lists, items[1:]); err == nil || !strings.Contains(err.Error(), "a/TestSlowAlone runs 0 times") {
		t.Errorf("a test in none: %v", err)
	}
}

// A test process's command line runs exactly its tests: an anchored,
// quoted -test.run, the suite's skip and timeout.
func TestItemArgs(t *testing.T) {
	s := &suite{Name: "x", Skip: "^TestA$/^vm$", Timeout: "30m"}
	got := itemArgs(&item{suite: s, tests: []string{"TestA", "Test_b.c"}})
	want := []string{"-test.paniconexit0", "-test.v=true", "-test.count=1", "-test.timeout=30m", `-test.run=^(TestA|Test_b\.c)$`, "-test.skip=^TestA$/^vm$"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("itemArgs = %q, want %q", got, want)
	}
}

// The token pool: tokens are taken whole or not at all, a run's are held
// until released, two runs see each other, and a block's CPUs read held
// while someone holds it.
func TestPool(t *testing.T) {
	dir := t.TempDir()
	a, err := openPool(dir, 4, 0, [][]int{{3}, {2}})
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	b, err := openPool(dir, 4, 0, [][]int{{3}, {2}})
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	if n, want := a.runs(); n != 2 || want {
		t.Errorf("runs = %d, %v; want 2, false", n, want)
	}
	b.setWant(true)
	if _, want := a.runs(); !want {
		t.Error("a doesn't see b wanting")
	}
	t3 := a.take(3)
	if len(t3) != 3 {
		t.Fatalf("took %d of 3", len(t3))
	}
	if b.take(2) != nil {
		t.Error("b took 2 of the 1 left")
	}
	t1 := b.take(1)
	if len(t1) != 1 {
		t.Fatal("b couldn't take the last one")
	}
	t3.release()
	if t2 := b.take(2); len(t2) != 2 {
		t.Error("released tokens aren't free")
	} else {
		t2.release()
	}
	t1.release()
	// process slots: a run of 2, the third start waits
	c, err := openPool(t.TempDir(), 8, 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	p1, p2 := c.take(1), c.take(1)
	if p1 == nil || p2 == nil || c.take(1) != nil {
		t.Errorf("process slots: %v %v, and a third", p1, p2)
	}
	p1.release()
	if p3 := c.take(3); len(p3) != 4 {
		t.Errorf("a freed process slot and 3 tokens: %d files", len(p3))
	}
	p2.release()
	cpus, f := a.takeBlock()
	if f == nil || !reflect.DeepEqual(cpus, []int{3}) {
		t.Fatalf("takeBlock = %v", cpus)
	}
	if h := b.heldCPUs(); !h[3] || h[2] {
		t.Errorf("held CPUs = %v, want 3 only", h)
	}
	if c2, f2 := b.takeBlock(); f2 == nil || !reflect.DeepEqual(c2, []int{2}) {
		t.Errorf("the second block = %v", c2)
	} else {
		_ = f2.Close()
	}
	_ = f.Close()
	if h := b.heldCPUs(); len(h) != 0 {
		t.Errorf("held CPUs after release = %v", h)
	}
}

func TestCPUList(t *testing.T) {
	for _, c := range []struct {
		in   []int
		want string
	}{{[]int{0, 1, 2, 3, 8, 10, 11}, "0-3,8,10-11"}, {[]int{5}, "5"}, {[]int{3, 1, 2}, "1-3"}} {
		if got := cpuList(c.in); got != c.want {
			t.Errorf("cpuList(%v) = %q, want %q", c.in, got, c.want)
		}
		back, err := parseCPUList(c.want)
		if err != nil || cpuList(back) != c.want {
			t.Errorf("parseCPUList(%q) = %v, %v", c.want, back, err)
		}
	}
	// blocks: whole cores from the top, never past a quarter of the CPUs
	all := make([]int, 64)
	for i := range all {
		all[i] = i
	}
	bl := aloneBlocks(all, 8, 4)
	if len(bl) != 2 {
		t.Fatalf("aloneBlocks(64 CPUs, 8, 4) = %v: want 2 blocks (a quarter of 64)", bl)
	}
	seen := map[int]bool{}
	for _, b := range bl {
		if len(b) < 8 {
			t.Errorf("block %v is short", b)
		}
		for _, c := range b {
			if seen[c] {
				t.Errorf("CPU %d in two blocks", c)
			}
			seen[c] = true
		}
	}
}

// The test-result lines a process's log is read for.
func TestReadItemLog(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "x.log")
	if err := os.WriteFile(log, []byte(strings.Join([]string{
		"=== RUN   TestA",
		"--- PASS: TestA (1.50s)",
		"    --- FAIL: TestA/sub (0.10s)",
		"--- SKIP: TestB (0.00s)",
		"--- FAIL: TestStray (2.00s)",
		"panic: boom",
	}, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	r := &itemResult{it: &item{suite: &suite{Name: "s"}, tests: []string{"TestA", "TestB", "TestC"}}, log: log, results: map[string]string{}, secs: map[string]float64{}}
	readItemLog(r)
	if r.results["TestA"] != "PASS" || r.results["TestB"] != "SKIP" || r.secs["TestA"] != 1.5 {
		t.Errorf("results %v, secs %v", r.results, r.secs)
	}
	if !reflect.DeepEqual(r.missing, []string{"TestC"}) || !reflect.DeepEqual(r.extra, []string{"TestStray"}) || !r.panicked || !r.failed() {
		t.Errorf("missing %v, extra %v, panicked %v, failed %v", r.missing, r.extra, r.panicked, r.failed())
	}
}

// CHANGED: what a suite reads — its packages' files and testdata, their
// embedded files, its path inputs — and nothing beside.
func TestClaims(t *testing.T) {
	c := &claims{dirs: map[string]bool{"internal/a": true, ".": true}, files: map[string]bool{"web/x.js": true}, prefixes: []string{"examples/"}}
	for f, want := range map[string]bool{
		"internal/a/a.go":               true,
		"internal/a/testdata/deep/x":    true,
		"internal/a/sub/b.go":           false, // another package's
		"web/x.js":                      true,  // embedded
		"web/y.js":                      false,
		"examples/counter-go/main.go":   true,
		"root.go":                       true, // the module root's package
		"plans/x.md":                    false,
		"internal/b/testdata/a/../x.go": false,
	} {
		if got := c.reads(f); got != want {
			t.Errorf("reads(%q) = %v, want %v", f, got, want)
		}
	}
	if !hasPrefix("go.sum", global) || !hasPrefix("hack/testshard/local.go", global) || hasPrefix("internal/x.go", global) {
		t.Error("the global list")
	}
}
