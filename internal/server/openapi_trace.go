package server

// openapi_trace.go — a tile agent session's trace (D354, traceapi.go;
// docs/protocol/trace.md): endpoints() appends them.

func traceEndpoints() []ep {
	const (
		tag      = "Agent sessions"
		live     = "the session's own person, at terminal level on its tile; never an admin's pass into another person's session, nor view-as (403); another person's session: 404"
		ended    = "terminal-level (own past sessions); never view-as (403)"
		refusal  = " A refusal is a TraceError {error, code: bad_request 400 | not_found 404 | forbidden 403 | gone 410 | too_large 413 | unsupported 501 | unavailable 503, docs}. Answers are at most 1 MiB of JSON (docs/protocol/trace.md: the shapes, their truth, the bounds)."
		analyses = " Analyses (D356): read under the trace's own gate (a reader it refuses gets its refusal); xbind runs each in a hidden session of xbin Agent's analyst mode whose only tools read this one trajectory, checks every citation, and keeps the result where the session's requests are kept — xbin Agent's in the session's own database (written by its own program), a connector capture's sealed beside it. A session nothing captured answers unsupported."
		liveSrc  = " xbin Agent serves its own trace over the session's ACP connection (_xbin/trace/<read>); a coding agent whose model calls the workspace's LLM connector captured, the connector's; any other session answers unsupported (the debugger then draws its event log)."
		endSrc   = " xbin Agent's is read by its program started again in the session's sandbox (its home, its partition — as a resume would open it) in a read-only trace mode: no model, no network, the database read-only; 410 when the home it ran on can't be had now (resumeGone's reasons). A coding agent's, the connector's capture kept with the history; any other answers unsupported."
	)
	reads := "head | calls | parts | steps | search | findings | analyses"
	query := []oapi{
		queryParam("from", "calls, steps, search, findings, analyses: where the page starts", false),
		queryParam("limit", "the page's size, or a part's text range (parts)", false),
		queryParam("fields", "calls: the columns, comma-separated", false),
		queryParam("h", "parts: the parts' hashes, comma-separated (1 to 64)", false),
		queryParam("offset", "parts: where each text starts (UTF-16 units)", false),
		queryParam("kinds", "steps: step kinds; search: part kinds — comma-separated", false),
		queryParam("q", "search: the text to find", false),
	}
	rows := func(base, who, src, id string) []ep {
		p := pathParam("id", id)
		return []ep{
			{"GET", base + "/{read}", tag, "One read of the session's trace", who,
				"The trace protocol's reads (D354): head → Head, calls → CallsPage (the call index, columnar), parts → PartsAnswer, steps → StepsPage, search → SearchAnswer, findings → FindingsAnswer, analyses → AnalysesPage (with the offer: the models the connector offers you here, the budgets). The request object is the query." + src + refusal,
				append([]oapi{p, pathParam("read", reads)}, query...), nil, "the read's answer"},
			{"GET", base + "/call/{n}", tag, "One model call of the session, whole", who,
				"→ Call: its timing, model, usage, attempts, its request's recipe (?from= pages a long one) and what came back." + refusal,
				[]oapi{p, pathParam("n", "the call's number, from 1"), queryParam("from", "the first recipe entry", false)}, nil, "Call"},
			{"GET", base + "/body/{n}", tag, "A model call's body, a byte range of it", who,
				"→ BodyAnswer: bytes [offset, end) of the body that was sent, with the whole body's SHA-256." + refusal,
				[]oapi{p, pathParam("n", "the call's number, from 1"), queryParam("offset", "the first byte", false), queryParam("limit", "bytes (at most 512 KiB)", false), queryParam("wire", "client | upstream", false)}, nil, "BodyAnswer"},
			{"GET", base + "/analyses/{aid}", tag, "One analysis of the session's trace", who,
				"→ Analysis: what it wrote, every citation checked; while it runs, its progress and what it used." + analyses + refusal,
				[]oapi{p, pathParam("aid", "the analysis's id")}, nil, "Analysis"},
			{"POST", base + "/analyses", tag, "Start an analysis of the session's trace", who + "; starting one: the person signed in as themselves",
				"AnalyseReq → AnalysisStarted (its budget: the most it may spend, on your quota on the connector). 413 past the limits on analyses running at once." + analyses + refusal,
				[]oapi{p}, jsonBody("AnalyseReq", oapi{"kind": str("overview | why"), "target": freeSchema("Target"), "question": str("why: the person's question"), "model": str("the model: one the offer lists"),
					"findings": freeSchema("Finding[]")}, "kind", "target"), "AnalysisStarted"},
			{"POST", base + "/analyses/{aid}/stop", tag, "Stop an analysis of the session's trace", who + "; the person signed in as themselves",
				"→ its AnalysisSummary, stopped (an ended one as it ended); its hidden session ends." + refusal,
				[]oapi{p, pathParam("aid", "the analysis's id")}, nil, "AnalysisSummary"},
		}
	}
	return append(rows("/term/sessions/{id}/trace", live, liveSrc, "session id"), rows("/agent/history/{id}/trace", ended, endSrc, "past session id")...)
}
