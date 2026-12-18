package main

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestSplitRegexp(t *testing.T) {
	for in, want := range map[string][]string{
		"TestA":            {"TestA"},
		"TestA/sub":        {"TestA", "sub"},
		"Test(A|B/C)":      {"Test(A|B/C)"},
		"Test[/]x/y":       {"Test[/]x", "y"},
		`Test\/x/y`:        {`Test\/x`, "y"},
		"/only subtests":   {"", "only subtests"},
		"TestA/b/c(d/e)/f": {"TestA", "b", "c(d/e)", "f"},
	} {
		if got := splitRegexp(in); !reflect.DeepEqual(got, want) {
			t.Errorf("splitRegexp(%q) = %q, want %q", in, got, want)
		}
	}
}

// matches is whether go test -run/-skip flags run top-level test name:
// each flag's first level, as the testing package applies it.
func matches(flags []string, name string) bool {
	for i := 0; i < len(flags); i += 2 {
		re := regexp.MustCompile(splitRegexp(flags[i+1])[0])
		switch flags[i] {
		case "-run":
			if !re.MatchString(name) {
				return false
			}
		case "-skip":
			if re.MatchString(name) {
				return false
			}
		}
	}
	return true
}

// With RUN, the parts share its picks: each picked test once, nothing RUN
// doesn't match, and part 0 takes in what the scan can't see but RUN
// matches; RUN's deeper levels follow every part's names.
func TestPartFlagsWithRun(t *testing.T) {
	f, err := newFilter("", "Test(A|B|C|D)/sub", "")
	if err != nil {
		t.Fatal(err)
	}
	scanned := []string{"TestA", "TestB", "TestC", "TestD", "TestE"}
	var picked []string
	for _, n := range scanned {
		if f.picks(n) {
			picked = append(picked, n)
		}
	}
	if want := []string{"TestA", "TestB", "TestC", "TestD"}; !reflect.DeepEqual(picked, want) {
		t.Fatalf("picked %v, want %v", picked, want)
	}
	st := loadStore(filepath.Join(t.TempDir(), "s.json"))
	parts := st.adhoc("p", picked, 0.15)
	if len(parts) != 3 {
		t.Fatalf("parts %v", parts)
	}
	if len(st.Splits) != 0 {
		t.Error("a RUN's parts are kept in the store")
	}
	all := append(append([]string{}, scanned...), "TestDUnscanned", "ExampleX")
	runs := map[string]int{}
	for i := range parts {
		fl := partFlags(parts, i, f.run, f.rest)
		if fl[0] != "-run" || !strings.HasSuffix(fl[1], "/sub") {
			t.Errorf("part %d: %q does not narrow to RUN's subtests", i, fl)
		}
		for _, n := range all {
			if matches(fl, n) {
				runs[n]++
			}
		}
	}
	want := map[string]int{"TestA": 1, "TestB": 1, "TestC": 1, "TestD": 1, "TestDUnscanned": 1}
	if !reflect.DeepEqual(runs, want) {
		t.Errorf("runs %v, want %v", runs, want)
	}
	if fl := partFlags([][]string{{"TestA"}}, 0, f.run, f.rest); !reflect.DeepEqual(fl, []string{"-run", f.run}) {
		t.Errorf("one part with RUN: %q", fl)
	}
}

func TestNewFilterFlags(t *testing.T) {
	f, err := newFilter(" ./a/  ./b/... ", "", "-count 20 -race -cpu=1,2")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"./a/", "./b/..."}; !reflect.DeepEqual(f.patterns, want) {
		t.Errorf("patterns %q", f.patterns)
	}
	if want := []string{"-count=20", "-race", "-cpu=1,2"}; !reflect.DeepEqual(f.flags, want) {
		t.Errorf("flags %q, want %q", f.flags, want)
	}
	if !f.race() || f.timing() {
		t.Errorf("-race: race %v timing %v", f.race(), f.timing())
	}
	if f, _ := newFilter("", "", "-count=3"); !f.timing() || f.race() || !f.narrows() {
		t.Error("-count alone: times kept, no race")
	}
	if f, _ := newFilter("", "", ""); f.narrows() {
		t.Error("nothing given narrows")
	}
	for _, bad := range []string{"-run X", "-json", "-tags x", "-count", "count=2", "-v"} {
		if _, err := newFilter("", "", bad); err == nil {
			t.Errorf("TESTFLAGS %q accepted", bad)
		}
	}
	if _, err := newFilter("", "Test(", ""); err == nil {
		t.Error("a RUN that does not compile accepted")
	}
}

func TestCleanPattern(t *testing.T) {
	for in, want := range map[string]string{
		"./internal/broker/": "./internal/broker",
		"./sdk/...":          "./sdk/...",
		"./":                 ".",
		"github.com/x/y":     "github.com/x/y",
		"./a/../b":           "./b",
	} {
		if got := cleanPattern(in); got != want {
			t.Errorf("cleanPattern(%q) = %q, want %q", in, got, want)
		}
	}
}

// A pattern names packages make test runs, or the run fails: one that
// matches nothing, or only what make test doesn't run, is said.
func TestFilterPackages(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go list")
	}
	root := repoRoot(t)
	const self = "github.com/xbin-dev/xbin/hack/check"
	unit := map[string]bool{self: true}
	f, _ := newFilter("./hack/check/", "", "")
	only, err := f.packages(root, os.Environ(), unit)
	if err != nil || !reflect.DeepEqual(only, map[string]bool{self: true}) {
		t.Fatalf("./hack/check/: %v %v", only, err)
	}
	for pat, says := range map[string]string{
		"./hack/nope/":     "./hack/nope",
		"./hack/nope/...":  "./hack/nope/...",
		"./hack/testshard": "matches no package make test runs",
	} {
		f, _ := newFilter("./hack/check/ "+pat, "", "")
		if _, err := f.packages(root, os.Environ(), unit); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v, want it to say %q", pat, err, says)
		}
	}
}

// A checkout's first run takes the newest store beside its own; one that
// has a store of its own keeps it.
func TestStoreSeed(t *testing.T) {
	dir := t.TempDir()
	write := func(name, test string, age time.Duration) {
		s := loadStore(filepath.Join(dir, name))
		s.record("p", test, 1.5)
		if err := s.save(); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		if err := os.Chtimes(s.path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	write("old.json", "TestOld", time.Hour)
	write("new.json", "TestNew", time.Minute)
	if err := os.WriteFile(filepath.Join(dir, ".check-tmp.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := loadStore(filepath.Join(dir, "mine.json"))
	if from := s.seed(); from != filepath.Join(dir, "new.json") {
		t.Fatalf("seeded from %q", from)
	}
	if _, ok := s.Times["p"]["TestNew"]; !ok {
		t.Errorf("times %v", s.Times)
	}
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	again := loadStore(s.path)
	if from := again.seed(); from != "" {
		t.Errorf("a checkout with a store of its own seeded from %q", from)
	}
	if empty := loadStore(filepath.Join(t.TempDir(), "x.json")); empty.seed() != "" {
		t.Error("seeded from nothing")
	}
}

// A test whose subtests run in parallel costs its part from its run event
// to its end, not the Elapsed go test gives it (without those subtests).
func TestWallSecs(t *testing.T) {
	at := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	ts := &testState{started: at}
	if got := wallSecs(ts, testEvent{Time: at.Add(13 * time.Second), Elapsed: 10.2}); got != 13 {
		t.Errorf("parallel subtests: %v, want 13", got)
	}
	if got := wallSecs(ts, testEvent{Time: at.Add(time.Second), Elapsed: 1.5}); got != 1.5 {
		t.Errorf("Elapsed longer than the stamps: %v", got)
	}
	if got := wallSecs(&testState{}, testEvent{Elapsed: 2}); got != 2 {
		t.Errorf("no run event: %v", got)
	}
}
