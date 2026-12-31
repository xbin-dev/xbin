package gitsrc

import (
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The lists of ssh -G, as OpenSSH 7.9, 9.2 and 10.6 print them.
const (
	ssh79  = "ecdsa-sha2-nistp256-cert-v01@openssh.com,ssh-ed25519-cert-v01@openssh.com,ssh-rsa-cert-v01@openssh.com,ecdsa-sha2-nistp256,ecdsa-sha2-nistp384,ecdsa-sha2-nistp521,ssh-ed25519,rsa-sha2-512,rsa-sha2-256,ssh-rsa"
	ssh92  = "ssh-ed25519-cert-v01@openssh.com,rsa-sha2-512-cert-v01@openssh.com,ssh-ed25519,ecdsa-sha2-nistp256,ecdsa-sha2-nistp384,ecdsa-sha2-nistp521,sk-ssh-ed25519@openssh.com,rsa-sha2-512,rsa-sha2-256"
	ssh106 = "ssh-ed25519-cert-v01@openssh.com," + pqAlg + "-cert,ssh-ed25519,ecdsa-sha2-nistp256,ecdsa-sha2-nistp384,ecdsa-sha2-nistp521,rsa-sha2-512,rsa-sha2-256," + pqAlg
)

// Which of a host's keys is asked for first: post-quantum, RSA, then the
// curves, and only among those the sign-in has; the names are the asking
// ssh's own, each of them once.
func TestOrderHostKeys(t *testing.T) {
	t.Parallel()
	known := func(types ...string) []byte {
		var b strings.Builder
		for _, typ := range types {
			b.WriteString("git.example " + typ + " AAAA\n")
		}
		return []byte(b.String())
	}
	all := []string{"ssh-rsa", "ecdsa-sha2-nistp256", "ssh-ed25519", pqAlg}
	for name, tc := range map[string]struct {
		own   string
		known []byte
		first string // what the list begins with
	}{
		"every type":                       {ssh106, known(all...), pqAlg + ",rsa-sha2-512,rsa-sha2-256,ssh-ed25519,ecdsa-sha2-nistp256,ssh-ed25519-cert-v01@openssh.com,"},
		"an ssh from before 10.6":          {ssh92, known(all...), "rsa-sha2-512,rsa-sha2-256,ssh-ed25519,ecdsa-sha2-nistp256,ssh-ed25519-cert-v01@openssh.com,"},
		"one that still takes SHA-1":       {ssh79, known(all...), "rsa-sha2-512,rsa-sha2-256,ssh-ed25519,ecdsa-sha2-nistp256,ssh-rsa,"},
		"Ed25519 alone":                    {ssh106, known("ssh-ed25519"), "ssh-ed25519,ssh-ed25519-cert-v01@openssh.com,"},
		"the large curves before the rest": {ssh92, known("ssh-ed25519", "ecdsa-sha2-nistp384", "ecdsa-sha2-nistp521"), "ecdsa-sha2-nistp521,ecdsa-sha2-nistp384,ssh-ed25519,"},
	} {
		got := orderHostKeys(tc.own, tc.known)
		if !strings.HasPrefix(got, tc.first) {
			t.Errorf("%s: %s\nwant it to begin with %s", name, got, tc.first)
		}
		a, b := strings.Split(got, ","), strings.Split(tc.own, ",")
		slices.Sort(a)
		slices.Sort(b)
		if !slices.Equal(a, b) {
			t.Errorf("%s: other names than ssh's own: %s", name, got)
		}
	}
	for _, own := range []string{"", "ssh-ed25519,", "ssh-ed25519;id", "ssh-ed25519 $(id)"} {
		if got := orderHostKeys(own, known(all...)); got != "" {
			t.Errorf("%q: %q", own, got)
		}
	}
}

// hostKeyLines are the sshd_config lines of an RSA and two ECDSA host keys,
// and of a post-quantum one where this machine's ssh makes those.
func hostKeyLines(t *testing.T) []string {
	t.Helper()
	dir := t.TempDir()
	var out []string
	for _, typ := range [][]string{{"rsa", "-b", "2048"}, {"ecdsa", "-b", "256"}, {"ecdsa", "-b", "384"}, {KeyPQ}} {
		f := filepath.Join(dir, strings.Join(typ, ""))
		if o, err := exec.Command("ssh-keygen", append([]string{"-q", "-N", "", "-f", f, "-t"}, typ...)...).CombinedOutput(); err != nil { // exec-ok: test: a test sshd's host key
			if typ[0] != KeyPQ {
				t.Skipf("ssh-keygen %v: %v: %s", typ, err, o)
			}
			continue
		}
		out = append(out, "HostKey "+f)
	}
	return out
}

// Against a real sshd that has every type of key: a sign-in whose other keys
// are wrong goes through with the one asked for first, one that knows the
// Ed25519 key alone goes on with it, and one that knows no key of the host's
// is refused with the sentence for that.
func TestSSHHostKeyAskedForFirst(t *testing.T) {
	t.Parallel()
	s, other := startSSHD(t, hostKeyLines(t)...), startSSHD(t, hostKeyLines(t)...)
	addr, commit := s.repo(t)
	r := sshRemote(t)
	k, err := r.NewKey(ctx(t), addr, KeyRSA)
	if err != nil {
		t.Fatal(err)
	}
	s.authorize(t, k.Public)
	theirs, err := r.ScanHostKeys(ctx(t), strings.Replace(addr, ":"+s.Port, ":"+other.Port, 1))
	if err != nil {
		t.Fatal(err)
	}
	line := func(known []byte, typ string) string {
		for _, l := range strings.SplitAfter(string(known), "\n") {
			if strings.Contains(l, " "+typ+" ") {
				return strings.Replace(l, "]:"+other.Port+" ", "]:"+s.Port+" ", 1)
			}
		}
		t.Fatalf("no %s in %s", typ, known)
		return ""
	}
	resolve := func(known string) error {
		r.SignIns = keyStore("127.0.0.1:"+s.Port, k, []byte(known))
		res, err := r.Resolve(ctx(t), addr, "")
		if err == nil && res.Version.Commit != commit {
			t.Errorf("%+v", res)
		}
		return err
	}

	first := "ssh-rsa"
	if pq, _ := r.sshKnowsPQ(ctx(t)); pq {
		first = pqAlg
	}
	known := line(k.Host.KnownHosts, first)
	for _, h := range theirs.Keys {
		if h.Type != first {
			known += line(theirs.KnownHosts, h.Type)
		}
	}
	if err := resolve(known); err != nil {
		t.Errorf("its %s key wasn't asked for first: %s", first, said(err))
	}
	if err := resolve(line(k.Host.KnownHosts, "ssh-ed25519")); err != nil {
		t.Errorf("known by its Ed25519 key alone: %s", said(err))
	}
	var ge *Error
	if err := resolve(line(theirs.KnownHosts, "ssh-ed25519")); !errors.As(err, &ge) || !ge.HostKey {
		t.Errorf("another host's key: %v", err)
	}
	// (a host that has no key of a type the sign-in knows, any more)
	alone := startSSHD(t)
	s.Port, addr = alone.Port, strings.Replace(addr, ":"+s.Port, ":"+alone.Port, 1)
	if err := resolve(line(theirs.KnownHosts, "ssh-rsa")); !errors.As(err, &ge) || !ge.HostKey {
		t.Errorf("a host without the type: %v", err)
	}
}
