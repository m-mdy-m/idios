package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"idios/internal/domain"
)

func TestNotificationDeliveryTransitionsAreDurableAndRetryable(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStore(filepath.Join(t.TempDir(), "notification-delivery.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	item, err := store.CreateNotification(ctx, "Reminder", "Check the plan", "info")
	if err != nil {
		t.Fatal(err)
	}
	if item.DesktopDeliveryStatus != "not_requested" {
		t.Fatalf("default desktop status = %q", item.DesktopDeliveryStatus)
	}
	if err := store.QueueDesktopNotification(ctx, item.ID, "http://127.0.0.1:43170/plans?date=2026-12-25"); err != nil {
		t.Fatal(err)
	}

	firstAttempt := time.Now().UTC().Add(time.Second)
	if err := store.BeginDesktopNotificationDelivery(ctx, item.ID, firstAttempt); err != nil {
		t.Fatal(err)
	}
	active, err := store.ListNotifications(ctx, 10)
	if err != nil || len(active) != 1 || active[0].DesktopDeliveryStatus != "delivering" || active[0].DesktopDeliveryAttempts != 1 {
		t.Fatalf("active attempt = %+v err=%v", active, err)
	}

	failedAt := firstAttempt.Add(time.Second)
	if err := store.FailDesktopNotificationDelivery(ctx, item.ID, "OS notification service unavailable", failedAt); err != nil {
		t.Fatal(err)
	}
	failed, err := store.ListNotifications(ctx, 10)
	if err != nil || len(failed) != 1 || failed[0].DesktopDeliveryStatus != "failed" ||
		failed[0].DesktopDeliveryRetryCount != 1 || failed[0].DesktopDeliveryNextAttemptAt == nil {
		t.Fatalf("failed notification = %+v err=%v", failed, err)
	}
	if len(failed[0].DesktopDeliveryHistory) != 1 || failed[0].DesktopDeliveryHistory[0].Outcome != "failed" ||
		failed[0].DesktopDeliveryHistory[0].Error != "OS notification service unavailable" {
		t.Fatalf("failed delivery history = %+v", failed[0].DesktopDeliveryHistory)
	}

	beforeBackoff, err := store.listDesktopNotificationsPendingAt(ctx, 10, failedAt.Add(desktopNotificationRetryDelay(1)-time.Second))
	if err != nil || len(beforeBackoff) != 0 {
		t.Fatalf("delivery retried before backoff elapsed: %+v err=%v", beforeBackoff, err)
	}
	retryAt := failedAt.Add(desktopNotificationRetryDelay(1) + time.Second)
	due, err := store.listDesktopNotificationsPendingAt(ctx, 10, retryAt)
	if err != nil || len(due) != 1 || due[0].DesktopDeliveryStatus != "failed" {
		t.Fatalf("delivery not available when backoff elapsed: %+v err=%v", due, err)
	}
	if err := store.BeginDesktopNotificationDelivery(ctx, item.ID, retryAt); err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteDesktopNotificationDelivery(ctx, item.ID, retryAt.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	delivered, err := store.ListNotifications(ctx, 10)
	if err != nil || len(delivered) != 1 || delivered[0].DesktopDeliveryStatus != "delivered" ||
		delivered[0].DesktopDeliveryAttempts != 2 || delivered[0].DesktopDeliveryRetryCount != 0 ||
		delivered[0].DesktopDeliveredAt == nil {
		t.Fatalf("delivered notification = %+v err=%v", delivered, err)
	}
	history := delivered[0].DesktopDeliveryHistory
	if len(history) != 2 || history[0].Outcome != "failed" || history[1].Outcome != "delivered" {
		t.Fatalf("delivery history = %+v, want failed then delivered", history)
	}
	pending, err := store.ListDesktopNotificationsPending(ctx, 10)
	if err != nil || len(pending) != 0 {
		t.Fatalf("delivered notification remained pending: %+v err=%v", pending, err)
	}

	if err := store.MarkNotificationsRead(ctx); err != nil {
		t.Fatal(err)
	}
	acknowledged, err := store.ListNotifications(ctx, 10)
	if err != nil || len(acknowledged) != 1 || acknowledged[0].DesktopDeliveryAcknowledgedAt == nil {
		t.Fatalf("notification acknowledgement was not persisted: %+v err=%v", acknowledged, err)
	}
}

func TestQueueDesktopNotificationUsesSchedulerTickTimestamp(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStore(filepath.Join(t.TempDir(), "notification-enqueue-clock.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	item, err := store.CreateNotification(ctx, "Scheduled", "Queued on tick", "info")
	if err != nil {
		t.Fatal(err)
	}
	tick := time.Now().UTC().Add(2 * time.Minute)
	if err := store.QueueDesktopNotificationAt(ctx, item.ID, "http://127.0.0.1:43170/plans", tick); err != nil {
		t.Fatal(err)
	}

	beforeTick, err := store.listDesktopNotificationsPendingAt(ctx, 10, tick.Add(-time.Second))
	if err != nil || len(beforeTick) != 0 {
		t.Fatalf("notification became pending before its scheduler tick: %+v err=%v", beforeTick, err)
	}
	atTick, err := store.listDesktopNotificationsPendingAt(ctx, 10, tick)
	if err != nil || len(atTick) != 1 || atTick[0].ID != item.ID {
		t.Fatalf("notification was not pending at its scheduler tick: %+v err=%v", atTick, err)
	}
	if atTick[0].DesktopActionURL != "http://127.0.0.1:43170/plans" {
		t.Fatalf("queued action URL = %q", atTick[0].DesktopActionURL)
	}
}

func TestInterruptedDesktopDeliveryBecomesRetryableAfterLeaseExpires(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStore(filepath.Join(t.TempDir(), "notification-lease.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	item, err := store.CreateNotification(ctx, "Interrupted", "Retry me", "warning")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.QueueDesktopNotification(ctx, item.ID, ""); err != nil {
		t.Fatal(err)
	}

	started := time.Now().UTC().Add(2 * time.Second)
	if err := store.BeginDesktopNotificationDelivery(ctx, item.ID, started); err != nil {
		t.Fatal(err)
	}
	recoveryAt := started.Add(2 * time.Minute)
	if err := store.BeginDesktopNotificationDelivery(ctx, item.ID, recoveryAt); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("stale lease recovery error = %v, want ErrInvalidTransition after scheduling retry", err)
	}
	interrupted, err := store.ListNotifications(ctx, 10)
	if err != nil || len(interrupted) != 1 || interrupted[0].DesktopDeliveryStatus != "failed" ||
		interrupted[0].DesktopDeliveryRetryCount != 1 || len(interrupted[0].DesktopDeliveryHistory) != 1 ||
		interrupted[0].DesktopDeliveryHistory[0].Outcome != "interrupted" {
		t.Fatalf("interrupted delivery state = %+v err=%v", interrupted, err)
	}

	beforeRetry, err := store.listDesktopNotificationsPendingAt(ctx, 10, recoveryAt.Add(desktopNotificationRetryDelay(1)-time.Second))
	if err != nil || len(beforeRetry) != 0 {
		t.Fatalf("interrupted delivery retried too early: %+v err=%v", beforeRetry, err)
	}
	retryAt := recoveryAt.Add(desktopNotificationRetryDelay(1) + time.Second)
	due, err := store.listDesktopNotificationsPendingAt(ctx, 10, retryAt)
	if err != nil || len(due) != 1 {
		t.Fatalf("interrupted delivery was not queued after lease recovery: %+v err=%v", due, err)
	}
	if err := store.BeginDesktopNotificationDelivery(ctx, item.ID, retryAt); err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteDesktopNotificationDelivery(ctx, item.ID, retryAt.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	recovered, err := store.ListNotifications(ctx, 10)
	if err != nil || len(recovered) != 1 || recovered[0].DesktopDeliveryStatus != "delivered" ||
		len(recovered[0].DesktopDeliveryHistory) != 2 ||
		recovered[0].DesktopDeliveryHistory[0].Outcome != "interrupted" ||
		recovered[0].DesktopDeliveryHistory[1].Outcome != "delivered" {
		t.Fatalf("recovered delivery history = %+v err=%v", recovered, err)
	}
}

func TestDesktopNotificationAutomaticRetriesStopAndManualRetryKeepsHistory(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStore(filepath.Join(t.TempDir(), "notification-manual-retry.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	item, err := store.CreateNotification(ctx, "Manual retry", "Keep each attempt", "warning")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.QueueDesktopNotification(ctx, item.ID, ""); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Add(2 * time.Second)
	for attempt := 1; attempt <= desktopNotificationMaxAutomaticRetries; attempt++ {
		if err := store.BeginDesktopNotificationDelivery(ctx, item.ID, now); err != nil {
			t.Fatalf("begin attempt %d: %v", attempt, err)
		}
		failedAt := now.Add(time.Second)
		if err := store.FailDesktopNotificationDelivery(ctx, item.ID, "temporary native adapter failure", failedAt); err != nil {
			t.Fatalf("fail attempt %d: %v", attempt, err)
		}
		now = failedAt.Add(desktopNotificationRetryDelay(attempt) + time.Second)
	}

	terminal, err := store.ListNotifications(ctx, 10)
	if err != nil || len(terminal) != 1 || terminal[0].DesktopDeliveryStatus != "failed" ||
		terminal[0].DesktopDeliveryRetryCount != desktopNotificationMaxAutomaticRetries ||
		terminal[0].DesktopDeliveryNextAttemptAt != nil ||
		len(terminal[0].DesktopDeliveryHistory) != desktopNotificationMaxAutomaticRetries {
		t.Fatalf("automatic retry terminal state = %+v err=%v", terminal, err)
	}
	none, err := store.listDesktopNotificationsPendingAt(ctx, 10, now.Add(24*time.Hour))
	if err != nil || len(none) != 0 {
		t.Fatalf("automatic retries did not stop at the limit: %+v err=%v", none, err)
	}

	manualAt := now.Add(time.Second)
	if err := store.RetryDesktopNotificationDelivery(ctx, item.ID, manualAt); err != nil {
		t.Fatal(err)
	}
	if err := store.BeginDesktopNotificationDelivery(ctx, item.ID, manualAt); err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteDesktopNotificationDelivery(ctx, item.ID, manualAt.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	final, err := store.ListNotifications(ctx, 10)
	if err != nil || len(final) != 1 || final[0].DesktopDeliveryStatus != "delivered" ||
		final[0].DesktopDeliveryAttempts != desktopNotificationMaxAutomaticRetries+1 ||
		final[0].DesktopDeliveryRetryCount != 0 ||
		len(final[0].DesktopDeliveryHistory) != desktopNotificationMaxAutomaticRetries+1 {
		t.Fatalf("manual retry result = %+v err=%v", final, err)
	}
	if final[0].DesktopDeliveryHistory[len(final[0].DesktopDeliveryHistory)-1].Outcome != "delivered" {
		t.Fatalf("manual retry history = %+v", final[0].DesktopDeliveryHistory)
	}
}

func TestManualDesktopNotificationRetryRejectsNonFailedAndUnknownRows(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStore(filepath.Join(t.TempDir(), "notification-invalid-retry.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	if err := store.RetryDesktopNotificationDelivery(ctx, "missing", time.Now().UTC()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("retry missing notification error = %v, want ErrNotFound", err)
	}
	item, err := store.CreateNotification(ctx, "Not failed", "", "info")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.QueueDesktopNotification(ctx, item.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := store.RetryDesktopNotificationDelivery(ctx, item.ID, time.Now().UTC()); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("retry queued notification error = %v, want ErrInvalidTransition", err)
	}
}
