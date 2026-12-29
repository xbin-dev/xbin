package events

// reloads.go — the reloads a page missed. A `reload` says that a tile's
// pages are old. A page whose event socket was closed when one went out (its
// network dropped, or the hub dropped it for falling behind) would go on with
// the old page against new backends. So the hub numbers the reloads and keeps
// each tile's last one: who comes back with the mark of the last it had gets
// those that came since, one for each tile, and nothing for a tile that
// didn't change.

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// reloads is a Hub's part of it (under the hub's mu).
type reloads struct {
	hub  string // names this hub in its marks: another xbind's say nothing here
	n    uint64
	last map[string]reload // by tile and deployment
}

type reload struct {
	n uint64
	e Event
}

func newReloads() reloads {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return reloads{hub: hex.EncodeToString(b), last: map[string]reload{}}
}

// mark names the place after the n-th reload.
func (r *reloads) mark(n uint64) string { return fmt.Sprintf("%s.%d", r.hub, n) }

// since is the reloads after mark, in their order; none for a mark that
// isn't this hub's.
func (r *reloads) since(mark string) (out []reload) {
	hub, at, _ := strings.Cut(mark, ".")
	n, err := strconv.ParseUint(at, 10, 64)
	if err != nil || hub != r.hub {
		return nil
	}
	for _, x := range r.last {
		if x.n > n {
			out = append(out, x)
		}
	}
	slices.SortFunc(out, func(a, b reload) int { return cmp.Compare(a.n, b.n) })
	return out
}

// reloadKey names the pages that e says are old: the tile's, or a
// deployment's of it; "" for any other event. One with data of its own is an
// answer to one person's request (a sealed component's), not the tile's.
func reloadKey(e Event) string {
	switch {
	case e.Component == "" || e.Partition != "":
	case e.Type == "reload" && e.Data == nil:
		return e.Component
	case e.Type == "deployments":
		var d struct{ Op, Deployment string }
		if b, err := json.Marshal(e.Data); err == nil && json.Unmarshal(b, &d) == nil && d.Op == "reload" {
			return e.Component + "+" + d.Deployment
		}
	}
	return ""
}

// SubscribeSince is Subscribe for one that shows pages: missed is the
// reloads it may receive that came after mark ("" at its first time), each
// with its own Mark, and now the mark of this moment. Between missed and the
// channel no reload is lost.
func (h *Hub) SubscribeSince(filter Filter, mark string) (missed []Event, now string, ch <-chan Event, cancel func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, x := range h.reloads.since(mark) {
		if filter == nil || filter(x.e) {
			missed = append(missed, x.e)
		}
	}
	ch, cancel = h.subscribeLocked(filter)
	return missed, h.reloads.mark(h.reloads.n), ch, cancel
}
