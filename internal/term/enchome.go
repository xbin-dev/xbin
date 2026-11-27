package term

// enchome.go — encrypted homes in sessions (D254, release A;
// plans/homes/encrypted-homes.md §3.10–3.11, internal/homestore).
//
// Where a person's home is kept is decided per session, from the home's
// state, the vault, the host and the operator's switch (Homes, wired by
// boot to homestore.Policy):
//
//   - a PLAINTEXT home — the root token's, a home that existed before it
//     could be born encrypted, or a new one that cannot be (no vault
//     passphrase, no sandboxes, a host that cannot mount one, the switch
//     off) — is made and bound exactly as it always was (prepare,
//     realHomeBind), and its row says "not encrypted yet" and why;
//   - an ENCRYPTED home — or one about to be born so — is never made on the
//     host: the session takes a lease on the person's volume where its
//     sandbox is built (homeBind), gets a clone of the volume's overlay at
//     the same path its home always had ($HOME unchanged), holds the lease
//     until its sandbox is gone, and is ended, with the reason, when the
//     volume's hold goes (watchEncHome: gocryptfs or the hold died, the
//     vault was sealed). A home born now gets its dotfiles inside the
//     volume, by a confined run (seedEncrypted, D78);
//   - a REFUSAL — the vault sealed for a home that is or is to be
//     encrypted, a home that cannot be judged, an encrypted home without
//     sandboxes — fails the session with the reason. Never the plaintext
//     home in its place, never a fresh home beside one.
//
// A copy of an encrypted home (D245, a tile the person has not trusted)
// cannot be made yet (WP4): such a session is refused, and says so
// (ErrCopyOfEncryptedHome) — a person whose home is plaintext gets the copy
// exactly as before.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/homestore"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// HomeVolumes is where people's homes are kept (*homestore.Policy).
type HomeVolumes interface {
	// Look answers where userID's home is now: nothing made, nothing
	// opened. An error is a refusal, with the reason.
	Look(userID string) (homestore.Home, error)
	// Open answers it for a session that starts now: an encrypted home
	// with a lease, made first when the account has no home yet.
	Open(userID string) (homestore.Home, error)
	// UsePlain is a session's use of userID's PLAINTEXT home, taken before
	// anything of homes/<id> is made, seeded or bound and released once the
	// session's sandbox is gone: a migration's flip — the moment the
	// volume becomes the home — waits for none and refuses while one is
	// out (homestore/plain.go). It refuses once the home is encrypted.
	UsePlain(userID string) (release func(), err error)
}

// The words of a home's encryption (SessionHome.Encryption).
const (
	HomeEncrypted       = "encrypted"
	HomeNotEncryptedYet = "not encrypted yet"
	// HomeNotEncrypted: the root token's home, which has no account and
	// is never encrypted.
	HomeNotEncrypted = "not encrypted"
)

// homeEnc is how a session's home is kept, as decided before it starts
// (prepare) — part of its plan, shown on its row.
type homeEnc struct {
	decided   bool   // Homes was asked (nil Homes: nothing is said)
	encrypted bool   // the person's encrypted volume — or one about to be born
	isNew     bool   // the account had no home yet
	why, says string // not encrypted: why (homestore.Why…), in a sentence
}

// words is the encryption as a row says it.
func (e homeEnc) words() (word, why string) {
	switch {
	case !e.decided:
		return "", ""
	case e.encrypted:
		return HomeEncrypted, ""
	case e.why == homestore.WhyNoAccount:
		return HomeNotEncrypted, e.says
	}
	return HomeNotEncryptedYet, e.says
}

// encLease is a live session's lease on its encrypted home.
type encLease struct {
	lease   homestore.SessionLease
	account homestore.Account
	created bool          // the volume was born for this session
	stop    chan struct{} // closed once the session's sandbox is gone (its release)
}

// decideHomeStore is where the session's home is kept, decided before
// anything is made for it (prepare): o.home.enc. An error refuses the
// session.
func (m *Manager) decideHomeStore(o *openOpts) error {
	if m.Homes == nil {
		return nil // (no store wired: every home is the directory it always was)
	}
	if o.userID == "" {
		// the root token's home, homes/owner: no account, no key — left
		// exactly as it is
		o.home.enc = homeEnc{decided: true, why: homestore.WhyNoAccount, says: "the owner key has no account, so its home is never encrypted"}
		return nil
	}
	h, err := m.Homes.Look(o.userID)
	if err != nil {
		if o.home.mode == HomeCopy {
			return fmt.Errorf("this tile's copy of your home could not be mounted, and your real home is not opened on %s: %w", o.home.src.Tile, err)
		}
		return homeRefusal(err)
	}
	o.home.enc = homeEnc{decided: true, encrypted: h.Encrypted, isNew: h.New, why: h.Why, says: h.Says}
	if h.Encrypted && !m.Isolate {
		// (the store says so itself): without sandboxes a session is a host
		// shell with HOME= a path — never for a home that is a volume
		return homeRefusal(errors.New("this workspace runs without sandboxes (--isolate), and your home is encrypted: it is only mounted inside one, never on the host"))
	}
	if o.home.mode == HomeCopy && h.Encrypted {
		// a copy of an encrypted home is kept inside its volume — WP4, not
		// built: refused here, before anything is made (homeBind refuses
		// it again)
		return fmt.Errorf("%w on %s: %s", ErrCopyOfEncryptedHome, o.home.src.Tile, o.home.why)
	}
	return nil
}

// usePlainHome takes the session's use of its person's plaintext home
// (HomeVolumes.UsePlain) — the root token's has none to take. The release
// is the caller's to run once the session's sandbox is gone.
func (m *Manager) usePlainHome(o *openOpts) (release func(), err error) {
	if m.Homes == nil || o.userID == "" || !o.home.enc.decided || o.home.enc.encrypted {
		return func() {}, nil
	}
	rel, err := m.Homes.UsePlain(o.userID)
	if err != nil {
		return nil, homeRefusal(err)
	}
	return rel, nil
}

// LiveSessionsOf counts the live sessions whose home is homeKey's (a
// migration of that home runs only while there is none; D256).
func (m *Manager) LiveSessionsOf(homeKey string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, s := range m.sessions {
		if s.homeKey == homeKey {
			n++
		}
	}
	return n
}

// homeRefusal is a session refused for its home, in the person's words.
func homeRefusal(err error) error {
	return fmt.Errorf("your home could not be opened, so the session was not started: %w", err)
}

// encryptedFor answers whether homeKey's home is (or is to be born)
// encrypted — the copy check of homeBind (EncryptedHome when a test wires
// that instead).
func (m *Manager) encryptedFor(homeKey, userID string) (bool, error) {
	if m.EncryptedHome != nil {
		return m.EncryptedHome(homeKey)
	}
	if m.Homes == nil || userID == "" {
		return false, nil
	}
	h, err := m.Homes.Look(userID)
	return h.Encrypted, err
}

// encHomeBind is the bind of an encrypted home (homeBind, the person's own
// home): a lease on the volume, a clone of its overlay at the session's
// $HOME. The lease is released once the session's sandbox is gone — or
// at once when it never starts.
func (m *Manager) encHomeBind(homeDir string, o openOpts) (b *sandbox.Bind, started, release func(), err error) {
	h, err := m.Homes.Open(o.userID)
	if err != nil {
		return nil, nil, nil, homeRefusal(err)
	}
	if !h.Encrypted || h.Lease == nil {
		// it was judged encrypted (prepare made nothing on the host) and is
		// not now: never a plaintext home made in its place mid-start
		return nil, nil, nil, homeRefusal(errors.New("where your home is kept changed while this session was starting; start it again"))
	}
	f, err := h.Lease.Mount()
	if err != nil {
		m.releaseEnc(h.Lease, h.Account)
		return nil, nil, nil, homeRefusal(err)
	}
	if h.Created {
		if err := m.seedEncrypted(h.Lease); err != nil {
			// as a plaintext home's seeding: said, and the session goes on
			// (an empty home is a home)
			slog.Warn("seeding a new encrypted home", "account", h.Account.ID, "err", err)
		}
	}
	el := &encLease{lease: h.Lease, account: h.Account, created: h.Created, stop: make(chan struct{})}
	if o.launch != nil {
		o.launch.enc = el
	}
	var once sync.Once
	return &sandbox.Bind{Dst: homeDir, Mount: f}, func() { f.Close() }, func() {
		once.Do(func() {
			f.Close()
			close(el.stop)
			m.releaseEnc(h.Lease, h.Account)
		})
	}, nil
}

// releaseEnc gives a session's lease back; a hold that could not be ended
// is the store's to note (and every seal says so until it is gone).
func (m *Manager) releaseEnc(l homestore.SessionLease, a homestore.Account) {
	if err := l.Release(); err != nil {
		slog.Error("an encrypted home's hold could not be ended", "account", a.ID, "err", err)
	}
}

// encHomeGone is what a session whose encrypted home stopped being served
// says as it ends.
const encHomeGone = "Your home stopped being served — its encrypted volume's server ended, or the vault was sealed — so this session was ended. What had been written to your home is kept; start the session again (after an admin unseals the vault, if it is sealed)."

// watchEncHome ends s when its home's hold goes before it does: gocryptfs
// or the hold died, or a seal ended it (one the seal did not name — a
// session still starting — shows here).
func (m *Manager) watchEncHome(s *Session, el *encLease) {
	select {
	case <-el.lease.Done():
		select {
		case <-el.stop: // the session went first: its release ended the hold
			return
		default:
		}
		if s.claimEnd() {
			slog.Error("a session's encrypted home stopped being served: the session is ended", "id", s.ID, "account", el.account.ID)
			m.endForHome(s, encHomeGone)
		}
	case <-el.stop:
	}
}

// encSessions are the live sessions on userID's encrypted home.
func (m *Manager) encSessions(userID string) []*Session {
	var out []*Session
	for _, s := range m.sorted() {
		if s.home.enc != nil && s.home.enc.account.ID == userID {
			out = append(out, s)
		}
	}
	return out
}

// encEndWait bounds how long ending a person's sessions waits for them to
// be gone (a var: tests shorten it).
var encEndWait = 20 * time.Second

// EndEncryptedHomes ends every live session on userID's encrypted home,
// saying why in each, and waits until they are gone (encEndWait): the
// seal's first step (homestore.Options.EndSessions), and the one for a
// hold that died (Options.Ended). It answers how many it ended.
func (m *Manager) EndEncryptedHomes(userID, why string) int {
	n := 0
	var ids []string
	for _, s := range m.encSessions(userID) {
		ids = append(ids, s.ID)
		if s.claimEnd() {
			m.endForHome(s, why)
			n++
		}
	}
	deadline := time.Now().Add(encEndWait)
	for len(ids) > 0 && time.Now().Before(deadline) {
		m.mu.Lock()
		left := ids[:0]
		for _, id := range ids {
			if m.sessions[id] != nil {
				left = append(left, id)
			}
		}
		ids = left
		m.mu.Unlock()
		if len(ids) > 0 {
			time.Sleep(20 * time.Millisecond)
		}
	}
	if len(ids) > 0 {
		slog.Warn("sessions on an encrypted home were still ending when the wait was over", "account", userID, "sessions", ids)
	}
	return n
}

// seedEncrypted writes a new encrypted home's dotfiles — the skeleton a
// plaintext home gets (SeedFiles: the same names, content and mode 0644),
// any that is missing — INSIDE the volume, by a confined run with a clone
// of the home attached (D78: xbind's own process never writes into a
// person's home). The files come from a directory of xbind's own, bound
// read-only.
func (m *Manager) seedEncrypted(l homestore.SessionLease) error {
	if m.SeedFiles == nil {
		return nil
	}
	files := m.SeedFiles()
	if len(files) == 0 {
		return nil
	}
	clone, err := l.Mount()
	if err != nil {
		return err
	}
	defer clone.Close()
	src, err := os.MkdirTemp("", "xbin-home-skeleton-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(src) // xbind's own temporary directory of template files: never a sandbox's
	names := make([]string, 0, len(files))
	for name, body := range files {
		if filepath.Base(name) != name || !strings.HasPrefix(name, ".") || strings.ContainsAny(name, "'\"\\$`\n") {
			return fmt.Errorf("a skeleton file named %q", name)
		}
		if err := os.WriteFile(filepath.Join(src, name), body, 0o644); err != nil {
			return err
		}
		names = append(names, name)
	}
	sort.Strings(names)
	// each name that is not there — no file, no link — gets the template's
	// bytes, mode 0644 (a plaintext home's: os.WriteFile 0644 under xbind's
	// umask 022); nothing that is there is touched
	script := "umask 022; cd /home/new || exit 1; for f in"
	for _, n := range names {
		script += " '" + n + "'"
	}
	script += `; do [ -e "$f" ] || [ -L "$f" ] || cat "/skeleton/$f" > "$f" || exit 1; done`
	run := m.seedRun
	if run == nil {
		run = func(c confine.Cmd) error {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			_, err := confine.Run(ctx, c)
			return err
		}
	}
	return run(confine.Cmd{
		Argv:    []string{"sh", "-c", script},
		Binds:   []sandbox.Bind{confine.Mounted(clone, "/home/new", false), confine.At(src, "/skeleton", true)},
		Timeout: 60 * time.Second,
	})
}

// sayEncHome is what a session whose home was born for it says first:
// where it is kept — encrypted, or not and why.
func (s *Session) sayEncHome(m *Manager, o openOpts) {
	e := o.home.enc
	if !e.decided || !e.isNew {
		return
	}
	line := "Your home is new, and it is stored encrypted on this host, with the workspace's vault: it is mounted only inside your sessions. More: " + encHomeDocs
	if !e.encrypted {
		line = "Your home is new, and it is not encrypted yet: " + e.says + ". More: " + encHomeDocs
	}
	if s.kind == KindAgent {
		s.logEvent(m, agent.New(EvNotice, noticeData{Text: line}))
		return
	}
	s.hub.Output([]byte(greyLine("[xbin] " + line)))
}

// encHomeDocs explains where homes are kept.
const encHomeDocs = "/docs/isolation.md#your-home-and-what-the-host-sees"

// EndDeadEncryptedHomes ends userID's sessions whose encrypted home's hold
// has gone by itself (homestore.Options.Ended) — not one on a hold started
// since, whose home answers — saying why. It answers how many.
func (m *Manager) EndDeadEncryptedHomes(userID, why string) int {
	n := 0
	for _, s := range m.encSessions(userID) {
		select {
		case <-s.home.enc.lease.Done():
			if s.claimEnd() {
				m.endForHome(s, why)
				n++
			}
		default:
		}
	}
	return n
}
