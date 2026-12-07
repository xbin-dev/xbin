// Package gitauth keeps the sign-ins xbind uses to fetch imports from
// private repositories (D296; docs/imported-tiles.md "Private
// repositories"): a user name and a token sent over https, or an ssh key
// pair xbind made, each for one host.
//
// Three scopes. A workspace sign-in (an admin's) serves every import whose
// repository is under its host and path prefix, whole segments; a tile's
// serves that tile's runs alone, for its host; a draft is a person's, made
// before the tile exists, usable only by them by its id, and becomes the
// tile's when the import is made — or expires an hour after it was made.
//
// The metadata is in the clear, data/imports/signins.json (0600, xbind's own
// data directory, which no sandbox mounts): what a list shows, and the host
// keys an ssh sign-in trusts (public). The secrets — a token, a private key —
// are in a vault.SealedMap beside it (data/imports/signin-secrets.json,
// sealed whole under the barrier subkey "imports/signins"), so lists work
// while the vault is sealed and no secret can be read then. Nothing here
// hands a secret to a read: the one way out is Use, which the git runs of
// internal/gitsrc call at the moment they start (gitsrc.SignIns), and every
// make, remove and use is written to the audit log without it.
package gitauth

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/vault"
)

// The scopes.
const (
	ScopeWorkspace = "workspace"
	ScopeTile      = "tile"
	ScopeDraft     = "draft"
)

// The bounds.
const (
	MaxSecret     = 4096 // bytes of a token
	MaxUsername   = 256
	MaxWorkspace  = 200 // workspace sign-ins
	MaxDrafts     = 20  // one maker's drafts at once
	DraftLife     = time.Hour
	pqCheckEvery  = 24 * time.Hour // a host is asked again about post-quantum keys at most this often
	useNoteEvery  = time.Minute    // lastUsedAt is written at most this often per sign-in
	secretsLabel  = "imports/signins"
	metaName      = "signins.json"
	secretsName   = "signin-secrets.json"
	defaultTokenU = "git"
)

// SignIn is a sign-in as every read shows it: never its secret.
type SignIn struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`  // token | ssh
	Scope  string `json:"scope"` // workspace | tile | draft
	Tile   string `json:"tile,omitempty"`
	Maker  string `json:"maker"`            // who made it: "user:ana", "owner"
	Host   string `json:"host"`             // host[:port], lower case
	Prefix string `json:"prefix,omitempty"` // the repository path it is for (a workspace sign-in: every repository under it)
	// a token's
	Username string `json:"username,omitempty"`
	// an ssh key's
	KeyType     string           `json:"keyType,omitempty"`     // mldsa44-ed25519 | rsa4096
	PublicKey   string           `json:"publicKey,omitempty"`   // the line to add at the host
	Fingerprint string           `json:"fingerprint,omitempty"` // the key's
	Why         string           `json:"why,omitempty"`         // why it isn't post-quantum
	HostKeys    []gitsrc.HostKey `json:"hostKeys,omitempty"`    // the host's keys it trusts
	// CanBePostQuantum: the host has since begun to accept the post-quantum
	// type (asked at most once a day, on a tile's own daily check).
	CanBePostQuantum bool `json:"canBePostQuantum,omitempty"`
	// times, Unix milliseconds
	CreatedAt  int64 `json:"createdAt"`
	LastUsedAt int64 `json:"lastUsedAt,omitempty"`
	ExpiresAt  int64 `json:"expiresAt,omitempty"` // a draft's
	CheckedAt  int64 `json:"checkedAt,omitempty"` // when its host was last asked about post-quantum keys
	// what a list finds of it now (never kept in the file): Lost, its
	// secret is gone (the vault was set up again since it was made);
	// Broken, its record isn't one xbind wrote (check.go). Either way it
	// isn't used, and Error says so in a sentence.
	Lost   bool   `json:"lost,omitempty"`
	Broken bool   `json:"broken,omitempty"`
	Error  string `json:"error,omitempty"`
}

// Ref is the sign-in as gitsrc names it.
func (s SignIn) Ref() gitsrc.Ref {
	return gitsrc.Ref{ID: s.ID, Kind: s.Kind, Scope: s.Scope, Host: s.Host, Username: s.Username, KeyType: s.KeyType}
}

// entry is a sign-in as the file keeps it: with the known_hosts lines of
// an ssh sign-in (public; what ssh is given to trust).
type entry struct {
	SignIn
	KnownHosts string `json:"knownHosts,omitempty"`
}

// file is data/imports/signins.json.
type file struct {
	V       int     `json:"v"`
	SignIns []entry `json:"signins"`
}

// Error is a refusal a route answers with Status (and Refusal, a word a
// client acts on).
type Error struct {
	Status  int
	Refusal string
	Msg     string
}

func (e *Error) Error() string { return e.Msg }

func refuse(status int, refusal, format string, a ...any) *Error {
	return &Error{Status: status, Refusal: refusal, Msg: fmt.Sprintf(format, a...)}
}

var (
	// ErrSealed: the vault is sealed — nothing can be made, and no run can
	// use a sign-in, until an admin unseals it.
	ErrSealed = &Error{Status: 503, Refusal: "vault-sealed", Msg: "the workspace vault is sealed: an admin unseals it (bx vault unseal, or the admin console) before sign-ins for imports can be made or used"}
	// ErrLocked: no vault is set up, and a secret is never kept in the clear.
	ErrLocked = &Error{Status: 503, Refusal: "vault-locked", Msg: "the workspace vault isn't set up yet: an admin sets it up (bx vault unseal) before a sign-in for imports can be kept"}
	// ErrNotFound: no such sign-in.
	ErrNotFound = &Error{Status: 404, Refusal: "not-found", Msg: "no such sign-in"}
)

// Options configure a Store.
type Options struct {
	// Dir is data/imports.
	Dir string
	// Vault is the barrier the secrets are sealed under (nil: none).
	Vault vault.Sealer
	// Plaintext reports the plaintext vault mode (--insecure-vault,
	// --no-auth), asked at every read and write: secrets are then kept in
	// the clear, 0600, like every vault file in that mode.
	Plaintext func() bool
	// Now is the clock (nil: time.Now).
	Now func() time.Time
	// Imported reports whether tile has an import now (the plane's record
	// of a registered tile): a tile sign-in whose tile hasn't is dropped
	// whenever the store reads its file — one lookup per entry, never a
	// walk — and by SweepTiles. nil: none is dropped so.
	Imported func(tile string) bool
}

// Store is the workspace's sign-ins for imports.
type Store struct {
	o       Options
	mu      sync.Mutex // every read and write of both files, and what follows
	secrets *vault.SealedMap
	claims  map[string]bool // drafts a request is making a tile with now (Claim)
	tiles   map[string]bool // the tiles with a sign-in, as the file was last read or written; nil: not yet
}

// New opens the store over o.Dir (made on the first write).
func New(o Options) *Store {
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Store{o: o, secrets: &vault.SealedMap{Path: filepath.Join(o.Dir, secretsName), Label: secretsLabel,
		Name: "data/imports/" + secretsName, Vault: o.Vault}}
}

// sealed is the secrets' map, its plaintext mode as it is now (s.mu held).
func (s *Store) sealed() *vault.SealedMap {
	s.secrets.AllowPlain = s.o.Plaintext != nil && s.o.Plaintext()
	return s.secrets
}

// VaultState is the vault as the store meets it: open, sealed, locked or
// plaintext.
func (s *Store) VaultState() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sealed().State()
}

// words is a SealedMap's error in the store's words.
func words(err error) error {
	switch {
	case errors.Is(err, vault.ErrMapSealed):
		return ErrSealed
	case errors.Is(err, vault.ErrMapLocked):
		return ErrLocked
	}
	return err
}

func (s *Store) path() string { return filepath.Join(s.o.Dir, metaName) }

// dropped is an entry read() dropped, and why.
type dropped struct {
	entry
	why string
}

// read loads the file (s.mu held), dropped what is gone: drafts past their
// hour (but one a request is making a tile with), and tile sign-ins whose
// tile has no import any more (Options.Imported) — for the caller's next
// write.
func (s *Store) read() (f file, gone []dropped, err error) {
	f = file{V: 1}
	b, err := readBounded(s.path(), maxFile)
	if os.IsNotExist(err) {
		return f, nil, nil
	}
	if err != nil {
		return f, nil, err
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return file{V: 1}, nil, errors.New("data/imports/" + metaName + " is unreadable")
	}
	now := s.o.Now().UnixMilli()
	kept := f.SignIns[:0]
	s.tiles = map[string]bool{}
	for _, e := range f.SignIns {
		e.Lost, e.Broken, e.Error = false, false, "" // a list's findings, never the file's
		switch {
		case e.Scope == ScopeDraft && e.ExpiresAt > 0 && now >= e.ExpiresAt && !s.claims[e.ID]:
			gone = append(gone, dropped{e, "expired"})
			continue
		case e.Scope == ScopeTile && s.o.Imported != nil && !s.o.Imported(e.Tile):
			gone = append(gone, dropped{e, "its tile is gone, or follows no repository any more"})
			continue
		case e.Scope == ScopeTile:
			s.tiles[e.Tile] = true
		}
		kept = append(kept, e)
	}
	f.SignIns = kept
	return f, gone, nil
}

// write saves the metadata (s.mu held), and drops from the secrets the
// ids no sign-in names any more — when the map can be opened now; a removal
// made while the vault was sealed is caught up by the next write that can.
func (s *Store) write(f file) error {
	f.V = 1
	if err := os.MkdirAll(s.o.Dir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomic(s.path(), append(b, '\n'), 0o600); err != nil {
		return err
	}
	live := map[string]bool{}
	s.tiles = map[string]bool{}
	for _, e := range f.SignIns {
		live[e.ID] = true
		if e.Scope == ScopeTile {
			s.tiles[e.Tile] = true
		}
	}
	_ = s.sealed().Update(func(m map[string]string) {
		for id := range m {
			if !live[id] {
				delete(m, id)
			}
		}
	})
	return nil
}

// load is read, with what is gone written away (s.mu held).
func (s *Store) load() (file, error) {
	f, _, err := s.loadDropped()
	return f, err
}

// loadDropped is load, and what it dropped.
func (s *Store) loadDropped() (file, []SignIn, error) {
	f, gone, err := s.read()
	if err != nil {
		return f, nil, err
	}
	if len(gone) == 0 {
		return f, nil, nil
	}
	out := make([]SignIn, 0, len(gone))
	for _, g := range gone {
		if g.why == "expired" {
			audit("expire", g.SignIn, "xbind")
		} else {
			audit("drop", g.SignIn, "xbind", "why", g.why)
		}
		out = append(out, g.SignIn)
	}
	if err := s.write(f); err != nil {
		slog.Warn("imports: sign-ins that are gone couldn't be dropped", "err", err)
		return f, nil, nil
	}
	return f, out, nil
}

func newID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "sg_" + hex.EncodeToString(b[:])
}

// audit writes one line of the workspace's audit log: who, what, where —
// never a secret.
func audit(event string, sg SignIn, by string, more ...any) {
	args := append([]any{"event", "imports.signin." + event, "signin", sg.ID, "kind", sg.Kind, "scope", sg.Scope,
		"host", sg.Host, "by", by}, more...)
	if sg.Tile != "" {
		args = append(args, "tile", sg.Tile)
	}
	slog.Info("audit", args...)
}

// NewSignIn is what a sign-in is made for.
type NewSignIn struct {
	Scope  string // workspace | tile | draft
	Tile   string // a tile sign-in's tile
	Maker  string // who makes it ("user:ana", "owner")
	Host   string // host[:port] (Place)
	Prefix string // the repository path (a workspace sign-in: every repository under it)
	// a token's user name ("" is "git")
	Username string
}

func (n *NewSignIn) check(kind string) error {
	switch n.Scope {
	case ScopeWorkspace, ScopeDraft:
		if n.Tile != "" && n.Scope == ScopeWorkspace {
			return refuse(400, "invalid", "a workspace sign-in names no tile")
		}
	case ScopeTile:
		if n.Tile == "" {
			return refuse(400, "invalid", "a tile's sign-in names its tile")
		}
	default:
		return refuse(400, "invalid", "scope is workspace, tile or draft")
	}
	if n.Maker == "" {
		return refuse(400, "invalid", "a sign-in has a maker")
	}
	h, err := NormHost(kind, n.Host)
	if err != nil {
		return err
	}
	n.Host = h
	p, err := CleanPrefix(n.Prefix)
	if err != nil {
		return err
	}
	n.Prefix = p
	return nil
}

// NormHost checks a host a person names for a sign-in of kind —
// host[:port], an address's — and answers it as gitsrc.Dialed spells it:
// lower case, the scheme's own port (443 for a token's https, 22 for ssh)
// left out.
func NormHost(kind, host string) (string, error) {
	scheme := "https"
	if kind == gitsrc.KindSSH {
		scheme = "ssh"
	}
	bad := refuse(400, "invalid", "%q is not a host name a repository's address names (github.com, git.example.com:8443)", clip(host, 80))
	host = strings.TrimSpace(host)
	if host == "" || strings.ContainsAny(host, "@/ \\?#") {
		return "", bad
	}
	u := scheme + "://" + host + "/x/y.git"
	if scheme == "ssh" {
		u = "ssh://git@" + host + "/x/y.git"
	}
	if _, err := gitsrc.Parse(u); err != nil {
		return "", bad
	}
	d, ok := gitsrc.Dialed(u)
	if !ok {
		return "", bad
	}
	return d.Host, nil
}

// CleanPrefix checks a path prefix and answers it clean: whole segments,
// none empty, ".", "..", or holding a backslash, a control character or
// "%"; slashes around it dropped, and a ".git" at its end.
func CleanPrefix(p string) (string, error) {
	p = strings.TrimSuffix(strings.Trim(strings.TrimSpace(p), "/"), ".git")
	if p == "" {
		return "", nil
	}
	if len(p) > 1024 || strings.Count(p, "/") > 63 {
		return "", refuse(400, "invalid", "the path prefix is longer than any repository's")
	}
	for _, sg := range strings.Split(p, "/") {
		if sg == "" || sg == "." || sg == ".." || strings.ContainsAny(sg, "\\%") || strings.ContainsFunc(sg, unicode.IsControl) || !utf8.ValidString(sg) {
			return "", refuse(400, "invalid", "the path prefix is whole parts of a repository's path, like acme or acme/tiles: %q isn't", clip(p, 80))
		}
	}
	return p, nil
}

// CleanToken checks a token or password as it is kept: one line, at most
// MaxSecret bytes, no control characters, white space around it dropped.
func CleanToken(secret []byte) ([]byte, error) {
	t := []byte(strings.TrimSpace(string(secret)))
	if len(t) == 0 || len(t) > MaxSecret || !utf8.Valid(t) || strings.ContainsFunc(string(t), unicode.IsControl) {
		clear(t)
		return nil, refuse(400, "invalid", "secret: the token or password, one line of at most %d characters, with no control characters", MaxSecret)
	}
	return t, nil
}

// CleanUsername checks a token's user name: at most MaxUsername bytes, no
// control characters, no ":" (git would split it there); "" is "git".
func CleanUsername(u string) (string, error) {
	u = strings.TrimSpace(u)
	if u == "" {
		return defaultTokenU, nil
	}
	if len(u) > MaxUsername || !utf8.ValidString(u) || strings.ContainsRune(u, ':') || strings.ContainsFunc(u, unicode.IsControl) {
		return "", refuse(400, "invalid", "username: at most %d characters, no control characters and no \":\"", MaxUsername)
	}
	return u, nil
}

// Place is the host and repository path a source names, for a sign-in of
// kind: a token is for an https address, a key for an ssh one. An http or
// git address gets no sign-in at all: anyone on the path would read it.
func Place(kind, source string) (host, prefix string, err error) {
	c, err := gitsrc.Parse(source)
	if err != nil {
		return "", "", refuse(400, "address", "%s", err.Error())
	}
	d, ok := gitsrc.Dialed(c.Splits[0].URL)
	if !ok {
		return "", "", refuse(400, "address", "%q is not a repository address a sign-in is for", clip(source, 120))
	}
	switch {
	case d.Scheme == "http" || d.Scheme == "git":
		return "", "", refuse(400, "insecure", "%s is a %s:// address: a sign-in is sent over https or ssh only, never where anyone on the path could read it. Use the repository's https address (https://%s/%s) or its ssh one.", clip(source, 120), d.Scheme, strings.SplitN(d.Host, ":", 2)[0], d.Path)
	case kind == gitsrc.KindToken && d.Scheme != "https":
		return "", "", refuse(400, "kind", "a token is sent over https: %s is an ssh address, which signs in with a key (kind ssh)", clip(source, 120))
	case kind == gitsrc.KindSSH && d.Scheme != "ssh":
		return "", "", refuse(400, "kind", "an ssh key is for an ssh address (git@%s:%s.git): %s is an https one, which signs in with a token (kind token)", d.Host, d.Path, clip(source, 120))
	}
	return d.Host, d.Path, nil
}

// MakeToken keeps a token sign-in. The secret is the caller's to zero.
func (s *Store) MakeToken(n NewSignIn, secret []byte) (SignIn, error) {
	if err := n.check(gitsrc.KindToken); err != nil {
		return SignIn{}, err
	}
	user, err := CleanUsername(n.Username)
	if err != nil {
		return SignIn{}, err
	}
	tok, err := CleanToken(secret)
	if err != nil {
		return SignIn{}, err
	}
	defer clear(tok)
	sg := SignIn{Kind: gitsrc.KindToken, Username: user}
	return s.make(n, sg, "", string(tok))
}

// MakeKey keeps an ssh sign-in of a key gitsrc made (k.Private is the
// caller's to zero).
func (s *Store) MakeKey(n NewSignIn, k *gitsrc.MadeKey) (SignIn, error) {
	if err := n.check(gitsrc.KindSSH); err != nil {
		return SignIn{}, err
	}
	if k == nil || len(k.Private) == 0 || len(k.Host.KnownHosts) == 0 {
		return SignIn{}, refuse(500, "", "no key to keep")
	}
	sg := SignIn{Kind: gitsrc.KindSSH, KeyType: k.Type, PublicKey: k.Public, Fingerprint: k.Fingerprint, Why: k.Why,
		HostKeys: k.Host.Keys}
	return s.make(n, sg, string(k.Host.KnownHosts), string(k.Private))
}

func (s *Store) make(n NewSignIn, sg SignIn, knownHosts, secret string) (SignIn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch s.sealed().State() { // refused before anything is written
	case vault.MapSealed:
		return SignIn{}, ErrSealed
	case vault.MapLocked:
		return SignIn{}, ErrLocked
	}
	f, err := s.load()
	if err != nil {
		return SignIn{}, err
	}
	now := s.o.Now()
	sg.ID, sg.Scope, sg.Tile, sg.Maker, sg.Host, sg.Prefix, sg.CreatedAt = newID(), n.Scope, n.Tile, n.Maker, n.Host, n.Prefix, now.UnixMilli()
	if sg.Kind == gitsrc.KindSSH {
		sg.CheckedAt = sg.CreatedAt // its host was asked just now
	}
	if n.Scope == ScopeDraft {
		sg.ExpiresAt = now.Add(DraftLife).UnixMilli()
	}
	var replaced []entry
	count := 0
	kept := f.SignIns[:0:0]
	for _, e := range f.SignIns {
		switch {
		case n.Scope == ScopeWorkspace && e.Scope == ScopeWorkspace:
			count++
		case n.Scope == ScopeDraft && e.Scope == ScopeDraft && e.Maker == n.Maker:
			count++
		case n.Scope == ScopeTile && e.Scope == ScopeTile && e.Tile == n.Tile && e.Kind == sg.Kind:
			replaced = append(replaced, e) // a tile keeps one sign-in of each kind: the new one takes its place
			continue
		}
		kept = append(kept, e)
	}
	if len(kept) >= MaxEntries {
		return SignIn{}, refuse(409, "too-many", "this workspace keeps at most %d sign-ins for imports, and has as many: remove one first (an admin sees them all)", MaxEntries)
	}
	switch {
	case n.Scope == ScopeWorkspace && count >= MaxWorkspace:
		return SignIn{}, refuse(409, "too-many", "this workspace keeps at most %d sign-ins for imports: remove one first", MaxWorkspace)
	case n.Scope == ScopeDraft && count >= MaxDrafts:
		return SignIn{}, refuse(409, "too-many", "you keep at most %d sign-ins for imports that aren't a tile's yet: they go an hour after they are made, or remove one", MaxDrafts)
	}
	ne := entry{SignIn: sg, KnownHosts: knownHosts}
	if why := ne.broken(); why != "" {
		if entryBytes(ne) > maxEntryBytes {
			return SignIn{}, refuse(400, "too-large", "%s presented more host keys, or larger ones, than a sign-in keeps (%d KiB in all): it can't be kept", sg.Host, maxEntryBytes>>10)
		}
		return SignIn{}, refuse(400, "invalid", "the sign-in isn't one xbind keeps: %s", why)
	}
	update := func(m map[string]string) {
		m[sg.ID] = secret
		for _, e := range replaced {
			delete(m, e.ID)
		}
	}
	err = s.sealed().Update(update)
	if errors.Is(err, vault.ErrMapUnreadable) {
		// sealed under a vault set up again since (or damaged): its secrets
		// are lost whatever is done, and the file is replaced rather than
		// kept as a wall in front of every new sign-in (the review of
		// 2026-12-07); the sign-ins that named them are listed as lost
		slog.Warn("imports: the sign-ins' secrets can't be opened with this vault (it was set up again since they were kept): they are lost, and the file is replaced", "file", "data/imports/"+secretsName)
		audit("secrets-lost", SignIn{}, n.Maker)
		if err = s.sealed().Reset(); err == nil {
			err = s.sealed().Update(update)
		}
	}
	if err := words(err); err != nil {
		return SignIn{}, err
	}
	f.SignIns = append(kept, ne)
	if err := s.write(f); err != nil {
		return SignIn{}, err
	}
	for _, e := range replaced {
		audit("replace", e.SignIn, n.Maker, "with", sg.ID)
	}
	more := []any{}
	if sg.Kind == gitsrc.KindSSH {
		more = append(more, "keyType", sg.KeyType, "fingerprint", sg.Fingerprint)
	} else {
		more = append(more, "username", sg.Username)
	}
	audit("make", sg, n.Maker, more...)
	return sg, nil
}

// Filter says which sign-ins a list holds: every one that matches each
// field set. The routes decide who may ask for what.
type Filter struct {
	Scope string
	Tile  string
	Maker string
	ID    string
}

func (fl Filter) match(sg SignIn) bool {
	return (fl.Scope == "" || sg.Scope == fl.Scope) && (fl.Tile == "" || sg.Tile == fl.Tile) &&
		(fl.Maker == "" || sg.Maker == fl.Maker) && (fl.ID == "" || sg.ID == fl.ID)
}

// List is the sign-ins fl matches, metadata only, newest first. It works
// whatever the vault's state.
func (s *Store) List(fl Filter) ([]SignIn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return nil, err
	}
	out := []SignIn{}
	var held map[string]bool // the ids the secrets hold, when they can be read now
	lostAll := false
	for _, e := range f.SignIns {
		if !fl.match(e.SignIn) {
			continue
		}
		sg := e.SignIn
		if why := e.broken(); why != "" {
			sg.Broken, sg.Error = true, why
		} else {
			if held == nil && !lostAll {
				names, err := s.sealed().Names()
				switch {
				case errors.Is(err, vault.ErrMapUnreadable):
					lostAll = true
				case err == nil:
					held = make(map[string]bool, len(names))
					for _, n := range names {
						held[n] = true
					}
				default:
					held = map[string]bool{} // sealed, locked: nothing is known of the secrets, none is lost
					for _, x := range f.SignIns {
						held[x.ID] = true
					}
				}
			}
			if lostAll || !held[sg.ID] {
				sg.Lost, sg.Error = true, lostWords
			}
		}
		out = append(out, sg)
	}
	slices.SortStableFunc(out, func(a, b SignIn) int { return int(b.CreatedAt - a.CreatedAt) })
	return out, nil
}

// Get is one sign-in's metadata.
func (s *Store) Get(id string) (SignIn, bool) {
	all, err := s.List(Filter{ID: id})
	if err != nil || len(all) == 0 {
		return SignIn{}, false
	}
	return all[0], true
}

// Remove forgets a sign-in, whatever the vault's state (while sealed its
// secret stays in the sealed file, which no id names, until the next write
// that opens it drops it).
func (s *Store) Remove(id, by string) (SignIn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return SignIn{}, err
	}
	i := slices.IndexFunc(f.SignIns, func(e entry) bool { return e.ID == id })
	if i < 0 {
		return SignIn{}, ErrNotFound
	}
	gone := f.SignIns[i].SignIn
	f.SignIns = slices.Delete(f.SignIns, i, i+1)
	if err := s.write(f); err != nil {
		return SignIn{}, err
	}
	audit("remove", gone, by)
	return gone, nil
}

// Attach makes the draft id the sign-in of tile (an import was made, or a
// tile follows a repository now): its scope tile, no expiry. A sign-in of
// the same kind the tile had goes. Only the draft's maker attaches it.
func (s *Store) Attach(id, tile, maker string) (SignIn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return SignIn{}, err
	}
	i := slices.IndexFunc(f.SignIns, func(e entry) bool { return e.ID == id })
	if i < 0 || f.SignIns[i].Scope != ScopeDraft || f.SignIns[i].Maker != maker {
		return SignIn{}, ErrNotFound
	}
	e := f.SignIns[i]
	e.Scope, e.Tile, e.ExpiresAt = ScopeTile, tile, 0
	var replaced []entry
	kept := f.SignIns[:0:0]
	for j, o := range f.SignIns {
		switch {
		case j == i:
			kept = append(kept, e)
		case o.Scope == ScopeTile && o.Tile == tile && o.Kind == e.Kind:
			replaced = append(replaced, o)
		default:
			kept = append(kept, o)
		}
	}
	f.SignIns = kept
	if err := s.write(f); err != nil {
		return SignIn{}, err
	}
	delete(s.claims, id) // the tile's now: the request that claimed it is done with it
	for _, o := range replaced {
		audit("replace", o.SignIn, maker, "with", e.ID)
	}
	audit("attach", e.SignIn, maker)
	return e.SignIn, nil
}

// Claim reserves the draft id for the one request that makes a tile with
// it now (create, attach, settings), at that request's start: a second
// request naming it while the first runs is refused (409, refusal
// "signin") before it makes anything, and a claimed draft doesn't expire
// under the request. → release, for a request that ends without the
// draft becoming its tile's (Attach ends the claim itself). Only its maker
// claims it.
func (s *Store) Claim(id, maker string) (release func(), err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(f.SignIns, func(e entry) bool { return e.ID == id })
	if i < 0 || f.SignIns[i].Scope != ScopeDraft || f.SignIns[i].Maker != maker {
		return nil, ErrNotFound
	}
	if s.claims[id] {
		return nil, refuse(409, "signin", "the sign-in %s is being used by another import being made right now: wait for it to end, or make another sign-in", id)
	}
	if s.claims == nil {
		s.claims = map[string]bool{}
	}
	s.claims[id] = true
	return func() {
		s.mu.Lock()
		delete(s.claims, id)
		s.mu.Unlock()
	}, nil
}

// SweepTiles drops the sign-ins of tiles that have no import any more
// (Options.Imported): xbind saw a tile deleted, or a tile stop following.
// It asks Imported once per tile the store knows has a sign-in and reads
// nothing more while every one still has its import. → what went.
func (s *Store) SweepTiles() []SignIn {
	if s.o.Imported == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tiles != nil {
		all := true
		for t := range s.tiles {
			if !s.o.Imported(t) {
				all = false
				break
			}
		}
		if all {
			return nil
		}
	}
	_, gone, err := s.loadDropped()
	if err != nil {
		slog.Warn("imports: the sign-ins of tiles that are gone couldn't be dropped", "err", err)
	}
	return gone
}

// TileGone drops tile's sign-ins: it stopped following its repository, or
// a tile is being made at its path (the plane's ImportGone). → what went.
func (s *Store) TileGone(tile, why string) []SignIn {
	return s.dropWhere(func(e entry) bool { return e.Scope == ScopeTile && e.Tile == tile }, why)
}

// TileHost drops tile's sign-ins that aren't for host: its source changed
// host, and a sign-in is never sent to another one. → what went.
func (s *Store) TileHost(tile, host string) []SignIn {
	return s.dropWhere(func(e entry) bool { return e.Scope == ScopeTile && e.Tile == tile && e.Host != host },
		"the tile's source moved to another host")
}

// TileMoved makes the sign-ins of tile from the ones of tile to (a tile
// whose path changed keeps its sign-in, as it keeps its record).
func (s *Store) TileMoved(from, to string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		slog.Warn("imports: a moved tile's sign-ins couldn't follow it", "tile", from, "to", to, "err", err)
		return
	}
	changed := false
	for i := range f.SignIns {
		if e := &f.SignIns[i]; e.Scope == ScopeTile && e.Tile == from {
			e.Tile, changed = to, true
			audit("move", e.SignIn, "xbind", "from", from)
		}
	}
	if changed {
		if err := s.write(f); err != nil {
			slog.Warn("imports: a moved tile's sign-ins couldn't follow it", "tile", from, "to", to, "err", err)
		}
	}
}

func (s *Store) dropWhere(drop func(entry) bool, why string) []SignIn {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		slog.Warn("imports: sign-ins couldn't be dropped", "why", why, "err", err)
		return nil
	}
	var gone []SignIn
	kept := f.SignIns[:0:0]
	for _, e := range f.SignIns {
		if drop(e) {
			gone = append(gone, e.SignIn)
			continue
		}
		kept = append(kept, e)
	}
	if len(gone) == 0 {
		return nil
	}
	f.SignIns = kept
	if err := s.write(f); err != nil {
		slog.Warn("imports: sign-ins couldn't be dropped", "why", why, "err", err)
		return nil
	}
	for _, g := range gone {
		audit("drop", g, "xbind", "why", why)
	}
	return gone
}

// SetHostKeys makes an ssh sign-in trust the host keys hk instead of those
// it trusted (a person compared them with what the host publishes).
func (s *Store) SetHostKeys(id string, hk gitsrc.HostKeys, by string) (SignIn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return SignIn{}, err
	}
	i := slices.IndexFunc(f.SignIns, func(e entry) bool { return e.ID == id })
	if i < 0 {
		return SignIn{}, ErrNotFound
	}
	e := &f.SignIns[i]
	if e.Kind != gitsrc.KindSSH || len(hk.KnownHosts) == 0 {
		return SignIn{}, refuse(400, "invalid", "only an ssh sign-in trusts host keys")
	}
	e.HostKeys, e.KnownHosts = hk.Keys, string(hk.KnownHosts)
	if err := s.write(f); err != nil {
		return SignIn{}, err
	}
	fps := make([]string, len(hk.Keys))
	for i, k := range hk.Keys {
		fps[i] = k.Fingerprint
	}
	audit("hostkey", e.SignIn, by, "fingerprints", strings.Join(fps, ","))
	return e.SignIn, nil
}

func readBounded(path string, max int64) ([]byte, error) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	b, err := io.ReadAll(io.LimitReader(fh, max+1))
	if err == nil && int64(len(b)) > max {
		err = errors.New(filepath.Base(path) + " is larger than xbind reads")
	}
	return b, err
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}
