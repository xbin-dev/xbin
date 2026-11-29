package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// CHANGED=<rev> (`make integration CHANGED=origin/master`): a local run of
// only the suites the changes since rev can affect — for iterating; the
// full run stays the definition of done. Conservative: a suite runs when a
// changed file
//
//   - is in the directory of a package its test binary is built from (go
//     list -deps -test, this repo's packages), in its testdata/, or one of
//     its embedded files;
//   - is in a package of one of the suite's "./" inputs (what its tests
//     build and run: xbind, bx, a fake), or under one of its path inputs
//     (fixtures its tests read: examples/, the builtin tiles…);
//
// and every suite runs when a changed file is none of those for any suite
// and isn't on the short list of trees no test reads (plans, the website,
// the iOS app, CI's workflows, the top-level docs for agents) — or is the
// plan, the runner, the Makefile or a go.mod/go.sum/go.work.
//
// The changes are `git diff --name-only <rev>` (committed since, staged and
// not) and the untracked files.

// unread are path prefixes no integration test reads.
var unread = []string{"plans/", "website/", "native/", ".github/", ".claude/", ".githooks/", "deploy/", "sidecar/",
	"README.md", "AGENTS.md", "CLAUDE.md", "ARCHITECTURE.md", "LICENSE", "hack/integration-timings.json"}

// global are path prefixes whose change runs everything.
var global = []string{"go.mod", "go.sum", "go.work", "go.work.sum", "Makefile", "hack/testshard/", planFile, "test/prebuilt/", "test/portlease/"}

type depPkg struct {
	Dir, ImportPath                             string
	EmbedFiles, TestEmbedFiles, XTestEmbedFiles []string
}

// goDeps lists pkgs' dependencies (and their tests' with withTests) that
// live in root's tree.
func goDeps(root string, withTests bool, pkgs ...string) ([]depPkg, error) {
	args := []string{"list", "-deps", "-tags=integration", "-json=Dir,ImportPath,EmbedFiles,TestEmbedFiles,XTestEmbedFiles"}
	if withTests {
		args = append(args, "-test")
	}
	cmd := exec.Command("go", append(args, pkgs...)...)
	cmd.Dir = root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list -deps %s: %v\n%s", strings.Join(pkgs, " "), err, stderr.String())
	}
	var res []depPkg
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p depPkg
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			return nil, err
		}
		if rel, err := filepath.Rel(root, p.Dir); err == nil && !strings.HasPrefix(rel, "..") {
			res = append(res, p)
		}
	}
	return res, nil
}

// claims is what a suite reads: package directories (their files, not
// their subdirectories but testdata/), files, and path prefixes.
type claims struct {
	dirs     map[string]bool // repo-relative, slash-separated
	files    map[string]bool
	prefixes []string
}

func (c *claims) add(root string, pkgs []depPkg) {
	for _, p := range pkgs {
		rel, _ := filepath.Rel(root, p.Dir)
		rel = filepath.ToSlash(rel)
		c.dirs[rel] = true
		for _, list := range [][]string{p.EmbedFiles, p.TestEmbedFiles, p.XTestEmbedFiles} {
			for _, e := range list {
				c.files[pathJoin(rel, e)] = true
			}
		}
	}
}

func pathJoin(dir, f string) string {
	if dir == "." {
		return f
	}
	return dir + "/" + f
}

func (c *claims) reads(f string) bool {
	if c.files[f] {
		return true
	}
	dir := filepath.ToSlash(filepath.Dir(f))
	if c.dirs[dir] {
		return true
	}
	for d := dir; d != "." && d != "/"; d = filepath.ToSlash(filepath.Dir(d)) {
		if filepath.Base(d) == "testdata" && c.dirs[filepath.ToSlash(filepath.Dir(d))] {
			return true
		}
	}
	for _, p := range c.prefixes {
		if strings.HasPrefix(f, p) {
			return true
		}
	}
	return false
}

func hasPrefix(f string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(f, p) {
			return true
		}
	}
	return false
}

// changedFiles are the repo-relative paths changed since rev, in the work
// tree included, and the untracked ones.
func changedFiles(root, rev string) ([]string, error) {
	var out []string
	for _, args := range [][]string{
		{"diff", "--name-only", "--no-renames", rev, "--"},
		{"ls-files", "--others", "--exclude-standard"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		b, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("git %s: %v\n%s", strings.Join(args, " "), err, stderr.String())
		}
		for _, l := range strings.Split(string(b), "\n") {
			if l = strings.TrimSpace(l); l != "" {
				out = append(out, l)
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

// affectedSuites says which suites run for the changes since rev, and why
// in a line.
func affectedSuites(root string, p *plan, rev string) (map[string]bool, string, error) {
	files, err := changedFiles(root, rev)
	if err != nil {
		return nil, "", err
	}
	all := func(why string) (map[string]bool, string, error) {
		keep := map[string]bool{}
		for _, s := range p.Suites {
			keep[s.Name] = true
		}
		return keep, why, nil
	}
	if len(files) == 0 {
		return map[string]bool{}, "nothing changed: no suite runs", nil
	}
	for _, f := range files {
		if hasPrefix(f, global) {
			return all(f + " changed: every suite runs")
		}
	}
	by := map[string]*claims{}
	for _, s := range p.Suites {
		c := &claims{dirs: map[string]bool{}, files: map[string]bool{}}
		pkgs, err := goDeps(root, true, s.Pkg)
		if err != nil {
			return nil, "", err
		}
		c.add(root, pkgs)
		var inputs []string
		for _, in := range s.Inputs {
			if strings.HasPrefix(in, "./") {
				inputs = append(inputs, in)
			} else {
				c.prefixes = append(c.prefixes, in)
			}
		}
		if len(inputs) > 0 {
			pkgs, err := goDeps(root, false, inputs...)
			if err != nil {
				return nil, "", err
			}
			c.add(root, pkgs)
		}
		by[s.Name] = c
	}
	keep := map[string]bool{}
	for _, f := range files {
		claimed := false
		for _, s := range p.Suites {
			if by[s.Name].reads(f) {
				keep[s.Name], claimed = true, true
			}
		}
		if !claimed && !hasPrefix(f, unread) {
			return all(f + " is read by no suite it knows of: every suite runs")
		}
	}
	var names []string
	for _, s := range p.Suites {
		if keep[s.Name] {
			names = append(names, s.Name)
		}
	}
	if len(names) == 0 {
		return keep, fmt.Sprintf("%d changed files, none read by a suite: no suite runs", len(files)), nil
	}
	return keep, fmt.Sprintf("%d changed files: %d of %d suites run (%s)", len(files), len(names), len(p.Suites), strings.Join(names, " ")), nil
}
