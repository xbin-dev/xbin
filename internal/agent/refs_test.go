package agent

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// head is the first bytes of a PNG of that size: all a picture's type and
// size are read from.
func head(w, h int) []byte {
	b := append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR"), byte(w>>24), byte(w>>16), byte(w>>8), byte(w), byte(h>>24), byte(h>>16), byte(h>>8), byte(h), 8, 6, 0, 0, 0)
	return append(b, make([]byte, 40)...)
}

func pic(w, h, bytes int) map[string]any {
	b := head(w, h)
	b = append(b, make([]byte, max(0, bytes-len(b)))...)
	return map[string]any{"type": "image", "mimeType": "image/svg+xml", "data": base64.StdEncoding.EncodeToString(b)}
}

func wrapped(c map[string]any) map[string]any { return map[string]any{"type": "content", "content": c} }

// An image item is named: its type and size as its bytes say, whatever was
// declared, and a place among the event's image items that finds its bytes
// again. What is no picture is counted. Everything else of the event stays,
// byte for byte.
func TestRefData(t *testing.T) {
	run := strings.Repeat("QUJD", runMax/4+1)
	raw := func(s string) Event { return Event{Seq: 7, Type: EvToolUpdate, Data: json.RawMessage(s)} }
	one := pic(1600, 900, 5000)["data"].(string)
	for name, c := range map[string]struct {
		in   Event
		want string // "": as it is
		pics []int  // the picture's width by place; 0: none there
	}{
		"a picture among other items": {
			raw(`{"id":"t","content":[{"type":"content","content":{"type":"text","text":"\"image\" \\"}},{"type":"content","content":{"type":"image","data":"` + one + `","mimeType":"image/svg+xml","annotations":{"a":[1,{}]}}},{"type":"diff","path":"x"}],"n":1.50,"status":"completed"}`),
			`{"id":"t","content":[{"type":"content","content":{"type":"text","text":"\"image\" \\"}},{"type":"content","content":{"type":"image","mimeType":"image/png","ref":"7.0","bytes":5000,"w":1600,"h":900}},{"type":"diff","path":"x"}],"n":1.50,"status":"completed"}`,
			[]int{1600, 0},
		},
		"a bare item, one that is no picture, one without data": {
			raw(`{"content":[{"type":"image","data":"PHN2ZyB4bWxucz0iaHR0cDovL3d3dy53My5vcmcvMjAwMC9zdmciPjwvc3ZnPg=="},{"type":"image","data":"` + one + `"},{"type":"content","content":{"type":"image","uri":"file:///x"}},{"type":"image","data":17}]}`),
			`{"content":[{"type":"image","mimeType":"","other":true},{"type":"image","mimeType":"image/png","ref":"7.1","bytes":5000,"w":1600,"h":900},{"type":"content","content":{"type":"image","mimeType":"","other":true}},{"type":"image","mimeType":"","other":true}]}`,
			[]int{0, 1600, 0, 0, 0},
		},
		"read as JSON.parse reads it: escapes, spaces, the last of two": {
			raw(`{ "content" : [ {"type":"text","\u0074ype" : "content", "content":{"type":"text"}, "content" : { "data":"x", "type":"\u0069mage" , "data" : "` + strings.ReplaceAll(one, "A", `\u0041`) + `" } } ], "x":"image" , "y":"` + run + `"}`),
			`{ "content" : [ {"type":"text","\u0074ype" : "content", "content":{"type":"text"}, "content" : {"type":"image","mimeType":"image/png","ref":"7.0","bytes":5000,"w":1600,"h":900} } ], "x":"image" , "y":"` + run + `"}`,
			[]int{1600},
		},
		"an agent can't forge a ref": {
			raw(`{"content":[{"type":"image","mimeType":"image/png","ref":"1.0","w":5,"h":5}]}`),
			`{"content":[{"type":"image","mimeType":"","other":true}]}`,
			[]int{0},
		},
		"long base64 in what the tool was given and answered": {
			raw(`{"rawInput":{"file":"` + run + `=="},"rawOutput":[{"url":"data:image/png;base64,` + run + `"},"` + run[:runMax] + `","\u0041\n` + run + `\/` + run + ` end","\\"],"output":"` + run + `","` + "k" + `":1}`),
			fmt.Sprintf(`{"rawInput":{"file":"(%d bytes not sent)"},"rawOutput":[{"url":"data:image/png;base64,(%d bytes not sent)"},"%s","\u0041\n(%d bytes not sent) end","\\"],"output":"%s","k":1}`, len(run)+2, len(run), run[:runMax], 2*len(run)+1, run),
			nil,
		},
		"a text, however long":         {raw(`{"rawOutput":"` + strings.Repeat("some words and code_1() { }\\n", 2000) + `","content":[{"type":"content","content":{"type":"text","text":"image"}}]}`), "", nil},
		"a number is no run":           {raw(`{"rawOutput":[` + strings.Repeat("1", runMax+9) + `]}`), "", nil},
		"a request is shown as it is":  {Event{Seq: 7, Type: EvPermissionRequest, Data: json.RawMessage(`{"toolCall":{"content":[{"type":"image","data":"` + one + `"}]}}`)}, "", nil},
		"content that is no list":      {raw(`{"content":{"type":"image","data":"` + one + `"}}`), "", nil},
		"no object at all":             {raw(`"image"`), "", nil},
		"an image in the text, quoted": {raw(`{"content":"[{\"type\":\"image\",\"data\":\"` + one + `\"}]"}`), "", nil},
	} {
		if !json.Valid(c.in.Data) {
			t.Fatalf("%s: the case is no JSON", name)
		}
		before := string(c.in.Data)
		got := string(RefData(c.in))
		want := c.want
		if want == "" {
			want = before
		}
		if got != want {
			t.Errorf("%s:\n got %.600s\nwant %.600s", name, got, want)
		}
		if string(c.in.Data) != before {
			t.Errorf("%s: the event itself was changed", name)
		}
		if !json.Valid([]byte(got)) {
			t.Errorf("%s: the form by reference is no JSON", name)
		}
		for i, w := range c.pics {
			p, err := PictureOf(c.in, i)
			if (w == 0) != errors.Is(err, ErrNoPicture) || p.W != w {
				t.Errorf("%s: picture %d: %d × %d, %v; want width %d", name, i, p.W, p.H, err, w)
			}
		}
	}
	if evs := []Event{raw(`{"content":[{"type":"image","data":"` + one + `"}]}`), ev(EvStatus, map[string]any{"status": "idle"})}; len(ByRef(evs)[0].Data) > 200 || len(evs[0].Data) < 5000 || !reflect.DeepEqual(ByRef(evs)[1], evs[1]) {
		t.Error("ByRef: the list's own events were changed, or one without a picture was")
	}
}

func TestParseRef(t *testing.T) {
	for ref, want := range map[string]string{"7.0": "7/0", "12.31": "12/31", "": "", "7": "", "7.": "", ".1": "", "0.0": "", "7.-1": "", "7.1.2": "", "a.b": "", "7.99999999999": ""} {
		got := ""
		if seq, i, ok := ParseRef(ref); ok {
			got = fmt.Sprintf("%d/%d", seq, i)
		}
		if got != want {
			t.Errorf("%q: %q, want %q", ref, got, want)
		}
	}
}

// The JSON walkers find what encoding/json finds, whatever the text: the
// members and items of random values, each value's ends, a string's.
func FuzzJSONWalk(f *testing.F) {
	for _, s := range []string{`{}`, `{"a":[1,{"b":"\\"}],"a":"x\"","":null}`, ` [ 1 , "," , {"]":"["} , [ ] , -1.5e3 ] `, `"\\\""`, `{"é":true}`, `[[],[[]],{}]`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		if !utf8.Valid(b) || !json.Valid(b) || !json.Valid(append(append([]byte{'['}, b...), ']')) {
			return
		}
		check := func(what string, got, want []byte) {
			if !bytes.Equal(got, want) {
				t.Fatalf("%s of %q: %q, want %q", what, b, got, want)
			}
		}
		at := space(b, 0)
		check("the value", b[at:valueEnd(b, at)], bytes.Trim(b, " \n\t\r"))
		var obj map[string]json.RawMessage
		if json.Unmarshal(b, &obj) == nil && obj != nil {
			got := map[string][]byte{}
			members(b, 0, func(k string, s, end int) { got[k] = b[s:end] })
			if len(got) != len(obj) {
				t.Fatalf("members of %q: %d, want %d", b, len(got), len(obj))
			}
			for k, v := range obj {
				check("member "+k, got[k], v)
				check("lastField "+k, b[lastField(b, k):][:len(got[k])], v)
			}
		}
		var list []json.RawMessage
		if json.Unmarshal(b, &list) == nil && list != nil {
			n := 0
			items(b, 0, func(s, end int) {
				if n < len(list) {
					check("item", b[s:end], list[n])
				}
				n++
			})
			if n != len(list) {
				t.Fatalf("items of %q: %d, want %d", b, n, len(list))
			}
		}
		// what is cut out of an event leaves JSON, and the rest as it was
		e := Event{Seq: 1, Type: EvToolUpdate, Data: append(append([]byte(`{"rawOutput":`), b...), `,"content":[{"type":"image"}]}`...)}
		if d := RefData(e); !json.Valid(d) || !bytes.HasPrefix(d, e.Data[:13+len(b)]) {
			t.Fatalf("the form by reference of %q: %q", e.Data, d)
		}
	})
}

// workLog is a log of n turns with pictures and long texts in some of its
// calls: what a page's weight is about.
func workLog(r *rand.Rand, n int) []Event {
	var out []Event
	for i := 1; i <= n; i++ {
		for _, e := range longLog(i)[16*(i-1):] { // turn i of it
			out = append(out, e)
			if e.Type != EvToolCall {
				continue
			}
			for k := range r.Intn(4) {
				id := fmt.Sprintf("s%d-%d", i, k)
				var content []any
				for range r.Intn(3) {
					content = append(content, wrapped(pic(1+r.Intn(3000), 1+r.Intn(3000), 1000+r.Intn(30000))))
				}
				if r.Intn(2) == 0 {
					content = append(content, wrapped(map[string]any{"type": "text", "text": strings.Repeat("some <words> ", r.Intn(900))}))
				}
				out = append(out, ev(EvToolCall, map[string]any{"id": id, "kind": "read", "status": "in_progress"}),
					ev(EvToolUpdate, map[string]any{"id": id, "status": "completed", "content": content}))
			}
		}
	}
	return out
}

// Pages by weight, of random logs with pictures in them, by random bounds:
// put together they are the log, byte for byte — with refs, its events'
// other form — each starts at a cut of the whole log with the state there
// (so that folding them one by one gives what the whole log gives), and each
// is as long as its bounds let it be and no longer: out of the ring, across
// the ring and the kept log, and out of an ended session's.
func TestPagesByWeight(t *testing.T) {
	for seed := range int64(8) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			pagesByWeight(t, seed)
		})
	}
}

func pagesByWeight(t *testing.T, seed int64) {
	r := rand.New(rand.NewSource(seed))
	l := NewLog(120, 0)
	dir := filepath.Join(t.TempDir(), "s.events")
	j, err := StartJournal(dir, l, JournalOptions{Segment: int64(20<<10 + r.Intn(200<<10))})
	if err != nil {
		t.Fatal(err)
	}
	var logged []Event
	for i, e := range workLog(r, 24) {
		logged = append(logged, l.Append(e))
		if i%16 == 15 {
			j.Sync()
		}
	}
	j.Sync()
	if ring, _ := l.Since(0); ring[0].Seq == 1 || len(ring) > 120 {
		t.Fatalf("the ring holds %d events from %d: it should have trimmed", len(ring), ring[0].Seq)
	}
	ring, _ := l.Since(0)
	whole := NewLog(0, 1<<30)
	whole.now = func() time.Time { return time.UnixMilli(logged[whole.next-2].TS) }
	for _, e := range logged {
		whole.Append(e)
	}
	asks := []PageAsk{{Limit: 60, Bytes: 131072, Refs: true}, {Limit: 5000, Bytes: 1, Refs: true}, {Bytes: 20000}, {Limit: 7, Refs: true}, {Limit: 5000, Bytes: 1 << 30}}
	for range 2 {
		asks = append(asks, PageAsk{Limit: 1 + r.Intn(300), Bytes: 16<<10 + r.Intn(300<<10), Refs: r.Intn(2) == 0})
	}
	for _, a := range asks {
		for name, src := range map[string]struct {
			evs  []Event
			page func(a PageAsk) Page
		}{
			"the ring":                  {logged, func(a PageAsk) Page { return whole.Page(a, Open{}) }},
			"the ring and the kept log": {logged, func(a PageAsk) Page { return l.PageKept(j, a, Open{}) }},
			"the kept log":              {logged, func(a PageAsk) Page { p, _ := KeptPage(dir, a); return p }},
			"a history entry's events":  {ring, func(a PageAsk) Page { return PageOf(ring, nil, a, Open{}) }},
		} {
			want := src.evs
			if a.Refs {
				want = ByRef(want)
			}
			var pages []Page
			got := []Event{}
			read := func(before uint64) Page {
				b := a
				b.Before = before
				p := src.page(b)
				pages, got = append(pages, p), append(append([]Event{}, p.Events...), got...)
				return p
			}
			if name == "a history entry's events" { // (its log began elsewhere: walk judges a whole one's)
				for p := read(0); p.HasOlder; p = read(p.NextBefore) {
				}
			} else {
				walk(t, src.evs, read, 0)
			}
			if g, w := wire(t, got), wire(t, want); strings.Join(g, "\n") != strings.Join(w, "\n") {
				t.Fatalf("seed %d, %+v, %s: %d events paged, %d logged, or not the same bytes", seed, a, name, len(g), len(w))
			}
			fits(t, fmt.Sprintf("seed %d, %+v, %s", seed, a, name), a, src.evs, want, pages, name != "the ring" && name != "a history entry's events")
		}
	}
	j.Close()
}

// fits holds pages, from the tail back, to a's bounds: what a page's events
// weigh is what they take in the answer; one over the bounds is a single
// span between two cuts, sent whole; and one under them could not have
// started a cut earlier. (short: a page read from a window that began in the
// middle of the log may be shorter, as its cuts are fewer.)
func fits(t *testing.T, what string, a PageAsk, evs, sent []Event, pages []Page, short bool) {
	t.Helper()
	safe := safeCuts(metasOf(evs), Open{})
	weigh := func(lo, hi int) int {
		b, err := json.Marshal(sent[lo:hi])
		if err != nil {
			t.Fatal(err)
		}
		return len(b) - 1 // the brackets, less the last event's comma
	}
	first := evs[0].Seq
	for _, p := range pages {
		if len(p.Events) == 0 {
			t.Fatalf("%s: an empty page", what)
		}
		lo := int(p.Events[0].Seq - first)
		hi := lo + len(p.Events)
		over := func(lo int) bool { return hi-lo > a.limit() || a.Bytes > 0 && weigh(lo, hi) > a.bytes() }
		if over(lo) {
			for i := lo + 1; i < hi; i++ {
				if safe[i] {
					t.Fatalf("%s: the page %d–%d is over its bounds (%d events, %d bytes) and could have been cut at %d", what, lo, hi, hi-lo, weigh(lo, hi), i)
				}
			}
			continue
		}
		if short {
			continue
		}
		for i := lo - 1; i >= 0; i-- {
			if safe[i] {
				if !over(i) {
					t.Fatalf("%s: the page %d–%d could have started at %d (%d bytes)", what, lo, hi, i, weigh(i, hi))
				}
				break
			}
		}
	}
}

// One card heavier than the bound is sent whole, and nothing with it.
func TestPageByWeightHeavyCard(t *testing.T) {
	evs := logOf(
		ev(EvMessageDelta, map[string]any{"role": "user", "text": "look"}),
		ev(EvToolCall, map[string]any{"id": "r", "status": "in_progress"}),
		ev(EvToolUpdate, map[string]any{"id": "r", "status": "completed", "content": []any{wrapped(pic(100, 100, 90000))}}),
		ev(EvTurnEnd, map[string]any{"turn": 1}),
	)
	seqs := func(a PageAsk) (out []uint64) {
		for _, e := range PageOf(evs, nil, a, Open{}).Events {
			out = append(out, e.Seq)
		}
		return out
	}
	for _, c := range []struct {
		a    PageAsk
		want []uint64
	}{
		{PageAsk{Bytes: 20000}, []uint64{4}},                         // the next one weighs 120 KB
		{PageAsk{Bytes: 20000, Before: 4}, []uint64{2, 3}},           // it, whole
		{PageAsk{Bytes: 20000, Before: 2}, []uint64{1}},              //
		{PageAsk{Bytes: 20000, Refs: true}, []uint64{1, 2, 3, 4}},    // its picture isn't sent: it doesn't weigh
		{PageAsk{Bytes: 200000}, []uint64{1, 2, 3, 4}},               //
		{PageAsk{Bytes: 200000, Limit: 1}, []uint64{4}},              // whichever is first
		{PageAsk{Bytes: 1, Refs: true}, []uint64{1, 2, 3, 4}},        // never under 16 KiB
		{PageAsk{Bytes: -5}, []uint64{1, 2, 3, 4}},                   // no bound
		{PageAsk{Bytes: 1 << 40, Before: 3}, []uint64{1, 2}},         //
		{PageAsk{Bytes: 20000, Limit: 1, Before: 4}, []uint64{2, 3}}, // the card is longer than both
	} {
		if got := seqs(c.a); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%+v: %v, want %v", c.a, got, c.want)
		}
	}
}

// One event by its seq, from where the pages come from: what the ring holds,
// what it let go for who reads the kept log, and which of the two answers a
// seq that isn't there gets.
func TestEventAt(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "s.events")
	l := NewLog(40, 0)
	j, err := StartJournal(dir, l, JournalOptions{Segment: 2 << 10, Cap: 24 << 10})
	if err != nil {
		t.Fatal(err)
	}
	var logged []Event
	for i, e := range longLog(60) {
		logged = append(logged, l.Append(e))
		if i%16 == 15 {
			j.Sync()
		}
	}
	j.Sync()
	ring, _ := l.Since(0)
	segs, _ := j.view()
	first, last := segs[0].first, l.Last()
	if first == 1 || ring[0].Seq <= first {
		t.Fatalf("the log starts at %d, the ring at %d: the test means a cap and a ring that let go", first, ring[0].Seq)
	}
	answer := func(e Event, err error) string {
		if err != nil {
			return err.Error()
		}
		b, _ := json.Marshal(e)
		return string(b)
	}
	lines := wire(t, logged)
	check := func(live bool) {
		t.Helper()
		for seq := uint64(0); seq <= last+3; seq++ {
			kept, inRing, never := ErrEventGone.Error(), ErrEventGone.Error(), ErrNoEvent.Error()
			if seq == 0 || seq > last {
				kept, inRing = never, never
			}
			if seq >= first && seq <= last {
				kept = lines[seq-1]
			}
			if seq >= ring[0].Seq && seq <= last {
				inRing = lines[seq-1]
			}
			if live {
				if got := answer(l.At(seq)); got != inRing {
					t.Fatalf("the ring's %d: %s, want %s", seq, got, inRing)
				}
				if got := answer(l.AtKept(j, seq)); got != kept {
					t.Fatalf("the live log's %d: %s, want %s", seq, got, kept)
				}
				continue
			}
			if got := answer(KeptAt(dir, seq)); got != kept {
				t.Fatalf("the ended log's %d: %s, want %s", seq, got, kept)
			}
			entry := inRing // an entry an older xbind saved: the ring's events
			if got := answer(EventIn(ring, seq)); got != entry && seq != 0 {
				t.Fatalf("the entry's %d: %s, want %s", seq, got, entry)
			}
		}
	}
	check(true)
	j.Close()
	check(false)
}

// The type and size of a picture are read once however often its event is
// read, and a workflow's view that goes from an event goes from its form by
// reference too.
func TestRefsAreReadOnce(t *testing.T) {
	l := NewLog(0, 0)
	e := l.Append(ev(EvToolUpdate, map[string]any{"id": "r", "content": []any{wrapped(pic(10, 20, 50000))}}))
	was := l.ByRef(e).Data
	for name, got := range map[string]json.RawMessage{
		"a page":        l.Page(PageAsk{Refs: true}, Open{}).Events[0].Data,
		"a replay":      func() json.RawMessage { evs, _ := l.SinceByRef(0); return evs[0].Data }(),
		"another asker": l.ByRef(e).Data,
	} {
		if &got[0] != &was[0] {
			t.Errorf("%s read the event again", name)
		}
	}
	view := func(n int) Event {
		return ev(EvToolUpdate, map[string]any{"id": "w", "status": "in_progress", "workflow": map[string]any{"n": n}, "content": []any{}, "rawOutput": strings.Repeat("QUJD", 9000)})
	}
	first := l.Append(view(1))
	if d := l.ByRef(first).Data; !bytes.Contains(d, []byte(`"workflow"`)) || !bytes.Contains(d, []byte("bytes not sent")) {
		t.Fatalf("the view by reference: %.200s", d)
	}
	l.Append(view(2))
	evs, _ := l.SinceByRef(first.Seq - 1)
	if len(evs) != 2 || bytes.Contains(evs[0].Data, []byte(`"workflow"`)) || !bytes.Contains(evs[1].Data, []byte(`"workflow"`)) {
		t.Fatalf("after a newer view: %.200s", evs[0].Data)
	}
}
