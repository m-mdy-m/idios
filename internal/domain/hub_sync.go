package domain

import "time"

type HubSyncOperationType string

const (
	HubSyncPushBranch        HubSyncOperationType = "push_branch"
	HubSyncPushTag           HubSyncOperationType = "push_tag"
	HubSyncCreateChange      HubSyncOperationType = "create_change_request"
	HubSyncUpdateChange      HubSyncOperationType = "update_change_request"
	HubSyncPublishRelease    HubSyncOperationType = "publish_release"
)

type HubSyncOperationStatus string

const (
	HubSyncQueued    HubSyncOperationStatus = "queued"
	HubSyncRunning   HubSyncOperationStatus = "running"
	HubSyncSucceeded HubSyncOperationStatus = "succeeded"
	HubSyncBlocked   HubSyncOperationStatus = "blocked"
	HubSyncFailed    HubSyncOperationStatus = "failed"
	HubSyncDiscarded HubSyncOperationStatus = "discarded"
)

// HubSyncOperation is a durable intent to publish local Git work to a remote provider.
// Remote identity and connection IDs are snapshots, intentionally not foreign keys:
// unlinking a repository or disconnecting an account must never erase queued work.
type HubSyncOperation struct {
	ID                string                  `json:"id"`
	IdempotencyKey    string                  `json:"idempotency_key"`
	Type              HubSyncOperationType    `json:"type"`
	Status            HubSyncOperationStatus  `json:"status"`
	LocalRepositoryID string                  `json:"local_repository_id"`
	HubRepositoryID   string                  `json:"hub_repository_id,omitempty"`
	ConnectionID      string                  `json:"connection_id"`
	Provider          RepositoryProvider      `json:"provider"`
	Host              string                  `json:"host"`
	ExternalID        string                  `json:"external_id"`
	Namespace         string                  `json:"namespace,omitempty"`
	FullPath          string                  `json:"full_path"`
	WebURL            string                  `json:"web_url,omitempty"`
	CloneURL          string                  `json:"clone_url,omitempty"`
	CloneSSHURL       string                  `json:"clone_ssh_url,omitempty"`
	DefaultBranch     string                  `json:"default_branch,omitempty"`
	LocalBranch       string                  `json:"local_branch,omitempty"`
	RemoteBranch      string                  `json:"remote_branch,omitempty"`
	TargetBranch      string                  `json:"target_branch,omitempty"`
	ChangeNumber      int                     `json:"change_number,omitempty"`
	Title             string                  `json:"title,omitempty"`
	Body              string                  `json:"body,omitempty"`
	TagName           string                  `json:"tag_name,omitempty"`
	ReleaseName       string                  `json:"release_name,omitempty"`
	ReleaseNotes      string                  `json:"release_notes,omitempty"`
	Draft             bool                    `json:"draft,omitempty"`
	Prerelease        bool                    `json:"prerelease,omitempty"`
	DependsOnID       string                  `json:"depends_on_id,omitempty"`
	Attempts          int                     `json:"attempts"`
	LastError         string                  `json:"last_error,omitempty"`
	ResultNumber      int                     `json:"result_number,omitempty"`
	ResultURL         string                  `json:"result_url,omitempty"`
	CreatedAt         time.Time               `json:"created_at"`
	UpdatedAt         time.Time               `json:"updated_at"`
	LastAttemptAt     *time.Time              `json:"last_attempt_at,omitempty"`
	FinishedAt        *time.Time              `json:"finished_at,omitempty"`
}

