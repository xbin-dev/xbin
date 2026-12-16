package boot

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/xbin-dev/xbin/internal/agenttrace"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/llm"
	"github.com/xbin-dev/xbin/internal/term"
)

// agenttrace.go — agent sessions' model requests through the LLM
// connector, kept sealed with each session for its person's Diagnose
// context (D354, internal/agenttrace): the store is the connector's
// capture sink and term's LLMCapture. Nothing here walks a directory: the
// store opens a session's file when the session starts or a reader was
// admitted to it.

func (st *State) setupAgentTrace(svc *llm.Service) {
	o := agenttrace.Options{Root: filepath.Join(st.WS, "data", "agent-trace")}
	if b := st.Broker.Barrier(); b != nil { // no vault set up (the plaintext vault mode): nothing is kept
		o.Vault = b
	}
	if us := st.Users; us != nil { // a person's key is their account's: a later account under the id reads none of it
		o.Person = func(id string) (int64, bool) {
			u, ok := us.Get(id)
			return u.Created, ok
		}
	}
	store := agenttrace.New(o)
	st.AgentTrace = store
	svc.SetCapture(store)
	if st.Term != nil {
		st.Term.LLMCapture = traceAdapter{store}
		st.Term.KeepRequests = st.agentPrefs().KeepRequests // the person's own switch (agent prefs keepRequests)
		st.Term.ConnectorTrace = store.Source               // a session's capture for the trace routes, once ConnectorTraceAdmit admitted the reader
	}
}

// traceAdapter is the store as term's LLMCapture.
type traceAdapter struct{ s *agenttrace.Store }

func (a traceAdapter) Open(s term.TraceSession) error {
	return a.s.Open(agenttrace.Session{ID: s.ID, Path: s.Path, User: s.User, Provider: s.Provider, Name: s.Name, Tile: s.Tile,
		Parent: s.Parent, ToolCall: s.ToolCall, Created: s.Created})
}
func (a traceAdapter) Close(id, title string, kept bool) { a.s.Close(id, title, kept) }
func (a traceAdapter) Drop(id, path string)              { a.s.Drop(id, path) }
func (a traceAdapter) Forget(dir string)                 { a.s.Forget(dir) }
func (a traceAdapter) SetPerson(user string, on bool)    { a.s.SetPerson(user, on) }
func (a traceAdapter) Admit(p auth.Principal, id, path string) error {
	err := a.s.Admit(p, id, path)
	if errors.Is(err, agenttrace.ErrNotKept) {
		return fmt.Errorf("%w", term.ErrTraceNotKept)
	}
	return err
}
