package main

// proxy.go — a request on its way: read, held at the gate, sent with the
// key, its answer relayed as it comes, what it used written down.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/sdk/llm"
)

const (
	// maxTries is how often a request is sent before the provider's refusal
	// is its answer: about a minute of backoffs where the provider states
	// no wait.
	maxTries    = 6
	maxBody     = 64 << 20
	maxRefusal  = 1 << 20 // of a refusal's body, read whole
	otherClient = "other" // who names itself nowhere
)

type proxy struct {
	up    string // the provider's base URL, …/v1
	key   string
	gate  *gate
	send  http.RoundTripper
	guess guess
}

// clientPath: http://<gate>/c/<client>/v1 is a client's base URL,
// http://<gate>/v1 anybody else's.
var clientPath = regexp.MustCompile(`^(?:/c/([A-Za-z0-9._-]{1,64}))?/v1(/.*)$`)

func (p *proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/gate" {
		w.Header().Set("Content-Type", "application/json")
		e := json.NewEncoder(w)
		e.SetIndent("", "  ")
		_ = e.Encode(p.gate.view())
		return
	}
	m := clientPath.FindStringSubmatch(r.URL.Path)
	if m == nil {
		http.Error(w, "llmgate: a client's base URL is /c/<client>/v1 ([A-Za-z0-9._-], at most 64); GET /gate says what goes on", http.StatusNotFound)
		return
	}
	who, path := cmp.Or(m[1], otherClient), m[2]
	if r.URL.RawQuery != "" {
		path += "?" + r.URL.RawQuery
	}
	if r.Method != http.MethodPost { // the models' list and the like: no model runs
		res, err := p.ask(r, path, nil)
		if err != nil {
			fail(w, http.StatusBadGateway, "not_reached", err.Error())
			return
		}
		defer res.Body.Close()
		(&answer{w: w}).start(res)
		_, _ = io.Copy(w, res.Body)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		fail(w, http.StatusRequestEntityTooLarge, "request_too_large", err.Error())
		return
	}
	p.post(w, r, who, path, body)
}

func (p *proxy) post(w http.ResponseWriter, r *http.Request, who, path string, body []byte) {
	var q struct {
		Model  string
		Stream bool
	}
	_ = json.Unmarshal(body, &q)
	t := p.gate.ticket(who, p.guess.tokens(q.Model, len(body)))
	a := &answer{w: w, stream: q.Stream}
	x := row{Client: who, Model: q.Model, Bytes: len(body)}
	came := time.Now()
	for {
		if err := p.gate.wait(r.Context(), t, a.beat); err != nil {
			a.stopped(err)
			return
		}
		x.Tries++
		if x.Tries == 1 {
			x.WaitMS = time.Since(came).Milliseconds()
		}
		x.At, x.InFlight = time.Now().UTC().Format("2006-01-02T15:04:05.000Z"), p.gate.inFlight()
		sent := time.Now()
		res, err := p.ask(r, path, body)
		if err != nil {
			if r.Context().Err() != nil { // sent, and given up: the provider has read it, as far as anyone knows
				p.end(t, x, sent, &usage{}, 499)
				return
			}
			if x.Tries < maxTries {
				p.gate.refused(t, refusal{status: http.StatusBadGateway, text: err.Error()})
				continue
			}
			x.Status = http.StatusBadGateway
			p.note(x)
			p.gate.refused(t, refusal{status: x.Status, text: err.Error()})
			a.fail(x.Status, "not_reached", err.Error())
			return
		}
		if res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500 {
			text, _ := io.ReadAll(io.LimitReader(res.Body, maxRefusal))
			res.Body.Close()
			text = bytes.ReplaceAll(text, []byte(p.key), []byte("[the key]"))
			no := refusal{status: res.StatusCode, text: clip(string(text), 400)}
			no.wait, no.stated = llm.RetryAfter(res.Header, time.Now())
			final := x.Tries >= maxTries || llm.HardLimit(text)
			if final {
				x.Status, x.MS = res.StatusCode, time.Since(sent).Milliseconds()
				p.note(x)
			}
			p.gate.refused(t, no)
			if final {
				a.refused(res, text)
				return
			}
			continue
		}
		p.gate.answered(t)
		p.relay(a, res, t, x, sent)
		return
	}
}

// ask sends one request, with the key and nothing else that says who asks.
func (p *proxy) ask(r *http.Request, path string, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(r.Context(), r.Method, strings.TrimRight(p.up, "/")+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	for k, v := range r.Header {
		switch k {
		case "Content-Type", "Accept", "Openai-Beta", "Anthropic-Version", "Anthropic-Beta":
			req.Header[k] = v
		}
	}
	req.Header.Set("Authorization", "Bearer "+p.key)
	return p.send.RoundTrip(req) // (a redirect is answered, not followed: the key goes nowhere else)
}

// relay passes the answer on as it comes.
func (p *proxy) relay(a *answer, res *http.Response, t *ticket, x row, sent time.Time) {
	u := &usage{sse: strings.HasPrefix(strings.ToLower(res.Header.Get("Content-Type")), "text/event-stream")}
	whole := false
	defer func() {
		res.Body.Close()
		p.end(t, x, sent, u, res.StatusCode)
		if !whole {
			panic(http.ErrAbortHandler) // cut here as it was cut there: not an end
		}
	}()
	a.start(res)
	buf := make([]byte, 32<<10)
	for {
		n, err := res.Body.Read(buf)
		if n > 0 {
			if x.FirstMS == 0 {
				x.FirstMS = max(time.Since(sent).Milliseconds(), 1)
			}
			u.write(buf[:n])
			if a.write(buf[:n]) != nil {
				return
			}
		}
		if err == io.EOF {
			whole = true
			return
		}
		if err != nil {
			return
		}
	}
}

// end writes down what a request used, and lets the next one go.
func (p *proxy) end(t *ticket, x row, sent time.Time, u *usage, status int) {
	u.done()
	x.Status, x.MS = status, time.Since(sent).Milliseconds()
	x.Prompt, x.Cached, x.Output = u.prompt, u.cached, u.output
	switch {
	case u.prompt > 0:
		p.guess.saw(x.Model, x.Bytes, u.prompt)
	case status < 300 || status == 499:
		x.Prompt, x.Output, x.Estimated = t.est, u.pieces, true
	}
	p.note(x)
	p.gate.land(t)
}

func (p *proxy) note(x row) {
	if err := p.gate.book.add(x); err != nil {
		logf("the spend file: %v", err)
	}
}

// --- what a client is answered ----------------------------------------------------

type answer struct {
	w       http.ResponseWriter
	stream  bool
	started bool
}

// beat tells a client that streams that its request waits: an agent takes
// a silent stream for a dead one after 90 s and asks again, from the end of
// the queue. From then on the answer is a stream, a refusal within it.
func (a *answer) beat() {
	if !a.stream {
		return
	}
	if !a.started {
		a.started = true
		a.w.Header().Set("Content-Type", "text/event-stream")
		a.w.Header().Set("Cache-Control", "no-store")
		a.w.WriteHeader(http.StatusOK)
	}
	_ = a.write([]byte(": waiting for its turn at llmgate\n\n"))
}

func (a *answer) write(b []byte) error {
	if _, err := a.w.Write(b); err != nil {
		return err
	}
	return http.NewResponseController(a.w).Flush()
}

func (a *answer) start(res *http.Response) {
	if a.started {
		return
	}
	a.started = true
	for k, v := range res.Header {
		switch k {
		case "Content-Length", "Connection", "Transfer-Encoding", "Set-Cookie", "Alt-Svc":
		default:
			a.w.Header()[k] = v
		}
	}
	a.w.WriteHeader(res.StatusCode)
}

// refused passes the provider's refusal on, in its words.
func (a *answer) refused(res *http.Response, text []byte) {
	if a.started {
		a.fail(res.StatusCode, "refused", clip(string(text), 2000))
		return
	}
	a.start(res)
	_, _ = a.w.Write(text)
}

// stopped answers a request that never went.
func (a *answer) stopped(err error) {
	var spent budgetError
	var pause pauseError
	switch {
	case errors.As(err, &spent):
		// insufficient_quota: what every client takes for "don't try again"
		a.fail(http.StatusPaymentRequired, "insufficient_quota", "llmgate: "+err.Error())
	case errors.As(err, &pause):
		if !a.started {
			a.w.Header().Set("Retry-After", strconv.Itoa(int(time.Until(pause.until)/time.Second)+1))
		}
		a.fail(http.StatusTooManyRequests, "provider_pause", "llmgate: "+err.Error())
	case errors.Is(err, context.Canceled):
	default:
		a.fail(http.StatusServiceUnavailable, "llmgate", "llmgate: "+err.Error())
	}
}

func (a *answer) fail(status int, code, msg string) {
	if !a.started {
		fail(a.w, status, code, msg)
		return
	}
	_ = a.write([]byte("data: " + string(errorBody(status, code, msg)) + "\n\n"))
}

func fail(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(errorBody(status, code, msg), '\n'))
}

func errorBody(status int, code, msg string) []byte {
	b, _ := json.Marshal(map[string]any{"error": map[string]any{"message": msg, "type": code, "code": code, "status": status}})
	return b
}

// --- sizes ------------------------------------------------------------------------

// guess estimates a prompt's tokens from its request's bytes: a quarter of
// them, corrected by what each model's answers say it was.
type guess struct {
	mu    sync.Mutex
	ratio map[string]float64
}

func (g *guess) tokens(model string, bytes int) int64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return int64(float64(bytes) * cmp.Or(g.ratio[model], 0.25))
}

func (g *guess) saw(model string, bytes int, prompt int64) {
	if bytes == 0 {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ratio == nil {
		g.ratio = map[string]float64{}
	}
	old := cmp.Or(g.ratio[model], 0.25)
	g.ratio[model] = old + (min(float64(prompt)/float64(bytes), 1)-old)/5
}

// usage reads an answer's usage as it passes, on either wire.
type usage struct {
	sse                            bool
	line                           []byte
	prompt, cached, output, pieces int64 // pieces: of an answer that never says its usage
}

func (u *usage) write(b []byte) {
	for u.sse {
		i := bytes.IndexByte(b, '\n')
		if i < 0 {
			break
		}
		u.take(append(u.line, b[:i]...))
		u.line, b = u.line[:0], b[i+1:]
	}
	u.line = append(u.line, b...)
}

func (u *usage) done() {
	u.take(u.line)
	u.line = nil
}

func (u *usage) take(line []byte) {
	if u.sse {
		var ok bool
		if line, ok = bytes.CutPrefix(line, []byte("data:")); !ok {
			return
		}
		u.pieces++
	} else {
		u.pieces = int64(len(line)) / 4
	}
	if !bytes.Contains(line, []byte(`"usage"`)) {
		return
	}
	type details struct {
		Cached int64 `json:"cached_tokens"`
	}
	type counts struct {
		Prompt  int64    `json:"prompt_tokens"`
		Output  int64    `json:"completion_tokens"`
		Details details  `json:"prompt_tokens_details"`
		In      int64    `json:"input_tokens"` // the Responses API's names
		Out     int64    `json:"output_tokens"`
		InMore  *details `json:"input_tokens_details"`
	}
	var o struct {
		Usage    *counts
		Response struct{ Usage *counts }
	}
	if json.Unmarshal(line, &o) != nil {
		return
	}
	c := cmp.Or(o.Usage, o.Response.Usage)
	if c == nil {
		return
	}
	u.prompt, u.output, u.cached = c.Prompt+c.In, c.Output+c.Out, c.Details.Cached
	if c.InMore != nil {
		u.cached += c.InMore.Cached
	}
}

func clip(s string, n int) string {
	if s = strings.Join(strings.Fields(s), " "); len(s) > n {
		return s[:n] + "…"
	}
	return s
}
