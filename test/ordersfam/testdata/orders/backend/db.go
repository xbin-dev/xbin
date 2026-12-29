package main

import (
	"database/sql"
	"embed"
	"fmt"
	"sort"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrations embed.FS

// open opens the database and runs the migrations it hasn't run yet.
func open(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS migrated (name TEXT PRIMARY KEY)`); err != nil {
		return nil, err
	}
	files, err := migrations.ReadDir("migrations")
	if err != nil {
		return nil, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name() < files[j].Name() })
	for _, f := range files {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM migrated WHERE name = ?`, f.Name()).Scan(&n); err != nil {
			return nil, err
		}
		if n > 0 {
			continue
		}
		body, err := migrations.ReadFile("migrations/" + f.Name())
		if err != nil {
			return nil, err
		}
		tx, err := db.Begin()
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(string(body)); err == nil {
			_, err = tx.Exec(`INSERT INTO migrated (name) VALUES (?)`, f.Name())
		}
		if err != nil {
			_ = tx.Rollback()
			return nil, fmt.Errorf("%s: %w", f.Name(), err)
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
	}
	return db, nil
}
