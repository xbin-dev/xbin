package obs

import (
	"net/http"
	"sync"
	"time"
	"unicode"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/util"
)

// The changed signal (D349): a tile's own code says "my data changed", and
// xbind tells the people who show the tile, so a client that keeps the
// tile's answers (the xbin app's cached cards) refreshes only on a real
// change instead of polling. POST /tile-changed {keys?} is element-self,
// modelled on POST /tile-report: the tile's own principals only (a sealed
// component's backend alone), a person's partition for that person alone
// (the event carries the partition, which the server's filter holds to
// it), a non-primary deployment's for that deployment's audience. It
// stores nothing.
//
// The event: {"type":"tile-changed","component":<tile>,"data":{"keys"?:[…],
// "deployment"?:<name>}} — keys absent means "anything may have changed".
// Its audience is explicit (tileChanged.VisibleTo), never the default:
// people who can read the tile (a non-primary deployment's: who can write
// it, as may open it) and the tile's own principals of the same deployment;
// never another tile's principals.
//
// Rate: one event a second per (tile, deployment, partition). Calls inside
// the second are merged — their keys united, or none (anything) past
// changedKeysMax — and published once when it ends: the last change is
// never lost, and a busy backend can't flood its readers.

const (
	changedKeysMax   = 32
	changedKeyMaxLen = 128
)

// changedWindow is the rate limit's window.
const changedWindow = time.Second

// tileChanged is a tile-changed event's data. The unexported fields say
// who may hear it; only Keys and Deployment reach the wire.
type tileChanged struct {
	Keys       []string `json:"keys,omitempty"`
	Deployment string   `json:"deployment,omitempty"`
	tile       string
	dep        string // the deployment the change is in (its name, main included)
	primary    bool   // dep is the tile's primary
}

// VisibleTo: people who can read the tile — write, for a non-primary
// deployment's change (who may open that deployment) — and the tile's own
// principals bound to the same deployment. A person's partition's event is
// further held to that person by the server's filter (Event.Partition).
func (c tileChanged) VisibleTo(p auth.Principal) bool {
	if p.Component != "" {
		if p.Component != c.tile {
			return false // another tile's principal: default-deny (plans/auth.md)
		}
		dep := p.Deployment
		if dep == "" {
			dep = util.MainDeployment
		}
		return dep == c.dep || c.primary && p.Deployment == ""
	}
	if !c.primary {
		return p.CanWriteTile(c.tile)
	}
	return p.CanReadTile(c.tile)
}

// changedWindowState is one (tile, deployment, partition)'s rate window:
// when it opened, and the change waiting for its end.
type changedWindowState struct {
	pending  bool
	all      bool // a call named no keys, or too many: anything changed
	keys     []string
	ev       events.Event
	deadline *time.Timer
}

type changedLimiter struct {
	mu     sync.Mutex
	open   map[string]*changedWindowState
	window time.Duration // changedWindow unless a test sets it
}

func (l *changedLimiter) every() time.Duration {
	if l.window > 0 {
		return l.window
	}
	return changedWindow
}

func (o *Plane) registerChanged(srv *server.Server) {
	srv.RegisterAPI("POST /tile-changed", o.apiTileChanged)
}

// cleanKeys checks a call's keys: ≤ changedKeysMax, each 1–128 bytes of
// printable text.
func cleanKeys(in []string) ([]string, bool) {
	if len(in) > changedKeysMax {
		return nil, false
	}
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, k := range in {
		if k == "" || len(k) > changedKeyMaxLen {
			return nil, false
		}
		for _, r := range k {
			if unicode.IsControl(r) {
				return nil, false
			}
		}
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out, true
}

// POST /tile-changed {keys?} — the calling tile's data changed (D349).
func (o *Plane) apiTileChanged(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalOf(r)
	var body struct {
		Keys []string `json:"keys"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := server.DecodeJSON(r, &body); err != nil {
		server.WriteError(w, http.StatusBadRequest, "need {keys?: [\"…\"]} (≤16K)")
		return
	}
	keys, ok := cleanKeys(body.Keys)
	if !ok {
		server.WriteError(w, http.StatusBadRequest, "keys: at most 32, each 1–128 characters of text")
		return
	}
	tile := p.Component
	if tile == "" {
		server.WriteError(w, http.StatusForbidden, "only a tile says its own data changed: call it with the tile's own credential (its backend's token, its frame's)", "/docs/native.md")
		return
	}
	if util.SealedPath(tile) && p.Via != "instance" {
		server.WriteError(w, http.StatusForbidden, util.SealedRefusal(tile, "only its backend says its data changed"), server.SealedDocs)
		return
	}
	dep, code, err := o.reportDeployment(p, tile)
	if err != nil {
		server.WriteError(w, code, err.Error(), docsFor(code))
		return
	}
	primary := dep == o.primary(tile)
	data := tileChanged{Keys: keys, tile: tile, dep: dep, primary: primary}
	if !primary {
		data.Deployment = dep
	}
	ev := events.Event{Type: "tile-changed", Component: tile, Data: data}
	if p.Partition.IsUser() { // a person's partition's own data: that person alone (the server's filter)
		ev.Partition = string(p.Partition)
	}
	queued := o.changedSend(tile+"\x00"+dep+"\x00"+ev.Partition, ev, len(body.Keys) == 0)
	server.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "queued": queued})
}

// changedSend publishes ev now when its window is closed (and opens one),
// or merges it into the change waiting for the window's end; queued
// reports the latter.
func (o *Plane) changedSend(key string, ev events.Event, all bool) (queued bool) {
	l := &o.changed
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.open == nil {
		l.open = map[string]*changedWindowState{}
	}
	st := l.open[key]
	if st == nil {
		st = &changedWindowState{}
		l.open[key] = st
		o.Hub.Publish(ev)
		st.deadline = time.AfterFunc(l.every(), func() { o.changedFlush(key) })
		return false
	}
	data := ev.Data.(tileChanged)
	if !st.pending {
		st.pending, st.ev, st.all, st.keys = true, ev, all, append([]string(nil), data.Keys...)
		return true
	}
	st.ev = ev // the latest call's routing (the same key: the same tile, deployment, partition)
	if all || st.all {
		st.all, st.keys = true, nil
		return true
	}
	for _, k := range data.Keys {
		if !containsStr(st.keys, k) {
			st.keys = append(st.keys, k)
		}
	}
	if len(st.keys) > changedKeysMax {
		st.all, st.keys = true, nil
	}
	return true
}

// changedFlush ends key's window: the merged change waiting in it is
// published and a new window opens for it; with nothing waiting the
// window closes.
func (o *Plane) changedFlush(key string) {
	l := &o.changed
	l.mu.Lock()
	defer l.mu.Unlock()
	st := l.open[key]
	if st == nil {
		return
	}
	if !st.pending {
		delete(l.open, key)
		return
	}
	data := st.ev.Data.(tileChanged)
	data.Keys = nil
	if !st.all {
		data.Keys = st.keys
	}
	st.ev.Data = data
	o.Hub.Publish(st.ev)
	st.pending, st.all, st.keys = false, false, nil
	st.deadline = time.AfterFunc(l.every(), func() { o.changedFlush(key) })
}

func containsStr(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
