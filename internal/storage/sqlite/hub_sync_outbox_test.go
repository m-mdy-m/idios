package sqlite

import (
	"context"
	"errors"
	"testing"
	"time"

	"idios/internal/domain"
)

func TestHubSyncOutboxIsDurableIdempotentAndIndependentOfProviderLinks(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStore(":memory:")
	if err != nil { t.Fatal(err) }
	defer store.Close()

	connection, err := store.SaveHubConnection(ctx, domain.HubConnection{
		Provider: domain.RepositoryProviderGitHub, Host: "https://github.com",
		AccountID: "account-1", AccountName: "developer", CredentialCiphertext: "encrypted",
	})
	if err != nil { t.Fatal(err) }
	repository, err := store.UpsertHubRepository(ctx, domain.HubRepository{
		ConnectionID: connection.ID, Provider: connection.Provider, Host: connection.Host,
		ExternalID: "42", Namespace: "owner", Name: "repo", FullPath: "owner/repo",
		WebURL: "https://github.com/owner/repo", CloneURL: "https://github.com/owner/repo.git",
		RepositoryType: "git", SyncState: "ok",
	})
	if err != nil { t.Fatal(err) }

	push, err := store.EnqueueHubSyncOperation(ctx, domain.HubSyncOperation{
		Type: domain.HubSyncPushBranch, IdempotencyKey: "client-action:push",
		LocalRepositoryID: "local-repository-1", HubRepositoryID: repository.ID,
		ConnectionID: connection.ID, Provider: connection.Provider, Host: connection.Host,
		ExternalID: repository.ExternalID, FullPath: repository.FullPath, CloneURL: repository.CloneURL,
		LocalBranch: "feature/offline", RemoteBranch: "feature/offline",
	})
	if err != nil { t.Fatal(err) }
	repeated, err := store.EnqueueHubSyncOperation(ctx, domain.HubSyncOperation{
		Type: domain.HubSyncPushBranch, IdempotencyKey: "client-action:push",
		LocalRepositoryID: "local-repository-1", HubRepositoryID: repository.ID,
		ConnectionID: connection.ID, Provider: connection.Provider, Host: connection.Host,
		ExternalID: repository.ExternalID, FullPath: repository.FullPath, CloneURL: repository.CloneURL,
		LocalBranch: "feature/offline", RemoteBranch: "feature/offline",
	})
	if err != nil { t.Fatal(err) }
	if repeated.ID != push.ID { t.Fatalf("idempotent enqueue created duplicate rows: %s vs %s", repeated.ID, push.ID) }

	conflictingRequest := domain.HubSyncOperation{
		Type: domain.HubSyncPushBranch, IdempotencyKey: "client-action:push",
		LocalRepositoryID: "local-repository-1", HubRepositoryID: repository.ID,
		ConnectionID: connection.ID, Provider: connection.Provider, Host: connection.Host,
		ExternalID: repository.ExternalID, FullPath: repository.FullPath, CloneURL: repository.CloneURL,
		LocalBranch: "different-branch", RemoteBranch: "different-branch",
	}
	if _, err := store.EnqueueHubSyncOperation(ctx, conflictingRequest); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("reusing an idempotency key with different intent must conflict, got %v", err)
	}

	change, err := store.EnqueueHubSyncOperation(ctx, domain.HubSyncOperation{
		Type: domain.HubSyncCreateChange, IdempotencyKey: "client-action:change",
		LocalRepositoryID: "local-repository-1", HubRepositoryID: repository.ID,
		ConnectionID: connection.ID, Provider: connection.Provider, Host: connection.Host,
		ExternalID: repository.ExternalID, FullPath: repository.FullPath, CloneURL: repository.CloneURL,
		LocalBranch: "feature/offline", RemoteBranch: "feature/offline", TargetBranch: "main",
		Title: "Publish offline work", DependsOnID: push.ID,
	})
	if err != nil { t.Fatal(err) }

	claimed, err := store.ClaimNextHubSyncOperation(ctx)
	if err != nil { t.Fatal(err) }
	if claimed.ID != push.ID || claimed.Status != domain.HubSyncRunning || claimed.Attempts != 1 {
		t.Fatalf("unexpected first claim: %#v", claimed)
	}
	if _, err := store.ClaimNextHubSyncOperation(ctx); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("dependent Change Request must wait for its branch push: %v", err)
	}

	now := domain.Now()
	claimed.Status, claimed.ResultURL, claimed.FinishedAt = domain.HubSyncSucceeded, "https://github.com/owner/repo/commit/example", &now
	if err := store.UpdateHubSyncOperation(ctx, claimed); err != nil { t.Fatal(err) }
	next, err := store.ClaimNextHubSyncOperation(ctx)
	if err != nil { t.Fatal(err) }
	if next.ID != change.ID || next.Status != domain.HubSyncRunning {
		t.Fatalf("dependent Change Request did not become eligible after push success: %#v", next)
	}

	// Provider disconnect/unlink must not cascade into the outbox. The operation retains
	// the remote identity snapshot and can be reassigned to a new same-host connection.
	if err := store.DeleteHubConnection(ctx, connection.ID); err != nil { t.Fatal(err) }
	persisted, err := store.GetHubSyncOperation(ctx, change.ID)
	if err != nil { t.Fatal(err) }
	if persisted.FullPath != "owner/repo" || persisted.Host != "https://github.com" ||
		persisted.Status != domain.HubSyncRunning || persisted.DependsOnID != push.ID {
		t.Fatalf("remote disconnection erased or mutated queued intent: %#v", persisted)
	}

	replacement, err := store.SaveHubConnection(ctx, domain.HubConnection{
		Provider: domain.RepositoryProviderGitHub, Host: "https://github.com",
		AccountID: "account-2", AccountName: "new developer", CredentialCiphertext: "new-encrypted",
	})
	if err != nil { t.Fatal(err) }
	persisted.Status = domain.HubSyncBlocked
	if err := store.UpdateHubSyncOperation(ctx, persisted); err != nil { t.Fatal(err) }
	reassigned, err := store.ReassignHubSyncOperation(ctx, change.ID, replacement.ID)
	if err != nil { t.Fatal(err) }
	if reassigned.ConnectionID != replacement.ID || reassigned.Status != domain.HubSyncQueued {
		t.Fatalf("operation was not reassigned and requeued: %#v", reassigned)
	}
}

func TestHubSyncOutboxRecoversInterruptedClaimsAndSupportsRetryDiscard(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStore(":memory:")
	if err != nil { t.Fatal(err) }
	defer store.Close()
	item, err := store.EnqueueHubSyncOperation(ctx, domain.HubSyncOperation{
		Type: domain.HubSyncPushBranch, IdempotencyKey: "recover:push",
		LocalRepositoryID: "local-1", ConnectionID: "connection-1",
		Provider: domain.RepositoryProviderGitLab, Host: "https://gitlab.com",
		ExternalID: "99", FullPath: "group/project",
		CloneURL: "https://gitlab.com/group/project.git",
		LocalBranch: "feature/test", RemoteBranch: "feature/test",
	})
	if err != nil { t.Fatal(err) }
	claimed, err := store.ClaimNextHubSyncOperation(ctx)
	if err != nil { t.Fatal(err) }
	old := time.Now().Add(-10 * time.Minute)
	claimed.LastAttemptAt = &old
	if err := store.UpdateHubSyncOperation(ctx, claimed); err != nil { t.Fatal(err) }
	if err := store.RecoverHubSyncOperations(ctx, time.Now().Add(-5*time.Minute)); err != nil { t.Fatal(err) }
	recovered, err := store.GetHubSyncOperation(ctx, item.ID)
	if err != nil { t.Fatal(err) }
	if recovered.Status != domain.HubSyncQueued {
		t.Fatalf("interrupted operation should be recovered to queued, got %s", recovered.Status)
	}

	claimed, err = store.ClaimNextHubSyncOperation(ctx)
	if err != nil { t.Fatal(err) }
	claimed.Status = domain.HubSyncFailed
	claimed.LastError = "provider temporarily unavailable"
	if err := store.UpdateHubSyncOperation(ctx, claimed); err != nil { t.Fatal(err) }
	retried, err := store.RetryHubSyncOperation(ctx, item.ID)
	if err != nil { t.Fatal(err) }
	if retried.Status != domain.HubSyncQueued || retried.LastError != "" {
		t.Fatalf("retry did not reset a failed operation: %#v", retried)
	}
	if err := store.DiscardHubSyncOperation(ctx, item.ID); err != nil { t.Fatal(err) }
	discarded, err := store.GetHubSyncOperation(ctx, item.ID)
	if err != nil { t.Fatal(err) }
	if discarded.Status != domain.HubSyncDiscarded {
		t.Fatalf("discard did not preserve the terminal audit record: %#v", discarded)
	}
}

func TestHubSyncRequeueRetriesFailuresAndReleasesDependents(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	enqueue := func(key, dependsOn string) domain.HubSyncOperation {
		item, err := store.EnqueueHubSyncOperation(ctx, domain.HubSyncOperation{
			Type: domain.HubSyncPushBranch, IdempotencyKey: key, DependsOnID: dependsOn,
			LocalRepositoryID: "local-1", ConnectionID: "connection-1",
			Provider: domain.RepositoryProviderGitHub, Host: "https://github.com",
			ExternalID: "1", FullPath: "owner/repo", CloneURL: "https://github.com/owner/repo.git",
			LocalBranch: "feature", RemoteBranch: "feature",
		})
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	parent := enqueue("parent", "")
	child := enqueue("child", parent.ID)
	claimed, err := store.ClaimNextHubSyncOperation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	claimed.Status, claimed.LastError = domain.HubSyncFailed, "offline"
	if err := store.UpdateHubSyncOperation(ctx, claimed); err != nil {
		t.Fatal(err)
	}
	recoverAndCheck := func(want domain.HubSyncOperationStatus) {
		t.Helper()
		if err := store.RecoverHubSyncOperations(ctx, time.Now().Add(-time.Minute)); err != nil {
			t.Fatal(err)
		}
		got, err := store.GetHubSyncOperation(ctx, child.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != want {
			t.Fatalf("dependent status = %s, want %s", got.Status, want)
		}
	}
	recoverAndCheck(domain.HubSyncBlocked)
	if err := store.RequeueFailedHubSyncOperations(ctx); err != nil {
		t.Fatal(err)
	}
	recoverAndCheck(domain.HubSyncQueued)
	next, err := store.ClaimNextHubSyncOperation(ctx)
	if err != nil || next.ID != parent.ID {
		t.Fatalf("claim = %s, %v; want the retried prerequisite", next.ID, err)
	}
}
