package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// The provider here answers when a test says so: which request is upstream
// when, and in what order they go, is each test's. Time is synctest's.

const testKey = "sk-the-owner's"

type provider struct {
	mu   sync.Mutex
	came []*asked // every request that reached it, in order
}

// all is taken under the lock, for the race detector too: synctest's clock
// orders the goroutines, but no happens-before goes with a time that came.
func (p *provider) all() []*asked {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.came)
}

type asked struct {
	who, body string
	head      http.Header
	answer    chan *http.Response
	pipe      *io.PipeWriter
	ctx       context.Context
}

func (p *provider) RoundTrip(r *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(r.Body)
	a := &asked{body: string(b), head: r.Header, answer: make(chan *http.Response, 1), ctx: r.Context()}
	var q struct{ User string }
	_ = json.Unmarshal(b, &q)
	a.who = q.User
	p.mu.Lock()
	p.came = append(p.came, a)
	p.mu.Unlock()
	select {
	case res := <-a.answer:
		return res, nil
	case <-r.Context().Done():
		return nil, r.Context().Err()
	}
}

// begin starts a's streamed answer: its headers and a first piece.
func (a *asked) begin() {
	pr, pw := io.Pipe()
	a.pipe = pw
	context.AfterFunc(a.ctx, func() { pw.CloseWithError(a.ctx.Err()) })
	a.answer <- &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: pr}
	fmt.Fprint(pw, "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n")
}

// end ends it, saying what it used.
func (a *asked) end(prompt, cached, output int) {
	if a.pipe == nil {
		a.begin()
	}
	fmt.Fprintf(a.pipe, "data: {\"usage\":{\"prompt_tokens\":%d,\"completion_tokens\":%d,\"prompt_tokens_details\":{\"cached_tokens\":%d}}}\n\ndata: [DONE]\n\n", prompt, output, cached)
	a.pipe.Close()
}

func (a *asked) refuse(status int, body string, head ...string) {
	h := http.Header{"Content-Type": {"application/json"}}
	for i := 0; i < len(head); i += 2 {
		h.Set(head[i], head[i+1])
	}
	a.answer <- &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body))}
}

type rig struct {
	t    *testing.T
	up   *provider
	p    *proxy
	path string
}

func newRig(t *testing.T, lim limits) *rig {
	path := filepath.Join(t.TempDir(), "spend.jsonl")
	b, err := openBook(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.close() })
	if lim.Requests == 0 {
		lim.Requests = 8
	}
	if lim.Tokens == 0 {
		lim.Tokens = 1_500_000
	}
	if lim.Budget == 0 {
		lim.Budget = 20_000_000
	}
	if lim.MaxPause == 0 {
		lim.MaxPause = 2 * time.Minute
	}
	up := &provider{}
	return &rig{t: t, up: up, path: path, p: &proxy{up: "https://provider.test/v1", key: testKey, send: up,
		gate: newGate(lim, b, func() float64 { return 0 })}}
}

// said is what a client was answered so far.
type said struct {
	stop context.CancelFunc
	mu   sync.Mutex
	head http.Header
	code int
	text string
	done bool
}

func (s *said) Header() http.Header { return s.head }
func (s *said) Flush()              {}
func (s *said) WriteHeader(code int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.code = code
}
func (s *said) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.text += string(b)
	return len(b), nil
}
func (s *said) now() (code int, text string, done bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.code, s.text, s.done
}

// ask sends a streamed request as a client, of about so many tokens, and
// waits until everything stands still.
func (r *rig) ask(client string, tokens int) *said {
	ctx, stop := context.WithCancel(r.t.Context())
	s := &said{stop: stop, head: http.Header{}}
	body := fmt.Sprintf(`{"model":"m","stream":true,"user":"%s","pad":"`, client)
	body += strings.Repeat("x", max(4*tokens-len(body)-2, 0)) + `"}`
	req := httptest.NewRequestWithContext(ctx, "POST", "/c/"+client+"/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer the-rig's")
	req.Header.Set("Cookie", "rig=1")
	go func() {
		defer func() {
			_ = recover() // an answer cut short
			s.mu.Lock()
			s.done = true
			s.mu.Unlock()
		}()
		r.p.ServeHTTP(s, req)
	}()
	synctest.Wait()
	return s
}

func (r *rig) who() (out []string) {
	for _, a := range r.up.all() {
		out = append(out, a.who)
	}
	return out
}

func (r *rig) want(n int, why string) {
	r.t.Helper()
	synctest.Wait()
	if len(r.up.all()) != n {
		r.t.Fatalf("%s: %d requests reached the provider (%v), want %d", why, len(r.up.all()), r.who(), n)
	}
}

func after(d time.Duration) { time.Sleep(d); synctest.Wait() } // (synctest's clock)

func TestAtMostSoManyUntilTheirAnswersEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, limits{Requests: 2})
		first, second := r.ask("a", 100), r.ask("a", 100)
		third, fourth := r.ask("a", 100), r.ask("a", 100)
		r.want(2, "two at once")
		r.up.all()[0].begin()
		r.want(2, "an answer that streams still counts")
		if v := r.p.gate.view(); v.InFlight != 2 || v.Queued != 2 || v.Clients["a"].Queued != 2 {
			t.Fatalf("the gate says %+v", v)
		}
		r.up.all()[0].end(100, 40, 7)
		r.want(3, "one ended")
		if _, text, done := first.now(); !done || !strings.HasSuffix(text, "data: [DONE]\n\n") {
			t.Fatalf("the first's answer: %q (done %v)", text, done)
		}
		if _, text, done := second.now(); done {
			t.Fatalf("the second is over: %q", text)
		}
		second.stop()
		r.want(4, "one was given up")
		third.stop()
		fourth.stop()
		synctest.Wait()
		v := r.p.gate.view()
		if v.InFlight != 0 || v.TokensFlying != 0 {
			t.Fatalf("nothing is left upstream: %+v", v)
		}
		if c := v.Clients["a"].tally; c.Done != 4 || c.Estimated != 3 || c.Cached != 40 || c.Output != 7 {
			t.Fatalf("what a used: %+v", c)
		}
	})
}

func TestOneThatLeavesTheQueueIsNeverSent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, limits{Requests: 1})
		r.ask("a", 10)
		gone, stays := r.ask("b", 10), r.ask("c", 10)
		gone.stop()
		synctest.Wait()
		r.up.all()[0].end(10, 0, 1)
		r.want(2, "the one that stayed")
		if _, _, done := stays.now(); r.who()[1] != "c" || done {
			t.Fatalf("sent %v", r.who())
		}
		r.up.all()[1].end(10, 0, 1)
		r.want(2, "nobody else")
	})
}

func TestClientsTakeTurns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, limits{Requests: 2})
		for range 6 {
			r.ask("many", 10)
		}
		r.ask("few", 10)
		r.ask("few", 10)
		r.ask("one", 10)
		for i := range 9 {
			r.want(min(i+2, 9), "as one ends, one goes")
			r.up.all()[i].end(10, 0, 1)
		}
		synctest.Wait()
		// two of many's came first; from then on whoever has the fewest upstream, of those the longest unserved
		if got, want := strings.Join(r.who(), " "), "many many few one many few many many many"; got != want {
			t.Fatalf("they went %s, want %s", got, want)
		}
	})
}

func TestPromptTokensAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, limits{Tokens: 1000})
		r.ask("a", 5000)
		r.want(1, "one alone always goes")
		r.ask("a", 400)
		r.want(1, "nothing beside it")
		r.up.all()[0].end(5000, 0, 1) // a quarter of its bytes was right: the estimate stays
		r.want(2, "then the next")
		r.ask("a", 400)
		r.ask("a", 700)
		r.ask("a", 10)
		r.want(3, "800 of 1000: the 700 waits, and the small one behind it")
		r.up.all()[1].end(400, 0, 1)
		r.want(3, "400 of 1000")
		r.up.all()[2].end(400, 0, 1)
		r.want(5, "now both")
		// what the answers say corrects the estimate: these were half as many as their bytes said
		for i := 3; i < 5; i++ {
			r.up.all()[i].end(len(r.up.all()[i].body)/8, 0, 1)
		}
		synctest.Wait()
		if est := r.p.guess.tokens("m", 4000); est >= 1000 || est <= 500 {
			t.Fatalf("4000 bytes are taken for %d tokens", est)
		}
		if est := r.p.guess.tokens("another", 4000); est != 1000 {
			t.Fatalf("another model's 4000 bytes are taken for %d tokens", est)
		}
	})
}

func TestTheBudgetHoldsAcrossRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, limits{Budget: 1000})
		r.ask("a", 300)
		r.up.all()[0].end(300, 250, 100)
		synctest.Wait()
		if _, err := openBook(r.path); err == nil || !strings.Contains(err.Error(), "another gate's") {
			t.Fatalf("a second gate on the same file: %v", err)
		}
		r.p.gate.book.close()
		b, err := openBook(r.path)
		if err != nil {
			t.Fatal(err)
		}
		defer b.close()
		r.p.gate = newGate(r.p.gate.lim, b, func() float64 { return 0 })
		if v := r.p.gate.view(); v.Spent != 400 || v.Left != 600 || v.Clients["a"].Cached != 250 {
			t.Fatalf("the next run starts with %+v (cached tokens count)", v)
		}
		r.ask("b", 400)
		r.want(2, "800 of 1000")
		no := r.ask("b", 300)
		r.want(2, "300 more would be over, with those under way")
		if code, text, _ := no.now(); code != 402 || !strings.Contains(text, "allowance of 1000 tokens") || !strings.Contains(text, "insufficient_quota") {
			t.Fatalf("over the budget: %d %s", code, text)
		}
		r.up.all()[1].end(400, 0, 200)
		synctest.Wait()
		if code, text, _ := r.ask("a", 1).now(); code != 402 {
			t.Fatalf("nothing is left: %d %s", code, text)
		}
	})
}

// The answers count too, and nobody knows them beforehand.
func TestTheBudgetHoldsRoomForAnswers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, limits{Budget: 1000, Answer: 200})
		r.ask("a", 300)
		if code, text, _ := r.ask("a", 350).now(); code != 402 || !strings.Contains(text, "500 held by requests under way, about 5") {
			t.Fatalf("300 and 350, each with 200 to write: %d %s", code, text)
		}
		r.ask("a", 290)
		r.want(2, "300 and 290 fit")
		r.up.all()[0].end(300, 0, 200)
		r.up.all()[1].end(290, 0, 200)
		synctest.Wait()
		if v := r.p.gate.view(); v.Spent != 990 {
			t.Fatalf("spent: %+v", v)
		}
	})
}

func TestARefusalShutsTheGate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, limits{Requests: 4})
		first := r.ask("a", 10)
		r.ask("a", 10)
		r.ask("b", 10)
		r.up.all()[0].refuse(429, `{"error":{"message":"slow down"}}`, "Retry-After", "40")
		r.up.all()[1].refuse(429, `{"error":{"message":"slow down"}}`)
		synctest.Wait()
		r.ask("c", 10)
		after(39 * time.Second)
		r.want(3, "nobody goes in the 40 s the provider asked for")
		if v := r.p.gate.view(); v.Queued != 3 || !strings.Contains(v.Refusal, "429") || v.InFlight != 1 {
			t.Fatalf("the gate says %+v", v)
		}
		if code, text, _ := first.now(); code != 200 || strings.Count(text, ": waiting") != 2 {
			t.Fatalf("one that waits is told so every 15 s: %d %q", code, text)
		}
		after(time.Second)
		r.want(4, "then one")
		r.up.all()[3].refuse(503, "overloaded")
		after(time.Second)
		r.want(4, "refused again, nothing stated: the second backoff is 2 s")
		after(time.Second)
		r.want(5, "one again")
		r.up.all()[4].begin()
		r.want(7, "taken: the others go as its answer starts")
		for _, a := range r.up.all()[4:] {
			a.end(10, 0, 1)
		}
		r.up.all()[2].end(10, 0, 1)
		synctest.Wait()
		if _, text, done := first.now(); !done || !strings.HasSuffix(text, "data: [DONE]\n\n") || strings.Contains(text, "slow down") {
			t.Fatalf("the refused one's answer in the end: %q", text)
		}
		if v := r.p.gate.view(); v.Paused != "" || v.Spent != 4*11 || v.InFlight+v.Queued != 0 {
			t.Fatalf("open again, a refusal costs nothing: %+v", v)
		}
	})
}

func TestSixTriesAndWhatIsNotTriedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, limits{})
		s := r.ask("a", 10)
		began := time.Now()
		for i := range maxTries {
			r.want(i+1, "the next try")
			r.up.all()[i].refuse(500, "try "+fmt.Sprint(i+1)+" of "+testKey)
			after(30 * time.Second)
		}
		r.want(maxTries, "no seventh")
		if _, text, done := s.now(); !done || !strings.Contains(text, `"status":500`) || !strings.Contains(text, "try 6 of [the key]") {
			t.Fatalf("after %s: %q (done %v)", time.Since(began), text, done)
		}
		after(time.Minute)
		s = r.ask("a", 10)
		r.up.all()[maxTries].refuse(429, `{"error":{"code":"insufficient_quota"}}`)
		synctest.Wait()
		if code, text, _ := s.now(); code != 429 || !strings.Contains(text, "insufficient_quota") {
			t.Fatalf("a limit only a person lifts is answered at once: %d %s", code, text)
		}
		after(time.Minute)
		s = r.ask("a", 10)
		r.up.all()[maxTries+1].refuse(400, "too long")
		synctest.Wait()
		if code, text, _ := s.now(); code != 400 || text != "too long" {
			t.Fatalf("what is wrong with a request is its answer: %d %s", code, text)
		}
	})
}

func TestALongPauseIsNotWaitedFor(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, limits{Requests: 1})
		first, second := r.ask("a", 10), r.ask("b", 10)
		r.up.all()[0].refuse(429, "come back tomorrow", "Retry-After", "3600")
		synctest.Wait()
		third := r.ask("c", 10)
		for i, s := range []*said{first, second, third} {
			if code, text, _ := s.now(); code != 429 || !strings.Contains(text, "come back tomorrow") || s.head.Get("Retry-After") == "" {
				t.Fatalf("%d: %d %v %s", i, code, s.head, text)
			}
		}
		r.want(1, "none of them was sent")
		after(time.Hour)
		r.ask("a", 10)
		r.want(2, "the hour is over")
		r.up.all()[1].end(10, 0, 1)
		synctest.Wait()
	})
}

// Over real connections: an answer passes piece by piece, the key is added
// and nothing of the client's is sent with it.
func TestRelay(t *testing.T) {
	next := make(chan string)
	seen := make(chan *http.Request, 2)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r
		if r.Method == "GET" {
			fmt.Fprint(w, `{"data":[]}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for s := range next {
			fmt.Fprint(w, s)
			w.(http.Flusher).Flush()
		}
	}))
	defer up.Close()
	r := newRig(t, limits{})
	r.p.up, r.p.send = up.URL+"/v1", up.Client().Transport
	srv := httptest.NewServer(r.p)
	defer srv.Close()

	req, _ := http.NewRequest("POST", srv.URL+"/c/a-rig/v1/responses", strings.NewReader(`{"model":"m","stream":true}`))
	req.Header.Set("Authorization", "Bearer the-rig's")
	req.Header.Set("Cookie", "rig=1")
	res, err := http.DefaultClient.Do(sendAfter(req, func() { next <- "data: one\n" }))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	rd := bufio.NewReader(res.Body)
	for _, want := range []string{"data: one\n", "data: two\n"} { // each is read before the next is written
		if got, err := rd.ReadString('\n'); got != want {
			t.Fatalf("read %q (%v), want %q", got, err, want)
		}
		if want == "data: one\n" {
			next <- "data: two\n"
		}
	}
	next <- `data: {"type":"response.completed","response":{"usage":{"input_tokens":90,"output_tokens":9,"input_tokens_details":{"cached_tokens":80}}}}` + "\n\n"
	close(next)
	if _, err := io.ReadAll(rd); err != nil {
		t.Fatal(err)
	}
	q := <-seen
	if q.URL.Path != "/v1/responses" || q.Header.Get("Authorization") != "Bearer "+testKey || q.Header.Get("Cookie") != "" {
		t.Fatalf("the provider got %s %v", q.URL.Path, q.Header)
	}
	list, err := http.Get(srv.URL + "/v1/models?limit=3")
	if err != nil {
		t.Fatal(err)
	}
	list.Body.Close()
	if q := <-seen; q.URL.RequestURI() != "/v1/models?limit=3" || list.StatusCode != 200 {
		t.Fatalf("the list of models: %s, %d", q.URL, list.StatusCode)
	}

	res, err = http.Get(srv.URL + "/gate")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var v view
	if err := json.NewDecoder(res.Body).Decode(&v); err != nil {
		t.Fatal(err)
	}
	if c := v.Clients["a-rig"]; v.Spent != 99 || c == nil || c.Prompt != 90 || c.Cached != 80 || c.Output != 9 {
		t.Fatalf("GET /gate: %+v", v)
	}
	if b, _ := os.ReadFile(r.path); strings.Contains(string(b), testKey) || strings.Count(string(b), "\n") != 1 {
		t.Fatalf("the spend file: %s", b)
	}
}

// sendAfter runs do beside the request, whose answer's headers come with
// the first piece.
func sendAfter(req *http.Request, do func()) *http.Request { go do(); return req }

func TestUsageHoweverItIsCut(t *testing.T) {
	stream := "data: {\"choices\":[]}\n\ndata: {\"usage\":null}\n\ndata: {\"usage\":{\"prompt_tokens\":12,\"completion_tokens\":3,\"prompt_tokens_details\":null}}\n\ndata: [DONE]\n\n"
	for cut := 1; cut <= len(stream); cut++ {
		u := &usage{sse: true}
		for part := range slices.Chunk([]byte(stream), cut) {
			u.write(part)
		}
		if u.done(); u.prompt != 12 || u.output != 3 || u.cached != 0 {
			t.Fatalf("in pieces of %d: %+v", cut, u)
		}
	}
	u := &usage{}
	u.write([]byte(`{"choices":[{}],"usa`))
	u.write([]byte(`ge":{"prompt_tokens":5,"completion_tokens":2}}`))
	if u.done(); u.prompt != 5 || u.output != 2 {
		t.Fatalf("an answer in one piece: %+v", u)
	}
}
