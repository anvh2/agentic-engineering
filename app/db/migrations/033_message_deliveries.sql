-- Table purpose: the delivery of one Director message to one participant. A message waits for the participant's next
-- native turn, is delivered when that turn carries it and succeeds, and fails when that turn fails. Messages written
-- before this table have no rows, so their delivery is unknown rather than assumed.
-- Example {"message_seq":7,"recipient_username":"dev","status":"DELIVERED","turn_id":"trn_ab12"}.
CREATE TABLE message_deliveries (
  id                 INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  message_seq        INTEGER NOT NULL, -- Delivered message, equal to messages.seq; example 7.
  recipient_username TEXT NOT NULL,    -- Participant that must receive it, as named in the message's objective; example 'dev'.
  status             TEXT NOT NULL,    -- Delivery state; example 'QUEUED'.
  turn_id            TEXT,             -- Native turn whose prompt carried the message; NULL until a turn carried it, otherwise example 'trn_ab12'.
  error              TEXT NOT NULL DEFAULT '', -- Why the carrying turn failed; empty unless the status is FAILED, otherwise example 'provider unavailable'.
  created_at         TEXT NOT NULL,    -- UTC RFC3339 time the message was queued; example '2026-12-06T08:00:00Z'.
  updated_at         TEXT NOT NULL,    -- UTC RFC3339 time of the last status change; example '2026-12-06T08:05:00Z'.
  CONSTRAINT uq_message_deliveries_message_seq_recipient_username UNIQUE (message_seq, recipient_username),
  CONSTRAINT fk_message_deliveries_message_seq FOREIGN KEY (message_seq) REFERENCES messages(seq) ON DELETE RESTRICT,
  CONSTRAINT fk_message_deliveries_turn_id FOREIGN KEY (turn_id) REFERENCES turns(id) ON DELETE RESTRICT,
  CONSTRAINT chk_message_deliveries_status CHECK (status IN ('QUEUED', 'DELIVERED', 'FAILED'))
);
