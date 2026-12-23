// coord_tools.go — a coordinator's tools, by profile (coord_profile.go):
// each profile registers its tools at init, and only under the names on
// its allowlist. They are offered at depth 0 only, to a run its profile
// says is one of its coordinators (no new toolset: the way cfg.Channel
// gates attach_to_reply), and dispatched from runTool beside the thread
// tools — or, for a tool that waits as a subagent does (research), from
// execTools. Every call resolves the coordinator again (the profile's
// Resolve, then the lane), so a handler never sees a run that isn't a live
// coordinator of its profile: a tool called by anything else answers the
// refusal of the profile that owns it.
package main

import (
	"context"
	"encoding/json"
	"fmt"
)

// coordTool is one tool of a profile: Run for a tool that answers at once,
// Engine for one that needs the turn (it settles its own result; scope is
// what the profile's Resolve answered). Write: it starts or steers work,
// so approval mode asks the person first.
type coordTool struct {
	Spec   toolSpec
	Write  bool
	Run    func(ctx context.Context, ag *Agent, c coordCall) (string, error)
	Engine func(e *Engine, ctx context.Context, ts *turnState, tc toolCall, scope any)
}

// coordCall is one call of a coordinator's tool: the run and its config as
// stored, what its profile resolved it to (Scope), and the arguments.
type coordCall struct {
	Run   *Run
	Cfg   Config
	Scope any
	Args  map[string]any
}

// The tools of every profile, by name: coordToolNames run through runTool,
// coordEngineTools through execTools, coordWrites change something
// (sideEffect). A name two profiles share is one kind of tool in both.
//
// coordShadows are a profile's tools under the name of a core toolset's
// tool (toolsetOf: the workspace agent's file_write, file_edit and
// file_read, D379, beside the template's own, files.go): runTool runs the
// profile's for a coordinator of a profile that has it and the core one for
// every other conversation — the toolset's owners never meet the profile's.
// Such a tool answers at once and changes nothing outside its conversation
// (no Engine, no Write), and a profile whose class has that toolset can't
// register it: one conversation would be offered both.
var (
	coordToolNames   = map[string]bool{}
	coordEngineTools = map[string]bool{}
	coordWrites      = map[string]bool{}
	coordToolOwners  = map[string][]*coordProfile{}
	coordShadows     = map[string]bool{}
)

// register adds tools to p, in the order they are offered. Refused: a
// name that isn't on p's allowlist, one p has already, a tool with no
// handler or with both, and a name another profile registered as another
// kind of tool (a write there and a read here; run by the engine there and
// by runTool here) — what a name means to approval mode and to the loop
// doesn't depend on who calls it.
func (p *coordProfile) register(tools ...coordTool) error {
	for _, t := range tools {
		name := t.Spec.Function.Name
		switch {
		case name == "":
			return fmt.Errorf("coordinator profile %s: a tool needs a name", p.ID)
		case !hasStr(p.Allow, name):
			return fmt.Errorf("coordinator profile %s: %s is not on its allowlist", p.ID, name)
		case p.tools[name] != nil:
			return fmt.Errorf("coordinator profile %s: %s is registered twice", p.ID, name)
		case (t.Run == nil) == (t.Engine == nil):
			return fmt.Errorf("coordinator profile %s: %s needs one handler (Run or Engine)", p.ID, name)
		}
		if len(coordToolOwners[name]) > 0 && (coordWrites[name] != t.Write || coordEngineTools[name] != (t.Engine != nil)) {
			return fmt.Errorf("coordinator profile %s: %s is another kind of tool in profile %s", p.ID, name, coordToolOwners[name][0].ID)
		}
		ts := toolsetOf(name)
		if ts != "" {
			if t.Engine != nil || t.Write {
				return fmt.Errorf("coordinator profile %s: %s is a core tool's name, which only a tool that answers at once and changes nothing outside its conversation may take", p.ID, name)
			}
			if cls, ok := p.classOf(); !ok || cls.has(ts) {
				return fmt.Errorf("coordinator profile %s: %s is a tool of the %s toolset, which its class has (or its class is unknown)", p.ID, name, ts)
			}
		}
		tool := t
		p.tools[name] = &tool
		p.order = append(p.order, name)
		coordToolOwners[name] = append(coordToolOwners[name], p)
		switch {
		case ts != "":
			coordShadows[name] = true
		case t.Engine != nil:
			coordEngineTools[name] = true
		default:
			coordToolNames[name] = true
		}
		if t.Write {
			coordWrites[name] = true
		}
	}
	return nil
}

// classOf is p's class as built in (before any edit a manager made), for
// register's check of a core tool's name.
func (p *coordProfile) classOf() (agentClass, bool) {
	for _, c := range append(builtinClasses(), wsClass()) {
		if c.ID == p.Class {
			return c, true
		}
	}
	return agentClass{}, false
}

// coordShadowOf is the profile tool run calls by a core tool's name, when
// run is a coordinator (depth 0) of a profile that has it (nil: the core
// tool is run's).
func coordShadowOf(d *DB, run *Run, name string) *coordTool {
	if !coordShadows[name] || run == nil || run.Depth != 0 || coordOriginOf(run) == nil {
		return nil
	}
	if p := coordProfileOf(d, run); p != nil {
		return p.tools[name]
	}
	return nil
}

// mustRegister is register at init: a tool off the allowlist is a build
// that doesn't start.
func (p *coordProfile) mustRegister(tools ...coordTool) {
	if err := p.register(tools...); err != nil {
		panic(err)
	}
}

// specs are p's tools as offered, in their order.
func (p *coordProfile) specs() []toolSpec {
	out := make([]toolSpec, 0, len(p.order))
	for _, name := range p.order {
		out = append(out, p.tools[name].Spec)
	}
	return out
}

// coordToolsFor is what runToolSpecs adds for run: its profile's tools for
// a coordinator at depth 0, none otherwise.
func coordToolsFor(cfg Config, run *Run) []toolSpec {
	if run == nil || run.Depth != 0 || coordOriginOf(run) == nil {
		return nil
	}
	ag := projAg()
	if ag == nil || !ag.db.features {
		return nil
	}
	p := coordProfileOf(ag.db, run)
	if p == nil {
		return nil
	}
	var out []toolSpec
	for _, s := range p.specs() {
		if !cfg.denied(s.Function.Name) {
			out = append(out, s)
		}
	}
	return out
}

// coordSpecsFor is specs as run's profile words them (its Specs hook), for
// a coordinator at depth 0: a tool may be reworded or dropped, never added
// — a name that wasn't in specs is left out.
func coordSpecsFor(cfg Config, run *Run, specs []toolSpec) []toolSpec {
	if run == nil || run.Depth != 0 || coordOriginOf(run) == nil {
		return specs
	}
	ag := projAg()
	if ag == nil || !ag.db.features {
		return specs
	}
	p := coordProfileOf(ag.db, run)
	if p == nil || p.Specs == nil {
		return specs
	}
	had := map[string]bool{}
	for _, s := range specs {
		had[s.Function.Name] = true
	}
	out := specs[:0:0]
	for _, s := range p.Specs(cfg, run, specs) {
		if had[s.Function.Name] {
			out = append(out, s)
		}
	}
	return out
}

// coordToolOf is the tool name for run and the profile that answers for
// it: run's own when it has the tool; else the profile that owns the name
// — whose Resolve refuses a run that is none of its coordinators, in its
// own words. nil: no profile has that tool.
func coordToolOf(d *DB, run *Run, name string) (*coordProfile, *coordTool) {
	if p := coordProfileOf(d, run); p != nil && p.tools[name] != nil {
		return p, p.tools[name]
	}
	if owners := coordToolOwners[name]; len(owners) > 0 {
		return owners[0], owners[0].tools[name]
	}
	return nil, nil
}

// runCoordTool runs one of a coordinator's tools, after resolving the
// coordinator again.
func (ag *Agent) runCoordTool(ctx context.Context, run *Run, cfg Config, name string, args map[string]any) (string, error) {
	p, tool := coordToolOf(ag.db, run, name)
	if tool == nil || tool.Run == nil {
		return "", fmt.Errorf("unknown tool %q", name)
	}
	scope, err := p.resolve(ag, ag.db, run, cfg)
	if err != nil {
		return "", err
	}
	return tool.Run(ctx, ag, coordCall{Run: run, Cfg: cfg, Scope: scope, Args: args})
}

// coordEngineTool runs a coordinator's tool that needs the turn (execTools),
// after resolving the coordinator again; the tool settles its own result.
func (e *Engine) coordEngineTool(ctx context.Context, ts *turnState, tc toolCall) {
	if wsKid(ts.run) { // no coordinator, and never resolved as one: a workspace agent's child (ws_kids.go)
		e.wsKidEngineTool(ctx, ts, tc)
		return
	}
	p, tool := coordToolOf(e.db, ts.run, tc.Function.Name)
	if tool == nil || tool.Engine == nil {
		e.settleResult(ts, tc, fmt.Sprintf("error: unknown tool %q", tc.Function.Name))
		return
	}
	scope, err := p.resolve(e.ag, e.db, ts.run, ts.cfg)
	if err != nil {
		e.settleResult(ts, tc, "error: "+err.Error())
		return
	}
	tool.Engine(e, ctx, ts, tc, scope)
}

// coordArgs decodes a tool call's arguments into v.
func coordArgs(args map[string]any, v any) error {
	b, err := json.Marshal(args)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("the arguments don't fit the tool's parameters: %v", err)
	}
	return nil
}

func coordIntProp(desc string) map[string]any {
	return map[string]any{"type": "integer", "description": desc}
}

func coordIntsProp(desc string, max int) map[string]any {
	return map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "minItems": 1, "maxItems": max, "description": desc}
}
