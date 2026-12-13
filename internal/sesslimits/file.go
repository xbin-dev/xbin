package sesslimits

// file.go — data/session-limits.json, the governors' settings (D320):
//
//	{"schema": 1,
//	 "workspace": {"perPerson": Setting, "total": Setting,
//	               "people": {"<account id>": Person}},
//	 "orgs": {"<org id>": {"created": <the org's>, "perPerson": Setting,
//	                       "people": {"<account id>": Person}}}}
//
// Setting {value, by, at}; Person a Setting with the account's creation
// time ("created"), which a rule holds for only while it matches. A key
// this xbind doesn't know, at any level, is kept as it was read and
// written back (a later xbind's additions survive this one's writes); an
// older xbind doesn't read the file at all (the built-in limits apply).

import (
	"encoding/json"
	"maps"
	"reflect"
	"strings"
	"time"
)

// Schema is the file's schema; a file of another is unreadable here.
const Schema = 1

// File is the whole file.
type File struct {
	Schema    int             `json:"schema"`
	Workspace Workspace       `json:"workspace"`
	Orgs      map[string]*Org `json:"orgs,omitempty"`
	keep      rawKeys
}

// Workspace is a workspace admin's settings.
type Workspace struct {
	PerPerson *Setting           `json:"perPerson,omitempty"`
	Total     *Setting           `json:"total,omitempty"`
	People    map[string]*Person `json:"people,omitempty"`
	keep      rawKeys
}

// Org is one org's settings, bound to the org's creation time.
type Org struct {
	Created   int64              `json:"created"`
	PerPerson *Setting           `json:"perPerson,omitempty"`
	People    map[string]*Person `json:"people,omitempty"`
	keep      rawKeys
}

// Setting is one value a governor set.
type Setting struct {
	Value int       `json:"value"`
	By    string    `json:"by,omitempty"`
	At    time.Time `json:"at,omitzero"`
	keep  rawKeys
}

// Person is a named person's own limit in a scope, bound to their
// account's creation time when it was set.
type Person struct {
	Value   int       `json:"value"`
	By      string    `json:"by,omitempty"`
	At      time.Time `json:"at,omitzero"`
	Created int64     `json:"created"`
	keep    rawKeys
}

func (f *File) UnmarshalJSON(b []byte) error {
	type plain File
	return decodeKeeping(b, (*plain)(f), &f.keep)
}
func (f File) MarshalJSON() ([]byte, error) { type plain File; return encodeKeeping(plain(f), f.keep) }

func (w *Workspace) UnmarshalJSON(b []byte) error {
	type plain Workspace
	return decodeKeeping(b, (*plain)(w), &w.keep)
}
func (w Workspace) MarshalJSON() ([]byte, error) {
	type plain Workspace
	return encodeKeeping(plain(w), w.keep)
}

func (o *Org) UnmarshalJSON(b []byte) error {
	type plain Org
	return decodeKeeping(b, (*plain)(o), &o.keep)
}
func (o Org) MarshalJSON() ([]byte, error) { type plain Org; return encodeKeeping(plain(o), o.keep) }

func (s *Setting) UnmarshalJSON(b []byte) error {
	type plain Setting
	return decodeKeeping(b, (*plain)(s), &s.keep)
}
func (s Setting) MarshalJSON() ([]byte, error) {
	type plain Setting
	return encodeKeeping(plain(s), s.keep)
}

func (p *Person) UnmarshalJSON(b []byte) error {
	type plain Person
	return decodeKeeping(b, (*plain)(p), &p.keep)
}
func (p Person) MarshalJSON() ([]byte, error) {
	type plain Person
	return encodeKeeping(plain(p), p.keep)
}

// rawKeys are an object's keys this xbind doesn't know, as read.
type rawKeys map[string]json.RawMessage

// decodeKeeping decodes b into v (a pointer to a struct with no JSON
// methods) and keeps the keys v's fields don't name.
func decodeKeeping(b []byte, v any, keep *rawKeys) error {
	if err := json.Unmarshal(b, v); err != nil {
		return err
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	for k := range jsonKeys(reflect.TypeOf(v).Elem()) {
		delete(all, k)
	}
	*keep = nil
	if len(all) > 0 {
		*keep = all
	}
	return nil
}

// encodeKeeping encodes v (a struct with no JSON methods) with the kept
// keys its fields don't name.
func encodeKeeping(v any, keep rawKeys) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil || len(keep) == 0 {
		return b, err
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(b, &all); err != nil {
		return nil, err
	}
	for k, raw := range keep {
		if _, ok := all[k]; !ok {
			all[k] = raw
		}
	}
	return json.Marshal(all)
}

// jsonKeys are the JSON names of t's exported fields.
func jsonKeys(t reflect.Type) map[string]bool {
	out := map[string]bool{}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		switch name {
		case "-":
			continue
		case "":
			name = f.Name
		}
		out[name] = true
	}
	return out
}

// Clone is a deep copy of f to change (nil: an empty file).
func (f *File) Clone() *File {
	n := &File{Schema: Schema}
	if f == nil {
		return n
	}
	n.keep = maps.Clone(f.keep)
	n.Workspace = Workspace{PerPerson: f.Workspace.PerPerson.clone(), Total: f.Workspace.Total.clone(),
		People: clonePeople(f.Workspace.People), keep: maps.Clone(f.Workspace.keep)}
	if f.Orgs != nil {
		n.Orgs = make(map[string]*Org, len(f.Orgs))
		for id, o := range f.Orgs {
			if o == nil {
				continue
			}
			n.Orgs[id] = &Org{Created: o.Created, PerPerson: o.PerPerson.clone(), People: clonePeople(o.People), keep: maps.Clone(o.keep)}
		}
	}
	return n
}

func (s *Setting) clone() *Setting {
	if s == nil {
		return nil
	}
	c := *s
	c.keep = maps.Clone(s.keep)
	return &c
}

func clonePeople(m map[string]*Person) map[string]*Person {
	if m == nil {
		return nil
	}
	out := make(map[string]*Person, len(m))
	for id, p := range m {
		if p == nil {
			continue
		}
		c := *p
		c.keep = maps.Clone(p.keep)
		out[id] = &c
	}
	return out
}

// Prune drops what holds nothing: an org with no setting, an empty map.
func (f *File) Prune() {
	for id, o := range f.Orgs {
		if o == nil || o.PerPerson == nil && len(o.People) == 0 && len(o.keep) == 0 {
			delete(f.Orgs, id)
		}
	}
	if len(f.Orgs) == 0 {
		f.Orgs = nil
	}
	if len(f.Workspace.People) == 0 {
		f.Workspace.People = nil
	}
	for _, o := range f.Orgs {
		if len(o.People) == 0 {
			o.People = nil
		}
	}
}

// Sweep drops the rules nothing holds for any more: a person's whose
// account is gone or is another account now (created differs), an org's
// whose org is gone or another now. account and org answer an id's
// creation time and whether it exists.
func (f *File) Sweep(account, org func(id string) (int64, bool)) {
	stale := func(people map[string]*Person) {
		for id, p := range people {
			if c, ok := account(id); !ok || c != p.Created {
				delete(people, id)
			}
		}
	}
	stale(f.Workspace.People)
	for id, o := range f.Orgs {
		if c, ok := org(id); !ok || c != o.Created {
			delete(f.Orgs, id)
			continue
		}
		stale(o.People)
	}
	f.Prune()
}

// ForgetPerson drops every rule of account id (an account deleted).
func (f *File) ForgetPerson(id string) bool {
	changed := false
	if _, ok := f.Workspace.People[id]; ok {
		delete(f.Workspace.People, id)
		changed = true
	}
	for _, o := range f.Orgs {
		if _, ok := o.People[id]; ok {
			delete(o.People, id)
			changed = true
		}
	}
	f.Prune()
	return changed
}

// ForgetOrg drops org id's rules (the org deleted).
func (f *File) ForgetOrg(id string) bool {
	if _, ok := f.Orgs[id]; !ok {
		return false
	}
	delete(f.Orgs, id)
	f.Prune()
	return true
}

// OrgFor is org o's entry in f to change, made (or remade, when the entry
// is another org's: an older one of that id) as needed.
func (f *File) OrgFor(o OrgRef) *Org {
	if f.Orgs == nil {
		f.Orgs = map[string]*Org{}
	}
	r := f.Orgs[o.ID]
	if r == nil || r.Created != o.Created {
		r = &Org{Created: o.Created}
		f.Orgs[o.ID] = r
	}
	return r
}
