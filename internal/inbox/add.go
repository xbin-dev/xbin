package inbox

// add.go — a sender's notification becomes a row: the person's cap for its
// source, the budgets, then a new row or the row of the same (sender, tile,
// ref) taken over (collapse: new text, count + 1, moved to the top, unread
// again — out of history too).

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrNoAccount: the person is unknown or disabled; nothing is kept.
var ErrNoAccount = errors.New("inbox: no such account")

// Add stores n for n.User and says what it did. A nil store stores
// nothing and lets the push go as before (Push true).
func (s *Store) Add(n Note) (Result, error) {
	if s == nil {
		return Result{Push: true}, nil
	}
	created, ok := s.account(n.User)
	if n.User == "" || !ok {
		return Result{}, ErrNoAccount
	}
	lvl, ok := ParseLevel(string(n.Level))
	if !ok {
		return Result{}, fmt.Errorf("inbox: level %q", n.Level)
	}
	src := SourceOf(n.Sender, n.Tile)
	name := n.SourceTitle
	if name == "" {
		name = src
		if n.Sender == SenderXbin {
			name = "xbin"
		} else if n.Sender == SenderWSAgent {
			name = "your workspace agent"
		}
	}
	var grp *Group
	if n.Group != nil && n.Group.Key != "" {
		grp = &Group{Key: n.Group.Key, Title: oneLine(n.Group.Title, maxGroupTitle)}
		if len(grp.Key) > maxGroupKey {
			grp.Key = grp.Key[:maxGroupKey]
		}
	}
	link := n.Link
	if len(link) > maxLink {
		link = ""
	}
	kind := n.Kind
	if len(kind) > maxKind {
		kind = kind[:maxKind]
	}
	ref := n.Ref
	if len(ref) > maxRef {
		ref = ref[:maxRef]
	}
	var exp int64
	if !n.Expires.IsZero() {
		exp = n.Expires.Unix()
	}
	title, body := oneLine(n.Title, maxTitle), clean(n.Body, maxBody)

	var res Result
	counts, err := s.update(n.User, created, func(p *person) error {
		pr, _, err := p.prefs(true)
		if err != nil {
			return err
		}
		cp := CapAll
		if !n.Governance {
			cp = pr.Cap(src)
		}
		if cp == CapOff {
			res = Result{Off: true}
			return nil
		}
		level, why := lvl, ""
		push := lvl != Quiet
		switch {
		case cp == CapNormal && level == Important:
			level, why = Normal, fmt.Sprintf("Stored as normal: you limit %s to normal.", name)
		case cp == CapQuiet:
			if level != Quiet {
				why = fmt.Sprintf("Stored as quiet: you set %s to quiet (muted): it isn't pushed.", name)
			}
			level, push = Quiet, false
		}
		// past its sender's flood bound (push.Limits.TileQuiet): quiet, never pushed, waiting for nobody — the
		// badge doesn't move — whatever it asked; what was quiet anyway stays as it was
		flood := n.Flood != "" && level != Quiet
		needs := n.Needs
		if flood {
			level, push, why, needs = Quiet, false, n.Flood, false
		}
		a := s.bud.admit(n.Sender+"\x00"+n.Tile, n.User, name, level)
		if a.why != "" {
			why = a.why
		}
		level = a.level
		now := p.now
		state, via := Unread, ""
		if n.Read {
			state, via = Read, ViaWatch
		}
		rowRef := ref
		if a.more {
			rowRef = "~more:" + time.Unix(now, 0).UTC().Format("2006010215")
		}
		r := p.getRef(n.Sender, n.Tile, rowRef)
		was := State("")
		if r != nil {
			was = r.State
			r.Count++
			p.op = opUpdate
		} else {
			r = &Row{ID: s.newID(), Sender: n.Sender, Source: src, Tile: n.Tile, Ref: rowRef, Count: 1, Created: now}
		}
		r.Kind, r.Title, r.Body, r.Link, r.Group = kind, title, body, link, grp
		r.Level, r.Needs, r.Expires = level, needs, exp
		r.Asked, r.Why, r.Limited = "", why, a.own || a.whole || flood
		if level != lvl {
			r.Asked = lvl
		}
		buttons := n.Actions
		if a.more {
			buttons = nil // a row that stands for several has none
			r.Title = oneLine(fmt.Sprintf("%d more from %s", r.Count, name), maxTitle)
			r.Body = clean("The latest: "+title, maxBody)
			r.Needs, r.Expires, r.Group = false, 0, nil
		}
		r.Actions, r.Acted = faces(buttons), nil
		r.State, r.At, r.Via, r.Updated = state, now, via, now
		// its push trail, in this transaction (trail.go): a send taken over
		// is a notification of its own, so what the earlier one's push did
		// goes with it
		r.Push = birthPush(n, push, flood, cp == CapQuiet && lvl != Quiet, now)
		if err := p.save(r, was); err != nil {
			return err
		}
		if err := p.putCalls(r, buttons, n.TileIs); err != nil {
			return err
		}
		res = Result{Stored: true, ID: r.ID, Level: r.Level, Group: grp, Told: a.told, ToldLimited: a.own || flood, Push: push,
			Trail: r.Push.clone(), Count: r.Count, Actions: r.Actions}
		return nil
	})
	if err != nil {
		return Result{}, err
	}
	res.Counts = counts
	return res, nil
}

// Words xbind's senders use for a source (Note.SourceTitle).
func TileWords(tile string) string {
	if i := strings.LastIndexByte(tile, '/'); i >= 0 && i < len(tile)-1 {
		return tile[i+1:]
	}
	return tile
}
