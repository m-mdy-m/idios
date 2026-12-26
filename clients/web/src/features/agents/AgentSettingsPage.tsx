import { useEffect, useState, type FormEvent } from 'react';
import { ArrowLeft, Bot, Save, Trash2 } from 'lucide-react';
import { Link, useNavigate, useParams } from 'react-router';
import { api, type AIAgent, type AIStatus } from '@/lib/api';
import { READING_SKILLS } from '@/features/reading-skills';
import { Badge, Button, Card, EmptyState, Field, LoadingState, PageHeading } from '@/design-system';
import './AgentSettingsPage.css';
function skillPrompt(ids: string[]): string {
  return READING_SKILLS.filter((skill) => ids.includes(skill.id)).map((skill) => '## ' + skill.name + ' (' + skill.id + ')\\n' + skill.content).join('\\n\\n');
}
export function AgentSettingsPage() {
  const { agentID = '' } = useParams();
  const navigate = useNavigate();
  const [agents, setAgents] = useState<AIAgent[]>([]);
  const [status, setStatus] = useState<AIStatus | null>(null);
  const [draft, setDraft] = useState<AIAgent | null>(null);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  useEffect(() => {
    let active = true;
    Promise.all([api.aiAgents(), api.aiStatus()]).then(([nextAgents, nextStatus]) => {
      if (!active) return;
      setAgents(Array.isArray(nextAgents) ? nextAgents : []);
      setStatus(nextStatus);
    }).catch((cause: unknown) => setError(cause instanceof Error ? cause.message : 'Could not load agent settings.')).finally(() => { if (active) setLoading(false); });
    return () => { active = false; };
  }, []);
  useEffect(() => {
    const selected = agents.find((agent) => agent.id === agentID);
    setDraft(selected ? { ...selected, skill_ids: [...(selected.skill_ids ?? [])] } : null);
  }, [agents, agentID]);
  function update(patch: Partial<AIAgent>) { setDraft((current) => current ? { ...current, ...patch } : current); }
  async function save(event: FormEvent) {
    event.preventDefault();
    if (!draft) return;
    setSaving(true); setError(''); setNotice('');
    try {
      const next = { ...draft, name: draft.name.trim(), role: draft.role.trim(), instructions: draft.instructions.trim(), preferred_model: draft.preferred_model?.trim() || '', skill_ids: [...new Set(draft.skill_ids ?? [])], skill_instructions: skillPrompt(draft.skill_ids ?? []) };
      if (!next.name || !next.role || !next.instructions) { setError('Name, role, and instructions are required.'); return; }
      const saved = await api.saveAIAgent(next);
      setAgents((current) => current.map((agent) => agent.id === saved.id ? saved : agent));
      setDraft({ ...saved, skill_ids: [...(saved.skill_ids ?? [])] });
      setNotice('Agent settings saved.');
    } catch (cause) { setError(cause instanceof Error ? cause.message : 'Could not save agent settings.'); }
    finally { setSaving(false); }
  }
  async function removeAgent() {
    if (!draft?.id.startsWith('custom-') || !window.confirm('Delete this custom agent and its saved conversations and memories?')) return;
    setSaving(true); setError('');
    try { await api.deleteAIAgent(draft.id); navigate('/agents'); }
    catch (cause) { setError(cause instanceof Error ? cause.message : 'Could not delete this agent.'); }
    finally { setSaving(false); }
  }
  if (loading) return <LoadingState label="Loading agent settings…" />;
  if (!draft) return <div className="agent-settings-page page-stack"><PageHeading eyebrow="AGENT WORKSPACE" title="Agent not found" description="This agent may have been removed or is no longer available." actions={<Link className="agent-settings-back" to="/agents"><ArrowLeft size={14} /> Back to agents</Link>} /><EmptyState title="No agent selected" body="Return to Agents and choose an available profile." /></div>;
  const models = status?.models ?? [];
  const selectedSkills = draft.skill_ids ?? [];
  return <div className="agent-settings-page page-stack">
    <PageHeading eyebrow="AGENT CONFIGURATION" title={draft.name || 'Agent settings'} description="Define this agent's identity, model route, behavior, and skills." actions={<Link className="agent-settings-back" to="/agents"><ArrowLeft size={14} /> Back to conversation</Link>} />
    {error && <div className="notice notice--error" role="alert">{error}</div>}{notice && <div className="notice" role="status">{notice}</div>}
    <form className="agent-settings-form" onSubmit={(event) => void save(event)}>
      <Card className="agent-settings-card">
        <div className="agent-settings-card__heading"><span className="agent-settings-icon"><Bot size={19} /></span><div><h2>Identity</h2><p>Give the agent a clear name and a focused responsibility.</p></div><Badge tone={draft.enabled ? 'green' : 'neutral'}>{draft.enabled ? 'Enabled' : 'Disabled'}</Badge></div>
        <div className="agent-settings-grid">
          <Field label="Agent name"><input value={draft.name} maxLength={80} onChange={(event) => update({ name: event.target.value })} required /></Field>
          <Field label="Role"><input value={draft.role} maxLength={120} onChange={(event) => update({ role: event.target.value })} required /></Field>
          <Field label="Description"><input value={draft.description ?? ''} maxLength={240} onChange={(event) => update({ description: event.target.value })} /></Field>
          <Field label="Preferred model" hint="Leave on Runtime default to follow global routing policy."><select value={draft.preferred_model ?? ''} onChange={(event) => update({ preferred_model: event.target.value })}><option value="">Runtime default</option>{draft.preferred_model && !models.some((m) => draft.preferred_model === m.provider_id + '/' + m.id) && <option value={draft.preferred_model}>{draft.preferred_model} · saved route</option>}{models.map((m) => <option key={m.provider_id + '/' + m.id} value={m.provider_id + '/' + m.id}>{m.provider_id} / {m.name || m.id}{m.availability === 'blocked' ? ' · blocked by policy' : ''}</option>)}</select></Field>
          <Field label="Maximum output tokens" hint="The runtime enforces its own provider and request limits."><input type="number" min={1} max={32768} value={draft.max_tokens ?? 1400} onChange={(event) => update({ max_tokens: Math.max(1, Math.min(32768, Number(event.target.value) || 1400)) })} /></Field>
          <Field label="Output format"><input value={draft.output_format ?? ''} onChange={(event) => update({ output_format: event.target.value })} placeholder="e.g. concise markdown" /></Field>
        </div>
        <label className="agent-settings-enabled"><input type="checkbox" checked={draft.enabled} onChange={(event) => update({ enabled: event.target.checked })} /><span><strong>Agent enabled</strong><small>Disabled agents remain configured but cannot start new runs.</small></span></label>
      </Card>
      <Card className="agent-settings-card"><div className="agent-settings-card__heading"><div><h2>Instructions</h2><p>Describe how this agent should approach tasks, reason, and communicate.</p></div></div><Field label="System instructions"><textarea rows={11} value={draft.instructions} maxLength={24000} onChange={(event) => update({ instructions: event.target.value })} placeholder="Define the agent's responsibilities, boundaries, and response style…" required /></Field></Card>
      <Card className="agent-settings-card"><div className="agent-settings-card__heading"><div><h2>Skills</h2><p>Attach focused reusable guidance. Keep the selection small and relevant.</p></div><Badge>{selectedSkills.length} selected</Badge></div><div className="agent-settings-skills">{READING_SKILLS.map((skill) => <label className="agent-settings-skill" key={skill.id}><input type="checkbox" checked={selectedSkills.includes(skill.id)} onChange={(event) => update({ skill_ids: event.target.checked ? [...selectedSkills, skill.id] : selectedSkills.filter((id) => id !== skill.id) })} /><span><strong>{skill.name}</strong><small>{skill.description}</small></span></label>)}</div></Card>
      <div className="agent-settings-actions"><div>{draft.tasks?.length ? <span className="agent-settings-tasks">Tasks: {draft.tasks.join(' · ')}</span> : null}</div><div><Button type="submit" loading={saving}><Save size={14} /> Save settings</Button>{draft.id.startsWith('custom-') && <Button type="button" variant="danger" disabled={saving} onClick={() => void removeAgent()}><Trash2 size={14} /> Delete agent</Button>}</div></div>
    </form>
  </div>;
}
