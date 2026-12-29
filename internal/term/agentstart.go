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
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/agent"
)

// agentExit is how an agent session's process ended, for a start that
// failed (startFailed), and the session's stderr, which xbind reads from
// the process's start (readStderr).
type agentExit struct {
	done    chan struct{} // closed once the process was waited for (waited)
	drained chan struct{} // closed once its stderr was read to its end (readStderr)
	err     error         // the wait's answer; read after done
	oom     atomic.Int64  // OOM kills its leaf saw (noteOOM)
	machine atomic.Bool   // …for memory that ran out above it
	once    sync.Once
	stderr  *os.File      // the read end of the process's stderr (readStderr)
	wait    time.Duration // exitWait when the session was made
}

func newAgentExit(stderr *os.File) *agentExit {
	return &agentExit{done: make(chan struct{}), drained: make(chan struct{}), stderr: stderr, wait: exitWait}
}

// exitWait bounds two waits that end at once on every path xbind knows of,
// so that a broken premise costs seconds, not a session that never goes: a
// failed start's wait for its process to be waited for (startFailed: an
// error that says the process went away while it still ran) and a
// session's wait for its start to be judged (waited). Neither a session's
// end nor its stderr's last line waits on it: the stderr ends with the
// wait for the process (readStderr). A var: tests set it to an hour, to
// show that.
var exitWait = 5 * time.Second

// tailBytes bounds what a start's error quotes of the session's log: the
// first line the coding agent wrote and its last lines together (logTail).
// 600, not the 400 of the tail alone: a CLI's first line names the error
// and often the file it is about — a home's path is a hundred bytes or so
// of it — and the tail still needs room for the lines that end it (a real
// run, 2026-12-14: OpenCode's "Error: Config file at …/opencode.json is not
// valid JSON(C):" fell off the front of a 400-byte tail, and the person
// was told a JSONC dump without the file it came from).
const tailBytes = 600

// readStderr reads the session's stderr into its text log, a line at a
// time, blank lines left out (as the ACP client's own reader does, sdk/acp
// drainStderr), for as long as the session's process runs. It is xbind's
// from the process's start, not the driver's from its spawn: a process
// gone before the driver's first frame reached it (the frame's write
// fails, the driver never starts) still says what it wrote, and a failed
// start never waits for a reader that does not exist — it once waited out
// exitWait for one, then quoted nothing. It reads to the pipe's end (every
// process holding it gone) or, once the process was waited for (reaped),
// to what the pipe holds then: all the process wrote is in it, and a
// process that left the session holding it open (one the kill did not
// reach) is not waited for. drained closes after its last line, the pipe
// closed before it.
func (x *agentExit) readStderr(log func(string)) {
	f := x.stderr
	defer close(x.drained)
	defer f.Close()
	var line []byte
	put := func(b []byte) {
		for _, c := range b {
			if c != '\n' {
				line = append(line, c)
				if len(line) >= stderrLineMax { // an endless line: logged in pieces, never held whole
					log(string(line))
					line = line[:0]
				}
				continue
			}
			if s := strings.TrimRight(string(line), "\r"); s != "" {
				log(s)
			}
			line = line[:0]
		}
	}
	if atStderrRead != nil {
		atStderrRead(x)
	}
	buf := make([]byte, 4096)
	for {
		n, err := f.Read(buf)
		put(buf[:n])
		if errors.Is(err, os.ErrDeadlineExceeded) { // reaped
			readHeld(f, buf, put)
			break
		}
		if err != nil {
			break
		}
	}
	if s := strings.TrimRight(string(line), "\r"); s != "" {
		log(s)
	}
}

// stderrLineMax bounds a line of a session's stderr as xbind holds it: the
// process is the sandbox's, and one that writes without ever ending a line
// must not grow xbind's memory with it. A longer line is logged in pieces.
const stderrLineMax = 16 << 10

// atStderrRead (tests) is told a session's stderr reader is about to read
// its first bytes.
var atStderrRead func(*agentExit)

// readHeld hands put what the pipe holds now (TIOCINQ, Linux's FIONREAD)
// and no more: a process that escaped the session and writes on cannot keep
// it reading. The pipe is the runtime poller's (a read deadline ended the
// read before): its reads never block.
func readHeld(f *os.File, buf []byte, put func([]byte)) {
	rc, err := f.SyscallConn()
	if err != nil || f.SetReadDeadline(time.Time{}) != nil {
		return
	}
	_ = rc.Read(func(fd uintptr) bool {
		held, err := unix.IoctlGetInt(int(fd), unix.TIOCINQ)
		for err == nil && held > 0 {
			n, rerr := unix.Read(int(fd), buf[:min(held, len(buf))])
			if rerr == unix.EINTR {
				continue
			}
			if n <= 0 {
				break
			}
			put(buf[:n])
			held -= n
		}
		return true
	})
}

// reaped tells the stderr reader that the process was waited for: a read
// waiting for more ends at once (a deadline in the past), and the reader
// takes what the pipe holds and stops (readStderr). On a file with no
// deadlines (a pipe always has them on Linux) the pipe is closed instead,
// as the wait used to close it.
func (x *agentExit) reaped() {
	if err := x.stderr.SetReadDeadline(time.Unix(1, 0)); errors.Is(err, os.ErrNoDeadline) {
		_ = x.stderr.Close()
	}
}

// waited records the session's process's end — its stderr's reader takes
// what the pipe holds and stops (reaped) — then, for a session whose start
// is still being judged, waits (bounded) until the start's error is set,
// so that the session's end (st.done) never overtakes it: a prompt waiting
// on both reads why it did not start, not only that it ended.
func (s *Session) waited(err error) error {
	st := s.agent
	st.exit.once.Do(func() {
		st.exit.err = err
		st.exit.reaped()
		close(st.exit.done)
	})
	select {
	case <-st.ready:
	case <-time.After(2 * st.exit.wait):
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
// the process was gone, how it ended, what it wrote (its first line and its
// last: logTail) and an OOM kill —
// the driver's error kept at the end. Any other error (a refusal, a
// handshake that timed out with the process alive) is returned as it is.
// It waits until the process was waited for — the session's end waits for
// it as soon as the driver has stopped — and for the last line of its
// stderr, read right after (readStderr); exitWait bounds the two only
// against an error that says the process went away while it still runs.
func (s *Session) startFailed(err error) error {
	st := s.agent
	if err == nil || st.exit == nil || !processGone(err) {
		return err
	}
	t := time.NewTimer(st.exit.wait)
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
	if st.exit.oom.Load() > 0 && st.exit.machine.Load() {
		msg += " — the machine xbin runs on ran out of memory, and the kernel stopped a process of it"
	} else if st.exit.oom.Load() > 0 {
		msg += " — the kernel stopped a process of it for using more memory than the session is allowed (XBIN_LIMIT_MEM on the host)"
	}
	if tail := st.logTail(tailBytes); tail != "" {
		msg += "; what it wrote: " + tail
	}
	return &startError{msg: msg, err: err}
}

// endedAtStart is the end of a session whose coding agent was gone while its
// start was still being judged (D329): the start is judged once the process
// was waited for, and the person who opened the session reads why on its
// last status (`why`) — logged before the directory's close, so a client
// following the session gets it. Never on a session whose start was over
// (a normal end): waited is false and the caller waits as ever.
func (s *Session) endedAtStart(m *Manager) (waitErr error, waited bool) {
	st := s.agent
	if !st.starting() {
		return nil, false
	}
	waitErr = s.killWait()
	if why := st.startWhy(); why != "" {
		s.logEvent(m, agent.New(agent.EvStatus, map[string]any{"status": agent.StatusExited, "why": why}))
	}
	return waitErr, true
}

// killWaitUnless is killWait, unless the session's process was waited for
// already (endedAtStart): then that wait's answer.
func (s *Session) killWaitUnless(waited bool, err error) error {
	if waited {
		return err
	}
	return s.killWait()
}

// killWait ends the session's process — the host and the agent go with the
// session, whatever ended first — and waits for it; a failed start's words
// are set first (waited).
func (s *Session) killWait() error {
	s.kill()
	return s.waited(s.cmd.Wait())
}

// starting reports whether the session's start is still being judged: its
// driver hasn't answered yet (the start's error is set when it has).
func (st *agentState) starting() bool {
	select {
	case <-st.ready:
		return false
	default:
		return true
	}
}

// startWhy is xbind's words for a start whose coding agent was gone before it
// answered (startFailed) — how it ended and what it wrote — or "" for any
// other start, failed or not: what the session's last status carries for
// the person who opened it (`why`, D329).
func (st *agentState) startWhy() string {
	st.mu.Lock()
	err := st.startErr
	st.mu.Unlock()
	var se *startError
	if errors.As(err, &se) {
		return se.msg
	}
	return ""
}

// startError is a start's error in xbind's words, the driver's under it.
type startError struct {
	msg string
	err error
}

func (e *startError) Error() string { return e.msg + " (" + e.err.Error() + ")" }
func (e *startError) Unwrap() error { return e.err }

// saidError is an error in xbind's words alone, the cause kept under it for
// errors.Is — a failed start said once, without the driver's closed pipe.
type saidError struct {
	msg string
	err error
}

func (e *saidError) Error() string { return e.msg }
func (e *saidError) Unwrap() error { return e.err }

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

// note is a line of xbind's own in the session's text log (the connector
// offered, a sign-in kept, a home's state, a base moved): logged as any line
// is, and known as xbind's, so a start's quote of what the agent wrote never
// takes it for the agent's (a real run, D329: the connector's notice was the
// "first line" OpenCode wrote, and its own error fell out of the quote).
func (st *agentState) note(line string) {
	m := maskLLMKeys(line)
	if st.redact != nil {
		m = st.redact(m)
	}
	st.logf(line)
	st.mu.Lock()
	if st.own == nil {
		st.own = map[string]bool{}
	}
	st.own[plainLine(m)] = true
	st.mu.Unlock()
}

// logTail is what a start's error quotes of the session's text log, about
// n bytes of it joined with " | ": the first line the coding agent wrote —
// a CLI's first line usually names the error and the file it is about —
// then its last lines, with "…" where lines between were left out. A first
// line longer than half of n keeps its start; a last line that alone fills
// what is left keeps its end. Whatever fits whole is quoted whole. The
// host's notes on keeping OpenCode from installing packages, and xbind's own
// notes in the log (note), are left out (they are no reason it failed, nor
// what it wrote), and the first line
// is never one of the host's own ("[agent-host] …": a note of the host's is
// quoted only among the last lines). Every line is plainLine's; the log's
// lines were masked as they were written (logf).
func (st *agentState) logTail(n int) string {
	st.mu.Lock()
	text, own := string(st.text), st.own
	st.mu.Unlock()
	var lines []string
	for _, l := range strings.Split(text, "\n") {
		if l = plainLine(l); l != "" && !strings.HasPrefix(l, "[agent-host] opencode: ") && !own[l] {
			lines = append(lines, l)
		}
	}
	const sep = " | "
	if whole := strings.Join(lines, sep); len(whole) <= n {
		return whole
	}
	first := slices.IndexFunc(lines, func(l string) bool { return !strings.HasPrefix(l, "[agent-host] ") })
	var head string
	if first >= 0 && first < len(lines)-1 { // (the last line alone is the tail's)
		head = lines[first]
		if len(head) > n/2 {
			head = strings.ToValidUTF8(head[:n/2], "") + "…"
		}
	} else {
		first = -1
	}
	room := n - len(head)
	if head != "" {
		room -= len(sep + "…" + sep)
	}
	var tail []string
	size := 0
	for i := len(lines) - 1; i > first; i-- {
		l := lines[i]
		if size+len(l) > room {
			if size > 0 {
				break
			}
			l = "…" + strings.ToValidUTF8(l[max(0, len(l)-room):], "")
		}
		tail = append([]string{l}, tail...)
		size += len(l) + len(sep)
	}
	if head == "" {
		return strings.Join(tail, sep)
	}
	if first+1+len(tail) < len(lines) { // lines between the first and the tail were left out
		return head + sep + "…" + sep + strings.Join(tail, sep)
	}
	return head + sep + strings.Join(tail, sep)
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
