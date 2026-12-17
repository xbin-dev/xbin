// card.go — what the tile's card on the xbin app's mobile screens reads
// (native/card.js, docs/native.md §The control kit): one small answer for
// the person looking, under an ETag (an unchanged one is a 304) — the
// sandboxes they may use here (the page's Yours: this tile as a consumer of
// its own), and for an operator the fleet's counts and the images' builds —
// and the changed signal: xbind's tile-changed after every write of a
// sandbox's record or an image's build (store.onWrite), so the card reloads
// only when something it shows changed. A sandbox the substrate stops on its
// own (its idle stop) writes nothing here: the card shows it at its next
// reload (a pull, another change, the tile opened).
package main

import (
	"context"
	"log"
	"net/http"
	"sort"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// cardMax is how many of the person's sandboxes the card lists.
const cardMax = 6

// cardBox is one sandbox as the card shows it.
type cardBox struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	State      string `json:"state"` // the contract's (running, stopped, starting, creating, error, …); "" while the substrate can't say
	Detail     string `json:"detail,omitempty"`
	Image      string `json:"image,omitempty"` // its title
	Size       string `json:"size,omitempty"`
	LastActive int64  `json:"lastActive,omitempty"` // unix ms
	Mine       bool   `json:"mine"`                 // the person owns it (else: shared with them, or the team's)
}

// cardFleet is the operators' look: every consumer's sandboxes, the images.
type cardFleet struct {
	Running   int      `json:"running"`
	Stopped   int      `json:"stopped"`
	Failed    int      `json:"failed"` // in error
	Total     int      `json:"total"`
	Consumers int      `json:"consumers"`
	Building  []string `json:"building"` // image titles building now
	BuildFail []string `json:"buildFailed"`
	Images    int      `json:"images"`
}

// cardView is GET /card.
type cardView struct {
	User      string     `json:"user"`
	Write     bool       `json:"write"`    // may start, stop and make sandboxes here
	Operator  bool       `json:"operator"` // sees the fleet
	Sandboxes []cardBox  `json:"sandboxes"`
	Total     int        `json:"total"` // of theirs (the list stops at cardMax)
	Running   int        `json:"running"`
	Fleet     *cardFleet `json:"fleet,omitempty"`
	Problem   string     `json:"problem,omitempty"` // the backend or the substrate can't say (its words)
}

// card answers GET /card: the tile's own page and its owner (the admin
// role), as the person the frame carries; a consumer tile reads nothing.
func (m *Manager) card(w http.ResponseWriter, r *http.Request) {
	c := xbin.Caller(r)
	if !xbin.RoleSatisfies(c.Role, "admin") || c.From == "" || c.From == "xbin/cron" {
		fail(w, http.StatusForbidden, "not-allowed", "the card is the tile's own page's")
		return
	}
	if why := partitionCheck(r); why != "" {
		fail(w, http.StatusForbidden, "not-allowed", why)
		return
	}
	v := cardView{User: c.User, Write: c.UserCanWrite(), Operator: operator(r), Sandboxes: []cardBox{}}
	var byName map[string]*xbin.SandboxInfo
	if _, err := m.offer(r.Context()); err != nil {
		v.Problem = errText(err)
	} else if infos, err := m.backend().List(r.Context()); err != nil {
		v.Problem = errText(err)
	} else {
		byName = map[string]*xbin.SandboxInfo{}
		for i := range infos {
			byName[infos[i].Name] = &infos[i]
		}
	}
	cc := callerOf(r)
	m.mu.Lock()
	var recs []record
	for _, rec := range m.recs {
		recs = append(recs, *rec)
	}
	imgs := map[string]builtImage{}
	for id, im := range m.imgs {
		imgs[id] = *im
	}
	m.mu.Unlock()
	cfg := m.config()
	var mine []cardBox
	consumers := map[string]bool{}
	fleet := &cardFleet{Building: []string{}, BuildFail: []string{}, Images: len(cfg.Images)}
	for _, rec := range recs {
		state := ""
		var sv sandboxView
		if byName != nil {
			sv = m.view(rec, byName[rec.Runtime], homeOf(rec), nil)
			state = sv.State
		} else if rec.Overlay != "" {
			state = rec.Overlay
		}
		consumers[rec.Owner.Via] = true
		fleet.Total++
		switch state {
		case "running", "starting":
			fleet.Running++
		case "error":
			fleet.Failed++
		case "stopped":
			fleet.Stopped++
		}
		if !rec.visible(cc) || !rec.personOK(cc) {
			continue
		}
		b := cardBox{ID: rec.ID, Name: rec.Name, State: state, Size: rec.Size, LastActive: rec.Created,
			Mine: rec.Owner.User == "" || rec.Owner.User == cc.user}
		if byName != nil {
			b.Detail, b.LastActive = sv.StateDetail, sv.LastActive
		}
		b.Image = rec.Image
		if im, ok := cfg.image(rec.Image); ok && im.Title != "" {
			b.Image = im.Title
		}
		if state == "running" || state == "starting" {
			v.Running++
		}
		mine = append(mine, b)
	}
	sort.Slice(mine, func(i, j int) bool {
		return mine[i].LastActive > mine[j].LastActive || mine[i].LastActive == mine[j].LastActive && mine[i].ID < mine[j].ID
	})
	v.Total = len(mine)
	if len(mine) > cardMax {
		mine = mine[:cardMax]
	}
	v.Sandboxes = append(v.Sandboxes, mine...)
	if v.Operator {
		fleet.Consumers = len(consumers)
		for _, im := range cfg.Images {
			title := im.Title
			if title == "" {
				title = im.ID
			}
			switch b, ok := imgs[im.ID]; {
			case !ok:
			case b.State == "building":
				fleet.Building = append(fleet.Building, title)
			case b.State == "error":
				fleet.BuildFail = append(fleet.BuildFail, title)
			}
		}
		v.Fleet = fleet
	}
	_, _ = xbin.JSONETag(w, r, v)
}

// changeNote coalesces the changed signal: the keys of a burst go out in
// one call, at most one a second (xbind merges to one a second anyway; this
// saves the calls). send nil: nothing is said (tests that don't listen).
type changeNote struct {
	mu      sync.Mutex
	keys    map[string]bool
	pending bool
	every   time.Duration
	send    func(keys []string)
}

func (n *changeNote) note(keys ...string) {
	if n == nil || n.send == nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.keys == nil {
		n.keys = map[string]bool{}
	}
	for _, k := range keys {
		n.keys[k] = true
	}
	if n.pending {
		return
	}
	n.pending = true
	time.AfterFunc(n.every, n.flush)
}

func (n *changeNote) flush() {
	n.mu.Lock()
	keys := make([]string, 0, len(n.keys))
	for k := range n.keys {
		keys = append(keys, k)
	}
	n.keys, n.pending = nil, false
	n.mu.Unlock()
	sort.Strings(keys)
	n.send(keys)
}

// tileChanged is the changed signal through xbind (best effort: an xbind
// before D349 answers 404, said once in the log).
func tileChanged() func(keys []string) {
	var once sync.Once
	return func(keys []string) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := xbin.TileChanged(ctx, keys...); err != nil {
			once.Do(func() { log.Printf("tile-changed: %v (the app's card refreshes when pulled)", err) })
		}
	}
}
