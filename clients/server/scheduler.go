package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"idios/internal/diagnostics"
	"idios/internal/domain"
	"idios/internal/reminders"
)

const (
	schedulerLeaseKey                = "scheduler"
	schedulerLeaseTTL                = 45 * time.Second
	schedulerLeaseRetryInterval      = 10 * time.Second
	schedulerLeaseHeartbeatInterval  = 10 * time.Second
)

func (s *Server) runScheduler(ctx context.Context) {
	for ctx.Err() == nil {
		now := time.Now().UTC()
		acquired, err := s.app.TryAcquireSchedulerLease(ctx, schedulerLeaseKey, s.schedulerOwnerID, now, now.Add(schedulerLeaseTTL))
		if err != nil {
			diagnostics.Write("WARN", "acquire scheduler lease: "+err.Error(), s.debugEnabled())
			if !waitForSchedulerLeaseRetry(ctx) { return }
			continue
		}
		if !acquired {
			if !waitForSchedulerLeaseRetry(ctx) { return }
			continue
		}

		// The owner starts a heartbeat independently from reminder processing. This keeps a
		// slow provider/OS notification call from allowing a second process to claim the lease.
		leaseCtx, cancelLease := context.WithCancel(ctx)
		heartbeatDone := make(chan struct{})
		go s.heartbeatSchedulerLease(leaseCtx, cancelLease, heartbeatDone)

		s.processSchedulerTick(leaseCtx, time.Now())
		ticker := time.NewTicker(15 * time.Second)
		owned := true
		for owned {
			select {
			case <-leaseCtx.Done():
				owned = false
			case now := <-ticker.C:
				s.processSchedulerTick(leaseCtx, now)
			}
		}
		ticker.Stop()
		cancelLease()
		<-heartbeatDone

		releaseCtx, releaseCancel := context.WithTimeout(context.Background(), 3*time.Second)
		if err := s.app.ReleaseSchedulerLease(releaseCtx, schedulerLeaseKey, s.schedulerOwnerID); err != nil {
			diagnostics.Write("WARN", "release scheduler lease: "+err.Error(), s.debugEnabled())
		}
		releaseCancel()
		if ctx.Err() != nil { return }
		// The lease was lost or expired. Re-enter the acquisition loop instead of allowing
		// this process to continue scheduled work as an unowned secondary instance.
	}
}

func (s *Server) heartbeatSchedulerLease(ctx context.Context, cancel context.CancelFunc, done chan<- struct{}) {
	defer close(done)
	ticker := time.NewTicker(schedulerLeaseHeartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			renewed, err := s.app.RenewSchedulerLease(ctx, schedulerLeaseKey, s.schedulerOwnerID, now.UTC(), now.UTC().Add(schedulerLeaseTTL))
			if err != nil {
				diagnostics.Write("WARN", "renew scheduler lease: "+err.Error(), s.debugEnabled())
				cancel()
				return
			}
			if !renewed {
				diagnostics.Write("WARN", "scheduler lease ownership was lost; pausing scheduled work", s.debugEnabled())
				cancel()
				return
			}
		}
	}
}

func waitForSchedulerLeaseRetry(ctx context.Context) bool {
	timer := time.NewTimer(schedulerLeaseRetryInterval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return ctx.Err() == nil
	}
}

// processSchedulerTick runs all time-based work once. Keeping the work in one function makes
// startup recovery and periodic scheduling follow exactly the same delivery path.
func (s *Server) processSchedulerTick(ctx context.Context, now time.Time) {
	if ctx.Err() != nil {
		return
	}
	s.refreshConfig()
	s.mu.RLock()
	cfg := s.cfg
	s.mu.RUnlock()
	var previous map[string]struct{}
	if cfg.Notifications.Enabled {
		previous = s.notificationSnapshot(ctx)
	}
	if _, err := s.app.ProcessDueJobs(ctx, now, cfg.Notifications.Enabled); err != nil {
		diagnostics.Write("ERROR", "process scheduled reminders: "+err.Error(), s.debugEnabled())
	}
	if cfg.Notifications.Enabled {
		s.queueNewNotifications(ctx, previous, now)
	}
	if cfg.Notifications.Enabled && cfg.Notifications.PlanReminders.Enabled {
		if period := duePlanReminderPeriod(now, cfg.Notifications.PlanReminders); period != "" {
			date := now.Format("2006-01-02")
			item, err := s.app.CreatePlanReminder(ctx, date, period, now)
			if err != nil {
				diagnostics.Write("WARN", "create plan reminder: "+err.Error(), s.debugEnabled())
			} else if item != nil && cfg.Notifications.PlanReminders.DesktopEnabled {
				actionURL := fmt.Sprintf("http://127.0.0.1:%d/plans?date=%s", cfg.Server.Port, date)
				if err := s.app.QueueDesktopNotificationAt(ctx, item.ID, actionURL, now); err != nil {
					diagnostics.Write("WARN", "queue native plan reminder: "+err.Error(), s.debugEnabled())
				}
			}
		}
	}
	if reminders.Due(cfg.Notifications.QuoteReminders, now) {
		s.processQuoteReminder(ctx, now)
	}
	if cfg.Notifications.Enabled { s.deliverPendingNativeNotificationsAt(ctx, now) }
}

// notificationSnapshot identifies inbox records created by the current scheduled-job pass.
// Only those notifications are queued for desktop delivery; older records are not sent retroactively.
func (s *Server) notificationSnapshot(ctx context.Context) map[string]struct{} {
	items, err := s.app.ListNotifications(ctx, 500)
	if err != nil {
		diagnostics.Write("WARN", "snapshot scheduled notifications: "+err.Error(), s.debugEnabled())
		return nil
	}
	ids := make(map[string]struct{}, len(items))
	for _, item := range items {
		ids[item.ID] = struct{}{}
	}
	return ids
}

const pendingNativeNotificationsSetting = "notifications.native_pending.v1"
type pendingNativeNotification struct { ID string `json:"id"`; Title string `json:"title"`; Body string `json:"body"` }

// queueNewNotifications moves only records produced by this scheduler pass into the SQLite delivery state machine.
func (s *Server) queueNewNotifications(ctx context.Context, previous map[string]struct{}, now time.Time) {
	if previous == nil {
		return
	}
	items, err := s.app.ListNotifications(ctx, 500)
	if err != nil {
		diagnostics.Write("ERROR", "load scheduled notifications for desktop delivery: "+err.Error(), s.debugEnabled())
		return
	}
	for _, item := range items {
		if _, existed := previous[item.ID]; existed {
			continue
		}
		if err := s.app.QueueDesktopNotificationAt(ctx, item.ID, "", now); err != nil {
			diagnostics.Write("WARN", "queue native notification: "+err.Error(), s.debugEnabled())
		}
	}
}

// migrateLegacyNativeNotificationQueue imports the v1 JSON outbox into per-notification SQLite states.
// The legacy setting is cleared only after all referenced records have been queued successfully.
func (s *Server) migrateLegacyNativeNotificationQueue(ctx context.Context, now time.Time) {
	raw, err := s.app.GetAppSetting(ctx, pendingNativeNotificationsSetting)
	if err != nil || strings.TrimSpace(raw) == "" || strings.TrimSpace(raw) == "[]" {
		return
	}
	var legacy []pendingNativeNotification
	if err := json.Unmarshal([]byte(raw), &legacy); err != nil {
		diagnostics.Write("ERROR", "decode legacy native notification queue: "+err.Error(), s.debugEnabled())
		return
	}
	for _, item := range legacy {
		if item.ID == "" {
			continue
		}
		if err := s.app.QueueDesktopNotificationAt(ctx, item.ID, "", now); err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				diagnostics.Write("WARN", "discard legacy native notification for deleted inbox item: "+item.ID, s.debugEnabled())
				continue
			}
			diagnostics.Write("WARN", "migrate legacy native notification: "+err.Error(), s.debugEnabled())
			return
		}
	}
	if err := s.app.SetAppSetting(ctx, pendingNativeNotificationsSetting, "[]"); err != nil {
		diagnostics.Write("ERROR", "clear migrated native notification queue: "+err.Error(), s.debugEnabled())
	}
}

// deliverPendingNativeNotifications records attempt, success and failure for each inbox notification.
// A stale 'delivering' lease is retried after one minute if the server stopped during delivery.
func (s *Server) deliverPendingNativeNotifications(ctx context.Context) {
	s.deliverPendingNativeNotificationsAt(ctx, time.Now())
}

// deliverPendingNativeNotificationsAt uses the scheduler tick time for retry eligibility.
// This keeps delayed retries deterministic when the scheduler is replayed or tested with
// a logical clock, while attempt completion/failure timestamps still use wall-clock time.
func (s *Server) deliverPendingNativeNotificationsAt(ctx context.Context, now time.Time) {
	if now.IsZero() {
		now = time.Now()
	}
	now = now.UTC()
	// QueueDesktopNotification persists its enqueue timestamp using wall-clock time.
	// A scheduler tick captured just before that write can otherwise miss the item
	// by a few milliseconds. Clamp old ticks forward to wall time while preserving
	// deliberately advanced logical ticks used for retry recovery and deterministic tests.
	if wallNow := time.Now().UTC(); now.Before(wallNow) {
		now = wallNow
	}
	s.migrateLegacyNativeNotificationQueue(ctx, now)
	pending, err := s.app.ListDesktopNotificationsPendingAt(ctx, 200, now)
	if err != nil {
		diagnostics.Write("WARN", "load native notification queue: "+err.Error(), s.debugEnabled())
		return
	}
	for _, item := range pending {
		if ctx.Err() != nil {
			return
		}
		attemptedAt := now
		if err := s.app.BeginDesktopNotificationDelivery(ctx, item.ID, attemptedAt); err != nil {
			diagnostics.Write("WARN", "begin native notification delivery: "+err.Error(), s.debugEnabled())
			continue
		}
		title := compactNativeNotificationText("IDIOS · "+item.Title, 100)
		body := compactNativeNotificationText(item.Body, 400)
		var sendErr error
		if item.DesktopActionURL != "" && s.sendDesktopNotificationWithAction != nil {
			sendErr = s.sendDesktopNotificationWithAction(ctx, title, body, item.DesktopActionURL)
		} else if s.sendDesktopNotification != nil {
			sendErr = s.sendDesktopNotification(ctx, title, body)
		} else {
			sendErr = fmt.Errorf("native desktop notification adapter is unavailable")
		}
		// Keep persisted delivery timestamps monotonic when a test or recovery pass advances
		// the scheduler's logical clock beyond wall-clock time.
		finishedAt := time.Now().UTC()
		if finishedAt.Before(now) {
			finishedAt = now
		}
		if sendErr != nil {
			diagnostics.Write("WARN", "native notification delivery failed: "+sendErr.Error(), s.debugEnabled())
			if err := s.app.FailDesktopNotificationDelivery(ctx, item.ID, sendErr.Error(), finishedAt); err != nil {
				diagnostics.Write("ERROR", "persist native notification failure: "+err.Error(), s.debugEnabled())
			}
			continue
		}
		if err := s.app.CompleteDesktopNotificationDelivery(ctx, item.ID, finishedAt); err != nil {
			diagnostics.Write("ERROR", "persist native notification success: "+err.Error(), s.debugEnabled())
		}
	}
}
func compactNativeNotificationText(value string, maxRunes int) string {
	value = strings.Join(strings.Fields(value), " ")
	runes := []rune(value)
	if maxRunes > 0 && len(runes) > maxRunes {
		return string(runes[:maxRunes-1]) + "…"
	}
	return value
}

