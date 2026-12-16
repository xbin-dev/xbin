package agenttrace

// derived.go — what a reader needs beyond the frames: a call's recipe
// rebuilt from its edits, each part's presence across the calls (first,
// last, how many, as ranges), worked out once per revision of the capture.

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
)

// recipeMemo bounds the rebuilt recipes a capture keeps between reads.
const recipeMemo = 32

// recipeOn is call n's recipe of side (nil: it has none on that side).
func (c *capture) recipeOn(n, side int) *recipe {
	r := c.calls[n]
	if r == nil {
		return nil
	}
	if side == sideUp {
		return r.Up
	}
	return &r.Client
}

type memoKey struct{ n, side int }

// recipe is call n's whole recipe of side, its edits applied. c.mu held
// (read is enough: the memo has its own lock).
func (c *capture) recipe(n, side int) ([]ent, error) {
	c.dmu.Lock()
	defer c.dmu.Unlock()
	return c.recipeMemoized(n, side)
}

// recipeMemoized is recipe with c.dmu held.
func (c *capture) recipeMemoized(n, side int) ([]ent, error) {
	if c.memo == nil {
		c.memo = map[memoKey][]ent{}
	}
	if ents, ok := c.memo[memoKey{n, side}]; ok {
		return ents, nil
	}
	var chain []*recipe
	cur := n
	var base []ent
	for steps := 0; ; steps++ {
		r := c.recipeOn(cur, side)
		if r == nil {
			if cur == n {
				return nil, errNoRecipe
			}
			return nil, errors.New("a recipe edits one the capture does not hold")
		}
		if steps > 4*editDepth || (r.Base != 0 && r.Base >= cur) {
			return nil, errors.New("a recipe's edits do not end")
		}
		chain = append(chain, r)
		if r.Base == 0 {
			break
		}
		if ents, ok := c.memo[memoKey{r.Base, side}]; ok {
			base = ents
			break
		}
		cur = r.Base
	}
	var err error
	for i := len(chain) - 1; i >= 0; i-- {
		if base, err = chain[i].apply(base); err != nil {
			return nil, err
		}
	}
	if len(c.memo) >= recipeMemo {
		clear(c.memo)
	}
	c.memo[memoKey{n, side}] = base
	return base, nil
}

var errNoRecipe = errors.New("no such recipe")

// presence is a part's presence across the calls.
type presence struct {
	first, last, uses int
	spans             [][2]int
}

// derivedIndex is the presence of every part, at a revision.
type derivedIndex struct {
	by map[int]*presence // by ordinal
}

// index is the capture's derived index, worked out anew when it changed.
// c.mu held (read is enough: it is guarded by its own lock).
func (c *capture) index() *derivedIndex {
	c.dmu.Lock()
	defer c.dmu.Unlock()
	if c.derived != nil && c.derivedRev == c.rev {
		return c.derived
	}
	d := &derivedIndex{by: map[int]*presence{}}
	ns := c.callNs()
	for _, n := range ns {
		seen := map[int]bool{}
		for side := range 2 {
			ents, err := c.recipeMemoized(n, side)
			if err != nil {
				continue
			}
			for _, e := range ents {
				if e.ord >= 0 && !seen[e.ord] {
					seen[e.ord] = true
					d.add(e.ord, n)
				}
			}
		}
	}
	c.derived, c.derivedRev = d, c.rev
	return d
}

func (d *derivedIndex) add(o, n int) {
	p := d.by[o]
	if p == nil {
		p = &presence{first: n}
		d.by[o] = p
	}
	p.uses++
	p.last = n
	if k := len(p.spans); k > 0 && p.spans[k-1][1] == n-1 {
		p.spans[k-1][1] = n
		return
	}
	if len(p.spans) >= spansMax { // at most LIMITS.spans: the last ends the last
		p.spans[len(p.spans)-1][1] = n
		return
	}
	p.spans = append(p.spans, [2]int{n, n})
}

// spansMax is LIMITS.spans.
const spansMax = 64

// callNs is the calls' numbers, ascending (gaps included). c.mu held.
func (c *capture) callNs() []int {
	ns := make([]int, 0, len(c.calls))
	for n := range c.calls {
		ns = append(ns, n)
	}
	sort.Ints(ns)
	return ns
}

// total is how many calls the capture numbered: kept and not.
func (c *capture) total() int {
	t := 0
	for n := range c.calls {
		t = max(t, n)
	}
	for n := range c.gaps {
		t = max(t, n)
	}
	return t
}

// writeNew writes data to tmp and renames it over path.
func writeNew(tmp, path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}
