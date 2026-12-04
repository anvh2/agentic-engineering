-- Normalize desktop policy monetary representation to integer USD minor units (cents).
-- Existing budget column is retained for compatibility; budget_cents is authoritative.
ALTER TABLE desktop_settings ADD COLUMN budget_cents INTEGER NOT NULL DEFAULT 0
  CONSTRAINT chk_desktop_settings_budget_cents CHECK(budget_cents >= 0); -- Estimated budget per objective in USD cents; example 1000 ($10.00).
ALTER TABLE desktop_settings ADD COLUMN currency TEXT NOT NULL DEFAULT 'USD'
  CONSTRAINT chk_desktop_settings_currency CHECK(currency = 'USD'); -- ISO-4217 currency code; only 'USD' is supported in M1.

UPDATE desktop_settings SET budget_cents = CAST(ROUND(budget * 100) AS INTEGER);
