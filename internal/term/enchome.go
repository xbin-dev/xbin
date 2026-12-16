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
// A tile's fresh home (D255, a tile the person has not trusted) is kept
// where their home is: for a person whose home is encrypted, inside their
// volume, mounted through the same lease and hold (hometile.go); for one
// whose home is plaintext — or being moved — under data/home-copies, as
// D255 makes it. Decided at each session's start, from the home's state.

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
	"syscall"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/homestore"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// HomeVolumes is where people's homes are kept (*homestore.Policy).
type HomeVolumes interface {
	// LookAs answers where userID's home is now — for the account the
	// session was authenticated as (pin: refused when the id's account is
	// another one now) — nothing made, nothing opened. An error is a
	// refusal, with the reason.
	LookAs(userID string, pin homestore.Pin) (homestore.Home, error)
	// OpenAs answers it for a session that starts now: an encrypted home
	// with a lease, made first when the account has no home yet.
	OpenAs(userID string, pin homestore.Pin) (homestore.Home, error)
	// BirthPlain makes a NEW account's plaintext home, homes/<id>, under
	// the account's lock: refused when a volume of the account appeared
	// since the look (the review's F4).
	BirthPlain(userID, why, says string) error
	// MarkSeeded records that a's encrypted home has its skeleton.
	MarkSeeded(a homestore.Account) error
	// UsePlain is a session's use of userID's PLAINTEXT home, taken before
	// anything of homes/<id> is made, seeded or bound and released once the
	// session's sandbox is gone: the plaintext home is not replaced by a
	// new encrypted one while one is out (homestore/plain.go). It refuses
	// once the home is encrypted.
	UsePlain(userID string, pin homestore.Pin) (release func(), err error)
	// TellReplaced reports, once per home, that userID's encrypted home is
	// new and replaced their plaintext one: a session says so first.
	TellReplaced(userID string) bool

	// The person's homes on tiles kept in their encrypted volume
	// (hometile.go, homestore/tiles.go). TileHomes lists them as xbind's
	// record has them (ok false: the home is not encrypted — its tile
	// homes are D255's, under data/home-copies).
	TileHomes(userID string) (a homestore.Account, homes []homestore.TileHome, ok bool, err error)
	// MeasureDue measures their sizes when that is due and the vault is
	// unsealed (a confined run); otherwise the record's sizes stand.
	MeasureDue(ctx context.Context, userID string) error
	// ForgetTile removes the tile home tile from the volume (a confined
	// run, no session on it): refused while the vault is sealed.
	ForgetTile(ctx context.Context, userID string, pin homestore.Pin, tile string) error
	// TileSeeded and MarkTileSeeded: the record's mark that a tile home
	// has its skeleton.
	TileSeeded(a homestore.Account, tile string) bool
	MarkTileSeeded(a homestore.Account, tile string) error
}

// pinOf is the account p was authenticated as (homestore.Pin): the
// request's own snapshot of the record — never looked up again, so an
// account deleted and made again under the id meanwhile is not taken for
// it (the review's F5). The zero Pin for a principal with no record.
func pinOf(p auth.Principal) homestore.Pin {
	if p.UserID == "" || p.User == nil || p.User.ID != p.UserID {
		return homestore.Pin{}
	}
	return homestore.Pin{UID: p.User.UID, Created: p.User.Created}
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
	devKey    bool   // encrypted with the built-in development key (--dev)
	why, says string // not encrypted: why (homestore.Why…), in a sentence
}

// DevKeyWords is what an encrypted home says when its key is the dev
// key's (the review's note (a)): encrypted, and by a key that is no secret.
const DevKeyWords = "with xbin's built-in development key (--dev): anybody can read that key in xbin's source, so this protects nothing — a workspace that needs it protected sets its own vault passphrase"

// words is the encryption as a row says it.
func (e homeEnc) words() (word, why string) {
	switch {
	case !e.decided:
		return "", ""
	case e.encrypted && e.devKey:
		return HomeEncrypted, DevKeyWords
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
	h, err := m.Homes.LookAs(o.userID, o.pin)
	if err != nil {
		if o.home.mode == HomeFresh {
			return fmt.Errorf("this tile's own home for you could not be opened, and your real home is not opened on %s: %w", o.home.src.Tile, err)
		}
		return homeRefusal(err)
	}
	o.home.enc = homeEnc{decided: true, encrypted: h.Encrypted, isNew: h.New, devKey: h.DevKey, why: h.Why, says: h.Says}
	if h.Encrypted && !m.Isolate {
		// (the store says so itself): without sandboxes a session is a host
		// shell with HOME= a path — never for a home that is a volume
		return homeRefusal(errors.New("this workspace runs without sandboxes (--isolate), and your home is encrypted: it is only mounted inside one, never on the host"))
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
	rel, err := m.Homes.UsePlain(o.userID, o.pin)
	if err != nil {
		return nil, homeRefusal(err)
	}
	return rel, nil
}

// homeRefusal is a session refused for its home, in the person's words.
func homeRefusal(err error) error {
	return fmt.Errorf("your home could not be opened, so the session was not started: %w", err)
}

// encHomeBind is the bind of an encrypted home (homeBind, the person's own
// home): a lease on the volume, a clone of its overlay at the session's
// $HOME. The lease — and the clone xbind holds — are released once the
// session's sandbox is gone, or at once when it never starts.
func (m *Manager) encHomeBind(homeDir string, o openOpts) (b *sandbox.Bind, release func(), err error) {
	h, err := m.Homes.OpenAs(o.userID, o.pin)
	if err != nil {
		return nil, nil, homeRefusal(err)
	}
	if !h.Encrypted || h.Lease == nil {
		// it was judged encrypted (prepare made nothing on the host) and is
		// not now: never a plaintext home made in its place mid-start
		return nil, nil, homeRefusal(errors.New("where your home is kept changed while this session was starting; start it again"))
	}
	f, err := h.Lease.Mount()
	if err != nil {
		m.releaseEnc(h.Lease, h.Account)
		return nil, nil, homeRefusal(err)
	}
	if !h.Seeded {
		// a home xbind's record does not say has its skeleton — born now, or
		// born by a session that failed before this point (the review's
		// F9): seeded now, any name that is missing, and marked, so that
		// the next open runs nothing. A failed seed is said, and the
		// session goes on (an empty home is a home); the next open tries
		// again
		if err := m.seedEncrypted(h.Lease); err != nil {
			slog.Warn("seeding an encrypted home", "account", h.Account.ID, "err", err)
		} else if err := m.Homes.MarkSeeded(h.Account); err != nil {
			slog.Warn("marking an encrypted home seeded", "account", h.Account.ID, "err", err)
		}
	}
	el := &encLease{lease: h.Lease, account: h.Account, created: h.Created, stop: make(chan struct{})}
	if o.launch != nil {
		o.launch.enc = el
	}
	var once sync.Once
	return &sandbox.Bind{Dst: homeDir, Mount: f}, func() {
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
	if ids = m.waitGone(ids, encEndWait); len(ids) > 0 {
		slog.Warn("sessions on an encrypted home were still ending when the wait was over", "account", userID, "sessions", ids)
	}
	return n
}

// waitGone waits until none of ids is a live session any more, at most
// wait, and answers the ones still there.
func (m *Manager) waitGone(ids []string, wait time.Duration) []string {
	deadline := time.Now().Add(wait)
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
	return ids
}

// encHangupWait bounds how long HangUpEncryptedHomes waits for the
// terminals it hung up.
const encHangupWait = 5 * time.Second

// HangUpEncryptedHomes hangs up every terminal on an encrypted home — a
// SIGHUP, what the end of its terminal sends: a shell writes its history,
// passes the hangup to its jobs and exits — and waits until they are gone,
// at most encHangupWait. It is xbind's stop, before the homes' holds end
// (homestore.Store.Close): through v0.3.88 the holds ended first, each
// terminal was killed as its home went, and what a shell would have written
// on its hangup at xbind's exit had no home to go to (a home that is not
// encrypted outlives xbind, and gets it). Agent sessions are left as they
// are: they go with xbind, their conversations kept (FlushAgents, D271). A
// terminal that has not gone when the wait is over is ended with its home.
// It answers how many it hung up and how many were still there.
func (m *Manager) HangUpEncryptedHomes() (hung, left int) {
	hung, left = m.hangUp(func(s *Session) bool { return s.home.enc != nil })
	if left > 0 {
		slog.Warn("terminals on encrypted homes were still there when the wait after their hangup was over: they end with their homes", "count", left)
	}
	return hung, left
}

// HangUpTerminals hangs up every terminal, on any home — as
// HangUpEncryptedHomes does those on encrypted ones — and waits until they
// are gone, at most encHangupWait. It is xbind's stop, before the homes'
// holds end (D274): what a shell writes on its way out is then written
// while xbind still runs, whatever the service manager does once xbind has
// exited — the unit's KillMode=mixed sends SIGKILL to every process left
// at that moment, and a terminal that was hung up only by xbind's exit
// (its PTY closing) would race that kill with its history. Agent sessions
// are left as they are (HangUpEncryptedHomes says why). It answers how
// many it hung up and how many were still there.
func (m *Manager) HangUpTerminals() (hung, left int) {
	hung, left = m.hangUp(func(*Session) bool { return true })
	if left > 0 {
		slog.Warn("terminals were still there when the wait after their hangup was over: they end with xbind", "count", left)
	}
	return hung, left
}

// hangUp sends SIGHUP to every terminal session (agent sessions left out)
// which pick answers true for, and waits until they are gone, at most
// encHangupWait.
func (m *Manager) hangUp(pick func(*Session) bool) (hung, left int) {
	var ids []string
	for _, s := range m.sorted() {
		if s.agent != nil || s.cmd == nil || s.cmd.Process == nil || !pick(s) {
			continue
		}
		if s.cmd.Process.Signal(syscall.SIGHUP) == nil {
			ids = append(ids, s.ID)
		}
	}
	still := m.waitGone(ids, encHangupWait)
	return len(ids), len(still)
}

// seedEncrypted writes a new encrypted home's dotfiles — the skeleton a
// plaintext home gets (SeedFiles: the same names, content and mode 0644),
// any that is missing — INSIDE the volume, by a confined run with a clone
// of the home attached (D78: xbind's own process never writes into a
// person's home). The files come from a directory of xbind's own, bound
// read-only.
func (m *Manager) seedEncrypted(l homestore.SessionLease) error { return m.seedClone(l.Mount) }

// seedClone is seedEncrypted's run, into the clone mount gives: the
// person's own home, or one of their homes on tiles (hometile.go).
func (m *Manager) seedClone(mount func() (*os.File, error)) error {
	files := m.skeleton()
	if len(files) == 0 {
		return nil
	}
	clone, err := mount()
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
	// each name that is not there gets the template's bytes, mode 0644 (a
	// plaintext home's: 0644 under xbind's umask 022). Never by a write to
	// the name: the bytes go into a new file of the run's own and are
	// LINKED to the name, which fails when anything is there — a
	// concurrent first session's file is never truncated (the review's F9),
	// a link planted there is not followed. The run's own file goes again.
	script := seedScript("/home/new", "/skeleton", names)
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
		Argv: []string{"sh", "-c", script},
		// bind-ok: src is xbind's own temporary directory, made by MkdirTemp above (0700) in xbind's TMPDIR — no sandbox is given a component of it
		Binds:   []sandbox.Bind{confine.Mounted(clone, "/home/new", false), confine.At(src, "/skeleton", true)},
		Timeout: 60 * time.Second,
	})
}

// skeleton is what a new home is seeded with: SeedFiles (an encrypted
// home's), else HomeSkeleton (a fresh home's) — boot wires both to the
// same template.
func (m *Manager) skeleton() map[string][]byte {
	switch {
	case m.SeedFiles != nil:
		return m.SeedFiles()
	case m.HomeSkeleton != nil:
		return m.HomeSkeleton()
	}
	return nil
}

// HomeDirs are the directories a new home is born with, before its first
// session (D315): the XDG base directories, in the order they are made.
// Most coding agents make their own directories under them at their first
// start, several at once; on an overlay whose upper layer is a FUSE
// filesystem — an encrypted home, a person's home on a tile kept in their
// volume — a kernel without the fix "ovl: set the revalidate flags after
// d_instantiate()" can answer such a mkdir with ECHILD while another
// thread creates the directory above it. Made ahead, one at a time, that
// much is not left to a race. A home already marked seeded is not seeded
// again: it has had its sessions, and their tools made what they use.
var HomeDirs = []string{".cache", ".config", ".local", ".local/share", ".local/state"}

// seedScript is the confined run's script: in home, each of HomeDirs that
// is not there is made (mode 0755 under umask 022, nothing that is there —
// a directory, a file, a link — touched), then each of names that
// is not there — no file, no link, nothing — gets the bytes of
// skel/<name>, mode 0644 (umask 022). The bytes go into a file of the
// run's own first, created exclusively (set -C), which is then LINKED to
// the name: ln fails when anything appeared there meanwhile — a
// concurrent first session's file is never truncated or replaced, a link
// planted there is not followed — and the run's file goes again.
func seedScript(home, skel string, names []string) string {
	script := "umask 022; set -C; cd '" + home + "' || exit 1; for d in"
	for _, d := range HomeDirs { // first, one at a time: what is there is left as it is (D315)
		script += " '" + d + "'"
	}
	script += `; do { [ -e "$d" ] || [ -L "$d" ]; } || mkdir "$d" 2>/dev/null; done; for f in`
	for _, n := range names {
		script += " '" + n + "'"
	}
	return script + `; do t=".xbin-seed.$$.$f"; { [ -e "$f" ] || [ -L "$f" ]; } && continue; cat '` + skel + `'/"$f" > "$t" || exit 1; ln "$t" "$f" 2>/dev/null; rm -f "$t"; done`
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
		s.logEvent(m, agent.New(EvNotice, noticeData{Text: line, Info: e.encrypted})) // (one that isn't encrypted is a warning: never hidden)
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
