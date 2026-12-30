package term

// pump.go — a terminal's process from its start to its end: what it prints,
// and what is taken down after it.

import (
	"log/slog"
	"time"

	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/termwire"
)

// pump reads PTY output into the hub (scrollback, fan-out). It owns the
// session lifecycle: when the PTY closes (shell exit), the session dies and
// its sockets get the exit frame — a bare one, sent before the reap so a
// hung-up VM's grace period doesn't hold the pane open — after everything
// the PTY said: a start the sandbox refused says why in its last bytes.
func (s *Session) pump(onExit func()) {
	buf := make([]byte, 8192)
	for {
		n, err := s.pty.Read(buf)
		if n > 0 {
			s.hub.Output(buf[:n])
		}
		if err != nil {
			break
		}
	}
	atPumpEnd(s) // (tests) the PTY is read to its end; the exit frame is next
	s.hub.End(termwire.Exit{})
	waitErr := sandbox.Wait(s.cmd)
	if s.relay != nil {
		s.relay.Close()
	}
	if s.cleanup != nil {
		s.cleanup()
	}
	onExit()
	// Exit status + uptime make an instantly-dying shell (sandbox init failure —
	// its stderr goes to the PTY, not the log) visible server-side: exit 127 +
	// sub-second uptime = the sandbox never reached the shell.
	slog.Info("terminal session ended", "id", s.ID, "uptime", time.Since(s.born).Round(time.Second), "exit", exitString(waitErr))
	diedAtStart(s, "terminal", waitErr)
}
