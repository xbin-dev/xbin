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
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// (a variable of the package is there before any init, and so in the process
// that init turns into a document's reader)
var _ = func() bool {
	docProbe = func(_ context.Context, d *docHand, raw json.RawMessage, blob []byte, say func(any) error) (any, []byte, error) {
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
		case "parts":
			for i := range 3 {
				if err := say(i); err != nil {
					return nil, nil, err
				}
			}
			return "last", blob, nil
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
	try("read a file", func() error { _, err := os.ReadFile("/etc/hostname"); return err })
	try("list a folder", func() error { _, err := os.ReadDir("/"); return err })
	try("write a file", func() error { return os.WriteFile(os.TempDir()+"/docproc-probe", nil, 0o600) })
	try("start a program", func() error { return exec.Command("/bin/true").Run() })
	try("start itself", func() error {
		_, err := syscall.ForkExec("/proc/self/exe", []string{"x"}, &syscall.ProcAttr{})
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
	try("signal its parent", func() error { return syscall.Kill(syscall.Getppid(), 0) })
	try("map code", func() error {
		_, err := syscall.Mmap(-1, 0, 4096, syscall.PROT_READ|syscall.PROT_EXEC, syscall.MAP_ANON|syscall.MAP_PRIVATE)
		return err
	})
	got["environment"] = strings.Join(os.Environ(), " ")
	// (what it still needs: threads, time, memory)
	var wg sync.WaitGroup
	for range 32 {
		wg.Add(1)
		go func() { defer wg.Done(); runtime.LockOSThread(); time.Sleep(time.Millisecond) }()
	}
	wg.Wait()
	runtime.GC()
	return got
}

func probe(t *testing.T, ctx context.Context, what string, out any) error {
	t.Helper()
	_, err := docOnce(ctx, docFile{Name: "x", data: []byte("abc")}, "probe", what, nil, out)
	return err
}

// The process that reads a document can reach nothing: no file, no
// connection, no program, no key of the tile's.
func TestDocProcReachesNothing(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only Linux has filters")
	}
	t.Setenv("XBIN_TOKEN", "a-key-of-the-tile")
	var got map[string]string
	if err := probe(t, context.Background(), "reach", &got); err != nil {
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
	if len(got) < 10 {
		t.Fatalf("it tried only %v", got)
	}
	p, err := startDoc(context.Background(), docFile{})
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if _, err := p.ask(context.Background(), "probe", "", nil, &n, nil); err != nil {
		t.Fatal(err)
	}
	p.close()
	<-p.ended
	if said := p.said.out().Head; said != "" {
		t.Fatalf("it had something to say: %s", said)
	}
}

// Whatever a document does to the process that reads it, this one gets an
// error, in time, and nothing of it is left.
func TestDocProcEndsByItself(t *testing.T) {
	for what, want := range map[string]error{"deep": errDocStopped, "eat": errDocStopped, "spin": context.DeadlineExceeded} {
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
			if _, err := p.ask(ctx, "probe", what, nil, &out, nil); !errors.Is(err, want) {
				t.Fatalf("%v, want %v", err, want)
			}
			<-p.ended
			if err := syscall.Kill(p.cmd.Process.Pid, 0); err == nil {
				t.Fatal("the process is still there")
			}
		})
	}
	var n int
	if err := probe(t, context.Background(), "", &n); err != nil || n != 3 {
		t.Fatalf("the next document: %d %v", n, err)
	}
	var e *docError
	if err := probe(t, context.Background(), "panic", &n); !errors.As(err, &e) || e.Code != http.StatusUnprocessableEntity {
		t.Fatalf("a panic is the document's error: %v", err)
	}
}

func TestDocProcAnswersInParts(t *testing.T) {
	p, err := startDoc(context.Background(), docFile{})
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	for range 2 { // one question after the other
		var parts []string
		var last string
		file, err := p.ask(context.Background(), "probe", "parts", []byte("bytes"), &last, func(r json.RawMessage) { parts = append(parts, string(r)) })
		if err != nil || last != "last" || string(file) != "bytes" || strings.Join(parts, "") != "012" {
			t.Fatalf("%v %q %q %v", parts, last, file, err)
		}
	}
}

// A workbook whose formulas wait for each other deeper than Go's stack goes
// ended the program that read it: doc_read's, and everybody's conversations
// with it. Now it costs the results of its formulas.
func TestDeepFormulasCostTheirResults(t *testing.T) {
	ag, mux := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	data := chained(t, 120_000)
	upload(t, ag, id, "deep.xlsx", mimeXlsx, data)
	run, err := ag.db.getRun(id)
	if err != nil {
		t.Fatal(err)
	}
	out, err := ag.runDocTool(context.Background(), run, Config{}, "doc_read", map[string]any{"path": "deep.xlsx", "sheet": "Sheet1"})
	if err != nil || !strings.Contains(out, "| 1 |  | 7 |") || !strings.Contains(out, "not calculated") {
		t.Fatalf("doc_read: %v\n%s", err, clip(out, 500))
	}
	w := callAs(t, mux, asAlice, "GET", fmt.Sprintf("/runs/%d/sheet?path=deep.xlsx&sheet=0", id), nil)
	var p sheetPage
	if err := json.Unmarshal(w.Body.Bytes(), &p); w.Code != 200 || err != nil {
		t.Fatalf("the viewer: %d %s", w.Code, clip(w.Body.String(), 300))
	}
	if c := p.Cells[0]; !c[0].None || c[0].Text != "=Sheet2!A1" || c[1].Text != "7" {
		t.Fatalf("%+v %+v", c[0], c[1])
	}
	// a change of it is made, and says that it calculated nothing
	out, err = ag.runDocTool(context.Background(), run, Config{}, "sheet_write", map[string]any{"path": "deep.xlsx", "ops": []any{map[string]any{"op": "set", "sheet": "Sheet1", "cell": "C1", "value": "=A1+B1"}}})
	if err != nil || !strings.Contains(out, "wrote deep.xlsx") || !strings.Contains(out, "not calculated") {
		t.Fatalf("sheet_write: %v\n%s", err, clip(out, 500))
	}
}

// Several people at one workbook, others at others, and what is held let go
// of beside them.
func TestSheetManyAtOnce(t *testing.T) {
	ag, mux := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	for i := range bookMost + 2 {
		upload(t, ag, id, fmt.Sprintf("b%d.xlsx", i), mimeXlsx, bookOf(t, []string{fmt.Sprintf(`<sheetData><row r="1"><c r="A1"><v>%d</v></c><c r="B1"><f>A1*2</f></c></row></sheetData>`, i)}))
	}
	var wg sync.WaitGroup
	for n := range 24 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			i := n % (bookMost + 2)
			w := callAs(t, mux, asAlice, "GET", fmt.Sprintf("/runs/%d/sheet?path=b%d.xlsx", id, i), nil)
			var p sheetPage
			_ = json.Unmarshal(w.Body.Bytes(), &p)
			if w.Code != 200 || p.Cells[0][0].Text != fmt.Sprint(i) || p.Cells[0][1].Text != fmt.Sprint(2*i) {
				t.Errorf("b%d: %d %s", i, w.Code, clip(w.Body.String(), 200))
			}
		}()
	}
	wg.Wait()
	books.mu.Lock()
	defer books.mu.Unlock()
	if len(books.books) > bookMost {
		t.Errorf("%d are held", len(books.books))
	}
}
