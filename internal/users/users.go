// Package users is the multi-user store (plans/multi-user.md): human users
// with a role, per-tile access levels, and terminal-plane grants, persisted
// to data/users.json (xbind-owned, 0600) — and two facts of the agents
// policy that an older xbind's rewrite of that file would drop, to
// data/agents-policy.json beside it (keptagents.go). Passwords are hashed
// with Argon2id.
//
// The root token (XBIN_TOKEN) is separate and always admin — this store only
// holds the human users layered on top. No users configured ⇒ single-user
// mode (the root token is the only principal).
package users

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/xbin-dev/xbin/internal/fsutil"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/util"
	"golang.org/x/crypto/argon2"
)

const (
	RoleAdmin = "admin"
	RoleUser  = "user"
)

// Per-tile access levels (plans/DECISIONS.md D16), monotone:
// terminal ⊇ write ⊇ read. `read` = see the tile + its source; `write` =
// edit/drive it; `terminal` = a shell on it. `none` is only meaningful as an
// EXACT per-user entry (D31): an explicit exclusion that overrides what the
// user would otherwise get (org level, shares, patterns, defaults).
const (
	LevelRead     = "read"
	LevelWrite    = "write"
	LevelTerminal = "terminal"
	LevelNone     = "none"
)

// levelRank orders levels for the monotone comparison; unknown ranks 0 (none).
func levelRank(l string) int {
	switch l {
	case LevelRead:
		return 1
	case LevelWrite:
		return 2
	case LevelTerminal:
		return 3
	}
	return 0
}

// User is a human account. PassHash is never serialized outward (API strips it).
type User struct {
	ID   string `json:"id"`   // stable, lowercase; the login name
	Name string `json:"name"` // display name
	// Email binds an SSO identity (sso.go) to this row: a verified IdP email
	// matching it signs in as this user. Lowercased; unique across the store;
	// optional (password-only users don't need one). NOT an id — ids are
	// permanent directory-safe keys (validID), emails can change.
	Email string `json:"email,omitempty"`
	Role  string `json:"role"` // admin | user
	// Tiles maps a component path — or a `prefix/*` / `*` pattern — to that
	// user's access level (read|write|terminal). Levels union: the highest
	// matching entry wins, so patterns widen access and can't narrow it.
	Tiles map[string]string `json:"tiles"`
	// CanCreate is DEPRECATED and ignored (D82). It was the D16 list of path
	// patterns a user could create tiles under; creation now follows
	// ownership (broker.newTilePathOK), and the restriction knob is the
	// workspace tileCreation policy. Still loaded, accepted and saved
	// verbatim, so older bx/scripts and a downgraded xbind keep working.
	CanCreate []string `json:"canCreate,omitempty"`
	// TermAPI / TermNet are the terminal-plane grants for non-admins (D17):
	// without TermAPI their terminals get no live tile-API token (api=0 forced);
	// without TermNet no internet egress (net=none forced). Admins have both
	// implicitly.
	TermAPI bool `json:"termApi,omitempty"`
	TermNet bool `json:"termNet,omitempty"`
	// The personal plane (D88, personal.go). NoPersonalTiles: this user may
	// not own tiles personally (org-only, for them alone). NoTerminal: capped
	// at write on every tile — no shells, agent sessions or backend logs.
	// Sets / NetSets: permission and network sets for the tiles they own,
	// unioned with the workspace personal defaults. Store-owned: written via
	// SetUserPersonal, kept by Upsert. (Not "terminal": that key is legacy.)
	NoPersonalTiles bool     `json:"noPersonalTiles,omitempty"`
	NoTerminal      bool     `json:"noTerminal,omitempty"`
	Sets            []string `json:"sets,omitempty"`
	NetSets         []string `json:"netSets,omitempty"`
	// Disabled suspends the whole account (D34, ws-admin): login, sessions,
	// frame/terminal tokens and invite redemption all refuse while set — but
	// unlike delete, every ACL row, membership and owned tile stays, so
	// re-enabling restores the user exactly (contractor pause, offboarding
	// grace, incident response).
	Disabled bool   `json:"disabled,omitempty"`
	PassHash string `json:"passHash,omitempty"`
	// InviteHash/InviteExpires carry a pending invite (D22): the sha256 of a
	// single-use set-your-password token, admin-minted (no self-signup).
	// Stripped by Public(); surfaced outward only as invitePending.
	InviteHash    string `json:"inviteHash,omitempty"`
	InviteExpires int64  `json:"inviteExpires,omitempty"`
	Created       int64  `json:"created"`
	// RoleVia records that the admin role was granted by an SSO admin-group
	// rule ("sso"; groups.go). "" = set by hand. Only "sso"-granted admins
	// are ever demoted by group sync — a hand promotion is never undone by
	// the IdP.
	RoleVia string `json:"roleVia,omitempty"`
	// LastLogin / LastLoginVia: unix time and channel (password | invite |
	// sso) of the last successful sign-in — the admin console's offboarding
	// signal ("never signed in", "stale 30d+").
	LastLogin    int64  `json:"lastLogin,omitempty"`
	LastLoginVia string `json:"lastLoginVia,omitempty"`
	// LastSSO: unix time of the last SSO sign-in (web or app) — how long
	// the IdP last vouched; SSO-only mode stops device logins past the
	// session max TTL after it (docs/auth.md §Device login).
	LastSSO int64 `json:"lastSSO,omitempty"`
	// SSOGroups are the provider groups seen at the last SSO sign-in (sorted,
	// deduped, capped) — what the admin UI offers when writing group rules,
	// so nobody has to guess the IdP's spelling. SSOSyncError is the last
	// group-fetch failure at sign-in ("" once a fetch succeeds again);
	// memberships are never changed on failure.
	SSOGroups    []string `json:"ssoGroups,omitempty"`
	SSOSyncError string   `json:"ssoSyncError,omitempty"`
	// Devices are the native app's enrolled device keys (devices.go).
	// Store-owned like the sign-in facts; Public() leaves them out — the
	// devices API serves them.
	Devices []Device `json:"devices,omitempty"`
	// UID is this person's incarnation (uid.go; partitioned tiles, PD-43):
	// store-owned, minted at their first partition, never on the wire.
	UID string `json:"uid,omitempty"`
	// MaxDevices overrides the workspace device limit for this person
	// (devicelimit.go, D204): 0–32, nil = the default. Store-owned.
	MaxDevices *int `json:"maxDevices,omitempty"`
}

// IsAdmin reports the admin role.
func (u *User) IsAdmin() bool { return u.Role == RoleAdmin }

// matchTile reports whether allow-list entry t covers component path: exact,
// `prefix/*` (the prefix itself or anything under it), `*` (everything), or —
// for any other '*' position — a single-glob match (`apps/bot-*`), so a
// mid-string pattern is never a silent no-op (D32).
func matchTile(t, path string) bool {
	if t == path || util.SealedPath(path) {
		return t == path // a sealed component is reached by an entry that names it, never by a pattern (sealed.go)
	}
	if t == "*" {
		return true
	}
	if strings.HasSuffix(t, "/*") {
		prefix := strings.TrimSuffix(t, "/*")
		return path == prefix || strings.HasPrefix(path, prefix+"/")
	}
	if strings.Contains(t, "*") {
		return globMatch(t, path)
	}
	return false
}

// TileLevel returns the user's access level for component `path` ("" = none).
// Admins: terminal everywhere. An EXACT entry is authoritative (D31): it sets
// the level outright — including `none` as an explicit exclusion — while
// pattern entries union upward as before.
func (u *User) TileLevel(path string) string {
	return capSealed(path, u.tileLevel(path))
}

func (u *User) tileLevel(path string) string {
	if u.IsAdmin() {
		return LevelTerminal
	}
	if l, ok := u.Tiles[path]; ok {
		if l == LevelNone {
			return ""
		}
		return capLevel(u.NoTerminal, l)
	}
	best := ""
	for t, l := range u.Tiles {
		if matchTile(t, path) && levelRank(l) > levelRank(best) {
			best = l
		}
	}
	return capLevel(u.NoTerminal, best)
}

// CanReadTile / CanWriteTile / CanTerminalTile are the monotone level gates
// (read: see the tile + its source; write: edit/drive; terminal: a shell).
func (u *User) CanReadTile(path string) bool {
	return levelRank(u.TileLevel(path)) >= levelRank(LevelRead)
}
func (u *User) CanWriteTile(path string) bool {
	return levelRank(u.TileLevel(path)) >= levelRank(LevelWrite)
}
func (u *User) CanTerminalTile(path string) bool {
	return levelRank(u.TileLevel(path)) >= levelRank(LevelTerminal)
}

// CanTerminal reports whether the user may open any terminal at all — the
// coarse pre-gate on /ws/term (the per-tile CanTerminalTile decides which).
func (u *User) CanTerminal() bool {
	if u.IsAdmin() {
		return true
	}
	if u.NoTerminal {
		return false
	}
	for path, l := range u.Tiles {
		if terminalEntry(path, l) { // (never an entry on a sealed path, sealed.go)
			return true
		}
	}
	return false
}

// Public is the outward form (no hashes — password or invite — and no
// device keys).
func (u *User) Public() User {
	c := *u
	c.PassHash = ""
	c.InviteHash = ""
	c.Devices = nil
	c.UID = ""
	return c
}

// InvitePending reports an unredeemed, unexpired invite (admin-list display).
// A disabled account's invite can't be redeemed, so it doesn't count.
func (u *User) InvitePending() bool {
	return !u.Disabled && u.InviteHash != "" && u.InviteExpires > timeNow()
}

type Store struct {
	path    string
	dataDir string // the workspace's data/ (Open's): what EnsureUID looks beside without a guard (uid.go)
	mu      sync.RWMutex
	byID    map[string]*User
	// uidGuard is asked before a record is given a uid; uidMu makes the
	// givings one at a time (uid.go)
	uidGuard func(id, uid string) error
	uidMu    sync.Mutex

	// The ownership/org layer (orgs.go; plans/ownership.md): orgs, the
	// component-ownership table, named permission sets, workspace-level
	// policy ceiling rows, and the default tile visibility every user gets.
	orgs         map[string]*Org
	owners       map[string]string // component path → "user:<id>" | "org:<id>"
	sets         map[string]*PermissionSet
	netSets      map[string]*NetSet // network sets (D54, netsets.go)
	policy       []PolicyRow
	defaultTiles map[string]string
	requests     []AccessRequest  // pending human access requests (D36)
	dismissed    map[string]int64 // user\x00tile → cooldown expiry after a manager dismissal

	// Provisioning policy (defaults.go, D52): the seed copied onto every
	// new account, and whether non-admins may create tiles outside an org.
	newUsers     NewUserDefaults
	tileCreation string           // "" (any) | "org-only"
	personal     PersonalDefaults // live personal-plane defaults (D88, personal.go)

	// tokenLoginDisabled turns off the bootstrap owner-token *browser* login
	// (the /login?token= URL and the owner-token cookie) once real accounts
	// exist. The Bearer owner token still works for tooling (bx). Enforced in
	// internal/auth and the login handler.
	tokenLoginDisabled bool

	// sso is the workspace's SSO sign-in configuration (sso.go). Stored here
	// — NOT the vault — because login must work while the vault is sealed at
	// boot; same protection class as the password hashes in this file (0600,
	// masked out of every terminal mount).
	sso *SSOConfig
	// passwordLoginDisabled is SSO-only mode (D53): non-admin accounts can't
	// sign in with a password (or be invited to set one); admins keep
	// password sign-in as the break-glass path. Requires SSO to be
	// configured; cleared when SSO is removed.
	passwordLoginDisabled bool
	// nativeRuntimeOff turns the xbin app's native tile UIs off for the
	// workspace (native.go).
	nativeRuntimeOff bool
	// chrome: the tiles a workspace admin approved as trusted chrome (D118,
	// chrome.go) — a manifest's `chrome: true` alone never unsandboxes one.
	chrome map[string]bool
	// deviceLimit: app devices per person (devicelimit.go); 0 = the default.
	deviceLimit int
	// agents: the workspace's outer bounds on agents and its credential
	// default (D229, orgagents.go).
	agents        WorkspaceAgents
	retired       map[string]RetiredID // deleted accounts' ids, and whether a
	refuseRetired bool                 // new account is refused one (retired.go)
	// data/agents-policy.json (keptagents.go): what it holds as last read or
	// written, and whether it could be read; the catalog the stored harness
	// lists know; whether users.json still holds an earlier shape's copy.
	kept         keptAgents
	keptOK       bool
	catalog      []string
	legacyAgents bool
}

// Open loads (or starts empty) the user store under dataDir.
func Open(dataDir string) (*Store, error) {
	s := &Store{
		path: filepath.Join(dataDir, "users.json"), dataDir: dataDir, byID: map[string]*User{},
		orgs: map[string]*Org{}, owners: map[string]string{}, sets: map[string]*PermissionSet{},
	}
	b, err := os.ReadFile(s.path)
	if os.IsNotExist(err) {
		// Fresh store: seed the workspace defaults (D27) so the first users
		// ever created can see the welcome/docs/organisations tiles without
		// per-user grants. Persisted with the first mutation.
		s.defaultTiles = map[string]string{
			"apps/welcome": LevelRead, "tiles/apidocs": LevelRead,
			"tiles/organisations": LevelRead,
		}
		s.loadKeptAgents(false, nil)
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var doc struct {
		Users              []*User                   `json:"users"`
		Orgs               []*Org                    `json:"orgs"`
		Owners             map[string]string         `json:"owners"`
		PermissionSets     map[string]*PermissionSet `json:"permissionSets"`
		NetSets            map[string]*NetSet        `json:"netSets"`
		DefaultTiles       map[string]string         `json:"defaultTiles"`
		Policy             []PolicyRow               `json:"policy"`
		AccessRequests     []AccessRequest           `json:"accessRequests"`
		RequestCooldowns   map[string]int64          `json:"requestCooldowns"`
		TokenLoginDisabled bool                      `json:"tokenLoginDisabled"`
		SSO                *SSOConfig                `json:"sso"`
		NewUsers           NewUserDefaults           `json:"newUsers"`
		TileCreation       string                    `json:"tileCreation"`
		PersonalDefaults   PersonalDefaults          `json:"personalDefaults"`
		PasswordLoginOff   bool                      `json:"passwordLoginDisabled"`
		NativeRuntimeOff   bool                      `json:"nativeRuntimeDisabled"`
		ChromeTiles        []string                  `json:"chromeTiles"`
		DeviceLimit        int                       `json:"deviceLimit"`
		Agents             *WorkspaceAgents          `json:"agents"`
		AgentCatalog       []string                  `json:"agentCatalog"` // an earlier shape's (keptagents.go)
		RetiredIDs         map[string]RetiredID      `json:"retiredIds"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("users.json: %w", err)
	}
	for _, u := range doc.Users {
		s.byID[u.ID] = u
	}
	for _, o := range doc.Orgs {
		s.orgs[o.ID] = o
	}
	s.owners = doc.Owners
	s.sets = doc.PermissionSets
	s.netSets = doc.NetSets
	s.defaultTiles = doc.DefaultTiles
	s.policy = doc.Policy
	s.requests = doc.AccessRequests
	s.dismissed = doc.RequestCooldowns
	s.tokenLoginDisabled = doc.TokenLoginDisabled
	s.sso = doc.SSO
	s.newUsers = doc.NewUsers
	s.personal = doc.PersonalDefaults
	if doc.TileCreation == TileCreationOrgOnly {
		s.tileCreation = doc.TileCreation
	}
	s.passwordLoginDisabled = doc.PasswordLoginOff && s.sso.Enabled()
	s.nativeRuntimeOff = doc.NativeRuntimeOff
	s.chrome = chromeSet(doc.ChromeTiles)
	s.deviceLimit = doc.DeviceLimit
	if doc.Agents != nil {
		s.agents = doc.Agents.normalized()
	}
	s.loadKeptAgents(s.agents.Subagents.IsOff(), doc.AgentCatalog) // the sub-agents switch and the lists' catalog (D342, D345)
	s.retired = doc.RetiredIDs
	if s.owners == nil {
		s.owners = map[string]string{}
	}
	if s.sets == nil {
		s.sets = map[string]*PermissionSet{}
	}
	return s, nil
}

// TokenLoginDisabled reports whether owner-token browser login has been turned
// off (see the field doc). The Bearer owner token is unaffected.
func (s *Store) TokenLoginDisabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.tokenLoginDisabled
}

// HasAdmin reports whether at least one admin user exists — a password login
// that can't be locked out by disabling token login.
func (s *Store) HasAdmin() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.hasAdminLocked()
}

func (s *Store) hasAdminLocked() bool {
	for _, u := range s.byID {
		if u.Role == RoleAdmin {
			return true
		}
	}
	return false
}

// SetTokenLoginDisabled toggles owner-token browser login. Enabling it requires
// an existing admin user, so the operator can't lock everyone out.
func (s *Store) SetTokenLoginDisabled(v bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v && !s.hasAdminLocked() {
		return fmt.Errorf("create an admin user before disabling token login")
	}
	s.tokenLoginDisabled = v
	return s.persistLocked()
}

// PasswordLoginDisabled reports SSO-only mode (see the field doc).
func (s *Store) PasswordLoginDisabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.passwordLoginDisabled
}

// SetPasswordLoginDisabled toggles SSO-only mode. Enabling it needs a
// configured SSO provider — otherwise non-admins would have no way in.
func (s *Store) SetPasswordLoginDisabled(v bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v && !s.sso.Enabled() {
		return fmt.Errorf("configure SSO before disabling password sign-in")
	}
	s.passwordLoginDisabled = v
	return s.persistLocked()
}

// TouchLogin stamps a successful sign-in (via: password | invite | sso |
// device); an sso one also stamps LastSSO.
// Called after every session creation; a failure only logs upstream — it
// must never block a login.
func (s *Store) TouchLogin(id, via string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.byID[normalizeID(id)]
	if u == nil {
		return fmt.Errorf("no such user %q", id)
	}
	nu := *u
	nu.LastLogin, nu.LastLoginVia = timeNow(), via
	if via == "sso" {
		nu.LastSSO = nu.LastLogin
	}
	s.byID[nu.ID] = &nu
	return s.persistLocked()
}

// Count is the number of configured users (0 ⇒ single-user/root-only mode).
func (s *Store) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.byID)
}

func (s *Store) Get(id string) (*User, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.byID[normalizeID(id)]
	if !ok {
		return nil, false
	}
	c := *u
	return &c, true
}

func (s *Store) List() []User {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]User, 0, len(s.byID))
	for _, u := range s.byID {
		out = append(out, u.Public())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Verify checks a login, returning the user on success. Disabled accounts
// fail like unknown ones (D34).
func (s *Store) Verify(id, password string) (*User, bool) {
	u, ok := s.Get(id)
	if !ok || u.PassHash == "" || u.Disabled {
		// Constant-ish work even for unknown users (blunt username probing).
		_ = hashPassword(password, make([]byte, 16))
		return nil, false
	}
	if !verifyPassword(password, u.PassHash) {
		return nil, false
	}
	return u, true
}

// ChangePassword is the SELF-SERVICE rotation (D38): verifies the current
// password before setting the new one — an admin session alone can't
// silently swap a user's credential through this path (admins use the reset
// flows).
func (s *Store) ChangePassword(id, current, next string) error {
	if len([]rune(next)) < MinPasswordLen {
		return fmt.Errorf("password too short (min %d characters)", MinPasswordLen)
	}
	if _, ok := s.Verify(id, current); !ok {
		return fmt.Errorf("current password is wrong")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.byID[normalizeID(id)]
	if u == nil {
		return fmt.Errorf("no such user %q", id)
	}
	nu := *u
	nu.PassHash = hashPassword(next, salt)
	s.byID[nu.ID] = &nu
	return s.persistLocked()
}

// Upsert creates or replaces a user. If password is non-empty it is (re)hashed;
// if empty on an existing user the current hash is kept.
func (s *Store) Upsert(u User, password string) (*User, error) { return s.upsert(u, password, false) }

// upsert is Upsert; first makes it CreateFirst (first.go).
func (s *Store) upsert(u User, password string, first bool) (*User, error) {
	u.ID = normalizeID(u.ID)
	if u.ID == "" {
		return nil, fmt.Errorf("user id required")
	}
	if u.Role != RoleAdmin && u.Role != RoleUser {
		u.Role = RoleUser
	}
	if u.Tiles == nil {
		u.Tiles = map[string]string{}
	}
	for t, l := range u.Tiles {
		if levelRank(l) == 0 && l != LevelNone {
			return nil, fmt.Errorf("tiles[%q]: unknown level %q (want read|write|terminal, or none to exclude)", t, l)
		}
	}
	if err := sealedLevels(u.Tiles); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if first && len(s.byID) > 0 {
		return nil, ErrNotFirst
	}
	existing := s.byID[u.ID]
	if existing == nil { // new user: the id is a permanent key — validate it once, here
		if err := validID(u.ID); err != nil {
			return nil, err
		}
		if err := s.retiredLocked(u.ID); err != nil { // a deleted account's id (retired.go)
			return nil, err
		}
	}
	// Email binds SSO logins to this row — must stay unique or one IdP
	// identity would resolve to two accounts.
	u.Email = strings.ToLower(strings.TrimSpace(u.Email))
	if u.Email != "" {
		if !strings.Contains(u.Email[1:], "@") {
			return nil, fmt.Errorf("invalid email %q", u.Email)
		}
		if s.emailTakenLocked(u.Email, u.ID) {
			return nil, fmt.Errorf("email %s is already bound to another user", u.Email)
		}
	}
	if password != "" {
		salt := make([]byte, 16)
		if _, err := rand.Read(salt); err != nil {
			return nil, err
		}
		u.PassHash = hashPassword(password, salt)
	} else if existing != nil {
		u.PassHash = existing.PassHash
	} else {
		return nil, fmt.Errorf("password required for new user")
	}
	if existing != nil {
		u.Created = existing.Created
		if u.InviteHash == "" { // a plain update must not burn a pending invite
			u.InviteHash, u.InviteExpires = existing.InviteHash, existing.InviteExpires
		}
		// Sign-in facts are store-owned (TouchLogin / group sync), never part
		// of an API update. Role provenance survives only while the role does:
		// a manual role change is manual provenance.
		u.LastLogin, u.LastLoginVia, u.LastSSO = existing.LastLogin, existing.LastLoginVia, existing.LastSSO
		u.SSOGroups, u.SSOSyncError = existing.SSOGroups, existing.SSOSyncError
		u.Devices = existing.Devices       // store-owned too (devices.go)
		u.UID = existing.UID               // and the incarnation (uid.go)
		u.MaxDevices = existing.MaxDevices // and the device limit (devicelimit.go)
		u.RoleVia = ""
		if u.Role == existing.Role {
			u.RoleVia = existing.RoleVia
		}
		// The personal plane is store-owned too (SetUserPersonal, D88).
		u.NoPersonalTiles, u.NoTerminal = existing.NoPersonalTiles, existing.NoTerminal
		u.Sets, u.NetSets = existing.Sets, existing.NetSets
	} else {
		u.Devices, u.UID = nil, "" // enrolled only through AddDevice; the uid at the first partition (uid.go)
		var err error
		if u.Sets, err = s.normSetNamesLocked(u.Sets, false); err != nil {
			return nil, err
		}
		if u.NetSets, err = s.normSetNamesLocked(u.NetSets, true); err != nil {
			return nil, err
		}
		u.Created = time.Now().Unix()
		s.seedNewUserLocked(&u) // new-account defaults (D52) — union with the request
	}
	nu := u
	s.byID[u.ID] = &nu
	if existing == nil {
		s.joinDefaultOrgsLocked(nu.ID)
	}
	if err := s.persistLocked(); err != nil {
		return nil, err
	}
	c := nu
	return &c, nil
}

// GrantTile raises a user's level on one tile (never lowers — levels union,
// and an explicit wider grant must survive incidental re-grants). Used for the
// create auto-grant: whoever creates a tile gets a terminal on it (D16).
func (s *Store) GrantTile(id, path, level string) error {
	if levelRank(level) == 0 {
		return fmt.Errorf("unknown level %q", level)
	}
	if err := sealedLevel(path, level); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.byID[normalizeID(id)]
	if u == nil {
		return fmt.Errorf("no such user %q", id)
	}
	if levelRank(u.Tiles[path]) >= levelRank(level) {
		return nil // already at or above
	}
	nu := *u
	nu.Tiles = make(map[string]string, len(u.Tiles)+1)
	for k, v := range u.Tiles {
		nu.Tiles[k] = v
	}
	nu.Tiles[path] = level
	s.byID[nu.ID] = &nu
	return s.persistLocked()
}

func (s *Store) persistLocked() error { return s.persist(false) }

// persistAgentsLocked is persistLocked for an admin's own change of agent
// rules: it writes data/agents-policy.json even while it couldn't be read
// (keptagents.go).
func (s *Store) persistAgentsLocked() error { return s.persist(true) }

// persist writes data/agents-policy.json when it changed (keepAgentsLocked:
// first, so users.json never drops a fact the other doesn't hold yet), then
// users.json.
func (s *Store) persist(agents bool) error {
	if err := s.keepAgentsLocked(agents); err != nil {
		return err
	}
	users := make([]*User, 0, len(s.byID))
	for _, u := range s.byID {
		users = append(users, u)
	}
	sort.Slice(users, func(i, j int) bool { return users[i].ID < users[j].ID })
	doc := map[string]any{"users": users, "tokenLoginDisabled": s.tokenLoginDisabled}
	if s.sso != nil {
		doc["sso"] = s.sso
	}
	if !s.newUsers.isZero() {
		doc["newUsers"] = s.newUsers
	}
	if len(s.personal.Sets) > 0 || len(s.personal.NetSets) > 0 {
		doc["personalDefaults"] = s.personal
	}
	if s.tileCreation != "" {
		doc["tileCreation"] = s.tileCreation
	}
	if s.passwordLoginDisabled {
		doc["passwordLoginDisabled"] = true
	}
	if s.nativeRuntimeOff {
		doc["nativeRuntimeDisabled"] = true
	}
	if len(s.chrome) > 0 {
		doc["chromeTiles"] = s.chromeTilesLocked()
	}
	if s.deviceLimit > 0 {
		doc["deviceLimit"] = s.deviceLimit
	}
	if !s.agents.isZero() {
		doc["agents"] = s.agents.stored() // (the sub-agents switch and the lists' catalog: keptagents.go)
	}
	if len(s.retired) > 0 {
		doc["retiredIds"] = s.retired
	}
	if len(s.orgs) > 0 {
		orgs := make([]*Org, 0, len(s.orgs))
		for _, o := range s.orgs {
			orgs = append(orgs, o)
		}
		sort.Slice(orgs, func(i, j int) bool { return orgs[i].ID < orgs[j].ID })
		doc["orgs"] = orgs
	}
	if len(s.owners) > 0 {
		doc["owners"] = s.owners
	}
	if len(s.sets) > 0 {
		doc["permissionSets"] = s.sets
	}
	if len(s.netSets) > 0 {
		doc["netSets"] = s.netSets
	}
	if len(s.defaultTiles) > 0 {
		doc["defaultTiles"] = s.defaultTiles
	}
	if len(s.policy) > 0 {
		doc["policy"] = s.policy
	}
	if len(s.requests) > 0 {
		doc["accessRequests"] = s.requests
	}
	if len(s.dismissed) > 0 {
		doc["requestCooldowns"] = s.dismissed
	}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomic(s.path, b, 0o600); err != nil {
		return err
	}
	s.legacyAgents = false // an earlier shape's copy of the kept facts is gone from users.json
	return nil
}

func normalizeID(id string) string {
	return strings.ToLower(strings.TrimSpace(id))
}

// userIDRe / reservedUserIDs enforce the durable-key contract. A user id is
// the PERMANENT key for three things that outlive any one session and can't be
// renamed without orphaning data: the terminal home dir (homes/<user>), the
// per-user prefs bucket, and the "user:<id>" attribution in X-XBin-From / logs
// (plans/multi-user.md, DECISIONS). So an id must be a safe directory/label,
// and once real users exist the rules can't be tightened retroactively — hence
// they're set here, before general availability. Because the charset is a
// subset of what homes' sanitizeHomeKey preserves, id == home key exactly (no
// two ids can fold onto one home). Existing users loaded from disk are never
// re-validated; this gates *creation* only.
var (
	userIDRe        = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,31}$`)
	reservedUserIDs = map[string]bool{
		// "owner" is the bootstrap-token principal's home (homes/owner) and the
		// dots-only/empty fallback in sanitizeHomeKey — a human "owner" would
		// share the token principal's $HOME and agent config.
		"owner": true,
		// "~preview" is the viewer of xbind's own preview sessions (D234,
		// internal/auth PreviewViewer). The charset already refuses it; it
		// is listed so the reason is written down where ids are judged.
		"~preview": true,
	}
)

func validID(id string) error {
	if !userIDRe.MatchString(id) {
		return fmt.Errorf("invalid id %q: 1–32 chars of a–z, 0–9, dot, dash, underscore, starting with a letter or digit", id)
	}
	if reservedUserIDs[id] {
		return fmt.Errorf("id %q is reserved", id)
	}
	return nil
}

// --- password hashing (Argon2id, PHC-ish format) ---

// argonTime, argonMemory and argonThreads: argon.go (argon_cheapkdf.go in
// the unit tests' builds).
const argonKeyLen = 32

// keyTurns is how many passwords are hashed at once. A hash takes 64 MiB and has
// work for argonThreads processors, so more of them than the machine has
// processors for are through no sooner. Six people who signed in at the same
// moment had xbind hold 500 MB for four minutes, on a server with 2 GB too.
var keyTurns = make(chan struct{}, max(1, runtime.NumCPU()/argonThreads))

// argonKey is Argon2id, a variable for the tests.
var argonKey = argon2.IDKey

// passwordKey is password's hash with salt, n bytes of it.
func passwordKey(password string, salt []byte, n uint32) []byte {
	keyTurns <- struct{}{}
	defer func() { <-keyTurns }()
	return argonKey([]byte(password), salt, argonTime, argonMemory, argonThreads, n)
}

func hashPassword(password string, salt []byte) string {
	h := passwordKey(password, salt, argonKeyLen)
	return fmt.Sprintf("argon2id$%s$%s",
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(h))
}

func verifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 3 || parts[0] != "argon2id" {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[1])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	got := passwordKey(password, salt, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// timeNow is a seam for tests (frozen-clock expiry checks).
var timeNow = func() int64 { return time.Now().Unix() }
