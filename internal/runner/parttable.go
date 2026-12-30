package runner

// parttable.go: where people's partitions are found. A server has one for
// each person and tile in use, and each request to one asks for a few of
// them: this one, this person's of an earlier account, every one of a tile.
// So beside the map by key there is a way to each of those that looks at no
// other; the zero value is ready. All of it is under r.mu, and what it answers
// is the caller's, to use without it.

import (
	"slices"
	"strings"
)

type partTable struct {
	byKey    map[string]*state         // partStateKey
	byTile   map[string][]*state       // the tile's path
	byPerson map[string][]*state       // the person's pkey: theirs on every tile
	byPlace  map[string][]*state       // partIndexKey: a tile's, one deployment's, one person's; two while an earlier account's stops
	draining map[string]map[string]int // pkey → tile → stops whose processes (a spawn in flight included) may still run
	looked   int                       // how many states were looked at so far, for the tests that count
}

func (t *partTable) get(key string) *state { return t.byKey[key] }

// add takes s in, whose key is key and who isn't there yet.
func (t *partTable) add(key string, s *state) {
	if t.byKey == nil {
		t.byKey = map[string]*state{}
		t.byTile, t.byPerson, t.byPlace = map[string][]*state{}, map[string][]*state{}, map[string][]*state{}
	}
	t.byKey[key] = s
	t.byTile[s.comp] = append(t.byTile[s.comp], s)
	t.byPerson[s.pt.pkey] = append(t.byPerson[s.pt.pkey], s)
	place := partIndexKey(s.comp, s.dep, s.pt.part)
	t.byPlace[place] = append(t.byPlace[place], s)
}

// drop takes s out, if it is what key names.
func (t *partTable) drop(key string, s *state) {
	if t.byKey[key] != s {
		return
	}
	delete(t.byKey, key)
	without(t.byTile, s.comp, s)
	without(t.byPerson, s.pt.pkey, s)
	without(t.byPlace, partIndexKey(s.comp, s.dep, s.pt.part), s)
}

func without(m map[string][]*state, k string, s *state) {
	l := m[k]
	if i := slices.Index(l, s); i >= 0 {
		l = slices.Delete(l, i, i+1)
	}
	if len(l) == 0 {
		delete(m, k)
		return
	}
	m[k] = l
}

// of is every state of tile, "" for every tile's, in no order.
func (t *partTable) of(tile string) []*state {
	if tile != "" {
		t.looked += len(t.byTile[tile])
		return slices.Clone(t.byTile[tile])
	}
	t.looked += len(t.byKey)
	out := make([]*state, 0, len(t.byKey))
	for _, s := range t.byKey {
		out = append(out, s)
	}
	return out
}

// earlier is who has part's place in deployment dep of tile with another pkey
// than pkey: nobody, as a rule.
func (t *partTable) earlier(tile, dep, part, pkey string) (out []*state) {
	l := t.byPlace[partIndexKey(tile, dep, part)]
	t.looked += len(l)
	for _, s := range l {
		if s.pt.pkey != pkey {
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
