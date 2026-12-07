package gitsrc

import (
	"errors"
	"regexp"
	"strings"

	"github.com/xbin-dev/xbin/internal/confine"
)

// Error is an error a person reads: Msg says what happened and what to do
// about it. errors.Is matches its Kind (ErrAddress, ErrUnreachable,
// ErrNoRef, ErrNoFolder) and what it wraps (confine.ErrOutputCap, …).
type Error struct {
	Kind error
	Msg  string
	Git  string // git's own first line, when git said one
	err  error
	// NeedsSignIn: git was refused, or found nothing, at a host a sign-in
	// of the workspace's could open (D296); nil otherwise.
	NeedsSignIn *NeedsSignIn
	// SignIn is the workspace's sign-in the run sent, when the host refused
	// it (or the run couldn't use it): named, never its secret.
	SignIn *Ref
	// HostKey: the ssh host presented a key the sign-in doesn't trust (it
	// changed since the sign-in was made, or the host was replaced).
	HostKey bool
	// MovedTo is where the address answers now, for ErrMoved (moved.go).
	MovedTo string
}

func (e *Error) Error() string { return e.Msg }

func (e *Error) Unwrap() []error {
	errs := []error{e.Kind}
	if e.err != nil {
		errs = append(errs, e.err)
	}
	return errs
}

func addrErr(msg string) error { return &Error{Kind: ErrAddress, Msg: msg} }

func credentialErr() error {
	return addrErr("The address holds a credential: put the credential in the host's git configuration, not in the address.")
}

func noRef(msg string) error    { return &Error{Kind: ErrNoRef, Msg: msg} }
func noFolder(msg string) error { return &Error{Kind: ErrNoFolder, Msg: msg} }

// gitLine is the first line of what git said that a person can act on:
// the first that isn't a hint, a warning or a progress line — and that
// isn't the far end's own words. git passes those on: a line a server
// sends beside its answer, or the body of an error page, is printed as
// "remote: …"; a refusal in git's protocol as "remote error: …"; and a few
// of git's complaints quote what it received. xbind dials where a person
// pointed it, with whatever a redirect or a name leads to behind that, so
// such text can be a page of the server's own network: it is never shown,
// and never kept in a record (D293). What git itself says of the
// conversation — the status of an answer, a host it couldn't find — is.
func gitLine(err error) string { return gitLineOf("", err) }

// gitLineOf is gitLine for a run that dialed url. Over ssh nothing marks
// the far end's words: the server's banner and what the command on the
// far end writes to stderr come as lines of their own. So for an ssh
// address a line is shown only when it is one git or the ssh client says
// itself (sshSays), cut before anything of the far end's in it; every other
// is the far end's, and never shown (the review of 2026-12-07).
func gitLineOf(url string, err error) string {
	if h, rerr := ReadHost(url); rerr == nil && h.SSH() {
		return sshLine(err)
	}
	said := err.Error()
	var ee *confine.ExitError
	if errors.As(err, &ee) {
		said = ee.Stderr
	}
	aside, theirs := "", false // a hint or a warning, when git said nothing else; the far end said something
	for _, l := range strings.Split(said, "\n") {
		l = strings.TrimSpace(l)
		low := strings.ToLower(l)
		switch {
		case l == "":
			continue
		case strings.HasPrefix(low, "remote:"), strings.Contains(low, "remote error:"):
			theirs = true
			continue
		case strings.HasPrefix(low, "hint:"), strings.HasPrefix(low, "warning:"):
			if aside == "" {
				aside = l
			}
			continue
		}
		for _, quotes := range farEndQuoted {
			if strings.Contains(low, quotes) {
				return "the repository's server didn't answer as a git server does"
			}
		}
		if len(l) > 300 {
			l = l[:300]
		}
		return strings.ToValidUTF8(l, "?")
	}
	if theirs {
		return "the repository's server answered with an error (its own words aren't shown)"
	}
	if len(aside) > 300 {
		aside = aside[:300]
	}
	return strings.ToValidUTF8(aside, "?")
}

// sshSays are the lines git and the ssh client write themselves when an
// ssh run fails, matched whole (lower case). Where one carries a list the
// far end sent — the authentication methods it names — only the methods
// ssh knows of pass; a negotiation failure is cut before the far end's
// offer (sshCut). Anything else of an ssh run is the far end's.
var sshSays = []*regexp.Regexp{
	regexp.MustCompile(`^(?:\S+: )?permission denied \((?:` + sshMethods + `)(?:,(?:` + sshMethods + `))*\)\.?$`),
	regexp.MustCompile(`^host key verification failed\.?$`),
	regexp.MustCompile(`^ssh: could not resolve hostname [a-z0-9._:\[\]-]+: [a-z ]+$`),
	regexp.MustCompile(`^ssh: connect to host [a-z0-9._:\[\]-]+ port [0-9]+: (?:connection refused|connection timed out|operation timed out|no route to host|network is unreachable|connection reset by peer)$`),
	regexp.MustCompile(`^(?:kex_exchange_identification: )?(?:read: )?connection reset by peer$`),
	regexp.MustCompile(`^kex_exchange_identification: connection closed by remote host$`),
	regexp.MustCompile(`^connection (?:closed|reset) by [0-9a-f.:]+ port [0-9]+$`),
	regexp.MustCompile(`^connection timed out during banner exchange$`),
	regexp.MustCompile(`^fatal: could not read from remote repository\.?$`),
}

// sshMethods are the authentication methods ssh knows.
const sshMethods = `publickey|password|keyboard-interactive|hostbased|gssapi-with-mic|gssapi-keyex`

// sshCut is a negotiation failure: shown up to its end, never the far
// end's offer after it.
var sshCut = regexp.MustCompile(`^unable to negotiate with [0-9a-f.:]+ port [0-9]+: no matching (?:host key type|key exchange method|cipher|mac) found\.`)

// sshLine is gitLineOf for an ssh run.
func sshLine(err error) string {
	said := err.Error()
	var ee *confine.ExitError
	if errors.As(err, &ee) {
		said = ee.Stderr
	}
	for _, l := range strings.Split(said, "\n") {
		l = strings.TrimSpace(l)
		low := strings.ToLower(l)
		if len(l) > 300 || l == "" {
			continue
		}
		for _, re := range sshSays {
			if re.MatchString(low) {
				return l
			}
		}
		if m := sshCut.FindStringIndex(low); m != nil {
			return l[:m[1]]
		}
	}
	return "the repository's server answered with an error (its own words aren't shown)"
}

// farEndQuoted are the complaints of git that quote what the far end sent.
var farEndQuoted = []string{"bad line length character", "invalid server response", "protocol error", "unexpected line", " got '",
	"received '", "expected '", "unexpected '", "unknown response", "bad band"}

// unreachable is a failed conversation with the repository at url, in a
// sentence. A missing repository and a private one look the same to git
// (a host answers "not found", or asks for a password nobody gives): the
// sentence says both.
func unreachable(url string, err error) error {
	var own *Error
	if errors.As(err, &own) {
		return err // a sentence already: a fetch past its budget, a commit that isn't published
	}
	if errors.Is(err, confine.ErrUnavailable) || errors.Is(err, confine.ErrNeedsIsolation) {
		return &Error{Kind: ErrUnreachable, Msg: "xbind couldn't start the sandbox git runs in: " + err.Error(), err: err}
	}
	if dumbHTTP(err) {
		return servesFiles(url, err)
	}
	line := gitLineOf(url, err)
	low := strings.ToLower(line + "\n" + err.Error())
	e := &Error{Kind: ErrUnreachable, Git: line, err: err}
	said := " (git said: " + line + ")"
	switch {
	case redirected(low):
		e.Msg = url + " answers with a redirect xbind doesn't follow: the repository has moved, or this isn't its git address. Type the address it has now." + httpsHint(url) + said
	case strings.Contains(low, "timed out after"):
		e.Msg = url + " didn't answer in time: check the address, or try again later."
	case strings.Contains(low, "host key verification failed"):
		hostKeyWords(e, url, err, said)
	case strings.Contains(low, "permission denied (publickey"):
		keyRefusedWords(e, url, err, said)
	case signInRefused(e, url, err, low, said):
	case strings.Contains(low, "not found"), strings.Contains(low, "could not read username"),
		strings.Contains(low, "unable to get password"), strings.Contains(low, "unable to get username"), // (git 2.56, prompts off)
		strings.Contains(low, "could not read password"), strings.Contains(low, "terminal prompts disabled"),
		strings.Contains(low, "authentication failed"), strings.Contains(low, "error: 401"),
		strings.Contains(low, "error: 403"), strings.Contains(low, "error: 404"),
		strings.Contains(low, "does not appear to be a git repository"), strings.Contains(low, "access denied"),
		strings.Contains(low, "repository not exported"), strings.Contains(low, "no such repository"):
		e.NeedsSignIn = needsSignIn(url)
		e.Msg = url + " can't be read: there is no repository there, or it is private and this workspace has no access to it." + signInOffer(e.NeedsSignIn) + said
	case brokeOff(low):
		// the host answered and the transfer didn't end well: "can't be
		// reached" would send a person to check an address that is right
		e.Msg = "couldn't read what " + url + " sent for this version: the transfer broke off, or the repository there is damaged." + said
	default:
		e.Msg = url + " can't be reached." + said
	}
	return e
}

// sshHost is the host of an ssh address, for a sentence.
func sshHost(u string) string {
	h := u
	if i := strings.Index(h, "://"); i >= 0 {
		h = h[i+3:]
	}
	if i := strings.IndexByte(h, '@'); i >= 0 && (strings.IndexByte(h, '/') < 0 || i < strings.IndexByte(h, '/')) {
		h = h[i+1:]
	}
	if i := strings.IndexAny(h, ":/"); i >= 0 {
		h = h[:i]
	}
	return h
}

// brokeOff: git's own words for a transfer that began and didn't end as a
// pack it could read — the far end stopped in the middle, or holds a
// repository it can't serve whole.
func brokeOff(low string) bool {
	for _, mark := range []string{"early eof", "index-pack failed", "unpack-objects failed", "invalid index-pack output",
		"did not send all necessary objects", "possible repository corruption"} {
		if strings.Contains(low, mark) {
			return true
		}
	}
	return false
}

// httpsHint is what to try for an http address that redirects: nearly
// always the host serves the repository over https and sends plain http
// there.
func httpsHint(url string) string {
	rest, ok := strings.CutPrefix(url, "http://")
	if !ok || rest == "" {
		return ""
	}
	return " Most hosts serve git over https: try https://" + rest + "."
}

// redirected: the host answered a request with a redirect (which no git
// run follows, hardening.go; xbind does, moved.go).
func redirected(low string) bool {
	for _, code := range []string{"301", "302", "303", "307", "308"} {
		if strings.Contains(low, "returned error: "+code) {
			return true
		}
	}
	return false
}
