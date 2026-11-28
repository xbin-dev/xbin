//go:build linux

// Package host is the VM sandbox's host shim, `bx __vm-host`
// (plans/vm-sandbox.md). The namespace sandbox execs it as its PID 1 in
// place of the workload; it boots Firecracker (or, without KVM, QEMU's
// emulation) as its child, serves the sandbox's binds to the guest as FUSE
// filesystems, and makes the guest's session look like an ordinary process
// to xbind: its stdio is the host PTY (or pipes), SIGWINCH resizes the guest
// PTY, SIGTERM reaches the guest process, and the shim exits with the guest
// process's status. Killing the shim tears down the pid namespace and the
// VMM with it.
package host

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
	"golang.org/x/term"

	"github.com/xbin-dev/xbin/internal/sandbox/vm/fusefs"
	"github.com/xbin-dev/xbin/internal/sandbox/vm/proto"
)

// Main runs the shim from the spec at specPath and returns its exit code.
func Main(specPath string) int {
	b, err := os.ReadFile(specPath)
	if err != nil {
		return fail(nil, "read spec: %v", err)
	}
	_ = os.Remove(specPath)
	var hs proto.HostSpec
	if err := json.Unmarshal(b, &hs); err != nil {
		return fail(nil, "parse spec: %v", err)
	}
	if !hs.Debug {
		log.SetOutput(io.Discard) // go-fuse notes a closed connection there; it'd land in the terminal
	}
	s := &shim{hs: hs, serial: newRing(64 << 10)}
	// the exports the init opened (proto.Mount.FD): the shim's alone —
	// before the VMM starts, which must never inherit them
	if err := adoptExports(&hs); err != nil {
		return fail(nil, "%v", err)
	}
	if hs.Resident { // before the VMM starts: it must never inherit the factory
		if s.factory, err = adoptFactory(hs.AgentFD); err != nil {
			return fail(nil, "connection factory: %v", err)
		}
	}
	return s.run()
}

type shim struct {
	hs      proto.HostSpec
	serial  *ring     // the VMM's stdout/stderr: the guest console and VMM log
	vmm     *exec.Cmd // Firecracker, or QEMU for an emulated VM
	vmmDone chan struct{}
	// an emulated VM's vsock backend (vhost-device-vsock)
	vsockd     *exec.Cmd
	vsockdDone chan struct{}
	ctl        *proto.Conn
	ctlMu      sync.Mutex  // one line at a time to ctl from session 1's senders (sendCtl)
	in         chan ctlMsg // control messages, read by readCtl
	dumps      chan string // the agent's answers to "dump" (dump_linux.go)
	tty        bool
	raw        *term.State

	started time.Time
	mu      sync.Mutex
	phase   string       // where the shim is, for a dump
	phaseAt time.Time    // since when
	files   []*fusefs.FS // the exports being served, for a dump
	agent   *proto.Conn  // the control connection, once up, for a dump
	factory *os.File     // a resident VM's connection factory (resident_linux.go)
}

func (s *shim) run() int {
	s.started = time.Now()
	s.setPhase("booting the VM")
	s.watchQuit() // SIGQUIT: dump, then quit (dump_linux.go)
	if err := os.MkdirAll(s.hs.RunDir, 0o700); err != nil {
		return fail(s, "run dir: %v", err)
	}
	stopFiles, err := s.serveFiles()
	if err != nil {
		return fail(s, "file server: %v", err)
	}
	defer stopFiles()
	if err := s.linkGateway(); err != nil {
		return fail(s, "gateway link: %v", err)
	}
	ready, err := net.Listen("unix", filepath.Join(s.hs.RunDir, fmt.Sprintf("v.sock_%d", proto.ReadyPort)))
	if err != nil {
		return fail(s, "ready socket: %v", err)
	}
	defer ready.Close()
	started := s.started
	if s.hs.Emulated() {
		err = s.startQEMU()
	} else {
		err = s.startFirecracker()
	}
	defer s.killVMM()
	if err != nil {
		return fail(s, "start the VM: %v", err)
	}

	s.setPhase("waiting for the guest agent")
	if err := s.waitReady(ready, s.slow(20*time.Second)); err != nil {
		return fail(s, "guest agent: %v", err)
	}
	ctl, err := s.dialAgent(proto.Hello{Kind: "ctl"}, s.slow(5*time.Second))
	if err != nil {
		return fail(s, "guest agent: %v", err)
	}
	s.ctl = proto.NewConn(ctl, nil)
	s.in, s.dumps = make(chan ctlMsg), make(chan string, 1)
	go s.readCtl()
	s.mu.Lock()
	s.agent = s.ctl
	s.mu.Unlock()
	s.setPhase("configuring the guest")
	if s.hs.Debug {
		fmt.Fprintf(os.Stderr, "[vm] agent up after %s\r\n", time.Since(started).Round(time.Millisecond))
	}
	mounts := make([]proto.Mount, len(s.hs.Mounts)) // what the guest mounts: no descriptor of the shim's
	for i, m := range s.hs.Mounts {
		m.FD = 0
		mounts[i] = m
	}
	cfg := proto.Config{
		Time:     time.Now().UnixNano(),
		Hostname: s.hs.Hostname,
		Net:      s.hs.Net,
		Root:     proto.Root{Image: "/dev/vda", ImageType: s.hs.ImageType},
		Mounts:   mounts,
		Local:    s.hs.Local,
	}
	if s.hs.Disk != "" {
		cfg.Root.Upper = "/dev/vdb"
	}
	if err := s.ctl.Send(proto.Msg{Op: "config", Config: &cfg}); err != nil {
		return fail(s, "configure guest: %v", err)
	}
	if m, err := s.expect("ready"); err != nil {
		return fail(s, "configure guest: %v", err)
	} else if m.Op == "error" {
		return fail(s, "configure guest: %s", m.Error)
	}
	if s.hs.Debug {
		fmt.Fprintf(os.Stderr, "[vm] guest configured after %s\r\n", time.Since(started).Round(time.Millisecond))
	}
	if s.hs.Resident {
		s.setPhase("resident: routing xbind's connections")
		return s.resident()
	}
	s.setPhase("starting session 1")
	return s.session()
}

// sendCtl sends one control line: session 1's senders (its exec, the
// signal handler, the terminal's input) run on goroutines of their own.
func (s *shim) sendCtl(m proto.Msg) error {
	s.ctlMu.Lock()
	defer s.ctlMu.Unlock()
	return s.ctl.Send(m)
}

// session runs session 1 and returns its exit code.
func (s *shim) session() int {
	ex := s.hs.Guest
	ex.Session = 1
	s.tty = ex.TTY && term.IsTerminal(0)
	ex.TTY = s.tty
	if s.tty {
		if ws, err := unix.IoctlGetWinsize(0, unix.TIOCGWINSZ); err == nil {
			ex.Rows, ex.Cols = ws.Row, ws.Col
		}
	}
	// a terminal's resizes reach the guest's PTY before the keys that
	// follow them (ptyin_linux.go)
	ended := make(chan struct{})
	defer close(ended)
	resizes := &proto.Resizes{}
	in := &ptyInput{
		size: func() (unix.Winsize, bool) {
			ws, err := unix.IoctlGetWinsize(0, unix.TIOCGWINSZ)
			if err != nil {
				return unix.Winsize{}, false
			}
			return *ws, true
		},
		send: s.sendCtl, resizes: resizes, end: ended, wait: s.slow(ptyInputWait), last: unix.Winsize{Row: ex.Rows, Col: ex.Cols},
		logf: func(format string, args ...any) {
			if s.hs.Debug {
				fmt.Fprintf(os.Stderr, "[vm] "+format+"\r\n", args...)
			}
		},
	}
	var streams sync.WaitGroup
	if s.tty {
		c, err := s.dialAgent(proto.Hello{Kind: "stream", Session: 1, Stream: "pty"}, s.slow(5*time.Second))
		if err != nil {
			return fail(s, "pty stream: %v", err)
		}
		if st, err := term.MakeRaw(0); err == nil {
			s.raw = st
		}
		go in.copy(c, os.Stdin)
		streams.Add(1)
		go func() { defer streams.Done(); _, _ = io.Copy(os.Stdout, c) }()
	} else {
		in, err := s.dialAgent(proto.Hello{Kind: "stream", Session: 1, Stream: "stdin"}, s.slow(5*time.Second))
		if err != nil {
			return fail(s, "stdin stream: %v", err)
		}
		out, err := s.dialAgent(proto.Hello{Kind: "stream", Session: 1, Stream: "stdout"}, s.slow(5*time.Second))
		if err != nil {
			return fail(s, "stdout stream: %v", err)
		}
		errc, err := s.dialAgent(proto.Hello{Kind: "stream", Session: 1, Stream: "stderr"}, s.slow(5*time.Second))
		if err != nil {
			return fail(s, "stderr stream: %v", err)
		}
		go func() {
			_, _ = io.Copy(in, os.Stdin)
			if uc, ok := in.(*net.UnixConn); ok {
				_ = uc.CloseWrite()
			} else {
				in.Close()
			}
		}()
		streams.Add(2)
		go func() { defer streams.Done(); _, _ = io.Copy(os.Stdout, out) }()
		go func() { defer streams.Done(); _, _ = io.Copy(os.Stderr, errc) }()
	}

	// SIGWINCH resizes the guest PTY; SIGHUP is xbind ending the session (a
	// closed terminal): the guest syncs its disks before the VM is killed;
	// other signals go to the guest process (SIGTERM: a backend's drain) —
	// but SIGQUIT, which is xbind giving up on the VM (dump_linux.go).
	sigs := make(chan os.Signal, 8)
	hup := make(chan struct{}) // closed once, on the first SIGHUP
	signal.Notify(sigs, unix.SIGWINCH, unix.SIGTERM, unix.SIGINT, unix.SIGHUP)
	go func() {
		for sig := range sigs {
			switch sig {
			case unix.SIGWINCH:
				if s.tty {
					in.sync() // the input sends it too, before the keys after it
				}
			case unix.SIGHUP:
				_ = s.sendCtl(proto.Msg{Op: "sync", Session: 1})
				select {
				case <-hup:
				default:
					close(hup)
				}
			default:
				_ = s.sendCtl(proto.Msg{Op: "signal", Session: 1, Signal: int(sig.(unix.Signal))})
			}
		}
	}()

	if err := s.sendCtl(proto.Msg{Op: "exec", Exec: &ex}); err != nil {
		return fail(s, "exec: %v", err)
	}
	var deadline <-chan time.Time
	hangup := (<-chan struct{})(hup)
	for {
		m, err := s.recvUntil(hangup, deadline)
		if err == errHangup {
			hangup, deadline = nil, time.After(2*time.Second) // wait for "synced" (or "exited"), briefly
			continue
		}
		if err == errDeadline {
			s.restore()
			return 129
		}
		if err != nil {
			return fail(s, "guest: %v", err)
		}
		switch m.Op {
		case "resized":
			resizes.End(m.Seq)
		case "started":
			if m.ResizeAcks {
				resizes.Enable()
			}
			if s.hs.Listen != "" {
				s.setPhase("session 1 started; its socket isn't listening yet")
			} else {
				s.setPhase("session 1 running")
			}
		case "listening":
			s.setPhase("session 1 listening")
			if s.hs.Listen != "" {
				if err := s.serveListen(); err != nil {
					return fail(s, "listen socket: %v", err)
				}
			}
		case "synced":
			s.restore()
			return 129
		case "error":
			return fail(s, "%s", m.Error)
		case "exited":
			done := make(chan struct{})
			go func() { streams.Wait(); close(done) }()
			select {
			case <-done:
			case <-time.After(2 * time.Second):
			}
			s.restore()
			return m.Code
		}
	}
}

// slow stretches a guest-side timeout for an emulated VM, whose kernel
// boots and whose agent answers several times slower than under KVM.
func (s *shim) slow(d time.Duration) time.Duration {
	if s.hs.Emulated() {
		return 6 * d
	}
	return d
}

// expect reads control messages until op (or an error) arrives.
func (s *shim) expect(op string) (proto.Msg, error) {
	for {
		m, err := s.recv()
		if err != nil {
			return m, err
		}
		if m.Op == op || m.Op == "error" {
			return m, nil
		}
	}
}

// recv reads one control message, or fails when the VMM dies first.
func (s *shim) recv() (proto.Msg, error) { return s.recvUntil(nil, nil) }

var (
	errHangup   = errors.New("hangup")
	errDeadline = errors.New("deadline")
)

// recvUntil is recv that also returns errHangup when hangup closes and
// errDeadline when deadline fires (nil channels never do). A message read
// after such a return is delivered by the next call.
func (s *shim) recvUntil(hangup <-chan struct{}, deadline <-chan time.Time) (proto.Msg, error) {
	select {
	case r := <-s.in:
		return r.m, r.err
	case <-s.vmmDone:
		return proto.Msg{}, errors.New("the VM exited")
	case <-hangup:
		return proto.Msg{}, errHangup
	case <-deadline:
		return proto.Msg{}, errDeadline
	}
}

type ctlMsg struct {
	m   proto.Msg
	err error
}

// readCtl reads the control connection for good: the agent's dumps go to
// the dump (which runs beside whatever the shim is doing), the rest to
// recvUntil; a read error is delivered, then the reader stops. A resident
// VM's lines are bounded (it never asks for a dump, which can outgrow them).
func (s *shim) readCtl() {
	for {
		var m proto.Msg
		var err error
		if s.hs.Resident {
			err = s.ctl.RecvMax(&m, proto.MaxEvent)
		} else {
			err = s.ctl.Recv(&m)
		}
		if err == nil && m.Op == "dump" {
			select {
			case s.dumps <- m.Dump:
			default:
			}
			continue
		}
		s.in <- ctlMsg{m, err}
		if err != nil {
			return
		}
	}
}

func (s *shim) setPhase(p string) {
	s.mu.Lock()
	s.phase, s.phaseAt = p, time.Now()
	s.mu.Unlock()
}

// waitReady waits for the agent's call on ReadyPort: it listens from then
// on. Nothing connects to a guest before that (proto.ReadyPort).
func (s *shim) waitReady(ln net.Listener, timeout time.Duration) error {
	got := make(chan error, 1)
	go func() {
		c, err := ln.Accept()
		if err == nil {
			c.Close()
		}
		got <- err
	}()
	select {
	case err := <-got:
		return err
	case <-s.vmmDone:
		return errors.New("the VM exited while booting")
	case <-time.After(timeout):
		return fmt.Errorf("the guest didn't come up within %s", timeout)
	}
}

// dialAgent connects to the agent's vsock port and sends hello, retrying
// briefly (a connection the guest refuses or resets).
func (s *shim) dialAgent(h proto.Hello, timeout time.Duration) (net.Conn, error) {
	uds := filepath.Join(s.hs.RunDir, "v.sock")
	deadline := time.Now().Add(timeout)
	for {
		c, err := proto.DialVsock(uds, proto.AgentPort, time.Second)
		if err == nil {
			b, _ := json.Marshal(h)
			if _, err = c.Write(append(b, '\n')); err == nil {
				return c, nil
			}
			c.Close()
		}
		select {
		case <-s.vmmDone:
			return nil, errors.New("the VM exited while booting")
		default:
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("no answer after %s: %v", timeout, err)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// serveFiles starts the file server on the vsock port the guest dials:
// each connection names one export and becomes one FUSE filesystem
// (internal/sandbox/vm/fusefs). Only the spec's mounts can be named.
func (s *shim) serveFiles() (func(), error) {
	ln, err := net.Listen("unix", filepath.Join(s.hs.RunDir, fmt.Sprintf("v.sock_%d", proto.FilesPort)))
	if err != nil {
		return nil, err
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serveMount(c)
		}
	}()
	return func() { ln.Close() }, nil
}

func (s *shim) serveMount(c net.Conn) {
	var h proto.FilesHello
	line, err := readLine(c)
	if err != nil || json.Unmarshal(line, &h) != nil {
		c.Close()
		return
	}
	var export *proto.Mount
	nested := map[string]bool{}
	for i, m := range s.hs.Mounts {
		if m.Path == h.Path {
			export = &s.hs.Mounts[i]
		} else if strings.HasPrefix(m.Path, h.Path+"/") {
			nested[m.Path] = m.RO
		}
	}
	if export == nil {
		c.Close()
		return
	}
	// the mount the init made and opened, never the path again: a
	// directory on it may be a link by now (proto.Mount.FD)
	var fs *fusefs.FS
	switch {
	case export.FD > 0:
		fs, err = fusefs.NewFD(export.FD, export.Path, export.RO, nested)
	case s.hs.ExportsByPath: // (tests: adoptExports refused anything else)
		fs, err = fusefs.New(export.Path, export.RO, nested)
	default:
		err = errors.New("it was not passed open")
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "vm sandbox: file server %s: %v\r\n", export.Path, err)
		c.Close()
		return
	}
	s.mu.Lock()
	s.files = append(s.files, fs)
	s.mu.Unlock()
	_ = fusefs.Serve(c, fs)
}

// adoptExports takes the exports the jail's init opened (proto.Mount.FD) as
// the shim's alone, before the VMM starts, which must never inherit them:
// each is checked open and made close-on-exec. An export that was not passed
// open is refused — the file server would have to open it by its path,
// which holds the session's tile and can lead anywhere in the jail by the
// time a guest asks (D257) — unless the spec says its jail passes none
// (ExportsByPath: tests whose root has no walked mount points).
func adoptExports(hs *proto.HostSpec) error {
	for _, m := range hs.Mounts {
		if m.FD <= 0 {
			if !hs.ExportsByPath {
				return fmt.Errorf("the export %s was not passed open: refused (the jail's init passes each export's descriptor; a spec without walked mount points must say exportsByPath itself)", m.Path)
			}
			continue
		}
		if _, err := unix.FcntlInt(uintptr(m.FD), unix.F_GETFD, 0); err != nil {
			return fmt.Errorf("the export %s was not passed open (fd %d): %v", m.Path, m.FD, err)
		}
		unix.CloseOnExec(m.FD)
	}
	return nil
}

// readLine reads one \n-terminated line byte by byte (nothing past it is
// consumed: FUSE messages follow on the same stream).
func readLine(c net.Conn) ([]byte, error) {
	var line []byte
	var b [1]byte
	for len(line) < 4096 {
		if _, err := c.Read(b[:]); err != nil {
			return nil, err
		}
		if b[0] == '\n' {
			return line, nil
		}
		line = append(line, b[0])
	}
	return nil, errors.New("hello too long")
}

func (s *shim) restore() {
	if s.raw != nil {
		_ = term.Restore(0, s.raw)
		s.raw = nil
	}
}

// fail reports err on the shim's stderr (the terminal, or the backend log)
// with the tail of the guest console, and returns the exit code.
func fail(s *shim, format string, args ...any) int {
	msg := fmt.Sprintf(format, args...)
	nl := "\n"
	if s != nil {
		s.restore()
		if s.tty {
			nl = "\r\n"
		}
		if s.vmmDone != nil { // a dying guest's last words reach the console a moment later
			select {
			case <-s.vmmDone:
			case <-time.After(1500 * time.Millisecond):
			}
		}
		if tail := s.serial.tail(4 << 10); tail != "" && (s.hs.Debug || s.vmmExited()) {
			fmt.Fprintf(os.Stderr, "--- VM console ---%s%s%s", nl, crlf(tail, s.tty), nl)
		}
	}
	fmt.Fprintf(os.Stderr, "vm sandbox: %s%s", msg, nl)
	return 125
}

func crlf(s string, tty bool) string {
	if !tty {
		return s
	}
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' && (i == 0 || s[i-1] != '\r') {
			out = append(out, '\r')
		}
		out = append(out, s[i])
	}
	return string(out)
}
