package broker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
)

// covers PD-44 01§2.5 H1 — after a switch that deletes main's namespace (user ↔
// unpartitioned, or removing "global") the tile's instance at today's keys —
// global, the unpartitioned one, or a person's shared volume there — starts,
// with main's volumes made anew, empty, on every way out: after a switch to
// user partitions and global, after removing global, and after a switch whose
// wipe stops part-way (500, the request open). Over nsFakeVolumes' stand-in
// gocryptfs, so CI runs it; test/isolated's partitions smoke drives the
// real one on a dev box.
func TestPartitionSwitchMainStartsAgain(t *testing.T) {
	manifest := func(partition string) string {
		m := `{"runtime":"go"`
		if partition != "" {
			m += `,"partition":` + partition
		}
		return m + `,"uses":[{"target":"res:apps/docs/db","role":"writer"},{"target":"res:apps/docs/files","role":"writer"}]}`
	}
	f := newSwitchFxWith(t, map[string]string{"apps/docs/xbin.json": manifest("")})
	runs := nsFakeVolumes(t, f.b)
	files := filepath.Join(f.b.Reg.Root, ".xbin", "resenc", "apps~docs", "files")
	// old puts a file into main's volume, as the instance that runs would
	old := func() {
		t.Helper()
		h := startOf(t, f.b, "apps/docs", nil, "", "")
		defer h.Release()
		if err := os.WriteFile(filepath.Join(files, "old"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old()
	root := auth.Principal{Owner: true}
	// switch asks for spec on a tile holding data (pending) and switches
	// from → to; it returns the fake gocryptfs's runs during the act
	switchTo := func(spec, body string, want int) string {
		t.Helper()
		f.kvPut("apps/docs", "db") // holds data: a request, not auto
		f.write(map[string]string{"apps/docs/xbin.json": manifest(spec)})
		f.rescan()
		if st, _, _ := f.state("apps/docs"); st != registry.PartitionPending {
			t.Fatalf("asking for %s: %v, want pending", spec, st)
		}
		before := runs()
		if code, out := f.act(root, body); code != want {
			t.Fatalf("the switch to %s: %d %v, want %d", spec, code, out, want)
		}
		if f.bucketHas("res:apps/docs/db") {
			t.Errorf("the switch to %s kept main's kv", spec)
		}
		return strings.TrimPrefix(runs(), before)
	}
	check := func(what, ran string) {
		t.Helper()
		if why := f.b.EncryptionHoldReason("apps/docs"); why != "" {
			t.Errorf("%s: the tile's instance at today's keys is held: %s", what, why)
		}
		if cipher := "/data/resources-enc/apps~docs/files\n"; strings.Contains(ran, "mount "+f.b.Reg.Root+cipher) {
			t.Errorf("%s: the switch itself mounted main's volume: %q", what, ran)
		}
		h := startOf(t, f.b, "apps/docs", nil, "", "")
		if ents, err := os.ReadDir(files); err != nil || len(ents) != 0 {
			t.Errorf("%s: the instance starts with files %v (%v), want none", what, ents, err)
		}
		h.Release()
		old()
	}

	// unpartitioned → user + global: everything goes; global runs at today's keys
	check("unpartitioned → user + global", switchTo(`["user","global"]`,
		`{"tile":"apps/docs","act":"switch","from":null,"to":{"user":true,"global":true},"confirm":"apps/docs"}`, 200))
	// removing global: global's data goes; people's shared volumes live there
	check("user + global → user", switchTo(`["user"]`,
		`{"tile":"apps/docs","act":"switch","from":{"user":true,"global":true},"to":{"user":true},"confirm":"apps/docs"}`, 200))

	// a wipe that stops part-way, after main's namespace went: 500, the
	// request stays open, and main's volumes can be had all the same
	hooks := wipeHooks
	t.Cleanup(func() { wipeHooks = hooks })
	registerWipeHook(wipeHook{name: "failing", wipe: func(b *Broker, t wipeTarget, sum *wipeSummary) error {
		if t.DryRun {
			return nil
		}
		return errFailingHook
	}})
	check("a switch that stops part-way", switchTo("",
		`{"tile":"apps/docs","act":"switch","from":{"user":true},"to":null,"confirm":"apps/docs"}`, 500))
	if st, _, req := f.state("apps/docs"); st != registry.PartitionPending || req == nil {
		t.Errorf("after the failed switch: %v %+v, want the request open", st, req)
	}
}

var errFailingHook = errorString("a store can't be wiped")

type errorString string

func (e errorString) Error() string { return string(e) }
