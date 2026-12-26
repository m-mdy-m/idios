import { useState, type FormEvent } from 'react';
import { RefreshCw, Unplug } from 'lucide-react';
import type { MimiFolder } from './useMimiFolder';
import styles from './MimiAgent.module.css';

export function MimiFolderBar({ folder, busy }: { folder: MimiFolder; busy: boolean }) {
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
      <p>Mimi can read this folder and cannot change it. Attachments, memory notes and skills are not used here.</p>
      <label className={styles.check}>
        <input type="checkbox" checked={folder.allowCloud} disabled={busy} onChange={(event) => folder.setAllowCloud(event.target.checked)} />
        <span>Allow a cloud model for the next question. File contents and saved notes will leave this computer. AI Runtime must be Cloud-first.</span>
      </label>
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
  </section>;
}
