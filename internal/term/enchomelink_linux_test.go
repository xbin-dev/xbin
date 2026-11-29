//go:build linux && integration

// Run with: go test -tags=integration -run '^TestEncHomeLinked' ./internal/term/

package term

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A person whose homes/<id> is a LINK an operator made (their home on
// another disk) keeps it, exactly as before encrypted homes: their
// sessions start on the linked home, no volume is made, nothing is written
// beside it — never replaced, never anyone's previous home. Their row says
// why. And homes/ itself a link (every home on another disk) changes
// nothing: a plaintext home there is replaced as anywhere.
func TestEncHomeLinkedHome(t *testing.T) {
	x := newEncLive(t)
	disk := t.TempDir() // "another disk"
	elsewhere := filepath.Join(disk, "alice")
	for name, body := range map[string]string{".bashrc": "export LINKED_RC=1\n", "linked-canary": "ON-THE-OTHER-DISK\n"} {
		if err := os.MkdirAll(elsewhere, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(elsewhere, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	link := HomeDir(x.root, "alice")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, link); err != nil {
		t.Fatal(err)
	}
	homesWas := listNames(t, filepath.Dir(link))

	for i := 0; i < 2; i++ {
		out := x.once(t, "alice", "apps/alice", "cat ~/linked-canary; echo SESSION-''WROTE-"+string(rune('A'+i))+" >> ~/wrote; echo DONE-''OK")
		if !strings.Contains(out, "ON-THE-OTHER-DISK") || !strings.Contains(out, "DONE-OK") {
			t.Fatalf("session %d of a linked home:\n%s", i, out)
		}
		if strings.Contains(out, "Your home is new") {
			t.Fatalf("session %d: a linked home was replaced:\n%s", i, out)
		}
	}
	if b, err := os.ReadFile(filepath.Join(elsewhere, "wrote")); err != nil || !strings.Contains(string(b), "SESSION-WROTE-B") {
		t.Fatalf("the sessions did not write the linked home: %q %v", b, err)
	}
	if v := x.store.Volumes(); len(v) != 0 {
		t.Fatalf("a volume was made for a linked home: %+v", v)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("homes/alice is not the operator's link any more: %v %v", fi, err)
	}
	if now := listNames(t, filepath.Dir(link)); now != homesWas && now != homesWas+" .enc" {
		t.Fatalf("something was written beside the linked home: %q, was %q", now, homesWas)
	}
	h, err := x.m.Homes.LookAs("alice", pinOf(x.who["alice"]))
	if err != nil || h.Encrypted || !strings.Contains(h.Says, "a link") {
		t.Fatalf("the linked home's answer: %+v %v", h, err)
	}
}

// listNames is a directory's entry names, sorted, space-separated (".enc"
// last when there: the store's own, made by its probe).
func listNames(t *testing.T, dir string) string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	enc := false
	for _, e := range ents {
		if e.Name() == ".enc" {
			enc = true
			continue
		}
		names = append(names, e.Name())
	}
	out := strings.Join(names, " ")
	if enc {
		out += " .enc"
	}
	return out
}
