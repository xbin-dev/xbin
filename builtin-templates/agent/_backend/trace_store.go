// trace_store.go — where the trace of our engine's model calls is kept
// (D354): additive tables in the run's own database, which an older binary
// ignores.
//
//   - trace_chunk: a part's bytes as sent, content-addressed per trajectory
//     (its root run): the SHA-256 of the bytes, their length, what they are
//     (enc, kind, source), deflated when 1 KiB or more. One row however
//     many calls carry it: a system prompt, a tool's definition, a message.
//   - trace_req: one row per call (one request body): its run, number n in
//     the trajectory, purpose, wire, model, parameters, the recipe (the
//     ordered entries — a chunk or literal bytes — whose concatenation is the
//     body; it shares its first entries with its run's previous call), the
//     body's hash and length, its attempts, timings, usage with cached
//     tokens, the response id, and what came back.
//
// Writing never costs a call: the hot path builds the recipe it needed for
// the body anyway (trace_recipe.go) and queues it; one goroutine per
// database hashes, deflates and writes, in transactions of its own, off the
// call's path. A full queue drops the capture (logged once), never the
// call. Captures live and die with their run (deleteOneRun), and a
// trajectory over its cap (traceCapBytes) loses its oldest calls' unique
// chunks: those calls read back as reconstructed.
package main

import (
	"bytes"
	"compress/flate"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

// Bounds of the store. Vars so tests can shrink them.
var (
	// traceCapBytes is a trajectory's stored chunk bytes before its oldest
	// calls' unique chunks go (256 MiB: my default, the owner's to confirm).
	traceCapBytes int64 = 256 << 20
	// traceQueueBytes bounds bodies waiting to be written: past it a call's
	// capture is dropped (logged once) and the call goes on.
	traceQueueBytes int64 = 64 << 20
	// traceDeflateMin: chunks this long or longer are kept deflated.
	traceDeflateMin = 1 << 10
	// traceFullEvery: a recipe is written whole after this many in a row
	// that begin with their run's previous one (bounds a read's chain).
	traceFullEvery = 64
)

const traceSchema = `
CREATE TABLE IF NOT EXISTS trace_chunk (
	id INTEGER PRIMARY KEY,
	root_id INTEGER NOT NULL,
	sha256 BLOB NOT NULL,
	len INTEGER NOT NULL,
	units INTEGER NOT NULL DEFAULT 0,
	enc TEXT NOT NULL,
	z INTEGER NOT NULL DEFAULT 0,
	bytes BLOB,
	kind TEXT NOT NULL,
	src TEXT NOT NULL DEFAULT '',
	first_n INTEGER NOT NULL DEFAULT 0,
	last_n INTEGER NOT NULL DEFAULT 0,
	UNIQUE(root_id, sha256)
);
CREATE TABLE IF NOT EXISTS trace_req (
	id INTEGER PRIMARY KEY,
	root_id INTEGER NOT NULL,
	n INTEGER NOT NULL,
	run_id INTEGER NOT NULL,
	key TEXT NOT NULL DEFAULT '',
	purpose TEXT NOT NULL DEFAULT '',
	retry_of INTEGER NOT NULL DEFAULT 0,
	wire TEXT NOT NULL DEFAULT '',
	path TEXT NOT NULL DEFAULT '',
	model TEXT NOT NULL DEFAULT '',
	served TEXT NOT NULL DEFAULT '',
	via TEXT NOT NULL DEFAULT '',
	effort TEXT NOT NULL DEFAULT '',
	params TEXT NOT NULL DEFAULT '{}',
	recipe BLOB,
	entries INTEGER NOT NULL DEFAULT 0,
	parts INTEGER NOT NULL DEFAULT 0,
	groups BLOB,
	body_sha256 BLOB,
	body_len INTEGER NOT NULL DEFAULT 0,
	started_ms INTEGER NOT NULL DEFAULT 0,
	first_byte_ms INTEGER NOT NULL DEFAULT 0,
	ended_ms INTEGER NOT NULL DEFAULT 0,
	status TEXT NOT NULL DEFAULT 'running',
	error TEXT NOT NULL DEFAULT '',
	held_ms INTEGER NOT NULL DEFAULT 0,
	held_tries INTEGER NOT NULL DEFAULT 0,
	usage TEXT NOT NULL DEFAULT '',
	response_id TEXT NOT NULL DEFAULT '',
	finish TEXT NOT NULL DEFAULT '',
	resp TEXT NOT NULL DEFAULT '',
	resp_part BLOB,
	resp_reason BLOB,
	attempts TEXT NOT NULL DEFAULT '',
	evicted INTEGER NOT NULL DEFAULT 0,
	upd INTEGER NOT NULL DEFAULT 0,
	UNIQUE(root_id, n)
);
CREATE INDEX IF NOT EXISTS idx_trace_req_run ON trace_req(run_id);
CREATE INDEX IF NOT EXISTS idx_trace_req_key ON trace_req(key);
CREATE INDEX IF NOT EXISTS idx_trace_chunk_last ON trace_chunk(root_id, last_n);
`

// addTraceSchema adds the trace's tables (migrate).
func (d *DB) addTraceSchema() error {
	_, err := d.q.Exec(traceSchema)
	return err
}

// hasTraceTables: the database has the trace's tables (a database opened
// read-only from before capture has not).
func (d *DB) hasTraceTables() bool {
	var n int
	_ = d.q.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='trace_req'`).Scan(&n)
	return n > 0
}

// --- the writer ---------------------------------------------------------------

// traceStore is one database's capture: its queue and its writer.
type traceStore struct {
	db *DB

	mu      sync.Mutex
	q       []traceOp
	qBytes  int64
	writing bool
	idle    *sync.Cond
	queued  int64 // ops queued so far (writtenUpTo)
	written int64 // of them, written (or given up on)
	waiting int   // live reads waiting in writtenUpTo (tests)

	// the writer's own state (its goroutine only)
	known  map[int64]map[[32]byte]int64 // root → chunk hash → id
	nKnown int
	nextN  map[int64]int64     // root → the next call's n
	prev   map[int64]*prevCall // run → its latest call's recipe
	stored map[int64]int64     // root → chunk bytes stored (for the cap)
	roots  map[int64]int64     // run → its root
	upd    int64               // trace_req.upd's latest (0: to be read)
}

// prevCall is what the next call of a run is written against: its whole
// recipe, and where each chunk first is in it.
type prevCall struct {
	reqID int64
	keys  []entKey
	depth int
	at    map[int64]int
}

// entKey is a recipe entry as stored: a chunk's id, or literal bytes.
type entKey struct {
	chunk int64
	lit   string
}

var traceStores sync.Map // *sql.DB → *traceStore

// traceStoreIf is d's capture when this process has one (nil when not).
func traceStoreIf(d *DB) *traceStore {
	if d == nil || d.sql == nil {
		return nil
	}
	if s, ok := traceStores.Load(d.sql); ok {
		return s.(*traceStore)
	}
	return nil
}

// traceStoreOf is the capture of d's database (one per database, however
// many engines drive it).
func traceStoreOf(d *DB) *traceStore {
	if d == nil || d.sql == nil {
		return nil
	}
	if s, ok := traceStores.Load(d.sql); ok {
		return s.(*traceStore)
	}
	s := &traceStore{db: &DB{sql: d.sql, q: d.sql, features: d.features}}
	s.idle = sync.NewCond(&s.mu)
	got, _ := traceStores.LoadOrStore(d.sql, s)
	return got.(*traceStore)
}

// forgetTraceStore drops d's store (its database closes): what is queued is
// written first, for at most wait.
func forgetTraceStore(d *DB, wait time.Duration) {
	if d == nil || d.sql == nil {
		return
	}
	if s, ok := traceStores.Load(d.sql); ok {
		s.(*traceStore).flush(wait)
		traceStores.Delete(d.sql)
	}
}

// traceOp is one write the writer applies.
type traceOp struct {
	begin *traceCall // the call's recipe and its row
	end   *traceCall // its end: attempts, usage, what came back
	size  int64
}

var traceLogged sync.Map

// traceLogOnce logs a capture failure once per kind: capture never costs a
// call, and its failures never flood the log.
func traceLogOnce(kind string, err error) {
	if _, dup := traceLogged.LoadOrStore(kind, true); !dup {
		logf("trace capture: %s: %v (the model calls go on; their trace may have gaps)", kind, err)
	}
}

// enqueue queues op; false when the queue is full (the op is dropped).
func (s *traceStore) enqueue(op traceOp) bool {
	s.mu.Lock()
	if op.size > 0 && s.qBytes+op.size > traceQueueBytes {
		s.mu.Unlock()
		traceLogOnce("queue full", fmt.Errorf("%d bytes of bodies wait to be written", s.qBytes))
		return false
	}
	s.q = append(s.q, op)
	s.qBytes += op.size
	s.queued++
	start := !s.writing
	s.writing = true
	s.mu.Unlock()
	if start {
		go s.run()
	}
	return true
}

// run writes until the queue is empty, then exits (started again by the
// next enqueue): a database nothing calls a model on costs no goroutine.
func (s *traceStore) run() {
	for {
		s.mu.Lock()
		q := s.q
		s.q = nil
		if len(q) == 0 {
			s.writing = false
			s.idle.Broadcast()
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
		s.apply(q)
		var n int64
		for _, op := range q {
			n += op.size
		}
		s.mu.Lock()
		s.qBytes -= n
		s.written += int64(len(q))
		s.idle.Broadcast()
		s.mu.Unlock()
	}
}

// traceCatchUp bounds how long a live read waits for the writer.
const traceCatchUp = 10 * time.Second

// writtenUpTo waits until every op queued before it was called is written
// (or ctx ends, or traceCatchUp passes): a live read then holds every call
// whose body has gone to the model — a call's begin is queued before its
// body is sent, and the writer runs beside the turn, so a read right after
// a turn found its last call missing from a head that says "exact".
func (s *traceStore) writtenUpTo(ctx context.Context) {
	s.mu.Lock()
	target := s.queued
	if s.written >= target {
		s.mu.Unlock()
		return
	}
	s.waiting++
	s.mu.Unlock()
	done := make(chan struct{})
	go func() {
		s.mu.Lock()
		for s.written < target {
			s.idle.Wait()
		}
		s.waiting--
		s.mu.Unlock()
		close(done)
	}()
	t := time.NewTimer(traceCatchUp)
	defer t.Stop()
	select {
	case <-done:
	case <-ctx.Done():
	case <-t.C:
	}
}

// flush waits until everything queued is written, at most wait.
func (s *traceStore) flush(wait time.Duration) {
	done := make(chan struct{})
	go func() {
		s.mu.Lock()
		for s.writing || len(s.q) > 0 {
			s.idle.Wait()
		}
		s.mu.Unlock()
		close(done)
	}()
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-done:
	case <-t.C:
	}
}

// apply writes a batch; a failure resets the writer's caches (they may
// name rows that were rolled back) and is logged once.
func (s *traceStore) apply(ops []traceOp) {
	defer func() {
		if p := recover(); p != nil {
			s.reset()
			traceLogOnce("writer panic", fmt.Errorf("%v", p))
		}
	}()
	if s.known == nil {
		s.reset()
	}
	// the work off the transaction first (hashing, deflating), then one
	// transaction for the batch; when it fails, each op on its own, so one
	// bad write loses only itself
	writes := make([]func(t *DB) error, 0, len(ops))
	for _, op := range ops {
		switch {
		case op.begin != nil:
			writes = append(writes, s.prepBegin(op.begin))
		case op.end != nil:
			writes = append(writes, s.prepEnd(op.end))
		}
	}
	err := s.db.Tx(func(t *DB) error {
		for _, w := range writes {
			if err := w(t); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		return
	}
	s.reset()
	traceLogOnce("write", err)
	if len(writes) == 1 {
		return
	}
	for _, w := range writes {
		if s.db.Tx(w) != nil {
			s.reset()
		}
	}
}

func (s *traceStore) reset() {
	s.known, s.nKnown = map[int64]map[[32]byte]int64{}, 0
	s.nextN, s.prev, s.stored, s.roots = map[int64]int64{}, map[int64]*prevCall{}, map[int64]int64{}, map[int64]int64{}
	s.upd = 0
}

// nextUpd is the next trace_req.upd: rows' change order, which a head's rev
// counts (one scan of the column per process, then counted here).
func (s *traceStore) nextUpd(t *DB) int64 {
	if s.upd == 0 {
		_ = t.q.QueryRow(`SELECT COALESCE(MAX(upd),0) FROM trace_req`).Scan(&s.upd)
	}
	s.upd++
	return s.upd
}

// rootOfRun is run's trajectory: its root run.
func (s *traceStore) rootOfRun(t *DB, run int64) (int64, error) {
	if r, ok := s.roots[run]; ok {
		return r, nil
	}
	var root int64
	if err := t.q.QueryRow(`SELECT root_id FROM runs WHERE id=?`, run).Scan(&root); err != nil {
		return 0, err
	}
	if root == 0 {
		root = run
	}
	s.roots[run] = root
	return root, nil
}

// paramsOf is a body's parameters but its messages, input, instructions
// and tools (the protocol's Call.params).
func paramsOf(body []byte) map[string]json.RawMessage {
	var all map[string]json.RawMessage
	if json.Unmarshal(body, &all) != nil {
		return map[string]json.RawMessage{}
	}
	for _, k := range []string{"model", "messages", "input", "instructions", "tools"} {
		delete(all, k)
	}
	return all
}

// prepared is a chunk ready to be written: hashed, measured, deflated.
type prepared struct {
	h     [32]byte
	raw   []byte
	units int
	z     bool
	data  []byte
	info  *tracePartInfo
}

func prepare(raw []byte, info *tracePartInfo) prepared {
	p := prepared{h: sha256.Sum256(raw), raw: raw, info: info}
	return p
}

// finish measures and deflates a chunk that is new to the store.
func (p *prepared) finish() {
	p.units = partUnits(p.raw, p.info.enc)
	p.data = p.raw
	if len(p.raw) >= traceDeflateMin {
		if z := deflate(p.raw); len(z) < len(p.raw) {
			p.z, p.data = true, z
		}
	}
}

// partUnits is a part's text length in UTF-16 units (0 for an image).
func partUnits(raw []byte, enc string) int {
	switch enc {
	case "b64":
		return 0
	case "str":
		var s string
		if json.Unmarshal(append(append([]byte{'"'}, raw...), '"'), &s) == nil {
			return utf16Len(s)
		}
	}
	return utf16Len(string(raw))
}

func deflate(b []byte) []byte {
	var buf bytes.Buffer
	w, _ := flate.NewWriter(&buf, flate.BestSpeed)
	_, _ = w.Write(b)
	_ = w.Close()
	return buf.Bytes()
}

func inflate(b []byte) ([]byte, error) {
	return io.ReadAll(flate.NewReader(bytes.NewReader(b)))
}

// chunkID is the id of the chunk with hash h in root, written now when new.
func (s *traceStore) chunkID(t *DB, root, n int64, p *prepared) (int64, error) {
	m := s.known[root]
	if m == nil {
		m = map[[32]byte]int64{}
		s.known[root] = m
	}
	if id, ok := m[p.h]; ok {
		return id, nil
	}
	var id int64
	err := t.q.QueryRow(`SELECT id FROM trace_chunk WHERE root_id=? AND sha256=?`, root, p.h[:]).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		p.finish()
		src, _ := json.Marshal(p.info.src)
		z := 0
		if p.z {
			z = 1
		}
		err = t.q.QueryRow(`INSERT INTO trace_chunk (root_id, sha256, len, units, enc, z, bytes, kind, src, first_n, last_n)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
			root, p.h[:], len(p.raw), p.units, p.info.enc, z, p.data, p.info.kind, string(src), n, n).Scan(&id)
		if err == nil {
			s.stored[root] += int64(len(p.data))
		}
	}
	if err != nil {
		return 0, err
	}
	if s.nKnown > 200_000 { // bounded: forget, and ask the database again
		s.known, s.nKnown = map[int64]map[[32]byte]int64{root: {}}, 0
		m = s.known[root]
	}
	m[p.h] = id
	s.nKnown++
	return id, nil
}

// prepBegin hashes a call's parts, and is the write of its chunks and row.
func (s *traceStore) prepBegin(c *traceCall) func(t *DB) error {
	tb := c.body
	// hash and measure off the transaction
	type ent struct {
		p   *prepared
		lit []byte
	}
	ents := make([]ent, len(tb.ents))
	groups := make([]int, len(traceGroups))
	parts := 0
	for i, e := range tb.ents {
		raw := tb.b[e.off : e.off+e.n]
		if !e.isPart {
			ents[i] = ent{lit: raw}
			continue
		}
		p := prepare(raw, &tb.ents[i].info)
		ents[i] = ent{p: &p}
		groups[groupIndex(partGroup(e.info.kind))] += e.n
		parts++
	}
	bodySum := sha256.Sum256(tb.b)
	var groupsBlob []byte
	for _, g := range groups {
		groupsBlob = binary.AppendUvarint(groupsBlob, uint64(g))
	}
	params, _ := json.Marshal(paramsOf(tb.b))
	return func(t *DB) error {
		c.reqID = 0 // set again once written (a batch rolled back and written again may number it anew)
		root, err := s.rootOfRun(t, c.run)
		if err != nil {
			return err
		}
		c.root = root
		n, err := s.nextCall(t, c.root)
		if err != nil {
			return err
		}
		keys := make([]entKey, len(ents))
		var ids []any
		for i, e := range ents {
			if e.p == nil {
				keys[i] = entKey{lit: string(e.lit)}
				continue
			}
			id, err := s.chunkID(t, c.root, n, e.p)
			if err != nil {
				return err
			}
			keys[i] = entKey{chunk: id}
			ids = append(ids, id)
		}
		if err := touchChunks(t, n, ids); err != nil {
			return err
		}
		retryOf := int64(0)
		if c.retryOf != nil {
			retryOf = c.retryOf.n
		}
		blob, depth := s.encodeRecipe(c.run, keys)
		var id int64
		err = t.q.QueryRow(`INSERT INTO trace_req (root_id, n, run_id, key, purpose, retry_of, wire, path, model, via, effort, params,
				recipe, entries, parts, groups, body_sha256, body_len, started_ms, status, upd)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'running', ?)
			RETURNING id`,
			c.root, n, c.run, c.key, c.purpose, retryOf, c.wire, c.path, c.model, c.via, c.effort, string(params),
			blob, len(keys), parts, groupsBlob, bodySum[:], len(tb.b), c.started.UnixMilli(), s.nextUpd(t)).Scan(&id)
		if err != nil {
			return err
		}
		c.reqID, c.n = id, n
		s.nextN[c.root] = n + 1
		s.prev[c.run] = newPrevCall(id, keys, depth)
		t.AfterCommit(func() { s.enforceCap(c.root) })
		return nil
	}
}

// touchChunks marks the chunks a call n carries as last used by it.
func touchChunks(t *DB, n int64, ids []any) error {
	for len(ids) > 0 {
		k := min(len(ids), 400)
		q := `UPDATE trace_chunk SET last_n=? WHERE last_n<? AND id IN (?` + strings.Repeat(",?", k-1) + `)`
		args := append([]any{n, n}, ids[:k]...)
		if _, err := t.q.Exec(q, args...); err != nil {
			return err
		}
		ids = ids[k:]
	}
	return nil
}

// nextCall is the next call's n in root.
func (s *traceStore) nextCall(t *DB, root int64) (int64, error) {
	if n, ok := s.nextN[root]; ok {
		return n, nil
	}
	var n int64
	if err := t.q.QueryRow(`SELECT COALESCE(MAX(n),0)+1 FROM trace_req WHERE root_id=?`, root).Scan(&n); err != nil {
		return 0, err
	}
	if n == 1 {
		// the trajectory's first captured call: the calls before capture (its
		// llm_call steps, none naming a trace) keep 1…k (trace_reads.go)
		var k int64
		_ = t.q.QueryRow(`SELECT count(*) FROM steps s JOIN runs r ON r.id=s.run_id
			WHERE (r.id=?1 OR r.root_id=?1) AND s.kind='llm_call' AND json_extract(s.detail, '$.trace') IS NULL`, root).Scan(&k)
		n += k
	}
	return n, nil
}

// The recipe's stored form: a version byte (1 plain, 2 deflated), then
// uvarints: the base request (0 none) — its run's previous call, whose
// whole recipe this one is written against — the number of ops, and each
// op: a chunk id as id<<2, literal bytes as len<<2|1 followed by them, or
// base's entries [start, start+count) as start<<2|2 followed by count. A
// conversation that grows by appending is one copy and its new entries; a
// window that slides (a compaction) is two copies.
const (
	recipePlain    = 1
	recipeDeflated = 2
)

// encodeRecipe is keys' stored form, against its run's previous call; and
// the chain depth it makes (a recipe is written whole every traceFullEvery).
func (s *traceStore) encodeRecipe(run int64, keys []entKey) ([]byte, int) {
	p := s.prev[run]
	var base int64
	depth := 0
	if p != nil && p.depth < traceFullEvery {
		base, depth = p.reqID, p.depth+1
	}
	var ops []byte
	nops := 0
	emit := func(e entKey) {
		nops++
		if e.lit == "" {
			ops = binary.AppendUvarint(ops, uint64(e.chunk)<<2)
			return
		}
		ops = binary.AppendUvarint(ops, uint64(len(e.lit))<<2|1)
		ops = append(ops, e.lit...)
	}
	if base == 0 {
		for _, e := range keys {
			emit(e)
		}
	} else {
		prev := p.keys
		next := -1 // where the last copy ended in prev
		for i := 0; i < len(keys); {
			j := -1
			if next >= 0 && next < len(prev) && prev[next] == keys[i] {
				j = next
			} else if keys[i].lit == "" {
				if at, ok := p.at[keys[i].chunk]; ok {
					j = at
				}
			}
			l := 0
			for j >= 0 && i+l < len(keys) && j+l < len(prev) && keys[i+l] == prev[j+l] {
				l++
			}
			if l < 2 {
				emit(keys[i])
				i++
				continue
			}
			nops++
			ops = binary.AppendUvarint(ops, uint64(j)<<2|2)
			ops = binary.AppendUvarint(ops, uint64(l))
			i, next = i+l, j+l
		}
	}
	b := binary.AppendUvarint(nil, uint64(base))
	b = binary.AppendUvarint(b, uint64(nops))
	b = append(b, ops...)
	if len(b) >= 256 {
		if z := deflate(b); len(z) < len(b) {
			return append([]byte{recipeDeflated}, z...), depth
		}
	}
	return append([]byte{recipePlain}, b...), depth
}

// newPrevCall is what the next call of a run is written against.
func newPrevCall(reqID int64, keys []entKey, depth int) *prevCall {
	p := &prevCall{reqID: reqID, keys: keys, depth: depth, at: map[int64]int{}}
	for i, k := range keys {
		if _, seen := p.at[k.chunk]; k.lit == "" && !seen {
			p.at[k.chunk] = i
		}
	}
	return p
}

// recipeOp is one op of a stored recipe: an entry, or a copy of the base's.
type recipeOp struct {
	ent          entKey
	copy         bool
	start, count int
}

// decodeRecipe reads a stored recipe: its base and its ops.
func decodeRecipe(blob []byte) (base int64, ops []recipeOp, err error) {
	if len(blob) == 0 {
		return 0, nil, errors.New("no recipe")
	}
	b := blob[1:]
	switch blob[0] {
	case recipePlain:
	case recipeDeflated:
		if b, err = inflate(b); err != nil {
			return 0, nil, err
		}
	default:
		return 0, nil, fmt.Errorf("recipe version %d", blob[0])
	}
	r := bytes.NewReader(b)
	u := func() uint64 {
		v, e := binary.ReadUvarint(r)
		if e != nil && err == nil {
			err = e
		}
		return v
	}
	base = int64(u())
	n := u()
	if err != nil || n > uint64(len(b)) {
		return 0, nil, fmt.Errorf("bad recipe: %v", err)
	}
	ops = make([]recipeOp, 0, n)
	for i := uint64(0); i < n && err == nil; i++ {
		v := u()
		switch v & 3 {
		case 0:
			ops = append(ops, recipeOp{ent: entKey{chunk: int64(v >> 2)}})
		case 1:
			l := int(v >> 2)
			if l > r.Len() {
				return 0, nil, errors.New("bad recipe: a literal past its end")
			}
			lit := make([]byte, l)
			_, _ = r.Read(lit)
			ops = append(ops, recipeOp{ent: entKey{lit: string(lit)}})
		case 2:
			ops = append(ops, recipeOp{copy: true, start: int(v >> 2), count: int(u())})
		default:
			return 0, nil, errors.New("bad recipe: an unknown op")
		}
	}
	return base, ops, err
}

// prepEnd is the write of how a call ended and the parts of what came back.
func (s *traceStore) prepEnd(c *traceCall) func(t *DB) error {
	var answer, reasoning *prepared
	if c.reply.text != "" {
		p := prepare(jsonInner(c.reply.text), &tracePartInfo{kind: "msg.assistant", enc: "str", src: &traceProv{Kind: "unknown"}})
		answer = &p
	}
	if c.reply.reasoning != "" {
		p := prepare(jsonInner(c.reply.reasoning), &tracePartInfo{kind: "reasoning.text", enc: "str", src: &traceProv{Kind: "unknown"}})
		reasoning = &p
	}
	attempts := ""
	if a := c.attempts; len(a) != 1 || a[0].Status != 200 || a[0].RetryAfter != nil || a[0].HeldMs != 0 || a[0].Error != "" {
		b, _ := json.Marshal(c.attempts) // one clean attempt is the call's own timing: not written (traceAttemptsOf)
		attempts = string(b)
	}
	usage := ""
	if c.reply.usage != nil {
		b, _ := json.Marshal(c.reply.usage)
		usage = string(b)
	}
	return func(t *DB) error {
		if c.reqID == 0 {
			return nil // its begin was not written
		}
		var part, reason []byte
		for _, x := range []struct {
			p  *prepared
			to *[]byte
		}{{answer, &part}, {reasoning, &reason}} {
			if x.p == nil {
				continue
			}
			if _, err := s.chunkID(t, c.root, c.n, x.p); err != nil {
				return err
			}
			*x.to = x.p.h[:]
		}
		calls := ""
		if len(c.reply.toolCalls) > 0 {
			b, _ := json.Marshal(c.reply.toolCalls)
			calls = string(b)
		}
		_, err := t.q.Exec(`UPDATE trace_req SET ended_ms=?, first_byte_ms=?, status=?, error=?, held_ms=?, held_tries=?, usage=?,
				response_id=?, finish=?, served=?, effort=CASE WHEN ?<>'' THEN ? ELSE effort END, resp=?, resp_part=?, resp_reason=?,
				attempts=?, upd=? WHERE id=?`,
			c.ended.UnixMilli(), c.firstByte, c.status, clipErr(c.err), c.reply.heldMs, c.reply.heldTries, usage,
			c.reply.responseID, c.reply.finish, c.reply.served, c.reply.effort, c.reply.effort, calls, part, reason, attempts, s.nextUpd(t), c.reqID)
		return err
	}
}

// traceGroups are the context stack's columns (the protocol's PartGroup),
// in the order trace_req.groups holds their bytes.
var traceGroups = []string{"sys", "instr", "tools", "user", "asst", "result", "stub", "summary", "media", "other"}

func groupIndex(g string) int {
	for i, x := range traceGroups {
		if x == g {
			return i
		}
	}
	return len(traceGroups) - 1
}

// clipErr bounds an error's text (8 KiB, the protocol's).
func clipErr(s string) string {
	if len(s) <= 8<<10 {
		return s
	}
	s = s[:8<<10]
	for !utf8.ValidString(s) && len(s) > 0 {
		s = s[:len(s)-1]
	}
	return s
}

// enforceCap drops the unique chunks of root's oldest calls while its
// stored bytes pass traceCapBytes; those calls are marked evicted (read
// back as reconstructed, drift cap.evicted).
func (s *traceStore) enforceCap(root int64) {
	if s.stored[root] == 0 {
		var n sql.NullInt64
		_ = s.db.q.QueryRow(`SELECT SUM(length(bytes)) FROM trace_chunk WHERE root_id=?`, root).Scan(&n)
		s.stored[root] = n.Int64
	}
	over := s.stored[root] - traceCapBytes
	if over <= 0 {
		return
	}
	over += traceCapBytes / 10 // room for the next calls, so the cut is not made on every one
	rows, err := s.db.q.Query(`SELECT last_n, SUM(length(bytes)) FROM trace_chunk WHERE root_id=? AND bytes IS NOT NULL GROUP BY last_n ORDER BY last_n`, root)
	if err != nil {
		traceLogOnce("cap", err)
		return
	}
	var cut, freed int64
	for rows.Next() {
		var n, b int64
		if rows.Scan(&n, &b) == nil {
			cut, freed = n, freed+b
			if freed >= over {
				break
			}
		}
	}
	rows.Close()
	last := s.nextN[root] - 1
	if cut >= last { // never the newest call's
		cut = last - 1
	}
	if cut <= 0 {
		return
	}
	err = s.db.Tx(func(t *DB) error {
		if _, err := t.q.Exec(`UPDATE trace_chunk SET bytes=NULL WHERE root_id=? AND last_n<=? AND bytes IS NOT NULL`, root, cut); err != nil {
			return err
		}
		_, err := t.q.Exec(`UPDATE trace_req SET evicted=1, upd=? WHERE root_id=? AND n<=? AND evicted=0`, s.nextUpd(t), root, cut)
		return err
	})
	if err != nil {
		traceLogOnce("cap", err)
		return
	}
	var n sql.NullInt64
	_ = s.db.q.QueryRow(`SELECT SUM(length(bytes)) FROM trace_chunk WHERE root_id=?`, root).Scan(&n)
	s.stored[root] = n.Int64
}

// traceKeySeq numbers this process's calls (traceCall.key).
var traceKeySeq atomic.Int64
