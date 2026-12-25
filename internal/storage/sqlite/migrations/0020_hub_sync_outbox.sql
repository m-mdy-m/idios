-- Durable provider-publishing intent. This table intentionally has no foreign keys:
-- disconnecting a provider or unlinking a remote repository must never delete queued work.
CREATE TABLE hub_sync_outbox (
  id TEXT PRIMARY KEY,
  idempotency_key TEXT NOT NULL UNIQUE,
  operation_type TEXT NOT NULL CHECK(operation_type IN (
    'push_branch','push_tag','create_change_request','update_change_request','publish_release'
  )),
  status TEXT NOT NULL DEFAULT 'queued' CHECK(status IN (
    'queued','running','succeeded','blocked','failed','discarded'
  )),
  local_repository_id TEXT NOT NULL,
  hub_repository_id TEXT NOT NULL DEFAULT '',
  connection_id TEXT NOT NULL DEFAULT '',
  provider TEXT NOT NULL CHECK(provider IN ('github','gitlab','sourceforge')),
  host TEXT NOT NULL,
  external_id TEXT NOT NULL,
  namespace TEXT NOT NULL DEFAULT '',
  full_path TEXT NOT NULL,
  web_url TEXT NOT NULL DEFAULT '',
  clone_url TEXT NOT NULL DEFAULT '',
  clone_ssh_url TEXT NOT NULL DEFAULT '',
  default_branch TEXT NOT NULL DEFAULT '',
  local_branch TEXT NOT NULL DEFAULT '',
  remote_branch TEXT NOT NULL DEFAULT '',
  target_branch TEXT NOT NULL DEFAULT '',
  change_number INTEGER NOT NULL DEFAULT 0 CHECK(change_number >= 0),
  title TEXT NOT NULL DEFAULT '',
  body TEXT NOT NULL DEFAULT '',
  tag_name TEXT NOT NULL DEFAULT '',
  release_name TEXT NOT NULL DEFAULT '',
  release_notes TEXT NOT NULL DEFAULT '',
  is_draft INTEGER NOT NULL DEFAULT 0 CHECK(is_draft IN (0,1)),
  is_prerelease INTEGER NOT NULL DEFAULT 0 CHECK(is_prerelease IN (0,1)),
  depends_on_id TEXT NOT NULL DEFAULT '',
  attempts INTEGER NOT NULL DEFAULT 0 CHECK(attempts >= 0),
  last_error TEXT NOT NULL DEFAULT '',
  result_number INTEGER NOT NULL DEFAULT 0 CHECK(result_number >= 0),
  result_url TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  last_attempt_at TEXT,
  finished_at TEXT
);
CREATE INDEX hub_sync_outbox_status_idx
  ON hub_sync_outbox(status, created_at, id);
CREATE INDEX hub_sync_outbox_dependency_idx
  ON hub_sync_outbox(depends_on_id, status);
CREATE INDEX hub_sync_outbox_local_repository_idx
  ON hub_sync_outbox(local_repository_id, created_at DESC);
CREATE INDEX hub_sync_outbox_provider_idx
  ON hub_sync_outbox(provider, host, full_path, created_at DESC);
