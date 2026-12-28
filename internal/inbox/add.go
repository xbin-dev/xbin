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
	title, body, link := texts(n.Title, n.Body, n.Link)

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
		switch {
		case cp == CapNormal && level == Important:
			level, why = Normal, fmt.Sprintf("Stored as normal: you limit %s to normal.", name)
		case cp == CapQuiet:
			if level != Quiet {
				why = fmt.Sprintf("Stored as quiet: you set %s to quiet (muted): it isn't pushed.", name)
			}
			level = Quiet
		}
		// past its sender's flood bound (push.Limits.TileQuiet): quiet, never pushed, waiting for nobody — the
		// badge doesn't move — whatever it asked; what was quiet anyway stays as it was
		flood := n.Flood != "" && level != Quiet
		needs := n.Needs
		if flood {
			level, why, needs = Quiet, n.Flood, false
		}
		a := s.bud.admit(n.Sender+"\x00"+n.Tile, n.User, name, level, needs || n.Governance)
		if a.why != "" {
			why = a.why
		}
		level = a.level
		now := p.now
		state, via, opened := Unread, "", int64(0)
		switch {
		case n.Read && level == Quiet:
			state, via, opened = Read, ViaWatch, now
		case n.Read:
			opened = now
		}
		held := "" // why it isn't pushed ("": it is)
		switch {
		case n.Flood != "":
			held = WhyBudget
		case cp == CapQuiet:
			held = WhyMuted
		case n.QuietWhy != "":
			held = n.QuietWhy
		case n.Read && level == Quiet:
			held = WhyWatched
		case lvl == Quiet && a.more:
			held = WhyBudget
		case lvl == Quiet && pr.phoneQuiet() == PhoneNone:
			held = WhyQuiet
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
		r.Away, r.Opened = nil, opened // a new send is a new notification: put away nowhere
		// its push trail, in this transaction (trail.go): a send taken over
		// is a notification of its own, so what the earlier one's push did
		// goes with it
		r.Push = birthPush(n, held, now)
		pic := n.Picture
		r.Picture, r.Person = "", nil
		if a.more {
			pic = nil // (a row that stands for several shows nobody's)
		} else if n.Person != "" {
			r.Person = &Person{Name: n.Person}
		}
		if pic != nil {
			r.Picture = picturePath(r)
		}
		if err := p.save(r, was); err != nil {
			return err
		}
		if err := p.putPicture(r.ID, pic); err != nil {
			return err
		}
		opens := "" // the link a phone's extension fetches the picture by
		if pic != nil && held == "" {
			if opens, err = p.linkPicture(r); err != nil {
				return err
			}
		}
		if err := p.putCalls(r, buttons, n.TileIs); err != nil {
			return err
		}
		if n.List != nil {
			if err := p.putMark(*n.List, Listed{User: n.User, Key: n.ListKey, Title: n.Title, Body: n.Body, Link: n.Link}); err != nil {
				return err
			}
		}
		res = Result{Stored: true, ID: r.ID, Level: r.Level, Group: grp, Told: a.told, ToldLimited: a.own || flood, Push: held == "",
			Trail: r.Push.clone(), Count: r.Count, Actions: r.Actions, PictureLink: opens}
		return nil
	})
	if err != nil {
		return Result{}, err
	}
	res.Counts = counts.On(App)
	return res, nil
}

// texts are a notification's words and link as a row holds them.
func texts(title, body, link string) (string, string, string) {
	if len(link) > maxLink {
		link = ""
	}
	return oneLine(title, maxTitle), clean(body, maxBody), link
}

// Words xbind's senders use for a source (Note.SourceTitle).
func TileWords(tile string) string {
	if i := strings.LastIndexByte(tile, '/'); i >= 0 && i < len(tile)-1 {
		return tile[i+1:]
	}
	return tile
}
