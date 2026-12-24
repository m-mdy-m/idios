-- Distinguish files managed by IDIOS from books indexed in a user-connected folder.
-- Managed imports live under the IDIOS data directory and survive external library rescans.
ALTER TABLE shelf_books ADD COLUMN managed INTEGER NOT NULL DEFAULT 0 CHECK(managed IN (0,1));
CREATE INDEX IF NOT EXISTS idx_shelf_books_managed ON shelf_books(managed, available);
