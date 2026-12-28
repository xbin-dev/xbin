package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/server"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
	sdkllm "github.com/xbin-dev/xbin/sdk/llm"
)

// sessions.go — the connector as coding tools get it (D226,
// docs/llm.md "Coding agents and terminals"): the workspace's switches for
// agent sessions and terminals, what a new session is offered (the models
// and the default one), the session keys, the
// key a bound component asks for a harness it runs in a sandbox (POST
// /llm/keys), and the handler of the LLM-only listener such a sandbox
// reaches.

// Sessions are the workspace's switches for coding tools: one source's say
// (the admin's store or the host's file). A member left out says nothing.
type Sessions struct {
	// Agents: agent sessions are offered the connector (default on). Who
	// then serves a session — the connector or the person's own sign-in —
	// is the agents policy's and the person's to say (the workspace's
	// credentials default, D229), not this switch's.
	Agents *bool `json:"agents,omitempty"`
	// Terminals: tile terminals get XBIN_LLM_URL and XBIN_LLM_KEY (default
	// on).
	Terminals *bool `json:"terminals,omitempty"`
	// OpenAIEnv: terminals also get OPENAI_BASE_URL and OPENAI_API_KEY, the
	// pair most tools read (default off: a tool that reads the key and not
	// the base URL sends the key to OpenAI).
	OpenAIEnv *bool `json:"openaiEnv,omitempty"`
	// Keep: agent sessions' model requests through the connector are kept,
	// sealed, with each session for its person's Diagnose context (default
	// on; D354, capture.go). Off: nothing of any session is kept from then
	// on, whatever people prefer — each person's own switch is their agent
	// preferences' keepRequests.
	Keep *bool `json:"keep,omitempty"`
}

// sessionsInForce are the switches as merged.
type sessionsInForce struct {
	Agents    bool `json:"agents"`
	Terminals bool `json:"terminals"`
	OpenAIEnv bool `json:"openaiEnv"`
	Keep      bool `json:"keep"`
}

// lay puts one source's say over f; lock marks each member it sets (the
// host's).
func (f *sessionsInForce) lay(s Sessions, lock func(path string)) {
	if s.Agents != nil {
		f.Agents = *s.Agents
		lock("sessions.agents")
	}
	if s.Terminals != nil {
		f.Terminals = *s.Terminals
		lock("sessions.terminals")
	}
	if s.OpenAIEnv != nil {
		f.OpenAIEnv = *s.OpenAIEnv
		lock("sessions.openaiEnv")
	}
	if s.Keep != nil {
		f.Keep = *s.Keep
		lock("sessions.keep")
	}
}

// sessionsBody is PUT /llm/config's sessions member.
type sessionsBody struct {
	Agents    *bool `json:"agents"`
	Terminals *bool `json:"terminals"`
	OpenAIEnv *bool `json:"openaiEnv"`
	Keep      *bool `json:"keep"`
}

// apply writes b into next, each member unless hold says the host has it.
func (b *sessionsBody) apply(next *Settings, snap *snapshot, hold func(path string, same bool) bool) {
	if b == nil {
		return
	}
	if b.Agents != nil && !hold("sessions.agents", *b.Agents == snap.sessions.Agents) {
		v := *b.Agents
		next.Sessions.Agents = &v
	}
	if b.Terminals != nil && !hold("sessions.terminals", *b.Terminals == snap.sessions.Terminals) {
		v := *b.Terminals
		next.Sessions.Terminals = &v
	}
	if b.OpenAIEnv != nil && !hold("sessions.openaiEnv", *b.OpenAIEnv == snap.sessions.OpenAIEnv) {
		v := *b.OpenAIEnv
		next.Sessions.OpenAIEnv = &v
	}
	if b.Keep != nil && !hold("sessions.keep", *b.Keep == snap.sessions.Keep) {
		v := *b.Keep
		next.Sessions.Keep = &v
	}
}

// RoleHarness is the role whose model coding harnesses default to
// (xbin/harness; the default model when the role has none).
const RoleHarness = "harness"

// OfferModel is one model a session is offered.
type OfferModel struct {
	ID      string
	Context int  // context window in tokens, when the upstream's list says (0 = unknown)
	Output  int  // most output tokens, likewise
	Images  bool // it takes images, when the list says so
}

// SessionOffer is the connector as a new terminal or agent session of one
// person on one tile would get it.
type SessionOffer struct {
	// Agents: agent sessions are offered the connector; Terminals and
	// OpenAIEnv the terminal switches; Keep: an agent session's model
	// requests are kept for its person (Sessions.Keep).
	Agents    bool
	Terminals bool
	OpenAIEnv bool
	Keep      bool
	// Model is the default model for a coding harness, as
	// "<upstream>/<model>" ("" when the workspace set none and no upstream
	// lists one); Models every model the person may use.
	Model  string
	Models []OfferModel
}

// offerModelsWait bounds how long opening a session waits for the
// upstreams' model lists (cached a minute): a session never hangs on a
// provider's /models.
const offerModelsWait = 4 * time.Second

// Offer answers what a new session of user (OwnerUser for the root token,
// "" for nobody) on component is offered; false while the connector serves
// no call at all (nothing configured, or switched off) — then sessions are
// exactly as without a connector. models false leaves Models out and asks
// no upstream for its list — a terminal's open, a launcher's listing —
// unless the workspace set no default model: then the first listed is it.
func (s *Service) Offer(ctx context.Context, user, component string, models bool, also ...string) (SessionOffer, bool) {
	snap := s.current()
	if ready(snap) != nil {
		return SessionOffer{}, false
	}
	o := SessionOffer{Agents: snap.sessions.Agents, Terminals: snap.sessions.Terminals, OpenAIEnv: snap.sessions.OpenAIEnv, Keep: snap.sessions.Keep}
	c := Caller{User: user, Component: component, Also: also, Via: "key"} // also: the other tiles of a session on several (KeyGrant.Also)
	if u, m, err := snap.resolve(pseudoUpstream + "/" + RoleHarness); err == nil && !s.refusedByPolicy(c, u, m) {
		o.Model = publicName(u, m)
	}
	if !models && o.Model != "" {
		return o, true
	}
	ctx, cancel := context.WithTimeout(ctx, offerModelsWait)
	defer cancel()
	list, _, _ := s.listModels(ctx, snap, c)
	if !sessionModel(o.Model) {
		o.Model = "" // a name no CLI's configuration can carry: not a session's default
	}
	for _, m := range list.Data {
		if strings.HasPrefix(m.ID, pseudoUpstream+"/") {
			continue // xbin/default, xbin/<role>: the defaults under another name
		}
		if !sessionModel(m.ID) {
			continue // an upstream's list is data: an id that isn't a plain model name is not offered to a CLI
		}
		o.Models = append(o.Models, OfferModel{ID: m.ID,
			Context: extraInt(m, memberWindow, "context_length", "context_window", "max_context_length", "max_model_len"), // the connector's own first: an admin's window wins
			Output:  extraInt(m, "max_output_tokens", "max_completion_tokens"),
			Images:  takesImages(m)})
	}
	if o.Model == "" && len(o.Models) > 0 {
		o.Model = o.Models[0].ID
	}
	if !models {
		o.Models = nil
	}
	return o, true
}

// sessionModel reports whether id may be offered to a coding CLI: a model
// name as the settings accept one (validModelName) and one that is safe in
// every CLI's configuration (sdk/acp's ValidConnectorModel: no braces,
// quotes or spaces — opencode substitutes {env:…} and {file:…}). The model
// stays callable by its name; it is only not written into a session's
// configuration.
func sessionModel(id string) bool {
	return validModelName("model", id) == nil && sdkacp.ValidConnectorModel(id)
}

// ResolveModel says what a model id ("<upstream>/<model>", an alias, a
// role's name) is under the configuration in force: its upstream, the
// upstream's own name for it, and whether that upstream is marked private.
// false for an id nothing resolves.
func (s *Service) ResolveModel(id string) (upstream, model string, private, ok bool) {
	u, m, err := s.current().resolve(id)
	if err != nil {
		return "", "", false, false
	}
	return u.Name, m, u.Private, true
}

// takesImages reports whether an upstream's model object says the model
// takes images: input_modalities, at its top or under architecture (the
// OpenRouter shape).
func takesImages(m sdkllm.Model) bool {
	var arch struct {
		In []string `json:"input_modalities"`
	}
	var in []string
	if json.Unmarshal(m.Extra["input_modalities"], &in) != nil {
		in = nil
	}
	if json.Unmarshal(m.Extra["architecture"], &arch) == nil {
		in = append(in, arch.In...)
	}
	return slices.Contains(in, "image")
}

// extraInt is the first of names an upstream's model object carries as a
// positive whole number.
func extraInt(m sdkllm.Model, names ...string) int {
	for _, n := range names {
		var v float64
		if raw, ok := m.Extra[n]; ok && json.Unmarshal(raw, &v) == nil && v >= 1 && v < 1<<40 {
			return int(v)
		}
	}
	return 0
}

// MintKey makes an LLM key for a session or a harness run: metered to user
// (OwnerUser for the root token; "" when nobody acts and component alone is
// metered) and component, dead after ttl (0: MaxKeyTTL) or revoke — which
// the minter calls when the session ends. An error when this Service keeps
// no key store of its own.
func (s *Service) MintKey(g KeyGrant, ttl time.Duration) (token string, grant KeyGrant, revoke func(), err error) {
	if s.llmKeys == nil {
		return "", KeyGrant{}, nil, fmt.Errorf("this LLM connector mints no keys")
	}
	token, grant, err = s.llmKeys.Mint(g, ttl)
	if err != nil {
		return "", KeyGrant{}, nil, err
	}
	id := grant.ID
	return token, grant, func() { s.llmKeys.Revoke(id) }, nil
}

// ---- keys for components (POST /llm/keys) -------------------------------------

// MaxComponentKeyTTL is the longest a key a component asks for lives, and
// its life when the component names none: a day, what a harness run needs.
// A run that goes on longer renews its key (POST /llm/keys/{id}/renew, a day
// from then each time): a key nobody renews is dead within a day of the
// backend that asked for it going away, whatever it forgot to end.
const MaxComponentKeyTTL = 24 * time.Hour

// maxKeyLabel bounds the label and sandbox a component names for its key.
const maxKeyLabel = MaxKeyLabel

// apiMintKey — POST /llm/keys {user?, ttlSec?, label?, sandbox?}: a
// component bound to the connector asks, with its BACKEND's credential, for
// a narrow key for a harness it runs for the person it acts for (the SDK's
// LLMKeyFor). The key is metered exactly as the backend's own calls are: to
// its partition's person — nobody for a backend that serves everyone — and
// to the component. user, when named, must be that person: a component
// never names someone else. The key is minted under the binding and ends
// with it; it names the backend's deployment and is held to the tile's edge
// policy for it on every call; it lives at most MaxComponentKeyTTL unless
// renewed.
func (s *Service) apiMintKey(w http.ResponseWriter, r *http.Request) {
	c, ok := s.keyCaller(w, r)
	if !ok {
		return
	}
	var body struct {
		User    string `json:"user"`
		TTLSec  int64  `json:"ttlSec"`
		Label   string `json:"label"`
		Sandbox string `json:"sandbox"`
	}
	if err := decode(r, &body); err != nil || body.TTLSec < 0 || len(body.Label) > maxKeyLabel || len(body.Sandbox) > maxKeyLabel {
		server.WriteError(w, http.StatusBadRequest, "need {user?, ttlSec?, label?, sandbox?} (label and sandbox at most 200 characters)", docs)
		return
	}
	if c.ReadOnly != "" { // a non-primary deployment under the read clamp: a key would let it call
		server.WriteJSON(w, http.StatusForbidden, map[string]any{"error": c.ReadOnly, "code": "xbin_llm_edge", "docs": docs})
		return
	}
	if body.User != "" && body.User != c.User {
		who := "nobody (it serves everyone: its calls are metered to the tile)"
		if c.User != "" {
			who = c.User
		}
		server.WriteError(w, http.StatusForbidden, "an LLM key is for the person this credential acts for — "+who+" — not "+body.User, docs)
		return
	}
	// Bound: the key stands only while the tile's binding does (keyHolds)
	token, g, _, err := s.MintKey(KeyGrant{User: c.User, Component: c.Component, Label: body.Label, Sandbox: body.Sandbox,
		Deployment: c.Deployment, Bound: true}, componentTTL(body.TTLSec))
	switch {
	case errors.Is(err, ErrTooManyKeys):
		server.WriteJSON(w, http.StatusTooManyRequests, map[string]any{"error": err.Error(), "code": "xbin_llm_keys", "docs": docs})
		return
	case err != nil:
		server.WriteError(w, http.StatusServiceUnavailable, err.Error(), docs)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	server.WriteJSON(w, http.StatusOK, map[string]any{"id": g.ID, "token": token, "user": g.User, "component": g.Component,
		"expires": g.Expires.UTC().Format(time.RFC3339), "url": BaseURL})
}

// componentTTL is a component's key's life for the ttlSec it asked with.
func componentTTL(sec int64) time.Duration {
	if ttl := time.Duration(sec) * time.Second; sec > 0 && ttl < MaxComponentKeyTTL {
		return ttl
	}
	return MaxComponentKeyTTL
}

// mine reports a key the caller's backend asked for: its component's, in
// its deployment, for the person it acts for.
func mine(c Caller) func(KeyGrant) bool {
	return func(g KeyGrant) bool {
		return g.Bound && g.Component == c.Component && g.Deployment == c.Deployment && g.User == c.User
	}
}

// apiRenewKey — POST /llm/keys/{id}/renew {ttlSec?}: the backend that asked
// for a key keeps it alive for a run that goes on: its life becomes ttlSec
// (default and at most MaxComponentKeyTTL) from now. 404 for a key that
// ended, expired or is not this backend's.
func (s *Service) apiRenewKey(w http.ResponseWriter, r *http.Request) {
	c, ok := s.keyCaller(w, r)
	if !ok {
		return
	}
	var body struct {
		TTLSec int64 `json:"ttlSec"`
	}
	if err := decode(r, &body); err != nil || body.TTLSec < 0 {
		server.WriteError(w, http.StatusBadRequest, "need {ttlSec?}", docs)
		return
	}
	if c.ReadOnly != "" {
		server.WriteJSON(w, http.StatusForbidden, map[string]any{"error": c.ReadOnly, "code": "xbin_llm_edge", "docs": docs})
		return
	}
	var g KeyGrant
	found := false
	if s.llmKeys != nil {
		g, found = s.llmKeys.Extend(r.PathValue("id"), componentTTL(body.TTLSec), mine(c))
	}
	if !found {
		server.WriteError(w, http.StatusNotFound, "no such LLM key (it ended or expired, or another backend asked for it): ask for a new one", docs)
		return
	}
	server.WriteJSON(w, http.StatusOK, map[string]any{"id": g.ID, "expires": g.Expires.UTC().Format(time.RFC3339)})
}

// apiRevokeKey — DELETE /llm/keys/{id}: the backend that asked for a key
// ends it. 204 whether or not it still lived; a key of another component's
// or another deployment's is not found.
func (s *Service) apiRevokeKey(w http.ResponseWriter, r *http.Request) {
	c, ok := s.keyCaller(w, r)
	if !ok {
		return
	}
	id, own := r.PathValue("id"), mine(c)
	if s.llmKeys != nil {
		s.llmKeys.RevokeWhere(func(g KeyGrant) bool { return g.ID == id && own(g) })
	}
	w.WriteHeader(http.StatusNoContent)
}

// apiRevokeKeys — DELETE /llm/keys?label=<label>: the backend ends every
// key it asked for under that label, in its own deployment, for the person
// its credential acts for. A consumer that names a run in the label needn't
// keep key ids — and its successor after a restart can still end a run's
// key; two deployments of one tile number their runs alike and never end
// each other's. 204 whatever lived; 400 without a label.
func (s *Service) apiRevokeKeys(w http.ResponseWriter, r *http.Request) {
	c, ok := s.keyCaller(w, r)
	if !ok {
		return
	}
	label := r.URL.Query().Get("label")
	if label == "" || len(label) > maxKeyLabel {
		server.WriteError(w, http.StatusBadRequest, "need ?label=<the label the keys were asked for with> (or DELETE /llm/keys/<id> for one key)", docs)
		return
	}
	if own := mine(c); s.llmKeys != nil {
		s.llmKeys.RevokeWhere(func(g KeyGrant) bool { return own(g) && g.Label == label })
	}
	w.WriteHeader(http.StatusNoContent)
}

// keyCaller admits the caller of the key routes: the BACKEND of a component
// whose llm slot is bound to the connector, by its own credential (an
// instance or partition token) — never a person's sign-in (their sessions
// get keys from xbind), never the tile's frame, terminal or agent session
// (a credential a browser or a shell holds must not turn into a key that
// outlives it), and never an LLM key (a key mints no key).
func (s *Service) keyCaller(w http.ResponseWriter, r *http.Request) (Caller, bool) {
	p := auth.PrincipalOf(r)
	if _, isKey := bearerKey(r); isKey || p.Via == "llm" || p.Component == "" {
		server.WriteError(w, http.StatusForbidden, "LLM keys are asked for by the backend of a tile bound to the LLM connector, with its own credential", docs)
		return Caller{}, false
	}
	if p.Via != "instance" {
		server.WriteError(w, http.StatusForbidden, "LLM keys are asked for by a tile's backend, with its own credential — not by its frame, a terminal or an agent session (their people's sessions get keys from xbind)", docs)
		return Caller{}, false
	}
	if p.ReadOnly() {
		server.WriteError(w, http.StatusForbidden, "viewing as someone changes nothing", docs)
		return Caller{}, false
	}
	snap := s.current()
	c, ref := s.admit(r, snap)
	if ref != nil {
		code, _ := ref.err.Code.(string)
		server.WriteJSON(w, ref.status, map[string]any{"error": ref.err.Message, "code": code, "docs": docs})
		return Caller{}, false
	}
	return c, true
}

// ---- the LLM-only listener ------------------------------------------------------

// KeyOnlyHandler serves the connector's OpenAI-compatible routes at
// /v1/chat/completions, /v1/responses and /v1/models to the holder of an
// LLM key, and nothing else to anyone: the handler of the listener a
// sandbox with no route to xbind is given (a tile sandbox created with
// net.llm, docs/sandbox-manager.md). A request without a key is 401, any
// other path 404, both in OpenAI's error shape. It runs outside xbind's
// own middleware, so no other credential means anything here.
func (s *Service) KeyOnlyHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/chat/completions", s.watched(s.apiCall(sdkllm.PathChat)))
	mux.HandleFunc("POST /v1/responses", s.watched(s.apiCall(sdkllm.PathResponses)))
	mux.HandleFunc("GET /v1/models", s.apiModels)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := bearerKey(r); !ok {
			refuse(http.StatusUnauthorized, "invalid_api_key", "this address takes an LLM key (Authorization: Bearer xbl_…) and nothing else").write(w)
			return
		}
		if _, pattern := mux.Handler(r); pattern == "" {
			refuse(http.StatusNotFound, "xbin_llm_route", "only /v1/chat/completions, /v1/responses and /v1/models are served here").write(w)
			return
		}
		// no principal of xbind's rides this request: identify reads the key
		mux.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{Via: "llm"})))
	})
}
