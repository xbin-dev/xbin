package main

import (
	"database/sql"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// commits is how many transactions ever changed the sqlite file at path: its
// header's file change counter.
func commits(t *testing.T, path string) uint32 {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil || len(b) < 28 {
		t.Fatalf("%s: %d bytes, %v", path, len(b), err)
	}
	return binary.BigEndian.Uint32(b[24:28])
}

// schemaOf is every table's, index's and trigger's definition in d.
func schemaOf(t *testing.T, d *sql.DB) map[string]string {
	t.Helper()
	rows, err := d.Query(`SELECT type || ' ' || name, coalesce(sql, '') FROM sqlite_master`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			t.Fatal(err)
		}
		out[k] = v
	}
	return out
}

// TestNewFileIsOneCommit: a new store's set-up is one transaction, and the
// partition's tables another (each commit is several fsyncs, and on a network
// volume 260 of them were the 8 s a person's first start took), it makes what
// a commit per statement made, and a later start of it commits nothing.
func TestNewFileIsOneCommit(t *testing.T) {
	for _, m := range []struct {
		name string
		mode agentMode
		user string
	}{{"unpartitioned", modeLegacy, ""}, {"global", modeGlobal, ""}, {"a person's", modeUser, "alice"}} {
		t.Run(m.name, func(t *testing.T) {
			setMode(t, m.mode, m.user)
			d, path := fileDB(t)
			if !d.features {
				t.Error("the feature tables are in, and the store doesn't say so")
			}
			want := uint32(1)
			if partitioned() {
				d.addPartitionSchemas() // startMode's
				want++
			}
			if n := commits(t, path); n != want {
				t.Errorf("a new file's set-up took %d commits, want %d", n, want)
			}
			got := schemaOf(t, d.sql)
			d.sql.Close()

			// the same, statement by statement, as a file that holds something is set up
			old := filepath.Join(t.TempDir(), "old.sqlite")
			raw, err := sql.Open("sqlite", old)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := raw.Exec(`CREATE TABLE mine (x)`); err != nil {
				t.Fatal(err)
			}
			raw.Close()
			o, err := openDB(old)
			if err != nil {
				t.Fatal(err)
			}
			defer o.sql.Close()
			if partitioned() {
				o.addPartitionSchemas()
			}
			by := schemaOf(t, o.sql)
			delete(by, "table mine")
			for k, v := range by {
				if got[k] != v {
					t.Errorf("%s:\n one commit %q\n by statement %q", k, got[k], v)
				}
			}
			if len(got) != len(by) {
				t.Errorf("one commit made %d objects, statement by statement %d", len(got), len(by))
			}

			before := commits(t, path)
			again, err := openDB(path)
			if err != nil {
				t.Fatal(err)
			}
			defer again.sql.Close()
			if partitioned() {
				again.addPartitionSchemas()
			}
			if n := commits(t, path); n != before {
				t.Errorf("opening it again took %d commits, want none", n-before)
			}
		})
	}
}
