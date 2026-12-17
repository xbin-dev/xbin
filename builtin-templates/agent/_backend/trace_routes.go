// trace_routes.go — the trace's routes on a conversation (D354, API.md
// §The trace): GET /runs/{id}/trace/<read> serves the protocol's reads of
// the run's trajectory (its root's), the request object as the query —
// arrays comma-separated, hashes as h, a call's n in the path — under the
// conversation's own access: a viewer reads (raw requests included: what
// the model saw in a conversation they already read), no manager pass into
// another person's private conversation, view-as sees team-visible ones,
// a person's partition and a hosted conversation as the other run routes.
// The workspace agent's are its person's alone (wsMay). Analyses (D356,
// trace_analyses.go): listed and read by whoever reads the conversation,
// started (POST …/analyses) and stopped (POST …/analyses/{aid}/stop) by a
// participant as themselves. Findings answer unsupported: the debugger
// runs the detectors itself.
package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	xbin "github.com/xbin-dev/xbin/sdk"
)

func init() {
	routeTables = append(routeTables, traceRoutes)
	for _, rt := range traceRoutes() {
		wsMay[rt.pattern] = true // the workspace agent's person reads their sessions' traces
		hostedHandlers[rt.pattern] = handleHostedTrace
	}
}

func traceRoutes() []routeDef {
	return []routeDef{
		{"GET /runs/{id}/trace/{read}", needViewer, handleTrace},
		{"GET /runs/{id}/trace/call/{n}", needViewer, handleTrace},
		{"GET /runs/{id}/trace/body/{n}", needViewer, handleTrace},
		{"GET /runs/{id}/trace/analyses/{aid}", needViewer, handleTrace},
		{"POST /runs/{id}/trace/analyses", needParticipant, handleTrace},
		{"POST /runs/{id}/trace/analyses/{aid}/stop", needParticipant, handleTrace},
	}
}

// traceQueryInts and traceQueryLists are the query parameters that are a
// read's numbers and lists; the rest are strings (q, wire).
var (
	traceQueryInts  = map[string]bool{"from": true, "limit": true, "offset": true}
	traceQueryLists = map[string]string{"fields": "fields", "kinds": "kinds", "h": "hashes"}
)

// traceRequest is a route's read and its request object.
func traceRequest(r *http.Request) (string, json.RawMessage, *traceErr) {
	read := r.PathValue("read")
	req := map[string]any{}
	switch {
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/stop"):
		read = "stop"
		req["id"] = r.PathValue("aid")
	case r.Method == http.MethodPost:
		read = "analyse"
	case strings.Contains(r.URL.Path, "/trace/analyses/"):
		read = "analysis"
		req["id"] = r.PathValue("aid")
	case r.PathValue("n") != "":
		n, err := strconv.ParseInt(r.PathValue("n"), 10, 64)
		if err != nil {
			return "", nil, traceRefuse("bad_request", "a call's n is a number")
		}
		read = strings.Split(strings.TrimPrefix(r.URL.Path[strings.Index(r.URL.Path, "/trace/"):], "/trace/"), "/")[0]
		req["n"] = n
	}
	for k, vs := range r.URL.Query() {
		v := vs[0]
		switch {
		case traceQueryInts[k]:
			n, err := strconv.Atoi(v)
			if err != nil {
				return "", nil, traceRefuse("bad_request", "%s is a number", k)
			}
			req[k] = n
		case traceQueryLists[k] != "":
			var list []string
			for _, x := range strings.Split(v, ",") {
				if x = strings.TrimSpace(x); x != "" {
					list = append(list, x)
				}
			}
			req[traceQueryLists[k]] = list
		case k == "q" || k == "wire":
			req[k] = v
		}
	}
	if read == "analyse" { // its request object is the body (AnalyseReq)
		var body json.RawMessage
		if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&body); err != nil {
			return "", nil, traceRefuse("bad_request", "the body: an AnalyseReq as JSON (%v)", err)
		}
		return read, body, nil
	}
	b, _ := json.Marshal(req)
	return read, b, nil
}

func handleTrace(w http.ResponseWriter, r *http.Request) { serveTrace(w, r, agent.db, false) }

// handleHostedTrace serves a hosted conversation's trace from team (its
// guard, hostedGuard, has admitted the caller).
func handleHostedTrace(w http.ResponseWriter, r *http.Request) {
	tv := teamView()
	if tv == nil {
		xbin.WriteError(w, http.StatusServiceUnavailable, "the shared space is being upgraded — try again in a minute")
		return
	}
	serveTrace(w, r, tv.db, true)
}

func serveTrace(w http.ResponseWriter, r *http.Request, db *DB, hosted bool) {
	read, req, terr := traceRequest(r)
	if terr == nil {
		var src *traceSource
		if src, terr = newTraceSource(db, pathID(r), engineName(), true); terr == nil {
			switch read {
			case "analyses", "analyse", "analysis", "stop": // the analyses (trace_analyses.go): who asks matters
				serveAnalyses(w, r, db, src.root, read, req, hosted)
				return
			case "head":
				src.mayAnalyse = db.hasAnalyses() && analysisMayStart(r, hosted).start && agent != nil && agent.eng != nil
			}
			var out json.RawMessage
			if out, terr = src.Read(r.Context(), read, req); terr == nil {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Cache-Control", "no-store")
				_, _ = w.Write(out)
				return
			}
		}
	}
	xbin.WriteJSON(w, terr.httpStatus(), terr)
}

// traceRead is one read of a run's trajectory in this process's database,
// for callers in the process (tile mode's ACP methods).
func traceRead(ctx context.Context, db *DB, run int64, live bool, read string, req json.RawMessage) (json.RawMessage, *traceErr) {
	src, terr := newTraceSource(db, run, engineName(), live)
	if terr != nil {
		return nil, terr
	}
	return src.Read(ctx, read, req)
}
