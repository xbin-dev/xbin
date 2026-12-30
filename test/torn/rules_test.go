package main

import (
	"fmt"
	"io"
	"strings"
	"testing"
)

// The rules by which a state is judged, on recordings made by hand: what
// SQLite promises in each mode, and what files that aren't databases may
// have lost.

// commitOf is a recording of one transaction in a database that holds "old",
// as SQLite makes it with a rollback journal: the journal is written and
// synced, then the database, then the journal is ended by last.
func commitOf(set setting, last ...op) *recording {
	const db, journal = 1, 2
	ops := []op{
		{kind: opCreate, file: journal, name: "t.db-journal"},
		{kind: opWrite, file: journal, data: []byte("the old page")},
		{kind: opSync, file: journal},
		{kind: opSyncDir},
		{kind: opWrite, file: db, data: []byte("new")},
		{kind: opSync, file: db},
	}
	ops = append(ops, last...)
	return &recording{
		set:   set,
		base:  []op{{kind: opCreate, file: db, name: "t.db"}, {kind: opWrite, file: db, data: []byte("old")}},
		ops:   ops,
		plain: map[string]string{"t.db": "t.db", "t.db-journal": "t.db-journal", "t.db-wal": "t.db-wal"},
		other: &others{},
		dbs: []*database{{path: "t.db", set: set, bounds: []bound{
			{What: "nothing"},
			{What: "old", begin: -2, end: -1, sure: atOnce},
			{What: "new", begin: 4, end: len(ops), sure: set.sureness()},
		}}},
	}
}

// states makes every state of a recording, by its files in words.
func states(r *recording) map[string]*state {
	c := &cutter{r: r, roles: r.rolesOf(), mixes: 0}
	all := map[string]*state{}
	for _, s := range c.make(1 << 20) {
		var b strings.Builder
		for i := range s.files {
			fmt.Fprintf(&b, "%s=%s ", s.files[i].path, strings.ReplaceAll(string(s.files[i].bytes(nil)), "\x00", "."))
		}
		all[strings.TrimSpace(b.String())] = s
	}
	return all
}

func TestWhatACommitPromises(t *testing.T) {
	const db, journal = 1, 2
	unlink := op{kind: opUnlink, file: journal, name: "t.db-journal"}
	cut := op{kind: opSetSize, file: journal}
	zero := op{kind: opWrite, file: journal, data: []byte("\x00\x00\x00")}
	syncJ, syncD := op{kind: opSync, file: journal}, op{kind: opSyncDir}
	const hot = "t.db=new t.db-journal=the old page"
	for _, c := range []struct {
		name   string
		set    setting
		last   []op
		state  string
		lo, hi int // of 1 "old" and 2 "new"
	}{
		// the removal isn't synced: until it is on the disk the transaction may be rolled back
		{"DELETE, removal lost", setting{Journal: "DELETE", Sync: "FULL"}, []op{unlink}, hot, 1, 2},
		{"DELETE, removal there", setting{Journal: "DELETE", Sync: "FULL"}, []op{unlink}, "t.db=new", 2, 2},
		{"DELETE, before the database", setting{Journal: "DELETE", Sync: "FULL"}, []op{unlink}, "t.db=old t.db-journal=the old page", 1, 1},
		// EXTRA syncs the folder: a commit that was told as done has no journal any more
		{"EXTRA, before the folder's sync", setting{Journal: "DELETE", Sync: "EXTRA"}, []op{unlink, syncD}, hot, 1, 2},
		{"TRUNCATE FULL, truncation there", setting{Journal: "TRUNCATE", Sync: "FULL"}, []op{cut, syncJ}, "t.db=new t.db-journal=", 2, 2},
		{"TRUNCATE NORMAL, truncation lost", setting{Journal: "TRUNCATE", Sync: "NORMAL"}, []op{cut}, hot, 1, 2},
		{"TRUNCATE NORMAL, truncation there", setting{Journal: "TRUNCATE", Sync: "NORMAL"}, []op{cut}, "t.db=new t.db-journal=", 2, 2},
		{"PERSIST, before its sync", setting{Journal: "PERSIST", Sync: "FULL"}, []op{zero, syncJ}, hot, 1, 2},
	} {
		s := states(commitOf(c.set, c.last...))[c.state]
		if s == nil {
			t.Errorf("%s: no state %q", c.name, c.state)
			continue
		}
		if got := s.allow[0]; got != (span{c.lo, c.hi}) {
			t.Errorf("%s: may hold %v, want %d to %d (%s)", c.name, got, c.lo, c.hi, s.how)
		}
	}
	// after the commit was told as done there is no state left that lacks it
	for state, s := range states(commitOf(setting{Journal: "DELETE", Sync: "EXTRA"}, unlink, syncD)) {
		if s.last == 8 && state != "t.db=new" {
			t.Errorf("EXTRA: %q is still there after the folder's sync (%s)", state, s.how)
		}
	}
}

// TestLogPromises: with FULL a transaction that was told as done is there, with
// NORMAL only since the last sync of the log, or when all of it is there.
func TestLogPromises(t *testing.T) {
	const db, log = 1, 2
	r := func(set setting) *recording {
		full := set.Sync == "FULL"
		r := commitOf(set)
		r.base = append(r.base, op{kind: opCreate, file: log, name: "t.db-wal"})
		r.ops = nil
		r.dbs[0].bounds = r.dbs[0].bounds[:2]
		for i := range 3 {
			begin := len(r.ops)
			r.ops = append(r.ops, op{kind: opWrite, file: log, off: int64(i) * pageSize, data: []byte(strings.Repeat(string(rune('a'+i)), pageSize))})
			if full {
				r.ops = append(r.ops, op{kind: opSync, file: log})
			}
			r.dbs[0].bounds = append(r.dbs[0].bounds, bound{What: fmt.Sprint("commit ", i), begin: begin, end: len(r.ops), sure: set.sureness()})
			if !full && i == 0 { // a checkpoint begins
				r.ops = append(r.ops, op{kind: opSync, file: log})
			}
		}
		return r
	}
	pageOf := func(s *state) (got string) {
		for i := range s.files {
			if s.files[i].path == "t.db-wal" {
				for _, p := range s.files[i].pages {
					if p == nil {
						got += "."
					} else {
						got += string(p.data[0])
					}
				}
			}
		}
		return got
	}
	for _, c := range []struct {
		sync, log string
		lo, hi    int
	}{
		{"FULL", "", 1, 2}, {"FULL", "a", 2, 2}, {"FULL", "ab", 3, 3}, {"FULL", "abc", 4, 4}, {"FULL", "a.", 2, 3},
		{"NORMAL", "", 1, 1}, {"NORMAL", "a", 2, 3}, {"NORMAL", "ab", 3, 4}, {"NORMAL", "a.c", 2, 4}, {"NORMAL", "abc", 4, 4},
	} {
		found := false
		cut := &cutter{r: r(setting{Journal: "WAL", Sync: c.sync})}
		cut.roles = cut.r.rolesOf()
		for _, s := range cut.make(1 << 20) {
			if pageOf(s) != c.log || s.half {
				continue
			}
			found = true
			if got := s.allow[0]; got.Lo < c.lo || got.Hi > c.hi {
				t.Errorf("%s, log %q: may hold %v, want within %d to %d (%s)", c.sync, c.log, got, c.lo, c.hi, s.how)
			}
		}
		if !found {
			t.Errorf("%s: no state with the log %q", c.sync, c.log)
		}
	}
}

// TestShaky: only the modes in which SQLite itself isn't safe are excused.
func TestShaky(t *testing.T) {
	for _, s := range everySetting() {
		if want := s.Journal != "WAL" && s.Sync == "NORMAL"; s.shaky() != want {
			t.Errorf("%v: shaky %v", s, s.shaky())
		}
	}
}

func TestOtherFiles(t *testing.T) {
	block := func(c string) []byte { return []byte(strings.Repeat(c, plainBlock)) }
	join := func(bs ...[]byte) (all []byte) {
		for _, b := range bs {
			all = append(all, b...)
		}
		return all
	}
	three := join(block("a"), block("b"), block("c"))
	// synced at call 10; block 1 changed at 20 to 21; cut to 5,000 bytes at 30 to 31
	f := &plainFile{Acts: []act{
		{Begin: 0, End: 0},
		{Begin: 0, End: 10, Content: three, Touched: [2]int{0, 2}, Sync: true},
		{Begin: 20, End: 21, Content: join(block("a"), block("B"), block("c")), Touched: [2]int{1, 1}},
		{Begin: 30, End: 31, Content: join(block("a"), block("B"))[:5000], Touched: [2]int{1, 3}},
	}}
	o := &others{Names: map[string][]naming{"f": {{Begin: 0, End: 0, File: f}}}}
	read := func(bs ...string) *reply {
		rp := &reply{}
		for _, b := range bs {
			switch {
			case b == "EIO":
				rp.Blocks = append(rp.Blocks, block_("", "input/output error"))
				rp.Size += plainBlock
			default:
				rp.Blocks = append(rp.Blocks, block_(b, ""))
				rp.Size += int64(len(b))
			}
		}
		return rp
	}
	a, b, B, c := string(block("a")), string(block("b")), string(block("B")), string(block("c"))
	for _, x := range []struct {
		name string
		at   int
		rp   *reply
		gone bool
		ok   bool
	}{
		{"as synced", 15, read(a, b, c), false, true},
		{"a block nobody wrote is unreadable", 15, read(a, "EIO", c), false, false},
		{"gone", 15, nil, true, false},
		{"the change is there", 25, read(a, B, c), false, true},
		{"the change isn't", 25, read(a, b, c), false, true},
		{"the changed block is unreadable", 25, read(a, "EIO", c), false, true},
		{"its neighbour is", 25, read("EIO", b, c), false, false},
		{"something else", 25, read(a, c, c), false, false},
		{"zeros where something was", 25, read(a, strings.Repeat("\x00", plainBlock), c), false, false},
		{"cut", 35, read(a, B[:5000-plainBlock]), false, true},
		{"cut, the block it falls into is lost", 35, read(a), false, true},
		{"cut, more is lost", 35, read(), false, false},
		{"not cut yet", 35, read(a, B, c), false, true},
	} {
		rp := x.rp
		if rp == nil {
			rp = &reply{Err: "no such file or directory"}
		}
		if why := o.judge("f", rp, x.gone, x.at, x.at, false); (why == "") != x.ok {
			t.Errorf("%s: %q", x.name, why)
		}
	}
	torn := read(a, b[:sector]+B[sector:], c)
	if o.judge("f", torn, false, 25, 25, false) == "" || o.judge("f", torn, false, 25, 25, true) != "" {
		t.Error("a block that is part old and part new: right only without encryption")
	}
}

func block_(data, err string) block { return block{Data: []byte(data), Err: err} }

// TestShare: each class gets its part, and nothing is given away.
func TestShare(t *testing.T) {
	a, b, c := class{kind: "a"}, class{kind: "b"}, class{kind: "c"}
	q := share(map[class]int{a: 3, b: 1000, c: 40}, 120)
	if q[a] != 3 || q[c] != 40 || q[b] != 77 {
		t.Errorf("%v", q)
	}
	if q = share(map[class]int{a: 3, b: 10}, 1000); q[a] != 3 || q[b] != 10 {
		t.Errorf("%v", q)
	}
}

// TestEveryKindOfCut: none of the ways in which the power may go gets lost. The
// recording is what gocryptfs does to a file: it reserves the space before each
// write.
func TestEveryKindOfCut(t *testing.T) {
	const db, other = 1, 2
	block := func(c string) []byte { return []byte(strings.Repeat(c, cipherBlock)) }
	write := func(file int, off int64, data []byte) []op {
		return []op{{kind: opAlloc, file: file, off: off, size: int64(len(data))}, {kind: opWrite, file: file, off: off, data: data}}
	}
	ops := []op{{kind: opCreate, file: db, name: "D"}, {kind: opCreate, file: other, name: "O"}}
	ops = append(ops, write(db, headerSize, block("a"))...)
	ops = append(ops, op{kind: opSync, file: db})
	for _, c := range []string{"b", "c"} {
		ops = append(ops, write(db, headerSize, block(c))...)
		ops = append(ops, write(db, headerSize+cipherBlock, block(c))...)
	}
	ops = append(ops, write(other, 0, block("o"))...)
	ops = append(ops, op{kind: opRename, file: other, name: "O", dir2: 0, name2: "P"})
	ops = append(ops, write(db, headerSize, block("d"))...) // may be there without the new name
	r := &recording{ops: ops, plain: map[string]string{"D": "t.db", "O": "o", "P": "p"}, dbs: []*database{{path: "t.db", bounds: []bound{{}}}}}
	c := &cutter{r: r, roles: r.rolesOf(), mixes: 3}
	got := map[string]int{}
	halves := map[int]bool{}
	for _, s := range c.make(1 << 20) {
		got[s.kind]++
		if s.half {
			halves[s.first] = true
		}
	}
	for _, k := range cutKinds {
		if got[k.kind] == 0 {
			t.Errorf("no state of the kind %q (%s)", k.kind, k.text)
		}
		delete(got, k.kind)
	}
	if len(got) > 0 {
		t.Errorf("the report doesn't know the kinds %v", got)
	}
	for i, o := range ops {
		if o.kind == opWrite && !halves[i] {
			t.Errorf("no kill in the middle of the write that is call %d", i)
		}
	}
}

// TestSyncsOfAStep: with two counts that are as common as each other the first
// is shown, each time, and what is promised is asked of all together.
func TestSyncsOfAStep(t *testing.T) {
	step := func(what string, n int) stepSyncs { return stepSyncs{what, map[string]int{"log": n}} }
	k := kindsOf([]stepSyncs{step("open", 4), step("small commit", 1), step("open", 0), step("small commit", 2), step("small commit", 2)})
	if len(k) != 2 || k[0].what != "open" || k[0].usual["log"] != 4 || k[0].sum != 4 || k[1].usual["log"] != 2 || k[1].times != 3 || k[1].sum != 5 {
		t.Errorf("%+v %+v", *k[0], *k[1])
	}
	r := &result{task: task{workloads[0], walFull}, steps: []stepSyncs{step("small commit", 1), step("small commit", 2)}}
	for old, want := range map[int]int{1: 0, 0: 1} { // one more for each commit into a log is promised
		before := map[string][]stepSyncs{r.String(): {step("small commit", 0), step("small commit", old)}}
		if got := bySyncs(io.Discard, []*result{r}, before); got != want {
			t.Errorf("%d and %d before: %d kinds of steps have too many, want %d", 0, old, got, want)
		}
	}
}
