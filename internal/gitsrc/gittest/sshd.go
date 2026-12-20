package gittest

// sshd.go — a real sshd on this machine for tests of ssh sign-ins (D296):
// run as the test's own user, with its own host key and authorized_keys,
// serving bare repositories on disk. A non-root sshd lets in its own user
// alone, so that is the user an address names. Tests skip, saying so,
// where there is no sshd.
//
// The test holds the port itself, from before its first dial until it ends,
// and runs sshd in inetd mode (-i) for each connection it accepts. A port
// picked free, let go and then bound by a listening sshd could be taken in
// between by any other process's listener — under load, another test's
// server: that sshd couldn't bind, and the test dialed the other server
// ("presented no ssh host key").

import (
	"bytes"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// SSHD is one sshd a test started; stopped when the test ends.
type SSHD struct {
	Dir  string // its files: host key, authorized_keys, config
	Port string
	User string // the user it lets in (the test's own)

	extra []string
	ln    net.Listener // the port, the test's for its whole life

	mu     sync.Mutex
	made   time.Time          // when NewSSHD began: the connections' times count from it
	conns  []string           // each connection, in order: when it was accepted, its sshd started and ended
	conf   string             // "" while stopped: connections are closed unanswered
	procs  map[*exec.Cmd]bool // the sshd -i of each connection being served
	errs   bytes.Buffer       // what they said on stderr, for a failing test
	served sync.WaitGroup     // the accept loop and each connection's wait
	closed bool
}

// SSHDPath is this machine's sshd; it skips t when there is none.
func SSHDPath(t testing.TB) string {
	t.Helper()
	for _, p := range []string{"/usr/bin/sshd", "/usr/sbin/sshd"} {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	t.Skip("gittest: no sshd on this machine (/usr/bin/sshd, /usr/sbin/sshd): an ssh sign-in test needs one to dial")
	return ""
}

// NewSSHD starts an sshd with extra lines of sshd_config (PubkeyAcceptedAlgorithms …).
func NewSSHD(t testing.TB, extra ...string) *SSHD {
	t.Helper()
	SSHDPath(t)
	for _, tool := range []string{"ssh", "ssh-keygen", "ssh-keyscan", "git"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("gittest: no %s on this machine", tool)
		}
	}
	u, err := user.Current()
	if err != nil {
		t.Skip(err)
	}
	s := &SSHD{Dir: t.TempDir(), User: u.Username, extra: extra, procs: map[*exec.Cmd]bool{}, made: time.Now()}
	s.NewHostKey(t)
	if err := os.WriteFile(filepath.Join(s.Dir, "authorized_keys"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s.ln = listen(t)
	_, s.Port, _ = net.SplitHostPort(s.ln.Addr().String())
	t.Cleanup(func() {
		s.close()
		if t.Failed() {
			s.mu.Lock()
			t.Logf("gittest: sshd said: %s", s.errs.String())
			t.Logf("gittest: sshd's connections (seconds since it was made): %s", strings.Join(s.conns, "; "))
			s.mu.Unlock()
		}
	})
	s.served.Add(1)
	go s.serve(SSHDPath(t))
	s.Start(t)
	return s
}

// The ports this machine's other work uses: never taken by a test.
var reservedPorts = map[string]bool{"2222": true, "8697": true, "8891": true, "8893": true, "9874": true}

// listen takes a high loopback port, kept until the test ends.
func listen(t testing.TB) net.Listener {
	t.Helper()
	for range 50 {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		_, port, _ := net.SplitHostPort(l.Addr().String())
		if n, _ := strconv.Atoi(port); n >= 10000 && !reservedPorts[port] {
			return l
		}
		_ = l.Close()
	}
	t.Fatal("gittest: no free high port")
	return nil
}

// NewHostKey gives the sshd another host key (ed25519), from its next Start.
func (s *SSHD) NewHostKey(t testing.TB) {
	t.Helper()
	hk := filepath.Join(s.Dir, "host_key")
	_ = os.Remove(hk)
	_ = os.Remove(hk + ".pub")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", hk).CombinedOutput(); err != nil { // exec-ok: test helper: the test sshd's own host key
		t.Fatalf("gittest: ssh-keygen: %v: %s", err, out)
	}
}

// Start writes the sshd's config and serves connections with it: each the
// sshd of its own, as inetd starts one. A config this machine's sshd won't
// take skips the test, as an sshd that won't start here does.
func (s *SSHD) Start(t testing.TB) {
	t.Helper()
	cfg := "HostKey " + filepath.Join(s.Dir, "host_key") + "\nAuthorizedKeysFile " + filepath.Join(s.Dir, "authorized_keys") +
		"\nStrictModes no\n" +
		"PasswordAuthentication no\nKbdInteractiveAuthentication no\nUsePAM no\nLogLevel ERROR\n" + strings.Join(s.extra, "\n") + "\n"
	conf := filepath.Join(s.Dir, "sshd_config")
	if err := os.WriteFile(conf, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(SSHDPath(t), "-t", "-f", conf).CombinedOutput(); err != nil { // exec-ok: test helper: the test sshd's config, checked
		t.Skipf("gittest: sshd won't start here: %v: %s", err, out)
	}
	s.mu.Lock()
	s.conf = conf
	s.mu.Unlock()
}

// Stop stops serving: a connection made until the next Start is closed
// unanswered. The port stays the test's.
func (s *SSHD) Stop() {
	s.mu.Lock()
	s.conf = ""
	s.mu.Unlock()
}

// serve accepts connections until the test ends: each one served by an
// sshd -i of its own on the config of the moment.
func (s *SSHD) serve(sshd string) {
	defer s.served.Done()
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		accepted := time.Since(s.made)
		s.mu.Lock()
		conf, closed := s.conf, s.closed
		n := len(s.conns)
		s.conns = append(s.conns, fmt.Sprintf("#%d accepted %.2f", n+1, accepted.Seconds()))
		s.mu.Unlock()
		var f *os.File
		if tc, ok := c.(*net.TCPConn); ok && conf != "" && !closed {
			f, err = tc.File()
		}
		_ = c.Close()
		if f == nil || err != nil {
			s.mu.Lock()
			s.conns[n] += ", closed unanswered"
			s.mu.Unlock()
			continue
		}
		// exec-ok: test helper: an sshd for one connection, as the test's own user
		cmd := exec.Command(sshd, "-i", "-e", "-f", conf)
		cmd.Stdin, cmd.Stdout = f, f // the connection, as inetd hands it over
		cmd.Stderr = &lockedWriter{&s.mu, &s.errs}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			_ = f.Close()
			continue
		}
		err = cmd.Start()
		if err == nil {
			s.procs[cmd] = true
			s.served.Add(1)
			s.conns[n] += fmt.Sprintf(", sshd started %.2f", time.Since(s.made).Seconds())
		} else {
			s.conns[n] += ", sshd didn't start: " + err.Error()
		}
		s.mu.Unlock()
		_ = f.Close()
		if err != nil {
			continue
		}
		go func() {
			defer s.served.Done()
			werr := cmd.Wait()
			s.mu.Lock()
			delete(s.procs, cmd)
			s.conns[n] += fmt.Sprintf(", ended %.2f (%v)", time.Since(s.made).Seconds(), werr)
			s.mu.Unlock()
		}()
	}
}

// close ends it all: the port let go, every connection's sshd killed.
func (s *SSHD) close() {
	s.mu.Lock()
	s.closed = true
	for cmd := range s.procs {
		_ = cmd.Process.Kill()
	}
	s.mu.Unlock()
	_ = s.ln.Close()
	s.served.Wait()
}

// lockedWriter appends to a buffer under a lock (the connections' stderr).
type lockedWriter struct {
	mu *sync.Mutex
	b  *bytes.Buffer
}

func (w *lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

// Authorize lets in the key public (its line), alone.
func (s *SSHD) Authorize(t testing.TB, public string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(s.Dir, "authorized_keys"), []byte(public+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Host is the sshd's host as an address names it: 127.0.0.1:<port>.
func (s *SSHD) Host() string { return "127.0.0.1:" + s.Port }

// Repo makes a bare repository on disk (name: owner/repo) and answers it
// and its ssh address.
func (s *SSHD) Repo(t testing.TB, name string) (*Repo, string) {
	t.Helper()
	srv := &Server{Root: t.TempDir()}
	r := srv.Repo(t, name)
	return r, "ssh://" + s.User + "@" + s.Host() + r.Dir
}
