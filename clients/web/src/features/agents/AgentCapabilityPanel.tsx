import { useEffect, useState, type FormEvent } from 'react';
import { Check, LockKeyhole, Shield, ShieldAlert, X } from 'lucide-react';
import {
  api,
  type AgentCapabilityApproval,
  type AgentCapabilityAuditEvent,
  type AgentCapabilityGrant,
} from '@/lib/api';
import { Badge, Button, Card } from '@/design-system';
import './AgentCapabilityPanel.css';

interface Props {
  agentId: string;
}

const capabilityLabels: Record<string, string> = {
  'workspace.read': 'Read selected workspace context',
  'filesystem.read': 'Read files',
  'filesystem.write': 'Write files',
  'network.request': 'Make network requests',
  'process.execute': 'Execute a process',
  'browser.control': 'Control a browser',
  'notifications.send': 'Send notifications',
};

function formatTime(value?: string) {
  if (!value) return '—';
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

export function AgentCapabilityPanel({ agentId }: Props) {
  const [available, setAvailable] = useState<string[]>([]);
  const [grants, setGrants] = useState<AgentCapabilityGrant[]>([]);
  const [approvals, setApprovals] = useState<AgentCapabilityApproval[]>([]);
  const [audit, setAudit] = useState<AgentCapabilityAuditEvent[]>([]);
  const [capability, setCapability] = useState('workspace.read');
  const [resource, setResource] = useState('');
  const [reason, setReason] = useState('');
  const [grantTTLSeconds, setGrantTTLSeconds] = useState(86400);
  const [busy, setBusy] = useState('');
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [executionNote, setExecutionNote] = useState('');
  const [auditEventFilter, setAuditEventFilter] = useState('');
  const [auditDecisionFilter, setAuditDecisionFilter] = useState('');

  async function refresh() {
    const [capabilityResponse, nextApprovals, nextAudit] = await Promise.all([
      api.aiAgentCapabilities(agentId),
      api.aiAgentCapabilityApprovals(agentId),
      api.aiAgentCapabilityAudit(agentId, 100, { event: auditEventFilter, decision: auditDecisionFilter }),
    ]);
    setAvailable(Array.isArray(capabilityResponse?.available) ? capabilityResponse.available : []);
    setGrants(Array.isArray(capabilityResponse?.grants) ? capabilityResponse.grants : []);
    setApprovals(Array.isArray(nextApprovals) ? nextApprovals : []);
    setAudit(Array.isArray(nextAudit) ? nextAudit : []);
    setExecutionNote(typeof capabilityResponse?.execution_note === 'string' ? capabilityResponse.execution_note : '');
  }

  useEffect(() => {
    let active = true;
    void Promise.all([
      api.aiAgentCapabilities(agentId),
      api.aiAgentCapabilityApprovals(agentId),
      api.aiAgentCapabilityAudit(agentId, 100, { event: auditEventFilter, decision: auditDecisionFilter }),
    ]).then(([capabilityResponse, nextApprovals, nextAudit]) => {
      if (!active) return;
      const nextAvailable = Array.isArray(capabilityResponse?.available) ? capabilityResponse.available : [];
      setAvailable(nextAvailable);
      setGrants(Array.isArray(capabilityResponse?.grants) ? capabilityResponse.grants : []);
      setApprovals(Array.isArray(nextApprovals) ? nextApprovals : []);
      setAudit(Array.isArray(nextAudit) ? nextAudit : []);
      setExecutionNote(typeof capabilityResponse?.execution_note === 'string' ? capabilityResponse.execution_note : '');
      if (!nextAvailable.includes(capability)) {
        setCapability(nextAvailable[0] ?? '');
      }
    }).catch((cause: unknown) => {
      if (active) setError(cause instanceof Error ? cause.message : 'Could not load agent permissions.');
    });
    return () => { active = false; };
  }, [agentId, auditEventFilter, auditDecisionFilter]);

  async function requestApproval(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setBusy('request');
    setError('');
    setNotice('');
    try {
      await api.requestAIAgentCapability(agentId, capability, resource.trim(), reason.trim(), grantTTLSeconds);
      setResource('');
      setReason('');
      await refresh();
      setNotice('Approval request saved. Access remains denied until it is explicitly approved.');
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not create the capability request.');
    } finally {
      setBusy('');
    }
  }

  async function decideApproval(item: AgentCapabilityApproval, approve: boolean) {
    setBusy(item.id);
    setError('');
    setNotice('');
    try {
      if (approve) await api.approveAIAgentCapability(agentId, item.id);
      else await api.denyAIAgentCapability(agentId, item.id);
      await refresh();
      setNotice(approve ? 'Exact-resource permission approved.' : 'Permission request denied.');
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not update this approval.');
    } finally {
      setBusy('');
    }
  }

  async function checkGrant(grant: AgentCapabilityGrant) {
    setBusy('check:' + grant.id);
    setError('');
    setNotice('');
    try {
      const result = await api.checkAIAgentCapability(agentId, grant.capability, grant.resource);
      setNotice(result.allowed ? 'Broker check: allowed for this exact resource.' : 'Broker check: denied. ' + result.reason);
      await refresh();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not check the permission.');
    } finally {
      setBusy('');
    }
  }

  async function revokeGrant(grant: AgentCapabilityGrant) {
    setBusy(grant.id);
    setError('');
    setNotice('');
    try {
      await api.revokeAIAgentCapability(agentId, grant.id);
      await refresh();
      setNotice('Capability grant revoked.');
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not revoke the permission.');
    } finally {
      setBusy('');
    }
  }

  const pendingApprovals = approvals.filter((item) => item.status === 'pending');

  return <Card className="agent-capability-panel">
    <div className="agents-panel-heading">
      <div><span className="eyebrow">PERMISSIONS & AUDIT</span><h2>Capability broker</h2></div>
      <Badge tone="amber"><LockKeyhole size={12} /> Deny by default</Badge>
    </div>
    <p className="agent-capability-panel__intro">
      Permissions are scoped to one exact resource. Wildcards are rejected. A request never grants access until you explicitly approve it.
    </p>
    <div className="agent-capability-panel__notice" role="note">
      <ShieldAlert size={15} />
      <span>{executionNote || 'A grant records authorization only; it does not add a tool that the runtime does not implement.'}</span>
    </div>
    {error && <div className="notice notice--error" role="alert">{error}</div>}
    {notice && <div className="notice" role="status">{notice}</div>}

    <form className="agent-capability-panel__form" onSubmit={(event) => void requestApproval(event)}>
      <label>
        Capability
        <select value={capability} onChange={(event) => setCapability(event.target.value)} required>
          {available.map((item) => <option key={item} value={item}>{capabilityLabels[item] ?? item} · {item}</option>)}
        </select>
      </label>
      <label>
        Exact resource
        <input value={resource} onChange={(event) => setResource(event.target.value)} placeholder="/workspace/project/README.md or https://api.example.test/v1" maxLength={1024} required />
      </label>
      <label className="agent-capability-panel__reason">
        Reason
        <input value={reason} onChange={(event) => setReason(event.target.value)} placeholder="Why does this agent need the permission?" maxLength={1000} />
      </label>
      <label>
        Grant lifetime
        <select value={grantTTLSeconds} onChange={(event) => setGrantTTLSeconds(Number(event.target.value))}>
          <option value={3600}>1 hour</option>
          <option value={28800}>8 hours</option>
          <option value={86400}>24 hours (default)</option>
          <option value={604800}>7 days</option>
          <option value={2592000}>30 days (maximum)</option>
        </select>
      </label>
      <Button className="agents-button--small" type="submit" disabled={Boolean(busy) || !capability || !resource.trim()} loading={busy === 'request'}>
        <Shield size={14} /> Request approval
      </Button>
    </form>

    <section className="agent-capability-panel__section">
      <div className="agent-capability-panel__section-title"><h3>Pending approvals</h3><Badge tone="neutral">{pendingApprovals.length}</Badge></div>
      {pendingApprovals.length ? pendingApprovals.map((item) => <article className="agent-capability-panel__item" key={item.id}>
        <div className="agent-capability-panel__copy">
          <strong>{capabilityLabels[item.capability] ?? item.capability}</strong>
          <code>{item.resource}</code>
          {item.reason && <small>{item.reason}</small>}
          <small>Requested {formatTime(item.created_at)} · grant lifetime {Math.round(item.grant_ttl_seconds / 3600)}h</small>
        </div>
        <div className="agent-capability-panel__actions">
          <Button className="agents-button--small" disabled={Boolean(busy)} loading={busy === item.id} onClick={() => void decideApproval(item, true)}><Check size={13} /> Approve</Button>
          <Button className="agents-button--small" variant="secondary" disabled={Boolean(busy)} onClick={() => void decideApproval(item, false)}><X size={13} /> Deny</Button>
        </div>
      </article>) : <p className="agents-memory-empty">No pending permission requests.</p>}
    </section>

    <section className="agent-capability-panel__section">
      <div className="agent-capability-panel__section-title"><h3>Granted and revoked</h3><Badge tone="neutral">{grants.length}</Badge></div>
      {grants.length ? grants.map((grant) => <article className="agent-capability-panel__item" key={grant.id}>
        <div className="agent-capability-panel__copy">
          <div className="agent-capability-panel__grant-title">
            <strong>{capabilityLabels[grant.capability] ?? grant.capability}</strong>
            <Badge tone={grant.revoked_at ? 'neutral' : 'green'}>{grant.revoked_at ? 'Revoked' : 'Active'}</Badge>
          </div>
          <code>{grant.resource}</code>
          <small>{grant.revoked_at ? 'Revoked ' + formatTime(grant.revoked_at) : 'Granted ' + formatTime(grant.granted_at)}</small>
          {!grant.revoked_at && <small>{grant.expires_at ? 'Expires ' + formatTime(grant.expires_at) : 'Legacy grant has no recorded expiry'}</small>}
        </div>
        {!grant.revoked_at && <div className="agent-capability-panel__actions">
          <Button className="agents-button--small" variant="secondary" disabled={Boolean(busy)} loading={busy === 'check:' + grant.id} onClick={() => void checkGrant(grant)}><ShieldAlert size={13} /> Check</Button>
          <Button className="agents-button--small" variant="secondary" disabled={Boolean(busy)} loading={busy === grant.id} onClick={() => void revokeGrant(grant)}><X size={13} /> Revoke</Button>
        </div>}
      </article>) : <p className="agents-memory-empty">No permissions have been approved for this agent.</p>}
    </section>

    <section className="agent-capability-panel__section">
      <div className="agent-capability-panel__section-title">
        <h3>Access audit</h3><Badge tone="neutral">{audit.length}</Badge>
        <div className="agent-capability-panel__audit-controls">
          <label>
            Event
            <select aria-label="Filter audit by event" value={auditEventFilter} onChange={(event) => setAuditEventFilter(event.target.value)}>
              <option value="">All events</option>
              <option value="approval.requested">Approval requested</option>
              <option value="approval.approved">Approval approved</option>
              <option value="approval.denied">Approval denied</option>
              <option value="access.allowed">Access allowed</option>
              <option value="access.denied">Access denied</option>
              <option value="grant.revoked">Grant revoked</option>
            </select>
          </label>
          <label>
            Decision
            <select aria-label="Filter audit by decision" value={auditDecisionFilter} onChange={(event) => setAuditDecisionFilter(event.target.value)}>
              <option value="">All decisions</option>
              <option value="pending">Pending</option>
              <option value="allowed">Allowed</option>
              <option value="denied">Denied</option>
            </select>
          </label>
          <div className="agent-capability-panel__audit-export">
            <a href={api.aiAgentCapabilityAuditExportURL(agentId, 'json', { event: auditEventFilter, decision: auditDecisionFilter })}>Export JSON</a>
            <a href={api.aiAgentCapabilityAuditExportURL(agentId, 'csv', { event: auditEventFilter, decision: auditDecisionFilter })}>Export CSV</a>
          </div>
        </div>
      </div>
      <div className="agent-capability-panel__audit">
        {audit.slice(0, 20).map((item) => <article className="agent-capability-panel__audit-row" key={item.id}>
          <div><strong>{item.event.replaceAll('.', ' ')}</strong><small>{item.capability} · {item.resource}</small>{item.reason && <small>{item.reason}</small>}</div>
          <div><Badge tone={item.decision === 'allowed' ? 'green' : item.decision === 'pending' ? 'amber' : 'red'}>{item.decision}</Badge><time>{formatTime(item.created_at)}</time></div>
        </article>)}
        {!audit.length && <p className="agents-memory-empty">Permission checks and decisions will be logged here.</p>}
      </div>
    </section>
  </Card>;
}
