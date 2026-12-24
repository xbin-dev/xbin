package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// What opening a long conversation costs (D417), counted in bytes: a day's
// work of 200 messages — tool results of 10 KB, forty pictures of 1.4 MB, a
// person's among them.

var dayWords = strings.Fields(`the board card task lane column move drop order version page view window reader row height state
store event session cursor batch retry limit cache key value token user name title list panel button label field draft send answer`)

func dayText(r *rand.Rand, n int) string {
	var b strings.Builder
	for b.Len() < n {
		fmt.Fprintf(&b, "\t%s := %s[%d] // %s %s\n", dayWords[r.Intn(len(dayWords))], dayWords[r.Intn(len(dayWords))], r.Intn(900), dayWords[r.Intn(len(dayWords))], dayWords[r.Intn(len(dayWords))])
	}
	return b.String()
}

// buildDay makes it; pics: how many of the calls looked at a picture.
func buildDay(t *testing.T, ag *Agent, units int) int64 {
	t.Helper()
	db := ag.db
	id, err := db.createRun("a day's work", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewSource(1))
	add := func(m *Message) int64 {
		t.Helper()
		m.RunID = id
		mid, err := db.addMessage(m)
		if err != nil {
			t.Fatal(err)
		}
		return mid
	}
	for i := range units {
		if i%12 == 0 {
			content := dayText(r, 200)
			p := fmt.Sprintf("mine-%d.png", i)
			mid := add(&Message{Role: "user", Content: content + "\n\n[attached: " + p + " (image/png, 1.4 MB)]"})
			if _, err := db.replPutBinary(id, p, "image/png", 1424973, "blob/"+p); err != nil {
				t.Fatal(err)
			}
			_, _ = db.q.Exec(`INSERT INTO message_files (msg_id, run_id, path) VALUES (?, ?, ?)`, mid, id, p)
		}
		call := fmt.Sprintf("c%d", i)
		c := tc(call, "file_read", `{"path":"board.go"}`)
		res := &Message{Role: "tool", ToolCallID: call, Name: "file_read", Content: dayText(r, 10<<10)}
		if i%5 < 2 {
			c = tc(call, "file_view", fmt.Sprintf(`{"path":"step-%d.png"}`, i))
			meta, _ := json.Marshal(msgMeta{Images: []shownImage{{Path: fmt.Sprintf("step-%d.png", i), Version: 1, Mime: "image/png", Bytes: 1424973, W: 2880, H: 1800, SHA: "3aa65273bbd0"}}})
			res = &Message{Role: "tool", ToolCallID: call, Name: "file_view", Content: "Showing it", Meta: meta}
		}
		cs, _ := json.Marshal([]toolCall{c})
		add(&Message{Role: "assistant", Content: dayText(r, 300), ToolCalls: string(cs)})
		add(res)
	}
	return id
}

type weighed struct {
	viewPageJSON
	sent, plain int
	raw         map[string]json.RawMessage
}

// weighView asks for a view as a page does, and says what it weighs on the wire.
func weighView(t *testing.T, id int64, query string) weighed {
	t.Helper()
	w, body := gzGet(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		r := httptest.NewRequest("GET", fmt.Sprintf("/runs/%d/view%s", id, query), nil)
		r.SetPathValue("id", fmt.Sprint(id))
		handleView(w, r)
	}), nil)
	if w.Code != 200 {
		t.Fatalf("%s: %d %s", query, w.Code, body)
	}
	v := weighed{sent: w.Body.Len(), plain: len(body)}
	if err := json.Unmarshal([]byte(body), &v.viewPageJSON); err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal([]byte(body), &v.raw)
	return v
}

func TestOpeningALongConversationIsLight(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	useGlobalAgent(t, ag)
	id := buildDay(t, ag, 100)
	before := weighView(t, id, "?limit=50")
	first := weighView(t, id, "?limit=60&bytes=131072")
	t.Logf("before: %d messages, %d bytes as they were sent; now: %d messages, %d bytes sent (%d plain)", len(before.Messages), before.plain, len(first.Messages), first.sent, first.plain)
	if first.sent > 60<<10 {
		t.Errorf("the first page is %d bytes on the wire", first.sent)
	}
	if len(first.Messages) < 15 || !*first.HasOlder {
		t.Errorf("the first page holds %d messages (older %v)", len(first.Messages), *first.HasOlder)
	}
	// an older page repeats nothing of the run's state
	older := weighView(t, id, fmt.Sprintf("?limit=60&bytes=131072&before=%d&part=transcript", *first.NextBefore))
	for _, k := range []string{"run", "files", "memory", "config", "class", "chain", "cursor", "acl", "drafts", "queued"} {
		if _, ok := older.raw[k]; ok {
			t.Errorf("an older page repeats %q", k)
		}
		if _, ok := first.raw[k]; !ok && k != "drafts" {
			t.Errorf("the first page lacks %q", k)
		}
	}
	if got := older.Messages[len(older.Messages)-1].Seq; got >= *first.NextBefore {
		t.Errorf("the older page ends at %d, the first starts at %d", got, *first.NextBefore)
	}
}

// A page by weight is a page: the messages' union is the transcript, each
// once; no page starts at a result; none weighs more than asked for but one
// call with its results by itself.
func TestViewPagesByWeight(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	useGlobalAgent(t, ag)
	id := buildDay(t, ag, 40)
	// a call with four results heavier together than a page
	cs, _ := json.Marshal([]toolCall{tc("h0", "file_read", `{}`), tc("h1", "file_read", `{}`), tc("h2", "file_read", `{}`), tc("h3", "file_read", `{}`)})
	_, _ = db.addMessage(&Message{RunID: id, Role: "assistant", ToolCalls: string(cs)})
	for i := range 4 {
		_, _ = db.addMessage(&Message{RunID: id, Role: "tool", ToolCallID: fmt.Sprintf("h%d", i), Name: "file_read", Content: strings.Repeat("x", 9<<10)})
	}
	_, _ = db.addMessage(&Message{RunID: id, Role: "assistant", Content: "done"})
	all, err := db.messages(id, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, bytes := range []int{16 << 10, 40 << 10, 128 << 10, 8 << 20} {
		var got []int
		pages, alone := 0, 0
		for q := fmt.Sprintf("?limit=500&bytes=%d", bytes); q != ""; pages++ {
			v := weighView(t, id, q)
			if v.Messages[0].Role == "tool" {
				t.Fatalf("%d bytes: a page starts at a result", bytes)
			}
			var ms []json.RawMessage
			_ = json.Unmarshal(v.raw["messages"], &ms)
			weight, calls := 0, 0
			for i, m := range ms {
				weight += len(m)
				calls += b2i(v.Messages[i].Role != "tool")
			}
			if weight > bytes {
				if alone++; calls != 1 {
					t.Errorf("%d bytes: a page of %d, %d calls and messages in it", bytes, weight, calls)
				}
			}
			seqs := make([]int, len(v.Messages))
			for i, m := range v.Messages {
				seqs[i] = m.Seq
			}
			got = append(seqs, got...)
			if q = ""; *v.HasOlder {
				q = fmt.Sprintf("?limit=500&bytes=%d&before=%d&part=transcript", bytes, *v.NextBefore)
			}
		}
		if len(got) != len(all) {
			t.Fatalf("%d bytes: %d messages of %d", bytes, len(got), len(all))
		}
		for i, m := range all {
			if got[i] != m.Seq {
				t.Fatalf("%d bytes: message %d is seq %d, not %d", bytes, i, got[i], m.Seq)
			}
		}
		if bytes == 16<<10 && alone != 1 {
			t.Errorf("%d pages heavier than asked for, want the one call by itself", alone)
		}
		if bytes == 8<<20 && pages != 1 {
			t.Errorf("8 MiB: %d pages", pages)
		}
	}
	for q, want := range map[string]int{"?bytes=1": 200, "?limit=3&bytes=x": 400, "?limit=3&bytes=0": 400, "?limit=3&part=all": 400, "?limit=3&bytes=99999999999": 200} {
		if code, _ := getView(t, id, q); code != want {
			t.Errorf("%s: %d, want %d", q, code, want)
		}
	}
}

// A picture's size goes with the row that names it, wherever its file came
// from; a file stored before its size was is read once — its first bytes —
// and only when a page names it.
func TestPicturesHaveTheirSize(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	useGlobalAgent(t, ag)
	blobs := ag.blobs.(*memBlobs)
	id, _ := db.createRun("t", "", 0)
	png := encPNG(t, halfClear(40, 30))
	upload(t, ag, id, "new.png", "image/png", png)
	f, err := db.replFile(id, "new.png")
	if err != nil || f.W != 40 || f.H != 30 || f.Source == nil || f.Source.Kind != "upload" || f.Source.W != 0 {
		t.Fatalf("stored: %+v %+v %v", f, f.Source, err)
	}
	// from before: three stored without a size, two of them named by a message or a call's text
	for i, n := range []string{"old.png", "shot.png", "never.png"} {
		p := fmt.Sprintf("runs/%d/old%d", id, i)
		_ = blobs.Put(context.Background(), p, encPNG(t, halfClear(400+i, 300)), "image/png")
		if _, err := db.replPutBinary(id, n, "image/png", 5000, p); err != nil {
			t.Fatal(err)
		}
	}
	_, _ = db.addMessage(&Message{RunID: id, Role: "user", Content: "look\n\n[attached: new.png (image/png, 1 KB), old.png (image/png, 5 KB)]"})
	last, _ := db.messages(id, false)
	for _, p := range []string{"new.png", "old.png"} {
		_, _ = db.q.Exec(`INSERT INTO message_files (msg_id, run_id, path) VALUES (?, ?, ?)`, last[0].ID, id, p)
	}
	cs, _ := json.Marshal([]toolCall{tc("c1", "file_view", `{"path":"shot.png"}`)})
	_, _ = db.addMessage(&Message{RunID: id, Role: "assistant", ToolCalls: string(cs)})
	_, _ = db.addMessage(&Message{RunID: id, Role: "tool", ToolCallID: "c1", Name: "file_view", Content: "Showing shot.png (image/png, 5 KB) — the image is attached"})
	pictures := func() string {
		var out []string
		var ms []struct{ Pictures []shownImage }
		if err := json.Unmarshal(weighView(t, id, "?limit=60&bytes=131072").raw["messages"], &ms); err != nil {
			t.Fatal(err)
		}
		for _, m := range ms {
			for _, p := range m.Pictures {
				out = append(out, fmt.Sprintf("%s v%d %dx%d", p.Path, p.Version, p.W, p.H))
			}
		}
		return strings.Join(out, ", ")
	}
	const want = "new.png v1 40x30, old.png v1 400x300, shot.png v1 401x300"
	was := blobs.gets
	if got := pictures(); got != want {
		t.Fatalf("%s, want %s", got, want)
	}
	if n := blobs.gets - was; n != 2 {
		t.Errorf("%d objects read for the two that were not known", n)
	}
	if got := pictures(); got != want || blobs.gets-was != 2 {
		t.Errorf("asked again: %s, %d reads", got, blobs.gets-was)
	}
	// the live event of a person's message says what is known, reading nothing
	was = blobs.gets
	pictureSizes.Lock()
	clear(pictureSizes.m)
	pictureSizes.Unlock()
	b, _ := json.Marshal(ag.eng.messageEvent(last[0]))
	if !strings.Contains(string(b), `"path":"new.png","version":1,"mime":"image/png","bytes":`) || !strings.Contains(string(b), `"w":40,"h":30`) || blobs.gets != was {
		t.Errorf("%s (%d reads)", b, blobs.gets-was)
	}
}

// What an older backend finds in a row this one wrote: the size is beside
// where the file came from, which it reads as ever, and a file of unknown
// source stays one. (It reads `source` into the struct of then: Kind, Tool
// and the rest; a kind of "" is no source.)
func TestPictureSizeInSourceIsPassedOver(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	id, _ := db.createRun("t", "", 0)
	png := encPNG(t, halfClear(40, 30))
	stored := func(p string) (s struct{ Kind, Tool string }) {
		var raw string
		if err := db.q.QueryRow(`SELECT source FROM repl_files WHERE run_id=? AND path=?`, id, p).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(raw), &s); err != nil {
			t.Fatalf("%q: %v", raw, err)
		}
		return s
	}
	if _, _, _, err := ag.putFileData(context.Background(), id, "a.png", png, "image/png", &fileSource{Kind: "tool", Tool: "browser_check"}); err != nil {
		t.Fatal(err)
	}
	if s := stored("a.png"); s.Kind != "tool" || s.Tool != "browser_check" {
		t.Errorf("%+v", s)
	}
	if _, _, _, err := ag.putFileData(context.Background(), id, "b.png", png, "image/png", nil); err != nil {
		t.Fatal(err)
	}
	if s := stored("b.png"); s.Kind != "" {
		t.Errorf("%+v", s)
	}
	f, _ := db.replFile(id, "b.png")
	if f.Source != nil || f.W != 40 || f.H != 30 {
		t.Errorf("%+v", f)
	}
	// written over: the version kept has its own size, the new one its own
	if _, _, _, err := ag.putFileData(context.Background(), id, "b.png", encPNG(t, halfClear(80, 20)), "image/png", nil); err != nil {
		t.Fatal(err)
	}
	old, err := db.fileVersion(id, "b.png", 1)
	now, _ := db.replFile(id, "b.png")
	if err != nil || old.W != 40 || now.W != 80 || now.H != 20 {
		t.Errorf("%v: v1 %+v, now %+v", err, old, now)
	}
	// an older backend writes the next version and knows no size: none is said
	_, _ = db.q.Exec(`UPDATE repl_files SET version=version+1 WHERE run_id=? AND path='b.png'`, id)
	if f, _ := db.replFile(id, "b.png"); f.W != 0 {
		t.Errorf("a stale size: %+v", f)
	}
}

// A page waits a bounded time for sizes it has to read.
func TestPictureSizesDoNotHoldAPage(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	useGlobalAgent(t, ag)
	id, _ := db.createRun("t", "", 0)
	stuck := &stuckBlobs{memBlobs: newMemBlobs()}
	ag.blobs = stuck
	_, _ = db.replPutBinary(id, "a.png", "image/png", 9, "runs/x/stuck-1")
	mid, _ := db.addMessage(&Message{RunID: id, Role: "user", Content: "x\n\n[attached: a.png (image/png, 9 B)]"})
	_, _ = db.q.Exec(`INSERT INTO message_files (msg_id, run_id, path) VALUES (?, ?, 'a.png')`, mid, id)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond) // (the page's own wait ends sooner still in a test's hurry)
	defer cancel()
	v, err := ag.eng.runViewPage(ctx, id, &viewPage{before: -1, limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	p := v["messages"].([]map[string]any)[0]["pictures"].([]shownImage)
	if len(p) != 1 || p[0].W != 0 {
		t.Errorf("%+v", p)
	}
}

// stuckBlobs answers nothing until its caller gives up.
type stuckBlobs struct{ *memBlobs }

func (s *stuckBlobs) Get(ctx context.Context, _ string) ([]byte, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestSniffPicture(t *testing.T) {
	webp := func(kind string, at map[int]byte) []byte {
		b := make([]byte, 40)
		copy(b, "RIFF\x00\x00\x00\x00WEBP"+kind)
		for i, v := range at {
			b[i] = v
		}
		return b
	}
	for name, c := range map[string]struct {
		b    []byte
		want string
	}{
		"png":   {encPNG(t, halfClear(40, 30)), "image/png 40x30"},
		"vp8x":  {webp("VP8X", map[int]byte{24: 0xFF, 25: 0x03, 27: 0x57, 28: 0x02}), "image/webp 1024x600"},
		"vp8l":  {webp("VP8L", map[int]byte{20: 0x2F, 21: 0xFF, 22: 0xC3, 23: 0x95, 24: 0x00}), "image/webp 1024x600"},
		"vp8":   {webp("VP8 ", map[int]byte{26: 0x00, 27: 0x04, 28: 0x58, 29: 0x02}), "image/webp 1024x600"},
		"cut":   {[]byte("\x89PNG\r\n\x1a\n"), " 0x0"},
		"svg":   {[]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="4" height="4"/>`), " 0x0"},
		"a gif": {[]byte("GIF89a\x40\x01\xF0\x00\x00\x00\x00"), "image/gif 320x240"},
	} {
		m, w, h := sniffPicture(c.b)
		if got := fmt.Sprintf("%s %dx%d", m, w, h); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}
