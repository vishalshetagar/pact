// Package storage persists workstation state and manages SQLite schema upgrades.
package storage

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"

	"github.com/vishalshetagar/pact/internal/project"
)

type Store struct{ *sql.DB }

func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	db, e := sql.Open("sqlite", filepath.Join(dir, "state.sqlite"))
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	_, e = db.Exec(`PRAGMA busy_timeout=5000; PRAGMA foreign_keys=ON; PRAGMA journal_mode=WAL;`)
	if e == nil {
		e = migrate(db)
	}
	if e != nil {
		db.Close()
		return nil, e
	}
	return &Store{db}, nil
}

func (s *Store) Put(k string, v any) error {
	raw, e := json.Marshal(v)
	if e != nil {
		return e
	}
	_, e = s.Exec("INSERT OR REPLACE INTO settings VALUES (?,?)", k, raw)
	return e
}

func (s *Store) Get(k string, v any) error {
	var raw []byte
	if e := s.QueryRow("SELECT v FROM settings WHERE k=?", k).Scan(&raw); e != nil {
		return e
	}
	return json.Unmarshal(raw, v)
}

func (s *Store) Latest() (project.Run, error) {
	var raw []byte
	var r project.Run
	err := s.QueryRow("SELECT data FROM runs ORDER BY rowid DESC LIMIT 1").Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	err = json.Unmarshal(raw, &r)
	return r, err
}
