-- One representation of the budget: integer minor units with an explicit
-- currency (DB-08). The floating point copy and the unread approval flag are
-- removed; Director acceptance is always required.
-- Table purpose: the single desktop budget. Example {"id":1,"budget_cents":1000,"currency":"USD"}.
CREATE TABLE desktop_settings_next (
  id           INTEGER PRIMARY KEY, -- Singleton key; example 1.
  budget_cents INTEGER NOT NULL DEFAULT 0, -- Estimated cost budget per issue in USD cents; 0 means no budget, example 1000 ($10.00).
  currency     TEXT NOT NULL DEFAULT 'USD', -- ISO 4217 code of budget_cents; example 'USD'.
  CONSTRAINT chk_desktop_settings_singleton CHECK (id = 1),
  CONSTRAINT chk_desktop_settings_budget_cents CHECK (budget_cents >= 0),
  CONSTRAINT chk_desktop_settings_currency CHECK (currency = 'USD')
);
INSERT INTO desktop_settings_next (id, budget_cents, currency)
  SELECT id, budget_cents, currency FROM desktop_settings;
DROP TABLE desktop_settings;
ALTER TABLE desktop_settings_next RENAME TO desktop_settings;
