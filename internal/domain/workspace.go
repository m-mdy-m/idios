package domain

import "time"

type NoteLabel struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Color     string    `json:"color"`
	CreatedAt time.Time `json:"created_at"`
}

type Note struct {
	ID                string      `json:"id"`
	Title             string      `json:"title"`
	Content           string      `json:"content"`
	LinkedEntityType  string      `json:"linked_entity_type,omitempty"`
	LinkedEntityID    string      `json:"linked_entity_id,omitempty"`
	LinkedEntityLabel string      `json:"linked_entity_label,omitempty"`
	GraphVisible      bool        `json:"graph_visible"`
	Labels            []NoteLabel `json:"labels,omitempty"`
	CreatedAt         time.Time   `json:"created_at"`
	UpdatedAt         time.Time   `json:"updated_at"`
}

type PlanTask struct {
	ID          string     `json:"id"`
	PlanID      string     `json:"plan_id"`
	Title       string     `json:"title"`
	Position    int        `json:"position"`
	Done        bool       `json:"done"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
}

type Plan struct {
	ID                string     `json:"id"`
	Title             string     `json:"title"`
	Description       string     `json:"description"`
	PlanDate          string     `json:"plan_date"`
	LinkedEntityType  string     `json:"linked_entity_type,omitempty"`
	LinkedEntityID    string     `json:"linked_entity_id,omitempty"`
	LinkedEntityLabel string     `json:"linked_entity_label,omitempty"`
	Tasks             []PlanTask `json:"tasks"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

type Quote struct {
	ID        string    `json:"id"`
	Text      string    `json:"text"`
	Author    string    `json:"author,omitempty"`
	Source    string    `json:"source,omitempty"`
	SourceURL string    `json:"source_url,omitempty"`
	Category  string    `json:"category,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type ScheduledJob struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Description     string     `json:"description,omitempty"`
	ActionType      string     `json:"action_type"`
	BranchID        *string    `json:"branch_id,omitempty"`
	BranchName      string     `json:"branch_name,omitempty"`
	ScheduleType    string     `json:"schedule_type"`
	IntervalMinutes int        `json:"interval_minutes,omitempty"`
	ScheduleTime    string     `json:"schedule_time,omitempty"`
	ScheduleWeekday int        `json:"schedule_weekday"`
	ScheduleDay     int        `json:"schedule_day,omitempty"`
	Enabled         bool       `json:"enabled"`
	Notify          bool       `json:"notify"`
	NextRunAt       *time.Time `json:"next_run_at,omitempty"`
	LastRunAt       *time.Time `json:"last_run_at,omitempty"`
	CompletedAt     *time.Time `json:"completed_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

type DesktopNotificationDeliveryAttempt struct {
	ID             string     `json:"id"`
	NotificationID string     `json:"notification_id"`
	AttemptNumber  int        `json:"attempt_number"`
	Outcome        string     `json:"outcome"`
	Error          string     `json:"error,omitempty"`
	StartedAt      time.Time  `json:"started_at"`
	FinishedAt     *time.Time `json:"finished_at,omitempty"`
}

type Notification struct {
	ID                            string                                   `json:"id"`
	Title                         string                                   `json:"title"`
	Body                          string                                   `json:"body"`
	Level                         string                                   `json:"level"`
	RelatedEntityType             string                                   `json:"related_entity_type,omitempty"`
	RelatedEntityID               string                                   `json:"related_entity_id,omitempty"`
	ReadAt                        *time.Time                               `json:"read_at,omitempty"`
	CreatedAt                     time.Time                                `json:"created_at"`
	DesktopDeliveryStatus         string                                   `json:"desktop_delivery_status"`
	DesktopDeliveryAttempts       int                                      `json:"desktop_delivery_attempts"`
	DesktopDeliveryRetryCount     int                                      `json:"desktop_delivery_retry_count"`
	DesktopDeliveryNextAttemptAt  *time.Time                               `json:"desktop_delivery_next_attempt_at,omitempty"`
	DesktopDeliveryAcknowledgedAt *time.Time                               `json:"desktop_delivery_acknowledged_at,omitempty"`
	DesktopDeliveredAt            *time.Time                               `json:"desktop_delivered_at,omitempty"`
	DesktopDeliveryError          string                                   `json:"desktop_delivery_error,omitempty"`
	DesktopActionURL              string                                   `json:"-"`
	DesktopDeliveryUpdatedAt      *time.Time                               `json:"desktop_delivery_updated_at,omitempty"`
	DesktopDeliveryHistory        []DesktopNotificationDeliveryAttempt    `json:"desktop_delivery_history,omitempty"`
}

type WorkspaceProfile struct {
	Username  string    `json:"username"`
	FullName  string    `json:"full_name"`
	Focus     string    `json:"focus"`
	Topics    string    `json:"topics"`
	Website   string    `json:"website"`
	Bio       string    `json:"bio"`
	Readme    string    `json:"readme"`
	UpdatedAt time.Time `json:"updated_at"`
}

type WorkspacePin struct {
	EntityType string    `json:"entity_type"`
	EntityID   string    `json:"entity_id"`
	Label      string    `json:"label,omitempty"`
	Color      string    `json:"color"`
	Position   int       `json:"position"`
	CreatedAt  time.Time `json:"created_at"`
}

type SeedReport struct {
	AlreadySeeded bool `json:"already_seeded"`
	Repositories  int  `json:"repositories"`
	Issues        int  `json:"issues"`
	Projects      int  `json:"projects"`
	Concepts      int  `json:"concepts"`
	Notes         int  `json:"notes"`
	Quotes        int  `json:"quotes"`
	Jobs          int  `json:"jobs"`
}
