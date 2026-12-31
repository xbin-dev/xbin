//go:build linux

package resenc

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// filesOfAVolume is the ciphertext of a volume of a real gocryptfs with one
// file in it, notes.txt, and the name that file has there.
func filesOfAVolume(t *testing.T) (m *Manager, files map[string][]byte, note string) {
	t.Helper()
	bin := Resolve()
	if bin == "" {
		t.Skip("gocryptfs not found — skipping")
	}
	m = New(t.TempDir(), bin, func(string) ([]byte, error) { return make([]byte, 32), nil })
	t.Cleanup(m.Close)
	mnt, err := m.Ensure("res", "apps~x", "db", false)
	if err != nil {
		t.Skipf("gocryptfs mount failed (no FUSE perms here?): %v", err)
	}
	if err := os.WriteFile(filepath.Join(mnt, "notes.txt"), []byte("years of work"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := m.Unmount("apps~x", "db"); err != nil {
		t.Fatal(err)
	}
	cipher := m.CipherDir("apps~x", "db")
	entries, err := os.ReadDir(cipher)
	if err != nil {
		t.Fatal(err)
	}
	files = map[string][]byte{}
	for _, e := range entries {
		if files[e.Name()], err = os.ReadFile(filepath.Join(cipher, e.Name())); err != nil {
			t.Fatal(err)
		}
		if !OwnFile(e.Name()) {
			note = e.Name()
		}
	}
	if len(files) != 3 || note == "" {
		t.Fatalf("the volume has %d files, want its two keys and one: %v", len(files), entries)
	}
	return m, files, note
}

// A volume is brought back from somewhere else, one file after the other, and
// its tile starts in the middle of it. When all have arrived, everything that
// was in the volume is there: xbind hasn't taken the first files for the rest of
// a making that was cut short, and thrown their keys away.
func TestVolumeBroughtBackFileByFile(t *testing.T) {
	m, files, note := filesOfAVolume(t)
	for i, order := range [][3]string{{confFile, nameKey, note}, {confFile, note, nameKey}, {nameKey, confFile, note}, {nameKey, note, confFile}, {note, confFile, nameKey}, {note, nameKey, confFile}} {
		for n := 1; n < 3; n++ {
			name := fmt.Sprintf("v%d-%d", i, n)
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				cipher := m.CipherDir("apps~x", name)
				if err := os.Mkdir(cipher, 0o700); err != nil {
					t.Fatal(err)
				}
				bring := func(names []string) { // as cp does: it opens what is there and writes over it
					t.Helper()
					for _, f := range names {
						if err := os.WriteFile(filepath.Join(cipher, f), files[f], 0o400); err != nil {
							t.Fatalf("%q, a start after %d of them: %v", order, n, err)
						}
					}
				}
				bring(order[:n])
				_, early := m.Ensure("res", "apps~x", name, false) // (it may well fail)
				bring(order[n:])
				if err := m.Unmount("apps~x", name); err != nil {
					t.Fatal(err)
				}
				mnt, err := m.Ensure("res", "apps~x", name, false)
				if err != nil {
					t.Fatalf("%q, a start after %d of them (%v): afterwards it can't be mounted: %v", order, n, early, err)
				}
				if b, err := os.ReadFile(filepath.Join(mnt, "notes.txt")); err != nil || string(b) != "years of work" {
					t.Errorf("%q, a start after %d of them (%v): afterwards its file reads as %q, %v", order, n, early, b, err)
				}
			})
		}
	}
}

// Whatever a gocryptfs -init that was cut short leaves becomes a volume that can
// be used and that keeps what is stored in it.
func TestVolumeCutShortCanBeUsed(t *testing.T) {
	m, files, _ := filesOfAVolume(t)
	conf := string(files[confFile])
	for what, left := range map[string]map[string]string{
		"its key half written":           {confTemp: conf[:len(conf)/2]},
		"its key only":                   {confFile: conf},
		"an empty key of the names":      {confFile: conf, nameKey: ""},
		"zeros for the key of the names": {confFile: conf, nameKey: strings.Repeat("\x00", 16)},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			name := strings.ReplaceAll(what, " ", "-")
			cipher := m.CipherDir("apps~x", name)
			if err := os.Mkdir(cipher, 0o700); err != nil {
				t.Fatal(err)
			}
			for f, data := range left {
				if err := os.WriteFile(filepath.Join(cipher, f), []byte(data), 0o400); err != nil {
					t.Fatal(err)
				}
			}
			for i := range 2 { // the second time it is a volume with something in it
				mnt, err := m.Ensure("res", "apps~x", name, false)
				if err != nil {
					t.Fatal(err)
				}
				file := filepath.Join(mnt, "data", "x.db")
				if i == 0 {
					if err := os.Mkdir(filepath.Dir(file), 0o700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(file, []byte("hello"), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				if b, err := os.ReadFile(file); err != nil || string(b) != "hello" {
					t.Errorf("mount %d: what was stored reads as %q, %v", i+1, b, err)
				}
				if err := m.Unmount("apps~x", name); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
