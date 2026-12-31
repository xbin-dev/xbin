package resenc

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The making of a volume can be cut short after each of its steps. What is left
// of it is finished, and nothing else is touched: a key least of all.
func TestVolumeThatWasNeverWhole(t *testing.T) {
	const conf, key = `{"EncryptedKey":"x"}`, "0123456789abcdef"
	made := map[string]string{confFile: "{}\n", nameKey: key} // what the stand-in's -init writes
	for _, c := range []struct {
		what  string
		there map[string]string
		want  map[string]string // afterwards; "new": 16 bytes that weren't there
		fails bool              // it can't be mounted, and says so
	}{
		{"an empty folder", nil, made, false},
		{"its key half written", map[string]string{confTemp: `{"Encr`}, made, false},
		{"its key only", map[string]string{confFile: conf}, map[string]string{confFile: conf, nameKey: "new"}, false},
		{"an empty key of the names", map[string]string{confFile: conf, nameKey: ""}, map[string]string{confFile: conf, nameKey: "new"}, false},
		{"half a key of the names", map[string]string{confFile: conf, nameKey: "01234567"}, map[string]string{confFile: conf, nameKey: "new"}, false},
		{"zeros for the key of the names", map[string]string{confFile: conf, nameKey: strings.Repeat("\x00", 16)}, map[string]string{confFile: conf, nameKey: "new"}, false},
		{"a whole volume", map[string]string{confFile: conf, nameKey: key}, nil, false},
		{"a whole one with a rest", map[string]string{confFile: conf, nameKey: key, confTemp: "{"}, nil, false},
		{"files and no key of the names", map[string]string{confFile: conf, "Xy3kq9": "ciphertext"}, nil, false},
		{"files and zeros for the key of the names", map[string]string{confFile: conf, nameKey: strings.Repeat("\x00", 16), "Xy3kq9": "ciphertext"}, nil, false},
		{"files and no key", map[string]string{nameKey: key, "Xy3kq9": "ciphertext"}, nil, true},
		{"files only", map[string]string{"Xy3kq9": "ciphertext"}, nil, true},
		{"an undo log and no key", map[string]string{nameKey: key, undoFile: "log"}, nil, true},
		// not what a cut leaves: somebody is bringing the volume back
		{"the key of the names only", map[string]string{nameKey: key}, nil, true},
		{"an empty key", map[string]string{confFile: "", nameKey: key}, nil, false}, // (the mount says what is wrong with it)
	} {
		m, _ := standIn(t, "", "exit 0")
		cipher := m.CipherDir("apps~x", "db")
		if err := os.MkdirAll(cipher, 0o700); err != nil {
			t.Fatal(err)
		}
		for name, data := range c.there {
			if err := os.WriteFile(filepath.Join(cipher, name), []byte(data), 0o400); err != nil {
				t.Fatal(err)
			}
		}
		for range 2 { // and what was put right stays as it is
			_, err := m.Ensure("res", "apps~x", "db", false)
			if (err != nil) != c.fails || err != nil && !strings.Contains(err.Error(), confFile) {
				t.Errorf("%s: %v", c.what, err)
			}
			got := map[string]string{}
			entries, _ := os.ReadDir(cipher)
			for _, e := range entries {
				b, _ := os.ReadFile(filepath.Join(cipher, e.Name()))
				got[e.Name()] = string(b)
			}
			want := maps.Clone(c.want)
			if want == nil {
				want = c.there
			}
			if k := got[nameKey]; want[nameKey] == "new" && len(k) == 16 && k != key && k != strings.Repeat("\x00", 16) {
				want[nameKey] = k
				c.want = want
			}
			if a, b := fmt.Sprintf("%q", got), fmt.Sprintf("%q", want); a != b {
				t.Errorf("%s: the folder has\n  %s\nwant\n  %s", c.what, a, b)
			}
		}
	}
}

// A read-only view of a volume that gocryptfs left its undo log in is mounted
// once to write first, and only then. What is said of its files is said of the
// volume the key is of.
func TestViewOfAVolumeWithAnUndoLog(t *testing.T) {
	const scopeKey = ".partitions/apps~x/main/u-1/fs"
	for _, left := range []bool{false, true} {
		m, runs := standIn(t, xbinFlags, `case "$*" in *" -ro "*) echo '{"kind":"unreadable","path":"f","block":3}' >&4 ;; esac`)
		heard := make(chan Event, 10)
		m.OnEvent = func(e Event) { heard <- e }
		dir := filepath.Join(t.TempDir(), "db")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		conf, _ := json.Marshal(map[string]string{"EncryptedKey": "x"})
		files := map[string]string{confFile: string(conf)}
		if left {
			files[undoFile] = "log"
		}
		for name, data := range files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		done, err := m.MountView(scopeKey+"/db", dir, filepath.Join(dir, "..", "view"))
		if err != nil {
			t.Fatal(err)
		}
		select {
		case e := <-heard:
			if e != (Event{ScopeKey: scopeKey, Name: "db", Kind: Unreadable, Path: "f", Block: 3}) {
				t.Errorf("heard %+v", e)
			}
		case <-time.After(10 * time.Second):
			t.Error("nothing heard")
		}
		if err := done(); err != nil {
			t.Error(err)
		}
		var modes []string
		for _, r := range runs() {
			modes = append(modes, map[bool]string{true: "read", false: "write"}[strings.Contains(r.args, " -ro ")])
		}
		if want := map[bool]string{false: "read", true: "write read"}[left]; strings.Join(modes, " ") != want {
			t.Errorf("with an undo log %v: mounted to %q, want %q", left, modes, want)
		}
	}
}
