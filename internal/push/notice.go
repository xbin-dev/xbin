package push

import "github.com/xbin-dev/xbin/internal/inbox"

// Notice sends one of xbind's own notifications to user — the partition
// mode acts (plans/partitions/01 §2.4-§2.5): a switch request to a tile's
// managers (kind tile.partition-switch), a wipe notice to a person whose
// partition was deleted (tile.partition-deleted). The kinds sit under
// "tile", so an app that registered for tile notifications gets them;
// link is workspace-relative (c/<tile>/…). It spends the person's budget
// like a tile's notification (dropped quietly over it) and ignores a
// tile's mute: these are governance notices about the person's data.
// Nothing is sent to a disabled or unknown account. (NoticeAbout names the
// tile the notice is about, for its inbox row.)
func (s *Service) Notice(user, kind, title, body, link, collapse string) {
	s.NoticeAbout(user, "", kind, title, body, link, collapse)
}

// NoticeAbout is Notice about tile ("" for an account's): its inbox row
// (sender xbin, D347; the person's caps don't apply, as a mute didn't),
// then its push. While push is off only the row is kept.
func (s *Service) NoticeAbout(user, tile, kind, title, body, link, collapse string) {
	s.XbinNotice(XbinNote{User: user, Tile: tile, Kind: kind, Title: title, Body: body, Link: link, Collapse: collapse, Group: NoticeGroup(link)})
}

// noticePush is the push of one of xbind's own notices whose row is res
// (born with its trail at gate): within the person's budget, when it is on
// its way.
func (s *Service) noticePush(n note, res inbox.Result, gate inbox.Push, held string) {
	t := rowTrail(res, gate, held, s.o.Now().Unix())
	n.trail = s.trailStart(n.user, res.ID, n.kind, inbox.SenderXbin, t, false, false)
	if t.State != inbox.PushPending {
		return // push off, no registration…: the trail says so
	}
	s.spend(n, s.user, n.user, t.Devices)
}

// XbinNote is one of xbind's own notices with the inbox's own fields: a
// group, a level, and whether it waits on the person.
type XbinNote struct {
	User, Tile        string
	Kind, Title, Body string
	Link              string // workspace-relative
	Collapse          string // a later note of the same collapse takes the row over; ResolveXbin names it
	Group             *inbox.Group
	Level             inbox.Level // "": normal
	Needs             bool
	Unpushed          bool // its row alone: a push of its kind went out a moment ago
}

// XbinNotice is n's row (sender xbin; governance: the person's caps don't
// apply, as for the partition notices) and its push. Nothing is sent to a
// disabled or unknown account; while push is off only the row is kept.
func (s *Service) XbinNotice(n XbinNote) {
	if s == nil || n.User == "" {
		return
	}
	if _, ok := s.account(n.User); !ok {
		return
	}
	gate, held := s.gate(n.User, n.Kind), ""
	if n.Unpushed {
		held = inbox.WhyBudget
	}
	res, ref, _ := s.addRow(inbox.Note{User: n.User, Sender: inbox.SenderXbin, Tile: n.Tile, Group: n.Group, Ref: n.Collapse,
		Kind: n.Kind, Title: n.Title, Body: n.Body, Link: n.Link, Level: n.Level, Needs: n.Needs, QuietWhy: held,
		Governance: true, SourceTitle: "xbin", Push: &gate})
	pn := note{user: n.User, about: n.Tile, kind: n.Kind, title: n.Title, body: n.Body, link: n.Link, row: ref}
	if n.Collapse != "" {
		pn.collapse = "xbin:" + n.Collapse
	}
	s.noticePush(pn, res, gate, held)
}

// ResolveXbin resolves xbind's notices about tile ("" an account's) with
// this collapse: what they said is done — for user, or for everyone who was
// told (""): who decided it isn't always who it waited on.
func (s *Service) ResolveXbin(user, tile, collapse string) {
	if s == nil || s.o.Inbox == nil || collapse == "" {
		return
	}
	var err error
	if user == "" {
		_, err = s.o.Inbox.ResolveAll(inbox.SenderXbin, tile, []string{collapse}, inbox.Resolved)
	} else {
		_, err = s.o.Inbox.Resolve(user, inbox.SenderXbin, tile, []string{collapse}, inbox.Resolved)
	}
	if err != nil {
		s.o.Log.Warn("inbox: resolving xbind's notices", "collapse", collapse, "err", err)
	}
}
