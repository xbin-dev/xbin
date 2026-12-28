package boot

// inbox.go — the people's notification inbox (D347, internal/inbox,
// docs/protocol/notifications.md): the store under data/inbox, opened with
// the push plane, whose every sender writes its row there first; the
// person's routes; what xbind asks of it about its own waiting rows. A
// store that can't be opened leaves the workspace without the inbox, said
// in xbind's log: every notification is pushed as before and the routes
// answer 503.

import (
	"log/slog"
	"path/filepath"
	"strings"

	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/inbox"
	"github.com/xbin-dev/xbin/internal/push"
	"github.com/xbin-dev/xbin/internal/server"
)

// openInbox opens the store (nil when it can't be: said in the log).
func (st *State) openInbox(srv *server.Server) *inbox.Store {
	userStore := st.Users
	ib, err := inbox.Open(inbox.Options{
		Dir: filepath.Join(st.WS, "data", "inbox"),
		Hub: st.Hub,
		// rows are kept for accounts that exist and are enabled; an id given
		// again doesn't inherit an earlier account's
		Account: func(user string) (int64, bool) {
			if user == push.OwnerUser {
				return 0, true
			}
			if userStore == nil {
				return 0, false
			}
			u, ok := userStore.Get(user)
			return u.Created, ok && !u.Disabled
		},
		Phone:  func(user string) bool { return st.phones.Load().HasPhone(user) },
		Stands: func(user string, r inbox.Row) (bool, bool) { return st.inboxStands(srv, user, r) },
	})
	if err != nil {
		slog.Error("notifications: the inbox is unavailable — notifications are pushed as before, the inbox routes answer 503",
			"dir", filepath.Join(st.WS, "data", "inbox"), "err", err)
		return nil
	}
	return ib
}

// inboxStands answers whether xbind's own waiting row r still waits: an
// agent session's request while the session lives and waits on something, a
// partition's or an account's while it is undecided (broker.NoticeStands),
// the workspace agent's request while it is pending and its change set
// while it is open. Anything else: no opinion.
func (st *State) inboxStands(srv *server.Server, user string, r inbox.Row) (stands, known bool) {
	switch r.Sender {
	case inbox.SenderXbin:
		rest, ok := inbox.RefPrefix(r.Ref, "agent:")
		if !ok && st.Broker != nil {
			return st.Broker.NoticeStands(user, r.Tile, r.Ref) // a switch to decide, a consent, a held credential
		}
		if !ok || st.Term == nil {
			return false, false
		}
		session, _, _ := strings.Cut(rest, ":")
		info, ok := st.Term.Info(session)
		if !ok {
			return false, true // the session is gone (it doesn't outlive xbind)
		}
		return info.Pending > 0 || info.Questions > 0 || info.Status == "waiting_permission", true
	case inbox.SenderWSAgent:
		if srv == nil || srv.Delegation == nil {
			return false, false
		}
		if id, ok := inbox.RefPrefix(r.Ref, "agent-approval:"); ok {
			req, found := srv.Delegation.Request(user, id)
			return found && req.State == delegation.Pending, true
		}
		if id, ok := inbox.RefPrefix(r.Ref, "agent-changeset:"); ok {
			cs, found := srv.Delegation.ChangeSet(user, id)
			return found && cs.Open(), true
		}
	}
	return false, false
}

// registerInboxAPI mounts the person's routes (a nil store answers 503).
func registerInboxAPI(srv *server.Server, ib *inbox.Store) {
	srv.RegisterAPI("GET /notifications", ib.APIList)
	srv.RegisterAPI("GET /notifications/counts", ib.APICounts)
	srv.RegisterAPI("POST /notifications/read", ib.APIState(inbox.OpRead))
	srv.RegisterAPI("POST /notifications/dismiss", ib.APIState(inbox.OpDismiss))
	srv.RegisterAPI("POST /notifications/restore", ib.APIState(inbox.OpRestore))
	srv.RegisterAPI("POST /notifications/{id}/read", ib.APIReadOne)
	srv.RegisterAPI("GET /notifications/{id}/picture", ib.APIPicture)
	srv.RegisterAPI("GET /notifications/prefs", ib.APIPrefs)
	srv.RegisterAPI("PUT /notifications/prefs", ib.APISetPrefs)
}
