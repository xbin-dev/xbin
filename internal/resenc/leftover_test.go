package resenc

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The making of a volume can be cut short after each of its steps. What is
// left of it is made anew, for nothing was stored in it; a volume with anything
// in it is left exactly as it is.
func TestVolumeThatWasNeverWhole(t *testing.T) {
	const key = "0123456789abcdef"
	whole := map[string]string{confFile: `{"EncryptedKey":"x"}`, nameKey: key}
	for _, c := range []struct {
		what  string
		there map[string]string
		again bool // it is made anew
		fails bool // it can't be mounted: said, and nothing changed
	}{
		{"an empty folder", nil, true, false},
		{"its key half written", map[string]string{confTemp: `{"Encr`}, true, false},
		{"its key only", map[string]string{confFile: whole[confFile]}, true, false},
		{"an empty key of the names", map[string]string{confFile: whole[confFile], nameKey: ""}, true, false},
		{"half a key of the names", map[string]string{confFile: whole[confFile], nameKey: "01234567"}, true, false},
		{"zeros for the key of the names", map[string]string{confFile: whole[confFile], nameKey: strings.Repeat("\x00", 16)}, true, false},
		{"an empty key", map[string]string{confFile: "", nameKey: key}, true, false},
		{"zeros for a key", map[string]string{confFile: strings.Repeat("\x00", 300), nameKey: key}, true, false},
		{"a whole volume", whole, false, false},
		{"a whole one with a rest", map[string]string{confFile: whole[confFile], nameKey: key, confTemp: "{"}, false, false},
		{"files and no key", map[string]string{nameKey: key, "Xy3kq9": "ciphertext"}, false, true},
		{"files and half a key", map[string]string{confFile: `{"Encr`, nameKey: key, "Xy3kq9": "ciphertext"}, false, true},
		{"files and an undo log, no key", map[string]string{nameKey: key, undoFile: "log"}, false, true},
		{"files and no key of the names", map[string]string{confFile: whole[confFile], "Xy3kq9": "ciphertext"}, false, false},
		{"files and zeros for the key of the names", map[string]string{confFile: whole[confFile], nameKey: strings.Repeat("\x00", 16), "Xy3kq9": "ciphertext"}, false, false},
	} {
		m, runs := standIn(t, "", "exit 0")
		cipher := m.CipherDir("apps~x", "db")
		if err := os.MkdirAll(cipher, 0o700); err != nil {
			t.Fatal(err)
		}
		for name, data := range c.there {
			if err := os.WriteFile(filepath.Join(cipher, name), []byte(data), 0o400); err != nil {
				t.Fatal(err)
			}
		}
		_, err := m.Ensure("res", "apps~x", "db", false)
		if err != nil && strings.Contains(err.Error(), "gocryptfs said that the view is mounted, and it isn't") {
			err = nil // so far the stand-in goes
		}
		if (err != nil) != c.fails {
			t.Errorf("%s: %v", c.what, err)
		}
		inits := 0
		for _, r := range runs() {
			if strings.HasPrefix(r.args, "-init ") {
				inits++
			}
		}
		if inits != map[bool]int{true: 1}[c.again] {
			t.Errorf("%s: gocryptfs -init ran %d times", c.what, inits)
		}
		want := c.there
		if c.again {
			want = map[string]string{confFile: "{}\n", nameKey: key}
		}
		got := map[string]string{}
		entries, _ := os.ReadDir(cipher)
		for _, e := range entries {
			b, _ := os.ReadFile(filepath.Join(cipher, e.Name()))
			got[e.Name()] = string(b)
		}
		if a, b := fmt.Sprint(got), fmt.Sprint(want); a != b {
			t.Errorf("%s: the folder has\n  %s\nwant\n  %s", c.what, a, b)
		}
	}
}

// What is said of the files of a deleted tile's volume is said of the volume
// that it was.
func TestEventsOfADeletedTilesVolume(t *testing.T) {
	const scopeKey = ".partitions/apps~x/main/u-1/fs"
	m, _ := standIn(t, xbinFlags, `echo '{"kind":"unreadable","path":"f","block":3}' >&4`)
	heard := make(chan Event, 10)
	m.OnEvent = func(e Event) { heard <- e }
	if _, err := real(m).start(View{Label: scopeKey + "/db", Cipher: "/c", Dir: "/m", Password: "pw", ReadOnly: true}, soon()); err != nil {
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
}
