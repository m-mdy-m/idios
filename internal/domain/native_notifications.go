package domain

import "time"

// NativeNotificationDraft is an idempotent reminder occurrence. The inbox entry and
// native-delivery record are committed together, even when native delivery is disabled.
type NativeNotificationDraft struct {
	DedupeKey    string
	SourceType   string
	SourceID     string
	Title        string
	Body         string
	Level        string
	ActionURL    string
	NativeEnabled bool
	CreatedAt    time.Time
}

// NativeNotificationDelivery records durable submission state for an operating-system adapter.
// Delivered means the adapter command succeeded; it does not prove that a person saw the banner.
type NativeNotificationDelivery struct {
	ID                string                       `json:"id"`
	NotificationID    string                       `json:"notification_id,omitempty"`
	DedupeKey         string                       `json:"dedupe_key"`
	SourceType        string                       `json:"source_type"`
	SourceID          string                       `json:"source_id,omitempty"`
	Title             string                       `json:"title"`
	Body              string                       `json:"body"`
	ActionURL         string                       `json:"action_url,omitempty"`
	Status            string                       `json:"status"`
	AttemptCount      int                          `json:"attempt_count"`
	LastError         string                       `json:"last_error,omitempty"`
	CreatedAt         time.Time                    `json:"created_at"`
	UpdatedAt         time.Time                    `json:"updated_at"`
	NextAttemptAt     time.Time                    `json:"next_attempt_at"`
	LastAttemptAt     *time.Time                   `json:"last_attempt_at,omitempty"`
	DeliveredAt       *time.Time                   `json:"delivered_at,omitempty"`
	AcknowledgedAt    *time.Time                   `json:"acknowledged_at,omitempty"`
	Attempts          []NativeNotificationAttempt  `json:"attempts"`
	CurrentAttemptID  string                       `json:"-"`
}

type NativeNotificationAttempt struct {
	ID          string     `json:"id"`
	DeliveryID  string     `json:"delivery_id"`
	Number      int        `json:"number"`
	Outcome     string     `json:"outcome"`
	Error       string     `json:"error,omitempty"`
	StartedAt   time.Time  `json:"started_at"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
}
