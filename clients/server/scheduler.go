package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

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
	if ctx.Err() != nil { return }
	s.refreshConfig()
	s.mu.RLock()
	cfg := s.cfg
	s.mu.RUnlock()

	// Generate every reminder source first; a single durable queue drains all of them.
	if _, err := s.app.ProcessDueJobs(ctx, now, cfg.Notifications.Enabled); err != nil {
		diagnostics.Write("ERROR", "process scheduled reminders: "+err.Error(), s.debugEnabled())
	}
	if cfg.Notifications.Enabled && cfg.Notifications.PlanReminders.Enabled {
		if period := duePlanReminderPeriod(now, cfg.Notifications.PlanReminders); period != "" {
			date := now.Format("2006-01-02")
			actionURL := ""
			if cfg.Notifications.PlanReminders.DesktopEnabled {
				actionURL = fmt.Sprintf("http://127.0.0.1:%d/plans?date=%s", cfg.Server.Port, date)
			}
			if _, err := s.app.CreatePlanReminder(ctx, date, period, now,
				cfg.Notifications.PlanReminders.DesktopEnabled, actionURL); err != nil {
				diagnostics.Write("WARN", "create plan reminder: "+err.Error(), s.debugEnabled())
			}
		}
	}
	if reminders.Due(cfg.Notifications.QuoteReminders, now) {
		s.processQuoteReminder(ctx, now)
	}
	s.deliverPendingNativeNotifications(ctx, now)
}

const pendingNativeNotificationsSetting = "notifications.native_pending.v1"

type pendingNativeNotification struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

// migrateLegacyNativeNotifications transfers the old JSON queue without creating duplicate inbox rows.
func (s *Server) migrateLegacyNativeNotifications(ctx context.Context) {
	raw, err := s.app.GetAppSetting(ctx, pendingNativeNotificationsSetting)
	if err != nil {
		diagnostics.Write("WARN", "load legacy native notification queue: "+err.Error(), s.debugEnabled())
		return
	}
	if strings.TrimSpace(raw) == "" || strings.TrimSpace(raw) == "[]" { return }
	var pending []pendingNativeNotification
	if err := json.Unmarshal([]byte(raw), &pending); err != nil {
		diagnostics.Write("ERROR", "decode legacy native notification queue: "+err.Error(), s.debugEnabled())
		return
	}
	for _, item := range pending {
		if err := s.app.EnqueueExistingNativeNotification(ctx, item.ID, item.Title, item.Body); err != nil {
			diagnostics.Write("WARN", "migrate legacy native notification "+item.ID+": "+err.Error(), s.debugEnabled())
			return
		}
	}
	if err := s.app.SetAppSetting(ctx, pendingNativeNotificationsSetting, "[]"); err != nil {
		diagnostics.Write("WARN", "clear migrated native notification queue: "+err.Error(), s.debugEnabled())
	}
}

// deliverPendingNativeNotifications sends claimed deliveries and records every attempt outcome.
func (s *Server) deliverPendingNativeNotifications(ctx context.Context, now time.Time) {
	if s.sendDesktopNotification == nil && s.sendDesktopNotificationWithAction == nil { return }
	pending, err := s.app.ClaimNativeNotificationDeliveries(ctx, now, 16)
	if err != nil {
		diagnostics.Write("ERROR", "claim native notification deliveries: "+err.Error(), s.debugEnabled())
		return
	}
	for _, item := range pending {
		title := item.Title
		if item.SourceType != "legacy" {
			title = "IDIOS · " + title
		}
		title = compactNativeNotificationText(title, 100)
		body := compactNativeNotificationText(item.Body, 400)
		var sendErr error
		switch {
		case item.ActionURL != "" && s.sendDesktopNotificationWithAction != nil:
			sendErr = s.sendDesktopNotificationWithAction(ctx, title, body, item.ActionURL)
		case s.sendDesktopNotification != nil:
			sendErr = s.sendDesktopNotification(ctx, title, body)
		case s.sendDesktopNotificationWithAction != nil:
			sendErr = s.sendDesktopNotificationWithAction(ctx, title, body, item.ActionURL)
		}
		errorMessage := ""
		if sendErr != nil {
			errorMessage = sendErr.Error()
			diagnostics.Write("WARN", "native notification delivery "+item.ID+" failed: "+errorMessage, s.debugEnabled())
		}
		if err := s.app.CompleteNativeNotificationDelivery(ctx, item.ID, item.CurrentAttemptID, errorMessage, now); err != nil {
			diagnostics.Write("ERROR", "complete native notification delivery "+item.ID+": "+err.Error(), s.debugEnabled())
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

