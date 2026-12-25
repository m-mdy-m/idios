package sqlite

import (
	"context"
	"strings"
	"time"
)

// TryAcquireSchedulerLease atomically creates a lease, renews an existing lease owned by the
// same process, or takes over an expired lease. A live lease owned by another process is left
// untouched and returns acquired=false.
func (s *Store) TryAcquireSchedulerLease(ctx context.Context, key, owner string, now, expiresAt time.Time) (bool, error) {
	key, owner = strings.TrimSpace(key), strings.TrimSpace(owner)
	if key == "" || owner == "" || !expiresAt.After(now) {
		return false, nil
	}
	changed, err := s.p().changes(ctx, `INSERT INTO scheduler_leases(lease_key,owner_id,expires_at,updated_at)
		VALUES(?,?,?,?)
		ON CONFLICT(lease_key) DO UPDATE SET
			owner_id=excluded.owner_id,
			expires_at=excluded.expires_at,
			updated_at=excluded.updated_at
		WHERE scheduler_leases.expires_at<=? OR scheduler_leases.owner_id=?`,
		key, owner, timeText(expiresAt), timeText(now), timeText(now), owner)
	return changed == 1, err
}

// RenewSchedulerLease extends a lease only while its current owner still matches. If another
// process has taken over, the former owner cannot extend or reclaim it through this method.
func (s *Store) RenewSchedulerLease(ctx context.Context, key, owner string, now, expiresAt time.Time) (bool, error) {
	key, owner = strings.TrimSpace(key), strings.TrimSpace(owner)
	if key == "" || owner == "" || !expiresAt.After(now) {
		return false, nil
	}
	changed, err := s.p().changes(ctx, `UPDATE scheduler_leases
		SET expires_at=?,updated_at=?
		WHERE lease_key=? AND owner_id=?`,
		timeText(expiresAt), timeText(now), key, owner)
	return changed == 1, err
}

// ReleaseSchedulerLease is owner-scoped so a stale process can never delete a successor's lease.
func (s *Store) ReleaseSchedulerLease(ctx context.Context, key, owner string) error {
	key, owner = strings.TrimSpace(key), strings.TrimSpace(owner)
	if key == "" || owner == "" {
		return nil
	}
	_, err := s.p().changes(ctx, `DELETE FROM scheduler_leases WHERE lease_key=? AND owner_id=?`, key, owner)
	return err
}
