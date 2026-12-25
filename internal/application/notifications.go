package application

import (
	"context"
	"strings"
	"time"

	"idios/internal/domain"
	"idios/internal/ports"
	"idios/internal/validation"
)

type NotificationsService struct{ store ports.NotificationStore }

func (s *NotificationsService) ListNotifications(ctx context.Context, limit int) ([]domain.Notification, error) {
	return s.store.ListNotifications(ctx, limit)
}

func (s *NotificationsService) CreateNotification(ctx context.Context, title, body, level string) (domain.Notification, error) {
	if err := invalidInput(validation.Text("notification title", title, true, 200)); err != nil {
		return domain.Notification{}, err
	}
	if err := invalidInput(validation.Text("notification body", body, false, 10000)); err != nil {
		return domain.Notification{}, err
	}
	if err := invalidInput(validation.Text("notification level", level, true, 32)); err != nil {
		return domain.Notification{}, err
	}
	if err := invalidInput(validation.OneOf("notification level", level, "info", "warning", "error")); err != nil {
		return domain.Notification{}, err
	}
	return s.store.CreateNotification(ctx, strings.TrimSpace(title), body, strings.TrimSpace(level))
}

func (s *NotificationsService) DeleteNotification(ctx context.Context, id string) error {
	if err := invalidInput(validation.Text("notification reference", id, true, 256)); err != nil {
		return err
	}
	return s.store.DeleteNotification(ctx, strings.TrimSpace(id))
}

func (s *NotificationsService) MarkNotificationsRead(ctx context.Context) error {
	return s.store.MarkNotificationsRead(ctx)
}


// CreateReminderNotification persists an idempotent inbox reminder and native-delivery record.
func (s *NotificationsService) CreateReminderNotification(ctx context.Context, draft domain.NativeNotificationDraft) (domain.Notification, error) {
	if err := invalidInput(validation.Text("reminder dedupe key", draft.DedupeKey, true, 512)); err != nil { return domain.Notification{}, err }
	if err := invalidInput(validation.Text("reminder source type", draft.SourceType, true, 64)); err != nil { return domain.Notification{}, err }
	if err := invalidInput(validation.Text("reminder source ID", draft.SourceID, false, 256)); err != nil { return domain.Notification{}, err }
	if err := invalidInput(validation.Text("notification title", draft.Title, true, 200)); err != nil { return domain.Notification{}, err }
	if err := invalidInput(validation.Text("notification body", draft.Body, false, 10000)); err != nil { return domain.Notification{}, err }
	if err := invalidInput(validation.Text("notification level", draft.Level, false, 32)); err != nil { return domain.Notification{}, err }
	if draft.ActionURL != "" && !strings.HasPrefix(draft.ActionURL, "http://127.0.0.1:") {
		return domain.Notification{}, domain.ErrInvalid
	}
	if draft.Level == "" { draft.Level = "info" }
	return s.store.CreateReminderNotification(ctx, draft)
}

func (s *NotificationsService) EnqueueExistingNativeNotification(ctx context.Context, id, title, body string) error {
	return s.store.EnqueueExistingNativeNotification(ctx, id, title, body, domain.Now())
}
func (s *NotificationsService) ListNativeNotificationDeliveries(ctx context.Context, limit int) ([]domain.NativeNotificationDelivery, error) {
	return s.store.ListNativeNotificationDeliveries(ctx, limit)
}
func (s *NotificationsService) ClaimNativeNotificationDeliveries(ctx context.Context, now time.Time, limit int) ([]domain.NativeNotificationDelivery, error) {
	return s.store.ClaimNativeNotificationDeliveries(ctx, now, limit)
}
func (s *NotificationsService) CompleteNativeNotificationDelivery(ctx context.Context, id, attemptID, errorMessage string, now time.Time) error {
	return s.store.CompleteNativeNotificationDelivery(ctx, id, attemptID, errorMessage, now)
}
func (s *NotificationsService) RetryNativeNotificationDelivery(ctx context.Context, id string) error {
	return s.store.RetryNativeNotificationDelivery(ctx, id, domain.Now())
}
