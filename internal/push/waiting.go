package push

// waiting.go — POST /notify/waiting (D438, docs/protocol/notifications.md
// §What waits): a tile says everything of one name that waits for people at
// this moment, and xbind does the rest. What is new is told; what they were
// told of stays as it is, its words changed in place when they did; what is
// on the list no more is done. The tile keeps no account of what it told
// whom, so it can't forget an end: the check that finds what waits is the
// whole of it.
//
// One call of a list runs at a time, in the order they came, so the later
// one is what holds and nothing is told twice. An entry that can't be told
// is said back and costs the others nothing; one past the rate stays new,
// and the next call tells it. Nothing on the list is ever ended for what is
// wrong with it, but where its person can no longer open the tile.

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/inbox"
	"github.com/xbin-dev/xbin/internal/server"
)

const (
	maxWaiting      = 1000             // entries read of a list; those past them are on it, and aren't told
	maxWaitingLists = 20               // lists of a tile with something on them
	waitingPictures = 10 * time.Second // for all the pictures of one call
)

var listRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,32}$`)

// waitingEntry is one thing that waits, as sent and as checked.
type waitingEntry struct {
	User  string `json:"user"`
	Key   string `json:"key"`
	Title string `json:"title"`
	Body  string `json:"body"`
	Link  string `json:"link"`
	Kind  string `json:"kind"`
	notifyFields
	Actions []notifyAction `json:"actions"`

	level   inbox.Level
	group   *inbox.Group
	buttons []inbox.Button
}

// id is whom it waits for and which thing it is.
func (e *waitingEntry) id() [2]string { return [2]string{e.User, e.Key} }

func (e *waitingEntry) listed(tile string) inbox.Listed {
	return inbox.Listed{User: e.User, Key: e.Key, Title: e.Title, Body: e.Body, Link: "c/" + tile + "/" + e.Link}
}

// waitingRefused is an entry nobody was told of, and why. Later: nothing is
// wrong with it, and the next call tells it.
type waitingRefused struct {
	User  string `json:"user,omitempty"`
	Key   string `json:"key,omitempty"`
	Why   string `json:"why"`
	Later bool   `json:"later,omitempty"`
}

// waitingAnswer is the route's. It says what the list made of itself, and
// nothing of what anyone did with it: an entry its person put away is
// standing, as one they didn't.
type waitingAnswer struct {
	OK       bool             `json:"ok"`
	Told     int              `json:"told"`
	Standing int              `json:"standing"`
	Changed  int              `json:"changed"`
	Done     int              `json:"done"`
	Refused  []waitingRefused `json:"refused,omitempty"`
	// RetryAfter: seconds until one past the rate can be told.
	RetryAfter int    `json:"retryAfter,omitempty"`
	Hint       string `json:"hint,omitempty"`
}

// waitingList is one call, read.
type waitingList struct {
	list    inbox.List
	entries []*waitingEntry
	// named: every thing the list names, whether its entry can be told or
	// not: none of them is done.
	named map[[2]string]bool
	out   waitingAnswer
}

func (l *waitingList) refuse(user, key, why string, later bool) {
	l.out.Refused = append(l.out.Refused, waitingRefused{User: clip(user, 64), Key: clip(key, 64), Why: why, Later: later})
}

// WaitingHandler is POST /notify/waiting; h holds what a non-primary
// deployment says (held.go), as for /notify.
func (s *Service) WaitingHandler(h *Holder) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { s.waiting(w, r, h) }
}

// waiting is POST /notify/waiting {list, waiting: [{user, key, title, …}]}.
func (s *Service) waiting(w http.ResponseWriter, r *http.Request, h *Holder) {
	p := auth.PrincipalOf(r)
	tile, self, ok := notifier(p)
	switch {
	case !ok || p.Via != "instance": // a page or a terminal knows its own person's part at most, and would end the rest
		fail(w, http.StatusForbidden, "what waits is said by a tile's backend: the list is everyone's")
		return
	case auth.HoldsDelegation(tile): // its requests are xbind's to tell, and end with their decision (agent.go)
		fail(w, http.StatusForbidden, "a workspace agent keeps no lists of what waits")
		return
	}
	var body struct {
		List    string            `json:"list"`
		Waiting []json.RawMessage `json:"waiting"`
	}
	over, err := decodeNotify(r, &body)
	switch {
	case over:
		fail(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("the body is over %d MB: nothing changed. Give pictures as paths of the tile's own API", maxNotifyBody>>20))
		return
	case err != nil:
		fail(w, http.StatusBadRequest, "need {list, waiting: [{user, key, title, body?, link?, kind?, level?, group?, actions?, picture?, person?}]}")
		return
	case !listRe.MatchString(body.List):
		fail(w, http.StatusBadRequest, "list: 1–32 of A–Z a–z 0–9 . _ -, what kind of thing waits (approvals)")
		return
	case body.Waiting == nil: // never taken for an empty one, which ends everything
		fail(w, http.StatusBadRequest, "waiting: everything of this list that waits now; [] when nothing does")
		return
	}
	l := &waitingList{named: map[[2]string]bool{}, out: waitingAnswer{OK: true},
		list: inbox.List{Tile: tile, Own: p.Partition.IsUser(), Name: body.List, Of: s.o.Acts.tileIs(tile, true)}}
	s.readWaiting(l, body.Waiting, self)
	// a deployment that isn't the tile's primary tells nobody (D127h)
	if dep, err := h.held(p, tile); err != nil {
		writeResolveErr(w, err)
		return
	} else if dep != "" {
		h.holdList(tile, dep, l)
		server.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "suppressed": true})
		return
	}
	if s.o.Inbox == nil { // nothing remembers who was told: every call would tell it all again
		fail(w, http.StatusServiceUnavailable, inbox.ErrOff.Error())
		return
	}
	who := tile
	if self != "" {
		who += "\x00" + self
	}
	if ok, wait := s.resolveLim.allow(who); !ok {
		tooMany(w, wait, "this tile says what waits too often: nothing changed, try later")
		return
	}
	unlock, err := s.lists.lock(r.Context(), who+"\x00"+body.List)
	if err == errListBusy {
		tooMany(w, 5*time.Second, fmt.Sprintf("%d calls of this list wait already: nothing changed, try later", maxListQueue))
		return
	} else if err != nil {
		return // the caller went before its turn came
	}
	defer unlock()
	if code, err := s.applyWaiting(r.Context(), p, l, self, who); err != nil {
		fail(w, code, err.Error())
		return
	}
	server.WriteJSON(w, http.StatusOK, l.out)
}

// readWaiting reads the entries: those that can be told, and why each other
// can't.
func (s *Service) readWaiting(l *waitingList, raw []json.RawMessage, self string) {
	for i, b := range raw {
		e := &waitingEntry{}
		if err := json.Unmarshal(b, e); err != nil {
			l.refuse("", "", fmt.Sprintf("waiting[%d] can't be read", i), false)
			// what could be read of it is on the list all the same
			var id struct{ User, Key string }
			_ = json.Unmarshal(b, &id)
			e.User, e.Key = id.User, id.Key
			s.nameWaiting(l, e, self)
			continue
		}
		twice, why := s.nameWaiting(l, e, self), ""
		switch {
		case twice:
			why = "the same key twice for one person: a key is the thing's id"
		case i >= maxWaiting:
			why = fmt.Sprintf("past the %d things read of one list", maxWaiting)
		default:
			why = s.checkWaiting(e, l.list.Tile, self)
		}
		if why != "" {
			l.refuse(e.User, e.Key, why, false)
			continue
		}
		l.entries = append(l.entries, e)
	}
}

// nameWaiting notes that e is on the list, whatever is wrong with it; it
// reports whether it was already.
func (s *Service) nameWaiting(l *waitingList, e *waitingEntry, self string) (twice bool) {
	e.User = strings.TrimPrefix(strings.TrimSpace(e.User), "user:")
	if e.User == "" {
		e.User = self
	}
	twice = l.named[e.id()]
	l.named[e.id()] = true
	return twice
}

// checkWaiting is what is wrong with e ("": nothing), by POST /notify's
// rules.
func (s *Service) checkWaiting(e *waitingEntry, tile, self string) (why string) {
	e.Title = strings.TrimSpace(e.Title)
	e.Expires = nil // (a list says itself when a thing is over)
	if e.Level == "" {
		e.Level = string(inbox.Important)
	}
	if e.level, e.group, _, why = e.notifyFields.parse(s.o.Now()); why != "" {
		return why
	}
	if e.buttons, why = parseActions(e.Actions, tile, s.o.Acts.known); why != "" {
		return why
	}
	link, linkOK := tileLink(e.Link)
	e.Link = link
	switch {
	case e.User == "" || len(e.User) > 64 || strings.ContainsRune(e.User, 0):
		return "user: the id of the person it waits for"
	case self != "" && e.User != self:
		return "a person's partition notifies only its person (" + self + ")"
	case !collapseRe.MatchString(e.Key):
		return "key: the thing's id, 1–64 of A–Z a–z 0–9 . _ : -"
	case e.Title == "":
		return "title: required"
	case e.level == inbox.Quiet:
		return "level: important (the default) or normal: what waits for a person isn't quiet"
	case !linkOK:
		return "link: relative to the tile (#fragment, ?query or a path inside it)"
	case e.Kind != "" && !tileKindRe.MatchString(e.Kind):
		return "kind: 1–32 of a–z 0–9 -"
	}
	return ""
}

// waitingLater is why an entry isn't told yet.
const waitingLater = "too many new ones at once: the next call tells it"

// applyWaiting makes l what holds, under the list's lock: what is over ends
// first, then what says something else is written, then what is new is told.
func (s *Service) applyWaiting(ctx context.Context, p auth.Principal, l *waitingList, self, who string) (code int, err error) {
	tile := l.list.Tile
	marks, err := s.o.Inbox.ListOf(l.list, self)
	if err != nil {
		return http.StatusInternalServerError, err
	}
	if len(marks) == 0 && len(l.entries) > 0 { // the first of this name
		names, err := s.o.Inbox.Lists(tile, l.list.Own, maxWaitingLists)
		if err != nil {
			return http.StatusInternalServerError, err
		}
		if len(names) >= maxWaitingLists && !slices.Contains(names, l.list.Name) { // (a partition's first may be another's tenth)
			return http.StatusBadRequest, fmt.Errorf("list: this tile has %d lists with something on them (%s…) and may have no more: a list is a kind of thing that waits, with no date and no id in its name", len(names), names[0])
		}
	}
	known := map[[2]string]inbox.OnList{}
	for _, m := range marks {
		if m.Known {
			known[[2]string{m.User, m.Key}] = m
		}
	}
	s.whoReads(l, who)

	ended, changed, people := map[string][]string{}, map[string][]inbox.Listed{}, []string{}
	for _, m := range marks {
		if !l.named[[2]string{m.User, m.Key}] {
			ended[m.User] = append(ended[m.User], m.Key)
			people = append(people, m.User)
			l.out.Done++
		}
	}
	var fresh []*waitingEntry
	for _, e := range l.entries {
		m, told := known[e.id()]
		if !told {
			fresh = append(fresh, e)
			continue
		}
		l.out.Standing++
		if x := e.listed(tile); !m.Same(x) {
			changed[e.User] = append(changed[e.User], x)
			people = append(people, e.User)
			l.out.Changed++
		}
	}
	slices.Sort(people)
	for _, u := range slices.Compact(people) {
		if err := s.o.Inbox.Relist(l.list, u, changed[u], ended[u]); err != nil {
			return http.StatusInternalServerError, err // (the next call finds what is left as it was)
		}
	}
	s.tellWaiting(ctx, p, l, fresh, who)
	return 0, nil
}

// whoReads keeps the entries whose person may read the tile. One who can't
// is told nothing, and can do nothing about what they were told: it is off
// the list, so it goes from their screens.
func (s *Service) whoReads(l *waitingList, who string) {
	const no, yes, unsaid = 1, 2, 3
	is := map[string]int{}
	keep := l.entries[:0]
	for _, e := range l.entries {
		if is[e.User] == 0 {
			switch {
			case s.o.CanRead(e.User, l.list.Tile):
				is[e.User] = yes
			case s.unread.maySay(l.list.Tile, e.User, func() bool { ok, _ := s.waitNew.allow(who); return ok }):
				is[e.User] = no
			default:
				is[e.User] = unsaid
			}
		}
		switch is[e.User] {
		case yes:
			keep = append(keep, e)
		case no:
			l.refuse(e.User, e.Key, "that user cannot read this tile", false)
			delete(l.named, e.id())
		default: // as for any other past the rate, which is what it learns
			l.refuse(e.User, e.Key, waitingLater, true)
		}
	}
	l.entries = keep
}

// tellWaiting tells what is new.
func (s *Service) tellWaiting(ctx context.Context, p auth.Principal, l *waitingList, fresh []*waitingEntry, who string) {
	tile := l.list.Tile
	pics, cancel := context.WithTimeout(context.WithoutCancel(ctx), waitingPictures)
	defer cancel()
	off := map[string]bool{}
	hint := ""
	for _, e := range fresh {
		if _, asked := off[e.User]; !asked {
			pr, err := s.o.Inbox.Prefs(e.User)
			off[e.User] = err == nil && pr.Cap(tile) == inbox.CapOff
		}
		if off[e.User] {
			continue // they want nothing of this tile: told once they do, if it waits then
		}
		if ok, wait := s.waitNew.allow(who); !ok {
			l.refuse(e.User, e.Key, waitingLater, true)
			l.out.RetryAfter = max(1, int(math.Ceil(wait.Seconds())))
			continue
		}
		pic, why := s.takePicture(pics, p, tile, e.notifyFields)
		if h := hintOf(e.level, true, e.Link, e.Key, len(e.buttons), why); h != "" {
			hint = h
		}
		link, ref := e.listed(tile).Link, l.list.Ref(e.Key)
		n := note{user: e.User, tile: tile, kind: noteKind(e.Kind), title: e.Title, body: e.Body, link: link, collapse: "tile:" + tile + ":" + ref}
		gate := s.gate(e.User, n.kind)
		var res inbox.Result
		res, n.row, _ = s.addRow(inbox.Note{User: e.User, Sender: inbox.SenderTile, Tile: tile, Group: e.group, Ref: ref,
			Kind: n.kind, Title: e.Title, Body: e.Body, Link: link, Level: e.level, Needs: true, SourceTitle: tileBase(tile), Push: &gate,
			List: &l.list, ListKey: e.Key, Picture: pic, Person: e.notifyFields.personName(), Actions: e.buttons, TileIs: l.list.Of})
		switch {
		case res.Off:
			continue
		case !res.Stored: // (xbind's log says why)
			l.refuse(e.User, e.Key, "it couldn't be stored: the next call tells it", true)
			continue
		}
		l.out.Told++
		held := ""
		if !res.Push {
			held = inbox.WhyMuted
		}
		s.pushRow(n, tile, res, gate, held)
	}
	for _, x := range l.out.Refused {
		if !x.Later { // what is wrong, for who writes the tile: never with whose it is
			hint = strings.TrimSpace(hint + " Something on the list " + l.list.Name + " isn't told: " + x.Why + ".")
			break
		}
	}
	if hint != "" {
		l.out.Hint = hint
		s.hints.put(tile, hint)
	}
}

// pushRow pushes a tile's notification whose row is res, born with its trail
// at gate, unless held says why it isn't: within what every tile together may
// send its person.
func (s *Service) pushRow(n note, tile string, res inbox.Result, gate inbox.Push, held string) {
	t := rowTrail(res, gate, held, s.o.Now().Unix())
	n.trail = s.trailStart(n.user, res.ID, n.kind, tile, t, false, false)
	if held != "" || t.State != inbox.PushPending {
		return // nothing would reach a device: spend nothing of the person's budget
	}
	// what every tile together sends this person, a relay post per device;
	// over it the notification is dropped quietly — a 429 would tell this
	// tile how much the others send (the tile's own limit is its
	// backpressure)
	s.spend(n, s.user, n.user, t.Devices)
}
