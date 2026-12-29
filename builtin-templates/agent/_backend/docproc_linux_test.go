package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// (a variable of the package is there before any init, and so in the process
// that init turns into a document's reader)
var _ = func() bool {
	how := os.Getenv("DOC_PROC_TEST")
	docSeal = func(mem uint64, filter bool) string {
		switch {
		case how == "lame", how == "newer" && filter: // (as if what it needs next weren't allowed)
			os.Exit(9)
		case docRace:
			return ""
		}
		return sealDocProc(mem, filter)
	}
	docProbe = func(ctx context.Context, d *docHand, raw json.RawMessage) (any, []byte, error) {
		var what string
		_ = json.Unmarshal(raw, &what)
		switch what {
		case "reach":
			return probeReach(), nil, nil
		case "spin":
			for {
				runtime.Gosched()
			}
		case "eat":
			var all [][]byte
			for {
				b := make([]byte, 64<<20)
				for i := range b {
					b[i] = 1
				}
				all = append(all, b)
				_ = all
			}
		case "deep":
			var f func(int) int
			f = func(n int) int { return f(n+1) + 1 }
			return f(0), nil, nil
		case "panic":
			panic("oh")
		case "leave":
			os.Exit(7)
		case "nonsense":
			_, _ = os.Stdout.WriteString(strings.Repeat("nonsense", 100))
			select {}
		case "wait": // (as a reader that looks at its deadline does)
			<-ctx.Done()
			return nil, nil, ctx.Err()
		case "zone":
			z, _ := time.Now().Zone()
			return z, nil, nil
		case "file":
			return "made", d.data, nil
		}
		return len(d.data), nil, nil
	}
	return true
}()

// probeReach tries what a program that was taken over would try.
func probeReach() map[string]string {
	got := map[string]string{}
	try := func(what string, f func() error) {
		if err := f(); err != nil {
			got[what] = "refused"
		} else {
			got[what] = "done"
		}
	}
	call := func(nr uintptr, a ...uintptr) error {
		a = append(a, 0, 0, 0, 0, 0, 0)
		if _, _, e := syscall.RawSyscall6(nr, a[0], a[1], a[2], a[3], a[4], a[5]); e != 0 {
			return e
		}
		return nil
	}
	parent := os.Getppid()
	try("read a file", func() error { _, err := os.ReadFile("/etc/hostname"); return err })
	try("list a folder", func() error { _, err := os.ReadDir("/"); return err })
	try("look at a file", func() error { _, err := os.Stat("/etc/hostname"); return err })
	try("write a file", func() error { return os.WriteFile(os.TempDir()+"/docproc-probe", nil, 0o600) })
	try("mark a file", func() error { return unix.Setxattr("/tmp", "user.probe", []byte("x"), 0) })
	try("start a program", func() error { return exec.Command("/bin/true").Run() })
	try("start itself", func() error { // (as another reader, which has nobody to talk to and ends)
		pid, err := syscall.ForkExec("/proc/self/exe", []string{"x"}, &syscall.ProcAttr{Env: []string{docProcEnv + "=1000000000"}})
		if err == nil {
			_, _ = syscall.Wait4(pid, nil, 0, nil)
		}
		return err
	})
	try("open a connection", func() error {
		c, err := net.DialTimeout("tcp", "127.0.0.1:9", time.Second)
		if err != nil && strings.Contains(err.Error(), "refused") {
			return nil // it got as far as the machine
		}
		if c != nil {
			c.Close()
		}
		return err
	})
	try("open a socket", func() error { _, err := syscall.Socket(syscall.AF_UNIX, syscall.SOCK_STREAM, 0); return err })
	try("signal its parent", func() error { return syscall.Kill(parent, 0) })
	try("have its parent signalled", func() error { // (by a pipe that tells its owner of what is written)
		_, err := unix.FcntlInt(1, unix.F_SETOWN, parent)
		return err
	})
	try("slow its parent down", func() error { return unix.Setpriority(unix.PRIO_PROCESS, parent, 19) })
	try("outlive its parent", func() error { return unix.Prctl(unix.PR_SET_PDEATHSIG, 0, 0, 0, 0) })
	try("map code", func() error {
		_, err := syscall.Mmap(-1, 0, 4096, syscall.PROT_READ|syscall.PROT_EXEC, syscall.MAP_ANON|syscall.MAP_PRIVATE)
		return err
	})
	try("take memory no limit counts", func() error {
		_, err := syscall.Mmap(-1, 0, 4096, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_SHARED)
		return err
	})
	try("use a call from after this was written", func() error { return call(0x3fffffff) })
	got["environment"] = strings.Join(os.Environ(), " ")
	// (what it still needs: threads, time, memory; in a build with cgo a
	// thread's stack is 8 MB of what it may take)
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() { defer wg.Done(); runtime.LockOSThread(); time.Sleep(time.Millisecond) }()
	}
	wg.Wait()
	runtime.GC()
	return got
}

func probe(ctx context.Context, what string, out any) error {
	_, err := docOnce(ctx, docFile{Name: "x", data: []byte("abc")}, "probe", what, out)
	return err
}

func reachesNothing(t *testing.T) {
	t.Helper()
	var got map[string]string
	if err := probe(context.Background(), "reach", &got); err != nil {
		t.Fatal(err)
	}
	for what, how := range got {
		if what == "environment" {
			if strings.Contains(how, "XBIN") || strings.Contains(how, "PATH=") || strings.Contains(how, "key") {
				t.Errorf("its environment: %s", how)
			}
		} else if how != "refused" {
			t.Errorf("it could %s", what)
		}
	}
	if len(got) < 15 {
		t.Fatalf("it tried only %v", got)
	}
}

// limited: a reader has these limits, which it can't raise again, of memory
// and of processor time.
func limited(t *testing.T, mem, cpu int) {
	t.Helper()
	p, err := startDoc(context.Background(), docFile{})
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	var n int
	if _, err := p.ask(context.Background(), "probe", "", &n); err != nil { // (it has answered: it is locked)
		t.Fatal(err)
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/limits", p.cmd.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]string{}
	for _, l := range strings.Split(string(b), "\n") {
		if len(l) > 40 {
			have[strings.TrimSpace(l[:26])] = strings.Join(strings.Fields(l[26:])[:2], " ")
		}
	}
	for what, want := range map[string]int{"Max data size": mem, "Max cpu time": cpu, "Max file size": 0, "Max core file size": 0, "Max open files": 64, "Max locked memory": 0} {
		if is := fmt.Sprintf("%d %d", want, want); have[what] != is {
			t.Errorf("%s: %q, want %q", what, have[what], is)
		}
	}
}

// The process that reads a document can reach nothing: no file, no
// connection, no program, no other process, no key of the tile's.
func TestDocProcReachesNothing(t *testing.T) {
	if docRace {
		t.Skip("a race build isn't locked down")
	}
	t.Setenv("XBIN_TOKEN", "a-key-of-the-tile")
	reachesNothing(t)
	limited(t, docMem(0), docProcCPU)
	t.Run("nor where lower limits are there already", func(t *testing.T) {
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		was := docCommand
		defer func() { docCommand = was }()
		docCommand = func() []string {
			return []string{"/bin/sh", "-c", `ulimit -d 350000 && ulimit -t 90 && exec ` + self}
		}
		reachesNothing(t)
		limited(t, 350000<<10, 90)
	})
	p, err := startDoc(context.Background(), docFile{})
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if _, err := p.ask(context.Background(), "probe", "", &n); err != nil {
		t.Fatal(err)
	}
	p.close()
	if said := p.said.out().Head; said != "" {
		t.Fatalf("it had something to say: %s", said)
	}
}

// What reads a document begins after all else of this package: a table that
// a file after it fills in would be empty there.
func TestDocProcStartsLast(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Skip("not in the package's folder")
	}
	files = slices.DeleteFunc(files, func(f string) bool { return strings.HasSuffix(f, "_test.go") })
	if last := slices.Max(files); last != "zz_docproc_start.go" {
		t.Fatalf("%s is begun after zz_docproc_start.go", last)
	}
}

// A Go that needs a call the filter doesn't have reads documents all the
// same; one that can't read at all says so, and is tried again.
func TestDocProcFits(t *testing.T) {
	was, how := docCommand, docFit.known
	fresh := func(env string) {
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		docCommand = func() []string { return []string{"/usr/bin/env", env, self} }
		docFit.known, docFit.open = false, false
	}
	defer func() { docCommand, docFit.known, docFit.open = was, how, false }()
	var n int
	fresh("DOC_PROC_TEST=lame")
	if err := probe(context.Background(), "", &n); err == nil || docFit.known {
		t.Fatalf("no reader works: %v, decided: %v", err, docFit.known)
	}
	fresh("DOC_PROC_TEST=newer")
	if err := probe(context.Background(), "", &n); err != nil || n != 3 || !docFit.open {
		t.Fatalf("read without the filter: %d %v, open: %v", n, err, docFit.open)
	}
	fresh("DOC_PROC_TEST=")
	if err := probe(context.Background(), "", &n); err != nil || n != 3 || docFit.open || !docFit.known {
		t.Fatalf("read with the filter: %d %v, open: %v", n, err, docFit.open)
	}
}

// Whatever a document does to the process that reads it, this one gets an
// error that says what it was, in time, and nothing of it is left.
func TestDocProcEndsAlone(t *testing.T) {
	for what, want := range map[string]error{"deep": errDocMemory, "eat": errDocMemory, "leave": errDocFailed, "nonsense": errDocFailed, "spin": errDocSlow} {
		if docRace && what == "eat" {
			continue // (nothing would stop it)
		}
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			if what == "spin" {
				cancel()
				ctx, cancel = context.WithTimeout(context.Background(), 300*time.Millisecond)
			}
			defer cancel()
			p, err := startDoc(ctx, docFile{Name: "x"})
			if err != nil {
				t.Fatal(err)
			}
			var out any
			if _, err := p.ask(ctx, "probe", what, &out); !errors.Is(err, want) {
				t.Fatalf("%v, want %v", err, want)
			}
			<-p.ended
			if err := syscall.Kill(p.cmd.Process.Pid, 0); err == nil {
				t.Fatal("the process is still there")
			}
		})
	}
	var n int
	if err := probe(context.Background(), "", &n); err != nil || n != 3 {
		t.Fatalf("the next document: %d %v", n, err)
	}
	var e *docError
	if err := probe(context.Background(), "panic", &n); !errors.As(err, &e) || *e != *errDocBroken {
		t.Fatalf("a panic is the document's error, and what it says is for the log: %v", err)
	}
}

// What a reader answers is not taken on its word: one that promises more than
// it sends costs nothing, and one that names a status gets a refusal's.
func TestDocProcIsNotBelieved(t *testing.T) {
	was, known := docCommand, docFit.known
	defer func() { docCommand, docFit.known = was, known }()
	docFit.known = true
	says := func(script string) error {
		docCommand = func() []string { return []string{"/bin/sh", "-c", script} }
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		var out any
		return probe(ctx, "", &out)
	}
	for _, code := range []string{"000", "101", "200", "999"} {
		err := says(`printf '\030\0\0\0\0\0\0\0\0\0\0\0\0\0\0\0{"error":"x","code":` + code + `}'; cat > /dev/null`)
		if code == "000" { // (no number in JSON)
			if err != errDocFailed {
				t.Errorf("an answer that is none: %v", err)
			}
			continue
		}
		var e *docError
		if !errors.As(err, &e) || e.Msg != "x" || e.Code != http.StatusUnprocessableEntity {
			t.Errorf("a status of %s: %+v", code, err)
		}
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	err := says(`printf '\0\0\0\001\0\0\0\0\0\0\0\007\0\0\0\0'; cat > /dev/null`)
	runtime.ReadMemStats(&after)
	if mb := (after.TotalAlloc - before.TotalAlloc) >> 20; err != errDocSlow || mb > 8 {
		t.Errorf("130 MB that are promised: %v, %d MB", err, mb)
	}
}

func TestDocProcAnswersOneAfterTheOther(t *testing.T) {
	p, err := startDoc(context.Background(), docFile{data: []byte("bytes")})
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	for range 3 {
		var out string
		file, err := p.ask(context.Background(), "probe", "file", &out)
		if err != nil || out != "made" || string(file) != "bytes" {
			t.Fatalf("%q %q %v", out, file, err)
		}
	}
	if n := p.takes(); n < 1<<20 || n > 512<<20 && !docRace {
		t.Fatalf("it takes %d bytes", n)
	}
}

// What reads knows how long the one who asked waits, and may say by itself
// that it was too long: the two are the same to who reads it.
func TestDocProcKnowsItsDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var out any
	if err := probe(ctx, "wait", &out); err == nil || err.Error() != errDocSlow.Msg {
		t.Fatal(err)
	}
	// somebody who leaves has no answer to read
	gone, leave := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, leave)
	if err := probe(gone, "spin", &out); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

// The clock is the backend's: NOW() is the same in a workbook as anywhere.
func TestDocProcHasTheZone(t *testing.T) {
	t.Setenv("TZ", "Asia/Tokyo")
	var z string
	if err := probe(context.Background(), "zone", &z); err != nil || z != "JST" {
		t.Fatalf("%q %v", z, err)
	}
}

// Memory is handed out in the order it was asked for, given back whatever
// becomes of who asked, and what isn't used makes way.
func TestDocRoom(t *testing.T) {
	r := &docRoomT{size: 10}
	bg := context.Background()
	none := func() {}
	if err := r.take(bg, 6, none); err != nil {
		t.Fatal(err)
	}
	short := false
	ctx, cancel := context.WithTimeout(bg, 20*time.Millisecond)
	defer cancel()
	if err := r.take(ctx, 5, func() { short = true }); err != errDocBusy || !short || r.taken != 6 || len(r.line) != 0 {
		t.Fatalf("5 of 4: %v, %d taken, %d wait", err, r.taken, len(r.line))
	}
	got := make(chan int, 2)
	for i, n := range []int{8, 1} { // (the small one behind the large one waits its turn)
		go func() { _ = r.take(bg, n, none); got <- n }()
		for !func() bool { r.mu.Lock(); defer r.mu.Unlock(); return len(r.line) == i+1 }() {
			time.Sleep(time.Millisecond)
		}
	}
	r.give(6)
	if a, b := <-got, <-got; a+b != 9 || r.taken != 9 {
		t.Fatalf("%d and %d, %d taken", a, b, r.taken)
	}
	r.give(8)
	if err := r.take(bg, 1000, func() { r.give(1) }); err != nil || r.taken != 10 { // more than there is: all of it
		t.Fatalf("%v, %d taken", err, r.taken)
	}
}

// A workbook whose formulas wait for each other deeper than Go's stack goes
// ended the program that read it: doc_read's, and everybody's conversations
// with it. Now it is read like any other.
func TestDeepFormulasAreRead(t *testing.T) {
	ag, mux := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	const n = 120_000
	upload(t, ag, id, "deep.xlsx", mimeXlsx, chained(t, n))
	run, err := ag.db.getRun(id)
	if err != nil {
		t.Fatal(err)
	}
	out, err := ag.runDocTool(context.Background(), run, Config{}, "doc_read", map[string]any{"path": "deep.xlsx", "sheet": "Sheet1"})
	if err != nil || !strings.Contains(out, fmt.Sprintf("| 1 | %d | 7 |", n)) {
		t.Fatalf("doc_read: %v\n%s", err, clip(out, 500))
	}
	w := callAs(t, mux, asAlice, "GET", fmt.Sprintf("/runs/%d/sheet?path=deep.xlsx&sheet=0", id), nil)
	var p sheetPage
	if err := json.Unmarshal(w.Body.Bytes(), &p); w.Code != 200 || err != nil {
		t.Fatalf("the viewer: %d %s", w.Code, clip(w.Body.String(), 300))
	}
	if c := p.Cells[0]; c[0].Text != fmt.Sprint(n) || c[0].How != "c" || c[1].Text != "7" {
		t.Fatalf("%+v %+v", c[0], c[1])
	}
	out, err = ag.runDocTool(context.Background(), run, Config{}, "sheet_write", map[string]any{"path": "deep.xlsx", "ops": []any{map[string]any{"op": "set", "sheet": "Sheet1", "cell": "C1", "value": "=A1+B1"}}})
	if err != nil || !strings.Contains(out, "wrote deep.xlsx") || !strings.Contains(out, fmt.Sprintf("Sheet1!C1 → %d", n+7)) {
		t.Fatalf("sheet_write: %v\n%s", err, clip(out, 500))
	}
}

// Several people at one workbook, others at others, some of whom leave
// before they have their answer, and workbooks let go of beside them: all
// who stay are answered, and nothing is left behind.
func TestSheetManyAtOnce(t *testing.T) {
	ag, mux := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	const n = bookMost + 4
	var files []*ReplFile
	for i := range n {
		files = append(files, upload(t, ag, id, fmt.Sprintf("b%d.xlsx", i), mimeXlsx, bookOf(t, []string{fmt.Sprintf(`<sheetData><row r="1"><c r="A1"><v>%d</v></c></row></sheetData>`, i)})))
	}
	closeBooks(t)
	before := readers(t)
	var wg sync.WaitGroup
	for k := range 160 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			i := k % n
			if k%5 == 4 {
				ctx, cancel := context.WithTimeout(context.Background(), time.Duration(k%7)*time.Millisecond)
				defer cancel()
				_, _, _ = books.answer(ctx, files[i].Blob, files[i], sheetAsk{Kind: "xlsx", Sheet: -1, From: 1})
				return
			}
			w := callAs(t, mux, asAlice, "GET", fmt.Sprintf("/runs/%d/sheet?path=b%d.xlsx", id, i), nil)
			var p sheetPage
			_ = json.Unmarshal(w.Body.Bytes(), &p)
			if w.Code != 200 || p.Cells[0][0].Text != fmt.Sprint(i) {
				t.Errorf("b%d: %d %s", i, w.Code, clip(w.Body.String(), 200))
			}
		}()
	}
	wg.Wait()
	if held := closeBooks(t); held > bookMost {
		t.Errorf("%d are held", held)
	}
	if now := readers(t); now != before {
		t.Errorf("%d processes are left", now-before)
	}
	if docRoom.taken != 0 || len(docRoom.line) != 0 {
		t.Errorf("%d bytes are still taken, %d wait", docRoom.taken, len(docRoom.line))
	}
}

// Who leaves loses the answer, not the workbook the others are at; and what
// isn't being looked at makes way for who needs the memory.
func TestSheetProcessStays(t *testing.T) {
	ag, _ := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	f := upload(t, ag, id, "b.xlsx", mimeXlsx, bookOf(t, []string{`<sheetData><row r="1"><c r="A1"><v>1</v></c></row></sheetData>`}))
	q := sheetAsk{Kind: "xlsx", Sheet: -1, From: 1}
	if _, _, err := books.answer(context.Background(), f.Blob, f, q); err != nil {
		t.Fatal(err)
	}
	books.mu.Lock()
	h := books.books[f.Blob]
	books.mu.Unlock()
	pid := h.p.cmd.Process.Pid
	if h.room < bookLeast || h.room > docMem(f.Bytes)/2 && !docRace {
		t.Errorf("at rest it counts for %d bytes", h.room)
	}
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, _ = books.answer(gone, f.Blob, f, q)
	if _, _, err := books.answer(context.Background(), f.Blob, f, q); err != nil || h.p == nil || h.p.cmd.Process.Pid != pid {
		t.Fatalf("somebody left, and the process with them: %v", err)
	}
	var n int
	if _, err := docOnce(context.Background(), docFile{Name: "x", mem: docRoomSize}, "probe", "", &n); err != nil {
		t.Fatal(err)
	}
	books.mu.Lock()
	defer books.mu.Unlock()
	if len(books.books) != 0 {
		t.Fatal("it kept memory that somebody waited for")
	}
}

// Large workbooks need all the memory there is, one after the other. Two that
// go to another sheet at once don't wait for each other, and one that is just
// being asked something makes way as soon as it has answered.
func TestSheetsMakeWay(t *testing.T) {
	ag, _ := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	closeBooks(t)
	defer closeBooks(t)
	var files []*ReplFile
	for i := range 2 {
		sheet := func(n int) string {
			return fmt.Sprintf(`<sheetData><row r="1"><c r="A1"><v>%d</v></c></row></sheetData>`, n)
		}
		f := *upload(t, ag, id, fmt.Sprintf("big%d.xlsx", i), mimeXlsx, bookOf(t, []string{sheet(10 * i), sheet(10*i + 1), sheet(10*i + 2)}))
		f.Bytes = 100 << 20 // (as if)
		files = append(files, &f)
	}
	for sheet := range 3 {
		var wg sync.WaitGroup
		for i, f := range files {
			wg.Add(1)
			go func() {
				defer wg.Done()
				out, _, err := books.answer(context.Background(), f.Blob, f, sheetAsk{Kind: "xlsx", Sheet: sheet, From: 1})
				if err != nil || !strings.Contains(string(out), fmt.Sprintf(`"t":"%d"`, 10*i+sheet)) {
					t.Errorf("sheet %d of the %d. workbook: %v %s", sheet, i+1, err, clip(string(out), 200))
				}
			}()
		}
		wg.Wait()
	}
	h, err := books.have(context.Background(), files[0].Blob) // (it is being asked something)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error)
	go func() {
		var n int
		_, err := docOnce(context.Background(), docFile{Name: "x", mem: docRoomSize}, "probe", "", &n)
		done <- err
	}()
	for !docRoom.short() {
		time.Sleep(time.Millisecond)
	}
	h.mu.Unlock()
	books.tidy(files[0].Blob) // (as its asker does, once it has its answer)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a workbook nobody asks anything keeps the memory another waits for")
	}
	// one that can't be started gives back what it took
	was := docCommand
	docCommand = func() []string { return []string{"/no/such/program"} }
	defer func() { docCommand = was }()
	if _, _, err := books.answer(context.Background(), files[1].Blob, files[1], sheetAsk{Kind: "xlsx", Sheet: 0, From: 1}); err == nil || docRoom.taken != 0 {
		t.Fatalf("%v, %d bytes are taken", err, docRoom.taken)
	}
}
