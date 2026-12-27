package storage

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/vishalshetagar/pact/internal/project"
)

func TestUpgradePreservesWorkstation(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "state.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(initialSchema + `
        INSERT INTO settings VALUES('config','"existing"');
        INSERT INTO history(run,task,kind,body) VALUES('first','core','publish_contract','stable');
        PRAGMA user_version=2;`); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		var value string
		if err = s.Get("config", &value); err != nil || value != "existing" {
			t.Fatalf("lost setting: %q, %v", value, err)
		}
		var body string
		err = s.QueryRow("SELECT body FROM history INDEXED BY history_run_kind_seq WHERE run='first' AND kind='publish_contract'").Scan(&body)
		if err != nil || body != "stable" {
			t.Fatalf("unexpected history: %q, %v", body, err)
		}
		if err = s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRejectFutureSchema(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Exec("PRAGMA user_version=999"); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	if db, err := Open(dir); err == nil {
		db.Close()
		t.Fatal("opened newer schema")
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "state.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var version int
	if err = db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 999 {
		t.Fatalf("schema changed to %d: %v", version, err)
	}
}

func TestSaveRunRollsBackOnAttemptFailure(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	run := project.Run{ID: "one", State: "planning", Request: "request"}
	if err = s.SaveRun(&run); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Exec(`CREATE TRIGGER fail_attempt BEFORE INSERT ON attempts BEGIN SELECT RAISE(ABORT, 'test failure'); END`); err != nil {
		t.Fatal(err)
	}
	run.State = "running"
	run.Tasks = []project.Task{{Spec: project.Spec{ID: "a"}, Attempt: 1}}
	if s.SaveRun(&run) == nil {
		t.Fatal("expected failed write")
	}
	saved, err := s.Latest()
	if err != nil || saved.State != "planning" || len(saved.Tasks) != 0 {
		t.Fatalf("partially saved run: %+v, %v", saved, err)
	}
}

func TestConcurrentFirstOpen(t *testing.T) {
	dir := t.TempDir()
	start := make(chan struct{})
	results := make(chan error, 8)
	for range cap(results) {
		go func() {
			<-start
			db, err := Open(dir)
			if err == nil {
				_, err = db.Latest()
				db.Close()
			}
			results <- err
		}()
	}
	close(start)
	for range cap(results) {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
}
