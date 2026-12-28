package broker

// tiledelete_notice.go — what xbind tells people about a deleted tile
// (D352): rows in their inbox from xbind itself (sender xbin, group
// xbin/deleted/<id>), pushed as xbind's other notices are, each sent once
// across restarts (the record's Told):
//
//   - at the delete: its admins and managers ("wiped on <date>"); each
//     person whose partition it held, once, with the link to download theirs
//   - a day before the wipe: its admins and managers (important)
//   - a wipe overdue at a start, waiting its 24 hours: the same (important)
//   - a failure of the wipe: the same (important, waiting on them)
//   - after the wipe: the same, and the people whose partitions it held
//
// Each stands until it is no longer so (toldDone): a restore ends them all,
// a wipe postponed the two that say when, and the wipe that went through
// every one before its own.
//
// "Its admins" are the workspace's admins and the root token's inbox; "its
// managers" the people recorded as its managers at the delete. Each reads
// the place they can open: an admin the admin console's Deleted tiles, a
// manager who is no admin xbind's page /xbin/deleted (nx-fix-b B2).

import (
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/xbin-dev/xbin/internal/tiledelete"
	"github.com/xbin-dev/xbin/internal/users"
)

// TileNotice is one of xbind's own notices about a deleted tile, for one
// person: their inbox row (sender xbin) and its push.
type TileNotice struct {
	User, Tile string
	Kind       string // tile.deleted | tile.wipe-soon | tile.wipe-grace | tile.wipe-failed | tile.wiped | tile.deleted-mine
	Title      string
	Body       string
	Link       string // workspace-relative
	Ref        string // a later notice of the same ref takes its row over
	Group      string // xbin/deleted/<id>
	GroupTitle string
	Important  bool
	Needs      bool // waits on the person (a failure)
	// mgrBody, mgrLink: what a recipient who is no workspace admin gets
	// instead (its recorded managers: the admin console isn't theirs to
	// open — the deleted tiles page is, nx-fix-b B2); "" keeps Body, Link.
	mgrBody, mgrLink string
}

// rootTokenInbox is the root token's inbox (push.OwnerUser): the
// workspace's first admin.
const rootTokenInbox = "owner"

// tileNoticeWiring is how notices leave (boot: the push plane); nil: none.
type tileNoticeWiring struct {
	send func(TileNotice)
	done func(tile, ref string)
}

// SetTileNotices installs how a deleted tile's notices are sent, and how
// tile's notice of ref is ended for everyone who got it (boot).
func (b *Broker) SetTileNotices(send func(TileNotice), done func(tile, ref string)) {
	w := b.tdel()
	w.mu.Lock()
	w.notice = &tileNoticeWiring{send: send, done: done}
	w.mu.Unlock()
}

// The notices about a deleted tile, by the word their ref ends in
// (tile-deleted:<id>:<word>).
const (
	toldDeleted    = "deleted"
	toldPartitions = "partitions"
	toldSoon       = "soon"
	toldGrace      = "grace"
	toldFailed     = "failed"
)

func toldRef(id, what string) string { return "tile-deleted:" + id + ":" + what }

// toldDone ends the notices about rec of these words: they are no longer so.
func (b *Broker) toldDone(rec *tiledelete.Record, words ...string) {
	w := b.tileNotices()
	if w == nil || w.done == nil {
		return
	}
	for _, what := range words {
		w.done(rec.Tile, toldRef(rec.ID, what))
	}
}

// toldAll are every notice about a deleted tile that something ends.
var toldAll = []string{toldDeleted, toldPartitions, toldSoon, toldGrace, toldFailed}

func (b *Broker) tileNotices() *tileNoticeWiring {
	w := b.tdel()
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.notice
}

// deletedAdminLink is where the admin console shows a deleted tile (its
// Deleted tiles tab, the record opened: the console reads #deleted=<id>).
func deletedAdminLink(id string) string { return "c/tiles/admin/#deleted=" + id }

// deletedPageLink is where a person who is no workspace admin finds a
// deleted tile (nx-fix-b B2): xbind's page /xbin/deleted — the records they
// may see, the acts they may take; #deleted=<id> opens one ("" id: the
// page). An admin's link stays the console's tab (deletedAdminLink).
func deletedPageLink(id string) string {
	if id == "" {
		return "xbin/deleted"
	}
	return "xbin/deleted#deleted=" + id
}

// The places, in words: an admin's, and everyone else's.
const (
	deletedAdminWords = "the admin console's Deleted tiles"
	deletedPageWords  = "your Deleted tiles page (/xbin/deleted)"
)

// deletedWhereFor is where a person restores a deleted tile, in words: a
// workspace admin's console tab, or the page anyone can open; bx either way.
func deletedWhereFor(admin bool) string {
	if admin {
		return deletedAdminWords + ", or bx tile restore"
	}
	return deletedPageWords + ", or bx tile restore"
}

// noticeAdmin: user (an inbox) reads the admin's words and link — the root
// token's inbox, or a workspace admin's.
func (b *Broker) noticeAdmin(user string) bool {
	if user == rootTokenInbox {
		return true
	}
	if b.Users == nil {
		return false
	}
	u, ok := b.Users.Get(user)
	return ok && u.Role == users.RoleAdmin && !u.Disabled
}

// deletedMineLink is where a person downloads their own data of a deleted
// tile: the partitions page, which lands on the card of the row's tile.
const deletedMineLink = "xbin/partitions"

func deletedGroup(id string) string { return "xbin/deleted/" + id }

// deleteAudience are the people told about rec: the workspace's admins,
// the root token's inbox, and its recorded managers.
func (b *Broker) deleteAudience(rec *tiledelete.Record) []string {
	out := []string{rootTokenInbox}
	if b.Users != nil {
		for _, u := range b.Users.List() {
			if u.Role == users.RoleAdmin && !u.Disabled {
				out = append(out, u.ID)
			}
		}
	}
	for _, m := range rec.Managers {
		if !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	return out
}

// tell sends one notice about rec to each of who, once: what is rec's Told
// key (written first, so a crash never sends it twice). false: told
// already, or the record isn't there.
func (b *Broker) tell(rec *tiledelete.Record, what string, who []string, n TileNotice) bool {
	w := b.tileNotices()
	now := b.wipeNow()
	got, err := b.tdel().area.Transition(rec.ID, []tiledelete.State{rec.State}, func(r *tiledelete.Record) error {
		if _, ok := r.Told[what]; ok {
			return errUnchanged
		}
		if r.Told == nil {
			r.Told = map[string]time.Time{}
		}
		r.Told[what] = now
		return nil
	})
	if err != nil {
		return false
	}
	*rec = *got
	if w == nil || w.send == nil {
		return true
	}
	n.Tile, n.Group, n.GroupTitle = rec.Tile, deletedGroup(rec.ID), "Deleted tile "+rec.Tile
	if n.Ref == "" {
		n.Ref = toldRef(rec.ID, what)
	}
	for _, u := range who {
		m := n
		m.User = u
		if !b.noticeAdmin(u) {
			m.Body, m.Link = cmpOrStr(n.mgrBody, n.Body), cmpOrStr(n.mgrLink, n.Link)
		}
		m.mgrBody, m.mgrLink = "", ""
		w.send(m)
	}
	return true
}

func dayWords(t time.Time) string { return t.UTC().Format("2 Jan 2006 15:04 UTC") }

// tellDeleted: at the delete, its admins and managers; and each person
// whose partition it held, with the link to theirs.
func (b *Broker) tellDeleted(rec *tiledelete.Record) {
	due := tiledelete.Due(rec)
	b.tell(rec, toldDeleted, b.deleteAudience(rec), TileNotice{Kind: "tile.deleted",
		Title: rec.Tile + " was deleted",
		Body: fmt.Sprintf("Deleted by %s. Its data is wiped on %s. Until then restore it, download its archive or postpone the wipe from %s.",
			rec.By.Name(), dayWords(due), deletedAdminWords),
		Link: deletedAdminLink(rec.ID),
		mgrBody: fmt.Sprintf("Deleted by %s. Its data is wiped on %s. Until then restore it from %s; a workspace admin can also download its archive or postpone the wipe.",
			rec.By.Name(), dayWords(due), deletedPageWords),
		mgrLink: deletedPageLink(rec.ID)})
	if len(rec.Partitions) > 0 {
		b.tell(rec, toldPartitions, rec.Partitions, TileNotice{Kind: "tile.deleted-mine",
			Title: rec.Tile + " was deleted, with your data in it",
			Body:  fmt.Sprintf("Your data in %s is kept until %s, then wiped. Download it before then from Your partitions.", rec.Tile, dayWords(due)),
			Link:  deletedMineLink})
	}
}

// tellSoon: a day before the wipe (none for a wipe asked at once, or one
// in its grace, whose notice said when).
func (b *Broker) tellSoon(rec *tiledelete.Record) {
	if rec.WipeNow != nil || tiledelete.WipeState(rec) == tiledelete.WipeGrace {
		return
	}
	due := tiledelete.Due(rec)
	b.tell(rec, "soon:"+due.Format(time.RFC3339), b.deleteAudience(rec), TileNotice{Kind: "tile.wipe-soon", Important: true,
		Title: rec.Tile + " is wiped tomorrow",
		Body:  fmt.Sprintf("The deleted tile %s is wiped on %s: nothing of it can be restored or downloaded after that. Restore it, download its archive or postpone the wipe before then, from %s.", rec.Tile, dayWords(due), deletedAdminWords),
		Link:  deletedAdminLink(rec.ID), Ref: toldRef(rec.ID, toldSoon),
		mgrBody: fmt.Sprintf("The deleted tile %s is wiped on %s: nothing of it can be restored after that. Restore it before then from %s, or ask a workspace admin to postpone the wipe.", rec.Tile, dayWords(due), deletedPageWords),
		mgrLink: deletedPageLink(rec.ID)})
}

// tellGrace: a wipe overdue at a start waits 24 hours, told at once.
func (b *Broker) tellGrace(rec *tiledelete.Record) {
	due := tiledelete.Due(rec)
	b.tell(rec, "grace:"+rec.OverdueSince.Format(time.RFC3339), b.deleteAudience(rec), TileNotice{Kind: "tile.wipe-grace", Important: true,
		Title: rec.Tile + "'s wipe waits 24 hours",
		Body: fmt.Sprintf("The deleted tile %s was due to be wiped when xbind started (%s): it waits until %s, so it can still be restored, downloaded or its wipe postponed, from %s.",
			rec.Tile, dayWords(rec.OverdueSince), dayWords(due), deletedAdminWords),
		Link: deletedAdminLink(rec.ID), Ref: toldRef(rec.ID, toldGrace),
		mgrBody: fmt.Sprintf("The deleted tile %s was due to be wiped when xbind started (%s): it waits until %s, so you can still restore it from %s, or ask a workspace admin to postpone its wipe.",
			rec.Tile, dayWords(rec.OverdueSince), dayWords(due), deletedPageWords),
		mgrLink: deletedPageLink(rec.ID)})
}

// tellFailed: a failed wipe, once a run of failures (waiting on its
// admins).
func (b *Broker) tellFailed(rec *tiledelete.Record) {
	keys := "Its keys are not all destroyed yet."
	if rec.Wipe.KeysGone {
		keys = "Its keys are destroyed: its data is unreadable; what is left is removed when the wipe is tried again."
	}
	if rec.Wipe.Failures > 1 {
		return // told at the first failure; the admin console and /alerts carry the latest reason
	}
	b.tell(rec, toldFailed, b.deleteAudience(rec), TileNotice{Kind: "tile.wipe-failed", Important: true, Needs: true,
		Title: "The wipe of " + rec.Tile + " failed",
		Body:  fmt.Sprintf("%s %s It is tried again at %s.", rec.Wipe.Error, keys, dayWords(rec.Wipe.NextTry)),
		Link:  deletedAdminLink(rec.ID), mgrLink: deletedPageLink(rec.ID)})
}

// tellWiped: after the wipe, its admins and managers, and the people whose
// partitions it held; what they were told before it is over.
func (b *Broker) tellWiped(rec *tiledelete.Record) {
	who := b.deleteAudience(rec)
	b.toldDone(rec, toldAll...)
	by := "on its schedule"
	if rec.Wipe.By.Via != "schedule" {
		by = "by " + rec.Wipe.By.Name()
	}
	b.tell(rec, "wiped", who, TileNotice{Kind: "tile.wiped",
		Title:   rec.Tile + " was wiped",
		Body:    fmt.Sprintf("The deleted tile %s was wiped %s: its keys destroyed, its data removed. data/deleted/log.jsonl says what was destroyed and how.", rec.Tile, by),
		Link:    "c/tiles/admin/#deleted", // (the record is gone: the tab)
		mgrBody: fmt.Sprintf("The deleted tile %s was wiped %s: its keys destroyed, its data removed. Nothing of it can be restored now.", rec.Tile, by),
		mgrLink: deletedPageLink("")})
	if len(rec.Partitions) > 0 {
		b.tell(rec, "wiped-mine", rec.Partitions, TileNotice{Kind: "tile.wiped",
			Title: "Your data in " + rec.Tile + " was wiped",
			Body:  fmt.Sprintf("The deleted tile %s was wiped, and your data in it with it.", rec.Tile),
			Link:  deletedMineLink})
	}
	slog.Info("tile wipe: its people told", "tile", rec.Tile, "id", rec.ID, "people", len(who))
}
