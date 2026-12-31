package gitsrc

// sshkeys.go — making an ssh sign-in's key, and the host keys it trusts
// (D296). Post-quantum by default: the key is ssh-mldsa44-ed25519 (OpenSSH
// 10.6's hybrid of ML-DSA-44 and Ed25519) when this server's ssh knows the
// type AND the host lists it among the signature algorithms it accepts
// (server-sig-algs) — a host that doesn't, offered such a key, may stop
// answering instead of refusing it (github.com does), so it is never
// offered one. Otherwise RSA 4096 (on the NSA's interim list, accepted
// everywhere, no elliptic curve), with the reason in a sentence.
//
// Every step runs in the confinement git runs in, with ssh's own tools —
// ssh -Q key, ssh-keyscan, one ssh -v handshake that offers no
// authentication, ssh-keygen — and never hand-rolled key code. What the far
// end says is never shown (D293): only the parsed list of algorithms and
// the host keys, each checked, are taken from it.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
)

// The key types a request may name.
const (
	KeyAuto = "auto"
	KeyPQ   = "mldsa44-ed25519"
	KeyRSA  = "rsa4096"
)

// pqAlg is the post-quantum type's name on the wire: what `ssh -Q key` and
// server-sig-algs say.
const pqAlg = "ssh-mldsa44-ed25519"

// keyComment names the workspace's keys at the host without anything of
// the workspace's own.
const keyComment = "xbin-import"

// The bounds of a step.
const (
	sshStepTimeout = 30 * time.Second
	keyscanMax     = 256 << 10
	maxHostKeys    = 16
	keygenTimeout  = 2 * time.Minute
)

// HostKey is one key an ssh host presented, as a person compares it.
type HostKey struct {
	Type        string `json:"type"`        // ssh-ed25519, ecdsa-sha2-nistp256, ssh-rsa, ssh-mldsa44-ed25519
	Fingerprint string `json:"fingerprint"` // SHA256:<base64>, as ssh-keygen -l prints it
}

// HostKeys are the keys a host presented, and the known_hosts lines that
// trust them.
type HostKeys struct {
	Keys       []HostKey
	KnownHosts []byte
}

// MadeKey is a key made for a host. Private is the secret: the caller seals
// it and zeroes it.
type MadeKey struct {
	Type        string // KeyPQ or KeyRSA
	Why         string // why it isn't post-quantum, a sentence ("" for a post-quantum key)
	Private     []byte // OpenSSH's private key file
	Public      string // the public key line: "<type> <base64> xbin-import"
	Fingerprint string
	Host        HostKeys
}

// NewKey makes a key for the ssh address sshURL (typ KeyAuto, KeyPQ or
// KeyRSA; "" is KeyAuto) and scans the host's keys, which the sign-in
// trusts from then on. It dials the host (keyscan, and the handshake that
// asks which key types it accepts), on the network reach gives the
// address.
func (r *Remote) NewKey(ctx context.Context, sshURL, typ string) (*MadeKey, error) {
	d, network, err := r.sshPlace(ctx, sshURL)
	if err != nil {
		return nil, err
	}
	if typ == "" {
		typ = KeyAuto
	}
	if typ != KeyAuto && typ != KeyPQ && typ != KeyRSA {
		return nil, addrErr("type is " + KeyAuto + ", " + KeyPQ + " or " + KeyRSA + ", not \"" + typ + "\".")
	}
	hk, err := r.scanHostKeys(ctx, d, network)
	if err != nil {
		return nil, err
	}
	out := &MadeKey{Type: KeyRSA, Host: hk}
	if typ != KeyRSA {
		local, err := r.sshKnowsPQ(ctx)
		if err != nil {
			return nil, err
		}
		accepts := false
		if local {
			if accepts, err = r.hostAcceptsPQ(ctx, d, network, hk.KnownHosts); err != nil {
				return nil, err
			}
		}
		switch {
		case local && accepts:
			out.Type = KeyPQ
		case typ == KeyPQ && !local:
			return nil, &Error{Kind: ErrUnreachable, Msg: "This server's ssh is older than 10.6 and can't make or use a post-quantum key: make an RSA key (type rsa4096), or ask the server's admin for OpenSSH 10.6."}
		case typ == KeyPQ:
			return nil, &Error{Kind: ErrUnreachable, Msg: d.Host + " does not accept post-quantum keys yet (it doesn't list " + pqAlg + "): make an RSA key (type rsa4096), or leave the type to xbind."}
		case !local:
			out.Why = "this server's ssh is older than 10.6, which made the post-quantum key type"
		default:
			out.Why = d.Host + " does not accept post-quantum keys yet"
		}
	}
	if err := r.keygen(ctx, out); err != nil {
		return nil, err
	}
	return out, nil
}

// ScanHostKeys is the keys the host of sshURL presents now (a person
// compares them with the trusted ones before trusting them instead).
func (r *Remote) ScanHostKeys(ctx context.Context, sshURL string) (HostKeys, error) {
	d, network, err := r.sshPlace(ctx, sshURL)
	if err != nil {
		return HostKeys{}, err
	}
	return r.scanHostKeys(ctx, d, network)
}

// AcceptsPQ reports whether a post-quantum key would be made for sshURL now:
// this server's ssh knows the type and the host lists it. knownHosts are
// the host keys to trust for the handshake (the sign-in's).
func (r *Remote) AcceptsPQ(ctx context.Context, sshURL string, knownHosts []byte) (bool, error) {
	d, network, err := r.sshPlace(ctx, sshURL)
	if err != nil {
		return false, err
	}
	if local, err := r.sshKnowsPQ(ctx); err != nil || !local {
		return false, err
	}
	return r.hostAcceptsPQ(ctx, d, network, knownHosts)
}

// sshPlace reads an ssh address and the network its runs use (reach's,
// which refuses this server itself unless an admin allows private hosts).
func (r *Remote) sshPlace(ctx context.Context, sshURL string) (Dial, confine.Net, error) {
	d, ok := Dialed(sshURL)
	if !ok || d.Scheme != "ssh" {
		return Dial{}, 0, addrErr("An ssh key is made for an ssh address (git@host:owner/repo.git, ssh://git@host/owner/repo.git): \"" + sshURL + "\" isn't one.")
	}
	if _, err := Parse(sshURL); err != nil {
		return Dial{}, 0, err
	}
	network, err := r.reach(ctx, sshURL)
	if err != nil {
		return Dial{}, 0, err
	}
	return d, network, nil
}

// hostName and port of an ssh Dial: the name as ssh-keyscan takes it (an
// IPv6 address without its brackets) and the port.
func (d Dial) hostPort() (string, string) {
	host, port := d.Host, "22"
	if h, p, err := net.SplitHostPort(d.Host); err == nil {
		host, port = h, p
	}
	return strings.Trim(host, "[]"), port
}

// knownHostsName is how known_hosts names the host: the name alone on
// port 22, [name]:port on another.
func (d Dial) knownHostsName() string {
	host, port := d.hostPort()
	if port == "22" {
		return host
	}
	return "[" + host + "]:" + port
}

// step runs one of ssh's tools, confined, in a directory of its own under
// KeyDir (holding files, the run's input), on network. → stdout and
// stderr, whatever its exit status: the caller reads what it parses.
func (r *Remote) step(ctx context.Context, network confine.Net, files map[string][]byte, writable bool, timeout time.Duration, argv func(dir string) []string) (dir string, stdout, stderr []byte, err error) {
	if r.KeyDir == "" {
		return "", nil, nil, &Error{Kind: ErrUnreachable, err: ErrSignInUnavailable,
			Msg: "xbind has no private directory (its runtime directory) to make an ssh key in: see the server's log."}
	}
	dir, err = newKeyDir(r.KeyDir)
	if err != nil {
		return "", nil, nil, err
	}
	for name, data := range files {
		if err := writeSecretFile(filepath.Join(dir, name), data); err != nil {
			_ = os.RemoveAll(dir)
			return "", nil, nil, err
		}
	}
	// (a sandbox binds Dir at its own path: the tool names files in it as
	// the host does)
	c := confine.Cmd{Argv: argv(dir), Root: r.KeyDir, Dir: dir, ReadOnlyDir: !writable, Net: network, // bind-ok: Root is KeyDir, xbind's private 0700 scratch (SetKeyDir); dir a directory this step made in it
		Timeout: timeout, MaxOutput: keyscanMax, Env: append([]string{"LC_ALL=C"}, r.env...)}
	if dl, ok := ctx.Deadline(); ok && time.Until(dl) < c.Timeout {
		c.Timeout = time.Until(dl)
	}
	runCmd := r.run
	if runCmd == nil {
		runCmd = confine.Run
	}
	res, err := runCmd(ctx, c)
	var ee *confine.ExitError
	if err != nil && !errors.As(err, &ee) {
		_ = os.RemoveAll(dir)
		return "", nil, nil, err
	}
	stderr = res.Stderr
	if ee != nil && len(stderr) == 0 {
		stderr = []byte(ee.Stderr)
	}
	return dir, res.Stdout, stderr, nil
}

// sshKnowsPQ asks this server's ssh — the sandbox image's under isolation —
// whether it knows the post-quantum key type.
func (r *Remote) sshKnowsPQ(ctx context.Context) (bool, error) {
	dir, out, _, err := r.step(ctx, confine.NetNone, nil, false, sshStepTimeout, func(string) []string { return []string{"ssh", "-Q", "key"} })
	if err != nil {
		return false, &Error{Kind: ErrUnreachable, err: err, Msg: "xbind couldn't ask this server's ssh which key types it knows: " + firstLineOf(err.Error())}
	}
	_ = os.RemoveAll(dir)
	return slices.Contains(strings.Fields(string(out)), pqAlg), nil
}

// scanHostKeys is ssh-keyscan of every key type the host offers, each line
// checked and written again by xbind; the far end's other words dropped.
func (r *Remote) scanHostKeys(ctx context.Context, d Dial, network confine.Net) (HostKeys, error) {
	host, port := d.hostPort()
	types := "rsa,ecdsa,ed25519"
	if pq, err := r.sshKnowsPQ(ctx); err == nil && pq {
		types += "," + strings.TrimPrefix(pqAlg, "ssh-")
	}
	dir, out, _, err := r.step(ctx, network, nil, false, sshStepTimeout, func(string) []string {
		return []string{"ssh-keyscan", "-T", "10", "-p", port, "-t", types, "--", host}
	})
	if err != nil {
		return HostKeys{}, &Error{Kind: ErrUnreachable, err: err, Msg: "xbind couldn't ask " + d.Host + " for its ssh host keys: " + firstLineOf(err.Error())}
	}
	_ = os.RemoveAll(dir)
	hk := parseKeyscan(out, d.knownHostsName())
	if len(hk.Keys) == 0 {
		return HostKeys{}, &Error{Kind: ErrUnreachable, Msg: d.Host + " (port " + port + ") presented no ssh host key: check the host's name and port, or try again later."}
	}
	return hk, nil
}

// The algorithms of a host's key, by what they rest on.
var (
	rsaAlgs   = []string{"rsa-sha2-512", "rsa-sha2-256"}
	curveAlgs = []string{"ecdsa-sha2-nistp521", "ecdsa-sha2-nistp384", "ssh-ed25519", "ecdsa-sha2-nistp256"}
)

// hostKeyOrder is the HostKeyAlgorithms of a run that trusts knownHosts: the
// ones this server's ssh asks for by itself, in xbind's order. It is asked
// for its own list (ssh -G) at each run, since it refuses to start with a
// name it doesn't know ("Bad key types"): one older than 10.6 doesn't know
// the post-quantum type, one older than 8.1 not even "^". "" leaves the run
// ssh's own order: when ssh doesn't say, and for a host known by one type of
// key, which ssh asks for first by itself.
func (r *Remote) hostKeyOrder(ctx context.Context, knownHosts []byte) string {
	if known := HostKeysOf(knownHosts); !slices.ContainsFunc(known, func(k HostKey) bool { return k.Type != known[0].Type }) {
		return ""
	}
	dir, out, _, err := r.step(ctx, confine.NetNone, nil, false, sshStepTimeout, func(string) []string {
		return []string{"ssh", "-F", "/dev/null", "-G", "--", "host"}
	})
	if err != nil {
		return ""
	}
	_ = os.RemoveAll(dir)
	for _, line := range strings.Split(string(out), "\n") {
		if own, ok := strings.CutPrefix(line, "hostkeyalgorithms "); ok {
			return orderHostKeys(strings.TrimSpace(own), knownHosts)
		}
	}
	return ""
}

// orderHostKeys puts own, ssh's list, in xbind's order: first the types
// knownHosts has a key of, post-quantum before RSA before the elliptic
// curves, the small ones last (the US statement of 2026-12-30 names Ed25519
// and P-256), then every other one where it was. So a host that has none of
// the keys known any more is refused for its host key, with that sentence,
// not for having no key to offer. An RSA key of less than 2048 bits, which
// old servers still have beside a newer Ed25519 one, is weaker than any
// curve and comes after them, as RSA with SHA-1 does, which only an old ssh
// takes. "" for a list that is none.
//
// This is which key is asked for first, no more: a host that says it has
// Ed25519 alone is taken by that key, if it is the one known, and so is
// somebody who has broken it. Only not asking for it would refuse them.
func orderHostKeys(own string, knownHosts []byte) string {
	algs := strings.Split(own, ",")
	for _, a := range algs {
		if a == "" || strings.Trim(a, "abcdefghijklmnopqrstuvwxyz0123456789@.-") != "" {
			return "" // (the list goes into a shell's command)
		}
	}
	known := map[string]bool{}
	want := []string{pqAlg}
	for _, line := range strings.Split(string(knownHosts), "\n") {
		if f := strings.Fields(line); len(f) == 3 {
			known[f[1]] = true
			if blob, err := base64.StdEncoding.DecodeString(f[2]); err == nil && f[1] == "ssh-rsa" && rsaBits(blob) >= 2048 {
				want = append(want, rsaAlgs...)
			}
		}
	}
	want = slices.Concat(want, curveAlgs, rsaAlgs, []string{"ssh-rsa"})
	var out []string
	add := func(a string) {
		if slices.Contains(algs, a) && !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	for _, a := range want {
		typ := a
		if slices.Contains(rsaAlgs, a) {
			typ = "ssh-rsa" // (a key's type; those are its signatures)
		}
		if known[typ] {
			add(a)
		}
	}
	for _, a := range algs {
		add(a)
	}
	return strings.Join(out, ",")
}

// rsaBits is the size of an ssh-rsa key: its blob is three strings, the
// type, e and n (RFC 4253, 6.6). 0 for one that isn't.
func rsaBits(blob []byte) int {
	var field []byte
	for range 3 {
		if len(blob) < 4 || uint64(binary.BigEndian.Uint32(blob)) > uint64(len(blob)-4) {
			return 0
		}
		end := 4 + int(binary.BigEndian.Uint32(blob))
		field, blob = blob[4:end], blob[end:]
	}
	return new(big.Int).SetBytes(field).BitLen()
}

// parseKeyscan reads ssh-keyscan's lines for name: "<name> <type> <base64>",
// each type one xbind knows and its key what its type says it is; comments
// and every other line are dropped. The known_hosts lines are xbind's own,
// written from what was checked.
func parseKeyscan(out []byte, name string) HostKeys {
	var hk HostKeys
	seen := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) != 3 || f[0] != name || !hostKeyType(f[1]) || seen[f[2]] || len(hk.Keys) == maxHostKeys {
			continue
		}
		blob, err := base64.StdEncoding.DecodeString(f[2])
		if err != nil || wireType(blob) != f[1] {
			continue
		}
		seen[f[2]] = true
		hk.Keys = append(hk.Keys, HostKey{Type: f[1], Fingerprint: fingerprint(blob)})
		hk.KnownHosts = append(hk.KnownHosts, []byte(name+" "+f[1]+" "+f[2]+"\n")...)
	}
	return hk
}

// TrustedKnownHosts reports whether knownHosts is exactly what xbind
// writes for an ssh sign-in of host (an ssh Dial's Host): one line per
// key, the host's own known_hosts name, a type xbind knows and a key of
// that type, at most maxHostKeys — no marker line (@cert-authority,
// @revoked), no pattern, no other host's. What a store reads back is
// checked so before ssh is given it (the review of 2026-12-07).
func TrustedKnownHosts(knownHosts []byte, host string) bool {
	if len(knownHosts) == 0 {
		return false
	}
	return bytes.Equal(parseKeyscan(knownHosts, Dial{Host: host}.knownHostsName()).KnownHosts, knownHosts)
}

// PublicKeyOK reports whether public is a public key line as xbind makes
// one: "<type> <base64> xbin-import", its type keyType's (KeyPQ, KeyRSA)
// and its blob of that type.
func PublicKeyOK(public, keyType string) bool {
	f := strings.Fields(public)
	if len(f) != 3 || f[2] != keyComment || public != strings.Join(f, " ") || len(public) > 8<<10 || KeyTypeOf(public) != keyType {
		return false
	}
	blob, err := base64.StdEncoding.DecodeString(f[1])
	return err == nil && wireType(blob) == f[0]
}

// HostKeysOf is the keys known_hosts lines trust, as a person compares them.
func HostKeysOf(knownHosts []byte) []HostKey {
	var out []HostKey
	for _, line := range strings.Split(string(knownHosts), "\n") {
		f := strings.Fields(line)
		if len(f) != 3 {
			continue
		}
		if blob, err := base64.StdEncoding.DecodeString(f[2]); err == nil {
			out = append(out, HostKey{Type: f[1], Fingerprint: fingerprint(blob)})
		}
	}
	return out
}

func hostKeyType(t string) bool {
	switch t {
	case "ssh-rsa", "ssh-ed25519", "ecdsa-sha2-nistp256", "ecdsa-sha2-nistp384", "ecdsa-sha2-nistp521", pqAlg:
		return true
	}
	return false
}

// wireType is the type name an ssh key blob starts with (RFC 4253 §6.6: a
// string, its length first).
func wireType(blob []byte) string {
	if len(blob) < 4 {
		return ""
	}
	n := binary.BigEndian.Uint32(blob)
	if n == 0 || n > 64 || int(n) > len(blob)-4 {
		return ""
	}
	return string(blob[4 : 4+n])
}

// fingerprint is a key's SHA256 fingerprint as ssh-keygen -l prints it.
func fingerprint(blob []byte) string {
	sum := sha256.Sum256(blob)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}

// hostAcceptsPQ makes one handshake with the host that offers no
// authentication at all, trusting the host keys just scanned, and reads
// the signature algorithms it lists (server-sig-algs). No answer, or no
// such line, is "not listed".
func (r *Remote) hostAcceptsPQ(ctx context.Context, d Dial, network confine.Net, knownHosts []byte) (bool, error) {
	host, port := d.hostPort()
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	user := d.User
	if user == "" {
		user = "git"
	}
	dir, _, said, err := r.step(ctx, network, map[string][]byte{"known_hosts": knownHosts}, false, sshStepTimeout, func(dir string) []string {
		return []string{"ssh", "-v", "-F", "/dev/null", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes",
			"-o", "UserKnownHostsFile=" + filepath.Join(dir, "known_hosts"), "-o", "GlobalKnownHostsFile=/dev/null", "-o", "UpdateHostKeys=no",
			"-o", "PubkeyAuthentication=no", "-o", "PasswordAuthentication=no", "-o", "KbdInteractiveAuthentication=no",
			"-o", "IdentityAgent=none", "-o", "IdentitiesOnly=yes", "-o", "ConnectTimeout=15", "-o", "ControlMaster=no", "-o", "ControlPath=none",
			"--", "ssh://" + user + "@" + host + ":" + port, "true"}
	})
	if err != nil {
		return false, nil // (the step couldn't run: not listed)
	}
	_ = os.RemoveAll(dir)
	return slices.Contains(SigAlgs(said), pqAlg), nil
}

// sigAlgsLine starts the line ssh -v prints of the server-sig-algs
// extension itself.
const sigAlgsLine = "debug1: kex_ext_info_client_parse: server-sig-algs=<"

// SigAlgs reads the list of the first server-sig-algs extension ssh -v
// printed: exact names, so neither a longer name nor a shorter one that
// starts alike is mistaken for another. Only a line that starts as ssh
// prints the extension counts, and only the first: the extension arrives
// with the key exchange, before anything the far end may print as text of
// its own — and its version string and the lines it may send before it are
// printed too, after other words, where "server-sig-algs=<…>" is no list
// (the review of 2026-12-07). (A host may send the extension again after
// authentication; that one adds nothing.)
func SigAlgs(said []byte) []string {
	var out []string
	for _, line := range bytes.Split(said, []byte("\n")) {
		rest, ok := bytes.CutPrefix(bytes.TrimRight(line, "\r"), []byte(sigAlgsLine))
		if !ok {
			continue
		}
		list, _, ok := bytes.Cut(rest, []byte(">"))
		if !ok {
			return nil
		}
		for _, a := range strings.Split(string(list), ",") {
			if a = strings.TrimSpace(a); a != "" && !slices.Contains(out, a) {
				out = append(out, a)
			}
		}
		return out
	}
	return out
}

// keygen makes k's key pair with ssh-keygen in a directory of its own,
// reads both halves and removes the directory.
func (r *Remote) keygen(ctx context.Context, k *MadeKey) error {
	dir, _, _, err := r.step(ctx, confine.NetNone, nil, true, keygenTimeout, func(dir string) []string {
		t := []string{"-t", KeyPQ}
		if k.Type == KeyRSA {
			t = []string{"-t", "rsa", "-b", "4096"}
		}
		return append(append([]string{"ssh-keygen", "-q"}, t...), "-N", "", "-C", keyComment, "-f", filepath.Join(dir, "key"))
	})
	if err != nil {
		return &Error{Kind: ErrUnreachable, err: err, Msg: "xbind couldn't make an ssh key: " + firstLineOf(err.Error())}
	}
	defer os.RemoveAll(dir) // xbind's own (KeyDir): the private half lives on in the vault alone
	priv, perr := os.ReadFile(filepath.Join(dir, "key"))
	pub, uerr := os.ReadFile(filepath.Join(dir, "key.pub"))
	if perr != nil || uerr != nil || len(priv) == 0 {
		clear(priv)
		return &Error{Kind: ErrUnreachable, Msg: "ssh-keygen made no key (" + k.Type + "): this server's ssh may not know that type."}
	}
	f := strings.Fields(string(pub))
	blob, err := base64.StdEncoding.DecodeString(func() string {
		if len(f) >= 2 {
			return f[1]
		}
		return ""
	}())
	if len(f) < 2 || err != nil || wireType(blob) != f[0] {
		clear(priv)
		return &Error{Kind: ErrUnreachable, Msg: "ssh-keygen made a public key xbind can't read."}
	}
	k.Private, k.Public, k.Fingerprint = priv, f[0]+" "+f[1]+" "+keyComment, fingerprint(blob)
	return nil
}

// KeyTypeOf is the request's word for a public key line's type.
func KeyTypeOf(public string) string {
	switch t, _, _ := strings.Cut(public, " "); t {
	case pqAlg:
		return KeyPQ
	case "ssh-rsa":
		return KeyRSA
	default:
		return t
	}
}
