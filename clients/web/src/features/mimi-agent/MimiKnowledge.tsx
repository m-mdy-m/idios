import { useState } from 'react';
import { api, type MimiNote } from '@/lib/api';
import styles from './MimiAgent.module.css';

/** Everything Mimi has learned. Notes are shown as plain text and can be deleted. */
export function MimiKnowledge({ busy }: { busy: boolean }) {
  const [notes, setNotes] = useState<MimiNote[] | null>(null);
  const [error, setError] = useState('');

  async function load(action?: () => Promise<unknown>) {
    setError('');
    try {
      await action?.();
      setNotes(await api.mimiNotes());
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not load the notes.');
    }
  }

  return <details onToggle={(event) => { if (event.currentTarget.open) void load(); }}>
    <summary>What Mimi has learned</summary>
    {error && <p className={styles.failed} role="alert">{error}</p>}
    {notes?.length === 0 && <p>Nothing yet. Connect a folder and ask Mimi to learn it.</p>}
    <ul className={styles.notes}>
      {notes?.map((note) => <li key={note.id}>
        <details>
          <summary>
            <code title={note.directory}>{note.directory}</code>
            <small>{note.learned.slice(0, 10)} · {note.status === 'stale' ? `${note.changed} sources changed` : note.status === 'missing' ? 'folder missing' : 'current'}</small>
          </summary>
          <pre dir="auto" className={styles.output}>{note.body}</pre>
          <button type="button" disabled={busy} onClick={() => {
            if (window.confirm(`Delete what Mimi learned about ${note.directory}?`)) void load(() => api.forgetMimiNote(note.id));
          }}>Delete note</button>
        </details>
      </li>)}
    </ul>
  </details>;
}
