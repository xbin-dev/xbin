package term

// agentstart.go — an agent session whose process was gone before it
// answered says why. The driver only sees its pipe close ("initialize: io:
// read/write on closed pipe"), which tells a person nothing; xbind knows
// more by the time the session's process was waited for: how it ended (an
// exit status, a signal), what it wrote last to the session's log (the
// host's and the agent's stderr, masked as every line of that log is:
// agentState.logf), and whether the kernel ended a process of it at its
// memory limit (noteOOM, D306). The start's error carries that, the
// driver's own error kept at its end (errors.Is still finds it). The log
// itself goes with the session a moment later, so this is the one place a
// person — or their workspace agent — reads it.

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"

	"golang.org/x/sys/unix"
)

// agentExit is how an agent session's process ended, for a start that
// failed (startFailed).
type agentExit struct {
	done    chan struct{} // closed once the process was waited for (waited)
	drained chan struct{} // closed once its stderr reached its end (watch)
	err     error         // the wait's answer; read after done
	oom     atomic.Int64  // OOM kills its leaf saw (noteOOM)
	once    sync.Once
	dOnce   sync.Once
}

func newAgentExit() *agentExit {
	return &agentExit{done: make(chan struct{}), drained: make(chan struct{})}
}

// exitWait bounds how long a failed start waits for the process's end and
// its last output (a var: tests shorten it).
var exitWait = 5 * time.Second

// tailBytes bounds what a start's error quotes of the session's log.
const tailBytes = 400

// watch is the session's stderr as the driver reads it: drained closes at
// its end — EOF, or the pipe closed by the wait.
func (x *agentExit) watch(r io.Reader) io.Reader { return &drainWatch{r: r, x: x} }

type drainWatch struct {
	r io.Reader
	x *agentExit
}

func (w *drainWatch) Read(p []byte) (int, error) {
	n, err := w.r.Read(p)
	if err != nil {
		w.x.dOnce.Do(func() { close(w.x.drained) })
	}
	return n, err
}

// waited records the session's process's end; then, for a session whose
// start is still being judged, waits (bounded) until the start's error is
// set, so that the session's end (st.done) never overtakes it: a prompt
// waiting on both reads why it did not start, not only that it ended.
func (s *Session) waited(err error) error {
	st := s.agent
	st.exit.once.Do(func() { st.exit.err = err; close(st.exit.done) })
	select {
	case <-st.ready:
	case <-time.After(2 * exitWait):
	}
	return err
}

// processGone reports a start error that says the session's process went
// away: its pipe closed under the handshake, or the first frame found no
// reader.
func processGone(err error) bool {
	return errors.Is(err, io.ErrClosedPipe) || errors.Is(err, syscall.EPIPE) || errors.Is(err, os.ErrClosed)
}

// startFailed is the driver's start error as the person reads it: where
// the process was gone, how it ended, the last it wrote and an OOM kill —
// the driver's error kept at the end. Any other error (a refusal, a
// handshake that timed out with the process alive) is returned as it is.
func (s *Session) startFailed(err error) error {
	st := s.agent
	if err == nil || st.exit == nil || !processGone(err) {
		return err
	}
	t := time.NewTimer(exitWait)
	defer t.Stop()
	select {
	case <-st.exit.done:
	case <-t.C:
		return err
	}
	select {
	case <-st.exit.drained:
	case <-t.C:
	}
	msg := "the coding agent's process " + exitWords(st.exit.err) + " before it answered xbin"
	if st.exit.oom.Load() > 0 {
		msg += " — the kernel stopped a process of it for using more memory than the session is allowed (XBIN_LIMIT_MEM on the host)"
	}
	if tail := st.logTail(tailBytes); tail != "" {
		msg += "; the last it wrote: " + tail
	}
	return &startError{msg: msg, err: err}
}

// startError is a start's error in xbind's words, the driver's under it.
type startError struct {
	msg string
	err error
}

func (e *startError) Error() string { return e.msg + " (" + e.err.Error() + ")" }
func (e *startError) Unwrap() error { return e.err }

// exitWords says how a process ended, from its wait.
func exitWords(err error) string {
	var ee *exec.ExitError
	switch {
	case err == nil:
		return "exited (status 0)"
	case errors.As(err, &ee):
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return "was killed by " + unix.SignalName(ws.Signal())
		}
		if ee.ExitCode() == 127 {
			return "exited with status 127 (its sandbox could not start it, or a command was not found)"
		}
		return "exited with status " + strconv.Itoa(ee.ExitCode())
	}
	return "ended (" + err.Error() + ")"
}

// logTail is the end of the session's text log, about n bytes of whole
// lines joined with " | ", without the host's notes on keeping OpenCode
// from installing packages (they precede any start, and are no reason it
// failed). The log's lines were masked as they were written (logf).
func (st *agentState) logTail(n int) string {
	st.mu.Lock()
	text := string(st.text)
	st.mu.Unlock()
	lines := strings.Split(text, "\n")
	var keep []string
	size := 0
	for i := len(lines) - 1; i >= 0 && size < n; i-- {
		l := plainLine(lines[i])
		if l == "" || strings.HasPrefix(l, "[agent-host] opencode: ") {
			continue
		}
		if size+len(l) > n {
			if size > 0 {
				break
			}
			l = "…" + strings.ToValidUTF8(l[len(l)-n:], "")
		}
		keep = append([]string{l}, keep...)
		size += len(l) + 3
	}
	return strings.Join(keep, " | ")
}

// plainLine is a line of the session's log as a sentence of xbind's may
// quote it: one run of spaces between its words, and nothing a reader
// can't see — terminal escapes, other control characters, and the
// invisible format characters (bidi marks, zero-width joiners) that would
// hide or reorder what is read. The line is the process's own words, and a
// person, their workspace agent's model and xbind's chrome all read the
// error it ends up in.
func plainLine(s string) string {
	s = ansiSeq.ReplaceAllString(s, "")
	s = strings.Join(strings.Fields(s), " ")
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
}

// ansiSeq is a terminal's CSI or OSC sequence.
var ansiSeq = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]|\x1b\\][^\x07\x1b]*(?:\x07|\x1b\\\\)?")
