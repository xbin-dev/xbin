package gitsrc

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
)

func TestStageNames(t *testing.T) {
	t.Parallel()
	r := New(t.TempDir())
	for _, bad := range []string{"", "../x", "a/b", "tmp-1-2", ".x", "-x", "A"} {
		if _, err := r.NewStage(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	st := stage(t, r, key1)
	if st.Dir != filepath.Join(r.Root, ".xbin", "imports", key1+".git") {
		t.Error(st.Dir)
	}
	tmp, err := r.TempStage()
	if err != nil || !strings.HasPrefix(filepath.Base(tmp.Dir), "tmp-") || r.checkStage(tmp) != nil {
		t.Errorf("%v %v", tmp, err)
	}
	for _, bad := range []Stage{{Dir: "/etc"}, {Dir: filepath.Join(r.Root, ".xbin", "imports", "x")}, {Dir: filepath.Join(r.Root, ".xbin", "imports", "a", "b.git")}} {
		if r.checkStage(bad) == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

// One operation per stage at a time: a second waits for the first, and
// gives up when its context ends.
func TestStageSerialises(t *testing.T) {
	t.Parallel()
	r, srv := newRemote(t, gittest.Options{})
	tr := newTileRepo(t, srv, "acme/tiles")
	st := stage(t, r, key1)
	s := src(tr.URL, "tiles/cal", branch("main"))

	release, err := r.lock(ctx(t), st)
	if err != nil {
		t.Fatal(err)
	}
	short, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, err := r.Fetch(short, st, s, tr.c3); err == nil || !strings.Contains(err.Error(), "waiting for the stage") {
		t.Errorf("a fetch ran while the stage was held: %v", err)
	}
	if n := len(srv.Requests()); n != 0 {
		t.Errorf("%d requests while the stage was held", n)
	}
	release()

	// two at once: both finish, one after the other, each with its own answer
	var wg sync.WaitGroup
	got := make([]Fetched, 2)
	errs := make([]error, 2)
	for i, c := range []string{tr.c2, tr.c3} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i], errs[i] = r.Fetch(ctx(t), st, s, c)
		}()
	}
	wg.Wait()
	for i, c := range []string{tr.c2, tr.c3} {
		if errs[i] != nil || got[i].Commit != c || got[i].Tree != tr.Tree(t, c, "tiles/cal") {
			t.Errorf("%d: %+v %v", i, got[i], errs[i])
		}
	}
	next, _ := inStage(t, st, nil, "rev-parse", RefNext)
	if next != got[0].Carrier && next != got[1].Carrier {
		t.Errorf("RefNext %s is neither carrier", next)
	}
}

// A holder that died (xbind killed mid-fetch) holds the lock no more, and
// the git lock files it left don't stop the next operation.
func TestStageAfterCrash(t *testing.T) {
	t.Parallel()
	r, srv := newRemote(t, gittest.Options{})
	tr := newTileRepo(t, srv, "acme/tiles")
	st := stage(t, r, key1)
	s := src(tr.URL, "tiles/cal", branch("main"))
	if _, err := r.Fetch(ctx(t), st, s, tr.c2); err != nil {
		t.Fatal(err)
	}
	// the dead holder: its flock (released by the kernel with its last
	// descriptor), its busy mark, git's lock files of a fetch cut short
	f, err := os.OpenFile(filepath.Join(st.Dir, lockName), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{busyName, "shallow.lock", "config.lock", "refs/xbin/import/upstream.lock"} {
		if err := os.WriteFile(filepath.Join(st.Dir, p), []byte("dead\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f.Close()
	got, err := r.Fetch(ctx(t), st, s, tr.c3)
	if err != nil || got.Commit != tr.c3 {
		t.Fatalf("after a crash: %+v %v", got, err)
	}
	for _, p := range []string{busyName, "shallow.lock", "config.lock", "refs/xbin/import/upstream.lock"} {
		if _, err := os.Lstat(filepath.Join(st.Dir, p)); err == nil {
			t.Errorf("%s is still there", p)
		}
	}
}

func TestRemoveStage(t *testing.T) {
	t.Parallel()
	r, srv := newRemote(t, gittest.Options{})
	tr := newTileRepo(t, srv, "acme/tiles")
	st := stage(t, r, key1)
	s := src(tr.URL, "", branch("main"))
	if _, err := r.Fetch(ctx(t), st, s, tr.c3); err != nil {
		t.Fatal(err)
	}
	// removal waits for the operation holding the stage, then the next
	// operation starts a new one
	release, err := r.lock(ctx(t), st)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- r.RemoveStage(ctx(t), st) }()
	select {
	case err := <-done:
		t.Fatalf("removed while held: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	release()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(st.Dir); !os.IsNotExist(err) {
		t.Errorf("still there: %v", err)
	}
	if err := r.RemoveStage(ctx(t), st); err != nil {
		t.Errorf("a stage that isn't there: %v", err)
	}
	if f, err := r.Fetch(ctx(t), st, s, tr.c3); err != nil || complete(t, st) != f.Tree {
		t.Errorf("a new stage: %v", err)
	}

	// SweepTemp: an old temporary stage and a removal cut short go, a
	// recent one stays
	old := Stage{Dir: filepath.Join(r.importsDir(), "tmp-"+strconv.FormatInt(time.Now().Add(-2*time.Hour).Unix(), 10)+"-00.git")}
	fresh, _ := r.TempStage()
	for _, d := range []string{old.Dir, fresh.Dir, filepath.Join(r.importsDir(), ".removing-x", "objects")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.SweepTemp(ctx(t), time.Hour); err != nil {
		t.Fatal(err)
	}
	ents, _ := os.ReadDir(r.importsDir())
	var left []string
	for _, e := range ents {
		if e.Name() != ".none" {
			left = append(left, e.Name())
		}
	}
	if strings.Join(left, " ") != key1+".git "+filepath.Base(fresh.Dir) {
		t.Errorf("left: %v", left)
	}
	// at a start nothing runs yet: every temporary stage is a crash's, however
	// recent (age 0), and a tile's stage is none
	if err := r.SweepTemp(ctx(t), 0); err != nil {
		t.Fatal(err)
	}
	if left := stageLeft(t, r); len(left) != 1 || left[0] != key1+".git" {
		t.Errorf("after the sweep of a start: %v", left)
	}
}
