package resenc_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/resenc/resenctest"
)

// modes is the stand-in that notes how each view is mounted.
type modes struct {
	*resenctest.Kernel
	seen []string
}

func (k *modes) Mount(v resenc.View) (resenc.Server, error) {
	k.seen = append(k.seen, map[bool]string{true: "read", false: "write"}[v.ReadOnly]+map[bool]string{true: " alone"}[v.Alone])
	return k.Kernel.Mount(v)
}

// A read-only view of a volume that gocryptfs left its undo log in is mounted
// once to write first, and only then. It is its caller's alone each time: nobody
// is told of its files (TestNoEventsOfAViewForOne).
func TestViewOfAVolumeWithAnUndoLog(t *testing.T) {
	for _, left := range []bool{false, true} {
		r := newRig(t)
		h, err := r.Use(db, "a start", 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		cipher := r.CipherDir(db.ScopeKey, db.Name)
		h.Release()
		if err := r.UnmountAll(); err != nil {
			t.Fatal(err)
		}
		if left {
			if err := os.WriteFile(filepath.Join(cipher, "gocryptfs.xbin-undo"), []byte("log"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		k := &modes{Kernel: r.k}
		m := resenc.NewOn(t.TempDir(), k, derive)
		h, err = m.MountView(db.Label, cipher, filepath.Join(t.TempDir(), "view"))
		if err != nil {
			t.Fatal(err)
		}
		if err := h.Unmount(); err != nil {
			t.Error(err)
		}
		if want := map[bool]string{false: "read alone", true: "write alone read alone"}[left]; strings.Join(k.seen, " ") != want {
			t.Errorf("with an undo log %v: mounted to %q, want %q", left, k.seen, want)
		}
	}
}
