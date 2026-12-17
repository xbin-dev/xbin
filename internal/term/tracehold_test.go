package term

import (
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/homestore"
	"github.com/xbin-dev/xbin/internal/tracewire"
	"github.com/xbin-dev/xbin/sdk/acp"
)

// covers nx-fix-b B4 — a person's own ended xbin Agent session whose home
// the home rule holds back (a tile not only theirs, whose source they
// haven't trusted; a home replaced; their encrypted one while encrypting
// homes is switched off) answers its trace and kept analyses with what is
// held, why, and what they do to read it again — never resume words. The
// guard is the same: the trace route refuses (gone) while it holds, and
// lets the read through once they trust the tile's source.
func TestTraceHeldSaysWhatIsHeld(t *testing.T) {
	m, tiles, store := homeRig(t)
	tiles.set("apps/alice", func(x *homeTile) { x.owner = "user:alice" })
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	alice := person("alice")
	replacedAt := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	entry := func(id, cwd, kept string, created time.Time) HistoryMeta {
		return HistoryMeta{ID: id, Cwd: cwd, Provider: acp.XbinAgentID, Created: created.Format(time.RFC3339), Ended: created.Add(time.Hour).Format(time.RFC3339),
			Turns: 3, ACPSessionID: "acp-" + id, Loadable: true, HomeKept: kept}
	}

	// a tile not only hers, whose source she hasn't trusted: held, why, and the trust that opens it
	onBob := entry("t1", "apps/bob", "", replacedAt.Add(time.Hour))
	got := m.TraceHeld(alice, onBob)
	for _, want := range []string{
		"This session's trace and the analyses you kept of it are held, not deleted: xbin Agent keeps them in its own database in the home the session ran on",
		"It ran on your own home, and xbin doesn't open your own home on apps/bob now: apps/bob isn't only yours",
		"To read them again, trust its source: in apps/bob's window, the home chip in the status bar, Trust this tile",
		"Its transcript stays readable in Recent sessions.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("held on a tile not trusted: no %q in %q", want, got)
		}
	}
	if strings.Contains(got, "resum") {
		t.Errorf("the read is worded about resuming: %q", got)
	}
	putHistory(t, m, "alice", onBob)
	if _, terr := m.HistoryTrace(alice, HistoryOf(alice), "t1"); terr == nil || terr.Code != tracewire.Gone || terr.Message != got {
		t.Errorf("the trace route: %+v, want gone with %q", terr, got)
	}
	if r := m.ResumeGone(alice, onBob); !strings.Contains(r, "only resumes from it there") {
		t.Errorf("a resume keeps its own words: %q", r)
	}
	trustNow(t, store, tiles, "alice", "apps/bob")
	if got := m.TraceHeld(alice, onBob); got != "" {
		t.Errorf("trusted, the guard still holds the read: %q", got)
	}

	// her plaintext home replaced by an encrypted one, and that one while the switch is off
	inst := strings.Repeat("a", 32)
	f := &fakeHomes{look: map[string]homestore.Home{"alice": {Encrypted: true, Previous: true, PreviousSince: replacedAt.UnixMilli(), Account: homestore.Account{ID: "alice", Instance: inst}}}}
	m.Homes = f
	if got := m.TraceHeld(alice, entry("t2", "apps/alice", homeKeptPlain, replacedAt.Add(-48*time.Hour))); !strings.Contains(got, "held, not deleted") ||
		!strings.Contains(got, "It is not your home now: it ran on your unencrypted home, which a new, encrypted home replaced on 2026-11-29") ||
		!strings.Contains(got, "xbin can't read them") || strings.Contains(got, "resum") {
		t.Errorf("a replaced home: %q", got)
	}
	f.mu.Lock()
	f.look["alice"] = homestore.Home{Why: homestore.WhyOff, Reverted: true, PreviousSince: replacedAt.UnixMilli()}
	f.mu.Unlock()
	if got := m.TraceHeld(alice, entry("t3", "apps/alice", homeKeptEnc+inst, replacedAt.Add(time.Hour))); !strings.Contains(got, "They open again once encrypting homes is switched on again on this host.") {
		t.Errorf("her encrypted home, switched off: %q", got)
	}
	if got := m.TraceHeld(alice, entry("t4", "apps/alice", homeKeptPlain, replacedAt.Add(-48*time.Hour))); got != "" {
		t.Errorf("the home it ran on is in use again: %q", got)
	}
}
