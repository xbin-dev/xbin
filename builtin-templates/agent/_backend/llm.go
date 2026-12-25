// llm.go — the LLM connection: config, model tiers, and the LLM interface the
// engine calls. Like the chat tile, the agent talks to the llm-gw component
// (uses: apps/llm-gw:writer); the upstream API key stays in llm-gw's vault.
package main

import (
	"context"
	"encoding/json"
	"math/rand"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// asString renders a wireMsg content value (string, raw JSON parts, or nil) as
// text for storage/summarization.
func asString(v any) string {
	switch s := v.(type) {
	case string:
		return s
	case json.RawMessage:
		return string(s)
	case nil:
		return ""
	default:
		b, _ := json.Marshal(v)
		return string(b)
	}
}

// ModelTiers is the per-job model set. Any empty tier is resolved at runtime
// from llm-gw's workspace "preferred" model for the mapped use-type (general←
// agent, code←coding, memory←summarizing, vlm←vlm), so a workspace sets its
// models once in llm-gw and every agent inherits them. See API.md.
type ModelTiers struct {
	General string `json:"general,omitempty"` // the main loop
	Code    string `json:"code,omitempty"`    // code-heavy work / code subagents
	Memory  string `json:"memory,omitempty"`  // compaction + memory management
	VLM     string `json:"vlm,omitempty"`     // vision fallback when general lacks it
}

// Config is an agent's knobs — a default lives in settings, and each run
// snapshots one at creation (so changing the default doesn't disturb live runs).
type Config struct {
	Model  string     `json:"model"`  // legacy/general fallback (empty ⇒ llm-gw preferred)
	Models ModelTiers `json:"models"` // per-tier models
	// Pick is the model a person picked for this conversation (the composer's
	// picker, POST /ask {model}, PATCH /runs/{id} {model}): it wins over the
	// tiers for the main loop; compaction and titles keep theirs. A model
	// reference (llm_providers.go): a bare id, or "<provider>|<id>".
	Pick   string `json:"pick,omitempty"`
	System string `json:"system"` // base system prompt
	// TokenBudget is the compaction trigger in prompt tokens. 0 (and 12000,
	// the default every config before D133 stored) = unset: 60% of the
	// model's context window when its provider says, at least 32000
	// (compact.go tokenBudget).
	TokenBudget int `json:"tokenBudget"`
	// IdleCompactAfter compacts a conversation idle this long before it goes
	// on (idle_compact.go, D317): a duration ("6h", "90m", "2d"), "off"; ""
	// = the mode's default — off, a workspace agent's six hours. Read live
	// from the tile's config, like MaxActiveRuns.
	IdleCompactAfter string `json:"idleCompactAfter,omitempty"`
	MaxIters         int    `json:"maxIters"`    // legacy: sizes the default turn step cap (8×)
	ToolTimeout      int    `json:"toolTimeout"` // seconds per tool call (0 ⇒ default)
	// REPL sandbox limits (0 ⇒ defaults). The time budget is per statement and
	// far below ToolTimeout on purpose: a runaway loop should come back as a
	// normal tool error the model can react to, not eat the whole tool slot.
	ReplTimeoutMs int `json:"replTimeoutMs,omitempty"`
	ReplMemMB     int `json:"replMemMB,omitempty"`
	// Workflow limits. MaxDepth/MaxSpawn bound ONE tree and are snapshotted
	// into run_trees when a root is created, so a live workflow keeps the
	// budget it started with. MaxActiveRuns bounds the PROCESS, so it is read
	// live from the global config — a per-run snapshot of it would be
	// meaningless.
	MaxDepth      int `json:"maxDepth,omitempty"`        // delegation depth, root = 0
	MaxSpawn      int `json:"maxSpawn,omitempty"`        // lifetime runs per tree
	MaxSpawnTurn  int `json:"maxSpawnPerTurn,omitempty"` // spawns in a single turn
	MaxActiveRuns int `json:"maxActiveRuns,omitempty"`   // concurrent MODEL CALLS, process-wide
	// MaxActiveRunsPerUser is a person's partition's own gate (llmslots.go
	// gateLimit): at most this many of one person's model calls at once,
	// never above MaxActiveRuns. Like MaxActiveRuns it is read live — at
	// each of the partition's model calls.
	MaxActiveRunsPerUser int `json:"maxActiveRunsPerUser,omitempty"`
	// MaxTurnSteps bounds one turn (model calls between a human message and the
	// agent's answer); 0 ⇒ 8×MaxIters. SubagentTimeout is the default seconds a
	// foreground subagent is waited for before it moves to the background.
	MaxTurnSteps    int `json:"maxTurnSteps,omitempty"`
	SubagentTimeout int `json:"subagentTimeout,omitempty"`
	// A workflow's limits (D411, workflow_tool.go; 0 = default): the agents
	// one may start over its life (200, at most 1000), how many work at once
	// (8, at most 16). In tokens of output and uncached input, spent by all
	// of them together (D418): past WorkflowWarnTokens (3,000,000) a workflow
	// is marked as large and goes on; past MaxWorkflowTokens (0: no limit) it
	// starts no more agents.
	MaxWorkflowAgents   int `json:"maxWorkflowAgents,omitempty"`
	MaxWorkflowParallel int `json:"maxWorkflowParallel,omitempty"`
	WorkflowWarnTokens  int `json:"workflowWarnTokens,omitempty"`
	MaxWorkflowTokens   int `json:"maxWorkflowTokens,omitempty"`
	// Wire picks the model API: "auto" (Responses for gpt-5*/o-series, else
	// Chat Completions), "chat" or "responses". ReasoningEffort is the tile's
	// default effort, copied into each run ("" = the model's default); Effort
	// is the conversation's pick over it (PATCH /runs/{id} {effort}: a ladder
	// word, or "default" for the model's own) — read every turn. Either is
	// sent only to a model that reasons (llm_effort.go, D249).
	Wire            string `json:"wire,omitempty"`
	ReasoningEffort string `json:"reasoningEffort,omitempty"`
	Effort          string `json:"effort,omitempty"`
	Subagents       bool   `json:"subagents"` // expose spawn_subagent
	Approve         bool   `json:"approve"`   // require approval before side-effecting tools
	// Toolset is the run's IMMUTABLE capability lane — the exfiltration
	// firewall: "private" (default; internal reach via xbin_call + mcp:*
	// tools, NO web) or "web" (web_search/web_fetch only, NO internal reach).
	// A run never holds both private data and an egress channel; subagents
	// and agent-created schedules inherit it.
	Toolset string `json:"toolset,omitempty"`
	// Class is the conversation's agent class (D116): which toolsets it has.
	// Fixed per conversation, like Toolset; "" resolves from Toolset.
	Class string `json:"class,omitempty"`
	// Deny names tools this run never gets ("mcp:*" style prefixes end in
	// '*'): hidden from the model and refused if called anyway. Set per run
	// (a channel session's profile, D86) and inherited by its subagents.
	Deny []string    `json:"deny,omitempty"`
	MCP  []MCPServer `json:"mcp"` // legacy static MCP servers (now bound via the mcp interface)
	// Channel marks a run whose answers are posted to a chat (a channel
	// session, a trigger announcing): it gets attach_to_reply.
	Channel bool `json:"channel,omitempty"`
	// Features toggles optional capabilities — a "Features" menu in the tile.
	// Absent or true = on; set a key false to turn it off. Known keys are in
	// featureKeys; unlisted keys default on so older configs get everything.
	Features map[string]bool `json:"features"`

	// Sandbox is the coding sandbox the conversation works in (D115,
	// sandbox_bind.go) — read every turn, so a rebind applies from the next
	// one; nil = none. Attached is every sandbox the conversation has
	// attached (≤ 8, the active one among them): a subagent may be spawned
	// onto one, files copied between them. Subagents inherit both
	// (childConfig); the global defaults never hold either (PUT /config).
	Sandbox  *SandboxBinding  `json:"sandbox,omitempty"`
	Attached []SandboxBinding `json:"attached,omitempty"`
	// HeldInternal: the conversation has had a sandbox holding internal data
	// (sbxInternalLabel) bound, or worked in one — from then on every sandbox
	// it binds or works in is marked too (sandbox_access.go: the mark spreads
	// within a conversation). Kept on the root, never cleared.
	HeldInternal bool `json:"heldInternal,omitempty"`

	// Engine is who answers the run: "" (the agent's own loop) or "harness"
	// (a coding agent over ACP in a sandbox; Harness says which). Fixed for
	// the run's life, like runs.engine; the global defaults never hold
	// either (PUT /config). harness_store.go.
	Engine  string         `json:"engine,omitempty"`
	Harness *HarnessConfig `json:"harness,omitempty"`
	// HarnessIdleMin: a coding agent with no turn is stopped after this many
	// minutes (nil = 15; 0 = never). MaxHarness: coding agents running at
	// once per conversation tree (0 = 3). Tile-wide, from the global config.
	HarnessIdleMin *int `json:"harnessIdleMin,omitempty"`
	MaxHarness     int  `json:"maxHarness,omitempty"`

	// Project: the run is a project's task or its coordinator (API-projects.md
	// §Projects; projects_types.go) — set when the run is made, never
	// changed, inherited by its subagents. A run of a project has origin
	// "project"; the global defaults never hold one (PUT /config).
	Project *ProjectRef `json:"project,omitempty"`

	// CodeRead: the run is a project coordinator's research subagent — it
	// reads the project's code through this binding and nothing else
	// (projects_coord_research.go). Set when it is made, never changed; the
	// global defaults never hold one (PUT /config).
	CodeRead *CodeReadBinding `json:"codeRead,omitempty"`

	// Analysis: the run is an analysis's (D356) — the analyst reading one
	// trajectory through this binding and nothing else (trace_analyst.go).
	// Set when it is made, never changed; the global defaults never hold one.
	Analysis *AnalysisBinding `json:"analysis,omitempty"`

	// Fork: the run is a fork (D410) — whose conversation it starts with, and
	// whose prompt it is rendered with (fork.go). Set when it is made, never
	// changed, never inherited; the global defaults never hold one.
	Fork *forkOrigin `json:"fork,omitempty"`

	// Answer: the JSON schema the run's answer must fit (D411,
	// answer_schema.go). Set when it is made, never inherited.
	Answer json.RawMessage `json:"answer,omitempty"`

	// noHarness: no coding agent may start in this turn's run — the global
	// instance's, a hosted conversation's (harness_partition.go):
	// subagent_spawn offers none. Set per turn (runToolSpecs), never stored.
	noHarness bool
}

// featureKeys are the toggleable capabilities shown in the tile's Features menu.
var featureKeys = []string{"recall", "skills", "streaming", "vision", "parallelTools", "watcher", "files", "repl", "workflow", "titles", "threads", "judge", "docs", "forks", "scripts"}

// toolset is the capability lane, from the run's class (classes.go): "web"
// when it reaches outside and has no internal reach, else "private". Since
// D116 Config.Toolset stores the lane the class had when the run started:
// what the class is held to, and what older tiles read.
func (c Config) toolset() string { return classOf(c).lane() }

// denied reports whether Deny covers the tool name. finish never is: a run
// must always be able to end.
func (c Config) denied(name string) bool {
	if name == "finish" {
		return false
	}
	for _, d := range c.Deny {
		if d == name || (strings.HasSuffix(d, "*") && strings.HasPrefix(name, strings.TrimSuffix(d, "*"))) {
			return true
		}
	}
	return false
}

// normalizeToolset validates a requested capability lane ("web" or private).
func normalizeToolset(s string) string {
	if strings.TrimSpace(strings.ToLower(s)) == "web" {
		return "web"
	}
	return "private"
}

func (c Config) replTimeout() time.Duration {
	if c.ReplTimeoutMs <= 0 {
		return 5 * time.Second
	}
	if c.ReplTimeoutMs > 60000 {
		return 60 * time.Second
	}
	return time.Duration(c.ReplTimeoutMs) * time.Millisecond
}

// Workflow defaults. The tree budget, not the depth, is the real backstop:
// depth is the cheap guard, maxSpawn is what stops a spawn→finish→spawn loop
// running forever (it counts lifetime creations, not live children).
const (
	defaultMaxDepth      = 3
	defaultMaxSpawn      = 32
	defaultMaxSpawnTurn  = 8
	defaultMaxActiveRuns = 8
	// a person's partition: 5 of its subagents' calls at a time (the gate
	// keeps a slot for a new chat), and room beside it for someone else's
	defaultMaxActiveRunsPerUser = 6
)

func clampCfg(v, def, max int) int {
	if v <= 0 {
		return def
	}
	if v > max {
		return max
	}
	return v
}

func (c Config) maxDepth() int      { return clampCfg(c.MaxDepth, defaultMaxDepth, 8) }
func (c Config) maxSpawn() int      { return clampCfg(c.MaxSpawn, defaultMaxSpawn, 500) }
func (c Config) maxSpawnTurn() int  { return clampCfg(c.MaxSpawnTurn, defaultMaxSpawnTurn, 32) }
func (c Config) maxActiveRuns() int { return clampCfg(c.MaxActiveRuns, defaultMaxActiveRuns, 32) }
func (c Config) maxActiveRunsPerUser() int {
	return clampCfg(c.MaxActiveRunsPerUser, defaultMaxActiveRunsPerUser, 32)
}
func (c Config) maxTurnSteps() int {
	if c.MaxTurnSteps > 0 {
		return clampCfg(c.MaxTurnSteps, 96, 500)
	}
	return clampCfg(8*c.MaxIters, 96, 500)
}
func (c Config) subagentTimeout() int { return clampCfg(c.SubagentTimeout, 900, 3600) }

func (c Config) replMemMB() int {
	if c.ReplMemMB <= 0 {
		return 256
	}
	return c.ReplMemMB
}

// feature reports whether an optional capability is enabled (default on).
func (c Config) feature(name string) bool {
	if c.Features == nil {
		return true
	}
	v, ok := c.Features[name]
	return !ok || v
}

func defaultConfig() Config {
	return Config{
		Model:       "", // resolved from llm-gw preferred (use-type "agent")
		System:      "You are a helpful autonomous agent running inside xbin. Work toward the user's goal using the available tools. Use memory_set to remember durable facts. Call finish when the goal is done, ask_user when you need input, and yield when you should wait before continuing.",
		TokenBudget: 0, // from the model's context window (compact.go)
		MaxIters:    12,
		ToolTimeout: 120,
		Subagents:   true,
		Approve:     false,
		MCP:         nil,
	}
}

func parseConfig(raw string) Config {
	c := defaultConfig()
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &c)
	}
	if c.TokenBudget < 0 {
		c.TokenBudget = 0
	}
	if c.MaxIters <= 0 {
		c.MaxIters = 12
	}
	if c.ToolTimeout <= 0 {
		c.ToolTimeout = 120
	}
	return c
}

// --- OpenAI-compatible wire types ---------------------------------------
//
// The engine's own: a message, a tool call, a tool and a usage block as the
// transcript stores them and every tool builds them, written to the chat
// wire as they are. What an answer looks like on either wire — a chunk, a
// body, an event, a provider's usage block — is sdk/llm's (llm_chat.go,
// llm_responses.go).

type wireMsg struct {
	Role string `json:"role"`
	// Content is usually a string, but a multimodal user message carries the
	// OpenAI content-parts array (text + image_url); contentValue keeps a stored
	// JSON-array string as raw JSON so it marshals as an array, not a quoted
	// string (API.md).
	Content    any        `json:"content,omitempty"`
	Name       string     `json:"name,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	ToolCalls  []toolCall `json:"tool_calls,omitempty"`
	// Replay is an assistant message's stored meta (reasoning it produced).
	// Never marshalled as-is: each wire decides whether to send it back — only
	// to the same wire and model that produced it.
	Replay *msgMeta `json:"-"`
	// trace is what the trace knows of the message (trace_recipe.go): the
	// kind and source of its text, its sections; never sent.
	trace *msgTrace
}

// contentValue returns the wire value for stored USER message content: plain
// text, or — only for content that verifiably is a multimodal parts array
// (what the vision path stores) — the raw JSON. A bare '[' prefix sniff is
// wrong twice over: tool results legitimately start with '[' (recall's
// "[#1 user] …" made the whole request unmarshalable), and a tool result that
// IS valid JSON would silently ship as parts.
func contentValue(s string) any {
	t := strings.TrimSpace(s)
	if !strings.HasPrefix(t, "[") || !json.Valid([]byte(t)) {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
	}
	if json.Unmarshal([]byte(t), &parts) != nil || len(parts) == 0 {
		return s
	}
	for _, p := range parts {
		if p.Type != "text" && p.Type != "image_url" {
			return s
		}
	}
	return json.RawMessage(t)
}

// visionModelFor picks the main-loop model: the general tier, but the vlm tier
// when a message carries image content and the general model isn't vision-
// capable. Gated by the "vision" feature. Explicitly setting the vlm tier
// overrides the name heuristic.
func visionModelFor(ctx context.Context, cfg Config, msgs []wireMsg) string {
	general := modelFor(ctx, cfg, "general")
	if !cfg.feature("vision") || modelHasVision(general) || !hasVisionContent(msgs) {
		return general
	}
	return modelFor(ctx, cfg, "vlm")
}

func hasVisionContent(msgs []wireMsg) bool {
	for _, m := range msgs {
		if raw, ok := m.Content.(json.RawMessage); ok && strings.Contains(string(raw), `"image_url"`) {
			return true
		}
	}
	return false
}

// modelHasVision is a name heuristic — the OpenAI-compatible models list doesn't
// expose capability. When it guesses wrong, set the vlm tier explicitly.
// A tile session's connector says it itself (tileTakesImages).
func modelHasVision(model string) bool {
	if tileTakesImages(model) {
		return true
	}
	m := strings.ToLower(model)
	for _, s := range []string{"4o", "4.1", "4.5", "vision", "gpt-5", "claude-3", "claude-4", "sonnet", "opus", "gemini", "llama-3.2", "llama-4", "pixtral", "-vl"} {
		if strings.Contains(m, s) {
			return true
		}
	}
	return false
}

type toolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"` // "function"
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"` // JSON string
	} `json:"function"`
}

type toolSpec struct {
	Type     string  `json:"type"` // "function"
	Function funcDef `json:"function"`
}

type funcDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"` // JSON Schema
}

type usageBlock struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
	// ReasoningTokens is the part of CompletionTokens spent thinking, when the
	// provider reports it (0 otherwise).
	ReasoningTokens int `json:"reasoning_tokens,omitempty"`
}

// modelLookupTimeout bounds model resolution. It runs after the run is already
// marked running and before any chat request, so a hang there is the exact
// shape of "thinking forever with no LLM activity". A var so tests can shorten
// it.
var modelLookupTimeout = 10 * time.Second

// --- model tier resolution (API.md) --------------------------

var (
	prefMu    sync.Mutex
	prefCache = map[string]prefEntry{}
)

type prefEntry struct {
	model string
	at    time.Time
}

// preferredModel asks the bound providers for the workspace's preferred model
// for a use-type (agent/coding/summarizing/vlm/…) — llm-gw answers
// GET /preferred; a provider without it just has no preference. Cached briefly
// so it's not a round-trip per step; with several providers the answer names
// the one that gave it.
func preferredModel(ctx context.Context, use string) string {
	prefMu.Lock()
	if e, ok := prefCache[use]; ok && time.Since(e.at) < 60*time.Second {
		m := e.model
		prefMu.Unlock()
		return m
	}
	prefMu.Unlock()
	// Bounded independently of the drive context: xbin.Client() has no Timeout,
	// so on the 10-minute drive ctx a gateway that accepts the connection and
	// then goes quiet parks the drive at status=running with no chat request
	// ever made — which is indistinguishable from a hung agent.
	ctx, cancel := context.WithTimeout(ctx, modelLookupTimeout)
	defer cancel()
	provs := llmProvidersIn(context.Background()) // the tile's providers: a person's own never set the default
	model := ""
	for _, p := range provs {
		if m := askPreferred(ctx, p, use); m != "" {
			model = modelRef(p.Path, m, len(provs) > 1)
			break
		}
	}
	prefMu.Lock()
	prefCache[use] = prefEntry{model: model, at: time.Now()}
	prefMu.Unlock()
	return model
}

// askPreferred is one provider's GET /preferred?use= ("" when it has none).
func askPreferred(ctx context.Context, p llmProvider, use string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.URL+"/preferred?use="+url.QueryEscape(use), nil)
	if err != nil {
		return ""
	}
	resp, err := llmClient().Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var out struct {
		Model string `json:"model"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return out.Model
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// modelFor resolves the model for a tier: explicit config → the general model →
// llm-gw's preferred model for the mapped use-type → a safe default so a fresh
// workspace still runs.
func modelFor(ctx context.Context, cfg Config, tier string) string {
	var explicit, use string
	switch tier {
	case "code":
		explicit, use = firstNonEmpty(cfg.Models.Code, cfg.Models.General, cfg.Model), "coding"
	case "memory":
		explicit, use = firstNonEmpty(cfg.Models.Memory, cfg.Models.General, cfg.Model), "summarizing"
	case "vlm":
		explicit, use = cfg.Models.VLM, "vlm"
	default: // general
		// a person's pick, else the class's model (D116), else the tiers
		explicit, use = firstNonEmpty(cfg.Pick, classOf(cfg).Model, cfg.Models.General, cfg.Model), "agent"
	}
	if explicit != "" {
		return explicit
	}
	if m := preferredModel(ctx, use); m != "" {
		return m
	}
	// No preferred model for this use-type: fall back to ANY model a bound
	// provider serves before the hardcoded last resort, which 404s on a
	// gateway that doesn't carry it.
	if cfg.Model == "" {
		if m := fallbackModel(modelCatalog(ctx).Models, tier); m != "" {
			return m
		}
	}
	return firstNonEmpty(cfg.Model, "gpt-4o-mini")
}

// notChat are names of models a conversation can't use: embeddings, images,
// audio, moderation, reranking, and the legacy completions-only models an
// OpenAI-style list sorts first (babbage-002, davinci-002).
var notChat = []string{"embed", "dall-e", "image", "whisper", "tts", "audio", "speech", "transcribe", "realtime",
	"moderation", "rerank", "babbage", "davinci", "sora", "veo", "imagen"}

// fallbackModel is the first model of models a conversation can use — for
// the vlm tier one that sees images if any does — else the first of all
// ("" for none). The catalog is sorted by id, so without the filter an
// OpenAI gateway would hand a run babbage-002 or an embedding model.
func fallbackModel(models []catalogModel, tier string) string {
	chat := func(id string) bool {
		id = strings.ToLower(id)
		for _, s := range notChat {
			if strings.Contains(id, s) {
				return false
			}
		}
		return true
	}
	var first string
	for _, m := range models {
		if !chat(m.ID) {
			continue
		}
		if tier != "vlm" || modelHasVision(m.ID) {
			return m.Ref
		}
		if first == "" {
			first = m.Ref
		}
	}
	if first == "" && len(models) > 0 {
		first = models[0].Ref
	}
	return first
}

// --- the LLM call -------------------------------------------------------
//
// The engine talks to a model through the LLM interface below; gatewayLLM
// (llm_gateway.go) implements it over llm-gw with two wires — Chat Completions
// (llm_chat.go) and OpenAI's Responses API (llm_responses.go), the only way to
// get GPT-5/o-series reasoning summaries. Tests swap in a scripted fake.

// LLM is one model call. onEvent (may be nil) receives live progress; the
// returned reply is the whole message. Implementations retry transient
// failures only before anything was streamed, and honour ctx at every read.
type LLM interface {
	Chat(ctx context.Context, req LLMRequest, onEvent func(LLMEvent)) (LLMReply, error)
}

// LLMRequest is what the engine asks for. Wire is "auto" | "chat" |
// "responses"; Replay lets a wire re-send the opaque reasoning it produced on
// earlier turns (kept per assistant message in messages.meta).
type LLMRequest struct {
	// Run and Purpose ("turn" | "compact") identify the caller; the wires
	// ignore them (logs and tests use them).
	Run             int64
	Purpose         string
	Model           string
	Msgs            []wireMsg
	Tools           []toolSpec
	Stream          bool
	Wire            string
	ReasoningEffort string // "" = provider default; a word of the ladder (llm_effort.go)
	// Reasons is what the model's record says (reasonsYes/No; 0: nothing
	// does — the effort goes as before). NoReplay: no reasoning goes back on
	// this call (the record says never).
	Reasons  int8
	NoReplay bool
	// PlainOff: the plain reasoning (reasoning_content, reasoning, a <think>
	// block) not sent back on this call — "*" none of it (the call made
	// again after a refusal), or the one field the provider's refusal named,
	// remembered for the run (llm_effort.go). Opaque blocks
	// (reasoning_details, encrypted items) still go. Reenable: the run's
	// PlainOff may be lifted once, when a call without it is refused too.
	PlainOff string
	Reenable bool
	// ReplayMemo is the run's memory of refusals, by Via (Engine.replayOf):
	// the LLM sets PlainOff and Reenable from the entry of the Via the call
	// goes to — only the model that refused is affected.
	ReplayMemo map[string]replayState `json:"-"`
	// Expect: the model (the LLM connector's name) whose reasoning the call
	// sends back — set by the LLM; the connector refuses the call when the
	// model's name now leads to another (llm_gateway.go send).
	Expect string
	// Via names where the call goes: the provider and the model as served
	// (an alias's target) — set by the LLM; reasoning goes back only to the
	// Via that produced it.
	Via string
	// ToolSrc is where each of Tools came from (its recipe part's source,
	// trace_recipe.go); Trace, the capture of the call (trace_capture.go):
	// nil when nothing records it. Neither changes what is sent.
	ToolSrc []*traceProv `json:"-"`
	Trace   *traceReq    `json:"-"`
}

// LLMEvent is live progress from a streaming call. Text-like events carry the
// ACCUMULATED text, so a consumer that drops one loses nothing.
type LLMEvent struct {
	Kind  string // "text" | "thinking" | "tool"
	Text  string // text/thinking: accumulated so far
	Index int    // tool: position in the tool_calls list
	ID    string // tool: call id, once known
	Name  string // tool: function name, once known
	Args  string // tool: accumulated (partial) JSON arguments
}

// LLMReply is a finished call. Reasoning is the human-readable thinking (a
// summary on the Responses wire); ReasoningRaw is whatever the wire needs to
// replay it next turn (chat: reasoning_details; responses: reasoning items with
// encrypted_content), tagged with the wire and model that produced it.
type LLMReply struct {
	Msg          wireMsg
	Reasoning    string
	ReasoningRaw json.RawMessage
	ReasoningMs  int64
	Usage        usageBlock
	Finish       string
	Wire         string // the wire actually used
	Model        string
	// ReplayField is where a chat answer's plain reasoning came:
	// reasoning_content, reasoning, or "think" (a leading <think> block;
	// ThinkEdge then keeps the whitespace around it) — where it goes back.
	ReplayField string    `json:",omitempty"`
	ThinkEdge   thinkEdge `json:",omitzero"`
	// Via: as LLMRequest.Via. Effort: what the connector said it sent
	// (X-XBin-LLM-Effort). ReplayRefused: the field of plain reasoning the
	// provider refused, by name, the call made without it then working —
	// what the run remembers. ReplayBack: the run's PlainOff was lifted (a
	// call without it was refused, and the call with it worked).
	Via           string `json:",omitempty"`
	Served        string `json:",omitempty"` // the model that answered, as the connector named it (X-XBin-LLM-Model)
	Effort        string `json:",omitempty"`
	ReplayRefused string `json:",omitempty"`
	ReplayBack    bool   `json:",omitempty"`
	// HeldMs, HeldTries: how long xbin's LLM connector held the call for a
	// rate limit (or a slot) before it answered, and how many times it asked
	// the provider (X-XBin-LLM-Held, D333); 0 when it wasn't held.
	HeldMs    int64 `json:",omitempty"`
	HeldTries int   `json:",omitempty"`
	// ResponseID is the provider's id for the answer; CachedTokens the
	// prompt tokens it read from its cache, when it said (CachedKnown).
	// Kept for the trace (D354) and the llm_call step; never in a golden.
	ResponseID   string `json:"-"`
	CachedTokens int    `json:"-"`
	CachedKnown  bool   `json:"-"`
	// trace is the capture of the call that answered (trace_capture.go).
	trace *traceCall
}

// thinkEdge is the whitespace a leading <think> block came with: before it,
// and between it and the answer.
type thinkEdge struct {
	Lead string `json:"lead,omitempty"`
	Gap  string `json:"gap,omitempty"`
}

// msgMeta is the additive messages.meta column: per assistant message, what the
// transcript's flat OpenAI shape has no field for.
type msgMeta struct {
	Reasoning    string          `json:"reasoning,omitempty"`
	ReasoningRaw json.RawMessage `json:"reasoningRaw,omitempty"`
	ReasoningMs  int64           `json:"reasoningMs,omitempty"`
	Wire         string          `json:"wire,omitempty"`
	Model        string          `json:"model,omitempty"`
	Usage        *usageBlock     `json:"usage,omitempty"`
	Finish       string          `json:"finish,omitempty"`
	// Where its plain reasoning goes back, and through what (D249,
	// LLMReply): reasoning_content | reasoning | think, the provider and model
	// that produced it. Reasoning is the text.
	ReplayField string     `json:"replayField,omitempty"`
	ThinkEdge   *thinkEdge `json:"thinkEdge,omitempty"`
	Via         string     `json:"via,omitempty"`
	// On user messages (D83): who sent it, and what delivered it when it
	// wasn't a person typing (a schedule, a channel, a trigger). The model
	// never sees these fields; the transcript text carries what it needs.
	Sender   string `json:"sender,omitempty"`
	Origin   string `json:"origin,omitempty"`
	OriginID int64  `json:"originId,omitempty"`
	Label    string `json:"label,omitempty"`
	// Context, on a person's message in a workspace agent's session: the
	// tile or screen they attached to it (ws_context.go). The model reads it
	// as a labelled line before their words; the page draws it as a chip.
	Context *msgAbout `json:"context,omitempty"`
	// Instead, on a person's message in a workspace agent's session: what
	// waited for them that the message took the place of, and what came of
	// each (ws_instead.go, D335). The model reads it as xbin's line before
	// their words.
	Instead []wsInstead `json:"instead,omitempty"`
	// Stopped, on a person's message to a tile's coding agent: xbin's line
	// that the turn before it was stopped by them (tile_session.go). The
	// model reads it before their words; the transcript never shows it.
	Stopped string `json:"stopped,omitempty"`
	// Harness, on a coding agent's rows: the call (a tool row) or the
	// subagent call its text belongs to (an assistant row) — harness_view.go.
	Harness *harnessMeta `json:"harness,omitempty"`
	// Key, on an answer: the id it streamed under before its row existed
	// (its draft's msgId, draft.go) — tile mode's ACP messageId, and what
	// the trace names it by there (trace_steps.go traceMsgID).
	Key string `json:"key,omitempty"`
	// Images, on a tool's row: the pictures it showed the model, each the
	// version of the session file it was (files_shown.go).
	Images []shownImage `json:"images,omitempty"`
}

const llmRetries = 3

func retryableLLM(code int) bool {
	switch code {
	case http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadGateway,
		http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// llmBackoff waits before a retry (exp + jitter, capped); false if ctx canceled.
func llmBackoff(ctx context.Context, attempt int) bool {
	base := 500 * time.Millisecond * time.Duration(int64(1)<<(attempt-1))
	d := base + time.Duration(rand.Int63n(int64(base/2)+1))
	if d > 20*time.Second {
		d = 20 * time.Second
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// estimateTokens is a tokenizer-free rough estimate (~4 chars/token). Good
// enough for a context budget; swap in a real tokenizer per instance if needed.
func estimateTokens(s string) int {
	if s == "" {
		return 0
	}
	return (len(s) + 3) / 4
}
