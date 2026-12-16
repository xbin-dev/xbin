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
	_, ref, _ := s.addRow(inbox.Note{User: user, Sender: inbox.SenderXbin, Tile: tile, Group: noticeGroup(link), Ref: collapse,
		Kind: kind, Title: title, Body: body, Link: link, Level: xbindLevel(kind), Governance: true, SourceTitle: "xbin"})
	if !s.Enabled() {
		return
	}
	n := note{user: user, kind: kind, title: title, body: body, link: link, row: ref}
	if collapse != "" {
		n.collapse = "xbin:" + collapse
	}
	posts := s.posts(user, n.kind)
	if posts == 0 {
		return
	}
	if ok, _ := s.user.allowN(user, posts); !ok {
		s.snd.limited.Add(1)
		return
	}
	s.enqueue(n)
}
