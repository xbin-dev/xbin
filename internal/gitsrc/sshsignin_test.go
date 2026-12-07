package gitsrc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
)

// The ssh half of D296's tests runs against a real sshd on this machine —
// started as the test's own user on a free high port, with its own host key
// and authorized_keys — and skips, saying so, where there is none.

// testSSHD is one sshd the test started.
type testSSHD struct {
	dir, port, user string
	cmd             *exec.Cmd
	extra           []string // more sshd_config lines
	hostKeyType     string
}

func sshdPath(t *testing.T) string {
	t.Helper()
	for _, p := range []string{"/usr/bin/sshd", "/usr/sbin/sshd"} {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	t.Skip("no sshd on this machine (/usr/bin/sshd, /usr/sbin/sshd): the ssh sign-in tests need one to dial")
	return ""
}

// startSSHD starts an sshd that lets in the keys of authorized (the test's
// user only, as a non-root sshd does) and serves the repositories on disk.
func startSSHD(t *testing.T, extra ...string) *testSSHD {
	t.Helper()
	sshdPath(t)
	for _, tool := range []string{"ssh", "ssh-keygen", "ssh-keyscan"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("no %s on this machine", tool)
		}
	}
	u, err := user.Current()
	if err != nil {
		t.Skip(err)
	}
	s := &testSSHD{dir: t.TempDir(), user: u.Username, extra: extra, hostKeyType: "ed25519"}
	s.newHostKey(t)
	if err := os.WriteFile(filepath.Join(s.dir, "authorized_keys"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s.port = freePort(t)
	s.start(t)
	t.Cleanup(s.stop)
	return s
}

func freePort(t *testing.T) string {
	t.Helper()
	for range 20 {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		_, port, _ := net.SplitHostPort(l.Addr().String())
		_ = l.Close()
		if n, _ := strconv.Atoi(port); n >= 10000 && port != "2222" && port != "8697" && port != "8891" && port != "8893" && port != "9874" {
			return port
		}
	}
	t.Fatal("no free high port")
	return ""
}

func (s *testSSHD) newHostKey(t *testing.T) {
	t.Helper()
	hk := filepath.Join(s.dir, "host_key")
	_ = os.Remove(hk)
	_ = os.Remove(hk + ".pub")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", s.hostKeyType, "-N", "", "-f", hk).CombinedOutput(); err != nil { // exec-ok: test helper: the test sshd's own host key
		t.Fatalf("ssh-keygen: %v: %s", err, out)
	}
}

func (s *testSSHD) start(t *testing.T) {
	t.Helper()
	cfg := fmt.Sprintf("Port %s\nListenAddress 127.0.0.1\nHostKey %s\nAuthorizedKeysFile %s\nPidFile %s\nStrictModes no\n"+
		"PasswordAuthentication no\nKbdInteractiveAuthentication no\nUsePAM no\nLogLevel ERROR\n%s\n",
		s.port, filepath.Join(s.dir, "host_key"), filepath.Join(s.dir, "authorized_keys"), filepath.Join(s.dir, "sshd.pid"), strings.Join(s.extra, "\n"))
	conf := filepath.Join(s.dir, "sshd_config")
	if err := os.WriteFile(conf, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	s.cmd = exec.Command(sshdPath(t), "-D", "-e", "-f", conf) // exec-ok: test helper: an sshd for the test, as its own user
	var errb bytes.Buffer
	s.cmd.Stderr = &errb
	if err := s.cmd.Start(); err != nil {
		t.Skipf("sshd won't start here: %v", err)
	}
	for range 100 {
		if c, err := net.DialTimeout("tcp", "127.0.0.1:"+s.port, 100*time.Millisecond); err == nil {
			_ = c.Close()
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	s.stop()
	t.Skipf("sshd didn't listen: %s", errb.String())
}

func (s *testSSHD) stop() {
	if s.cmd != nil && s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
		_ = s.cmd.Wait()
		s.cmd = nil
	}
}

func (s *testSSHD) authorize(t *testing.T, public string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(s.dir, "authorized_keys"), []byte(public+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// repo is a bare repository on disk with a tile in it, and its ssh address.
func (s *testSSHD) repo(t *testing.T) (string, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "acme", "tiles.git")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	srv := &gittest.Server{Root: filepath.Dir(filepath.Dir(dir))}
	r := srv.Repo(t, "acme/tiles")
	c := r.Commit(t, map[string]string{"xbin.json": `{"title":"x"}` + "\n", "index.html": "<h1>x</h1>\n"})
	return "ssh://" + s.user + "@127.0.0.1:" + s.port + dir, c
}

// sshRemote is a Remote for the test's sshd: private hosts allowed (it is
// this machine), its own key directory, and a store that hands out key.
func sshRemote(t *testing.T) *Remote {
	t.Helper()
	r := New(t.TempDir())
	r.SSHDir = filepath.Join(t.TempDir(), "no-ssh")
	r.PrivateHosts = func() bool { return true }
	if err := r.SetKeyDir(filepath.Join(t.TempDir(), "keys")); err != nil {
		t.Fatal(err)
	}
	return r
}

func keyStore(host string, k *MadeKey, knownHosts []byte) fakeSignIns {
	return func(_ Scope, raw string) (*Auth, string, error) {
		d, ok := Dialed(raw)
		if !ok || d.Host != host || d.Scheme != "ssh" {
			return nil, "", nil
		}
		// a copy per run, as the store hands one out: the run zeroes its own
		return KeyAuth(Ref{ID: "sg_00000000000a", Scope: "tile", Host: host, KeyType: k.Type},
			bytes.Clone(k.Private), bytes.Clone(knownHosts)), "sg_00000000000a", nil
	}
}

// keyDirEmpty fails t when a run's key directory is left in r's KeyDir.
func keyDirEmpty(t *testing.T, r *Remote, when string) {
	t.Helper()
	ents, err := os.ReadDir(r.KeyDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		t.Errorf("%s: %s is left in the key directory", when, e.Name())
	}
}

// covers D296 — an RSA key sign-in: made with ssh-keygen, its host's keys
// scanned and trusted, and a fetch over ssh with it alone; the key file is
// gone once the run is over.
func TestSSHKeySignInRSA(t *testing.T) {
	t.Parallel()
	s := startSSHD(t)
	addr, commit := s.repo(t)
	r := sshRemote(t)
	k, err := r.NewKey(ctx(t), addr, KeyRSA)
	if err != nil {
		t.Fatal(err)
	}
	if k.Type != KeyRSA || !strings.HasPrefix(k.Public, "ssh-rsa ") || !strings.HasSuffix(k.Public, " xbin-import") ||
		!strings.HasPrefix(k.Fingerprint, "SHA256:") || len(k.Host.Keys) == 0 || !bytes.Contains(k.Private, []byte("PRIVATE KEY")) {
		t.Fatalf("%+v", k)
	}
	keyDirEmpty(t, r, "after making the key")
	host := "127.0.0.1:" + s.port

	// not added at the host yet: refused, the sign-in named
	r.SignIns = keyStore(host, k, k.Host.KnownHosts)
	_, err = r.Resolve(ctx(t), addr, "")
	var ge *Error
	if !errors.As(err, &ge) || ge.SignIn == nil || ge.SignIn.ID != "sg_00000000000a" || !strings.Contains(ge.Msg, "refused the key of the ssh sign-in sg_00000000000a") {
		t.Fatalf("a key the host doesn't know: %v", err)
	}
	keyDirEmpty(t, r, "after a refused run")

	s.authorize(t, k.Public)
	var argvs [][]string
	r.run = func(ctx context.Context, c confine.Cmd) (confine.Result, error) {
		argvs = append(argvs, c.Argv)
		return confine.Run(ctx, c)
	}
	res, err := r.Resolve(ctx(t), addr, "")
	if err != nil || res.Version.Commit != commit {
		t.Fatalf("resolve with the key: %+v %v", res, err)
	}
	if _, err := r.Fetch(ctx(t), stage(t, r, key1), res.Source, commit); err != nil {
		t.Fatalf("fetch with the key: %v", err)
	}
	keyDirEmpty(t, r, "after the runs")
	sawCommand := false
	for _, argv := range argvs {
		joined := strings.Join(argv, " ")
		if bytes.Contains([]byte(joined), k.Private[40:80]) {
			t.Errorf("the private key is in an argv: %q", argv)
		}
		if strings.Contains(joined, "core.sshCommand=ssh -F /dev/null") && strings.Contains(joined, "IdentitiesOnly=yes") &&
			strings.Contains(joined, "IdentityAgent=none") && strings.Contains(joined, "IdentityFile="+r.KeyDir+"/run-") {
			sawCommand = true
		}
	}
	if !sawCommand {
		t.Errorf("no run had the sign-in's ssh command: %q", argvs)
	}
}

// covers D296 — post-quantum by default: where this machine's ssh and the
// host both know ssh-mldsa44-ed25519, the key is one, and it fetches.
func TestSSHKeySignInPostQuantum(t *testing.T) {
	t.Parallel()
	if out, err := exec.Command("ssh", "-Q", "key").Output(); err != nil || !slices.Contains(strings.Fields(string(out)), pqAlg) { // exec-ok: test: does this machine's ssh know the type
		t.Skip("this machine's ssh doesn't know " + pqAlg + " (OpenSSH 10.6 does)")
	}
	s := startSSHD(t)
	addr, commit := s.repo(t)
	r := sshRemote(t)
	k, err := r.NewKey(ctx(t), addr, "")
	if err != nil {
		t.Fatal(err)
	}
	if k.Type != KeyPQ || k.Why != "" || !strings.HasPrefix(k.Public, pqAlg+" ") {
		t.Fatalf("auto made %s (%q): %s", k.Type, k.Why, k.Public)
	}
	s.authorize(t, k.Public)
	r.SignIns = keyStore("127.0.0.1:"+s.port, k, k.Host.KnownHosts)
	res, err := r.Resolve(ctx(t), addr, "")
	if err != nil || res.Version.Commit != commit {
		t.Fatalf("%+v %v", res, err)
	}
	keyDirEmpty(t, r, "after the run")
}

// covers D296 — a host whose accepted algorithms leave the post-quantum
// type out gets RSA, with the sentence that says why; asked for by name,
// the post-quantum key is refused rather than made for a host that won't
// take it.
func TestSSHKeyHostWithoutPostQuantum(t *testing.T) {
	t.Parallel()
	s := startSSHD(t, "PubkeyAcceptedAlgorithms rsa-sha2-512,rsa-sha2-256,ssh-ed25519")
	addr, commit := s.repo(t)
	r := sshRemote(t)
	k, err := r.NewKey(ctx(t), addr, KeyAuto)
	if err != nil {
		t.Fatal(err)
	}
	host := "127.0.0.1:" + s.port
	local, _ := r.sshKnowsPQ(ctx(t))
	wantWhy := host + " does not accept post-quantum keys yet"
	if !local {
		wantWhy = "this server's ssh is older than 10.6, which made the post-quantum key type"
	}
	if k.Type != KeyRSA || k.Why != wantWhy {
		t.Fatalf("auto: %s %q, want rsa4096 %q", k.Type, k.Why, wantWhy)
	}
	s.authorize(t, k.Public)
	r.SignIns = keyStore(host, k, k.Host.KnownHosts)
	if res, err := r.Resolve(ctx(t), addr, ""); err != nil || res.Version.Commit != commit {
		t.Fatalf("%+v %v", res, err)
	}
	if local {
		if _, err := r.NewKey(ctx(t), addr, KeyPQ); err == nil || !strings.Contains(err.Error(), "does not accept post-quantum keys yet") {
			t.Errorf("a post-quantum key by name for a host that doesn't take it: %v", err)
		}
	}
	keyDirEmpty(t, r, "after the runs")
}

// covers D296 — a host key that changed is refused, with its own marker;
// the keys it presents now are shown, and trusting them lets the runs go on.
func TestSSHHostKeyChanged(t *testing.T) {
	t.Parallel()
	s := startSSHD(t)
	addr, commit := s.repo(t)
	r := sshRemote(t)
	k, err := r.NewKey(ctx(t), addr, KeyRSA)
	if err != nil {
		t.Fatal(err)
	}
	s.authorize(t, k.Public)
	host := "127.0.0.1:" + s.port
	r.SignIns = keyStore(host, k, k.Host.KnownHosts)
	if _, err := r.Resolve(ctx(t), addr, ""); err != nil {
		t.Fatal(err)
	}
	// the host gets another key
	s.stop()
	s.newHostKey(t)
	s.start(t)
	_, err = r.Resolve(ctx(t), addr, "")
	var ge *Error
	if !errors.As(err, &ge) || !ge.HostKey || ge.SignIn == nil || !strings.Contains(ge.Msg, "isn't one the ssh sign-in sg_00000000000a trusts") {
		t.Fatalf("a changed host key: %v", err)
	}
	keyDirEmpty(t, r, "after the refused run")
	now, err := r.ScanHostKeys(ctx(t), addr)
	if err != nil || len(now.Keys) == 0 || now.Keys[0].Fingerprint == k.Host.Keys[0].Fingerprint {
		t.Fatalf("the keys it has now: %+v %v (before %+v)", now, err, k.Host.Keys)
	}
	if got := HostKeysOf(now.KnownHosts); len(got) != len(now.Keys) || got[0] != now.Keys[0] {
		t.Errorf("HostKeysOf: %+v, want %+v", got, now.Keys)
	}
	r.SignIns = keyStore(host, k, now.KnownHosts)
	if res, err := r.Resolve(ctx(t), addr, ""); err != nil || res.Version.Commit != commit {
		t.Fatalf("after trusting the new keys: %+v %v", res, err)
	}
}

// covers D296 — a run that is killed leaves no key behind, and what a crash
// of xbind itself left (no deferred removal ran) is gone at the next start.
func TestSSHKeyLeftNowhere(t *testing.T) {
	t.Parallel()
	s := startSSHD(t)
	addr, _ := s.repo(t)
	r := sshRemote(t)
	k, err := r.NewKey(ctx(t), addr, KeyRSA)
	if err != nil {
		t.Fatal(err)
	}
	s.authorize(t, k.Public)
	r.SignIns = keyStore("127.0.0.1:"+s.port, k, k.Host.KnownHosts)
	c, cancel := context.WithCancel(ctx(t))
	var keyFile string
	r.run = func(ctx context.Context, cmd confine.Cmd) (confine.Result, error) {
		for _, a := range cmd.Argv {
			if i := strings.Index(a, "IdentityFile="); i >= 0 {
				keyFile = strings.Fields(a[i+len("IdentityFile="):])[0]
			}
		}
		if _, err := os.Stat(keyFile); keyFile == "" || err != nil {
			t.Errorf("the key isn't there while the run runs: %q %v", keyFile, err)
		}
		cancel() // killed: the deadline, xbind stopping
		return confine.Run(ctx, cmd)
	}
	if _, err := r.Resolve(c, addr, ""); err == nil {
		t.Fatal("a killed run answered")
	}
	if _, err := os.Stat(keyFile); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the key outlived a killed run: %v", err)
	}
	keyDirEmpty(t, r, "after a killed run")

	// a crash's leftover: a run directory with a key, nobody to remove it
	left := filepath.Join(r.KeyDir, "run-0123456789abcdef")
	if err := os.Mkdir(left, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeSecretFile(filepath.Join(left, "key"), k.Private); err != nil {
		t.Fatal(err)
	}
	again := New(r.Root)
	if err := again.SetKeyDir(r.KeyDir); err != nil { // the next start
		t.Fatal(err)
	}
	if _, err := os.Stat(left); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a crash's key survived the next start: %v", err)
	}
	if fi, err := os.Stat(again.KeyDir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("the key directory after the sweep: %v %v", fi, err)
	}
}

// covers D296 — the key directory: xbind's own, plain characters only.
func TestSetKeyDir(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	r := New(base)
	if err := r.SetKeyDir(filepath.Join(base, "with space", "keys"), "relative/keys", filepath.Join(base, "ok", "keys")); err != nil {
		t.Fatal(err)
	}
	if r.KeyDir != filepath.Join(base, "ok", "keys") {
		t.Errorf("KeyDir = %q", r.KeyDir)
	}
	open := filepath.Join(base, "open")
	if err := os.Mkdir(open, 0o777); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(open, 0o777)
	if err := New(base).SetKeyDir(filepath.Join(open, "keys")); err == nil {
		t.Error("a key directory in a directory others can write was taken")
	}
	// without one, a key run says so instead of using anything else
	r = New(base)
	r.PrivateHosts = func() bool { return true }
	r.SignIns = keyStore("127.0.0.1:1", &MadeKey{Type: KeyRSA, Private: []byte("k")}, nil)
	_, err := r.Resolve(ctx(t), "ssh://git@127.0.0.1:1/srv/x.git", "")
	if !errors.Is(err, ErrSignInUnavailable) || !strings.Contains(err.Error(), "no private directory") {
		t.Errorf("%v", err)
	}
}

// covers D296 — server-sig-algs as ssh -v prints it, from the lists hosts
// sent on 2026-12-07 (as the round's facts describe them): only the exact
// name counts, every occurrence in a handshake is read.
func TestSigAlgs(t *testing.T) {
	t.Parallel()
	line := func(list string) string {
		return "debug1: kex_ext_info_client_parse: server-sig-algs=<" + list + ">\n"
	}
	github := "ssh-ed25519-cert-v01@openssh.com,ecdsa-sha2-nistp521-cert-v01@openssh.com,ecdsa-sha2-nistp384-cert-v01@openssh.com," +
		"ecdsa-sha2-nistp256-cert-v01@openssh.com,sk-ssh-ed25519-cert-v01@openssh.com,sk-ecdsa-sha2-nistp256-cert-v01@openssh.com," +
		"rsa-sha2-512-cert-v01@openssh.com,rsa-sha2-256-cert-v01@openssh.com,ssh-rsa-cert-v01@openssh.com,sk-ssh-ed25519@openssh.com," +
		"sk-ecdsa-sha2-nistp256@openssh.com,ssh-ed25519,ecdsa-sha2-nistp521,ecdsa-sha2-nistp384,ecdsa-sha2-nistp256,rsa-sha2-512,rsa-sha2-256,ssh-rsa"
	bitbucket := "ssh-ed25519,ecdsa-sha2-nistp256,ecdsa-sha2-nistp384,ecdsa-sha2-nistp521,rsa-sha2-512,rsa-sha2-256,ssh-rsa"
	gitlab := "ssh-ed25519,ecdsa-sha2-nistp256,ecdsa-sha2-nistp384,ecdsa-sha2-nistp521,sk-ssh-ed25519@openssh.com," +
		"sk-ecdsa-sha2-nistp256@openssh.com,rsa-sha2-512,rsa-sha2-256,ssh-rsa,ssh-mldsa-44,ssh-mldsa-65,ssh-mldsa-87"
	codeberg := "ssh-ed25519,ecdsa-sha2-nistp256,ecdsa-sha2-nistp384,ecdsa-sha2-nistp521,sk-ssh-ed25519@openssh.com," +
		"sk-ecdsa-sha2-nistp256@openssh.com,rsa-sha2-512,rsa-sha2-256,ssh-mldsa44-ed25519,webauthn-sk-ecdsa-sha2-nistp256@openssh.com"
	for name, tc := range map[string]struct {
		said string
		pq   bool
	}{
		"github.com":               {"debug1: Authenticating to github.com:22 as 'git'\n" + line(github) + "debug1: Authentications that can continue: publickey\n", false},
		"bitbucket.org":            {line(bitbucket), false},
		"gitlab.com":               {line(gitlab), false}, // plain ML-DSA, another draft: not the hybrid
		"codeberg.org":             {line(codeberg) + "debug1: SSH2_MSG_SERVICE_ACCEPT received\n" + line(codeberg), true},
		"twice, the second has it": {line(bitbucket) + line(bitbucket+","+pqAlg), true},
		"a cert alone":             {line("ssh-ed25519," + pqAlg + "-cert"), false},
		"a longer name":            {line("x" + pqAlg + ",ssh-ed25519"), false},
		"no such line":             {"debug1: Connection established.\nConnection closed by 127.0.0.1 port 22\n", false},
		"cut short":                {"debug1: kex_ext_info_client_parse: server-sig-algs=<ssh-ed25519," + pqAlg, false},
	} {
		got := SigAlgs([]byte(tc.said))
		if slices.Contains(got, pqAlg) != tc.pq {
			t.Errorf("%s: %v, want post-quantum %v", name, got, tc.pq)
		}
	}
	if got := SigAlgs([]byte(line(codeberg) + line(codeberg))); len(got) != 10 {
		t.Errorf("a list sent twice reads as %d names", len(got))
	}
}

// covers D296 — what ssh-keyscan prints is taken key by key, each checked;
// the host's banner, other hosts' lines and malformed keys are dropped.
func TestParseKeyscan(t *testing.T) {
	t.Parallel()
	ed := "AAAAC3NzaC1lZDI1NTE5AAAAIOVR1c2Nu0OUCJRxHCmm7ZqX5Hf2W0z3FQ+Kp4F4eWdM"
	out := "# 127.0.0.1:2200 SSH-2.0-OpenSSH_10.6 db_password=hunter2\n" +
		"[127.0.0.1]:2200 ssh-ed25519 " + ed + "\n" +
		"[127.0.0.1]:2200 ssh-ed25519 " + ed + "\n" + // the same twice
		"[127.0.0.1]:2200 ssh-rsa " + ed + "\n" + // a blob of another type
		"[evil.example]:2200 ssh-ed25519 " + ed + "\n" +
		"[127.0.0.1]:2200 ssh-dss AAAAB3NzaC1kc3MAAACB\n" +
		"[127.0.0.1]:2200 ssh-ed25519 !!!notbase64\n"
	hk := parseKeyscan([]byte(out), "[127.0.0.1]:2200")
	if len(hk.Keys) != 1 || hk.Keys[0].Type != "ssh-ed25519" || string(hk.KnownHosts) != "[127.0.0.1]:2200 ssh-ed25519 "+ed+"\n" {
		t.Errorf("%+v %q", hk.Keys, hk.KnownHosts)
	}
	if strings.Contains(string(hk.KnownHosts), "hunter2") {
		t.Error("the far end's words are kept")
	}
}
