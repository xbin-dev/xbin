package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// emptyServer answers each chat call with the next of answers (the last
// one again once they run out): SSE data lines, sent as a stream.
func emptyServer(t *testing.T, answers ...[]string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i := int(n.Add(1)) - 1
		if i >= len(answers) {
			i = len(answers) - 1
		}
		sse(w, answers[i]...)
	}))
	t.Cleanup(srv.Close)
	return srv, &n
}

var (
	noAnswer      = []string{"[DONE]"}                                                                                                      // a stream that ends with nothing
	roleOnly      = []string{`{"choices":[{"delta":{"role":"assistant"}}]}`, `{"choices":[{"delta":{},"finish_reason":"stop"}]}`, "[DONE]"} // a role, a stop, no usage
	thoughtOnly   = []string{`{"choices":[{"delta":{"reasoning_content":"hmm"}}]}`, "[DONE]"}                                               // cut mid-thought, no usage
	saidNothing   = []string{`{"choices":[{"delta":{},"finish_reason":"stop"}]}`, `{"choices":[],"usage":{"prompt_tokens":40,"completion_tokens":1,"total_tokens":41}}`, "[DONE]"}
	realAnswer    = []string{`{"choices":[{"delta":{"content":"Six tiles."},"finish_reason":"stop"}]}`, "[DONE]"} // text, no usage: an answer
	usageNoChoice = []string{`{"choices":[],"usage":{"prompt_tokens":40,"completion_tokens":0,"total_tokens":40}}`, "[DONE]"}
)

// covers D347's A3 (the real-model run's hold 1) — on the wire: a streamed
// answer with no text, no tool call and no usage is a failed call, made
// again by the call's own retries and then failed as transient (the turn's
// to try again), its error naming the model and the attempts; an answer
// with usage — a model that really said nothing — is taken as it is, once;
// text without usage is an answer.
func TestEmptyAnswerIsAFailedCall(t *testing.T) {
	fastWires(t)
	for name, answer := range map[string][]string{"nothing": noAnswer, "a role and a stop": roleOnly, "a thought cut off": thoughtOnly} {
		srv, n := emptyServer(t, answer)
		rep, err := testGW(srv).Chat(context.Background(), LLMRequest{Model: "m", Stream: true, Wire: "chat"}, nil)
		var f *llmFailed
		if !errors.Is(err, errLLMEmpty) || !errors.As(err, &f) || !f.Transient || rep.Msg.Content != nil && asString(rep.Msg.Content) != "" {
			t.Fatalf("%s: %+v, err %v", name, rep, err)
		}
		want := llmRetries + 1
		if name == "a thought cut off" {
			want = 1 // something was shown live: no quick retry (the turn's own still comes)
		}
		if int(n.Load()) != want || f.Attempts != want {
			t.Fatalf("%s: %d calls, %d attempts said, want %d", name, n.Load(), f.Attempts, want)
		}
		if !strings.Contains(err.Error(), "the model answered nothing: m ended its answer with no text, no tool call and no usage (chat wire)") {
			t.Fatalf("%s: words %q", name, err)
		}
	}
	// nothing twice, then the answer: the call's own retries carry it
	srv, n := emptyServer(t, noAnswer, noAnswer, realAnswer)
	rep, err := testGW(srv).Chat(context.Background(), LLMRequest{Model: "m", Stream: true, Wire: "chat"}, nil)
	if err != nil || asString(rep.Msg.Content) != "Six tiles." || n.Load() != 3 {
		t.Fatalf("nothing twice, then an answer: %+v %v after %d", rep, err, n.Load())
	}
	// a model that really said nothing (usage came): its answer, once — never a loop
	for name, answer := range map[string][]string{"stop with usage": saidNothing, "usage alone": usageNoChoice} {
		srv, n := emptyServer(t, answer)
		rep, err := testGW(srv).Chat(context.Background(), LLMRequest{Model: "m", Stream: true, Wire: "chat"}, nil)
		if err != nil || n.Load() != 1 || rep.Usage.PromptTokens != 40 {
			t.Fatalf("%s: %+v %v after %d calls", name, rep, err, n.Load())
		}
	}
	// the same rule off the stream: a 200 body with nothing in it
	body := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":""},"finish_reason":"stop"}]}`))
	}))
	defer body.Close()
	if _, err := testGW(body).Chat(context.Background(), LLMRequest{Model: "m", Wire: "chat"}, nil); !errors.Is(err, errLLMEmpty) {
		t.Fatalf("an empty body: %v", err)
	}
}

// covers D347's A3 — in a turn: the engine makes the call again under its
// retry policy and, when the provider keeps answering nothing, stops the
// turn with words the person reads (the model, its provider, the attempts),
// never an empty message; one that answers on a later try goes on as if
// nothing happened; a stalled provider stops the turn too; a model that
// really said nothing is taken once.
func TestEngineEmptyAnswerRetriedThenSaid(t *testing.T) {
	fastWires(t)
	waits := turnRetryWaits
	turnRetryWaits = []time.Duration{time.Millisecond, 2 * time.Millisecond, 3 * time.Millisecond}
	t.Cleanup(func() { turnRetryWaits = waits })
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	f := fakeOf(ag)
	through := func(srv *httptest.Server) func(LLMRequest) (LLMReply, error) {
		return func(req LLMRequest) (LLMReply, error) {
			req.Stream, req.Wire, req.Trace = true, "chat", nil
			return testGW(srv).Chat(context.Background(), req, nil)
		}
	}
	turn := func(text string) func(LLMRequest) bool { // the turn's calls only (not its title's, nor a judge's)
		m := lastUser(text)
		return func(r LLMRequest) bool { return r.Purpose == "turn" && m(r) }
	}
	assistants := func(id int64) []string {
		return dbStrings(t, db, `SELECT content FROM messages WHERE run_id=? AND role='assistant' ORDER BY id`, id)
	}

	// always nothing: 4 tries of the turn, each a call of 4 attempts, then the words
	srv, n := emptyServer(t, noAnswer)
	f.on(turn("how many tiles"), through(srv))
	id := newRun(t, ag, Config{}, "how many tiles do I have?")
	waitStatus(t, db, id, statusError)
	r, _ := db.getRun(id)
	tries := len(turnRetryWaits) + 1
	if int(n.Load()) != tries*(llmRetries+1) {
		t.Fatalf("%d calls reached the provider, want %d", n.Load(), tries*(llmRetries+1))
	}
	for _, want := range []string{"The model answered nothing:", "no text, no tool call and no usage", "16 attempts in 4 tries", "Nothing is lost", "/xbin/llm"} {
		if !strings.Contains(r.Result, want) {
			t.Errorf("the stop lacks %q: %s", want, r.Result)
		}
	}
	if a := assistants(id); len(a) != 0 {
		t.Fatalf("an empty answer was recorded as the turn's: %q", a)
	}
	notes := strings.Join(dbStrings(t, db, `SELECT detail FROM steps WHERE run_id=? AND kind='note' ORDER BY seq`, id), "\n")
	if strings.Count(notes, "the model answered nothing") != 3 || !strings.Contains(notes, "try 4 of 4") {
		t.Fatalf("the transcript's notes of the retries:\n%s", notes)
	}

	// nothing for a whole call (4 attempts), then the answer on the turn's second try
	srv2, n2 := emptyServer(t, noAnswer, noAnswer, noAnswer, noAnswer, realAnswer)
	f.on(turn("and now"), through(srv2))
	id2 := newRun(t, ag, Config{}, "and now?")
	waitStatus(t, db, id2, statusIdle)
	if a := assistants(id2); len(a) != 1 || a[0] != "Six tiles." || n2.Load() != 5 {
		t.Fatalf("an answer on the turn's second try: %q after %d calls", a, n2.Load())
	}

	// a model that really said nothing: taken once, no error, no retry
	srv3, n3 := emptyServer(t, saidNothing)
	f.on(turn("say nothing"), through(srv3))
	id3 := newRun(t, ag, Config{}, "say nothing")
	waitStatus(t, db, id3, statusIdle)
	if n3.Load() != 1 {
		t.Fatalf("a model that said nothing was asked %d times", n3.Load())
	}

	// a stalled provider (headers, then silence): retried, then said
	old := llmIdleTimeout
	llmIdleTimeout = 30 * time.Millisecond
	t.Cleanup(func() { drainEngine(t, ag.eng); llmIdleTimeout = old }) // (its engine reads it: ended first)
	var stalls atomic.Int32
	stall := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stalls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	t.Cleanup(stall.Close)
	f.on(turn("stall"), through(stall))
	id4 := newRun(t, ag, Config{}, "stall")
	waitStatus(t, db, id4, statusError)
	r4, _ := db.getRun(id4)
	if int(stalls.Load()) != tries*(llmRetries+1) || !strings.Contains(r4.Result, "stalled") || !strings.Contains(r4.Result, "4 tries") {
		t.Fatalf("a stalled provider: %d calls, stop %q", stalls.Load(), r4.Result)
	}
}
