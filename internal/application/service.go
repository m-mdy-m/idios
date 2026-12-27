package application

import (
	"context"
	"fmt"
	"idios/internal/domain"
	"idios/internal/localgit"
	"idios/internal/ports"
)

type Service struct {
	store ports.CoreStore
	*RepositoryService
	*ProjectService
	*IssueService
	*PullRequestService
	*ConceptService
	*PlanningMetadataService
	*GraphService
	*ActivityService
	*ImportService
	*DemoService
	*NotesService
	*RepositoryHubService
	*LocalGitService
	*HubSyncService
	*QuotesService
	*ProfileService
	*JobsService
	*NotificationsService
	*SchedulerLeaseService
	*SettingsService
	*PlanService
	*ShelfService
	*WorkspaceBackupService
}

// New composes small domain services behind one stable application facade.
// The default deployment stays a single local process; each service has its own port contract
// so it can be tested in isolation or hosted behind a separate adapter when process isolation is warranted.
func New(store ports.Store) *Service {
	repositories := &RepositoryService{store: store}
	issues := &IssueService{store: store}
	notes := &NotesService{store: store}
	shelf := &ShelfService{store: store, repositories: repositories, notes: notes}
	hub := NewRepositoryHubService(store)
	localGit := NewLocalGitService(store, localgit.NewCLIEngine(), DefaultLocalGitWorkspaceRoot())
	hubSync := NewHubSyncService(store, hub, localGit)
	return &Service{
		store:                   store,
		RepositoryService:       repositories,
		ProjectService:          &ProjectService{store: store, issues: issues},
		IssueService:            issues,
		PullRequestService:      &PullRequestService{store: store},
		ConceptService:          &ConceptService{store: store},
		PlanningMetadataService: &PlanningMetadataService{store: store},
		GraphService:            &GraphService{store: store},
		ActivityService:         &ActivityService{store: store},
		ImportService:           &ImportService{store: store},
		DemoService:             &DemoService{store: store},
		NotesService:            notes,
		RepositoryHubService:    hub,
		LocalGitService:         localGit,
		HubSyncService:          hubSync,
		QuotesService:           &QuotesService{store: store},
		ProfileService:          &ProfileService{store: store},
		JobsService:             &JobsService{store: store},
		NotificationsService:    &NotificationsService{store: store},
		SchedulerLeaseService:   &SchedulerLeaseService{store: store},
		SettingsService:         &SettingsService{store: store},
		PlanService:             &PlanService{store: store},
		ShelfService:            shelf,
		WorkspaceBackupService:  &WorkspaceBackupService{store: store},
	}
}

func (s *Service) Close() error                   { return s.store.Close() }
func (s *Service) Ping(ctx context.Context) error { return s.store.Ping(ctx) }

func invalidInput(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %v", domain.ErrInvalid, err)
}

// MimiStore returns Mimi's session storage when the backend provides it.
func (s *Service) MimiStore() (ports.MimiStore, bool) {
	store, ok := s.store.(ports.MimiStore)
	return store, ok
}
