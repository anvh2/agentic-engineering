-- Durable desktop policy configuration; budget is an estimate in USD.
CREATE TABLE desktop_settings (
  id INTEGER PRIMARY KEY CHECK(id = 1), -- Singleton policy.
  approval INTEGER NOT NULL CHECK(approval IN (0, 1)), -- Whether approval is requested.
  budget REAL NOT NULL CHECK(budget >= 0) -- Estimated budget per objective in USD.
);
