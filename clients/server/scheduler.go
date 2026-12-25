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

func (s *Server) runScheduler(ctx context.Context) {
	// Process overdue work immediately on startup. Otherwise a reminder whose due time
	// passed while IDIOS was stopped waits for the first ticker event unnecessarily.
	s.processSchedulerTick(ctx, time.Now())

	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			s.processSchedulerTick(ctx, now)
		}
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
		s.queueNewNotifications(ctx, previous)
	}
	if cfg.Notifications.Enabled && cfg.Notifications.PlanReminders.Enabled {
		if period := duePlanReminderPeriod(now, cfg.Notifications.PlanReminders); period != "" {
			date := now.Format("2006-01-02")
			item, err := s.app.CreatePlanReminder(ctx, date, period, now)
			if err != nil {
				diagnostics.Write("WARN", "create plan reminder: "+err.Error(), s.debugEnabled())
			} else if item != nil && cfg.Notifications.PlanReminders.DesktopEnabled {
				actionURL := fmt.Sprintf("http://127.0.0.1:%d/plans?date=%s", cfg.Server.Port, date)
				if err := s.app.QueueDesktopNotification(ctx, item.ID, actionURL); err != nil {
					diagnostics.Write("WARN", "queue native plan reminder: "+err.Error(), s.debugEnabled())
				}
			}
		}
	}
	if reminders.Due(cfg.Notifications.QuoteReminders, now) {
		s.processQuoteReminder(ctx, now)
	}
	if cfg.Notifications.Enabled { s.deliverPendingNativeNotifications(ctx) }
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
func (s *Server) queueNewNotifications(ctx context.Context, previous map[string]struct{}) {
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
		if err := s.app.QueueDesktopNotification(ctx, item.ID, ""); err != nil {
			diagnostics.Write("WARN", "queue native notification: "+err.Error(), s.debugEnabled())
		}
	}
}

// migrateLegacyNativeNotificationQueue imports the v1 JSON outbox into per-notification SQLite states.
// The legacy setting is cleared only after all referenced records have been queued successfully.
func (s *Server) migrateLegacyNativeNotificationQueue(ctx context.Context) {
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
		if err := s.app.QueueDesktopNotification(ctx, item.ID, ""); err != nil {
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
	s.migrateLegacyNativeNotificationQueue(ctx)
	pending, err := s.app.ListDesktopNotificationsPending(ctx, 200)
	if err != nil {
		diagnostics.Write("WARN", "load native notification queue: "+err.Error(), s.debugEnabled())
		return
	}
	for _, item := range pending {
		if ctx.Err() != nil {
			return
		}
		attemptedAt := time.Now().UTC()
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
		if sendErr != nil {
			diagnostics.Write("WARN", "native notification delivery failed: "+sendErr.Error(), s.debugEnabled())
			if err := s.app.FailDesktopNotificationDelivery(ctx, item.ID, sendErr.Error(), time.Now().UTC()); err != nil {
				diagnostics.Write("ERROR", "persist native notification failure: "+err.Error(), s.debugEnabled())
			}
			continue
		}
		if err := s.app.CompleteDesktopNotificationDelivery(ctx, item.ID, time.Now().UTC()); err != nil {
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

