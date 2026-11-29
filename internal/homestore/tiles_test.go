package homestore

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
)

const (
	tileA = "hc_0123456789abcdef01234567"
	tileB = "hc_76543210fedcba9876543210"
)

// tileStore is a Store with alice's home encrypted, its confined runs
// answered by run (nil: every run succeeds and prints nothing).
func tileStore(t *testing.T, run func(confine.Cmd) (confine.Result, error)) (*Store, *fakes, Account) {
	t.Helper()
	s, f := newTestStore(t, nil)
	a := acct("alice")
	if err := s.Create(a); err != nil {
		t.Fatal(err)
	}
	s.runTool = func(_ context.Context, c confine.Cmd) (confine.Result, error) {
		if run != nil {
			return run(c)
		}
		return confine.Result{}, nil
	}
	return s, f, a
}

// A tile's home is a lease's own: an overlay mounted in the person's ONE
// hold the first time a session needs it, cloned for each, unmounted when
// the last is gone (the hold stays for the real home's session); a lease
// mounts one home — its own, or one tile's — never both, never two tiles.
func TestTileLeases(t *testing.T) {
	s, f, a := tileStore(t, nil)
	own, err := s.Acquire(a)
	if err != nil {
		t.Fatal(err)
	}
	if m, err := own.Mount(); err != nil {
		t.Fatal(err)
	} else {
		m.Close()
	}
	if _, err := own.MountTile(tileA); err == nil {
		t.Fatal("the real home's lease mounted a tile's home")
	}
	l1, _ := s.Acquire(a)
	l2, _ := s.Acquire(a)
	for _, l := range []*Lease{l1, l2} {
		m, err := l.MountTile(tileA)
		if err != nil {
			t.Fatal(err)
		}
		m.Close()
	}
	if m, err := l1.MountTile(tileA); err != nil { // (again, the same tile: a seed's clone)
		t.Fatal(err)
	} else {
		m.Close()
	}
	if _, err := l1.MountTile(tileB); err == nil {
		t.Fatal("one lease mounted two tiles' homes")
	}
	if _, err := l1.Mount(); err == nil {
		t.Fatal("a tile's lease mounted the real home")
	}
	if _, err := l1.MountTile("../home"); err == nil {
		t.Fatal("a tile id that is a path was taken")
	}
	hs := f.all()
	if len(hs) != 1 {
		t.Fatalf("holds: %d, want the person's one", len(hs))
	}
	h := hs[0]
	if len(h.added) != 1 || h.added[0].Name != "t."+tileA || h.added[0].Upper != "tiles/"+tileA+"/home" || h.added[0].Work != "tiles/"+tileA+"/work" || h.added[0].Lower != "" || h.added[0].Mode != 0o700 {
		t.Fatalf("the overlays mounted: %+v", h.added)
	}
	if err := l1.Release(); err != nil {
		t.Fatal(err)
	}
	if len(h.dropped) != 0 {
		t.Fatal("a tile's overlay was unmounted while a session still had it")
	}
	if err := l2.Release(); err != nil {
		t.Fatal(err)
	}
	if len(h.dropped) != 1 || h.dropped[0] != "t."+tileA || h.closed.Load() {
		t.Fatalf("after the tile's last session: dropped %v, hold ended %v", h.dropped, h.closed.Load())
	}
	// the record has it, made when it was first mounted
	homes, err := s.TileHomes(a)
	if err != nil || len(homes) != 1 || homes[0].ID != tileA || homes[0].Since == 0 || homes[0].Bytes != -1 || homes[0].Seeded {
		t.Fatalf("the record: %+v %v", homes, err)
	}
	if err := s.MarkTileSeeded(a, tileA); err != nil || !s.TileSeeded(a, tileA) {
		t.Fatalf("seeded: %v", err)
	}
	// mounted again in the same hold: added again
	l3, _ := s.Acquire(a)
	if m, err := l3.MountTile(tileA); err != nil {
		t.Fatal(err)
	} else {
		m.Close()
	}
	if len(h.added) != 2 {
		t.Fatalf("a tile mounted again: %+v", h.added)
	}
	// the last lease of all is a tile's: the hold ends — no separate unmount
	_ = own.Release()
	_ = l3.Release()
	if !h.closed.Load() || len(h.dropped) != 1 {
		t.Fatalf("the last lease: hold ended %v, dropped %v", h.closed.Load(), h.dropped)
	}
	// an overlay that cannot be mounted is the session's error, and leaves
	// nothing counted
	l4, _ := s.Acquire(a)
	defer l4.Release()
	h4 := f.all()[1]
	h4.mu.Lock()
	h4.addErr = errors.New("overlay: no space")
	h4.mu.Unlock()
	if _, err := l4.MountTile(tileB); err == nil || !strings.Contains(err.Error(), "could not be mounted") {
		t.Fatalf("a failed mount: %v", err)
	}
	if s.holds[a.volume()].tiles[tileB] != 0 {
		t.Fatal("a failed mount was counted")
	}
}

// Forget removes a tile's home from the volume by a confined run over the
// raw volume — never while a session is on it, never while the vault is
// sealed — unmounting its overlay in the hold first, and takes it out of
// the record; no session mounts it while that runs.
func TestForgetTile(t *testing.T) {
	var runs []confine.Cmd
	block := make(chan struct{})
	var inRun chan struct{}
	s, f, a := tileStore(t, func(c confine.Cmd) (confine.Result, error) {
		runs = append(runs, c)
		if inRun != nil {
			close(inRun)
			<-block
		}
		return confine.Result{}, nil
	})
	l, _ := s.Acquire(a)
	m, _ := l.MountTile(tileA)
	m.Close()
	if err := s.ForgetTile(context.Background(), a, tileA); !errors.Is(err, ErrTileInUse) {
		t.Fatalf("forget with a session on it: %v", err)
	}
	if len(runs) != 0 {
		t.Fatal("a removal ran while a session was on the home")
	}
	// the session goes, but another session of hers keeps the hold — and the
	// overlay's unmount fails once: nothing is removed
	other, _ := s.Acquire(a)
	om, _ := other.Mount()
	om.Close()
	h := f.all()[0]
	h.mu.Lock()
	h.dropErr = errors.New("busy")
	h.mu.Unlock()
	_ = l.Release() // (its unmount failed: still mounted in the hold)
	if err := s.ForgetTile(context.Background(), a, tileA); err == nil || !strings.Contains(err.Error(), "nothing was removed") || len(runs) != 0 {
		t.Fatalf("forget whose unmount fails: %v (%d runs)", err, len(runs))
	}
	h.mu.Lock()
	h.dropErr = nil
	h.mu.Unlock()
	inRun, done := make(chan struct{}), make(chan error, 1)
	go func() { done <- s.ForgetTile(context.Background(), a, tileA) }()
	<-inRun
	l2, _ := s.Acquire(a)
	if _, err := l2.MountTile(tileA); err == nil || !strings.Contains(err.Error(), "being forgotten") {
		t.Fatalf("a mount while it is being removed: %v", err)
	}
	_ = l2.Release()
	close(block)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	inRun = nil
	c := runs[0]
	if c.Argv[0] != "sh" || !strings.Contains(strings.Join(c.Argv, " "), volMount+"/tiles/"+tileA) || !c.FSCaps || len(c.Binds) != 1 || c.Binds[0].Mount == nil {
		t.Fatalf("the removal's run: %+v", c)
	}
	if !strings.Contains(c.Argv[2], "-xdev") || !strings.Contains(c.Argv[2], "-delete") {
		t.Fatalf("the removal follows links or other filesystems: %q", c.Argv[2])
	}
	if homes, _ := s.TileHomes(a); len(homes) != 0 {
		t.Fatalf("the record after the forget: %+v", homes)
	}
	if got := h.dropped; len(got) == 0 || got[len(got)-1] != "t."+tileA {
		t.Fatalf("the overlay was not unmounted before the removal: %v", got)
	}
	_ = other.Release()
	if err := s.ForgetTile(context.Background(), a, "hc_nope"); !errors.Is(err, ErrNoTileHome) {
		t.Fatalf("a bad id: %v", err)
	}
}

// Sizes: one confined run of du over the raw volume, its answer read line
// by line — a line that is not a tile's home is not taken — and written to
// the record with when; a tile it could not measure keeps what it had.
// MeasureDue measures only when that is due: never sealed (that is said),
// at once for a tile never measured, again after 30 s while the home is
// open and after an hour when it is not.
func TestMeasureTiles(t *testing.T) {
	out := ""
	var runs int
	s, _, a := tileStore(t, func(c confine.Cmd) (confine.Result, error) {
		runs++
		if c.Argv[0] != "du" || !c.FSCaps || len(c.Binds) != 1 || c.Binds[0].Mount == nil || !c.Binds[0].RO {
			t.Errorf("the measure's run: %+v", c)
		}
		return confine.Result{Stdout: []byte(out)}, errors.New("exit status 1")
	})
	for _, id := range []string{tileA, tileB} {
		l, _ := s.Acquire(a)
		m, _ := l.MountTile(id)
		m.Close()
		_ = l.Release()
	}
	out = "12\t" + volMount + "/tiles/" + tileA + "/home\n" + "99\t/etc\n" + "x\t" + volMount + "/tiles/" + tileB + "/home\n"
	now := time.UnixMilli(1_800_000_000_000)
	s.clock = func() time.Time { return now }
	got, err := s.MeasureTiles(context.Background(), a)
	if err != nil || len(got) != 1 || got[tileA] != 12<<10 {
		t.Fatalf("measured: %v %v", got, err)
	}
	homes, _ := s.TileHomes(a)
	for _, h := range homes {
		switch h.ID {
		case tileA:
			if h.Bytes != 12<<10 || h.Measured != now.UnixMilli() {
				t.Fatalf("tile A: %+v", h)
			}
		case tileB:
			if h.Bytes != -1 || h.Measured != 0 {
				t.Fatalf("tile B, not measured: %+v", h)
			}
		}
	}
	sealed := false
	p := &Policy{Store: s, UID: func(id string) (string, bool) { return a.Instance, id == "alice" }, Sealed: func() bool { return sealed }}
	runs = 0
	if err := p.MeasureDue(context.Background(), "alice"); err != nil || runs != 1 { // tile B was never measured
		t.Fatalf("due (one never measured): %v, %d runs", err, runs)
	}
	out = "1\t" + volMount + "/tiles/" + tileA + "/home\n1\t" + volMount + "/tiles/" + tileB + "/home\n"
	_ = p.MeasureDue(context.Background(), "alice")
	runs = 0
	now = now.Add(time.Minute)
	if err := p.MeasureDue(context.Background(), "alice"); err != nil || runs != 0 {
		t.Fatalf("not due (a minute, the home not open): %v, %d runs", err, runs)
	}
	l, _ := s.Acquire(a)
	if err := p.MeasureDue(context.Background(), "alice"); err != nil || runs != 1 {
		t.Fatalf("due (the home is open, measured a minute ago): %v, %d runs", err, runs)
	}
	_ = l.Release()
	runs = 0
	now = now.Add(2 * time.Hour)
	sealed = true
	if err := p.MeasureDue(context.Background(), "alice"); !IsSealed(err) || runs != 0 {
		t.Fatalf("sealed: %v, %d runs", err, runs)
	}
	if err := p.ForgetTile(context.Background(), "alice", Pin{}, tileA); !IsSealed(err) || runs != 0 {
		t.Fatalf("forget, sealed: %v", err)
	}
	sealed = false
	if err := p.MeasureDue(context.Background(), "alice"); err != nil || runs != 1 {
		t.Fatalf("due (two hours): %v, %d runs", err, runs)
	}
	// a person whose home is not encrypted has none here
	if _, homes, ok, err := (&Policy{Store: s, UID: func(string) (string, bool) { return "", true }}).TileHomes("bob"); ok || err != nil || homes != nil {
		t.Fatalf("a plaintext home's tile homes: %v %v %v", homes, ok, err)
	}
}

// A tile home forgotten while a measure of it is under way stays
// forgotten: the measure's answer, or a seed's mark, never writes a record
// of a tile home back (the UI harness's termHome@iso: after a forget the
// home stayed listed, and a second forget met it with no tile). Only a
// mount — the home there — records one.
func TestForgottenTileHomeStaysForgotten(t *testing.T) {
	var s *Store
	var a Account
	forgot := false
	s, _, a = tileStore(t, func(c confine.Cmd) (confine.Result, error) {
		if c.Argv[0] == "du" && !forgot {
			// the forget runs while the du is out: it finds no lease on the tile
			forgot = true
			if err := s.ForgetTile(context.Background(), a, tileA); err != nil {
				t.Errorf("the forget during the measure: %v", err)
			}
			return confine.Result{Stdout: []byte("12\t" + volMount + "/" + volTiles + "/" + tileA + "/" + volHome + "\n")}, nil
		}
		return confine.Result{}, nil
	})
	l, err := s.Acquire(a)
	if err != nil {
		t.Fatal(err)
	}
	m, err := l.MountTile(tileA)
	if err != nil {
		t.Fatal(err)
	}
	m.Close()
	if err := l.Release(); err != nil {
		t.Fatal(err)
	}
	if homes, _ := s.TileHomes(a); len(homes) != 1 {
		t.Fatalf("the tile home before: %+v", homes)
	}
	if _, err := s.MeasureTiles(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	if !forgot {
		t.Fatal("the test's forget did not run")
	}
	if homes, _ := s.TileHomes(a); len(homes) != 0 {
		t.Fatalf("a forgotten tile home is listed again after a measure: %+v", homes)
	}
	if err := s.MarkTileSeeded(a, tileA); err != nil {
		t.Fatal(err)
	}
	if homes, _ := s.TileHomes(a); len(homes) != 0 {
		t.Fatalf("a seed's mark recorded a forgotten tile home: %+v", homes)
	}
}
