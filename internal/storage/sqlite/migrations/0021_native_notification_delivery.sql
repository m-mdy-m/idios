-- Durable, idempotent OS notification delivery with per-attempt history and restart recovery.
CREATE TABLE native_notification_deliveries (
  id TEXT PRIMARY KEY,
  notification_id TEXT REFERENCES notifications(id) ON DELETE SET NULL,
  dedupe_key TEXT NOT NULL UNIQUE,
  source_type TEXT NOT NULL,
  source_id TEXT NOT NULL DEFAULT '',
  title TEXT NOT NULL,
  body TEXT NOT NULL DEFAULT '',
  action_url TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL CHECK(status IN ('pending','delivering','retry','delivered','failed','suppressed')),
  attempts INTEGER NOT NULL DEFAULT 0 CHECK(attempts >= 0),
  last_error TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  next_attempt_at TEXT NOT NULL,
  last_attempt_at TEXT,
  lease_expires_at TEXT,
  delivered_at TEXT,
  acknowledged_at TEXT
);
CREATE INDEX native_notification_delivery_due_idx
  ON native_notification_deliveries(status,next_attempt_at,created_at);
CREATE INDEX native_notification_delivery_notification_idx
  ON native_notification_deliveries(notification_id,created_at DESC);

CREATE TABLE native_notification_attempts (
  id TEXT PRIMARY KEY,
  delivery_id TEXT NOT NULL REFERENCES native_notification_deliveries(id) ON DELETE CASCADE,
  attempt_number INTEGER NOT NULL CHECK(attempt_number >= 1),
  outcome TEXT NOT NULL CHECK(outcome IN ('started','delivered','failed')),
  error TEXT NOT NULL DEFAULT '',
  started_at TEXT NOT NULL,
  finished_at TEXT
);
CREATE INDEX native_notification_attempt_delivery_idx
  ON native_notification_attempts(delivery_id,started_at DESC);
CREATE INDEX native_notification_attempt_started_idx
  ON native_notification_attempts(outcome,started_at);
