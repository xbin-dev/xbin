package main

// The other side of helper.go: a process of its own that does what it is told
// with SQLite (the pure Go one that our tiles use) and with plain files, one
// line of JSON in, one line out. sqlserve.py is the same with the C library.

import (
	"bufio"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"golang.org/x/sys/unix"
	"modernc.org/sqlite"
)

// request is one thing to do.
type request struct {
	Do   string   `json:"do"`
	Conn string   `json:"conn,omitempty"`
	Path string   `json:"path,omitempty"`
	To   string   `json:"to,omitempty"`
	SQL  string   `json:"sql,omitempty"`
	Skip []string `json:"skip,omitempty"`
	Off  int64    `json:"off,omitempty"`
	Size int64    `json:"size,omitempty"`
	Data []byte   `json:"data,omitempty"`
	Sync bool     `json:"sync,omitempty"`
}

// reply is what came of it.
type reply struct {
	Err    string   `json:"err,omitempty"`
	Code   int      `json:"code,omitempty"` // SQLite's, with its details
	Text   string   `json:"text,omitempty"`
	Names  []string `json:"names,omitempty"`
	Blocks []block  `json:"blocks,omitempty"`
	Size   int64    `json:"size,omitempty"`
}

// block is 4,096 bytes of a file, or why they can't be read.
type block struct {
	Data []byte `json:"data,omitempty"`
	Err  string `json:"err,omitempty"`
}

var traceHelper = os.Getenv("TORN_TRACE") != ""

// serveSQL answers requests until its input ends.
func serveSQL() {
	in := bufio.NewReaderSize(os.Stdin, 1<<20)
	out := json.NewEncoder(os.Stdout)
	s := &sqlServer{conns: map[string]*sqlConn{}}
	for {
		line, err := in.ReadBytes('\n')
		if err != nil {
			return
		}
		var rq request
		var rp reply
		if traceHelper {
			fmt.Fprintf(os.Stderr, "%s %.60s\n", time.Now().Format(clock), line)
		}
		if err := json.Unmarshal(line, &rq); err != nil {
			rp.Err = err.Error()
		} else if err := s.do(&rq, &rp); err != nil {
			rp.Err = err.Error()
			var se *sqlite.Error
			if errors.As(err, &se) {
				rp.Code = se.Code()
			}
		}
		if out.Encode(&rp) != nil {
			return
		}
	}
}

type sqlConn struct {
	db *sql.DB
	c  *sql.Conn
}

type sqlServer struct{ conns map[string]*sqlConn }

func openSQL(path string) (*sqlConn, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	c, err := db.Conn(context.Background())
	if err != nil {
		db.Close()
		return nil, err
	}
	return &sqlConn{db, c}, nil
}

func (c *sqlConn) close() error { return errors.Join(c.c.Close(), c.db.Close()) }

// row runs a statement and answers the first value of its first row.
func (c *sqlConn) row(q string) (string, error) {
	rows, err := c.c.QueryContext(context.Background(), q)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	first, seen := "", false
	for rows.Next() {
		if !seen {
			cols, err := rows.Columns()
			if err != nil {
				return "", err
			}
			vals, ptrs := make([]any, len(cols)), make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				return "", err
			}
			seen = true
			for i, v := range vals {
				if i > 0 {
					first += " "
				}
				first += fmt.Sprint(v)
			}
		}
	}
	return first, rows.Err()
}

func (s *sqlServer) do(rq *request, rp *reply) (err error) {
	switch rq.Do {
	case "open":
		c, err := openSQL(rq.Path)
		if err == nil {
			s.conns[rq.Conn] = c
		}
		return err
	case "close":
		c := s.conns[rq.Conn]
		delete(s.conns, rq.Conn)
		if c == nil {
			return nil
		}
		return c.close()
	case "run", "dump", "check", "change":
		c := s.conns[rq.Conn]
		if c == nil {
			return fmt.Errorf("no connection %q", rq.Conn)
		}
		switch rq.Do {
		case "run":
			rp.Text, err = c.row(rq.SQL)
		case "dump":
			rp.Text, err = c.dump(rq.Skip)
		case "check":
			rp.Text, err = c.row("PRAGMA integrity_check(5)")
		case "change":
			err = c.change(rq.Size > 0)
		}
		return err
	}
	return doFile(rq, rp)
}

// change is one transaction that makes each text in each ordinary table one
// character longer, or takes that back. (One that writes the same again writes
// nothing: SQLite compares.)
func (c *sqlConn) change(longer bool) error {
	list := func(q string) (names []string, err error) {
		rows, err := c.c.QueryContext(context.Background(), q)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				return nil, err
			}
			names = append(names, n)
		}
		return names, rows.Err()
	}
	qs := []string{"BEGIN IMMEDIATE"}
	tables, err := list("SELECT name FROM pragma_table_list WHERE schema='main' AND type='table' AND name NOT LIKE 'sqlite_%'")
	if err != nil {
		return err
	}
	for _, t := range tables {
		cols, err := list("SELECT name FROM pragma_table_info('" + t + "') WHERE upper(type)='TEXT' AND pk=0")
		if err != nil {
			return err
		}
		var sets []string
		for _, n := range cols {
			to := `"` + n + `"||'x'`
			if !longer {
				to = `substr("` + n + `",1,length("` + n + `")-1)`
			}
			sets = append(sets, fmt.Sprintf(`"%s"=CASE WHEN "%s"<>'' THEN %s ELSE "%s" END`, n, n, to, n))
		}
		if len(sets) > 0 {
			qs = append(qs, `UPDATE "`+t+`" SET `+strings.Join(sets, ", "))
		}
	}
	for _, q := range append(qs, "COMMIT") {
		if _, err := c.row(q); err != nil {
			return err
		}
	}
	return nil
}

// dump is a fingerprint of everything in the database: the schema and all
// rows of all tables with their types. Tables named in skip are left out.
func (c *sqlConn) dump(skip []string) (string, error) {
	h := sha256.New()
	rows, err := c.c.QueryContext(context.Background(), "SELECT type, name, tbl_name, coalesce(sql,'') FROM sqlite_schema ORDER BY type, name")
	if err != nil {
		return "", err
	}
	var tables []string
	for rows.Next() {
		var v [4]string
		if err := rows.Scan(&v[0], &v[1], &v[2], &v[3]); err != nil {
			rows.Close()
			return "", err
		}
		if slices.Contains(skip, v[2]) {
			continue
		}
		for _, s := range v {
			feed(h, s)
		}
		if v[0] == "table" {
			tables = append(tables, v[1])
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return "", err
	}
	sort.Strings(tables)
	total := 0
	for _, t := range tables {
		feed(h, "table "+t)
		n, err := c.dumpTable(h, t)
		if err != nil {
			return "", err
		}
		total += n
	}
	return fmt.Sprintf("%d tables, %d rows, %x", len(tables), total, h.Sum(nil)[:12]), nil
}

func (c *sqlConn) dumpTable(h hash.Hash, t string) (int, error) {
	// in the order of the table itself, whatever index would do
	rows, err := c.c.QueryContext(context.Background(), `SELECT * FROM "`+t+`" NOT INDEXED`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return 0, err
	}
	vals, ptrs := make([]any, len(cols)), make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	n := 0
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return n, err
		}
		for _, v := range vals {
			feed(h, v)
		}
		n++
	}
	return n, rows.Err()
}

// feed adds one value with its type and length. sqlserve.py does the same.
func feed(h hash.Hash, v any) {
	put := func(tag byte, b []byte) {
		var n [9]byte
		n[0] = tag
		binary.BigEndian.PutUint64(n[1:], uint64(len(b)))
		h.Write(n[:])
		h.Write(b)
	}
	switch v := v.(type) {
	case nil:
		put('n', nil)
	case int64:
		put('i', []byte(fmt.Sprint(v)))
	case string:
		put('t', []byte(v))
	case []byte:
		put('b', v)
	default:
		put('?', []byte(fmt.Sprintf("%T %v", v, v)))
	}
}

// doFile does what a tile does with files that aren't databases.
func doFile(rq *request, rp *reply) error {
	switch rq.Do {
	case "write":
		f, err := os.OpenFile(rq.Path, os.O_WRONLY|os.O_CREATE, 0o644)
		if err != nil {
			return err
		}
		_, err = f.WriteAt(rq.Data, rq.Off)
		if err == nil && rq.Sync {
			err = f.Sync()
		}
		return errors.Join(err, f.Close())
	case "truncate":
		return os.Truncate(rq.Path, rq.Size)
	case "rename":
		return os.Rename(rq.Path, rq.To)
	case "remove":
		return os.Remove(rq.Path)
	case "mkdir":
		return os.MkdirAll(rq.Path, 0o755) // with those above it; no matter if it is there
	case "syncdir":
		f, err := os.Open(rq.Path)
		if err != nil {
			return err
		}
		return errors.Join(f.Sync(), f.Close())
	case "syncfs": // only our own tests do that
		f, err := os.Open(rq.Path)
		if err != nil {
			return err
		}
		return errors.Join(unix.Syncfs(int(f.Fd())), f.Close())
	case "list":
		es, err := os.ReadDir(rq.Path)
		for _, e := range es {
			rp.Names = append(rp.Names, e.Name())
		}
		return err
	case "read":
		f, err := os.Open(rq.Path)
		if err != nil {
			return err
		}
		defer f.Close()
		fi, err := f.Stat()
		if err != nil {
			return err
		}
		rp.Size = fi.Size()
		for off := int64(0); off < fi.Size(); off += plainBlock {
			b := make([]byte, min(plainBlock, fi.Size()-off))
			n, err := f.ReadAt(b, off)
			if err != nil && err != io.EOF {
				rp.Blocks = append(rp.Blocks, block{Err: err.Error()})
				continue
			}
			rp.Blocks = append(rp.Blocks, block{Data: b[:n]})
		}
		return nil
	}
	return fmt.Errorf("what is %q?", rq.Do)
}
