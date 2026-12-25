package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestNotificationDeliveryTransitionsAreDurableAndRetryable(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStore(filepath.Join(t.TempDir(), "notification-delivery.sqlite3"))
	if err != nil { t.Fatal(err) }
	defer store.Close()

	item, err := store.CreateNotification(ctx, "Reminder", "Check the plan", "info")
	if err != nil { t.Fatal(err) }
	if item.DesktopDeliveryStatus != "not_requested" { t.Fatalf("default desktop status = %q", item.DesktopDeliveryStatus) }

	if err := store.QueueDesktopNotification(ctx, item.ID, "http://127.0.0.1:43170/plans?date=2026-12-25"); err != nil { t.Fatal(err) }
	pending, err := store.ListDesktopNotificationsPending(ctx, 10)
	if err != nil || len(pending) != 1 || pending[0].DesktopDeliveryStatus != "pending" || pending[0].DesktopActionURL == "" {
		t.Fatalf("queued notification = %+v err=%v", pending, err)
	}

	firstAttempt := time.Now().UTC()
	if err := store.BeginDesktopNotificationDelivery(ctx, item.ID, firstAttempt); err != nil { t.Fatal(err) }
	active, err := store.ListNotifications(ctx, 10)
	if err != nil || len(active) != 1 || active[0].DesktopDeliveryStatus != "delivering" || active[0].DesktopDeliveryAttempts != 1 {
		t.Fatalf("active attempt = %+v err=%v", active, err)
	}
	if err := store.FailDesktopNotificationDelivery(ctx, item.ID, "OS notification service unavailable", firstAttempt.Add(time.Second)); err != nil { t.Fatal(err) }
	failed, err := store.ListDesktopNotificationsPending(ctx, 10)
	if err != nil || len(failed) != 1 || failed[0].DesktopDeliveryStatus != "failed" { t.Fatalf("failed queue = %+v err=%v", failed, err) }

	secondAttempt := firstAttempt.Add(2*time.Minute)
	if err := store.BeginDesktopNotificationDelivery(ctx, item.ID, secondAttempt); err != nil { t.Fatal(err) }
	if err := store.CompleteDesktopNotificationDelivery(ctx, item.ID, secondAttempt.Add(time.Second)); err != nil { t.Fatal(err) }
	delivered, err := store.ListNotifications(ctx, 10)
	if err != nil || len(delivered) != 1 || delivered[0].DesktopDeliveryStatus != "delivered" || delivered[0].DesktopDeliveryAttempts != 2 || delivered[0].DesktopDeliveredAt == nil {
		t.Fatalf("delivered notification = %+v err=%v", delivered, err)
	}
	pending, err = store.ListDesktopNotificationsPending(ctx, 10)
	if err != nil || len(pending) != 0 { t.Fatalf("delivered notification remained pending: %+v err=%v", pending, err) }
}

func TestInterruptedDesktopDeliveryBecomesRetryableAfterLeaseExpires(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStore(filepath.Join(t.TempDir(), "notification-lease.sqlite3"))
	if err != nil { t.Fatal(err) }
	defer store.Close()

	item, err := store.CreateNotification(ctx, "Interrupted", "Retry me", "warning")
	if err != nil { t.Fatal(err) }
	if err := store.QueueDesktopNotification(ctx, item.ID, ""); err != nil { t.Fatal(err) }
	started := time.Now().UTC().Add(-2*time.Minute)
	if err := store.BeginDesktopNotificationDelivery(ctx, item.ID, started); err != nil { t.Fatal(err) }
	pending, err := store.ListDesktopNotificationsPending(ctx, 10)
	if err != nil || len(pending) != 1 || pending[0].DesktopDeliveryStatus != "delivering" {
		t.Fatalf("expired delivery lease was not recovered: %+v err=%v", pending, err)
	}
}

