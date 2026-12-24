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
	if len(inbox) != 1 || inbox[0].Title != job.Name {
		t.Fatalf("durable inbox entry = %#v, want one entry for %q", inbox, job.Name)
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
