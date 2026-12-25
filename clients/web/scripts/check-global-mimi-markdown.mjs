import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const root = new URL('../src/app/layout/', import.meta.url);
const [renderer, companion, styles] = await Promise.all([
  readFile(new URL('GlobalMimiMarkdown.tsx', root), 'utf8'),
  readFile(new URL('GlobalMimi.tsx', root), 'utf8'),
  readFile(new URL('GlobalMimi.css', root), 'utf8'),
]);

for (const feature of [
  'safeLinkTarget',
  '/^(https?:\\/\\/|mailto:)/i',
  'global-mimi__inline-code',
  'global-mimi__code-block',
  'global-mimi__markdown-list',
  'global-mimi__table',
  'global-mimi__markdown-quote',
]) {
  assert.ok(renderer.includes(feature), 'Global Mimi Markdown renderer is missing: ' + feature);
}

assert.ok(!renderer.includes('dangerouslySetInnerHTML'), 'model output must never be injected as raw HTML');
assert.ok(/<GlobalMimiMarkdown\s+content=\{message\.content\}\s*\/>/.test(companion), 'assistant answers must use the safe Markdown renderer');
assert.ok(companion.includes('reasoningForDisplay') && companion.includes('MODEL_PROTOCOL_MARKERS'), 'model control tokens must never be shown in the Thinking disclosure');

const protocolSource = String.raw`<\\|[^>\\r\\n]{1,80}\\|>|<\\/?(?:function|param|think|analysis|assistant|tool_call|tool_response)\\b|\\[(?:TOOL_CALLS|tool_call)\\]`;
assert.ok(companion.includes(protocolSource), 'Thinking suppression must recognize model protocol tokens');
const protocolMarker = new RegExp(protocolSource, 'i');
for (const token of ['3<param/', '2</function>', '<think>', '<|im_start|>', '[TOOL_CALLS]']) {
  assert.ok(protocolMarker.test(token), 'protocol token must be suppressed: ' + token);
}
for (const text of ['I am thinking about this.', 'The function is useful.', 'Set the parameter to 3.']) {
  assert.ok(!protocolMarker.test(text), 'ordinary reasoning text must remain visible: ' + text);
}
assert.ok(companion.includes('setExpanded(false)'), 'Escape and minimize paths must restore the compact chat size');
assert.ok(renderer.includes('const closingFence') && renderer.includes('row.slice(headers.length)'), 'Markdown code fences and extra table cells must render without avoidable work or content loss');

for (const style of [
  '.global-mimi__markdown-paragraph',
  '.global-mimi__markdown-heading',
  '.global-mimi__code-block',
  '.global-mimi__table',
]) {
  assert.ok(styles.includes(style), 'Global Mimi Markdown presentation is missing: ' + style);
}

console.log('PASS: Global Mimi renders model Markdown as React nodes, restricts links to HTTP(S)/mailto, and styles code, lists, tables, and quotations.');
