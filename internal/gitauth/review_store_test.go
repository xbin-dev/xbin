package gitauth

// The review of 2026-12-07 (V1) on the store of sign-ins: its probes, kept
// as regression tests, each naming the finding it closes.

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/gitsrc"
)

// otherKeySealer is the vault after it was set up again: the same files,
// a barrier that can't open them.
type otherKeySealer struct{ fakeSealer }

func (f *otherKeySealer) DecryptFor(string, []byte) ([]byte, error) {
	return nil, errors.New("cipher: message authentication failed")
}

// covers the review of 2026-12-07, finding 6 — after the vault is set up
// again the sealed secrets can't be opened: a list still works and marks
// each sign-in whose secret is gone (lost, with the sentence), removing
// works, making a new one works (the unreadable file is replaced, not kept
// as a wall), and a run that needs a lost one says to make it again.
func TestVaultSetUpAgain(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "data", "imports")
	s := New(Options{Dir: dir, Vault: &fakeSealer{init: true}})
	old, err := s.MakeToken(NewSignIn{Scope: ScopeWorkspace, Maker: "owner", Host: "github.com", Prefix: "acme"}, []byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	gone, err := s.MakeToken(NewSignIn{Scope: ScopeWorkspace, Maker: "owner", Host: "codeberg.org"}, []byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	s2 := New(Options{Dir: dir, Vault: &otherKeySealer{fakeSealer{init: true}}})
	l, err := s2.List(Filter{})
	if err != nil || len(l) != 2 {
		t.Fatalf("the list after the vault was set up again: %+v %v", l, err)
	}
	for _, sg := range l {
		if !sg.Lost || !strings.Contains(sg.Error, "make it again") {
			t.Errorf("not marked lost: %+v", sg)
		}
	}
	_, _, err = s2.Use(gitsrc.Scope{}, "https://github.com/acme/x")
	if err == nil || !strings.Contains(err.Error(), "make it again") || strings.Count(err.Error(), "make it again") != 1 {
		t.Errorf("a run that needs a lost sign-in: %v", err)
	}
	if _, err := s2.Remove(gone.ID, "owner"); err != nil {
		t.Errorf("remove: %v", err)
	}
	made, err := s2.MakeToken(NewSignIn{Scope: ScopeWorkspace, Maker: "owner", Host: "gitlab.com", Prefix: "acme"}, []byte(secret))
	if err != nil {
		t.Fatalf("make after the vault was set up again: %v", err)
	}
	if got := use(t, s2, gitsrc.Scope{}, "https://gitlab.com/acme/x"); got != made.ID {
		t.Errorf("the new sign-in isn't used: %q", got)
	}
	if l, _ := s2.List(Filter{ID: old.ID}); len(l) != 1 || !l[0].Lost {
		t.Errorf("the old one, still listed: %+v", l)
	}
	if l, _ := s2.List(Filter{ID: made.ID}); len(l) != 1 || l[0].Lost || l[0].Error != "" {
		t.Errorf("the new one: %+v", l)
	}
}

// edBlob is an ssh public key blob of type typ with n bytes of b after it.
func keyBlob(typ string, n int, b byte) string {
	blob := binary.BigEndian.AppendUint32(nil, uint32(len(typ)))
	blob = append(blob, typ...)
	blob = binary.BigEndian.AppendUint32(blob, uint32(n))
	for i := 0; i < n; i++ {
		blob = append(blob, b)
	}
	return base64.StdEncoding.EncodeToString(blob)
}

// covers the review of 2026-12-07, finding 8 (a) — what the store reads
// from its files is checked again with the bounds it was written under
// before any use (git reads a credential helper's output line by line, ssh
// a known_hosts file's markers): an entry that fails is unusable — a run
// that would use it fails with a sentence — and listed as broken.
func TestStoreReadsBackWhatItChecks(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "data", "imports")
	plain := func() bool { return true }
	s := New(Options{Dir: dir, Plaintext: plain})
	tok, err := s.MakeToken(NewSignIn{Scope: ScopeWorkspace, Maker: "owner", Host: "github.com", Prefix: "acme", Username: "ana"}, []byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	read := func() file {
		b, _ := os.ReadFile(filepath.Join(dir, metaName))
		var f file
		if err := json.Unmarshal(b, &f); err != nil {
			t.Fatal(err)
		}
		return f
	}
	write := func(f file) {
		b, _ := json.Marshal(f)
		if err := os.WriteFile(filepath.Join(dir, metaName), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	good := read()
	for name, edit := range map[string]func(e *entry){
		"a user name with a newline": func(e *entry) { e.Username = "ana\nhost=evil.example" },
		"a host with a newline":      func(e *entry) { e.Host = "github.com\nhost=evil.example" },
		"a host in another form":     func(e *entry) { e.Host = "GitHub.com:443" },
		"a prefix that climbs":       func(e *entry) { e.Prefix = "acme/../x" },
		"a kind it isn't":            func(e *entry) { e.Kind = "password" },
		"a scope it isn't":           func(e *entry) { e.Scope = "everyone" },
		"an id it didn't make":       func(e *entry) { e.ID = "sg_../../x" },
		"known_hosts on a token":     func(e *entry) { e.KnownHosts = "github.com ssh-ed25519 " + keyBlob("ssh-ed25519", 32, 1) + "\n" },
	} {
		f := read()
		edit(&f.SignIns[0])
		write(f)
		s2 := New(Options{Dir: dir, Plaintext: plain})
		l, err := s2.List(Filter{})
		if err != nil || len(l) != 1 || !l[0].Broken || l[0].Error == "" {
			t.Errorf("%s: listed %+v %v", name, l, err)
		}
		if a, _, err := s2.Use(gitsrc.Scope{SignIn: l[0].ID}, "https://github.com/acme/x"); a != nil {
			t.Errorf("%s: handed out (%v)", name, err)
		}
	}
	write(good)
	// the secret as the plaintext file holds it, hand-edited
	if err := os.WriteFile(filepath.Join(dir, secretsName), []byte(`{"keys":{"`+tok.ID+`":"tok\nhost=evil.example"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s3 := New(Options{Dir: dir, Plaintext: plain})
	a, _, err := s3.Use(gitsrc.Scope{}, "https://github.com/acme/x")
	if a != nil || err == nil || !strings.Contains(err.Error(), "broken") {
		t.Errorf("a token with a newline was handed out: %v %v", a != nil, err)
	}
}

// covers the review of 2026-12-07, finding 8 (a) — an ssh sign-in's
// known_hosts lines are xbind's own form alone: a marker line
// (@cert-authority, @revoked), a pattern, another host's line or a key of
// another type is broken.
func TestStoreReadsBackKnownHosts(t *testing.T) {
	t.Parallel()
	s, _, _ := newStore(t)
	k := &gitsrc.MadeKey{Type: gitsrc.KeyRSA, Private: []byte("-----BEGIN OPENSSH PRIVATE KEY-----\nAAAA\n-----END OPENSSH PRIVATE KEY-----\n"),
		Public: "ssh-rsa " + keyBlob("ssh-rsa", 64, 3) + " xbin-import", Fingerprint: "SHA256:x",
		Host: gitsrc.HostKeys{Keys: []gitsrc.HostKey{{Type: "ssh-ed25519", Fingerprint: "SHA256:y"}}, KnownHosts: []byte("git.example ssh-ed25519 " + keyBlob("ssh-ed25519", 32, 1) + "\n")}}
	sg, err := s.MakeKey(NewSignIn{Scope: ScopeWorkspace, Maker: "owner", Host: "git.example"}, k)
	if err != nil {
		t.Fatal(err)
	}
	for _, kh := range []string{
		"@cert-authority * ssh-ed25519 " + keyBlob("ssh-ed25519", 32, 1) + "\n",
		"@revoked git.example ssh-ed25519 " + keyBlob("ssh-ed25519", 32, 1) + "\n",
		"* ssh-ed25519 " + keyBlob("ssh-ed25519", 32, 1) + "\n",
		"evil.example ssh-ed25519 " + keyBlob("ssh-ed25519", 32, 1) + "\n",
		"git.example ssh-rsa " + keyBlob("ssh-ed25519", 32, 1) + "\n",
	} {
		b, _ := os.ReadFile(s.path())
		var f file
		_ = json.Unmarshal(b, &f)
		f.SignIns[0].KnownHosts = kh
		b, _ = json.Marshal(f)
		_ = os.WriteFile(s.path(), b, 0o600)
		s2 := New(Options{Dir: s.o.Dir, Vault: s.o.Vault})
		if l, _ := s2.List(Filter{ID: sg.ID}); len(l) != 1 || !l[0].Broken {
			t.Errorf("known_hosts %q: %+v", kh, l)
		}
		if a, _, _ := s2.Use(gitsrc.Scope{}, "ssh://git@git.example/acme/x.git"); a != nil {
			t.Errorf("known_hosts %q: handed out", kh)
		}
	}
}

// covers the review of 2026-12-07, finding 7 — a tile's sign-in goes with
// its tile: whenever the store reads its file (a list, a run, a draft's
// expiry), a tile sign-in whose tile has no import any more is dropped (one
// lookup per entry, no walk), and SweepTiles drops them when xbind sees a
// tile deleted, reading nothing while every tile it knows is there.
func TestDeletedTilesSignInsGo(t *testing.T) {
	t.Parallel()
	imported := map[string]bool{"apps/live": true, "apps/gone": true}
	asked := 0
	v := &fakeSealer{init: true}
	s := New(Options{Dir: filepath.Join(t.TempDir(), "data", "imports"), Vault: v,
		Imported: func(tile string) bool { asked++; return imported[tile] }})
	live := mustToken(t, s, NewSignIn{Scope: ScopeTile, Tile: "apps/live", Maker: "user:ana", Host: "github.com"})
	gone := mustToken(t, s, NewSignIn{Scope: ScopeTile, Tile: "apps/gone", Maker: "user:ana", Host: "github.com"})
	ws := mustToken(t, s, NewSignIn{Scope: ScopeWorkspace, Maker: "owner", Host: "github.com"})
	asked = 0
	if dropped := s.SweepTiles(); len(dropped) != 0 || asked != 2 {
		t.Errorf("a sweep with every tile there: dropped %v, asked %d", dropped, asked)
	}
	delete(imported, "apps/gone")
	if dropped := s.SweepTiles(); len(dropped) != 1 || dropped[0].ID != gone.ID {
		t.Errorf("the sweep after a tile was deleted: %v", dropped)
	}
	if names, _ := s.sealed().Names(); len(names) != 2 {
		t.Errorf("the deleted tile's secret stayed: %v", names)
	}
	// lazily too: a list drops what a deletion left
	delete(imported, "apps/live")
	l, _ := s.List(Filter{})
	if len(l) != 1 || l[0].ID != ws.ID {
		t.Errorf("the list after the second tile went: %+v (live was %s)", l, live.ID)
	}
}

// covers the review of 2026-12-07, finding 8 (e) — a draft is claimed by
// the request that makes its tile, at its start: a second request naming
// it is refused (409, refusal "signin") before anything is made; the claim
// ends with the attach, or is released by a request that was refused; and
// a claimed draft doesn't expire under it.
func TestOneRequestClaimsADraft(t *testing.T) {
	t.Parallel()
	s, _, c := newStore(t)
	d := mustToken(t, s, NewSignIn{Scope: ScopeDraft, Maker: "user:ana", Host: "github.com"})
	if _, err := s.Claim(d.ID, "user:bo"); !errors.Is(err, ErrNotFound) {
		t.Errorf("another person claimed ana's draft: %v", err)
	}
	release, err := s.Claim(d.ID, "user:ana")
	if err != nil {
		t.Fatal(err)
	}
	var e *Error
	if _, err := s.Claim(d.ID, "user:ana"); !errors.As(err, &e) || e.Status != 409 || e.Refusal != "signin" {
		t.Errorf("a second claim: %v", err)
	}
	release()
	release2, err := s.Claim(d.ID, "user:ana")
	if err != nil {
		t.Fatalf("a claim after the first was released: %v", err)
	}
	c.add(2 * time.Hour)
	if _, ok := s.Get(d.ID); !ok {
		t.Fatal("a claimed draft expired")
	}
	if _, err := s.Attach(d.ID, "apps/x", "user:ana"); err != nil {
		t.Fatalf("attach: %v", err)
	}
	release2() // (nothing: the attach ended the claim)
	if _, err := s.Claim(d.ID, "user:ana"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a tile's sign-in claimed as a draft: %v", err)
	}
}

// covers the review of 2026-12-07, finding 8 (f) — the metadata file can't
// pass its read bound: at most MaxEntries sign-ins, each at most
// maxEntryBytes as the file writes it, which together fit maxFile; a make
// past either is refused with a sentence, and nothing is written.
func TestTheFileStaysWithinItsBound(t *testing.T) {
	t.Parallel()
	if wrapper := len(`{"v":1,"signins":[]}`) + 64; wrapper+MaxEntries*maxEntryBytes > maxFile {
		t.Fatalf("%d sign-ins of %d bytes don't fit the %d bytes read", MaxEntries, maxEntryBytes, maxFile)
	}
	s, _, _ := newStore(t)
	// a host that presents many large keys: its sign-in is larger than one may be
	var kh strings.Builder
	var keys []gitsrc.HostKey
	for i := range 16 {
		kh.WriteString("git.example ssh-rsa " + keyBlob("ssh-rsa", 2200, byte(i+1)) + "\n")
		keys = append(keys, gitsrc.HostKey{Type: "ssh-rsa", Fingerprint: "SHA256:" + strings.Repeat("x", 43)})
	}
	k := &gitsrc.MadeKey{Type: gitsrc.KeyRSA, Private: []byte("-----BEGIN OPENSSH PRIVATE KEY-----\nAAAA\n-----END OPENSSH PRIVATE KEY-----\n"),
		Public: "ssh-rsa " + keyBlob("ssh-rsa", 64, 3) + " xbin-import", Fingerprint: "SHA256:x", Host: gitsrc.HostKeys{Keys: keys, KnownHosts: []byte(kh.String())}}
	var e *Error
	if _, err := s.MakeKey(NewSignIn{Scope: ScopeWorkspace, Maker: "owner", Host: "git.example"}, k); !errors.As(err, &e) || e.Status/100 != 4 {
		t.Errorf("a sign-in larger than one may be: %v", err)
	}
	// the count: tile sign-ins of many tiles up to the cap, then refused
	for i := range MaxEntries {
		if _, err := s.MakeToken(NewSignIn{Scope: ScopeTile, Tile: "apps/t" + itoa(i), Maker: "user:ana", Host: "github.com"}, []byte(secret)); err != nil {
			t.Fatalf("sign-in %d: %v", i, err)
		}
	}
	_, err := s.MakeToken(NewSignIn{Scope: ScopeTile, Tile: "apps/one-more", Maker: "user:ana", Host: "github.com"}, []byte(secret))
	if !errors.As(err, &e) || e.Status != 409 || e.Refusal != "too-many" || !strings.Contains(e.Msg, "remove one") {
		t.Errorf("one past the cap: %v", err)
	}
	// replacing a tile's own is no new entry
	if _, err := s.MakeToken(NewSignIn{Scope: ScopeTile, Tile: "apps/t0", Maker: "user:ana", Host: "github.com"}, []byte(secret)); err != nil {
		t.Errorf("replacing a tile's sign-in at the cap: %v", err)
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for ; i > 0; i /= 10 {
		b = append([]byte{byte('0' + i%10)}, b...)
	}
	return string(b)
}
