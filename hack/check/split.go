package main

// The split: a package whose tests take longer than the target runs as
// several `go test -run` processes (parts), each with a share of its
// top-level tests, so a 600-test package isn't one serial process on a
// machine with 192 threads. Every test runs exactly once: parts 1..K-1 name
// theirs (-run ^(…)$), part 0 runs everything else (-skip ^(…)$), which
// takes in what the source scan can't see (examples, fuzz seeds, a test a
// generated file declares).
//
// A package's split is kept (store) until its list of tests changes, the
// thread count changes, or it was made before its tests had times: the same
// split gives the same -run/-skip flags, so Go's test cache answers a
// package nothing touched. The times come from earlier runs (go test -json)
// and only decide where a test goes when a split is made.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// defaultTestSecs is a test's weight before it has a time of its own.
const defaultTestSecs = 0.1

// maxParts caps a package's parts: each is a process with a binary of its
// own to link.
const maxParts = 48

type pkgSplit struct {
	Tests       string     `json:"tests"` // hash of the sorted test names
	Threads     int        `json:"threads"`
	Target      float64    `json:"target"`
	Provisional bool       `json:"provisional,omitempty"` // made with tests that had no time
	Parts       [][]string `json:"parts"`                 // Parts[0]: the -skip part
}

type store struct {
	path    string
	found   bool                          // path held a store
	Scratch string                        `json:"scratch,omitempty"` // the last run's scratch root
	Splits  map[string]*pkgSplit          `json:"splits"`
	Times   map[string]map[string]float64 `json:"times"` // package → test → seconds
}

// storePath is the split store of the checkout at root: per worktree, since
// two checkouts' test lists differ and would make each other re-split.
func storePath(root string) string {
	dir, err := os.UserCacheDir()
	if err != nil {
		dir = os.TempDir()
	}
	sum := sha256.Sum256([]byte(root))
	return filepath.Join(dir, "xbin-dev", "check", hex.EncodeToString(sum[:8])+".json")
}

func loadStore(path string) *store {
	s := &store{path: path}
	if b, err := os.ReadFile(path); err == nil {
		s.found = json.Unmarshal(b, s) == nil
	}
	if s.Splits == nil {
		s.Splits = map[string]*pkgSplit{}
	}
	if s.Times == nil {
		s.Times = map[string]map[string]float64{}
	}
	return s
}

// seed fills a store this checkout never saved from the newest other one
// beside it — each checkout's store is one small file in the same
// directory (storePath), so this reads one directory listing and one file,
// never a walk: its test times and splits (a split is kept only while its
// package's test list and the thread count match, so another checkout's is
// as good as one's own). A new worktree's first run then splits its long
// packages by real times instead of 0.1 s guesses. It answers the file it
// read, "" when there was none.
func (s *store) seed() string {
	if s.found {
		return ""
	}
	dir := filepath.Dir(s.path)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var newest string
	var at time.Time
	for _, e := range ents {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".json") || strings.HasPrefix(n, ".") || filepath.Join(dir, n) == s.path {
			continue
		}
		fi, err := e.Info()
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		if newest == "" || fi.ModTime().After(at) {
			newest, at = filepath.Join(dir, n), fi.ModTime()
		}
	}
	if newest == "" {
		return ""
	}
	from := loadStore(newest)
	if !from.found {
		return ""
	}
	s.Splits, s.Times = from.Splits, from.Times
	return newest
}

// save writes the store atomically; a concurrent run's save may win, which
// costs at most a re-split.
func (s *store) save() error {
	b, err := json.MarshalIndent(s, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".check-*.json")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), s.path)
}

// record keeps a run's top-level test times.
func (s *store) record(pkg, test string, secs float64) {
	m := s.Times[pkg]
	if m == nil {
		m = map[string]float64{}
		s.Times[pkg] = m
	}
	m[test] = secs
}

func testsHash(tests []string) string {
	sum := sha256.Sum256([]byte(strings.Join(tests, "\n")))
	return hex.EncodeToString(sum[:8])
}

// weight is a test's expected seconds.
func (s *store) weight(pkg, test string) (float64, bool) {
	if v, ok := s.Times[pkg][test]; ok {
		return v, true
	}
	return defaultTestSecs, false
}

// estimate is a package's expected seconds of tests, run serially.
func (s *store) estimate(pkg string, tests []string) float64 {
	var t float64
	for _, n := range tests {
		w, _ := s.weight(pkg, n)
		t += w
	}
	return t
}

// target is the longest a part should run: no shorter than minPart (each
// part costs a link and a process start), and no shorter than the whole
// suite spread over the machine's threads — on a small machine, splitting
// only adds work.
func target(total float64, threads int, minPart float64) float64 {
	return math.Max(minPart, 1.5*total/float64(max(threads, 1)))
}

// split returns pkg's parts for tests (sorted), keeping the stored split
// while it still fits.
func (s *store) split(pkg string, tests []string, threads int, tgt float64) [][]string {
	h := testsHash(tests)
	if old := s.Splits[pkg]; old != nil && old.Tests == h && old.Threads == threads && !(old.Provisional && s.hasTimes(pkg, tests)) {
		return old.Parts
	}
	est := s.estimate(pkg, tests)
	k := int(math.Ceil(est / tgt))
	k = max(1, min(k, len(tests), maxParts))
	parts, provisional := lpt(tests, k, func(n string) (float64, bool) { return s.weight(pkg, n) })
	s.Splits[pkg] = &pkgSplit{Tests: h, Threads: threads, Target: tgt, Provisional: provisional, Parts: parts}
	return parts
}

// hasTimes reports whether every test of pkg has a recorded time.
func (s *store) hasTimes(pkg string, tests []string) bool {
	for _, n := range tests {
		if _, ok := s.Times[pkg][n]; !ok {
			return false
		}
	}
	return true
}

// lpt deals tests into k parts, heaviest first onto the lightest part
// (longest-processing-time first); ties by name, so the result is a
// function of the names and weights alone.
func lpt(tests []string, k int, weight func(string) (float64, bool)) (parts [][]string, provisional bool) {
	type tw struct {
		name string
		w    float64
	}
	ws := make([]tw, len(tests))
	for i, n := range tests {
		w, known := weight(n)
		if !known {
			provisional = true
		}
		ws[i] = tw{n, w}
	}
	sort.Slice(ws, func(i, j int) bool {
		if ws[i].w != ws[j].w {
			return ws[i].w > ws[j].w
		}
		return ws[i].name < ws[j].name
	})
	parts = make([][]string, k)
	load := make([]float64, k)
	for _, t := range ws {
		best := 0
		for i := 1; i < k; i++ {
			if load[i] < load[best] {
				best = i
			}
		}
		parts[best] = append(parts[best], t.name)
		load[best] += t.w
	}
	for _, p := range parts {
		sort.Strings(p)
	}
	return parts, provisional
}

// partFlags are part i's go test flags: -run for its own tests, or for part
// 0, -skip for every other part's. run is RUN (filter.go; "" none), whose
// first level picked the tests dealt into parts: part 0 runs what it matches
// beside the others' (its examples, a test the scan can't see), and its
// deeper levels (rest, "/…") narrow each part's subtests.
func partFlags(parts [][]string, i int, run, rest string) []string {
	if len(parts) == 1 {
		if run == "" {
			return nil
		}
		return []string{"-run", run}
	}
	if i > 0 {
		return []string{"-run", anchored(parts[i]) + rest}
	}
	var others []string
	for _, p := range parts[1:] {
		others = append(others, p...)
	}
	sort.Strings(others)
	if run == "" {
		return []string{"-skip", anchored(others)}
	}
	return []string{"-run", run, "-skip", anchored(others)}
}

// adhoc deals tests (RUN's picks of pkg) into parts no longer than tgt by
// the store's times — kept nowhere: a share of a package is no split to
// keep, and the package's own split stays as the whole check made it.
func (s *store) adhoc(pkg string, tests []string, tgt float64) [][]string {
	k := int(math.Ceil(s.estimate(pkg, tests) / tgt))
	k = max(1, min(k, len(tests), maxParts))
	parts, _ := lpt(tests, k, func(n string) (float64, bool) { return s.weight(pkg, n) })
	return parts
}

func anchored(names []string) string {
	q := make([]string, len(names))
	for i, n := range names {
		q[i] = regexp.QuoteMeta(n)
	}
	return "^(" + strings.Join(q, "|") + ")$"
}
