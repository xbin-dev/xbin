// trace_load.go — reading the trace store back (trace_store.go): a call's
// row, its recipe (its run's earlier recipes it begins with, resolved),
// its chunks (inflated), and its body — the recipe's entries' bytes
// concatenated, which is the body that was sent.
package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// traceRow is a trace_req row.
type traceRow struct {
	id, root, n, run                 int64
	key, purpose                     string
	retryOf                          int64
	wire, path, model, served, via   string
	effort, params                   string
	recipe                           []byte
	entries, parts                   int
	groups                           []byte
	bodySha                          []byte
	bodyLen                          int
	started, firstByte, ended        int64
	status, err                      string
	heldMs                           int64
	heldTries                        int
	usage, respID, finish, resp, att string
	respPart, respReason             []byte
	evicted                          bool
	upd                              int64
}

const traceRowCols = `id, root_id, n, run_id, key, purpose, retry_of, wire, path, model, served, via, effort, params, recipe, entries, parts,
	groups, body_sha256, body_len, started_ms, first_byte_ms, ended_ms, status, error, held_ms, held_tries, usage, response_id, finish,
	resp, resp_part, resp_reason, attempts, evicted, upd`

func scanTraceRow(sc interface{ Scan(...any) error }) (*traceRow, error) {
	r := &traceRow{}
	var ev int
	err := sc.Scan(&r.id, &r.root, &r.n, &r.run, &r.key, &r.purpose, &r.retryOf, &r.wire, &r.path, &r.model, &r.served, &r.via,
		&r.effort, &r.params, &r.recipe, &r.entries, &r.parts, &r.groups, &r.bodySha, &r.bodyLen, &r.started, &r.firstByte, &r.ended,
		&r.status, &r.err, &r.heldMs, &r.heldTries, &r.usage, &r.respID, &r.finish, &r.resp, &r.respPart, &r.respReason, &r.att, &ev, &r.upd)
	r.evicted = ev != 0
	return r, err
}

// traceRowListCols are traceRowCols without the recipe: a listing of a
// trajectory's calls (head, calls) reads no recipe (traceRecipe reads one
// when it is asked for).
var traceRowListCols = strings.Replace(traceRowCols, "recipe,", "NULL,", 1)

// traceCallRow is call n of root's trajectory.
func (d *DB) traceCallRow(root, n int64) (*traceRow, error) {
	return scanTraceRow(d.q.QueryRow(`SELECT `+traceRowCols+` FROM trace_req WHERE root_id=? AND n=?`, root, n))
}

// traceRowByID is a trace_req row by its id.
func (d *DB) traceRowByID(id int64) (*traceRow, error) {
	return scanTraceRow(d.q.QueryRow(`SELECT `+traceRowCols+` FROM trace_req WHERE id=?`, id))
}

// traceRecipe is a call's whole recipe: its ops applied to its base's
// whole recipe (read the same way). memo keeps recipes already read.
func (d *DB) traceRecipe(r *traceRow, memo map[int64][]entKey) ([]entKey, error) {
	if got, ok := memo[r.id]; ok {
		return got, nil
	}
	if r.recipe == nil { // listed without it (traceRowListCols)
		if err := d.q.QueryRow(`SELECT recipe FROM trace_req WHERE id=?`, r.id).Scan(&r.recipe); err != nil {
			return nil, err
		}
	}
	base, ops, err := decodeRecipe(r.recipe)
	if err != nil {
		return nil, err
	}
	var prev []entKey
	if base != 0 {
		if got, ok := memo[base]; ok {
			prev = got
		} else {
			br, err := d.traceRowByID(base)
			if err != nil {
				return nil, fmt.Errorf("the recipe's base %d: %w", base, err)
			}
			if prev, err = d.traceRecipe(br, memo); err != nil {
				return nil, err
			}
		}
	}
	out := make([]entKey, 0, r.entries)
	for _, op := range ops {
		if !op.copy {
			out = append(out, op.ent)
			continue
		}
		if op.start < 0 || op.count < 0 || op.start+op.count > len(prev) {
			return nil, errors.New("a recipe copies past its base's end")
		}
		out = append(out, prev[op.start:op.start+op.count]...)
	}
	if memo != nil {
		memo[r.id] = out
	}
	return out, nil
}

// traceChunk is a trace_chunk row.
type traceChunk struct {
	id             int64
	sha            []byte
	len, units     int
	enc, kind, src string
	z              bool
	raw            []byte // nil: dropped by the cap (or not read)
	gone           bool
	firstN, lastN  int64
}

const traceChunkCols = `id, sha256, len, units, enc, z, bytes, kind, src, first_n, last_n, bytes IS NULL`

func scanTraceChunk(sc interface{ Scan(...any) error }, withBytes bool) (*traceChunk, error) {
	c := &traceChunk{}
	var z, gone int
	var raw []byte
	if err := sc.Scan(&c.id, &c.sha, &c.len, &c.units, &c.enc, &z, &raw, &c.kind, &c.src, &c.firstN, &c.lastN, &gone); err != nil {
		return nil, err
	}
	c.z = z != 0
	c.gone = gone != 0
	if withBytes && raw != nil {
		if c.z {
			b, err := inflate(raw)
			if err != nil {
				return nil, err
			}
			raw = b
		}
		c.raw = raw
	}
	return c, nil
}

// traceChunks reads chunks by id (their bytes when withBytes).
func (d *DB) traceChunks(ids []int64, withBytes bool) (map[int64]*traceChunk, error) {
	out := map[int64]*traceChunk{}
	cols := traceChunkCols
	if !withBytes {
		cols = strings.Replace(cols, "bytes,", "NULL,", 1) // its bytes not read; bytes IS NULL still says gone
	}
	for len(ids) > 0 {
		k := min(len(ids), 400)
		args := make([]any, k)
		for i := range k {
			args[i] = ids[i]
		}
		rows, err := d.q.Query(`SELECT `+cols+` FROM trace_chunk WHERE id IN (?`+strings.Repeat(",?", k-1)+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			c, err := scanTraceChunk(rows, withBytes)
			if err != nil {
				rows.Close()
				return nil, err
			}
			out[c.id] = c
		}
		rows.Close()
		ids = ids[k:]
	}
	return out, nil
}

// traceChunkByHash is root's chunk with hash h (nil, nil when none).
func (d *DB) traceChunkByHash(root int64, h []byte, withBytes bool) (*traceChunk, error) {
	c, err := scanTraceChunk(d.q.QueryRow(`SELECT `+traceChunkCols+` FROM trace_chunk WHERE root_id=? AND sha256=?`, root, h), withBytes)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return c, err
}

// errTraceGone: a part of the body passed the retention cap.
var errTraceGone = errors.New("part of this request passed the trace's retention cap and was dropped")

// traceBodyOf is a call's body: its recipe's bytes, concatenated.
func (d *DB) traceBodyOf(r *traceRow) ([]byte, error) {
	keys, err := d.traceRecipe(r, map[int64][]entKey{})
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, k := range keys {
		if k.lit == "" {
			ids = append(ids, k.chunk)
		}
	}
	chunks, err := d.traceChunks(ids, true)
	if err != nil {
		return nil, err
	}
	body := make([]byte, 0, r.bodyLen)
	for _, k := range keys {
		if k.lit != "" {
			body = append(body, k.lit...)
			continue
		}
		c := chunks[k.chunk]
		if c == nil || c.raw == nil {
			return nil, errTraceGone
		}
		body = append(body, c.raw...)
	}
	return body, nil
}

// traceAttemptsOf is a call's attempts: as written, or — one clean attempt,
// which is not written — the call's own timing.
func traceAttemptsOf(r *traceRow) []traceAttempt {
	if r.att != "" {
		var a []traceAttempt
		if json.Unmarshal([]byte(r.att), &a) == nil {
			return a
		}
	}
	if r.status == "running" || r.ended == 0 {
		return []traceAttempt{}
	}
	a := traceAttempt{At: r.started, Status: 200, Ms: r.ended - r.started}
	if r.firstByte > 0 {
		ms := r.firstByte - r.started
		a.TtftMs = &ms
	}
	return []traceAttempt{a}
}
