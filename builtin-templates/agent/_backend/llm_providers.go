// llm_providers.go — where the agent's model calls go (D111): the providers
// bound to its `llm` interface slot (multi, service "openai": llm-gw, or any
// tile that speaks the OpenAI API), or — while nothing is bound — the
// apps/llm-gw an instance made before the slot was granted by name.
//
// A model reference is either a bare model id ("gpt-5", "fake/fake-chat" —
// every config written before the slot, and the only form while one provider
// is bound) or "<provider>|<model id>" when a model is picked from one of
// several. A bare id goes to the first provider that lists it, else the first
// provider; requests always carry the bare id.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
	"github.com/xbin-dev/xbin/sdk/llm"
)

// llmProvider is one place models are served from.
type llmProvider struct {
	Path   string // the provider component ("apps/llm-gw"; "apps/llm-gw#inst" for an instance)
	URL    string // its OpenAI-compatible base, no trailing slash
	Legacy bool   // the unbound fallback: apps/llm-gw by name
	// Personal: a person's own provider, bound into their partition only
	// (iface_personal.go: offered in their own conversations only).
	Personal bool
}

const legacyGateway = "apps/llm-gw"

// llmClient reaches the providers (through the xbin gateway); tests point it
// at plain HTTP servers.
var llmClient = xbin.Client

// llmProviders reads the `llm` slot's bindings from the runner-injected env
// (docs/overview/11-interfaces.md; rebinding restarts the backend). Nothing
// bound ⇒ the legacy gateway, which works where the old grant still stands.
func llmProviders() []llmProvider {
	if tileMode() { // a tile's coding agent: the workspace's LLM connector alone (tile_llm.go)
		return tileProviders()
	}
	var eps []struct {
		Provider string `json:"provider"`
		Instance string `json:"instance"`
		URL      string `json:"url"`
		Personal bool   `json:"personal"`
	}
	if raw := os.Getenv("XBIN_IFACE_LLM"); raw != "" {
		_ = json.Unmarshal([]byte(raw), &eps)
	}
	out := make([]llmProvider, 0, len(eps))
	for _, e := range eps {
		if e.URL == "" {
			continue
		}
		name := e.Provider
		if e.Instance != "" {
			name += "#" + e.Instance
		}
		out = append(out, llmProvider{Path: name, URL: strings.TrimRight(e.URL, "/"), Personal: e.Personal})
	}
	if len(out) == 0 {
		out = append(out, llmProvider{Path: legacyGateway, URL: "http://xbin/api/" + legacyGateway, Legacy: true})
	}
	return out
}

// splitModelRef takes "<provider>|<id>" apart ("" provider for a bare id).
func splitModelRef(ref string) (provider, id string) {
	if p, m, ok := strings.Cut(ref, "|"); ok {
		return p, m
	}
	return "", ref
}

// modelRef names a model on a provider: bare while it is the only one.
func modelRef(provider, id string, many bool) string {
	if !many || provider == "" {
		return id
	}
	return provider + "|" + id
}

// resolveModel finds where a model reference is served and the id to ask
// for. A provider that is no longer bound falls back to the first one, with
// the same id — a config outliving a rebinding keeps working when it can.
func resolveModel(ctx context.Context, ref string) (llmProvider, string) {
	provs := llmProvidersIn(ctx)
	want, id := splitModelRef(ref)
	if want != "" {
		for _, p := range provs {
			if p.Path == want {
				return p, id
			}
		}
		return provs[0], id
	}
	if len(provs) > 1 && id != "" {
		for _, m := range modelCatalog(ctx).Models {
			if m.ID == id {
				for _, p := range provs {
					if p.Path == m.Provider {
						return p, id
					}
				}
			}
		}
	}
	return provs[0], id
}

// catalogModel is one model a provider lists (GET /v1/models), with the
// reference the agent stores for it.
type catalogModel struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	Ref      string `json:"ref"`
	OwnedBy  string `json:"owned_by,omitempty"`
	AliasOf  string `json:"alias_of,omitempty"`
	// ContextWindow is the model's input limit in tokens when its provider
	// says (0: unknown). It sizes the compaction budget (D133).
	ContextWindow int `json:"contextWindow,omitempty"`
	// WindowFrom is where the LLM connector has that window from (D332):
	// "upstream" (the provider's own list) or "admin" (set in the connector,
	// over the provider's) — "" when the list doesn't say (another provider,
	// or an xbind before it).
	WindowFrom string `json:"contextWindowFrom,omitempty"`
	// Described false: the connector lists the model by name alone because
	// its upstream's own list hasn't been read yet (no answer, a timeout, a
	// 5xx or 429, and never an answer before) — its window isn't known yet,
	// which is not "its provider doesn't say" (D332). nil: described.
	Described *bool `json:"described,omitempty"`
	// Private is the provider's mark that the model keeps prompts inside the
	// organisation (nil: its list doesn't say).
	Private *bool `json:"private,omitempty"`
	// Effort is what its provider's list says of its reasoning (the LLM
	// connector's record, D249; nil: nothing) — the composer's effort chip
	// and whether a turn sends a level (llm_effort.go).
	Effort *effortRec `json:"effort,omitempty"`
}

// UnmarshalJSON reads a model object as llm.Model does — member by member:
// the list is the provider's, and a member of an unexpected type costs only
// that member, never the whole list. The context size is read wherever a
// provider puts it (llm.Model.ContextWindow) — and from our own member,
// when GET /models output is read back. llm-gw passes the upstream's model
// objects through untouched.
func (m *catalogModel) UnmarshalJSON(b []byte) error {
	var w llm.Model
	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}
	m.ID, m.OwnedBy, m.AliasOf, m.ContextWindow = w.ID, w.OwnedBy, w.AliasOf, w.ContextWindow()
	m.Provider, m.Ref, m.WindowFrom, m.Described = "", "", "", nil
	_ = json.Unmarshal(w.Extra["provider"], &m.Provider)
	_ = json.Unmarshal(w.Extra["ref"], &m.Ref)
	_ = json.Unmarshal(w.Extra["contextWindowFrom"], &m.WindowFrom)
	if raw, ok := w.Extra["described"]; ok {
		var b bool
		if json.Unmarshal(raw, &b) == nil {
			m.Described = &b
		}
	}
	m.Effort = parseEffort(w.Extra["effort"])
	m.Private = nil
	if raw, ok := w.Extra["private"]; ok {
		var b bool
		if json.Unmarshal(raw, &b) == nil {
			m.Private = &b
		}
	}
	return nil
}

// contextWindow is a model reference's context size as its provider lists it
// (an alias: its target's), 0 when unknown (modelWindow says which unknown).
func contextWindow(ctx context.Context, ref string) int {
	return modelWindow(ctx, ref).Tokens
}

// windowFact is what the agent knows of a model's context window (D332):
// its size and where that is from.
type windowFact struct {
	Tokens int    `json:"tokens,omitempty"`
	From   string `json:"from"` // windowListed, windowAdmin, windowAssumed or windowUnknown
}

// Where a model's window is from.
const (
	windowListed  = "listed"  // its provider's model list says it
	windowAdmin   = "admin"   // an admin set it in the LLM connector (over what the provider says)
	windowAssumed = "assumed" // its provider answered and doesn't list one (or has no list for us): a budget is assumed
	windowUnknown = "unknown" // not learned yet: the list it would be on couldn't be read
)

// known: the fact says whether there is a window — learned, or known unsaid.
func (f windowFact) known() bool { return f.From != windowUnknown }

// windowsSeen is each model reference's window as a provider's list last
// said it in this process: a list that can't be read a moment later, or one
// that names the model alone (the connector's, while its upstream's own
// list fails), doesn't unlearn it.
var windowsSeen sync.Map // ref → windowFact

// modelWindow is a model reference's context window and where it is from:
// learned from its provider's list (now, or earlier in this process), or
// known to be unsaid — the provider answered, and lists the model without
// one, doesn't list it, or has no list to read. windowUnknown: not learned
// yet — the list it would be on couldn't be read just now (no answer, a
// timeout, a 5xx or 429, or the read was cut off), or the LLM connector
// lists the model but couldn't read its upstream's own list yet
// (described: false, upstreams_not_read; D332) — which says nothing of the
// model. Read from the cached catalog.
func modelWindow(ctx context.Context, ref string) windowFact {
	return remembered(ref, windowIn(modelCatalog(ctx), ref))
}

// remembered is f, what a catalog says of ref's window, with what this
// process learned of it before (windowsSeen).
func remembered(ref string, f windowFact) windowFact {
	if f.Tokens > 0 {
		windowsSeen.Store(ref, f)
		return f
	}
	if v, ok := windowsSeen.Load(ref); ok {
		return v.(windowFact)
	}
	return f
}

// windowIn is ref's window in c and where it is from: the model found, or
// not found where every provider it could be on answered for it.
func windowIn(c *catalog, ref string) windowFact {
	prov, id := splitModelRef(ref)
	find := func(id string) *catalogModel {
		for i := range c.Models {
			m := &c.Models[i]
			if (m.ID == id || m.Ref == id) && (prov == "" || m.Provider == prov) {
				return m
			}
		}
		return nil
	}
	// pending: the list that would name id couldn't be read — a provider's own (transient), or, behind the
	// connector, the list of the upstream id is under (upstreams_not_read)
	pending := func(id string) bool {
		up, _, _ := strings.Cut(id, "/")
		for _, p := range c.Providers {
			if prov != "" && p.Path != prov {
				continue
			}
			if p.transient || slices.Contains(p.notRead, up) {
				return true
			}
		}
		return false
	}
	m := find(id)
	if m == nil {
		// llm-gw takes "<backend>/<model>" but lists bare ids when it has one backend
		if i := strings.LastIndex(id, "/"); i >= 0 {
			m = find(id[i+1:])
		}
	}
	if m == nil {
		if pending(id) {
			return windowFact{From: windowUnknown} // it may be on the list that couldn't be read
		}
		return windowFact{From: windowAssumed}
	}
	if m.ContextWindow == 0 && m.AliasOf != "" {
		if t := find(m.AliasOf); t != nil {
			m = t
		} else if m.Described == nil && pending(m.AliasOf) {
			return windowFact{From: windowUnknown}
		}
	}
	switch {
	case m.ContextWindow > 0 && m.WindowFrom == "admin":
		return windowFact{Tokens: m.ContextWindow, From: windowAdmin}
	case m.ContextWindow > 0:
		return windowFact{Tokens: m.ContextWindow, From: windowListed}
	case m.Described != nil && !*m.Described:
		return windowFact{From: windowUnknown}
	}
	return windowFact{From: windowAssumed}
}

// catalogProvider is one provider's answer: its models, or why none.
type catalogProvider struct {
	Path   string `json:"path"`
	OK     bool   `json:"ok"`
	Legacy bool   `json:"legacy,omitempty"`
	Error  string `json:"error,omitempty"`
	// transient: its list couldn't be read just now (no answer, a timeout,
	// a 5xx or 429, the read cut off) — what it lists isn't known yet. An
	// Error without it is the provider's own answer (403, 404: no list for
	// us).
	transient bool
	// notRead: the LLM connector's upstreams whose own lists it hasn't read
	// yet (its upstreams_not_read, D332) — a model under one that isn't
	// listed isn't known yet.
	notRead []string
}

type catalog struct {
	Models    []catalogModel
	Providers []catalogProvider
	at        time.Time
	ttl       time.Duration // 0: catalogTTL
}

var (
	catalogMu    sync.Mutex
	catalogCache *catalog
	catalogTTL   = 60 * time.Second
	// catalogErrTTL is how long a catalog with a list that couldn't be read
	// is kept: long enough that a burst of reads doesn't ask a provider that
	// is down once each, short enough that the next step asks again.
	catalogErrTTL = 5 * time.Second
)

// fresh: c may still be answered from the cache.
func (c *catalog) fresh() bool {
	ttl := c.ttl
	if ttl == 0 {
		ttl = catalogTTL
	}
	return time.Since(c.at) < ttl
}

// modelCatalog is the model list a call in ctx may use (iface_personal.go:
// a person's own providers only in their own conversations).
func modelCatalog(ctx context.Context) *catalog { return catalogIn(ctx, fullCatalog(ctx)) }

// fullCatalog merges every provider's model list, cached briefly (a picker
// and bare-id routing both read it). Providers are asked in parallel; one
// that fails is reported, not fatal.
func fullCatalog(ctx context.Context) *catalog {
	catalogMu.Lock()
	if c := catalogCache; c != nil && (c.fresh() || seenOnly(ctx)) {
		catalogMu.Unlock()
		return c
	}
	catalogMu.Unlock()
	if seenOnly(ctx) { // nothing read yet, and nobody is asked now (undo_compact.go)
		c := &catalog{}
		for _, p := range llmProviders() {
			c.Providers = append(c.Providers, catalogProvider{Path: p.Path, transient: true})
		}
		return c
	}
	return fetchCatalog(ctx)
}

// fetchCatalog asks every provider now. A list that couldn't be read is
// kept only catalogErrTTL; and what a read whose context ended got (a page
// that went away while its request asked: the model picker, the scope
// panel) is not kept at all — it says nothing of the providers, and kept
// for a minute it made every model's window unknown to every conversation's
// budget meanwhile.
func fetchCatalog(ctx context.Context) *catalog {
	provs := llmProviders()
	many := len(provs) > 1
	type answer struct {
		models []catalogModel
		prov   catalogProvider
	}
	answers := make([]answer, len(provs))
	var wg sync.WaitGroup
	for i, p := range provs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a := answer{prov: catalogProvider{Path: p.Path, Legacy: p.Legacy}}
			ids, notRead, err := listModels(ctx, p)
			if err != nil {
				a.prov.Error, a.prov.transient = err.Error(), listTransient(ctx, err)
			} else {
				a.prov.OK, a.prov.notRead = true, notRead
				for _, m := range ids {
					m.Provider, m.Ref = p.Path, modelRef(p.Path, m.ID, many)
					a.models = append(a.models, m)
				}
			}
			answers[i] = a
		}()
	}
	wg.Wait()
	c := &catalog{at: time.Now()}
	for _, a := range answers {
		c.Models = append(c.Models, a.models...)
		c.Providers = append(c.Providers, a.prov)
		if a.prov.transient {
			c.ttl = catalogErrTTL
		}
	}
	if ctx.Err() != nil {
		return c
	}
	catalogMu.Lock()
	catalogCache = c
	catalogMu.Unlock()
	return c
}

// listTransient: a provider's list failed in a way that says nothing of
// what it lists — no answer, a timeout, the read cut off, a 5xx or 429 —
// rather than its own answer (an HTTP refusal, a body that is no list).
func listTransient(ctx context.Context, err error) bool {
	if ctx.Err() != nil {
		return true
	}
	var he *httpStatusError
	if errors.As(err, &he) {
		return he.code >= 500 || he.code == http.StatusTooManyRequests
	}
	var se *json.SyntaxError
	var te *json.UnmarshalTypeError
	return !errors.As(err, &se) && !errors.As(err, &te)
}

// dropCatalog forgets the cached catalog and the windows learned from it
// (a name's target moved): the next read asks again.
func dropCatalog() {
	catalogMu.Lock()
	catalogCache = nil
	catalogMu.Unlock()
	windowsSeen.Clear()
}

// listModels is one provider's GET /v1/models, and — the LLM connector's —
// the upstreams whose own lists it couldn't read yet (upstreams_not_read).
func listModels(ctx context.Context, p llmProvider) ([]catalogModel, []string, error) {
	if ms, ok := tileEnvModels(); ok { // a tile's coding agent: the list xbind gave, with no request (tile_llm.go)
		if tileEnvComplete(ms) {
			return ms, nil, nil
		}
		conn, notRead, err := fetchModels(ctx, p) // a window it left out: the connector's list says (tileFillWindows)
		return tileFillWindows(ms, conn, err), notRead, nil
	}
	return fetchModels(ctx, p)
}

// fetchModels is a provider's GET /v1/models.
func fetchModels(ctx context.Context, p llmProvider) ([]catalogModel, []string, error) {
	ctx, cancel := context.WithTimeout(ctx, modelLookupTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.URL+llm.PathModels, nil)
	if err != nil {
		return nil, nil, err
	}
	resp, err := llmClient().Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, &httpStatusError{code: resp.StatusCode}
	}
	var out struct {
		Data    []catalogModel  `json:"data"`
		NotRead json.RawMessage `json:"upstreams_not_read"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, nil, err
	}
	var notRead []string
	_ = json.Unmarshal(out.NotRead, &notRead) // the connector's (D332); anything else costs only this member
	sort.SliceStable(out.Data, func(i, j int) bool { return out.Data[i].ID < out.Data[j].ID })
	return out.Data, notRead, nil
}

type httpStatusError struct{ code int }

func (e *httpStatusError) Error() string {
	switch e.code {
	case http.StatusForbidden, http.StatusUnauthorized:
		return "not allowed — bind the agent's llm interface to this provider"
	case http.StatusNotFound:
		return "not found — is the provider installed and bound?"
	}
	return "HTTP " + http.StatusText(e.code)
}
