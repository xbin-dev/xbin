package imports

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/wssettings"
)

// D289 — the schedule's properties, over many instants, periods and tiles:
// the next check is always in the future and never more than a period
// away, falls on the import's own instant, is the same for the same
// inputs (a restart computes it again), and differs between two tiles of a
// workspace and one tile of two workspaces.
func TestNextCheckProperties(t *testing.T) {
	r := rand.New(rand.NewPCG(289, 1))
	everies := []time.Duration{time.Hour, 6 * time.Hour, 24 * time.Hour, 72 * time.Hour, 720 * time.Hour, 90 * time.Minute}
	for i := range 20000 {
		every := everies[r.IntN(len(everies))]
		now := t0.Add(time.Duration(r.Int64N(int64(400 * day)))).Add(time.Duration(r.IntN(1e9)))
		tile := fmt.Sprintf("apps/t%d", r.IntN(1000))
		next := NextCheck(now, every, "ws-a", tile)
		if !next.After(now) || next.Sub(now) > every {
			t.Fatalf("#%d: now %v every %v → %v", i, now, every, next)
		}
		if next.Location() != time.UTC || next.Nanosecond() != 0 {
			t.Fatalf("#%d: %v isn't whole seconds UTC", i, next)
		}
		off := Offset("ws-a", tile, every)
		if (next.Unix()-int64(off/time.Second))%int64(every/time.Second) != 0 {
			t.Fatalf("#%d: %v isn't on %s's instant (offset %v)", i, next, tile, off)
		}
		if again := NextCheck(now, every, "ws-a", tile); !again.Equal(next) {
			t.Fatalf("#%d: not stable", i)
		}
		// on its instant exactly, the next is a period on
		if n2 := NextCheck(next, every, "ws-a", tile); n2.Sub(next) != every.Truncate(time.Second) {
			t.Fatalf("#%d: from its own instant %v: %v", i, next, n2)
		}
	}
	// spread: 200 tiles of one workspace, one tile in 200 workspaces —
	// nearly all distinct (a collision needs the same second of the day)
	for _, spread := range []func(i int) time.Duration{
		func(i int) time.Duration { return Offset("ws-a", fmt.Sprintf("apps/t%d", i), day) },
		func(i int) time.Duration { return Offset(fmt.Sprintf("ws-%d", i), "apps/calendar", day) },
	} {
		seen := map[time.Duration]bool{}
		for i := range 200 {
			seen[spread(i)] = true
		}
		if len(seen) < 198 {
			t.Fatalf("only %d distinct offsets of 200", len(seen))
		}
	}
	if Offset("ws-a", "apps/a", day) == Offset("ws-a", "apps/b", day) || Offset("ws-a", "apps/a", day) == Offset("ws-b", "apps/a", day) {
		t.Fatal("two tiles, or two workspaces, share an instant")
	}
}

// D289 — after failed checks: 1 h, then 4 h, then the regular instant;
// never later than the regular instant.
func TestRetryAt(t *testing.T) {
	now := t0.Add(17 * time.Minute)
	reg := NextCheck(now, day, "ws", "apps/a")
	for failures, want := range map[int]time.Time{1: now.Add(time.Hour), 2: now.Add(4 * time.Hour), 3: reg, 7: reg} {
		if want.After(reg) {
			want = reg
		}
		if got := RetryAt(now, failures, day, "ws", "apps/a"); !got.Equal(want) {
			t.Errorf("failure %d: %v, want %v", failures, got, want)
		}
	}
	if got := RetryAt(now, 2, time.Hour, "ws", "apps/a"); !got.Equal(NextCheck(now, time.Hour, "ws", "apps/a")) {
		t.Errorf("hourly: the retry %v is later than the next check", got)
	}
}

// D289 — the effective policy: the tile's mode and wait over the
// workspace's, every the workspace's; a value out of bounds reads notify.
// Nothing set is a day's wait (D294); a tile's or a workspace's 0s is at
// once.
func TestEffective(t *testing.T) {
	for _, c := range []struct {
		d    wssettings.ImportDefaults
		own  deployments.ImportPolicy
		want Policy
		bad  string
	}{
		{want: Policy{"auto", day, day}},
		{d: wssettings.DefaultImports(), want: Policy{"auto", day, day}},
		{d: wssettings.ImportDefaults{Wait: "0s"}, want: Policy{"auto", 0, day}},
		{d: wssettings.ImportDefaults{Mode: "notify", Wait: "72h", Every: "6h"}, want: Policy{"notify", 72 * time.Hour, 6 * time.Hour}},
		{d: wssettings.ImportDefaults{Mode: "notify", Wait: "72h"}, own: deployments.ImportPolicy{Mode: "auto"}, want: Policy{"auto", 72 * time.Hour, day}},
		{d: wssettings.ImportDefaults{Wait: "72h"}, own: deployments.ImportPolicy{Wait: "0s"}, want: Policy{"auto", 0, day}},
		{own: deployments.ImportPolicy{Mode: "always"}, want: Policy{"notify", day, day}, bad: `the tile's mode must be "auto" or "notify"`},
		{own: deployments.ImportPolicy{Wait: "31d"}, want: Policy{"notify", day, day}, bad: "the tile's wait must be"},
		{d: wssettings.ImportDefaults{Every: "1m"}, want: Policy{"notify", day, day}, bad: "the workspace's every must be"},
		{d: wssettings.ImportDefaults{Wait: "999h"}, own: deployments.ImportPolicy{Wait: "1h"}, want: Policy{"notify", time.Hour, day}, bad: "the workspace's wait"},
	} {
		got, err := Effective(c.d, c.own)
		if got != c.want || (err == nil) != (c.bad == "") || err != nil && !strings.Contains(err.Error(), c.bad) {
			t.Errorf("%+v %+v: %+v %v", c.d, c.own, got, err)
		}
	}
	if w := (Policy{"auto", 168 * time.Hour, 90 * time.Minute}).Wire(); w != (PolicyWire{Mode: "auto", Wait: "168h", Every: "90m"}) {
		t.Errorf("wire %+v", w)
	}
	if p, err := CheckPolicy(deployments.ImportPolicy{Mode: "notify", Wait: "24h0m0s"}); err != nil || p.Wait != "24h" {
		t.Errorf("CheckPolicy %+v %v", p, err)
	}
	for _, bad := range []deployments.ImportPolicy{{Mode: "x"}, {Wait: "-1s"}, {Wait: "721h"}} {
		if _, err := CheckPolicy(bad); err == nil {
			t.Errorf("CheckPolicy %+v: nil", bad)
		}
	}
	for f, ok := range map[gitsrc.Follow]bool{
		{Kind: "branch", Name: "main"}: true, {Kind: "branch", Name: "feature/x"}: true, {Kind: "tags"}: true, {Kind: "pin", Name: "v1.2.0"}: true,
		{Kind: "tags", Name: "calendar-"}: true, {Kind: "tags", Name: "tiles/calendar/"}: true, // the tags' prefix (spec §2.1)
		{Kind: "tags", Name: "cal v"}: false, {Kind: "tags", Name: "cal*"}: false, {Kind: "tags", Name: "-x"}: false,
		{Kind: "branch"}: false, {Kind: "pin"}: false, {Kind: "branch", Name: "-x"}: false,
		{Kind: "branch", Name: "a b"}: false, {Kind: "branch", Name: "a\nb"}: false, {Kind: "commit", Name: "x"}: false,
	} {
		if err := CheckFollow(f); (err == nil) != ok {
			t.Errorf("CheckFollow %+v: %v", f, err)
		}
	}
}

// D289 — the state file: round trip in RFC 3339 UTC, keys this xbind
// doesn't know kept, bounds held, a corrupt or oversized file read as the
// empty state with a sentence for check.error.
func TestStateFile(t *testing.T) {
	s := NewStore(t.TempDir())
	if st, err := s.Load("apps/a"); err != nil || len(st.Seen) != 0 || s.Exists("apps/a") {
		t.Fatalf("no file: %+v %v", st, err)
	}
	local := time.FixedZone("CET", 3600)
	st := State{For: "x", Seen: []Seen{{Commit: id("b"), Seen: t0.In(local).Add(500 * time.Millisecond), Subject: strings.Repeat("s", 300)}},
		Failed: &Failed{Commit: id("c"), Error: "the backend didn't build", At: t0, Deploy: 7},
		Check:  Check{Last: t0, Next: t0.Add(day), Failures: 1, Error: "couldn't reach github.com: x"},
		Told:   &Told{Commit: id("c"), What: TellFailed}}
	if err := s.Save("apps/a", st); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(s.Path("apps/a"))
	for _, want := range []string{`"seen": "2026-12-01T09:00:00Z"`, `"next": "2026-12-02T09:00:00Z"`, `"deploy": 7`, `"what": "failed"`} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("the file lacks %s:\n%s", want, raw)
		}
	}
	if filepath.Dir(s.Path("apps/a")) != filepath.Join(s.root, "data", "imports") || !strings.HasSuffix(s.Path("apps/a"), ".json") {
		t.Fatalf("path %s", s.Path("apps/a"))
	}
	// a newer xbind's key survives a read and a write
	withNew := strings.Replace(string(raw), `"for": "x",`, `"for": "x", "later": {"k": [1, 2]},`, 1)
	if err := os.WriteFile(s.Path("apps/a"), []byte(withNew), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load("apps/a")
	if err != nil || len(got.Seen[0].Subject) > maxSubject || got.Failed.Deploy != 7 || !got.Seen[0].Seen.Equal(t0) {
		t.Fatalf("read back: %+v %v", got, err)
	}
	got.Check.Failures = 2
	if err := s.Save("apps/a", got); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(s.Path("apps/a"))
	if !strings.Contains(string(raw), `"later": {`) || !strings.Contains(string(raw), `"failures": 2`) {
		t.Fatalf("a kept key lost:\n%s", raw)
	}
	// at most maxSeen entries, the newest kept
	many := State{}
	for i := range 40 {
		many.Seen = append(many.Seen, Seen{Commit: id(fmt.Sprint(i)), Seen: t0})
	}
	_ = s.Save("apps/b", many)
	if got, _ := s.Load("apps/b"); len(got.Seen) != maxSeen || got.Seen[0].Commit != id("8") {
		t.Fatalf("bounded: %d", len(got.Seen))
	}
	// corrupt, oversized: empty, with a sentence
	for name, body := range map[string]string{"corrupt": `{"seen": [`, "array": `[1]`, "badtime": `{"seen":[{"commit":"x","seen":"yesterday"}]}`, "big": `{"x":"` + strings.Repeat("a", maxStateFile) + `"}`} {
		tile := "apps/" + name
		_ = os.WriteFile(s.Path(tile), []byte(body), 0o644)
		st, err := s.Load(tile)
		if err == nil || len(st.Seen) != 0 || !strings.HasPrefix(st.Check.Error, "The update checker's record of "+tile+" couldn't be read") ||
			strings.Contains(st.Check.Error, s.root) || len(st.Check.Error) > maxText {
			t.Errorf("%s: %+v %v", name, st.Check, err)
		}
	}
	if err := s.Remove("apps/a"); err != nil || s.Exists("apps/a") || s.Remove("apps/a") != nil {
		t.Fatal("remove")
	}
}

// D289 — what managers read: each state's alert says what happened and
// what to do; the push is the alert with a title.
func TestTellWords(t *testing.T) {
	rec := branchRec("a")
	rec.Current.Tag = "v1.0"
	st := State{Seen: []Seen{{Commit: id("b"), Subject: "Add recurring events"}},
		Failed: &Failed{Commit: id("c"), Tag: "v1.2", Error: "the backend didn't build."},
		Review: &Review{Commit: id("d"), Why: "asks for another partition mode"},
		Check:  Check{Failures: 3, Error: "couldn't reach github.com: fatal: unable to access"}}
	for what, want := range map[string]string{
		TellFailed:      "The update of apps/cal to v1.2 didn't go through: the backend didn't build. main keeps running v1.0.",
		TellReview:      "An update of apps/cal needs a tile manager: " + id("d")[:7] + " asks for another partition mode.",
		TellUpdate:      "An update of apps/cal is waiting for a tile manager: " + id("b")[:7] + " (Add recurring events).",
		TellUnreachable: "apps/cal hasn't been able to check github.com/acme/tiles/calendar for updates 3 times in a row: couldn't reach github.com",
	} {
		commit := map[string]string{TellFailed: id("c"), TellReview: id("d"), TellUpdate: id("b")}[what]
		a := AlertFor("apps/cal", rec, st, Told{Commit: commit, What: what})
		if a == nil || !strings.HasPrefix(a.Message, want) || strings.Contains(a.Message, "·") || a.Level != "warn" {
			t.Errorf("%s: %+v", what, a)
		}
		kind, title, body := PushFor("apps/cal", rec, st, Told{Commit: commit, What: what})
		if kind != "tile."+a.Kind || !strings.Contains(title, "apps/cal") || body != a.Message {
			t.Errorf("%s push: %s %q %q", what, kind, title, body)
		}
	}
	if AlertFor("apps/cal", rec, st, Told{}) != nil {
		t.Error("an alert for nothing")
	}
	if got := Version(id("b"), ""); got != id("b")[:7] || Version(id("b"), "v2") != "v2" {
		t.Error("Version")
	}
	if got := cut("ąąą", 5); got != "ą…" {
		t.Errorf("cut %q", got)
	}
}
