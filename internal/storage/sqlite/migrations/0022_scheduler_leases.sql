-- A database-scoped lease prevents two IDIOS processes from running the same scheduler.
CREATE TABLE scheduler_leases (
  lease_key TEXT PRIMARY KEY,
  owner_id TEXT NOT NULL,
  expires_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX scheduler_leases_expiry_idx ON scheduler_leases(expires_at);
