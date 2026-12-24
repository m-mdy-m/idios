import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { AlertCircle, ArrowDownToLine, CheckCircle2, Clock3, GitBranch, GitCommitHorizontal, GitMerge, GitPullRequest, RefreshCw, RotateCcw, Send, Tag, Trash2 } from 'lucide-react';
import { api } from '@/lib/api';
import type { HubConnection, HubRepository, HubSyncOperation, HubSyncOperationStatus, LocalGitBranch, LocalGitTag, Repository } from '@/types/idios';
import { Badge, Button, Field } from '@/design-system';
import './HubSyncCenter.css';

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : 'The sync request failed.';
}

function newIdempotencyKey(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') return crypto.randomUUID();
  return `idios-${Date.now()}-${Math.random().toString(36).slice(2)}`;
}

function statusTone(status: HubSyncOperationStatus): 'green' | 'blue' | 'amber' | 'red' | 'neutral' {
  if (status === 'succeeded') return 'green';
  if (status === 'running') return 'blue';
  if (status === 'blocked') return 'amber';
  if (status === 'failed') return 'red';
  return 'neutral';
}

function statusLabel(status: HubSyncOperationStatus): string {
  switch (status) {
    case 'queued': return 'Queued';
    case 'running': return 'Running';
    case 'succeeded': return 'Succeeded';
    case 'blocked': return 'Needs attention';
    case 'failed': return 'Failed';
    case 'discarded': return 'Discarded';
  }
}

function operationLabel(operation: HubSyncOperation): string {
  switch (operation.type) {
    case 'push_branch': return `Push ${operation.local_branch || 'branch'} → ${operation.remote_branch || operation.local_branch || 'remote'}`;
    case 'push_tag': return `Push tag ${operation.tag_name || ''}`;
    case 'create_change_request': return `Create Change Request: ${operation.title || operation.full_path}`;
    case 'update_change_request': return `Update Change Request #${operation.change_number || ''}`;
    case 'publish_release': return `Publish release ${operation.release_name || operation.tag_name || ''}`;
  }
}

type SyncCenterProps = { compact?: boolean };

export function HubSyncCenter({ compact = false }: SyncCenterProps) {
  const [localRepositories, setLocalRepositories] = useState<Repository[]>([]);
  const [remoteRepositories, setRemoteRepositories] = useState<HubRepository[]>([]);
  const [connections, setConnections] = useState<HubConnection[]>([]);
  const [operations, setOperations] = useState<HubSyncOperation[]>([]);
  const [branches, setBranches] = useState<LocalGitBranch[]>([]);
  const [tags, setTags] = useState<LocalGitTag[]>([]);
  const [localRepositoryID, setLocalRepositoryID] = useState('');
  const [remoteRepositoryID, setRemoteRepositoryID] = useState('');
  const [syncConnectionID, setSyncConnectionID] = useState('');
  const [localBranch, setLocalBranch] = useState('');
  const [remoteBranch, setRemoteBranch] = useState('');
  const [targetBranch, setTargetBranch] = useState('');
  const [changeTitle, setChangeTitle] = useState('');
  const [changeBody, setChangeBody] = useState('');
  const [changeNumber, setChangeNumber] = useState('');
  const [updateTitle, setUpdateTitle] = useState('');
  const [updateBody, setUpdateBody] = useState('');
  const [tagName, setTagName] = useState('');
  const [releaseName, setReleaseName] = useState('');
  const [releaseNotes, setReleaseNotes] = useState('');
  const [releaseDraft, setReleaseDraft] = useState(false);
  const [releasePrerelease, setReleasePrerelease] = useState(false);
  const [statusFilter, setStatusFilter] = useState('');
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const idempotencyKeys = useRef(new Map<string, string>());

  const selectedRemote = useMemo(
    () => remoteRepositories.find((item) => item.id === remoteRepositoryID) ?? null,
    [remoteRepositories, remoteRepositoryID],
  );
  const matchingConnections = useMemo(
    () => selectedRemote ? connections.filter((item) => item.provider === selectedRemote.provider && item.host === selectedRemote.host && item.status === 'connected') : [],
    [connections, selectedRemote],
  );
  const selectedLocal = useMemo(
    () => localRepositories.find((item) => item.id === localRepositoryID) ?? null,
    [localRepositories, localRepositoryID],
  );
  const filteredOperations = useMemo(
    () => statusFilter ? operations.filter((item) => item.status === statusFilter) : operations,
    [operations, statusFilter],
  );

  const refresh = useCallback(async () => {
    setLoading(true);
    setError('');
    try {
      const [locals, remotes, accounts, queue] = await Promise.all([
        api.repositories(),
        api.hubRepositories(),
        api.hubConnections(),
        api.hubSyncOperations('', 200),
      ]);
      setLocalRepositories(locals);
      setRemoteRepositories(remotes);
      setConnections(accounts);
      setOperations(queue);
      setLocalRepositoryID((current) => locals.some((item) => item.id === current) ? current : locals[0]?.id ?? '');
      setRemoteRepositoryID((current) => remotes.some((item) => item.id === current) ? current : remotes[0]?.id ?? '');
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => { void refresh(); }, [refresh]);

  useEffect(() => {
    let active = true;
    if (!localRepositoryID) {
      setBranches([]);
      setTags([]);
      setLocalBranch('');
      return () => { active = false; };
    }
    void Promise.all([api.localGitBranches(localRepositoryID), api.localGitTags(localRepositoryID)])
      .then(([nextBranches, nextTags]) => {
        if (!active) return;
        setBranches(nextBranches);
        setTags(nextTags);
        setLocalBranch((current) => nextBranches.some((item) => item.name === current)
          ? current
          : nextBranches.find((item) => item.current)?.name ?? nextBranches[0]?.name ?? '');
        setTagName((current) => nextTags.some((item) => item.name === current) ? current : nextTags[0]?.name ?? '');
      })
      .catch((err) => { if (active) setError(errorMessage(err)); });
    return () => { active = false; };
  }, [localRepositoryID]);

  useEffect(() => {
    if (!selectedRemote) {
      setSyncConnectionID('');
      return;
    }
    setSyncConnectionID((current) => matchingConnections.some((item) => item.id === current)
      ? current
      : matchingConnections.find((item) => item.id === selectedRemote.connection_id)?.id ?? matchingConnections[0]?.id ?? '');
  }, [selectedRemote?.id, selectedRemote?.connection_id, matchingConnections]);

  useEffect(() => {
    if (!selectedRemote) {
      setRemoteBranch('');
      setTargetBranch('');
      return;
    }
    setRemoteBranch((current) => current || localBranch);
    setTargetBranch(selectedRemote.default_branch || 'main');
  }, [selectedRemote?.id, selectedRemote?.default_branch, localBranch]);

  function idempotencyKeyFor(signature: string): string {
    const current = idempotencyKeys.current.get(signature);
    if (current) return current;
    const created = newIdempotencyKey();
    idempotencyKeys.current.set(signature, created);
    return created;
  }

  async function perform(action: () => Promise<unknown>, success: string) {
    setBusy(true);
    setError('');
    setNotice('');
    try {
      await action();
      setNotice(success);
      await refresh();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  }

  async function queueBranchPush() {
    if (!selectedRemote || !selectedLocal || !localBranch.trim() || !remoteBranch.trim()) return;
    const signature = `branch:${selectedRemote.id}:${selectedLocal.id}:${syncConnectionID}:${localBranch.trim()}:${remoteBranch.trim()}`;
    await perform(async () => {
      await api.enqueueHubSyncBranch({
        hub_repository_id: selectedRemote.id,
        connection_id: syncConnectionID,
        local_repository_id: selectedLocal.id,
        local_branch: localBranch.trim(),
        remote_branch: remoteBranch.trim(),
        idempotency_key: idempotencyKeyFor(signature),
      });
      idempotencyKeys.current.delete(signature);
    }, 'Branch push queued. IDIOS will publish it when the provider is reachable.');
  }

  async function queueChangeRequest() {
    if (!selectedRemote || !selectedLocal || !localBranch.trim() || !remoteBranch.trim() || !targetBranch.trim() || !changeTitle.trim()) return;
    const signature = `change:${selectedRemote.id}:${selectedLocal.id}:${syncConnectionID}:${localBranch.trim()}:${remoteBranch.trim()}:${targetBranch.trim()}:${changeTitle.trim()}:${changeBody}`;
    await perform(async () => {
      await api.enqueueHubSyncChange({
        hub_repository_id: selectedRemote.id,
        connection_id: syncConnectionID,
        local_repository_id: selectedLocal.id,
        local_branch: localBranch.trim(),
        remote_branch: remoteBranch.trim(),
        target_branch: targetBranch.trim(),
        title: changeTitle.trim(),
        body: changeBody,
        idempotency_key: idempotencyKeyFor(signature),
      });
      idempotencyKeys.current.delete(signature);
      setChangeTitle('');
      setChangeBody('');
    }, 'Branch push and Change Request creation queued in dependency order.');
  }


  async function queueChangeUpdate() {
    if (!selectedRemote || !selectedLocal || !Number.isInteger(Number(changeNumber)) || Number(changeNumber) < 1 || !updateTitle.trim()) return;
    const number = Number(changeNumber);
    const signature = `change-update:${selectedRemote.id}:${selectedLocal.id}:${syncConnectionID}:${number}:${updateTitle.trim()}:${updateBody}`;
    await perform(async () => {
      await api.enqueueHubSyncChangeUpdate({
        hub_repository_id: selectedRemote.id,
        connection_id: syncConnectionID,
        local_repository_id: selectedLocal.id,
        change_number: number,
        title: updateTitle.trim(),
        body: updateBody,
        idempotency_key: idempotencyKeyFor(signature),
      });
      idempotencyKeys.current.delete(signature);
      setUpdateTitle('');
      setUpdateBody('');
    }, 'Change Request update queued.');
  }

  async function queueTagPush() {
    if (!selectedRemote || !selectedLocal || !tagName.trim()) return;
    const signature = `tag:${selectedRemote.id}:${selectedLocal.id}:${syncConnectionID}:${tagName.trim()}`;
    await perform(async () => {
      await api.enqueueHubSyncTag({
        hub_repository_id: selectedRemote.id,
        connection_id: syncConnectionID,
        local_repository_id: selectedLocal.id,
        tag_name: tagName.trim(),
        idempotency_key: idempotencyKeyFor(signature),
      });
      idempotencyKeys.current.delete(signature);
    }, 'Tag publication queued.');
  }

  async function queueRelease() {
    if (!selectedRemote || !selectedLocal || !tagName.trim() || !releaseName.trim()) return;
    const signature = `release:${selectedRemote.id}:${selectedLocal.id}:${syncConnectionID}:${tagName.trim()}:${releaseName.trim()}:${releaseNotes}:${releaseDraft}:${releasePrerelease}`;
    await perform(async () => {
      await api.enqueueHubSyncRelease({
        hub_repository_id: selectedRemote.id,
        connection_id: syncConnectionID,
        local_repository_id: selectedLocal.id,
        tag_name: tagName.trim(),
        release_name: releaseName.trim(),
        release_notes: releaseNotes,
        draft: releaseDraft,
        prerelease: releasePrerelease,
        idempotency_key: idempotencyKeyFor(signature),
      });
      idempotencyKeys.current.delete(signature);
      setReleaseName('');
      setReleaseNotes('');
    }, 'Tag push and release publication queued in dependency order.');
  }

  async function runNow() {
    await perform(async () => { await api.runHubSync(30); }, 'Sync queue processed.');
  }

  async function retry(item: HubSyncOperation) {
    await perform(async () => { await api.retryHubSyncOperation(item.id); }, 'Operation returned to the queue.');
  }

  async function discard(item: HubSyncOperation) {
    if (!window.confirm(`Discard “${operationLabel(item)}”? The local Git work will not be deleted.`)) return;
    await perform(async () => { await api.discardHubSyncOperation(item.id); }, 'Queued operation discarded. Local Git work was preserved.');
  }

  async function resolve(item: HubSyncOperation, strategy: 'rebase' | 'merge') {
    const description = strategy === 'rebase' ? 'rebase local branch onto the remote branch' : 'merge the remote branch into the local branch';
    if (!window.confirm(`Fetch the remote branch and ${description}? Make sure your working tree is clean.`)) return;
    await perform(async () => { await api.resolveHubSyncConflict(item.id, strategy); }, `Conflict resolved using ${strategy}; push was re-queued.`);
  }

  async function reassign(item: HubSyncOperation, connectionID: string) {
    if (!connectionID) return;
    await perform(async () => { await api.reassignHubSyncOperation(item.id, connectionID); }, 'Operation reassigned to the selected provider account.');
  }

  return (
    <section className={compact ? 'hub-sync hub-sync--compact' : 'hub-sync'}>
      <header className="hub-sync__header">
        <div>
          <div className="hub-sync__eyebrow"><GitCommitHorizontal size={13}/> Offline publishing</div>
          <h3>Sync Center</h3>
          <p>Queue remote work while offline. Local commits, branches and tags remain usable independently.</p>
        </div>
        <div className="hub-sync__header-actions">
          <Button type="button" variant="secondary" disabled={busy || loading} onClick={() => void refresh()}><RefreshCw size={13}/> Refresh</Button>
          <Button type="button" disabled={busy || loading || !operations.some((item) => ['queued','failed'].includes(item.status))} onClick={() => void runNow()}><Send size={13}/> Sync now</Button>
        </div>
      </header>

      {error && <div className="hub-sync__notice hub-sync__notice--error" role="alert"><AlertCircle size={14}/>{error}</div>}
      {notice && <div className="hub-sync__notice hub-sync__notice--success" role="status"><CheckCircle2 size={14}/>{notice}</div>}

      <div className="hub-sync__compose">
        <div className="hub-sync__fields">
          <Field label="Local repository">
            <select value={localRepositoryID} onChange={(event) => setLocalRepositoryID(event.target.value)} disabled={busy || loading}>
              <option value="">Choose local repository…</option>
              {localRepositories.map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
            </select>
          </Field>
          <Field label="Linked remote repository">
            <select value={remoteRepositoryID} onChange={(event) => setRemoteRepositoryID(event.target.value)} disabled={busy || loading}>
              <option value="">Choose linked remote…</option>
              {remoteRepositories.map((item) => <option key={item.id} value={item.id}>{item.provider} · {item.full_path}</option>)}
            </select>
          </Field>
          <Field label="Local branch">
            <select value={localBranch} onChange={(event) => setLocalBranch(event.target.value)} disabled={busy || !branches.length}>
              <option value="">Choose local branch…</option>
              {branches.map((item) => <option key={item.name} value={item.name}>{item.name}{item.current ? ' · current' : ''}</option>)}
            </select>
          </Field>
          <Field label="Remote branch">
            <input value={remoteBranch} onChange={(event) => setRemoteBranch(event.target.value)} placeholder={localBranch || 'feature/branch'} disabled={busy}/>
          </Field>
          <Field label="Provider account">
            <select value={syncConnectionID} onChange={(event) => setSyncConnectionID(event.target.value)} disabled={busy || !matchingConnections.length}>
              <option value="">Choose connected account…</option>
              {matchingConnections.map((item) => <option key={item.id} value={item.id}>{item.account_name} · {item.display_name}</option>)}
            </select>
          </Field>
          <Field label="Target branch">
            <input value={targetBranch} onChange={(event) => setTargetBranch(event.target.value)} placeholder={selectedRemote?.default_branch || 'main'} disabled={busy || !selectedRemote}/>
          </Field>
        </div>
        <div className="hub-sync__compose-actions">
          <Button type="button" variant="secondary" disabled={busy || !selectedLocal || !selectedRemote || selectedRemote.provider === 'sourceforge' || !localBranch || !remoteBranch.trim() || !syncConnectionID} onClick={() => void queueBranchPush()}><GitBranch size={13}/> Queue branch push</Button>
        </div>

        <details className="hub-sync__details">
          <summary><GitPullRequest size={14}/> Queue a Change Request (push first)</summary>
          <div className="hub-sync__fields">
            <Field label="Title"><input value={changeTitle} onChange={(event) => setChangeTitle(event.target.value)} maxLength={256} placeholder="Describe this change" disabled={busy}/></Field>
            <Field label="Description"><textarea value={changeBody} onChange={(event) => setChangeBody(event.target.value)} rows={3} maxLength={20000} disabled={busy}/></Field>
          </div>
          <p className="hub-sync__hint">IDIOS creates a branch-push operation first. The Change Request stays queued until the push succeeds.</p>
          <Button type="button" disabled={busy || !selectedLocal || !selectedRemote || !localBranch || !remoteBranch.trim() || !targetBranch.trim() || !changeTitle.trim() || !syncConnectionID || selectedRemote?.provider === 'sourceforge'} onClick={() => void queueChangeRequest()}><GitPullRequest size={13}/> Queue push + Change Request</Button>
        </details>

        <details className="hub-sync__details">
          <summary><GitPullRequest size={14}/> Queue a Change Request update</summary>
          <div className="hub-sync__fields">
            <Field label="Change Request number"><input type="number" min={1} step={1} value={changeNumber} onChange={(event) => setChangeNumber(event.target.value)} placeholder="42" disabled={busy}/></Field>
            <Field label="Updated title"><input value={updateTitle} onChange={(event) => setUpdateTitle(event.target.value)} maxLength={256} placeholder="New title" disabled={busy}/></Field>
            <Field label="Updated description"><textarea value={updateBody} onChange={(event) => setUpdateBody(event.target.value)} rows={3} maxLength={20000} disabled={busy}/></Field>
          </div>
          <Button type="button" disabled={busy || !selectedRemote || !selectedLocal || !changeNumber || Number(changeNumber) < 1 || !updateTitle.trim() || matchingConnections.length === 0 || selectedRemote?.provider === 'sourceforge'} onClick={() => void queueChangeUpdate()}><GitPullRequest size={13}/> Queue update</Button>
        </details>

        <details className="hub-sync__details">
          <summary><Tag size={14}/> Queue a tag or release</summary>
          <div className="hub-sync__fields">
            <Field label="Local Git tag">
              <select value={tagName} onChange={(event) => setTagName(event.target.value)} disabled={busy || !tags.length}>
                <option value="">Choose an existing tag…</option>
                {tags.map((item) => <option key={item.name} value={item.name}>{item.name}</option>)}
              </select>
            </Field>
            <Field label="Release name"><input value={releaseName} onChange={(event) => setReleaseName(event.target.value)} placeholder="v1.0.0" disabled={busy}/></Field>
            <Field label="Release notes"><textarea value={releaseNotes} onChange={(event) => setReleaseNotes(event.target.value)} rows={3} disabled={busy}/></Field>
          </div>
          <div className="hub-sync__checks">
            <label><input type="checkbox" checked={releaseDraft} onChange={(event) => setReleaseDraft(event.target.checked)} disabled={busy}/> Draft</label>
            <label><input type="checkbox" checked={releasePrerelease} onChange={(event) => setReleasePrerelease(event.target.checked)} disabled={busy}/> Pre-release</label>
          </div>
          <div className="hub-sync__compose-actions">
            <Button type="button" variant="secondary" disabled={busy || !selectedRemote || selectedRemote.provider === 'sourceforge' || !selectedLocal || !tagName || matchingConnections.length === 0} onClick={() => void queueTagPush()}><Tag size={13}/> Queue tag push</Button>
            <Button type="button" disabled={busy || !selectedRemote || !selectedLocal || !tagName || !releaseName.trim() || matchingConnections.length === 0 || selectedRemote?.provider === 'sourceforge'} onClick={() => void queueRelease()}><GitCommitHorizontal size={13}/> Queue tag + release</Button>
          </div>
          <p className="hub-sync__hint">Release publication waits until the tag is pushed successfully. SourceForge does not expose a documented Releases API.</p>
        </details>
        {!selectedLocal && !loading && <p className="hub-sync__hint">Create or select a local repository and initialize or clone a real Git working copy first.</p>}
        {selectedLocal && branches.length === 0 && !loading && <p className="hub-sync__hint">No local Git branches are available. Initialize or clone a working copy in Local Git before queuing remote work.</p>}
        {selectedRemote?.provider === 'sourceforge' && <p className="hub-sync__hint">SourceForge remote publishing is not yet enabled in this outbox because its account token is not a Git transport credential. Local commits and tags remain available; use the provider's SSH workflow outside Sync Center for now.</p>}
      </div>

      <div className="hub-sync__queue-heading">
        <div><h4>Outbox</h4><span>{operations.filter((item) => ['queued','running','blocked','failed'].includes(item.status)).length} pending or needs attention</span></div>
        <Field label="Status">
          <select value={statusFilter} onChange={(event) => setStatusFilter(event.target.value)}>
            <option value="">All statuses</option>
            <option value="queued">Queued</option><option value="running">Running</option>
            <option value="blocked">Blocked</option><option value="failed">Failed</option>
            <option value="succeeded">Succeeded</option><option value="discarded">Discarded</option>
          </select>
        </Field>
      </div>
      <div className="hub-sync__queue">
        {filteredOperations.map((item) => {
          const replacements = connections.filter((connection) => connection.provider === item.provider && connection.host === item.host && connection.status === 'connected');
          return <article className="hub-sync__operation" key={item.id}>
            <div className="hub-sync__operation-main">
              <div className="hub-sync__operation-title"><strong>{operationLabel(item)}</strong><Badge tone={statusTone(item.status)}>{statusLabel(item.status)}</Badge></div>
              <span>{item.full_path} · {item.provider} · {item.local_repository_id}</span>
              <small>Attempt {item.attempts} · Added {new Date(item.created_at).toLocaleString()}</small>
              {item.depends_on_id && <small className="hub-sync__dependency">Waits for prerequisite {item.depends_on_id.slice(0, 8)}</small>}
              {item.last_error && <p className="hub-sync__error"><AlertCircle size={13}/>{item.last_error}</p>}
              {item.result_url && <a className="hub-sync__result" href={item.result_url} target="_blank" rel="noreferrer">Open provider result <ArrowDownToLine size={12}/></a>}
            </div>
            <div className="hub-sync__operation-actions">
              {(item.status === 'failed' || item.status === 'blocked') && <Button type="button" variant="secondary" disabled={busy} onClick={() => void retry(item)}><RotateCcw size={12}/> Retry</Button>}
              {item.status === 'blocked' && item.type === 'push_branch' && <><Button type="button" variant="secondary" size="sm" disabled={busy} onClick={() => void resolve(item, 'rebase')}><GitMerge size={12}/> Rebase</Button><Button type="button" variant="secondary" size="sm" disabled={busy} onClick={() => void resolve(item, 'merge')}><GitMerge size={12}/> Merge</Button></>}
              {(item.status === 'failed' || item.status === 'blocked' || item.status === 'queued') && replacements.length > 0 && item.status !== 'queued' && <select aria-label="Reassign provider account" defaultValue="" disabled={busy} onChange={(event) => void reassign(item, event.target.value)}>
                <option value="">Reassign account…</option>
                {replacements.map((connection) => <option key={connection.id} value={connection.id}>{connection.account_name}</option>)}
              </select>}
              {['queued','failed','blocked'].includes(item.status) && <Button type="button" variant="ghost" size="sm" disabled={busy} onClick={() => void discard(item)}><Trash2 size={12}/> Discard</Button>}
            </div>
          </article>;
        })}
        {!filteredOperations.length && <div className="hub-sync__empty"><Clock3 size={18}/><span>{loading ? 'Loading outbox…' : 'No operations in this view.'}</span></div>}
      </div>
      {selectedRemote && matchingConnections.length === 0 && <p className="hub-sync__hint">The selected remote has no connected matching account. Reconnect a {selectedRemote.provider} account for {selectedRemote.host} to queue new operations.</p>}
    </section>
  );
}
