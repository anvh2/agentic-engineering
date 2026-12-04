-- The Director's budget may now stop an execution instead of only warning.
-- Additive and defaulted: every existing database keeps today's behaviour
-- (WARN) until the Director opts in, so no data is rewritten and a build that
-- predates this column simply never reads it.
ALTER TABLE desktop_settings ADD COLUMN budget_enforcement TEXT NOT NULL DEFAULT 'WARN'
  CONSTRAINT chk_desktop_settings_budget_enforcement CHECK(budget_enforcement IN ('WARN', 'HARD')); -- WARN records and shows when the budget is passed; HARD stops the execution before the next turn starts.
