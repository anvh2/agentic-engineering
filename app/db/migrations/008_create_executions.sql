-- Current durable execution for each Working issue. Example {"uid":"00000000-0000-4000-8000-000000000001","phase":"PREPARING"}.
CREATE TABLE executions (
  id INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal execution key; example 1.
  uid VARCHAR(64) NOT NULL, -- Public UUID; example '00000000-0000-4000-8000-000000000001'.
  issue_id INTEGER NOT NULL, -- Working issue that owns execution; example 1.
  objective_id TEXT, -- Legacy coordination objective ID; NULL before preparation, otherwise example 'obj_123'.
  phase TEXT NOT NULL, -- Uppercase runtime phase; example 'IMPLEMENTING'.
  version INTEGER NOT NULL, -- Compare-and-swap checkpoint version; example 5.
  checkpoint TEXT NOT NULL, -- Typed recovery data; example {"request":{"issueId":"issue-1"},"prepared":false}. Request freezes issue inputs. Prepared indicates durable workspaces and objective.
  created_at TEXT NOT NULL, -- UTC RFC3339 creation time; example '2026-11-29T08:00:00Z'.
  updated_at TEXT NOT NULL, -- UTC RFC3339 last durable transition; example '2026-11-29T08:05:00Z'.
  CONSTRAINT uq_executions_uid UNIQUE(uid),
  CONSTRAINT uq_executions_issue_id UNIQUE(issue_id),
  CONSTRAINT uq_executions_objective_id UNIQUE(objective_id),
  CONSTRAINT fk_executions_issue_id FOREIGN KEY(issue_id) REFERENCES issues(id) ON DELETE RESTRICT,
  CONSTRAINT fk_executions_objective_id FOREIGN KEY(objective_id) REFERENCES objectives(id) ON DELETE RESTRICT,
  CONSTRAINT chk_executions_version CHECK(version > 0),
  CONSTRAINT chk_executions_checkpoint CHECK(json_valid(checkpoint)),
  CONSTRAINT chk_executions_phase CHECK(phase IN ('PREPARING','IMPLEMENTING','REVIEWING','REVISING','RESPONDING',
    'STOPPING','ACCEPTING','IN_REVIEW','ACCEPTED','STOPPED','INTERRUPTED','FAILED'))
);

-- History of start/retry attempts. Example {"execution_id":1,"number":2,"status":"IN_PROGRESS"}.
CREATE TABLE execution_attempts (
  id INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal attempt key; example 1.
  execution_id INTEGER NOT NULL, -- Parent execution key; example 1.
  number INTEGER NOT NULL, -- One-based attempt sequence; example 2.
  status TEXT NOT NULL, -- Outcome/lifecycle; example 'IN_PROGRESS'.
  started_at TEXT NOT NULL, -- UTC RFC3339 start time; example '2026-11-29T08:00:00Z'.
  updated_at TEXT NOT NULL, -- UTC RFC3339 status update; example '2026-11-29T08:05:00Z'.
  CONSTRAINT uq_execution_attempts_execution_id_number UNIQUE(execution_id, number),
  CONSTRAINT fk_execution_attempts_execution_id FOREIGN KEY(execution_id) REFERENCES executions(id) ON DELETE RESTRICT,
  CONSTRAINT chk_execution_attempts_number CHECK(number > 0),
  CONSTRAINT chk_execution_attempts_status CHECK(status IN ('IN_PROGRESS','IN_REVIEW','ACCEPTED','STOPPED','INTERRUPTED','FAILED'))
);

-- Associates an existing native turn with its owning attempt and launch parameters.
-- Example {"attempt_id":1,"turn_id":"trn_123","launch":{"purpose":"implement","workdir":"/repo"}}.
CREATE TABLE execution_runs (
  id INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal run key; example 4.
  attempt_id INTEGER NOT NULL, -- Parent attempt; example 1.
  turn_id TEXT NOT NULL, -- Existing native turn ID and lifecycle authority; example 'trn_123'.
  launch TEXT NOT NULL, -- Immutable launch metadata; example {"purpose":"review","workdir":"/repo/.worktrees/review-1","additionalDirs":[]}.
  CONSTRAINT uq_execution_runs_turn_id UNIQUE(turn_id),
  CONSTRAINT fk_execution_runs_attempt_id FOREIGN KEY(attempt_id) REFERENCES execution_attempts(id) ON DELETE RESTRICT,
  CONSTRAINT fk_execution_runs_turn_id FOREIGN KEY(turn_id) REFERENCES turns(id) ON DELETE RESTRICT,
  CONSTRAINT chk_execution_runs_launch CHECK(json_valid(launch))
);
-- Find runs by attempt in insert order WHERE attempt_id = ? ORDER BY id.
CREATE INDEX idx_execution_runs_attempt_id ON execution_runs(attempt_id);
