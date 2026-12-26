package domain

import "time"

const (
	// Capability grants default to one day and may not exceed thirty days.
	DefaultAgentCapabilityGrantTTLSeconds int64 = 24 * 60 * 60
	MinAgentCapabilityGrantTTLSeconds     int64 = 60
	MaxAgentCapabilityGrantTTLSeconds     int64 = 30 * 24 * 60 * 60

	AgentCapabilityWorkspaceRead     = "workspace.read"
	AgentCapabilityFilesystemRead    = "filesystem.read"
	AgentCapabilityFilesystemWrite   = "filesystem.write"
	AgentCapabilityNetworkRequest    = "network.request"
	AgentCapabilityProcessExecute    = "process.execute"
	AgentCapabilityBrowserControl    = "browser.control"
	AgentCapabilityNotificationsSend = "notifications.send"
)

var agentCapabilityNames = []string{
	AgentCapabilityWorkspaceRead,
	AgentCapabilityFilesystemRead,
	AgentCapabilityFilesystemWrite,
	AgentCapabilityNetworkRequest,
	AgentCapabilityProcessExecute,
	AgentCapabilityBrowserControl,
	AgentCapabilityNotificationsSend,
}

// AgentCapabilities returns the fixed capability vocabulary understood by the broker.
// A known capability is not necessarily implemented by an agent tool executor.
func AgentCapabilities() []string {
	return append([]string(nil), agentCapabilityNames...)
}

func IsAgentCapability(value string) bool {
	for _, allowed := range agentCapabilityNames {
		if value == allowed {
			return true
		}
	}
	return false
}

type AgentCapabilityGrant struct {
	ID         string     `json:"id"`
	AgentID    string     `json:"agent_id"`
	Capability string     `json:"capability"`
	Resource   string     `json:"resource"`
	GrantedBy  string     `json:"granted_by"`
	GrantedAt  time.Time  `json:"granted_at"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
}

type AgentCapabilityApproval struct {
	ID              string     `json:"id"`
	AgentID         string     `json:"agent_id"`
	Capability      string     `json:"capability"`
	Resource        string     `json:"resource"`
	Reason          string     `json:"reason,omitempty"`
	GrantTTLSeconds int64      `json:"grant_ttl_seconds"`
	Status          string     `json:"status"`
	CreatedAt       time.Time  `json:"created_at"`
	DecidedAt       *time.Time `json:"decided_at,omitempty"`
	DecidedBy       string     `json:"decided_by,omitempty"`
}

type AgentCapabilityAuditEvent struct {
	ID         string    `json:"id"`
	AgentID    string    `json:"agent_id"`
	Capability string    `json:"capability"`
	Resource   string    `json:"resource"`
	Event      string    `json:"event"`
	Decision   string    `json:"decision"`
	Reason     string    `json:"reason,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

type AgentCapabilityDecision struct {
	Allowed bool   `json:"allowed"`
	Reason  string `json:"reason"`
	GrantID string `json:"grant_id,omitempty"`
	AuditID string `json:"audit_id"`
}
