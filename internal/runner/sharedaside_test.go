package runner

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// On a server without the memory for both, what is compiled for all tiles
// doesn't begin while a tile is being built, nor right after, ends when a
// tile's build begins, and begins again when that one is over.
func TestWhatIsSharedGivesWayToATilesBuild(t *testing.T) {
	quiet, look := asideQuiet, asideLook
	defer func() { asideQuiet, asideLook = quiet, look }()
	asideQuiet, asideLook = time.Hour, time.Millisecond

	var free atomic.Int64
	free.Store(700 << 20)
	r := &Runner{Root: t.TempDir()}
	r.SetSharedGo(SharedGo{MemFree: free.Load})

	over := r.tileBuild() // a tile is being built as the background wants to begin
	began, ended := make(chan int, 9), make(chan error, 1)
	a := &r.builds.aside
	builds := func() int { a.mu.Lock(); defer a.mu.Unlock(); return a.builds }
	hourLater := func() { a.mu.Lock(); defer a.mu.Unlock(); a.last = a.last.Add(-time.Hour) }
	n := 0
	go func() {
		ended <- r.aside(t.Context(), func(ctx context.Context) error {
			n++
			if builds() > 0 {
				t.Error("it began while a tile was being built")
			}
			began <- n
			if n == 2 {
				return nil // this time nobody comes
			}
			<-ctx.Done() // a compiler that is ended
			return errors.New("killed")
		})
	}()
	for range 20 { // whenever it is asked, the answer is no
		if r.asideTurn(func() {}) {
			t.Fatal("the background may begin while a tile is being built")
		}
	}
	over()
	if r.asideTurn(func() {}) {
		t.Fatal("the background may begin right after a tile's build, and one seldom comes alone")
	}
	hourLater()
	if at := <-began; at != 1 {
		t.Fatalf("it began for time %d", at)
	}
	r.tileBuild()() // the second one comes as it is at work: it ends
	hourLater()
	if at := <-began; at != 2 {
		t.Fatalf("it began for time %d", at)
	}
	if err := <-ended; err != nil {
		t.Errorf("it is through at its second try, and says %v", err)
	}
	if a.end != nil {
		t.Error("a tile's build would still end what is over")
	}
}

// Where there is memory for both, nobody waits: the background is behind the
// others anyway for the processors.
func TestWhatIsSharedStaysWhereThereIsRoom(t *testing.T) {
	for name, free := range map[string]func() int64{"enough": func() int64 { return 8 << 30 }, "nobody knows": func() int64 { return 0 }, "nobody says": nil} {
		r := &Runner{Root: t.TempDir()}
		r.SetSharedGo(SharedGo{MemFree: free})
		over := r.tileBuild()
		failed := errors.New("no network")
		err := r.aside(t.Context(), func(ctx context.Context) error {
			r.tileBuild()()
			if ctx.Err() != nil {
				t.Errorf("%s: a tile's build ended it", name)
			}
			return failed
		})
		if err != failed {
			t.Errorf("%s: it says %v, want its own error", name, err)
		}
		over()
	}
}

// An xbind that stops doesn't wait for the builds' end.
func TestWhatIsSharedEndsWithXbind(t *testing.T) {
	r := &Runner{Root: t.TempDir()}
	r.SetSharedGo(SharedGo{MemFree: func() int64 { return 1 }})
	defer r.tileBuild()()
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if err := r.aside(ctx, func(context.Context) error { t.Error("it began"); return nil }); !errors.Is(err, context.Canceled) {
		t.Errorf("it says %v", err)
	}
}
