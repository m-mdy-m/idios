package sqlite

import (
	"context"
	"fmt"
	"strings"
	"time"

	"idios/internal/domain"
)

const hubSyncOperationColumns = `id,idempotency_key,operation_type,status,local_repository_id,hub_repository_id,
	connection_id,provider,host,external_id,namespace,full_path,web_url,clone_url,clone_ssh_url,default_branch,
	local_branch,remote_branch,target_branch,change_number,title,body,tag_name,release_name,release_notes,
	is_draft,is_prerelease,depends_on_id,attempts,last_error,result_number,result_url,created_at,updated_at,
	last_attempt_at,finished_at`

func hubSyncOperationFrom(row Row) domain.HubSyncOperation {
	return domain.HubSyncOperation{
		ID:                str(row, "id"),
		IdempotencyKey:    str(row, "idempotency_key"),
		Type:              domain.HubSyncOperationType(str(row, "operation_type")),
		Status:            domain.HubSyncOperationStatus(str(row, "status")),
		LocalRepositoryID: str(row, "local_repository_id"),
		HubRepositoryID:   str(row, "hub_repository_id"),
		ConnectionID:      str(row, "connection_id"),
		Provider:          domain.RepositoryProvider(str(row, "provider")),
		Host:              str(row, "host"),
		ExternalID:        str(row, "external_id"),
		Namespace:         str(row, "namespace"),
		FullPath:          str(row, "full_path"),
		WebURL:            str(row, "web_url"),
		CloneURL:          str(row, "clone_url"),
		CloneSSHURL:       str(row, "clone_ssh_url"),
		DefaultBranch:     str(row, "default_branch"),
		LocalBranch:       str(row, "local_branch"),
		RemoteBranch:      str(row, "remote_branch"),
		TargetBranch:      str(row, "target_branch"),
		ChangeNumber:      int(i64(row["change_number"])),
		Title:             str(row, "title"),
		Body:              str(row, "body"),
		TagName:           str(row, "tag_name"),
		ReleaseName:       str(row, "release_name"),
		ReleaseNotes:      str(row, "release_notes"),
		Draft:             boolRow(row, "is_draft"),
		Prerelease:        boolRow(row, "is_prerelease"),
		DependsOnID:       str(row, "depends_on_id"),
		Attempts:          int(i64(row["attempts"])),
		LastError:         str(row, "last_error"),
		ResultNumber:      int(i64(row["result_number"])),
		ResultURL:         str(row, "result_url"),
		CreatedAt:         parseTime(row["created_at"]),
		UpdatedAt:         parseTime(row["updated_at"]),
		LastAttemptAt:     ptrTime(row["last_attempt_at"]),
		FinishedAt:        ptrTime(row["finished_at"]),
	}
}

func (s *Store) GetHubSyncOperation(ctx context.Context, ref string) (domain.HubSyncOperation, error) {
	row, err := s.p().must(ctx, "Hub Sync operation "+ref,
		`SELECT `+hubSyncOperationColumns+` FROM hub_sync_outbox WHERE id=?`, strings.TrimSpace(ref))
	if err != nil {
		return domain.HubSyncOperation{}, err
	}
	return hubSyncOperationFrom(row), nil
}

func (s *Store) EnqueueHubSyncOperation(ctx context.Context, item domain.HubSyncOperation) (domain.HubSyncOperation, error) {
	item.ID = strings.TrimSpace(item.ID)
	item.IdempotencyKey = strings.TrimSpace(item.IdempotencyKey)
	item.LocalRepositoryID = strings.TrimSpace(item.LocalRepositoryID)
	item.ConnectionID = strings.TrimSpace(item.ConnectionID)
	item.HubRepositoryID = strings.TrimSpace(item.HubRepositoryID)
	item.Host = strings.TrimSpace(item.Host)
	item.ExternalID = strings.TrimSpace(item.ExternalID)
	item.FullPath = strings.TrimSpace(item.FullPath)
	if item.ID == "" {
		item.ID = domain.NewID()
	}
	if item.IdempotencyKey == "" || item.LocalRepositoryID == "" || item.ConnectionID == "" ||
		item.Provider == "" || item.Host == "" || item.ExternalID == "" || item.FullPath == "" {
		return domain.HubSyncOperation{}, fmt.Errorf("%w: idempotency key, local repository, provider connection and remote repository identity are required", domain.ErrInvalid)
	}
	switch item.Type {
	case domain.HubSyncPushBranch:
		if strings.TrimSpace(item.LocalBranch) == "" || strings.TrimSpace(item.RemoteBranch) == "" {
			return domain.HubSyncOperation{}, fmt.Errorf("%w: local and remote branch names are required", domain.ErrInvalid)
		}
	case domain.HubSyncPushTag:
		if strings.TrimSpace(item.TagName) == "" {
			return domain.HubSyncOperation{}, fmt.Errorf("%w: tag name is required", domain.ErrInvalid)
		}
	case domain.HubSyncCreateChange:
		if strings.TrimSpace(item.LocalBranch) == "" || strings.TrimSpace(item.RemoteBranch) == "" ||
			strings.TrimSpace(item.TargetBranch) == "" || strings.TrimSpace(item.Title) == "" {
			return domain.HubSyncOperation{}, fmt.Errorf("%w: change request requires source branch, remote branch, target branch and title", domain.ErrInvalid)
		}
	case domain.HubSyncUpdateChange:
		if item.ChangeNumber < 1 || strings.TrimSpace(item.Title) == "" {
			return domain.HubSyncOperation{}, fmt.Errorf("%w: change request number and title are required", domain.ErrInvalid)
		}
	case domain.HubSyncPublishRelease:
		if strings.TrimSpace(item.TagName) == "" || strings.TrimSpace(item.ReleaseName) == "" {
			return domain.HubSyncOperation{}, fmt.Errorf("%w: release tag and name are required", domain.ErrInvalid)
		}
	default:
		return domain.HubSyncOperation{}, fmt.Errorf("%w: unsupported Hub Sync operation type %q", domain.ErrInvalid, item.Type)
	}
	if item.Status == "" {
		item.Status = domain.HubSyncQueued
	}
	if item.Status != domain.HubSyncQueued {
		return domain.HubSyncOperation{}, fmt.Errorf("%w: new outbox operations must start queued", domain.ErrInvalid)
	}
	if item.Attempts < 0 {
		return domain.HubSyncOperation{}, fmt.Errorf("%w: attempts cannot be negative", domain.ErrInvalid)
	}
	item.CreatedAt = domain.Now()
	item.UpdatedAt = item.CreatedAt
	_, err := s.p().changes(ctx, `INSERT INTO hub_sync_outbox(
		id,idempotency_key,operation_type,status,local_repository_id,hub_repository_id,connection_id,
		provider,host,external_id,namespace,full_path,web_url,clone_url,clone_ssh_url,default_branch,
		local_branch,remote_branch,target_branch,change_number,title,body,tag_name,release_name,release_notes,
		is_draft,is_prerelease,depends_on_id,attempts,last_error,result_number,result_url,created_at,updated_at
	) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
	ON CONFLICT(idempotency_key) DO NOTHING`,
		item.ID,item.IdempotencyKey,item.Type,item.Status,item.LocalRepositoryID,item.HubRepositoryID,item.ConnectionID,
		item.Provider,item.Host,item.ExternalID,item.Namespace,item.FullPath,item.WebURL,item.CloneURL,item.CloneSSHURL,item.DefaultBranch,
		item.LocalBranch,item.RemoteBranch,item.TargetBranch,item.ChangeNumber,item.Title,item.Body,item.TagName,item.ReleaseName,item.ReleaseNotes,
		boolInt(item.Draft),boolInt(item.Prerelease),item.DependsOnID,item.Attempts,item.LastError,item.ResultNumber,item.ResultURL,
		timeText(item.CreatedAt),timeText(item.UpdatedAt))
	if err != nil {
		return domain.HubSyncOperation{}, err
	}
	row, err := s.p().must(ctx, "Hub Sync operation",
		`SELECT `+hubSyncOperationColumns+` FROM hub_sync_outbox WHERE idempotency_key=?`, item.IdempotencyKey)
	if err != nil {
		return domain.HubSyncOperation{}, err
	}
	existing := hubSyncOperationFrom(row)
	if existing.LocalRepositoryID != item.LocalRepositoryID || existing.HubRepositoryID != item.HubRepositoryID ||
		existing.ConnectionID != item.ConnectionID || existing.DependsOnID != item.DependsOnID ||
		existing.Type != item.Type || existing.Provider != item.Provider || existing.Host != item.Host ||
		existing.ExternalID != item.ExternalID || existing.LocalBranch != item.LocalBranch ||
		existing.RemoteBranch != item.RemoteBranch || existing.TargetBranch != item.TargetBranch ||
		existing.ChangeNumber != item.ChangeNumber || existing.Title != item.Title || existing.Body != item.Body ||
		existing.TagName != item.TagName || existing.ReleaseName != item.ReleaseName ||
		existing.ReleaseNotes != item.ReleaseNotes || existing.Draft != item.Draft || existing.Prerelease != item.Prerelease {
		return domain.HubSyncOperation{}, fmt.Errorf("%w: idempotency key is already assigned to a different operation", domain.ErrConflict)
	}
	return existing, nil
}

func (s *Store) ListHubSyncOperations(ctx context.Context, status string, limit int) ([]domain.HubSyncOperation, error) {
	if limit < 1 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	status = strings.TrimSpace(status)
	query := `SELECT ` + hubSyncOperationColumns + ` FROM hub_sync_outbox`
	args := []any{}
	if status != "" {
		query += ` WHERE status=?`
		args = append(args, status)
	}
	query += ` ORDER BY CASE status WHEN 'running' THEN 0 WHEN 'blocked' THEN 1 WHEN 'failed' THEN 2 WHEN 'queued' THEN 3 ELSE 4 END, created_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.p().all(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, hubSyncOperationFrom), nil
}

// ClaimNextHubSyncOperation atomically claims one eligible row, so two IDIOS processes
// cannot execute the same queued operation at once.
func (s *Store) ClaimNextHubSyncOperation(ctx context.Context) (domain.HubSyncOperation, error) {
	var claimedID string
	err := s.run(ctx, func(p provider) error {
		row, ok, err := p.row(ctx, `SELECT q.id FROM hub_sync_outbox q
			WHERE q.status='queued'
			  AND (q.depends_on_id='' OR EXISTS(
				SELECT 1 FROM hub_sync_outbox dependency
				WHERE dependency.id=q.depends_on_id AND dependency.status='succeeded'
			  ))
			ORDER BY q.created_at,q.id LIMIT 1`)
		if err != nil {
			return err
		}
		if !ok {
			return domain.ErrNotFound
		}
		claimedID = str(row, "id")
		_, err = p.changes(ctx, `UPDATE hub_sync_outbox
			SET status='running',attempts=attempts+1,last_attempt_at=?,updated_at=?,last_error=''
			WHERE id=? AND status='queued'`, nowText(), nowText(), claimedID)
		return err
	})
	if err != nil {
		return domain.HubSyncOperation{}, err
	}
	return s.GetHubSyncOperation(ctx, claimedID)
}

func (s *Store) UpdateHubSyncOperation(ctx context.Context, item domain.HubSyncOperation) error {
	item.UpdatedAt = domain.Now()
	var finished any
	if item.FinishedAt != nil {
		finished = timeText(*item.FinishedAt)
	}
	var attempted any
	if item.LastAttemptAt != nil {
		attempted = timeText(*item.LastAttemptAt)
	}
	changed, err := s.p().changes(ctx, `UPDATE hub_sync_outbox SET status=?,last_error=?,result_number=?,result_url=?,
		updated_at=?,last_attempt_at=?,finished_at=? WHERE id=?`,
		item.Status,item.LastError,item.ResultNumber,item.ResultURL,timeText(item.UpdatedAt),attempted,finished,item.ID)
	if err != nil {
		return err
	}
	if changed == 0 {
		return fmt.Errorf("%w: Hub Sync operation %q", domain.ErrNotFound, item.ID)
	}
	return nil
}

func (s *Store) RetryHubSyncOperation(ctx context.Context, ref string) (domain.HubSyncOperation, error) {
	id := strings.TrimSpace(ref)
	changed, err := s.p().changes(ctx, `UPDATE hub_sync_outbox SET status='queued',last_error='',finished_at=NULL,updated_at=?
		WHERE id=? AND status IN ('failed','blocked')`, nowText(), id)
	if err != nil {
		return domain.HubSyncOperation{}, err
	}
	if changed == 0 {
		return domain.HubSyncOperation{}, fmt.Errorf("%w: only failed or blocked operations can be retried", domain.ErrInvalidTransition)
	}
	return s.GetHubSyncOperation(ctx, id)
}

func (s *Store) DiscardHubSyncOperation(ctx context.Context, ref string) error {
	id := strings.TrimSpace(ref)
	changed, err := s.p().changes(ctx, `UPDATE hub_sync_outbox SET status='discarded',last_error='',finished_at=?,updated_at=?
		WHERE id=? AND status IN ('queued','failed','blocked')`, nowText(), nowText(), id)
	if err != nil {
		return err
	}
	if changed == 0 {
		return fmt.Errorf("%w: operation is running or cannot be discarded", domain.ErrInvalidTransition)
	}
	return nil
}

func (s *Store) ReassignHubSyncOperation(ctx context.Context, ref, connectionID string) (domain.HubSyncOperation, error) {
	id := strings.TrimSpace(ref)
	changed, err := s.p().changes(ctx, `UPDATE hub_sync_outbox SET connection_id=?,last_error='',status='queued',finished_at=NULL,updated_at=?
		WHERE id=? AND status IN ('blocked','failed')`, strings.TrimSpace(connectionID), nowText(), id)
	if err != nil {
		return domain.HubSyncOperation{}, err
	}
	if changed == 0 {
		return domain.HubSyncOperation{}, fmt.Errorf("%w: only blocked or failed operations can be reassigned", domain.ErrInvalidTransition)
	}
	return s.GetHubSyncOperation(ctx, id)
}

// RequeueFailedHubSyncOperations queues every failed operation again. Blocked
// operations need the user's decision and are left alone.
func (s *Store) RequeueFailedHubSyncOperations(ctx context.Context) error {
	_, err := s.p().changes(ctx, `UPDATE hub_sync_outbox SET status='queued',last_error='',finished_at=NULL,updated_at=?
		WHERE status='failed'`, nowText())
	return err
}

func (s *Store) RecoverHubSyncOperations(ctx context.Context, before time.Time) error {
	return s.run(ctx, func(p provider) error {
		now := timeText(domain.Now())
		_, err := p.changes(ctx, `UPDATE hub_sync_outbox SET status='queued',last_error='Recovered after interrupted sync attempt',updated_at=?
			WHERE status='running' AND (last_attempt_at IS NULL OR last_attempt_at<?)`, now, timeText(before))
		if err != nil {
			return err
		}
		// A retried prerequisite releases the operations that were waiting on it.
		_, err = p.changes(ctx, `UPDATE hub_sync_outbox SET status='queued',last_error='',finished_at=NULL,updated_at=?
			WHERE status='blocked' AND last_error='A prerequisite operation did not succeed' AND depends_on_id IN (
				SELECT id FROM hub_sync_outbox WHERE status IN ('queued','succeeded')
			)`, now)
		if err != nil {
			return err
		}
		_, err = p.changes(ctx, `UPDATE hub_sync_outbox SET status='blocked',last_error='A prerequisite operation did not succeed',finished_at=?,updated_at=?
			WHERE status='queued' AND depends_on_id IN (
				SELECT id FROM hub_sync_outbox WHERE status IN ('failed','blocked','discarded')
			)`, now, now)
		return err
	})
}

