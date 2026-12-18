package main

// The short loop's narrowing (make test PKGS=… RUN=… TESTFLAGS=…): the unit
// tests of some packages only — of their tests, those -run matches — run
// exactly as the whole check runs them: the same tags (the cheap KDF), the
// same scratch, the same parts from the same split store, and the times they
// take go back into it. A package pattern that names no package make test
// runs is an error, not a quiet pass; so is a -run that matches no test of
// the packages chosen.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
	"path"
	"regexp"
	"sort"
	"strings"
)

// filter is what the run is narrowed to; the zero value narrows nothing.
type filter struct {
	patterns []string // PKGS: go package patterns, as go test takes them
	run      string   // RUN: go test -run's regexp
	flags    []string // TESTFLAGS: more go test flags, passed through (passFlags)

	first *regexp.Regexp // run's first level: which top-level tests it picks
	rest  string         // run's deeper levels ("/sub…"), "" when none
}

// passFlags are the go test flags TESTFLAGS may carry, and whether each
// takes a value. -run is RUN's (the parts combine it with their own); -json,
// -tags, -skip and -vet are the check's own.
var passFlags = map[string]bool{
	"count": true, "cpu": true, "timeout": true, "shuffle": true, "parallel": true,
	"race": false, "short": false, "failfast": false,
}

func newFilter(pkgs, run, testflags string) (*filter, error) {
	f := &filter{patterns: strings.Fields(pkgs), run: run}
	if run != "" {
		levels := splitRegexp(run)
		re, err := regexp.Compile(levels[0])
		if err != nil {
			return nil, fmt.Errorf("RUN %q: %v", run, err)
		}
		f.first = re
		if len(levels) > 1 {
			f.rest = "/" + strings.Join(levels[1:], "/")
		}
	}
	fs := strings.Fields(testflags)
	for i := 0; i < len(fs); i++ {
		name, val, hasVal := strings.Cut(strings.TrimLeft(fs[i], "-"), "=")
		takes, ok := passFlags[name]
		if !ok || !strings.HasPrefix(fs[i], "-") {
			if name == "run" {
				return nil, fmt.Errorf("TESTFLAGS: give -run as RUN=…, which the parts combine with their own")
			}
			return nil, fmt.Errorf("TESTFLAGS: %s is not passed through (these are: %s)", fs[i], passList())
		}
		if takes && !hasVal {
			if i+1 == len(fs) {
				return nil, fmt.Errorf("TESTFLAGS: -%s needs a value", name)
			}
			i++
			val, hasVal = fs[i], true
		}
		if hasVal {
			f.flags = append(f.flags, "-"+name+"="+val)
		} else {
			f.flags = append(f.flags, "-"+name)
		}
	}
	return f, nil
}

func passList() string {
	var out []string
	for n := range passFlags {
		out = append(out, "-"+n)
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

// narrows reports whether f narrows the run at all.
func (f *filter) narrows() bool {
	return f != nil && (len(f.patterns) > 0 || f.run != "" || len(f.flags) > 0)
}

// race reports whether the tests build with the race detector (the parts'
// prebuilt binaries must too).
func (f *filter) race() bool {
	if f == nil {
		return false
	}
	for _, fl := range f.flags {
		if fl == "-race" || fl == "-race=true" {
			return true
		}
	}
	return false
}

// timing reports whether the run's test times are the times a whole check
// would see (they go into the store): not under -race, -cpu or -short.
func (f *filter) timing() bool {
	if f == nil {
		return true
	}
	for _, fl := range f.flags {
		name, _, _ := strings.Cut(strings.TrimPrefix(fl, "-"), "=")
		if name == "race" || name == "cpu" || name == "short" {
			return false
		}
	}
	return true
}

// picks reports whether RUN's first level picks top-level test name, as
// go test matches it (unanchored); no RUN picks every test.
func (f *filter) picks(name string) bool {
	return f == nil || f.first == nil || f.first.MatchString(name)
}

// packages resolves the patterns to import paths (nil: every unit
// package): each pattern must name at least one package without an error,
// and every package one names must be one make test runs (unit).
func (f *filter) packages(root string, env []string, unit map[string]bool) (map[string]bool, error) {
	if f == nil || len(f.patterns) == 0 {
		return nil, nil
	}
	args := append([]string{"list", "-e", "-tags", testTags, "-json=ImportPath,Dir,Match,Error"}, f.patterns...)
	cmd := exec.Command("go", args...)
	cmd.Dir, cmd.Env = root, env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("PKGS: go list: %v\n%s", err, stderr.String())
	}
	matched := map[string][]string{} // pattern (as go list cleans it) → import paths
	failed := map[string]bool{}      // patterns go list said why of
	var problems []string
	dec := json.NewDecoder(bytes.NewReader(out))
	for dec.More() {
		var p struct {
			ImportPath, Dir string
			Match           []string
			Error           *struct{ Err string }
		}
		if err := dec.Decode(&p); err != nil {
			return nil, fmt.Errorf("PKGS: go list: %v", err)
		}
		// a package that is there but doesn't build runs, as in the
		// whole check: go test says why; one that isn't there is refused
		if p.Error != nil && p.Dir == "" {
			problems = append(problems, fmt.Sprintf("%s: %s", strings.Join(p.Match, " "), p.Error.Err))
			for _, m := range p.Match {
				failed[m] = true
			}
			continue
		}
		for _, m := range p.Match {
			matched[m] = append(matched[m], p.ImportPath)
		}
	}
	only := map[string]bool{}
	for _, pat := range f.patterns {
		ips := matched[cleanPattern(pat)]
		if len(ips) == 0 {
			if !failed[cleanPattern(pat)] {
				problems = append(problems, fmt.Sprintf("%s matches no package", pat))
			}
			continue
		}
		n := 0
		for _, ip := range ips {
			if unit[ip] {
				only[ip] = true
				n++
			}
		}
		if n == 0 {
			problems = append(problems, fmt.Sprintf("%s matches no package make test runs (%s)", pat, strings.Join(ips, " ")))
		}
	}
	if len(problems) > 0 {
		sort.Strings(problems)
		return nil, fmt.Errorf("PKGS %q:\n  %s", strings.Join(f.patterns, " "), strings.Join(problems, "\n  "))
	}
	return only, nil
}

// cleanPattern is pattern as go list reports it in Match: a relative path
// cleaned, its "./" kept.
func cleanPattern(p string) string {
	if !strings.HasPrefix(p, "./") && !strings.HasPrefix(p, "../") && p != "." && p != ".." {
		return p
	}
	c := path.Clean(p)
	if strings.HasPrefix(p, "./") && c != "." && !strings.HasPrefix(c, "../") {
		c = "./" + c
	}
	return c
}

// splitRegexp splits a -run pattern into its levels at each slash outside
// brackets and parentheses, as the testing package does.
func splitRegexp(s string) []string {
	var out []string
	cs, cp := 0, 0 // open [ and (
	start := 0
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
			if cs == 0 && cp == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	return append(out, s[start:])
}

// describe is the line that says what the run was narrowed to.
func (f *filter) describe(up *unitPlan) string {
	var parts []string
	if len(f.patterns) > 0 {
		names := make([]string, 0, up.pkgs)
		for _, p := range up.selected {
			names = append(names, strings.TrimPrefix(p, "github.com/xbin-dev/xbin/"))
		}
		parts = append(parts, fmt.Sprintf("PKGS %s: %d package(s): %s", strings.Join(f.patterns, " "), len(names), strings.Join(names, " ")))
	}
	if f.run != "" {
		parts = append(parts, fmt.Sprintf("RUN %q: %d of %d top-level tests", f.run, up.tests, up.allTests))
	}
	if len(f.flags) > 0 {
		parts = append(parts, "TESTFLAGS "+strings.Join(f.flags, " "))
	}
	return strings.Join(parts, "; ")
}
