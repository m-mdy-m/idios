package sqlite

import (
	"context"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSchedulerLeaseHasOneOwnerAcrossSQLiteConnections(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "scheduler-lease.sqlite3")
	first, err := OpenStore(path)
	if err != nil { t.Fatal(err) }
	defer first.Close()
	second, err := OpenStore(path)
	if err != nil { t.Fatal(err) }
	defer second.Close()

	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	acquired, err := first.TryAcquireSchedulerLease(ctx, "scheduler", "process-a", now, now.Add(45*time.Second))
	if err != nil || !acquired { t.Fatalf("first process acquired=%v err=%v", acquired, err) }

	acquired, err = second.TryAcquireSchedulerLease(ctx, "scheduler", "process-b", now.Add(time.Second), now.Add(46*time.Second))
	if err != nil || acquired { t.Fatalf("second process acquired live lease=%v err=%v; want false", acquired, err) }

	renewed, err := second.RenewSchedulerLease(ctx, "scheduler", "process-b", now.Add(2*time.Second), now.Add(time.Minute))
	if err != nil || renewed { t.Fatalf("wrong owner renewed lease=%v err=%v", renewed, err) }
	if err := second.ReleaseSchedulerLease(ctx, "scheduler", "process-b"); err != nil { t.Fatal(err) }
	acquired, err = second.TryAcquireSchedulerLease(ctx, "scheduler", "process-b", now.Add(3*time.Second), now.Add(time.Minute))
	if err != nil || acquired { t.Fatalf("wrong owner acquired after release attempt=%v err=%v", acquired, err) }

	acquired, err = second.TryAcquireSchedulerLease(ctx, "scheduler", "process-b", now.Add(46*time.Second), now.Add(91*time.Second))
	if err != nil || !acquired { t.Fatalf("takeover after expiry acquired=%v err=%v", acquired, err) }
	renewed, err = first.RenewSchedulerLease(ctx, "scheduler", "process-a", now.Add(47*time.Second), now.Add(92*time.Second))
	if err != nil || renewed { t.Fatalf("old owner renewed after takeover=%v err=%v", renewed, err) }
	if err := first.ReleaseSchedulerLease(ctx, "scheduler", "process-a"); err != nil { t.Fatal(err) }
	acquired, err = first.TryAcquireSchedulerLease(ctx, "scheduler", "process-a", now.Add(48*time.Second), now.Add(93*time.Second))
	if err != nil || acquired { t.Fatalf("old owner deleted successor lease: acquired=%v err=%v", acquired, err) }

	if err := second.ReleaseSchedulerLease(ctx, "scheduler", "process-b"); err != nil { t.Fatal(err) }
	acquired, err = first.TryAcquireSchedulerLease(ctx, "scheduler", "process-a", now.Add(49*time.Second), now.Add(94*time.Second))
	if err != nil || !acquired { t.Fatalf("acquire after owner release=%v err=%v", acquired, err) }
}

func TestConcurrentSchedulerLeaseAcquisitionHasSingleWinner(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "scheduler-race.sqlite3")
	stores := make([]*Store, 6)
	for i := range stores {
		store, err := OpenStore(path)
		if err != nil { t.Fatal(err) }
		stores[i] = store
		defer store.Close()
	}
	now := time.Now().UTC()
	var winners atomic.Int32
	var wait sync.WaitGroup
	for i, store := range stores {
		wait.Add(1)
		go func(i int, store *Store) {
			defer wait.Done()
			ok, err := store.TryAcquireSchedulerLease(ctx, "scheduler", string(rune('a'+i)), now, now.Add(time.Minute))
			if err != nil { t.Errorf("process %d: %v", i, err); return }
			if ok { winners.Add(1) }
		}(i, store)
	}
	wait.Wait()
	if got := winners.Load(); got != 1 { t.Fatalf("scheduler lease winners = %d, want exactly one", got) }
}
