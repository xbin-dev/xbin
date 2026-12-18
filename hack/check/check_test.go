package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"testing"
)

// Every test lands in exactly one part, the heaviest first onto the
// lightest part, and the same names and weights give the same parts.
func TestLPTDealsEveryTestOnce(t *testing.T) {
	w := map[string]float64{"TestA": 5, "TestB": 4, "TestC": 3, "TestD": 3, "TestE": 1}
	names := []string{"TestA", "TestB", "TestC", "TestD", "TestE", "TestF"}
	weight := func(n string) (float64, bool) { v, ok := w[n]; return v, ok }
	parts, provisional := lpt(names, 3, weight)
	if !provisional {
		t.Error("TestF has no time: the split is provisional")
	}
	seen := map[string]int{}
	for _, p := range parts {
		for _, n := range p {
			seen[n]++
		}
	}
	for _, n := range names {
		if seen[n] != 1 {
			t.Errorf("%s is in %d parts", n, seen[n])
		}
	}
	want := [][]string{{"TestA", "TestF"}, {"TestB", "TestE"}, {"TestC", "TestD"}}
	if !reflect.DeepEqual(parts, want) {
		t.Errorf("parts %v, want %v", parts, want)
	}
	again, _ := lpt(names, 3, weight)
	if !reflect.DeepEqual(again, parts) {
		t.Errorf("a second split differs: %v", again)
	}
}

// Part 0 skips exactly what the other parts run: between them, every
// test, example and fuzz seed, once.
func TestPartFlagsComplement(t *testing.T) {
	parts := [][]string{{"TestA", "TestB"}, {"TestC"}, {"TestD", "TestE"}}
	all := []string{"TestA", "TestB", "TestC", "TestD", "TestE", "ExampleX", "TestUnlisted"}
	runs := map[string]int{}
	for i := range parts {
		f := partFlags(parts, i, "", "")
		re := regexp.MustCompile(f[1])
		for _, n := range all {
			if (f[0] == "-run") == re.MatchString(n) {
				runs[n]++
			}
		}
	}
	for _, n := range all {
		if runs[n] != 1 {
			t.Errorf("%s runs %d times", n, runs[n])
		}
	}
	if f := partFlags([][]string{{"TestA"}}, 0, "", ""); f != nil {
		t.Errorf("a package in one part takes no flags: %v", f)
	}
}

// A kept split survives new times; a changed test list or a provisional
// split with every time known is made again.
func TestStoreKeepsASplit(t *testing.T) {
	st := loadStore(filepath.Join(t.TempDir(), "s.json"))
	pkg := "example.com/p"
	tests := []string{"TestA", "TestB", "TestC", "TestD"}
	first := st.split(pkg, tests, 8, 0.15) // no times: 0.1 s each, three parts
	if len(first) != 3 || !st.Splits[pkg].Provisional {
		t.Fatalf("first split %v (provisional %v)", first, st.Splits[pkg].Provisional)
	}
	for i, n := range tests {
		st.record(pkg, n, float64(i+1))
	}
	second := st.split(pkg, tests, 8, 0.15)
	if st.Splits[pkg].Provisional {
		t.Error("a split with every time known is not provisional")
	}
	st.record(pkg, "TestA", 100)
	if third := st.split(pkg, tests, 8, 0.15); !reflect.DeepEqual(third, second) {
		t.Errorf("new times moved a kept split: %v → %v", second, third)
	}
	if fourth := st.split(pkg, append(tests, "TestE"), 8, 0.15); reflect.DeepEqual(fourth, second) {
		t.Error("a new test kept the old split")
	}
	if err := st.save(); err != nil {
		t.Fatal(err)
	}
	if back := loadStore(st.path); !reflect.DeepEqual(back.Splits, st.Splits) {
		t.Error("the store doesn't round-trip")
	}
}

func TestIsTestFunc(t *testing.T) {
	src := `package p
import "testing"
func TestMain(m *testing.M) {}
func TestOne(t *testing.T) {}
func Testlower(t *testing.T) {}
func Test(t *testing.T) {}
func TestHelper(t *testing.T, x int) {}
func TestB(b *testing.B) {}
func BenchmarkX(b *testing.B) {}
func TestÜber(t *testing.T) {}
`
	f, err := parser.ParseFile(token.NewFileSet(), "p_test.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range f.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && isTestFunc(fn) {
			got = append(got, fn.Name.Name)
		}
	}
	sort.Strings(got)
	if want := []string{"Test", "TestOne", "TestÜber"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestScratchWatch(t *testing.T) {
	w := &scratchWatch{dir: t.TempDir()}
	w.see("ok  \tpkg\t0.1s")
	// ENOSPC from a clone is a namespace count, not a disk: a machine where
	// no user namespace may be made says it in every test that tries one
	w.see("    agentfd_linux_test.go:203: no user and mount namespace here: fork/exec /x/sandbox.test: no space left on device")
	w.see("unshare: unshare failed: No space left on device")
	if w.report() != "" {
		t.Fatal("nothing full yet")
	}
	w.see("fork/exec /x/y.test: no space left on device\ngo: writing x: write /tmp/go-build1/b001/_pkg_.a: no space left on device\nmore")
	w.see("open y: disk quota exceeded")
	if r := w.report(); r == "" || !regexp.MustCompile(`^scratch full: .*first: go: writing x: .*no space left on device\)`).MatchString(r) {
		t.Errorf("report %q", r)
	}
}

func TestGuardVars(t *testing.T) {
	c := &changeSet{files: []string{"internal/x/a.go", "web/b.js", "hack/c.sh", "docs/d.md", "x.go"}}
	if v, skip := c.guardVars("fmt-check"); skip != "" || !reflect.DeepEqual(v, []string{"GOFMT_DIRS=internal/x/a.go x.go"}) {
		t.Errorf("fmt-check: %v %q", v, skip)
	}
	if _, skip := c.guardVars("shellcheck"); skip != "" {
		t.Errorf("a script changed: shellcheck runs (%q)", skip)
	}
	if _, skip := c.guardVars("vet"); skip == "" {
		t.Error("no package to vet: vet skips")
	}
	if v, skip := c.guardVars("js-check"); v != nil || skip != "" {
		t.Errorf("js-check runs whole: %v %q", v, skip)
	}
	c = &changeSet{files: []string{"docs/d.md"}}
	if _, skip := c.guardVars("fmt-check"); skip == "" {
		t.Error("no Go file: fmt-check skips")
	}
	if _, skip := c.guardVars("shellcheck"); skip == "" {
		t.Error("no script: shellcheck skips")
	}
}
