package inbox

// surface.go — where a notification is put away, and what ends one (D438,
// docs/protocol/notifications.md §What ends one).
//
// A quiet row says something finished: opening it, looking at it where it
// is, or a week ends it, everywhere at once. A row that isn't quiet says the
// person must act or must know: it stands until its sender says the thing is
// done (resolved), its expires passes, or the person puts it away — and that
// they do for the surface they are on, the web or their phones, so what they
// cleared from a lock screen still stands on the web, and the other way
// round. Put away on both, it is dismissed. Opening one, being at its place
// and a source's "read" mark it opened and end nothing.
//
// The stored row says where it was put away (Away); a person's client is
// answered the row as its own surface has it (On): a row put away there
// reads dismissed there. So a client that knows only states — an app from
// before this — takes such a row off, and counts as xbind counts.

import "strings"

// Surface is where a person reads their notifications.
type Surface int

const (
	Web Surface = iota // a browser (any login that is not a device's)
	App                // their phones, all of them
)

// SurfaceOf is the surface a change's via acts for.
func SurfaceOf(via string) Surface {
	if strings.HasPrefix(via, "device:") {
		return App
	}
	return Web
}

// Away is when the person put a row away, by surface (unix s; 0 not).
type Away struct {
	Web int64 `json:"web,omitempty"`
	App int64 `json:"app,omitempty"`
}

// away is when r was put away on surface on (0: it wasn't).
func (r *Row) away(on Surface) int64 {
	switch {
	case r.Away == nil:
		return 0
	case on == App:
		return r.Away.App
	}
	return r.Away.Web
}

// putAway marks r put away on surface on at at (0: takes the mark back).
// The Away is a new one: a copy of the row made before keeps its own.
func (r *Row) putAway(on Surface, at int64) {
	var a Away
	if r.Away != nil {
		a = *r.Away
	}
	if on == App {
		a.App = at
	} else {
		a.Web = at
	}
	r.Away = &a
	if a == (Away{}) {
		r.Away = nil
	}
}

// lasts reports a row only its sender, its expires or the person's putting
// it away ends: any that isn't quiet — but one read by the rules from before
// D438, which was the person's way of ending it then (before).
func (r *Row) lasts() bool { return r.Level != Quiet && r.State != Read }

// stands reports a row that stands on surface on: live, not quiet, not put
// away there — a pop-up on the web, an alert and the badge on a phone.
func (r *Row) stands(on Surface) bool {
	return r.State == Unread && r.Level != Quiet && r.away(on) == 0
}

// waits reports a row that waits for the person on surface on.
func (r *Row) waits(on Surface) bool { return r.Needs && r.State.Live() && r.away(on) == 0 }

// On is r as surface s has it: a live row put away there is dismissed there.
func (r Row) On(s Surface) Row {
	at := r.away(s)
	if at == 0 || !r.State.Live() {
		return r
	}
	r.State, r.At = Dismissed, at
	switch {
	case r.Via != "" && SurfaceOf(r.Via) == s: // who put it away last was here
	case s == App:
		r.Via = ViaDevice
	default:
		r.Via = ViaWeb
	}
	return r
}

// before is r as this xbind reads one written before D438. There a row that
// isn't quiet was read, and read was over: it stays read — uncounted, in the
// list for its week — unless it waits for the person, when it stood and
// stands. And a turn's or a run's end was normal: it is quiet, as it is
// written now, so an upgrade puts no old "Agent finished" before anyone for
// good. An older xbind that reads the store after a downgrade writes the
// same states, and they are read the same way again.
func (r *Row) before() {
	if r.Level == Quiet || r.Away != nil {
		return
	}
	if r.State == Read && r.Needs {
		r.State, r.Opened = Unread, max(r.Opened, r.At)
	}
	if r.State == Unread && r.Level == Normal && !r.Needs && finishedBefore(r) {
		r.Level = Quiet
	}
}

// finishedBefore reports xbind's own word that something finished, as it
// was worded when it was sent normal.
func finishedBefore(r *Row) bool {
	switch {
	case r.Sender == SenderXbin && r.Kind == "agent.turn":
		return strings.HasPrefix(r.Title, "Agent finished — ") || strings.HasPrefix(r.Title, "Scheduled job finished — ")
	case r.Sender == SenderWSAgent:
		return r.Kind == "agent.done"
	}
	return false
}

// Tally is a person's counts on each surface.
type Tally struct{ web, app Counts }

// On are the counts surface s is answered.
func (t Tally) On(s Surface) Counts {
	if s == App {
		return t.app
	}
	return t.web
}

// tallyOf counts live rows.
func tallyOf(rows []*Row) Tally {
	count := func(s Surface) (c Counts) {
		for _, r := range rows {
			stands, waits := r.stands(s), r.waits(s)
			if stands {
				c.Unread++
				if r.Level == Important {
					c.Important++
				}
			}
			if waits {
				c.Needs++
			}
			if stands || waits {
				c.Badge++
			}
		}
		return c
	}
	t := Tally{web: count(Web), app: count(App)}
	for _, c := range []*Counts{&t.web, &t.app} {
		c.Web, c.App = t.web.Unread, t.app.Unread
	}
	t.web.Badge = t.app.Badge // a badge is a phone's, whoever asks
	return t
}

// hasPhone reports whether the person has a phone registered here
// (Options.Phone), asked once a transaction and only when a row needs it.
func (p *person) hasPhone() bool {
	if p.phone == nil {
		has := p.s.o.Phone != nil && p.s.o.Phone(p.user)
		p.phone = &has
	}
	return *p.phone
}

// apply is op on r by via: what the person does to a row from the surface
// via is on. It answers whether r changed; the caller saves it. Said twice,
// or late, it changes nothing more.
func (p *person) apply(r *Row, op Op, via string) bool {
	here := SurfaceOf(via)
	switch op {
	case OpRead:
		switch {
		case r.State != Unread:
			return false
		case r.Level == Quiet:
			r.State, r.At, r.Via, r.Opened = Read, p.now, via, p.now
		case r.Opened != 0:
			return false
		default:
			r.Opened = p.now
		}
	case OpDismiss:
		switch {
		case !r.State.Live():
			return false
		case !r.lasts():
			r.State, r.At, r.Via = Dismissed, p.now, via
			return true
		case r.away(here) != 0:
			return false
		}
		r.putAway(here, p.now)
		r.Via = via
		if r.away(Web) != 0 && (r.away(App) != 0 || !p.hasPhone()) {
			r.State, r.At = Dismissed, p.now
		}
	case OpRestore:
		switch {
		case r.State.Live() && r.away(here) == 0:
			return false
		case r.State.Live():
			r.putAway(here, 0)
		case r.Level == Quiet:
			r.State, r.At, r.Expires = Read, p.now, 0
		default: // back where they asked for it, not where they didn't
			other := App
			if here == App {
				other = Web
			}
			r.State, r.At, r.Expires, r.Away = Unread, p.now, 0, nil // (it no longer expires by itself)
			r.putAway(other, p.now)
		}
		r.Via = via
	}
	return true
}
