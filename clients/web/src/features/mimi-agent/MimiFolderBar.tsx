import { useState, type FormEvent } from 'react';
import { BookOpen, RefreshCw, Trash2, Unplug } from 'lucide-react';
import { MimiChanges } from './MimiChanges';
import { MimiKnowledge } from './MimiKnowledge';
import { MimiProjectMap } from './MimiProjectMap';
import type { MimiFolder } from './useMimiFolder';
import styles from './MimiAgent.module.css';

export function MimiFolderBar({ folder, busy, onLearn }: { folder: MimiFolder; busy: boolean; onLearn: () => void }) {
  const [path, setPath] = useState('');
  const [confirmed, setConfirmed] = useState(false);

  function connect(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!path.trim() || !confirmed) return;
    setConfirmed(false);
    void folder.connect(path.trim());
  }

  return <section className={styles.bar} aria-label="Folder access">
    {folder.error && <p className={styles.error} role="alert">{folder.error}</p>}
    {folder.root ? <>
      <div className={styles.row}>
        <code title={folder.root}>{folder.root}</code>
        <button type="button" onClick={() => void folder.refresh()} disabled={folder.loading || busy} aria-label="Reload folder access" title="Reload"><RefreshCw size={12} /></button>
        <button type="button" onClick={() => void folder.revoke()} disabled={folder.loading} title="Revoke folder access"><Unplug size={12} /> Revoke</button>
      </div>
      <div className={styles.row}>
        <select aria-label="Session" value={folder.sessionID} disabled={folder.loading} onChange={(event) => folder.setSessionID(event.target.value)}>
          <option value="">New session</option>
          {folder.sessions.map((session) => <option key={session.id} value={session.id}>{session.title}</option>)}
        </select>
        <button type="button" disabled={busy || folder.loading || !folder.sessionID} title="Delete this session and its log" onClick={() => {
          if (window.confirm('Delete this session and its saved log?')) void folder.deleteSession(folder.sessionID);
        }}><Trash2 size={12} /> Delete</button>
      </div>
      <button type="button" disabled={busy || folder.loading} onClick={onLearn} title="Read this folder and save notes about it"><BookOpen size={12} /> Learn this folder</button>
      <MimiProjectMap key={folder.root} busy={busy} />
      <details className={styles.options}>
        <summary>Options, changes and notes{folder.allowActions && !folder.allowCloud ? ' · commands enabled' : ''}{folder.allowCloud ? ' · cloud allowed' : ''}</summary>
        <p>Ask in the chat too, for example “learn ~/code/talken”. Mimi asks before reading another folder.</p>
        <label className={styles.check}>
          <input type="checkbox" checked={folder.allowActions && !folder.allowCloud} disabled={busy || folder.allowCloud} onChange={(event) => folder.setAllowActions(event.target.checked)} />
          <span>Let Mimi run commands. File changes are available with local models and always require your approval. Commands run without a sandbox.</span>
        </label>
        <MimiChanges busy={busy} />
        <MimiKnowledge busy={busy} />
        <p>Mimi can propose file changes with local models, but nothing is written until you approve the exact diff. {folder.allowActions && !folder.allowCloud ? 'Command execution is enabled and each command needs approval.' : 'Command execution is disabled.'} Sessions keep what it read in the local database. Your enabled skills apply here; attachments and memory notes do not.</p>
        <label className={styles.check}>
          <input type="checkbox" checked={folder.allowCloud} disabled={busy} onChange={(event) => folder.setAllowCloud(event.target.checked)} />
          <span>Allow a cloud model for the next question. File contents and saved notes will leave this computer. AI Runtime must be Cloud-first.</span>
        </label>
      </details>
    </> : folder.loading ? <p>Checking folder access…</p> : <form className={styles.connect} onSubmit={connect}>
      <label>Folder path
        <input value={path} onChange={(event) => { setPath(event.target.value); setConfirmed(false); }} placeholder="/home/me/code/project" autoComplete="off" spellCheck={false} />
      </label>
      <label className={styles.check}>
        <input type="checkbox" checked={confirmed} onChange={(event) => setConfirmed(event.target.checked)} />
        <span>I allow IDIOS to read text files in this folder.</span>
      </label>
      <button type="submit" disabled={!path.trim() || !confirmed}>Connect folder</button>
    </form>}
    {!folder.root && !folder.loading && <MimiKnowledge busy={busy} />}
  </section>;
}
