package imports

// words.go — what people read: a version's name, a source's host, and the
// sentences errors become (check.error, failed.error, the acts' errors).
// No Go error chain reaches a person: the first line of what git or the
// plane said, after a sentence of ours.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/xbin-dev/xbin/internal/gitsrc"
)

// Version names a version as people read it: its tag, else its 7-digit
// commit.
func Version(commit, tag string) string {
	if tag != "" {
		return tag
	}
	if len(commit) > 7 {
		return commit[:7]
	}
	return commit
}

// hostOf is the host a source's address names ("github.com").
func hostOf(src gitsrc.Source) string {
	addr := src.URL
	if u, err := url.Parse(addr); err == nil && u.Host != "" {
		return u.Hostname()
	}
	// scp form: user@host:path
	if at := strings.Index(addr, "@"); at >= 0 {
		addr = addr[at+1:]
	}
	if c := strings.IndexAny(addr, ":/"); c > 0 {
		return addr[:c]
	}
	if h, _, ok := strings.Cut(src.Spec, "/"); ok {
		return h
	}
	return "the repository"
}

// remoteSentence is a remote error as a sentence: git's own first line
// when it is already one of gitsrc's (they lead with what happened), else
// "couldn't reach <host>: <first line>".
func remoteSentence(src gitsrc.Source, err error) string {
	host := hostOf(src)
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Sprintf("couldn't reach %s: it didn't answer in time", host)
	case errors.Is(err, context.Canceled):
		return "the check was stopped (xbind is stopping)"
	case errors.Is(err, gitsrc.ErrUnpublished), errors.Is(err, gitsrc.ErrPrivateHost), errors.Is(err, gitsrc.ErrInsecure), errors.Is(err, gitsrc.ErrTooLarge),
		errors.Is(err, gitsrc.ErrSignInUnavailable), errors.Is(err, gitsrc.ErrMoved), errors.Is(err, gitsrc.ErrNoAddress), errors.Is(err, gitsrc.ErrAddress):
		// gitsrc's own sentence says what happened and what to do: a commit
		// that isn't published, a host that isn't public or an address that
		// isn't encrypted (and the setting that allows it), a version larger
		// than a tile may be
		return firstLine(err.Error())
	case errors.Is(err, gitsrc.ErrNoRef):
		return fmt.Sprintf("%s has no %s any more: %s", src.Spec, followWords(src.Follow), firstLine(err.Error()))
	case errors.Is(err, gitsrc.ErrNoFolder):
		return firstLine(err.Error())
	}
	// gitsrc's own sentences lead with what happened; git's lines don't
	if line := firstLine(err.Error()); strings.HasPrefix(line, "couldn't ") {
		return line
	}
	return fmt.Sprintf("couldn't reach %s: %s", host, firstLine(err.Error()))
}

// followWords is what an import follows, in words.
func followWords(f gitsrc.Follow) string {
	switch f.Kind {
	case gitsrc.FollowBranch:
		return "branch " + f.Name
	case gitsrc.FollowTags:
		return "version tags"
	case gitsrc.FollowPin:
		return "version " + Version(f.Name, "")
	}
	return f.Kind
}

// deploySentence is a failed deploy's text as it completes "didn't go
// through: …": the deploy log keeps an error's first line, and a build's is
// only its heading ("build failed:", the compiler's output below it), so it
// is said in words; any other first line as it is, a dangling colon off.
func deploySentence(text string) string {
	line := firstLine(text)
	if strings.HasPrefix(line, "build failed") {
		return "the backend didn't build"
	}
	return strings.TrimSuffix(strings.TrimSpace(line), ":")
}

// planeSentence is the plane's error as people read it: its first line.
func planeSentence(err error) string {
	return firstLine(hostless(err).Error())
}

// firstLine is s's first non-empty line, trimmed and bounded.
func firstLine(s string) string {
	for line := range strings.SplitSeq(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return cut(line, maxText)
		}
	}
	return "no reason given"
}

// cut keeps s within n bytes, whole runes, marking a cut with "…".
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n-len("…")]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s + "…"
}

// hostless drops the host path an *fs.PathError carries.
func hostless(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return fmt.Errorf("%s: %w", pe.Op, pe.Err)
	}
	return err
}

// ActError is an act refused, with the sentence that says why and a word
// the route answers with (spec §5's refusal).
type ActError struct {
	Refusal string // "not-imported", "pinned", "held", "busy", "moved", "repository-moved", "not-moved", "unknown-version", "up-to-date", "invalid", "review"
	Text    string
	// Host is set when the source was refused for its host before anything
	// was dialed (D295): its marker and the host, which the route answers
	// beside the sentence.
	Host *gitsrc.HostRefusal
	// To is where the repository answers now, for a refusal that is about
	// a move ("moved" from POST /imports/moved, "repository-moved"): the
	// spec Follow it there names.
	To string
}

func (e *ActError) Error() string { return e.Text }

func refuse(refusal, format string, args ...any) error {
	return &ActError{Refusal: refusal, Text: fmt.Sprintf(format, args...)}
}

// refusedHost is the marker and the host of err when it refuses a source
// for its host before anything was dialed (D295); "" "" otherwise.
func refusedHost(err error) (marker, host string) {
	var h *gitsrc.HostRefusal
	if errors.As(err, &h) {
		return h.Marker, h.Host
	}
	return "", ""
}

// boundRefusal keeps a recorded refusal's marker and host only beside an
// error, and only as one of the markers and a host's length: what a file
// holds is read again.
func boundRefusal(errText, marker, host string) (string, string) {
	if errText == "" || (marker != gitsrc.MarkerPrivateHost && marker != gitsrc.MarkerInsecure) || host == "" || len(host) > 260 {
		return "", ""
	}
	return marker, host
}

// refuseUnreachable refuses an act whose source couldn't be talked to (err the
// source's): the sentence, and the host's refusal when that is why.
func refuseUnreachable(err error, format string, args ...any) error {
	e := &ActError{Refusal: "unreachable", Text: fmt.Sprintf(format, args...)}
	var h *gitsrc.HostRefusal
	if errors.As(err, &h) {
		e.Host = h
	}
	return e
}
