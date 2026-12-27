import type { MimiAgentEvent } from '@/lib/api';
import styles from './MimiAgent.module.css';

export type MimiToolStep = Extract<MimiAgentEvent, { type: 'tool' }>;

export function MimiToolActivity({ steps, running }: { steps: MimiToolStep[]; running: boolean }) {
  return <details className={styles.activity} open={running}>
    <summary>{steps.length} tool {steps.length === 1 ? 'call' : 'calls'}</summary>
    <ol>
      {steps.map((step, index) => <li key={index} className={step.failed ? styles.failed : undefined}>
        {step.tool} <code>{step.target}</code>{step.declined ? ' — declined' : step.failed ? ' — failed' : ''}
        {step.text && <pre className={styles.output} dir="ltr">{step.text}</pre>}
      </li>)}
    </ol>
  </details>;
}
