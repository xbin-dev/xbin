package boot

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/xbin-dev/xbin/internal/broker"
	"github.com/xbin-dev/xbin/internal/llm"
	"github.com/xbin-dev/xbin/internal/server"
)

// setupLLM starts the LLM connector (D226, internal/llm, docs/llm.md): its
// routes answer "not configured" until an admin adds an upstream or the
// host's file (XBIN_LLM_CONFIG) brings one, so a workspace that never sets
// it up sees nothing new. A host file that can't be read stops the boot:
// xbind doesn't run without the limits its host wrote.
func (st *State) setupLLM(srv *server.Server) error {
	// (agent sessions and terminals reach it through term.Manager.LLM, tile
	// sandboxes through the LLM-only listener serve() opens: llmsessions.go)
	brk, userStore := st.Broker, st.Users
	var grace time.Duration
	if v := st.Cfg.LLMCancelGrace; v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 || d > 10*time.Minute {
			return fmt.Errorf("bad XBIN_LLM_CANCEL_GRACE %q: a duration up to 10m, e.g. 5s", v)
		}
		grace = d
	}
	svc, err := llm.New(llm.Options{
		Grace:    grace,
		Dir:      filepath.Join(st.WS, "data", "llm"),
		HostFile: st.Cfg.LLMConfig,
		// upstream keys an admin sets are sealed under the vault barrier;
		// in the clear only in the plaintext vault mode, like every vault file
		Vault: brk.Barrier(), AllowPlaintext: brk.AllowInsecureVault,
		IsAdmin: brk.IsAdmin, AdminShell: brk.AdminShell,
		Bound: brk.LLMBound, // the binding is the authorization, asked per call
		// a call made for a tile uses only the models its orgs allow (D229);
		// a delegation holder's calls run only under an agent session, on
		// that session's model (delegation.go, D228 C0)
		Policy: func(c llm.Caller, u llm.UpstreamInfo, model string) error {
			if err := holderCallPolicy(srv, brk)(c, u, model); err != nil {
				return err
			}
			return llmCallPolicy(brk)(c, u, model)
		},
		Edge: brk.LLMEdge, // …and a non-primary deployment uses it by the tile's edge policy
		// a person's call for a tile they have a terminal on (the tile
		// window's assistant, D287): attributed to the tile, its orgs'
		// model rules asked by the Policy above, as a session key's are
		PersonTile: brk.LLMPersonTile,
		// an LLM key stands while its person exists, is enabled and can
		// still open the tile it was minted for
		KeyOwner: func(user, component string) bool {
			if userStore == nil {
				return false
			}
			u, ok := userStore.Get(user)
			if !ok || u.Disabled {
				return false
			}
			if component == "" || u.IsAdmin() {
				return true
			}
			acc, ok := userStore.Access(user)
			return ok && acc.CanReadTile(component)
		},
		// the file's workspaceAgent key, put in force again when it changed (D237)
		HostChanged: func() { srv.ApplyHostAgent(); srv.NetPolicyChanged() },
		// a person's orgs, for the orgs' quota overrides: active memberships only
		OrgsOf: func(user string) []string {
			if userStore == nil {
				return nil
			}
			var out []string
			for _, o := range userStore.Orgs() {
				if m, ok := o.Member(user); ok && !m.Suspended {
					out = append(out, o.ID)
				}
			}
			return out
		},
	})
	if err != nil {
		return err
	}
	st.LLM = svc
	svc.Register(srv)
	st.hostAgent(srv, svc)
	if st.Term != nil { // agent sessions and terminals on the connector (llmsessions.go)
		st.Term.LLM = llmSessions{svc}
		st.Term.Credentials = st.agentCredentials
		st.Term.LLMDoor = st.llmSock // a session with no network reaches the connector through it alone
	}
	st.setupAgentTrace(svc) // sessions' model requests kept, sealed, for their people (agenttrace.go, D354)
	// the agents policy's two questions of the connector (D229): can this
	// harness run on it, and what is this model (its upstream, private?)
	brk.AgentConnector, brk.AgentModels = llmSessions{svc}.agentConnector, llmSessions{svc}.agentModel
	brk.LLMOffered = svc.Configured // pickers offer xbin:llm once an upstream exists
	// LLM keys end with what they were minted under: a person signed out
	// everywhere, disabled or deleted; a tile's binding to the connector
	prevOut := brk.OnUserSignedOut
	brk.OnUserSignedOut = func(id string, deleted bool) {
		if prevOut != nil {
			prevOut(id, deleted)
		}
		svc.UserGone(id)
	}
	prevGrant := brk.OnGrantChange // a bind or an unbind fires it
	brk.OnGrantChange = func(comp string) {
		if prevGrant != nil {
			prevGrant(comp)
		}
		svc.BindingChanged(comp)
	}
	// its notices for admins — a quota reached, the setup card, cost quotas
	// that miss unpriced calls (llm/adminalerts.go, alerts.go)
	// — reach an admin's own session and the admin console (AdminAlerts) and
	// the shell an admin drives (AdminShellAlerts); each a single func:
	// chained after the earlier sources, never overwritten
	chain := func(prev func() []broker.Alert) func() []broker.Alert {
		return func() []broker.Alert {
			var out []broker.Alert
			if prev != nil {
				out = prev()
			}
			for _, a := range svc.AdminAlerts() {
				out = append(out, broker.Alert{Level: a.Level, Kind: a.Kind, Message: a.Message, Dismiss: a.Dismiss})
			}
			return out
		}
	}
	brk.AdminAlerts, brk.AdminShellAlerts = chain(brk.AdminAlerts), chain(brk.AdminShellAlerts)
	return nil
}
