-- Track native OS delivery per inbox notification instead of keeping queue state only in app_settings.
ALTER TABLE notifications ADD COLUMN desktop_delivery_status TEXT NOT NULL DEFAULT 'not_requested'
  CHECK(desktop_delivery_status IN ('not_requested','pending','delivering','delivered','failed'));
ALTER TABLE notifications ADD COLUMN desktop_delivery_attempts INTEGER NOT NULL DEFAULT 0
  CHECK(desktop_delivery_attempts >= 0);
ALTER TABLE notifications ADD COLUMN desktop_delivered_at TEXT;
ALTER TABLE notifications ADD COLUMN desktop_delivery_error TEXT NOT NULL DEFAULT '';
ALTER TABLE notifications ADD COLUMN desktop_action_url TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_notifications_desktop_delivery
  ON notifications(desktop_delivery_status, created_at, id);

ALTER TABLE notifications ADD COLUMN desktop_delivery_updated_at TEXT;
