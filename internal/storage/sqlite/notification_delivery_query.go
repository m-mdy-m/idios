package sqlite

import (
	"context"
	"time"

	"idios/internal/domain"
)

func (s *Store) listDesktopNotificationsPendingAt(ctx context.Context, limit int, at time.Time) ([]domain.Notification, error) {
	if limit < 1 || limit > 500 { limit = 100 }
	at = at.UTC()
	cutoff := timeText(at.Add(-desktopNotificationLease))
	now := timeText(at)
	rows, err := s.p().all(ctx, `SELECT `+notificationColumns+` FROM notifications
		WHERE (desktop_delivery_status='pending'
				AND (desktop_delivery_next_attempt_at IS NULL OR desktop_delivery_next_attempt_at<=?))
			OR (desktop_delivery_status='failed' AND desktop_delivery_retry_count<? 
				AND desktop_delivery_next_attempt_at IS NOT NULL AND desktop_delivery_next_attempt_at<=?)
			OR (desktop_delivery_status='delivering' AND (desktop_delivery_updated_at IS NULL OR desktop_delivery_updated_at<=?))
		ORDER BY COALESCE(desktop_delivery_next_attempt_at,desktop_delivery_updated_at,created_at),created_at,id LIMIT ?`,
		now, desktopNotificationMaxAutomaticRetries, now, cutoff, limit)
	if err != nil { return nil, err }
	return collect(rows, notificationFrom), nil
}
