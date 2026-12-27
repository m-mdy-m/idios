import { useState } from 'react';
import { api } from '@/lib/api';
import type { MimiApprovalRequest } from './useMimiFolder';
import styles from './MimiAgent.module.css';

/** One action waiting for a decision. The detail is plain text, never markup. */
export function MimiApproval({ request, onDone }: { request: MimiApprovalRequest; onDone: (id: string) => void }) {
  const [sending, setSending] = useState(false);
  const [error, setError] = useState('');

  async function decide(approve: boolean) {
    setSending(true);
    try {
      await api.decideMimiApproval(request.approval_id, approve);
      onDone(request.approval_id);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not send your decision.');
      setSending(false);
    }
  }

  return <section className={styles.approval} role="alertdialog" aria-label={request.title}>
    <strong dir="auto">{request.title}</strong>
    <pre dir="ltr" tabIndex={0}>{request.detail}</pre>
    {error && <p className={styles.failed} role="alert">{error}</p>}
    <div className={styles.row}>
      <button type="button" disabled={sending} onClick={() => void decide(false)}>Decline</button>
      <button type="button" disabled={sending} onClick={() => void decide(true)}>{request.kind === 'run' ? 'Run it' : request.kind === 'learn' ? 'Read and learn' : 'Apply change'}</button>
    </div>
  </section>;
}
