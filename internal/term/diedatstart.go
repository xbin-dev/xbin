package term

import (
	"errors"
	"log/slog"
	"os/exec"
	"syscall"
	"time"
)

// diedAtStart says, in xbind's log, that a session ended within ten
// seconds of its start and not by a signal — what is left of "my terminal
// won't open" on the server side: when, how, how fast. NEVER what the
// session printed. Its output is its person's: a `cat ~/secret; exit`
// would put a home's plaintext in the host's journal (the review's F1),
// and no line of it can be trusted to be xbind's own — the sandbox init's
// error and its [sbx] trace go to the same terminal the session's programs
// write to, and a program can print the same words. They are shown to the
// person, on their screen, and nowhere else.
func diedAtStart(s *Session, kind string, waitErr error) {
	if time.Since(s.born) >= 10*time.Second || waitErr == nil {
		return
	}
	var ee *exec.ExitError
	if errors.As(waitErr, &ee) {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return // closed or killed
		}
	}
	slog.Warn(kind+" session ended within 10 s of its start", "id", s.ID, "tile", s.tile, "vm", s.vm,
		"exit", exitString(waitErr), "uptime", time.Since(s.born).Round(time.Millisecond),
		"note", "its output, where a sandbox's own error goes, is shown to its person and never logged (exit 127: the sandbox could not start it; XBIN_SANDBOX_DEBUG adds the init's steps to that output)")
}
