package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	sdkllm "github.com/xbin-dev/xbin/sdk/llm"
)

// models.go — which upstream and model a call means, and the model list.
//
// A model is named "<upstream>/<model>". What a request's model resolves
// to, first match wins (docs/llm.md "Model names"):
//
//  1. no model, or xbin/default → the workspace's default model;
//     xbin/<role> → that role's model, else the default;
//  2. "<upstream>/<model>" where <upstream> is configured → that upstream.
//     With a model list the model must be on it; without one any name is
//     passed through and the upstream judges it;
//  3. a bare name on exactly one upstream's model list → that upstream;
//  4. an alias → its target, resolved from the top (aliases may chain a few
//     steps);
//  5. any other name, when the workspace has a single upstream and it
//     passes names through → that upstream;
//  6. anything else → the alias "*" when there is one (an admin's choice to
//     map every unknown name, e.g. a CLI's own default, to one model);
//  7. else refused with 404 model_not_found — never silently mapped to the
//     default: a client that asked for one model must not be billed for
//     another without an admin having said so.
//
// Aliases come after everything configuration names (2, 3): an alias can
// add a name, never take one over. So an admin's alias can't redirect a
// model of the host's upstream, or the host's default written as one.

// modelError is why a model name resolves to nothing.
type modelError struct {
	status int
	code   string
	msg    string
}

func (e *modelError) Error() string { return e.msg }

func notFound(format string, a ...any) *modelError {
	return &modelError{http.StatusNotFound, "model_not_found", fmt.Sprintf(format, a...)}
}

const maxAliasHops = 5

// resolve answers the upstream and the upstream's own model name for a
// request's model.
func (s *snapshot) resolve(model string) (effUpstream, string, error) {
	u, m, err := s.resolveNamed(model)
	if err == nil {
		return u, m, nil
	}
	if any := s.aliases[AliasAny]; any != "" {
		if u, m, err2 := s.resolveNamed(any); err2 == nil {
			return u, m, nil
		}
	}
	return effUpstream{}, "", err
}

func (s *snapshot) resolveNamed(model string) (effUpstream, string, error) {
	asked := model
	for hop := 0; ; hop++ {
		if hop > maxAliasHops {
			return effUpstream{}, "", &modelError{http.StatusBadRequest, "xbin_llm_alias_loop", "model " + clip(asked) + ": its aliases go in a circle (an admin fixes them: bx llm alias)"}
		}
		role, isRole := strings.CutPrefix(model, pseudoUpstream+"/")
		switch {
		case model == "" || (isRole && role == RoleDefault):
			if s.defaults.Model == "" {
				return effUpstream{}, "", &modelError{http.StatusBadRequest, "xbin_llm_no_default",
					"the request names no model and the workspace has no default model (an admin sets one: bx llm default set <model>)"}
			}
			model = s.defaults.Model
			continue
		case isRole:
			next := s.defaults.Roles[role]
			if next == "" {
				next = s.defaults.Model
			}
			if next == "" {
				return effUpstream{}, "", notFound("model %s: the workspace has no such model and no default model (an admin sets one: bx llm default set <model> --role <role>)", clip(model))
			}
			model = next
			continue
		}
		// what configuration names comes before any alias
		if up, rest, ok := strings.Cut(model, "/"); ok && rest != "" {
			if u, has := s.upstreams[up]; has {
				if len(u.Models) > 0 && !slices.Contains(u.Models, rest) {
					return effUpstream{}, "", notFound("model %s: the upstream %s doesn't offer it (it offers: %s)", clip(asked), up, strings.Join(u.Models, ", "))
				}
				return u, rest, nil
			}
		}
		switch offering := s.offering(model); {
		case len(offering) == 1:
			return s.upstreams[offering[0]], model, nil
		case len(offering) > 1:
			return effUpstream{}, "", &modelError{http.StatusBadRequest, "xbin_llm_ambiguous_model",
				fmt.Sprintf("model %s is offered by the upstreams %s: name it <upstream>/%s", clip(asked), strings.Join(offering, ", "), clip(model))}
		}
		if t, ok := s.aliases[model]; ok && model != AliasAny {
			model = t
			continue
		}
		break
	}
	if len(s.upstreams) == 1 {
		if u := s.upstreams[s.upstreamNames()[0]]; len(u.Models) == 0 {
			return u, model, nil // the single upstream passes names through
		}
	}
	return effUpstream{}, "", notFound("model %s: no upstream offers it — name a model as <upstream>/<model> (GET /api/xbin/llm/v1/models lists them; upstreams: %s)",
		clip(asked), strings.Join(s.upstreamNames(), ", "))
}

// offering are the upstreams whose model list has the bare name model.
func (s *snapshot) offering(model string) []string {
	var out []string
	for _, name := range s.upstreamNames() {
		if slices.Contains(s.upstreams[name].Models, model) {
			out = append(out, name)
		}
	}
	return out
}

// clip shortens a caller's model name for an error message.
func clip(model string) string {
	if len(model) > 80 {
		return model[:80] + "…"
	}
	return model
}

// unknownModel is the name every call for a model nothing lists is metered
// and logged under, per upstream: a caller picks the name it sends, and
// must not pick how many rows the usage store keeps.
const unknownModel = "(unknown)"

// publicName is how a resolved model is named in listings and usage.
func publicName(u effUpstream, model string) string { return u.Name + "/" + model }

// ---- the model list ----------------------------------------------------------

const (
	modelsTTL    = time.Minute      // an upstream's own list is asked for at most this often
	modelsErrTTL = 10 * time.Second // …and after a failure, this soon again
)

// modelCache keeps each upstream's /models answer.
type modelCache struct {
	mu         sync.Mutex
	by         map[string]modelEntry
	refreshing map[string]bool
}

// modelEntry is what is known of one upstream's own list for one target.
// A read that fails keeps the last good list: a provider's relay
// answering 429 for a while must not make the models it listed unknown —
// the agent template sizes a conversation by their windows.
type modelEntry struct {
	at       time.Time      // the latest read, good or failed
	target   string         // base URL + key hint: a changed upstream is asked again, and what was read of it is forgotten
	models   []sdkllm.Model // the latest good list (kept while later reads fail)
	good     bool           // a list was read for this target
	err      string         // the latest read's failure ("": it answered its list)
	noAnswer bool           // …which was for want of an answer (listFailedForWantOfAnswer)
}

// ownList is what upstreamOwn and upstreamModels answer: the models, the
// latest read's failure, and whether the upstream ever answered a list.
type ownList struct {
	models   []sdkllm.Model
	err      string
	noAnswer bool // err is for want of an answer (no connection, a timeout, 5xx, 408, 429)
	good     bool // a list was read for the upstream's current target
}

// notRead: no list was read for the upstream's current target, for want of
// an answer — what it would say of its models is not known yet (as
// opposed to an upstream that answered it has no list: then its models
// are plain names).
func (l ownList) notRead() bool { return !l.good && l.err != "" && l.noAnswer }

func (e modelEntry) list() ownList {
	return ownList{models: e.models, err: e.err, noAnswer: e.noAnswer, good: e.good}
}

// notAList is how plane.go words an upstream's /models answer that is no
// model list (Proxy.Models).
const notAList = "its /models answer is not a model list"

// listFailedForWantOfAnswer reports whether a failed /models read failed
// for want of an answer — no connection, a timeout, the upstream's 5xx,
// 408 or 429 — rather than by the upstream's own answer: another status
// (its 404, 401: it has no list for us) or a body that is no list.
// Proxy.Models words its failures as text: a transport error's,
// "<status line>[: <message>]" for a status other than 200, or notAList.
func listFailedForWantOfAnswer(msg string) bool {
	if msg == notAList {
		return false
	}
	if len(msg) >= 3 && (len(msg) == 3 || msg[3] == ' ' || msg[3] == ':') {
		if code, err := strconv.Atoi(msg[:3]); err == nil && code >= 100 {
			return code >= 500 || code == http.StatusRequestTimeout || code == http.StatusTooManyRequests
		}
	}
	return true // a transport error, a timeout: nothing was answered
}

func (c *modelCache) get(name, target string, now time.Time) (modelEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.by[name]
	if !ok || e.target != target {
		return modelEntry{}, false
	}
	ttl := modelsTTL
	if e.err != "" {
		ttl = modelsErrTTL
	}
	return e, now.Sub(e.at) < ttl
}

// peek is name's entry however old (ok false: never fetched for this
// target), and whether it is stale.
func (c *modelCache) peek(name, target string, now time.Time) (e modelEntry, stale, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok = c.by[name]
	if !ok || e.target != target {
		return modelEntry{}, false, false
	}
	ttl := modelsTTL
	if e.err != "" {
		ttl = modelsErrTTL
	}
	return e, now.Sub(e.at) >= ttl, true
}

// refresh claims the one background refresh of name (false: one runs).
func (c *modelCache) refresh(name string, running bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.refreshing == nil {
		c.refreshing = map[string]bool{}
	}
	if running && c.refreshing[name] {
		return false
	}
	c.refreshing[name] = running
	return true
}

func (c *modelCache) put(name string, e modelEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.by == nil {
		c.by = map[string]modelEntry{}
	}
	c.by[name] = e
}

// failed records a failed read of name's list for target: the last good
// list read for that target stays (a list read for another target is
// forgotten). It answers the entry as it now is.
func (c *modelCache) failed(name, target string, now time.Time, msg string, noAnswer bool) modelEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.by[name]
	if e.target != target {
		e = modelEntry{target: target}
	}
	e.at, e.err, e.noAnswer = now, msg, noAnswer
	if c.by == nil {
		c.by = map[string]modelEntry{}
	}
	c.by[name] = e
	return e
}

// drop makes every entry stale — asked again at the next read — on a
// change of the configuration (Service.rebuild): what a list said is kept
// until a read for the same target answers or the target changes, so an
// admin's write while a provider answers 429 doesn't make its models'
// windows unknown (D332). A moved upstream is a new target: forgotten then.
func (c *modelCache) drop() {
	c.mu.Lock()
	for k, e := range c.by {
		e.at = time.Time{}
		c.by[k] = e
	}
	c.mu.Unlock()
}

// upstreamModels are the models offered through u: its configured list, or
// the upstream's own (cached), each as the upstream names it. A configured
// model carries what the upstream's own list says of it — its context
// window above all — when the upstream has such a list and answers (or
// answered it before: the last good list is kept): the list an admin wrote
// names models, it doesn't describe them, and a consumer that sizes its
// context by the window (the agent template's compaction) would otherwise
// treat a 1 M-token model as an unknown one. Of a configured list's
// upstream, err is only a failure for want of an answer: one that answered
// it has no list (its 404) leaves the names, as it always did.
func (s *Service) upstreamModels(ctx context.Context, u effUpstream) ownList {
	if len(u.Models) > 0 {
		out := make([]sdkllm.Model, len(u.Models))
		fetch, cancel := context.WithTimeout(ctx, 5*time.Second)
		own := s.upstreamOwn(fetch, u) // only for what it says of them
		cancel()
		for i, m := range u.Models {
			out[i] = sdkllm.Model{ID: m, Object: "model"}
			if o, ok := ownModel(own.models, m); ok {
				out[i].Created, out[i].Extra = o.Created, o.Extra
			}
		}
		res := ownList{models: out, good: own.good, noAnswer: own.noAnswer}
		if own.noAnswer {
			res.err = own.err
		}
		return res
	}
	return s.upstreamOwn(ctx, u)
}

// ownModel is the upstream's own object for a configured model name: the
// one of that id, else the one whose aliases member names it — a gateway
// that lists a model under a dated id with the plain name as its alias
// ({"id": "deepseek/deepseek-v4.1-flash-1214", "aliases":
// ["deepseek/deepseek-v4.1-flash"], "context_length": 1048576}) still says
// the configured name's window (D332: never an assumed budget on a model
// whose provider lists one).
func ownModel(list []sdkllm.Model, name string) (sdkllm.Model, bool) {
	for _, o := range list {
		if o.ID == name {
			return o, true
		}
	}
	for _, o := range list {
		var aliases []string
		if json.Unmarshal(o.Extra["aliases"], &aliases) == nil && slices.Contains(aliases, name) {
			return o, true
		}
	}
	return sdkllm.Model{}, false
}

// upstreamOwn is the upstream's own model list, cached: the last good one
// while later reads fail, for as long as the upstream's target is
// the same.
func (s *Service) upstreamOwn(ctx context.Context, u effUpstream) ownList {
	t, err := s.target(u)
	if err != nil {
		// its key can't be read (a sealed vault): the upstream was not asked
		return ownList{err: err.Error(), noAnswer: true}
	}
	fp := t.BaseURL + "|" + hint(t.Key)
	now := s.now()
	kept, fresh := s.models.get(u.Name, fp, now)
	if fresh {
		return kept.list()
	}
	models, err := s.plane.Models(ctx, t)
	if err == nil {
		e := modelEntry{at: now, target: fp, models: models, good: true}
		s.models.put(u.Name, e)
		return e.list()
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		// the asker went away mid-list (a page closed while its request
		// asked): that says nothing of the upstream, and kept it made
		// every listing for modelsErrTTL name the upstream's models
		// alone — their windows unknown to whoever sizes a context by
		// them (D329, round three). Nothing changes.
		kept.err, kept.noAnswer = err.Error(), true
		return kept.list()
	}
	return s.models.failed(u.Name, fp, now, err.Error(), listFailedForWantOfAnswer(err.Error())).list()
}

// meterName is the name a call for model through u is metered and logged
// under: "<upstream>/<model>" when configuration or the upstream's own list
// names the model, "<upstream>/(unknown)" otherwise. A pass-through
// upstream's list is the cached one — fetched now when there is none yet
// (bounded), refreshed in the background when it is old — so the names a
// caller can make rows of are the names the upstream itself has.
func (s *Service) meterName(ctx context.Context, u effUpstream, model string) string {
	if len(u.Models) > 0 { // resolve only passes a listed model
		return publicName(u, model)
	}
	t, err := s.target(u)
	if err != nil {
		return publicName(u, unknownModel)
	}
	fp := t.BaseURL + "|" + hint(t.Key)
	e, stale, ok := s.models.peek(u.Name, fp, s.now())
	switch {
	case !ok:
		fetch, cancel := context.WithTimeout(ctx, 5*time.Second)
		e.models = s.upstreamOwn(fetch, u).models
		cancel()
	case stale && s.models.refresh(u.Name, true):
		go func() {
			defer s.models.refresh(u.Name, false)
			fetch, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			s.upstreamOwn(fetch, u)
		}()
	}
	for _, m := range e.models {
		if m.ID == model {
			return publicName(u, model)
		}
	}
	return publicName(u, unknownModel)
}

// effortFor is what is known of model's reasoning on u for a call (D249,
// effort.go): the configuration's entry, else the upstream's own list as
// cached, over xbind's table where u is the model's maker's API. nil:
// nothing. It never asks the upstream (l1): a pass-through upstream's list
// was fetched for this call already (meterName, bounded) — its record is
// always the list's; an upstream with a configured model list is read when
// models are listed (GET /v1/models: the admin page, a tile's model
// picker), and until then its calls are mapped by configuration and the
// maker's table alone. A call makes no request it didn't make before.
func (s *Service) effortFor(u effUpstream, model string) *EffortRecord {
	if e, ok := lookupModel(u.Reasoning, model); ok && e.Levels != nil {
		return effortOf(u, model, nil)
	}
	var extra map[string]json.RawMessage
	if t, err := s.target(u); err == nil {
		e, _, _ := s.models.peek(u.Name, t.BaseURL+"|"+hint(t.Key), s.now())
		for _, m := range e.models {
			if m.ID == model {
				extra = m.Extra
				break
			}
		}
	}
	return effortOf(u, model, extra)
}

// effortSuggestion is the member of a model in GET /v1/models naming what
// xbind's table says of it on its maker's own API, where this upstream is
// not that API (the model is undescribed here: an admin may adopt it).
const effortSuggestion = "xbin_effort_suggestion"

// The members of a model in GET /v1/models that say its context window
// (the connector's own, over whatever the upstream's object calls it) and
// whether the connector could read what its upstream says of it.
const (
	memberWindow     = "contextWindow"
	memberWindowFrom = "contextWindowFrom"
	memberDescribed  = "described"
)

// Where a model's window comes from (contextWindowFrom).
const (
	WindowFromAdmin    = "admin"    // the upstream's windows table (an admin's, or the host's file)
	WindowFromUpstream = "upstream" // the upstream's own model list
)

// windowOf is model's context window on u and where it comes from: the
// upstream's windows table (keyed like prices), else what the upstream's
// own object of it says (own nil: its list doesn't have it). 0: not known.
func windowOf(u effUpstream, model string, own *sdkllm.Model) (int, string) {
	if n, ok := lookupModel(u.Windows, model); ok && n > 0 {
		return n, WindowFromAdmin
	}
	if own != nil {
		if n := own.ContextWindow(); n > 0 {
			return n, WindowFromUpstream
		}
	}
	return 0, ""
}

// modelMeta is what a listed model's aliases carry of it.
type modelMeta struct {
	effort      json.RawMessage
	window      int
	from        string
	undescribed bool
}

// put writes m's window and described members into extra (a copy the
// caller owns): the connector's own, never an upstream's.
func (m modelMeta) put(extra map[string]json.RawMessage) {
	delete(extra, memberWindowFrom)
	delete(extra, memberDescribed)
	if m.window > 0 {
		extra[memberWindow] = json.RawMessage(strconv.Itoa(m.window))
		extra[memberWindowFrom], _ = json.Marshal(m.from)
	} else {
		delete(extra, memberWindow)
	}
	if m.undescribed {
		extra[memberDescribed] = json.RawMessage("false")
	}
}

// listModels is GET /v1/models for snap: every upstream's models as
// "<upstream>/<model>" (the upstream's own model object kept, so context
// sizes and the like pass through), then the aliases and the default
// models as aliases. errs says which upstream's list couldn't be read;
// notRead which upstreams never answered a list for want of an answer
// (sorted): what they would say of a model is not known yet.
//
// A model's window is the connector's member contextWindow, with
// contextWindowFrom: the upstream's windows table ("admin"), over what the
// upstream's own object says ("upstream"); neither when nothing says one.
// A model of a not-read upstream without the table's window carries
// described: false — never true, absent in every other case — so a
// consumer tells "its provider doesn't say" from "not read yet".
func (s *Service) listModels(ctx context.Context, snap *snapshot, c Caller) (sdkllm.ModelList, map[string]string, []string) {
	names := snap.upstreamNames()
	results := make([]ownList, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = s.upstreamModels(ctx, snap.upstreams[name])
		}()
	}
	wg.Wait()
	list := sdkllm.ModelList{Object: "list", Data: []sdkllm.Model{}}
	errs := map[string]string{}
	var notRead []string
	unread := map[string]bool{}
	listing := c
	listing.Listing = true           // the policy is asked what to show, not whether a call runs (Caller.Listing)
	listed := map[string]modelMeta{} // a listed model's effort and window, by its public name: its aliases carry them too
	for i, name := range names {
		u := snap.upstreams[name]
		if results[i].err != "" {
			errs[name] = results[i].err
		}
		if results[i].notRead() {
			notRead = append(notRead, name)
			unread[name] = true
		}
		for _, m := range results[i].models {
			if m.ID == "" || s.refusedByPolicy(listing, u, m.ID) {
				continue
			}
			// what the connector knows of its reasoning (D249): the upstream's own effort member is replaced by
			// the record made of it, the configuration's and xbind's table — or removed when nothing of it is
			// a record (callers read only the connector's); a table match on another than the maker's API is a
			// suggestion, apart
			rec, suggest := effortInfo(u, m.ID, m.Extra)
			var meta modelMeta
			meta.window, meta.from = windowOf(u, m.ID, &m)
			meta.undescribed = unread[name] && meta.window == 0
			_, rawEffort := m.Extra["effort"]
			_, rawWindow := m.Extra[memberWindow]
			_, rawFrom := m.Extra[memberWindowFrom]
			_, rawDescribed := m.Extra[memberDescribed]
			if rec != nil || suggest != nil || rawEffort || m.Extra[effortSuggestion] != nil || meta.window > 0 || meta.undescribed || rawWindow || rawFrom || rawDescribed {
				extra := make(map[string]json.RawMessage, len(m.Extra)+4) // the cached object is never written
				maps.Copy(extra, m.Extra)
				delete(extra, "effort")
				delete(extra, effortSuggestion)
				if rec != nil {
					extra["effort"] = rec.listing()
					meta.effort = extra["effort"]
				}
				if suggest != nil {
					extra[effortSuggestion] = suggest.listing()
				}
				meta.put(extra)
				m.Extra = extra
			}
			listed[publicName(u, m.ID)] = meta
			m.ID = publicName(u, m.ID)
			if m.Object == "" {
				m.Object = "model"
			}
			if m.OwnedBy == "" {
				m.OwnedBy = name
			}
			list.Data = append(list.Data, m)
		}
	}
	alias := func(id, target string) {
		u, m, err := snap.resolve(target)
		if err != nil || s.refusedByPolicy(listing, u, m) {
			return
		}
		a := sdkllm.Model{ID: id, Object: "model", OwnedBy: "alias", AliasOf: publicName(u, m)}
		meta, ok := listed[a.AliasOf]
		if !ok { // a model its upstream doesn't list: what configuration and the table say
			if rec := effortOf(u, m, nil); rec != nil {
				meta.effort = rec.listing()
			}
			meta.window, meta.from = windowOf(u, m, nil)
			meta.undescribed = unread[u.Name] && meta.window == 0
		}
		if meta.effort != nil || meta.window > 0 || meta.undescribed {
			a.Extra = map[string]json.RawMessage{}
			if meta.effort != nil {
				a.Extra["effort"] = meta.effort
			}
			meta.put(a.Extra)
		}
		list.Data = append(list.Data, a)
	}
	for _, a := range slices.Sorted(maps.Keys(snap.aliases)) {
		if a != AliasAny {
			alias(a, snap.aliases[a])
		}
	}
	if snap.defaults.Model != "" {
		alias(pseudoUpstream+"/"+RoleDefault, snap.defaults.Model)
	}
	for _, r := range slices.Sorted(maps.Keys(snap.defaults.Roles)) {
		alias(pseudoUpstream+"/"+r, snap.defaults.Roles[r])
	}
	return list, errs, notRead
}

// RoleModelWindow is the model a role resolves to ("<upstream>/<model>";
// "" when none does) and its context window as GET /v1/models says it —
// the upstream's windows table, else its own list (0: unknown) — what an
// admin's view of the workspace agent's context budget is computed for
// (D246; delegation.EffectiveBudget). It may ask the upstream for its list
// (cached).
func (s *Service) RoleModelWindow(ctx context.Context, role string) (string, int) {
	snap := s.current()
	if ready(snap) != nil {
		return "", 0
	}
	u, m, err := snap.resolve(pseudoUpstream + "/" + role)
	if err != nil {
		return "", 0
	}
	if n, from := windowOf(u, m, nil); from == WindowFromAdmin {
		return publicName(u, m), n
	}
	own := s.upstreamModels(ctx, u)
	for i := range own.models {
		if own.models[i].ID == m {
			n, _ := windowOf(u, m, &own.models[i]) // the SDK's reading: the agent template's own (llm_providers.go)
			return publicName(u, m), n
		}
	}
	return publicName(u, m), 0
}
