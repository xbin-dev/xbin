package kerneluse

import (
	"bytes"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/sandbox"
)

func all(string) bool { return true }

// logged is what the store says in the log during f.
func logged(t *testing.T, f func()) string {
	t.Helper()
	var b bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&b, nil)))
	defer slog.SetDefault(was)
	f()
	return b.String()
}

// writes counts how often the file was written: each write makes a new one.
func writes(t *testing.T, path string, f func()) int {
	t.Helper()
	n, last := 0, os.FileInfo(nil)
	look := func() {
		if fi, err := os.Stat(path); err == nil && (last == nil || !os.SameFile(fi, last) || fi.ModTime() != last.ModTime()) {
			n, last = n+1, fi
		}
	}
	look()
	n = 0
	f()
	look()
	return n
}

// A use is said once, however often the tile starts and xbind with it; when
// it was last seen moves by the hour.
func TestUsedIsSaidOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "kernel-use.json")
	at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	open := func() *Store { s := Open(path); s.now = func() time.Time { return at }; return s }
	s := open()
	said := logged(t, func() {
		s.Used("apps/x", sandbox.SurfaceIOURing, "fio")
		s.Used("apps/x", sandbox.SurfaceIOURing, "fio")
		s.Used("apps/x", sandbox.SurfaceAFALG, "")
	})
	if n := strings.Count(said, "level=WARN"); n != 2 || !strings.Contains(said, "component=apps/x") || !strings.Contains(said, "interface=io_uring") || !strings.Contains(said, Docs) {
		t.Errorf("the log has %d lines, want one for each interface:\n%s", n, said)
	}
	if n := writes(t, path, func() { s.Used("apps/x", sandbox.SurfaceIOURing, "fio") }); n != 0 {
		t.Error("a start in the same hour writes the file")
	}
	at = at.Add(3 * time.Hour)
	s = open() // xbind was restarted
	if said := logged(t, func() { s.Used("apps/x", sandbox.SurfaceIOURing, "other") }); said != "" {
		t.Errorf("said again after a restart: %s", said)
	}
	got := open().List(all)
	if len(got) != 2 || got[0].Kind != sandbox.SurfaceAFALG || got[1].Program != "fio" || !got[1].Last.Equal(at) || !got[1].First.Equal(at.Add(-3*time.Hour)) {
		t.Errorf("kept: %+v", got)
	}
	// who it was, once that is known
	s.Used("apps/x", sandbox.SurfaceAFALG, "python3")
	if got := open().List(all)[0]; got.Program != "python3" {
		t.Errorf("the program that wasn't known: %+v", got)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the file: %v %v", fi, err)
	}
}

func TestDismissAndForget(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kernel-use.json")
	s := Open(path)
	_ = logged(t, func() {
		for _, tile := range []string{"apps/b", "apps/a"} {
			s.Used(tile, sandbox.SurfaceUserNS, "firefox")
			s.Used(tile, sandbox.SurfaceIOURing, "fio")
		}
		s.OwnListener("apps/a")
	})
	if ok, err := s.Dismiss("apps/a", sandbox.SurfaceIOURing); !ok || err != nil {
		t.Fatalf("dismiss: %v %v", ok, err)
	}
	if ok, _ := s.Dismiss("apps/a", sandbox.SurfaceAFALG); ok {
		t.Error("dismissed what nobody uses")
	}
	s = Open(path)
	var got []string
	for _, u := range s.List(all) {
		got = append(got, fmt.Sprintf("%s %s %v", u.Tile, u.Kind, u.Dismissed))
	}
	if want := "apps/a io_uring true, apps/a userns false, apps/b io_uring false, apps/b userns false"; strings.Join(got, ", ") != want {
		t.Errorf("kept: %s\nwant: %s", strings.Join(got, ", "), want)
	}
	if n := len(s.List(func(tile string) bool { return tile == "apps/b" })); n != 2 {
		t.Errorf("of apps/b alone: %d", n)
	}
	if s.Watches("apps/a") || !s.Watches("apps/b") {
		t.Error("a tile with a listener of its own isn't to be asked about; another is")
	}
	s.Forget("apps/a") // deleted: a new tile may be at its path
	s = Open(path)
	if n := len(s.List(all)); n != 2 || !s.Watches("apps/a") {
		t.Errorf("after the tile was deleted: %d uses, asked about: %v", n, s.Watches("apps/a"))
	}
}

func TestMessage(t *testing.T) {
	for want, u := range map[string]Use{
		"apps/x uses io_uring (the program fio). From the next release on a backend may not. Why, and what to do: " + Docs: {Tile: "apps/x", Kind: sandbox.SurfaceIOURing, Program: "fio"},
		"apps/x uses AF_ALG sockets. From the next release on a backend may not. Why, and what to do: " + Docs:             {Tile: "apps/x", Kind: sandbox.SurfaceAFALG},
		"apps/x uses user namespaces. From the next release on a backend may not. Why, and what to do: " + Docs:            {Tile: "apps/x", Kind: sandbox.SurfaceUserNS, Program: "backend"},
	} {
		if got := u.Message(); got != want {
			t.Errorf("said: %s\nwant: %s", got, want)
		}
	}
	for _, k := range []sandbox.SurfaceKind{sandbox.SurfaceIOURing, sandbox.SurfaceAFALG, sandbox.SurfaceUserNS} {
		if !Known(k) {
			t.Errorf("no words for %s", k)
		}
	}
	if _, err := os.Stat(filepath.Join("..", "..", filepath.FromSlash(Docs))); err != nil {
		t.Errorf("people are sent to a page that isn't there: %v", err)
	}
	if Known(sandbox.SurfaceListener) {
		t.Error("a listener is nothing people are told of")
	}
}

// A file that can't be read (a crash of long ago, a hand) stops nothing.
func TestBrokenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kernel-use.json")
	if err := os.WriteFile(path, []byte(`{"uses":[{"tile":"apps/x"`), 0o600); err != nil {
		t.Fatal(err)
	}
	var s *Store
	if said := logged(t, func() { s = Open(path) }); !strings.Contains(said, "begun again") {
		t.Errorf("said: %q", said)
	}
	_ = logged(t, func() { s.Used("apps/y", sandbox.SurfaceUserNS, "") })
	if got := Open(path).List(all); len(got) != 1 || got[0].Tile != "apps/y" {
		t.Errorf("kept: %+v", got)
	}
}

// Without a store (isolation's tests, a runner of its own) nothing is known
// and nothing fails.
func TestNoStore(t *testing.T) {
	var s *Store
	if s.Watches("apps/x") || len(s.List(all)) != 0 {
		t.Error("no store watches")
	}
	if ok, err := s.Dismiss("apps/x", sandbox.SurfaceIOURing); ok || err != nil {
		t.Errorf("dismiss: %v %v", ok, err)
	}
	s.Forget("apps/x")
	s.Close()
}

// After Close nothing is written (a backend's last use may come late), and
// everything at once is in order (run with -race).
func TestCloseAndManyAtOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kernel-use.json")
	s := Open(path)
	_ = logged(t, func() {
		var wg sync.WaitGroup
		for i := range 40 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				tile := fmt.Sprintf("apps/t%d", i%10)
				s.Used(tile, sandbox.SurfaceIOURing, "fio")
				s.List(all)
				_, _ = s.Dismiss(tile, sandbox.SurfaceIOURing)
				s.Watches(tile)
			}()
		}
		wg.Wait()
	})
	if got := Open(path).List(all); len(got) != 10 || !got[9].Dismissed {
		t.Errorf("kept %d uses: %+v", len(got), got)
	}
	s.Close()
	if n := writes(t, path, func() { _ = logged(t, func() { s.Used("apps/late", sandbox.SurfaceIOURing, "fio") }) }); n != 0 {
		t.Error("written after Close")
	}
	if s.Watches("apps/t1") {
		t.Error("watches after Close")
	}
}
