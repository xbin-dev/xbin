// ws_xbin_http.go — wsXbin over xbind's delegation (ws_xbin.go): the SDK's
// delegate client (xbin.AsPerson: this partition's token under the delegate
// scheme, no redirects followed), every call in the context of the
// conversation's agent session (xbin.InAgentSession: xbind judges the call
// by that handle's scope and model). The one file that knows xbind's
// routes and shapes for the workspace agent (docs/protocol/delegation.md,
// agents.md, code.md, preview.md): a shape that moves is fixed here.
//
// Reads are bounded: an answer is cut at wsReadMax before it is decoded or
// handed on. A route this xbind doesn't serve answers errWsUnavailable, so
// a tool can say "not available here" instead of failing.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// wsReadMax is the most of one answer that is read.
const wsReadMax = 1 << 20

// wsHTTP is xbind's delegate API as the person. via is nil but in a test,
// which points it at a made-up xbind.
type wsHTTP struct{ via *http.Client }

// do makes one delegate call. path is the whole path from /api on.
func (h wsHTTP) do(ctx context.Context, sid, method, path string, body []byte, ctype string, hdr map[string]string) (*http.Response, error) {
	if err := wsLookRefused(ctx, method, path); err != nil { // a sub-agent's call: reads alone (ws_kids.go)
		return nil, err
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	if sid != "" {
		ctx = xbin.InAgentSession(ctx, sid) // the conversation this call is for
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://xbin"+path, rd)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", orStr(ctype, "application/json"))
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	if h.via != nil {
		return h.via.Do(req)
	}
	return xbin.AsPerson().Do(req)
}

// refused is resp as an error: nil for 2xx, errWsUnavailable for a route
// xbind answers "not implemented", else the SDK's *DelegateError.
func (wsHTTP) refused(resp *http.Response) error {
	if resp.StatusCode/100 == 2 {
		return nil
	}
	err := xbin.DelegateRefusal(resp) // reads and closes the body
	var de *xbin.DelegateError
	if errors.As(err, &de) && de.Refusal == "" && (de.Status == http.StatusNotImplemented || de.Status == http.StatusMethodNotAllowed) {
		return fmt.Errorf("%w (%s)", errWsUnavailable, resp.Request.URL.Path)
	}
	return err
}

// get decodes a JSON read of xbind's API into out.
func (h wsHTTP) get(ctx context.Context, sid, path string, out any) error {
	return h.json(ctx, sid, http.MethodGet, path, nil, out)
}

func (h wsHTTP) json(ctx context.Context, sid, method, path string, in, out any) error {
	var body []byte
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return err
		}
	}
	resp, err := h.do(ctx, sid, method, path, body, "", nil)
	if err != nil {
		return err
	}
	if err := h.refused(resp); err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, wsReadMax)).Decode(out)
}

// missing: err says xbind has no such route (an older xbind, or one still
// being built) — the caller may compose the answer another way.
func wsMissing(err error) bool {
	var de *xbin.DelegateError
	return errors.Is(err, errWsUnavailable) || (errors.As(err, &de) && de.Refusal == "" && de.Status == http.StatusNotFound)
}

// --- handles -----------------------------------------------------------------------

const wsSessionsPath = "/api/xbin/delegate/sessions"

// filled is h with its connection's org rows: a session's own answer
// carries the totals only.
func (h wsHTTP) filled(ctx context.Context, out wsHandle, err error) (wsHandle, error) {
	if err != nil {
		return out, err
	}
	if c, _, cerr := h.Connection(ctx, out.ID, ""); cerr == nil {
		out.Connection = c
	}
	return out, nil
}

func (h wsHTTP) OpenSession(ctx context.Context, scope *wsScope, model string) (wsHandle, error) {
	var out wsHandle
	return h.filled(ctx, out, h.json(ctx, "", http.MethodPost, wsSessionsPath, map[string]any{"scope": scope, "model": model}, &out))
}

func (h wsHTTP) Session(ctx context.Context, sid string) (wsHandle, error) {
	var out wsHandle
	err := h.get(ctx, sid, wsSessionsPath+"/"+url.PathEscape(sid), &out)
	return h.filled(ctx, out, err)
}

func (h wsHTTP) UpdateSession(ctx context.Context, sid string, ch wsHandleChange) (wsHandle, error) {
	in := map[string]any{}
	if ch.SetScope {
		in["scope"] = ch.Scope
	}
	if ch.Model != "" {
		in["model"] = ch.Model
	}
	var out wsHandle
	err := h.json(ctx, sid, http.MethodPatch, wsSessionsPath+"/"+url.PathEscape(sid), in, &out)
	var de *xbin.DelegateError
	if errors.As(err, &de) && errors.Is(err, xbin.ErrModelTaint) {
		return out, &wsTaintError{Model: ch.Model, Orgs: de.Orgs, Reason: de.Reason}
	}
	return h.filled(ctx, out, err)
}

// Allows asks whether the session's model is allowed by every one of orgs.
func (h wsHTTP) Allows(ctx context.Context, sid string, orgs []string) (bool, map[string]string, error) {
	var out struct {
		Allowed bool              `json:"allowed"`
		Reasons map[string]string `json:"reasons"`
	}
	if err := h.json(ctx, sid, http.MethodPost, wsSessionsPath+"/"+url.PathEscape(sid)+"/allows", map[string]any{"orgs": orgs}, &out); err != nil {
		return false, nil, err
	}
	return out.Allowed, out.Reasons, nil
}

// Taint records that the conversation holds data of orgs.
func (h wsHTTP) Taint(ctx context.Context, sid string, orgs []string) error {
	return h.json(ctx, sid, http.MethodPost, wsSessionsPath+"/"+url.PathEscape(sid)+"/taint", map[string]any{"orgs": orgs}, nil)
}

func (h wsHTTP) CloseSession(ctx context.Context, sid string) error {
	return h.json(ctx, sid, http.MethodDelete, wsSessionsPath+"/"+url.PathEscape(sid), nil, nil)
}

func (h wsHTTP) Connection(ctx context.Context, sid, whatIf string) (wsConnection, *wsWhatIf, error) {
	p := wsSessionsPath + "/" + url.PathEscape(sid) + "/connection"
	if whatIf != "" {
		p += "?whatIf=" + url.QueryEscape(whatIf)
	}
	// xbind's view also lists the connected tiles by name; the totals and
	// the org rows are all that is kept
	var out struct {
		wsConnection
		WhatIf *wsWhatIf `json:"whatIf"`
	}
	err := h.get(ctx, sid, p, &out)
	return out.wsConnection, out.WhatIf, err
}

// Models: the connector is this component's own binding (its `llm` slot),
// not a delegate route — the catalog and the agent role's default are read
// as the component (llm_providers.go).
func (wsHTTP) Models(ctx context.Context) (wsModels, error) {
	out := wsModels{Default: wsHTTP{}.DefaultModel(ctx)}
	cat := fullCatalog(ctx)
	if cat == nil {
		return out, nil
	}
	for _, m := range cat.Models {
		wm := wsModel{ID: m.Ref, Name: m.ID}
		if w := remembered(m.Ref, windowIn(cat, m.Ref)); w.From != "" { // the picker's rows say each model's window (D332)
			wm.Window, wm.WindowFrom = w.Tokens, w.From
		}
		if up, _, ok := strings.Cut(m.ID, "/"); ok { // the connector's "<upstream>/<model>"
			wm.Upstream = up
		}
		if m.Private != nil { // only when the connector's list says
			wm.Private, wm.Where = m.Private, wsWhere(*m.Private)
		}
		out.Models = append(out.Models, wm)
	}
	return out, nil
}

// DefaultModel is Models' Default alone (wsDefaultModel, ws_boot.go).
func (wsHTTP) DefaultModel(ctx context.Context) string {
	return orStr(preferredModel(ctx, "agent"), wsRoleModel)
}

func (h wsHTTP) State(ctx context.Context) (wsState, error) {
	var out wsState
	return out, h.get(ctx, "", "/api/xbin/delegate/state", &out)
}

// --- looking ---------------------------------------------------------------------

// Map is xbind's compact map of what the person sees, within the session's
// scope and the orgs' rules, with each tile's own status line (the tiles'
// reports) beside it.
func (h wsHTTP) Map(ctx context.Context, sid string) (wsMap, error) {
	var raw struct {
		Tiles []struct {
			Tile, Title, Kind, State, Agent string
			Orgs                            []string
			TileAgents                      int  `json:"tileAgents"`
			PRs                             int  `json:"prs"`
			MCP                             bool `json:"mcp"`
		} `json:"tiles"`
		Screens       []wsScreen `json:"screens"`
		OwnScreensOff bool       `json:"ownScreensOff"`
		Orgs          []wsOrg    `json:"orgs"`
	}
	if err := h.get(ctx, sid, "/api/xbin/delegate/map", &raw); err != nil {
		return wsMap{}, err
	}
	var rep struct {
		Statuses map[string]struct{ Level, Message string } `json:"statuses"`
	}
	_ = h.get(ctx, sid, "/api/xbin/tile-report", &rep) // best effort: a map without status lines is still a map
	out := wsMap{Orgs: raw.Orgs, Screens: raw.Screens, OwnScreensOff: raw.OwnScreensOff}
	for _, t := range raw.Tiles {
		tile := wsTile{Path: t.Tile, Title: t.Title, Kind: t.Kind, Orgs: t.Orgs, Status: t.State, Agent: orStr(t.Agent, "full"), Running: t.TileAgents > 0, MCP: t.MCP, PRs: t.PRs}
		if st, ok := rep.Statuses[t.Tile]; ok && st.Message != "" {
			tile.Report = st.Level + ": " + st.Message
		}
		out.Tiles = append(out.Tiles, tile)
	}
	return out, nil
}

// Tile is one tile of the map with its runtime state and what xbind flags.
func (h wsHTTP) Tile(ctx context.Context, sid, tile string) (wsTile, error) {
	m, err := h.Map(ctx, sid)
	if err != nil {
		return wsTile{}, err
	}
	var out *wsTile
	for i := range m.Tiles {
		if m.Tiles[i].Path == tile {
			out = &m.Tiles[i]
		}
	}
	if out == nil {
		return wsTile{}, &xbin.DelegateError{Status: 403, Refusal: "tile", Message: "no such tile for this session: it isn't there, your person can't read it, or it isn't connected"}
	}
	var st struct {
		Backend struct {
			State string `json:"state"`
		} `json:"backend"`
		Alerts []json.RawMessage `json:"alerts"`
	}
	if err := h.get(ctx, sid, "/api/xbin/tile-status?component="+url.QueryEscape(tile), &st); err == nil {
		if st.Backend.State != "" {
			out.Status = st.Backend.State
		}
		for _, a := range st.Alerts {
			var s string
			if json.Unmarshal(a, &s) != nil {
				var o struct{ Kind, Message string }
				_ = json.Unmarshal(a, &o)
				s = strings.TrimSpace(o.Kind + ": " + o.Message)
			}
			out.Alerts = append(out.Alerts, s)
		}
	}
	return *out, nil
}

func (h wsHTTP) Logs(ctx context.Context, sid, tile string, lines int) (string, error) {
	resp, err := h.do(ctx, sid, http.MethodGet, "/api/xbin/logs?component="+url.QueryEscape(tile)+"&tail=65536", nil, "", nil)
	if err != nil {
		return "", err
	}
	if err := h.refused(resp); err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	ls := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if lines > 0 && len(ls) > lines {
		ls = ls[len(ls)-lines:]
	}
	return strings.Join(ls, "\n"), nil
}

// The docs reads need no handle (an agent can read them before it has one).
func (h wsHTTP) DocsSearch(ctx context.Context, sid, q string, limit int) ([]wsDocHit, error) {
	var out struct {
		Results []struct{ Path, Title, Section, Heading, Snippet string } `json:"results"`
	}
	err := h.get(ctx, sid, "/api/xbin/docs/search?q="+url.QueryEscape(clip(q, 200))+"&limit="+strconv.Itoa(limit), &out)
	hits := make([]wsDocHit, 0, len(out.Results))
	for _, r := range out.Results {
		hits = append(hits, wsDocHit{Path: r.Path, Section: r.Section, Title: orStr(r.Heading, r.Title), Snippet: r.Snippet})
	}
	return hits, err
}

func (h wsHTTP) DocsPage(ctx context.Context, sid, path, section string) (wsDocPage, error) {
	var raw struct {
		Path, Title, Markdown string
		Truncated             bool
		Sections              []struct{ Section, Heading string }
	}
	if err := h.get(ctx, sid, "/api/xbin/docs/page?path="+url.QueryEscape(path)+"&section="+url.QueryEscape(section), &raw); err != nil {
		return wsDocPage{}, err
	}
	out := wsDocPage{Path: raw.Path, Title: raw.Title, Text: raw.Markdown}
	if raw.Truncated {
		out.Text += "\n\n(the page is longer: read it a section at a time)"
	}
	for _, s := range raw.Sections {
		out.Sections = append(out.Sections, s.Section)
	}
	return out, nil
}

func (h wsHTTP) CodeTree(ctx context.Context, sid, tile string) ([]wsCodeFile, error) {
	var out struct {
		Files []wsCodeFile `json:"files"`
	}
	err := h.get(ctx, sid, "/api/xbin/code/tree?component="+url.QueryEscape(tile), &out)
	return out.Files, err
}

func (h wsHTTP) CodeFile(ctx context.Context, sid, tile, file string) (wsCodeText, error) {
	var out wsCodeText
	return out, h.get(ctx, sid, "/api/xbin/code/file?component="+url.QueryEscape(tile)+"&file="+url.QueryEscape(file), &out)
}

func (h wsHTTP) PRs(ctx context.Context, sid, tile, state string) ([]wsPR, error) {
	var out struct {
		PRs []wsPR `json:"prs"`
	}
	err := h.getUpTo(ctx, sid, "/api/xbin/code/prs?brief=1&target="+url.QueryEscape(tile)+"&state="+url.QueryEscape(state), wsPRJSONMax, &out)
	return out.PRs, err
}

func (h wsHTTP) PR(ctx context.Context, sid, tile string, n int) (wsPR, error) {
	var out wsPR
	return out, h.getUpTo(ctx, sid, "/api/xbin/code/pr?target="+url.QueryEscape(tile)+"&n="+strconv.Itoa(n), wsPRJSONMax, &out)
}

func (h wsHTTP) PRSeries(ctx context.Context, sid, tile string, n int) (string, error) {
	resp, err := h.do(ctx, sid, http.MethodGet, "/api/xbin/code/pr/series?target="+url.QueryEscape(tile)+"&n="+strconv.Itoa(n), nil, "", nil)
	if err != nil {
		return "", err
	}
	if err := h.refused(resp); err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, wsPRSeriesMax))
	return strings.ToValidUTF8(string(raw), "\uFFFD"), err
}

// getUpTo is get for an answer that may be larger than wsReadMax.
func (h wsHTTP) getUpTo(ctx context.Context, sid, path string, most int64, out any) error {
	resp, err := h.do(ctx, sid, http.MethodGet, path, nil, "", nil)
	if err != nil {
		return err
	}
	if err := h.refused(resp); err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(io.LimitReader(resp.Body, most)).Decode(out)
}

// --- one call ----------------------------------------------------------------------

func (h wsHTTP) Call(ctx context.Context, sid string, c wsCall) (wsAnswer, error) {
	hdr := map[string]string{}
	if c.DryRun {
		hdr["X-XBin-Dry-Run"] = "1"
	}
	if c.Ticket != "" {
		hdr["X-XBin-Ticket"] = c.Ticket
	}
	resp, err := h.do(ctx, sid, c.Method, c.Path, c.Body, c.ContentType, hdr)
	if err != nil {
		return wsAnswer{}, err
	}
	if c.DryRun {
		if err := h.refused(resp); err != nil {
			return wsAnswer{}, err
		}
		defer resp.Body.Close()
		var d wsDry
		if err := json.NewDecoder(io.LimitReader(resp.Body, wsReadMax)).Decode(&d); err != nil {
			return wsAnswer{}, err
		}
		// A dry run xbind answers with allowed: false carries the refusal in
		// words — `refusal` is the sentence of the tile's or its org's rule,
		// with no code and no `error` (every other refusal is a 403, above).
		// Here it is a refusal like the others: the code "tile", the words
		// in Error.
		if !d.Allowed && d.Error == "" && d.Refusal != "" {
			d.Error, d.Refusal = d.Refusal, orStr(d.RefusalCode, "tile")
		}
		return wsAnswer{Status: resp.StatusCode, Dry: &d}, nil
	}
	// xbind's own refusal (a code) is an error; a tile's own answer, whatever
	// its status, is the call's result
	if resp.StatusCode/100 != 2 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		var b struct{ Refusal string }
		_ = json.Unmarshal(raw, &b)
		if b.Refusal != "" || strings.HasPrefix(c.Path, "/api/xbin/") {
			// all of xbind's refusal, as the SDK reads it — an approved start that didn't open says whether the
			// person can try it again (retry) and why (cause "limit", D321), which the conversation is told
			return wsAnswer{}, xbin.DelegateRefusal(&http.Response{StatusCode: resp.StatusCode, Header: resp.Header, Body: io.NopCloser(bytes.NewReader(raw))})
		}
		return wsAnswer{Status: resp.StatusCode, Type: resp.Header.Get("Content-Type"), Body: raw}, nil
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, wsReadMax))
	return wsAnswer{Status: resp.StatusCode, Type: resp.Header.Get("Content-Type"), Body: raw, Under: resp.Header.Get("X-XBin-Under")}, nil
}

func (h wsHTTP) Ask(ctx context.Context, sid string, c wsCall, summary string) (wsRequest, error) {
	in := map[string]any{"method": c.Method, "path": c.Path, "summary": summary} // the path as it will be sent
	if len(c.Body) > 0 {
		in["bodyBase64"] = c.Body // []byte marshals as standard base64
	}
	if c.ContentType != "" {
		in["contentType"] = c.ContentType
	}
	if c.Path == "/api/xbin/term/sessions" {
		// this backend knows a start that failed for a reason not the agent's: it waits for its person's Try
		// again, and makes the same start when told (D250 review L3) — an older one gets the open's answer
		in["knows"] = []string{"retry"}
	}
	var raw wsRequestWire
	err := h.replacing(ctx, sid, in, h.Withdraw, func() error {
		return h.json(ctx, sid, http.MethodPost, wsFilingPath(ctx, "/api/xbin/delegate/requests"), in, &raw) // a turn's: announced at its end (D383)
	})
	if err != nil {
		return wsRequest{}, err
	}
	return raw.request(), nil
}

// replacing files in (a request's body or a proposal's) with file, as a
// replacement of what ctx names (wsReplacingRef; D265): replaces rides the
// body, and xbind withdraws the old one in the same step. An xbind before
// that answers the field with its 400 (its strict "need {…}" without it):
// then the old one is withdrawn first (withdraw) and the new one filed
// after — never both waiting, in two steps.
func (h wsHTTP) replacing(ctx context.Context, sid string, in map[string]any, withdraw func(ctx context.Context, sid, id string) error, file func() error) error {
	id := wsReplacesOf(ctx)
	if id == "" {
		return file()
	}
	in["replaces"] = id
	err := file()
	if !wsNoReplaces(err) {
		return err
	}
	delete(in, "replaces")
	if err := withdraw(ctx, sid, id); err != nil {
		return err
	}
	return file()
}

// wsNoReplaces: err is an xbind from before D265 refusing replaces — its
// body is read strictly, and its 400 lists the fields it takes without it.
func wsNoReplaces(err error) bool {
	var de *xbin.DelegateError
	return errors.As(err, &de) && de.Refusal == "" && de.Status == http.StatusBadRequest &&
		strings.Contains(de.Message, "need {") && !strings.Contains(de.Message, "replaces")
}

// wsRequestWire is a request as xbind writes it (its times are RFC 3339).
type wsRequestWire struct {
	ID         string         `json:"id"`
	Kind       string         `json:"kind"`
	State      string         `json:"state"`
	Grant      string         `json:"grant"`
	Tile       string         `json:"tile"`
	Tiles      []string       `json:"tiles"`
	Preview    map[string]any `json:"preview"`
	Expires    json.RawMessage
	Decided    json.RawMessage
	Via        string     `json:"decidedVia"`
	Chosen     *wsChosen  `json:"chosen"`
	Failure    *wsFailure `json:"failure"`
	AnnounceBy json.RawMessage
}

func (w wsRequestWire) request() wsRequest {
	return wsRequest{ID: w.ID, Kind: w.Kind, State: w.State, Grant: w.Grant, Tile: w.Tile, Tiles: w.Tiles, Preview: w.Preview, Expires: wireUnix(w.Expires),
		Decided: wireUnix(w.Decided), Via: w.Via, Chosen: w.Chosen, Failure: w.Failure, AnnounceBy: wireUnix(w.AnnounceBy)}
}

// Standing lists the person's standing approvals.
func (h wsHTTP) Standing(ctx context.Context, sid string) ([]wsStanding, error) {
	var raw struct {
		Approvals []struct {
			ID, Tile, Scope, Method, Path, Request string
			Until                                  json.RawMessage
		} `json:"approvals"`
	}
	if err := h.get(ctx, sid, "/api/xbin/delegate/approvals", &raw); err != nil {
		return nil, err
	}
	out := make([]wsStanding, 0, len(raw.Approvals))
	for _, a := range raw.Approvals {
		st := wsStanding{ID: a.ID, Tile: a.Tile, Scope: a.Scope, Method: a.Method, Path: a.Path, Request: a.Request, Until: wireUnix(a.Until)}
		out = append(out, st)
	}
	return out, nil
}

func (h wsHTTP) Request(ctx context.Context, sid, id string) (wsRequest, error) {
	var raw wsRequestWire
	if err := h.get(ctx, sid, "/api/xbin/delegate/requests/"+url.PathEscape(id), &raw); err != nil {
		return wsRequest{}, err
	}
	return raw.request(), nil
}

func (h wsHTTP) Withdraw(ctx context.Context, sid, id string) error {
	return h.json(ctx, sid, http.MethodDelete, "/api/xbin/delegate/requests/"+url.PathEscape(id), nil, nil)
}

// WithdrawSet withdraws a proposal only while it is still proposed
// (?open=1: a decided plan's waiting line is never cancelled by it).
func (h wsHTTP) WithdrawSet(ctx context.Context, sid, id string) error {
	return h.json(ctx, sid, http.MethodDelete, "/api/xbin/delegate/changesets/"+url.PathEscape(id)+"?open=1", nil, nil)
}

// Announce: the turn that filed these ended (D383, ws_announce.go).
func (h wsHTTP) Announce(ctx context.Context, sid string, requests, changesets []string) (wsAnnounced, error) {
	var out wsAnnounced
	err := h.json(ctx, sid, http.MethodPost, "/api/xbin/delegate/announce", map[string][]string{"requests": requests, "changesets": changesets}, &out)
	return out, err
}

// --- tile agents -------------------------------------------------------------------

// startCall is a's start as xbind's session directory takes it: the tile,
// the brief as the session's first prompt (bound into the ticket, shown by
// xbind, sent by xbind), a name, and the harness only when the person
// picked one. Never a mode, a network or an option.
func (wsHTTP) startCall(a wsAgentStart) wsCall {
	in := map[string]any{"cwd": a.Tile, "kind": "agent"}
	if a.Resume != "" {
		in["resume"] = a.Resume
	} else {
		if a.Brief != "" { // xbind writes it, and the person's review says so
			in["brief"] = map[string]string{"template": a.Brief}
		} else {
			in["prompt"] = a.Prompt
		}
		if a.Name != "" {
			in["name"] = a.Name
		}
		if a.Harness != "" { // the agent's suggestion (D250): the person picks on the approval
			in["provider"] = a.Harness
		}
		if a.Model != "" {
			in["model"] = a.Model
		}
		if a.Mode != "" {
			in["mode"] = a.Mode
		}
		if a.Continue != "" {
			in["continue"] = a.Continue
		}
		if len(a.Tiles) > 1 { // (a resume is on the tiles it had: xbind's record)
			in["tiles"], in["reasons"] = a.Tiles, a.Reasons
		}
	}
	body, _ := json.Marshal(in)
	return wsCall{Method: http.MethodPost, Path: "/api/xbin/term/sessions", Body: body, ContentType: "application/json"}
}

// StartDefaults reads what a start in tile resolves to.
func (h wsHTTP) StartDefaults(ctx context.Context, sid, tile string, others ...string) (wsStartDefaults, error) {
	var out wsStartDefaults
	q := "?tile=" + url.QueryEscape(tile)
	for _, t := range others {
		q += "&tiles=" + url.QueryEscape(t)
	}
	if err := h.get(ctx, sid, "/api/xbin/delegate/start-defaults"+q, &out); err != nil {
		return out, err
	}
	out.Tile = orStr(out.Tile, tile)
	def, _ := out.of(out.Harness)
	out.Mode, out.Asks, out.Net, out.Ticket = def.Mode, def.Asks, def.Net, def.NeedsTicket
	return out, nil
}

// wsDefaultsFresh is how long xbind's start-defaults for a tile are used
// to name the harness of the tile agents running there (named) before they
// are read again; wsDefaultsSeen what was last read, per conversation and
// tile. The brief's card always reads them anew (StartDefaults).
const wsDefaultsFresh = 30 * time.Second

var wsDefaultsSeen sync.Map // sid + "\x00" + tile → wsDefaultsAt

type wsDefaultsAt struct {
	d  wsStartDefaults
	at time.Time
}

// named fills what xbind says of a's harness — GET /delegate/start-defaults
// for its tile, the row of a's provider: the name people call it, and
// whether the mode the session is in asks its person before it acts. This
// backend keeps no catalog of harnesses: a harness xbind doesn't list for
// the tile (its rules moved, the read was refused) has no name here (the
// caller keeps the one it had, or shows the id), and a mode that isn't the
// one xbind names for the harness isn't known to ask.
func (h wsHTTP) named(ctx context.Context, sid string, a wsAgent) wsAgent {
	said := a.Asks // xbind's own word on the session, where its read carried one (the compact read: D251)
	a.Name, a.Asks = "", false
	if a.Provider == "" || a.Tile == "" {
		return a
	}
	key := sid + "\x00" + a.Tile
	var d wsStartDefaults
	if c, ok := wsDefaultsSeen.Load(key); ok && time.Since(c.(wsDefaultsAt).at) < wsDefaultsFresh {
		d = c.(wsDefaultsAt).d
	} else {
		var err error
		if d, err = h.StartDefaults(ctx, sid, a.Tile); err != nil {
			return a
		}
		wsDefaultsSeen.Range(func(k, v any) bool { // what went stale goes: a closed conversation's entries don't stay
			if time.Since(v.(wsDefaultsAt).at) >= wsDefaultsFresh {
				wsDefaultsSeen.Delete(k)
			}
			return true
		})
		wsDefaultsSeen.Store(key, wsDefaultsAt{d, time.Now()})
	}
	if hn, ok := d.of(a.Provider); ok {
		// only the mode xbind names as asking asks (its ask or plan mode); a
		// session whose mode isn't known isn't known to ask
		a.Name, a.Asks = orStr(hn.Name, hn.ID), said || hn.Asks && a.Mode != "" && a.Mode == hn.Mode
	}
	return a
}

func (h wsHTTP) AskAgentStart(ctx context.Context, sid string, a wsAgentStart, summary string) (wsRequest, error) {
	return h.Ask(ctx, sid, h.startCall(a), summary)
}

// AgentStart opens the session. xbind sends the brief itself, as the
// session's first prompt.
func (h wsHTTP) AgentStart(ctx context.Context, sid string, a wsAgentStart, ticket string, dry bool) (wsAgent, *wsDry, error) {
	c := h.startCall(a)
	c.Ticket, c.DryRun = ticket, dry
	ans, err := h.Call(ctx, sid, c)
	if err == nil && dry && ans.Dry != nil && !ans.Dry.Allowed && ans.Dry.RefusalCode == "" { // an xbind that names no code
		// a start refused whatever approves it carries xbind's sentence only;
		// it has two reasons (docs/protocol/delegation.md §Dry run): a first
		// prompt that begins with a harness command, or the conversation's
		// taint — told apart by the one this side can see
		ans.Dry.Refusal = wsStartRefusal(a.Prompt)
	}
	if err != nil || dry {
		return wsAgent{}, ans.Dry, err
	}
	var out wsSessionWire
	if err := json.Unmarshal(ans.Body, &out); err != nil || out.ID == "" {
		return wsAgent{}, nil, fmt.Errorf("xbin started the session but its answer couldn't be read")
	}
	ag := out.agent()
	ag.Mine = true
	if ag.Tile == "" {
		ag.Tile = a.Tile
	}
	return h.named(ctx, sid, ag), nil, nil
}

// wsStartRefusal is the code of a start's dry-run refusal: "command" for a
// first prompt that begins with "/", else "taint".
func wsStartRefusal(prompt string) string {
	if strings.HasPrefix(strings.TrimSpace(prompt), "/") {
		return "command"
	}
	return "taint"
}

func (wsHTTP) createCall(t wsTileCreate) wsCall {
	body, _ := json.Marshal(map[string]any{"source": t.Template, "path": t.Path})
	return wsCall{Method: http.MethodPost, Path: "/api/xbin/templates/new", Body: body, ContentType: "application/json"}
}

func (h wsHTTP) AskTileCreate(ctx context.Context, sid string, t wsTileCreate, summary string) (wsRequest, error) {
	return h.Ask(ctx, sid, h.createCall(t), summary)
}

func (h wsHTTP) TileCreate(ctx context.Context, sid string, t wsTileCreate, ticket string, dry bool) (string, *wsDry, error) {
	c := h.createCall(t)
	c.Ticket, c.DryRun = ticket, dry
	ans, err := h.Call(ctx, sid, c)
	if err != nil || dry {
		return "", ans.Dry, err
	}
	var out struct {
		Path string `json:"path"`
	}
	_ = json.Unmarshal(ans.Body, &out)
	return orStr(out.Path, t.Path), nil, nil
}

// wsSessionWire is a session row of xbind's directory. Turn and Last are
// the compact read's, for the caller's own agent sessions: the prompts it
// took so far and the last line it wrote since its last prompt.
type wsSessionWire struct {
	ID, Cwd, Kind, Provider, Mode, Status, Origin, Name string
	Tiles                                               []string // every tile of one on several (ws_several.go)
	Was                                                 string   // the session it was before it was given more tiles
	Resumed                                             bool     // …with its conversation
	Model                                               string
	Continued                                           bool // a start its person chose to continue this session with (D250)
	// Asks: xbind's word that the session's mode asks its person before it
	// acts (the compact read's "asks", D251) — the default mode doesn't,
	// so a session its person put in an asking mode is known by this
	Asks                     bool
	Returned                 []wsReturned
	Pending, Questions, Turn int
	Last                     string
	// NeedsSignin: its coding agent is signed out and waits for its
	// person's sign-in — xbind holds the brief until they did (D267)
	NeedsSignin bool
	// for an id no longer live (the compact read with ids): status "ended",
	// and by what — "exit", or "restart" when xbind has no record of an end
	EndedBy string
}

// endedBy is "restart" when xbind has no record of the session's end: its
// own restart cut the session off.
func (w wsSessionWire) endedBy() string {
	if w.Status == "ended" && w.EndedBy == "restart" {
		return "restart"
	}
	return ""
}

// agent is the row as a tile agent. Its harness's name and whether its
// mode asks are not the row's to say: named reads them from xbind.
func (w wsSessionWire) agent() wsAgent {
	a := wsAgent{ID: w.ID, Tile: w.Cwd, Provider: w.Provider, Mode: w.Mode, Status: wsAgentStatus(w.Status), Pending: w.Pending, Questions: w.Questions,
		Turn: w.Turn, Last: w.Last, Origin: w.Origin, Mine: w.Origin == "agent", EndedBy: w.endedBy(), Model: w.Model, Continued: w.Continued, Returned: w.Returned,
		Asks: w.Asks, NeedsSignin: w.NeedsSignin, Tiles: w.Tiles, Was: w.Was, Resumed: w.Resumed}
	if w.Status == "waiting_permission" && !a.waits() {
		a.Pending = 1
	}
	if a.NeedsSignin {
		a.Waiting = wsSigninWait // waiting, not failed: the turn it was refused is held, and goes in once its person signed in
		if a.Status == "failed" {
			a.Status = "idle"
		}
	}
	return a
}

// wsAgentStatus is xbind's session status in the agent's five words.
func wsAgentStatus(s string) string {
	switch s {
	case "starting":
		return "starting"
	case "running", "cancelling", "waiting_permission":
		return "running"
	case "idle":
		return "idle"
	case "error":
		return "failed"
	case "exited", "":
		return "ended"
	}
	return s
}

// Agents are the tile agents this agent started for the person.
func (h wsHTTP) Agents(ctx context.Context, sid string) ([]wsAgent, error) {
	var rows []wsSessionWire
	if err := h.get(ctx, sid, "/api/xbin/term/sessions?origin=agent&compact=1", &rows); err != nil {
		return nil, err
	}
	var out []wsAgent
	for _, r := range rows {
		if r.Kind == "agent" {
			out = append(out, h.named(ctx, sid, r.agent()))
		}
	}
	return out, nil
}

// Agent is where one tile agent stands. Its status, the turns it took and
// its last line are xbind's compact read of the session directory — which,
// asked about an id that left the directory, says how it ended: by its own
// exit, or by an xbind restart (no record of an end). Asked only about a
// session this agent started: for an id that never existed xbind would
// answer "restart" too. What a waiting session waits for is in the
// session's own read, made only then.
func (h wsHTTP) Agent(ctx context.Context, sid, id string) (wsAgent, error) {
	var rows []wsSessionWire
	if err := h.get(ctx, sid, "/api/xbin/term/sessions?origin=agent&compact=1&ids="+url.QueryEscape(id), &rows); err != nil {
		return wsAgent{}, err
	}
	var row *wsSessionWire
	for i := range rows {
		if rows[i].ID == id {
			row = &rows[i]
		}
	}
	if row == nil {
		return wsAgent{ID: id, Status: "ended"}, nil
	}
	a := row.agent()
	if row.Kind == "" { // not in the live directory any more
		a.Status = "ended"
		return a, nil
	}
	a = h.named(ctx, sid, a)
	if !a.waits() || a.NeedsSignin { // (what it waits for is its person's sign-in: nothing more to read)
		return a, nil
	}
	var out struct {
		Permissions []struct {
			ToolCall struct{ Title string } `json:"toolCall"`
		} `json:"permissions"`
		Elicitations []struct{ Message string } `json:"elicitations"`
	}
	if err := h.get(ctx, sid, "/api/xbin/term/sessions/"+url.PathEscape(id), &out); err != nil {
		return a, nil // it waits; for what is read next time
	}
	switch {
	case len(out.Elicitations) > 0:
		a.Waiting = out.Elicitations[0].Message
	case len(out.Permissions) > 0:
		a.Waiting = "permission: " + out.Permissions[0].ToolCall.Title
	}
	return a, nil
}

// messageCall is a message to session id as a request binds it and its
// ticket's call sends it: the same bytes (D250).
func messageCall(id, text string) wsCall {
	body, _ := json.Marshal(map[string]any{"text": text})
	return wsCall{Method: http.MethodPost, Path: "/api/xbin/term/sessions/" + url.PathEscape(id) + "/queue", Body: body, ContentType: "application/json"}
}

func (h wsHTTP) AskMessage(ctx context.Context, sid, id, text, summary string) (wsRequest, error) {
	return h.Ask(ctx, sid, messageCall(id, text), summary)
}

func (h wsHTTP) AgentSayTicket(ctx context.Context, sid, id, text, ticket string) (string, error) {
	c := messageCall(id, text)
	c.Ticket = ticket
	ans, err := h.Call(ctx, sid, c)
	if err != nil {
		return "", err
	}
	var out struct {
		Outcome string `json:"outcome"`
	}
	_ = json.Unmarshal(ans.Body, &out)
	return out.Outcome, nil
}

func (h wsHTTP) AgentSay(ctx context.Context, sid, id, text string) (string, error) {
	var out struct {
		Outcome string `json:"outcome"`
	}
	err := h.json(ctx, sid, http.MethodPost, "/api/xbin/term/sessions/"+url.PathEscape(id)+"/queue", map[string]any{"text": text}, &out)
	return out.Outcome, err
}

// AgentNudge is POST /delegate/term-sessions/{id}/nudge (D334): the
// preset's name and nothing else — xbind writes the words.
func (h wsHTTP) AgentNudge(ctx context.Context, sid, id, preset string, dry bool) (wsNudged, error) {
	var out wsNudged
	body := map[string]any{"preset": preset}
	if dry {
		body["dryRun"] = true
	}
	err := h.json(ctx, sid, http.MethodPost, "/api/xbin/delegate/term-sessions/"+url.PathEscape(id)+"/nudge", body, &out)
	if wsMissing(err) {
		var de *xbin.DelegateError
		if errors.As(err, &de) && de.Refusal == "" { // an xbind before presets: no such route
			return out, errWsUnavailable
		}
	}
	return out, err
}

func (h wsHTTP) AgentCancel(ctx context.Context, sid, id string) error {
	return h.json(ctx, sid, http.MethodPost, "/api/xbin/term/sessions/"+url.PathEscape(id)+"/cancel", nil, nil)
}

// --- the person's open sessions (D321) ------------------------------------------------

func (h wsHTTP) TermSessions(ctx context.Context, sid string) (wsOpenSessions, error) {
	var out wsOpenSessions
	err := h.get(ctx, sid, "/api/xbin/delegate/term-sessions", &out)
	return out, err
}

// wsEndPath is the end's route; endCall the call as a request binds it and
// its ticket's call makes it: the same bytes.
const wsEndPath = "/api/xbin/delegate/term-sessions/end"

func endCall(e wsEnd) wsCall {
	body, _ := json.Marshal(e)
	return wsCall{Method: http.MethodPost, Path: wsEndPath, Body: body, ContentType: "application/json"}
}

func (h wsHTTP) EndSessions(ctx context.Context, sid string, e wsEnd, ticket string, dry bool) (wsEnded, *wsDry, error) {
	c := endCall(e)
	c.Ticket, c.DryRun = ticket, dry
	ans, err := h.Call(ctx, sid, c)
	if err != nil || dry {
		return wsEnded{}, ans.Dry, err
	}
	var out wsEnded
	if err := json.Unmarshal(ans.Body, &out); err != nil {
		return wsEnded{}, nil, fmt.Errorf("xbin ended the sessions but its answer couldn't be read")
	}
	return out, nil, nil
}

func (h wsHTTP) AskEnd(ctx context.Context, sid string, e wsEnd, summary string) (wsRequest, error) {
	return h.Ask(ctx, sid, endCall(e), summary)
}

// AgentReport folds the tail of a session's log — live, or its history once
// it ended — into what its last turn left. Patches and file contents in the
// log are never copied: a change is its path and line counts.
// wsReportPages bounds how far back a report reads for its turn's start
// (pages of 400 events); wsReportCommands is how many commands it lists.
const (
	wsReportPages    = 12
	wsReportCommands = 20
)

// wsLogPageMax bounds one page of a session's log as the report reads it.
// A page is cut from xbind's log of the session, which keeps at most 8 MiB
// of events (live, and the history it saves) — and keeps what a coding
// agent's tools returned as they came: a screenshot it looked at is an
// image content block, its bytes in base64, so one page is megabytes where
// the agent looked at pictures. The read decodes event by event and keeps
// only the report's fields (wsLogData), so a page this big costs one
// event's bytes at a time.
const wsLogPageMax = 24 << 20

// wsLogEvent is one event of a session's log as the report reads it.
type wsLogEvent struct {
	Type string    `json:"type"`
	Data wsLogData `json:"data"`
}

// wsLogData is what the report reads of an event's data, every type's
// fields in one (docs/protocol/agents.md §Agent session events): a
// message's role and text, a tool call's id, title, kind, status and exit
// code, a change's paths and line counts, a turn's end. Everything else an
// event carries — content blocks, a command's output, patches, raw input
// and output — is skipped by the decoder, never kept.
type wsLogData struct {
	Role, Text, Parent      string
	From                    string // whose words a prompt is: "xbin", its own after a turn (a tile that doesn't build)
	Steered                 bool
	ID, Title, Kind, Status string
	ExitCode                *int `json:"exitCode"`
	Changes                 []struct {
		Tile, Path string // Tile: of a session on several tiles
		Add, Del   int
	} `json:"changes"`
	Turn       int
	StopReason string `json:"stopReason"`
}

// wsLogPage is a page of the log: its events, whether older ones are
// kept (and from where to ask for them), and — read from xbind's history
// of an ended session — that session's record.
type wsLogPage struct {
	Events     []wsLogEvent
	HasOlder   bool
	NextBefore int
	Meta       *wsHistoryMeta
}

// wsHistoryMeta is what the report reads of a past session's record (the
// history route's meta): whether its coding agent can reopen it, and an
// xbind's word on why a resume wouldn't find it (D271's resumeGone).
type wsHistoryMeta struct {
	Loadable   bool   `json:"loadable"`
	ResumeGone string `json:"resumeGone"`
}

// errWsLogCut: a page of the log could not be read whole.
var errWsLogCut = errors.New("the log could not be read")

// logPage reads one page of the log at path, event by event (wsLogData).
// A page's shape is xbind's (live: {events, hasOlder, nextBefore, …};
// history: the same with meta — an xbind that pages no history answers
// {meta, events} whole); an event whose fields are not the shapes the
// report knows is read past. What ends the page early — a cut answer, one
// past wsLogPageMax, a body that isn't JSON — is an error that says which.
func (h wsHTTP) logPage(ctx context.Context, sid, path string) (wsLogPage, error) {
	var p wsLogPage
	resp, err := h.do(ctx, sid, http.MethodGet, path, nil, "", nil)
	if err != nil {
		return p, err
	}
	if err := h.refused(resp); err != nil {
		return p, err
	}
	defer resp.Body.Close()
	body := &io.LimitedReader{R: resp.Body, N: wsLogPageMax}
	dec := json.NewDecoder(body)
	cut := func(err error) (wsLogPage, error) {
		switch {
		case body.N <= 0:
			return p, fmt.Errorf("%w: a page of it is over %d MiB", errWsLogCut, wsLogPageMax>>20)
		case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
			return p, fmt.Errorf("%w: xbin's answer ended in the middle (%d events in)", errWsLogCut, len(p.Events))
		}
		return p, fmt.Errorf("%w: xbin's answer isn't a page of events (%v)", errWsLogCut, err)
	}
	if t, err := dec.Token(); err != nil {
		return cut(err)
	} else if t != json.Delim('{') {
		return cut(fmt.Errorf("it begins with %v", t))
	}
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return cut(err)
		}
		var derr error
		switch k {
		case "events":
			if t, err := dec.Token(); err != nil || t != json.Delim('[') {
				if err == nil && t == nil { // null: no events
					continue
				}
				return cut(orErr(err, fmt.Errorf("events is %v", t)))
			}
			for dec.More() {
				var ev wsLogEvent
				// a field of another shape than the report's (a number where it reads a string) leaves the
				// event's other fields read, and the decoder past it
				if err := dec.Decode(&ev); err != nil && !errors.As(err, new(*json.UnmarshalTypeError)) {
					return cut(err)
				}
				p.Events = append(p.Events, ev)
			}
			_, derr = dec.Token() // ]
		case "hasOlder":
			derr = dec.Decode(&p.HasOlder)
		case "nextBefore":
			derr = dec.Decode(&p.NextBefore)
		case "meta":
			p.Meta = &wsHistoryMeta{}
			derr = dec.Decode(p.Meta)
		default: // the fold's state, the cursors: small, and not the report's
			var skip json.RawMessage
			derr = dec.Decode(&skip)
		}
		if derr != nil && !errors.As(derr, new(*json.UnmarshalTypeError)) {
			return cut(derr)
		}
	}
	return p, nil
}

// orErr is err, or else when err is nil.
func orErr(err, otherwise error) error {
	if err != nil {
		return err
	}
	return otherwise
}

// errWsNoTranscript: the session is not live and xbind keeps no transcript
// of it — it ended before it took a prompt, or xbind stopped without saving
// it (killed, or crashed).
var errWsNoTranscript = errors.New("xbin keeps no transcript of this session")

func (h wsHTTP) AgentReport(ctx context.Context, sid, id string) (wsAgentReport, error) {
	var rep wsAgentReport
	base := "/api/xbin/term/sessions/" + url.PathEscape(id) + "/events"
	page, err := h.logPage(ctx, sid, base+"?limit=400")
	if err != nil {
		var de *xbin.DelegateError
		if !errors.As(err, &de) || de.Status != http.StatusNotFound {
			return rep, err
		}
		base = "/api/xbin/agent/history/" + url.PathEscape(id) + "/events"
		if page, err = h.logPage(ctx, sid, base+"?limit=400"); err != nil {
			if errors.As(err, &de) && de.Status == http.StatusNotFound && de.Refusal == "" {
				return rep, fmt.Errorf("%w (%s)", errWsNoTranscript, de.Message)
			}
			return rep, err
		}
		rep.Ended = true
		if page.Meta != nil {
			rep.Resume = &wsResume{Loadable: page.Meta.Loadable, Gone: page.Meta.ResumeGone}
		}
	}
	// The report is of the session's last turn — from its last prompt on. The tail page alone often
	// doesn't reach back to it: an agent that writes its answer token by token (Codex) fills 400 events
	// with the answer, and its commands and file changes are in the pages before (the feedback run,
	// 2026-11-17: "Files changed: none reported" of a turn that changed two). Read back to the prompt.
	prompted := func(evs []wsLogEvent) bool {
		for _, ev := range evs {
			if ev.Type == "message.delta" && ev.Data.Role == "user" && !ev.Data.Steered && ev.Data.From != wsFromXbin {
				return true
			}
		}
		return false
	}
	events := page.Events
	for n := 0; page.HasOlder && page.NextBefore > 0 && !prompted(events) && n < wsReportPages; n++ {
		older, err := h.logPage(ctx, sid, fmt.Sprintf("%s?before=%d&limit=400", base, page.NextBefore))
		if err != nil || len(older.Events) == 0 {
			break // (what was read stands: the report of what is in it)
		}
		events, page = append(older.Events, events...), older
	}
	var text strings.Builder
	files := map[string]wsFileStat{}
	// a command is a tool.call (its title and kind) and the tool.update that ends it (its exit code): two
	// events for most agents, one for some
	type call struct {
		title, kind string
		told        bool
	}
	calls := map[string]*call{}
	for _, ev := range events {
		d := ev.Data
		switch ev.Type {
		case "message.delta":
			switch {
			case d.Role == "user" && !d.Steered && d.From == wsFromXbin: // xbind told it what doesn't run: the same work goes on
				if s := strings.TrimSpace(text.String()); s != "" {
					rep.Before = s
				}
				rep.Told = d.Text
				text.Reset()
			case d.Role == "user" && !d.Steered: // a new prompt: what came before is an earlier turn's
				rep.Told, rep.Before = "", ""
				text.Reset()
				rep.Verified, files, calls = nil, map[string]wsFileStat{}, map[string]*call{}
			case d.Role == "user":
			case d.Parent == "":
				text.WriteString(d.Text)
			}
		case "tool.call", "tool.update":
			if ev.Type == "tool.call" {
				text.Reset() // the answer is what it said after its last call
			}
			c := calls[d.ID]
			if c == nil {
				c = &call{}
				calls[d.ID] = c
			}
			if d.Title != "" {
				c.title = d.Title
			}
			if d.Kind != "" {
				c.kind = d.Kind
			}
			if c.kind == "execute" && d.ExitCode != nil && c.title != "" && !c.told {
				c.told = true
				rep.Verified = append(rep.Verified, fmt.Sprintf("%s → exit %d", clip(oneLineTitle(c.title), 160), *d.ExitCode))
			}
		case "files.changed":
			for _, c := range d.Changes {
				f := files[c.Tile+"\x00"+c.Path]
				f.Tile, f.Path, f.Add, f.Del = c.Tile, c.Path, f.Add+c.Add, f.Del+c.Del
				files[c.Tile+"\x00"+c.Path] = f
			}
		case "turn.end":
			rep.Turn, rep.Status = d.Turn, d.StopReason
		case "status":
			if d.Status == "running" || d.Status == "starting" {
				rep.Status = "running"
			}
		}
	}
	if n := len(rep.Verified); n > wsReportCommands { // the last ones: the checks come after the looking around
		rep.Verified = append([]string{fmt.Sprintf("(%d earlier commands not shown)", n-wsReportCommands)}, rep.Verified[n-wsReportCommands:]...)
	}
	rep.Answer = strings.TrimSpace(text.String())
	for _, f := range files {
		rep.Files = append(rep.Files, f)
	}
	sort.Slice(rep.Files, func(i, j int) bool { return rep.Files[i].at() < rep.Files[j].at() })
	return rep, nil
}

func (h wsHTTP) Templates(ctx context.Context, sid string) ([]wsTemplate, error) {
	var rows []struct{ ID, Title, Description string }
	if err := h.get(ctx, sid, "/api/xbin/templates", &rows); err != nil {
		return nil, err
	}
	out := make([]wsTemplate, 0, len(rows))
	for _, r := range rows {
		out = append(out, wsTemplate{ID: r.ID, Name: r.Title, Description: r.Description})
	}
	return out, nil
}

// --- admin change sets, previews ---------------------------------------------------

func (h wsHTTP) Propose(ctx context.Context, sid, title string, items []xbin.Change) (wsChangeSet, error) {
	return h.propose(ctx, sid, "/api/xbin/delegate/changesets", title, items)
}

func (h wsHTTP) ProposePlan(ctx context.Context, sid, title string, items []xbin.Change) (wsChangeSet, error) {
	return h.propose(ctx, sid, "/api/xbin/delegate/plans", title, items)
}

func (h wsHTTP) propose(ctx context.Context, sid, path, title string, items []xbin.Change) (wsChangeSet, error) {
	var out wsChangeSet
	in := map[string]any{"title": title, "items": items}
	return out, h.replacing(ctx, sid, in, h.WithdrawSet, func() error { return h.json(ctx, sid, http.MethodPost, wsFilingPath(ctx, path), in, &out) }) // a turn's: announced at its end (D383)
}

// DescribePlan asks xbind to describe a plan and propose nothing (dryRun).
// An xbind that doesn't know the flag proposes it: that plan is withdrawn
// at once — a dry run never leaves something in front of a person.
func (h wsHTTP) DescribePlan(ctx context.Context, sid, title string, items []xbin.Change) (wsChangeSet, error) {
	var out struct {
		wsChangeSet
		DryRun      bool   `json:"dryRun"`
		Refusal     string `json:"refusal"`
		RefusalCode string `json:"refusalCode"`
	}
	if err := h.json(ctx, sid, http.MethodPost, "/api/xbin/delegate/plans", map[string]any{"title": title, "items": items, "dryRun": true}, &out); err != nil {
		if wsNoDryRun(err) {
			return wsChangeSet{}, fmt.Errorf("%w (this xbind describes no plan without proposing it)", errWsUnavailable)
		}
		return wsChangeSet{}, err
	}
	if !out.DryRun && out.ID != "" { // an xbind that read past the field proposed it: withdrawn
		_ = h.json(ctx, sid, http.MethodDelete, "/api/xbin/delegate/changesets/"+url.PathEscape(out.ID), nil, nil)
		return wsChangeSet{}, errWsUnavailable
	}
	if out.RefusalCode == "limit" { // a start line would meet a limit on open sessions: what its proposal would answer (D329)
		return wsChangeSet{}, &xbin.DelegateError{Status: http.StatusConflict, Refusal: "limit", Message: out.Refusal}
	}
	return out.wsChangeSet, nil
}

// wsNoDryRun: err is how an xbind from before plans had a dry run answers
// one — its body is read strictly, so the field it doesn't know is a 400
// whose sentence lists the fields it does ("need {title, items: […]}",
// without dryRun). Nothing was proposed; the caller says the dry run in
// its own words. A newer xbind's 400 names dryRun, or is about a line.
func wsNoDryRun(err error) bool {
	var de *xbin.DelegateError
	return errors.As(err, &de) && de.Refusal == "" && de.Status == http.StatusBadRequest &&
		strings.Contains(de.Message, "need {title, items") && !strings.Contains(de.Message, "dryRun")
}

func (h wsHTTP) ChangeSet(ctx context.Context, sid, id string) (wsChangeSet, error) {
	var out wsChangeSet
	return out, h.get(ctx, sid, "/api/xbin/delegate/changesets/"+url.PathEscape(id), &out)
}

func (h wsHTTP) ChangeSets(ctx context.Context, sid string) ([]wsChangeSet, error) {
	var out struct {
		Changesets []wsChangeSet `json:"changesets"`
	}
	return out.Changesets, h.get(ctx, sid, "/api/xbin/delegate/changesets", &out)
}

// Preview is one tile as its person sees it, read-only. It needs no
// ticket, counts against the person's preview limits and waits its turn in
// their line past them (D270); the picture stays
// with xbind's answer — a model is given the text.
func (h wsHTTP) Preview(ctx context.Context, sid string, p wsPreviewAsk) (wsPreview, error) {
	in := map[string]any{"tile": p.Tile}
	if p.At != "" {
		in["at"] = p.At
	}
	if p.Phone {
		in["viewport"] = map[string]int{"width": 390, "height": 844}
	}
	var raw struct {
		OK                           bool
		Notice, Title, Snapshot, PNG string
		Note, Error                  string
		Clipped                      bool
		Console, PageErrors          []json.RawMessage
		RequestsFailed               []struct {
			URL, Method, Error string
			Status             int
		} `json:"requestsFailed"`
	}
	err := h.json(ctx, sid, http.MethodPost, "/api/xbin/preview", in, &raw)
	var de *xbin.DelegateError
	if errors.As(err, &de) && de.Refusal == "" && (de.Status == http.StatusServiceUnavailable || de.Status == http.StatusNotFound) {
		return wsPreview{}, fmt.Errorf("%w: %s", errWsUnavailable, orStr(de.Message, "previews are off here"))
	}
	if err != nil {
		return wsPreview{}, err
	}
	out := wsPreview{Notice: raw.Notice, Title: raw.Title, Snapshot: raw.Snapshot, Picture: raw.PNG != "", Clipped: raw.Clipped, Note: orStr(raw.Note, raw.Error)}
	line := func(m json.RawMessage) string {
		var s string
		if json.Unmarshal(m, &s) == nil {
			return s
		}
		var o struct{ Type, Text, Message string }
		_ = json.Unmarshal(m, &o)
		return strings.TrimSpace(o.Type + " " + orStr(o.Text, o.Message))
	}
	for _, m := range append(raw.PageErrors, raw.Console...) {
		out.Errors = append(out.Errors, line(m))
	}
	for _, f := range raw.RequestsFailed {
		out.Failed = append(out.Failed, strings.TrimSpace(fmt.Sprintf("%s %s → %s", f.Method, f.URL, orStr(f.Error, strconv.Itoa(f.Status)))))
	}
	return out, nil
}

// wireUnix reads a time xbind wrote as RFC 3339 (or as unix seconds).
func wireUnix(raw json.RawMessage) int64 {
	var n int64
	if json.Unmarshal(raw, &n) == nil {
		return max(n, 0)
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return max(t.Unix(), 0) // Go's zero time: none
		}
	}
	return 0
}
