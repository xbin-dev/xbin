// ws_coding_agents.go — the per-turn block's "Coding agents" passage
// (D300): which coding agents a tile agent started for the person could run
// on, and the one xbin picks for a start that names none — xbind's
// start-defaults with no tile (docs/protocol/delegation.md), so the model
// knows it before a brief's or start's answer says "It would run on …".
// xbind decides the default; this only tells.
package main

import (
	"context"
	"fmt"
	"strings"
	"sync"
)

// wsHarnessLines is the most coding agents the passage lists.
const wsHarnessLines = 5

// wsHarnessSeen is the passage as last built, per conversation: the block
// is rebuilt for every model call, and xbind is asked again at most every
// wsConnFresh — a failed read too (an older xbind, a refusal) leaves the
// passage out until then, without asking on every step.
var wsHarnessSeen sync.Map // wsHarnessKey → wsHarnessAt

type wsHarnessKey struct {
	ag  *Agent
	run int64
}

type wsHarnessAt struct {
	text string
	at   int64
}

// wsCodingAgents is the passage for s ("" when xbind doesn't say).
func (ag *Agent) wsCodingAgents(ctx context.Context, s *wsSession) string {
	key := wsHarnessKey{ag, s.Run}
	if c, ok := wsHarnessSeen.Load(key); ok && nowMs()-c.(wsHarnessAt).at < wsConnFresh.Milliseconds() {
		return c.(wsHarnessAt).text
	}
	var d wsStartDefaults
	text := ""
	if err := ag.wsWith(ctx, s, func(sid string) (err error) { d, err = wsX.StartDefaults(ctx, sid, ""); return }); err == nil {
		text = wsCodingAgentsOf(d)
	}
	wsHarnessSeen.Store(key, wsHarnessAt{text, nowMs()})
	return text
}

// wsCodingAgentsOf is the passage from xbind's workspace view d: the
// default, then each coding agent the workspace's rules allow and whether
// it is ready. Nothing of a sign-in but that the person has one.
func wsCodingAgentsOf(d wsStartDefaults) string {
	if len(d.Harnesses) == 0 || d.Harness == "" {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Coding agents (for tile agents): a start that names none runs on %s, unless a tile's rules or your person's choice for it differ.\n", d.name(d.Harness))
	for i, h := range d.Harnesses {
		if i == wsHarnessLines {
			break
		}
		fmt.Fprintf(&b, "- %s: %s\n", orStr(h.Name, h.ID), wsHarnessReady(h))
	}
	return b.String()
}

// wsHarnessReady is one coding agent's state in the passage, by xbind's
// word on its sign-in (D230, D268).
func wsHarnessReady(h wsHarness) string {
	switch {
	case h.SignIn == "own":
		return "ready — your person is signed in"
	case h.NoSignIn:
		return "ready — runs on the workspace's model"
	case h.SignInOffered:
		return "ready if your person approves the start with their saved sign-in"
	case h.SignIn == "needed":
		return "needs your person's sign-in"
	}
	return "needs your person's own sign-in (none seen yet)"
}
