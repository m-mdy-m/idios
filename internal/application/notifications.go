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

func (s *NotificationsService) QueueDesktopNotification(ctx context.Context, id, actionURL string) error {
	return s.QueueDesktopNotificationAt(ctx, id, actionURL, time.Now().UTC())
}

// QueueDesktopNotificationAt uses the scheduler's logical tick when the backing store supports it.
// Older store adapters remain compatible and fall back to their original queue method.
func (s *NotificationsService) QueueDesktopNotificationAt(ctx context.Context, id, actionURL string, at time.Time) error {
	if err := invalidInput(validation.Text("notification reference", id, true, 256)); err != nil {
		return err
	}
	if err := invalidInput(validation.Text("notification action URL", actionURL, false, 2048)); err != nil {
		return err
	}
	if actionURL != "" && !strings.HasPrefix(actionURL, "http://127.0.0.1:") {
		return invalidInput(validation.OneOf("notification action URL", "external", "loopback-only"))
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	id = strings.TrimSpace(id)
	actionURL = strings.TrimSpace(actionURL)
	if timed, ok := s.store.(interface {
		QueueDesktopNotificationAt(context.Context, string, string, time.Time) error
	}); ok {
		return timed.QueueDesktopNotificationAt(ctx, id, actionURL, at.UTC())
	}
	return s.store.QueueDesktopNotification(ctx, id, actionURL)
}

func (s *NotificationsService) ListDesktopNotificationsPending(ctx context.Context, limit int) ([]domain.Notification, error) {
	return s.store.ListDesktopNotificationsPending(ctx, limit)
}

func (s *NotificationsService) ListDesktopNotificationsPendingAt(ctx context.Context, limit int, at time.Time) ([]domain.Notification, error) {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	if timed, ok := s.store.(interface {
		ListDesktopNotificationsPendingAt(context.Context, int, time.Time) ([]domain.Notification, error)
	}); ok {
		return timed.ListDesktopNotificationsPendingAt(ctx, limit, at.UTC())
	}
	return s.store.ListDesktopNotificationsPending(ctx, limit)
}

func (s *NotificationsService) ListDesktopNotificationsPendingAt(ctx context.Context, limit int, at time.Time) ([]domain.Notification, error) {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	return s.store.ListDesktopNotificationsPendingAt(ctx, limit, at.UTC())
}

func (s *NotificationsService) BeginDesktopNotificationDelivery(ctx context.Context, id string, at time.Time) error {
	if err := invalidInput(validation.Text("notification reference", id, true, 256)); err != nil {
		return err
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	return s.store.BeginDesktopNotificationDelivery(ctx, strings.TrimSpace(id), at)
}

func (s *NotificationsService) CompleteDesktopNotificationDelivery(ctx context.Context, id string, at time.Time) error {
	if err := invalidInput(validation.Text("notification reference", id, true, 256)); err != nil {
		return err
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	return s.store.CompleteDesktopNotificationDelivery(ctx, strings.TrimSpace(id), at)
}

func (s *NotificationsService) FailDesktopNotificationDelivery(ctx context.Context, id, message string, at time.Time) error {
	if err := invalidInput(validation.Text("notification reference", id, true, 256)); err != nil {
		return err
	}
	if err := invalidInput(validation.Text("notification delivery error", message, false, 500)); err != nil {
		return err
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	return s.store.FailDesktopNotificationDelivery(ctx, strings.TrimSpace(id), strings.TrimSpace(message), at)
}

func (s *NotificationsService) RetryDesktopNotificationDelivery(ctx context.Context, id string) error {
	if err := invalidInput(validation.Text("notification reference", id, true, 256)); err != nil {
		return err
	}
	return s.store.RetryDesktopNotificationDelivery(ctx, strings.TrimSpace(id), time.Now().UTC())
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
