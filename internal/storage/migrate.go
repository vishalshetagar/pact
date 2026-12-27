package storage

import (
	"database/sql"
	_ "embed"
	"fmt"
)

// Version 2 was the first schema shipped with the workstation CLI.
// Keep applied migrations immutable and add the next version to this list.
var (
	//go:embed migrations/002_initial.sql
	initialSchema string

	//go:embed migrations/003_history_indexes.sql
	historyIndexes string
)

var migrations = []struct {
	version int
	sql     string
}{
	{2, initialSchema},
	{3, historyIndexes},
}

func migrate(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current int
	if err := tx.QueryRow("PRAGMA user_version").Scan(&current); err != nil {
		return err
	}
	latest := migrations[len(migrations)-1].version
	if current > latest {
		return fmt.Errorf("workstation schema %d is newer than supported version %d, upgrade pact", current, latest)
	}
	for _, m := range migrations {
		if m.version <= current {
			continue
		}
		if _, err := tx.Exec(m.sql); err != nil {
			return fmt.Errorf("apply schema version %d: %w", m.version, err)
		}
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version=%d", m.version)); err != nil {
			return err
		}
	}
	return tx.Commit()
}
