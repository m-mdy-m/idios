package server

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"idios/internal/application"
	"idios/internal/config"
	"idios/internal/storage/sqlite"
)

func TestSchedulerReleasesDatabaseLeaseOnShutdown(t *testing.T) {
	t.Setenv("IDIOS_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	path := filepath.Join(t.TempDir(), "shared.sqlite3")
	firstStore, err := sqlite.OpenStore(path)
	if err != nil { t.Fatal(err) }
	defer firstStore.Close()
	secondStore, err := sqlite.OpenStore(path)
	if err != nil { t.Fatal(err) }
	defer secondStore.Close()

	cfg := config.DefaultAppConfig()
	firstApp := application.New(firstStore)
	first := New(firstApp, Options{Config: cfg, DBPath: path})
	secondApp := application.New(secondStore)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Seed the process identity so the test is deterministic: runScheduler must renew
	// this lease rather than racing the test's contender for initial ownership.
	now := time.Now().UTC()
	acquired, err := firstApp.TryAcquireSchedulerLease(ctx, schedulerLeaseKey, first.schedulerOwnerID, now, now.Add(schedulerLeaseTTL))
	if err != nil || !acquired { t.Fatalf("seed scheduler lease acquired=%v err=%v", acquired, err) }

	done := make(chan struct{})
	go func() {
		defer close(done)
		first.runScheduler(ctx)
	}()
	time.Sleep(100 * time.Millisecond)

	competing, err := secondApp.TryAcquireSchedulerLease(ctx, schedulerLeaseKey, "process-b", time.Now().UTC(), time.Now().UTC().Add(schedulerLeaseTTL))
	if err != nil || competing { t.Fatalf("second scheduler acquired active lease=%v err=%v", competing, err) }

	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("scheduler did not stop and release its lease")
	}

	now = time.Now().UTC()
	acquired, err = secondApp.TryAcquireSchedulerLease(context.Background(), schedulerLeaseKey, "process-b", now, now.Add(schedulerLeaseTTL))
	if err != nil || !acquired {
		t.Fatalf("successor could not acquire lease after scheduler shutdown: acquired=%v err=%v", acquired, err)
	}
	if err := secondApp.ReleaseSchedulerLease(context.Background(), schedulerLeaseKey, "process-b"); err != nil { t.Fatal(err) }
}
