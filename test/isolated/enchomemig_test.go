//go:build linux && integration

package isolated

// An existing, unencrypted home moved into its encrypted volume by an
// admin, end to end on a real xbind (D256): the route, the daemon's own
// bx in its confined runs, the sessions' hold on the plaintext home.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/xbindtest"
)

type ehMigOut struct {
	Result, State, Why, Path, Digest string
	Verified                         int64
	Kept                             *struct {
		Path  string
		Bytes int64
		Since int64
	}
	Notes []string
}

// A person's existing home is refused while they have a session open, then
// moved once they have none: the volume is their home from then on — a new
// session reads what the old home held, and what it writes lands in the
// volume — and homes/<id> is byte for byte what it was. Only an admin asks;
// the root token's home is never moved.
func TestEncryptedHomeMigration(t *testing.T) {
	a := xbindtest.Require(t)
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true})
	ehNeed(t, d)
	ehTiles(t, d, "apps/erin")
	d.AddUser(t, "erin", "pw-erin-3b7a10", "user", map[string]string{"apps/erin": "terminal"})
	d.AddUser(t, "carol", "pw-carol-5c2e81", "admin", nil)
	ehOwn(t, d, map[string]string{"apps/erin": "user:erin"})
	erin := xbindtest.H("Authorization", "Bearer "+d.Login(t, "erin", "pw-erin-3b7a10"))
	carol := xbindtest.H("Authorization", "Bearer "+d.Login(t, "carol", "pw-carol-5c2e81"))

	// erin's home is one an earlier xbind made: plaintext, her files in it
	home := filepath.Join(d.WS, "homes", "erin")
	for rel, body := range map[string]string{".bashrc": "# erin's own\n", ".zshrc": "# z\n", ".bash_profile": "# p\n", ".ssh/id": "KEY-OF-erin\n", "notes/a.txt": "a note\n"} {
		p := filepath.Join(home, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("notes/a.txt", filepath.Join(home, "link")); err != nil {
		t.Fatal(err)
	}
	migrate := func(cred xbindtest.Header) ehMigOut {
		t.Helper()
		var out ehMigOut
		d.Must(t, "POST", "/api/xbin/homes/erin/migrate", nil, 200, cred).Decode(t, &out)
		return out
	}
	// a session of hers is open (and writes her plaintext home): refused,
	// nothing made
	s1 := w2OpenTerm(t, d, "apps/erin", erin)
	if out, rc := s1.run(t, "echo FROM-HER-SESSION > ~/from-session && echo ok", time.Minute); rc != 0 {
		t.Fatalf("erin's session on her plaintext home: %s", out)
	}
	if out := migrate(carol); out.Result != "not-migrated" || !strings.Contains(out.Why, "session") {
		t.Fatalf("with erin's session open: %+v", out)
	}
	if vols, _ := filepath.Glob(filepath.Join(d.WS, "homes", ".enc", "erin.*")); len(vols) != 0 {
		t.Fatalf("a volume was made with her session open: %v", vols)
	}
	if r := d.Call(t, "POST", "/api/xbin/homes/erin/migrate", nil, erin); r.Status != 403 {
		t.Fatalf("erin asks to move her own home: %d", r.Status)
	}
	if r := d.Call(t, "POST", "/api/xbin/homes/owner/migrate", nil, carol); r.Status != 404 {
		t.Fatalf("the owner key's home: %d %s", r.Status, r)
	}
	d.Call(t, "DELETE", "/ws/term?session="+s1.id, nil)
	before := hcTree(t, home)
	// wait on what the move itself waits for — the session's hold on the
	// home released, which comes after its row is gone — by asking it: a
	// refused move makes nothing, so asking again is safe
	var out ehMigOut
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		out = migrate(carol)
		if out.Result != "not-migrated" || !strings.Contains(out.Why, "session") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("erin's session's hold on her home was never released: %+v", out)
		}
	}
	if out.Result != "encrypted" || out.State != "encrypted" || len(out.Digest) != 64 || out.Kept == nil || out.Kept.Path != "homes/erin" {
		t.Fatalf("the move: %+v", out)
	}
	if after := hcTree(t, home); after != before {
		t.Fatalf("homes/erin changed in the move:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	// a new session: the volume, with what the home held
	s2 := w2OpenTerm(t, d, "apps/erin", erin)
	got, rc := s2.run(t, "cat ~/from-session ~/notes/a.txt ~/.ssh/id; readlink ~/link; echo NEW-AFTER > ~/after", time.Minute)
	if rc != 0 || !strings.Contains(got, "FROM-HER-SESSION") || !strings.Contains(got, "a note") || !strings.Contains(got, "KEY-OF-erin") || !strings.Contains(got, "notes/a.txt") {
		t.Fatalf("erin's session after the move:\n%s", got)
	}
	if r := ehRows(t, d, erin)[s2.id]; r.Home == nil || r.Home.Encryption != "encrypted" {
		t.Fatalf("erin's row after the move: %+v", r.Home)
	}
	if after := hcTree(t, home); after != before {
		t.Fatal("a session after the move wrote the kept original")
	}
	// the list says it
	var hl struct {
		Homes []struct {
			User, Encryption, State string
			Verified                *struct{ Digest string }
			Kept                    *struct{ Path string }
		}
	}
	d.Must(t, "GET", "/api/xbin/homes", nil, 200, carol).Decode(t, &hl)
	found := false
	for _, h := range hl.Homes {
		if h.User == "erin" {
			found = true
			if h.State != "encrypted" || h.Encryption != "encrypted" || h.Verified == nil || h.Verified.Digest != out.Digest || h.Kept == nil || h.Kept.Path != "homes/erin" {
				t.Fatalf("erin's row in GET /homes: %+v", h)
			}
		}
	}
	if !found {
		t.Fatal("no row for erin")
	}
	// again: nothing to do
	if again := migrate(carol); again.Result != "encrypted" || len(again.Notes) == 0 {
		t.Fatalf("a second move: %+v", again)
	}
}
