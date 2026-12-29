//go:build linux

package fsutil

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// Another program saves f.js between a caller's look at it and the moment the
// new file takes its place, or f.js is taken away: that save stays, and the
// caller is told. What can happen in that moment is sdk/savefile's, and tested
// there; here it is asked through the directory WriteIn and RemoveIn hold.
func TestWriteInAgainstAnotherSave(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "d", "f.js")
	put := func(text string) {
		t.Helper()
		if err := errors.Join(os.WriteFile(p+"~", []byte(text), 0o600), os.Rename(p+"~", p)); err != nil {
			t.Fatal(err)
		}
	}
	errSaved := errors.New("saved by someone else")
	still := func(want string) Check { // "": while there is none
		return func(dir *os.Root, name string, fi os.FileInfo) error {
			if fi == nil && want == "" {
				return nil
			}
			f, err := dir.Open(name)
			if err != nil {
				return errSaved
			}
			defer f.Close()
			if b, err := io.ReadAll(f); err != nil || string(b) != want {
				return errSaved
			}
			return nil
		}
	}
	write := func(was string) error {
		return WriteIn(root, "d/f.js", []byte("editor"), WriteInOpts{Perm: 0o644, Mkdir: true, Check: still(was)})
	}
	remove := func(was string) error { return RemoveIn(root, "d/f.js", still(was)) }
	for _, c := range []struct {
		name, was string
		do        func(was string) error
		saved     string // by another program, once the file was looked at; "": nothing
		err       error
		text      string // "": none
	}{
		{"made", "", write, "", nil, "editor"},
		{"replaced", "base", write, "", nil, "editor"},
		{"removed", "base", remove, "", nil, ""},
		{"made, and somebody made it", "", write, "agent", errSaved, "agent"},
		{"replaced, and somebody saved it", "base", write, "agent", errSaved, "agent"},
		{"removed, and somebody saved it", "base", remove, "agent", errSaved, "agent"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_ = os.RemoveAll(filepath.Join(root, "d"))
			if c.was != "" {
				if err := os.Mkdir(filepath.Join(root, "d"), 0o755); err != nil {
					t.Fatal(err)
				}
				put(c.was)
			}
			saves := 0
			defer SetSwapHookForTests(func(step string) {
				if step == StepChecked && c.saved != "" && saves == 0 {
					saves++
					put(c.saved)
				}
			})()
			if err := c.do(c.was); !errors.Is(err, c.err) {
				t.Errorf("%v, want %v", err, c.err)
			}
			if b, _ := os.ReadFile(p); string(b) != c.text {
				t.Errorf("the file holds %q, want %q", b, c.text)
			}
			if fi, err := os.Lstat(p); c.was == "base" && c.text == "editor" && (err != nil || fi.Mode().Perm() != 0o600) {
				t.Errorf("a replaced file keeps its mode: %v %v", fi, err)
			}
			if left, _ := os.ReadDir(filepath.Join(root, "d")); len(left) > 1 || len(left) == 1 && left[0].Name() != "f.js" {
				t.Errorf("left beside it: %v", left)
			}
		})
	}
	if !IsTemp(".f.js.0123456789abcdef.tmp") || IsTemp("f.js") {
		t.Error("IsTemp tells no temporary file from a file")
	}
}
