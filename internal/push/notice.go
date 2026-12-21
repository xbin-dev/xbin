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
	if s == nil || user == "" {
		return
	}
	if _, ok := s.account(user); !ok {
		return
	}
	gate := s.gate(user, kind)
	res, ref, _ := s.addRow(inbox.Note{User: user, Sender: inbox.SenderXbin, Tile: tile, Group: noticeGroup(link), Ref: collapse,
		Kind: kind, Title: title, Body: body, Link: link, Level: xbindLevel(kind), Governance: true, SourceTitle: "xbin", Push: &gate})
	n := note{user: user, kind: kind, title: title, body: body, link: link, row: ref}
	if collapse != "" {
		n.collapse = "xbin:" + collapse
	}
	s.noticePush(n, res, gate)
}

// noticePush is the push of one of xbind's own notices whose row is res
// (born with its trail at gate): within the person's budget, when it is on
// its way.
func (s *Service) noticePush(n note, res inbox.Result, gate inbox.Push) {
	t := rowTrail(res, gate, "", s.o.Now().Unix())
	n.trail = s.trailStart(n.user, res.ID, n.kind, inbox.SenderXbin, t, false, false)
	if t.State != inbox.PushPending {
		return // push off, no registration…: the trail says so
	}
	s.spend(n, s.user, n.user, t.Devices)
}

// XbinNote is one of xbind's own notices with the inbox's own fields: a
// group, a level, and whether it waits on the person (D352: a deleted
// tile's notices — its group xbin/deleted/<id>).
type XbinNote struct {
	User, Tile        string
	Kind, Title, Body string
	Link              string // workspace-relative
	Collapse          string // a later note of the same collapse takes the row over
	Group             *inbox.Group
	Important         bool
	Needs             bool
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
	lvl := xbindLevel(n.Kind)
	if n.Important {
		lvl = inbox.Important
	}
	gate := s.gate(n.User, n.Kind)
	res, ref, _ := s.addRow(inbox.Note{User: n.User, Sender: inbox.SenderXbin, Tile: n.Tile, Group: n.Group, Ref: n.Collapse,
		Kind: n.Kind, Title: n.Title, Body: n.Body, Link: n.Link, Level: lvl, Needs: n.Needs, Governance: true, SourceTitle: "xbin", Push: &gate})
	pn := note{user: n.User, kind: n.Kind, title: n.Title, body: n.Body, link: n.Link, row: ref}
	if n.Collapse != "" {
		pn.collapse = "xbin:" + n.Collapse
	}
	s.noticePush(pn, res, gate)
}

// ResolveXbinGroup resolves the rows of xbind's own about tile in group
// that still wait on user (a deleted tile's failed wipe, once it ended).
func (s *Service) ResolveXbinGroup(user, tile, group string) {
	if s == nil || s.o.Inbox == nil || user == "" {
		return
	}
	if _, err := s.o.Inbox.ResolveGroup(user, inbox.SenderXbin, tile, group, true); err != nil {
		s.o.Log.Warn("inbox: resolving xbind's waiting rows", "user", user, "group", group, "err", err)
	}
}
