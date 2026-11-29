CREATE TABLE desktop_agents (
  id TEXT PRIMARY KEY,
  profile TEXT NOT NULL CHECK (json_valid(profile))
);
CREATE TABLE desktop_issues (
  id TEXT PRIMARY KEY,
  record TEXT NOT NULL CHECK (json_valid(record))
);
CREATE TABLE desktop_agent_snapshots (
  run_id TEXT NOT NULL,
  agent_id TEXT NOT NULL,
  profile TEXT NOT NULL CHECK (json_valid(profile)),
  PRIMARY KEY (run_id, agent_id)
);
