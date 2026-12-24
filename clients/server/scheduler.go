package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"idios/internal/desktopnotify"
	"idios/internal/diagnostics"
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

	// Scheduled jobs are due-time work, not background polling. Check them on every
	// scheduler tick so an integration polling preference cannot delay an alarm.
	var previous map[string]struct{}
	if cfg.Notifications.Enabled {
		previous = s.notificationSnapshot(ctx)
	}
	if _, err := s.app.ProcessDueJobs(ctx, now, cfg.Notifications.Enabled); err != nil {
		diagnostics.Write("ERROR", "process scheduled reminders: "+err.Error(), s.debugEnabled())
	}
	if cfg.Notifications.Enabled {
		// Also retry notifications left in the durable outbox by an earlier OS failure.
		s.deliverNewNotifications(ctx, previous)
	}
	if cfg.Notifications.Enabled && cfg.Notifications.PlanReminders.Enabled {
		if period := duePlanReminderPeriod(now, cfg.Notifications.PlanReminders); period != "" {
			date := now.Format("2006-01-02")
			item, err := s.app.CreatePlanReminder(ctx, date, period, now)
			if err == nil && item != nil && cfg.Notifications.PlanReminders.DesktopEnabled {
				actionURL := fmt.Sprintf("http://127.0.0.1:%d/plans?date=%s", cfg.Server.Port, date)
				if sendErr := desktopnotify.SendWithAction(ctx, "IDIOS · "+item.Title, item.Body, actionURL); sendErr != nil {
					diagnostics.Write("WARN", "native plan reminder notification failed: "+sendErr.Error(), s.debugEnabled())
				}
			}
		}
	}
	if reminders.Due(cfg.Notifications.QuoteReminders, now) {
		s.processQuoteReminder(ctx, now)
	}
}

// notificationSnapshot records the inbox IDs before a due-job pass. This keeps native
// delivery limited to notifications created by that pass (and respects per-job notify flags).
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

type pendingNativeNotification struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

// deliverNewNotifications retries the durable native-delivery outbox and adds notifications
// created by the current due-job pass. A failed OS notification remains queued across restarts.
func (s *Server) deliverNewNotifications(ctx context.Context, previous map[string]struct{}) {
	pending := make([]pendingNativeNotification, 0)
	raw, err := s.app.GetAppSetting(ctx, pendingNativeNotificationsSetting)
	if err != nil {
		diagnostics.Write("WARN", "load pending native notifications: "+err.Error(), s.debugEnabled())
	} else if strings.TrimSpace(raw) != "" {
		if decodeErr := json.Unmarshal([]byte(raw), &pending); decodeErr != nil {
			diagnostics.Write("ERROR", "decode pending native notifications: "+decodeErr.Error(), s.debugEnabled())
			pending = nil
		}
	}

	seen := make(map[string]struct{}, len(pending))
	for _, item := range pending {
		seen[item.ID] = struct{}{}
	}
	if previous != nil {
		items, listErr := s.app.ListNotifications(ctx, 500)
		if listErr != nil {
			diagnostics.Write("ERROR", "load scheduled notifications for desktop delivery: "+listErr.Error(), s.debugEnabled())
		} else {
			for _, item := range items {
				if _, existed := previous[item.ID]; existed {
					continue
				}
				if _, queued := seen[item.ID]; queued {
					continue
				}
				pending = append(pending, pendingNativeNotification{
					ID: item.ID, Title: compactNativeNotificationText("IDIOS · "+item.Title, 100), Body: compactNativeNotificationText(item.Body, 400),
				})
				seen[item.ID] = struct{}{}
			}
		}
	}

	if s.sendDesktopNotification == nil {
		return
	}
	remaining := make([]pendingNativeNotification, 0, len(pending))
	for _, item := range pending {
		if err := s.sendDesktopNotification(ctx, item.Title, item.Body); err != nil {
			diagnostics.Write("WARN", "native reminder notification failed: "+err.Error(), s.debugEnabled())
			remaining = append(remaining, item)
		}
	}
	encoded, err := json.Marshal(remaining)
	if err != nil {
		diagnostics.Write("ERROR", "encode pending native notifications: "+err.Error(), s.debugEnabled())
		return
	}
	if err := s.app.SetAppSetting(ctx, pendingNativeNotificationsSetting, string(encoded)); err != nil {
		diagnostics.Write("ERROR", "save pending native notifications: "+err.Error(), s.debugEnabled())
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

