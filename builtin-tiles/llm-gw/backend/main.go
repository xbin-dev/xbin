// llm-gw backend: an OpenAI-compatible LLM gateway multiplexing MULTIPLE
// upstream backends. Configuration (named backends with base URLs, model
// aliases) lives in the scope's kv resource; each backend's API key lives in
// this component's vault (key "api-token-<name>"). GET /v1/models aggregates
// every backend (ids namespaced "<backend>/<model>" when more than one);
// /v1/* routes by the model's backend prefix. Per-backend usage counters
// (requests, tokens in/out, active) are kept for the tile UI. /config and
// /stats are for this tile's own settings panel only.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
	"github.com/xbin-dev/xbin/sdk/llm"
)

const defaultBaseURL = "https://api.openai.com"

// useTypes are the workspace-wide "preferred model" slots. Kept small and fixed
// so the tile can present one dropdown per type and callers (the agent, chat,
// pipelines…) resolve their default model from one place via GET /preferred.
var useTypes = []string{"agent", "chat", "pipeline", "vlm", "coding", "summarizing"}

type backend struct {
	BaseURL string `json:"baseURL"`
}

type gwConfig struct {
	// Legacy single-backend field (pre-multi); migrated to Backends["default"].
	BaseURL  string             `json:"baseURL,omitempty"`
	Backends map[string]backend `json:"backends"`
	Aliases  map[string]string  `json:"aliases"` // alias -> "<backend>/<model>" (or bare model)
	// Preferred maps a use-type (see useTypes) to a model id — the workspace's
	// default model for that job, resolved by callers via GET /preferred.
	Preferred map[string]string `json:"preferred"`
	// Pricing maps an upstream model id to its cost in USD per 1,000,000
	// tokens ({in, out}, and cachedIn for input read from a prompt cache),
	// for the cost counters.
	Pricing llm.PriceTable `json:"pricing"`
	// PartitionLimit caps the calls one person's partition of a calling
	// tile may have in flight (0: off, the default; callers.go).
	PartitionLimit int `json:"partitionLimit,omitempty"`
}

var (
	kv    = xbin.KV(xbin.Resource("state"))
	cfgMu sync.Mutex

	// No overall timeout: chat completions can stream for a long time.
	// Bound by the inbound request's context (client disconnect cancels it).
	upstream = &http.Client{}
)

func loadConfig() gwConfig {
	var c gwConfig
	_ = kv.GetJSON("config", &c)
	if c.Backends == nil {
		c.Backends = map[string]backend{}
	}
	// Migrate the legacy single-backend config: the old baseURL (or the
	// implicit OpenAI default) becomes the "default" backend.
	if len(c.Backends) == 0 {
		u := c.BaseURL
		if u == "" {
			u = defaultBaseURL
		}
		c.Backends["default"] = backend{BaseURL: u}
	}
	if c.Aliases == nil {
		c.Aliases = map[string]string{}
	}
	if c.Preferred == nil {
		c.Preferred = map[string]string{}
	}
	if c.Pricing == nil {
		c.Pricing = llm.PriceTable{}
	}
	return c
}

// costOf returns the USD cost of a request from the configured per-model
// price: the price of exactly this model id (no prefix or wildcard match),
// 0 when it has none.
func costOf(c gwConfig, model string, u llm.Usage) float64 {
	p, ok := c.Pricing[model]
	if !ok {
		return 0
	}
	return p.Cost(u)
}

func saveConfig(c gwConfig) error {
	c.BaseURL = "" // legacy field never written back
	return kv.PutJSON("config", c)
}

// tokenFor returns a backend's API token: "api-token-<name>", falling back to
// the legacy "api-token" key for the migrated "default" backend.
func tokenFor(name string) string {
	tok, _ := xbin.Secret("api-token-" + name)
	if tok == "" && name == "default" {
		tok, _ = xbin.Secret("api-token")
	}
	return tok
}

// maxRetries bounds the retries of an upstream's 5xx and of a transport
// failure: up to maxRetries+1 attempts.
const maxRetries = 3

// rateLimitHold bounds how long a call is held and made again while the
// upstream refuses it with a short-term rate limit (D333, the rule xbind's
// LLM connector holds calls by: llm.Throttled, llm.RetryAfter, llm.Backoff):
// a stated wait that would end past it is not waited for — the refusal is
// answered at once, as it came.
const rateLimitHold = 180 * time.Second

func retryableStatus(code int) bool {
	switch code {
	case http.StatusTooManyRequests, http.StatusInternalServerError,
		http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// serverBackoff is the wait before retry attempt+1 of a 5xx or a transport
// failure that states none: exponential with jitter, at most 30 s.
func serverBackoff(attempt int) time.Duration {
	base := 400 * time.Millisecond * time.Duration(int64(1)<<attempt)
	return min(base+time.Duration(rand.Int63n(int64(base/2)+1)), 30*time.Second)
}

// sleepBackoff waits before retry attempt+1 of a 5xx or a transport failure:
// the wait a Retry-After states, else serverBackoff. False if the request's
// context ended first.
func sleepBackoff(ctx context.Context, attempt int, retryAfter string) bool {
	d, ok := llm.RetryAfter(http.Header{"Retry-After": {retryAfter}}, now())
	if !ok {
		d = serverBackoff(attempt)
	}
	return sleep(ctx, d)
}

// now, sleep and jitter are the retries' clock and dice (tests replace them).
var (
	now    = time.Now
	jitter = rand.Float64
	sleep  = func(ctx context.Context, d time.Duration) bool {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
			return true
		}
	}
)

// retryWait judges an upstream's refusal: whether the call is made again,
// and after how long. A short-term rate limit (llm.Throttled — its body is
// read, and put back for the caller should it be answered) is held for the
// wait it states, else the next backoff step, while that ends by deadline;
// a 5xx is retried maxRetries times at serverBackoff's spacing, or after
// the wait a Retry-After states when that ends by deadline.
func retryWait(resp *http.Response, attempt, strikes *int, deadline time.Time) (time.Duration, bool) {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(body), resp.Body), resp.Body}
	t := now()
	stated, ok := llm.RetryAfter(resp.Header, t)
	if llm.Throttled(resp.StatusCode, resp.Header, body) {
		wait := max(stated, 250*time.Millisecond) // "Retry-After: 0" is asked again soon, not in a loop
		if !ok {
			wait = llm.Backoff(*strikes, jitter())
		}
		*strikes++
		return wait, !t.Add(wait).After(deadline)
	}
	if resp.StatusCode == http.StatusTooManyRequests || !retryableStatus(resp.StatusCode) || *attempt >= maxRetries {
		return 0, false // a 429 that isn't short-term (a used-up quota) is not made again
	}
	wait := serverBackoff(*attempt)
	if ok {
		if t.Add(stated).After(deadline) {
			return 0, false
		}
		wait = stated
	}
	*attempt++
	return wait, true
}

// upstreamURL joins a configured base URL with a /v1/... request path and
// its query. Base URLs are given bare or with the version prefix
// (llm.JoinURL: the /v1 is never doubled).
func upstreamURL(baseURL, path, rawQuery string) string {
	target := llm.JoinURL(baseURL, path)
	if rawQuery != "" {
		target += "?" + rawQuery
	}
	return target
}

// resolveModel maps a requested model id to (backend name, upstream model id):
// aliases first, then a "<backend>/" prefix, else the sole/default backend.
// The bare form keeps single-backend setups and old callers working.
func resolveModel(c gwConfig, model string) (string, string) {
	if real, ok := c.Aliases[model]; ok {
		model = real
	}
	if b, rest, ok := strings.Cut(model, "/"); ok {
		if _, exists := c.Backends[b]; exists {
			return b, rest
		}
	}
	return defaultBackend(c), model
}

func defaultBackend(c gwConfig) string {
	if _, ok := c.Backends["default"]; ok {
		return "default"
	}
	if names := backendNames(c); len(names) > 0 {
		return names[0]
	}
	return "default"
}

func backendNames(c gwConfig) []string {
	names := make([]string, 0, len(c.Backends))
	for n := range c.Backends {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func main() {
	mux := http.NewServeMux()

	// Settings + stats — self (this tile's own frontend, always admin of
	// itself) or the owner only. Not part of the reader/writer surface.
	mux.Handle("GET /config", xbin.RoleFunc("admin", handleGetConfig))
	mux.Handle("PUT /config", xbin.RoleFunc("admin", handlePutConfig))
	mux.Handle("PUT /config/backend", xbin.RoleFunc("admin", handlePutBackend))
	mux.Handle("DELETE /config/backend/{name}", xbin.RoleFunc("admin", handleDelBackend))
	mux.Handle("PUT /config/backend/{name}/token", xbin.RoleFunc("admin", handlePutToken))
	mux.Handle("PUT /config/preferred", xbin.RoleFunc("admin", handlePutPreferred))
	mux.Handle("GET /stats", xbin.RoleFunc("admin", handleStats))
	mux.Handle("GET /overview", xbin.RoleFunc("admin", handleOverview))

	// Reader surface: the aggregated model list, the workspace's preferred
	// models (callers resolve their default here), and Prometheus metrics
	// (bound by a viewer tile via the "metrics"/prometheus interface).
	mux.Handle("GET /v1/models", xbin.RoleFunc("reader", handleModels))
	mux.Handle("GET /preferred", xbin.RoleFunc("reader", handlePreferred))
	mux.Handle("GET /metrics", xbin.RoleFunc("reader", handleMetrics))

	// OpenAI-compatible proxy.
	mux.Handle("/v1/{rest...}", xbin.RoleFunc("writer", handleProxy))

	xbin.Serve(mux)
}

// ---- settings ----

func handleGetConfig(w http.ResponseWriter, r *http.Request) {
	c := loadConfig()
	type beOut struct {
		Name     string `json:"name"`
		BaseURL  string `json:"baseURL"`
		HasToken bool   `json:"hasToken"`
	}
	out := make([]beOut, 0, len(c.Backends))
	for _, n := range backendNames(c) {
		out = append(out, beOut{Name: n, BaseURL: c.Backends[n].BaseURL, HasToken: tokenFor(n) != ""})
	}
	resp := map[string]any{
		"backends": out, "aliases": c.Aliases,
		"preferred": c.Preferred, "pricing": c.Pricing, "useTypes": useTypes,
	}
	if c.PartitionLimit > 0 {
		resp["partitionLimit"] = c.PartitionLimit
	}
	xbin.WriteJSON(w, http.StatusOK, resp)
}

// handlePreferred returns the workspace's preferred model per use-type (or one
// with ?use=). Callers (the agent, chat, pipelines) resolve their default model
// here so the choice lives in one place. Reader — binding grants it.
func handlePreferred(w http.ResponseWriter, r *http.Request) {
	c := loadConfig()
	if use := r.URL.Query().Get("use"); use != "" {
		xbin.WriteJSON(w, http.StatusOK, map[string]any{"use": use, "model": c.Preferred[use]})
		return
	}
	xbin.WriteJSON(w, http.StatusOK, map[string]any{"preferred": c.Preferred, "useTypes": useTypes})
}

// handlePutPreferred sets (or clears, with an empty model) one use-type's
// preferred model.
func handlePutPreferred(w http.ResponseWriter, r *http.Request) {
	var body struct{ Use, Model string }
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		xbin.WriteError(w, http.StatusBadRequest, "need JSON body: {use, model}")
		return
	}
	body.Use = strings.TrimSpace(body.Use)
	if body.Use == "" {
		xbin.WriteError(w, http.StatusBadRequest, "use required")
		return
	}
	cfgMu.Lock()
	defer cfgMu.Unlock()
	c := loadConfig()
	if m := strings.TrimSpace(body.Model); m == "" {
		delete(c.Preferred, body.Use)
	} else {
		c.Preferred[body.Use] = m
	}
	if err := saveConfig(c); err != nil {
		xbin.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	xbin.WriteJSON(w, http.StatusOK, map[string]any{"preferred": c.Preferred})
}

var backendNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// handlePutBackend adds or updates one named backend {name, baseURL, token?}.
// A token goes straight into this tile's vault ("api-token-<name>") — never
// through kv. The page can't write the vault itself (frames can't reach the
// vault API, D30), so it hands the token to this backend.
func handlePutBackend(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name    string `json:"name"`
		BaseURL string `json:"baseURL"`
		Token   string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		xbin.WriteError(w, http.StatusBadRequest, "need JSON body: {name, baseURL}")
		return
	}
	name := strings.TrimSpace(body.Name)
	u := strings.TrimRight(strings.TrimSpace(body.BaseURL), "/")
	if !backendNameRe.MatchString(name) {
		xbin.WriteError(w, http.StatusBadRequest, "bad backend name (lowercase letters, digits, . _ -)")
		return
	}
	if u == "" {
		xbin.WriteError(w, http.StatusBadRequest, "baseURL required")
		return
	}
	tok := strings.TrimSpace(body.Token)
	if tok != "" && !mayWriteSecrets(w, r) {
		return
	}
	cfgMu.Lock()
	defer cfgMu.Unlock()
	c := loadConfig()
	c.Backends[name] = backend{BaseURL: u}
	if err := saveConfig(c); err != nil {
		xbin.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if tok != "" {
		if err := xbin.SetSecret("api-token-"+name, tok); err != nil {
			xbin.WriteError(w, http.StatusBadGateway, "saving the token: "+err.Error())
			return
		}
	}
	xbin.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handlePutToken sets (or, with an empty token, deletes) one backend's API
// token in this tile's vault.
func handlePutToken(w http.ResponseWriter, r *http.Request) {
	if !mayWriteSecrets(w, r) {
		return
	}
	name := r.PathValue("name")
	var body struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !backendNameRe.MatchString(name) {
		xbin.WriteError(w, http.StatusBadRequest, "need JSON body: {token}")
		return
	}
	var err error
	if tok := strings.TrimSpace(body.Token); tok != "" {
		err = xbin.SetSecret("api-token-"+name, tok)
	} else {
		err = xbin.DeleteSecret("api-token-" + name)
	}
	if err != nil {
		xbin.WriteError(w, http.StatusBadGateway, err.Error())
		return
	}
	xbin.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// mayWriteSecrets: only a user with write access to this tile may change its
// tokens — anyone who can merely open the page reaches this backend at full
// role (the page is the tile acting as itself).
func mayWriteSecrets(w http.ResponseWriter, r *http.Request) bool {
	if xbin.Caller(r).UserCanWrite() {
		return true
	}
	xbin.WriteError(w, http.StatusForbidden, "changing API tokens needs write access to this tile")
	return false
}

func handleDelBackend(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	cfgMu.Lock()
	defer cfgMu.Unlock()
	c := loadConfig()
	if len(c.Backends) == 1 {
		xbin.WriteError(w, http.StatusBadRequest, "can't remove the last backend")
		return
	}
	delete(c.Backends, name)
	if err := saveConfig(c); err != nil {
		xbin.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if xbin.Caller(r).UserCanWrite() {
		_ = xbin.DeleteSecret("api-token-" + name)
	}
	xbin.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func handlePutConfig(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Aliases        map[string]string `json:"aliases"`
		PartitionLimit json.RawMessage   `json:"partitionLimit"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		xbin.WriteError(w, http.StatusBadRequest, "need JSON body: {aliases?, partitionLimit?}")
		return
	}
	limit, why, code := partitionLimitIn(r, body.PartitionLimit)
	if why != "" {
		xbin.WriteError(w, code, why)
		return
	}
	cfgMu.Lock()
	defer cfgMu.Unlock()
	c := loadConfig()
	if body.Aliases != nil {
		aliases := make(map[string]string, len(body.Aliases))
		for alias, target := range body.Aliases {
			alias, target = strings.TrimSpace(alias), strings.TrimSpace(target)
			if alias == "" || target == "" {
				continue
			}
			aliases[alias] = target
		}
		c.Aliases = aliases
	}
	if limit != nil {
		c.PartitionLimit = *limit
	}
	if err := saveConfig(c); err != nil {
		xbin.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	resp := map[string]any{"aliases": c.Aliases}
	if limit != nil {
		setPartitionLimit(c.PartitionLimit)
		resp["partitionLimit"] = c.PartitionLimit
	}
	xbin.WriteJSON(w, http.StatusOK, resp)
}

// ---- OpenAI-compatible surface ----

// handleModels aggregates every backend's model list. With more than one
// backend, ids are namespaced "<backend>/<model>" so routing is unambiguous;
// a single backend keeps bare ids (and old callers keep working).
func handleModels(w http.ResponseWriter, r *http.Request) {
	c := loadConfig()
	names := backendNames(c)
	prefix := len(names) > 1

	type result struct {
		name string
		data []map[string]any
		err  string
	}
	results := make(chan result, len(names))
	for _, name := range names {
		go func(name string) {
			tok := tokenFor(name)
			if tok == "" {
				results <- result{name: name, err: "no API token configured"}
				return
			}
			url := upstreamURL(c.Backends[name].BaseURL, "/v1/models", "")
			req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, url, nil)
			if err != nil {
				results <- result{name: name, err: err.Error()}
				return
			}
			req.Header.Set("Authorization", "Bearer "+tok)
			resp, err := upstream.Do(req)
			if err != nil {
				results <- result{name: name, err: fmt.Sprintf("GET %s: %s", url, err.Error())}
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
				results <- result{name: name, err: fmt.Sprintf("GET %s: %s: %s", url, resp.Status, strings.TrimSpace(string(body)))}
				return
			}
			var up struct {
				Data []map[string]any `json:"data"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&up); err != nil {
				results <- result{name: name, err: fmt.Sprintf("GET %s: bad response: %s", url, err.Error())}
				return
			}
			results <- result{name: name, data: up.Data}
		}(name)
	}

	seen := map[string]bool{}
	out := make([]map[string]any, 0, 64)
	for alias, target := range c.Aliases {
		out = append(out, map[string]any{"id": alias, "object": "model", "owned_by": "alias", "alias_of": target})
		seen[alias] = true
	}
	errs := map[string]string{}
	for range names {
		res := <-results
		if res.err != "" {
			errs[res.name] = res.err
			continue
		}
		for _, m := range res.data {
			id, _ := m["id"].(string)
			if id == "" {
				continue
			}
			if prefix {
				id = res.name + "/" + id
				m["id"] = id
			}
			if seen[id] {
				continue
			}
			seen[id] = true
			m["backend"] = res.name
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return fmt.Sprint(out[i]["id"]) < fmt.Sprint(out[j]["id"])
	})
	resp := map[string]any{"object": "list", "data": out}
	if len(errs) > 0 {
		var parts []string
		for _, n := range backendNames(c) {
			if e, ok := errs[n]; ok {
				parts = append(parts, n+": "+e)
			}
		}
		resp["error"] = strings.Join(parts, " · ")
		resp["errors"] = errs // by backend
	}
	xbin.WriteJSON(w, http.StatusOK, resp)
}

func handleProxy(w http.ResponseWriter, r *http.Request) {
	c := loadConfig()
	caller := callerOf(r) // a partitioned tile's partition, else nil (callers.go)
	release, adm := admitCaller(r, caller, c.PartitionLimit)
	switch adm {
	case callerGone:
		return // it went away while waiting under the fairness limit
	case limitBusy:
		writeLimitBusy(w, c.PartitionLimit) // fairness.go
		return
	}
	defer release()

	ct := r.Header.Get("Content-Type")
	var body io.Reader = r.Body
	defer r.Body.Close()

	// Resolve which backend serves this request from the JSON "model" field
	// (alias → "<backend>/<model>" prefix → default), rewriting it to the
	// upstream's bare id on the way out.
	beName := defaultBackend(c)
	reqModel := "" // resolved upstream model id, for cost pricing
	var rawBody []byte
	if strings.Contains(ct, "application/json") {
		raw, rerr := io.ReadAll(io.LimitReader(r.Body, 32<<20))
		if rerr != nil {
			xbin.WriteError(w, http.StatusBadRequest, "failed reading request body")
			return
		}
		if len(raw) > 0 {
			var payload map[string]any
			if json.Unmarshal(raw, &payload) == nil {
				if model, _ := payload["model"].(string); model != "" {
					b, real := resolveModel(c, model)
					beName, reqModel = b, real
					if real != model {
						payload["model"] = real
						if remarshaled, merr := json.Marshal(payload); merr == nil {
							raw = remarshaled
						}
					}
				}
			}
		}
		rawBody = raw // buffered ⇒ safe to replay on retry
		body = bytes.NewReader(raw)
	}

	be, ok := c.Backends[beName]
	if !ok {
		xbin.WriteError(w, http.StatusBadGateway, "no such backend: "+beName)
		return
	}
	tok := tokenFor(beName)
	if tok == "" {
		ended(beName, reqModel, http.StatusUnauthorized, []byte(`{"error":{"message":"no token","code":"no_key"}}`))
		xbin.WriteError(w, http.StatusBadGateway, "no API token configured for backend "+beName+" — set one in the llm-gw tile")
		return
	}

	target := upstreamURL(be.BaseURL, r.URL.Path, r.URL.RawQuery)
	replayable := rawBody != nil // only retry when we can rewind the body

	setActive(beName, +1)
	defer setActive(beName, -1)

	// Attempt the upstream, retrying transient failures while nothing has been
	// written to the client yet (streaming keeps working — Do returns at the
	// response headers, before the body relay below): a short-term rate limit
	// for up to rateLimitHold, a 5xx or a transport failure maxRetries times.
	var resp *http.Response
	deadline := now().Add(rateLimitHold)
	var held time.Duration             // waited between tries
	tries, strikes, attempt := 0, 0, 0 // attempt: the 5xx and transport retries so far
	for {
		tries++
		reqBody := body
		if replayable {
			reqBody = bytes.NewReader(rawBody)
		}
		upReq, err := http.NewRequestWithContext(r.Context(), r.Method, target, reqBody)
		if err != nil {
			xbin.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if ct != "" {
			upReq.Header.Set("Content-Type", ct)
		}
		if acc := r.Header.Get("Accept"); acc != "" {
			upReq.Header.Set("Accept", acc)
		}
		upReq.Header.Set("Authorization", "Bearer "+tok)

		var derr error
		resp, derr = upstream.Do(upReq)
		if derr != nil {
			if replayable && attempt < maxRetries {
				t0 := now()
				ok := sleepBackoff(r.Context(), attempt, "")
				held += now().Sub(t0)
				if ok {
					attempt++
					continue
				}
			}
			bumpStats(beName, 0, 0, 0)
			countDay(llm.Usage{}, 0) // (a call all the same: the day's and the provider's figures agree)
			countCaller(caller, 0, 0, 0)
			if r.Context().Err() == nil { // the caller going away isn't the provider's doing
				ended(beName, reqModel, 0, nil)
			}
			xbin.WriteError(w, http.StatusBadGateway, fmt.Sprintf("%s %s: %s", r.Method, target, derr.Error()))
			return
		}
		if !replayable || resp.StatusCode < 400 {
			break
		}
		wait, again := retryWait(resp, &attempt, &strikes, deadline)
		if !again {
			break
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		held += wait
		if !sleep(r.Context(), wait) {
			xbin.WriteError(w, http.StatusGatewayTimeout, "canceled during retry backoff")
			return
		}
	}
	defer resp.Body.Close()

	for k, vs := range resp.Header {
		if k == "Content-Length" || k == "Connection" {
			continue
		}
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	if tries > 1 {
		w.Header().Set(llm.HeldHeader, llm.HeldValue(held, tries)) // the answer says it was held, as xbind's connector's do
	}
	w.WriteHeader(resp.StatusCode)

	// Relay, keeping a bounded tail so token usage can be scraped afterwards
	// (llm.UsageFromTail: either wire's usage block, the last one in the
	// tail) — works for plain JSON responses and for SSE streams whose final
	// chunk carries a usage object (stream_options.include_usage).
	flusher, _ := w.(http.Flusher)
	var tail []byte
	buf := make([]byte, 4096)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				break
			}
			if flusher != nil {
				flusher.Flush()
			}
			tail = append(tail, buf[:n]...)
			if len(tail) > 8<<10 {
				tail = tail[len(tail)-(8<<10):]
			}
		}
		if rerr != nil {
			break
		}
	}
	release() // the call ended: its partition's slot is free before any counting
	// no usage reported: zero
	u, _ := llm.UsageFromTail(tail)
	cost := costOf(c, reqModel, u)
	bumpStats(beName, u.InputTokens, u.OutputTokens, cost)
	countCaller(caller, u.InputTokens, u.OutputTokens, cost)
	countDay(u, cost)
	ended(beName, reqModel, resp.StatusCode, tail)
	changedSoon()
}
