package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// A post-quantum key is registered and logs in, like any other, and the
// connection is agreed on and signed with post-quantum algorithms where the
// client asks for them. A tile built with a Go that has none says so.
func TestPostQuantumKey(t *testing.T) {
	t.Parallel()
	if !postQuantum {
		blob := ssh.Marshal(struct {
			Type string
			Key  []byte
		}{ssh.KeyAlgoMLDSA44Ed25519, make([]byte, 1344)})
		if _, _, err := parseKey(ssh.KeyAlgoMLDSA44Ed25519 + " " + base64.StdEncoding.EncodeToString(blob)); err == nil || !strings.Contains(err.Error(), "Go 1.27 or later") {
			t.Fatalf("built with an older Go: %v", err)
		}
		return
	}
	made, err := ssh.GenerateCompositeKey(ssh.KeyAlgoMLDSA44Ed25519)
	if err != nil {
		t.Fatal(err)
	}
	k, err := ssh.NewSignerFromKey(made)
	if err != nil {
		t.Fatal(err)
	}
	r := newRig(t)
	r.sandbox("alice", "api-dev", shared("*"))
	r.registered("alice", k)
	if ks := r.tile.keysOf("alice"); len(ks) != 1 || ks[0].Type != "ssh-mldsa44-ed25519" {
		t.Fatalf("registered: %+v", ks)
	}
	_, b := r.do("GET", "/me", "alice", "read", nil)
	var me struct{ SSH sshView }
	if err := json.Unmarshal(b, &me); err != nil || !me.SSH.PostQuantum || len(me.SSH.HostKeys) != 2 || me.SSH.HostKeys[0] != *me.SSH.HostKey {
		t.Fatalf("GET /me: %s", b)
	}
	host, _, _, _, err := ssh.ParseAuthorizedKey([]byte(me.SSH.HostKeys[1].PublicKey))
	if err != nil {
		t.Fatal(err)
	}
	c, err := ssh.Dial("tcp", r.sshAddr, &ssh.ClientConfig{User: "api-dev", Auth: []ssh.AuthMethod{ssh.PublicKeys(k)},
		HostKeyAlgorithms: []string{ssh.KeyAlgoMLDSA44Ed25519}, HostKeyCallback: ssh.FixedHostKey(host), Timeout: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if a := c.Conn.(ssh.AlgorithmsConnMetadata).Algorithms(); a.KeyExchange != ssh.KeyExchangeMLKEM768X25519 || a.HostKey != ssh.KeyAlgoMLDSA44Ed25519 {
		t.Errorf("agreed on %s, signed with %s", a.KeyExchange, a.HostKey)
	}
	if out, _, code := run(t, c, "echo in", false, ""); out != "in\n" || code != 0 {
		t.Fatalf("%q %d", out, code)
	}
}

// Every key exchange of the list works, and one hashed with SHA-1 isn't
// taken any more.
func TestKeyExchanges(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	k := r.register("alice")
	dial := func(kex string) error {
		c, err := ssh.Dial("tcp", r.sshAddr, &ssh.ClientConfig{Config: ssh.Config{KeyExchanges: []string{kex}}, User: "x",
			Auth: []ssh.AuthMethod{ssh.PublicKeys(k)}, HostKeyCallback: ssh.FixedHostKey(r.hostPub), Timeout: 10 * time.Second})
		if err == nil {
			c.Close()
		}
		return err
	}
	for _, kex := range keyExchanges {
		if err := dial(kex); err != nil {
			t.Errorf("%s: %v", kex, err)
		}
	}
	for _, kex := range ssh.InsecureAlgorithms().KeyExchanges {
		if err, none := dial(kex), (*ssh.AlgorithmNegotiationError)(nil); !errors.As(err, &none) {
			t.Errorf("%s: %v", kex, err)
		}
	}
}

// OpenSSH, as people have it: one that knows the tile by its Ed25519 key goes
// on without a word, and one that knows the post-quantum key uses that.
func TestOpenSSH(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("ssh"); err != nil {
		t.Skip("no ssh on this machine")
	}
	types, _ := exec.Command("ssh", "-Q", "key").Output()
	pq := postQuantum && slices.Contains(strings.Fields(string(types)), "ssh-mldsa44-ed25519")
	r := newRig(t)
	r.sandbox("alice", "api-dev", shared("*"))
	dir := t.TempDir()
	host, port, _ := net.SplitHostPort(r.sshAddr)
	hostKeys := r.tile.sshView().HostKeys

	for _, tc := range []struct{ key, hostKey string }{{"ed25519", "ssh-ed25519"}, {"rsa", "ssh-ed25519"}, {"mldsa44-ed25519", "ssh-mldsa44-ed25519"}} {
		if tc.key == "mldsa44-ed25519" && !pq {
			t.Logf("not tried: %s (this ssh, or this build, doesn't know it)", tc.key)
			continue
		}
		file := filepath.Join(dir, tc.key)
		if out, err := exec.Command("ssh-keygen", "-q", "-t", tc.key, "-N", "", "-C", "alice@laptop", "-f", file).CombinedOutput(); err != nil {
			t.Skipf("ssh-keygen -t %s: %v: %s", tc.key, err, out)
		}
		pub, err := os.ReadFile(file + ".pub")
		if err != nil {
			t.Fatal(err)
		}
		if st, b := r.do("POST", "/keys", "alice", "read", map[string]any{"publicKey": string(pub)}); st != 201 {
			t.Fatalf("registering %s: %d %s", tc.key, st, b)
		}
		at := slices.IndexFunc(hostKeys, func(k hostKey) bool { return k.Type == tc.hostKey })
		if err := os.WriteFile(file+".hosts", []byte("["+host+"]:"+port+" "+hostKeys[at].PublicKey+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		login := func(command string, more ...string) (string, string, error) {
			ctx, cancel := context.WithTimeout(context.Background(), hangGuard)
			defer cancel()
			cmd := exec.CommandContext(ctx, "ssh", append(more, "-F", "/dev/null", "-i", file, "-p", port, "-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes", "-o", "IdentityAgent=none",
				"-o", "StrictHostKeyChecking=yes", "-o", "UserKnownHostsFile="+file+".hosts", "-o", "GlobalKnownHostsFile=/dev/null",
				"api-dev@"+host, command)...)
			var out, errb bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &errb
			err := cmd.Run()
			return out.String(), errb.String(), err
		}
		if out, said, err := login("echo in"); err != nil || out != "in\n" || said != "" {
			t.Errorf("%s: %v %q, and it said %q", tc.key, err, out, said)
		}
		// (which it used, as it says itself)
		_, said, _ := login("echo in", "-v")
		var used []string
		for _, l := range strings.Split(said, "\n") {
			l = strings.TrimPrefix(strings.TrimSpace(l), "debug1: ")
			if strings.HasPrefix(l, "kex: algorithm: ") || strings.HasPrefix(l, "kex: host key algorithm: ") || strings.HasPrefix(l, "Server accepts key: ") {
				used = append(used, l)
			}
		}
		t.Logf("%s: %s", tc.key, strings.Join(used, "; "))
		if !slices.Contains(used, "kex: host key algorithm: "+tc.hostKey) {
			t.Errorf("%s: not signed with the %s host key:\n%s", tc.key, tc.hostKey, said)
		}
		// one that came by the Ed25519 host key knows both afterwards (the
		// command ends once it does), one that came by the other what it knew.
		// (ssh does this by itself, but for a known_hosts that it is given)
		command, want := "echo in", []string{tc.hostKey}
		if pq && tc.hostKey == "ssh-ed25519" {
			command, want = "until grep -q ssh-mldsa44 '"+file+".hosts'; do sleep 0.02; done", append(want, "ssh-mldsa44-ed25519")
		}
		if _, said, err := login(command, "-o", "UpdateHostKeys=yes"); err != nil || said != "" {
			t.Errorf("%s: %v, and it said %q", tc.key, err, said)
		}
		b, _ := os.ReadFile(file + ".hosts")
		var got []string
		for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			f := strings.Fields(l)
			got = append(got, f[1])
			if !slices.ContainsFunc(hostKeys, func(k hostKey) bool { return k.PublicKey == f[1]+" "+f[2] }) {
				t.Errorf("%s: it knows a key that isn't the tile's: %s", tc.key, l)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: it knows the tile by %v afterwards, want %v", tc.key, got, want)
		}
		// and one that knows both can ask for the post-quantum one alone
		if len(want) == 2 {
			if out, said, err := login("echo in", "-o", "HostKeyAlgorithms=ssh-mldsa44-ed25519"); err != nil || out != "in\n" || said != "" {
				t.Errorf("%s, by the post-quantum host key alone: %v %q, and it said %q", tc.key, err, out, said)
			}
		}
	}
}

// Only OpenSSH is told the host keys: sshd, too, keeps that message from old
// Tera Terms, which can't take it.
func TestOnlyOpenSSHIsTold(t *testing.T) {
	t.Parallel()
	if !postQuantum {
		t.Skip("built with a Go older than 1.27: there is one host key, and nobody is told")
	}
	r := newRig(t)
	k := r.register("alice")
	for version, want := range map[string]bool{"SSH-2.0-OpenSSH_10.6": true, "SSH-2.0-OpenSSH_for_Windows_9.5": true, "SSH-2.0-TTSSH/2.72 Win32": false, "SSH-2.0-PuTTY_Release_0.83": false} {
		nc, err := net.Dial("tcp", r.sshAddr)
		if err != nil {
			t.Fatal(err)
		}
		_ = nc.SetDeadline(time.Now().Add(hangGuard))
		c, chans, reqs, err := ssh.NewClientConn(nc, r.sshAddr, &ssh.ClientConfig{ClientVersion: version, User: "x",
			HostKeyAlgorithms: []string{ssh.KeyAlgoED25519}, HostKeyCallback: ssh.FixedHostKey(r.hostPub), Auth: []ssh.AuthMethod{ssh.PublicKeys(k)}})
		if err != nil {
			t.Fatalf("%s: %v", version, err)
		}
		go func() {
			for ch := range chans {
				_ = ch.Reject(ssh.Prohibited, "")
			}
		}()
		told := make(chan bool, 1)
		go func() {
			said := false
			for q := range reqs {
				said = said || q.Type == hostKeysRequest
			}
			told <- said
		}()
		// (answered after what the tile says by itself at the login)
		if _, _, err := c.SendRequest("nothing@example.com", true, nil); err != nil {
			t.Fatalf("%s: %v", version, err)
		}
		c.Close()
		if got := <-told; got != want {
			t.Errorf("%s: told %v, want %v", version, got, want)
		}
	}
}

// Only the tile's own host keys are proved, each once, in the order asked.
func TestProveHostKeys(t *testing.T) {
	t.Parallel()
	a, b, other := newKey(t), newKey(t), newKey(t)
	ask := func(ks ...ssh.Signer) (out []byte) {
		for _, k := range ks {
			out = append(out, ssh.Marshal(struct{ Key []byte }{k.PublicKey().Marshal()})...)
		}
		return out
	}
	proof := proveHostKeys([]byte("session"), ask(b, a), []ssh.Signer{a, b})
	for _, k := range []ssh.Signer{b, a} {
		var next struct {
			Signature []byte
			Rest      []byte `ssh:"rest"`
		}
		var sig ssh.Signature
		if err := ssh.Unmarshal(proof, &next); err != nil {
			t.Fatal(err)
		}
		if err := ssh.Unmarshal(next.Signature, &sig); err != nil {
			t.Fatal(err)
		}
		signed := ssh.Marshal(struct {
			Name         string
			Session, Key []byte
		}{"hostkeys-prove-00@openssh.com", []byte("session"), k.PublicKey().Marshal()})
		if err := k.PublicKey().Verify(signed, &sig); err != nil {
			t.Error(err)
		}
		proof = next.Rest
	}
	if len(proof) > 0 {
		t.Errorf("%d bytes more", len(proof))
	}
	for name, asked := range map[string][]byte{"another's": ask(a, other), "one twice": ask(a, a), "garbage": []byte("xxxxx"), "nothing": nil} {
		if p := proveHostKeys([]byte("session"), asked, []ssh.Signer{a, b}); p != nil {
			t.Errorf("%s: proved", name)
		}
	}
}
