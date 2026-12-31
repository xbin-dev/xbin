package main

// The program under test: some build of gocryptfs, used the way xbind uses it
// (internal/resenc, Ensure). Nothing is known here of its insides beyond the
// format of a volume.

import (
	"bufio"
	"bytes"
	"crypto/rand"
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

// password has the shape of the ones xbind derives.
const password = "dG9ybi10b3JuLXRvcm4tdG9ybi10b3JuLXRvcm4tdG8"

// scryptN is what xbind makes its volumes with.
const scryptN = "10"

// patience ends a wait that will never end. Nothing here takes a second.
const patience = 60 * time.Second

// errStuck: there was no answer in all that time. That is a verdict of its
// own: the program hangs, or this machine has far too much to do.
var errStuck = fmt.Errorf("no answer in %v", patience)

// program is a gocryptfs and what it says it can do.
type program struct {
	bin     string
	version string
	stopFD  bool // -xbin-stop-fd: it ends when its starter does
	eventFD bool // -xbin-event-fd: it says what it found unreadable or mended
	undo    bool // it keeps an undo log for SQLite's files, as its volumes are mounted here
	stop    *os.File
	passwd  string   // a file with the password
	more    []string // options for its mounts
}

const (
	singleTenant = "-xbin-single-tenant"
	noUndoLog    = "-xbin-no-undo"
)

// look asks the program what it can do. dir is a folder of ours. tenant: its
// volumes are the kind that tiles with containers have. noUndo: they are
// mounted without an undo log, as xbind mounts them unless XBIN_VOLUME_UNDO=on.
func look(bin, dir string, tenant, noUndo bool) (*program, error) {
	out, err := exec.Command(bin, "-hh").CombinedOutput()
	if err != nil && !strings.Contains(string(out), "-scryptn") {
		return nil, fmt.Errorf("%s -hh: %v: %s", bin, err, firstLine(out))
	}
	p := &program{bin: bin, version: firstLine(out), passwd: filepath.Join(dir, "password")}
	p.stopFD = bytes.Contains(out, []byte("xbin-stop-fd"))
	p.eventFD = bytes.Contains(out, []byte("xbin-event-fd"))
	p.undo = bytes.Contains(out, []byte(noUndoLog[1:]))
	if noUndo && p.undo {
		p.undo, p.more = false, []string{noUndoLog}
	}
	if tenant {
		if !bytes.Contains(out, []byte(singleTenant[1:])) {
			return nil, fmt.Errorf("%s has no %s", bin, singleTenant)
		}
		p.more = append(p.more, singleTenant)
	}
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
//
// It lives for a moment and needs no garbage collection. With each one it may
// stand still for a minute: in Go 1.26 and 1.27 (seen in 1.26.0 to 1.27.5) a
// thread that goes into a long system call just when the world is being stopped
// keeps its processor, and the thread that would take it away sleeps for up to
// 60 seconds then (runtime: reentersyscall looks at sched.gcwaiting before it
// is _Gsyscall, stopTheWorldWithSema looks once, and sysmon sleeps while
// gcwaiting is set). That is nothing this test is about. gocryptfs collects by
// itself right after a mount all the same, so it still happens once in some ten
// thousand states with one that has nothing due soon (up to v0.3.111); an
// answer that comes just after the minute counts (helper.isStuck).
func environ() []string {
	return []string{"PATH=" + os.Getenv("PATH"), "HOME=/", "GOMAXPROCS=2", "GOTRACEBACK=all", "GOGC=off", "GOMEMLIMIT=256MiB"}
}

// ensureInit does what xbind does with a ciphertext folder before a mount: it
// makes the volume if there is none. The xbind that comes with -xbin-event-fd
// also finishes one whose making was cut short, when nothing was ever stored in
// it (internal/resenc, clearUnmade). rec, if not nil, notes the syncs.
func (p *program) ensureInit(cipher string, rec *recorder) error {
	if p.eventFD {
		look := cipher
		if rec != nil {
			look = rec.root // see serve: no file may be opened on the recording file system
		}
		if err := finish(cipher, halfMade(look)); err != nil {
			return fmt.Errorf("finish the making of a volume: %w", err)
		}
	}
	if _, err := os.Stat(filepath.Join(cipher, "gocryptfs.conf")); err == nil {
		return nil
	}
	in, err := os.Open(p.passwd)
	if err != nil {
		return err
	}
	defer in.Close()
	cmd := exec.Command(p.bin, "-init", "-q", "-passfile", "/dev/stdin", "-scryptn", scryptN, cipher)
	out := &tail{}
	cmd.Stdin, cmd.Env, cmd.Stdout, cmd.Stderr = in, environ(), out, out
	if err := begin(cmd, rec, cipher); err != nil {
		return err
	}
	late := time.AfterFunc(patience, func() { cmd.Process.Kill() })
	err = cmd.Wait()
	switch {
	case !late.Stop():
		return fmt.Errorf("init: %w", errStuck)
	case err != nil:
		return fmt.Errorf("init: %v: %s", err, strings.TrimSpace(string(out.b)))
	}
	return nil
}

// rest is what the making of a volume left that was cut short.
type rest int

const (
	noRest   rest = iota // there is no volume yet, or a whole one, or something is stored in it
	halfConf             // a gocryptfs.conf.tmp and nothing else: it has no key yet
	noNames              // its key, but not that of its names, and nothing else
)

// halfMade says which of them is in the ciphertext folder.
func halfMade(cipher string) rest {
	es, err := os.ReadDir(cipher)
	if err != nil {
		return noRest
	}
	conf, temp, names := false, false, false
	for _, e := range es {
		switch e.Name() {
		case "gocryptfs.conf":
			conf = true
		case "gocryptfs.conf.tmp":
			temp = true
		case "gocryptfs.diriv":
			b, _ := os.ReadFile(filepath.Join(cipher, e.Name()))
			names = len(b) == 16 && !bytes.Equal(b, make([]byte, 16)) // the length may be there without the bytes
		default:
			return noRest
		}
	}
	switch {
	case conf && !names:
		return noNames
	case temp && len(es) == 1:
		return halfConf
	}
	return noRest
}

// finish puts such a rest right. No key is ever taken away: a volume that
// somebody is just bringing back from a copy looks the same after its first file.
// The work is a process of its own that does it: see serve.
func finish(cipher string, left rest) error {
	var todo []request
	switch names := filepath.Join(cipher, "gocryptfs.diriv"); left {
	case halfConf:
		todo = []request{{Do: "remove", Path: filepath.Join(cipher, "gocryptfs.conf.tmp")}}
	case noNames:
		key := make([]byte, 16)
		_, _ = rand.Read(key) // (it never fails)
		if _, err := os.Lstat(names); err == nil {
			todo = []request{{Do: "remove", Path: names}}
		}
		todo = append(todo, request{Do: "write", Path: names, Data: key, Sync: true}, request{Do: "syncdir", Path: cipher})
	default:
		return nil
	}
	h, err := startHelper()
	if err != nil {
		return err
	}
	defer h.stop()
	for _, rq := range todo {
		if _, err := h.must(rq); err != nil {
			return err
		}
	}
	return nil
}

// begin starts cmd. With rec it runs under a filter that notes its syncs of
// the file system at dir.
func begin(cmd *exec.Cmd, rec *recorder, dir string) error {
	if rec == nil {
		return cmd.Start()
	}
	started, err := rec.watch(cmd, dir)
	if err != nil {
		return err
	}
	defer started()
	return cmd.Start()
}

// mounted is a volume served by the program.
type mounted struct {
	dir     string
	cmd     *exec.Cmd
	ended   chan struct{}
	mu      sync.Mutex
	said    []string // what it wrote, the last lines
	most    int      // so many of them are kept
	readers sync.WaitGroup
}

// mount serves the volume cipher at dir. It starts the process that xbind's
// call leaves behind (-fg -notifypid) and not the one before it, which only
// starts that one and waits for its signal, and has it write its messages
// here and not into the system's log. rec, if not nil, notes its syncs.
func (p *program) mount(cipher, dir string, rec *recorder) (*mounted, error) {
	in, err := os.Open(p.passwd)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	m := &mounted{dir: dir, ended: make(chan struct{}), most: 20}
	signal.Ignore(syscall.SIGUSR1) // the signal that says it is ready: which of many was it?
	args := append([]string{"-fg", fmt.Sprintf("-notifypid=%d", os.Getpid()), "-nosyslog", "-q", "-passfile", "/dev/stdin"}, p.more...)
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
	if err := begin(m.cmd, rec, cipher); err != nil {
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
			m.dump()
			return nil, fmt.Errorf("the volume isn't there: %w: %s", errStuck, m.last())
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
			if m.said = append(m.said, l); len(m.said) > m.most {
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
		m.dump()
		return fmt.Errorf("the program doesn't end after its volume was unmounted: %w", errStuck)
	}
	m.readers.Wait()
	if !m.cmd.ProcessState.Success() {
		return fmt.Errorf("the program ended badly: %v: %s", m.cmd.ProcessState, m.last())
	}
	return nil
}

// dump ends a program that hangs, and has it write down first what each of its
// goroutines was doing.
func (m *mounted) dump() {
	m.mu.Lock()
	m.most = 5000
	m.mu.Unlock()
	m.cmd.Process.Signal(syscall.SIGQUIT)
	select {
	case <-m.ended:
	case <-time.After(patience / 10):
	}
	m.kill()
}

// kill ends the program and the view, whatever holds them.
func (m *mounted) kill() {
	m.cmd.Process.Kill()
	<-m.ended
	unix.Unmount(m.dir, unix.MNT_DETACH)
	m.readers.Wait()
}
