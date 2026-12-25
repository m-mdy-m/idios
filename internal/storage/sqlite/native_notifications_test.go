package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"idios/internal/domain"
)

func TestNativeNotificationDeliveryIsIdempotentAndTracksAttempts(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStore(filepath.Join(t.TempDir(), "native-notifications.sqlite3"))
	if err != nil { t.Fatal(err) }
	defer store.Close()

	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	draft := domain.NativeNotificationDraft{
		DedupeKey: "test-reminder:2026-12-25T10:00:00Z",
		SourceType: "test", SourceID: "one",
		Title: "Test reminder", Body: "Durable notification",
		NativeEnabled: true, CreatedAt: now,
	}
	first, err := store.CreateReminderNotification(ctx, draft)
	if err != nil { t.Fatal(err) }
	second, err := store.CreateReminderNotification(ctx, draft)
	if err != nil { t.Fatal(err) }
	if first.ID == "" || second.ID != first.ID {
		t.Fatalf("idempotent notification IDs = %q and %q", first.ID, second.ID)
	}

	inbox, err := store.ListNotifications(ctx, 10)
	if err != nil { t.Fatal(err) }
	if len(inbox) != 1 || inbox[0].ID != first.ID {
		t.Fatalf("inbox rows = %+v, want one notification", inbox)
	}

	claimed, err := store.ClaimNativeNotificationDeliveries(ctx, now, 10)
	if err != nil { t.Fatal(err) }
	if len(claimed) != 1 || claimed[0].Status != "delivering" || claimed[0].CurrentAttemptID == "" {
		t.Fatalf("claimed delivery = %+v, want one leased delivery", claimed)
	}
	deliveryID, attemptID := claimed[0].ID, claimed[0].CurrentAttemptID
	if err := store.CompleteNativeNotificationDelivery(ctx, deliveryID, attemptID, "platform unavailable", now); err != nil {
		t.Fatal(err)
	}

	deliveries, err := store.ListNativeNotificationDeliveries(ctx, 10)
	if err != nil { t.Fatal(err) }
	if len(deliveries) != 1 || deliveries[0].Status != "retry" || deliveries[0].AttemptCount != 1 {
		t.Fatalf("failed delivery = %+v", deliveries)
	}
	if len(deliveries[0].Attempts) != 1 || deliveries[0].Attempts[0].Outcome != "failed" {
		t.Fatalf("failed attempt history = %+v", deliveries[0].Attempts)
	}

	early, err := store.ClaimNativeNotificationDeliveries(ctx, now.Add(29*time.Second), 10)
	if err != nil { t.Fatal(err) }
	if len(early) != 0 { t.Fatalf("claimed before backoff: %+v", early) }

	retry, err := store.ClaimNativeNotificationDeliveries(ctx, now.Add(30*time.Second), 10)
	if err != nil { t.Fatal(err) }
	if len(retry) != 1 || retry[0].AttemptCount != 2 {
		t.Fatalf("second claim = %+v, want attempt 2", retry)
	}
	if err := store.CompleteNativeNotificationDelivery(ctx, deliveryID, retry[0].CurrentAttemptID, "", now.Add(31*time.Second)); err != nil {
		t.Fatal(err)
	}

	deliveries, err = store.ListNativeNotificationDeliveries(ctx, 10)
	if err != nil { t.Fatal(err) }
	if len(deliveries) != 1 || deliveries[0].Status != "delivered" || deliveries[0].DeliveredAt == nil {
		t.Fatalf("successful delivery = %+v", deliveries)
	}
	if len(deliveries[0].Attempts) != 2 || deliveries[0].Attempts[0].Outcome != "failed" || deliveries[0].Attempts[1].Outcome != "delivered" {
		t.Fatalf("attempt history = %+v, want failed then delivered", deliveries[0].Attempts)
	}

	if err := store.MarkNotificationsRead(ctx); err != nil { t.Fatal(err) }
	deliveries, err = store.ListNativeNotificationDeliveries(ctx, 10)
	if err != nil { t.Fatal(err) }
	if deliveries[0].AcknowledgedAt == nil {
		t.Fatalf("notification acknowledgement was not persisted: %+v", deliveries[0])
	}
}

func TestNativeNotificationDeliveryRecoversExpiredLease(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStore(filepath.Join(t.TempDir(), "native-recovery.sqlite3"))
	if err != nil { t.Fatal(err) }
	defer store.Close()

	now := time.Date(2026, 12, 25, 11, 0, 0, 0, time.UTC)
	_, err = store.CreateReminderNotification(ctx, domain.NativeNotificationDraft{
		DedupeKey: "crash-recovery:one", SourceType: "test", Title: "Recover me",
		NativeEnabled: true, CreatedAt: now,
	})
	if err != nil { t.Fatal(err) }
	first, err := store.ClaimNativeNotificationDeliveries(ctx, now, 1)
	if err != nil || len(first) != 1 { t.Fatalf("initial claim = %+v, err=%v", first, err) }

	// The old process never completed. Once its two-minute lease expires, a new
	// server records that interrupted attempt and safely reclaims the delivery.
	recovered, err := store.ClaimNativeNotificationDeliveries(ctx, now.Add(3*time.Minute), 1)
	if err != nil || len(recovered) != 1 {
		t.Fatalf("recovered claim = %+v, err=%v", recovered, err)
	}
	if recovered[0].AttemptCount != 2 || recovered[0].CurrentAttemptID == first[0].CurrentAttemptID {
		t.Fatalf("recovered attempt = %+v", recovered[0])
	}
	if err := store.CompleteNativeNotificationDelivery(ctx, recovered[0].ID, recovered[0].CurrentAttemptID, "", now.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	items, err := store.ListNativeNotificationDeliveries(ctx, 10)
	if err != nil { t.Fatal(err) }
	if len(items) != 1 || items[0].Status != "delivered" || len(items[0].Attempts) != 2 {
		t.Fatalf("recovered delivery history = %+v", items)
	}
	if items[0].Attempts[0].Outcome != "failed" || items[0].Attempts[1].Outcome != "delivered" {
		t.Fatalf("recovered attempts = %+v", items[0].Attempts)
	}
}

func TestFailedNativeNotificationCanBeManuallyRetried(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStore(filepath.Join(t.TempDir(), "native-manual-retry.sqlite3"))
	if err != nil { t.Fatal(err) }
	defer store.Close()

	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	if _, err := store.CreateReminderNotification(ctx, domain.NativeNotificationDraft{
		DedupeKey: "manual-retry:one", SourceType: "test", Title: "Retry manually",
		NativeEnabled: true, CreatedAt: now,
	}); err != nil { t.Fatal(err) }

	var deliveryID string
	for attempt := 1; attempt <= nativeDeliveryMaxAttempts; attempt++ {
		claimed, err := store.ClaimNativeNotificationDeliveries(ctx, now, 1)
		if err != nil || len(claimed) != 1 {
			t.Fatalf("claim attempt %d = %+v, err=%v", attempt, claimed, err)
		}
		deliveryID = claimed[0].ID
		if claimed[0].AttemptCount != attempt {
			t.Fatalf("attempt count = %d, want %d", claimed[0].AttemptCount, attempt)
		}
		if err := store.CompleteNativeNotificationDelivery(ctx, deliveryID, claimed[0].CurrentAttemptID, "temporary OS error", now); err != nil {
			t.Fatal(err)
		}
		now = now.Add(nativeDeliveryRetryDelay(attempt))
	}
	items, err := store.ListNativeNotificationDeliveries(ctx, 10)
	if err != nil { t.Fatal(err) }
	if len(items) != 1 || items[0].Status != "failed" || items[0].AttemptCount != nativeDeliveryMaxAttempts {
		t.Fatalf("terminal failed delivery = %+v", items)
	}

	if err := store.RetryNativeNotificationDelivery(ctx, deliveryID, now); err != nil {
		t.Fatal(err)
	}
	claimed, err := store.ClaimNativeNotificationDeliveries(ctx, now, 1)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("manual retry claim = %+v, err=%v", claimed, err)
	}
	if claimed[0].AttemptCount != 1 {
		t.Fatalf("manual retry attempt count = %d, want 1", claimed[0].AttemptCount)
	}
}
