package term

// tracehold.go — the words of a past session's trace held by the home rule
// (nx-fix-b B4). An ended xbin Agent session's trace and the analyses its
// person kept of it live in its own database in the home the session ran
// on (tracehist.go), and they are read only there: the trace reader starts
// the sealed program in that session's sandbox, on that home, as a resume
// would. Where a resume is refused because that home can't be had now
// (resumehome.go: the person's home is another one now, or the tile isn't
// only theirs and they haven't trusted its source, so a session there gets
// the tile's fresh home), the read is refused too — the guard is the same,
// and stays (the owner's call: plans and b4-guard.md in the keep folder).
// What changes is what the person reads: not resume words, but what is
// held, why, and what they do to read it again.

import "github.com/xbin-dev/xbin/internal/auth"

// TraceHeld says why p can't read past session meta's trace and kept
// analyses now ("" when the home rule holds nothing back).
func (m *Manager) TraceHeld(p auth.Principal, meta HistoryMeta) string {
	h, ok := m.homeHeldJudge(p)(meta)
	if !ok {
		return ""
	}
	held := "This session's trace and the analyses you kept of it are held, not deleted: " + h.name +
		" keeps them in its own database in the home the session ran on, and xbin reads them only there. "
	transcript := " Its transcript stays readable in Recent sessions."
	if h.moved != "" {
		again := "That home is kept on the host, where no session opens it, so xbin can't read them."
		if h.reverted {
			again = "They open again once encrypting homes is switched on again on this host."
		}
		return held + "It is not your home now: " + h.moved + ". " + again + transcript
	}
	trust := "To read them again, trust its source: in " + h.tile + "'s window, the home chip in the status bar, Trust this tile — then this opens as before."
	if m.Signins != nil && !m.Signins.Policy().Trust.Allowed {
		trust = "Trusting a tile's source is switched off for this workspace: a workspace admin switches it on, then you trust " + h.tile + "'s source (in its window, the home chip in the status bar, Trust this tile) and this opens as before."
	}
	return held + "It ran on your own home, and xbin doesn't open your own home on " + h.tile + " now: " + h.fresh + ". " + trust + transcript
}
