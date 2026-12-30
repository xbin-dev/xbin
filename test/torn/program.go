package main

// The program under test: some build of gocryptfs, used the way xbind uses it
// (internal/resenc, Ensure). Nothing is known here of its insides beyond the
// format of a volume.

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// A volume's format: a file begins with a header, then come its blocks, each
// with 32 bytes more on the disk than it holds.
const (
	headerSize  = 18
	plainBlock  = 4096
	cipherBlock = plainBlock + 32
)

// password has the shape of the ones xbind derives.
const password = "dG9ybi10b3JuLXRvcm4tdG9ybi10b3JuLXRvcm4tdG8"

// scryptN is what xbind makes its volumes with.
const scryptN = "10"

// patience ends a wait that will never end. Nothing here takes a second.
const patience = 60 * time.Second

// program is a gocryptfs and what it says it can do.
type program struct {
	bin     string
	version string
	stopFD  bool // -xbin-stop-fd: it ends when its starter does
	eventFD bool // -xbin-event-fd: it says what it found unreadable or mended
	stop    *os.File
	passwd  string // a file with the password
}

// look asks the program what it can do. dir is a folder of ours.
func look(bin, dir string) (*program, error) {
	out, err := exec.Command(bin, "-hh").CombinedOutput()
	if err != nil && !strings.Contains(string(out), "-scryptn") {
		return nil, fmt.Errorf("%s -hh: %v: %s", bin, err, firstLine(out))
	}
	p := &program{bin: bin, version: firstLine(out), passwd: filepath.Join(dir, "password")}
	p.stopFD = bytes.Contains(out, []byte("xbin-stop-fd"))
	p.eventFD = bytes.Contains(out, []byte("xbin-event-fd"))
	if err := os.WriteFile(p.passwd, []byte(password+"\n"), 0o600); err != nil {
		return nil, err
	}
	if p.stopFD {
		r, w, err := os.Pipe()
		if err != nil {
			return nil, err
		}
		p.stop = r
		stopWriters = append(stopWriters, w) // open for as long as we live
	}
	return p, nil
}

var stopWriters []*os.File

func firstLine(b []byte) string {
	s, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
	return s
}

// environ is what the program gets of our environment: little, and few
// threads, because hundreds of it run at once.
func environ() []string {
	return []string{"PATH=" + os.Getenv("PATH"), "HOME=/", "GOMAXPROCS=2", "GOTRACEBACK=all"}
}

// ensureInit makes the volume if there is none, as xbind does before a mount.
func (p *program) ensureInit(cipher string) error {
	if _, err := os.Stat(filepath.Join(cipher, "gocryptfs.conf")); err == nil {
		return nil
	}
	in, err := os.Open(p.passwd)
	if err != nil {
		return err
	}
	defer in.Close()
	cmd := exec.Command(p.bin, "-init", "-q", "-passfile", "/dev/stdin", "-scryptn", scryptN, cipher)
	cmd.Stdin, cmd.Env = in, environ()
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("init: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// mounted is a volume served by the program.
type mounted struct {
	dir     string
	cmd     *exec.Cmd
	ended   chan struct{}
	mu      sync.Mutex
	said    []string // what it wrote, the last lines
	readers sync.WaitGroup
}

// mount serves the volume cipher at dir. It starts the process that xbind's
// call leaves behind (-fg -notifypid) and not the one before it, which only
// starts that one and waits for its signal, and has it write its messages
// here and not into the system's log.
func (p *program) mount(cipher, dir string) (*mounted, error) {
	in, err := os.Open(p.passwd)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	m := &mounted{dir: dir, ended: make(chan struct{})}
	signal.Ignore(syscall.SIGUSR1) // the signal that says it is ready: which of many was it?
	args := []string{"-fg", fmt.Sprintf("-notifypid=%d", os.Getpid()), "-nosyslog", "-q", "-passfile", "/dev/stdin"}
	var extra []*os.File
	if p.stopFD {
		extra = append(extra, p.stop)
		args = append(args, "-xbin-stop-fd", fmt.Sprint(2+len(extra)))
	}
	if p.eventFD {
		r, w, err := os.Pipe()
		if err != nil {
			return nil, err
		}
		defer w.Close()
		extra = append(extra, w)
		args = append(args, "-xbin-event-fd", fmt.Sprint(2+len(extra)))
		m.listen("event", r)
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer w.Close()
	m.listen("", r)
	m.cmd = exec.Command(p.bin, append(args, cipher, dir)...)
	m.cmd.Stdin, m.cmd.Stdout, m.cmd.Stderr = in, w, w
	m.cmd.Env, m.cmd.ExtraFiles = environ(), extra
	if err := m.cmd.Start(); err != nil {
		return nil, err
	}
	go func() {
		m.cmd.Wait()
		close(m.ended)
	}()
	for end := time.Now().Add(patience); ; {
		// It becomes a session of its own when all is done, right before the
		// signal. The mount is there earlier, and to take it away at once
		// would hit the program in the middle of its start.
		if sid, err := unix.Getsid(m.cmd.Process.Pid); err == nil && sid == m.cmd.Process.Pid && isFuse(dir) {
			return m, nil
		}
		select {
		case <-m.ended:
			m.readers.Wait()
			return nil, fmt.Errorf("the program ended (%v): %s", m.cmd.ProcessState, m.last())
		case <-time.After(200 * time.Microsecond):
		}
		if time.Now().After(end) {
			m.kill()
			return nil, errors.New("the volume isn't there after " + patience.String())
		}
	}
}

// isFuse: a FUSE file system is mounted at dir.
func isFuse(dir string) bool {
	var st unix.Statfs_t
	return unix.Statfs(dir, &st) == nil && int64(st.Type) == unix.FUSE_SUPER_MAGIC
}

// listen keeps the last lines that come from r.
func (m *mounted) listen(what string, r *os.File) {
	m.readers.Add(1)
	go func() {
		defer m.readers.Done()
		defer r.Close()
		for sc := bufio.NewScanner(r); sc.Scan(); {
			l := sc.Text()
			if len(l) > 300 {
				l = l[:300] + "..."
			}
			if what != "" {
				l = what + ": " + l
			}
			m.mu.Lock()
			if m.said = append(m.said, l); len(m.said) > 20 {
				m.said = m.said[1:]
			}
			m.mu.Unlock()
		}
	}()
}

func (m *mounted) last() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return strings.Join(m.said, "\n")
}

// unmount ends the view, waits for the program to be gone and answers how it
// ended. A view that something still holds is an error: everything here
// closes its files first.
func (m *mounted) unmount() error {
	var err error
	for end := time.Now().Add(patience / 10); ; time.Sleep(time.Millisecond) {
		if err = unix.Unmount(m.dir, 0); !errors.Is(err, unix.EBUSY) || time.Now().After(end) {
			break
		}
	}
	if err != nil {
		m.kill()
		return fmt.Errorf("unmount: %w", err)
	}
	select {
	case <-m.ended:
	case <-time.After(patience):
		m.kill()
		return errors.New("the program doesn't end after its volume was unmounted")
	}
	m.readers.Wait()
	if !m.cmd.ProcessState.Success() {
		return fmt.Errorf("the program ended badly: %v: %s", m.cmd.ProcessState, m.last())
	}
	return nil
}

// kill ends the program and the view, whatever holds them.
func (m *mounted) kill() {
	m.cmd.Process.Kill()
	<-m.ended
	unix.Unmount(m.dir, unix.MNT_DETACH)
	m.readers.Wait()
}
