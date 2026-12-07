package gitsrc

import (
	"errors"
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
// the first that isn't a hint, a warning or a progress line.
func gitLine(err error) string {
	said := err.Error()
	var ee *confine.ExitError
	if errors.As(err, &ee) {
		said = ee.Stderr
	}
	first := ""
	for _, l := range strings.Split(said, "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if first == "" {
			first = l
		}
		low := strings.ToLower(l)
		if strings.HasPrefix(low, "hint:") || strings.HasPrefix(low, "warning:") {
			continue
		}
		first = l
		break
	}
	if len(first) > 300 {
		first = first[:300]
	}
	return strings.ToValidUTF8(first, "?")
}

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
	line := gitLine(err)
	low := strings.ToLower(line + "\n" + err.Error())
	e := &Error{Kind: ErrUnreachable, Git: line, err: err}
	said := " (git said: " + line + ")"
	switch {
	case strings.Contains(low, "timed out after"):
		e.Msg = url + " didn't answer in time: check the address, or try again later."
	case strings.Contains(low, "host key verification failed"):
		e.Msg = "The ssh host key of " + sshHost(url) + " isn't one this server knows: add it to the known_hosts of the account xbind runs as (ssh-keyscan " + sshHost(url) + ")." + said
	case strings.Contains(low, "permission denied (publickey"):
		e.Msg = sshHost(url) + " refused xbind's ssh key: give the account xbind runs as access to the repository, or import a public repository by its https address." + said
	case strings.Contains(low, "not found"), strings.Contains(low, "could not read username"),
		strings.Contains(low, "could not read password"), strings.Contains(low, "terminal prompts disabled"),
		strings.Contains(low, "authentication failed"), strings.Contains(low, "error: 401"),
		strings.Contains(low, "error: 403"), strings.Contains(low, "error: 404"),
		strings.Contains(low, "does not appear to be a git repository"), strings.Contains(low, "access denied"),
		strings.Contains(low, "repository not exported"), strings.Contains(low, "no such repository"):
		e.Msg = url + " can't be read: there is no repository there, or it is private and this workspace has no access to it." + said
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
