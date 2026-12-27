package ports

import (
	"context"
	"idios/internal/domain"
	"time"
)

// RepositoryHubStore persists IDIOS-local provider links and organization metadata. It never
// performs network calls and never writes to a provider.
type RepositoryHubStore interface {
	ListHubConnections(context.Context) ([]domain.HubConnection, error)
	GetHubConnection(context.Context, string) (domain.HubConnection, error)
	SaveHubConnection(context.Context, domain.HubConnection) (domain.HubConnection, error)
	DeleteHubConnection(context.Context, string) error
	SaveHubOAuthState(context.Context, domain.HubOAuthState) error
	ConsumeHubOAuthState(context.Context, string) (domain.HubOAuthState, error)

	ListHubRepositories(context.Context, string, string, string, bool) ([]domain.HubRepository, error)
	GetHubRepository(context.Context, string) (domain.HubRepository, error)
	UpsertHubRepository(context.Context, domain.HubRepository) (domain.HubRepository, error)
	UnlinkHubRepository(context.Context, string) error
	GetProject(context.Context, string) (domain.Project, error)
	ListHubProjects(context.Context, string) ([]domain.HubProjectRepository, error)
	ListHubProjectRepositories(context.Context, string) ([]domain.HubProjectRepository, error)
	LinkHubRepositoryToProject(context.Context, string, string, string, bool) error
	UnlinkHubRepositoryFromProject(context.Context, string, string) error
	SetPrimaryHubProjectRepository(context.Context, string, string) error
	SaveHubRepositoryPreferences(context.Context, domain.HubRepositoryPreferences) (domain.HubRepositoryPreferences, error)
	GetHubRepositoryPreferences(context.Context, string) (domain.HubRepositoryPreferences, error)

	ListHubCollections(context.Context) ([]domain.HubCollection, error)
	SaveHubCollection(context.Context, domain.HubCollection) (domain.HubCollection, error)
	DeleteHubCollection(context.Context, string) error
	AddHubRepositoryToCollection(context.Context, string, string) error
	RemoveHubRepositoryFromCollection(context.Context, string, string) error

	ListHubRepositoryRelations(context.Context, string) ([]domain.HubRepositoryRelation, error)
	CreateHubRepositoryRelation(context.Context, domain.HubRepositoryRelation) (domain.HubRepositoryRelation, error)
	DeleteHubRepositoryRelation(context.Context, string) error
	EnqueueHubSyncOperation(context.Context, domain.HubSyncOperation) (domain.HubSyncOperation, error)
	GetHubSyncOperation(context.Context, string) (domain.HubSyncOperation, error)
	ListHubSyncOperations(context.Context, string, int) ([]domain.HubSyncOperation, error)
	ClaimNextHubSyncOperation(context.Context) (domain.HubSyncOperation, error)
	UpdateHubSyncOperation(context.Context, domain.HubSyncOperation) error
	RetryHubSyncOperation(context.Context, string) (domain.HubSyncOperation, error)
	DiscardHubSyncOperation(context.Context, string) error
	ReassignHubSyncOperation(context.Context, string, string) (domain.HubSyncOperation, error)
	RequeueFailedHubSyncOperations(context.Context) error
	RecoverHubSyncOperations(context.Context, time.Time) error
}
