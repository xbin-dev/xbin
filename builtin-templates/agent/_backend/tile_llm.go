// tile_llm.go — the model of a tile's coding agent (D342): the workspace's
// LLM connector, at XBIN_LLM_URL with the session's key, behind the
// engine's own LLM interface — the gateway client (llm_gateway.go) with
// its wires, its retries and its holds, pointed at one provider named
// "xbin". Its models come from XBIN_LLM_MODELS when xbind gives them (no
// request at start), else from the connector's GET …/models, whose
// contextWindow sizes the compaction budget. A window that isn't known is
// assumed (tileUnknownBudget) — never "no compaction" as elsewhere — and a
// provider that answers a call with a context overflow gets the
// conversation compacted once and the call again (tileOverflowRetry).
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// tileProviderName is the connector's name as a model reference's
// provider and in the catalog (sdk/acp ConnectorID).
const tileProviderName = acp.ConnectorID

// tileConn is the connector as this process reaches it (tileSetup; nil
// outside tile mode).
type tileConn struct {
	base   string // the OpenAI base without its /v1 (the wires add /v1/…)
	key    string
	def    string               // XBIN_LLM_MODEL
	models []acp.ConnectorModel // XBIN_LLM_MODELS; nil: asked for
	http   *http.Client
}

var tileLLMConn atomic.Pointer[tileConn]

// tileSetup points the process at its connector: the engine's providers
// and model list (llmProviders, listModels: tileProviders,
// tileEnvModels), its HTTP client (llmClient) and the tile class
// (currentClasses: tileClassState). Process-wide: every session of the
// process shares the connector.
func tileSetup(env tileEnv) {
	tileModeOn.Store(true)
	base := strings.TrimSuffix(strings.TrimRight(env.LLMURL, "/"), "/v1")
	c := &tileConn{base: base, key: env.LLMKey, def: env.LLMModel, models: env.LLMModels}
	c.http = &http.Client{Transport: &tileBearer{base: http.DefaultTransport, key: env.LLMKey, prefix: base + "/"}}
	tileLLMConn.Store(c)
	llmClient = func() *http.Client { return c.http }
	dropCatalog()
	tileClassStore.Store(newTileClassState(!env.NetNone))
}

// tileBearer adds the session's key to the requests that go to the
// connector, and to no other.
type tileBearer struct {
	base   http.RoundTripper
	key    string
	prefix string
}

func (t *tileBearer) RoundTrip(r *http.Request) (*http.Response, error) {
	if t.key != "" && strings.HasPrefix(r.URL.String(), t.prefix) {
		r = r.Clone(r.Context())
		r.Header.Set("Authorization", "Bearer "+t.key)
	}
	return t.base.RoundTrip(r)
}

// tileProviders is the engine's one provider in tile mode: the connector.
func tileProviders() []llmProvider {
	c := tileLLMConn.Load()
	if c == nil {
		return nil
	}
	return []llmProvider{{Path: tileProviderName, URL: c.base}}
}

// tileEnvModels is the model list xbind gave in XBIN_LLM_MODELS, as the
// catalog reads one (false: none was given — the list is asked for).
func tileEnvModels() ([]catalogModel, bool) {
	c := tileLLMConn.Load()
	if c == nil || c.models == nil {
		return nil, false
	}
	out := make([]catalogModel, 0, len(c.models))
	for _, m := range c.models {
		out = append(out, catalogModel{ID: m.ID, ContextWindow: m.Context})
	}
	return out, true
}

// tileTakesImages reports whether xbind's list says the model takes images
// (false outside tile mode, and where the list doesn't say).
func tileTakesImages(ref string) bool {
	c := tileLLMConn.Load()
	if c == nil {
		return false
	}
	_, id := splitModelRef(ref)
	for _, m := range c.models {
		if m.Images && m.ID == id {
			return true
		}
	}
	return false
}

// tileFillWindows completes xbind's list where it leaves a model's window
// out (listModels). xbind can't tell an upstream that doesn't say one from
// one whose list it couldn't read in the seconds it waits, so the
// connector's own list — which says which (described: false) — fills
// those models in (asked again as the catalog ages: a session doesn't keep
// an assumed budget for its life on a window the connector learns a minute
// later, D332); while that can't be read, their windows aren't known yet.
// The list stays xbind's: its models, in its order.
func tileFillWindows(env []catalogModel, conn []catalogModel, connErr error) []catalogModel {
	no := false
	out := append([]catalogModel(nil), env...)
	for i := range out {
		if out[i].ContextWindow > 0 {
			continue
		}
		if connErr != nil {
			out[i].Described = &no
			continue
		}
		for _, c := range conn {
			if c.ID == out[i].ID {
				out[i].ContextWindow, out[i].WindowFrom, out[i].Described, out[i].AliasOf = c.ContextWindow, c.WindowFrom, c.Described, c.AliasOf
				break
			}
		}
	}
	return out
}

// tileEnvComplete: every model of xbind's list carries its window.
func tileEnvComplete(ms []catalogModel) bool {
	for _, m := range ms {
		if m.ContextWindow <= 0 {
			return false
		}
	}
	return true
}

// newTileLLM is the engine's model in tile mode: the gateway client over
// the connector.
func newTileLLM() LLM {
	c := tileLLMConn.Load()
	return &gatewayLLM{client: c.http}
}

// tileModel is one model of the session's picker.
type tileModel struct {
	ID, Name string
	Window   int // 0: unknown
}

// tileModels is the connector's models and the default among them: the
// list xbind gave, else the connector's own (GET …/models). An error is
// the sentence a person reads when there is none.
func tileModels(ctx context.Context) ([]tileModel, string, error) {
	c := tileLLMConn.Load()
	if c == nil || c.base == "" {
		return nil, "", errTileNoModel
	}
	var out []tileModel
	if c.models != nil {
		for _, m := range c.models {
			out = append(out, tileModel{ID: m.ID, Name: orStr(m.Name, m.ID), Window: m.Context})
		}
	} else {
		cat := modelCatalog(ctx)
		for _, m := range cat.Models {
			if chatModel(m.ID) {
				out = append(out, tileModel{ID: m.ID, Name: m.ID, Window: m.ContextWindow})
			}
		}
		if len(out) == 0 && c.def == "" { // with a default named, it is the list until the connector's can be read
			for _, p := range cat.Providers {
				if p.Error != "" {
					return nil, "", fmt.Errorf("%w (its list of models couldn't be read: %s)", errTileNoModel, p.Error)
				}
			}
		}
	}
	def := ""
	if c.def != "" {
		def = c.def
		if !tileHasModel(out, def) {
			out = append([]tileModel{{ID: def, Name: def}}, out...)
		}
	}
	if len(out) == 0 {
		return nil, "", errTileNoModel
	}
	return out, orStr(def, out[0].ID), nil
}

func tileHasModel(ms []tileModel, id string) bool {
	for _, m := range ms {
		if m.ID == id {
			return true
		}
	}
	return false
}

// chatModel: a model a conversation can use (not an embedding, image or
// audio model: llm.go notChat).
func chatModel(id string) bool {
	id = strings.ToLower(id)
	for _, s := range notChat {
		if strings.Contains(id, s) {
			return false
		}
	}
	return true
}

// errTileNoModel is session/new's answer where no model is connected.
var errTileNoModel = errors.New("xbin Agent has no model to work with: this workspace's LLM connector isn't set up for this session. " +
	"An admin connects a model provider on /xbin/llm; then start a new session")

// tileUnknownBudget is the compaction budget of a model whose window isn't
// known yet in tile mode (compact.go budget): the assumed one, as for a
// model whose provider lists no window — a tile's conversation is never
// left without compaction.
func tileUnknownBudget(model string, overhead int, win windowFact) budgetFacts {
	b := assumedBudget(overhead)
	return budgetFacts{Budget: b, Window: win, Assumed: true,
		From: fmt.Sprintf("an assumed %d — %s's window isn't known yet (its connector's list couldn't be read), so a safe budget is kept until it is", b, bareModel(model))}
}

// tileWindow is a model's context window as this process already knows
// it (0: unknown) — the usage update's size; it asks nobody (it runs on
// the engine's own goroutine).
func tileWindow(model string) int {
	if v, ok := windowsSeen.Load(model); ok {
		return v.(windowFact).Tokens
	}
	catalogMu.Lock()
	c := catalogCache
	catalogMu.Unlock()
	if c == nil {
		return 0
	}
	return windowIn(c, model).Tokens
}

// overflowMarks are what providers say when a request is larger than the
// model's window.
var overflowMarks = []string{"context_length_exceeded", "context length", "context window", "maximum context", "too many tokens",
	"prompt is too long", "input is too long", "request too large", "reduce the length", "exceeds the context", "model_context_window_exceeded"}

// contextOverflow: a model call failed because its request is larger than
// the model's window.
func contextOverflow(err error) bool {
	var f *llmFailed
	if err == nil || !errors.As(err, &f) || (f.Status != http.StatusBadRequest && f.Status != http.StatusRequestEntityTooLarge) {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, m := range overflowMarks {
		if strings.Contains(msg, m) {
			return true
		}
	}
	return false
}

// tileOverflowRetry is modelStep's word on a failed call in tile mode: a
// context overflow, the first of the turn, compacts the conversation (both
// stages, as a person's request would) and has the call made again
// (true). Anything else, and outside tile mode, the turn fails as it does.
func (e *Engine) tileOverflowRetry(ctx context.Context, ts *turnState, err error) bool {
	if !tileMode() || ts.overflowRetried || ctx.Err() != nil || !contextOverflow(err) {
		return false
	}
	ts.overflowRetried = true
	_ = e.fenced(func(t *DB) error {
		e.emitStep(t, ts.root, t.journal(ts.run.ID, "note", map[string]string{
			"text": "The model's context window was full: compacting the conversation and trying again."}))
		return nil
	})
	e.maybeCompact(ctx, ts, true)
	return ctx.Err() == nil
}

// --- what the catalog knows, for the model picker -------------------------------

var tileModelsMu sync.Mutex

// tilePrefetch reads the model list once (the window before the first
// call; the picker), bounded.
func tilePrefetch(ctx context.Context) ([]tileModel, string, error) {
	tileModelsMu.Lock()
	defer tileModelsMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, modelLookupTimeout+2*time.Second)
	defer cancel()
	return tileModels(ctx)
}
