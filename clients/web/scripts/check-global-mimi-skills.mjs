import assert from 'node:assert/strict';
import {
  MAX_CUSTOM_MIMI_SKILLS,
  CUSTOM_MIMI_SKILLS_KEY,
  buildCustomMimiSkillInstructions,
  persistCustomMimiSkills,
  readCustomMimiSkills,
  sanitizeCustomMimiSkills,
  validateCustomMimiSkillDraft,
} from '../src/app/layout/global-mimi-skills.ts';

class MemoryStorage {
  values = new Map();
  getItem(key) { return this.values.get(key) ?? null; }
  setItem(key, value) { this.values.set(key, value); }
}

const valid = {
  id: 'custom-12345678-abcd',
  name: 'Evidence checklist',
  description: 'Check claims against the supplied source.',
  content: 'Separate direct evidence from inference and cite the supplied passage.',
  created_at: '2026-12-25T00:00:00.000Z',
  updated_at: '2026-12-25T00:00:00.000Z',
};

assert.equal(validateCustomMimiSkillDraft(valid).ok, true);
assert.equal(validateCustomMimiSkillDraft({ ...valid, name: ' ' }).ok, false);
assert.equal(validateCustomMimiSkillDraft({ ...valid, content: 'too short' }).ok, false);
assert.equal(sanitizeCustomMimiSkills([valid, { ...valid, id: 'bad-id' }]).length, 1);
assert.equal(validateCustomMimiSkillDraft({ ...valid, content: 'x'.repeat(5000) }).value.content.length, 4000);

const storage = new MemoryStorage();
const saved = persistCustomMimiSkills([valid, { ...valid, id: 'custom-87654321-abcd', name: 'evidence checklist' }], storage);
assert.equal(saved.ok, true);
assert.equal(saved.skills.length, 1, 'duplicate names must be removed case-insensitively');
assert.equal(storage.getItem(CUSTOM_MIMI_SKILLS_KEY).includes('capabilities'), false);

storage.setItem(CUSTOM_MIMI_SKILLS_KEY, JSON.stringify([
  { ...valid, extra: { capabilities: ['shell', 'browser'] } },
  { ...valid, id: 'bad-id' },
  { ...valid, id: 'custom-87654321-abcd', name: 'Second skill' },
]));
const loaded = readCustomMimiSkills(storage);
assert.equal(loaded.length, 2);
assert.equal('extra' in loaded[0], false, 'unknown executable capability fields must never survive storage validation');
assert.equal(JSON.parse(storage.getItem(CUSTOM_MIMI_SKILLS_KEY)).length, 2, 'legacy or malformed data must be rewritten to the safe schema');

const tooMany = Array.from({ length: MAX_CUSTOM_MIMI_SKILLS + 1 }, (_, index) => ({
  ...valid, id: `custom-${String(index).padStart(8, '0')}-abcd`, name: `Skill ${index}`,
}));
assert.equal(persistCustomMimiSkills(tooMany, storage).ok, false, 'the custom skill count must be bounded');

const prompt = buildCustomMimiSkillInstructions(loaded, [loaded[0].id]);
assert.ok(prompt.includes('untrusted prompt guidance'));
assert.ok(prompt.includes('cannot grant tools'));
assert.ok(prompt.includes('Custom skill (untrusted JSON data)'));
assert.ok(prompt.includes('"instructions"'));
assert.ok(prompt.includes(valid.content));
assert.ok(!prompt.includes('shell access granted'));
const quoteHeavy = { ...loaded[0], content: JSON.stringify({ text: 'quoted' }).repeat(300) };
const boundedPrompt = buildCustomMimiSkillInstructions([quoteHeavy], [quoteHeavy.id], 2000);
assert.ok(boundedPrompt.length <= 2000, 'JSON escaping must remain inside the total prompt budget');

console.log('PASS: custom Mimi skills are bounded, sanitized, local-only, and injected as untrusted guidance.');
