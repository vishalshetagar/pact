CREATE INDEX IF NOT EXISTS history_run_kind_seq ON history(run, kind, seq);
CREATE INDEX IF NOT EXISTS history_run_task_kind_seq ON history(run, task, kind, seq);
