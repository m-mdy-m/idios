import type { MimiTranscriptTurn } from '@/lib/api';
import styles from './MimiAgent.module.css';

/** The saved turns of a resumed session. Text is shown as is, never as markup. */
export function MimiTranscript({ turns }: { turns: MimiTranscriptTurn[] }) {
  if (!turns.length) return null;
  return <details className={styles.transcript}>
    <summary>Saved conversation · {turns.length} {turns.length === 1 ? 'turn' : 'turns'}</summary>
    <ol>
      {turns.map((turn) => <li key={turn.turn}>
        <p dir="auto" className={styles.question}>{turn.question}</p>
        {turn.tools && <small>{turn.tools.join(' · ')}</small>}
        {turn.answer && <p dir="auto">{turn.answer}</p>}
        {turn.error && <p className={styles.failed}>Stopped: {turn.error}</p>}
      </li>)}
    </ol>
  </details>;
}
