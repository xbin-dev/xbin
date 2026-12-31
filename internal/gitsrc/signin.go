package gitsrc

// signin.go — how a run that talks to a repository gets a sign-in the
// workspace keeps (D296): a user name and a token over https, or an ssh key
// xbind made. The secret lives in internal/gitauth, sealed under the vault
// barrier; who a run is for travels in its context (WithScope), never the
// secret. Remote.git asks Remote.SignIns once, with the address that run
// dials, at the one place a run that talks to a remote starts — no other
// code path attaches a credential, and a run that dials nothing never has
// one. What the store hands out (an *Auth) lives for that run alone:
//
//   - A token reaches git through a credential helper scoped to the https
//     host it was made for (credential.https://<host>.helper), which prints
//     two environment variables of that run. Nothing secret is in git's
//     argv; an address of any other scheme or host gets nothing, so a
//     redirect to another host, or an http:// or git:// address, never
//     carries it. What git printed is scrubbed of every spelling of the
//     secret before anything reads it (a second line of defence: a server
//     that echoes the Authorization header back says it in its error page).
//   - An ssh key is written, with the host keys its sign-in trusts, into a
//     directory of its own under KeyDir — xbind's private scratch, 0700,
//     memory-backed where the daemon has a runtime directory — for that run
//     alone, and removed when it ends; what a crash left is removed at the
//     next start (SetKeyDir). ssh reads no configuration and offers that key
//     alone, trusts those host keys alone, and asks no agent.
//
// A run with no sign-in behaves as before D296: https anonymous, ssh with
// the daemon's own ~/.ssh.

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// Scope is who a run is for: the tile whose import it serves, or the
// sign-in a request named (a draft before the tile exists, or the tile's
// own). The store decides from it, and from the address dialed, which
// sign-in the run gets (internal/gitauth).
type Scope struct {
	Tile   string
	SignIn string
}

type scopeKey struct{}

// WithScope is ctx for runs on behalf of s.
func WithScope(ctx context.Context, s Scope) context.Context {
	return context.WithValue(ctx, scopeKey{}, s)
}

// ScopeOf is who ctx's runs are for (zero: nobody in particular — only a
// workspace sign-in can fit).
func ScopeOf(ctx context.Context) Scope {
	s, _ := ctx.Value(scopeKey{}).(Scope)
	return s
}

// The kinds of sign-in.
const (
	KindToken = "token" // a user name and a token or password, over https
	KindSSH   = "ssh"   // a key pair xbind made
)

// SignIns is the store of the workspace's sign-ins (*gitauth.Store). Use
// answers the sign-in a run for s that dials url gets — nil when none
// fits — and its id; an error when one fits and can't be had now (the
// vault sealed): the run then fails with the store's sentence.
type SignIns interface {
	Use(s Scope, url string) (*Auth, string, error)
}

// Auth is one run's credential: what it is for, and the secret, which
// leaves this package only into the run it was handed to.
type Auth struct {
	Ref               // what a sentence may name
	secret     []byte // the token, or the private key (OpenSSH's own file format)
	knownHosts []byte // ssh: the host keys the sign-in trusts, known_hosts lines
	keyOrder   string // ssh: which of them this run asks for first (hostKeyOrder), "" for ssh's own order
}

// Ref is a sign-in as a sentence or an answer names it: never its secret.
type Ref struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Scope    string `json:"scope"`
	Host     string `json:"host"`
	Username string `json:"username,omitempty"` // a token's user name
	KeyType  string `json:"keyType,omitempty"`  // an ssh key's type
}

// TokenAuth is a token sign-in's credential for one run.
func TokenAuth(ref Ref, token []byte) *Auth {
	ref.Kind = KindToken
	return &Auth{Ref: ref, secret: token}
}

// KeyAuth is an ssh sign-in's credential for one run: the private key and
// the known_hosts lines of the host keys it trusts.
func KeyAuth(ref Ref, key, knownHosts []byte) *Auth {
	ref.Kind = KindSSH
	return &Auth{Ref: ref, secret: key, knownHosts: knownHosts}
}

// wipe zeroes the secret's bytes: the run is over.
func (a *Auth) wipe() {
	clear(a.secret)
	clear(a.knownHosts)
	a.secret, a.knownHosts = nil, nil
}

// words names the sign-in in a sentence: "the token sign-in of ana" / "the
// ssh sign-in sg_…".
func (r Ref) words() string {
	if r.Kind == KindToken {
		return "the token sign-in of " + r.Username
	}
	return "the ssh sign-in " + r.ID
}

// Dial is the place a run dials, as a sign-in is matched against it.
type Dial struct {
	Scheme string // https, http, git or ssh
	Host   string // lower case, with ":port" when the port isn't the scheme's own
	Path   string // the repository's path: no leading "/", no ".git" at its end
	User   string // ssh's user, "" for none
}

var defaultPorts = map[string]string{"https": "443", "http": "80", "ssh": "22", "git": "9418"}

// Dialed reads an address as Parse makes them (a URL, or ssh's
// user@host:path) with ReadHost, the one reader of a host every rule uses:
// the sign-in a run gets is chosen by the host its rule judged.
func Dialed(raw string) (Dial, bool) {
	h, err := ReadHost(raw)
	if err != nil {
		return Dial{}, false
	}
	d := Dial{Scheme: h.Scheme, User: h.User, Host: h.Name, Path: h.Path}
	if strings.Contains(d.Host, ":") {
		d.Host = "[" + d.Host + "]"
	}
	if h.Port != "" && h.Port != defaultPorts[d.Scheme] {
		d.Host += ":" + h.Port
	}
	d.Path = strings.TrimSuffix(strings.Trim(d.Path, "/"), ".git")
	return d, true
}

// KindFor is the kind of sign-in an address of scheme takes: a token over
// https, a key over ssh, none over http or git (nothing there would keep
// it from anyone on the path).
func KindFor(scheme string) string {
	switch scheme {
	case "https":
		return KindToken
	case "ssh":
		return KindSSH
	}
	return ""
}

// ErrSignInUnavailable comes with ErrUnreachable for a run that has a
// sign-in it can't use now: the vault is sealed (an admin unseals it), or
// the store couldn't be read. Nothing was dialed; the repository is as it
// was, and so is the source.
var ErrSignInUnavailable = errors.New("a sign-in this import uses can't be used now")

// NeedsSignIn says a sign-in could help: git was refused, or found
// nothing, at Host (a missing repository and a private one look the same),
// for the repository at Prefix (its path, without the host). Kinds are the
// kinds that address takes.
type NeedsSignIn struct {
	Host   string   `json:"host"`
	Prefix string   `json:"prefix"`
	Kinds  []string `json:"kinds"`
}

func needsSignIn(rawURL string) *NeedsSignIn {
	d, ok := Dialed(rawURL)
	if !ok || KindFor(d.Scheme) == "" {
		return nil
	}
	return &NeedsSignIn{Host: d.Host, Prefix: d.Path, Kinds: []string{KindFor(d.Scheme)}}
}

// signInRun is a failed run's error that had a sign-in: unreachable()
// says it was refused, naming it, never its secret.
type signInRun struct {
	err      error
	ref      Ref
	keyOrder string // the run's (Auth)
}

func (e *signInRun) Error() string { return e.err.Error() }
func (e *signInRun) Unwrap() error { return e.err }

func usedSignIn(err error) (Ref, bool) {
	var s *signInRun
	if errors.As(err, &s) {
		return s.ref, true
	}
	return Ref{}, false
}

// The environment variables a token run's credential helper prints, and
// where an ssh run's key directory is bound inside a sandbox.
const (
	envUser   = "XBIN_GIT_SIGNIN_USER"
	envSecret = "XBIN_GIT_SIGNIN_TOKEN"
	keyMount  = "/run/xbin-git-signin"
)

// helperScript prints the run's user name and token to git's "get", and
// nothing for "store" or "erase": printf of the two variables, so nothing
// in the token is read as anything but data (a token is one line without
// control characters: internal/gitauth). It names the variables, never
// their values.
const helperScript = `!f() { test "$1" = get || return 0; printf 'username=%s\npassword=%s\n' "$` + envUser + `" "$` + envSecret + `"; }; f`

// signIn asks the store for the sign-in of a run that dials rawURL, for
// the scope ctx carries. nil: none (or no store).
func (r *Remote) signIn(ctx context.Context, rawURL string) (*Auth, error) {
	if r.SignIns == nil {
		return nil, nil
	}
	a, _, err := r.SignIns.Use(ScopeOf(ctx), rawURL)
	if err != nil {
		return nil, &Error{Kind: ErrUnreachable, err: fmt.Errorf("%w: %w", ErrSignInUnavailable, err), Msg: strings.TrimSpace(firstLineOf(err.Error()))}
	}
	if a == nil {
		return nil, nil
	}
	d, ok := Dialed(rawURL)
	if !ok || KindFor(d.Scheme) != a.Kind || d.Host != a.Host || len(a.secret) == 0 {
		// the store's word is checked here once more: a token never goes
		// over anything but https to the host it was made for, a key never
		// to another host
		a.wipe()
		return nil, nil
	}
	return a, nil
}

// attach gives c (whose argv's -c pairs end at at) the credential of a. →
// what to do once the run is over: remove the key directory, zero the
// secret.
func (r *Remote) attach(c *confine.Cmd, at int, a *Auth, plan dialPlan, rawURL string) (done func(), err error) {
	network := plan.net
	var extra []string
	done = a.wipe
	switch a.Kind {
	case KindToken:
		extra = []string{"-c", "credential.https://" + a.Host + ".helper=" + helperScript}
		c.Env = append(c.Env, envUser+"="+a.Username, envSecret+"="+string(a.secret))
	case KindSSH:
		dir, err := r.keyRun(a)
		if err != nil {
			a.wipe()
			return nil, err
		}
		done = func() {
			_ = os.RemoveAll(dir) // xbind's own (KeyDir): the key goes with the run
			a.wipe()
		}
		in := dir
		if network != confine.NetNone && r.isIsolated() {
			c.Binds = append(c.Binds, sandbox.Bind{Src: dir, Dst: keyMount, RO: true}) // bind-ok: a directory this run made under KeyDir, xbind's private 0700 scratch (SetKeyDir) — no sandbox can rename an entry on its path
			in = keyMount
		}
		pinAddr, alias, _ := plan.sshPin(rawURL) // the address judged, the host keys under the host's name (pins.go)
		extra = []string{"-c", "core.sshCommand=" + sshCommand(filepath.Join(in, "key"), filepath.Join(in, "known_hosts"), pinAddr, alias, a.keyOrder)}
	default:
		a.wipe()
		return nil, fmt.Errorf("gitsrc: a sign-in of kind %q", a.Kind)
	}
	argv := make([]string, 0, len(c.Argv)+len(extra))
	argv = append(append(append(argv, c.Argv[:at]...), extra...), c.Argv[at:]...)
	c.Argv = argv
	return done, nil
}

// sshCommand is the ssh of a run with a key of the workspace's: no
// configuration read (no Host alias, no ProxyCommand, no other key), that
// key alone offered, those host keys alone trusted and never added to, no
// agent, no password or keyboard prompt, a bounded connect, errors alone
// printed (no server banner: errors.go sshLine). The paths are
// xbind's own and hold nothing but [A-Za-z0-9/._-] (SetKeyDir): the shell
// git hands this to reads them as they are. addr, when set, is the address
// the rule judged for the host, which ssh connects to instead of
// resolving the name again; alias the name the host keys are checked
// under (pins.go) — single-quoted, since [name]:port is a pattern to the
// shell. hostKeys, when set, is which of the host's keys is asked for, the
// first one first (hostKeyOrder).
func sshCommand(key, knownHosts, addr, alias, hostKeys string) string {
	cmd := "ssh -F /dev/null -o BatchMode=yes -o StrictHostKeyChecking=yes" +
		" -o UserKnownHostsFile=" + knownHosts + " -o GlobalKnownHostsFile=/dev/null -o UpdateHostKeys=no" +
		" -o IdentitiesOnly=yes -o IdentityFile=" + key + " -o IdentityAgent=none -o CertificateFile=none" +
		" -o PreferredAuthentications=publickey -o PasswordAuthentication=no -o KbdInteractiveAuthentication=no" +
		" -o ControlMaster=no -o ControlPath=none -o ConnectTimeout=20 -o LogLevel=ERROR"
	if addr != "" && alias != "" && !strings.ContainsAny(addr+alias, "'\\ ") {
		cmd += " -o HostName=" + addr + " -o 'HostKeyAlias=" + alias + "' -o CheckHostIP=no"
	}
	if hostKeys != "" {
		cmd += " -o HostKeyAlgorithms=" + hostKeys
	}
	return cmd
}

// scrub replaces every spelling of a's secret that a run could print — the
// token as it is, %-encoded, and base64 of it and of "user:token" (an
// Authorization header) — in b.
func (a *Auth) scrub(b []byte) []byte {
	if a == nil || a.Kind != KindToken || len(a.secret) == 0 || len(b) == 0 {
		return b
	}
	for _, f := range a.forms() {
		if len(f) > 0 {
			b = bytes.ReplaceAll(b, f, []byte("[sign-in]"))
		}
	}
	return b
}

func (a *Auth) forms() [][]byte {
	tok := string(a.secret)
	basic := a.Username + ":" + tok
	var out [][]byte
	for _, s := range []string{basic, tok} {
		for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
			out = append(out, []byte(enc.EncodeToString([]byte(s))))
		}
	}
	// the longest first: a form that holds a shorter one is replaced whole
	return append(out, []byte(url.QueryEscape(tok)), []byte(url.PathEscape(tok)), []byte(tok))
}

// scrubErr scrubs what a failed run's error carries of what git printed.
func (a *Auth) scrubErr(err error) {
	var ee *confine.ExitError
	if a != nil && errors.As(err, &ee) {
		ee.Stderr = string(a.scrub([]byte(ee.Stderr)))
	}
}

func (r *Remote) isIsolated() bool {
	if r.isolated != nil {
		return r.isolated()
	}
	return confine.Isolated()
}

func firstLineOf(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}
