// ws_idle.go — a workspace agent's sessions are compacted after six idle
// hours (D317; idle_compact.go, docs/workspace-agent.md): the threshold, what
// keeps the call from being made, and the page's signal that its person
// opened a session.
//
// The threshold is the person's own (D327). First their preference in xbin
// — `idleCompact` of their agent preferences (xbind's /agent/prefs, set in
// the dock's Preferences or the app's), which this backend reads in the
// state it already reads, GET /delegate/state (ws_off.go: before every
// model call, at most once a second, and here before a session's rest is
// judged — no notice, no polling). Else `idleCompact` of this backend's own
// GET/PUT /ws/prefs, set through that API before the preference existed
// (v0.3.95) — kept so such a value goes on holding. Else the config's
// idleCompactAfter, else six hours.
//
// The two agree: once xbind says a value, /ws/prefs takes it too, marked as
// xbind's (idleCompactFrom), so an older backend (a downgrade) still holds
// what the person picked, and one taken back at xbind (null) is taken back
// here. A PUT /ws/prefs {idleCompact} that would say otherwise than xbind
// is refused, 409, with where it is set.
//
// The signal is the page's PUT /ws/prefs {lastSession}: it is sent when its
// person opens or picks a session (ws/store.js select), and only they can
// send it (wsCaller) — never a state read, never xbind's.
package main

import (
	"sync"
	"sync/atomic"
	"time"
)

// Where a workspace agent's threshold came from (GET /ws/state idleCompact.from).
const (
	wsIdleFromXbin    = "xbin"    // the person's preference in xbin (their /agent/prefs)
	wsIdleFromAgent   = "agent"   // this backend's own /ws/prefs idleCompact, set through its API before
	wsIdleFromConfig  = "config"  // the config's idleCompactAfter
	wsIdleFromDefault = "default" // nothing set: wsIdleDefault
)

// wsIdleSaid is the person's preference as xbind last said it in their
// state ("" unset); nil until a state read answered since the process
// started (or since wsOffForget).
var wsIdleSaid atomic.Pointer[string]

// wsLearnState keeps what a state read of xbind's said that this backend
// follows beyond the switches: the workspace's context budget (ws_budget.go)
// and the person's idle preference.
func wsLearnState(st wsState) {
	if st.ContextBudget > 0 {
		wsBudgetSet.Store(int64(st.ContextBudget))
	}
	v := st.IdleCompact
	wsIdleSaid.Store(&v)
	wsLearnNudge(st) // whether the person lets it send its tile agents on with xbin's words (D334, ws_failures.go)
	wsLearnRole(st)  // whether the person is a workspace admin (ws_role.go)
	wsLearnFlows(st) // whether the person lets it run workflows (D411, ws_kids_flow.go)
}

// wsIdleOfXbin is the person's preference as xbind says it now — a state
// read at most a second old (wsOffCached) — and whether xbind answered.
func wsIdleOfXbin() (string, bool) {
	_ = wsOffCached()
	return wsIdleSeen()
}

// wsIdleSeen is the person's preference as xbind last said it, and whether
// it has said one since the process started — no read is made. It is for
// whoever has just read xbind's state itself (GET /ws/state): a read that
// only looks must not fill the switch's one-second cache (wsOffCached).
// With the agent paused it would keep "paused" there, and the message its
// person sends right after resuming it would be answered as if it still
// were.
func wsIdleSeen() (string, bool) {
	if p := wsIdleSaid.Load(); p != nil {
		return *p, true
	}
	return "", false
}

// wsPrefsMu orders this backend's read-modify-writes of its /ws/prefs.
var wsPrefsMu sync.Mutex

// wsIdleAfter is a workspace agent's threshold (cfg, set: the config's).
func wsIdleAfter(d *DB, cfg time.Duration, set bool) time.Duration {
	after, _, _ := wsIdleResolve(d, "", cfg, set, wsIdleOfXbin)
	return after
}

// wsIdleResolve is a workspace agent's threshold, the value it was read
// from as written (cfgSaid: the config's, for a config value), and where
// that is (wsIdleFrom…) — and it makes /ws/prefs agree with xbind's. xbind
// is what the person's preference in xbin is read with: wsIdleOfXbin where
// a session's rest is judged, wsIdleSeen where the state was just read.
func wsIdleResolve(d *DB, cfgSaid string, cfg time.Duration, set bool, xbind func() (string, bool)) (time.Duration, string, string) {
	said, known := xbind()
	if known && said != "" {
		if x, xset, err := parseIdleAfter(said); err == nil && xset {
			wsIdleAgree(d, said)
			return x, said, wsIdleFromXbin
		}
	}
	if known && said == "" {
		wsIdleAgree(d, "") // a value kept from xbind's goes when xbind's is taken back; one set here stays
	}
	p := wsPrefs(d)
	if own, ownSet, err := parseIdleAfter(p.IdleCompact); err == nil && ownSet {
		from := wsIdleFromAgent
		if p.IdleFrom == wsIdleFromXbin {
			from = wsIdleFromXbin // xbind's, as it last said it (xbind isn't answering now)
		}
		return own, p.IdleCompact, from
	}
	if set {
		return cfg, cfgSaid, wsIdleFromConfig
	}
	return wsIdleDefault, "6h", wsIdleFromDefault
}

// wsIdleAgree makes /ws/prefs idleCompact say what xbind says: said, marked
// as xbind's — or, said "", drops a value that was xbind's. A write only
// when it changes something.
func wsIdleAgree(d *DB, said string) {
	wsPrefsMu.Lock()
	defer wsPrefsMu.Unlock()
	p := wsPrefs(d)
	switch {
	case said != "" && (p.IdleCompact != said || p.IdleFrom != wsIdleFromXbin):
		p.IdleCompact, p.IdleFrom = said, wsIdleFromXbin
	case said == "" && p.IdleFrom == wsIdleFromXbin:
		p.IdleCompact, p.IdleFrom = "", ""
	default:
		return
	}
	_ = d.putSetting(wsPrefsKey, mustJSON(p))
}

// wsIdleSetInXbin is the refusal of a PUT /ws/prefs {idleCompact} that would
// say otherwise than the person's preference in xbin.
func wsIdleSetInXbin(said string) string {
	return `idleCompact follows your agent's Preferences in xbin, which say "` + said + `" (summarise a conversation after it has rested): ` +
		`change it there — the workspace agent's dock, Preferences — or with PUT /api/xbin/agent/prefs {"idleCompact": …}`
}

// wsIdleBlocked says why a workspace session's idle compaction makes no
// call now ("" it may): the agent's switch is off — xbind would refuse the
// call, and off means no model call at all — or a quota the connector
// stopped a call for is still in force. Either way nothing is said in the
// chat, and the next turn goes on as it would have.
func wsIdleBlocked(d *DB, run *Run) string {
	if run.Origin != originWorkspace {
		return ""
	}
	if o := wsOffCached(); o.Code != "" {
		return idleSkipOff
	}
	if wsQuotaNow(d) != nil {
		return idleSkipQuota
	}
	return ""
}
