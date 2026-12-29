// docproc.go — a document somebody sent is read in a process of its own
// (D442). The readers are memory-safe code (Go; PDFium runs as WebAssembly,
// docs_pdf.go), but this process holds everybody's conversations and the
// tile's keys, and some of what a file can do nothing here can catch: a
// hundred thousand formulas that each wait for the next overflow Go's stack,
// which ends the program (that was doc_read's until 2026-12-29).
//
// So the backend starts itself again for a document, with an empty
// environment (no token, no gateway), hands it the bytes over a pipe and
// takes the answer over another. Before it looks at the first of them that
// process gives up what it could reach (docproc_linux.go: it opens no file,
// makes no connection, starts no program, maps nothing executable) and takes
// limits: docProcMem of memory, docProcCPU of processor time. It ends with
// its document, when it is asked to, or when it takes too long: what goes
// wrong in it is one document that isn't shown. It starts in about 15 ms.
//
//	docOnce(ctx, doc, op, args, blob, out)   one question about one document
//	startDoc(ctx, doc) → *docProc            …or several: ask, close (a workbook
//	                                         somebody scrolls: sheet_http.go)
//	docOps                                   what can be asked
package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"runtime/debug"
	"strings"
	"sync"
	"time"
)

const (
	docProcEnv    = "AGENT_DOC_PROC" // set: this process reads one document and nothing else
	docProcMem    = 1 << 30
	docProcCPU    = 120       // seconds, of all its answers together
	docProcStack  = 256 << 20 // of one goroutine: past it the process ends (Go's own limit is a gigabyte)
	docMaxHeader  = 64 << 20  // of a question or an answer
	docMaxPayload = maxBinaryFileBytes + 1<<20
	docNotSealed  = "not sealed: " // how it says that it couldn't give something up
)

var docUnsealed sync.Once // (said once)

// docFile is a document to be read: its bytes, and what says what it is.
type docFile struct {
	Name string `json:"name"`
	Mime string `json:"mime,omitempty"`
	data []byte
}

// docError is what a reader says about a document, with the status a route
// answers it with.
type docError struct {
	Msg  string
	Code int
}

func (e *docError) Error() string { return e.Msg }

// errDocStopped: the process ended without an answer; its document is one
// it can't read (or the tile has no memory left for it).
var errDocStopped = &docError{"it can't be read here: reading it took too much memory", http.StatusUnprocessableEntity}

type docQuestion struct {
	Op   string          `json:"op"`
	Args json.RawMessage `json:"args,omitempty"`
}

type docAnswer struct {
	Error string          `json:"error,omitempty"`
	Code  int             `json:"code,omitempty"`
	Out   json.RawMessage `json:"out,omitempty"`
	More  bool            `json:"more,omitempty"` // a part; the last one hasn't it
}

// docHand is the document in the hands of the process that reads it.
type docHand struct {
	docFile
	book *viewBook // a workbook opened to be looked at
}

// docOp answers one question: with a value that JSON carries and, where it
// makes a file, that file's bytes. say sends a part of an answer before the
// rest is there.
type docOp func(ctx context.Context, d *docHand, args json.RawMessage, blob []byte, say func(any) error) (any, []byte, error)

var (
	docOps   map[string]docOp
	docProbe docOp // a test's question (docproc_test.go)
)

func init() {
	docOps = map[string]docOp{
		"text":       docOpText,
		"sheetWrite": docOpSheetWrite,
		"sheetHTML":  docOpSheetHTML,
		"sheet":      docOpSheet,
		"sheetCalc":  docOpSheetCalc,
		"probe":      docProbe,
	}
	if os.Getenv(docProcEnv) == "1" {
		docProcMain() // (before anything else of this program begins, a test's too)
		os.Exit(0)
	}
}

// --- the process that reads ---------------------------------------------------------

func docProcMain() {
	debug.SetMaxStack(docProcStack)
	debug.SetMemoryLimit(docProcMem * 7 / 10)
	in, out := bufio.NewReaderSize(os.Stdin, 1<<20), bufio.NewWriterSize(os.Stdout, 1<<16)
	if why := sealDocProc(); why != "" {
		fmt.Fprintln(os.Stderr, docNotSealed+why)
	}
	d := &docHand{}
	var err error
	if d.data, err = readDocMsg(in, &d.docFile); err != nil {
		os.Exit(3)
	}
	for {
		var q docQuestion
		blob, err := readDocMsg(in, &q)
		if err != nil {
			return // nobody asks any more
		}
		say := func(v any) error {
			b, err := json.Marshal(v)
			if err == nil {
				err = writeDocMsg(out, docAnswer{Out: b, More: true}, nil)
			}
			return err
		}
		a, file := d.answer(q, blob, say)
		if writeDocMsg(out, a, file) != nil {
			return
		}
	}
}

func (d *docHand) answer(q docQuestion, blob []byte, say func(any) error) (a docAnswer, file []byte) {
	defer func() {
		if r := recover(); r != nil {
			a, file = docAnswer{Error: fmt.Sprintf("the document can't be read: %v", r), Code: http.StatusUnprocessableEntity}, nil
		}
	}()
	op := docOps[q.Op]
	if op == nil {
		return docAnswer{Error: "no such question", Code: http.StatusInternalServerError}, nil
	}
	// (the asker has the deadline: past it this process is ended)
	v, file, err := op(context.Background(), d, q.Args, blob, say)
	if err != nil {
		a.Error, a.Code = err.Error(), http.StatusUnprocessableEntity
		if e := (*docError)(nil); errors.As(err, &e) {
			a.Code = e.Code
		}
		return a, nil
	}
	if a.Out, err = json.Marshal(v); err != nil {
		return docAnswer{Error: err.Error(), Code: http.StatusInternalServerError}, nil
	}
	return a, file
}

// A message is the lengths of its two parts, a JSON value and bytes.
func writeDocMsg(w *bufio.Writer, v any, blob []byte) error {
	j, err := json.Marshal(v)
	if err != nil {
		return err
	}
	var n [16]byte
	binary.LittleEndian.PutUint64(n[:], uint64(len(j)))
	binary.LittleEndian.PutUint64(n[8:], uint64(len(blob)))
	for _, b := range [][]byte{n[:], j, blob} {
		if _, err := w.Write(b); err != nil {
			return err
		}
	}
	return w.Flush()
}

func readDocMsg(r io.Reader, v any) ([]byte, error) {
	var n [16]byte
	if _, err := io.ReadFull(r, n[:]); err != nil {
		return nil, err
	}
	jn, bn := binary.LittleEndian.Uint64(n[:]), binary.LittleEndian.Uint64(n[8:])
	if jn > docMaxHeader || bn > docMaxPayload {
		return nil, errors.New("a message larger than any")
	}
	j := make([]byte, jn)
	if _, err := io.ReadFull(r, j); err != nil {
		return nil, err
	}
	var blob []byte
	if bn > 0 {
		blob = make([]byte, bn)
		if _, err := io.ReadFull(r, blob); err != nil {
			return nil, err
		}
	}
	return blob, json.Unmarshal(j, v)
}

// --- the backend's side ----------------------------------------------------------------

// docProc is a process with a document. One question at a time.
type docProc struct {
	cmd    *exec.Cmd
	in     *bufio.Writer
	inPipe io.Closer
	out    *bufio.Reader
	said   *headTail // what it wrote to stderr: why it ended
	ended  chan struct{}
	end    sync.Once
}

// docProcs: how many at once, but for the workbooks people are looking at.
var docProcs = make(chan struct{}, 3)

// startDoc starts a process and gives it the document.
func startDoc(ctx context.Context, f docFile) (*docProc, error) {
	self := "/proc/self/exe" // (the program that runs, whatever has become of its file)
	if _, err := os.Stat(self); err != nil {
		if self, err = os.Executable(); err != nil {
			return nil, err
		}
	}
	p := &docProc{said: &headTail{max: 4 << 10}, ended: make(chan struct{})}
	// exec-ok: this very program, in the tile's sandbox it runs in, which then reads one document and nothing else
	p.cmd = &exec.Cmd{Path: self, Args: []string{"agent-document"}, Dir: "/", Stderr: p.said, SysProcAttr: mcpStdioSysProcAttr(), WaitDelay: time.Second,
		Env: []string{docProcEnv + "=1", "GOMAXPROCS=2", "GOTRACEBACK=none", "TZ=UTC"}}
	in, err := p.cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := p.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := mcpStdioStart(p.cmd); err != nil {
		return nil, fmt.Errorf("a document's reader can't start: %w", err)
	}
	p.in, p.inPipe, p.out = bufio.NewWriterSize(in, 1<<16), in, bufio.NewReaderSize(out, 1<<16)
	if err := p.within(ctx, func() error { return writeDocMsg(p.in, f, f.data) }); err != nil {
		return nil, err
	}
	return p, nil
}

// within runs f, which waits on the process, until ctx is done: the process
// is ended then, and f with it.
func (p *docProc) within(ctx context.Context, f func() error) error {
	stop := context.AfterFunc(ctx, p.close)
	err := f()
	if !stop() || ctx.Err() != nil {
		p.close()
		return ctx.Err()
	}
	if err != nil {
		p.close()
		return p.why(err)
	}
	return nil
}

// why says what became of a process that gave no answer.
func (p *docProc) why(err error) error {
	<-p.ended
	said := strings.TrimSpace(p.said.out().Head)
	first, _, _ := strings.Cut(said, "\n")
	log.Printf("agent: a document's reader ended without an answer (%v; %v): %s", p.cmd.ProcessState, err, clip(first, 300))
	return errDocStopped
}

// close ends the process; it may be called more than once, and beside ask.
func (p *docProc) close() {
	p.end.Do(func() {
		_ = p.cmd.Process.Kill()
		go func() {
			_ = p.cmd.Wait()
			p.inPipe.Close()
			if said := p.said.out().Head; strings.HasPrefix(said, docNotSealed) {
				docUnsealed.Do(func() {
					log.Printf("agent: documents are read by a process that isn't locked down: %s", clip(said, 300))
				})
			}
			close(p.ended)
		}()
	})
}

// ask puts a question to the process: the answer's value goes to out, parts
// said before it to part (nil: there are none), and a file it made is
// returned. An error is the document's (docError) or ctx's; after one of
// ctx's, or errDocStopped, the process is gone.
func (p *docProc) ask(ctx context.Context, op string, args any, blob []byte, out any, part func(json.RawMessage)) (file []byte, err error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	var a docAnswer
	err = p.within(ctx, func() error {
		if err := writeDocMsg(p.in, docQuestion{Op: op, Args: raw}, blob); err != nil {
			return err
		}
		for {
			a = docAnswer{}
			if file, err = readDocMsg(p.out, &a); err != nil || !a.More {
				return err
			}
			if part != nil {
				part(a.Out)
			}
		}
	})
	if err != nil {
		return nil, err
	}
	if a.Error != "" {
		return nil, &docError{a.Error, a.Code}
	}
	if r, ok := out.(*json.RawMessage); ok {
		*r = a.Out
		return file, nil
	}
	return file, json.Unmarshal(a.Out, out)
}

// docOnce asks one thing about a document in a process that ends with the
// answer.
func docOnce(ctx context.Context, f docFile, op string, args any, blob []byte, out any) ([]byte, error) {
	select {
	case docProcs <- struct{}{}:
		defer func() { <-docProcs }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	p, err := startDoc(ctx, f)
	if err != nil {
		return nil, err
	}
	defer p.close()
	return p.ask(ctx, op, args, blob, out, nil)
}
