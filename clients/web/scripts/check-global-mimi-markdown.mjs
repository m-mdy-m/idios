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
assert.ok(companion.includes('<GlobalMimiMarkdown content={message.content} />'), 'assistant answers must use the safe Markdown renderer');

for (const style of [
  '.global-mimi__markdown-paragraph',
  '.global-mimi__markdown-heading',
  '.global-mimi__code-block',
  '.global-mimi__table',
]) {
  assert.ok(styles.includes(style), 'Global Mimi Markdown presentation is missing: ' + style);
}

console.log('PASS: Global Mimi renders model Markdown as React nodes, restricts links to HTTP(S)/mailto, and styles code, lists, tables, and quotations.');
