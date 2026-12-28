package term

// agentprog.go — xbin Agent in an agent session (D342). Its program is
// xbind's own file (internal/xbinagent finds it: the release's build of the
// workspace agent, a development build, a test's stand-in), bound
// read-only into every agent session's sandbox beside the daemon's bx —
// namespace and VM sandboxes alike: a VM's guest mounts the same binds
// (vm.Apply) — and named, alone, in an xbin session's argv. With isolation
// off the session runs it from where it is on the host. Being xbind's own
// static file, it runs whatever base image the tile's sandbox is pinned to.
//
// It runs on the workspace's LLM connector and nothing else
// (Provider.ConnectorOnly): the connector alone serves it (credentialRule
// forces it, so everything fails closed: llmhook.go), and where the
// connector can't serve the person it is unavailable — XbinWhyNot says why
// in one sentence, for GET /agent/providers and for the start it refuses.

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/sandbox"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// Where the program is inside an agent sandbox: its file beside bx, or —
// while a development build is still to come — the directory that build
// fills, bound before the file is there.
const (
	agentProgramPath = "/opt/xbin/bin/xbin-agent"
	agentProgramDir  = "/opt/xbin/agent"
)

// sessionProgram is how one agent session has xbin Agent's program.
type sessionProgram struct {
	bind    *sandbox.Bind // into its sandbox (nil: none)
	argv    []string      // what an xbin session runs: the program alone (a stand-in's arguments after it)
	pending bool          // a development build is still to come: the spawn waits for it, and the session says so
	why     string        // there is none: why
}

// agentProgram is how a new agent session of prov has the program: every
// agent session gets it bound once it is there; an xbin session also while
// its development build is still to come (it waits for it).
func (m *Manager) agentProgram(prov agent.Provider) sessionProgram {
	w := m.XbinProgram.Where()
	if w.Why != "" || (w.Pending && !prov.HostProgram) {
		return sessionProgram{why: w.Why}
	}
	sp := sessionProgram{pending: w.Pending, argv: append([]string{w.Path}, w.Args...)}
	if !m.Isolate {
		return sp // the host's own file, run where it is
	}
	b := sandbox.Bind{Src: w.Path, Dst: agentProgramPath, RO: true} // bind-ok: xbind's own program (the release's build beside xbind, its development build under .xbin/build, a test's stand-in)
	if w.Pending {
		b = sandbox.Bind{Src: filepath.Dir(w.Path), Dst: agentProgramDir, RO: true} // bind-ok: the directory under .xbin/build a development build fills, xbind's own
		sp.argv[0] = agentProgramDir + "/" + filepath.Base(w.Path)
	} else {
		sp.argv[0] = agentProgramPath
	}
	sp.bind = &b
	return sp
}

// binds is what the session's sandbox gains, and allow the paths its read
// guard must never block.
func (sp sessionProgram) binds() []sandbox.Bind {
	if sp.bind == nil {
		return nil
	}
	return []sandbox.Bind{*sp.bind}
}

func (sp sessionProgram) allow() []string {
	if sp.bind == nil {
		return nil
	}
	return []string{sp.bind.Dst}
}

// noWorkflowsEnv tells xbin Agent that its person switched workflows off
// (the agent template's tile_mode.go reads it).
const noWorkflowsEnv = "XBIN_AGENT_WORKFLOWS=off"

// programEnv is what an xbin session's environment says of its person's
// switches, beside the provider's own; nothing for any other agent.
func (m *Manager) programEnv(o openOpts, prov agent.Provider) []string {
	if !prov.HostProgram {
		return nil
	}
	if m.XbinWorkflows != nil && !m.XbinWorkflows(o.userID) {
		return []string{noWorkflowsEnv}
	}
	var env []string
	if m.XbinWorkflowTokens != nil {
		warn, most := m.XbinWorkflowTokens(o.userID)
		if warn > 0 {
			env = append(env, fmt.Sprintf("XBIN_AGENT_WORKFLOW_WARN_TOKENS=%d", warn))
		}
		if most > 0 {
			env = append(env, fmt.Sprintf("XBIN_AGENT_WORKFLOW_MAX_TOKENS=%d", most))
		}
	}
	return env
}

// argvFor is what a session of prov runs: the catalog's argv and what its
// sandbox's reach adds — or, for xbin Agent (HostProgram), its program.
func (sp sessionProgram) argvFor(prov agent.Provider, reach []string) []string {
	if !prov.HostProgram || len(sp.argv) == 0 {
		return append(slices.Clip(prov.Argv), reach...)
	}
	return append(slices.Clone(sp.argv), reach...)
}

// xbinBuilding is the line a session says while it waits for a
// development build of the program.
const xbinBuilding = "Building xbin Agent for this development xbind, once: the first build takes a few minutes. The session starts when it is ready."

// waitProgram is the spawn's wait for the program of an xbin session:
// nothing for another, at once for one that is there, a development build
// (said in the session) for one that is to come — until the session is
// ended (ctx: its start's, which kill ends), and then not a moment longer:
// the build goes on for the sessions still waiting.
func (s *Session) waitProgram(ctx context.Context, m *Manager, prov agent.Provider, sp sessionProgram) error {
	if !prov.HostProgram {
		return nil
	}
	if sp.why != "" {
		return errors.New(prov.Name + " isn't available: " + sp.why)
	}
	if sp.pending {
		s.logEvent(m, agent.New(EvNotice, noticeData{Text: xbinBuilding}))
	}
	if _, err := m.XbinProgram.Wait(ctx); err != nil {
		if ctx.Err() != nil { // the session was ended while it waited (kill: errEndedAtStart)
			return context.Cause(ctx)
		}
		return errors.New(prov.Name + " can't start: " + err.Error())
	}
	return nil
}

// errEndedAtStart is the start's error of a session ended while its start
// waited for xbin Agent's program (waitProgram).
var errEndedAtStart = errors.New("the session was ended before its coding agent started")

// ConnectorOnlyWhyNot is why a session of prov — a coding agent that runs
// on the workspace's LLM connector alone (Provider.ConnectorOnly: xbin
// Agent) — of userID ("" the root token) can't start on tile ("" no tile:
// the workspace's view); "" when it can, and for any other provider: its
// program can't be had here, or the connector can't serve the person —
// none set up, switched off for coding agents, no model the person may use
// there (the connector's own rules, as they are judged for the other
// coding agents). One sentence, with what an admin does about it.
// others: the tiles beside tile, for a session on several.
func (m *Manager) ConnectorOnlyWhyNot(userID, tile string, prov agent.Provider, others ...string) string {
	if !prov.ConnectorOnly {
		return ""
	}
	if prov.HostProgram {
		if w := m.XbinProgram.Where(); w.Why != "" {
			return prov.Name + " isn't available: " + w.Why + "."
		}
	}
	const none = " runs on the workspace's language models, and none is connected: an admin connects one in the admin console (workspace, then LLM) or with bx llm upstream add."
	if m.LLM == nil {
		return prov.Name + none
	}
	offer, ok := m.llmOffer(context.Background(), openOpts{userID: userID, tile: tile, others: tileSet{others: others}.fresh()}, tile, kindLaunch)
	switch {
	case !ok: // the connector is not ready: no upstream, or its settings say it is off
		return prov.Name + none
	case !offer.Agents:
		return prov.Name + " runs on the workspace's language models, and the LLM connector is switched off for coding agents: an admin switches it on with bx llm sessions agents=on."
	case llmWhyNot(prov, offer) != "":
		return prov.Name + " has no model to run on, as the workspace's LLM connector offers none you may use here: an admin sets one for coding agents with bx llm default set <model> --role harness."
	}
	return ""
}

// connectorOnlyGate refuses the start of a session of a provider that runs
// on the connector alone (Provider.ConnectorOnly) that the connector can't
// serve — its own choice of a sign-in it has none of, the provider
// unavailable to the person here, a session without network on an xbind
// with no door to the connector — before anything is made. 0, nil: it may
// start.
func (m *Manager) connectorOnlyGate(o openOpts, tile string, prov agent.Provider, choice string) (int, error) {
	if !prov.ConnectorOnly {
		return 0, nil
	}
	if choice == sdkacp.UseOwn {
		return 409, errors.New(prov.Name + " has no sign-in of its own: it runs on the workspace's LLM connector (leave llm out, or say connector)")
	}
	if why := m.ConnectorOnlyWhyNot(o.userID, tile, prov, otherNames(o.others)...); why != "" {
		return 409, errors.New(why)
	}
	if why := m.llmNoKey(o); why != "" {
		return 409, errors.New(prov.Name + " runs on the workspace's LLM connector, and " + why + ": start it with another network")
	}
	return 0, nil
}
