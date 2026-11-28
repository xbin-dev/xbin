package pty

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// covers D257 (confirm round) — pseudo-terminals are opened here and
// nowhere else: nothing in the repository's main module imports the
// library but this package's build for systems other than Linux (the
// package comment says what it did to a terminal's start).
func TestOnlyThisPackageOpensTerminals(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	const lib = "github.com/creack/pty"
	var bad []string
	files := 0
	for _, top := range []string{"internal", "cmd", "test", "hack"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if p != filepath.Join(root, top) {
					if _, err := os.Stat(filepath.Join(p, "go.mod")); err == nil {
						return filepath.SkipDir // another module
					}
				}
				return nil
			}
			if !strings.HasSuffix(p, ".go") {
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			rel = filepath.ToSlash(rel)
			f, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			files++
			for _, im := range f.Imports {
				if path, _ := strconv.Unquote(im.Path.Value); path == lib && rel != "internal/pty/pty_other.go" {
					bad = append(bad, rel)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if files < 100 {
		t.Fatalf("only %d Go files looked at under %s: this guard is looking in the wrong place", files, root)
	}
	if len(bad) > 0 {
		t.Fatalf("%s is imported outside internal/pty — open pseudo-terminals through internal/pty "+
			"(the library can open another session's terminal, D257):\n  %s", lib, strings.Join(bad, "\n  "))
	}
}
