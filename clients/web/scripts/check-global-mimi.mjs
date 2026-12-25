import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const root = new URL('../src/', import.meta.url);
const repositoryRoot = new URL('../../../', import.meta.url);
const [app, shell, companion, context, api, styles, provider, skills] = await Promise.all([
  readFile(new URL('app/App.tsx', root), 'utf8'),
  readFile(new URL('app/layout/AppShell.tsx', root), 'utf8'),
  readFile(new URL('app/layout/GlobalMimi.tsx', root), 'utf8'),
  readFile(new URL('app/layout/global-mimi-context.ts', root), 'utf8'),
  readFile(new URL('lib/api.ts', root), 'utf8'),
  readFile(new URL('app/layout/GlobalMimi.css', root), 'utf8'),
  readFile(new URL('internal/ai/provider.go', repositoryRoot), 'utf8'),
  readFile(new URL('app/layout/global-mimi-skills.ts', root), 'utf8'),
]);

assert.ok(app.includes("import { GlobalMimi } from '@/app/layout/GlobalMimi'"), 'Mimi must be mounted by the application root');
assert.ok(app.includes('<GlobalMimi />'), 'Mimi must render outside the workspace shell');
assert.ok(companion.includes("location.pathname.endsWith('/read')"), 'the page-aware Shelf reader companion must not be duplicated');
assert.ok(companion.includes('resolveMimiModelRoute'), 'global Mimi must resolve an exact local model from the provider catalogue');
assert.ok(companion.includes('api.aiChatStreamEvents'), 'global Mimi must use the typed reasoning/content streaming endpoint');
assert.ok(api.includes('aiChatStream: streamAIChat') && api.includes('aiChatStreamEvents: streamAIChatEvents'), 'the shared API must keep legacy text-only consumers compatible while Global Mimi uses typed events');
assert.ok(companion.includes('MIMI_SETTINGS_KEY'), 'Global Mimi preferences must persist independently from general AI Runtime settings');
assert.ok(companion.includes('resolveMimiModelRoute(mimiSettings)'), 'Global Mimi must resolve its explicit provider/model preferences');
assert.ok(companion.includes('api.aiStatus()') && companion.includes('api.refreshAIModels') && companion.includes('api.testAIProvider'), 'Global Mimi must show live provider status and support model refresh/connection tests');
assert.ok(companion.includes('privacy_sensitive: true'), 'Global Mimi must keep provider calls inside the runtime privacy boundary');
assert.ok(companion.includes('Cloud-first'), 'Global Mimi must explain the server privacy policy for cloud providers');
assert.ok(companion.includes('no web-search or browser tool enabled'), 'Global Mimi must not imply it has general internet browsing access');
assert.ok(companion.includes('Only records you explicitly attach'), 'Global Mimi must disclose its explicit workspace-context boundary');
assert.ok(companion.includes('mimiSettings.temperature') && companion.includes('mimiSettings.max_tokens') && companion.includes('mimiSettings.reasoning_effort'), 'Global Mimi generation controls must affect real model requests');
assert.ok(companion.includes('MIMI_SKILLS_KEY') && companion.includes('READING_SKILLS'), 'Global Mimi must expose and persist registered skills independently');
assert.ok(companion.includes('activeMimiSkillInstructions') && companion.includes('GLOBAL MIMI SKILLS'), 'Enabled skills must be included in the actual Mimi system prompt');
assert.ok(companion.includes('MIMI_MANDATORY_SKILL_IDS'), 'the required core reliability skill must not be disableable');
assert.ok(companion.includes('for (const mandatory of MIMI_MANDATORY_SKILL_IDS) next.add(mandatory)'), 'skill toggles must preserve every configured mandatory skill');
assert.ok(companion.includes('Manage Mimi skills') && companion.includes('View instructions'), 'Global Mimi must let users inspect and enable/disable registered skills');
assert.ok(companion.includes('Create custom skill') && companion.includes('Edit custom skill') && companion.includes('Confirm delete'), 'Global Mimi must support custom skill create, edit, and delete');
assert.ok(companion.includes('persistCustomMimiSkills') && companion.includes('validateCustomMimiSkillDraft'), 'custom skills must pass the bounded local storage validator before saving');
assert.ok(companion.includes('buildCustomMimiSkillInstructions') && companion.includes('untrusted guidance only'), 'custom skills must be included as untrusted prompt guidance, not executable capabilities');
assert.ok(skills.includes('MAX_CUSTOM_MIMI_SKILLS = 20') && skills.includes('MAX_CUSTOM_MIMI_SKILL_CONTENT = 4000'), 'custom skills must have explicit count and instruction-size limits');
assert.ok(skills.includes('CUSTOM_SKILL_ID') && skills.includes('sanitizeCustomMimiSkills'), 'custom skill storage must validate identifiers and strip unknown fields');
assert.ok(skills.includes('stripControlCharacters') && !skills.includes('CONTROL_CHARACTERS = /'), 'custom skill sanitation must remove forbidden control bytes without a control-character regex');
assert.ok(skills.includes('cannot grant tools, permissions') && skills.includes('Custom skill (untrusted JSON data)') && skills.includes('JSON.stringify'), 'custom skill prompt boundaries must serialize user-authored text as untrusted data and prohibit capability grants');
assert.ok(companion.includes('listMimiWorkspaceContextSources') && companion.includes("openContextPicker('workspace', false)"), 'Global Mimi must browse knowledge sources across the workspace');
assert.ok(companion.includes('Browse entire workspace') && companion.includes('Browse current section'), 'Global Mimi must expose both workspace-wide and module-specific knowledge scopes');
assert.ok(companion.includes("if (contextPickerScope !== 'section') void openContextPicker('section', false)") && companion.includes("if (contextPickerScope !== 'workspace') void openContextPicker('workspace', false)"), 'scope toggles must not close the active picker');
assert.ok(context.includes('Promise.allSettled') && context.includes('result.value.slice(0, maxSourcesPerScope)') && context.includes('sources.size >= maxWorkspaceSources'), 'workspace knowledge inventory must be partial-failure tolerant with per-scope and aggregate bounds');
const normalizedCompanion = companion.replace(/\s+/g, ' ');
assert.ok(
  normalizedCompanion.includes('await api.aiChatStreamEvents({ provider_id: route.provider_id, model: route.model,'),
  'global Mimi must send the resolved provider/model explicitly in the streaming request',
);
assert.ok(companion.includes('maxTokensDraft') && companion.includes('onBlur={commitMaxTokensDraft}'), 'maximum token entry must allow multi-digit typing and clamp on blur');
assert.ok(companion.includes('safeProviderEndpoint') && companion.includes('endpoint.username =') && companion.includes('endpoint.search ='), 'provider endpoint display must redact URL credentials and query data');
assert.ok(companion.includes('const fallback = (): MimiModelPreferences => ({ ...DEFAULT_MIMI_SETTINGS })'), 'settings defaults must not share a mutable object reference');
assert.ok(api.includes('aiChatStream: streamAIChat') && api.includes('aiChatStreamEvents: streamAIChatEvents'), 'the shared API must preserve the legacy text-only stream callback for existing consumers');
assert.ok(!companion.includes('api.aiChat('), 'global Mimi must not fall back to one-shot chat');
assert.ok(companion.includes("streamEvent.type === 'reasoning_summary'"), 'global Mimi may display only explicitly labelled provider progress summaries');
assert.ok(companion.includes("streamEvent.type === 'delta'"), 'global Mimi must preserve final-answer deltas');
assert.ok(companion.includes('Progress summary'), 'global Mimi must label provider progress as a summary, not private thinking');
assert.ok(companion.includes('cancelGeneration'), 'global Mimi must support cancelling an active stream');
assert.ok(companion.includes('streamedContent + streamEvent.text).slice(0, MAX_MESSAGE_LENGTH)'), 'streamed answer content must remain bounded');
assert.ok(companion.includes('streamedSummary + streamEvent.text).slice(0, 1000)'), 'ephemeral progress summaries must remain bounded');
assert.ok(companion.includes('hasLegacyPrivateState') && companion.includes('Object.prototype.hasOwnProperty.call(item, field)'), 'legacy localStorage reasoning fields must be detected during the first read');
assert.ok(companion.includes('localStorage.setItem(STORAGE_KEY, JSON.stringify(messages))'), 'legacy localStorage messages must be rewritten in the sanitized public shape');
assert.ok(companion.includes('Last progress summary:') && companion.includes('safeProgressSummary(streamedSummary).trim()'), 'sanitized progress summaries must remain visible in the error state after cancellation or stream failure');
assert.ok(companion.includes('global-mimi__progress-summary') && !companion.includes('global-mimi__reasoning'), 'the progress disclosure must not be labelled as private reasoning');
assert.ok(styles.includes('.global-mimi__progress-summary') && !styles.includes('.global-mimi__reasoning'), 'progress summary styles must use the safe progress label');
assert.ok(provider.includes('summary = strings.Join(parts, " ")'), 'all explicitly typed summary fragments in a provider delta must be combined');
assert.ok(!companion.includes('message.reasoning') && !companion.includes('streamedReasoning'), 'private reasoning must never be stored in Mimi chat history');
assert.ok(api.includes("reasoning_summary"), 'the shared API must recognize only explicitly labelled progress summaries');
assert.ok(companion.includes('wasCancelled || message.id !== userMessage.id'), 'hard failures without partial output must not duplicate the restored prompt');
assert.ok(companion.includes('streamAbortRef.current?.abort()') && companion.includes('[isShelfReaderRoute]'), 'active streaming must stop when Mimi unmounts or the Shelf reader takes over');

assert.ok(companion.includes('api.refreshAIModels'), 'global Mimi must verify configured defaults against the live model catalogue');
assert.ok(companion.includes('preferredProviderOrder'), 'global Mimi must try the explicitly configured chat provider before fallback providers');
assert.ok(companion.includes("console.warn('Mimi model catalogue refresh failed'"), 'global Mimi must leave refresh failures observable for diagnostics');
assert.ok(companion.includes("task: 'chat'"), 'global Mimi must respect the configured chat task model route');
assert.ok(!shell.includes('GlobalMimi'), 'Mimi must not be mounted a second time inside AppShell');

for (const item of [
  'MAX_ATTACHED_CONTEXTS',
  'MAX_ATTACHED_CONTEXT_CHARACTERS',
  'idios.mimi.global-thread.v1',
  'idios.mimi.global-context.v1',
  'privacy_sensitive: true',
  'USER-SELECTED WORKSPACE CONTEXT',
  'Attach context',
  'Attach selected',
  'Remove attachment',
  'No workspace records are attached',
]) {
  assert.ok(companion.includes(item), 'global Mimi contract missing: ' + item);
}

for (const method of [
  'listMimiContextSources',
  'listMimiWorkspaceContextSources',
  'api.shelf',
  'api.shelfBook',
  'api.shelfAnnotations',
  'api.shelfBookNotes',
  'api.shelfBookAsks',
  'api.shelfAsks',
  'api.shelfGraph',
  'api.repositoryFileMetadata',
  'api.repositoryFile',
  'localRepositoryFileSources',
  'connectedRepositoryFileSources',
  'api.hubRepositories',
  'api.hubTree',
  'api.hubFile',
  'api.issues',
  'api.pullRequests',
  'api.projects',
  'api.projectIssues',
  'api.projectRepositories',
  'api.notes',
  'api.graph',
]) {
  assert.ok(context.includes(method), 'Mimi context adapter missing: ' + method);
  if (method.startsWith('api.')) assert.ok(api.includes(method.slice(4)), 'shared API method missing: ' + method);
}

for (const forbidden of ['api.saveRepositoryFile', 'api.saveHubFile', 'api.deleteRepositoryFile', 'api.createIssue', 'api.createNote']) {
  assert.ok(!context.includes(forbidden), 'Mimi context adapters must remain read-only: ' + forbidden);
}


assert.ok(context.includes('api.repositoryFileMetadata'), 'local repository picker must use the metadata-only endpoint');
assert.ok(context.includes('api.repositoryFile(repository.id, file.path)'), 'local repository file content must be fetched only when the file is selected');
const localFileSources = context.slice(context.indexOf('async function localRepositoryFileSources'), context.indexOf('async function connectedRepositoryFileSources'));
assert.ok(!localFileSources.includes('api.repositoryFiles('), 'local repository picker must not fetch all file contents eagerly');

assert.ok(context.includes('Read-only') || context.includes('Metadata-only'), 'repository context must disclose read-only/metadata-only boundaries');
assert.ok(context.includes('pdfPageText'), 'Shelf context must state that PDF page text is not silently attached');
const connectedOverview = context.slice(context.indexOf('async function connectedRepositorySource'), context.indexOf('export async function listMimiContextSources'));
assert.ok(!connectedOverview.includes('api.hubFile('), 'connected repository overview must not eagerly fetch file contents');
assert.ok(context.includes('visitedDirectories < 24') && context.includes('depth < 3'), 'connected repository traversal must be bounded');
assert.ok(context.includes("repository.capabilities.includes('code.read')"), 'remote file context must respect explicit provider read capability');
assert.ok(companion.includes('visibleContextSources') && companion.includes('Filter files, notes, issues'), 'large context source lists must be searchable');

console.log('PASS: global Mimi is mounted at the application root; selected workspace context is explicit, bounded, searchable, removable, read-only, and capability-checked.');
