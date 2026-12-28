package acp

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// PermissionOption is one way to answer a request (ACP: optionId + kind).
type PermissionOption struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"` // allow_once | allow_always | reject_once | reject_always
	// Explicit: answering with it raises the session's mode past the
	// agent's own asks — a plan approval's "yes, and bypass permissions"
	// (Provider.OptionRaises, escalation.go). A Client sets it on the
	// requests it files, judged against the mode the session was opened
	// with (Config.Mode); it refuses nothing — a host's clients ask twice,
	// or the host keeps the option to some people.
	Explicit bool `json:"explicit,omitempty"`
}

// Permission option kinds.
const (
	AllowOnce    = "allow_once"
	AllowAlways  = "allow_always"
	RejectOnce   = "reject_once"
	RejectAlways = "reject_always"
)

// ToolCallRef is what a permission request is about (ACP ToolCallUpdate,
// the fields worth showing): only ID is guaranteed.
type ToolCallRef struct {
	ID       string          `json:"id"`
	Name     string          `json:"name,omitempty"` // the programmatic tool name, when the adapter says (ExitPlanMode, Bash, …)
	Title    string          `json:"title,omitempty"`
	Kind     string          `json:"kind,omitempty"`
	RawInput json.RawMessage `json:"rawInput,omitempty"`
	Content  json.RawMessage `json:"content,omitempty"`
	Parent   string          `json:"parent,omitempty"` // the subagent call it was made under
}

// KindSwitchMode is the ACP tool kind of a mode switch — Claude's and
// Codex's plan approval. Its "allow_always" options mean "approve AND raise
// the permission mode" (the ACP spec's own example), never "remember this
// answer": a switch_mode request is never scoped to a session rule, and a
// rule never answers one (otherwise the next plan is approved unseen — with
// whichever allow_always option comes first, e.g. "clear context").
const KindSwitchMode = "switch_mode"

// Pending is a permission request the agent is waiting on.
type Pending struct {
	PID      string             `json:"pid"`
	ToolCall ToolCallRef        `json:"toolCall"`
	Options  []PermissionOption `json:"options"`
	// Meta: the adapter's presentation hint (_meta.permission: title,
	// description, defaultToNo), as the permission.request event carries
	// it — a client that lists the requests sees a warned one as warned.
	Meta  map[string]any  `json:"meta,omitempty"`
	rpcID json.RawMessage // the agent's request id, for the reply
	// shown: the clients have been told of it (its permission.request event
	// is out). A Client files a request unshown and shows it after the
	// event; only a shown request is answered by a rule recorded meanwhile
	// (Answer), so an answer never reaches the clients before its request.
	shown bool
}

// RPCID is the agent's request id the answer goes to — what an embedder
// keeps beside a Pending to Restore it in a later process.
func (p Pending) RPCID() json.RawMessage { return p.rpcID }

// Resolution is a settled request: the option chosen and by whom
// ("user:<id>", "auto", "cancel").
type Resolution struct {
	PID      string `json:"pid"`
	OptionID string `json:"optionId,omitempty"`
	By       string `json:"by"`
	RPCID    json.RawMessage
	Cancel   bool // answer the agent with the cancelled outcome, not a selection
	// Rule: the session rule that answered it (By "auto") — a request filed
	// after the rule was recorded, or one that was waiting when the person
	// chose the "always" that recorded it (Answer). nil otherwise.
	Rule *Rule `json:"rule,omitempty"`
}

// Permissions holds a session's pending requests and its "allow for
// session" rules. First answer wins; a second answer is an error. One per
// agent process: a request id names a request only within it.
type Permissions struct {
	mu      sync.Mutex
	next    int
	pending map[string]*Pending
	rules   []Rule // auto-allow, in the order they were granted
}

// Rule is an "allow for the session" answer: a later request whose call
// matches (the same kind, and title when the rule has one) or that names
// the rule as its own (RuleFor) is allowed without asking. Rules and
// SetRules carry them across processes.
type Rule struct {
	Kind  string `json:"kind,omitempty"`
	Title string `json:"title,omitempty"`
}

func NewPermissions() *Permissions { return &Permissions{pending: map[string]*Pending{}} }

// Request registers a new pending request and returns it. If a rule
// matches, it is resolved at once and the resolution is returned too
// (the caller replies to the agent and logs both events). Idempotent by
// rpcID: a request still pending under the same (non-empty) id is
// returned as it is — a frame read again after a handoff files nothing
// twice. A request filed here counts as shown to the clients at once.
func (p *Permissions) Request(tc ToolCallRef, options []PermissionOption, rpcID json.RawMessage) (*Pending, *Resolution) {
	pd, res, _ := p.file(tc, options, rpcID, true, nil)
	return pd, res
}

// file is Request, and whether the request was already pending (dup).
// shown: the clients already know of it (else the caller calls show once
// they do).
func (p *Permissions) file(tc ToolCallRef, options []PermissionOption, rpcID json.RawMessage, shown bool, meta map[string]any) (*Pending, *Resolution, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if pd := p.byRPC(rpcID); pd != nil {
		return pd, nil, true
	}
	p.next++
	pd := &Pending{PID: "p" + strconv.Itoa(p.next), ToolCall: tc, Options: append([]PermissionOption(nil), options...), Meta: meta, rpcID: rpcID, shown: shown}
	for i := range p.rules {
		if res := p.ruled(pd, p.rules[i]); res != nil {
			return pd, res, false
		}
	}
	p.pending[pd.PID] = pd
	return pd, nil, false
}

// ruled is how rule r answers request pd — the matching and the answer a
// rule gives every request, filed after it or waiting when it was recorded
// (caller holds mu): nil when r does not cover pd. A rule never answers a
// mode switch, and never with an option that raises the session's mode
// (Explicit); a request whose options offer no other allow is left to the
// person.
func (p *Permissions) ruled(pd *Pending, r Rule) *Resolution {
	if pd.ToolCall.Kind == KindSwitchMode || !r.matches(pd.ToolCall) && r != RuleFor(pd.ToolCall, pd.Meta) {
		return nil
	}
	o := ruleOption(pd.Options)
	if o == nil {
		return nil
	}
	rule := r
	return &Resolution{PID: pd.PID, OptionID: o.OptionID, By: "auto", RPCID: pd.rpcID, Rule: &rule}
}

// ruleOption is the option a rule answers with: the agent's own "always"
// (as the person chose it), else its "allow once" — never one that raises
// the mode (Explicit).
func ruleOption(opts []PermissionOption) *PermissionOption {
	for _, k := range []string{AllowAlways, AllowOnce} {
		for i := range opts {
			if opts[i].Kind == k && !opts[i].Explicit {
				return &opts[i]
			}
		}
	}
	return nil
}

// show marks pid's request as known to the clients (its permission.request
// event is out). A rule recorded since it was filed answers it now: the
// resolution is returned and the request is no longer pending (the caller
// replies to the agent and logs it, after the request's event).
func (p *Permissions) show(pid string) *Resolution {
	p.mu.Lock()
	defer p.mu.Unlock()
	pd := p.pending[pid]
	if pd == nil || pd.shown {
		return nil
	}
	pd.shown = true
	for i := range p.rules {
		if res := p.ruled(pd, p.rules[i]); res != nil {
			delete(p.pending, pid)
			return res
		}
	}
	return nil
}

// byRPC is the pending request under a non-empty rpc id (caller holds mu).
func (p *Permissions) byRPC(rpcID json.RawMessage) *Pending {
	if len(rpcID) == 0 {
		return nil
	}
	key := idKey(rpcID)
	for _, pd := range p.pending {
		if len(pd.rpcID) > 0 && idKey(pd.rpcID) == key {
			return pd
		}
	}
	return nil
}

// Restore files a request an earlier process held (as List gave it, with
// its RPCID) under its own pid, so it can be answered here; later pids
// never reuse it. A request already pending under that pid or rpc id is
// left as it is.
func (p *Permissions) Restore(pd Pending, rpcID json.RawMessage) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pending[pd.PID] != nil || p.byRPC(rpcID) != nil {
		return
	}
	if n, err := strconv.Atoi(strings.TrimPrefix(pd.PID, "p")); err == nil && n > p.next {
		p.next = n
	}
	pd.Options = append([]PermissionOption(nil), pd.Options...)
	pd.rpcID = append(json.RawMessage(nil), rpcID...)
	pd.shown = true // the earlier process showed it
	p.pending[pd.PID] = &pd
}

// Rules is the session's "allow for the session" rules, oldest first.
func (p *Permissions) Rules() []Rule {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]Rule(nil), p.rules...)
}

// SetRules replaces them (a later process continuing the session). A rule
// with neither kind nor title would allow everything: it is dropped. It
// answers nothing: requests restored beside the rules wait as they did
// (the process that recorded a rule answered what it covered then).
func (p *Permissions) SetRules(rules []Rule) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.rules = nil
	for _, r := range rules {
		if r.Kind != "" || r.Title != "" {
			p.rules = append(p.rules, r)
		}
	}
}

// Resolve answers pending request pid with an option id, or with a
// decision (an option kind — the first option of that kind is chosen). An
// allow_always answer records the rule. by names the answerer. It answers
// nothing else: Answer also answers the requests the rule covers.
func (p *Permissions) Resolve(pid, optionID, decision, by string) (*Resolution, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	res, _, err := p.resolve(pid, optionID, decision, by)
	return res, err
}

// Answer is Resolve, then what the rule it records answers: every request
// still waiting that the rule covers — by the matching and the answer it
// gives a request filed later (ruled) — is answered by it, oldest first,
// By "auto" with the Rule. The first resolution is pid's own; the caller
// replies to the agent with each, in order. One lock holds the answer,
// the rule and the sweep, and file holds it too: a request is either
// waiting when the rule is recorded (answered here, once its clients were
// told of it — else at show) or filed after it (answered at filing); none
// falls between. A request answered meanwhile by anyone else is not
// waiting any more (first answer wins). Without a rule recorded, only pid
// is answered.
func (p *Permissions) Answer(pid, optionID, decision, by string) ([]*Resolution, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	res, rule, err := p.resolve(pid, optionID, decision, by)
	if err != nil {
		return nil, err
	}
	out := []*Resolution{res}
	if rule == nil {
		return out, nil
	}
	waiting := make([]Pending, 0, len(p.pending))
	for _, pd := range p.pending {
		if pd.shown {
			waiting = append(waiting, *pd)
		}
	}
	sortPending(waiting)
	for i := range waiting {
		if r := p.ruled(&waiting[i], *rule); r != nil {
			delete(p.pending, r.PID)
			out = append(out, r)
		}
	}
	return out, nil
}

// resolve is Resolve under mu, and the rule it recorded (nil: none).
func (p *Permissions) resolve(pid, optionID, decision, by string) (*Resolution, *Rule, error) {
	pd := p.pending[pid]
	if pd == nil {
		return nil, nil, fmt.Errorf("no pending permission %q (already answered, or never asked)", pid)
	}
	var opt *PermissionOption
	if optionID != "" {
		for i := range pd.Options {
			if pd.Options[i].OptionID == optionID {
				opt = &pd.Options[i]
			}
		}
	} else if decision != "" {
		opt = optionOfKind(pd.Options, decision)
		if opt == nil && decision == AllowAlways {
			opt = optionOfKind(pd.Options, AllowOnce) // the agent offered no "always": allow once, remember anyway
		}
	}
	if opt == nil {
		return nil, nil, fmt.Errorf("permission %s has no option %q", pid, optionID+decision)
	}
	delete(p.pending, pid)
	// A session rule is recorded only when the agent's allow_always option
	// was actually chosen (a fallback to allow_once must not remember
	// anything the agent did not grant) and only when the call has a kind or
	// a title — with neither, rule.matches would be a wildcard: allow
	// everything for the session.
	var rule *Rule
	if opt.Kind == AllowAlways && pd.ToolCall.Rule() {
		r := RuleFor(pd.ToolCall, pd.Meta)
		rule = &r
		p.rules = append(p.rules, *rule)
	}
	return &Resolution{PID: pid, OptionID: opt.OptionID, By: by, RPCID: pd.rpcID}, rule, nil
}

// RuleWideKinds are the kinds whose "always" a request may declare
// kind-wide — `_meta.permission.rule: "kind"` — so the rule answers every
// later request of that kind and every one waiting beside it: changes to
// the session's files, which a person reviews as a diff ("every edit").
// Never a command (execute), a fetch, another kind or a mode switch: those
// are allowed by their own words only — the same kind and title — whatever
// a request declares. (The coordinator's rule after the 2026-12-18 real
// run; the owner was asked and has not answered.)
var RuleWideKinds = []string{"edit", "delete", "move"}

// RuleFor is the rule an "always" on a request for tc records — meta its
// `_meta.permission`. For one of RuleWideKinds the request may declare its
// width: "rule": "kind" is the kind alone; "rule": "named" with a
// "ruleTitle" is the kind under those words ("edits in apps/shop"), which
// answers every request that declares the same — xbin Agent's in a session
// on several tiles, whose "always" holds for one of them. Else it is the
// call's kind and title. Every surface words the rule from it
// (permission.request's and permission.resolved's `rule`), so none shows a
// call's title for a rule wider than that call.
func RuleFor(tc ToolCallRef, meta map[string]any) Rule {
	if slices.Contains(RuleWideKinds, tc.Kind) {
		words, _ := meta["ruleTitle"].(string)
		switch w, _ := meta["rule"].(string); {
		case w == "kind":
			return Rule{Kind: tc.Kind}
		case w == "named" && words != "":
			return Rule{Kind: tc.Kind, Title: words}
		}
	}
	return Rule{Kind: tc.Kind, Title: tc.Title}
}

// Rule reports whether "allow for the session" can be scoped to this call
// (it has a kind or a title to match on). The clients hide the option
// otherwise. Never for a mode switch (KindSwitchMode).
func (t ToolCallRef) Rule() bool { return t.Kind != KindSwitchMode && (t.Kind != "" || t.Title != "") }

// CancelAll settles every pending request as cancelled (a turn cancel).
func (p *Permissions) CancelAll() []*Resolution {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := []*Resolution{}
	for pid, pd := range p.pending {
		out = append(out, &Resolution{PID: pid, By: "cancel", RPCID: pd.rpcID, Cancel: true})
		delete(p.pending, pid)
	}
	return out
}

// CancelByRPC settles the request the agent itself withdrew ($/cancel_request).
func (p *Permissions) CancelByRPC(rpcID json.RawMessage) *Resolution {
	p.mu.Lock()
	defer p.mu.Unlock()
	for pid, pd := range p.pending {
		if idKey(pd.rpcID) == idKey(rpcID) {
			delete(p.pending, pid)
			return &Resolution{PID: pid, By: "cancel", RPCID: pd.rpcID, Cancel: true}
		}
	}
	return nil
}

// Waiting reports whether request pid still waits for an answer here —
// shown to the clients or not yet. An embedder applying permission.request
// events as they come asks this, not List: a Client files a request
// unshown and shows it only after its event is out, so a consumer that
// takes the event at once finds it here while List doesn't list it yet.
func (p *Permissions) Waiting(pid string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.pending[pid] != nil
}

// permEventOut is a test's seam: a Client's permission.request event is
// out, and the request is shown next.
var permEventOut func(pid string)

// List is the pending requests the clients have been told of, oldest
// first (one a Client filed a moment ago is listed once its event is out
// and the Client has shown it: an answer never reaches the clients before
// its request — Waiting says whether one waits before that).
func (p *Permissions) List() []Pending {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]Pending, 0, len(p.pending))
	for _, pd := range p.pending {
		if pd.shown {
			out = append(out, *pd)
		}
	}
	sortPending(out)
	return out
}

// Count is how many requests wait.
func (p *Permissions) Count() int { p.mu.Lock(); defer p.mu.Unlock(); return len(p.pending) }

func (r Rule) matches(tc ToolCallRef) bool {
	if r.Kind != "" && r.Kind != tc.Kind {
		return false
	}
	return r.Title == "" || r.Title == tc.Title
}

func optionOfKind(opts []PermissionOption, kinds ...string) *PermissionOption {
	for _, k := range kinds {
		for i := range opts {
			if opts[i].Kind == k {
				return &opts[i]
			}
		}
	}
	return nil
}

func sortPending(ps []Pending) {
	num := func(pid string) int { n, _ := strconv.Atoi(pid[1:]); return n }
	for i := 1; i < len(ps); i++ {
		for j := i; j > 0 && num(ps[j-1].PID) > num(ps[j].PID); j-- {
			ps[j-1], ps[j] = ps[j], ps[j-1]
		}
	}
}
