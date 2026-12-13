package sesslimits

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var (
	alice  = Account{ID: "alice", Created: 100}
	alice2 = Account{ID: "alice", Created: 200} // a later account given alice's id
	bob    = Account{ID: "bob", Created: 300}
	root   = Account{} // the root token
	sales  = OrgRef{ID: "sales", Name: "Sales", Created: 10}
	sales2 = OrgRef{ID: "sales", Name: "Sales", Created: 20} // a later org given sales's id
	ops    = OrgRef{ID: "ops", Created: 30}
)

func set(n int) *Setting { return &Setting{Value: n, By: "user:root2"} }

// rulesFile: the workspace's default 40 and total 100; alice's own 50;
// sales: 8 for each person, bob's own 3 there; ops sets nothing.
func rulesFile() *File {
	return &File{Schema: Schema,
		Workspace: Workspace{PerPerson: set(40), Total: set(100),
			People: map[string]*Person{"alice": {Value: 50, Created: 100}}},
		Orgs: map[string]*Org{"sales": {Created: 10, PerPerson: set(8),
			People: map[string]*Person{"bob": {Value: 3, Created: 300}}}},
	}
}

// covers D320's resolver: what applies to whom, and where it comes from —
// xbin's defaults with nothing set, a governor's defaults, a person's own
// (only for the account it was set for), an org's for each person and a
// person's own there (only for that org), the root token (the defaults:
// no rule names it), a tile no org owns (the workspace's alone).
func TestResolver(t *testing.T) {
	var none *File
	rules := rulesFile()
	cases := []struct {
		name  string
		f     *File
		a     Account
		o     OrgRef
		total Limit
		pers  Limit
		org   Limit
	}{
		{"nothing set", none, alice, sales, Limit{Value: 64, Source: "default"}, Limit{Value: 32, Source: "default"}, Limit{}},
		{"nothing set, the root token, no org", none, root, OrgRef{}, Limit{Value: 64, Source: "default"}, Limit{Value: 32, Source: "default"}, Limit{}},
		{"own limit, an org's for each person", rules, alice, sales, Limit{Value: 100, Source: "default", Set: true, By: "user:root2"},
			Limit{Value: 50, Source: "own"}, Limit{Value: 8, Source: "org", By: "user:root2"}},
		{"a later alice: the default, not the first one's own", rules, alice2, sales, Limit{Value: 100, Source: "default", Set: true, By: "user:root2"},
			Limit{Value: 40, Source: "default", Set: true, By: "user:root2"}, Limit{Value: 8, Source: "org", By: "user:root2"}},
		{"own limit in the org", rules, bob, sales, Limit{Value: 100, Source: "default", Set: true, By: "user:root2"},
			Limit{Value: 40, Source: "default", Set: true, By: "user:root2"}, Limit{Value: 3, Source: "own"}},
		{"a later sales: none of the first one's", rules, bob, sales2, Limit{Value: 100, Source: "default", Set: true, By: "user:root2"},
			Limit{Value: 40, Source: "default", Set: true, By: "user:root2"}, Limit{}},
		{"an org that sets nothing", rules, bob, ops, Limit{Value: 100, Source: "default", Set: true, By: "user:root2"},
			Limit{Value: 40, Source: "default", Set: true, By: "user:root2"}, Limit{}},
		{"the root token: the defaults, the org's for each person", rules, root, sales, Limit{Value: 100, Source: "default", Set: true, By: "user:root2"},
			Limit{Value: 40, Source: "default", Set: true, By: "user:root2"}, Limit{Value: 8, Source: "org", By: "user:root2"}},
		{"a tile no org owns", rules, bob, OrgRef{}, Limit{Value: 100, Source: "default", Set: true, By: "user:root2"},
			Limit{Value: 40, Source: "default", Set: true, By: "user:root2"}, Limit{}},
	}
	for _, c := range cases {
		got := c.f.Caps(c.a, c.o)
		if got.Total != c.total || got.Person != c.pers || got.InOrg != c.org || got.Org != c.o {
			t.Errorf("%s:\n got %+v\nwant total %+v person %+v org %+v", c.name, got, c.total, c.pers, c.org)
		}
	}
	if d := DefaultCaps(); d.Total.Value != DefaultTotal || d.Person.Value != DefaultPerPerson || d.Org.ID != "" {
		t.Errorf("DefaultCaps: %+v", d)
	}
}

// Every cap that applies holds; the person's own limits are said first,
// the workspace's total last; an org without a cap (or no org) adds none.
func TestCheck(t *testing.T) {
	c := rulesFile().Caps(bob, sales) // total 100, bob 40 in the workspace, 3 on sales's tiles
	cases := []struct {
		name                 string
		c                    Caps
		total, person, inOrg int
		cap                  string
	}{
		{"room everywhere", c, 10, 5, 2, ""},
		{"at the org's", c, 10, 5, 3, CapOrg},
		{"at his own in the workspace (said before the org's)", c, 10, 40, 3, CapPerson},
		{"at the total", c, 100, 5, 0, CapTotal},
		{"past them all: his own first", c, 120, 50, 9, CapPerson},
		{"the org's only narrows: under it, at the workspace's", c, 10, 40, 1, CapPerson},
		{"no org: its count doesn't matter", rulesFile().Caps(bob, OrgRef{}), 10, 5, 99, ""},
		{"an org with no cap", rulesFile().Caps(bob, ops), 10, 5, 99, ""},
		{"lowered below what is open: refused, nothing else", rulesFile().Caps(alice, sales), 10, 60, 0, CapPerson},
	}
	for _, x := range cases {
		r := x.c.Check(x.total, x.person, x.inOrg)
		switch {
		case x.cap == "" && r != nil:
			t.Errorf("%s: refused %+v", x.name, r)
		case x.cap != "" && (r == nil || r.Cap != x.cap):
			t.Errorf("%s: %+v, want %s", x.name, r, x.cap)
		}
	}
}

// The refusal says which limit, whose, and what to do.
func TestRefusalWords(t *testing.T) {
	f := rulesFile()
	cases := []struct {
		name string
		r    *Refusal
		want []string
	}{
		{"xbin's default for each person", (*File)(nil).Caps(bob, OrgRef{}).Check(3, 32, 0),
			[]string{"you have 32 terminals and agent sessions open", "the limit for each person in this workspace", "xbin's default", "close some", "ask a workspace admin to raise it"}},
		{"a default an admin set", f.Caps(bob, OrgRef{}).Check(3, 40, 0),
			[]string{"you have 40 terminals and agent sessions open", "the limit for each person in this workspace (set by a workspace admin)"}},
		{"her own", f.Caps(alice, OrgRef{}).Check(3, 50, 0),
			[]string{"you have 50 terminals and agent sessions open, your own limit in this workspace (set by a workspace admin)"}},
		{"the org's for each person", f.Caps(alice, sales).Check(10, 9, 8),
			[]string{"you have 8 terminals and agent sessions open on Sales's tiles", "Sales's limit for each person (set by an admin of Sales)", "close some there", "ask an admin of Sales to raise it"}},
		{"his own on the org's tiles", f.Caps(bob, sales).Check(10, 3, 3),
			[]string{"open on Sales's tiles, your own limit there (set by an admin of Sales)"}},
		{"the total", (*File)(nil).Caps(bob, OrgRef{}).Check(64, 1, 0),
			[]string{"this workspace has 64 terminals and agent sessions open", "its limit for everyone together (xbin's default)", "close some of yours"}},
		{"one", (&File{Workspace: Workspace{PerPerson: set(1)}}).Caps(bob, OrgRef{}).Check(1, 1, 0),
			[]string{"you have 1 terminal or agent session open"}},
		{"an org by its id when it has no name", (&File{Orgs: map[string]*Org{"ops": {Created: 30, PerPerson: set(2)}}}).Caps(bob, ops).Check(2, 2, 2),
			[]string{"open on ops's tiles, ops's limit for each person (set by an admin of ops)"}},
	}
	for _, c := range cases {
		if c.r == nil {
			t.Errorf("%s: not refused", c.name)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(c.r.Error(), w) {
				t.Errorf("%s: %q lacks %q", c.name, c.r.Error(), w)
			}
		}
		if strings.Contains(c.r.Error(), "·") || strings.Contains(c.r.Error(), "!") {
			t.Errorf("%s: %q", c.name, c.r.Error())
		}
	}
}

func TestBounds(t *testing.T) {
	for n, ok := range map[int]bool{-1: false, 0: false, 1: true, 32: true, 1024: true, 1025: false} {
		if why := ValidLimit(n); (why == "") != ok {
			t.Errorf("%d: %q", n, why)
		}
	}
}

func readFile(t *testing.T, path string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// covers D320's file: absent = the defaults and no file until a governor
// sets something; a write is atomic, 0600, read back by a fresh store;
// keys this xbind doesn't know — at every level — survive its writes; a
// file it can't read (garbage, another schema) leaves the defaults, is
// never overwritten, refuses writes with the reason, and a hand fix takes
// effect.
func TestStore(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, FileRel)
	s := Open(root)
	if d := s.Doc(); d.TotalLimit().Value != DefaultTotal || d.DefaultLimit().Value != DefaultPerPerson || s.Unreadable() != nil {
		t.Fatalf("absent: %+v %v", d, s.Unreadable())
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("a file before any write")
	}
	at := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	if _, err := s.Update(func(f *File) error {
		f.Workspace.PerPerson = &Setting{Value: 40, By: "user:root2", At: at}
		f.Workspace.People = map[string]*Person{"alice": {Value: 50, By: "root", At: at, Created: 100}}
		f.OrgFor(sales).PerPerson = &Setting{Value: 8, By: "user:carol", At: at}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("saved: %v %v", st, err)
	}
	f := Open(root).Doc()
	if f.PersonLimit(alice).Value != 50 || f.OrgLimit(sales, bob).Value != 8 || f.DefaultLimit().By != "user:root2" || !f.DefaultLimit().At.Equal(at) {
		t.Fatalf("read back: %+v", f)
	}

	// unknown keys at every level, as a later xbind might write them
	raw := readFile(t, path)
	raw["future"] = map[string]any{"x": 1.0}
	ws := raw["workspace"].(map[string]any)
	ws["perOrigin"] = 7.0
	ws["perPerson"].(map[string]any)["note"] = "kept"
	ws["people"].(map[string]any)["alice"].(map[string]any)["why"] = "on call"
	org := raw["orgs"].(map[string]any)["sales"].(map[string]any)
	org["perTile"] = 2.0
	bs, _ := json.Marshal(raw)
	if err := os.WriteFile(path, bs, 0o600); err != nil {
		t.Fatal(err)
	}
	s = Open(root)
	if _, err := s.Update(func(f *File) error { f.Workspace.Total = &Setting{Value: 90}; return nil }); err != nil {
		t.Fatal(err)
	}
	after := readFile(t, path)
	ws = after["workspace"].(map[string]any)
	org = after["orgs"].(map[string]any)["sales"].(map[string]any)
	if after["future"] == nil || ws["perOrigin"] != 7.0 || ws["perPerson"].(map[string]any)["note"] != "kept" ||
		ws["people"].(map[string]any)["alice"].(map[string]any)["why"] != "on call" || org["perTile"] != 2.0 ||
		ws["total"].(map[string]any)["value"] != 90.0 {
		t.Fatalf("unknown keys lost: %v", after)
	}

	// unreadable: the defaults, never overwritten, writes refused
	for _, bad := range []string{"{not json", `{"schema": 2, "workspace": {"perPerson": {"value": 1}}}`} {
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		s = Open(root)
		if d := s.Doc(); d.PersonLimit(alice).Value != DefaultPerPerson || d.TotalLimit().Value != DefaultTotal || s.Unreadable() == nil {
			t.Fatalf("%q: %+v %v", bad, d, s.Unreadable())
		}
		if _, err := s.Update(func(f *File) error { f.Workspace.Total = &Setting{Value: 5}; return nil }); err == nil || !strings.Contains(err.Error(), "can't be read") {
			t.Fatalf("%q: a write: %v", bad, err)
		}
		s.Forget(func(f *File) bool { return f.ForgetPerson("alice") || true })
		if b, _ := os.ReadFile(path); string(b) != bad {
			t.Fatalf("%q overwritten: %s", bad, b)
		}
	}
	// a hand fix takes effect at the next read
	if err := os.WriteFile(path, []byte(`{"schema":1,"workspace":{"total":{"value":7}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if d := s.Doc(); d.TotalLimit().Value != 7 || s.Unreadable() != nil {
		t.Fatalf("after the fix: %+v %v", d, s.Unreadable())
	}
}

// What applies to no one leaves the file: a deleted account's or org's
// rules (Forget*), and on a write those of accounts and orgs that are
// gone or another one now (Sweep).
func TestForgetAndSweep(t *testing.T) {
	f := rulesFile()
	f.Orgs["ops"] = &Org{Created: 30, People: map[string]*Person{"alice": {Value: 2, Created: 100}}}
	if !f.ForgetPerson("alice") || f.Workspace.People != nil || f.Orgs["ops"] != nil {
		t.Fatalf("forget alice: %+v %+v", f.Workspace, f.Orgs)
	}
	if !f.ForgetOrg("sales") || f.Orgs != nil {
		t.Fatalf("forget sales: %+v", f.Orgs)
	}
	if f.ForgetOrg("sales") || f.ForgetPerson("alice") {
		t.Fatal("forgot twice")
	}

	f = rulesFile()
	accounts := map[string]int64{"alice": 200, "bob": 300} // alice is another account now
	orgs := map[string]int64{"sales": 10}
	f.Sweep(func(id string) (int64, bool) { c, ok := accounts[id]; return c, ok }, func(id string) (int64, bool) { c, ok := orgs[id]; return c, ok })
	if f.Workspace.People != nil || f.Orgs["sales"].People["bob"] == nil {
		t.Fatalf("sweep: %+v %+v", f.Workspace, f.Orgs["sales"])
	}
	orgs["sales"] = 20 // another sales now
	f.Sweep(func(id string) (int64, bool) { c, ok := accounts[id]; return c, ok }, func(id string) (int64, bool) { c, ok := orgs[id]; return c, ok })
	if f.Orgs != nil {
		t.Fatalf("sweep of an older org: %+v", f.Orgs)
	}
	// OrgFor remakes an older org's entry rather than adopting it
	f = rulesFile()
	if r := f.OrgFor(sales2); r.PerPerson != nil || r.Created != 20 {
		t.Fatalf("OrgFor a later sales: %+v", r)
	}
}
