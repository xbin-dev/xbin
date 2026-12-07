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
// (lsRemote, and fetch — Heads, Fetch, Publishes, the probes, pins). A
// redirect is followed to LOOK, never to install unseen (the review of
// 2026-12-07): a name a repository left behind may be taken by anyone, and
// whoever takes it would feed the tile code nobody looked at. So:
//
//   - a look-up (Resolve: asLook) follows the chain and runs git on the
//     final address, and its answer IS that address — the source in its
//     canonical form, MovedFrom what was typed: an import records where
//     the repository is, never an address that redirects;
//   - every other operation (Heads, Fetch, Publishes — an import's record
//     at work) follows the chain only to say where it leads, and ends with
//     ErrMoved naming that address: no git run goes there, no sign-in is
//     sent there, nothing is fetched. A tile manager follows it there (one
//     act that rewrites the record), or not.
//
// The one redirect that is no move is a host putting ".git" on the very
// same address (GitLab does): the same repository by its other name, on the
// same host, followed by every operation. Within one operation (withMoves)
// a move found once is used by every later run. What can't be followed
// keeps the sentence a redirect always had, with why.
//
// The final address is known in talk, and it is the address handed to the
// run (run.net, which every git run dials and reach judges): a rule that
// looks at the address a run dials — a sign-in sent only to the host it was
// made for — sees the final one, never the one typed.

// gitRefsTail is what git asks a smart HTTP server first, after the
// repository's address; a redirect of it names the new address before it.
const gitRefsTail = "/info/refs?service=git-upload-pack"

// moves is what one operation learned of the repositories it talked to:
// an address, and the one it answers at now.
type moves struct {
	mu sync.Mutex
	to map[string]string
	// asked is how many requests of xbind's own (a discovery page or one
	// of its hops, a hop of a move) the operation made: at most maxAsks.
	asked int
}

// maxAsks is how many requests of its own xbind makes for one operation —
// discovery's pages and their hops, and every hop of every move it
// follows, together. A host that redirects everything gets no more.
const maxAsks = 12

// errTooMany: an operation spent its requests (maxAsks), or its time.
var errTooMany = errors.New("gitsrc: too many requests of xbind's own for one look-up")

// spend counts one request of xbind's own; errTooMany past maxAsks. An
// operation that carries no moves (a test asking follow alone) isn't
// counted.
func (m *moves) spend() error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.asked >= maxAsks {
		return errTooMany
	}
	m.asked++
	return nil
}

type lookKey struct{}

// asLook marks ctx as a look-up's (Resolve): its runs may follow a move
// to the address it ends at (talk).
func asLook(ctx context.Context) context.Context { return context.WithValue(ctx, lookKey{}, true) }

func looking(ctx context.Context) bool { v, _ := ctx.Value(lookKey{}).(bool); return v }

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

// talk runs do — one git conversation with the repository at url, given
// the address to talk to — and when the host answers with a redirect,
// follows it (follow) and runs do again on the address it ends at. at is
// the address the answer is from.
func (r *Remote) talk(ctx context.Context, url string, do func(ctx context.Context, at string) ([]byte, error)) (out []byte, at string, err error) {
	at = url
	m := movesOf(ctx)
	if to := m.of(url); to != "" {
		if !looking(ctx) && to != url+".git" {
			return nil, url, movedErr(url, to)
		}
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
	if !looking(ctx) && to != url+".git" {
		return nil, url, movedErr(url, to) // looked, never installed from (the top of this file)
	}
	out, err = do(ctx, to)
	return out, to, err
}

// movedErr is an import's address that redirects to to now: ErrMoved,
// naming where (MovedTo). to is an address gitBase made (Parse's form).
func movedErr(from, to string) error {
	return &Error{Kind: ErrMoved, MovedTo: to,
		Msg: from + " answers at " + to + " now: the repository moved. xbind installs nothing from an address that redirects: a tile manager follows it there first, in the tile's Deploy panel."}
}

// MovedTo is the address err says the source answers at now (ErrMoved),
// "" for any other error.
func MovedTo(err error) string {
	var e *Error
	if errors.As(err, &e) && errors.Is(e.Kind, ErrMoved) {
		return e.MovedTo
	}
	return ""
}

// SpecAt is the canonical spec of the repository at url — an address a
// redirect led to, in Parse's form — and folder in it; "" when url isn't
// one Parse reads as a single repository.
func SpecAt(url, folder string) string {
	c, err := Parse(url + "//x")
	if err != nil || len(c.Splits) != 1 || c.Ref != "" || c.TreePath != "" || c.Splits[0].URL != url {
		return ""
	}
	return c.Splits[0].WithFolder(folder).Spec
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
		return "", cantFollow(from, "it isn't an http or https address")
	}
	ctx, cancel := context.WithTimeout(ctx, r.webTimeout())
	defer cancel()
	client := r.webClient()
	m := movesOf(ctx)
	seen := map[string]bool{from: true}
	if b, ok := gitBase(from); ok {
		seen[b] = true
	}
	at := from
	for hop := 0; ; hop++ {
		if err := m.spend(); err != nil {
			return "", tooManyAsks(from)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, at+gitRefsTail, nil)
		if err != nil {
			return "", cantFollow(from, "it isn't an address xbind can ask")
		}
		// what git sends: nothing of a person's, never a credential
		req.Header.Set("User-Agent", "git/2 (xbind)")
		req.Header.Set("Git-Protocol", "version=2")
		req.Header.Set("Accept", "*/*")
		req.Header.Set("Pragma", "no-cache")
		resp, err := client.Do(req)
		if err != nil {
			// (at is from, or a hop gitBase made: Parse's form, safe to say)
			why := "xbind's own request to " + hostOf(at) + " got no answer"
			if errors.Is(err, errNotDialed) {
				why = "xbind's own request may not reach " + hostOf(at)
			}
			return "", cantFollow(from, why)
		}
		loc := resp.Header.Get("Location")
		resp.Body.Close() // its words are never read
		if !isRedirect(resp.StatusCode) || loc == "" {
			if hop == 0 {
				return "", cantFollow(from, "it doesn't redirect xbind's own request")
			}
			return at, nil
		}
		if hop == maxHops {
			return "", cantFollow(from, "it leads on more than "+strconv.Itoa(maxHops)+" times")
		}
		cur, _ := url.Parse(at)
		next, err := cur.Parse(loc)
		if err != nil || next.Fragment != "" || next.User != nil || !strings.HasSuffix(next.String(), gitRefsTail) {
			return "", cantFollow(from, "it leads to an address that isn't a git repository's")
		}
		if next.Scheme != "https" && !(next.Scheme == start.Scheme && strings.EqualFold(next.Host, start.Host)) {
			// the far end's Location: its host and scheme said only when they
			// read as one (shownHost)
			over := "a scheme that isn't https"
			if next.Scheme == "http" || next.Scheme == "ftp" || next.Scheme == "git" || next.Scheme == "ssh" {
				over = next.Scheme
			}
			return "", cantFollow(from, "it leads to "+shownHost(next.Host)+" over "+over+", and xbind follows a repository over https only")
		}
		base, ok := gitBase(strings.TrimSuffix(next.String(), gitRefsTail))
		if !ok {
			return "", cantFollow(from, "it leads to an address that isn't a git repository's")
		}
		if seen[base] {
			return "", cantFollow(from, "it leads in a circle")
		}
		if _, err := r.reach(ctx, base); err != nil {
			return "", namedBy(err, from+" redirects to "+hostOf(base)) // a host the far end named: no one-click allow
		}
		seen[base] = true
		at = base
	}
}

// tooManyAsks ends an operation that spent its requests (maxAsks).
func tooManyAsks(from string) error {
	return &Error{Kind: ErrUnreachable, err: errTooMany,
		Msg: shownHost(hostOf(from)) + " answers with too many redirects or too slowly: xbind stopped looking after " + strconv.Itoa(maxAsks) + " requests of its own. Check the address, or try again later."}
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

// hostOf is an address's host (with its port), for a sentence: raw is
// one Parse made, or a far end's, which shownHost judges first.
func hostOf(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return u.Host
	}
	return raw
}

// shownHost is a host a far end named (a Location's, a go-import tag's),
// as a sentence may say it: itself when it reads as a host name or an
// address — at most 253 bytes of ASCII letters, digits, ".", "-", ":" and
// brackets — else words that say it isn't one. Nothing the far end sent
// reaches a sentence unjudged.
func shownHost(h string) string {
	ok := h != "" && len(h) <= 253
	for i := 0; ok && i < len(h); i++ {
		c := h[i]
		ok = c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-' || c == ':' || c == '[' || c == ']'
	}
	if !ok {
		return "an address that isn't a host name"
	}
	return h
}

// cantFollow is a redirect xbind didn't follow: the sentence a redirect
// always had, with why. (A hop to a host imports may not reach is refused
// with the host rule's own sentence, namedBy.)
func cantFollow(from, why string) error {
	return &Error{Kind: ErrUnreachable,
		Msg: from + " answers with a redirect xbind doesn't follow: " + why + ". The repository has moved, or this isn't its git address: type the address it has now." + httpsHint(from)}
}
