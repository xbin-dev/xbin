package xbin

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// Waits says once, before Serve, what waits for people in this tile: an
// approval, a question, a decision with a deadline. waiting returns
// everything of this list that does at the moment it is called, for
// everyone, from the tile's own data; Serve keeps xbind in step with it.
//
//	func main() {
//		a := load()
//		xbin.Waits("approvals", a.waiting)
//		xbin.Serve(a.routes())
//	}
//
//	func (a *app) waiting(ctx context.Context) ([]xbin.Waiting, error) {
//		a.mu.Lock()
//		defer a.mu.Unlock()
//		var out []xbin.Waiting
//		for _, q := range a.requests {
//			if q.State == "open" {
//				out = append(out, xbin.Waiting{User: q.Approver, Key: q.ID,
//					Title: "Approve or reject: " + q.Title, Link: "#requests/" + q.ID})
//			}
//		}
//		return out, nil
//	}
//
// What is new is told, once, and stays in front of its person, on the web
// and on their phones; what was on the list already stays as it is, put away
// or not, with a changed title, body or link changed in place; what isn't on
// it any more is done, and goes from every screen. There is nothing else to
// call: no account of who was told, no end to forget.
//
// The function is called when the tile starts to serve, after every request
// that isn't a GET (a person's change, a webhook, a cron job, a button of a
// notification), once it was handled, and every minute, for what time alone
// changes; what it returns is sent where it differs from the last. So it
// reads the tile's own data and nothing far away. For a change that comes
// from elsewhere (a goroutine, a socket's message) and can't wait a minute,
// call NotifyWaiting with the same list and function.
//
// list names what waits (A–Z a–z 0–9 . _ -, at most 32), one for each kind of
// thing. The function's error means "not known": nothing is sent, nobody's
// notification ends, and it is asked again. What goes wrong is in the tile's
// log.
func Waits(list string, waiting func(context.Context) ([]Waiting, error)) {
	k := &keptList{list: list, build: waiting, changed: make(chan struct{}, 1)}
	keptLists.Lock()
	defer keptLists.Unlock()
	keptLists.all = append(keptLists.all, k)
	if keptLists.serving != nil {
		keptLists.running.Add(1)
		go k.keep(keptLists.serving)
	}
}

// keptLists are the lists the tile declared; serving, once Serve began.
var keptLists struct {
	sync.Mutex
	all     []*keptList
	serving context.Context
	running sync.WaitGroup // keep's goroutines
}

type keptList struct {
	list    string
	build   func(context.Context) ([]Waiting, error)
	changed chan struct{} // of one: something may have changed since the function was last called
}

// How often a declared list is looked at by itself, the least between two
// calls for what requests changed, and how long one that stays the same isn't
// said again (its person may read the tile again since, or have it switched
// on again).
var (
	waitsEvery = time.Minute
	waitsGap   = time.Second
	waitsWhole = time.Hour
)

// serveWaits begins to keep the declared lists, until ctx ends, and returns
// h with every request that isn't a GET followed by a look at them.
func serveWaits(ctx context.Context, h http.Handler) http.Handler {
	keptLists.Lock()
	keptLists.serving = ctx
	for _, k := range keptLists.all {
		keptLists.running.Add(1)
		go k.keep(ctx)
	}
	keptLists.Unlock()
	if h == nil {
		h = http.DefaultServeMux // (as http.Server)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			defer waitsChanged() // the handler is over, and what it held is released
		}
		h.ServeHTTP(w, r)
	})
}

func waitsChanged() {
	keptLists.Lock()
	defer keptLists.Unlock()
	for _, k := range keptLists.all {
		select {
		case k.changed <- struct{}{}:
		default: // it will be looked at anyway
		}
	}
}

// keep says the list whenever it may have changed.
func (k *keptList) keep(ctx context.Context) {
	defer keptLists.running.Done()
	if k.build == nil {
		log.Printf("xbin: Waits(%q): needs the function that says what waits", k.list)
		return
	}
	l := listOf(k.list)
	tick := time.NewTimer(0) // at once
	defer tick.Stop()
	said := "" // the last error
	for {
		request := false
		select {
		case <-ctx.Done():
			return
		case <-k.changed:
			request = true
		case <-tick.C:
		}
		began := time.Now()
		if l.saysItself(request) { // the function is called then: what changed is in it
			tick.Reset(waitsEvery)
			continue
		}
		err := l.wait(l.look(ctx, k.build))
		if err == nil {
			said = ""
		} else if err.Error() != said {
			said = err.Error()
			log.Printf("xbin: %s", said)
		}
		if errors.Is(err, ErrNotificationsUnsupported) {
			return // (a newer xbind starts the tile anew)
		}
		took := time.Since(began)
		tick.Reset(max(waitsEvery, 60*took)) // a slow function isn't called all the time
		if request && took < waitsGap {
			select {
			case <-ctx.Done():
				return
			case <-time.After(waitsGap - took):
			}
		}
	}
}

// look is a call that sends the list only where it differs from the last
// one xbind took.
func (l *waitingList) look(ctx context.Context, build func(context.Context) ([]Waiting, error)) *waitingCall {
	l.mu.Lock()
	defer l.mu.Unlock()
	fresh := l.next == nil
	c := l.callLocked(ctx, build, 0)
	if fresh {
		c.differs = true
	}
	return c
}

// saysItself reports whether the list is about to be said again by itself:
// for what a request changed only where xbind said not to come before.
func (l *waitingList) saysItself(request bool) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.again != nil && (!request || time.Now().Before(l.notBefore))
}

// sumOf is what a list says, whatever order it is in.
func sumOf(waiting []Waiting) [sha256.Size]byte {
	things := make([]string, 0, len(waiting))
	for _, x := range waiting {
		b, _ := json.Marshal(x.wire())
		things = append(things, string(b))
	}
	slices.Sort(things)
	return sha256.Sum256([]byte(strings.Join(things, "\n")))
}
