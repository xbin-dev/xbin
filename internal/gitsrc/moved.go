package gitsrc

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
)

// moved.go — a repository that moved (D297). A host answers git with a
// redirect when a repository was renamed or moved (GitHub does, for as long
// as nobody takes the old name), or to put ".git" on its address (GitLab
// does). git follows none (hardening.go: http.followRedirects=false): where
// a redirect leads is the far end's choice, and it could lead into this
// server's own network, whose error pages git would then print. So xbind
// follows it itself, hop by hop, each hop under the rule every address is
// under:
//
//   - it asks what git asked — GET <url>/info/refs?service=git-upload-pack,
//     through xbind's own client (web.go: every connection judged) — and
//     reads the answer's status and Location alone, never its body;
//   - a Location must be this request's shape, <base>/info/refs?service=
//     git-upload-pack, as git itself requires of a redirect it follows; the
//     base is the next address, and must be one Parse would make;
//   - every hop is https (one that stays on the same host with the scheme
//     the address already has — http to an allowed host — is no less safe
//     than what was typed), its host one imports may reach (reach), and
//     none is asked twice; at most 5;
//   - then git runs again on the final address, redirects still off.
//
// talk is the one place every run that talks to a remote goes through
// (lsRemote, and fetch — Heads, Fetch, Publishes, the probes, pins): the
// daily check of a renamed repository works, and the record keeps the
// address the person typed. Within one operation (Resolve, Heads, Fetch,
// Publishes: withMoves) a move found once is used by every later run. What
// can't be followed keeps the sentence a redirect always had, with why.
//
// The final address is known in talk, and it is the address handed to the
// run (run.net, which every git run dials and reach judges): a rule that
// looks at the address a run dials — a sign-in sent only to the host it was
// made for (the sign-ins built beside this) — sees the final one, never
// the one typed.

// gitRefsTail is what git asks a smart HTTP server first, after the
// repository's address; a redirect of it names the new address before it.
const gitRefsTail = "/info/refs?service=git-upload-pack"

// moves is what one operation learned of the repositories it talked to:
// an address, and the one it answers at now.
type moves struct {
	mu sync.Mutex
	to map[string]string
}

type movesKey struct{}

// withMoves is ctx with an operation's moves — the ones it carries already,
// when an operation runs inside another.
func withMoves(ctx context.Context) (context.Context, *moves) {
	if m, ok := ctx.Value(movesKey{}).(*moves); ok {
		return ctx, m
	}
	m := &moves{to: map[string]string{}}
	return context.WithValue(ctx, movesKey{}, m), m
}

func movesOf(ctx context.Context) *moves {
	m, _ := ctx.Value(movesKey{}).(*moves)
	return m
}

// of is where url answers now, "" when it didn't move (or nobody asked).
func (m *moves) of(url string) string {
	if m == nil {
		return ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.to[url]
}

func (m *moves) note(from, to string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.to[from] = to
	m.mu.Unlock()
}

// movedTo is where url answers now, for a person to read: "" when it
// didn't move, or only took ".git" on (the same repository, by its other
// name).
func movedTo(m *moves, url string) string {
	to := m.of(url)
	if to == "" || to == url+".git" {
		return ""
	}
	return to
}

// talk runs do — one git conversation with the repository at url, given
// the address to talk to — and when the host answers with a redirect,
// follows it (follow) and runs do again on the address it ends at. at is
// the address the answer is from.
func (r *Remote) talk(ctx context.Context, url string, do func(ctx context.Context, at string) ([]byte, error)) (out []byte, at string, err error) {
	at = url
	m := movesOf(ctx)
	if to := m.of(url); to != "" {
		at = to
	}
	out, err = do(ctx, at)
	if err == nil || !gitRedirected(err) {
		return out, at, err
	}
	to, ferr := r.follow(ctx, at)
	if ferr != nil {
		return out, at, ferr
	}
	m.note(url, to)
	out, err = do(ctx, to)
	return out, to, err
}

// gitRedirected: git's run ended on a redirect it didn't follow.
func gitRedirected(err error) bool {
	var own *Error
	if errors.As(err, &own) {
		return false // xbind's own sentence already: nothing git said
	}
	return redirected(strings.ToLower(gitLine(err) + "\n" + err.Error()))
}

// follow is the address the repository at from answers at now: its
// redirects followed hop by hop, as the top of this file says.
func (r *Remote) follow(ctx context.Context, from string) (string, error) {
	start, err := url.Parse(from)
	if err != nil || (start.Scheme != "https" && start.Scheme != "http") {
		return "", cantFollow(from, "it isn't an http or https address", nil)
	}
	ctx, cancel := context.WithTimeout(ctx, r.webTimeout())
	defer cancel()
	client := r.webClient()
	seen := map[string]bool{from: true}
	if b, ok := gitBase(from); ok {
		seen[b] = true
	}
	at := from
	for hop := 0; ; hop++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, at+gitRefsTail, nil)
		if err != nil {
			return "", cantFollow(from, "it isn't an address xbind can ask", nil)
		}
		// what git sends: nothing of a person's, never a credential
		req.Header.Set("User-Agent", "git/2 (xbind)")
		req.Header.Set("Git-Protocol", "version=2")
		req.Header.Set("Accept", "*/*")
		req.Header.Set("Pragma", "no-cache")
		resp, err := client.Do(req)
		if err != nil {
			why := "xbind's own request to " + hostOf(at) + " got no answer"
			if errors.Is(err, errNotDialed) {
				why = "xbind's own request may not reach " + hostOf(at)
			}
			return "", cantFollow(from, why, nil)
		}
		loc := resp.Header.Get("Location")
		resp.Body.Close() // its words are never read
		if !isRedirect(resp.StatusCode) || loc == "" {
			if hop == 0 {
				return "", cantFollow(from, "it doesn't redirect xbind's own request", nil)
			}
			return at, nil
		}
		if hop == maxHops {
			return "", cantFollow(from, "it leads on more than "+strconv.Itoa(maxHops)+" times", nil)
		}
		cur, _ := url.Parse(at)
		next, err := cur.Parse(loc)
		if err != nil || next.Fragment != "" || next.User != nil || !strings.HasSuffix(next.String(), gitRefsTail) {
			return "", cantFollow(from, "it leads to an address that isn't a git repository's", nil)
		}
		if next.Scheme != "https" && !(next.Scheme == start.Scheme && strings.EqualFold(next.Host, start.Host)) {
			return "", cantFollow(from, "it leads to "+hostOf(next.String())+" over "+next.Scheme+", and xbind follows a repository over https only", nil)
		}
		base, ok := gitBase(strings.TrimSuffix(next.String(), gitRefsTail))
		if !ok {
			return "", cantFollow(from, "it leads to an address that isn't a git repository's", nil)
		}
		if seen[base] {
			return "", cantFollow(from, "it leads in a circle", nil)
		}
		if _, err := r.reach(ctx, base); err != nil {
			return "", cantFollow(from, "", err)
		}
		seen[base] = true
		at = base
	}
}

// gitBase is a redirect's new address as Parse would make it: one
// repository, nothing else (no ref, no folder, no query).
func gitBase(raw string) (string, bool) {
	c, err := Parse(raw + "//x")
	if err != nil || len(c.Splits) != 1 || c.Ref != "" || c.TreePath != "" || c.Splits[0].Folder != "x" {
		return "", false
	}
	u := c.Splits[0].URL
	if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
		return "", false
	}
	return u, true
}

// hostOf is an address's host (with its port), for a sentence.
func hostOf(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return u.Host
	}
	return raw
}

// cantFollow is a redirect xbind didn't follow: the sentence a redirect
// always had, with why — or, for a hop to a host imports may not reach,
// the host rule's own sentence (refused).
func cantFollow(from, why string, refused error) error {
	e := &Error{Kind: ErrUnreachable}
	if refused != nil {
		msg := refused.Error()
		var own *Error
		if errors.As(refused, &own) {
			msg = own.Msg
		}
		e.err = refused
		e.Msg = from + " answers with a redirect to another address, and xbind doesn't follow it there. " + msg
		return e
	}
	e.Msg = from + " answers with a redirect xbind doesn't follow: " + why + ". The repository has moved, or this isn't its git address: type the address it has now." + httpsHint(from)
	return e
}
