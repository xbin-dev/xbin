// Package agenttrace keeps what other coding agents sent their models
// through the workspace's LLM connector, for their person's "Diagnose
// context" (D354; docs/protocol/trace.md, docs/llm.md "What is kept"): per
// agent session, the client's request bytes as they arrived and the bytes
// the connector sent on, each as a recipe over a content-addressed store of
// the session's parts, beside each call's timing, attempts and answer.
//
//   - Where: one file per session in xbind's own data directory, beside
//     nothing a sandbox writes — data/agent-trace/, laid out as the
//     session's history entry is under data/agent-history/ (term), and
//     deleted with that entry.
//   - Sealed from the first byte: every frame of content is AES-256-GCM
//     under a key the vault derives for the session's person (seal.go).
//     Nothing of a request is on disk in the clear at any moment; with no
//     vault, nothing is captured; with the vault sealed, nothing is
//     captured or read.
//   - Who reads: the session's own person, in their own session — never an
//     admin through a pass, never someone viewing as them, never a tile's or
//     a session's credential (admit.go).
//   - Never in a call's way: the connector hands a finished call over
//     without waiting; a queue that is full drops it (counted, said), a
//     failure is logged.
//
// xbin Agent's own calls are kept by its engine (the agent template's
// capture): its sessions are not captured here.
package agenttrace

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xbin-dev/xbin/internal/llm"
	"github.com/xbin-dev/xbin/internal/tracewire"
)

// The defaults (unconfirmed by the owner, D354).
const (
	// DefaultMax is a session's capture at most: past it the oldest calls'
	// own parts go (their requests then say so).
	DefaultMax = 64 << 20
	// queueCalls and queueBytes bound what waits to be written; past them a
	// call is dropped (and its numbers said as not kept).
	queueCalls = 256
	queueBytes = 256 << 20
	// workers write captures.
	workers = 2
	// endedFor is how long a session's capture stays at hand after it
	// ended: a call still in flight when it ended lands in it.
	endedFor = 5 * time.Minute
	// knownMax and loadedMax bound what readers' admissions remember and
	// how many ended captures stay loaded.
	knownMax  = 4096
	loadedMax = 4
)

// Ext is a capture file's extension.
const Ext = ".trace"

// Options configure a Store.
type Options struct {
	// Root is data/agent-trace.
	Root  string
	Vault Vault
	// Person answers an account's creation stamp (users.User.Created):
	// what a person's key is derived for. nil, or false: 0.
	Person func(user string) (stamp int64, ok bool)
	// Max is a capture's cap (0: DefaultMax).
	Max int64
	Log *slog.Logger
	Now func() time.Time
}

// Store keeps the captures.
type Store struct {
	o Options

	mu     sync.Mutex
	live   map[string]*capture // sessions running now
	ended  map[string]*capture // …and those that ended within endedFor
	endAt  map[string]time.Time
	known  map[string]string // ended sessions a reader was admitted to: id → file
	loaded map[string]*capture
	order  []string // loaded, oldest first

	amu sync.Mutex // the analyses beside the captures (analyses.go)

	jobs    chan *job
	pending atomic.Int64
	busy    sync.WaitGroup
	closed  atomic.Bool
}

type job struct {
	c    *capture
	call *llm.CapturedCall
	size int64
}

// New makes a store and starts its writers.
func New(o Options) *Store {
	if o.Max <= 0 {
		o.Max = DefaultMax
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	s := &Store{o: o, live: map[string]*capture{}, ended: map[string]*capture{}, endAt: map[string]time.Time{},
		known: map[string]string{}, loaded: map[string]*capture{}, jobs: make(chan *job, queueCalls)}
	for range workers {
		go s.work()
	}
	return s
}

// Session is a new agent session whose model calls are to be kept.
type Session struct {
	ID string
	// Path is its capture's file: under Root, beside where its history
	// entry will be.
	Path string
	// User is the connector's name of its person ("owner": the root
	// token's).
	User     string
	Provider string // its provider id
	Name     string // …as a person reads it ("Codex")
	Tile     string
	Parent   string // the session that started it as its sub-agent
	ToolCall string // …and the tool call that did
	Created  time.Time
}

// ErrNoVault: nothing can be captured here (no vault to seal it with).
var ErrNoVault = errNoVault

// Usable reports whether captures can be kept at all (a vault exists).
func (s *Store) Usable() bool { return s != nil && s.o.Vault != nil && s.o.Vault.Initialized() }

// Open begins the capture of a session: its calls are kept from now on
// (Keeps). ErrNoVault when this workspace has no vault (nothing is kept).
func (s *Store) Open(ss Session) error {
	if !s.Usable() {
		return ErrNoVault
	}
	if !validID(ss.ID) || !s.under(ss.Path) || filepath.Base(ss.Path) != ss.ID+Ext {
		return errors.New("agenttrace: a session's capture is " + Ext + " named by its id, under the store's root")
	}
	stamp := int64(0)
	if s.o.Person != nil && ss.User != "" && ss.User != "owner" {
		stamp, _ = s.o.Person(ss.User)
	}
	c := newCapture(ss.Path, header{V: 1, ID: ss.ID, User: ss.User, Stamp: stamp, Created: ss.Created.UnixMilli()})
	c.meta = meta{Provider: ss.Provider, Name: ss.Name, Tile: ss.Tile, Parent: ss.Parent, ToolCall: ss.ToolCall}
	c.live = true
	c.keep.Store(true)
	s.mu.Lock()
	s.sweep()
	s.live[ss.ID] = c
	parent := s.live[ss.Parent]
	s.mu.Unlock()
	if parent != nil { // the parent's trajectory lists it (Head.sessions)
		s.busy.Add(1)
		go func() {
			defer s.busy.Done()
			parent.mu.Lock()
			defer parent.mu.Unlock()
			if err := parent.event(s.o.Vault, event{T: "child", At: ss.Created.UnixMilli(), ID: ss.ID, Prov: ss.Provider, Tile: ss.Tile, Tool: ss.ToolCall}); err != nil {
				s.o.Log.Debug("agenttrace: a sub-agent session not noted in its parent's capture", "session", ss.Parent, "err", err)
			}
		}()
	}
	return nil
}

// Close ends a session's capture: kept says its history entry was saved
// (else what was kept goes now, as the entry would have); title is the
// session's name then.
func (s *Store) Close(id, title string, kept bool) {
	s.mu.Lock()
	c := s.live[id]
	if c != nil {
		delete(s.live, id)
		s.ended[id], s.endAt[id] = c, s.o.Now()
	}
	s.mu.Unlock()
	if c == nil {
		return
	}
	if !kept {
		c.dropped.Store(true)
	}
	s.busy.Add(1)
	go func() { // never behind a write on the session's way out
		defer s.busy.Done()
		c.mu.Lock()
		defer c.mu.Unlock()
		c.live = false
		if !kept {
			_ = os.Remove(c.path)
			s.dropAnalyses(c.path) // what was written of it goes with it (analyses.go)
			return
		}
		c.flushLost()
		if c.size > 0 {
			if err := c.event(s.o.Vault, event{T: "closed", At: s.o.Now().UnixMilli(), Title: title, Kept: true}); err != nil {
				s.o.Log.Debug("agenttrace: a session's end not noted in its capture", "session", id, "err", err)
			}
		}
	}()
}

// Drop deletes what is kept of session id at path (its history entry was
// deleted, or went past the retention).
func (s *Store) Drop(id, path string) {
	if !s.under(path) {
		return
	}
	s.mu.Lock()
	for _, m := range []map[string]*capture{s.live, s.ended, s.loaded} {
		if c := m[id]; c != nil {
			c.dropped.Store(true)
			delete(m, id)
		}
	}
	delete(s.known, id)
	s.mu.Unlock()
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.o.Log.Warn("agenttrace: a capture not deleted", "session", id, "err", err)
	}
	s.dropAnalyses(path) // its analyses with it (analyses.go)
}

// Forget forgets every capture under dir, which its caller removes whole
// (a partition's history wiped, a person's captures deleted) — with the
// captures' analyses, which live inside it (analyses.go).
func (s *Store) Forget(dir string) {
	dir = filepath.Clean(dir) + string(filepath.Separator)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range []map[string]*capture{s.live, s.ended, s.loaded} {
		for id, c := range m {
			if strings.HasPrefix(c.path, dir) {
				c.dropped.Store(true)
				delete(m, id)
			}
		}
	}
	for id, p := range s.known {
		if strings.HasPrefix(p, dir) {
			delete(s.known, id)
		}
	}
}

// SetPerson turns capture of user's running sessions on or off (their
// preference changed): off keeps nothing more of them.
func (s *Store) SetPerson(user string, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.live {
		if c.hdr.User == user {
			c.keep.Store(on)
		}
	}
}

// ---- the connector's sink (llm.CaptureSink) ----

// Keeps implements llm.CaptureSink.
func (s *Store) Keeps(session string) bool {
	if s == nil || s.closed.Load() {
		return false
	}
	s.mu.Lock()
	c := s.live[session]
	s.mu.Unlock()
	return c != nil && c.keep.Load() && !c.dropped.Load()
}

// Next implements llm.CaptureSink.
func (s *Store) Next(session string) int {
	c := s.at(session)
	if c == nil {
		return 0
	}
	c.nmu.Lock()
	defer c.nmu.Unlock()
	c.nextN++
	return c.nextN
}

// Put implements llm.CaptureSink: never waits.
func (s *Store) Put(call *llm.CapturedCall) {
	if call == nil {
		return
	}
	c := s.at(call.Session)
	if c == nil {
		return
	}
	size := int64(len(call.Client))
	for _, sd := range call.Sends {
		size += int64(len(sd.Body) + len(sd.Answer) + len(sd.AnswerTail))
	}
	if s.closed.Load() || s.pending.Add(size) > queueBytes {
		s.pending.Add(-size)
		c.lose(call)
		return
	}
	s.busy.Add(1)
	select {
	case s.jobs <- &job{c: c, call: call, size: size}:
	default:
		s.busy.Done()
		s.pending.Add(-size)
		c.lose(call)
		s.o.Log.Warn("agenttrace: capture fell behind; a model call of an agent session was not kept", "session", call.Session)
	}
}

// at is session's capture while it runs or just ended.
func (s *Store) at(session string) *capture {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c := s.live[session]; c != nil {
		return c
	}
	return s.ended[session]
}

func (s *Store) work() {
	for j := range s.jobs {
		s.pending.Add(-j.size)
		s.write(j)
		s.busy.Done()
	}
}

func (s *Store) write(j *job) {
	defer func() {
		if p := recover(); p != nil {
			s.o.Log.Error("agenttrace: capture failed", "session", j.call.Session, "panic", p, "stack", string(debug.Stack()))
		}
	}()
	c := j.c
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dropped.Load() {
		return
	}
	c.flushLost()
	if err := c.add(s.o.Vault, j.call); err != nil {
		if errors.Is(err, errSealed) {
			s.o.Log.Debug("agenttrace: the vault is sealed; a model call was not kept", "session", j.call.Session)
		} else {
			s.o.Log.Warn("agenttrace: a model call of an agent session was not kept", "session", j.call.Session, "err", err)
		}
		return
	}
	if c.size > s.o.Max {
		if err := c.shrink(s.o.Vault, s.o.Max*3/4); err != nil {
			s.o.Log.Warn("agenttrace: a capture past its cap not shrunk", "session", j.call.Session, "err", err)
		}
	}
}

// Flush waits, up to d, for what waits to be written (xbind stopping).
func (s *Store) Flush(d time.Duration) {
	done := make(chan struct{})
	go func() { s.busy.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(d):
		s.o.Log.Warn("agenttrace: captures still being written as xbind stops")
	}
}

// Shutdown stops taking calls and waits, up to d, for those taken.
func (s *Store) Shutdown(d time.Duration) {
	s.closed.Store(true)
	s.Flush(d)
}

// sweep forgets sessions that ended long enough ago. s.mu held.
func (s *Store) sweep() {
	now := s.o.Now()
	for id, at := range s.endAt {
		if now.Sub(at) > endedFor {
			delete(s.ended, id)
			delete(s.endAt, id)
		}
	}
}

// under reports a path inside the store's root.
func (s *Store) under(path string) bool {
	if s.o.Root == "" || path == "" {
		return false
	}
	rel, err := filepath.Rel(s.o.Root, filepath.Clean(path))
	return err == nil && rel != "." && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel)
}

// validID reports a session id as xbind makes them: hex.
func validID(id string) bool {
	if len(id) < 8 || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// ---- the readers' side ----

// Admitted remembers where the capture of an ended session a reader was
// admitted to is (term's admission, which knows its history entry): the
// Source of it answers from then on.
func (s *Store) Admitted(id, path string) {
	if !validID(id) || !s.under(path) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.known) >= knownMax {
		clear(s.known)
	}
	s.known[id] = path
}

// Source is the read interface over session id's capture
// (term.Manager.ConnectorTrace): a running session's, or an ended one's a
// reader was admitted to. false: none is kept. It is NOT a gate — who may
// read is decided before it is asked (admit.go, term's admission).
func (s *Store) Source(id string) (tracewire.Source, bool) {
	if s == nil {
		return nil, false
	}
	s.mu.Lock()
	c := s.live[id]
	if c == nil {
		c = s.ended[id]
	}
	path := s.known[id]
	s.mu.Unlock()
	if c != nil {
		c.mu.RLock()
		ok := c.size > 0 && !c.dropped.Load()
		c.mu.RUnlock()
		if !ok {
			return nil, false
		}
		return &source{s: s, c: c}, true
	}
	if path == "" {
		return nil, false
	}
	if _, err := os.Stat(path); err != nil {
		return nil, false
	}
	return &source{s: s, path: path, id: id}, true
}

// loadedCapture is the capture at path, loaded (kept among the few last).
func (s *Store) loadedCapture(id, path string) (*capture, error) {
	s.mu.Lock()
	if c := s.loaded[id]; c != nil && c.path == path {
		s.mu.Unlock()
		return c, nil
	}
	s.mu.Unlock()
	c, err := load(s.o.Vault, path)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loaded[id] = c
	s.order = append(s.order, id)
	for len(s.order) > loadedMax {
		delete(s.loaded, s.order[0])
		s.order = s.order[1:]
	}
	return c, nil
}
