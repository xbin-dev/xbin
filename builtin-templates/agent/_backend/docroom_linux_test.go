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

// started counts the readers that are started from now on.
func started(t *testing.T) *atomic.Int32 {
	was, n := docCommand, new(atomic.Int32)
	docCommand = func() []string { n.Add(1); return was() }
	t.Cleanup(func() { docCommand = was })
	return n
}

func TestDocRoom(t *testing.T) {
	r := &docRoomT{size: 1000 << 20}
	bg := context.Background()
	const mb = 1 << 20
	soon, long := docTurn{wait: 20 * time.Millisecond}, docTurn{wait: time.Minute}
	tool := docTurn{wait: time.Minute, tool: true}
	lacks := func() int { n, _ := r.next(); return n }
	line := func(k int) func() bool {
		return func() bool { r.mu.Lock(); defer r.mu.Unlock(); return len(r.line) == k }
	}
	if err := r.take(bg, 600*mb, long); err != nil {
		t.Fatal(err)
	}
	if err := r.take(bg, 500*mb, soon); err != errDocBusy || r.taken != 600*mb || !line(0)() {
		t.Fatalf("500 of 400: %v, %d taken", err, r.taken/mb)
	}
	gone, leave := context.WithCancel(bg)
	time.AfterFunc(10*time.Millisecond, leave)
	if err := r.take(gone, 500*mb, long); !errors.Is(err, context.Canceled) || !line(0)() {
		t.Fatalf("who leaves waits no more: %v", err)
	}
	got := make(chan int, 4)
	for i, n := range []int{800, 100} { // (the small one behind the large one waits its turn)
		go func() { _ = r.take(bg, n*mb, long); got <- n }()
		until(t, "it is in the line", line(i+1))
	}
	if lacks() != 400*mb {
		t.Fatalf("the next lacks %d", lacks()/mb)
	}
	r.give(600*mb, false)
	if a, b := <-got, <-got; a+b != 900 || r.taken != 900*mb || lacks() != 0 {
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
	if err := r.take(bg, 400*mb, soon); err != nil || lacks() != 0 {
		t.Fatalf("a person behind three tools: %v, %d lacking", err, lacks()/mb)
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

// Whoever waits has a turn some day: a tool behind people who come again and
// again, and one with a large document behind tools with small ones.
func TestDocRoomOrder(t *testing.T) {
	const mb = 1 << 20
	bg, long := context.Background(), docTurn{wait: time.Minute}
	tool := docTurn{wait: time.Minute, tool: true}
	r := &docRoomT{size: 1000 * mb}
	var mu sync.Mutex
	var in []string
	came := func(who string) func() bool {
		return func() bool { mu.Lock(); defer mu.Unlock(); return len(in) > 0 && in[len(in)-1] == who }
	}
	wait := func(who string, n int, d docTurn, ago time.Duration) {
		r.mu.Lock()
		k := len(r.line)
		r.mu.Unlock()
		go func() {
			if r.take(bg, n*mb, d) == nil {
				mu.Lock()
				in = append(in, who)
				mu.Unlock()
			}
		}()
		until(t, who+" waits", func() bool { r.mu.Lock(); defer r.mu.Unlock(); return len(r.line) == k+1 })
		r.mu.Lock()
		r.line[k].at = r.line[k].at.Add(-ago)
		r.mu.Unlock()
	}
	r.add(1000*mb, false)
	wait("tool", 300, tool, roomLead+20*time.Second)
	wait("early", 300, long, 21*time.Second) // (within the lead)
	wait("late", 300, long, 0)
	for _, who := range []string{"early", "tool", "late"} {
		r.give(300*mb, false)
		until(t, who+"'s turn", came(who))
	}
	r.give(700*mb, false)
	r.give(300*mb, true)
	if r.taken != 0 || r.tools != 0 {
		t.Fatalf("%d taken, %d by tools", r.taken/mb, r.tools/mb)
	}

	r.add(300*mb, true) // (a tool that reads)
	wait("large", 500, tool, 0)
	wait("small", 100, tool, 0)
	if err := r.take(bg, 400*mb, docTurn{}); err != nil {
		t.Fatalf("a person behind tools that wait for each other: %v", err)
	}
	r.give(400*mb, false)
	r.give(300*mb, true)
	until(t, "both", func() bool { mu.Lock(); defer mu.Unlock(); return len(in) == 5 })
	if in[3] != "large" && in[4] != "large" || r.tools != 600*mb {
		t.Fatalf("%v", in)
	}
}

// Whose reading makes way for whom.
func TestDocRoomPressed(t *testing.T) {
	const mb = 1 << 20
	r := &docRoomT{size: 1000 * mb, taken: 800 * mb}
	now, before := time.Now().Add(time.Hour), time.Now().Add(-time.Minute)
	w := func(n int, tool bool, at time.Time) *docWant {
		return &docWant{n: n * mb, tool: tool, at: at, ok: make(chan struct{})}
	}
	for _, c := range []struct {
		what               string
		line               []*docWant
		tools              int
		person, tool, left bool
	}{
		{"nobody", nil, 0, false, false, false},
		{"a tool", []*docWant{w(300, true, before)}, 0, false, true, true},
		{"a person", []*docWant{w(300, false, before)}, 0, true, true, true},
		{"a person, for a moment", []*docWant{w(300, false, now)}, 0, false, false, true},
		{"a person behind a tool", []*docWant{w(300, true, before.Add(-time.Minute)), w(300, false, before)}, 0, true, true, true},
		{"a tool, for the tools' part", []*docWant{w(300, true, before)}, 500, false, true, false},
	} {
		r.line, r.tools = c.line, c.tools*mb
		if p, o, l := r.pressed(false, false), r.pressed(true, false), r.pressed(false, true); p != c.person || o != c.tool || l != c.left {
			t.Errorf("%s waits: a person's reading %v, a tool's %v, one nobody waits for %v", c.what, p, o, l)
		}
	}
}

// What a workbook has counts towards what it needs, and who waits for what
// is being read already waits for no room.
func TestDocRoomShare(t *testing.T) {
	const mb = 1 << 20
	bg, long := context.Background(), docTurn{wait: time.Minute}
	r := &docRoomT{size: 1000 * mb}
	var a docShare
	r.set(&a, 300*mb)
	more, err := r.takeMore(bg, &a, 640*mb, long)
	if err != nil || more != 340*mb || r.taken != 640*mb || !r.isDue(&a) {
		t.Fatalf("%d more, %d taken: %v", more/mb, r.taken/mb, err)
	}
	other, same := make(chan int, 1), make(chan int, 1)
	wait := func(has *docShare, n int, got chan int) {
		r.mu.Lock()
		k := len(r.line)
		r.mu.Unlock()
		go func() { more, _ := r.takeMore(bg, has, n*mb, long); got <- more / mb }()
		until(t, "it waits", func() bool { r.mu.Lock(); defer r.mu.Unlock(); return len(r.line) == k+1 })
	}
	wait(nil, 900, other)
	wait(&a, 640, same)
	r.set(&a, 640*mb)
	r.give(more, false)
	if n := <-same; n != 0 {
		t.Fatalf("it was given %d more", n)
	}
	r.inHand(&a)
	r.inHand(&a)
	if r.isDue(&a) || len(r.line) != 1 {
		t.Fatalf("%d are due, %d wait", a.due, len(r.line))
	}
	r.set(&a, 50*mb)
	if n := <-other; n != 900 || r.taken != 950*mb {
		t.Fatalf("%d, %d taken", n, r.taken/mb)
	}
	gone, leave := context.WithCancel(bg)
	leave()
	if more, err := r.takeMore(gone, &a, 640*mb, long); err == nil || more != 0 || r.isDue(&a) || r.taken != 950*mb {
		t.Fatalf("who leaves is given %d: %v", more/mb, err)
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
	turns(t, docTurn{wait: 20 * time.Second, read: 10 * time.Second}, docTurn{wait: 20 * time.Second, read: 30 * time.Second, tool: true}, 300*time.Millisecond)
	give := full(t, docMem(1000)) // (for one)
	defer give()
	was := docRoom.taken
	long := func(turn docTurn, what string, out any) chan error {
		ended := make(chan error, 1)
		go func() {
			_, err := docOnce(context.Background(), docFile{Name: "x", data: []byte("abc")}, turn, "probe", what, out)
			ended <- err
		}()
		until(t, "it has the room", func() bool { docRoom.mu.Lock(); defer docRoom.mu.Unlock(); return docRoom.taken > was })
		return ended
	}
	from := time.Now()
	ended := long(personsTurn, "spin", new(any))
	select {
	case err := <-ended:
		t.Fatalf("ended with nobody waiting: %v", err)
	case <-time.After(500 * time.Millisecond):
	}
	var left int
	if err := probe(context.Background(), "left", &left); err != nil || left < 9000 {
		t.Fatalf("who waited has %d ms left of 10,000: %v", left, err)
	}
	if err := <-ended; err != errDocGaveWay || time.Since(from) > 9*time.Second {
		t.Fatalf("the long one: %v after %v", err, time.Since(from))
	}
	// a tool's goes again by itself, once the other is over
	var n int
	instead(t, []string{"/bin/sh", "-c", "exec sleep 60"}, nil)
	ended = long(toolsTurn, "", &n)
	if err := probe(context.Background(), "left", &left); err != nil {
		t.Fatal(err)
	}
	if err := <-ended; err != nil || n != 3 {
		t.Fatalf("a tool's, after it made way: %v", err)
	}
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

// holds has the workbook of f count for n, as one with large sheets does.
func holds(t *testing.T, f *ReplFile, n int) {
	t.Helper()
	h, err := books.have(context.Background(), f.Blob)
	if err != nil {
		t.Fatal(err)
	}
	docRoom.set(&h.room, n)
	h.mu.Unlock()
}

// Another sheet of a workbook that has a lot already: it needs only what it
// lacks. And where three have most of the room and each needs more, none
// waits for the others for good.
func TestSheetsNeedMore(t *testing.T) {
	ag, _ := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	closeBooks(t)
	defer closeBooks(t)
	var files []*ReplFile
	for i := range 3 {
		files = append(files, bookAt(t, ag, id, fmt.Sprintf("big%d.xlsx", i), 100<<20, "<v>1</v>", "<v>2</v>", "<v>3</v>"))
		if _, err := askBook(files[i], 0); err != nil {
			t.Fatal(err)
		}
	}
	pid := pidOf(t, files[0])
	holds(t, files[0], 600<<20)
	if _, err := askBook(files[0], 1); err != nil || pidOf(t, files[0]) != pid {
		t.Fatalf("it was ended for another sheet of its own: %v", err)
	}
	give, anew := docRoom.counts(900<<20), started(t)
	errs := make(chan error, 3)
	for i, f := range files {
		holds(t, f, 300<<20)
		go func() { _, err := askBook(f, 2); errs <- err }()
		until(t, "it waits", inLine(i+1))
	}
	give()
	for range files {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	if n := anew.Load(); n > 2 {
		t.Errorf("%d were read anew: the first in the line has to keep its own", n)
	}
	closeBooks(t)
	if docRoom.taken != 0 || docRoom.tools != 0 {
		t.Errorf("%d bytes are taken, %d by tools", docRoom.taken, docRoom.tools)
	}
}

// The workbook that more is to be read of isn't ended for that, though it was
// asked longest ago: not while that waits, nor once its turn has come.
func TestSheetsMakeWayForTheirOwn(t *testing.T) {
	ag, _ := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	for _, waits := range []bool{true, false} {
		closeBooks(t)
		var files []*ReplFile
		var rooms []*docShare
		for i, mb := range []int{300, 350} {
			f := bookAt(t, ag, id, fmt.Sprintf("%v%d.xlsx", waits, i), 100<<20, "<v>1</v>")
			if _, err := askBook(f, 0); err != nil {
				t.Fatal(err)
			}
			holds(t, f, mb<<20)
			files = append(files, f)
			rooms = append(rooms, &books.books[f.Blob].room)
		}
		pid := pidOf(t, files[0])
		take := func(has *docShare, mb int) chan int {
			c := make(chan int, 1)
			go func() { more, _ := docRoom.takeMore(context.Background(), has, mb<<20, personsTurn); c <- more }()
			return c
		}
		over := func() {}
		var more int
		if waits {
			over = docRoom.counts(300 << 20)
			more = <-take(rooms[0], 640) // (the other one has to go)
		} else {
			more = <-take(rooms[0], 640)
			docRoom.give(<-take(nil, 300), false) // (so has it for this)
		}
		if pidOf(t, files[0]) != pid || pidOf(t, files[1]) != 0 || more != 340<<20 {
			t.Errorf("waits %v: the first is process %d (was %d), the second %d, %d MB more", waits, pidOf(t, files[0]), pid, pidOf(t, files[1]), more>>20)
		}
		docRoom.inHand(rooms[0])
		docRoom.give(more, false)
		over()
	}
	if closeBooks(t); docRoom.taken != 0 {
		t.Errorf("%d bytes are taken", docRoom.taken)
	}
}

// Two at one workbook: while one waits for room for another sheet, the other
// reads on, and keeps the workbook where the first gives up.
func TestSheetsSideBySide(t *testing.T) {
	ag, _ := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	closeBooks(t)
	defer closeBooks(t)
	f := bookAt(t, ag, id, "plan.xlsx", 100<<20, "<v>11</v>", "<v>22</v>")
	if _, err := askBook(f, 0); err != nil {
		t.Fatal(err)
	}
	pid := pidOf(t, f)
	give := docRoom.counts(roomSize - 100<<20)
	ask := func(ctx context.Context) chan error {
		c := make(chan error, 1)
		go func() {
			_, _, err := books.answer(ctx, f.Blob, f, sheetAsk{Kind: "xlsx", Sheet: 1, From: 1})
			c <- err
		}()
		until(t, "another sheet waits for room", inLine(1))
		return c
	}
	ctx, leave := context.WithCancel(context.Background())
	got := ask(ctx)
	soon, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if out, _, err := books.answer(soon, f.Blob, f, sheetAsk{Kind: "xlsx", Sheet: 0, From: 1}); err != nil || !strings.Contains(string(out), `"t":"11"`) {
		t.Fatalf("a page of the sheet that was read: %v", err)
	}
	leave()
	if err := <-got; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if pidOf(t, f) != pid {
		t.Fatal("who gave up took the workbook with them")
	}
	got = ask(context.Background())
	give()
	if err := <-got; err != nil || pidOf(t, f) != pid {
		t.Fatalf("another sheet, once there is room: %v", err)
	}

	// somebody is about to ask: it isn't ended before they can
	anew := started(t)
	h, err := books.have(context.Background(), f.Blob)
	if err != nil {
		t.Fatal(err)
	}
	next := make(chan error, 1)
	go func() { _, err := askBook(f, 0); next <- err }()
	until(t, "they wait for their turn with it", func() bool { return books.wanted(h) })
	large := make(chan error, 1)
	go func() { large <- docRoom.take(context.Background(), roomSize, personsTurn) }()
	until(t, "somebody needs all the room", inLine(1))
	h.mu.Unlock()
	books.makeWay()
	if err := errors.Join(<-next, <-large); err != nil {
		t.Fatal(err)
	}
	if n := anew.Load(); n != 0 {
		t.Error("it was ended for one who came later, and read anew")
	}
	docRoom.give(roomSize, false)
}

// A workbook whose process was ended is read once more; the time that this
// waits for room isn't taken from its reading.
func TestSheetReadOnceMore(t *testing.T) {
	ag, _ := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	closeBooks(t)
	defer closeBooks(t)
	read := 3 * time.Second
	if docRace {
		read *= 4
	}
	turns(t, docTurn{wait: 30 * time.Second, read: read}, toolsTurn, 100*time.Millisecond)
	f := bookAt(t, ag, id, "b.xlsx", 1000, "<v>1</v>")
	if _, err := askBook(f, 0); err != nil {
		t.Fatal(err)
	}
	h, err := books.have(context.Background(), f.Blob)
	if err != nil {
		t.Fatal(err)
	}
	_ = h.p.cmd.Process.Kill()
	<-h.p.ended
	h.mu.Unlock()
	give := docRoom.counts(roomSize)
	got := make(chan error, 1)
	go func() { _, err := askBook(f, 0); got <- err }()
	until(t, "it waits for room", inLine(1))
	time.Sleep(read + read/8) // (more than a reading may take)
	give()
	if err := <-got; err != nil {
		t.Fatalf("read once more: %v", err)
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
	older := func(name string, of *ReplFile) {
		t.Helper()
		if _, _, _, err := ag.putFileDataAt(context.Background(), id, name, of, []byte("PK older"), mimeXlsx, nil); err == nil || !strings.Contains(err.Error(), "nothing was written") {
			t.Fatalf("written over: %v", err)
		}
	}
	older("b.xlsx", f)
	if s := read(); !strings.Contains(s, "777") {
		t.Fatalf("a person's version is gone:\n%s", s)
	}
	older("new.xlsx", f) // (one that was deleted doesn't come back)
	older("b.xlsx", nil) // (nor does a new one take another's place)
	// they delete it, and upload another under its name: at the same version
	first := upload(t, ag, id, "c.xlsx", mimeXlsx, bookOf(t, []string{`<sheetData><row r="1"><c r="A1"><v>1</v></c></row></sheetData>`}))
	if _, err := ag.db.replDeleteFile(id, "c.xlsx"); err != nil {
		t.Fatal(err)
	}
	again := upload(t, ag, id, "c.xlsx", mimeXlsx, mine)
	if again.Version != first.Version {
		t.Fatalf("v%d and v%d", first.Version, again.Version)
	}
	older("c.xlsx", first)
}

// A tool that waits for a document's turn keeps no other conversation's
// tools from running, and one that asks about no document waits for none.
func TestDocToolsHoldNobodyUp(t *testing.T) {
	ag, _ := accessFixture(t)
	calls := func(name string, paths ...string) (out []toolCall) {
		for i, p := range paths {
			out = append(out, tc(fmt.Sprintf("%s%d", name, i), name, fmt.Sprintf(`{"path":%q,"ops":[{"op":"set","sheet":"Sheet1","cell":"B%d","value":1}]}`, p, i+1)))
		}
		return out
	}
	step := func(calls []toolCall) chan struct{} {
		id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
		for i := range maxParallelTools {
			upload(t, ag, id, fmt.Sprintf("b%d.xlsx", i), mimeXlsx, bookOf(t, []string{`<sheetData><row r="1"><c r="A1"><v>1</v></c></row></sheetData>`}))
		}
		upload(t, ag, id, "photo.png", "image/png", tinyPNG(t, 4, 4))
		if _, err := ag.db.replPutFile(id, "notes.txt", "a line\n", 0); err != nil {
			t.Fatal(err)
		}
		run, err := ag.db.getRun(id)
		if err != nil {
			t.Fatal(err)
		}
		over := make(chan struct{})
		go func() {
			ag.eng.runToolBatch(context.Background(), &turnState{run: run, cfg: defaultConfig()}, calls)
			close(over)
		}()
		return over
	}
	for who, c := range map[string]struct {
		calls []toolCall
		line  int // how many of them wait for room, the others for them
	}{
		"documents that wait for room":  {calls("doc_read", "b0.xlsx", "b1.xlsx", "b2.xlsx", "b3.xlsx"), 4},
		"changes that wait for a first": {calls("sheet_write", "b0.xlsx", "b0.xlsx", "b0.xlsx", "b0.xlsx"), 1},
	} {
		give := full(t, 0)
		var waiting []chan struct{}
		for range maxToolsGlobal / (maxParallelTools - 1) {
			waiting = append(waiting, step(c.calls))
		}
		until(t, who, inLine(len(waiting)*c.line))
		for what, c := range map[string][]toolCall{
			"two texts":            calls("file_read", "notes.txt", "notes.txt"),
			"what is no document":  calls("doc_read", "notes.txt", "photo.png"),
			"a picture, as a page": calls("doc_view", "photo.png", "notes.txt"),
		} {
			select {
			case <-step(c):
			case <-time.After(10 * time.Second):
				t.Errorf("%s: held up by %s", what, who)
			}
		}
		give()
		for _, over := range waiting {
			<-over
		}
		if n := len(ag.toolSem); n != 0 {
			t.Errorf("%d slots are held", n)
		}
	}
}
