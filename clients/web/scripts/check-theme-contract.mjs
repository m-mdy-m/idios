import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const root = new URL('../src/', import.meta.url);
const [settings, tokens, theme, shellThemes, base] = await Promise.all([
  readFile(new URL('features/settings/SettingsPage.tsx', root), 'utf8'),
  readFile(new URL('styles/tokens.css', root), 'utf8'),
  readFile(new URL('lib/web-theme.ts', root), 'utf8'),
  readFile(new URL('styles/shell-pages.css', root), 'utf8'),
  readFile(new URL('styles/base.css', root), 'utf8'),
]);
const requiredThemes = ['dark', 'midnight', 'slate', 'oled', 'forest', 'sand', 'violet', 'rose', 'light', 'system'];
for (const id of requiredThemes) {
  assert.ok(settings.includes("id: '" + id + "'"), 'missing theme option: ' + id);
}
const semanticTokens = ['--bg', '--bg-elevated', '--surface', '--surface-raised', '--surface-hover', '--surface-subtle',
  '--text', '--text-soft', '--muted', '--muted-2', '--border', '--border-strong', '--accent', '--accent-strong',
  '--accent-soft', '--green', '--amber', '--red', '--violet'];
for (const token of semanticTokens) {
  assert.ok(tokens.includes(token), 'base tokens missing ' + token);
  assert.ok(theme.includes("'" + token + "'"), 'custom theme application does not map ' + token);
}
function paletteRule(id) {
  const source = id === 'dark' || id === 'light' ? tokens : shellThemes;
  const selector = id === 'dark' ? ':root {' : ":root[data-theme='" + id + "']";
  const start = source.indexOf(selector);
  assert.notEqual(start, -1, 'missing concrete CSS palette for ' + id);
  const end = source.indexOf('}', start);
  assert.notEqual(end, -1, 'unterminated palette rule for ' + id);
  return source.slice(start, end);
}
for (const id of ['dark', 'midnight', 'slate', 'oled', 'forest', 'sand', 'violet', 'rose', 'light']) {
  const block = paletteRule(id);
  for (const token of semanticTokens) {
    assert.ok(block.includes(token + ':'), id + ' palette is missing ' + token);
  }
}
assert.ok(theme.includes('prefers-color-scheme'), 'system theme must follow OS preference');
assert.ok(theme.includes('custom_themes'), 'custom palettes must remain supported');
assert.ok(base.includes('@media (prefers-reduced-motion: reduce)'), 'global reduced-motion fallback missing');
console.log('PASS: all ten theme options, nine concrete semantic palettes, custom palette mapping, system preference, and reduced-motion behavior.');
