// ws_idle.go — a workspace agent's sessions are compacted after six idle
// hours (D317; idle_compact.go, docs/workspace-agent.md): the threshold, what
// keeps the call from being made, and the page's signal that its person
// opened a session.
//
// The threshold is the person's own — `idleCompact` of GET/PUT /ws/prefs,
// this backend's per-person settings ("" the default, "off", or a duration)
// — else the config's idleCompactAfter, else six hours. The signal is the
// page's PUT /ws/prefs {lastSession}: it is sent when its person opens or
// picks a session (ws/store.js select), and only they can send it
// (wsCaller) — never a state read, never xbind's.
package main

import "time"

// wsIdleAfter is a workspace agent's threshold: its person's, else the
// config's (set), else wsIdleDefault.
func wsIdleAfter(d *DB, cfg time.Duration, set bool) time.Duration {
	if own, ownSet, err := parseIdleAfter(wsPrefs(d).IdleCompact); err == nil && ownSet {
		return own
	}
	if set {
		return cfg
	}
	return wsIdleDefault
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
