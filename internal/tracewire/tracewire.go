// Package tracewire is the seam every server of the agent trace protocol
// (docs/protocol/trace.md, D354) meets at: one read, named, with its
// request object, answered with the read's answer or a refusal. The same
// call travels as an HTTP route (xbind's and an agent-template
// instance's), as an ACP extension method (_xbin/trace/<read>) and as a
// Go call inside xbind, so a route that serves several kinds of session
// picks a Source and relays, and never re-shapes an answer.
//
// The shapes themselves are data: web/trace/model/shapes.js is the table,
// sdk/acp/testdata/trace/shapes.json its copy for Go and Swift, and
// golden.json every read's answer for one trajectory.
package tracewire

import (
	"context"
	"encoding/json"
	"net/http"
)

// The reads (shapes.json "reads"). Analyses are started and read through
// the last three; a source that keeps none refuses them as Unsupported.
const (
	ReadHead     = "head"
	ReadCalls    = "calls"
	ReadCall     = "call"
	ReadParts    = "parts"
	ReadBody     = "body"
	ReadSteps    = "steps"
	ReadSearch   = "search"
	ReadFindings = "findings"
	ReadAnalyses = "analyses"
	ReadAnalyse  = "analyse"
	ReadAnalysis = "analysis"
)

// Reads lists every read, in the protocol page's order.
var Reads = []string{ReadHead, ReadCalls, ReadCall, ReadParts, ReadBody, ReadSteps, ReadSearch, ReadFindings, ReadAnalyses, ReadAnalyse, ReadAnalysis}

// Known reports whether read is one of the protocol's.
func Known(read string) bool {
	for _, r := range Reads {
		if r == read {
			return true
		}
	}
	return false
}

// MaxAnswer is the bound on one answer's bytes (shapes.json "limits"): a
// source pages or ranges so that it never exceeds it, and a relay refuses
// an answer that does as TooLarge rather than passing it on.
const MaxAnswer = 1 << 20

// The refusal codes (the ErrCode enum).
const (
	BadRequest  = "bad_request"
	NotFound    = "not_found"
	Forbidden   = "forbidden"
	Gone        = "gone"
	TooLarge    = "too_large"
	Unsupported = "unsupported"
	// Unavailable: the source can't serve the read now — the workspace's
	// vault is sealed and what it reads is sealed under it — ask again
	// later (503).
	Unavailable = "unavailable"
)

// Error is a refused read (the TraceError shape).
type Error struct {
	Message string `json:"error"`          // what is wrong, a sentence
	Code    string `json:"code"`           // which
	Docs    string `json:"docs,omitempty"` // where to read more
}

func (e *Error) Error() string { return e.Message }

// Errorf is a refusal with code.
func Errorf(code, msg string) *Error { return &Error{Message: msg, Code: code} }

// HTTPStatus is the status a refusal travels with over HTTP.
func (e *Error) HTTPStatus() int {
	switch e.Code {
	case BadRequest:
		return http.StatusBadRequest
	case Forbidden:
		return http.StatusForbidden
	case NotFound:
		return http.StatusNotFound
	case Gone:
		return http.StatusGone
	case TooLarge:
		return http.StatusRequestEntityTooLarge
	case Unsupported:
		return http.StatusNotImplemented
	case Unavailable:
		return http.StatusServiceUnavailable
	}
	return http.StatusInternalServerError
}

// Source serves the reads of one trajectory to a reader who was already
// admitted to it: who may read is decided before a Source is handed out,
// never inside one.
type Source interface {
	// Read answers read for its request object (nil or "{}" when the read
	// takes none): the read's answer shape as JSON, at most MaxAnswer
	// bytes, or a refusal.
	Read(ctx context.Context, read string, req json.RawMessage) (json.RawMessage, *Error)
}

// SourceFunc is a Source that is one function.
type SourceFunc func(ctx context.Context, read string, req json.RawMessage) (json.RawMessage, *Error)

func (f SourceFunc) Read(ctx context.Context, read string, req json.RawMessage) (json.RawMessage, *Error) {
	return f(ctx, read, req)
}
