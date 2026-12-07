package gitauth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/gitsrc"
)

// fakeSealer seals by reversing the bytes under a tag of the label.
type fakeSealer struct{ init, sealed bool }

func (f *fakeSealer) Initialized() bool { return f.init }
func (f *fakeSealer) Sealed() bool      { return f.sealed }
func (f *fakeSealer) EncryptFor(label string, pt []byte) ([]byte, error) {
	out := []byte(label + ":")
	for i := len(pt) - 1; i >= 0; i-- {
		out = append(out, pt[i]^0x5a)
	}
	return out, nil
}
func (f *fakeSealer) DecryptFor(label string, blob []byte) ([]byte, error) {
	rest, ok := bytes.CutPrefix(blob, []byte(label+":"))
	if !ok {
		return nil, errors.New("another label")
	}
	out := make([]byte, 0, len(rest))
	for i := len(rest) - 1; i >= 0; i-- {
		out = append(out, rest[i]^0x5a)
	}
	return out, nil
}

const secret = "store-test-secret-0123456789-not-a-real-token"

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func newStore(t *testing.T) (*Store, *fakeSealer, *clock) {
	t.Helper()
	v := &fakeSealer{init: true}
	c := &clock{t: time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)}
	return New(Options{Dir: filepath.Join(t.TempDir(), "data", "imports"), Vault: v, Now: c.now}), v, c
}

func mustToken(t *testing.T, s *Store, n NewSignIn) SignIn {
	t.Helper()
	sg, err := s.MakeToken(n, []byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	return sg
}

func use(t *testing.T, s *Store, sc gitsrc.Scope, url string) string {
	t.Helper()
	a, id, err := s.Use(sc, url)
	if err != nil {
		t.Fatalf("use %s: %v", url, err)
	}
	if a == nil {
		return ""
	}
	return id
}

// covers D296 — which sign-in a run gets, decided from the address it dials:
// the draft or tile sign-in it is for when host and kind fit, else the
// workspace's longest prefix, else none.
func TestPick(t *testing.T) {
	t.Parallel()
	s, _, _ := newStore(t)
	ws := mustToken(t, s, NewSignIn{Scope: ScopeWorkspace, Maker: "owner", Host: "github.com"})
	acme := mustToken(t, s, NewSignIn{Scope: ScopeWorkspace, Maker: "owner", Host: "github.com", Prefix: "acme"})
	tiles := mustToken(t, s, NewSignIn{Scope: ScopeWorkspace, Maker: "owner", Host: "github.com", Prefix: "acme/tiles"})
	gitlab := mustToken(t, s, NewSignIn{Scope: ScopeWorkspace, Maker: "owner", Host: "gitlab.example:8443", Prefix: "grp"})
	draft := mustToken(t, s, NewSignIn{Scope: ScopeDraft, Maker: "user:ana", Host: "github.com", Prefix: "ana/private"})
	tile := mustToken(t, s, NewSignIn{Scope: ScopeTile, Tile: "apps/cal", Maker: "user:ana", Host: "github.com", Prefix: "ana/cal"})
	other := mustToken(t, s, NewSignIn{Scope: ScopeTile, Tile: "apps/other", Maker: "user:bo", Host: "github.com"})

	for _, tc := range []struct {
		name  string
		scope gitsrc.Scope
		url   string
		want  string
	}{
		{"host only", gitsrc.Scope{}, "https://github.com/someone/x.git", ws.ID},
		{"a prefix", gitsrc.Scope{}, "https://github.com/acme/other", acme.ID},
		{"the longest prefix", gitsrc.Scope{}, "https://github.com/acme/tiles.git", tiles.ID},
		{"whole segments", gitsrc.Scope{}, "https://github.com/acme-corp/x", ws.ID},
		{"under the longest", gitsrc.Scope{}, "https://github.com/acme/tiles/sub.git", tiles.ID},
		{"a port", gitsrc.Scope{}, "https://gitlab.example:8443/grp/x.git", gitlab.ID},
		{"another port", gitsrc.Scope{}, "https://gitlab.example/grp/x.git", ""},
		{"plain http: none", gitsrc.Scope{}, "http://github.com/acme/tiles.git", ""},
		{"git://: none", gitsrc.Scope{}, "git://github.com/acme/tiles.git", ""},
		{"ssh: a token doesn't fit", gitsrc.Scope{}, "git@github.com:acme/tiles.git", ""},
		{"the draft by its id", gitsrc.Scope{SignIn: draft.ID}, "https://github.com/ana/private.git", draft.ID},
		{"a draft for another host: the workspace's", gitsrc.Scope{SignIn: draft.ID}, "https://gitlab.example:8443/grp/x.git", gitlab.ID},
		{"the tile's", gitsrc.Scope{Tile: "apps/cal"}, "https://github.com/ana/cal.git", tile.ID},
		{"the tile's, by its id", gitsrc.Scope{Tile: "apps/cal", SignIn: tile.ID}, "https://github.com/ana/cal.git", tile.ID},
		{"another tile's by its id: never", gitsrc.Scope{Tile: "apps/cal", SignIn: other.ID}, "https://github.com/x/y.git", tile.ID},
		{"another tile's, no tile named: never", gitsrc.Scope{SignIn: other.ID}, "https://github.com/x/y.git", ws.ID},
		{"a workspace one by its id: by its prefix only", gitsrc.Scope{SignIn: tiles.ID}, "https://github.com/acme/x.git", acme.ID},
		{"the tile's is for its host alone", gitsrc.Scope{Tile: "apps/cal"}, "https://git.example/a/b.git", ""},
		{"a tile without one: the workspace's", gitsrc.Scope{Tile: "apps/none"}, "https://github.com/acme/tiles.git", tiles.ID},
	} {
		if got := use(t, s, tc.scope, tc.url); got != tc.want {
			t.Errorf("%s: %s got %q, want %q", tc.name, tc.url, got, tc.want)
		}
	}
	a, _, _ := s.Use(gitsrc.Scope{}, "https://github.com/acme/tiles.git")
	if a == nil || a.Kind != gitsrc.KindToken || a.Username != "git" || a.Host != "github.com" {
		t.Errorf("the credential: %+v", a)
	}
}

// covers D296 — no read, file, log line or error carries a secret; the
// metadata is 0600 and the secrets sealed.
func TestNoSecretOutsideTheVault(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(old)

	s, _, _ := newStore(t)
	sg := mustToken(t, s, NewSignIn{Scope: ScopeWorkspace, Maker: "owner", Host: "github.com", Username: "ana"})
	key := &gitsrc.MadeKey{Type: gitsrc.KeyRSA, Private: []byte("-----BEGIN OPENSSH PRIVATE KEY-----\nKEYSECRETKEYSECRET\n-----END OPENSSH PRIVATE KEY-----\n"),
		Public: "ssh-rsa " + keyBlob("ssh-rsa", 64, 3) + " xbin-import", Fingerprint: "SHA256:x", Why: "github.com does not accept post-quantum keys yet",
		Host: gitsrc.HostKeys{Keys: []gitsrc.HostKey{{Type: "ssh-ed25519", Fingerprint: "SHA256:h"}}, KnownHosts: []byte("github.com ssh-ed25519 " + keyBlob("ssh-ed25519", 32, 1) + "\n")}}
	ks, err := s.MakeKey(NewSignIn{Scope: ScopeTile, Tile: "apps/x", Maker: "user:ana", Host: "github.com"}, key)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Use(gitsrc.Scope{Tile: "apps/x"}, "git@github.com:acme/x.git"); err != nil {
		t.Fatal(err)
	}
	all, _ := s.List(Filter{})
	listed, _ := json.Marshal(all)
	meta, _ := os.ReadFile(filepath.Join(s.o.Dir, metaName))
	sealed, _ := os.ReadFile(filepath.Join(s.o.Dir, secretsName))
	_, err = s.MakeToken(NewSignIn{Scope: ScopeWorkspace, Maker: "owner", Host: "github.com"}, []byte(secret+"\nsecond line"))
	for what, text := range map[string]string{"list": string(listed), "metadata file": string(meta), "secrets file": string(sealed),
		"log": logs.String(), "refusal": err.Error()} {
		for _, leak := range []string{"SECRET", "glpat"} {
			if strings.Contains(text, leak) {
				t.Errorf("the %s carries a secret: %s", what, text)
			}
		}
	}
	for _, name := range []string{metaName, secretsName} {
		if fi, err := os.Stat(filepath.Join(s.o.Dir, name)); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", name, fi, err)
		}
	}
	if !strings.Contains(logs.String(), "imports.signin.make") || !strings.Contains(logs.String(), "imports.signin.use") || !strings.Contains(logs.String(), sg.ID) || !strings.Contains(logs.String(), ks.ID) {
		t.Errorf("the audit log misses a make or a use: %s", logs.String())
	}
	if _, err := s.Remove(sg.ID, "owner"); err != nil || !strings.Contains(logs.String(), "imports.signin.remove") {
		t.Errorf("remove: %v %s", err, logs.String())
	}
}

// covers D296 — the vault's states: lists work while it is sealed, making is
// refused with its sentence, a run that needs one fails saying an admin
// unseals; locked (no vault) never keeps a secret in the clear; plaintext
// mode keeps it 0600 in the clear, as every vault file then.
func TestVaultStates(t *testing.T) {
	t.Parallel()
	s, v, _ := newStore(t)
	sg := mustToken(t, s, NewSignIn{Scope: ScopeWorkspace, Maker: "owner", Host: "github.com"})
	v.sealed = true
	if l, err := s.List(Filter{}); err != nil || len(l) != 1 || s.VaultState() != "sealed" {
		t.Errorf("list while sealed: %v %v", l, err)
	}
	if _, err := s.MakeToken(NewSignIn{Scope: ScopeWorkspace, Maker: "owner", Host: "gitlab.com"}, []byte(secret)); !errors.Is(err, ErrSealed) {
		t.Errorf("make while sealed: %v", err)
	}
	a, id, err := s.Use(gitsrc.Scope{}, "https://github.com/acme/x.git")
	if a != nil || id != sg.ID || err == nil || !strings.Contains(err.Error(), "sealed: an admin unseals it") {
		t.Errorf("use while sealed: %v %s %v", a, id, err)
	}
	if _, err := s.Remove(sg.ID, "owner"); err != nil {
		t.Errorf("remove while sealed: %v", err)
	}
	v.sealed = false
	if names, _ := s.sealed().Names(); len(names) != 1 {
		t.Errorf("before the next write: %v", names)
	}
	mustToken(t, s, NewSignIn{Scope: ScopeWorkspace, Maker: "owner", Host: "gitlab.com"})
	if names, _ := s.sealed().Names(); len(names) != 1 {
		t.Errorf("a secret removed while sealed wasn't dropped at the next write: %v", names)
	}

	locked := New(Options{Dir: t.TempDir()})
	if _, err := locked.MakeToken(NewSignIn{Scope: ScopeWorkspace, Maker: "owner", Host: "github.com"}, []byte(secret)); !errors.Is(err, ErrLocked) {
		t.Errorf("make with no vault: %v", err)
	}
	plain := New(Options{Dir: t.TempDir(), Plaintext: func() bool { return true }})
	if _, err := plain.MakeToken(NewSignIn{Scope: ScopeWorkspace, Maker: "owner", Host: "github.com"}, []byte(secret)); err != nil {
		t.Errorf("plaintext mode: %v", err)
	}
	if a, _, err := plain.Use(gitsrc.Scope{}, "https://github.com/x/y"); a == nil || err != nil {
		t.Errorf("plaintext use: %v %v", a, err)
	}
}

// covers D296 — drafts: their maker's alone, an hour long unless a tile
// takes them; a tile's sign-in goes with the tile's import and never goes to
// another host.
func TestDraftsAndTiles(t *testing.T) {
	t.Parallel()
	s, _, c := newStore(t)
	d := mustToken(t, s, NewSignIn{Scope: ScopeDraft, Maker: "user:ana", Host: "github.com", Prefix: "ana/x"})
	if d.ExpiresAt != c.now().Add(time.Hour).UnixMilli() {
		t.Errorf("expires %d", d.ExpiresAt)
	}
	if _, err := s.Attach(d.ID, "apps/x", "user:bo"); !errors.Is(err, ErrNotFound) {
		t.Errorf("another person attached ana's draft: %v", err)
	}
	old := mustToken(t, s, NewSignIn{Scope: ScopeTile, Tile: "apps/x", Maker: "user:ana", Host: "github.com"})
	got, err := s.Attach(d.ID, "apps/x", "user:ana")
	if err != nil || got.Scope != ScopeTile || got.Tile != "apps/x" || got.ExpiresAt != 0 {
		t.Fatalf("attach: %+v %v", got, err)
	}
	if _, ok := s.Get(old.ID); ok {
		t.Error("the tile's earlier token sign-in stayed beside the new one")
	}
	c.add(2 * time.Hour)
	if _, ok := s.Get(d.ID); !ok {
		t.Error("an attached draft expired")
	}
	d2 := mustToken(t, s, NewSignIn{Scope: ScopeDraft, Maker: "user:ana", Host: "github.com"})
	c.add(time.Hour)
	if _, ok := s.Get(d2.ID); ok {
		t.Error("a draft outlived its hour")
	}
	if names, _ := s.sealed().Names(); len(names) != 1 {
		t.Errorf("an expired draft's secret stayed: %v", names)
	}
	if gone := s.TileHost("apps/x", "gitlab.com"); len(gone) != 1 {
		t.Errorf("the source moved host: %v", gone)
	}
	mustToken(t, s, NewSignIn{Scope: ScopeTile, Tile: "apps/y", Maker: "user:ana", Host: "github.com"})
	s.TileMoved("apps/y", "apps/z")
	if l, _ := s.List(Filter{Tile: "apps/z"}); len(l) != 1 {
		t.Errorf("a moved tile's sign-in: %v", l)
	}
	if gone := s.TileGone("apps/z", "stopped following"); len(gone) != 1 {
		t.Errorf("tile gone: %v", gone)
	}
	for i := range MaxDrafts {
		if _, err := s.MakeToken(NewSignIn{Scope: ScopeDraft, Maker: "user:bo", Host: "github.com"}, []byte(secret)); err != nil {
			t.Fatalf("draft %d: %v", i, err)
		}
	}
	if _, err := s.MakeToken(NewSignIn{Scope: ScopeDraft, Maker: "user:bo", Host: "github.com"}, []byte(secret)); err == nil {
		t.Error("drafts without bound")
	}
}

// covers D296 — what a sign-in may hold.
func TestBounds(t *testing.T) {
	t.Parallel()
	s, _, _ := newStore(t)
	n := NewSignIn{Scope: ScopeWorkspace, Maker: "owner", Host: "github.com"}
	for name, tok := range map[string]string{"empty": "  ", "two lines": "a\nb", "a tab": "a\tb", "too long": strings.Repeat("x", MaxSecret+1),
		"not utf-8": "\xff\xfe", "a NUL": "a\x00b"} {
		if _, err := s.MakeToken(n, []byte(tok)); err == nil {
			t.Errorf("token %s was kept", name)
		}
	}
	if _, err := s.MakeToken(n, []byte(strings.Repeat("x", MaxSecret))); err != nil {
		t.Errorf("a token of the largest size: %v", err)
	}
	for _, u := range []string{"a:b", "a\nb", strings.Repeat("u", MaxUsername+1)} {
		if _, err := s.MakeToken(NewSignIn{Scope: ScopeWorkspace, Maker: "owner", Host: "github.com", Username: u}, []byte(secret)); err == nil {
			t.Errorf("user name %q was kept", u)
		}
	}
	for _, p := range []string{"a/../b", "a//b", "./a", "a\\b", "a%2fb", "a/\x01"} {
		if _, err := s.MakeToken(NewSignIn{Scope: ScopeWorkspace, Maker: "owner", Host: "github.com", Prefix: p}, []byte(secret)); err == nil {
			t.Errorf("prefix %q was kept", p)
		}
	}
	for _, h := range []string{"", "-x.example", "a b", "user@github.com", "github.com/acme", "http://github.com"} {
		if _, err := s.MakeToken(NewSignIn{Scope: ScopeWorkspace, Maker: "owner", Host: h}, []byte(secret)); err == nil {
			t.Errorf("host %q was kept", h)
		}
	}
	if sg, err := s.MakeToken(NewSignIn{Scope: ScopeWorkspace, Maker: "owner", Host: "GitHub.com:443", Prefix: "/acme/tiles.git/"}, []byte(secret)); err != nil || sg.Host != "github.com" || sg.Prefix != "acme/tiles" {
		t.Errorf("normal form: %+v %v", sg, err)
	}
	for _, tc := range []struct{ kind, source, refusal string }{
		{gitsrc.KindToken, "http://git.example/acme/x.git", "insecure"},
		{gitsrc.KindToken, "git://git.example/acme/x.git", "insecure"},
		{gitsrc.KindToken, "git@github.com:acme/x.git", "kind"},
		{gitsrc.KindSSH, "github.com/acme/x", "kind"},
	} {
		var e *Error
		if _, _, err := Place(tc.kind, tc.source); !errors.As(err, &e) || e.Refusal != tc.refusal {
			t.Errorf("%s for %s: %v", tc.kind, tc.source, err)
		}
	}
	if h, p, err := Place(gitsrc.KindToken, "github.com/acme/tiles/cal"); err != nil || h != "github.com" || p != "acme/tiles" {
		t.Errorf("place: %s %s %v", h, p, err)
	}
	// at most MaxWorkspace workspace sign-ins
	for i := 2; i < MaxWorkspace; i++ {
		mustToken(t, s, NewSignIn{Scope: ScopeWorkspace, Maker: "owner", Host: "github.com", Prefix: "o" + string(rune('a'+i%26))})
	}
	if _, err := s.MakeToken(n, []byte(secret)); err == nil {
		t.Error("more than the bound of workspace sign-ins")
	}
}

// covers D296 — a host that has since begun to accept post-quantum keys is
// asked at most once a day, on a tile's daily check.
func TestRecheckPostQuantum(t *testing.T) {
	t.Parallel()
	s, _, c := newStore(t)
	kh := "codeberg.org ssh-ed25519 " + keyBlob("ssh-ed25519", 32, 1) + "\n"
	key := &gitsrc.MadeKey{Type: gitsrc.KeyRSA, Private: []byte("k"), Public: "ssh-rsa " + keyBlob("ssh-rsa", 64, 3) + " xbin-import",
		Host: gitsrc.HostKeys{KnownHosts: []byte(kh)}}
	sg, err := s.MakeKey(NewSignIn{Scope: ScopeTile, Tile: "apps/x", Maker: "user:ana", Host: "codeberg.org"}, key)
	if err != nil {
		t.Fatal(err)
	}
	asked := 0
	ask := func(_ context.Context, _ string, known []byte) (bool, error) {
		asked++
		if string(known) != kh {
			t.Errorf("asked with %q", known)
		}
		return true, nil
	}
	sc, url := gitsrc.Scope{Tile: "apps/x"}, "git@codeberg.org:ana/x.git"
	s.RecheckPostQuantum(context.Background(), sc, url, ask)
	if asked != 0 {
		t.Error("asked on the day the key was made")
	}
	c.add(25 * time.Hour)
	s.RecheckPostQuantum(context.Background(), sc, url, ask)
	s.RecheckPostQuantum(context.Background(), sc, url, ask)
	if got, _ := s.Get(sg.ID); asked != 1 || !got.CanBePostQuantum {
		t.Errorf("asked %d times; %+v", asked, got)
	}
}
