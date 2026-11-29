package main

// -changed REV: what changed since REV, and what each guard needs to look
// at for it. The unit tests are not narrowed here: Go's test cache already
// re-runs exactly the packages a change reaches — through imports, test
// files, embedded files, and the files and environment a test read when it
// last ran (a route inventory reading another package's sources, the docs
// check reading docs/) — which an import graph alone would miss.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

type changeSet struct {
	files []string // changed or new since the revision, repo-relative, still there
	gone  []string // deleted since it
	all   string   // why everything must run (a change of the build itself)
	vet   []string // packages to vet: those with changed files and their importers
}

// changes lists what differs between rev and the working tree, committed or
// not, and the untracked files.
func changes(root string, env []string, rev string) (*changeSet, error) {
	git := func(args ...string) ([]string, error) {
		cmd := exec.Command("git", args...)
		cmd.Dir, cmd.Env = root, env
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("git %s: %v %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
		}
		var lines []string
		for _, l := range strings.Split(string(out), "\n") {
			if l != "" {
				lines = append(lines, l)
			}
		}
		return lines, nil
	}
	if _, err := git("rev-parse", "--verify", "--quiet", rev+"^{commit}"); err != nil {
		return nil, fmt.Errorf("no such revision")
	}
	diff, err := git("diff", "--name-only", "--no-renames", rev, "--")
	if err != nil {
		return nil, err
	}
	untracked, err := git("ls-files", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	c := &changeSet{}
	for _, f := range append(diff, untracked...) {
		if _, err := os.Lstat(filepath.Join(root, f)); err != nil {
			c.gone = append(c.gone, f)
		} else {
			c.files = append(c.files, f)
		}
		base := filepath.Base(f)
		switch {
		case base == "go.mod" || base == "go.sum" || strings.HasPrefix(base, "go.work"):
			c.all = f + " changed"
		case f == "Makefile" || strings.HasPrefix(f, "hack/check/"):
			c.all = f + " changed"
		}
	}
	sort.Strings(c.files)
	return c, nil
}

// affected computes the packages to vet: every package with a changed or
// deleted Go file, and every package that imports one, its tests included
// (go vet's facts cross imports).
func (c *changeSet) affected(root string, env []string) error {
	var goChanged []string
	for _, f := range append(append([]string{}, c.files...), c.gone...) {
		if strings.HasSuffix(f, ".go") {
			goChanged = append(goChanged, f)
		}
	}
	if len(goChanged) == 0 {
		return nil
	}
	args := append([]string{"list", "-e", "-test", "-json=ImportPath,Dir,Deps"}, unitPatterns...)
	cmd := exec.Command("go", args...)
	cmd.Dir, cmd.Env = root, env
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("go list: %v", err)
	}
	type lp struct {
		ImportPath, Dir string
		Deps            []string
	}
	var pkgs []lp
	dec := json.NewDecoder(bytes.NewReader(out))
	for dec.More() {
		var p lp
		if err := dec.Decode(&p); err != nil {
			return err
		}
		pkgs = append(pkgs, p)
	}
	dirs := map[string]bool{}
	for _, f := range goChanged {
		dirs[filepath.Join(root, filepath.Dir(f))] = true
	}
	hit := map[string]bool{}
	for _, p := range pkgs {
		if dirs[p.Dir] {
			hit[p.ImportPath] = true
		}
	}
	// with -test, a package's test variants ("p [p.test]", "p_test
	// [p.test]", "p.test") list its tests' imports too: vet p when any does
	base := func(ip string) string {
		ip, _, _ = strings.Cut(ip, " ")
		return strings.TrimSuffix(strings.TrimSuffix(ip, ".test"), "_test")
	}
	vet := map[string]bool{}
	for _, p := range pkgs {
		if hit[p.ImportPath] {
			vet[base(p.ImportPath)] = true
			continue
		}
		for _, d := range p.Deps {
			if hit[base(d)] {
				vet[base(p.ImportPath)] = true
				break
			}
		}
	}
	for p := range vet {
		c.vet = append(c.vet, p)
	}
	sort.Strings(c.vet)
	return nil
}

// guardVars are the make variables that narrow guard g to the change, or
// why it needn't run at all.
func (c *changeSet) guardVars(g string) (vars []string, skip string) {
	switch g {
	case "fmt-check":
		var fs []string
		for _, f := range c.files {
			if strings.HasSuffix(f, ".go") && inGofmtDirs(f) {
				fs = append(fs, f)
			}
		}
		if len(fs) == 0 {
			return nil, "no Go file changed"
		}
		return []string{"GOFMT_DIRS=" + strings.Join(fs, " ")}, ""
	case "vet":
		if len(c.vet) == 0 {
			return nil, "no Go package changed"
		}
		return []string{"VET_PKGS=" + strings.Join(c.vet, " ")}, ""
	case "shellcheck":
		for _, f := range append(append([]string{}, c.files...), c.gone...) {
			if isShellScript(f) {
				return nil, ""
			}
		}
		return nil, "no shell script changed"
	}
	return nil, ""
}

// inGofmtDirs mirrors the Makefile's GOFMT_DIRS.
func inGofmtDirs(f string) bool {
	if !strings.Contains(f, "/") {
		return true
	}
	for _, d := range []string{"cmd/", "internal/", "sdk/", "relay/", "test/", "builtin-tiles/", "builtin-templates/", "examples/"} {
		if strings.HasPrefix(f, d) {
			return true
		}
	}
	return false
}

// isShellScript: what hack/check-sh.sh checks (its file list), and any
// other .sh — a script it sources.
func isShellScript(f string) bool {
	return strings.HasSuffix(f, ".sh") || strings.HasPrefix(f, ".githooks/") ||
		strings.HasPrefix(f, "hack/ui-harness/fakebin/")
}
