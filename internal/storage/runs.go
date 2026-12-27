package storage

import (
	"encoding/json"

	"github.com/vishalshetagar/pact/internal/project"
)

// SaveRun commits the recovery snapshot, attempt history and idempotency key together.
func (s *Store) SaveRun(run *project.Run) error {
	raw, err := json.Marshal(run)
	if err != nil {
		return err
	}
	tx, err := s.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`INSERT INTO runs(id,data) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET data=excluded.data`, run.ID, raw); err != nil {
		return err
	}
	stmt, err := tx.Prepare(`INSERT INTO attempts(run,task,generation,worker,input,state,summary) VALUES(?,?,?,?,?,?,?)
        ON CONFLICT(run,task,generation) DO UPDATE SET state=excluded.state,summary=excluded.summary
        WHERE attempts.state IS NOT excluded.state OR attempts.summary IS NOT excluded.summary`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for i := range run.Tasks {
		t := &run.Tasks[i]
		if t.Attempt == 0 {
			continue
		}
		if _, err := stmt.Exec(run.ID, t.ID, t.Attempt, t.Owner, t.Input, t.State, t.Summary); err != nil {
			return err
		}
	}
	if run.Request != "" {
		if _, err := tx.Exec("INSERT OR IGNORE INTO requests(id,run) VALUES(?,?)", run.Request, run.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}
