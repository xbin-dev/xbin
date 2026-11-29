package boot

// enchomes.go — people's encrypted homes (D254, release A;
// plans/homes/encrypted-homes.md, internal/homestore, term/enchome.go):
// the store over the workspace and the vault, the policy every session
// asks, the probe at boot, the users store's uid guard, the seal's share,
// the admins' alerts and GET /homes.

import (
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
		o.Leaf = homestore.CgroupLeaf(st.Run.Cgroup) // a hold's own leaf: a memory ceiling, no swap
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
		slog.Info("encrypted homes: switched off (--homes-encrypt=off) — homes are unencrypted; none is encrypted here, nothing was probed")
	case cfg.homesEncryptOff():
		slog.Info("encrypted homes: switched off (--homes-encrypt=off) — homes are unencrypted; a person whose previous unencrypted home is still there uses it again, the others' encrypted homes open as ever (probed at the first open)")
	default:
		if err := store.Probe(); err == nil {
			slog.Info("encrypted homes: available — new homes are created encrypted, and an unencrypted one is replaced by a new encrypted home at its person's next session")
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
	// a previous home (one an encrypted home replaced) is not moved to the
	// orphans when its account is deleted: it stays where it is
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
// be ended and may hold a key, a record that cannot be read, the
// unencrypted homes kept on this host (while any is there), and — while it
// holds — why new homes are not created encrypted.
func homesAlerts(store *homestore.Store, policy *homestore.Policy) []broker.Alert {
	var out []broker.Alert
	for _, p := range store.Problems() {
		out = append(out, broker.Alert{Level: "crit", Kind: "homes", Message: "Encrypted homes: " + p})
	}
	if n := len(policy.KeptHomes()); n > 0 {
		out = append(out, broker.Alert{Level: "warn", Kind: "homes-kept", Message: keptAlert(n)})
	}
	switch h := policy.NewHome(); {
	case !h.Encrypted && h.Says != "":
		out = append(out, broker.Alert{Level: "warn", Kind: "homes-not-encrypted", Message: "New homes are not created encrypted: " + h.Says + "."})
	case h.Encrypted && h.DevKey:
		out = append(out, broker.Alert{Level: "warn", Kind: "homes-not-encrypted", Message: "Homes are encrypted " + term.DevKeyWords + "."})
	}
	return out
}

// keptAlert is the admins' notice of n unencrypted homes kept on this host.
func keptAlert(n int) string {
	homes := "1 unencrypted home is"
	if n != 1 {
		homes = fmt.Sprintf("%d unencrypted homes are", n)
	}
	return homes + " kept on this host from before homes were encrypted. Anyone with access to the host can read them until they are removed. `bx homes status` lists them and says how to hand a file to its person and how to remove one."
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
	// Replaces: no session has made the encrypted home yet — the person's
	// next one does, in place of their unencrypted home (which is kept)
	Replaces bool `json:"replaces,omitempty"`
	// TileHomes: how many of the person's homes on tiles they have not
	// trusted the volume holds (an encrypted home's; D255 × D254)
	TileHomes int `json:"tileHomes,omitempty"`
	// KeptTiles: the person's plaintext tile homes kept on disk once their
	// home is encrypted (relative to the workspace): not carried over,
	// never used again, kept until their person forgets them
	KeptTiles []string `json:"keptTiles,omitempty"`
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
				row.Encryption, row.New, row.Replaces = homeWord(h), h.New, h.Replaces
				if !h.Encrypted {
					row.Why, row.Says = h.Why, h.Says
				}
				if h.Encrypted && h.DevKey {
					row.DevKey, row.Says = true, term.DevKeyWords
				}
			}
			if _, homes, ok, err := st.homePolicy.TileHomes(u.ID); err == nil && ok {
				row.TileHomes = len(homes)
			}
			if st.Term != nil {
				row.KeptTiles = st.Term.KeptTileHomes(term.HomeKeyOf(u.ID)) // (on disk)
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
			"kept":     append([]homestore.KeptHome{}, st.homePolicy.KeptHomes()...),
			"problems": append([]string{}, st.homes.Problems()...),
		})
	})
}
