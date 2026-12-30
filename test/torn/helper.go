package main

// A helper is a process that uses SQLite and files for us (sqlserve.go). It is
// not us: an unreadable page of a mapped file ends the process that touches it,
// and that is an answer like any other.

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"
)

//go:embed sqlserve.py
var sqlservePy string

// helpers says which SQLite does the work: "go", or a python3 with the C library.
type helperKind string

type helper struct {
	cmd   *exec.Cmd
	in    io.WriteCloser
	out   *bufio.Reader
	errs  *tail
	dead  error
	timer *time.Timer
}

// errDied: the helper ended in the middle of its work.
var errDied = errors.New("the process that used the database ended")

func startHelper(kind helperKind) (*helper, error) {
	var cmd *exec.Cmd
	switch kind {
	case "go":
		cmd = exec.Command("/proc/self/exe", serveArg)
	case "python":
		cmd = exec.Command("python3", "-I", "-c", sqlservePy)
	default:
		return nil, fmt.Errorf("no helper called %q", kind)
	}
	cmd.Env = append(os.Environ(), "GOMAXPROCS=1", "GODEBUG=asyncpreemptoff=1")
	h := &helper{cmd: cmd, errs: &tail{}}
	cmd.Stderr = h.errs
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	h.in, h.out = in, bufio.NewReaderSize(out, 1<<20)
	return h, nil
}

// tail keeps the end of what is written to it.
type tail struct{ b []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > 8192 {
		t.b = append([]byte{}, t.b[len(t.b)-4096:]...)
	}
	return len(p), nil
}

// ask has one thing done. The error is about the helper; what SQLite or the
// kernel said is in the reply.
func (h *helper) ask(rq request) (reply, error) {
	if h.dead != nil {
		return reply{}, h.dead
	}
	b, err := json.Marshal(rq)
	if err != nil {
		return reply{}, err
	}
	late := time.AfterFunc(patience, func() { h.cmd.Process.Kill() })
	defer late.Stop()
	_, err = h.in.Write(append(b, '\n'))
	var line []byte
	if err == nil {
		line, err = h.out.ReadBytes('\n')
	}
	if err != nil {
		h.in.Close()
		h.dead = fmt.Errorf("%w: %v (%s)", errDied, h.cmd.Wait(), firstLine(h.errs.b))
		return reply{}, h.dead
	}
	var rp reply
	return rp, json.Unmarshal(line, &rp)
}

// must is ask for what can't go wrong.
func (h *helper) must(rq request) (reply, error) {
	rp, err := h.ask(rq)
	if err == nil && rp.Err != "" {
		err = fmt.Errorf("%s %s%s: %s", rq.Do, rq.Path, rq.SQL, rp.Err)
	}
	return rp, err
}

func (h *helper) stop() {
	if h.dead == nil {
		h.in.Close()
		h.cmd.Wait()
		h.dead = errDied
	}
}
