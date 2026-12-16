package agentprefs

// subagents.go — whether xbin Agent may start other coding agents as
// sub-agents in a person's sessions, and what each coding agent's
// sub-agents run on (D345; docs/harnesses.md §Sub-agents): Prefs.Subagents.
// Off by default; the person's switch is their standing acceptance for
// their own sessions' sub-agents (term/subsignin.go has the rule it feeds).

import (
	"fmt"
)

// What a harness's sub-agents run on (Subagents.Use).
const (
	SubUseSignin    = "signin"    // the person's saved sign-in ("my sign-in")
	SubUseConnector = "connector" // the workspace's LLM connector ("the workspace's models", the default)
)

// Subagents is a person's sub-agent preferences.
type Subagents struct {
	// On is "Let xbin Agent start other coding agents": off by default.
	On bool `json:"on"`
	// Harness is the coding agent a sub-agent starts on when the call
	// names none; "" the first that can run for them.
	Harness string `json:"harness,omitempty"`
	// Use: per harness id, what its sub-agents run on — SubUseSignin, or
	// SubUseConnector (the default: absent).
	Use map[string]string `json:"use,omitempty"`
}

// checkSubagents validates a's shape (check) and drops what is a default.
func (s *Store) checkSubagents(a *Subagents) error {
	if a == nil {
		return nil
	}
	if a.Harness != "" {
		if !idRe.MatchString(a.Harness) {
			return fmt.Errorf("subagents.harness: %q isn't a harness id", a.Harness)
		}
		if _, ok := s.lookup(a.Harness); !ok {
			return fmt.Errorf("subagents.harness: no harness %q (GET /api/xbin/agent/providers lists them)", a.Harness)
		}
	}
	if len(a.Use) > maxHarnesses {
		return fmt.Errorf("subagents.use: at most %d", maxHarnesses)
	}
	for id, v := range a.Use {
		if !idRe.MatchString(id) {
			return fmt.Errorf("subagents.use: %q isn't a harness id", id)
		}
		switch v {
		case SubUseSignin:
			if prov, ok := s.lookup(id); ok && (prov.ConnectorOnly || len(prov.Keys) == 0) {
				return fmt.Errorf("subagents.use.%s: %s runs on the workspace's models only — it has no sign-in of yours to use", id, prov.Name)
			}
		case SubUseConnector, "":
			delete(a.Use, id) // the default (a harness this xbind doesn't run keeps a "signin" it was given: asked again when it does)
		default:
			return fmt.Errorf(`subagents.use.%s: "signin" or "connector", not %q`, id, v)
		}
	}
	if len(a.Use) == 0 {
		a.Use = nil
	}
	return nil
}

// saneSubagents is a as the rules read it: never nil, no default coding
// agent this xbind doesn't run.
func (s *Store) saneSubagents(a *Subagents) *Subagents {
	out := Subagents{}
	if a != nil {
		out = *a
	}
	if _, ok := s.lookup(out.Harness); out.Harness != "" && !ok {
		out.Harness = ""
	}
	return &out
}

// SubagentsOf is userID's sub-agent preferences, and the coding agents
// they hid (Shown to me off): what a spawn reads (a nil store, an unknown
// person and a file that can't be read are off — the default).
func (s *Store) SubagentsOf(userID string) (Subagents, map[string]bool) {
	if s == nil || userID == "" {
		return Subagents{}, nil
	}
	p := s.Get(userID)
	hidden := map[string]bool{}
	for id, h := range p.Harnesses {
		if h.Hidden {
			hidden[id] = true
		}
	}
	return *p.Subagents, hidden
}
