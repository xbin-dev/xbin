package push

import (
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/inbox"
)

// floodRig is an inbox rig with a small flood bound: 3 as asked, then 4
// kept quiet, then refused (refilling one an hour: nothing comes back
// during a test).
func floodRig(t *testing.T) *doorRig {
	r := newDoorRig(t)
	r.s.o.Limits.Tile, r.s.o.Limits.TileQuiet = Rate{PerHour: 1, Burst: 3}, Rate{PerHour: 1, Burst: 4}
	r.s.tile, r.s.quiet = newLimiter(r.s.o.Limits.Tile, r.s.o.Now), quietLimiter(r.s.o.Limits.TileQuiet, r.s.o.Now)
	return r
}

// covers D347 "past them a notification is stored quiet, never lost, and
// the agent is told why" — the real-model run's A4 lost 3 and 9 of 20
// rows to the per-tile bucket's 429. Past the bucket a notification is a
// quiet row: no push, no badge, waiting for nobody, limited, with the
// person's why; the caller is told {level: quiet, limited, why}. Past the
// bound (TileQuiet) it is refused (429, Retry-After) with words that say
// so. A quiet ask stays as it was. Without an inbox, refused as before.
func TestFloodBoundStoresQuietThenRefuses(t *testing.T) {
	r := floodRig(t)
	r.register(alice, "phone", "handle-alice-1")
	send := func(args map[string]any) (int, map[string]any, string) {
		t.Helper()
		args["user"] = "alice"
		code, out, h := r.call(cal, "POST", "/notify", args)
		return code, out, h.Get("Retry-After")
	}
	for i := 0; i < 3; i++ {
		if code, out, _ := send(map[string]any{"title": "as asked"}); code != 202 || out["level"] != "normal" || out["limited"] != nil {
			t.Fatalf("call %d: %d %v", i+1, code, out)
		}
	}
	r.relay.waitPushes(3)
	before, _ := r.ib.Counts("alice")

	// past the bucket: stored quiet, told why
	code, out, _ := send(map[string]any{"title": "past the bucket", "level": "important", "needs": true, "collapseId": "p1"})
	why, _ := out["why"].(string)
	if code != 202 || out["level"] != "quiet" || out["limited"] != true || out["id"] == nil ||
		why != "this tile sent more than xbin's flood bound (3 at once, 1 an hour), so it was stored quiet: not pushed, not counted. Up to 1 more an hour are kept like this; past that they are refused" {
		t.Fatalf("past the bucket: %d %v", code, out)
	}
	var row inbox.Row
	for _, x := range r.rows("alice", inbox.ViewInbox) {
		if x.Ref == "p1" {
			row = x
		}
	}
	if row.Level != inbox.Quiet || row.Asked != inbox.Important || !row.Limited || row.Needs || row.State != inbox.Unread ||
		row.Why != "Stored as quiet: cal sent more notifications than xbin pushes from one tile (3 at once, 1 an hour); past that they are kept here without a push." {
		t.Fatalf("the row past the bucket: %+v", row)
	}
	// a quiet ask past the bucket: as it was (not limited, nothing to say)
	if code, out, _ := send(map[string]any{"title": "fyi", "level": "quiet"}); code != 202 || out["level"] != "quiet" || out["limited"] != nil || out["why"] != nil {
		t.Fatalf("a quiet ask past the bucket: %d %v", code, out)
	}
	send(map[string]any{"title": "3rd past"})
	send(map[string]any{"title": "4th past"})
	// past the bound: refused, with words and Retry-After
	code, out, retry := send(map[string]any{"title": "too many"})
	if msg, _ := out["error"].(string); code != 429 || retry == "" ||
		msg != "this tile is past xbin's flood bound (3 at once, 1 an hour as asked, then 4 at once, 1 an hour kept quiet); this one was refused, not stored" {
		t.Fatalf("past the bound: %d %v %q", code, out, retry)
	}
	// no push, no badge for anything past the bucket; every row that was taken is there
	time.Sleep(20 * time.Millisecond)
	if n := len(r.relay.pushes()); n != 3 {
		t.Fatalf("%d pushes, want 3", n)
	}
	if after, _ := r.ib.Counts("alice"); after.Badge != before.Badge || after.Unread != before.Unread {
		t.Fatalf("counts moved past the bucket: %+v → %+v", before, after)
	}
	if n := len(r.rows("alice", inbox.ViewInbox)); n != 7 {
		t.Fatalf("%d rows, want 7 (3 as asked, 4 quiet)", n)
	}

	// without an inbox nothing can be kept quiet: refused past the bucket, as before
	plain := newRig(t, func(o *Options) { o.Limits = DefaultLimits; o.Limits.Tile = Rate{PerHour: 1, Burst: 1} })
	plain.call(cal, "POST", "/notify", map[string]any{"user": "alice", "title": "x"})
	if code, out, _ := plain.call(cal, "POST", "/notify", map[string]any{"user": "alice", "title": "x"}); code != 429 {
		t.Fatalf("no inbox, past the bucket: %d %v", code, out)
	}
}

// The door's notify_user past the flood bound says what xbind did, with
// xbind's numbers, and past the bound that nothing was kept.
func TestDoorPastTheFloodBound(t *testing.T) {
	r := floodRig(t)
	ses := session(sesA, "apps/cal", aliceShell)
	for i := 0; i < 3; i++ {
		r.s.told.take(sesA)
		if res := r.say(ses, map[string]any{"title": "x", "level": "quiet"}); !strings.HasPrefix(res.Text, "Kept in alice's inbox as quiet") {
			t.Fatalf("call %d: %s", i+1, res.Text)
		}
	}
	r.s.told.take(sesA) // (those were the last quiet one's)
	res := r.say(ses, map[string]any{"title": "past the bucket"})
	if res.Text != "Kept in alice's inbox as quiet: no sound, not counted. You asked normal: this tile sent more than xbin's flood bound (3 at once, 1 an hour), "+
		"so it was stored quiet: not pushed, not counted. Up to 1 more an hour are kept like this; past that they are refused. Opening it opens this session." {
		t.Fatalf("past the bucket: %s", res.Text)
	}
	if r.s.told.take(sesA) {
		t.Fatal("a notification the flood bound kept quiet counts as having reached them")
	}
	for i := 0; i < 3; i++ {
		r.say(ses, map[string]any{"title": "more", "level": "quiet"})
	}
	if res := r.say(ses, map[string]any{"title": "refused"}); !strings.HasPrefix(res.Text, "Not sent: this tile is past xbin's flood bound (3 at once, 1 an hour as asked, then 4 at once, 1 an hour kept quiet); this one was refused, not stored. xbin takes more in ") ||
		!strings.HasSuffix(res.Text, " s; say it in your reply instead.") {
		t.Fatalf("past the bound: %s", res.Text)
	}
}
