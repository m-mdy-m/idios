package application

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"idios/internal/domain"
	"idios/internal/ports"
	"idios/internal/repositoryhub"
)

type HubSyncService struct {
	store    ports.RepositoryHubStore
	hub      *RepositoryHubService
	localGit *LocalGitService
	runMu    sync.Mutex
}

func NewHubSyncService(store ports.RepositoryHubStore, hub *RepositoryHubService, localGit *LocalGitService) *HubSyncService {
	return &HubSyncService{store: store, hub: hub, localGit: localGit}
}

func (s *HubSyncService) resolveTarget(ctx context.Context, hubRepositoryID, connectionID string) (domain.HubRepository, domain.HubConnection, error) {
	if s.store == nil || s.hub == nil || s.localGit == nil {
		return domain.HubRepository{}, domain.HubConnection{}, fmt.Errorf("%w: Hub Sync service is not configured", domain.ErrUnavailable)
	}
	remote, err := s.store.GetHubRepository(ctx, strings.TrimSpace(hubRepositoryID))
	if err != nil {
		return domain.HubRepository{}, domain.HubConnection{}, err
	}
	if strings.TrimSpace(connectionID) == "" {
		connectionID = remote.ConnectionID
	}
	connection, err := s.store.GetHubConnection(ctx, strings.TrimSpace(connectionID))
	if err != nil {
		return domain.HubRepository{}, domain.HubConnection{}, err
	}
	if connection.Provider != remote.Provider || !strings.EqualFold(connection.Host, remote.Host) {
		return domain.HubRepository{}, domain.HubConnection{}, fmt.Errorf("%w: selected provider connection does not match the linked repository host and provider", domain.ErrConflict)
	}
	if connection.Status != "connected" {
		return domain.HubRepository{}, domain.HubConnection{}, fmt.Errorf("%w: reconnect the provider account before queuing new remote operations", domain.ErrPermission)
	}
	return remote, connection, nil
}

func (s *HubSyncService) operationFrom(remote domain.HubRepository, connection domain.HubConnection, localRepositoryID, key string, operationType domain.HubSyncOperationType) domain.HubSyncOperation {
	return domain.HubSyncOperation{
		ID: domain.NewID(), IdempotencyKey: strings.TrimSpace(key),
		Type: operationType, Status: domain.HubSyncQueued,
		LocalRepositoryID: strings.TrimSpace(localRepositoryID),
		HubRepositoryID: remote.ID, ConnectionID: connection.ID,
		Provider: remote.Provider, Host: remote.Host, ExternalID: remote.ExternalID,
		Namespace: remote.Namespace, FullPath: remote.FullPath, WebURL: remote.WebURL,
		CloneURL: remote.CloneURL, CloneSSHURL: remote.CloneSSHURL, DefaultBranch: remote.DefaultBranch,
	}
}

func (s *HubSyncService) validateLocalBranch(ctx context.Context, localRepositoryID, branch string) error {
	branches, err := s.localGit.Branches(ctx, localRepositoryID)
	if err != nil {
		return err
	}
	for _, item := range branches {
		if item.Name == branch {
			return nil
		}
	}
	return fmt.Errorf("%w: local Git branch %q does not exist in this working copy", domain.ErrNotFound, branch)
}

func (s *HubSyncService) EnqueueBranchPush(ctx context.Context, hubRepositoryID, connectionID, localRepositoryID, localBranch, remoteBranch, idempotencyKey string) (domain.HubSyncOperation, error) {
	remote, connection, err := s.resolveTarget(ctx, hubRepositoryID, connectionID)
	if err != nil {
		return domain.HubSyncOperation{}, err
	}
	if remote.Provider == domain.RepositoryProviderSourceForge {
		return domain.HubSyncOperation{}, fmt.Errorf("%w: SourceForge Git publishing is not yet supported by the configured Local Git authentication flow", domain.ErrUnsupported)
	}
	localBranch, remoteBranch = strings.TrimSpace(localBranch), strings.TrimSpace(remoteBranch)
	if err := s.validateLocalBranch(ctx, localRepositoryID, localBranch); err != nil {
		return domain.HubSyncOperation{}, err
	}
	item := s.operationFrom(remote, connection, localRepositoryID, idempotencyKey, domain.HubSyncPushBranch)
	item.LocalBranch, item.RemoteBranch = localBranch, remoteBranch
	return s.store.EnqueueHubSyncOperation(ctx, item)
}

func (s *HubSyncService) EnqueueChangeRequest(ctx context.Context, hubRepositoryID, connectionID, localRepositoryID, localBranch, remoteBranch, targetBranch, title, body, idempotencyKey string) (domain.HubSyncOperation, error) {
	remote, connection, err := s.resolveTarget(ctx, hubRepositoryID, connectionID)
	if err != nil {
		return domain.HubSyncOperation{}, err
	}
	localBranch, remoteBranch, targetBranch = strings.TrimSpace(localBranch), strings.TrimSpace(remoteBranch), strings.TrimSpace(targetBranch)
	if err := s.validateLocalBranch(ctx, localRepositoryID, localBranch); err != nil {
		return domain.HubSyncOperation{}, err
	}
	if strings.TrimSpace(title) == "" || remoteBranch == "" || targetBranch == "" || strings.TrimSpace(idempotencyKey) == "" {
		return domain.HubSyncOperation{}, fmt.Errorf("%w: title, source/target branch, and idempotency key are required", domain.ErrInvalid)
	}
	if remote.Provider == domain.RepositoryProviderSourceForge {
		return domain.HubSyncOperation{}, fmt.Errorf("%w: SourceForge does not expose a Change Request API", domain.ErrUnsupported)
	}

	push := s.operationFrom(remote, connection, localRepositoryID, idempotencyKey+":push", domain.HubSyncPushBranch)
	push.LocalBranch, push.RemoteBranch = localBranch, remoteBranch
	push, err = s.store.EnqueueHubSyncOperation(ctx, push)
	if err != nil {
		return domain.HubSyncOperation{}, err
	}
	change := s.operationFrom(remote, connection, localRepositoryID, idempotencyKey+":change", domain.HubSyncCreateChange)
	change.LocalBranch, change.RemoteBranch, change.TargetBranch = localBranch, remoteBranch, targetBranch
	change.Title, change.Body, change.DependsOnID = strings.TrimSpace(title), strings.TrimSpace(body), push.ID
	return s.store.EnqueueHubSyncOperation(ctx, change)
}

func (s *HubSyncService) EnqueueChangeUpdate(ctx context.Context, hubRepositoryID, connectionID, localRepositoryID string, number int, title, body, idempotencyKey string) (domain.HubSyncOperation, error) {
	remote, connection, err := s.resolveTarget(ctx, hubRepositoryID, connectionID)
	if err != nil {
		return domain.HubSyncOperation{}, err
	}
	if remote.Provider == domain.RepositoryProviderSourceForge {
		return domain.HubSyncOperation{}, domain.ErrUnsupported
	}
	item := s.operationFrom(remote, connection, localRepositoryID, idempotencyKey, domain.HubSyncUpdateChange)
	item.ChangeNumber, item.Title, item.Body = number, strings.TrimSpace(title), body
	return s.store.EnqueueHubSyncOperation(ctx, item)
}

func (s *HubSyncService) EnqueueTagPush(ctx context.Context, hubRepositoryID, connectionID, localRepositoryID, tagName, idempotencyKey string) (domain.HubSyncOperation, error) {
	remote, connection, err := s.resolveTarget(ctx, hubRepositoryID, connectionID)
	if err != nil {
		return domain.HubSyncOperation{}, err
	}
	if remote.Provider == domain.RepositoryProviderSourceForge {
		return domain.HubSyncOperation{}, fmt.Errorf("%w: SourceForge Git publishing is not yet supported by the configured Local Git authentication flow", domain.ErrUnsupported)
	}
	tags, err := s.localGit.Tags(ctx, localRepositoryID)
	if err != nil {
		return domain.HubSyncOperation{}, err
	}
	found := false
	for _, tag := range tags {
		if tag.Name == strings.TrimSpace(tagName) {
			found = true
			break
		}
	}
	if !found {
		return domain.HubSyncOperation{}, fmt.Errorf("%w: local Git tag %q does not exist", domain.ErrNotFound, tagName)
	}
	item := s.operationFrom(remote, connection, localRepositoryID, idempotencyKey, domain.HubSyncPushTag)
	item.TagName = strings.TrimSpace(tagName)
	return s.store.EnqueueHubSyncOperation(ctx, item)
}

func (s *HubSyncService) EnqueueRelease(ctx context.Context, hubRepositoryID, connectionID, localRepositoryID, tagName, releaseName, notes string, draft, prerelease bool, idempotencyKey string) (domain.HubSyncOperation, error) {
	remote, connection, err := s.resolveTarget(ctx, hubRepositoryID, connectionID)
	if err != nil {
		return domain.HubSyncOperation{}, err
	}
	if remote.Provider == domain.RepositoryProviderSourceForge {
		return domain.HubSyncOperation{}, fmt.Errorf("%w: SourceForge does not expose provider-backed releases", domain.ErrUnsupported)
	}
	tags, err := s.localGit.Tags(ctx, localRepositoryID)
	if err != nil {
		return domain.HubSyncOperation{}, err
	}
	found := false
	for _, tag := range tags {
		if tag.Name == strings.TrimSpace(tagName) {
			found = true
			break
		}
	}
	if !found {
		return domain.HubSyncOperation{}, fmt.Errorf("%w: local Git tag %q does not exist", domain.ErrNotFound, tagName)
	}
	push := s.operationFrom(remote, connection, localRepositoryID, idempotencyKey+":tag", domain.HubSyncPushTag)
	push.TagName = strings.TrimSpace(tagName)
	push, err = s.store.EnqueueHubSyncOperation(ctx, push)
	if err != nil {
		return domain.HubSyncOperation{}, err
	}
	release := s.operationFrom(remote, connection, localRepositoryID, idempotencyKey+":release", domain.HubSyncPublishRelease)
	release.TagName, release.ReleaseName, release.ReleaseNotes = strings.TrimSpace(tagName), strings.TrimSpace(releaseName), strings.TrimSpace(notes)
	release.Draft, release.Prerelease, release.DependsOnID = draft, prerelease, push.ID
	return s.store.EnqueueHubSyncOperation(ctx, release)
}

func (s *HubSyncService) List(ctx context.Context, status string, limit int) ([]domain.HubSyncOperation, error) {
	return s.store.ListHubSyncOperations(ctx, status, limit)
}

func (s *HubSyncService) Retry(ctx context.Context, id string) (domain.HubSyncOperation, error) {
	return s.store.RetryHubSyncOperation(ctx, id)
}

func (s *HubSyncService) Discard(ctx context.Context, id string) error {
	return s.store.DiscardHubSyncOperation(ctx, id)
}

func (s *HubSyncService) ResolveConflict(ctx context.Context, id, strategy string) (domain.HubSyncOperation, error) {
	item, err := s.store.GetHubSyncOperation(ctx, id)
	if err != nil {
		return domain.HubSyncOperation{}, err
	}
	if item.Status != domain.HubSyncBlocked || item.Type != domain.HubSyncPushBranch {
		return domain.HubSyncOperation{}, fmt.Errorf("%w: only a blocked branch push can be resolved with rebase or merge", domain.ErrInvalidTransition)
	}
	token, connection, err := s.hub.ProviderCredential(ctx, item.ConnectionID)
	if err != nil {
		return domain.HubSyncOperation{}, err
	}
	defer zeroBytes(token)
	if connection.Provider != item.Provider || !strings.EqualFold(connection.Host, item.Host) || connection.Status != "connected" {
		return domain.HubSyncOperation{}, fmt.Errorf("%w: reconnect the matching provider account before resolving the conflict", domain.ErrPermission)
	}
	remoteURL := strings.TrimSpace(item.CloneURL)
	if remoteURL == "" {
		remoteURL = strings.TrimSpace(item.CloneSSHURL)
	}
	if err := validateProviderCloneURL(item.Host, remoteURL); err != nil {
		return domain.HubSyncOperation{}, err
	}
	if err := s.localGit.ResolvePublishConflict(ctx, item.LocalRepositoryID, string(item.Provider), remoteURL, string(token), item.LocalBranch, item.RemoteBranch, strategy); err != nil {
		return domain.HubSyncOperation{}, err
	}
	return s.store.RetryHubSyncOperation(ctx, item.ID)
}

func (s *HubSyncService) ReassignConnection(ctx context.Context, id, connectionID string) (domain.HubSyncOperation, error) {
	item, err := s.store.GetHubSyncOperation(ctx, id)
	if err != nil {
		return domain.HubSyncOperation{}, err
	}
	connection, err := s.store.GetHubConnection(ctx, connectionID)
	if err != nil {
		return domain.HubSyncOperation{}, err
	}
	if connection.Status != "connected" || connection.Provider != item.Provider || !strings.EqualFold(connection.Host, item.Host) {
		return domain.HubSyncOperation{}, fmt.Errorf("%w: replacement connection must be connected to the same provider host", domain.ErrConflict)
	}
	return s.store.ReassignHubSyncOperation(ctx, id, connectionID)
}

// ProcessPending is the user's "Sync now": it retries earlier failures, such as
// attempts made while offline, and runs everything that is eligible.
func (s *HubSyncService) ProcessPending(ctx context.Context, limit int) (int, error) {
	if limit < 1 { limit = 20 }
	if limit > 100 { limit = 100 }
	s.runMu.Lock()
	defer s.runMu.Unlock()
	if err := s.store.RequeueFailedHubSyncOperations(ctx); err != nil {
		return 0, err
	}
	if err := s.store.RecoverHubSyncOperations(ctx, time.Now().Add(-5*time.Minute)); err != nil {
		return 0, err
	}
	processed := 0
	for processed < limit {
		item, err := s.store.ClaimNextHubSyncOperation(ctx)
		if errors.Is(err, domain.ErrNotFound) {
			break
		}
		if err != nil {
			return processed, err
		}
		resultNumber, resultURL, executeErr := s.execute(ctx, item)
		err = executeErr
		item.ResultNumber, item.ResultURL = resultNumber, resultURL
		item.UpdatedAt = domain.Now()
		if err != nil {
			item.LastError = err.Error()
			item.Status = domain.HubSyncFailed
			if errors.Is(err, domain.ErrConflict) || errors.Is(err, domain.ErrPermission) ||
				errors.Is(err, domain.ErrUnsupported) || errors.Is(err, domain.ErrInvalid) ||
				errors.Is(err, domain.ErrNotFound) || strings.Contains(strings.ToLower(err.Error()), "reconnect") ||
				strings.Contains(strings.ToLower(err.Error()), "not available") {
				item.Status = domain.HubSyncBlocked
			}
			item.FinishedAt = &item.UpdatedAt
		} else {
			item.Status = domain.HubSyncSucceeded
			item.LastError = ""
			item.FinishedAt = &item.UpdatedAt
		}
		if updateErr := s.store.UpdateHubSyncOperation(ctx, item); updateErr != nil {
			return processed, updateErr
		}
		processed++
	}
	return processed, nil
}

func (s *HubSyncService) execute(ctx context.Context, item domain.HubSyncOperation) (int, string, error) {
	token, connection, err := s.hub.ProviderCredential(ctx, item.ConnectionID)
	if err != nil { return 0, "", err }
	defer zeroBytes(token)
	if connection.Provider != item.Provider || !strings.EqualFold(connection.Host, item.Host) || connection.Status != "connected" {
		return 0, "", fmt.Errorf("%w: reconnect the matching provider account before retrying this operation", domain.ErrPermission)
	}
	client, err := repositoryhub.New(item.Provider, item.Host)
	if err != nil { return 0, "", err }
	remote := repositoryhub.RemoteRepository{
		Provider: item.Provider, Host: item.Host, ExternalID: item.ExternalID,
		Namespace: item.Namespace, FullPath: item.FullPath, WebURL: item.WebURL,
		CloneURL: item.CloneURL, CloneSSHURL: item.CloneSSHURL, DefaultBranch: item.DefaultBranch,
		RepositoryType: "git",
	}
	remoteURL := strings.TrimSpace(remote.CloneURL)
	if remoteURL == "" { remoteURL = strings.TrimSpace(remote.CloneSSHURL) }
	if remoteURL == "" { return 0, "", fmt.Errorf("%w: linked repository has no provider clone URL", domain.ErrUnsupported) }
	if err := validateProviderCloneURL(item.Host, remoteURL); err != nil { return 0, "", err }
	switch item.Type {
	case domain.HubSyncPushBranch:
		return 0, "", s.localGit.PublishBranch(ctx, item.LocalRepositoryID, string(item.Provider), remoteURL, string(token), item.LocalBranch, item.RemoteBranch)
	case domain.HubSyncPushTag:
		return 0, "", s.localGit.PublishTag(ctx, item.LocalRepositoryID, string(item.Provider), remoteURL, string(token), item.TagName)
	case domain.HubSyncCreateChange:
		marker := "<!-- idios-sync:" + item.IdempotencyKey + " -->"
		for page := 1; page <= 10; page++ {
			changes, listErr := client.ListChanges(ctx, string(token), remote, "all", page)
			if listErr != nil { return 0, "", listErr }
			for _, change := range changes {
				if strings.Contains(change.Body, marker) { return change.Number, change.URL, nil }
			}
			if len(changes) < 100 { break }
		}
		body := strings.TrimSpace(item.Body)
		if body != "" { body += "\n\n" }
		body += marker
		change, createErr := client.CreateChange(ctx, string(token), remote, item.Title, body, item.RemoteBranch, item.TargetBranch)
		if createErr != nil {
			changes, queryErr := client.ListChanges(ctx, string(token), remote, "all", 1)
			if queryErr == nil {
				for _, found := range changes {
					if strings.Contains(found.Body, marker) { return found.Number, found.URL, nil }
				}
			}
			return 0, "", createErr
		}
		return change.Number, change.URL, nil
	case domain.HubSyncUpdateChange:
		change, err := client.UpdateChange(ctx, string(token), remote, item.ChangeNumber, item.Title, item.Body)
		return change.Number, change.URL, err
	case domain.HubSyncPublishRelease:
		draft, prerelease := item.Draft, item.Prerelease
		release, err := client.UpsertRelease(ctx, string(token), remote, repositoryhub.Release{
			TagName: item.TagName, Name: item.ReleaseName, Body: item.ReleaseNotes,
			Draft: &draft, Prerelease: &prerelease,
		})
		return 0, release.URL, err
	default:
		return 0, "", fmt.Errorf("%w: unsupported Hub Sync operation %q", domain.ErrUnsupported, item.Type)
	}
}
func validateProviderCloneURL(providerHost, cloneURL string) error {
	hostURL, err := url.Parse(strings.TrimSpace(providerHost))
	if err != nil || hostURL.Host == "" { return fmt.Errorf("%w: linked provider host is invalid", domain.ErrInvalid) }
	var cloneHost string
	if strings.Contains(cloneURL, "://") {
		parsed, parseErr := url.Parse(cloneURL)
		if parseErr != nil || parsed.Host == "" || parsed.User != nil ||
			(parsed.Scheme != "https" && parsed.Scheme != "ssh") || parsed.RawQuery != "" || parsed.Fragment != "" {
			return fmt.Errorf("%w: provider clone URL is unsafe", domain.ErrInvalid)
		}
		cloneHost = parsed.Host
	} else {
		parts := strings.SplitN(cloneURL, ":", 2)
		if len(parts) != 2 || !strings.Contains(parts[0], "@") { return fmt.Errorf("%w: provider clone URL is invalid", domain.ErrInvalid) }
		cloneHost = strings.SplitN(parts[0], "@", 2)[1]
	}
	if !strings.EqualFold(cloneHost, hostURL.Host) {
		return fmt.Errorf("%w: provider clone URL does not match the linked provider host", domain.ErrPermission)
	}
	return nil
}

