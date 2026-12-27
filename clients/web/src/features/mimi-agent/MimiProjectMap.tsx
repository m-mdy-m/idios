import { useState } from 'react';
import { RefreshCw } from 'lucide-react';
import { api, type MimiProject } from '@/lib/api';
import styles from './MimiProjectMap.module.css';

const STATE_LABEL = { current: 'Current', stale: 'Stale', unknown: 'Not mapped' } as const;

function changeSummary(changes: MimiProject['changes']): string {
  return (['added', 'modified', 'removed', 'renamed'] as const)
    .flatMap((kind) => (changes[kind]?.length ? [`${changes[kind]!.length} ${kind}`] : []))
    .join(', ');
}

/** The connected folder's project map: freshness, coverage and facts with their sources. */
export function MimiProjectMap({ busy }: { busy: boolean }) {
  const [project, setProject] = useState<MimiProject | null>(null);
  const [dimension, setDimension] = useState('');
  const [working, setWorking] = useState(false);
  const [error, setError] = useState('');

  async function load(action: () => Promise<MimiProject>) {
    setWorking(true);
    setError('');
    try {
      setProject(await action());
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not load the project map.');
    } finally {
      setWorking(false);
    }
  }

  const dimensions = [...new Set(project?.facts.map((fact) => fact.dimension))];
  const selected = dimensions.includes(dimension) ? dimension : dimensions[0];
  const mapped = project && project.state !== 'unknown';

  return <details className={styles.map} onToggle={(event) => { if (event.currentTarget.open && !working) void load(api.mimiProject); }}>
    <summary>
      Project map
      {project && <span className={styles.badge} data-state={project.state}>{STATE_LABEL[project.state]}</span>}
    </summary>
    {error && <p className={styles.error} role="alert">{error}</p>}
    {working && <p role="status">Reading the folder…</p>}
    {project && <div className={styles.actions}>
      <button type="button" disabled={busy || working} onClick={() => void load(() => api.refreshMimiProject(false))}><RefreshCw size={11} /> {mapped ? 'Refresh' : 'Map this folder'}</button>
      {mapped && <button type="button" disabled={busy || working} onClick={() => void load(() => api.refreshMimiProject(true))} title="Analyze every file again">Rebuild</button>}
    </div>}
    {project && !mapped && <p>No model is used: languages, commands, modules and open tasks are read from the files.</p>}
    {mapped && <>
      <p>
        {project.coverage.indexed} files indexed · {project.coverage.unsupported} unsupported · {project.coverage.excluded} excluded
        {project.state === 'stale' && ` · ${changeSummary(project.changes)} · ${project.stale_facts} facts out of date`}
      </p>
      {project.coverage.limits?.map((limit) => <p key={limit} className={styles.error}>Incomplete: {limit}</p>)}
      <div className={styles.tabs} role="group" aria-label="Knowledge dimension">
        {dimensions.map((name) => <button key={name} type="button" aria-pressed={name === selected} onClick={() => setDimension(name)}>{name}</button>)}
      </div>
      <ul className={styles.facts}>
        {project.facts.filter((fact) => fact.dimension === selected).map((fact, index) => <li key={index}>
          <span className={styles.kind} data-kind={fact.kind}>{fact.kind}</span>
          <span dir="auto">{fact.text}</span>
          {fact.sources && <details>
            <summary>{fact.sources.length === 1 ? fact.sources[0]!.path : `${fact.sources.length} sources`} · {fact.method}</summary>
            {fact.sources.map((source) => <code key={source.path} title={`sha256 ${source.sha256}`}>{source.path}</code>)}
          </details>}
        </li>)}
      </ul>
      {project.important.length > 0 && <details>
        <summary>Files to read first</summary>
        <ul className={styles.plain}>{project.important.map((item) => <li key={item.path}><code>{item.path}</code><small>{item.reasons.join(', ')}</small></li>)}</ul>
      </details>}
      {project.coverage.skipped && <details>
        <summary>Not learned</summary>
        <ul className={styles.plain}>{project.coverage.skipped.map((item) => <li key={item.path}><code>{item.path}</code><small>{item.reason}</small></li>)}</ul>
      </details>}
    </>}
  </details>;
}
