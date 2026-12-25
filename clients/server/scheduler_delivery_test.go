package server

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"idios/internal/application"
	"idios/internal/config"
	"idios/internal/domain"
	"idios/internal/storage/sqlite"
)

func TestSchedulerStartupProcessesDueJobAndSendsNativeNotificationOnce(t *testing.T) {
	ctx := context.Background()
	t.Setenv("IDIOS_CONFIG", filepath.Join(t.TempDir(), "idios", "config.json"))
	cfg := config.DefaultAppConfig()
	cfg.Server.Host = "127.0.0.1"
	cfg.Server.Port = 43170
	cfg.Notifications.Enabled = true
	cfg.Notifications.PlanReminders.Enabled = false
	if err := config.SaveAppConfig(cfg); err != nil {
		t.Fatal(err)
	}

	store, err := sqlite.OpenStore(filepath.Join(t.TempDir(), "scheduler.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	due := time.Now().Add(-time.Minute)
	job, err := store.CreateScheduledJob(ctx, domain.ScheduledJob{
		Name: "Morning alarm", Description: "Start the day", ActionType: "custom-reminder",
		ScheduleType: domain.ScheduleOnce, NextRunAt: &due, Enabled: true, Notify: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	var delivered []string
	s := New(application.New(store), Options{Config: cfg})
	s.sendDesktopNotification = func(_ context.Context, title, body string) error {
		delivered = append(delivered, title+"|"+body)
		return nil
	}

	// Startup recovery and timer ticks share this exact path.
	s.processSchedulerTick(ctx, time.Now())
	if len(delivered) != 1 {
		t.Fatalf("native deliveries after due tick = %d, want exactly 1: %#v", len(delivered), delivered)
	}
	if delivered[0] != "IDIOS · "+job.Name+"|Start the day" {
		t.Fatalf("unexpected native notification: %q", delivered[0])
	}

	inbox, err := store.ListNotifications(ctx, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(inbox) != 1 || inbox[0].Title != job.Name || inbox[0].DesktopDeliveryStatus != "delivered" || inbox[0].DesktopDeliveryAttempts != 1 || inbox[0].DesktopDeliveredAt == nil {
		t.Fatalf("durable inbox entry/delivery state = %#v, want one delivered entry for %q", inbox, job.Name)
	}

	// The completed one-time job must not be emitted again on the next scheduler pass.
	s.processSchedulerTick(ctx, time.Now().Add(time.Minute))
	if len(delivered) != 1 {
		t.Fatalf("native notification was duplicated on a later tick: %#v", delivered)
	}
}

func TestSchedulerHonorsGlobalAndPerJobNotificationSwitches(t *testing.T) {
	for _, tc := range []struct {
		name       string
		global     bool
		jobNotify  bool
		wantInbox  int
		wantNative int
	}{
		{name: "global disabled", global: false, jobNotify: true, wantInbox: 0, wantNative: 0},
		{name: "job notify disabled", global: true, jobNotify: false, wantInbox: 0, wantNative: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			t.Setenv("IDIOS_CONFIG", filepath.Join(t.TempDir(), "idios", "config.json"))
			cfg := config.DefaultAppConfig()
			cfg.Notifications.Enabled = tc.global
			cfg.Notifications.PlanReminders.Enabled = false
			if err := config.SaveAppConfig(cfg); err != nil {
				t.Fatal(err)
			}
			store, err := sqlite.OpenStore(filepath.Join(t.TempDir(), "scheduler.sqlite3"))
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()

			due := time.Now().Add(-time.Minute)
			_, err = store.CreateScheduledJob(ctx, domain.ScheduledJob{
				Name: "Muted alarm", ActionType: "custom-reminder", ScheduleType: domain.ScheduleOnce,
				NextRunAt: &due, Enabled: true, Notify: tc.jobNotify,
			})
			if err != nil {
				t.Fatal(err)
			}

			calls := 0
			s := New(application.New(store), Options{Config: cfg})
			s.sendDesktopNotification = func(context.Context, string, string) error {
				calls++
				return nil
			}
			s.processSchedulerTick(ctx, time.Now())

			inbox, err := store.ListNotifications(ctx, 20)
			if err != nil {
				t.Fatal(err)
			}
			if len(inbox) != tc.wantInbox || calls != tc.wantNative {
				t.Fatalf("inbox=%d native=%d; want inbox=%d native=%d", len(inbox), calls, tc.wantInbox, tc.wantNative)
			}
		})
	}
}

func TestSchedulerKeepsInboxWhenNativeNotificationFails(t *testing.T) {
	ctx := context.Background()
	t.Setenv("IDIOS_CONFIG", filepath.Join(t.TempDir(), "idios", "config.json"))
	cfg := config.DefaultAppConfig()
	cfg.Notifications.Enabled = true
	cfg.Notifications.PlanReminders.Enabled = false
	if err := config.SaveAppConfig(cfg); err != nil {
		t.Fatal(err)
	}
	store, err := sqlite.OpenStore(filepath.Join(t.TempDir(), "scheduler.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	due := time.Now().Add(-time.Minute)
	_, err = store.CreateScheduledJob(ctx, domain.ScheduledJob{
		Name: "Offline toast", Description: "Still in inbox", ActionType: "custom-reminder",
		ScheduleType: domain.ScheduleOnce, NextRunAt: &due, Enabled: true, Notify: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	s := New(application.New(store), Options{Config: cfg})
	s.sendDesktopNotification = func(context.Context, string, string) error {
		return context.DeadlineExceeded
	}
	s.processSchedulerTick(ctx, time.Now())

	inbox, err := store.ListNotifications(ctx, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(inbox) != 1 || inbox[0].Body != "Still in inbox" {
		t.Fatalf("native failure lost durable inbox notification: %#v", inbox)
	}
}

func TestSchedulerRetriesFailedNativeNotificationAfterRestart(t *testing.T) {
	ctx := context.Background()
	t.Setenv("IDIOS_CONFIG", filepath.Join(t.TempDir(), "idios", "config.json"))
	cfg := config.DefaultAppConfig()
	cfg.Notifications.Enabled = true
	cfg.Notifications.PlanReminders.Enabled = false
	if err := config.SaveAppConfig(cfg); err != nil {
		t.Fatal(err)
	}
	store, err := sqlite.OpenStore(filepath.Join(t.TempDir(), "scheduler.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	due := time.Now().Add(-time.Minute)
	_, err = store.CreateScheduledJob(ctx, domain.ScheduledJob{
		Name: "Retry me", Description: "Retry after restart", ActionType: "custom-reminder",
		ScheduleType: domain.ScheduleOnce, NextRunAt: &due, Enabled: true, Notify: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	first := New(application.New(store), Options{Config: cfg})
	first.sendDesktopNotification = func(context.Context, string, string) error {
		return context.DeadlineExceeded
	}
	first.processSchedulerTick(ctx, time.Now())

	failed, err := store.ListNotifications(ctx, 20)
	if err != nil || len(failed) != 1 || failed[0].DesktopDeliveryStatus != "failed" || failed[0].DesktopDeliveryAttempts != 1 || failed[0].DesktopDeliveryError == "" {
		t.Fatalf("failed notification state was not persisted: items=%+v err=%v", failed, err)
	}

	// A fresh Server instance simulates a service restart while sharing the same SQLite DB.
	second := New(application.New(store), Options{Config: cfg})
	var delivered int
	second.sendDesktopNotification = func(_ context.Context, title, body string) error {
		delivered++
		if title != "IDIOS · Retry me" || body != "Retry after restart" {
			t.Fatalf("retried notification = %q / %q", title, body)
		}
		return nil
	}
	// Automatic retries use the persisted wall-clock backoff, not the scheduler tick's
	// supplied timestamp. Wait past the first 30-second retry delay before simulating
	// the restarted worker so this exercises the real delivery query.
	time.Sleep(31 * time.Second)
	second.processSchedulerTick(ctx, time.Now())
	if delivered != 1 {
		t.Fatalf("retried native deliveries = %d, want 1", delivered)
	}
	deliveredState, err := store.ListNotifications(ctx, 20)
	if err != nil || len(deliveredState) != 1 || deliveredState[0].DesktopDeliveryStatus != "delivered" || deliveredState[0].DesktopDeliveryAttempts != 2 || deliveredState[0].DesktopDeliveredAt == nil {
		t.Fatalf("successful retry state = %+v err=%v; want delivered after two attempts", deliveredState, err)
	}
}

func TestSchedulerDeliversPlanReminderWithPersistedActionURL(t *testing.T) {
	ctx := context.Background()
	t.Setenv("IDIOS_CONFIG", filepath.Join(t.TempDir(), "idios", "config.json"))
	cfg := config.DefaultAppConfig()
	cfg.Server.Port = 43170
	cfg.Notifications.Enabled = true
	cfg.Notifications.PlanReminders.Enabled = true
	cfg.Notifications.PlanReminders.DesktopEnabled = true
	cfg.Notifications.PlanReminders.MorningTime = "08:00"
	cfg.Notifications.PlanReminders.MiddayTime = "23:59"
	cfg.Notifications.PlanReminders.EveningTime = "23:59"
	cfg.Notifications.QuoteReminders.Enabled = false
	if err := config.SaveAppConfig(cfg); err != nil {
		t.Fatal(err)
	}

	store, err := sqlite.OpenStore(filepath.Join(t.TempDir(), "plan-reminder-delivery.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	current := time.Now()
	now := time.Date(current.Year(), current.Month(), current.Day(), 12, 0, 0, 0, time.Local)
	date := now.Format("2006-01-02")
	_, err = store.CreatePlan(ctx, domain.Plan{Title: "Today's work", PlanDate: date, CreatedAt: now, UpdatedAt: now}, []string{"Finish tests"})
	if err != nil { t.Fatal(err) }

	var deliveredURL string
	s := New(application.New(store), Options{Config: cfg})
	s.sendDesktopNotificationWithAction = func(_ context.Context, title, body, actionURL string) error {
		if title == "" || body == "" {
			t.Fatalf("plan reminder content is empty: %q / %q", title, body)
		}
		deliveredURL = actionURL
		return nil
	}
	s.processSchedulerTick(ctx, now)
	if deliveredURL != "http://127.0.0.1:43170/plans?date="+date {
		t.Fatalf("plan reminder action URL = %q", deliveredURL)
	}
	items, err := store.ListNotifications(ctx, 10)
	if err != nil || len(items) != 1 || items[0].DesktopDeliveryStatus != "delivered" || items[0].DesktopDeliveryAttempts != 1 {
		t.Fatalf("plan reminder delivery state = %+v err=%v", items, err)
	}
}
