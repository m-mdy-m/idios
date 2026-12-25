-- Durable per-attempt history and paced retries for OS notification delivery.
ALTER TABLE notifications ADD COLUMN desktop_delivery_retry_count INTEGER NOT NULL DEFAULT 0
  CHECK(desktop_delivery_retry_count >= 0);
ALTER TABLE notifications ADD COLUMN desktop_delivery_next_attempt_at TEXT;
ALTER TABLE notifications ADD COLUMN desktop_delivery_acknowledged_at TEXT;

CREATE TABLE notification_delivery_attempts (
  id TEXT PRIMARY KEY,
  notification_id TEXT NOT NULL REFERENCES notifications(id) ON DELETE CASCADE,
  attempt_number INTEGER NOT NULL CHECK(attempt_number >= 1),
  outcome TEXT NOT NULL CHECK(outcome IN ('started','delivered','failed','interrupted')),
  error TEXT NOT NULL DEFAULT '',
  started_at TEXT NOT NULL,
  finished_at TEXT,
  UNIQUE(notification_id,attempt_number)
);
CREATE INDEX notification_delivery_attempts_notification_idx
  ON notification_delivery_attempts(notification_id,attempt_number);
CREATE INDEX notification_delivery_attempts_started_idx
  ON notification_delivery_attempts(outcome,started_at);
