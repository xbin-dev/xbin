package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Who gets the memory, for how long, and what the others are told
// (docroom.go, sheet_http.go). Each order is forced: what would be a matter
// of luck is held until it is wanted.

func inLine(n int) func() bool {
	return func() bool { docRoom.mu.Lock(); defer docRoom.mu.Unlock(); return len(docRoom.line) == n }
}

// full takes all the room but n, as readings under way do.
func full(t *testing.T, but int) (give func()) {
	t.Helper()
	closeBooks(t)
	docRoom.add(roomSize-but, false)
	return sync.OnceFunc(func() { docRoom.give(roomSize-but, false); books.makeWay() })
}

// turns has the times of one's turn be other ones for a test.
func turns(t *testing.T, p, tool docTurn, fair time.Duration) {
	a, b, c := personsTurn, toolsTurn, readFair
	personsTurn, toolsTurn, readFair = p, tool, fair
	t.Cleanup(func() { personsTurn, toolsTurn, readFair = a, b, c })
}

// instead has other programs be started for readers: the last one stays.
func instead(t *testing.T, commands ...[]string) {
	was, known := docCommand, docFit.known
	docFit.known = true
	var at atomic.Int32
	docCommand = func() []string {
		i := int(at.Add(1)) - 1
		if c := commands[min(i, len(commands)-1)]; c != nil {
			return c
		}
		return was()
	}
	t.Cleanup(func() { docCommand, docFit.known = was, known })
}

func TestDocRoom(t *testing.T) {
	r := &docRoomT{size: 1000 << 20}
	bg := context.Background()
	const mb = 1 << 20
	soon, long := docTurn{wait: 20 * time.Millisecond}, docTurn{wait: time.Minute}
	tool := docTurn{wait: time.Minute, tool: true}
	if err := r.take(bg, 600*mb, long); err != nil {
		t.Fatal(err)
	}
	if err := r.take(bg, 500*mb, soon); err != errDocBusy || r.taken != 600*mb || r.waits() {
		t.Fatalf("500 of 400: %v, %d taken", err, r.taken/mb)
	}
	gone, leave := context.WithCancel(bg)
	time.AfterFunc(10*time.Millisecond, leave)
	if err := r.take(gone, 500*mb, long); !errors.Is(err, context.Canceled) || r.waits() {
		t.Fatalf("who leaves waits no more: %v", err)
	}
	line := func(k int) func() bool {
		return func() bool { r.mu.Lock(); defer r.mu.Unlock(); return len(r.line) == k }
	}
	got := make(chan int, 4)
	for i, n := range []int{800, 100} { // (the small one behind the large one waits its turn)
		go func() { _ = r.take(bg, n*mb, long); got <- n }()
		until(t, "it is in the line", line(i+1))
	}
	if r.lacks() != 400*mb {
		t.Fatalf("the next lacks %d", r.lacks()/mb)
	}
	r.give(600*mb, false)
	if a, b := <-got, <-got; a+b != 900 || r.taken != 900*mb || r.lacks() != 0 {
		t.Fatalf("%d and %d, %d taken", a, b, r.taken/mb)
	}
	r.give(900*mb, false)

	// tools have a part of it together, and hold nobody else up
	for range 2 {
		if err := r.take(bg, 300*mb, tool); err != nil {
			t.Fatal(err)
		}
	}
	go func() { _ = r.take(bg, 300*mb, tool); got <- 3 }()
	until(t, "the third tool waits", line(1))
	if err := r.take(bg, 400*mb, soon); err != nil || r.lacks() != 0 {
		t.Fatalf("a person behind three tools: %v, %d lacking", err, r.lacks()/mb)
	}
	r.give(400*mb, false)
	r.give(300*mb, true)
	<-got
	// a person who comes after a tool goes before it
	if err := r.take(bg, 400*mb, long); err != nil {
		t.Fatal(err)
	}
	go func() { _ = r.take(bg, 40*mb, tool); got <- 4 }()
	until(t, "a tool waits", line(1))
	go func() { _ = r.take(bg, 300*mb, long); got <- 5 }()
	until(t, "a person too", line(2))
	r.give(300*mb, true)
	if who := <-got; who != 5 {
		t.Fatal("the tool went first")
	}
	r.give(700*mb, false)
	<-got
	r.give(40*mb, true)
	r.add(300*mb, true)
	r.give(600*mb, true)
	if err := r.take(bg, 900*mb, tool); err != nil { // one by itself may have more
		t.Fatal(err)
	}
	r.give(900*mb, true)
	if err := r.take(bg, 5000*mb, long); err != nil || r.taken != 1000*mb { // more than there is: all of it
		t.Fatalf("%v, %d taken", err, r.taken/mb)
	}
	r.give(5000*mb, false)
	r.add(1200*mb, false) // what is taken already counts, however much
	if err := r.take(bg, mb, soon); err != errDocBusy {
		t.Fatal(err)
	}
	if r.add(-1200*mb, false); r.taken != 0 || r.tools != 0 {
		t.Fatalf("%d taken, %d by tools", r.taken, r.tools)
	}
}

// A file is loaded once it is its turn: those that wait take nothing.
func TestDocsLoadInTheirTurn(t *testing.T) {
	give := full(t, 0)
	var loads atomic.Int32
	doc := func(name string) docFile {
		return docFile{Name: name, size: 1000, mem: docMem(1000), load: func(context.Context) ([]byte, error) {
			loads.Add(1)
			return []byte("a,b\n1,2\n"), nil
		}}
	}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			name := "t.csv"
			if i%2 > 0 {
				name = "a table" // (which has to be loaded to know what it is)
			}
			out, err := readDocument(context.Background(), doc(name), map[string]any{})
			if ok := strings.Contains(out, "| 1 | 2 |"); ok != (i%2 == 0) || ok != (err == nil) {
				t.Errorf("%s: %v %s", name, err, out)
			}
		}()
	}
	until(t, "eight wait", inLine(8))
	if n := loads.Load(); n != 0 {
		t.Errorf("%d are loaded while they wait", n)
	}
	give()
	wg.Wait()
	if docRoom.taken != 0 || docRoom.tools != 0 {
		t.Errorf("%d bytes are taken, %d by tools", docRoom.taken, docRoom.tools)
	}
	// a scan's preview too
	ag, _ := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	f := *upload(t, ag, id, "scan.tif", "image/tiff", []byte("II*\x00"))
	f.Blob = "nowhere"
	give = full(t, 0)
	defer give()
	turns(t, docTurn{wait: 20 * time.Millisecond, read: time.Second}, toolsTurn, readFair)
	if _, _, err := makeShown(context.Background(), &f, thumbReq{w: 64, h: 64, fmt: "auto"}); err != errDocBusy {
		t.Errorf("it was looked for before its turn: %v", err)
	}
}

// A reading may be long while nobody waits, and gives way when somebody
// does; the time one has begins when it is one's turn.
func TestDocsGiveWay(t *testing.T) {
	closeBooks(t)
	turns(t, docTurn{wait: 20 * time.Second, read: 10 * time.Second}, docTurn{wait: 10 * time.Second, read: 30 * time.Second, tool: true}, 300*time.Millisecond)
	give := full(t, docMem(1000)) // (for one)
	ended := make(chan error, 1)
	from := time.Now()
	go func() {
		var out any
		_, err := docOnce(context.Background(), docFile{Name: "x"}, toolsTurn, "probe", "spin", &out)
		ended <- err
	}()
	until(t, "it has the room", func() bool { docRoom.mu.Lock(); defer docRoom.mu.Unlock(); return docRoom.tools > 0 })
	select {
	case err := <-ended:
		t.Fatalf("ended with nobody waiting: %v", err)
	case <-time.After(500 * time.Millisecond):
	}
	var left int
	if err := probe(context.Background(), "left", &left); err != nil || left < 9000 {
		t.Fatalf("who waited has %d ms left of 10,000: %v", left, err)
	}
	if err := <-ended; err != errDocSlow || time.Since(from) > 9*time.Second {
		t.Fatalf("the long one: %v after %v", err, time.Since(from))
	}
	give()
}

// What passes is tried once more, and said to pass.
func TestDocsPassingTrouble(t *testing.T) {
	kill := []string{"/bin/sh", "-c", "kill -9 $$"}
	var n int
	instead(t, kill, nil)
	if err := probe(context.Background(), "", &n); err != nil || n != 3 {
		t.Fatalf("killed for want of memory once: %v", err)
	}
	instead(t, kill)
	if err := probe(context.Background(), "", &n); err != errDocShort || errDocShort.Code != http.StatusServiceUnavailable {
		t.Fatalf("killed for want of memory twice: %v", err)
	}
	ag, mux := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	upload(t, ag, id, "b.xlsx", mimeXlsx, bookOf(t, []string{`<sheetData><row r="1"><c r="A1"><v>1</v></c></row></sheetData>`}))
	upload(t, ag, id, "w.docx", mimeDocx, docxOf(`<w:p><w:r><w:t>words</w:t></w:r></w:p>`))
	for _, q := range []string{"sheet?path=b.xlsx", "drawn?path=w.docx"} {
		if w := callAs(t, mux, asAlice, "GET", fmt.Sprintf("/runs/%d/%s", id, q), nil); w.Code != 503 || !strings.Contains(w.Body.String(), "try again") {
			t.Errorf("%s: %d %s", q, w.Code, w.Body.String())
		}
	}
	if docRoom.taken != 0 {
		t.Errorf("%d bytes are taken", docRoom.taken)
	}
}

// A page that left something out for want of time isn't kept.
func TestDrawnLateIsNotKept(t *testing.T) {
	ag, mux := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	upload(t, ag, id, "d.pptx", mimePptx, []byte("PK"))
	const says = `{"out":{"count":2,"late":true}}`
	instead(t, []string{"/bin/sh", "-c", fmt.Sprintf(`printf '\%03o\0\0\0\0\0\0\0\004\0\0\0\0\0\0\0%s<hr>' >&4; cat <&3 > /dev/null`, len(says), says)})
	w := callAs(t, mux, asAlice, "GET", fmt.Sprintf("/runs/%d/drawn?path=d.pptx", id), nil)
	if w.Code != 200 || w.Header().Get("ETag") != "" || w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Body.String(), `"count":2,"late":true,"html":"<hr>"`) {
		t.Fatalf("%d %v %s", w.Code, w.Header(), w.Body.String())
	}
	pkg, err := openOOX(context.Background(), zipOf(t, [2]string{"p.png", string(tinyPNG(t, 4, 4))}))
	if err != nil {
		t.Fatal(err)
	}
	d := &pvDeck{ctx: context.Background(), pkg: pkg, pictureRoom: 1 << 20}
	if p := d.makePicture("p.png", 64); p.class == "" || d.late {
		t.Fatalf("in time: %+v", p)
	}
	d.pictureUntil = time.Now().Add(-time.Second)
	if p := d.makePicture("p.png", 64); p.class != "" || !d.late {
		t.Fatalf("too late: %+v", p)
	}
}

// bookAt is a workbook of a few sheets that says it is as large as size.
func bookAt(t *testing.T, ag *Agent, run int64, name string, size int, cells ...string) *ReplFile {
	t.Helper()
	var sheets []string
	for _, c := range cells {
		sheets = append(sheets, `<sheetData><row r="1"><c r="A1">`+c+`</c></row></sheetData>`)
	}
	f := *upload(t, ag, run, name, mimeXlsx, bookOf(t, sheets))
	f.Bytes = size
	return &f
}

func askBook(f *ReplFile, sheet int) (string, error) {
	out, _, err := books.answer(context.Background(), f.Blob, f, sheetAsk{Kind: "xlsx", Sheet: sheet, From: 1})
	return string(out), err
}

func pidOf(t *testing.T, f *ReplFile) int {
	t.Helper()
	books.mu.Lock()
	defer books.mu.Unlock()
	if h := books.books[f.Blob]; h != nil && h.p != nil {
		return h.p.cmd.Process.Pid
	}
	return 0
}

// Several people at large workbooks: none waits for what another one keeps,
// and none is ended for somebody whom that doesn't help.
func TestSheetsMakeWay(t *testing.T) {
	ag, _ := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	closeBooks(t)
	defer closeBooks(t)
	var files []*ReplFile
	for i := range 3 {
		files = append(files, bookAt(t, ag, id, fmt.Sprintf("big%d.xlsx", i), 100<<20, fmt.Sprintf("<v>%d</v>", 10*i), fmt.Sprintf("<v>%d</v>", 10*i+1)))
	}
	for sheet := range 2 { // (each takes 640 MB to be read, so one after the other)
		var wg sync.WaitGroup
		for i, f := range files {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if out, err := askBook(f, sheet); err != nil || !strings.Contains(out, fmt.Sprintf(`"t":"%d"`, 10*i+sheet)) {
					t.Errorf("sheet %d of the %d. workbook: %v %s", sheet, i+1, err, clip(out, 200))
				}
			}()
		}
		wg.Wait()
	}
	pids := []int{pidOf(t, files[0]), pidOf(t, files[1]), pidOf(t, files[2])}

	// somebody waits for a reading to be over: the three are left alone
	docRoom.add(800<<20, false)
	n, done := 0, make(chan error, 1)
	other := func(mem int) {
		go func() {
			_, err := docOnce(context.Background(), docFile{Name: "x", mem: mem}, personsTurn, "probe", "", &n)
			done <- err
		}()
		until(t, "it waits", inLine(1))
	}
	other(readMost)
	for i, f := range files {
		if _, err := askBook(f, i%2); err != nil || pidOf(t, f) != pids[i] {
			t.Errorf("the %d. workbook was ended for nothing: %v", i+1, err)
		}
	}
	docRoom.add(-800<<20, false)
	books.makeWay()
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	// somebody needs what they keep: those asked longest ago go, and one that
	// is being asked something as soon as it has answered
	h, err := books.have(context.Background(), files[0].Blob)
	if err != nil {
		t.Fatal(err)
	}
	other(roomSize)
	if pidOf(t, files[1]) != pids[1] { // (the first keeps its own: they aren't enough)
		t.Error("ended though it doesn't help")
	}
	h.mu.Unlock()
	books.tidy(files[0].Blob)
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	// one that can't be started gives back what it took
	instead(t, []string{"/no/such/program"})
	if _, err := askBook(files[1], 0); err == nil || docRoom.taken != 0 {
		t.Fatalf("%v, %d bytes are taken", err, docRoom.taken)
	}
}

// Who leaves waits for nothing any more, and what is still being read for
// them ends when somebody needs the room; not when nobody does.
func TestSheetAskerLeaves(t *testing.T) {
	ag, _ := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	closeBooks(t)
	defer closeBooks(t)
	f := bookAt(t, ag, id, "b.xlsx", 1000, "<v>1</v>")
	ask := func(ctx context.Context) chan error {
		c := make(chan error, 1)
		go func() {
			_, _, err := books.answer(ctx, f.Blob, f, sheetAsk{Kind: "xlsx", Sheet: 0, From: 1})
			c <- err
		}()
		return c
	}
	give := full(t, 0)
	ctx, leave := context.WithCancel(context.Background())
	got := ask(ctx)
	until(t, "it waits for room", inLine(1))
	leave()
	if err := <-got; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	until(t, "nobody is in the line", inLine(0))
	give()

	instead(t, []string{"/bin/sh", "-c", "exec sleep 60"}) // (a reader that never answers)
	ctx, leave = context.WithCancel(context.Background())
	got = ask(ctx)
	until(t, "it is being read", func() bool { return len(procsOf("sleep")) > 0 })
	from := time.Now()
	leave()
	if err := <-got; !errors.Is(err, context.Canceled) || time.Since(from) > 5*time.Second { // (a stop of the backend waits for this)
		t.Fatalf("%v after %v", err, time.Since(from))
	}
	time.Sleep(300 * time.Millisecond)
	if len(procsOf("sleep")) == 0 {
		t.Fatal("it ended though nobody waits: the next to ask would begin anew")
	}
	if err := docRoom.take(context.Background(), roomSize, personsTurn); err != nil || time.Since(from) > 5*time.Second {
		t.Fatalf("somebody needs the room: %v after %v", err, time.Since(from))
	}
	docRoom.give(roomSize, false)
}

// A table is found again by its name too: its one sheet has that name, and
// another person's file with the same content has another.
func TestSheetTableHasItsOwnName(t *testing.T) {
	ag, mux := accessFixture(t)
	names := map[int64]string{}
	for _, name := range []string{"Layoffs-of-March.csv", "mine.csv"} {
		id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
		if _, err := ag.db.replPutFile(id, name, "a,b\n1,2\n", 0); err != nil {
			t.Fatal(err)
		}
		names[id] = name
	}
	tags := map[string]bool{}
	for id, name := range names {
		w := callAs(t, mux, asAlice, "GET", fmt.Sprintf("/runs/%d/sheet?path=%s", id, name), nil)
		var p sheetPage
		if err := json.Unmarshal(w.Body.Bytes(), &p); w.Code != 200 || err != nil || p.Sheets[0].Name != name {
			t.Errorf("%s: %d, its sheet is %q", name, w.Code, p.Sheets[0].Name)
		}
		tags[w.Header().Get("ETag")] = true
	}
	if len(tags) != 2 {
		t.Errorf("one ETag for both names: %v", tags)
	}
}

// What the clock says is another thing tomorrow: such a page isn't kept.
func TestSheetOfToday(t *testing.T) {
	ag, mux := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	upload(t, ag, id, "due.xlsx", mimeXlsx, bookOf(t, []string{`<sheetData><row r="1"><c r="A1"><f>TODAY()+1</f></c></row></sheetData>`, `<sheetData/>`}))
	upload(t, ag, id, "sum.xlsx", mimeXlsx, bookOf(t, []string{`<sheetData><row r="1"><c r="A1"><f>1+1</f></c></row></sheetData>`}))
	get := func(name string) *httptest.ResponseRecorder {
		return callAs(t, mux, asAlice, "GET", fmt.Sprintf("/runs/%d/sheet?path=%s", id, name), nil)
	}
	if w := get("due.xlsx"); w.Code != 200 || w.Header().Get("ETag") != "" || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("due: %d %v", w.Code, w.Header())
	}
	if w := get("sum.xlsx"); w.Code != 200 || w.Header().Get("ETag") == "" {
		t.Errorf("sum: %d %v", w.Code, w.Header())
	}
	data := bookOf(t, []string{`<sheetData><row r="1"><c r="A1"><f>TODAY()</f></c></row></sheetData>`})
	d := &docHand{docFile: docFile{data: data}}
	ask := func() string {
		out, _, err := docOpSheet(context.Background(), d, json.RawMessage(`{"kind":"xlsx","sheet":0,"from":1}`))
		if err != nil {
			t.Fatal(err)
		}
		return string(out.(sheetSaid).Answer)
	}
	today := ask()
	d.book.sheets[0].data.cells[0].v, d.book.now = "1", time.Now().AddDate(0, 0, -1) // (as if it had been opened yesterday)
	if again := ask(); again != today {
		t.Errorf("after midnight it says %s, not %s", again, today)
	}
}

// sheet_write changes the file as it is in its turn: of two calls neither is
// lost, and what somebody else puts there meanwhile isn't written over.
func TestSheetWriteLosesNothing(t *testing.T) {
	ag, _ := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	run, err := ag.db.getRun(id)
	if err != nil {
		t.Fatal(err)
	}
	set := func(cell string, v any) error {
		_, err := ag.runDocTool(context.Background(), run, Config{}, "sheet_write", map[string]any{"path": "b.xlsx", "ops": []any{map[string]any{"op": "set", "sheet": "Sheet1", "cell": cell, "value": v}}})
		return err
	}
	if err := set("A1", 1); err != nil {
		t.Fatal(err)
	}
	give := full(t, 0)
	errs := make(chan error, 2)
	for _, c := range []string{"B1", "C1"} {
		go func() { errs <- set(c, 2) }()
	}
	until(t, "one waits for room, the other for it", inLine(1))
	give()
	if err := errors.Join(<-errs, <-errs); err != nil {
		t.Fatal(err)
	}
	read := func() string {
		out, err := ag.runDocTool(context.Background(), run, Config{}, "doc_read", map[string]any{"path": "b.xlsx"})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if s := read(); !strings.Contains(s, "| 1 | 1 | 2 | 2 |") {
		t.Fatalf("one of two changes is lost:\n%s", s)
	}
	// a person's version comes while it is being written
	f, err := ag.db.replFile(id, "b.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	mine := bookOf(t, []string{`<sheetData><row r="1"><c r="A1"><v>777</v></c></row></sheetData>`})
	if _, _, _, err := ag.putFileData(context.Background(), id, "b.xlsx", mine, mimeXlsx, nil); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := ag.putFileDataAt(context.Background(), id, "b.xlsx", f.Version, []byte("PK older"), mimeXlsx, nil); err == nil || !strings.Contains(err.Error(), "nothing was written") {
		t.Fatalf("written over: %v", err)
	}
	if s := read(); !strings.Contains(s, "777") {
		t.Fatalf("a person's version is gone:\n%s", s)
	}
	if _, _, _, err := ag.putFileDataAt(context.Background(), id, "new.xlsx", 3, []byte("PK"), mimeXlsx, nil); err == nil {
		t.Fatal("a file that was deleted comes back")
	}
}
