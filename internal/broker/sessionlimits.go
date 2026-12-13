package broker

// sessionlimits.go — the limits on open sessions per person (D320,
// internal/sesslimits, docs/isolation.md §Sessions per person): the
// broker keeps the governors' settings (data/session-limits.json), answers
// the terminal manager's question at every open (SessionCaps, TileOrg: it
// knows the accounts and which org owns a tile — one map lookup each, no
// walk), and builds what the limits surface shows (the people with their
// open sessions now, the limit that applies to each and where it comes
// from). The routes are sessionlimits_api.go.

import (
	"sort"
	"sync"

	"github.com/xbin-dev/xbin/internal/sesslimits"
	"github.com/xbin-dev/xbin/internal/term"
)

// sessLimitsSlot is the store, opened on first use.
type sessLimitsSlot struct {
	once  sync.Once
	store *sesslimits.Store
}

func (b *Broker) sessLimits() *sesslimits.Store {
	b.sl.once.Do(func() { b.sl.store = sesslimits.Open(b.Reg.Root) })
	return b.sl.store
}

// SessionCaps answers term.SessionLimits: what applies to a new session
// of userID ("" the root token) on tile.
func (b *Broker) SessionCaps(userID, tile string) sesslimits.Caps {
	return b.sessLimits().Doc().Caps(b.sessAccount(userID), b.sessOrg(b.TileOrg(tile)))
}

// TileOrg answers term.SessionLimits: the org that owns tile now ("" none).
func (b *Broker) TileOrg(tile string) string {
	if b.Users == nil || tile == "" {
		return ""
	}
	org, _ := b.Users.OwnerOrg(tile)
	return org
}

// sessAccount is account id as a rule names it (zero: the root token, or
// an id with no account — no rule holds for either).
func (b *Broker) sessAccount(id string) sesslimits.Account {
	if id == "" || b.Users == nil {
		return sesslimits.Account{}
	}
	u, ok := b.Users.Get(id)
	if !ok {
		return sesslimits.Account{}
	}
	return sesslimits.Account{ID: u.ID, Created: u.Created}
}

// sessOrg is org id as its rules name it (zero: none, or no such org).
func (b *Broker) sessOrg(id string) sesslimits.OrgRef {
	if id == "" || b.Users == nil {
		return sesslimits.OrgRef{}
	}
	o, ok := b.Users.Org(id)
	if !ok {
		return sesslimits.OrgRef{}
	}
	return sesslimits.OrgRef{ID: o.ID, Name: o.Name, Created: o.Created}
}

// sessSweep drops the rules no account or org holds any more (a write's
// first step: the file never keeps what applies to no one).
func (b *Broker) sessSweep(f *sesslimits.File) {
	account := func(id string) (int64, bool) {
		if b.Users == nil {
			return 0, false
		}
		u, ok := b.Users.Get(id)
		if !ok {
			return 0, false
		}
		return u.Created, true
	}
	org := func(id string) (int64, bool) {
		o := b.sessOrg(id)
		return o.Created, o.ID != ""
	}
	f.Sweep(account, org)
}

// forgetSessionRules drops a deleted account's (or org's) rules.
func (b *Broker) forgetSessionRules(user, org string) {
	b.sessLimits().Forget(func(f *sesslimits.File) bool {
		if user != "" {
			return f.ForgetPerson(user)
		}
		return f.ForgetOrg(org)
	})
}

// ---- what is open now ----

// sessCounts is the live sessions, counted: in all, per person (by home
// key: the account id, "owner" for the root token) and per person on each
// org's tiles (the org that owns each tile now).
type sessCounts struct {
	total  int
	person map[string]int
	inOrg  map[string]map[string]int
}

func (b *Broker) sessCount() sessCounts {
	var open []term.OpenSession
	if b.OpenSessions != nil {
		open = b.OpenSessions()
	}
	c := sessCounts{total: len(open), person: map[string]int{}, inOrg: map[string]map[string]int{}}
	orgOf := map[string]string{}
	for _, s := range open {
		c.person[s.HomeKey]++
		org, ok := orgOf[s.Tile]
		if !ok {
			org = b.TileOrg(s.Tile)
			orgOf[s.Tile] = org
		}
		if org == "" {
			continue
		}
		if c.inOrg[org] == nil {
			c.inOrg[org] = map[string]int{}
		}
		c.inOrg[org][s.HomeKey]++
	}
	return c
}

// ---- the views ----

// sessSettingView is a scope's setting with the use beside it: for the
// total, every session open now; for a limit for each person, the most
// one person has open now (in the scope).
type sessSettingView struct {
	sesslimits.Limit
	Open int `json:"open"`
}

// sessPersonView is one person in a scope's table.
type sessPersonView struct {
	User  string           `json:"user"` // the account id; "" the root token
	Name  string           `json:"name,omitempty"`
	Open  int              `json:"open"`  // their sessions open now, in the scope
	Limit sesslimits.Limit `json:"limit"` // what applies to them in the scope (an org's: Value 0 none)
	// Workspace (an org's rows): their limit in the workspace, which holds
	// on the org's tiles too
	Workspace *sesslimits.Limit `json:"workspace,omitempty"`
	Gone      bool              `json:"gone,omitempty"` // sessions of an account that no longer exists
}

// sessCandidate is a person a governor may give a limit of their own.
type sessCandidate struct {
	User string `json:"user"`
	Name string `json:"name,omitempty"`
}

// sessScopeView is one scope's settings and people.
type sessScopeView struct {
	Scope      string           `json:"scope"` // workspace | org
	Org        string           `json:"org,omitempty"`
	Name       string           `json:"name,omitempty"`
	PerPerson  sessSettingView  `json:"perPerson"`
	Total      *sessSettingView `json:"total,omitempty"` // the workspace's alone
	People     []sessPersonView `json:"people"`
	Candidates []sessCandidate  `json:"candidates,omitempty"`
	CanSet     bool             `json:"canSet"`
}

// sessMineView is what applies to the viewer, and their counts.
type sessMineView struct {
	User  string           `json:"user"` // "" the root token
	Open  int              `json:"open"`
	Limit sesslimits.Limit `json:"limit"`
	Total sessSettingView  `json:"total"`
	Orgs  []sessMineOrg    `json:"orgs"` // the orgs that cap them on their tiles
	Tile  *sessMineTile    `json:"tile,omitempty"`
}

type sessMineOrg struct {
	Org   string           `json:"org"`
	Name  string           `json:"name,omitempty"`
	Open  int              `json:"open"`
	Limit sesslimits.Limit `json:"limit"`
}

// sessMineTile is what a new session on one tile would meet now.
type sessMineTile struct {
	Tile    string `json:"tile"`
	Org     string `json:"org,omitempty"`
	Refusal string `json:"refusal,omitempty"` // the words a new session would be refused with now
	Cap     string `json:"cap,omitempty"`     // which: person | org | total
}

// maxCandidates bounds a scope's list of people to pick from.
const maxCandidates = 5000

// sessWorkspaceView is the workspace's scope.
func (b *Broker) sessWorkspaceView(doc *sesslimits.File, c sessCounts, canSet bool) *sessScopeView {
	v := &sessScopeView{Scope: "workspace", CanSet: canSet, People: []sessPersonView{}}
	most := 0
	keys := map[string]bool{}
	for k, n := range c.person {
		keys[k], most = true, max(most, n)
	}
	for id := range doc.Workspace.People {
		if doc.Own(b.sessAccount(id)) != nil {
			keys[term.HomeKeyOf(id)] = true
		}
	}
	v.PerPerson = sessSettingView{Limit: doc.DefaultLimit(), Open: most}
	tot := sessSettingView{Limit: doc.TotalLimit(), Open: c.total}
	v.Total = &tot
	for k := range keys {
		row, a := b.sessPersonRow(k, c.person[k])
		row.Limit = doc.PersonLimit(a)
		v.People = append(v.People, row)
	}
	sortPeople(v.People)
	if canSet && b.Users != nil {
		for _, u := range b.Users.List() {
			if len(v.Candidates) == maxCandidates {
				break
			}
			v.Candidates = append(v.Candidates, sessCandidate{User: u.ID, Name: u.Name})
		}
	}
	return v
}

// sessOrgView is org o's scope.
func (b *Broker) sessOrgView(doc *sesslimits.File, c sessCounts, o sesslimits.OrgRef, canSet bool) sessScopeView {
	v := sessScopeView{Scope: "org", Org: o.ID, Name: o.Name, CanSet: canSet, People: []sessPersonView{}}
	in := c.inOrg[o.ID]
	most := 0
	keys := map[string]bool{}
	for k, n := range in {
		keys[k], most = true, max(most, n)
	}
	if r := doc.OrgOf(o); r != nil {
		for id := range r.People {
			if doc.OrgOwn(o, b.sessAccount(id)) != nil {
				keys[term.HomeKeyOf(id)] = true
			}
		}
	}
	v.PerPerson = sessSettingView{Limit: doc.OrgDefault(o), Open: most}
	for k := range keys {
		row, a := b.sessPersonRow(k, in[k])
		row.Limit = doc.OrgLimit(o, a)
		ws := doc.PersonLimit(a)
		row.Workspace = &ws
		v.People = append(v.People, row)
	}
	sortPeople(v.People)
	if canSet && b.Users != nil {
		if org, ok := b.Users.Org(o.ID); ok {
			for _, m := range org.Members {
				if len(v.Candidates) == maxCandidates {
					break
				}
				name := ""
				if u, ok := b.Users.Get(m.ID); ok {
					name = u.Name
				}
				v.Candidates = append(v.Candidates, sessCandidate{User: m.ID, Name: name})
			}
			sort.Slice(v.Candidates, func(i, j int) bool { return v.Candidates[i].User < v.Candidates[j].User })
		}
	}
	return v
}

// sessPersonRow is the row of the person with home key k (open now: n),
// and their account.
func (b *Broker) sessPersonRow(k string, n int) (sessPersonView, sesslimits.Account) {
	row := sessPersonView{User: k, Open: n}
	a := b.sessAccount(k)
	switch {
	case a.ID != "":
		if u, ok := b.Users.Get(k); ok {
			row.Name = u.Name
		}
	case k == term.HomeKeyOf(""):
		row.User = "" // the root token: a person here, never an account a rule names
	default:
		row.Gone = true
	}
	return row, a
}

func sortPeople(rows []sessPersonView) {
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Open != rows[j].Open {
			return rows[i].Open > rows[j].Open
		}
		return rows[i].User < rows[j].User
	})
}

// sessMine is what applies to userID ("" the root token), and their
// counts; tile (a path in one, or "") adds what a new session there would
// meet now.
func (b *Broker) sessMine(doc *sesslimits.File, c sessCounts, userID, tile string) sessMineView {
	a := b.sessAccount(userID)
	k := term.HomeKeyOf(userID)
	v := sessMineView{User: a.ID, Open: c.person[k], Limit: doc.PersonLimit(a),
		Total: sessSettingView{Limit: doc.TotalLimit(), Open: c.total}, Orgs: []sessMineOrg{}}
	if b.Users != nil {
		for _, o := range b.Users.Orgs() {
			ref := sesslimits.OrgRef{ID: o.ID, Name: o.Name, Created: o.Created}
			if l := doc.OrgLimit(ref, a); l.Value > 0 {
				v.Orgs = append(v.Orgs, sessMineOrg{Org: o.ID, Name: o.Name, Open: c.inOrg[o.ID][k], Limit: l})
			}
		}
	}
	if tile != "" {
		if comp, _, ok := b.Reg.Resolve(tile); ok && comp != nil {
			tile = comp.Path
		}
		caps := doc.Caps(a, b.sessOrg(b.TileOrg(tile)))
		t := &sessMineTile{Tile: tile, Org: caps.Org.ID}
		if r := caps.Check(c.total, c.person[k], c.inOrg[caps.Org.ID][k]); r != nil {
			t.Refusal, t.Cap = r.Error(), r.Cap
		}
		v.Tile = t
	}
	return v
}
