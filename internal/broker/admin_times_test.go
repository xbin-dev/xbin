package broker

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
)

// The admin overview carries what the console filters and sorts components
// by (D323): the owner ref, the directory's birth time and the last change —
// all from memory (the users store, the last scan, the watcher's saves): a
// file changed on disk after the scan changes nothing until the next one.
func TestAuthOverviewOwnerAndTimes(t *testing.T) {
	b, st := orgFixture(t)
	root := b.Reg.Root
	mod := time.Date(2026, 4, 5, 6, 7, 8, 0, time.UTC)
	manifest := filepath.Join(root, "apps/email/xbin.json")
	if _, err := os.Stat(manifest); err != nil {
		t.Skipf("the fixture has no apps/email/xbin.json: %v", err)
	}
	if err := os.Chtimes(manifest, mod, mod); err != nil {
		t.Fatal(err)
	}
	if err := b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	if err := st.SetOwner("apps/calendar", "user:dave"); err != nil {
		t.Fatal(err)
	}
	type row struct {
		Path      string `json:"path"`
		Owner     string `json:"owner"`
		CreatedAt string `json:"createdAt"`
		ChangedAt string `json:"changedAt"`
	}
	ask := func() map[string]row {
		r := httptest.NewRequest("GET", "/api/xbin/auth-overview", nil)
		r = r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{Owner: true}))
		w := httptest.NewRecorder()
		b.apiAuthOverview(w, r)
		var out struct {
			Components []row `json:"components"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err, w.Body.String())
		}
		m := map[string]row{}
		for _, c := range out.Components {
			m[c.Path] = c
		}
		return m
	}
	got := ask()
	email, cal := got["apps/email"], got["apps/calendar"]
	if email.Owner != "org:sales" || cal.Owner != "user:dave" {
		t.Fatalf("owners: %+v %+v", email, cal)
	}
	if email.ChangedAt != "2026-04-05T06:07:08Z" {
		t.Fatalf("changedAt %q, want the manifest's modification time", email.ChangedAt)
	}
	if c, _ := b.Reg.Component("apps/email"); !c.Born.IsZero() {
		if born, err := time.Parse(time.RFC3339, email.CreatedAt); err != nil || born.Unix() != c.Born.Unix() {
			t.Fatalf("createdAt %q, want the directory's birth time %v", email.CreatedAt, c.Born)
		}
	} else if email.CreatedAt != "" {
		t.Fatalf("no birth time known, yet createdAt %q", email.CreatedAt)
	}
	// from memory: a change on disk waits for the scan; a save the watcher saw counts at once
	later := mod.Add(48 * time.Hour)
	if err := os.Chtimes(manifest, later, later); err != nil {
		t.Fatal(err)
	}
	if ask()["apps/email"].ChangedAt != "2026-04-05T06:07:08Z" {
		t.Fatal("the overview read the disk")
	}
	b.Reg.NoteSaved([]string{"apps/email"}, mod.Add(time.Hour))
	if c := ask()["apps/email"].ChangedAt; c != "2026-04-05T07:07:08Z" {
		t.Fatalf("after a save: %q", c)
	}
}
