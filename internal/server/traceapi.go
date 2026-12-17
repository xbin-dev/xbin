package server

// traceapi.go — a tile agent session's trace (D354, docs/protocol/trace.md
// §Transports): the reads of the trace protocol for a live session
// (/term/sessions/<id>/trace/…) and an ended one (/agent/history/<id>/
// trace/…), relayed from the session's tracewire.Source — xbin Agent's own
// over ACP, its program in trace mode for an ended one, the LLM
// connector's capture (term/trace.go, term/tracehist.go) — as they came,
// never re-shaped. A request object travels as the query (arrays
// comma-separated, a part's hashes as h); call and body carry their n in
// the path. A refusal is the protocol's TraceError ({error, code, docs})
// with its code's status.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/tracewire"
)

const traceDocs = "/docs/protocol/trace.md"

func (s *Server) registerTraceAPI() {
	s.RegisterAPI("GET /term/sessions/{id}/trace/{read}", s.apiSessionTrace)
	s.RegisterAPI("GET /term/sessions/{id}/trace/call/{n}", s.apiSessionTrace)
	s.RegisterAPI("GET /term/sessions/{id}/trace/body/{n}", s.apiSessionTrace)
	s.RegisterAPI("GET /term/sessions/{id}/trace/analyses/{aid}", s.apiSessionTrace)
	s.RegisterAPI("POST /term/sessions/{id}/trace/analyses", s.apiSessionTrace)
	s.RegisterAPI("POST /term/sessions/{id}/trace/analyses/{aid}/stop", s.apiSessionTrace)
	s.RegisterAPI("GET /agent/history/{id}/trace/{read}", s.apiHistoryTrace)
	s.RegisterAPI("GET /agent/history/{id}/trace/call/{n}", s.apiHistoryTrace)
	s.RegisterAPI("GET /agent/history/{id}/trace/body/{n}", s.apiHistoryTrace)
	s.RegisterAPI("GET /agent/history/{id}/trace/analyses/{aid}", s.apiHistoryTrace)
	s.RegisterAPI("POST /agent/history/{id}/trace/analyses", s.apiHistoryTrace)
	s.RegisterAPI("POST /agent/history/{id}/trace/analyses/{aid}/stop", s.apiHistoryTrace)
}

// writeTraceErr writes a refusal as the protocol has it.
func writeTraceErr(w http.ResponseWriter, e *tracewire.Error) {
	if e.Docs == "" {
		e.Docs = traceDocs
	}
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, e.HTTPStatus(), e)
}

// apiSessionTrace is a live session's trace: its own person's (term.MayTrace).
func (s *Server) apiSessionTrace(w http.ResponseWriter, r *http.Request) {
	if s.Term == nil {
		writeTraceErr(w, tracewire.Errorf(tracewire.Unsupported, "terminals are not enabled"))
		return
	}
	p := auth.PrincipalOf(r)
	if s.serveAnalyses(w, r, p, false, term.HistoryScope{}) { // the analyses: the same gate, inside (term/analysis.go, D356)
		return
	}
	src, terr := s.Term.SessionTrace(r.Context(), r.PathValue("id"), p)
	if terr != nil {
		writeTraceErr(w, terr)
		return
	}
	s.serveTrace(w, r, p, src)
}

// apiHistoryTrace is an ended session's trace, in the history's own scope
// (historyScope's rule: the caller's own past sessions, on tiles they may
// still open a terminal on).
func (s *Server) apiHistoryTrace(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalOf(r)
	if s.Term == nil || !(p.CanTerminal() || p.Via == "terminal") {
		writeTraceErr(w, tracewire.Errorf(tracewire.Forbidden, "terminal access required"))
		return
	}
	h, id := term.HistoryOf(p), r.PathValue("id")
	if meta, err := s.Term.HistoryMeta(h, id); err == nil && !p.IsAdmin() && !p.CanTerminalTileVia(s.sessionTile(meta.Cwd)) {
		writeTraceErr(w, tracewire.Errorf(tracewire.NotFound, "no such past session")) // the level of the tile it ran on
		return
	}
	if s.serveAnalyses(w, r, p, true, h) { // the analyses: the same gate, inside (term/analysis.go, D356)
		return
	}
	src, terr := s.Term.HistoryTrace(p, h, id)
	if terr != nil {
		writeTraceErr(w, terr)
		return
	}
	s.serveTrace(w, r, p, src)
}

// serveTrace answers one read of src: the request object from the route,
// the answer as the source gave it — but a head's caps.analyse, which is
// xbind's own: whether this reader may start an analysis here.
func (s *Server) serveTrace(w http.ResponseWriter, r *http.Request, p auth.Principal, src tracewire.Source) {
	read, req, terr := traceRequest(r)
	if terr != nil {
		writeTraceErr(w, terr)
		return
	}
	raw, terr := src.Read(r.Context(), read, req)
	if terr == nil && read == tracewire.ReadHead {
		raw = term.PatchCapsAnalyse(raw, s.Term.MayAnalyse(p, src))
	}
	if terr == nil && len(raw) > tracewire.MaxAnswer {
		terr = tracewire.Errorf(tracewire.TooLarge, fmt.Sprintf("the answer is %d bytes, past the bound of %d", len(raw), tracewire.MaxAnswer))
	}
	if terr != nil {
		writeTraceErr(w, terr)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(raw)
}

// traceField is one field of a read's request object as a query carries it.
type traceField struct {
	name, query string
	kind        byte // 'i' an integer, 's' a string, 'l' a list (comma-separated)
}

// traceReqFields are the request objects' fields (shapes.json's *Req
// shapes); n of call and body comes from the path.
var traceReqFields = map[string][]traceField{
	tracewire.ReadHead:     nil,
	tracewire.ReadCalls:    {{"from", "from", 'i'}, {"limit", "limit", 'i'}, {"fields", "fields", 'l'}},
	tracewire.ReadCall:     {{"from", "from", 'i'}},
	tracewire.ReadParts:    {{"hashes", "h", 'l'}, {"offset", "offset", 'i'}, {"limit", "limit", 'i'}},
	tracewire.ReadBody:     {{"offset", "offset", 'i'}, {"limit", "limit", 'i'}, {"wire", "wire", 's'}},
	tracewire.ReadSteps:    {{"from", "from", 'i'}, {"limit", "limit", 'i'}, {"kinds", "kinds", 'l'}},
	tracewire.ReadSearch:   {{"q", "q", 's'}, {"from", "from", 'i'}, {"limit", "limit", 'i'}, {"kinds", "kinds", 'l'}},
	tracewire.ReadFindings: {{"from", "from", 'i'}, {"limit", "limit", 'i'}},
	tracewire.ReadAnalyses: {{"from", "from", 'i'}, {"limit", "limit", 'i'}},
}

// maxAnalyseBody bounds POST …/trace/analyses's body (a question is
// LIMITS.question units at most).
const maxAnalyseBody = 64 << 10

// traceRequest is the read a route names and its request object.
func traceRequest(r *http.Request) (string, json.RawMessage, *tracewire.Error) {
	bad := func(msg string) (string, json.RawMessage, *tracewire.Error) {
		return "", nil, tracewire.Errorf(tracewire.BadRequest, msg)
	}
	path := r.URL.Path
	switch {
	case r.Method == http.MethodPost && r.PathValue("aid") != "": // …/trace/analyses/<aid>/stop
		b, _ := json.Marshal(map[string]string{"id": r.PathValue("aid")})
		return term.ReadStop, b, nil
	case r.Method == http.MethodPost: // …/trace/analyses: the body is the request object
		b, err := io.ReadAll(io.LimitReader(r.Body, maxAnalyseBody+1))
		if err != nil || len(b) > maxAnalyseBody || !json.Valid(b) || !strings.HasPrefix(strings.TrimSpace(string(b)), "{") {
			return bad("the body is the analysis's request: a JSON object, 64 KiB at most")
		}
		return tracewire.ReadAnalyse, b, nil
	case r.PathValue("aid") != "":
		b, _ := json.Marshal(map[string]string{"id": r.PathValue("aid")})
		return tracewire.ReadAnalysis, b, nil
	case r.PathValue("n") != "":
		read := tracewire.ReadCall
		if strings.Contains(path, "/trace/body/") {
			read = tracewire.ReadBody
		}
		n, err := strconv.Atoi(r.PathValue("n"))
		if err != nil || n < 1 {
			return bad("the call's n is a number from 1")
		}
		obj, terr := traceQuery(read, r.URL.Query())
		if terr != nil {
			return "", nil, terr
		}
		obj["n"] = n
		b, _ := json.Marshal(obj)
		return read, b, nil
	}
	read := r.PathValue("read")
	switch read {
	case tracewire.ReadCall, tracewire.ReadBody:
		return bad(read + " names its call in the path: …/trace/" + read + "/<n>")
	case tracewire.ReadAnalyse, tracewire.ReadAnalysis:
		return "", nil, tracewire.Errorf(tracewire.NotFound, "an analysis is …/trace/analyses/<id>; one is started with POST …/trace/analyses")
	}
	if _, ok := traceReqFields[read]; !ok {
		return "", nil, tracewire.Errorf(tracewire.NotFound, "no such read: "+read+" (docs/protocol/trace.md lists them)")
	}
	obj, terr := traceQuery(read, r.URL.Query())
	if terr != nil {
		return "", nil, terr
	}
	if read == tracewire.ReadHead {
		return read, nil, nil
	}
	b, _ := json.Marshal(obj)
	return read, b, nil
}

// traceQuery is a read's request object from its query: the fields the
// read takes (traceReqFields), each as its kind; anything else is left out.
func traceQuery(read string, q url.Values) (map[string]any, *tracewire.Error) {
	obj := map[string]any{}
	for _, f := range traceReqFields[read] {
		if !q.Has(f.query) {
			continue
		}
		v := q.Get(f.query)
		switch f.kind {
		case 'i':
			n, err := strconv.Atoi(v)
			if err != nil {
				return nil, tracewire.Errorf(tracewire.BadRequest, f.query+" is a whole number")
			}
			obj[f.name] = n
		case 's':
			obj[f.name] = v
		case 'l':
			items := []string{}
			for _, it := range strings.Split(v, ",") {
				if it = strings.TrimSpace(it); it != "" {
					items = append(items, it)
				}
			}
			obj[f.name] = items
		}
	}
	return obj, nil
}

// serveAnalyses answers the analyses' reads of a session — analyses,
// analysis, analyse, stop — when the route names one (false otherwise):
// term judges them by the trace's own gate, then the analyses' rules.
func (s *Server) serveAnalyses(w http.ResponseWriter, r *http.Request, p auth.Principal, past bool, h term.HistoryScope) bool {
	read, req, terr := traceRequest(r)
	switch {
	case terr != nil:
		return false // serveTrace says why
	case read != tracewire.ReadAnalyses && read != tracewire.ReadAnalysis && read != tracewire.ReadAnalyse && read != term.ReadStop:
		return false
	}
	raw, terr := s.Term.TraceAnalyses(r.Context(), p, past, h, r.PathValue("id"), read, req)
	if terr == nil && len(raw) > tracewire.MaxAnswer {
		terr = tracewire.Errorf(tracewire.TooLarge, fmt.Sprintf("the answer is %d bytes, past the bound of %d", len(raw), tracewire.MaxAnswer))
	}
	if terr != nil {
		writeTraceErr(w, terr)
		return true
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(raw)
	return true
}
