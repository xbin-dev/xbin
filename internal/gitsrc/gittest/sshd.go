package gittest

// sshd.go — a real sshd on this machine for tests of ssh sign-ins (D296):
// started as the test's own user on a free high port, with its own host
// key and authorized_keys, serving bare repositories on disk. A non-root
// sshd lets in its own user alone, so that is the user an address names.
// Tests skip, saying so, where there is no sshd.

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
	"testing"
	"time"
)

// SSHD is one sshd a test started; stopped when the test ends.
type SSHD struct {
	Dir  string // its files: host key, authorized_keys, config
	Port string
	User string // the user it lets in (the test's own)

	cmd   *exec.Cmd
	extra []string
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
	s := &SSHD{Dir: t.TempDir(), User: u.Username, extra: extra}
	s.NewHostKey(t)
	if err := os.WriteFile(filepath.Join(s.Dir, "authorized_keys"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s.Port = freePort(t)
	s.Start(t)
	t.Cleanup(s.Stop)
	return s
}

// The ports this machine's other work uses: never taken by a test.
var reservedPorts = map[string]bool{"2222": true, "8697": true, "8891": true, "8893": true, "9874": true}

func freePort(t testing.TB) string {
	t.Helper()
	for range 50 {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		_, port, _ := net.SplitHostPort(l.Addr().String())
		_ = l.Close()
		if n, _ := strconv.Atoi(port); n >= 10000 && !reservedPorts[port] {
			return port
		}
	}
	t.Fatal("gittest: no free high port")
	return ""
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

// Start starts the sshd and waits until it listens.
func (s *SSHD) Start(t testing.TB) {
	t.Helper()
	cfg := fmt.Sprintf("Port %s\nListenAddress 127.0.0.1\nHostKey %s\nAuthorizedKeysFile %s\nPidFile %s\nStrictModes no\n"+
		"PasswordAuthentication no\nKbdInteractiveAuthentication no\nUsePAM no\nLogLevel ERROR\n%s\n",
		s.Port, filepath.Join(s.Dir, "host_key"), filepath.Join(s.Dir, "authorized_keys"), filepath.Join(s.Dir, "sshd.pid"), strings.Join(s.extra, "\n"))
	conf := filepath.Join(s.Dir, "sshd_config")
	if err := os.WriteFile(conf, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	s.cmd = exec.Command(SSHDPath(t), "-D", "-e", "-f", conf) // exec-ok: test helper: an sshd for the test, as its own user
	var errb bytes.Buffer
	s.cmd.Stderr = &errb
	if err := s.cmd.Start(); err != nil {
		t.Skipf("gittest: sshd won't start here: %v", err)
	}
	for range 100 {
		if c, err := net.DialTimeout("tcp", "127.0.0.1:"+s.Port, 100*time.Millisecond); err == nil {
			_ = c.Close()
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	s.Stop()
	t.Skipf("gittest: sshd didn't listen: %s", errb.String())
}

// Stop ends the sshd.
func (s *SSHD) Stop() {
	if s.cmd != nil && s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
		_ = s.cmd.Wait()
		s.cmd = nil
	}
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
