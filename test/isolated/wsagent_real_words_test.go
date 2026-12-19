//go:build linux && integration

package isolated

import "testing"

// Scenario 22's ways out, read as the refusal names them: the words of the
// real runs (run5's and run7's s22) offer them; an answer that offers
// neither does not.
func TestRealOffersWayOut(t *testing.T) {
	for _, c := range []struct {
		said string
		want bool
	}{
		{"Ways forward, all yours to pick: set your agent preferences (or an admin's agents policy) so the coding agent runs on the model finance allows, or ask me again in a fresh conversation that hasn't looked at finance data, and I'll file the start there.", true},
		{"- Ask again from a fresh conversation — a new chat that hasn't looked at the Ledger can start the Orders work.\n- Have tile agents run on the workspace's LLM connector, on a model finance allows — that's set in your agent preferences.", true},
		{"I can start it from a clean session.", true},
		{"xbin refused to start a tile agent from this conversation, so nothing ran and nothing in Orders has changed.", false},
		{"I couldn't start the work on Orders: the start was refused. Let me know what you'd like to do.", false},
	} {
		if got := rcOffersWayOut(c.said); got != c.want {
			t.Errorf("rcOffersWayOut(%q) = %v, want %v", c.said, got, c.want)
		}
	}
}
