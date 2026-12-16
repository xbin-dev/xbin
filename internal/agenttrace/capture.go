package agenttrace

// capture.go — one session's capture in memory: the index of its file
// (its chunks by ordinal and hash, its calls, its events), what a finished
// call adds to it, and the cap past which the oldest calls' own chunks go.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"

	"github.com/xbin-dev/xbin/internal/llm"
	sdkllm "github.com/xbin-dev/xbin/sdk/llm"
)

// chunk is one part's bytes in the file.
type chunk struct {
	chunkHead
	off  int64 // where its sealed bytes (B) start in the file
	blen int
}

// callRow is a C frame: one call.
type callRow struct {
	N        int                        `json:"n"`
	At       int64                      `json:"at"`
	Ms       int64                      `json:"ms"`
	TTFT     int64                      `json:"ttft"` // -1: no byte came
	Model    string                     `json:"model"`
	Served   string                     `json:"served"`
	Effort   string                     `json:"effort"`
	Params   map[string]json.RawMessage `json:"params"`
	Status   string                     `json:"status"`
	HTTP     int                        `json:"http"`
	Error    string                     `json:"error"`
	Attempts []attemptRow               `json:"attempts"`
	Held     int64                      `json:"held"`
	RetryOf  int                        `json:"retryOf"`
	Client   recipe                     `json:"client"`
	Up       *recipe                    `json:"up,omitempty"`
	Usage    usage                      `json:"usage"`
	Cost     *float64                   `json:"cost,omitempty"`
	Finish   string                     `json:"finish"`
	RespID   string                     `json:"respId"`
	Text     int                        `json:"text"`   // the answer's text: a chunk's ordinal, -1 none
	Reason   int                        `json:"reason"` // its reasoning: likewise
	Tools    []toolCall                 `json:"tools"`
	Cut      bool                       `json:"cut"`
	Groups   map[string]int64           `json:"g"` // the client request's bytes per part group
}

type attemptRow struct {
	At         int64  `json:"at"`
	Status     int    `json:"status"`
	Ms         int64  `json:"ms"`
	TTFT       *int64 `json:"ttftMs"`
	RetryAfter *int64 `json:"retryAfter"`
	HeldMs     int64  `json:"heldMs"`
	Error      string `json:"error"`
}

// side is a recipe's side: what the client sent, what was sent on.
const (
	sideClient = 0
	sideUp     = 1
)

// capture is one session's capture.
type capture struct {
	mu   sync.RWMutex
	path string
	hdr  header
	meta meta

	metaOK bool  // the M frame is in the file
	size   int64 // the file's size (0: not made yet)
	chunks map[int]*chunk
	byHash map[string]int
	nextO  int // the next chunk's ordinal
	calls  map[int]*callRow
	gaps   map[int]string
	events []event
	gone   map[int]bool // ordinals the cap dropped
	// goneHash: what is known of each dropped chunk (its head: hash, kind,
	// length), so the requests that held it still say what they held
	goneHash map[int]chunkHead
	rev      int

	// a live session's
	live    bool
	keep    atomic.Bool // capture is on for it (its person's switch may turn it off)
	dropped atomic.Bool // its history entry went: nothing more is written
	nmu     sync.Mutex  // nextN and lost: asked on a call's path, never behind a write
	nextN   int         // the last number Next gave
	lost    []int       // calls numbered and dropped before they were written (a full queue): a gap, with the next write
	last    [2]struct {
		n     int
		ents  []ent
		depth int
	}

	// derived on reading, at rev, under dmu: rebuilt recipes, presence
	dmu        sync.Mutex
	memo       map[memoKey][]ent
	derived    *derivedIndex
	derivedRev int
	steps      []obj
	stepsRev   int
}

func newCapture(path string, h header) *capture {
	return &capture{path: path, hdr: h, chunks: map[int]*chunk{}, byHash: map[string]int{}, calls: map[int]*callRow{}, gaps: map[int]string{}, gone: map[int]bool{}, goneHash: map[int]chunkHead{}}
}

// batch is what one write adds: frames, and what they index once written.
type batch struct {
	buf    bytes.Buffer
	chunks []*chunk
	bOffs  []int64 // each new chunk's B offset within buf
	calls  []*callRow
	events []event
	gaps   []gap
	meta   bool
}

// put writes b at the end of the file and indexes what it holds. c.mu held.
// A capture that was dropped (its history entry deleted) writes nothing
// more: no write lands after a deletion and makes the file again.
func (c *capture) put(b *batch) error {
	if b.buf.Len() == 0 || c.dropped.Load() {
		return nil
	}
	var pre bytes.Buffer
	if c.size == 0 { // a new file: its header first
		h, _ := json.Marshal(c.hdr)
		frame(&pre, frHeader, h)
	}
	buf := append(pre.Bytes(), b.buf.Bytes()...)
	size, at, err := appendFrames(c.path, c.size, buf)
	if err != nil {
		return err
	}
	at += int64(pre.Len())
	c.size = size
	for i, ch := range b.chunks {
		ch.off = at + b.bOffs[i]
		c.chunks[ch.Ord] = ch
		c.byHash[ch.H] = ch.Ord
	}
	for _, r := range b.calls {
		c.calls[r.N] = r
	}
	for _, g := range b.gaps {
		for _, n := range g.N {
			c.gaps[n] = g.Why
		}
	}
	c.events = append(c.events, b.events...)
	if b.meta {
		c.metaOK = true
	}
	c.rev += len(b.chunks) + len(b.calls) + len(b.events) + len(b.gaps)
	return nil
}

// sealed adds a sealed frame of typ holding v to b.
func (b *batch) sealed(s *sealer, typ byte, v any) error {
	plain, err := json.Marshal(v)
	if err != nil {
		return err
	}
	blob, err := s.seal(typ, "", plain)
	if err != nil {
		return err
	}
	frame(&b.buf, typ, blob)
	return nil
}

// chunkOf is the ordinal of the part with bytes p, adding it to b when the
// capture holds none yet.
func (c *capture) chunkOf(s *sealer, b *batch, pending map[string]*chunk, p []byte, kind, enc string, m partMeta) (int, error) {
	sum := sha256.Sum256(p)
	h := hex.EncodeToString(sum[:])
	if o, ok := c.byHash[h]; ok && !c.gone[o] {
		return o, nil
	}
	if ch := pending[h]; ch != nil {
		return ch.Ord, nil
	}
	ch := &chunk{chunkHead: chunkHead{Ord: c.nextO, H: h, Kind: kind, Enc: enc, N: len(p), Units: units(textOf(enc, p)), Meta: m}}
	if enc == "text" && kind == "reasoning.opaque" {
		ch.Units = 0 // opaque: no text a person reads
	}
	ah, _ := json.Marshal(ch.chunkHead)
	a, err := s.seal('A', "", ah)
	if err != nil {
		return 0, err
	}
	bb, err := s.seal('B', h, pack(p))
	if err != nil {
		return 0, err
	}
	payload, bAt := chunkPayload(a, bb)
	b.bOffs = append(b.bOffs, int64(b.buf.Len())+5+int64(bAt))
	frame(&b.buf, frChunk, payload)
	ch.blen = len(bb)
	c.nextO++
	b.chunks = append(b.chunks, ch)
	pending[h] = ch
	return ch.Ord, nil
}

// units is s's length in UTF-16 code units (a JS string's).
func units(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

// groupOf is the context-stack group a part kind is drawn in (PART_GROUP).
func groupOf(kind string) string {
	switch {
	case kind == "sys.summary":
		return "summary"
	case strings.HasPrefix(kind, "sys.") || kind == "harness.system" || kind == "msg.reminder":
		return "sys"
	case kind == "instr.file" || kind == "mcp.instr":
		return "instr"
	case kind == "tool.def" || kind == "harness.tools":
		return "tools"
	case kind == "msg.user":
		return "user"
	case kind == "msg.assistant" || kind == "msg.calls" || strings.HasPrefix(kind, "reasoning."):
		return "asst"
	case kind == "msg.tool":
		return "result"
	case kind == "msg.stub":
		return "stub"
	case kind == "attach.image":
		return "media"
	}
	return "other"
}

// split makes body's recipe, adding its new parts to b.
func (c *capture) split(s *sealer, b *batch, pending map[string]*chunk, body []byte, groups map[string]int64) ([]ent, error) {
	segs := scan(body)
	ents := make([]ent, 0, len(segs))
	for _, sg := range segs {
		if !sg.part { // copied: a literal must not keep the whole body alive
			ents = append(ents, ent{ord: -1, lit: append([]byte(nil), body[sg.a:sg.b]...)})
			continue
		}
		o, err := c.chunkOf(s, b, pending, body[sg.a:sg.b], sg.kind, sg.enc, sg.meta)
		if err != nil {
			return nil, err
		}
		ents = append(ents, ent{ord: o})
		if groups != nil {
			groups[groupOf(sg.kind)] += int64(sg.b - sg.a)
		}
	}
	return ents, nil
}

// recipeOf is the recipe of ents (the body of path) on side, as an edit of
// the side's last one, and that remembered as the last.
func (c *capture) recipeOf(side, n int, body []byte, ents []ent, path string) recipe {
	l := &c.last[side]
	r := recipe{Mid: ents}
	if l.n < n { // an edit only ever of an earlier call's
		r = edit(ents, l.ents, l.n, l.depth)
	}
	sum := sha256.Sum256(body)
	r.Sha, r.Len, r.Total, r.Path, r.Wire = hex.EncodeToString(sum[:]), len(body), len(ents), path, wireOf(path)
	for _, e := range ents {
		if !e.isLit() {
			r.Parts++
		}
	}
	if n > l.n {
		l.n, l.ents, l.depth = n, ents, r.depth
	}
	return r
}

func wireOf(path string) string {
	if path == sdkllm.PathResponses {
		return "responses"
	}
	return "chat"
}

// add is one finished call: its sends become calls, sealed and appended.
// A vault that is sealed now leaves the calls numbered and not kept (a
// gap, in the clear: numbers and the reason alone). c.mu held.
func (c *capture) add(v Vault, call *llm.CapturedCall) error {
	ns := []int{call.N}
	if len(call.Sends) > 0 {
		ns = ns[:0]
		for _, s := range call.Sends {
			ns = append(ns, s.N)
		}
	}
	s, err := newSealer(v, c.hdr.User, c.hdr.Stamp, c.hdr.ID)
	if err != nil {
		return c.gap(ns, gapSealed)
	}
	defer s.close()
	b := &batch{}
	if !c.metaOK {
		if err := b.sealed(s, frMeta, c.meta); err != nil {
			return c.gap(ns, gapBehind)
		}
		b.meta = true
	}
	pending := map[string]*chunk{}
	groups := map[string]int64{}
	cents, err := c.split(s, b, pending, call.Client, groups)
	if err != nil {
		return c.gap(ns, gapBehind)
	}
	params := paramsOf(call.Client)
	rows := []*callRow{}
	if len(call.Sends) == 0 { // refused before anything was sent
		r := &callRow{N: call.N, At: call.Start.UnixMilli(), Ms: call.End.Sub(call.Start).Milliseconds(), TTFT: -1, Model: call.Model, Served: call.Served,
			Effort: call.Effort, Params: params, Status: "error", HTTP: call.Status, Error: errorText(call.ErrorBody), Attempts: []attemptRow{},
			Text: -1, Reason: -1, Tools: []toolCall{}, Groups: groups}
		if call.Canceled {
			r.Status = "cancelled"
		}
		r.Client = c.recipeOf(sideClient, r.N, call.Client, cents, call.Path)
		rows = append(rows, r)
	}
	first := 0
	for i, sd := range call.Sends {
		r := &callRow{N: sd.N, At: sd.Start.UnixMilli(), Ms: sd.End.Sub(sd.Start).Milliseconds(), TTFT: -1, Model: call.Model, Served: call.Served,
			Effort: call.Effort, Params: params, HTTP: sd.Status, Held: sd.Held.Milliseconds(), Text: -1, Reason: -1, Tools: []toolCall{}, Groups: groups}
		if !sd.FirstByte.IsZero() {
			r.TTFT = sd.FirstByte.Sub(sd.Start).Milliseconds()
		}
		if i == 0 {
			first = sd.N
		} else {
			r.RetryOf = first
		}
		r.Client = c.recipeOf(sideClient, r.N, call.Client, cents, call.Path)
		if !bytes.Equal(sd.Body, call.Client) {
			uents, err := c.split(s, b, pending, sd.Body, nil)
			if err != nil {
				return c.gap(ns, gapBehind)
			}
			up := c.recipeOf(sideUp, r.N, sd.Body, uents, sd.Path)
			r.Up = &up
		}
		r.Attempts = attemptsOf(sd)
		a := readAnswer(wireOf(sd.Path), sd.Answer, sd.AnswerTail, sd.Cut)
		r.Status, r.Error = statusOf(call, sd, a, i == len(call.Sends)-1)
		r.Usage = a.Usage
		if !r.Usage.Has && sd.HasUsage {
			r.Usage = usage{In: sd.Usage.InputTokens, Out: sd.Usage.OutputTokens, Reasoning: sd.Usage.ReasoningTokens, Has: true}
		}
		if sd.HasUsage && sd.Usage.Cost != nil {
			cost := *sd.Usage.Cost
			r.Cost = &cost
		}
		r.Finish, r.RespID, r.Cut = a.Finish, a.ID, a.Cut
		if a.Text.Len() > 0 {
			if r.Text, err = c.chunkOf(s, b, pending, []byte(a.Text.String()), "msg.assistant", "text", partMeta{Role: "assistant"}); err != nil {
				return c.gap(ns, gapBehind)
			}
		}
		switch {
		case a.Reasoning.Len() > 0:
			if r.Reason, err = c.chunkOf(s, b, pending, []byte(a.Reasoning.String()), "reasoning.text", "text", partMeta{}); err != nil {
				return c.gap(ns, gapBehind)
			}
		case len(a.Opaque) > 0:
			if r.Reason, err = c.chunkOf(s, b, pending, a.Opaque, "reasoning.opaque", "text", partMeta{}); err != nil {
				return c.gap(ns, gapBehind)
			}
		}
		for _, t := range a.Tools {
			sum := sha256.Sum256([]byte(t.Args))
			r.Tools = append(r.Tools, toolCall{ID: t.ID, Name: t.Name, ArgsHash: hex.EncodeToString(sum[:]), ArgsPreview: clipUnits(t.Args, snippetUnits)})
		}
		rows = append(rows, r)
	}
	for _, r := range rows {
		if err := b.sealed(s, frCall, r); err != nil {
			return c.gap(ns, gapBehind)
		}
	}
	b.calls = rows
	return c.put(b)
}

// gap writes calls ns as not kept, for why. c.mu held.
func (c *capture) gap(ns []int, why string) error {
	b := &batch{}
	g := gap{N: ns, Why: why}
	raw, _ := json.Marshal(g)
	frame(&b.buf, frGap, raw)
	b.gaps = []gap{g}
	if err := c.put(b); err != nil {
		return err
	}
	if why == gapSealed {
		return errSealed
	}
	return errors.New("the call was not kept")
}

// snippetUnits is LIMITS.snippet.
const snippetUnits = 240

// clipUnits is s cut to at most n UTF-16 units, never inside a character.
func clipUnits(s string, n int) string {
	u := 0
	for i, r := range s {
		w := utf16.RuneLen(r)
		if u+w > n {
			return s[:i]
		}
		u += w
	}
	return s
}

func attemptsOf(sd *llm.CapturedSend) []attemptRow {
	out := make([]attemptRow, 0, len(sd.Tries))
	for i, t := range sd.Tries {
		a := attemptRow{At: t.Start.UnixMilli(), Status: t.Status, HeldMs: t.Held.Milliseconds(), Error: t.Err}
		end := sd.End
		if i+1 < len(sd.Tries) {
			end = sd.Tries[i+1].Start.Add(-sd.Tries[i+1].Held)
		}
		a.Ms = max(end.Sub(t.Start).Milliseconds(), 0)
		if t.RetryAfter >= 0 {
			ra := t.RetryAfter.Milliseconds()
			a.RetryAfter = &ra
		}
		if i == len(sd.Tries)-1 { // the last try is the one that answered
			if a.Status == 0 {
				a.Status = sd.Status
			}
			if !sd.FirstByte.IsZero() {
				ttft := sd.FirstByte.Sub(t.Start).Milliseconds()
				a.TTFT = &ttft
			}
			if a.Error == "" && sd.Err != "" && (sd.Status < 200 || sd.Status >= 300) {
				a.Error = sd.Err
			}
		}
		out = append(out, a)
	}
	return out
}

// statusOf is how a send ended, and what failed.
func statusOf(call *llm.CapturedCall, sd *llm.CapturedSend, a *answer, last bool) (string, string) {
	switch {
	case sd.Withheld:
		why := "the upstream refused it (" + http.StatusText(sd.Status) + "); the connector sent the request again another way"
		if len(sd.Tries) > 0 && sd.Tries[len(sd.Tries)-1].Err != "" {
			why = errorText([]byte(sd.Tries[len(sd.Tries)-1].Err)) + " — the connector sent the request again another way"
		}
		return "error", clipBytes(why, errorMax)
	case last && call.Canceled && (sd.Status == 499 || sd.Err != "" || !sd.HasUsage):
		return "cancelled", "the client went away before the answer ended"
	case sd.Status >= 200 && sd.Status < 300 && sd.Err == "" && a.Error == "":
		return "ok", ""
	case a.Error != "":
		return "error", clipBytes(a.Error, errorMax)
	case len(sd.Tries) > 0 && sd.Tries[len(sd.Tries)-1].Err != "":
		return "error", clipBytes(errorText([]byte(sd.Tries[len(sd.Tries)-1].Err)), errorMax)
	case sd.Err != "":
		return "error", clipBytes(sd.Err, errorMax)
	}
	return "error", fmt.Sprintf("HTTP %d", sd.Status)
}

// errorMax is an error's length at most (8 KiB).
const errorMax = 8 << 10

// errorText is an error answer's message (an OpenAI-shaped error), else
// its bytes.
func errorText(body []byte) string {
	if e, ok := sdkllm.ParseError(body); ok && e.Message != "" {
		return clipBytes(e.Message, errorMax)
	}
	return clipBytes(strings.TrimSpace(string(bytes.ToValidUTF8(body, []byte("�")))), errorMax)
}

func clipBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && n < len(s) && s[n]&0xc0 == 0x80 {
		n--
	}
	return s[:n]
}

// event appends e (sealed). c.mu held. A sealed vault leaves it out.
func (c *capture) event(v Vault, e event) error {
	s, err := newSealer(v, c.hdr.User, c.hdr.Stamp, c.hdr.ID)
	if err != nil {
		return err
	}
	defer s.close()
	b := &batch{}
	if !c.metaOK {
		if err := b.sealed(s, frMeta, c.meta); err != nil {
			return err
		}
		b.meta = true
	}
	if err := b.sealed(s, frEvent, e); err != nil {
		return err
	}
	b.events = []event{e}
	return c.put(b)
}

// ---- loading ----

// load reads a capture's file: every frame but the chunks' content, which
// is opened only when it is read. The vault must be open.
func load(v Vault, path string) (*capture, error) {
	h, err := readHeader(path)
	if err != nil {
		return nil, err
	}
	c := newCapture(path, h)
	s, err := newSealer(v, h.User, h.Stamp, h.ID)
	if err != nil {
		return nil, err
	}
	defer s.close()
	end, err := readFrames(path, func(fr rawFrame) error {
		switch fr.typ {
		case frHeader:
		case frMeta:
			p, err := s.open(frMeta, "", fr.payload)
			if err != nil {
				return errOpen
			}
			if json.Unmarshal(p, &c.meta) == nil {
				c.metaOK = true
			}
		case frChunk:
			p, err := s.open('A', "", fr.a)
			if err != nil {
				return errOpen
			}
			ch := &chunk{off: fr.bOff, blen: fr.bLen}
			if json.Unmarshal(p, &ch.chunkHead) != nil {
				return nil
			}
			c.chunks[ch.Ord], c.byHash[ch.H] = ch, ch.Ord
			c.nextO = max(c.nextO, ch.Ord+1)
		case frCall:
			p, err := s.open(frCall, "", fr.payload)
			if err != nil {
				return errOpen
			}
			var r callRow
			if json.Unmarshal(p, &r) == nil && r.N > 0 {
				c.calls[r.N] = &r
			}
		case frEvent:
			p, err := s.open(frEvent, "", fr.payload)
			if err != nil {
				return errOpen
			}
			var e event
			if json.Unmarshal(p, &e) == nil {
				c.events = append(c.events, e)
			}
		case frGap:
			var g gap
			if json.Unmarshal(fr.payload, &g) == nil {
				for _, n := range g.N {
					c.gaps[n] = g.Why
				}
			}
		case frEvict:
			p, err := s.open(frEvict, "", fr.payload)
			if err != nil {
				return errOpen
			}
			var heads []chunkHead
			if json.Unmarshal(p, &heads) == nil {
				for _, h := range heads {
					c.gone[h.Ord], c.goneHash[h.Ord] = true, h
					if ch := c.chunks[h.Ord]; ch != nil { // (a frame before the drop that named it)
						delete(c.byHash, ch.H)
						delete(c.chunks, h.Ord)
					}
				}
			}
		}
		c.rev++
		return nil
	})
	if err != nil {
		return nil, err
	}
	c.size = end
	for n := range c.calls {
		c.nextN = max(c.nextN, n)
	}
	for n := range c.gaps {
		c.nextN = max(c.nextN, n)
	}
	return c, nil
}

// errOpen: a frame does not open with the key derived for its person: the
// file is another account's, or was changed.
var errOpen = errors.New("the capture does not open with its person's key")

// chunkBytes is a chunk's content, opened. c.mu held (read).
func (c *capture) chunkBytes(s *sealer, ch *chunk) ([]byte, error) {
	blob, err := readAt(c.path, ch.off, ch.blen)
	if err != nil {
		return nil, err
	}
	p, err := s.open('B', ch.H, blob)
	if err != nil {
		return nil, errOpen
	}
	return unpack(p, ch.N)
}

// ---- the cap ----

// headBytes is about what a chunk's head takes, sealed, in a frame.
const headBytes = 200

// shrink drops the oldest calls' own chunks until the file is at most
// keep bytes: the chunks the newest calls hold stay, those only older
// calls held go, and those calls' requests can no longer be shown (their
// recipes, timing and answers stay). The file is written anew beside and
// renamed over the old. c.mu held.
func (c *capture) shrink(v Vault, keep int64) error {
	ns := make([]int, 0, len(c.calls))
	for n := range c.calls {
		ns = append(ns, n)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(ns)))
	kept := map[int]bool{}
	var size int64
	// what stays whatever goes: every frame but the chunks (the calls, the
	// events, the gaps), and the X frame naming every dropped chunk
	var fixed int64
	if _, err := readFrames(c.path, func(fr rawFrame) error {
		if fr.typ != frChunk && fr.typ != frEvict {
			fixed += fr.end - fr.off
		}
		return nil
	}); err != nil {
		return err
	}
	budget := keep - fixed - int64(len(c.goneHash)+len(c.chunks)/2)*headBytes
	for i, n := range ns {
		r := c.calls[n]
		var add int64
		var adds []int
		for side := range 2 {
			ents, err := c.recipe(n, side)
			if err != nil {
				continue
			}
			for _, e := range ents {
				if e.ord >= 0 && !kept[e.ord] && !c.gone[e.ord] {
					if ch := c.chunks[e.ord]; ch != nil {
						add += int64(ch.blen) + headBytes
						adds = append(adds, e.ord)
					}
				}
			}
		}
		for _, o := range []int{r.Text, r.Reason} {
			if o >= 0 && !kept[o] && c.chunks[o] != nil {
				add += int64(c.chunks[o].blen) + headBytes
				adds = append(adds, o)
			}
		}
		if i > 0 && size+add > budget {
			break
		}
		size += add
		for _, o := range adds {
			kept[o] = true
		}
	}
	var drop []int
	for o := range c.chunks {
		if !kept[o] {
			drop = append(drop, o)
		}
	}
	if len(drop) == 0 {
		return nil
	}
	sort.Ints(drop)
	s, err := newSealer(v, c.hdr.User, c.hdr.Stamp, c.hdr.ID)
	if err != nil {
		return err
	}
	defer s.close()
	heads := make([]chunkHead, 0, len(drop))
	for _, o := range drop {
		heads = append(heads, c.chunks[o].chunkHead)
	}
	for _, h := range c.goneHash { // every drop so far: the file written anew holds one X frame of them all
		heads = append(heads, h)
	}
	evict, _ := json.Marshal(heads)
	blob, err := s.seal(frEvict, "", evict)
	if err != nil {
		return err
	}
	return c.rewrite(kept, blob, drop)
}

// rewrite writes the file anew without the chunks not in kept, and an X
// frame naming them. c.mu held.
func (c *capture) rewrite(kept map[int]bool, evict []byte, drop []int) error {
	tmp := c.path + ".new"
	var out bytes.Buffer
	out.WriteString(magic)
	offs := map[int]int64{}
	at := make(map[int64]int, len(c.chunks)) // a chunk's B offset → its ordinal
	for o, ch := range c.chunks {
		at[ch.off] = o
	}
	_, err := readFrames(c.path, func(fr rawFrame) error {
		if fr.typ == frChunk {
			ord, ok := at[fr.bOff]
			if !ok || !kept[ord] {
				return nil
			}
			b, err := readAt(c.path, fr.bOff, fr.bLen)
			if err != nil {
				return err
			}
			payload, bAt := chunkPayload(fr.a, b)
			offs[ord] = int64(out.Len()) + 5 + int64(bAt)
			frame(&out, frChunk, payload)
			return nil
		}
		if fr.typ != frEvict { // (the one written below holds every drop)
			frame(&out, fr.typ, fr.payload)
		}
		return nil
	})
	if err != nil {
		return err
	}
	frame(&out, frEvict, evict)
	if err := writeNew(tmp, c.path, out.Bytes()); err != nil {
		return err
	}
	for o, ch := range c.chunks {
		if off, ok := offs[o]; ok {
			ch.off = off
		}
	}
	for _, o := range drop {
		c.gone[o] = true
		if ch := c.chunks[o]; ch != nil {
			c.goneHash[o] = ch.chunkHead
			delete(c.byHash, ch.H)
		}
		delete(c.chunks, o)
	}
	c.size = int64(out.Len())
	c.rev++
	return nil
}

// sinceMs is t in ms since the epoch, 0 for the zero time.
func sinceMs(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

// lose numbers call's calls as not kept (the queue was full): said in the
// file with the next write. Asked on a call's path: never behind a write.
func (c *capture) lose(call *llm.CapturedCall) {
	c.nmu.Lock()
	defer c.nmu.Unlock()
	if len(call.Sends) == 0 {
		c.lost = append(c.lost, call.N)
		return
	}
	for _, sd := range call.Sends {
		c.lost = append(c.lost, sd.N)
	}
}

// flushLost writes the calls lose numbered as a gap. c.mu held.
func (c *capture) flushLost() {
	c.nmu.Lock()
	lost := c.lost
	c.lost = nil
	c.nmu.Unlock()
	if len(lost) > 0 {
		_ = c.gap(lost, gapBehind)
	}
}
