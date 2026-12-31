//go:build linux

package resenc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// brokenOff is a volume of a real gocryptfs, unmounted, with one file in it,
// and its ciphertext files. The folder it lay in is there and empty.
func brokenOff(t *testing.T) (m *Manager, cipher string, files map[string][]byte) {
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
	cipher, files = absPath(m.CipherDir("apps~x", "db")), map[string][]byte{}
	entries, err := os.ReadDir(cipher)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if files[e.Name()], err = os.ReadFile(filepath.Join(cipher, e.Name())); err != nil {
			t.Fatal(err)
		}
	}
	if len(files) != 3 {
		t.Fatalf("the volume has %d files, want its two keys and one: %v", len(files), entries)
	}
	if err := os.RemoveAll(cipher); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(cipher, 0o700); err != nil { // (and with it what the folder itself had kept)
		t.Fatal(err)
	}
	return m, cipher, files
}

// A volume is brought back from somewhere else, one file after the other, and
// its tile starts in the middle of it. When all have arrived, everything that
// was in the volume is there: xbind hasn't taken the first files for the rest of
// a making that was cut short, and thrown their keys away.
func TestVolumeBroughtBackFileByFile(t *testing.T) {
	m, cipher, files := brokenOff(t)
	var note string
	for name := range files {
		if !OwnFile(name) {
			note = name
		}
	}
	// put is what cp does: it opens what is there and writes over it
	put := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(cipher, name), files[name], 0o400); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	for _, order := range [][3]string{{confFile, nameKey, note}, {confFile, note, nameKey}, {nameKey, confFile, note}, {nameKey, note, confFile}, {note, confFile, nameKey}, {note, nameKey, confFile}} {
		for n := range 2 {
			for _, name := range order[:n+1] {
				put(name)
			}
			_, early := m.Ensure("res", "apps~x", "db", false) // (it may well fail)
			for _, name := range order[n+1:] {
				put(name)
			}
			if early == nil {
				if err := m.Unmount("apps~x", "db"); err != nil {
					t.Fatal(err)
				}
			}
			mnt, err := m.Ensure("res", "apps~x", "db", false)
			if err != nil {
				t.Errorf("%q, a start after %d of them: afterwards it can't be mounted: %v", order, n+1, err)
			} else {
				if b, err := os.ReadFile(filepath.Join(mnt, "notes.txt")); err != nil || string(b) != "years of work" {
					t.Errorf("%q, a start after %d of them (%v): afterwards its file reads as %q, %v", order, n+1, early, b, err)
				}
				if err := m.Unmount("apps~x", "db"); err != nil {
					t.Fatal(err)
				}
			}
			for name := range files {
				_ = os.Remove(filepath.Join(cipher, name))
			}
			if err := os.Remove(cipher); err != nil { // nothing of an earlier one is left
				t.Fatal(err)
			}
			if err := os.Mkdir(cipher, 0o700); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// Whatever a gocryptfs -init that was cut short leaves becomes a volume that can
// be used and that keeps what is stored in it.
func TestVolumeCutShortCanBeUsed(t *testing.T) {
	m, cipher, files := brokenOff(t)
	conf := string(files[confFile])
	for what, left := range map[string]map[string]string{
		"its key half written":           {confTemp: conf[:len(conf)/2]},
		"its key only":                   {confFile: conf},
		"an empty key of the names":      {confFile: conf, nameKey: ""},
		"zeros for the key of the names": {confFile: conf, nameKey: strings.Repeat("\x00", 16)},
	} {
		for name, data := range left {
			if err := os.WriteFile(filepath.Join(cipher, name), []byte(data), 0o400); err != nil {
				t.Fatal(err)
			}
		}
		for i := range 2 { // the second time it is a volume with something in it
			mnt, err := m.Ensure("res", "apps~x", "db", false)
			if err != nil {
				t.Fatalf("%s: %v", what, err)
			}
			file := filepath.Join(mnt, "data", "x.db")
			if i == 0 {
				if err := os.Mkdir(filepath.Dir(file), 0o700); err != nil {
					t.Fatalf("%s: %v", what, err)
				}
				if err := os.WriteFile(file, []byte("hello"), 0o600); err != nil {
					t.Fatalf("%s: %v", what, err)
				}
			}
			if b, err := os.ReadFile(file); err != nil || string(b) != "hello" {
				t.Errorf("%s, mount %d: what was stored reads as %q, %v", what, i+1, b, err)
			}
			if i == 1 {
				if err := os.RemoveAll(filepath.Dir(file)); err != nil {
					t.Fatal(err)
				}
			}
			if err := m.Unmount("apps~x", "db"); err != nil {
				t.Fatal(err)
			}
		}
		for _, name := range []string{confFile, confTemp, nameKey} {
			_ = os.Remove(filepath.Join(cipher, name))
		}
	}
}
