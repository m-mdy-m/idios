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
	first := New(application.New(firstStore), Options{Config: cfg, DBPath: path})
	secondApp := application.New(secondStore)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		first.runScheduler(ctx)
	}()

	deadline := time.Now().Add(3 * time.Second)
	owned := false
	for time.Now().Before(deadline) {
		now := time.Now().UTC()
		acquired, err := secondApp.TryAcquireSchedulerLease(ctx, schedulerLeaseKey, "lease-probe", now, now.Add(schedulerLeaseTTL))
		if err != nil { t.Fatal(err) }
		if !acquired {
			owned = true
			break
		}
		if err := secondApp.ReleaseSchedulerLease(ctx, schedulerLeaseKey, "lease-probe"); err != nil { t.Fatal(err) }
		time.Sleep(20 * time.Millisecond)
	}
	if !owned {
		cancel()
		<-done
		t.Fatal("server scheduler did not acquire the shared lease")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("scheduler did not stop and release its lease")
	}

	now := time.Now().UTC()
	acquired, err := secondApp.TryAcquireSchedulerLease(context.Background(), schedulerLeaseKey, "process-b", now, now.Add(schedulerLeaseTTL))
	if err != nil || !acquired {
		t.Fatalf("successor could not acquire lease after scheduler shutdown: acquired=%v err=%v", acquired, err)
	}
	if err := secondApp.ReleaseSchedulerLease(context.Background(), schedulerLeaseKey, "process-b"); err != nil { t.Fatal(err) }
}
