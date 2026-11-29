-- Determines the target worktree used by the assignee. Existing issues use isolated worktrees.
ALTER TABLE issues ADD COLUMN workspace_policy TEXT NOT NULL DEFAULT 'ISOLATED'
  CONSTRAINT chk_issues_workspace_policy CHECK(workspace_policy IN ('ISOLATED','CURRENT'));
-- Determines whether the active checkout's HEAD may change. Existing isolated runs retain commit permission.
ALTER TABLE issues ADD COLUMN commit_policy TEXT NOT NULL DEFAULT 'ALLOW_COMMITS'
  CONSTRAINT chk_issues_commit_policy CHECK(commit_policy IN ('NO_COMMITS','ALLOW_COMMITS'));
