import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const root = new URL('../src/', import.meta.url);
const repositoryRoot = new URL('../../../', import.meta.url);
const [app, shell, companion, context, api, styles, provider] = await Promise.all([
  readFile(new URL('app/App.tsx', root), 'utf8'),
  readFile(new URL('app/layout/AppShell.tsx', root), 'utf8'),
  readFile(new URL('app/layout/GlobalMimi.tsx', root), 'utf8'),
  readFile(new URL('app/layout/global-mimi-context.ts', root), 'utf8'),
  readFile(new URL('lib/api.ts', root), 'utf8'),
  readFile(new URL('app/layout/GlobalMimi.css', root), 'utf8'),
  readFile(new URL('internal/ai/provider.go', repositoryRoot), 'utf8'),
]);

assert.ok(app.includes("import { GlobalMimi } from '@/app/layout/GlobalMimi'"), 'Mimi must be mounted by the application root');
assert.ok(app.includes('<GlobalMimi />'), 'Mimi must render outside the workspace shell');
assert.ok(companion.includes("const MIMI_AGENT_ID = 'discussion-chair'"), 'Global Mimi must use the persistent built-in Mimi identity for database records');
assert.ok(companion.includes("const LEGACY_MIMI_CONVERSATION_ID = 'global-mimi'") && companion.includes('ACTIVE_MIMI_CONVERSATION_KEY'), 'Global Mimi must migrate the original persistent thread into selectable conversations');
assert.ok(companion.includes('api.aiAgentConversations') && companion.includes('setConversations(historyResult.value)'), 'Global Mimi must load the persistent conversation catalogue');
assert.ok(companion.includes('function switchConversation') && companion.includes('function startNewConversation'), 'Global Mimi must support switching and creating durable conversations');
assert.ok(companion.includes('id: conversationID') && companion.includes('api.deleteAIAgentConversation(deletedID'), 'Global Mimi must save and delete the selected conversation rather than a fixed global thread');
assert.ok(companion.includes('global-mimi__conversation-select') && companion.includes('aria-label="Switch conversation"'), 'Global Mimi must expose an accessible conversation switcher');
assert.ok(companion.includes('function renameConversation') && companion.includes('api.saveAIAgentConversation(updated)'), 'Global Mimi must rename conversations through persistent storage');
assert.ok(companion.includes('global-mimi__conversation-search') && companion.includes('item.messages.some'), 'Global Mimi must search conversation titles and message content');
assert.ok(companion.includes('api.aiAgentConversations') && companion.includes('api.saveAIAgentConversation') && companion.includes('api.deleteAIAgentConversation'), 'Global Mimi chat history must load, save, and clear through the database API');
assert.ok(companion.includes('api.aiAgentMemories') && companion.includes('api.createAIAgentMemory') && companion.includes('api.deleteAIAgentMemory'), 'Global Mimi long-term memory must use persisted agent-memory records');
assert.ok(companion.includes('USER-SAVED LONG-TERM MEMORY') && companion.includes('MAX_MIMI_MEMORY_CONTEXT_CHARACTERS'), 'saved memory must be bounded and supplied to future model requests');
assert.ok(companion.includes('global-mimi__memory-panel') && companion.includes('Save memory'), 'Global Mimi must expose a working long-term memory panel');
assert.ok(!companion.includes('<Bot '), 'Mimi must use its own simple face mark instead of a robot illustration');
assert.ok(companion.includes('global-mimi__launcher-glyph') && styles.includes('.global-mimi__launcher-glyph'), 'the Mimi launcher face must have a dedicated visual treatment');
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
assert.ok(companion.includes('mimiMessageIDWithRunStatus(assistantMessage.id, outcome)') && companion.includes('mimiRunStatusFromMessageID(last.id)'), 'cancelled and failed turns must retain a durable status marker in their conversation history');
assert.ok(companion.includes('mimiBaseMessageID(message.id)') && companion.includes('toolSteps[mimiBaseMessageID(message.id)]'), 'terminal message status markers must not detach tool activity from its original message');
assert.ok(companion.includes('streamAbortControllersRef.current.values()') && companion.includes('streamAbortControllersRef.current.get(activeConversationIDRef.current)') && companion.includes('[isShelfReaderRoute]'), 'each conversation must own its stream and active work must stop on unmount or when the Shelf reader takes over');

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


/* Focused keyboard and screen-reader contract for the refreshed chat + Memory panel. */
assert.ok(companion.includes('aria-labelledby="global-mimi-dialog-title"') && companion.includes('id="global-mimi-dialog-title"'), 'Mimi dialog must have a programmatic heading');
assert.ok(companion.includes('role="log"') && companion.includes('aria-relevant="additions"') && companion.includes('aria-atomic="false"'), 'conversation must expose appended messages without repeatedly announcing the entire history');
assert.ok(companion.includes('composerRef.current?.focus()') && companion.includes('launcherRef.current?.focus()'), 'opening and closing Mimi must move and restore keyboard focus');
assert.ok(companion.includes('event.key !== \'Escape\'') && companion.includes('if (busy) streamAbortControllersRef.current.get(activeConversationIDRef.current)?.abort()') && companion.includes('setOpen(false)'), 'Escape must close the assistant and cancel only the active conversation task');
assert.ok(companion.includes('aria-controls="global-mimi-memory-panel"') && companion.includes('role="region" aria-labelledby="global-mimi-memory-title"'), 'Memory toggle and panel must have a labelled relationship');
assert.ok(companion.includes('memoryDraftRef.current?.focus()') && companion.includes('memoryToggleRef.current?.focus()'), 'opening and closing Memory must move and restore keyboard focus');
assert.ok(companion.includes('aria-describedby="global-mimi-memory-counter"'), 'Memory editor must expose its character limit to assistive technology');
assert.ok(companion.includes('Remove memory note: ${item.content.slice(0, 80)}'), 'each Memory delete control must have a distinguishable accessible name');
assert.ok(styles.includes('.global-mimi :is(button, input, select, textarea, summary, a, [tabindex]:not([tabindex="-1"])):focus-visible'), 'all keyboard-operable Mimi controls must retain a visible focus indicator');
assert.ok(styles.includes('outline: 2px solid var(--accent-strong, currentColor)'), 'focus indicators must have a fallback color when the accent token is unavailable');

console.log('PASS: Global Mimi accessibility contracts, persistent history and explicit workspace context at the application root; selected workspace context is explicit, bounded, searchable, removable, read-only, and capability-checked.');

assert.ok(companion.includes('messages.length ? undefined : historyResult.value.find'), 'Loading history must not replace a browser-only thread with another conversation');
assert.ok(companion.includes('<MimiConversationList') && companion.includes('setRetryPrompt(prompt)'), 'The full-size workspace must list conversations and failed turns must be retryable');

assert.ok(companion.includes('const [activeRuns, setActiveRuns] = useState<Record<string, MimiRunState>>({})'), 'task state must be independent for every conversation');
assert.ok(companion.includes('streamAbortControllersRef.current.set(runConversationID, controller)'), 'each conversation must have its own cancellable stream');
assert.ok(companion.includes('updateConversationMessages(runConversationID'), 'streamed and final messages must update the conversation that started the task');
assert.ok(companion.includes('folderSessionsByConversationRef.current') && companion.includes('folder.setSessionID(folderSessionsByConversationRef.current.get(selected.id) ?? \'\')'), 'Folder sessions must restore independently when conversations are switched');
assert.ok(companion.includes('approvalsByConversation[conversationID]') && companion.includes('setApprovalsByConversation'), 'pending approvals must be scoped to their originating conversation');
assert.ok(companion.includes('persistConversationSnapshot(runConversationID, runConversationCreatedAt, initialMessages)'), 'the user prompt and pending assistant turn must be persisted as a recovery point before generation');
assert.ok(companion.includes("const status = savedStatus ?? 'interrupted'") && companion.includes('phase: status'), 'an unfinished turn without a terminal marker must be restored as interrupted after restart');
assert.ok(companion.includes('This task keeps running when you switch to another conversation.'), 'background tasks must remain visible after switching conversations');
assert.ok(companion.includes('mimiRunPhaseLabel(activeRun.phase)'), 'the UI must display an explicit typed task phase');
assert.ok(companion.includes('disabled={!conversationReady || renameOpen || renamingConversation} onSearch={setConversationSearch}'), 'conversation switching must not be disabled by another conversation running');
assert.ok(companion.includes('runs={activeRuns}'), 'the conversation list must show background task states');
assert.ok(companion.includes('folder.markSessionStarted(streamEvent.session_id)'), 'a background folder session must be remembered without replacing the active Folder selection');
assert.ok(companion.includes('Advanced generation · Global chat'), 'generation tuning must be separated from routine model and connection settings');
assert.ok(companion.includes('Provider and model defaults for new Global and Folder conversations.'), 'model-setting scope must be described accurately');
assert.ok(companion.includes('const allowCloudForRun = folder.allowCloud') && companion.includes('const allowActionsForRun = folder.allowActions && !allowCloudForRun'), 'cloud consent and action permissions must be captured per task and cannot change after a conversation switch');
assert.ok(companion.includes("status === 'cancelled'") && companion.includes("status === 'failed'"), 'persisted terminal statuses must distinguish a stop from a task failure');
assert.ok(companion.includes("status: 'saving'") && companion.includes("activeRun?.status === 'saving'"), 'conversation persistence must be a separate state from active model generation');
assert.ok(companion.includes("activeRun?.status === 'running' ? <button type=\"button\" className=\"global-mimi__stop\"") && companion.includes('disabled={!draft.trim() || busy}'), 'Stop must only be available while model generation is running, not while the conversation is merely saving');
assert.ok(!companion.slice(companion.indexOf('async function switchConversation'), companion.indexOf('async function renameConversation')).includes('await persistenceQueueRef.current'), 'conversation switching must not wait for database persistence');
assert.ok(!companion.slice(companion.indexOf('async function startNewConversation'), companion.indexOf('async function clearConversation')).includes('await persistenceQueueRef.current'), 'starting a new conversation must not wait for database persistence');
assert.ok(companion.includes('setExpanded(true); setOpen(true);') && companion.includes('aria-label="Open Mimi workspace"'), 'opening Mimi must enter the full workspace by default, with compact mode remaining available');
