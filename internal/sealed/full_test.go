package sealed

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// The first start of a new release on a drive that is all but full: what the
// release before laid down makes room, and where that isn't enough the
// workspace is there without the component, which starts once its files can be
// written.
func TestANewReleaseOnAFullDrive(t *testing.T) {
	defer func() { putTree = writeTree }()
	noRoom := errors.New("no room")
	ws := t.TempDir()
	open(t, ws, Options{Dev: true}, spec("one"))
	base := Dir(ws, "fix")

	putTree = func(base, dir string, files map[string][]byte) error { // room for one tree, not for two
		if ents, _ := os.ReadDir(base); len(ents) > 0 {
			return noRoom
		}
		return writeTree(base, dir, files)
	}
	s := open(t, ws, Options{Dev: true}, spec("two"))
	c := s.Components()[0]
	if b, _ := os.ReadFile(filepath.Join(c.Dir, "index.html")); string(b) != "<html>two</html>" {
		t.Errorf("the new release's tree isn't there: %q", b)
	}
	if ents, _ := os.ReadDir(base); len(ents) != 1 {
		t.Errorf("%d trees, want the new release's alone", len(ents))
	}

	putTree = func(string, string, map[string][]byte) error { return noRoom } // no room at all
	s = open(t, ws, Options{Dev: true}, spec("three"))
	c = s.Components()[0]
	if _, err := os.Stat(c.Dir); err == nil {
		t.Fatal("the test's drive isn't full")
	}
	if len(s.Registry()) != 1 {
		t.Error("the component isn't registered: its page and its data are gone for people")
	}
	if err := s.Verify("xbin/fix"); err != nil { // (Verify writes by itself, and there is room now)
		t.Errorf("a start of its backend: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(c.Dir, "index.html")); string(b) != "<html>three</html>" {
		t.Errorf("the tree isn't there once there is room: %q", b)
	}
}
