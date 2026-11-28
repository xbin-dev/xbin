package boot

// enchomes.go — people's encrypted homes (D254, release A;
// plans/homes/encrypted-homes.md, internal/homestore, term/enchome.go):
// the store over the workspace and the vault, the policy every session
// asks, the probe at boot, the users store's uid guard, the seal's share,
// the admins' alerts and GET /homes.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/broker"
	"github.com/xbin-dev/xbin/internal/homestore"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/term"
)

// sealHomesWhy is what a session on an encrypted home says as a seal ends it.
const sealHomesWhy = "The vault was sealed, so this session — whose home is encrypted with it — was ended. What had been written to your home is kept; an admin unseals the vault before sessions can start again."

// stepEncHomes wires the encrypted homes. After the vault (its mode), the
// cgroup (a hold's leaf) and isolation; before the server (its route and
// alerts). A workspace without --isolate gets the store too: an existing
// encrypted home is then REFUSED with the reason, never opened another way,
// and new homes are plaintext, labelled so.
func (st *State) stepEncHomes() error {
	if st.Term == nil || st.Users == nil || st.Broker == nil {
		return nil
	}
	cfg, brk, users := st.Cfg, st.Broker, st.Users
	barrier := brk.Barrier()
	o := homestore.Options{
		Root:      st.WS,
		Gocryptfs: resenc.Resolve(),
		Isolated:  cfg.Isolate,
		Retired:   users.WasRetired,
	}
	mode := ResolveVaultMode(cfg, barrier.Initialized())
	if mode == VaultPlaintext {
		o.NoVault = "this workspace has no vault passphrase (--insecure-vault or --no-auth): there is nothing to encrypt a home with"
	} else {
		o.Derive = barrier.DeriveKey
	}
	if st.Run != nil && st.Run.Cgroup != nil && st.Run.Cgroup.Enabled() {
		o.Leaf = homestore.CgroupLeaf(st.Run.Cgroup)         // a hold's own leaf: a memory ceiling, no swap
		o.ToolLeaf = homestore.ToolCgroupLeaf(st.Run.Cgroup) // a migration's runs: a memory ceiling (D256)
	}
	tm := st.Term
	o.EndSessions = func(a homestore.Account, why string) int { return tm.EndEncryptedHomes(a.ID, why) }
	o.Ended = func(a homestore.Account, why string) { tm.EndDeadEncryptedHomes(a.ID, why) }
	store := homestore.New(o)
	policy := &homestore.Policy{
		Store: store,
		UID: func(id string) (string, bool) {
			u, ok := users.Get(id)
			if !ok {
				return "", false
			}
			return u.UID, true
		},
		EnsureUID: func(id string) (string, error) { return users.EnsureUID(id, "") },
		Sealed:    barrier.Sealed,
		Off:       cfg.homesEncryptOff,
		// the account a session was authenticated as is the one its home
		// is opened for (the review's F5)
		Record: func(id string) (homestore.Pin, bool) {
			u, ok := users.Get(id)
			if !ok {
				return homestore.Pin{}, false
			}
			return homestore.Pin{UID: u.UID, Created: u.Created}, true
		},
		// --dev's vault is unlocked by a key in xbin's source: said so
		DevKey: mode == VaultDevKey,
	}
	// (the users store's uid guard is installed at the auth+users step,
	// before anything can give a uid: boot.go)
	tm.Homes = policy
	tm.SeedFiles = homeSkeletonFiles
	// the probe, once, now: it clears what an earlier run left unfinished
	// under homes/.enc first, and is asked again as built (a "no" that
	// does not follow from how xbind was started is looked at again). With
	// the operator's switch off it is not run unless a home is encrypted
	// already — it would make homes/.enc and run gocryptfs for nothing (the
	// review's F7) — and then at that home's first open, not at boot.
	switch {
	case cfg.homesEncryptOff() && len(store.Volumes()) == 0:
		slog.Info("encrypted homes: switched off (--homes-encrypt=off) — new homes are created unencrypted; none is encrypted here, nothing was probed")
	case cfg.homesEncryptOff():
		slog.Info("encrypted homes: switched off (--homes-encrypt=off) — new homes are created unencrypted; the encrypted ones that are here open as ever (probed at the first open)")
	default:
		if err := store.Probe(); err == nil {
			slog.Info("encrypted homes: available — new homes are created encrypted")
		}
	}
	brk.SealHomes = func() (int, []string, error) {
		accounts, ended, err := store.Seal(sealHomesWhy)
		if err != nil {
			var stuck []string
			for _, s := range store.Stuck() {
				stuck = append(stuck, s.Account.ID)
			}
			return ended, stuck, err
		}
		if len(accounts) > 0 {
			slog.Info("vault seal: encrypted homes closed", "homes", len(accounts), "sessions", ended)
		}
		return ended, nil, nil
	}
	// a kept original (a migrated home's plaintext directory) is not moved
	// to the orphans when its account is deleted: it stays where it is
	brk.KeptHome = store.KeptOriginal
	st.homes, st.homePolicy = store, policy
	return nil
}

// homesUIDGuard is the users store's uid guard (users.Store.SetUIDGuard):
// an account id is given no uid while homes/.enc holds a volume of it — or
// xbind's record names one — under another uid that no tombstone explains:
// that is the account's own home under the uid its record lost, and a new
// uid would be a second, empty identity beside it (the partitions' mint
// too).
func homesUIDGuard(store *homestore.Store) func(id, uid string) error {
	return func(id, uid string) error {
		if det := store.Detached(id, uid); len(det) > 0 {
			return fmt.Errorf("%w: %s holds %s, which no deleted account explains — an admin re-attaches it before this account is given an identity again", homestore.ErrHomeDetached, filepath.Join("homes", ".enc"), strings.Join(det, ", "))
		}
		return nil
	}
}

// homesAlerts are the admins' standing notices about homes: what could not
// be ended and may hold a key, a record that cannot be read, and — while
// it holds — why new homes are not created encrypted.
func homesAlerts(store *homestore.Store, policy *homestore.Policy) []broker.Alert {
	var out []broker.Alert
	for _, p := range store.Problems() {
		out = append(out, broker.Alert{Level: "crit", Kind: "homes", Message: "Encrypted homes: " + p})
	}
	switch h := policy.NewHome(); {
	case !h.Encrypted && h.Says != "":
		out = append(out, broker.Alert{Level: "warn", Kind: "homes-not-encrypted", Message: "New homes are not created encrypted: " + h.Says + "."})
	case h.Encrypted && h.DevKey:
		out = append(out, broker.Alert{Level: "warn", Kind: "homes-not-encrypted", Message: "Homes are encrypted " + term.DevKeyWords + "."})
	}
	return out
}

// homeRow is one person's home, as an admin's list shows it (GET /homes).
type homeRow struct {
	User string `json:"user"`
	// Encryption: "encrypted" | "not encrypted yet" | "not encrypted" (the
	// root token's) | "" when Refused.
	Encryption string `json:"encryption,omitempty"`
	Why        string `json:"why,omitempty"`  // not encrypted: the reason's code
	Says       string `json:"says,omitempty"` // …in a sentence
	New        bool   `json:"new,omitempty"`  // no home yet: Encryption is what it will be born as
	// DevKey: encrypted with xbin's built-in development key (--dev), which
	// is no secret — Says says so
	DevKey  bool   `json:"devKey,omitempty"`
	Refused string `json:"refused,omitempty"`
	// The migration (D256): the home's state (plain | migrating |
	// encrypted), its last run's result and why, the digest verified at the
	// flip and when, and the plaintext original kept on the host.
	State     string                   `json:"state,omitempty"`
	Migration *homestore.MigrationNote `json:"migration,omitempty"`
	Verified  *homeVerified            `json:"verified,omitempty"`
	Kept      *homestore.Kept          `json:"kept,omitempty"`
	// TileHomes: how many of the person's homes on tiles they have not
	// trusted the volume holds (an encrypted home's; D255 × D254)
	TileHomes int `json:"tileHomes,omitempty"`
	// KeptTiles: the person's plaintext tile homes kept on disk once their
	// home is encrypted (relative to the workspace): not carried over by a
	// migration, never used again, kept until their person forgets them
	KeptTiles []string `json:"keptTiles,omitempty"`
}

// homeVerified is a migrated home's verified digest and when.
type homeVerified struct {
	Digest string `json:"digest"`
	At     int64  `json:"at"`
}

// migrationRow fills in what a row says of the home's migration.
func migrationRow(row *homeRow, store *homestore.Store, policy *homestore.Policy, id string) {
	if state, m, err := policy.HomeState(id); err == nil {
		row.State = string(state)
		if m != nil && state == homestore.StateEncrypted {
			row.Verified = &homeVerified{Digest: m.Digest, At: m.Verified}
			row.Kept = m.Kept
		}
	}
	if n, ok := store.MigrationNoteOf(id); ok {
		row.Migration = &n
	}
	if _, homes, ok, err := policy.TileHomes(id); err == nil && ok {
		row.TileHomes = len(homes)
	}
}

// homeWord is the encryption's word for a policy answer (term's).
func homeWord(h homestore.Home) string {
	switch {
	case h.Encrypted:
		return term.HomeEncrypted
	case h.Why == homestore.WhyNoAccount:
		return term.HomeNotEncrypted
	}
	return term.HomeNotEncryptedYet
}

// registerHomesAPI mounts GET /homes and chains the homes' alerts into the
// admins' (after the D166 alert, which is the first source and sets it).
func (st *State) registerHomesAPI(srv *server.Server) {
	if store, policy, brk := st.homes, st.homePolicy, st.Broker; store != nil {
		prevAlerts := brk.AdminAlerts // a single func: chained, never overwritten
		brk.AdminAlerts = func() []broker.Alert {
			var out []broker.Alert
			if prevAlerts != nil {
				out = prevAlerts()
			}
			return append(out, homesAlerts(store, policy)...)
		}
	}
	srv.RegisterAPI("GET /homes", func(w http.ResponseWriter, r *http.Request) {
		if !st.Broker.IsAdmin(auth.PrincipalOf(r)) {
			http.Error(w, "admin only", http.StatusForbidden)
			return
		}
		if st.homePolicy == nil {
			server.WriteJSON(w, http.StatusOK, map[string]any{"homes": []homeRow{}, "available": false})
			return
		}
		rows := []homeRow{}
		for _, u := range st.Users.List() {
			h, err := st.homePolicy.Look(u.ID)
			row := homeRow{User: u.ID}
			if err != nil {
				row.Refused = err.Error()
			} else {
				row.Encryption, row.New = homeWord(h), h.New
				if !h.Encrypted {
					row.Why, row.Says = h.Why, h.Says
				}
				if h.Encrypted && h.DevKey {
					row.DevKey, row.Says = true, term.DevKeyWords
				}
			}
			migrationRow(&row, st.homes, st.homePolicy, u.ID)
			if st.Term != nil {
				row.KeptTiles = st.Term.KeptTileHomes(term.HomeKeyOf(u.ID)) // (on disk: what the move did not carry over)
			}
			rows = append(rows, row)
		}
		if _, err := os.Lstat(filepath.Join(st.WS, "homes", "owner")); err == nil {
			h, _ := st.homePolicy.Look("owner")
			rows = append(rows, homeRow{User: "owner", Encryption: homeWord(h), Why: h.Why, Says: h.Says})
		}
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].User < rows[j].User })
		nh := st.homePolicy.NewHome()
		newHomes := map[string]any{"encrypted": nh.Encrypted}
		if !nh.Encrypted {
			newHomes["why"], newHomes["says"] = nh.Why, nh.Says
		}
		if nh.Encrypted && nh.DevKey {
			newHomes["devKey"], newHomes["says"] = true, term.DevKeyWords
		}
		server.WriteJSON(w, http.StatusOK, map[string]any{
			"homes":    rows,
			"newHomes": newHomes,
			"volumes":  st.homes.Volumes(),
			"problems": append([]string{}, st.homes.Problems()...),
		})
	})
	srv.RegisterAPI("POST /homes/{user}/migrate", st.apiHomeMigrate)
	srv.RegisterAPI("DELETE /homes/{user}/migrate", st.apiHomeMigrateDrop)
}

// migrateOptions are what the routes run a migration's tools with.
func (st *State) migrateOptions(id string) homestore.MigrateOptions {
	tool := ""
	if st.bxDir != "" {
		tool = filepath.Join(st.bxDir, "bx")
	}
	tm := st.Term
	return homestore.MigrateOptions{Tool: tool, Busy: func() int { return tm.LiveSessionsOf(id) }}
}

// migrateError is a migration route's refusal as an HTTP answer.
func migrateError(w http.ResponseWriter, err error) {
	code := http.StatusConflict
	switch {
	case errors.Is(err, homestore.ErrNotAnAccount):
		code = http.StatusNotFound
	case homestore.IsSealed(err), errors.Is(err, homestore.ErrUnavailable):
		code = http.StatusServiceUnavailable
	}
	server.WriteError(w, code, err.Error(), "/docs/protocol/homes.md")
}

// apiHomeMigrateDrop — DELETE /homes/{user}/migrate, admins: remove the
// person's UNFINISHED copy (a volume in state migrating, never mounted as
// a home, no hold of it running), so that a migration starts afresh. The
// plaintext home is not touched (homestore.Store.DropMigration).
func (st *State) apiHomeMigrateDrop(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalOf(r)
	if !st.Broker.IsAdmin(p) {
		server.WriteError(w, http.StatusForbidden, "admin only")
		return
	}
	if st.homePolicy == nil {
		server.WriteError(w, http.StatusServiceUnavailable, "encrypted homes are not set up on this xbind", "/docs/protocol/homes.md")
		return
	}
	id := r.PathValue("user")
	slog.Info("audit", "event", "home.migrate.drop.asked", "account", id, "by", p.UserID)
	dropped, err := st.homePolicy.DropMigration(context.WithoutCancel(r.Context()), id, st.migrateOptions(id))
	if err != nil {
		migrateError(w, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, map[string]string{"dropped": dropped})
}

// apiHomeMigrate — POST /homes/{user}/migrate, admins: move the person's
// plaintext home into their encrypted volume now — preflight, copy,
// verify, flip (homestore.Policy.Migrate; D256) — for an account with no
// live session (none is ended). It answers when the run is over; the run
// is not stopped by the client going away (it resumes where it was if
// asked again, and its outcome is in GET /homes either way).
func (st *State) apiHomeMigrate(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalOf(r)
	if !st.Broker.IsAdmin(p) {
		server.WriteError(w, http.StatusForbidden, "admin only")
		return
	}
	if st.homePolicy == nil {
		server.WriteError(w, http.StatusServiceUnavailable, "encrypted homes are not set up on this xbind", "/docs/protocol/homes.md")
		return
	}
	id := r.PathValue("user")
	slog.Info("audit", "event", "home.migrate.asked", "account", id, "by", p.UserID)
	out, err := st.homePolicy.Migrate(context.WithoutCancel(r.Context()), id, st.migrateOptions(id))
	if err != nil {
		migrateError(w, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, out)
}
