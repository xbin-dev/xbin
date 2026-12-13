// Package sesslimits is the arithmetic of the limits on open sessions —
// terminals and agent sessions together, one pool — per person (D320,
// docs/isolation.md §Sessions per person): who may have how many open, the
// governors' settings that say so, and the refusal's words. Pure: the
// store (store.go) keeps the settings in data/session-limits.json, the
// broker answers for accounts and orgs, and the terminal manager counts
// what is open.
//
// Five settings, today's numbers the defaults:
//
//   - the workspace: sessions per person (32), a named person's own limit
//     (replaces that default for them), all sessions together (64) — set
//     by a workspace admin;
//   - an org: sessions per person on its tiles, a named person's own limit
//     on its tiles — none by default (no cap beyond the workspace's) — set
//     by an admin of the org or a workspace admin.
//
// Every cap that applies holds: opening a session for person U on a tile
// org O owns needs the workspace's total below its limit, U's sessions in
// the workspace below U's workspace limit and, when O sets one, U's
// sessions on O's tiles below U's limit in O. An org only narrows.
//
// A rule for a person is keyed by the account id and bound to the
// account's creation time; an org's rules to the org's: deleting either
// leaves nothing a later account or org given the same id inherits.
package sesslimits

import (
	"fmt"
	"time"
)

// The built-in defaults: what applies where nothing is set (today's).
const (
	DefaultPerPerson = 32
	DefaultTotal     = 64
)

// Bounds of every limit: a whole number from MinLimit to MaxLimit. The top
// is a typo guard sized by what a session costs: each is a sandbox with
// its own processes, its tile's overlay (a fuse-overlayfs process), an
// egress relay, 256 KiB of scrollback in xbind's own memory, and an agent
// session a coding agent's runtime (commonly 200–500 MiB); 1024 of them
// is past what any one host xbind runs on holds.
const (
	MinLimit = 1
	MaxLimit = 1024
)

// Sources of a limit that applies.
const (
	SourceDefault = "default" // the scope's default (xbin's own, or one a governor set: Set)
	SourceOwn     = "own"     // the person's own limit in the scope
	SourceOrg     = "org"     // the org's limit for each person on its tiles
)

// ValidLimit says why n can't be a limit ("" it can).
func ValidLimit(n int) string {
	if n < MinLimit || n > MaxLimit {
		return fmt.Sprintf("a limit is a whole number from %d to %d", MinLimit, MaxLimit)
	}
	return ""
}

// Account is a person as a rule names them: an account id ("" the root
// token, which no rule names: the defaults apply to it) and the account's
// creation time (users.User.Created), which binds a rule to that account
// and not to a later one given the same id.
type Account struct {
	ID      string
	Created int64
}

// OrgRef is an org as its rules name it ("" ID: no org).
type OrgRef struct {
	ID, Name string
	Created  int64
}

// Label is how an org is named to people: its name, else its id.
func (o OrgRef) Label() string {
	if o.Name != "" {
		return o.Name
	}
	return o.ID
}

// Limit is a limit that applies, and where it comes from.
type Limit struct {
	Value  int       `json:"value"`            // 0: none (an org that sets none)
	Source string    `json:"source,omitempty"` // default | own | org; "" none
	Set    bool      `json:"set,omitempty"`    // a default a governor set (false: xbin's own)
	By     string    `json:"by,omitempty"`     // who set it ("user:alice", "root")
	At     time.Time `json:"at,omitzero"`
}

func limitOf(s *Setting, source string) Limit {
	return Limit{Value: s.Value, Source: source, Set: source == SourceDefault, By: s.By, At: s.At}
}

// TotalLimit is the limit on every session of the workspace together.
func (f *File) TotalLimit() Limit {
	if f != nil && f.Workspace.Total != nil {
		return limitOf(f.Workspace.Total, SourceDefault)
	}
	return Limit{Value: DefaultTotal, Source: SourceDefault}
}

// DefaultLimit is the workspace's limit for each person.
func (f *File) DefaultLimit() Limit {
	if f != nil && f.Workspace.PerPerson != nil {
		return limitOf(f.Workspace.PerPerson, SourceDefault)
	}
	return Limit{Value: DefaultPerPerson, Source: SourceDefault}
}

// Own is a's own workspace rule, when one holds for that account.
func (f *File) Own(a Account) *Person {
	if f == nil || a.ID == "" {
		return nil
	}
	if p := f.Workspace.People[a.ID]; p != nil && p.Created == a.Created {
		return p
	}
	return nil
}

// PersonLimit is a's limit in the workspace: their own, else the default.
func (f *File) PersonLimit(a Account) Limit {
	if p := f.Own(a); p != nil {
		return Limit{Value: p.Value, Source: SourceOwn, By: p.By, At: p.At}
	}
	return f.DefaultLimit()
}

// OrgOf is org o's rules, when they are this org's (nil: none).
func (f *File) OrgOf(o OrgRef) *Org {
	if f == nil || o.ID == "" {
		return nil
	}
	if r := f.Orgs[o.ID]; r != nil && r.Created == o.Created {
		return r
	}
	return nil
}

// OrgDefault is org o's limit for each person on its tiles (Value 0: none).
func (f *File) OrgDefault(o OrgRef) Limit {
	if r := f.OrgOf(o); r != nil && r.PerPerson != nil {
		return limitOf(r.PerPerson, SourceOrg)
	}
	return Limit{}
}

// OrgOwn is a's own rule in org o, when one holds for that account.
func (f *File) OrgOwn(o OrgRef, a Account) *Person {
	r := f.OrgOf(o)
	if r == nil || a.ID == "" {
		return nil
	}
	if p := r.People[a.ID]; p != nil && p.Created == a.Created {
		return p
	}
	return nil
}

// OrgLimit is a's limit on org o's tiles: their own there, else the org's
// for each person; Value 0 when o sets neither (the workspace's alone
// applies).
func (f *File) OrgLimit(o OrgRef, a Account) Limit {
	if p := f.OrgOwn(o, a); p != nil {
		return Limit{Value: p.Value, Source: SourceOwn, By: p.By, At: p.At}
	}
	return f.OrgDefault(o)
}

// Caps is every limit a new session of one person on one tile meets.
type Caps struct {
	Total  Limit  // the workspace's sessions together
	Person Limit  // the person's in the workspace
	Org    OrgRef // the org that owns the tile now (ID "": none)
	InOrg  Limit  // the person's on the org's tiles (Value 0: no cap there)
}

// Caps is what applies to a opening a session on a tile org o owns (o.ID
// "": a tile no org owns, which counts for the workspace only).
func (f *File) Caps(a Account, o OrgRef) Caps {
	c := Caps{Total: f.TotalLimit(), Person: f.PersonLimit(a), Org: o}
	if o.ID != "" {
		c.InOrg = f.OrgLimit(o, a)
	}
	return c
}

// DefaultCaps is what applies with nothing set: the built-in defaults.
func DefaultCaps() Caps {
	var f *File
	return f.Caps(Account{}, OrgRef{})
}

// Check is the refusal of one more session for a person who has person
// sessions open in the workspace, inOrg of them on the org's tiles, while
// the workspace has total open (nil: it may open). The person's own limits
// are said first — closing their own sessions is what they can do — and
// the workspace's total last.
func (c Caps) Check(total, person, inOrg int) *Refusal {
	switch {
	case person >= c.Person.Value:
		return &Refusal{Cap: CapPerson, Open: person, Limit: c.Person}
	case c.Org.ID != "" && c.InOrg.Value > 0 && inOrg >= c.InOrg.Value:
		return &Refusal{Cap: CapOrg, Open: inOrg, Limit: c.InOrg, Org: c.Org}
	case total >= c.Total.Value:
		return &Refusal{Cap: CapTotal, Open: total, Limit: c.Total}
	}
	return nil
}

// Which cap a refusal met.
const (
	CapPerson = "person" // the person's limit in the workspace
	CapOrg    = "org"    // the person's limit on an org's tiles
	CapTotal  = "total"  // the workspace's sessions together
)

// Refusal is a session refused at a limit. Its words say which limit,
// whose, and what to do.
type Refusal struct {
	Cap   string
	Open  int
	Limit Limit
	Org   OrgRef // CapOrg: the org
}

func (r *Refusal) Error() string {
	n := sessions(r.Open)
	switch r.Cap {
	case CapOrg:
		o := r.Org.Label()
		which := o + "'s limit for each person"
		if r.Limit.Source == SourceOwn {
			which = "your own limit there"
		}
		return fmt.Sprintf("you have %s open on %s's tiles, %s (set by an admin of %s): close some there, or ask an admin of %s to raise it",
			n, o, which, o, o)
	case CapTotal:
		return fmt.Sprintf("this workspace has %s open, its limit for everyone together (%s): close some of yours, or ask a workspace admin to raise it",
			n, setBy(r.Limit))
	}
	which := "the limit for each person in this workspace"
	if r.Limit.Source == SourceOwn {
		which = "your own limit in this workspace"
	}
	return fmt.Sprintf("you have %s open, %s (%s): close some, or ask a workspace admin to raise it", n, which, setBy(r.Limit))
}

// sessions is n of the pool, in words: "1 terminal or agent session",
// "32 terminals and agent sessions".
func sessions(n int) string {
	if n == 1 {
		return "1 terminal or agent session"
	}
	return fmt.Sprintf("%d terminals and agent sessions", n)
}

// setBy says who a workspace limit is from: xbin's default, or an admin.
func setBy(l Limit) string {
	if l.Source == SourceDefault && !l.Set {
		return "xbin's default"
	}
	return "set by a workspace admin"
}
