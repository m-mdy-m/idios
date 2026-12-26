import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const root = new URL('../src/', import.meta.url);
const [app, shell, page, api, aiSettings, runtime, storage, server, docs, agentSettings] = await Promise.all([
  readFile(new URL('app/App.tsx', root), 'utf8'),
  readFile(new URL('app/layout/AppShell.tsx', root), 'utf8'),
  readFile(new URL('features/agents/AgentsPage.tsx', root), 'utf8'),
  readFile(new URL('lib/api.ts', root), 'utf8'),
  readFile(new URL('features/ai-settings/AISettingsPage.tsx', root), 'utf8'),
  readFile(new URL('../../../internal/ai/runtime.go', import.meta.url), 'utf8'),
  readFile(new URL('../../../internal/storage/sqlite/agents.go', import.meta.url), 'utf8'),
  readFile(new URL('../../../clients/server/ai_api.go', import.meta.url), 'utf8'),
  readFile(new URL('../../../docs/arch/agent-platform.md', import.meta.url), 'utf8'),
  readFile(new URL('features/agents/AgentSettingsPage.tsx', root), 'utf8'),
]);
assert.ok(app.includes("import { AgentsPage, AgentSettingsPage } from '@/features/agents'"), 'Agents routes must import the feature public entry point');
assert.ok(app.includes('path="agents" element={<AgentsPage />}'), 'global /agents route missing');
assert.ok(app.includes('path="agents/:agentID/settings" element={<AgentSettingsPage />}'), 'dedicated agent settings route missing');
assert.ok(!page.includes('agents-roster'), 'the Agents page must not render a left-side roster');
assert.ok(page.includes('agents-context-disclosure') && page.includes('agents-capability-disclosure'), 'context and permissions must be collapsible');
assert.ok(page.includes('reasoning_effort') && page.includes('Thinking'), 'chat must expose an explicit thinking control');
assert.ok(page.includes('web_search') && page.includes('Web search'), 'chat must expose opt-in OpenRouter web search');
assert.ok(agentSettings.includes('preferred_model') && agentSettings.includes('skill_ids') && agentSettings.includes('instructions'), 'dedicated agent settings page is incomplete');
assert.ok(shell.includes("to: '/agents'") && shell.includes("'/agents'"), 'Agents navigation item missing');
for (const method of ['aiAgents', 'saveAIAgent', 'deleteAIAgent', 'aiAgentMemories', 'createAIAgentMemory', 'updateAIAgentMemory', 'deleteAIAgentMemory', 'aiAgentConversations', 'saveAIAgentConversation', 'deleteAIAgentConversation', 'aiChatStream', 'aiStatus', 'aiConfig', 'dashboard', 'shelf', 'shelfReadme', 'shelfAnnotations', 'shelfBookNotes', 'shelfBookAsks', 'repositories', 'repositoryFiles', 'notes', 'graph', 'projects', 'projectIssues', 'projectRepositories', 'hubRepositories', 'hubTree', 'hubFile']) {
  assert.ok(api.includes(method), 'shared API method missing: ' + method);
}
for (const scope of ['workspace', 'books', 'repositories', 'notes', 'knowledge-graph', 'projects']) {
  assert.ok(page.includes("'" + scope + "'"), 'workspace scope missing: ' + scope);
}
for (const feature of ['skill_ids', 'skillPrompt', 'localStorage', 'USER-ATTACHED CONTEXT', 'USER-MAINTAINED AGENT MEMORY NOTES', 'Parallel review panel', '12,000 characters', 'Treat memory notes as user-provided data', 'listContextSources', 'Browse records', 'Attach selected', 'selectedContextIDs', 'MAX_ATTACHED_CONTEXT', 'hub-repository:', 'api.aiAgentConversations', 'api.saveAIAgentConversation', 'MAX_CHARACTERS_PER_CONVERSATION']) {
  assert.ok(page.includes(feature), 'agent Workbench contract missing: ' + feature);
}
assert.ok(page.toLowerCase().includes('only checked sources are attached'), 'context sources must be explicitly checked before attachment');
assert.ok(!page.includes('saveHubFile') && !page.includes('syncHubRepository'), 'agent context adapters must remain read-only');
assert.ok(page.includes('api.startAIAgentChatRun') && page.includes('api.aiAgentRun'), 'direct agent chat must use the persistent AI Runtime task lifecycle');
assert.ok(page.includes('Promise.all(targets.map'), 'parallel review should call independent agents');
assert.ok(page.includes('workspace SQLite database'), 'UI must disclose the durable workspace storage boundary');
for (const method of ['ListAIAgentMemories', 'CreateAIAgentMemory', 'UpdateAIAgentMemory', 'DeleteAIAgentMemory', 'ListAIConversations', 'SaveAIConversation', 'DeleteAIConversation']) {
  assert.ok(storage.includes(method), 'SQLite storage method missing: ' + method);
}
for (const method of ['aiWorkspaceStore', 'ImportAIAgentMemories', 'ClearAgentMemories', 'listAIAgentConversations', 'saveAIAgentConversation']) {
  assert.ok(server.includes(method), 'server SQLite integration missing: ' + method);
}
assert.ok(runtime.includes('project-steward') && runtime.includes('repository-engineer'), 'built-in workspace agents missing from the Go AI runtime');
assert.ok(runtime.includes('BuiltinWorkspaceAgentsV1Initialized'), 'workspace agent migration guard missing');
assert.ok(aiSettings.includes("'project-steward'") && aiSettings.includes("'repository-engineer'"), 'workspace agent model recommendations missing');
assert.ok(docs.includes('deny by default') && docs.includes('SQLite'), 'architecture docs must describe persistence and capability boundaries');
console.log('PASS: global Agents route, read-only module context, SQLite conversation/memory storage, runtime migration, and capability boundary.');

for (const method of ['startAIAgentChatRun', 'aiAgentRuns', 'aiAgentRun', 'cancelAIAgentRun']) {
  assert.ok(api.includes(method), 'persistent agent run API missing: ' + method);
}
assert.ok(runtime.includes('StartAgentRun') && runtime.includes('agent_run'), 'AI Runtime must validate and enqueue direct agent chat runs');
assert.ok(runtime.includes('ordinary chat') && runtime.includes('user-facing answer'), 'reasoning defaults and empty model responses must be guarded');
assert.ok(runtime.includes('Web search is available only through an enabled OpenRouter provider'), 'web search must be provider-gated');
assert.ok(page.includes('api.startAIAgentChatRun') && page.includes('api.aiAgentRun') && page.includes('Recent runs'), 'Agents UI must use persistent task runs and show recent results');
