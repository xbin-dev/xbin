package main

import (
	"bufio"
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// repoRoot is the checkout this package sits in.
func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// The production files keep the production parameters and the cheap ones
// stay test-only, whatever the build: make check runs with the tag, so the
// value pins in internal/users and internal/vault (TestArgonProductionParameters,
// a known answer each) don't run there — this reads their source instead.
func TestCheapKDFProductionFiles(t *testing.T) {
	root := repoRoot(t)
	want := map[string]string{"argonTime": "3", "argonMemory": "64 * 1024", "argonThreads": "4"}
	for _, pkg := range []string{"internal/users", "internal/vault"} {
		prod := filepath.Join(root, pkg, "argon.go")
		src, err := os.ReadFile(prod)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(src, []byte("//go:build !xbin_cheapkdf\n")) {
			t.Errorf("%s/argon.go: not //go:build !xbin_cheapkdf", pkg)
		}
		f, err := parser.ParseFile(token.NewFileSet(), prod, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != token.CONST {
				continue
			}
			for _, s := range g.Specs {
				vs := s.(*ast.ValueSpec)
				for i, n := range vs.Names {
					got[n.Name] = string(src[vs.Values[i].Pos()-1 : vs.Values[i].End()-1])
				}
			}
		}
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s/argon.go: %s = %q, want %q (the production parameter)", pkg, k, got[k], v)
			}
		}
		cheap, err := os.ReadFile(filepath.Join(root, pkg, "argon_cheapkdf.go"))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(cheap, []byte("//go:build xbin_cheapkdf\n")) || !bytes.Contains(cheap, []byte("if !testing.Testing() {\n\t\tpanic(")) {
			t.Errorf("%s/argon_cheapkdf.go: must be //go:build xbin_cheapkdf and panic outside a test binary", pkg)
		}
	}
}

// Only the unit tests build with -tags xbin_cheapkdf: hack/check (make
// check, make test) passes it, and nothing else in the repo names the tag —
// not make build, make release and deploy/publish-release.sh, xbind
// sealed-build, the integration and e2e builds (hack/testshard,
// test/xbindtest), CI's workflows. A program built with it panics at start
// anyway (argon_cheapkdf.go); this keeps a build path from trying.
func TestCheapKDFTagOnlyInTheUnitTests(t *testing.T) {
	root := repoRoot(t)
	cmd := exec.Command("git", "ls-files", "--cached", "--others", "--exclude-standard")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		t.Skipf("git ls-files: %v", err) // not a checkout
	}
	allowed := func(rel string) bool {
		switch {
		case strings.HasPrefix(rel, "hack/check/"),
			rel == "internal/users/argon.go", rel == "internal/users/argon_cheapkdf.go", rel == "internal/users/argon_test.go",
			rel == "internal/vault/argon.go", rel == "internal/vault/argon_cheapkdf.go", rel == "internal/vault/argon_test.go",
			strings.HasPrefix(rel, "docs/"), strings.HasPrefix(rel, "plans/"):
			return true
		}
		return false
	}
	for _, rel := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if rel == "" || allowed(rel) {
			continue
		}
		f, err := os.Open(filepath.Join(root, rel))
		if err != nil {
			continue // deleted in the working tree
		}
		if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() || fi.Size() > 4<<20 {
			f.Close()
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64<<10), 4<<20)
		for n := 1; sc.Scan(); n++ {
			line := sc.Text()
			if !strings.Contains(line, "xbin_cheapkdf") {
				continue
			}
			if rel == "Makefile" && strings.HasPrefix(strings.TrimSpace(line), "#") {
				continue // the test target's comment
			}
			t.Errorf("%s:%d names xbin_cheapkdf: only hack/check builds with it (the unit tests' cheap password hashing)", rel, n)
		}
		f.Close()
	}
}
