package sqlite

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"idios/internal/domain"
)

func TestAgentCapabilityBrokerDefaultsToDenyAndAuditsEveryCheck(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStore(filepath.Join(t.TempDir(), "agent-capabilities.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	now := time.Date(2026, 12, 25, 13, 0, 0, 0, time.UTC)
	denied, err := store.CheckAIAgentCapability(ctx, "agent-1", domain.AgentCapabilityFilesystemRead, "/workspace/project-a", now)
	if err != nil {
		t.Fatal(err)
	}
	if denied.Allowed || denied.AuditID == "" || denied.GrantID != "" {
		t.Fatalf("ungranted resource decision = %+v, want deny + audit", denied)
	}

	unknown, err := store.CheckAIAgentCapability(ctx, "agent-1", "shell.root",
		"https://user:pass@api.example.test/v2#private-fragment", now)
	if err != nil {
		t.Fatal(err)
	}
	if unknown.Allowed || unknown.AuditID == "" || unknown.Reason == "" {
		t.Fatalf("unknown capability decision = %+v, want deny + audit", unknown)
	}

	if _, err := store.CheckAIAgentCapability(ctx, "agent-1", domain.AgentCapabilityFilesystemRead, "/workspace/*", now); err == nil {
		t.Fatal("wildcard resource should be rejected")
	}

	audit, err := store.ListAIAgentCapabilityAudit(ctx, "agent-1", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(audit) != 2 || audit[0].Decision != "denied" || audit[1].Decision != "denied" {
		t.Fatalf("audit entries = %+v, want two denied decisions", audit)
	}
	var unknownAudit *domain.AgentCapabilityAuditEvent
	for index := range audit {
		if audit[index].Capability == "shell.root" {
			unknownAudit = &audit[index]
		}
	}
	if unknownAudit == nil || unknownAudit.Resource != "https://api.example.test/v2" ||
		strings.Contains(unknownAudit.Resource, "at-rest-secret") ||
		strings.Contains(unknownAudit.Resource, "private-fragment") {
		t.Fatalf("direct capability-check audit leaked a URL credential: %+v", unknownAudit)
	}

	if _, err := store.p().changes(ctx, `UPDATE ai_agent_capability_audit SET decision='allowed' WHERE id=?`, audit[0].ID); err == nil {
		t.Fatal("audit event updates must be rejected")
	}
	if _, err := store.p().changes(ctx, `DELETE FROM ai_agent_capability_audit WHERE id=?`, audit[0].ID); err == nil {
		t.Fatal("audit event deletion must be rejected")
	}
}

func TestAgentCapabilityAuditRedactsMalformedURLsAndQuotedJSONSecretsAtRest(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStore(filepath.Join(t.TempDir(), "agent-capability-redaction.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	_, err = store.CreateAIAgentCapabilityApproval(ctx, domain.AgentCapabilityApproval{
		AgentID: "agent-redaction", Capability: domain.AgentCapabilityNetworkRequest,
		Resource: "https://[::1",
		Reason:   `Operator payload {"client_secret":"json-secret"} token=plain-secret`,
	})
	if err != nil {
		t.Fatal(err)
	}
	items, err := store.ListAIAgentCapabilityAudit(ctx, "agent-redaction", 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("audit entries = %+v err=%v", items, err)
	}
	if items[0].Resource != "[REDACTED_URL]" ||
		strings.Contains(items[0].Reason, "json-secret") ||
		strings.Contains(items[0].Reason, "plain-secret") ||
		!strings.Contains(items[0].Reason, "[REDACTED]") {
		t.Fatalf("malformed URL or quoted JSON secret was persisted: %+v", items[0])
	}
}

func TestAgentCapabilityApprovalCreatesExactGrantAndCanBeRevoked(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStore(filepath.Join(t.TempDir(), "agent-capability-approval.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	now := time.Date(2026, 12, 25, 13, 30, 0, 0, time.UTC)
	request := domain.AgentCapabilityApproval{
		AgentID: "agent-2", Capability: domain.AgentCapabilityNetworkRequest,
		Resource: "https://api.example.test/v1", Reason: "Fetch the approved reference endpoint",
		GrantTTLSeconds: 3600, CreatedAt: now,
	}
	pending, err := store.CreateAIAgentCapabilityApproval(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := store.CreateAIAgentCapabilityApproval(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if pending.ID == "" || duplicate.ID != pending.ID {
		t.Fatalf("duplicate pending approvals = %q and %q, want same request", pending.ID, duplicate.ID)
	}

	approvals, err := store.ListAIAgentCapabilityApprovals(ctx, "agent-2", "pending", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(approvals) != 1 {
		t.Fatalf("pending approvals = %d, want 1", len(approvals))
	}

	approved, err := store.DecideAIAgentCapabilityApproval(ctx, "agent-2", pending.ID, true, "local-user", now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if approved.Status != "approved" || approved.DecidedBy != "local-user" || approved.GrantTTLSeconds != 3600 {
		t.Fatalf("approval decision = %+v", approved)
	}
	decision, err := store.CheckAIAgentCapability(ctx, "agent-2", domain.AgentCapabilityNetworkRequest, "https://api.example.test/v1", now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if !decision.Allowed || decision.GrantID == "" {
		t.Fatalf("exact approved resource decision = %+v", decision)
	}
	grants, err := store.ListAIAgentCapabilityGrants(ctx, "agent-2", true)
	if err != nil || len(grants) != 1 || grants[0].ExpiresAt == nil {
		t.Fatalf("expiring grant = %+v err=%v", grants, err)
	}
	wantExpiry := now.Add(time.Minute).Add(time.Hour)
	if !grants[0].ExpiresAt.Equal(wantExpiry) {
		t.Fatalf("grant expiry = %s, want %s", grants[0].ExpiresAt, wantExpiry)
	}
	afterExpiry, err := store.CheckAIAgentCapability(ctx, "agent-2", domain.AgentCapabilityNetworkRequest, "https://api.example.test/v1", wantExpiry.Add(time.Second))
	if err != nil || afterExpiry.Allowed {
		t.Fatalf("expired exact-resource grant = %+v err=%v, want deny", afterExpiry, err)
	}

	otherResource, err := store.CheckAIAgentCapability(ctx, "agent-2", domain.AgentCapabilityNetworkRequest, "https://api.example.test/v2", now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if otherResource.Allowed {
		t.Fatalf("grant leaked to another resource: %+v", otherResource)
	}

	if err := store.RevokeAIAgentCapabilityGrant(ctx, "agent-2", decision.GrantID, "local-user", now.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	afterRevoke, err := store.CheckAIAgentCapability(ctx, "agent-2", domain.AgentCapabilityNetworkRequest, "https://api.example.test/v1", now.Add(4*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if afterRevoke.Allowed {
		t.Fatalf("revoked grant still permits access: %+v", afterRevoke)
	}

	grants, err = store.ListAIAgentCapabilityGrants(ctx, "agent-2", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(grants) != 1 || grants[0].RevokedAt == nil {
		t.Fatalf("revoked grant history = %+v", grants)
	}
}

func TestAgentCapabilityApprovalCannotBeDecidedTwiceOrAcrossAgents(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStore(filepath.Join(t.TempDir(), "agent-capability-one-shot.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	now := time.Now().UTC()
	item, err := store.CreateAIAgentCapabilityApproval(ctx, domain.AgentCapabilityApproval{
		AgentID: "agent-3", Capability: domain.AgentCapabilityFilesystemRead,
		Resource: "/workspace/docs", CreatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.DecideAIAgentCapabilityApproval(ctx, "agent-other", item.ID, true, "local-user", now); err == nil {
		t.Fatal("approval from another agent must not be grantable")
	}
	if _, err := store.DecideAIAgentCapabilityApproval(ctx, "agent-3", item.ID, false, "local-user", now); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DecideAIAgentCapabilityApproval(ctx, "agent-3", item.ID, true, "local-user", now.Add(time.Second)); err == nil {
		t.Fatal("second approval decision should be rejected")
	}
}

func TestAgentCapabilityApprovalRejectsUnboundedGrantLifetime(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStore(filepath.Join(t.TempDir(), "agent-capability-ttl-validation.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	defaultApproval, err := store.CreateAIAgentCapabilityApproval(ctx, domain.AgentCapabilityApproval{
		AgentID: "agent-ttl-default", Capability: domain.AgentCapabilityFilesystemRead,
		Resource: "/workspace/default",
	})
	if err != nil || defaultApproval.GrantTTLSeconds != domain.DefaultAgentCapabilityGrantTTLSeconds {
		t.Fatalf("default grant lifetime = %+v err=%v, want %d seconds",
			defaultApproval, err, domain.DefaultAgentCapabilityGrantTTLSeconds)
	}

	for _, ttl := range []int64{domain.MinAgentCapabilityGrantTTLSeconds - 1, domain.MaxAgentCapabilityGrantTTLSeconds + 1, -1} {
		_, err := store.CreateAIAgentCapabilityApproval(ctx, domain.AgentCapabilityApproval{
			AgentID: "agent-ttl", Capability: domain.AgentCapabilityFilesystemRead,
			Resource: "/workspace/docs", GrantTTLSeconds: ttl,
		})
		if err == nil {
			t.Fatalf("grant lifetime %d seconds should be rejected", ttl)
		}
	}
}
