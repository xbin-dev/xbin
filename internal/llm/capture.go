package llm

// capture.go — what an agent session's model calls looked like, kept for
// its person's "Diagnose context" (D354; internal/agenttrace keeps it,
// sealed, with the session). The connector keeps no bodies of its own: for
// a call made with a session's key whose session is captured, it hands
// over, once the call has ended, the client's bytes as they arrived, each
// body it sent on (after translation, namespaces, the model rewrite) and
// the upstream's answer as it read it, with the call's timing and attempts.
//
// Capture runs BESIDE the relay and never costs a call anything: the
// recorder only copies what passes (bounded), the sink takes the call
// without waiting (agenttrace queues it, or drops it and says so), any
// failure of it is caught and logged, and the bytes the upstream gets and
// the client gets are the same with capture on or off
// (TestCaptureByteIdentity).

import (
	"context"
	"log/slog"
	"net/http"
	"runtime/debug"
	"sync"
	"time"

	sdkllm "github.com/xbin-dev/xbin/sdk/llm"
)

// CaptureSink keeps agent sessions' model calls (agenttrace's Store). Its
// methods are asked on a call's path and must be quick and never block.
type CaptureSink interface {
	// Keeps reports whether calls of session are kept now.
	Keeps(session string) bool
	// Next numbers a call of session that is beginning (1, 2, … in the
	// order they begin).
	Next(session string) int
	// Put hands over a call that has ended: the sink owns it from then on.
	Put(call *CapturedCall)
}

// CapturedCall is one request of a session's client, as the connector
// served it.
type CapturedCall struct {
	Session string
	Path    string // the client's route: sdkllm.PathChat or PathResponses
	Client  []byte // the body as it arrived
	Model   string // the model it asked for
	Served  string // "<upstream>/<model>": the model that served it ("" none was resolved)
	Effort  string // what EffortHeader said of the effort sent ("" nothing)
	Start   time.Time
	End     time.Time
	// N numbers a call refused before anything was sent (Sends empty).
	N int
	// Sends are the bodies sent on, in order: a probe of the upstream's own
	// Responses API, a translation, a resend without what the upstream
	// refused. Each is a call of its own; the first is what later ones are
	// sent again in place of.
	Sends []*CapturedSend
	// Status is what the client was answered; ErrorBody the start of an
	// error answer's body (at most capErrorBody).
	Status    int
	ErrorBody []byte
	Canceled  bool
}

// CapturedSend is one body the connector sent to an upstream.
type CapturedSend struct {
	N    int
	Path string // the upstream route
	Body []byte
	// Start, FirstByte (zero: none came), End.
	Start, FirstByte, End time.Time
	Tries                 []CapturedTry
	// Answer is the upstream's answer as it was read: its first
	// capAnswerHead bytes, and its last capAnswerTail when it was longer
	// (Cut).
	Answer, AnswerTail []byte
	Cut                bool
	Status             int
	Withheld           bool
	Usage              sdkllm.Usage
	HasUsage           bool
	Held               time.Duration
	Err                string
}

// CapturedTry is one sending of a body (a held call is tried again).
type CapturedTry struct {
	Start      time.Time
	Held       time.Duration // held before it
	Status     int           // the upstream's refusal; 0: it was not refused (the send's outcome says how it went)
	RetryAfter time.Duration // what the refusal asked (-1: nothing)
	Err        string        // the refusal's body, at most capErrorBody, the key cut out
}

// The bounds of what a call's capture holds in memory.
const (
	capAnswerHead = 8 << 20
	capAnswerTail = 1 << 20
	capErrorBody  = 8 << 10
)

// SetCapture installs the sink of agent sessions' calls (nil: none).
func (s *Service) SetCapture(sink CaptureSink) { s.capture.Store(&sinkBox{sink}) }

type sinkBox struct{ CaptureSink }

// capturing is the recorder of a call of c's, or nil when nothing of it is
// kept: no session, the workspace's switch off, or its session not
// captured.
func (s *Service) capturing(snap *snapshot, c Caller, path string, body []byte, model string, start time.Time) (rec *callRec) {
	box := s.capture.Load()
	if c.Session == "" || box == nil || box.CaptureSink == nil || !snap.sessions.Keep {
		return nil
	}
	defer s.contain("begin", &rec)
	if !box.Keeps(c.Session) {
		return nil
	}
	return &callRec{sink: box.CaptureSink, log: s.log, call: &CapturedCall{Session: c.Session, Path: path, Client: body, Model: model, Start: start}}
}

// contain turns a panic of capture into a log line: the call goes on.
func (s *Service) contain(what string, rec **callRec) {
	if p := recover(); p != nil {
		s.log.Error("llm: capture failed; the call goes on without it", "at", what, "panic", p, "stack", string(debug.Stack()))
		if rec != nil {
			*rec = nil
		}
	}
}

// callRec records one call beside the relay.
type callRec struct {
	sink CaptureSink
	log  *slog.Logger
	mu   sync.Mutex
	call *CapturedCall
	done bool
	// answer is the client's answer's headers: what it says of the model
	// that served the call and of the effort sent (ModelHeader,
	// EffortHeader), read when the call ends
	answer http.Header
}

func (r *callRec) safe(what string, fn func()) {
	defer func() {
		if p := recover(); p != nil {
			r.log.Error("llm: capture failed; the call goes on without it", "at", what, "panic", p)
		}
	}()
	fn()
}

// plane is p with each body it is given recorded as a send.
func (r *callRec) plane(p Connector) Connector {
	if r == nil {
		return p
	}
	return capturePlane{inner: p, rec: r}
}

// writer is w with the client's answer status (and an error answer's
// start) recorded.
func (r *callRec) writer(w http.ResponseWriter) http.ResponseWriter {
	if r == nil {
		return w
	}
	r.answer = w.Header()
	return &answerWriter{w: w, rec: r}
}

// end hands the call over (once).
func (r *callRec) end(end time.Time, canceled bool) {
	if r == nil {
		return
	}
	r.safe("end", func() {
		r.mu.Lock()
		if r.done {
			r.mu.Unlock()
			return
		}
		r.done = true
		c := r.call
		c.End, c.Canceled = end, canceled
		if r.answer != nil {
			c.Served, c.Effort = r.answer.Get(ModelHeader), r.answer.Get(EffortHeader)
		}
		if len(c.Sends) == 0 {
			c.N = r.sink.Next(c.Session)
		}
		r.mu.Unlock()
		r.sink.Put(c)
	})
}

// capturePlane records each body sent through it (one send each).
type capturePlane struct {
	inner Connector
	rec   *callRec
}

func (p capturePlane) Models(ctx context.Context, t Target) ([]sdkllm.Model, error) {
	return p.inner.Models(ctx, t)
}

func (p capturePlane) Relay(ctx context.Context, w http.ResponseWriter, c Call) Outcome {
	var send *CapturedSend
	p.rec.safe("send", func() {
		send = &CapturedSend{N: p.rec.sink.Next(p.rec.call.Session), Path: c.Path, Body: c.Body, Start: time.Now()}
		p.rec.mu.Lock()
		p.rec.call.Sends = append(p.rec.call.Sends, send)
		p.rec.mu.Unlock()
	})
	if send == nil {
		return p.inner.Relay(ctx, w, c)
	}
	obs := &sendObserver{rec: p.rec, send: send}
	c.Observe = obs
	out := p.inner.Relay(ctx, &teeWriter{w: w, obs: obs}, c)
	p.rec.safe("sent", func() {
		obs.mu.Lock()
		defer obs.mu.Unlock()
		send.End, send.Status, send.Withheld = time.Now(), out.Status, out.Withheld
		send.Usage, send.HasUsage, send.Held, send.Err = out.Usage, out.HasUsage, out.Held, out.Err
		if len(send.Tries) == 0 { // a plane that says nothing of its tries: one
			send.Tries = []CapturedTry{{Start: send.Start, RetryAfter: -1}}
		}
	})
	return out
}

// sendObserver is a send's CallObserver and the tee's sink.
type sendObserver struct {
	rec  *callRec
	send *CapturedSend
	mu   sync.Mutex
	last time.Duration // held so far, at the last try
}

func (o *sendObserver) Try(held time.Duration) {
	o.rec.safe("try", func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		o.send.Tries = append(o.send.Tries, CapturedTry{Start: time.Now(), Held: max(held-o.last, 0), RetryAfter: -1})
		o.last = held
	})
}

func (o *sendObserver) Refused(status int, h http.Header, body []byte) {
	o.rec.safe("refused", func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		if len(o.send.Tries) == 0 {
			o.send.Tries = append(o.send.Tries, CapturedTry{Start: o.send.Start, RetryAfter: -1})
		}
		t := &o.send.Tries[len(o.send.Tries)-1]
		t.Status = status
		if d, ok := sdkllm.RetryAfter(h, time.Now()); ok {
			t.RetryAfter = d
		}
		t.Err = string(body[:min(len(body), capErrorBody)])
	})
}

// keep copies p (what the upstream answered) into the send's answer,
// bounded: its head, then a rolling tail.
func (o *sendObserver) keep(p []byte) {
	o.rec.safe("answer", func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		s := o.send
		if s.FirstByte.IsZero() && len(p) > 0 {
			s.FirstByte = time.Now()
		}
		if room := capAnswerHead - len(s.Answer); room > 0 {
			n := min(room, len(p))
			s.Answer = append(s.Answer, p[:n]...)
			p = p[n:]
		}
		if len(p) == 0 {
			return
		}
		s.Cut = true
		s.AnswerTail = append(s.AnswerTail, p...)
		if over := len(s.AnswerTail) - capAnswerTail; over > 0 {
			s.AnswerTail = append(s.AnswerTail[:0], s.AnswerTail[over:]...)
		}
	})
}

// teeWriter passes everything to w, as it is, and copies what is written.
type teeWriter struct {
	w   http.ResponseWriter
	obs *sendObserver
}

func (t *teeWriter) Header() http.Header         { return t.w.Header() }
func (t *teeWriter) WriteHeader(code int)        { t.w.WriteHeader(code) }
func (t *teeWriter) Unwrap() http.ResponseWriter { return t.w }

// FlushError flushes w as w would be flushed (http.ResponseController).
func (t *teeWriter) FlushError() error { return http.NewResponseController(t.w).Flush() }

func (t *teeWriter) Write(p []byte) (int, error) {
	n, err := t.w.Write(p)
	if n > 0 {
		t.obs.keep(p[:n])
	}
	return n, err
}

// answerWriter passes everything to w, as it is, and notes the status the
// client is answered and the start of an error answer.
type answerWriter struct {
	w      http.ResponseWriter
	rec    *callRec
	status int
}

func (a *answerWriter) Header() http.Header         { return a.w.Header() }
func (a *answerWriter) Unwrap() http.ResponseWriter { return a.w }
func (a *answerWriter) FlushError() error           { return http.NewResponseController(a.w).Flush() }

func (a *answerWriter) WriteHeader(code int) {
	if a.status == 0 {
		a.status = code
		a.rec.safe("status", func() {
			a.rec.mu.Lock()
			a.rec.call.Status = code
			a.rec.mu.Unlock()
		})
	}
	a.w.WriteHeader(code)
}

func (a *answerWriter) Write(p []byte) (int, error) {
	if a.status == 0 {
		a.status = http.StatusOK
		a.rec.safe("status", func() {
			a.rec.mu.Lock()
			if a.rec.call.Status == 0 {
				a.rec.call.Status = http.StatusOK
			}
			a.rec.mu.Unlock()
		})
	}
	n, err := a.w.Write(p)
	if a.status >= 400 && n > 0 {
		a.rec.safe("error", func() {
			a.rec.mu.Lock()
			if room := capErrorBody - len(a.rec.call.ErrorBody); room > 0 {
				a.rec.call.ErrorBody = append(a.rec.call.ErrorBody, p[:min(room, n)]...)
			}
			a.rec.mu.Unlock()
		})
	}
	return n, err
}
