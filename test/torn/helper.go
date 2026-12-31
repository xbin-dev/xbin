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
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

//go:embed sqlserve.py
var sqlservePy string

// helpers says which SQLite does the work: "go", or a python3 with the C library.
type helperKind string

type helper struct {
	cmd  *exec.Cmd
	in   io.WriteCloser
	out  *bufio.Reader
	errs *tail
	dead error
	said string     // when it was stuck: what it was doing
	prog func() int // the process that serves its files, 0: none
	late func()     // ends that, when an answer takes too long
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

// serves tells the helper who serves the files that it works on, at the time.
func (h *helper) serves(by func() *mounted) {
	h.prog = func() int {
		if m := by(); m != nil {
			return m.cmd.Process.Pid
		}
		return 0
	}
	h.late = func() {
		if m := by(); m != nil {
			m.dump()
		}
	}
}

// tail keeps the end of what is written to it.
type tail struct{ b []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > 64<<10 {
		t.b = append([]byte{}, t.b[len(t.b)-32<<10:]...)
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
	done, over := make(chan bool), make(chan bool, 1)
	began := time.Now()
	late := time.AfterFunc(patience, func() { over <- h.isStuck(done, began) })
	_, err = h.in.Write(append(b, '\n'))
	var line []byte
	if err == nil {
		line, err = h.out.ReadBytes('\n')
	}
	close(done)
	if !late.Stop() && <-over {
		h.in.Close()
		h.cmd.Wait()
		h.dead = fmt.Errorf("%w to %q", errStuck, rq.Do+" "+rq.Path+rq.SQL)
		h.said += string(h.errs.b)
		return reply{}, h.dead
	}
	if err != nil {
		h.in.Close()
		h.dead = fmt.Errorf("%w: %v (%s)", errDied, h.cmd.Wait(), firstLine(h.errs.b))
		return reply{}, h.dead
	}
	var rp reply
	return rp, json.Unmarshal(line, &rp)
}

// isStuck is asked when there was no answer in all the time there is. If there
// is one a little later (done), the machine was slow and nothing hangs.
// Otherwise it writes down who waits for what, and ends the helper and the
// program under it.
func (h *helper) isStuck(done chan bool, began time.Time) bool {
	who := h.who()
	select {
	case <-done:
		return false
	case <-time.After(patience / 6):
	}
	h.said = fmt.Sprintf("asked at %s; at %s:\n%sat %s:\n%s", began.Format(clock), time.Now().Add(-patience/6).Format(clock), who, time.Now().Format(clock), h.who())
	if h.late != nil {
		h.late()
	}
	h.cmd.Process.Signal(syscall.SIGQUIT)
	select {
	case <-done:
	case <-time.After(patience / 6):
		h.cmd.Process.Kill()
	}
	return true
}

const clock = "15:04:05.000"

// who is what the helper and the program under it wait for.
func (h *helper) who() string {
	s := threads(h.cmd.Process.Pid)
	if h.prog != nil {
		if pid := h.prog(); pid > 0 {
			s += threads(pid)
		}
	}
	return s
}

// threads says what each thread of a process waits for in the kernel, as far
// as that can be seen here.
func threads(pid int) string {
	var out strings.Builder
	fmt.Fprintf(&out, "threads of process %d (state, waits in, system call and its arguments):\n", pid)
	ts, _ := filepath.Glob(fmt.Sprintf("/proc/%d/task/*", pid))
	for _, t := range ts {
		get := func(name string) string {
			b, _ := os.ReadFile(filepath.Join(t, name))
			return strings.TrimSpace(string(b))
		}
		_, state, _ := strings.Cut(get("stat"), ") ")
		fmt.Fprintf(&out, "  %s %.1s %s %s\n", filepath.Base(t), state, get("wchan"), get("syscall"))
	}
	return out.String()
}

// must is ask for what can't go wrong.
func (h *helper) must(rq request) (reply, error) {
	rp, err := h.ask(rq)
	if err == nil && rp.Err != "" {
		err = fmt.Errorf("%s %s%s: %s", rq.Do, rq.Path, rq.SQL, rp.Err)
	}
	return rp, err
}

// kill ends the helper in the middle of whatever it does.
func (h *helper) kill() {
	h.cmd.Process.Kill()
	h.stop()
}

func (h *helper) stop() {
	if h.dead == nil {
		h.in.Close()
		h.cmd.Wait()
		h.dead = errDied
	}
}
