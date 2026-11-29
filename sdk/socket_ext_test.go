package xbin_test

import (
	"os"
	"path/filepath"
	"testing"
)

// sockPath is a path for a unix socket a test binds: in the test's TempDir
// when it fits the kernel's 108 bytes, else in a short directory of its own
// — a long TMPDIR (a test run's scratch) leaves a subtest's TempDir no room
// ("bind: invalid argument").
func sockPath(t testing.TB, name string) string {
	t.Helper()
	if p := filepath.Join(t.TempDir(), name); len(p) < 100 {
		return p
	}
	for _, base := range []string{os.Getenv("XDG_RUNTIME_DIR"), "/tmp"} {
		if base == "" {
			continue
		}
		if d, err := os.MkdirTemp(base, "xs"); err == nil {
			t.Cleanup(func() { os.RemoveAll(d) })
			return filepath.Join(d, name)
		}
	}
	t.Fatal("no directory short enough for a unix socket")
	return ""
}
