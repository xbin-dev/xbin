package gitsrc

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/xbin-dev/xbin/internal/confine"
)

// The lists of ssh -G, as OpenSSH 7.9, 9.2 and 10.6 print them.
const (
	ssh79  = "ecdsa-sha2-nistp256-cert-v01@openssh.com,ssh-ed25519-cert-v01@openssh.com,ssh-rsa-cert-v01@openssh.com,ecdsa-sha2-nistp256,ecdsa-sha2-nistp384,ecdsa-sha2-nistp521,ssh-ed25519,rsa-sha2-512,rsa-sha2-256,ssh-rsa"
	ssh92  = "ssh-ed25519-cert-v01@openssh.com,rsa-sha2-512-cert-v01@openssh.com,ssh-ed25519,ecdsa-sha2-nistp256,ecdsa-sha2-nistp384,ecdsa-sha2-nistp521,sk-ssh-ed25519@openssh.com,rsa-sha2-512,rsa-sha2-256"
	ssh106 = "ssh-ed25519-cert-v01@openssh.com," + pqAlg + "-cert,ssh-ed25519,ecdsa-sha2-nistp256,ecdsa-sha2-nistp384,ecdsa-sha2-nistp521,rsa-sha2-512,rsa-sha2-256," + pqAlg
)

// knownAs is known_hosts for a host known by keys of these types; "rsa1024"
// is a small RSA key, "ssh-rsa" one of 2048 bits.
func knownAs(types ...string) []byte {
	var b strings.Builder
	for _, typ := range types {
		n := bytes.Repeat([]byte{0xc1}, 256)
		if typ == "rsa1024" {
			typ, n = "ssh-rsa", n[:128]
		}
		var blob []byte
		for _, field := range [][]byte{[]byte(typ), {1, 0, 1}, append([]byte{0}, n...)} {
			blob = append(binary.BigEndian.AppendUint32(blob, uint32(len(field))), field...)
		}
		b.WriteString("git.example " + typ + " " + base64.StdEncoding.EncodeToString(blob) + "\n")
	}
	return []byte(b.String())
}

// Which of a host's keys is asked for first: post-quantum, RSA, then the
// curves, and only among those the sign-in has; the names are the asking
// ssh's own, each of them once.
func TestOrderHostKeys(t *testing.T) {
	t.Parallel()
	known, all := knownAs, []string{"ssh-rsa", "ecdsa-sha2-nistp256", "ssh-ed25519", pqAlg}
	for name, tc := range map[string]struct {
		own   string
		known []byte
		first string // what the list begins with
	}{
		"every type":                       {ssh106, known(all...), pqAlg + ",rsa-sha2-512,rsa-sha2-256,ssh-ed25519,ecdsa-sha2-nistp256,ssh-ed25519-cert-v01@openssh.com,"},
		"an ssh from before 10.6":          {ssh92, known(all...), "rsa-sha2-512,rsa-sha2-256,ssh-ed25519,ecdsa-sha2-nistp256,ssh-ed25519-cert-v01@openssh.com,"},
		"one that still takes SHA-1":       {ssh79, known(all...), "rsa-sha2-512,rsa-sha2-256,ssh-ed25519,ecdsa-sha2-nistp256,ssh-rsa,"},
		"a small RSA key after the curves": {ssh79, known("rsa1024", "ecdsa-sha2-nistp256", "ssh-ed25519"), "ssh-ed25519,ecdsa-sha2-nistp256,rsa-sha2-512,rsa-sha2-256,ssh-rsa,"},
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

// A host known by one type of key is left to ssh, which asks for that one.
func TestOneTypeOfHostKey(t *testing.T) {
	t.Parallel()
	r := sshRemote(t)
	r.run = func(context.Context, confine.Cmd) (confine.Result, error) {
		t.Error("ssh was asked for its list")
		return confine.Result{}, errors.New("not here")
	}
	for _, known := range [][]byte{nil, knownAs("ssh-ed25519"), knownAs("rsa1024", "ssh-rsa")} {
		if got := r.hostKeyOrder(ctx(t), known); got != "" {
			t.Errorf("%s: %s", known, got)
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
// are wrong goes through with the one asked for first; so does, at its second
// run, one of a host that has changed all of them but its Ed25519 key; one
// that knows the Ed25519 key alone goes on with it, and one that knows no key
// of the host's is refused with the sentence for that.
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
	var gitRuns atomic.Int32
	r.run = func(ctx context.Context, c confine.Cmd) (confine.Result, error) {
		if c.Argv[0] == "git" {
			gitRuns.Add(1)
		}
		return confine.Run(ctx, c)
	}
	resolve := func(known string) error {
		gitRuns.Store(0)
		r.SignIns = keyStore("127.0.0.1:"+s.Port, k, []byte(known))
		res, err := r.Resolve(ctx(t), addr, "")
		if err == nil && res.Version.Commit != commit {
			t.Errorf("%+v", res)
		}
		return err
	}

	// others is the wrong key of every type but one
	others := func(but string) (known string) {
		for _, h := range theirs.Keys {
			if h.Type != but {
				known += line(theirs.KnownHosts, h.Type)
			}
		}
		return known
	}
	first := "ssh-rsa"
	if pq, _ := r.sshKnowsPQ(ctx(t)); pq {
		first = pqAlg
	}
	if err := resolve(line(k.Host.KnownHosts, first) + others(first)); err != nil {
		t.Errorf("its %s key wasn't asked for first: %s", first, said(err))
	}
	once := gitRuns.Load()
	if err := resolve(line(k.Host.KnownHosts, "ssh-ed25519") + others("ssh-ed25519")); err != nil || gitRuns.Load() != 2*once {
		t.Errorf("it has changed all of its keys but one: %s, after %d runs (%d where none changed)", said(err), gitRuns.Load(), once)
	}
	if err := resolve(line(k.Host.KnownHosts, "ssh-ed25519")); err != nil {
		t.Errorf("known by its Ed25519 key alone: %s", said(err))
	}
	var ge *Error
	for name, known := range map[string]string{"another host's key": line(theirs.KnownHosts, "ssh-ed25519"), "another host's keys": others("")} {
		if err := resolve(known); !errors.As(err, &ge) || !ge.HostKey {
			t.Errorf("%s: %v", name, err)
		}
	}
	// (a host that has no key of a type the sign-in knows, any more)
	alone := startSSHD(t)
	s.Port, addr = alone.Port, strings.Replace(addr, ":"+s.Port, ":"+alone.Port, 1)
	if err := resolve(line(theirs.KnownHosts, "ssh-rsa")); !errors.As(err, &ge) || !ge.HostKey {
		t.Errorf("a host without the type: %v", err)
	}
}
