import { useCallback, useEffect, useMemo, useState, type FormEvent } from 'react';
import {
  ArrowUp, BookOpen, ChevronRight, FileCode2, FileText,
  Folder, FolderOpen, HardDrive, LockKeyhole, RefreshCw, Search, ShieldCheck,
  Unplug, X,
} from 'lucide-react';
import { PageHeading } from '@/design-system';
import { api } from '@/lib/api';
import type { MimiWorkspaceEntry, MimiWorkspaceFile, MimiWorkspaceState, MimiWorkspaceSearchReport } from '@/types/idios';
import './MimiWorkbenchPage.css';

function parentPath(value: string): string {
  const parts = value.split('/').filter(Boolean);
  parts.pop();
  return parts.join('/');
}

function formatBytes(value: number): string {
  if (value < 1024) return value + ' B';
  if (value < 1024 * 1024) return (value / 1024).toFixed(1) + ' KB';
  return (value / (1024 * 1024)).toFixed(1) + ' MB';
}

export function MimiWorkbenchPage() {
  const [workspace, setWorkspace] = useState<MimiWorkspaceState | null>(null);
  const [rootDraft, setRootDraft] = useState('');
  const [nameDraft, setNameDraft] = useState('');
  const [confirmRead, setConfirmRead] = useState(false);
  const [entries, setEntries] = useState<MimiWorkspaceEntry[]>([]);
  const [currentPath, setCurrentPath] = useState('');
  const [selectedFile, setSelectedFile] = useState<MimiWorkspaceFile | null>(null);
  const [filter, setFilter] = useState('');
  const [searchResults, setSearchResults] = useState<MimiWorkspaceSearchReport | null>(null);
  const [loadingWorkspace, setLoadingWorkspace] = useState(true);
  const [loadingTree, setLoadingTree] = useState(false);
  const [searching, setSearching] = useState(false);
  const [loadingFile, setLoadingFile] = useState(false);
  const [savingWorkspace, setSavingWorkspace] = useState(false);
  const [revokingWorkspace, setRevokingWorkspace] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');

  const loadTree = useCallback(async (path = '') => {
    setLoadingTree(true);
    setError('');
    try {
      const result = await api.mimiWorkspaceTree(path);
      setEntries(result.entries);
      setCurrentPath(result.path || '');
      setSelectedFile(null);
      setFilter('');
      setSearchResults(null);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not read the selected workspace.');
    } finally {
      setLoadingTree(false);
    }
  }, []);

  const loadWorkspace = useCallback(async () => {
    setLoadingWorkspace(true);
    setError('');
    try {
      const result = await api.mimiWorkspace();
      setWorkspace(result);
      setRootDraft(result.root ?? '');
      setNameDraft(result.name ?? '');
      if (result.configured && result.read_enabled) await loadTree('');
      else {
        setEntries([]);
        setSelectedFile(null);
        setCurrentPath('');
      }
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not load Mimi workspace settings.');
    } finally {
      setLoadingWorkspace(false);
    }
  }, [loadTree]);

  useEffect(() => { void loadWorkspace(); }, [loadWorkspace]);

  const visibleEntries = useMemo(() => {
    const query = filter.trim().toLocaleLowerCase();
    if (!query) return entries;
    return entries.filter((entry) => entry.name.toLocaleLowerCase().includes(query));
  }, [entries, filter]);

  async function searchWorkspace() {
    const query = filter.trim();
    if (query.length < 2 || searching) return;
    setSearching(true);
    setError('');
    try {
      const report = await api.mimiWorkspaceSearch(query);
      setSearchResults(report);
      setSelectedFile(null);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not search the selected workspace.');
    } finally {
      setSearching(false);
    }
  }

  async function connectWorkspace(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!rootDraft.trim() || !confirmRead || savingWorkspace) return;
    setSavingWorkspace(true);
    setError('');
    setNotice('');
    try {
      const next = await api.configureMimiWorkspace({
        path: rootDraft.trim(),
        name: nameDraft.trim(),
        confirm_read: true,
      });
      setWorkspace(next);
      setRootDraft(next.root ?? '');
      setNameDraft(next.name ?? '');
      setConfirmRead(false);
      setNotice('Workspace connected. Mimi has read-only access to this folder.');
      await loadTree('');
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not connect this folder.');
    } finally {
      setSavingWorkspace(false);
    }
  }

  async function revokeWorkspace() {
    if (revokingWorkspace || !workspace?.configured) return;
    setRevokingWorkspace(true);
    setError('');
    setNotice('');
    try {
      await api.revokeMimiWorkspace();
      setWorkspace({ configured: false, read_enabled: false });
      setRootDraft('');
      setNameDraft('');
      setEntries([]);
      setCurrentPath('');
      setSelectedFile(null);
      setNotice('Workspace access revoked. Future file requests are now blocked.');
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not revoke workspace access.');
    } finally {
      setRevokingWorkspace(false);
    }
  }

  async function openFilePath(path: string) {
    setLoadingFile(true);
    setSelectedFile(null);
    setError('');
    try {
      const file = await api.mimiWorkspaceFile(path);
      setSelectedFile(file);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not preview this file.');
    } finally {
      setLoadingFile(false);
    }
  }

  async function openFile(entry: MimiWorkspaceEntry) {
    if (!entry.previewable || entry.symlink || entry.directory) return;
    await openFilePath(entry.path);
  }

  function askMimiAboutFile() {
    if (!selectedFile) return;
    const maxContext = 28000;
    const content = selectedFile.content.length > maxContext
      ? selectedFile.content.slice(0, maxContext) + '\n…[preview truncated before attaching to Mimi]'
      : selectedFile.content;
    window.dispatchEvent(new CustomEvent('idios:mimi-attach-file', {
      detail: {
        id: 'mimi-workspace:' + selectedFile.path,
        label: selectedFile.path,
        content,
      },
    }));
  }

  const configured = Boolean(workspace?.configured && workspace.read_enabled);

  return <div className="mimi-workbench page-stack">
    <PageHeading
      eyebrow="PERSONAL AGENT WORKSPACE"
      title="Mimi"
      description="A persistent workspace for projects, learning, notes, and everyday work. This first layer connects a folder and lets Mimi inspect explicitly attached files."
    />
    {error && <div className="mimi-workbench__notice is-error" role="alert">{error}</div>}
    {notice && <div className="mimi-workbench__notice" role="status">{notice}</div>}

    <div className="mimi-workbench__layout">
      <aside className="mimi-workbench__sidebar">
        <section className="mimi-workbench__panel mimi-workbench__connection">
          <div className="mimi-workbench__panel-heading">
            <div><span className="mimi-workbench__eyebrow">YOUR SPACE</span><h2>Workspace</h2></div>
            <span className="mimi-workbench__face" aria-hidden="true">☺</span>
          </div>
          {loadingWorkspace ? <div className="mimi-workbench__muted">Loading workspace…</div> : configured ? <>
            <div className="mimi-workbench__root">
              <span className="mimi-workbench__root-icon"><FolderOpen size={19} /></span>
              <div><strong>{workspace?.name || 'Workspace'}</strong><small title={workspace?.root}>{workspace?.root}</small></div>
            </div>
            <div className="mimi-workbench__permission"><ShieldCheck size={14} /><span>Read-only access enabled</span></div>
            <button type="button" className="mimi-workbench__quiet-button" onClick={() => void loadTree(currentPath)} disabled={loadingTree}><RefreshCw size={14} /> Refresh files</button>
            <button type="button" className="mimi-workbench__danger-button" onClick={() => void revokeWorkspace()} disabled={revokingWorkspace}><Unplug size={14} /> {revokingWorkspace ? 'Revoking…' : 'Revoke folder access'}</button>
          </> : <form className="mimi-workbench__connect-form" onSubmit={connectWorkspace}>
            <p>Connect a folder that Mimi can read. The grant is saved locally and can be revoked at any time.</p>
            <p>In IDIOS Desktop, use the system tray menu → “Choose Mimi workspace folder…” for the native folder picker. In a regular browser, enter the absolute folder path below.</p>
            <label>Folder path
              <input value={rootDraft} onChange={(event) => setRootDraft(event.target.value)} placeholder="D:/my-path" autoComplete="off" spellCheck={false} required />
            </label>
            <label>Workspace name
              <input value={nameDraft} onChange={(event) => setNameDraft(event.target.value)} placeholder="My workspace" maxLength={80} />
            </label>
            <label className="mimi-workbench__consent">
              <input type="checkbox" checked={confirmRead} onChange={(event) => setConfirmRead(event.target.checked)} />
              <span>I authorize IDIOS to read supported text files inside this exact folder.</span>
            </label>
            <button type="submit" className="mimi-workbench__primary-button" disabled={!rootDraft.trim() || !confirmRead || savingWorkspace}>
              {savingWorkspace ? 'Connecting…' : 'Connect workspace'}
            </button>
            <small>Only an explicit confirmation creates the grant. Paths are canonicalized and access is confined to this folder.</small>
          </form>}
        </section>

        <section className="mimi-workbench__panel mimi-workbench__security">
          <span className="mimi-workbench__eyebrow">PERMISSIONS</span>
          <div className="mimi-workbench__security-row"><ShieldCheck size={15} /><div><strong>Read files</strong><small>{configured ? 'Allowed for the selected folder' : 'Not granted'}</small></div><span className={configured ? 'is-on' : ''}>{configured ? 'On' : 'Off'}</span></div>
          <div className="mimi-workbench__security-row"><LockKeyhole size={15} /><div><strong>Edit files</strong><small>Approval workflow not connected yet</small></div><span>Off</span></div>
          <div className="mimi-workbench__security-row"><LockKeyhole size={15} /><div><strong>Run commands</strong><small>Agent execution is not enabled yet</small></div><span>Off</span></div>
          <p>Nothing can write to your files or run commands from this workbench milestone.</p>
        </section>
      </aside>

      <section className="mimi-workbench__panel mimi-workbench__files">
        <div className="mimi-workbench__files-heading">
          <div><span className="mimi-workbench__eyebrow">EXPLORER</span><h2>Files</h2></div>
          {configured && <button type="button" className="mimi-workbench__icon-button" onClick={() => void loadTree(currentPath)} disabled={loadingTree} aria-label="Refresh directory"><RefreshCw size={15} /></button>}
        </div>
        {configured ? <>
          <div className="mimi-workbench__breadcrumbs">
            <button type="button" onClick={() => void loadTree('')} aria-label="Workspace root"><HardDrive size={14} /></button>
            {currentPath ? <><ChevronRight size={13} /><span>{currentPath}</span></> : <strong>Root</strong>}
          </div>
          <div className="mimi-workbench__file-tools">
            <label><Search size={14} /><input value={filter} onChange={(event) => { setFilter(event.target.value); setSearchResults(null); }} onKeyDown={(event) => { if (event.key === 'Enter') void searchWorkspace(); }} placeholder="Filter names or search all files…" aria-label="Filter current folder or search workspace" /></label>
            <button type="button" onClick={() => void searchWorkspace()} disabled={filter.trim().length < 2 || searching}>{searching ? 'Searching…' : 'Search all'}</button>
            {currentPath && !searchResults && <button type="button" onClick={() => void loadTree(parentPath(currentPath))}><ArrowUp size={14} /> Up</button>}
            {searchResults && <button type="button" onClick={() => setSearchResults(null)}><X size={14} /> Files</button>}
          </div>
          <div className="mimi-workbench__entry-list" aria-busy={loadingTree || searching}>
            {loadingTree ? <div className="mimi-workbench__empty">Reading folder…</div> : searching ? <div className="mimi-workbench__empty">Searching authorized text files…</div> : searchResults ? searchResults.results.length ? searchResults.results.map((result) => <button
              type="button"
              key={result.path + ':' + result.line}
              className={'mimi-workbench__entry mimi-workbench__search-result' + (selectedFile?.path === result.path ? ' is-selected' : '')}
              onClick={() => void openFilePath(result.path)}
              title={'Open ' + result.path + ' at line ' + result.line}
            >
              <span className="mimi-workbench__entry-icon"><FileCode2 size={16} /></span>
              <span className="mimi-workbench__search-result-copy"><strong>{result.path}</strong><small>Line {result.line} · {result.snippet}</small></span>
            </button>) : <div className="mimi-workbench__empty">No matches found in the selected workspace.</div> : visibleEntries.length ? visibleEntries.map((entry) => <button
              type="button"
              key={entry.path}
              className={'mimi-workbench__entry' + (selectedFile?.path === entry.path ? ' is-selected' : '') + (entry.symlink ? ' is-disabled' : '')}
              onClick={() => entry.directory ? void loadTree(entry.path) : void openFile(entry)}
              disabled={entry.symlink || (!entry.directory && !entry.previewable)}
              title={entry.symlink ? 'Symbolic links are not traversed in this view' : entry.directory ? 'Open folder' : entry.previewable ? 'Preview text file' : 'This file type is not previewable'}
            >
              <span className="mimi-workbench__entry-icon">{entry.directory ? <Folder size={16} /> : entry.previewable ? <FileCode2 size={16} /> : <FileText size={16} />}</span>
              <span className="mimi-workbench__entry-name">{entry.name}</span>
              {entry.directory ? <ChevronRight size={14} /> : <small>{entry.symlink ? 'link' : formatBytes(entry.size)}</small>}
            </button>) : <div className="mimi-workbench__empty">{filter ? 'No matching names in this folder.' : 'This folder is empty.'}</div>}
          </div>
          <div className="mimi-workbench__tree-footer">{searchResults ? <>{searchResults.results.length} matches in {searchResults.files_scanned} files <span>{searchResults.truncated ? 'Results capped; refine your query' : 'Bounded text search'}</span></> : <>{entries.length} visible entries <span>Hidden and sensitive paths are excluded</span></>}</div>
        </> : <div className="mimi-workbench__empty mimi-workbench__empty--large"><FolderOpen size={26} /><strong>No workspace connected</strong><p>Connect a local folder to browse its project files here.</p></div>}
      </section>

      <section className="mimi-workbench__panel mimi-workbench__preview">
        <div className="mimi-workbench__preview-heading"><div><span className="mimi-workbench__eyebrow">INSPECTOR</span><h2>{selectedFile ? selectedFile.path.split('/').pop() : 'File preview'}</h2></div>{selectedFile && <button type="button" className="mimi-workbench__icon-button" onClick={() => setSelectedFile(null)} aria-label="Close preview"><X size={15} /></button>}</div>
        {loadingFile ? <div className="mimi-workbench__empty">Opening file…</div> : selectedFile ? <>
          <div className="mimi-workbench__file-meta"><span>{selectedFile.path}</span><small>{formatBytes(selectedFile.size)} · {new Date(selectedFile.modified_at).toLocaleString()}</small></div>
          <pre className="mimi-workbench__code"><code>{selectedFile.content}</code></pre>
          <button type="button" className="mimi-workbench__primary-button" onClick={askMimiAboutFile}><BookOpen size={15} /> Ask Mimi about this file</button>
          <small className="mimi-workbench__preview-note">The file is attached only after you press this button. Mimi receives it as untrusted reference content.</small>
        </> : <div className="mimi-workbench__empty mimi-workbench__empty--large"><FileText size={26} /><strong>Nothing selected</strong><p>Select a supported text file to preview it and share it with Mimi.</p></div>}
      </section>
    </div>
  </div>;
}
