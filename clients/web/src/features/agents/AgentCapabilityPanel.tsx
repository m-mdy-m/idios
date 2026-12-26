import { useEffect, useState, type FormEvent } from 'react';
import { Activity, Check, CheckCircle2, Clock3, FileKey2, History, Info, LockKeyhole, Shield, ShieldAlert, X } from 'lucide-react';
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

function capabilityName(value: string) {
  return capabilityLabels[value] ?? value;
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
    const nextAvailable = Array.isArray(capabilityResponse?.available) ? capabilityResponse.available : [];
    setAvailable(nextAvailable);
    setGrants(Array.isArray(capabilityResponse?.grants) ? capabilityResponse.grants : []);
    setApprovals(Array.isArray(nextApprovals) ? nextApprovals : []);
    setAudit(Array.isArray(nextAudit) ? nextAudit : []);
    setExecutionNote(typeof capabilityResponse?.execution_note === 'string' ? capabilityResponse.execution_note : '');
    if (!nextAvailable.includes(capability)) setCapability(nextAvailable[0] ?? '');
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
      setCapability((current) => nextAvailable.includes(current) ? current : (nextAvailable[0] ?? ''));
    }).catch((cause: unknown) => {
      if (active) setError(cause instanceof Error ? cause.message : 'Could not load agent permissions.');
    });
    return () => { active = false; };
  }, [agentId, auditEventFilter, auditDecisionFilter]);

  async function requestApproval(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!capability || !resource.trim() || resource.trim().includes('*')) return;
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
  const activeGrants = grants.filter((item) => !item.revoked_at);
  const revokedGrants = grants.filter((item) => Boolean(item.revoked_at));
  const hasWildcardResource = resource.trim().includes('*');

  return <Card className="agent-capability-panel">
    <header className="agent-capability-panel__header">
      <div className="agent-capability-panel__title">
        <span className="agent-capability-panel__icon"><Shield size={22} /></span>
        <div>
          <span className="eyebrow">ACCESS CONTROL</span>
          <h2>Permissions &amp; audit</h2>
          <p>Review access requests, manage approved resources, and inspect every decision.</p>
        </div>
      </div>
      <Badge tone="amber"><LockKeyhole size={13} /> Deny by default</Badge>
    </header>

    <div className="agent-capability-panel__overview" aria-label="Permission overview">
      <div className="agent-capability-panel__metric agent-capability-panel__metric--pending">
        <span><Clock3 size={15} /> Awaiting review</span>
        <strong>{pendingApprovals.length}</strong>
        <small>Requests that need a decision</small>
      </div>
      <div className="agent-capability-panel__metric agent-capability-panel__metric--active">
        <span><FileKey2 size={15} /> Active grants</span>
        <strong>{activeGrants.length}</strong>
        <small>Exact resources currently allowed</small>
      </div>
      <div className="agent-capability-panel__metric">
        <span><History size={15} /> Revoked grants</span>
        <strong>{revokedGrants.length}</strong>
        <small>Previously approved access</small>
      </div>
      <div className="agent-capability-panel__metric">
        <span><Activity size={15} /> Audit entries</span>
        <strong>{audit.length}</strong>
        <small>Recent recorded events</small>
      </div>
    </div>

    <section className="agent-capability-panel__policy" aria-label="Permission policy">
      <div>
        <span className="agent-capability-panel__policy-mark"><LockKeyhole size={15} /></span>
        <div><strong>Nothing is allowed automatically</strong><p>A request stays blocked until you approve it.</p></div>
      </div>
      <div>
        <span className="agent-capability-panel__policy-mark"><FileKey2 size={15} /></span>
        <div><strong>One exact resource per grant</strong><p>Use a precise file path or endpoint, not a broad scope.</p></div>
      </div>
      <div>
        <span className="agent-capability-panel__policy-mark"><ShieldAlert size={15} /></span>
        <div><strong>No wildcard access</strong><p>Wildcard patterns are rejected by the capability broker.</p></div>
      </div>
    </section>

    {executionNote && <div className="agent-capability-panel__runtime-note" role="note">
      <Info size={16} /><span>{executionNote}</span>
    </div>}
    {error && <div className="notice notice--error" role="alert">{error}</div>}
    {notice && <div className="notice" role="status">{notice}</div>}

    <section className="agent-capability-panel__request">
      <div className="agent-capability-panel__section-heading">
        <div><span className="eyebrow">NEW REQUEST</span><h3>Request a permission</h3><p>Specify the smallest resource this agent needs. Submitting does not grant access.</p></div>
      </div>
      <form className="agent-capability-panel__form" onSubmit={(event) => void requestApproval(event)}>
        <label className="agent-capability-panel__field">
          <span>Capability</span>
          <select value={capability} onChange={(event) => setCapability(event.target.value)} required disabled={!available.length}>
            {available.length ? available.map((item) => <option key={item} value={item}>{capabilityName(item)} · {item}</option>) : <option value="">No capabilities available</option>}
          </select>
          <small>What action should the agent be allowed to perform?</small>
        </label>
        <label className="agent-capability-panel__field">
          <span>Grant lifetime</span>
          <select value={grantTTLSeconds} onChange={(event) => setGrantTTLSeconds(Number(event.target.value))}>
            <option value={3600}>1 hour</option>
            <option value={28800}>8 hours</option>
            <option value={86400}>24 hours</option>
            <option value={604800}>7 days</option>
            <option value={2592000}>30 days · maximum</option>
          </select>
          <small>Access expires automatically after this period.</small>
        </label>
        <label className="agent-capability-panel__field agent-capability-panel__field--wide">
          <span>Exact resource</span>
          <input value={resource} onChange={(event) => setResource(event.target.value)} placeholder="/workspace/project/README.md or https://api.example.test/v1" maxLength={1024} required aria-invalid={hasWildcardResource} />
          <small>{hasWildcardResource ? 'Wildcard patterns are not allowed. Enter one exact path or URL.' : 'Enter one exact path, file, or endpoint. Do not use wildcard patterns.'}</small>
        </label>
        <label className="agent-capability-panel__field agent-capability-panel__field--wide">
          <span>Reason <em>Optional</em></span>
          <textarea value={reason} onChange={(event) => setReason(event.target.value)} placeholder="Explain what task requires this access and why…" maxLength={1000} rows={3} />
        </label>
        <div className="agent-capability-panel__form-footer">
          <p><ShieldAlert size={14} /> Access remains denied while this request is pending.</p>
          <Button type="submit" disabled={Boolean(busy) || !capability || !resource.trim() || hasWildcardResource} loading={busy === 'request'}>
            <Shield size={15} /> Submit for approval
          </Button>
        </div>
      </form>
    </section>

    <section className="agent-capability-panel__section">
      <div className="agent-capability-panel__section-heading">
        <div><span className="eyebrow">NEEDS YOUR DECISION</span><h3>Pending approvals</h3><p>Review the requested action and resource before allowing it.</p></div>
        <Badge tone={pendingApprovals.length ? 'amber' : 'neutral'}>{pendingApprovals.length} pending</Badge>
      </div>
      {pendingApprovals.length ? <div className="agent-capability-panel__items">
        {pendingApprovals.map((item) => <article className="agent-capability-panel__item agent-capability-panel__item--pending" key={item.id}>
          <div className="agent-capability-panel__item-main">
            <div className="agent-capability-panel__item-heading"><strong>{capabilityName(item.capability)}</strong><Badge tone="amber">Awaiting decision</Badge></div>
            <div className="agent-capability-panel__resource"><span>RESOURCE</span><code>{item.resource}</code></div>
            {item.reason && <p className="agent-capability-panel__reason-text">{item.reason}</p>}
            <div className="agent-capability-panel__meta"><span>Requested {formatTime(item.created_at)}</span><span>Requested lifetime · {Math.round(item.grant_ttl_seconds / 3600)}h</span></div>
          </div>
          <div className="agent-capability-panel__actions">
            <Button disabled={Boolean(busy)} loading={busy === item.id} onClick={() => void decideApproval(item, true)}><Check size={14} /> Approve</Button>
            <Button variant="secondary" disabled={Boolean(busy)} onClick={() => void decideApproval(item, false)}><X size={14} /> Deny</Button>
          </div>
        </article>)}
      </div> : <div className="agent-capability-panel__empty"><CheckCircle2 size={19} /><div><strong>Nothing needs your attention</strong><p>New permission requests will appear here for review.</p></div></div>}
    </section>

    <section className="agent-capability-panel__section">
      <div className="agent-capability-panel__section-heading">
        <div><span className="eyebrow">ACCESS THAT HAS BEEN DECIDED</span><h3>Granted permissions</h3><p>Check whether an approved resource is still accessible or revoke it at any time.</p></div>
        <Badge tone="neutral">{grants.length} total</Badge>
      </div>
      {grants.length ? <div className="agent-capability-panel__items">
        {grants.map((grant) => <article className="agent-capability-panel__item" key={grant.id}>
          <div className="agent-capability-panel__item-main">
            <div className="agent-capability-panel__item-heading"><strong>{capabilityName(grant.capability)}</strong><Badge tone={grant.revoked_at ? 'neutral' : 'green'}>{grant.revoked_at ? 'Revoked' : 'Active'}</Badge></div>
            <div className="agent-capability-panel__resource"><span>RESOURCE</span><code>{grant.resource}</code></div>
            <div className="agent-capability-panel__meta">
              <span>{grant.revoked_at ? 'Revoked ' + formatTime(grant.revoked_at) : 'Granted ' + formatTime(grant.granted_at)}</span>
              {!grant.revoked_at && <span>{grant.expires_at ? 'Expires ' + formatTime(grant.expires_at) : 'No recorded expiry'}</span>}
            </div>
          </div>
          {!grant.revoked_at && <div className="agent-capability-panel__actions">
            <Button variant="secondary" disabled={Boolean(busy)} loading={busy === 'check:' + grant.id} onClick={() => void checkGrant(grant)}><ShieldAlert size={14} /> Check access</Button>
            <Button variant="secondary" disabled={Boolean(busy)} loading={busy === grant.id} onClick={() => void revokeGrant(grant)}><X size={14} /> Revoke</Button>
          </div>}
        </article>)}
      </div> : <div className="agent-capability-panel__empty"><FileKey2 size={19} /><div><strong>No permissions have been approved</strong><p>Approved exact-resource grants will be listed here.</p></div></div>}
    </section>

    <section className="agent-capability-panel__section agent-capability-panel__audit-section">
      <div className="agent-capability-panel__section-heading agent-capability-panel__audit-heading">
        <div><span className="eyebrow">TRACEABILITY</span><h3>Access audit</h3><p>Review permission requests, decisions, checks, and revocations.</p></div>
        <Badge tone="neutral">{audit.length} events</Badge>
      </div>
      <div className="agent-capability-panel__audit-toolbar">
        <label><span>Event</span><select aria-label="Filter audit by event" value={auditEventFilter} onChange={(event) => setAuditEventFilter(event.target.value)}>
          <option value="">All events</option>
          <option value="approval.requested">Approval requested</option>
          <option value="approval.approved">Approval approved</option>
          <option value="approval.denied">Approval denied</option>
          <option value="access.allowed">Access allowed</option>
          <option value="access.denied">Access denied</option>
          <option value="grant.revoked">Grant revoked</option>
        </select></label>
        <label><span>Decision</span><select aria-label="Filter audit by decision" value={auditDecisionFilter} onChange={(event) => setAuditDecisionFilter(event.target.value)}>
          <option value="">All decisions</option>
          <option value="pending">Pending</option>
          <option value="allowed">Allowed</option>
          <option value="denied">Denied</option>
        </select></label>
        <div className="agent-capability-panel__audit-export">
          <a href={api.aiAgentCapabilityAuditExportURL(agentId, 'json', { event: auditEventFilter, decision: auditDecisionFilter })}>Export JSON</a>
          <a href={api.aiAgentCapabilityAuditExportURL(agentId, 'csv', { event: auditEventFilter, decision: auditDecisionFilter })}>Export CSV</a>
        </div>
      </div>
      <div className="agent-capability-panel__audit">
        {audit.slice(0, 20).map((item) => <article className="agent-capability-panel__audit-row" key={item.id}>
          <div className="agent-capability-panel__audit-main">
            <div className="agent-capability-panel__audit-event"><strong>{item.event.replaceAll('.', ' ')}</strong><Badge tone={item.decision === 'allowed' ? 'green' : item.decision === 'pending' ? 'amber' : 'red'}>{item.decision}</Badge></div>
            <span>{capabilityName(item.capability)}</span>
            <code>{item.resource}</code>
            {item.reason && <small>{item.reason}</small>}
          </div>
          <time>{formatTime(item.created_at)}</time>
        </article>)}
        {!audit.length && <div className="agent-capability-panel__empty"><Activity size={19} /><div><strong>No audit events match</strong><p>Try a different filter or check back after the next permission event.</p></div></div>}
      </div>
    </section>
  </Card>;
}
