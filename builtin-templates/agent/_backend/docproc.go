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
// makes no connection, starts no program, signals nobody, maps nothing
// executable) and takes limits: as much memory as its document may need, and
// docProcCPU of processor time. (What the memory's limit doesn't count, page
// tables for one, the tile's own does, and the kernel ends a reader before
// this process then.) It ends with its document, when it is asked to, or when
// it takes too long: what goes wrong in it is one document that isn't shown.
// It starts in about 15 ms.
//
// Nothing it says is taken on its word: how long its answer is, what status
// a route is to answer with.
//
//	docOnce(ctx, doc, op, args, out)   one question about one document
//	startDoc(ctx, doc) → *docProc      …or several: ask, close (a workbook
//	                                   somebody scrolls: sheet_http.go)
//	docOps                             what can be asked
//	docRoom                            the memory all of them have together
package main

import (
	"bufio"
	"bytes"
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
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	docProcEnv    = "AGENT_DOC_PROC" // set: this process reads one document and nothing else. The memory it may take, and "open" where it has no filter: "402653184", "402653184 open"
	docProcCPU    = 120              // seconds, of all its answers together
	docProcStack  = 128 << 20        // of one goroutine: past it the process ends (Go's own limit is a gigabyte)
	docProcThread = 200              // past it the process ends (Go's own limit is 10,000, and all of a tile may have 512)
	docMaxHeader  = 32 << 20         // of a question or an answer
	docMaxPayload = maxBinaryFileBytes + 1<<20
	docNotSealed  = "not sealed: " // how it says that it couldn't give something up

	// docRoomSize is what the readers may take together: half of what a tile
	// has by default (2 GiB). The tile isn't told its limit, and has other
	// things to hold.
	docRoomSize = 1 << 30
)

// docFile is a document to be read: its bytes, and what says what it is.
type docFile struct {
	Name string `json:"name"`
	Mime string `json:"mime,omitempty"`
	data []byte
	load func(context.Context) ([]byte, error) // …or where they come from, once there is room to read them
	mem  int                                   // what its reader may take (0: by its size, docMem)
}

// asDoc is a session file as a document.
func (ag *Agent) asDoc(f *ReplFile) docFile {
	return docFile{Name: f.Path, Mime: f.Mime, mem: docMem(f.Bytes), load: func(ctx context.Context) ([]byte, error) { return ag.fileBytes(ctx, f) }}
}

// docMem is what the reader of a document may take: a small file that wants
// a gigabyte is one that was made to.
func docMem(size int) int { return min(docRoomSize, 384<<20+32*size) }

// docError is what a reader says about a document, with the status a route
// answers it with.
type docError struct {
	Msg  string
	Code int
}

func (e *docError) Error() string { return e.Msg }

var (
	// What became of a process that ended without an answer.
	errDocMemory = &docError{"too large to be read here", http.StatusUnprocessableEntity}
	errDocSlow   = &docError{"it takes too long to read", http.StatusUnprocessableEntity}
	errDocFailed = &docError{"it can't be read: its reader failed", http.StatusUnprocessableEntity}

	errDocBroken = &docError{"damaged: it can't be read", http.StatusUnprocessableEntity} // (its reader panicked over it)
	errDocBusy   = &docError{"other documents are being read: try again", http.StatusServiceUnavailable}
)

func docEnded(err error) bool {
	return errors.Is(err, errDocMemory) || errors.Is(err, errDocSlow) || errors.Is(err, errDocFailed)
}

type docQuestion struct {
	Op    string          `json:"op"`
	Args  json.RawMessage `json:"args,omitempty"`
	Until time.Time       `json:"until,omitzero"` // when the one who asks has gone: this process with them
}

type docAnswer struct {
	Error string          `json:"error,omitempty"`
	Code  int             `json:"code,omitempty"`
	Out   json.RawMessage `json:"out,omitempty"`
}

// docHand is the document in the hands of the process that reads it.
type docHand struct {
	docFile
	book *viewBook // a workbook opened to be looked at
}

// docOp answers one question before ctx ends: with a value that JSON carries
// and, where it makes a file or a page, that one's bytes.
type docOp func(ctx context.Context, d *docHand, args json.RawMessage) (any, []byte, error)

var (
	docOps   map[string]docOp
	docProbe docOp // a test's question (docproc_linux_test.go)

	docProcHere bool          // this is the process that reads
	docSeal     = sealDocProc // (a test's too: the race detector needs more memory than any limit here)
)

func init() {
	docOps = map[string]docOp{
		"text":       docOpText,
		"sheetWrite": docOpSheetWrite,
		"sheet":      docOpSheet,
		"drawn":      docOpDrawn,
		"picture":    docOpPicture,
		"try":        docOpTry,
		"probe":      docProbe,
	}
}

// docProcStart ends here in a process that was started to read a document.
// (Who calls it, and when: zz_docproc_start.go.)
func docProcStart() {
	n, how, _ := strings.Cut(os.Getenv(docProcEnv), " ")
	if mem, _ := strconv.Atoi(n); mem > 0 {
		docProcMain(mem, how != "open")
		os.Exit(0)
	}
}

// --- the process that reads ---------------------------------------------------------

func docProcMain(mem int, filter bool) {
	docProcHere = true
	log.SetFlags(0) // (what it says goes to the backend's log: heard)
	debug.SetMaxStack(docProcStack)
	debug.SetMaxThreads(docProcThread)
	debug.SetMemoryLimit(int64(mem) * 7 / 10)
	_, _ = time.Now().Zone() // (the zone's file is read now or never)
	in, out := bufio.NewReaderSize(os.Stdin, 1<<20), bufio.NewWriterSize(os.Stdout, 1<<16)
	if why := docSeal(uint64(mem), filter); why != "" {
		fmt.Fprintln(os.Stderr, docNotSealed+why)
	}
	d := &docHand{}
	var err error
	if d.data, err = readDocMsg(in, &d.docFile); err != nil {
		os.Exit(3)
	}
	for {
		var q docQuestion
		if _, err := readDocMsg(in, &q); err != nil {
			return // nobody asks any more
		}
		a, file := d.answer(q)
		if writeDocMsg(out, a, file) != nil {
			return
		}
	}
}

func (d *docHand) answer(q docQuestion) (a docAnswer, file []byte) {
	refuse := func(e *docError) docAnswer { return docAnswer{Error: e.Msg, Code: e.Code} }
	defer func() {
		if why := recover(); why != nil {
			logf("a document broke its reader (%s): %v", q.Op, why)
			a, file = refuse(errDocBroken), nil
		}
	}()
	op := docOps[q.Op]
	if op == nil {
		return docAnswer{Error: "no such question", Code: http.StatusInternalServerError}, nil
	}
	ctx := context.Background()
	if !q.Until.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, q.Until)
		defer cancel()
	}
	v, file, err := op(ctx, d, q.Args)
	if e := (*docError)(nil); err != nil {
		switch {
		case ctx.Err() != nil:
			return refuse(errDocSlow), nil
		case errors.As(err, &e):
			return refuse(e), nil
		}
		return refuse(&docError{err.Error(), http.StatusUnprocessableEntity}), nil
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
	j, err := readPart(r, int(jn))
	if err != nil {
		return nil, err
	}
	blob, err := readPart(r, int(bn))
	if err != nil {
		return nil, err
	}
	return blob, json.Unmarshal(j, v)
}

// readPart reads n bytes, and takes memory for them as they come.
func readPart(r io.Reader, n int) ([]byte, error) {
	if n == 0 {
		return nil, nil
	}
	var b bytes.Buffer
	b.Grow(min(n, 1<<20))
	if _, err := io.CopyN(&b, r, int64(n)); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// --- the memory they have together -----------------------------------------------------

// docRoomT is a number of bytes to hand out: whoever wants some waits, in
// the order they came, until there is as much.
type docRoomT struct {
	mu    sync.Mutex
	size  int
	taken int
	line  []*docRoomWant
}

type docRoomWant struct {
	n  int
	ok chan struct{}
}

var docRoom = &docRoomT{size: docRoomSize}

// take waits for n bytes of room, no longer than ctx. Where it has to wait,
// short is called: it lets go of what is there and isn't used.
func (r *docRoomT) take(ctx context.Context, n int, short func()) error {
	w := &docRoomWant{min(n, r.size), make(chan struct{})}
	r.mu.Lock()
	r.line = append(r.line, w)
	r.nextLocked()
	r.mu.Unlock()
	select {
	case <-w.ok:
		return nil
	default:
		short()
	}
	select {
	case <-w.ok:
		return nil
	case <-ctx.Done():
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := slices.Index(r.line, w); i >= 0 {
		r.line = slices.Delete(r.line, i, i+1)
	} else {
		r.taken -= w.n // (it came as this gave up)
	}
	r.nextLocked()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errDocBusy
	}
	return ctx.Err()
}

func (r *docRoomT) give(n int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.taken -= min(n, r.size)
	r.nextLocked()
}

func (r *docRoomT) nextLocked() {
	for len(r.line) > 0 && r.taken+r.line[0].n <= r.size {
		r.taken += r.line[0].n
		close(r.line[0].ok)
		r.line = r.line[1:]
	}
}

// short: somebody waits for room.
func (r *docRoomT) short() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.line) > 0
}

// --- the backend's side ----------------------------------------------------------------

// docProc is a process with a document. One question at a time.
type docProc struct {
	cmd   *exec.Cmd
	mem   int // what it may take
	in    *bufio.Writer
	inW   *os.File
	out   *bufio.Reader
	outR  *os.File
	said  *headTail     // what it wrote to stderr: why it ended
	ended chan struct{} // closed once it is gone
	stop  sync.Once
}

var (
	docUnsealed sync.Once // (that a reader isn't locked down is said once)

	// docCommand starts a reader: the program that runs, whatever has become
	// of its file.
	docCommand = func() []string {
		if _, err := os.Stat("/proc/self/exe"); err == nil {
			return []string{"/proc/self/exe"}
		}
		self, _ := os.Executable()
		return []string{self}
	}
)

// startDoc starts a process and gives it the document. Its memory is the
// caller's to take from docRoom, and the process the caller's to close.
func startDoc(ctx context.Context, f docFile) (*docProc, error) {
	open, err := docFit.isOpen(ctx)
	if err != nil {
		return nil, err
	}
	return startReader(ctx, f, open)
}

// startReader is startDoc; open: without the filter (docproc_fit.go).
func startReader(ctx context.Context, f docFile, open bool) (*docProc, error) {
	if f.load != nil {
		var err error
		if f.data, err = f.load(ctx); err != nil {
			return nil, err
		}
	}
	p := &docProc{mem: f.mem, said: &headTail{max: 4 << 10}, ended: make(chan struct{})}
	if p.mem == 0 {
		p.mem = docMem(len(f.data))
	}
	env := []string{docProcEnv + "=" + strconv.Itoa(p.mem), "GOMAXPROCS=2", "GOTRACEBACK=none"}
	if open {
		env[0] += " open"
	}
	if tz, ok := os.LookupEnv("TZ"); ok {
		env = append(env, "TZ="+tz)
	}
	inR, inW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		inR.Close()
		inW.Close()
		return nil, err
	}
	// exec-ok: this very program, in the tile's sandbox it runs in, which then reads one document and nothing else
	argv := docCommand()
	p.cmd = &exec.Cmd{Path: argv[0], Args: append([]string{"agent-document"}, argv[1:]...), Dir: "/", Env: env, Stdin: inR, Stdout: outW, Stderr: p.said,
		SysProcAttr: mcpStdioSysProcAttr(), WaitDelay: time.Second}
	err = mcpStdioStart(p.cmd)
	inR.Close()
	outW.Close()
	if err != nil {
		inW.Close()
		outR.Close()
		return nil, fmt.Errorf("a document's reader can't start: %w", err)
	}
	p.in, p.inW, p.out, p.outR = bufio.NewWriterSize(inW, 1<<16), inW, bufio.NewReaderSize(outR, 1<<16), outR
	go func() { // (waited for from the start: one that ends by itself leaves nothing behind)
		_ = p.cmd.Wait()
		p.heard()
		close(p.ended)
	}()
	if err := p.within(ctx, func() error { return writeDocMsg(p.in, f, f.data) }); err != nil {
		return nil, err
	}
	return p, nil
}

// close ends the process and returns once it is gone; it may be called more
// than once, and beside ask.
func (p *docProc) close() {
	p.stop.Do(func() {
		_ = p.cmd.Process.Kill()
		<-p.ended
		p.inW.Close()
		p.outR.Close()
	})
}

// heard logs what the process wrote to its stderr.
func (p *docProc) heard() {
	said := p.said.out().Head
	if rest, ok := strings.CutPrefix(said, docNotSealed); ok {
		rest, said, _ = strings.Cut(rest, "\n")
		docUnsealed.Do(func() { logf("documents are read by a process that isn't locked down: %s", clip(rest, 300)) })
	}
	if said = strings.TrimSpace(said); said != "" {
		logf("a document's reader said: %s", clip(said, 300))
	}
}

// within runs f, which waits on the process, until ctx is done: the process
// is ended then, and f with it.
func (p *docProc) within(ctx context.Context, f func() error) error {
	stop := context.AfterFunc(ctx, p.close)
	err := f()
	if !stop() || ctx.Err() != nil {
		p.close()
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return errDocSlow
		}
		return ctx.Err()
	}
	if err == nil {
		return nil
	}
	select { // (it says why by how it ended; one that writes nonsense hasn't)
	case <-p.ended:
	case <-time.After(time.Second):
	}
	why := p.why(err)
	p.close()
	return why
}

// why says what became of a process that gave no answer.
func (p *docProc) why(err error) error {
	said, out := p.said.out().Head, errDocFailed
	select {
	case <-p.ended:
		st := p.cmd.ProcessState
		ws, _ := st.Sys().(syscall.WaitStatus)
		switch {
		case st.UserTime()+st.SystemTime() >= (docProcCPU-1)*time.Second:
			out = errDocSlow
		case ws.Signaled() && ws.Signal() == syscall.SIGKILL, // nobody here did: the kernel, for want of memory
			slices.ContainsFunc([]string{"out of memory", "cannot allocate memory", "stack exceeds", "pthread_create failed"}, func(w string) bool { return strings.Contains(said, w) }):
			out = errDocMemory
		}
		logf("a document's reader ended without an answer (%v; %v)", st, err)
	default:
		logf("a document's reader answered nonsense (%v)", err)
	}
	return out
}

// ask puts a question to the process: the answer's value goes to out, and a
// file it made is returned. An error is a docError, or ctx's where the asker
// left; after that, or one of docEnded's, the process is gone.
func (p *docProc) ask(ctx context.Context, op string, args, out any) (file []byte, err error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	q := docQuestion{Op: op, Args: raw}
	q.Until, _ = ctx.Deadline()
	var a docAnswer
	if err = p.within(ctx, func() error {
		if err := writeDocMsg(p.in, q, nil); err != nil {
			return err
		}
		file, err = readDocMsg(p.out, &a)
		return err
	}); err != nil {
		return nil, err
	}
	if a.Error != "" {
		if a.Code < 400 || a.Code > 599 {
			a.Code = http.StatusUnprocessableEntity
		}
		return nil, &docError{a.Error, a.Code}
	}
	return file, json.Unmarshal(a.Out, out)
}

// takes is what the process takes of the machine's memory now (0: not known).
func (p *docProc) takes() int {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(p.cmd.Process.Pid) + "/statm")
	if err != nil {
		return 0
	}
	if f := strings.Fields(string(b)); len(f) > 2 {
		all, _ := strconv.Atoi(f[1])
		shared, _ := strconv.Atoi(f[2]) // (the program itself, which every process of it shares)
		return max(0, all-shared) * os.Getpagesize()
	}
	return 0
}

// docOnce asks one thing about a document, in a process that ends with the
// answer.
func docOnce(ctx context.Context, f docFile, op string, args, out any) ([]byte, error) {
	if f.mem == 0 {
		f.mem = docMem(len(f.data))
	}
	if err := docRoom.take(ctx, f.mem, func() { books.tidy("") }); err != nil {
		return nil, err
	}
	defer docRoom.give(f.mem)
	p, err := startDoc(ctx, f)
	if err != nil {
		return nil, err
	}
	defer p.close()
	return p.ask(ctx, op, args, out)
}
