// ws_role.go — what the workspace agent's model is told of its person's
// role (nx-fix-b B3): whether they are a workspace admin, as xbind's
// GET /delegate/state says (`admin`), and — on a plan's line that deletes
// or switches off a tile — whether they manage that tile (the line's own
// facts: a line on a tile they manage is personal, one on another's tile is
// an admin's, one they may not make is blocked; ws_tools_plan.go).
//
// A real model that didn't know told a manager who is no admin to tick
// "Wipe now" (a workspace admin's alone) and offered to "propose turning it
// back on" (no plan line does that). The base prompt says no line enables
// or wipes a tile; this says, by role, who does and where — in the part of
// the prompt that changes (wsPromptFor), so the stable part stays cached
// and inside its budget.
package main

import "sync/atomic"

// wsRoleSaid is the person's role as xbind last said it (nil: not yet, or
// an xbind before `admin`).
var wsRoleSaid atomic.Pointer[bool]

// wsLearnRole keeps st's role (wsLearnState: every state read).
func wsLearnRole(st wsState) {
	if st.Admin != nil {
		v := *st.Admin
		wsRoleSaid.Store(&v)
	}
}

// wsRoleOfXbin is the person's role, from a state read at most a second
// old (wsOffCached); known false when xbind never said.
func wsRoleOfXbin() (admin, known bool) {
	_ = wsOffCached()
	if p := wsRoleSaid.Load(); p != nil {
		return *p, true
	}
	return false, false
}

// The role's lines, under "# This session".
const (
	wsRoleAdmin = "Your person is a workspace admin. Beyond what a tile's manager does, they wipe a deleted tile at once (admin console, Deleted tiles, Wipe now) and turn any switched-off tile back on (admin console, components, Enable): say where, as their own act — no plan line does either.\n"
	wsRoleUser  = "Your person is no workspace admin, so the admin console isn't theirs: a wipe sooner than the 7 days is a workspace admin's alone (say so; it can't be their act), and so is turning on a tile they don't manage. A tile they manage they restore with Undo on xbin's notice or from their Deleted tiles page (/xbin/deleted), and turn back on from its tile menu (show hidden, Enable). No plan line does any of these.\n"
)

// wsRoleLines is the role, said ("" while xbind hasn't said one).
func wsRoleLines() string {
	admin, known := wsRoleOfXbin()
	switch {
	case !known:
		return ""
	case admin:
		return wsRoleAdmin
	}
	return wsRoleUser
}

// wsDangerManages is what a danger line's notes say of its person and its
// tile: theirs to manage, or theirs as a workspace admin.
func wsDangerManages(admin bool) string {
	if admin {
		return "Your person doesn't manage that tile: they act on it as a workspace admin. "
	}
	return "Your person manages that tile: it is their own act. "
}
