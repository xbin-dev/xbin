package inbox

import (
	"slices"
	"strings"
	"sync"
	"testing"
)

// fakeMirror is the push plane's mutes.
type fakeMirror struct {
	mu    sync.Mutex
	muted map[string][]string
	sets  int
}

func (f *fakeMirror) MutedTiles(u string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.muted[u])
}

func (f *fakeMirror) SetMutedTiles(u string, t []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.muted[u] = slices.Clone(t)
	f.sets++
	return nil
}

// The caps: off keeps nothing, quiet keeps the row quiet and unpushed (a
// muted tile), normal lowers important; governance notices ignore them.
func TestCaps(t *testing.T) {
	r := newStore(t, nil)
	if err := r.s.SetPrefs("alice", Prefs{Sources: map[string]string{"apps/cal": CapQuiet, "apps/off": CapOff, "apps/n": CapNormal}}); err != nil {
		t.Fatal(err)
	}
	q := r.add(Note{User: "alice", Title: "muted", Level: Important})
	row := r.row("alice", q.ID)
	if q.Level != Quiet || q.Push || q.Told != Quiet || q.ToldLimited || row.Limited || row.Asked != Important || !strings.Contains(row.Why, "muted") {
		t.Fatalf("quiet cap: %+v %+v", q, row)
	}
	if off := r.add(Note{User: "alice", Title: "off", Sender: SenderTile, Tile: "apps/off"}); off.Stored || !off.Off || off.Push {
		t.Fatalf("off cap: %+v", off)
	}
	if n := r.add(Note{User: "alice", Title: "n", Level: Important, Sender: SenderTile, Tile: "apps/n"}); n.Level != Normal || n.Told != Normal || !n.Push {
		t.Fatalf("normal cap: %+v", n)
	}
	gov := r.add(Note{User: "alice", Title: "your data was reset", Sender: SenderXbin, Tile: "apps/off", Governance: true})
	if !gov.Stored || gov.Level != Normal || !gov.Push {
		t.Fatalf("governance: %+v", gov)
	}
	// xbind's own rows are capped by "xbin", not by the tile they are about
	_ = r.s.SetPrefs("alice", Prefs{Sources: map[string]string{"apps/cal": CapOff}})
	if x := r.add(Note{User: "alice", Title: "agent finished", Sender: SenderXbin, Tile: "apps/cal"}); !x.Stored || !x.Push {
		t.Fatalf("xbin row under a tile's off: %+v", x)
	}
}

// The push plane's mutes and the caps are one: a cap written here is a mute
// there; a mute an older xbind wrote there is taken over here.
func TestMuteMirror(t *testing.T) {
	m := &fakeMirror{muted: map[string][]string{"alice": {"apps/old"}}}
	r := newStore(t, nil)
	r.s.SetMirror(m)
	// today's mutes become quiet caps at the first touch
	if got := r.s.CapOf("alice", "apps/old"); got != CapQuiet {
		t.Fatalf("imported mute: %q", got)
	}
	// PUT /push/prefs: the listed tiles quiet, an off stays off, the rest's caps kept
	_ = r.s.SetPrefs("alice", Prefs{Sources: map[string]string{"apps/off": CapOff, "apps/n": CapNormal, "apps/old": CapQuiet}})
	if got := m.MutedTiles("alice"); !slices.Equal(got, []string{"apps/off", "apps/old"}) {
		t.Fatalf("mirror after SetPrefs: %v", got)
	}
	pr, err := r.s.SetMutedTiles("alice", []string{"apps/off", "apps/new"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"apps/off": CapOff, "apps/new": CapQuiet, "apps/n": CapNormal}
	if len(pr.Sources) != len(want) || pr.Sources["apps/off"] != CapOff || pr.Sources["apps/new"] != CapQuiet || pr.Sources["apps/n"] != CapNormal {
		t.Fatalf("after SetMutedTiles: %v", pr.Sources)
	}
	if got, _ := r.s.MutedTiles("alice"); !slices.Equal(got, []string{"apps/new", "apps/off"}) {
		t.Fatalf("muted tiles: %v", got)
	}
	// an older xbind (a downgrade) unmuted apps/new and muted apps/x in push.json
	m.mu.Lock()
	m.muted["alice"] = []string{"apps/off", "apps/x"}
	m.mu.Unlock()
	pr, _ = r.s.Prefs("alice")
	if pr.Cap("apps/new") != CapAll || pr.Cap("apps/x") != CapQuiet || pr.Cap("apps/off") != CapOff || pr.Cap("apps/n") != CapNormal {
		t.Fatalf("taken over: %v", pr.Sources)
	}
	// and an add sees it at once
	if res := r.add(Note{User: "alice", Title: "x", Sender: SenderTile, Tile: "apps/x"}); res.Push || res.Level != Quiet {
		t.Fatalf("add under a mute set by an older xbind: %+v", res)
	}
}

func TestPrefsValidate(t *testing.T) {
	for _, bad := range []Prefs{
		{Sources: map[string]string{"apps/x": "loud"}},
		{Sources: map[string]string{"../x": CapQuiet}},
		{Sources: map[string]string{"": CapQuiet}},
		{QuietHours: &QuietHours{From: "25:00", To: "07:00"}},
		{QuietHours: &QuietHours{From: "22:00", To: "07:00", TZ: "Mars/Olympus"}},
		{PhoneQuiet: "loud"},
	} {
		if err := bad.Validate(); err == nil {
			t.Errorf("valid: %+v", bad)
		}
	}
	ok := Prefs{Sources: map[string]string{"/apps/x/": CapQuiet, "xbin": CapNormal, "apps/y": CapAll},
		QuietHours: &QuietHours{From: "22:00", To: "07:00", TZ: "Europe/Warsaw"}, PhoneQuiet: "silent"}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	if len(ok.Sources) != 2 || ok.Sources["apps/x"] != CapQuiet || ok.Sources["xbin"] != CapNormal {
		t.Fatalf("cleaned: %v", ok.Sources)
	}
}
