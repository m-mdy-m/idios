package application

import (
	"context"
	"errors"
	"strings"
	"time"

	"idios/internal/ports"
	"idios/internal/validation"
)

// SchedulerLeaseService provides database-backed ownership for process-wide scheduled work.
// The lease is shared by every IDIOS process that opens the same SQLite workspace.
type SchedulerLeaseService struct {
	store ports.SchedulerLeaseStore
}

func (s *SchedulerLeaseService) TryAcquireSchedulerLease(ctx context.Context, key, owner string, now, expiresAt time.Time) (bool, error) {
	key = strings.TrimSpace(key)
	owner = strings.TrimSpace(owner)
	if err := invalidInput(validation.Text("scheduler lease key", key, true, 128)); err != nil {
		return false, err
	}
	if err := invalidInput(validation.Text("scheduler lease owner", owner, true, 128)); err != nil {
		return false, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if expiresAt.IsZero() || !expiresAt.After(now) || expiresAt.After(now.Add(10*time.Minute)) {
		return false, invalidInput(errors.New("scheduler lease expiry must be after now and within ten minutes"))
	}
	return s.store.TryAcquireSchedulerLease(ctx, key, owner, now.UTC(), expiresAt.UTC())
}

func (s *SchedulerLeaseService) RenewSchedulerLease(ctx context.Context, key, owner string, now, expiresAt time.Time) (bool, error) {
	key = strings.TrimSpace(key)
	owner = strings.TrimSpace(owner)
	if err := invalidInput(validation.Text("scheduler lease key", key, true, 128)); err != nil {
		return false, err
	}
	if err := invalidInput(validation.Text("scheduler lease owner", owner, true, 128)); err != nil {
		return false, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if expiresAt.IsZero() || !expiresAt.After(now) || expiresAt.After(now.Add(10*time.Minute)) {
		return false, invalidInput(errors.New("scheduler lease expiry must be after now and within ten minutes"))
	}
	return s.store.RenewSchedulerLease(ctx, key, owner, now.UTC(), expiresAt.UTC())
}

func (s *SchedulerLeaseService) ReleaseSchedulerLease(ctx context.Context, key, owner string) error {
	key = strings.TrimSpace(key)
	owner = strings.TrimSpace(owner)
	if err := invalidInput(validation.Text("scheduler lease key", key, true, 128)); err != nil {
		return err
	}
	if err := invalidInput(validation.Text("scheduler lease owner", owner, true, 128)); err != nil {
		return err
	}
	return s.store.ReleaseSchedulerLease(ctx, key, owner)
}
