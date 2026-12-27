import { useState } from 'react';
import { api, type MimiChange } from '@/lib/api';
import styles from './MimiAgent.module.css';

/** Files Mimi changed in this folder, each of which can be restored. */
export function MimiChanges({ busy }: { busy: boolean }) {
  const [changes, setChanges] = useState<MimiChange[] | null>(null);
  const [error, setError] = useState('');
  const [working, setWorking] = useState(false);

  async function load(action?: () => Promise<unknown>) {
    setWorking(true);
    setError('');
    try {
      await action?.();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not undo this change.');
    }
    try {
      setChanges(await api.mimiChanges());
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not list changes.');
    } finally {
      setWorking(false);
    }
  }

  return <details onToggle={(event) => { if (event.currentTarget.open) void load(); }}>
    <summary>Changes Mimi made</summary>
    {error && <p className={styles.failed} role="alert">{error}</p>}
    {changes?.length === 0 && <p>No files changed in this folder.</p>}
    <ul className={styles.changes}>
      {changes?.map((change) => <li key={change.id}>
        <code title={change.path}>{change.path}</code>
        <span>{change.status === 'applied' ? (change.existed ? 'changed' : 'created') : change.status}</span>
        {(change.status === 'applied' || change.status === 'pending') && <button type="button" disabled={busy || working} onClick={() => {
          if (window.confirm(change.existed ? `Restore ${change.path} to how it was before this change?` : `Delete ${change.path}, which Mimi created?`)) {
            void load(() => api.undoMimiChange(change.id));
          }
        }}>Undo</button>}
      </li>)}
    </ul>
  </details>;
}
