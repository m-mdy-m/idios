import { useEffect, useMemo } from 'react';
import { Activity, ArrowRight, BookOpen, Blocks, CheckCircle2, CircleDot, FolderKanban, Settings2, Bot, LibraryBig } from 'lucide-react';
import { Link } from 'react-router';
import { Badge, Button, ErrorNotice, Inline, LoadingState, PageHeading, Tile } from '@/design-system';
import { useWorkspaceStore } from '@/store/workspace-store';
import { formatRelative } from '@/lib/format-relative';
import { activityIconFor, activitySummary, friendlyAction } from '@/features/activity';
import type { ActivityEvent } from '@/types/idios';
import './DashboardPage.css';

export function DashboardPage() {
  const { dashboard, health, state, error, load } = useWorkspaceStore();
  const recentActivity = useMemo(() => [...(dashboard?.activity ?? [])]
    .sort((a, b) => safeTime(b.created_at) - safeTime(a.created_at))
    .slice(0, 6), [dashboard?.activity]);

  useEffect(() => {
    void load();
  }, [load]);

  if (!dashboard && state === 'loading') return <LoadingState label="Starting local workspace…" />;
  if (!dashboard && state === 'error') return <div className="page-stack"><ErrorNotice message={error || 'The local server is not responding.'} onRetry={() => void load()} /><Tile className="dashboard-server-help"><strong>Start the local engine</strong><p>Run <code>idios web</code> from a terminal, then refresh this page.</p></Tile></div>;
  if (!dashboard) return null;

  const metrics = [
    { label: 'Repositories', value: dashboard.metrics.repositories, detail: 'Connected sources', to: '/repositories', icon: Blocks },
    { label: 'Open issues', value: dashboard.metrics.open_issues, detail: `${dashboard.metrics.in_progress_issues} in progress`, to: '/issues', icon: CircleDot },
    { label: 'Projects', value: dashboard.metrics.projects, detail: 'Active workspaces', to: '/projects', icon: FolderKanban },
    { label: 'Notes', value: dashboard.metrics.notes, detail: 'Saved knowledge', to: '/notes', icon: BookOpen },
  ];
  return <div className="page-stack dashboard-simple">
    <PageHeading
      eyebrow="WORKSPACE"
      title="Overview"
      description="Your workspace at a glance."
      actions={<Inline gap={8}><Badge tone={health ? 'green' : 'amber'}><span className={`dashboard-status-dot ${health ? 'is-online' : ''}`} />{health ? 'Engine ready' : 'Engine offline'}</Badge><Button variant="secondary" onClick={() => void load()}>Refresh</Button></Inline>}
    />

    {error && <div className="notice notice--warning" role="status">Showing the latest local data: {error}</div>}

    <section className="dashboard-metrics" aria-label="Workspace summary">
      {metrics.map(({ label, value, detail, to, icon: Icon }) => <Link to={to} key={label} className="dashboard-metric">
        <span className="dashboard-metric__label">{label}</span>
        <strong className="dashboard-metric__value">{value.toLocaleString()}</strong>
        <span className="dashboard-metric__detail">{detail}</span>
        <ArrowRight className="dashboard-metric__arrow" size={14} />
      </Link>)}
    </section>

    <div className="dashboard-content-grid">
      <section className="dashboard-activity">
        <div className="dashboard-section-heading"><div><h2>Recent activity</h2><p>Latest changes in this workspace.</p></div><Link to="/activity" className="dashboard-text-link">View all <ArrowRight size={13} /></Link></div>
        <Tile className="dashboard-activity-list">
          {recentActivity.length ? recentActivity.map((item: ActivityEvent) => {
            const Icon = activityIconFor(item.entity_type);
            return <Link className="dashboard-activity-row" to="/activity" key={item.id}>
              <span className="dashboard-activity-row__icon"><Icon size={15} /></span>
              <span className="dashboard-activity-row__copy"><strong>{friendlyAction(item.action)}</strong><small>{activitySummary(item)}</small></span>
              <time dateTime={item.created_at}>{formatRelative(item.created_at)}</time>
            </Link>;
          }) : <div className="dashboard-activity-empty"><Activity size={17} /><span>No activity yet. Updates will appear here.</span></div>}
        </Tile>
      </section>

      <section className="dashboard-shortcuts">
        <div className="dashboard-section-heading"><div><h2>Quick access</h2><p>Places you use most.</p></div></div>
        <Tile className="dashboard-shortcut-list">
          <Link to="/agents" className="dashboard-shortcut"><span><Bot size={16}/></span><strong>Agents</strong><ArrowRight size={13}/></Link>
          <Link to="/repositories" className="dashboard-shortcut"><span><Blocks size={16}/></span><strong>Repositories</strong><ArrowRight size={13}/></Link>
          <Link to="/shelf" className="dashboard-shortcut"><span><LibraryBig size={16}/></span><strong>Shelf</strong><ArrowRight size={13}/></Link>
          <Link to="/notes" className="dashboard-shortcut"><span><BookOpen size={16}/></span><strong>Notes</strong><ArrowRight size={13}/></Link>
        </Tile>
      </section>
    </div>

    <footer className="dashboard-footer"><span><CheckCircle2 size={13} /> Local-first workspace</span><Link to="/settings">Preferences <Settings2 size={13} /></Link></footer>
  </div>;
}

function safeTime(value: string): number {
  const parsed = Date.parse(value);
  return Number.isFinite(parsed) ? parsed : 0;
}
