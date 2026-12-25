package sqlite

import (
	"context"
	"fmt"
	"strings"
	"time"

	"idios/internal/domain"
)

const (
	desktopNotificationLease             = time.Minute
	desktopNotificationMaxAutomaticRetries = 8
)

func desktopNotificationRetryDelay(failures int) time.Duration {
	if failures < 1 { failures = 1 }
	delay := 30 * time.Second
	for i := 1; i < failures && delay < 6*time.Hour; i++ {
		delay *= 2
	}
	if delay > 6*time.Hour { return 6*time.Hour }
	return delay
}

func desktopDeliveryAttemptFrom(row Row) domain.DesktopNotificationDeliveryAttempt {
	return domain.DesktopNotificationDeliveryAttempt{
		ID: str(row, "id"),
		NotificationID: str(row, "notification_id"),
		AttemptNumber: int(i64(row["attempt_number"])),
		Outcome: str(row, "outcome"),
		Error: str(row, "error"),
		StartedAt: parseTime(row["started_at"]),
		FinishedAt: ptrTime(row["finished_at"]),
	}
}

// loadDesktopNotificationDeliveryHistory loads attempts in one bounded query for the
// notifications page. The inbox remains the source of truth for current delivery state.
func (s *Store) loadDesktopNotificationDeliveryHistory(ctx context.Context, items []domain.Notification) error {
	if len(items) == 0 { return nil }
	marks := make([]string, 0, len(items))
	args := make([]any, 0, len(items))
	byID := make(map[string]int, len(items))
	for index, item := range items {
		marks = append(marks, "?")
		args = append(args, item.ID)
		byID[item.ID] = index
		items[index].DesktopDeliveryHistory = []domain.DesktopNotificationDeliveryAttempt{}
	}
	rows, err := s.p().all(ctx, `SELECT id,notification_id,attempt_number,outcome,error,started_at,finished_at
		FROM notification_delivery_attempts WHERE notification_id IN (`+strings.Join(marks, ",")+`)
		ORDER BY notification_id,attempt_number`, args...)
	if err != nil { return err }
	for _, row := range rows {
		if index, ok := byID[str(row, "notification_id")]; ok {
			items[index].DesktopDeliveryHistory = append(items[index].DesktopDeliveryHistory, desktopDeliveryAttemptFrom(row))
		}
	}
	return nil
}

func (s *Store) beginDesktopNotificationDelivery(ctx context.Context, id string, at time.Time) error {
	id = strings.TrimSpace(id)
	if id == "" { return fmt.Errorf("%w: notification ID is required", domain.ErrInvalid) }
	interrupted := false
	err := s.run(ctx, func(p provider) error {
		row, ok, err := p.row(ctx, `SELECT desktop_delivery_status,desktop_delivery_attempts,
			desktop_delivery_retry_count,desktop_delivery_updated_at,desktop_delivery_next_attempt_at
			FROM notifications WHERE id=?`, id)
		if err != nil { return err }
		if !ok { return fmt.Errorf("%w: notification %q", domain.ErrNotFound, id) }
		status := str(row, "desktop_delivery_status")
		if status == "delivered" { return nil }

		if status == "delivering" {
			updatedAt := parseTime(row["desktop_delivery_updated_at"])
			if !updatedAt.IsZero() && updatedAt.After(at.Add(-desktopNotificationLease)) {
				return fmt.Errorf("%w: notification %q already has an active desktop delivery lease", domain.ErrInvalidTransition, id)
			}
			attempts := int(i64(row["desktop_delivery_attempts"]))
			interruptedMessage := "delivery worker stopped before recording a result"
			finished := timeText(at)
			changed, err := p.changes(ctx, `UPDATE notification_delivery_attempts
				SET outcome='interrupted',error=?,finished_at=?
				WHERE id=(SELECT id FROM notification_delivery_attempts
					WHERE notification_id=? AND outcome='started' AND finished_at IS NULL
					ORDER BY attempt_number DESC LIMIT 1)`, interruptedMessage, finished, id)
			if err != nil { return err }
			// Rows created before migration 0023 have no attempt record. Preserve the
			// interrupted attempt in the new ledger rather than silently losing it.
			if changed == 0 && attempts > 0 {
				started := updatedAt
				if started.IsZero() { started = at.Add(-desktopNotificationLease) }
				if _, err := p.changes(ctx, `INSERT INTO notification_delivery_attempts
					(id,notification_id,attempt_number,outcome,error,started_at,finished_at)
					VALUES(?,?,?,'interrupted',?,?,?)`,
					domain.NewID(), id, attempts, interruptedMessage, timeText(started), finished); err != nil {
					return err
				}
			}
			retryCount := int(i64(row["desktop_delivery_retry_count"])) + 1
			var next any
			if retryCount < desktopNotificationMaxAutomaticRetries {
				next = timeText(at.Add(desktopNotificationRetryDelay(retryCount)))
			}
			if _, err := p.changes(ctx, `UPDATE notifications SET desktop_delivery_status='failed',
				desktop_delivery_retry_count=?,desktop_delivery_next_attempt_at=?,desktop_delivery_error=?,desktop_delivery_updated_at=?
				WHERE id=? AND desktop_delivery_status='delivering'`,
				retryCount, next, interruptedMessage, finished, id); err != nil { return err }
			interrupted = true
			return nil
		}

		retryCount := int(i64(row["desktop_delivery_retry_count"]))
		if status != "pending" && status != "failed" {
			return fmt.Errorf("%w: notification %q is not queued for desktop delivery", domain.ErrInvalidTransition, id)
		}
		if status == "failed" && retryCount >= desktopNotificationMaxAutomaticRetries {
			return fmt.Errorf("%w: notification %q reached the automatic retry limit; retry it manually", domain.ErrInvalidTransition, id)
		}
		if next := parseTime(row["desktop_delivery_next_attempt_at"]); !next.IsZero() && next.After(at) {
			return fmt.Errorf("%w: notification %q is not due for another desktop attempt", domain.ErrInvalidTransition, id)
		}

		attemptNumber := int(i64(row["desktop_delivery_attempts"])) + 1
		now := timeText(at)
		changed, err := p.changes(ctx, `UPDATE notifications SET desktop_delivery_status='delivering',
			desktop_delivery_attempts=?,desktop_delivery_error='',desktop_delivery_next_attempt_at=NULL,
			desktop_delivery_updated_at=? WHERE id=? AND desktop_delivery_status IN ('pending','failed')`,
			attemptNumber, now, id)
		if err != nil { return err }
		if changed == 0 { return fmt.Errorf("%w: notification %q could not be claimed", domain.ErrInvalidTransition, id) }
		_, err = p.changes(ctx, `INSERT INTO notification_delivery_attempts
			(id,notification_id,attempt_number,outcome,error,started_at)
			VALUES(?,?,?,'started','',?)`, domain.NewID(), id, attemptNumber, now)
		return err
	})
	if err != nil { return err }
	if interrupted {
		return fmt.Errorf("%w: previous desktop delivery was interrupted; a retry has been scheduled", domain.ErrInvalidTransition)
	}
	return nil
}

func (s *Store) completeDesktopNotificationDelivery(ctx context.Context, id string, at time.Time) error {
	id = strings.TrimSpace(id)
	return s.run(ctx, func(p provider) error {
		row, ok, err := p.row(ctx, `SELECT id FROM notification_delivery_attempts
			WHERE notification_id=? AND outcome='started' AND finished_at IS NULL
			ORDER BY attempt_number DESC LIMIT 1`, id)
		if err != nil { return err }
		if !ok { return fmt.Errorf("%w: active desktop delivery attempt for notification %q", domain.ErrInvalidTransition, id) }
		attemptID := str(row, "id")
		now := timeText(at)
		changed, err := p.changes(ctx, `UPDATE notifications SET desktop_delivery_status='delivered',
			desktop_delivered_at=?,desktop_delivery_error='',desktop_delivery_retry_count=0,
			desktop_delivery_next_attempt_at=NULL,desktop_delivery_updated_at=?
			WHERE id=? AND desktop_delivery_status='delivering'`, now, now, id)
		if err != nil { return err }
		if changed == 0 { return fmt.Errorf("%w: active desktop delivery for notification %q", domain.ErrInvalidTransition, id) }
		changed, err = p.changes(ctx, `UPDATE notification_delivery_attempts SET outcome='delivered',finished_at=?,error=''
			WHERE id=? AND outcome='started' AND finished_at IS NULL`, now, attemptID)
		if err != nil { return err }
		if changed == 0 { return fmt.Errorf("%w: attempt %q is no longer active", domain.ErrInvalidTransition, attemptID) }
		return nil
	})
}

func (s *Store) failDesktopNotificationDelivery(ctx context.Context, id, message string, at time.Time) error {
	id = strings.TrimSpace(id)
	message = strings.TrimSpace(message)
	if len([]rune(message)) > 500 { message = string([]rune(message)[:500]) }
	return s.run(ctx, func(p provider) error {
		row, ok, err := p.row(ctx, `SELECT desktop_delivery_retry_count FROM notifications
			WHERE id=? AND desktop_delivery_status='delivering'`, id)
		if err != nil { return err }
		if !ok { return fmt.Errorf("%w: active desktop delivery for notification %q", domain.ErrInvalidTransition, id) }
		attempt, ok, err := p.row(ctx, `SELECT id FROM notification_delivery_attempts
			WHERE notification_id=? AND outcome='started' AND finished_at IS NULL
			ORDER BY attempt_number DESC LIMIT 1`, id)
		if err != nil { return err }
		if !ok { return fmt.Errorf("%w: active desktop delivery attempt for notification %q", domain.ErrInvalidTransition, id) }

		retryCount := int(i64(row["desktop_delivery_retry_count"])) + 1
		var next any
		if retryCount < desktopNotificationMaxAutomaticRetries {
			next = timeText(at.Add(desktopNotificationRetryDelay(retryCount)))
		}
		now := timeText(at)
		changed, err := p.changes(ctx, `UPDATE notifications SET desktop_delivery_status='failed',
			desktop_delivery_retry_count=?,desktop_delivery_next_attempt_at=?,desktop_delivery_error=?,desktop_delivery_updated_at=?
			WHERE id=? AND desktop_delivery_status='delivering'`, retryCount, next, message, now, id)
		if err != nil { return err }
		if changed == 0 { return fmt.Errorf("%w: active desktop delivery for notification %q", domain.ErrInvalidTransition, id) }
		changed, err = p.changes(ctx, `UPDATE notification_delivery_attempts SET outcome='failed',error=?,finished_at=?
			WHERE id=? AND outcome='started' AND finished_at IS NULL`, message, now, str(attempt, "id"))
		if err != nil { return err }
		if changed == 0 { return fmt.Errorf("%w: active desktop delivery attempt for notification %q", domain.ErrInvalidTransition, id) }
		return nil
	})
}

func (s *Store) RetryDesktopNotificationDelivery(ctx context.Context, id string, at time.Time) error {
	id = strings.TrimSpace(id)
	if id == "" { return fmt.Errorf("%w: notification ID is required", domain.ErrInvalid) }
	if at.IsZero() { at = domain.Now() }
	at = at.UTC()
	return s.run(ctx, func(p provider) error {
		changed, err := p.changes(ctx, `UPDATE notifications SET desktop_delivery_status='pending',
			desktop_delivery_retry_count=0,desktop_delivery_next_attempt_at=?,desktop_delivery_error='',
			desktop_delivery_updated_at=? WHERE id=? AND desktop_delivery_status='failed'`,
			timeText(at), timeText(at), id)
		if err != nil { return err }
		if changed > 0 { return nil }
		if _, ok, err := p.row(ctx, `SELECT id FROM notifications WHERE id=?`, id); err != nil { return err
		} else if !ok { return fmt.Errorf("%w: notification %q", domain.ErrNotFound, id) }
		return fmt.Errorf("%w: only failed desktop notifications can be retried", domain.ErrInvalidTransition)
	})
}
