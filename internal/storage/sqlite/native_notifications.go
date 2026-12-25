package sqlite

import (
	"context"
	"fmt"
	"strings"
	"time"

	"idios/internal/domain"
)

const (
	nativeDeliveryLease = 2 * time.Minute
	nativeDeliveryMaxAttempts = 8
	nativeDeliveryBatchSize = 16
)

func nativeDeliveryFrom(row Row) domain.NativeNotificationDelivery {
	return domain.NativeNotificationDelivery{
		ID: str(row, "id"),
		NotificationID: str(row, "notification_id"),
		DedupeKey: str(row, "dedupe_key"),
		SourceType: str(row, "source_type"),
		SourceID: str(row, "source_id"),
		Title: str(row, "title"),
		Body: str(row, "body"),
		ActionURL: str(row, "action_url"),
		Status: str(row, "status"),
		AttemptCount: int(i64(row["attempts"])),
		LastError: str(row, "last_error"),
		CreatedAt: parseTime(row["created_at"]),
		UpdatedAt: parseTime(row["updated_at"]),
		NextAttemptAt: parseTime(row["next_attempt_at"]),
		LastAttemptAt: ptrTime(row["last_attempt_at"]),
		DeliveredAt: ptrTime(row["delivered_at"]),
		AcknowledgedAt: ptrTime(row["acknowledged_at"]),
		Attempts: []domain.NativeNotificationAttempt{},
	}
}

func nativeAttemptFrom(row Row) domain.NativeNotificationAttempt {
	return domain.NativeNotificationAttempt{
		ID: str(row, "id"),
		DeliveryID: str(row, "delivery_id"),
		Number: int(i64(row["attempt_number"])),
		Outcome: str(row, "outcome"),
		Error: str(row, "error"),
		StartedAt: parseTime(row["started_at"]),
		FinishedAt: ptrTime(row["finished_at"]),
	}
}

// createReminderNotification must be called inside the caller's SQLite transaction. The unique
// dedupe key makes recovery safe if the scheduler restarts after committing but before rescheduling.
func createReminderNotification(ctx context.Context, p provider, draft domain.NativeNotificationDraft) (domain.Notification, error) {
	draft.DedupeKey = strings.TrimSpace(draft.DedupeKey)
	draft.SourceType = strings.TrimSpace(draft.SourceType)
	draft.SourceID = strings.TrimSpace(draft.SourceID)
	draft.Title = strings.TrimSpace(draft.Title)
	draft.Level = strings.TrimSpace(draft.Level)
	if draft.CreatedAt.IsZero() {
		draft.CreatedAt = domain.Now()
	}
	draft.CreatedAt = draft.CreatedAt.UTC()
	if draft.DedupeKey == "" || draft.SourceType == "" || draft.Title == "" {
		return domain.Notification{}, fmt.Errorf("%w: reminder dedupe key, source type and title are required", domain.ErrInvalid)
	}
	if draft.Level == "" {
		draft.Level = "info"
	}

	existing, ok, err := p.row(ctx, `SELECT n.id,n.title,n.body,n.level,n.read_at,n.created_at,
		n.related_entity_type,n.related_entity_id
		FROM native_notification_deliveries d
		LEFT JOIN notifications n ON n.id=d.notification_id
		WHERE d.dedupe_key=?`, draft.DedupeKey)
	if err != nil {
		return domain.Notification{}, err
	}
	if ok {
		if str(existing, "id") == "" {
			return domain.Notification{}, nil
		}
		return notificationFrom(existing), nil
	}

	notification := domain.Notification{
		ID: domain.NewID(), Title: draft.Title, Body: draft.Body, Level: draft.Level,
		RelatedEntityType: draft.SourceType, RelatedEntityID: draft.SourceID, CreatedAt: draft.CreatedAt,
	}
	if _, err := p.changes(ctx, `INSERT INTO notifications
		(id,title,body,level,created_at,related_entity_type,related_entity_id)
		VALUES(?,?,?,?,?,?,?)`,
		notification.ID, notification.Title, notification.Body, notification.Level,
		timeText(notification.CreatedAt), notification.RelatedEntityType, notification.RelatedEntityID); err != nil {
		return domain.Notification{}, err
	}
	status := "suppressed"
	if draft.NativeEnabled {
		status = "pending"
	}
	nowTextValue := timeText(draft.CreatedAt)
	if _, err := p.changes(ctx, `INSERT INTO native_notification_deliveries
		(id,notification_id,dedupe_key,source_type,source_id,title,body,action_url,status,attempts,
		 last_error,created_at,updated_at,next_attempt_at)
		VALUES(?,?,?,?,?,?,?,?,?,0,'',?,?,?)`,
		domain.NewID(), notification.ID, draft.DedupeKey, draft.SourceType, draft.SourceID,
		compactNativeText(draft.Title, 100), compactNativeText(draft.Body, 400), strings.TrimSpace(draft.ActionURL),
		status, nowTextValue, nowTextValue, nowTextValue); err != nil {
		return domain.Notification{}, err
	}
	if err := activity(ctx, p, "notification", notification.ID, "notification.created", notification.Title); err != nil {
		return domain.Notification{}, err
	}
	return notification, nil
}

func compactNativeText(value string, maxRunes int) string {
	value = strings.Join(strings.Fields(value), " ")
	runes := []rune(value)
	if maxRunes > 0 && len(runes) > maxRunes {
		return string(runes[:maxRunes-1]) + "…"
	}
	return value
}

func (s *Store) CreateReminderNotification(ctx context.Context, draft domain.NativeNotificationDraft) (domain.Notification, error) {
	var result domain.Notification
	err := s.run(ctx, func(p provider) error {
		var err error
		result, err = createReminderNotification(ctx, p, draft)
		return err
	})
	return result, err
}

// EnqueueExistingNativeNotification imports the JSON outbox used by earlier IDIOS versions.
// It deliberately preserves the existing inbox row rather than creating a duplicate notification.
func (s *Store) EnqueueExistingNativeNotification(ctx context.Context, notificationID, title, body string, now time.Time) error {
	notificationID = strings.TrimSpace(notificationID)
	if notificationID == "" {
		return fmt.Errorf("%w: notification ID is required", domain.ErrInvalid)
	}
	if now.IsZero() { now = domain.Now() }
	now = now.UTC()
	return s.run(ctx, func(p provider) error {
		if _, ok, err := p.row(ctx, `SELECT id FROM notifications WHERE id=?`, notificationID); err != nil {
			return err
		} else if !ok {
			return nil
		}
		key := "legacy-native:" + notificationID
		when := timeText(now)
		_, err := p.changes(ctx, `INSERT OR IGNORE INTO native_notification_deliveries
			(id,notification_id,dedupe_key,source_type,source_id,title,body,action_url,status,attempts,
			 last_error,created_at,updated_at,next_attempt_at)
			VALUES(?,?,?,?,?,?,?,'','pending',0,'',?,?,?)`,
			domain.NewID(), notificationID, key, "legacy", notificationID,
			compactNativeText(title, 100), compactNativeText(body, 400), when, when, when)
		return err
	})
}

func (s *Store) ListNativeNotificationDeliveries(ctx context.Context, limit int) ([]domain.NativeNotificationDelivery, error) {
	if limit < 1 || limit > 500 { limit = 100 }
	rows, err := s.p().all(ctx, `SELECT id,notification_id,dedupe_key,source_type,source_id,title,body,action_url,status,
		attempts,last_error,created_at,updated_at,next_attempt_at,last_attempt_at,delivered_at,acknowledged_at
		FROM native_notification_deliveries ORDER BY created_at DESC,id DESC LIMIT ?`, limit)
	if err != nil { return nil, err }
	result := make([]domain.NativeNotificationDelivery, 0, len(rows))
	byID := make(map[string]int, len(rows))
	marks := make([]string, 0, len(rows))
	args := make([]any, 0, len(rows))
	for _, row := range rows {
		item := nativeDeliveryFrom(row)
		byID[item.ID] = len(result)
		result = append(result, item)
		marks = append(marks, "?")
		args = append(args, item.ID)
	}
	if len(result) == 0 { return result, nil }
	attemptRows, err := s.p().all(ctx, `SELECT id,delivery_id,attempt_number,outcome,error,started_at,finished_at
		FROM native_notification_attempts WHERE delivery_id IN (`+strings.Join(marks, ",")+`)
		ORDER BY started_at,id`, args...)
	if err != nil { return nil, err }
	for _, row := range attemptRows {
		if index, ok := byID[str(row, "delivery_id")]; ok {
			result[index].Attempts = append(result[index].Attempts, nativeAttemptFrom(row))
		}
	}
	return result, nil
}

// ClaimNativeNotificationDeliveries uses the SQLite immediate write transaction to make claiming
// exclusive across concurrent scheduler instances. Expired leases are returned to retry after a crash.
func (s *Store) ClaimNativeNotificationDeliveries(ctx context.Context, now time.Time, limit int) ([]domain.NativeNotificationDelivery, error) {
	if now.IsZero() { now = domain.Now() }
	now = now.UTC()
	if limit < 1 || limit > 100 { limit = nativeDeliveryBatchSize }
	claimed := make([]domain.NativeNotificationDelivery, 0, limit)
	err := s.run(ctx, func(p provider) error {
		nowTextValue := timeText(now)
		interrupted := "delivery lease expired; the previous process stopped before recording a result"
		if _, err := p.changes(ctx, `UPDATE native_notification_attempts SET outcome='failed',finished_at=?,error=?
			WHERE outcome='started' AND delivery_id IN (
				SELECT id FROM native_notification_deliveries
				WHERE status='delivering' AND lease_expires_at IS NOT NULL AND lease_expires_at<=?
			)`, nowTextValue, interrupted, nowTextValue); err != nil { return err }
		if _, err := p.changes(ctx, `UPDATE native_notification_deliveries
			SET status=CASE WHEN attempts>=? THEN 'failed' ELSE 'retry' END,
				lease_expires_at=NULL,last_error=?,next_attempt_at=?,updated_at=?
			WHERE status='delivering' AND lease_expires_at IS NOT NULL AND lease_expires_at<=?`,
			nativeDeliveryMaxAttempts, interrupted, nowTextValue, nowTextValue, nowTextValue); err != nil { return err }

		rows, err := p.all(ctx, `SELECT id FROM native_notification_deliveries
			WHERE status IN ('pending','retry') AND next_attempt_at<=?
			ORDER BY next_attempt_at,created_at,id LIMIT ?`, nowTextValue, limit)
		if err != nil { return err }
		for _, row := range rows {
			id := str(row, "id")
			current, ok, err := p.row(ctx, `SELECT attempts FROM native_notification_deliveries WHERE id=?`, id)
			if err != nil { return err }
			if !ok { continue }
			attemptNumber := int(i64(current["attempts"])) + 1
			attemptID := domain.NewID()
			leaseExpires := now.Add(nativeDeliveryLease)
			if _, err := p.changes(ctx, `INSERT INTO native_notification_attempts
				(id,delivery_id,attempt_number,outcome,error,started_at) VALUES(?,?,?,'started','',?)`,
				attemptID, id, attemptNumber, nowTextValue); err != nil { return err }
			if _, err := p.changes(ctx, `UPDATE native_notification_deliveries SET status='delivering',attempts=?,
				last_attempt_at=?,lease_expires_at=?,updated_at=? WHERE id=? AND status IN ('pending','retry')`,
				attemptNumber, nowTextValue, timeText(leaseExpires), nowTextValue, id); err != nil { return err }
			deliveryRow, ok, err := p.row(ctx, `SELECT id,notification_id,dedupe_key,source_type,source_id,title,body,action_url,status,
				attempts,last_error,created_at,updated_at,next_attempt_at,last_attempt_at,delivered_at,acknowledged_at
				FROM native_notification_deliveries WHERE id=?`, id)
			if err != nil { return err }
			if ok {
				delivery := nativeDeliveryFrom(deliveryRow)
				delivery.CurrentAttemptID = attemptID
				claimed = append(claimed, delivery)
			}
		}
		return nil
	})
	return claimed, err
}

func nativeDeliveryRetryDelay(attempt int) time.Duration {
	if attempt < 1 { attempt = 1 }
	delay := 30 * time.Second
	for i := 1; i < attempt && delay < 6*time.Hour; i++ {
		delay *= 2
	}
	if delay > 6*time.Hour { return 6*time.Hour }
	return delay
}

// CompleteNativeNotificationDelivery finishes exactly the attempt whose lease token was claimed.
// Empty error means the platform adapter accepted the notification; an error is retried with backoff.
func (s *Store) CompleteNativeNotificationDelivery(ctx context.Context, deliveryID, attemptID, errorMessage string, now time.Time) error {
	if now.IsZero() { now = domain.Now() }
	now = now.UTC()
	errorMessage = strings.TrimSpace(errorMessage)
	if len([]rune(errorMessage)) > 1000 { errorMessage = string([]rune(errorMessage)[:1000]) }
	return s.run(ctx, func(p provider) error {
		attempt, ok, err := p.row(ctx, `SELECT attempt_number FROM native_notification_attempts
			WHERE id=? AND delivery_id=? AND outcome='started'`, attemptID, deliveryID)
		if err != nil { return err }
		if !ok { return fmt.Errorf("%w: active native notification attempt not found", domain.ErrInvalidTransition) }
		number := int(i64(attempt["attempt_number"]))
		finished := timeText(now)
		if errorMessage == "" {
			if _, err := p.changes(ctx, `UPDATE native_notification_attempts SET outcome='delivered',finished_at=?,error=''
				WHERE id=? AND delivery_id=? AND outcome='started'`, finished, attemptID, deliveryID); err != nil { return err }
			changed, err := p.changes(ctx, `UPDATE native_notification_deliveries SET status='delivered',last_error='',
				lease_expires_at=NULL,delivered_at=?,updated_at=? WHERE id=? AND status='delivering'`, finished, finished, deliveryID)
			if err != nil { return err }
			if changed == 0 { return fmt.Errorf("%w: native notification delivery is no longer leased", domain.ErrInvalidTransition) }
			return nil
		}
		if _, err := p.changes(ctx, `UPDATE native_notification_attempts SET outcome='failed',finished_at=?,error=?
			WHERE id=? AND delivery_id=? AND outcome='started'`, finished, errorMessage, attemptID, deliveryID); err != nil { return err }
		status := "retry"
		next := now.Add(nativeDeliveryRetryDelay(number))
		if number >= nativeDeliveryMaxAttempts { status = "failed" }
		changed, err := p.changes(ctx, `UPDATE native_notification_deliveries SET status=?,last_error=?,
			lease_expires_at=NULL,next_attempt_at=?,updated_at=? WHERE id=? AND status='delivering'`,
			status, errorMessage, timeText(next), finished, deliveryID)
		if err != nil { return err }
		if changed == 0 { return fmt.Errorf("%w: native notification delivery is no longer leased", domain.ErrInvalidTransition) }
		return nil
	})
}

func (s *Store) RetryNativeNotificationDelivery(ctx context.Context, id string, now time.Time) error {
	if now.IsZero() { now = domain.Now() }
	now = now.UTC()
	return s.run(ctx, func(p provider) error {
		changed, err := p.changes(ctx, `UPDATE native_notification_deliveries SET status='pending',attempts=0,last_error='',
			next_attempt_at=?,lease_expires_at=NULL,updated_at=? WHERE id=? AND status='failed'`,
			timeText(now), timeText(now), id)
		if err != nil { return err }
		if changed != 0 { return nil }
		if _, ok, err := p.row(ctx, `SELECT id FROM native_notification_deliveries WHERE id=?`, id); err != nil { return err
		} else if !ok { return fmt.Errorf("%w: native notification delivery %q", domain.ErrNotFound, id) }
		return fmt.Errorf("%w: only failed native deliveries can be retried", domain.ErrInvalidTransition)
	})
}
