package boot

import (
	"path/filepath"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/broker"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/inbox"
	"github.com/xbin-dev/xbin/internal/push"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/users"
)

// setupPush starts the push plane (plans/native.md §14, internal/push):
// device registrations, the relay sender, POST /notify for tiles, and the
// agent session events as pushes. Off until a relay is configured — the
// routes answer either way, so the app and tiles never need to know.
func (st *State) setupPush(srv *server.Server) error {
	userStore := st.Users
	// the people's notification inbox (inbox.go, D347): every sender below
	// writes its row there first
	ib := st.openInbox(srv)
	st.Inbox = ib
	ps, err := push.New(push.Options{
		Inbox:    ib,
		Watching: srv.Watching, // a turn its person watched end is born read (server agentwatch.go)
		Dir:      filepath.Join(st.WS, "data", "push"),
		RelayURL: st.Cfg.PushRelay, RelayKey: st.Cfg.PushRelayKey,
		IsAdmin: st.Broker.IsAdmin,
		// the recipient must be able to read the tile that notifies them
		CanRead: func(user, tile string) bool {
			if user == push.OwnerUser {
				return true // the bootstrap owner reads everything
			}
			if userStore == nil {
				return false
			}
			if u, ok := userStore.Get(user); !ok || u.Disabled {
				return false
			}
			acc, ok := userStore.Access(user)
			return ok && acc.CanReadTile(tile)
		},
		Account: func(user string) push.Account {
			if userStore == nil {
				return push.Account{}
			}
			return pushAccount(userStore.Get(user))
		},
		// a registration made by a login other than the device's own session
		// goes with that login (logout, expiry, sign-out-everywhere, rotation)
		Live: func(user, gen string) bool {
			if st.Auth == nil {
				return true
			}
			if user == push.OwnerUser {
				user = ""
			}
			return st.Auth.CredentialLive(gen, user)
		},
		// Live Activities: whose an agent session is, and how it is doing
		Session: func(id string) (push.SessionInfo, bool) {
			if st.Term == nil {
				return push.SessionInfo{}, false
			}
			info, ok := st.Term.Info(id)
			if !ok || info.Kind != "agent" {
				return push.SessionInfo{}, false
			}
			return push.SessionInfo{Owner: st.Term.Owner(id), Status: info.Status, Name: info.Name}, true
		},
		// a press of a button on a tile's notification (D423)
		Acts: st.notifyActs(srv),
		// the pictures of a notification: its tile's icon, the tile's own (D438)
		Icon:     srv.PushIcon,
		Pictures: push.Pictures{Get: srv.FetchOwn, ClientIP: srv.ClientIP},
		// the workspace agent's notifications and card: what waits, what runs
		AgentBadge:   srv.AgentBadgeOf,
		AgentPicture: func(user string) push.AgentPicture { return push.AgentPicture(srv.AgentPictureOf(user)) },
	})
	if err != nil {
		if ib != nil {
			_ = ib.Close()
		}
		return err
	}
	st.Push = ps
	st.phones.Store(ps) // the inbox asks who has a phone (inbox.go)
	// a muted tile is a tile capped quiet: the inbox keeps push.json's mutes
	// in step, both ways (an older xbind reads them)
	ib.SetMirror(ps)
	srv.Inbox = ib // the workspace agent's rows (server delegatepush.go)
	registerInboxAPI(srv, ib)
	// the relay deletes keys nobody uses: a daily check keeps ours (the
	// environment's included) and says at once when it is gone
	ps.StartKeyCheck()
	// agent sessions do not outlive xbind: Live Activities still showing
	// one of the last run's turns end now
	ps.EndActivities()
	// a person's agent waits for them: a request, a change set — one
	// notification a thing, taken back when it no longer waits; and its
	// Live Activity (D241)
	srv.AgentPush = func(user string, n server.AgentPush) (bool, bool) {
		return ps.AgentNotice(user, push.AgentNote{Kind: n.Kind, Title: n.Title, Body: n.Body, Link: n.Link, Collapse: n.Collapse,
			Agent: n.Agent, Priority: n.Priority, Row: n.Row})
	}
	srv.AgentTrail = server.AgentTrails{Born: ps.AgentBorn, Held: ps.AgentHeld} // its rows' push trails (D391)
	srv.AgentClear = ps.AgentClear
	srv.AgentChanged = ps.AgentChanged
	srv.AgentWorked = ps.AgentWorked
	if st.Broker != nil {
		// a partition mode switch to decide, a consent, a credential made for
		// someone, an import, a partition deleted: each the person's inbox row
		// about its tile and a push, ended where the thing is done
		level := func(quiet, important bool) inbox.Level {
			switch {
			case quiet:
				return inbox.Quiet
			case important:
				return inbox.Important
			}
			return inbox.Normal
		}
		st.Broker.SetPartitionNotice(func(n broker.PersonNotice) {
			ps.XbinNotice(push.XbinNote{User: n.User, Tile: n.Tile, Kind: n.Kind, Title: n.Title, Body: n.Body, Link: n.Link,
				Collapse: n.Ref, Group: push.NoticeGroup(n.Link), Level: level(n.Quiet, n.Important), Needs: n.Needs, Unpushed: n.Unpushed})
		})
		st.Broker.SetNoticeDone(ps.ResolveXbin)
		// a deleted tile's notices: at the delete, a day before its wipe, a
		// wipe that waits 24 hours after a start, a failure, the wipe (D352)
		st.Broker.SetTileNotices(func(n broker.TileNotice) {
			ps.XbinNotice(push.XbinNote{User: n.User, Tile: n.Tile, Kind: n.Kind, Title: n.Title, Body: n.Body, Link: n.Link,
				Collapse: n.Ref, Group: &inbox.Group{Key: n.Group, Title: n.GroupTitle}, Level: level(false, n.Important), Needs: n.Needs})
		}, func(tile, ref string) { ps.ResolveXbin("", tile, ref) })
		if ib != nil {
			st.Broker.Features = func() []string { return inbox.Features } // GET /whoami → features
		}
		// push off while a phone is registered (push/adminalert.go, D396) —
		// reaches an admin's own session and the admin console (AdminAlerts)
		// and the shell an admin drives (AdminShellAlerts); each a single
		// func: chained after the earlier sources (the D166 alert sets the
		// first), never overwritten
		chain := func(prev func() []broker.Alert) func() []broker.Alert {
			return func() []broker.Alert {
				var out []broker.Alert
				if prev != nil {
					out = prev()
				}
				for _, a := range ps.AdminAlerts() {
					out = append(out, broker.Alert{Level: a.Level, Kind: a.Kind, Message: a.Message})
				}
				return out
			}
		}
		st.Broker.AdminAlerts, st.Broker.AdminShellAlerts = chain(st.Broker.AdminAlerts), chain(st.Broker.AdminShellAlerts)
		// signed out everywhere, disabled or deleted: the devices lose their
		// pushes with their sessions (a deleted account's preferences go too)
		prev := st.Broker.OnUserSignedOut
		st.Broker.OnUserSignedOut = func(id string, deleted bool) {
			if prev != nil {
				prev(id, deleted)
			}
			if deleted {
				ps.ForgetUser(id)
			} else {
				ps.SignedOut(id)
			}
		}
	}
	// a device revoked (on its own, with sign-out-everywhere's ?devices=1,
	// or by a password change) or signing itself out: its registration goes
	// with its key or session — keyed by the same device id device login
	// uses (native/spec/push.md); the app registers again at its next
	// sign-in
	if st.Broker != nil {
		prev := st.Broker.OnDeviceRemoved
		st.Broker.OnDeviceRemoved = func(user, device string) {
			if prev != nil {
				prev(user, device)
			}
			ps.ForgetDevice(user, device)
		}
	}
	prevOut := srv.OnDeviceSignedOut
	srv.OnDeviceSignedOut = func(user, device string) {
		if prevOut != nil {
			prevOut(user, device)
		}
		ps.ForgetDevice(user, device)
	}
	// the owner token rotated: devices that registered with the old one
	// (the bootstrap owner's) lose their registrations like a user signed
	// out everywhere; they register again once they hold the new token
	prevRot := srv.OnOwnerTokenRotated
	srv.OnOwnerTokenRotated = func() {
		if prevRot != nil {
			prevRot()
		}
		ps.SignedOut(push.OwnerUser)
	}
	if st.Term != nil {
		publish := st.Term.OnEvent // the /ws/events publisher (stepServer)
		st.Term.OnEvent = func(cwd string, ev term.SessionEvent) {
			if publish != nil {
				publish(cwd, ev)
			}
			if jobs := st.jobs.Load(); jobs == nil || !jobs.IsRun(ev.ID) { // a scheduled job's run pushes once, itself (agentjobs.go, D346)
				ps.AgentEvent(ev.User, ev.ID, cwd, ev.Event, ev.Tiles[min(1, len(ev.Tiles)):]...)
			}
			switch ev.Event.Type {
			case agent.EvStatus, agent.EvPermissionRequest, agent.EvPermissionResolved, agent.EvElicitRequest,
				agent.EvElicitResolved, agent.EvTurnEnd:
				ps.AgentChanged(ev.User) // what waits for the person, what their agent's tile agents do (D241)
			}
		}
		// one that somebody else than its person ended, an admin's Stop: they hear of it
		st.Term.OnEndedBy = func(e term.EndedBy) {
			ps.SessionEnded(push.EndedSession{User: e.User, ID: e.ID, Tile: e.Tile, More: len(e.Others), Name: e.Name, Why: e.Why, Agent: e.Kind == term.KindAgent, Watched: e.Watched})
		}
		// a session that closes ends its Live Activities (it may go
		// without a last status event)
		changed := st.Term.OnChange
		st.Term.OnChange = func(op, homeKey, id, cwd string) {
			if changed != nil {
				changed(op, homeKey, id, cwd)
			}
			if op == "close" {
				ps.SessionClosed(id)
				ps.SessionGone(homeKey, id, cwd) // what it still asked of its person no longer waits (D347)
			}
			if op == "open" || op == "close" {
				ps.AgentChanged(homeKey)
			}
		}
	}
	srv.RegisterAPI("POST /devices/push", ps.APIRegister)
	srv.RegisterAPI("GET /devices/push", ps.APIList)
	srv.RegisterAPI("DELETE /devices/push/{deviceId}", ps.APIUnregister)
	srv.RegisterAPI("POST /devices/push/activities", ps.APIActivity)
	srv.RegisterAPI("DELETE /devices/push/{deviceId}/activities/{session}", ps.APIActivityDelete)
	srv.RegisterAPI("GET /push/prefs", ps.APIPrefs)
	srv.RegisterAPI("PUT /push/prefs", ps.APISetPrefs)
	srv.RegisterAPI("POST /push/test", ps.APITest)
	srv.RegisterAPI("GET /push/status", ps.APIStatus)
	srv.RegisterAPI("GET /push/config", ps.APIConfig)
	srv.RegisterAPI("PUT /push/config", ps.APISetConfig)
	srv.RegisterAPI("DELETE /push/config", ps.APIDeleteConfig)
	srv.RegisterAPI("GET /push/devices", ps.APIAdminDevices)
	srv.RegisterAPI("DELETE /push/devices/{user}", ps.APIAdminForget)
	srv.RegisterAPI("DELETE /push/devices/{user}/{deviceId}", ps.APIAdminForget)
	// A non-primary deployment's notifications are held as would-notify,
	// never pushed (09-fabric §6; 11-contract §3.3): the holder asks the
	// plane which deployment a notifier's credential is, and a removed
	// deployment's list goes with its registrations.
	st.held = &push.Holder{Primary: st.Deployments.Primary, Addressed: st.Deployments.Addressed, Hub: st.Hub}
	if drop := st.Deployments.DropRegistrations; drop != nil {
		st.Deployments.DropRegistrations = func(t, d string) error { st.held.Drop(t, d); return drop(t, d) }
	}
	st.Deployments.WouldNotify = func(t, d string) []deployments.WouldNotify { // Deployment.wouldNotify
		var out []deployments.WouldNotify
		for _, n := range st.held.WouldNotify(t, d) {
			out = append(out, deployments.WouldNotify(n))
		}
		return out
	}
	srv.RegisterAPI("POST /notify", ps.NotifyHandler(st.held))
	srv.RegisterAPI("POST /notify/waiting", ps.WaitingHandler(st.held))
	srv.RegisterAPI("POST /notify/resolve", ps.ResolveHandler(st.held))
	srv.PictureLink = ps.APIPicture // open to anyone, by design: answered before a sign-in is looked for (server picturelink.go)
	srv.RegisterAPI("GET /push/picture/{token}", ps.APIPicture)
	srv.RegisterAPI("POST /notifications/{id}/act", ps.APIAct) // a person's own, like registerInboxAPI's
	return nil
}

// pushAccount is a user as the push plane reads it: none for one that isn't
// there — a deleted account's notice (a wipe telling the tile's managers at
// its delete, one of them deleted since) must not read the missing record:
// that nil dereference took xbind down (the e2e run of 2026-12-17).
func pushAccount(u *users.User, ok bool) push.Account {
	if !ok || u == nil {
		return push.Account{}
	}
	return push.Account{Exists: true, Disabled: u.Disabled, Created: u.Created}
}
