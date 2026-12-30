package runner

// parttable.go: where people's partitions are found. A server has one for
// each person and tile in use. A request to one is answered by the map by key
// alone; whether anything of a person's runs, which is asked for each of their
// volumes, by the way to that person's, so neither looks at everybody's. The
// zero value is ready. All of it is under r.mu, and what it answers is the
// caller's, to use without it.

import (
	"slices"
	"strings"
)

type partTable struct {
	byKey    map[string]*state         // partStateKey
	byPerson map[string][]*state       // the person's pkey: theirs on every tile
	draining map[string]map[string]int // pkey → tile → stops whose processes (a spawn in flight included) may still run
	looked   int                       // how many states were looked at so far, for the test that counts
}

func (t *partTable) get(key string) *state { return t.byKey[key] }

// add takes s in, whose key is key and who isn't there yet.
func (t *partTable) add(key string, s *state) {
	if t.byKey == nil {
		t.byKey, t.byPerson = map[string]*state{}, map[string][]*state{}
	}
	t.byKey[key] = s
	t.byPerson[s.pt.pkey] = append(t.byPerson[s.pt.pkey], s)
}

// drop takes s out, if it is what key names.
func (t *partTable) drop(key string, s *state) {
	if t.byKey[key] != s {
		return
	}
	delete(t.byKey, key)
	theirs := slices.DeleteFunc(t.byPerson[s.pt.pkey], func(o *state) bool { return o == s })
	if t.byPerson[s.pt.pkey] = theirs; len(theirs) == 0 {
		delete(t.byPerson, s.pt.pkey)
	}
}

// of is every state of tile, "" for every tile's, in no order.
func (t *partTable) of(tile string) (out []*state) {
	t.looked += len(t.byKey)
	for _, s := range t.byKey {
		if tile == "" || s.comp == tile {
			out = append(out, s)
		}
	}
	return out
}

// drains notes that a stop of s's processes began (by 1) or ended (by -1).
func (t *partTable) drains(s *state, by int) {
	if t.draining == nil {
		t.draining = map[string]map[string]int{}
	}
	m := t.draining[s.pt.pkey]
	if m == nil {
		m = map[string]int{}
		t.draining[s.pt.pkey] = m
	}
	if m[s.comp] += by; m[s.comp] <= 0 {
		delete(m, s.comp)
	}
	if len(m) == 0 {
		delete(t.draining, s.pt.pkey)
	}
}

// personIn reports whether the person pkey has a state on a tile at or under
// scope, or one whose stop still drains.
func (t *partTable) personIn(scope, pkey string) bool {
	in := func(tile string) bool { return tile == scope || strings.HasPrefix(tile, scope+"/") }
	for _, s := range t.byPerson[pkey] {
		t.looked++
		if in(s.comp) {
			return true
		}
	}
	for tile := range t.draining[pkey] {
		if in(tile) {
			return true
		}
	}
	return false
}
