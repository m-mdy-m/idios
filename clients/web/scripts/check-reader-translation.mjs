import { readFile } from 'node:fs/promises';
import assert from 'node:assert/strict';
import { extractPartialReaderTranslation, extractReaderPDFText, normalizeReaderSelectionText, mergeReaderTranslations, normalizeTranslationMatch, parseReaderTranslation, splitReaderTranslationText, splitMixedDirectionText, translationSourceIdentity } from '../src/features/shelf/model/reader-translation.ts';
import { buildFaithfulTranslationInstructions, buildTranslationContext } from '../src/features/shelf/model/translation/context.ts';
import { validateRawTranslationAlignment, validateTranslationIntegrity } from '../src/features/shelf/model/translation/source-integrity.ts';
import { translationJobs } from '../src/features/shelf/model/translation/job-manager.ts';
import { createTranslationBenchmarkReport, evaluateTranslationBenchmarkCandidate, translationBenchmarkFixtures, translationBenchmarkRubric } from '../src/features/shelf/model/translation/benchmarks.ts';

const source = 'A careful reader follows the argument. The result is not guaranteed.';
const readerPageSource = await readFile(new URL('../src/features/shelf/ShelfPDFReaderPage.tsx', import.meta.url), 'utf8');
assert.ok(
  readerPageSource.includes("Reader annotations (supporting context only):\\n"),
  'annotation context must use a real newline escape in the prompt source',
);
assert.ok(
  !readerPageSource.includes("Reader annotations (supporting context only):\\\\n"),
  'annotation context must not emit a literal backslash-n sequence',
);
assert.ok(
  readerPageSource.includes(".filter(Boolean).join('\\n\\n')"),
  'prompt sections must be separated by real blank lines',
);
assert.ok(
  !readerPageSource.includes(".filter(Boolean).join('\\\\n\\\\n')"),
  'prompt assembly must not use double-escaped newline separators',
);
assert.ok(!/task:\s*'translation',[\s\S]{0,100}reasoning_effort\s*:/.test(readerPageSource), 'Shelf translation must not force a reasoning/thinking request on the selected model.');
const rawlsTitlePage = [
  'A THEORY OF JUSTICE',
  'Revised Edition',
  'JOHN RAWLS',
  'the belknap press of',
  'harvard university press',
  'cambridge, massachusetts',
].join('\n');
const titlePageChunks = splitReaderTranslationText(rawlsTitlePage, 1800);
assert.equal(titlePageChunks.length, 1, 'a short title page must use one lightweight translation request');
assert.equal(titlePageChunks[0].replace(/\s+/g, ' '), rawlsTitlePage.replace(/\s+/g, ' '), 'the title page must retain its title, author, publisher and location');


const rawPDFItems = [
  { str: 'The section headings, the remarks that preface each chapter, and the', hasEOL: true },
  { str: 'index will guide the reader to the contents of the book. It seems superflu-', hasEOL: true },
  { str: 'ous to comment on this except to say that I have avoided extensive', hasEOL: true },
  { str: 'methodological discussions. There is a brief consideration of the nature', hasEOL: true },
  { str: 'of moral theory in §9, and of justification in §4 and §87.', hasEOL: true },
  { str: 'A short digression on the meaning of “good” is found in §62.', hasEOL: true },
];
const extractedRawlsText = extractReaderPDFText(rawPDFItems);
const rawlsPage21Source = [
  "The section headings, the remarks that preface each chapter, and the",
  "index will guide the reader to the contents of the book. It seems superflu-",
  "ous to comment on this except to say that I have avoided extensive",
  "methodological discussions. There is a brief consideration of the nature",
  "of moral theory in §9, and of justification in §4 and §87. A short digres-",
  "sion on the meaning of “good” is found in §62. Occasionally there are",
  "methodological comments and asides, but for the most part I try to work",
  "out a substantive theory of justice. Comparisons and contrasts with other",
  "theories, and criticisms thereof now and then, especially of utilitarianism,",
  "are viewed as means to this end.",
  "",
  "By not including most of Chapters IV–VIII in the more basic parts of",
  "the book, I do not mean to suggest that these chapters are peripheral, or",
  "merely applications. Rather, I believe that an important test of a theory of",
  "justice is how well it introduces order and system into our considered",
  "judgments over a wide range of questions. Therefore the topics of these",
  "chapters need to be taken up, and the conclusions reached modify in turn",
  "the view proposed. But in this regard the reader is more free to follow his",
  "preferences and to look at the problems which most concern him.",
  "",
  "In writing this book I have acquired many debts in addition to those",
  "indicated in the text. Some of these I should like to acknowledge here.",
  "Three different versions of the manuscript have passed among students",
  "and colleagues, and I have benefited beyond estimation from the innu-",
  "merable suggestions and criticisms that I have received. I am grateful to",
  "Allan Gibbard for his criticism of the first version (1964–1965). To meet",
  "his objections to the veil of ignorance as then presented, it seemed neces-",
  "sary to include a theory of the good. The notion of primary goods based",
  "on the conception discussed in Chapter VII is the result. I also owe him",
  "thanks, along with Norman Daniels, for pointing out difficulties with my",
  "account of utilitarianism as a basis for individual duties and obligations.",
  "Their objections led me to eliminate much of this topic and to simplify",
  "the treatment of this part of the theory. David Diamond objected force-",
  "fully to my discussion of equality, particularly to its failure to consider",
  "the relevance of status. I eventually included an account of self-respect as",
  "a primary good to try to deal with this and other questions, including",
  "those of society as a social union of social unions and the priority of",
  "liberty. I had profitable discussions with David Richards on the problems",
  "of political duty and obligation. Although supererogation is not a central",
  "topic of the book, I have been helped in my comments on it by Barry",
].join('\n');
const fullPageItems = rawlsPage21Source.split('\n').map((str) => ({ str, hasEOL: true }));
const extractedFullPage = extractReaderPDFText(fullPageItems);
assert.equal(
  normalizeReaderSelectionText('  superflu-' + String.fromCharCode(10) + 'ous' + String.fromCharCode(0x00ad) + '  argument  '),
  'superfluous argument',
  'AI-facing selections must join line-end hyphenation and remove soft hyphens',
);
assert.equal(normalizeReaderSelectionText('می‌روم'), 'می‌روم', 'Persian ZWNJ must be preserved in selected text');
const positionedItems = [
  { str: 'A careful', transform: [10, 0, 0, 10, 50, 700], width: 44, height: 10, hasEOL: false },
  { str: 'reader follows', transform: [10, 0, 0, 10, 98, 700], width: 72, height: 10, hasEOL: true },
  { str: 'the argument', transform: [10, 0, 0, 10, 50, 688], width: 66, height: 10, hasEOL: false },
  { str: ',', transform: [10, 0, 0, 10, 117, 688], width: 2, height: 10, hasEOL: false },
  { str: ' clearly.', transform: [10, 0, 0, 10, 120, 688], width: 40, height: 10, hasEOL: true },
  { str: 'Next paragraph starts here.', transform: [10, 0, 0, 10, 50, 650], width: 160, height: 10, hasEOL: true },
];
assert.equal(
  extractReaderPDFText(positionedItems),
  ['A careful reader follows', 'the argument, clearly.', '', 'Next paragraph starts here.'].join(String.fromCharCode(10)),
  'geometric extraction must reconstruct spaces, lines, punctuation and paragraph gaps',
);
const rtlItems = [
  { str: 'کتاب', dir: 'rtl', transform: [10, 0, 0, 10, 150, 700], width: 25, height: 10, hasEOL: false },
  { str: 'متن', dir: 'rtl', transform: [10, 0, 0, 10, 90, 700], width: 25, height: 10, hasEOL: true },
];
assert.equal(extractReaderPDFText(rtlItems), 'کتاب متن', 'PDF extraction must restore word gaps for right-to-left text');

for (const repaired of ['superfluous', 'digression', 'innumerable', 'necessary', 'forcefully']) {
  assert.ok(extractedFullPage.includes(repaired), 'PDF extraction must repair the split word: ' + repaired);
}
assert.ok(extractedFullPage.includes('by Barry'), 'the last visible line on page 21 must not be dropped');
const fullPageChunks = splitReaderTranslationText(extractedFullPage, 1800);
assert.ok(fullPageChunks.length >= 2, 'the complete Rawls page should be split into sequential requests');
assert.ok(fullPageChunks.every((chunk) => chunk.length <= 1800), 'no Rawls page request may exceed 1,800 source characters');
assert.equal(fullPageChunks.join(' ').replace(/\s+/g, ' '), extractedFullPage.replace(/\s+/g, ' '), 'all page 21 content must survive chunking');
assert.equal(parseReaderTranslation('{"translation":"a streamed but incomplete translation', source).translation, 'a streamed but incomplete translation', 'a provider that ends after a useful translation but before closing JSON must not display raw JSON');

assert.ok(extractedRawlsText.includes('superfluous to comment'), 'PDF line-end hyphenation must be rejoined');
assert.ok(!extractedRawlsText.includes('superflu- ous'), 'line-end hyphenation must not leak into the model prompt');
assert.ok(extractedRawlsText.includes('methodological discussions.'), 'PDF extraction must retain the complete passage');

const page21Chunks = splitReaderTranslationText(extractedRawlsText, 1800);
assert.ok(page21Chunks.length >= 1, 'a normal Rawls page should produce at least one bounded request');
assert.ok(page21Chunks.every((chunk) => chunk.length <= 1800), 'page translation chunks must stay within the 1,800-character budget');
assert.equal(page21Chunks.join(' ').replace(/\s+/g, ' '), extractedRawlsText.replace(/\s+/g, ' '), 'page chunking must preserve all extracted words');

assert.equal(
  extractPartialReaderTranslation('{"translation":"The first sentence is already arriving'),
  'The first sentence is already arriving',
  'the UI should be able to preview the translation before the JSON response is complete',
);
assert.equal(
  extractPartialReaderTranslation('{"translation":"او گفت: \\"نه\\".\\nسپس رفت.'),
  'او گفت: "نه".\nسپس رفت.',
  'the streaming preview must decode JSON quotes and paragraph newlines',
);
assert.equal(
  extractPartialReaderTranslation('{"translation":"عدالت بر اساس ' + '\\u06'),
  'عدالت بر اساس ',
  'incomplete Unicode escapes must not appear as broken text',
);
const valid = parseReaderTranslation(JSON.stringify({
  translation: 'یک خواننده دقیق استدلال را دنبال می‌کند. نتیجه تضمین‌شده نیست.',
  segments: [
    { source: 'A careful reader follows the argument.', translation: 'یک خواننده دقیق استدلال را دنبال می‌کند.' },
    { source: 'The result is not guaranteed.', translation: 'نتیجه تضمین‌شده نیست.' },
    { source: 'A sentence that is not in the source.', translation: 'متن ساختگی' },
  ],
  terms: [{ source: 'argument', translation: 'استدلال', meaning: 'روند منطقی ارائه‌شده در متن', partOfSpeech: 'noun', example: 'The argument is clear.' }, { source: 'fabricated-term', translation: 'ساختگی', meaning: 'not in source' }],
  grammar: [{ pattern: 'is not guaranteed', explanation: 'برای بیان واقعیت یا روند کلی استفاده شده است.' }],
  ielts: [{ expression: 'not guaranteed', academicUse: 'برای بیان محدودیت یا عدم قطعیت در نوشتار رسمی.' }],
}), source);

assert.equal(valid.translation, 'یک خواننده دقیق استدلال را دنبال می‌کند. نتیجه تضمین‌شده نیست.');
assert.equal(valid.segments.length, 2, 'only source-aligned segments should be kept');
assert.equal(valid.terms.length, 1, 'terms must come from the exact source text');
assert.equal(valid.terms[0]?.translation, 'استدلال');
assert.equal(valid.grammar.length, 1);
assert.equal(valid.ielts.length, 1);
const aligned = parseReaderTranslation(JSON.stringify({
  translation: 'او پرده را کنار زد و وارد اتاق شد.',
  segments: [{
    source: 'She lifted the veil and entered the room.',
    translation: 'او پرده را کنار زد و وارد اتاق شد.',
    words: [
      { source: 'veil', translation: 'پرده' },
      { source: 'entered', translation: 'وارد' },
      { source: 'invented', translation: 'ساختگی' },
      { source: 'veil', translation: 'پرده' },
      { source: 'the', translation: 'غیرمرتبط' },
    ],
  }],
}), 'She lifted the veil and entered the room.');
assert.deepEqual(aligned.segments[0]?.words, [
  { source: 'veil', translation: 'پرده' },
  { source: 'entered', translation: 'وارد' },
], 'word alignments must map exact source and target phrases and discard invalid or duplicate entries');

const wrongTarget = parseReaderTranslation(JSON.stringify({
  translation: 'او پرده را کنار زد.',
  segments: [{
    source: 'She lifted the veil.',
    translation: 'او پرده را کنار زد.',
    words: [{ source: 'veil', translation: 'دریا' }],
  }],
}), 'She lifted the veil.');
assert.equal(wrongTarget.segments[0]?.words, undefined, 'a target phrase absent from the translated sentence must be rejected');

assert.equal(normalizeTranslationMatch('  ＡＲＧＵＭＥＮＴ  '), 'argument');

const grammarOnly = parseReaderTranslation(JSON.stringify({
  translation: '',
  grammar: [{ pattern: 'is not guaranteed', explanation: 'A focused grammar note from the source.' }],
}), 'The outcome is not guaranteed.');
assert.equal(grammarOnly.translation, '', 'analysis-only responses must not be mistaken for translated page text');
assert.equal(grammarOnly.grammar.length, 1, 'analysis-only grammar should be retained');

const fallback = parseReaderTranslation('یک ترجمه ساده بدون JSON', 'A sentence.');
assert.equal(fallback.translation, 'یک ترجمه ساده بدون JSON');
assert.equal(fallback.segments[0]?.source, 'A sentence.');
assert.equal(fallback.terms.length, 0);


const longSource = Array.from({ length: 48 }, (_, index) =>
  `Sentence ${index + 1} explains a different part of the same chapter and its surrounding argument.`,
).join(' ');
const chunks = splitReaderTranslationText(longSource, 380);
assert.ok(chunks.length > 1, 'long page text must be split into multiple requests');
assert.ok(chunks.every((chunk) => chunk.length <= 380), 'each request must remain within the configured size');
assert.equal(chunks.join(' '), longSource, 'splitting must preserve every source character apart from repeated whitespace');

const paragraphMerge = mergeReaderTranslations([
  { translation: 'First paragraph.', segments: [], terms: [], grammar: [], ielts: [] },
  { translation: 'Second paragraph.', segments: [], terms: [], grammar: [], ielts: [] },
], ['\n\n']);
assert.equal(paragraphMerge.translation, 'First paragraph.\n\nSecond paragraph.', 'chunk merging must preserve PDF paragraph breaks');

const sparseParagraphMerge = mergeReaderTranslations([
  { translation: '', segments: [], terms: [], grammar: [], ielts: [] },
  { translation: 'First paragraph.', segments: [], terms: [], grammar: [], ielts: [] },
  { translation: '', segments: [], terms: [], grammar: [], ielts: [] },
  { translation: 'Second paragraph.', segments: [], terms: [], grammar: [], ielts: [] },
], [' ', '\n\n', '\n\n']);
assert.equal(sparseParagraphMerge.translation, 'First paragraph.\n\nSecond paragraph.', 'empty chunks must not shift paragraph separators');

const merged = mergeReaderTranslations([
  { translation: 'ترجمه یک.', segments: [{ source: 'Sentence one.', translation: 'ترجمه یک.' }], terms: [{ source: 'chapter', translation: 'فصل', meaning: 'بخش کتاب' }], grammar: [], ielts: [] },
  { translation: 'ترجمه دو.', segments: [{ source: 'Sentence two.', translation: 'ترجمه دو.' }], terms: [{ source: 'chapter', translation: 'فصل', meaning: 'بخش کتاب' }, { source: 'argument', translation: 'استدلال', meaning: 'روند منطقی متن' }], grammar: [], ielts: [] },
]);
assert.equal(merged.translation, 'ترجمه یک. ترجمه دو.');
assert.equal(merged.segments.length, 2);
assert.equal(merged.terms.length, 2, 'merged glossary entries should be deduplicated');


const mixedRTL = splitMixedDirectionText('عدالت (Justice)، چاپ 2026، صفحهٔ 21.');
assert.deepEqual(mixedRTL.filter((part) => part.direction === 'ltr').map((part) => part.text), ['Justice', '2026', '21'], 'Latin terminology and Western page numerals must be isolated inside RTL prose');
assert.ok(mixedRTL.some((part) => part.text.includes('،')), 'Arabic punctuation must remain in the surrounding RTL run');
assert.ok(mixedRTL.some((part) => part.text.includes('(') || part.text.includes(')')), 'paired punctuation must not be dropped during bidi segmentation');

const architectureContext = buildTranslationContext({
  bookTitle: 'A Theory of Justice',
  pageNumber: 21,
  previousContext: 'The author distinguishes justice from utility.',
  glossary: [{ source: 'primary goods', translation: 'خیرهای اولیه', meaning: 'وسایلی که برای تحقق طرح‌های زندگی لازم‌اند.' }],
});
assert.ok(architectureContext.includes('خیرهای اولیه'));
assert.ok(architectureContext.includes('interpretation only'));
assert.ok(buildFaithfulTranslationInstructions('fa').includes('negation'));
assert.ok(buildFaithfulTranslationInstructions('fa').includes('paragraph boundary'));
assert.equal(validateTranslationIntegrity(source, valid).valid, true);
assert.equal(validateTranslationIntegrity(source, { ...valid, segments: [valid.segments[0], valid.segments[0]] }).reason, 'duplicate-segment', 'cached/legacy duplicate source anchors must also fail closed');
const rawValid = validateRawTranslationAlignment(JSON.stringify({ translation: valid.translation, segments: valid.segments }), source);
assert.equal(rawValid.valid, true);
assert.equal(rawValid.verified, true);
assert.equal(validateRawTranslationAlignment(JSON.stringify({ translation: 'x', segments: [{ source: 'A sentence that belongs to another page.', translation: 'x' }] }), source).reason, 'source-mismatch');
assert.equal(validateRawTranslationAlignment(JSON.stringify({ translation: 'x', segments: [{ source: 'a careful reader follows the argument.', translation: 'x' }] }), source).reason, 'source-mismatch', 'source anchors must preserve original capitalization');
assert.equal(validateTranslationIntegrity(source, { ...valid, segments: [{ ...valid.segments[0], source: 'a careful reader follows the argument.' }] }).reason, 'source-mismatch', 'cached source anchors must preserve original capitalization');
assert.equal(validateRawTranslationAlignment(JSON.stringify({ translation: 'x', segments: [{ source: 'The result is not guaranteed.', translation: 'x' }, { source: 'A careful reader follows the argument.', translation: 'x' }] }), source).reason, 'segment-order');
assert.equal(validateRawTranslationAlignment(JSON.stringify({ translation: 'x', segments: [{ source: 'A careful reader follows the argument.', translation: 'x' }] }), source).reason, 'segment-coverage');
assert.equal(validateRawTranslationAlignment('{"translation":"broken", "segments":[', source).reason, 'malformed-structured-response');
assert.equal(validateRawTranslationAlignment('Model response: {\"translation\":\"partial\", \"segments\":[', source).reason, 'malformed-structured-response', 'a preamble must not downgrade malformed structured output to plain text');
assert.equal(validateRawTranslationAlignment('Here is JSON: ' + JSON.stringify({ translation: valid.translation, segments: valid.segments }), source).reason, 'malformed-structured-response', 'structured output with an unexpected preamble must fail closed');
assert.equal(validateRawTranslationAlignment('Model answer: ' + JSON.stringify({ metadata: {}, translation: valid.translation, segments: valid.segments }), source).reason, 'malformed-structured-response', 'a preamble before metadata-first JSON must not downgrade structured output to plain text');
assert.equal(validateRawTranslationAlignment(JSON.stringify({ translation: 'x', segments: [] }), source).reason, 'missing-segments');
assert.equal(validateRawTranslationAlignment(JSON.stringify({ translation: 'x', segments: [{ source: 'A careful reader follows the argument.', translation: 'x' }, { source: 'A careful reader follows the argument.', translation: 'x' }] }), source).reason, 'duplicate-segment', 'duplicate source anchors must fail closed');
const plain = validateRawTranslationAlignment('یک ترجمهٔ متنی ساده', source);
assert.equal(plain.valid, true);
assert.equal(plain.verified, false);
assert.notEqual(translationSourceIdentity('same page'), translationSourceIdentity('same page '));
assert.notEqual(translationSourceIdentity('a:b'), translationSourceIdentity('a%3Ab'));
assert.equal(translationSourceIdentity(source), translationSourceIdentity(source));
const manager = translationJobs;
const runningSignal = manager.start({ id: 'translation-check-job', bookID: 'book-check', pageNumber: 21, totalParts: 2 });
assert.equal(runningSignal.aborted, false);
manager.progress('translation-check-job', 1);
assert.equal(manager.get('translation-check-job')?.completedParts, 1);
manager.complete('translation-check-job');
assert.equal(manager.get('translation-check-job')?.status, 'completed');
const cancelSignal = manager.start({ id: 'translation-check-cancel', bookID: 'book-check', pageNumber: 22, totalParts: 2 });
manager.cancel('translation-check-cancel');
assert.equal(cancelSignal.aborted, true);
manager.progress('translation-check-cancel', 2);
manager.complete('translation-check-cancel');
assert.equal(manager.get('translation-check-cancel')?.status, 'cancelled');
assert.equal(manager.get('translation-check-cancel')?.completedParts, 0);
for (let index = 0; index < 60; index += 1) {
  const id = 'translation-history-' + index;
  manager.start({ id, bookID: 'book-check', pageNumber: index + 1, totalParts: 1 });
  manager.complete(id);
}
assert.ok(manager.list().length <= 40);
assert.equal(translationBenchmarkFixtures.length, 3);
assert.equal(translationBenchmarkRubric.length, 8);
const benchmarkReport = createTranslationBenchmarkReport();
assert.equal(benchmarkReport.fixtureCount, 3);
assert.deepEqual(benchmarkReport.domainCounts, { philosophy: 1, technical: 1, general: 1 });
assert.equal(benchmarkReport.deterministicChecks, 'structure-markers-contamination-and-repetition');
assert.equal(benchmarkReport.semanticReview.status, 'pending-maintainer-review');
assert.equal(benchmarkReport.semanticReview.noQualityScoreClaimed, true);
assert.equal(benchmarkReport.semanticReview.reviewedFixtures, 0, 'automation must never count proposed translations as human-reviewed');
assert.deepEqual(benchmarkReport.semanticReview.pendingFixtureIDs, translationBenchmarkFixtures.map((fixture) => fixture.id));
assert.deepEqual(benchmarkReport.semanticReview.reviewDimensions, ['semantic-fidelity', 'readability', 'ambiguity-handling']);
assert.ok(benchmarkReport.semanticReview.reviewRecords.every((record) => record.status === 'pending'));

for (const fixture of translationBenchmarkFixtures) {
  const baseline = evaluateTranslationBenchmarkCandidate(fixture, fixture.proposedPersianReference);
  assert.equal(baseline.passed, true, fixture.id + ' proposed baseline must satisfy its deterministic contract');
  assert.equal(baseline.deterministicOnly, true);
  assert.equal(baseline.semanticReviewRequired, true);
}

const philosophyFixture = translationBenchmarkFixtures.find((fixture) => fixture.id === 'rawls-preface-justice-theory');
assert.ok(philosophyFixture, 'the Rawls page-21 preface fixture must be present');
assert.ok(philosophyFixture.source.startsWith('The section headings, the remarks that preface each chapter'));
assert.ok(philosophyFixture.source.includes('considered judgments'));
assert.ok(philosophyFixture.source.includes('especially of utilitarianism'));
assert.ok(philosophyFixture.forbiddenTargetMeaningChecks?.includes('اینترنت'));

const emptyCandidate = evaluateTranslationBenchmarkCandidate(philosophyFixture, '   ');
assert.deepEqual(emptyCandidate.findings.map((finding) => finding.code), ['empty-output'], 'empty output should report only its root cause');

const negationRegression = evaluateTranslationBenchmarkCandidate(
  philosophyFixture,
  philosophyFixture.proposedPersianReference.replace('به این معنا نیست', 'این یعنی'),
);
assert.ok(negationRegression.findings.some((finding) => finding.code === 'missing-meaning-marker'), 'a reversed negation must be flagged');

const qualifierRegression = evaluateTranslationBenchmarkCandidate(
  philosophyFixture,
  philosophyFixture.proposedPersianReference.replace('صرفاً کاربردی', 'کاربردی'),
);
assert.ok(qualifierRegression.findings.some((finding) => finding.code === 'missing-meaning-marker'), 'a dropped qualifier must be flagged');

const referenceNumberRegression = evaluateTranslationBenchmarkCandidate(
  philosophyFixture,
  philosophyFixture.proposedPersianReference.replace('بند ۹', 'بند ۱۰'),
);
assert.ok(referenceNumberRegression.findings.some((finding) => finding.code === 'missing-meaning-marker'), 'changed section references must be flagged');
const rawlsSentences = philosophyFixture.proposedPersianReference.split(/(?<=[.!؟?])\s+/u);
const omittedSentence = evaluateTranslationBenchmarkCandidate(
  philosophyFixture,
  rawlsSentences.slice(1).join(' '),
);
assert.ok(omittedSentence.findings.some((finding) => finding.code === 'sentence-count'), 'omitted sentences must be flagged');


const paragraphRegression = evaluateTranslationBenchmarkCandidate(
  philosophyFixture,
  philosophyFixture.proposedPersianReference.replace(/\n\s*\n/g, ' '),
);
assert.ok(paragraphRegression.findings.some((finding) => finding.code === 'paragraph-count'), 'collapsed paragraph boundaries must be flagged');

const terminologyRegression = evaluateTranslationBenchmarkCandidate(
  philosophyFixture,
  philosophyFixture.proposedPersianReference.replace('نظریهٔ محتوایی', 'نظریه'),
);
assert.ok(terminologyRegression.findings.some((finding) => finding.code === 'missing-terminology'), 'a missing preferred glossary equivalent must be flagged');

const unrelatedWrongSource = evaluateTranslationBenchmarkCandidate(
  philosophyFixture,
  'در ارائه نظریه عدالت، سعی کردم عدالت اینترنتی را توضیح دهم.',
);
assert.ok(unrelatedWrongSource.findings.some((finding) => finding.code === 'forbidden-target-content'), 'known unrelated/wrong-source content must be flagged');
assert.ok(unrelatedWrongSource.findings.some((finding) => finding.code === 'missing-meaning-marker'), 'wrong-source output must also fail the expected proposition markers');

const firstRawlsSentence = philosophyFixture.proposedPersianReference.split(/(?<=[.!؟?])\s+/u)[0];
const repeatedSentence = evaluateTranslationBenchmarkCandidate(
  philosophyFixture,
  philosophyFixture.proposedPersianReference.replace(firstRawlsSentence, firstRawlsSentence + ' ' + firstRawlsSentence),
);
assert.ok(repeatedSentence.findings.some((finding) => finding.code === 'repeated-sentence'), 'verbatim sentence loops must be flagged');

const firstRawlsParagraph = philosophyFixture.proposedPersianReference.split(/\n\s*\n/)[0];
const repeatedParagraph = evaluateTranslationBenchmarkCandidate(
  philosophyFixture,
  philosophyFixture.proposedPersianReference + '\n\n' + firstRawlsParagraph,
);
assert.ok(repeatedParagraph.findings.some((finding) => finding.code === 'repeated-paragraph'), 'verbatim paragraph loops must be flagged');

for (const fixture of translationBenchmarkFixtures) {
  assert.equal(fixture.proposedPersianReference.split(/\n\s*\n/).length, fixture.source.split(/\n\s*\n/).length);
  assert.equal(fixture.reviewStatus, 'maintainer-review-required');
  for (const marker of fixture.requiredMeaningChecks) assert.ok(fixture.source.includes(marker));
  for (const marker of fixture.requiredTargetMeaningChecks) assert.ok(fixture.proposedPersianReference.includes(marker), fixture.id + ' must preserve target-language meaning marker: ' + marker);
  for (const term of fixture.terminology) {
    assert.ok(fixture.source.toLocaleLowerCase().includes(term.source.toLocaleLowerCase()));
    assert.ok(fixture.proposedPersianReference.includes(term.preferred));
  }
}
const readerSource = await readFile(new URL('../src/features/shelf/components/ShelfPDFReader.tsx', import.meta.url), 'utf8');
const companionSource = await readFile(new URL('../src/features/shelf/components/ShelfTranslationPanel.tsx', import.meta.url), 'utf8');
const panelStyles = await readFile(new URL('../src/features/shelf/components/ShelfTranslationPanel.css', import.meta.url), 'utf8');
const readerStyles = await readFile(new URL('../src/features/shelf/components/ShelfPDFReader.css', import.meta.url), 'utf8');
// Structural assertions are a last resort for UI wiring that has no isolated pure helper.
// Compacting whitespace makes these contracts insensitive to ordinary formatting changes;
// behavior itself is exercised above through the translation and job-manager APIs.
const compactSource = (value) => value.replace(/\s+/g, '');
const compactReaderSource = compactSource(readerSource);
const compactReaderPageSource = compactSource(readerPageSource);
const compactCompanionSource = compactSource(companionSource);
const compactPanelStyles = compactSource(panelStyles);
const compactReaderStyles = compactSource(readerStyles);

assert.ok(compactReaderSource.includes("onOpenFocusTool:(tool:'search'|'translate',initialText?:string)=>void;"), 'Focus Mode must accept the translate tool as a supported action');
assert.ok(compactReaderSource.includes("onOpenFocusTool('translate',pending.quote)"), 'the Focus Mode selection card must open quick translation with the selected passage');
assert.ok(compactReaderSource.includes(compactSource('aria-label="Translate selected passage"')), 'the selected-passage translation action must be accessible by name');
assert.ok(compactReaderPageSource.includes("typeFocusTool='search'|'translate'|null;"), 'the page-level Focus tool state must support translation');
assert.ok(compactReaderPageSource.includes("{tool&&(focused||tool==='search')&&<section"), 'the quick tool panel must render translation while Focus Mode is active');
assert.ok(compactReaderSource.includes('translationJobs.subscribe(setTranslationJobSnapshots)'));
assert.ok(compactReaderSource.includes("requestTranslation(currentPageText,'page',signal,jobID)"));
const pageTranslationEffect = readerSource.match(
  /useEffect\(\(\)\s*=>\s*\{\s*if\s*\(!translationOpen\s*\|\|\s*!currentPageText\.trim\(\)\s*\|\|\s*!pdf\s*\|\|\s*!translationModel\)\s*return;[\s\S]*?\n\s*\},\s*\[([^\]]+)\]\s*\);/,
);
assert.ok(pageTranslationEffect, 'the page translation effect must remain discoverable as a focused lifecycle block');
assert.match(pageTranslationEffect[1], /translationOpen/, 'opening the companion after mount must re-run the page effect');
assert.match(pageTranslationEffect[1], /currentPageTranslationKey/, 'page changes and exact-source changes must re-run the page effect');
assert.ok(compactReaderSource.includes('translationSourceIdentity(currentPageText)'));
assert.ok(compactReaderSource.includes('constpageKey=currentPageTranslationKey;'), 'learning-analysis cache must share the exact page/source identity');
assert.ok(compactReaderSource.includes('currentPageTranslationKeyRef.current!==pageKey'), 'late learning-analysis results must not update a different page');
assert.ok(compactReaderSource.includes('learningAnalysisSequenceRef.current===requestSequence'), 'late learning-analysis results must not clear a newer request state');
assert.ok(compactReaderSource.includes('learningAnalysisSequenceRef.current!==requestSequence'), 'superseded analysis must not restore stale page data or cache entries');
assert.ok(compactReaderSource.includes('learningAnalysisSequenceRef.current+=1'), 'refresh must invalidate in-flight learning analysis for the same page key');
assert.ok(compactReaderSource.includes('pageLearningCache.current.delete(`${currentPageTranslationKey}:grammar`)'), 'refresh must invalidate grammar analysis for the current source');
assert.ok(compactReaderSource.includes('translationJobs.cancel(job.id)'), 'refresh must cancel every stale in-flight page translation');
assert.ok(compactReaderSource.includes('translationPageJobByKey.current.set(key,jobID)'), 'each page request must own an independent job identity');
assert.ok(compactReaderSource.includes('translationPageJobByKey.current.get(key)!==jobID'), 'a late same-page job must not overwrite or clear its replacement');
assert.ok(compactReaderSource.includes('!signal?.aborted'), 'aborted streams must not publish progress or partial translation UI');
assert.ok(compactReaderSource.includes('cancelledPageJobIDs.has(jobID)'), 'refresh must clear job identity for every cancelled page request');
assert.ok(compactReaderSource.includes('chunkCachePrefixes.some((prefix)=>key.startsWith(prefix))'), 'refresh must evict cached page, grammar and IELTS chunks for the exact source');
assert.ok(compactReaderSource.includes('`${currentPageTranslationKey}:word:${normalizeTranslationMatch(word)}`'), 'word explanations must be cached against the exact page source');
assert.ok(compactReaderSource.includes('normalizeReaderSelectionText'));
assert.ok(compactCompanionSource.includes('dir={targetLanguage'));
assert.ok(compactCompanionSource.includes('lang={targetLanguage}'), 'the companion must expose the selected language semantically');
assert.ok(compactCompanionSource.includes('splitMixedDirectionText(value)'), 'embedded LTR words and Western numerals must use the tested bidi splitter');
assert.ok(compactCompanionSource.includes('className="shelf-translation-panel__header"') && compactCompanionSource.includes('className="shelf-translation-panel__actions"'), 'RTL header and control groups must remain explicit flex regions');
assert.ok(compactPanelStyles.includes('.shelf-translation-panel__actions{display:flex;'), 'header controls must retain a flex layout in RTL');
assert.ok(compactPanelStyles.includes('.shelf-translation-panel[dir="rtl"].shelf-translation-panel__mode-menubutton'), 'mode-menu labels must align correctly in RTL');
assert.ok(compactReaderStyles.includes('user-select:text'), 'PDF text must remain selectable');
assert.ok(compactReaderStyles.includes('.shelf-pdf-reader__word-hover{') && compactReaderStyles.includes('pointer-events:none'), 'word hover overlays must not intercept PDF selection');
assert.ok(compactReaderStyles.includes('::selection') && compactReaderStyles.includes('::highlight(idios-shelf-word-hover)'), 'native selection and word hover must retain separate rendering paths');
assert.ok(compactCompanionSource.includes('onStopTranslation'));
assert.ok(compactPanelStyles.includes('@media(prefers-reduced-motion:reduce)'), 'the companion must respect reduced-motion preferences');
assert.ok(compactPanelStyles.includes('@media(max-width:520px)'), 'the companion must have a narrow viewport layout');
assert.ok(compactPanelStyles.includes('.shelf-translation-panel[lang="fa"]') && compactPanelStyles.includes('.shelf-translation-panel[lang="ar"]'), 'Persian and Arabic typography must be explicit');
assert.ok(compactPanelStyles.includes('unicode-bidi:isolate'), 'embedded LTR runs must be isolated from surrounding RTL prose');
const hoverRules = [...panelStyles.matchAll(/\.shelf-translation-panel__linked-segment:hover\s*\{([^}]*)\}/g)];
assert.ok(hoverRules.length > 0 && !/box-shadow\s*:\s*0\s+0\s+0\s+2px/i.test(hoverRules.at(-1)[1]), 'linked-term hover must not add the previous blue glow');
assert.ok(compactReaderStyles.includes('background:rgb(25119136/36%)'), 'PDF word hover must use a restrained warm highlight');
assert.ok(compactReaderStyles.includes('background:rgb(58118238/38%)'), 'native text selection must remain visually distinct from word hover');

console.log('Translation benchmark report:', JSON.stringify(benchmarkReport));
console.log('Reader translation checks passed.');
