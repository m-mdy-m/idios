export type TranslationBenchmarkFixture = {
  id: string;
  domain: 'philosophy' | 'technical' | 'general';
  reviewStatus: 'maintainer-review-required';
  source: string;
  proposedPersianReference: string;
  terminology: Array<{ source: string; preferred: string }>;
  requiredMeaningChecks: string[];
  requiredTargetMeaningChecks: string[];
  /** Fixture-specific contamination markers that are known to be unrelated to this source. */
  forbiddenTargetMeaningChecks?: string[];
};

/**
 * Deterministic reference fixtures. Persian references are proposed baselines for
 * maintainer review, not claims of independently peer-reviewed gold translations.
 */
export const translationBenchmarkFixtures: TranslationBenchmarkFixture[] = [
  {
    id: 'rawls-preface-justice-theory',
    domain: 'philosophy',
    reviewStatus: 'maintainer-review-required',
    source: [
      'The section headings, the remarks that preface each chapter, and the index will guide the reader to the contents of the book. It seems superfluous to comment on this except to say that I have avoided extensive methodological discussions. There is a brief consideration of the nature of moral theory in §9, and of justification in §4 and §87. A short digression on the meaning of “good” is found in §62. Occasionally there are methodological comments and asides, but for the most part I try to work out a substantive theory of justice. Comparisons and contrasts with other theories, and criticisms thereof now and then, especially of utilitarianism, are viewed as means to this end.',
      'By not including most of Chapters IV–VIII in the more basic parts of the book, I do not mean to suggest that these chapters are peripheral, or merely applications. Rather, I believe that an important test of a theory of justice is how well it introduces order and system into our considered judgments over a wide range of questions. Therefore the topics of these chapters need to be taken up, and the conclusions reached modify in turn the view proposed. But in this regard the reader is more free to follow his preferences and to look at the problems which most concern him.',
    ].join('\n\n'),
    proposedPersianReference: [
      'عنوان بخش‌ها، یادداشت‌هایی که در آغاز هر فصل آمده‌اند و نمایهٔ کتاب، خواننده را در یافتن مطالب آن راهنمایی می‌کنند. جز این‌که بگویم از بحث‌های مفصل روش‌شناختی پرهیز کرده‌ام، توضیح بیشتری در این باره لازم به نظر نمی‌رسد. در بند ۹، ماهیت نظریهٔ اخلاقی را به‌اختصار بررسی کرده‌ام و در بندهای ۴ و ۸۷ به مسئلهٔ توجیه پرداخته‌ام. در بند ۶۲ نیز بحث کوتاهی دربارهٔ معنای «خوب» آمده است. گاه ملاحظات و توضیحات روش‌شناختی پراکنده‌ای مطرح می‌کنم، اما در بیشتر موارد می‌کوشم نظریهٔ محتواییِ عدالت را بپرورانم. مقایسهٔ این نظریه با نظریه‌های دیگر، بررسی تفاوت‌هایشان و نقد گهگاه آن‌ها، به‌ویژه فایده‌گرایی، را وسیله‌ای در خدمت همین هدف می‌دانم.',
      'این‌که بیشتر مطالب فصل‌های چهارم تا هشتم را در بخش‌های بنیادی‌تر کتاب نیاورده‌ام، به این معنا نیست که این فصل‌ها حاشیه‌ای یا صرفاً کاربردی‌اند. برعکس، معتقدم یکی از آزمون‌های مهم هر نظریهٔ عدالت این است که تا چه اندازه می‌تواند به داوری‌های سنجیدهٔ ما دربارهٔ طیف گسترده‌ای از مسائل، نظم و ساختار ببخشد. بنابراین باید به موضوعات این فصل‌ها نیز پرداخت؛ نتایجی هم که از این بررسی‌ها به دست می‌آیند، به نوبهٔ خود دیدگاه پیشنهادی را اصلاح می‌کنند. بااین‌حال، از این نظر، خواننده آزادی بیشتری دارد که مطابق ترجیحات خود پیش برود و به مسائلی بپردازد که برای او اهمیت بیشتری دارند.',
    ].join('\n\n'),
    terminology: [
      { source: 'substantive theory', preferred: 'نظریهٔ محتوایی' },
      { source: 'utilitarianism', preferred: 'فایده‌گرایی' },
      { source: 'considered judgments', preferred: 'داوری‌های سنجیده' },
      { source: 'peripheral', preferred: 'حاشیه‌ای' },
      { source: 'merely applications', preferred: 'صرفاً کاربردی' },
    ],
    requiredMeaningChecks: ['methodological discussions', 'not mean', 'peripheral', 'merely applications', 'modify in turn'],
    requiredTargetMeaningChecks: [
      'به این معنا نیست',
      'حاشیه‌ای',
      'صرفاً کاربردی',
      'به نوبهٔ خود دیدگاه پیشنهادی را اصلاح می‌کنند',
      'بند ۹',
      'بندهای ۴ و ۸۷',
      'بند ۶۲',
    ],
    // These are specific known wrong-source/addition signals from the reported Rawls regression.
    forbiddenTargetMeaningChecks: ['در ارائه نظریه عدالت', 'اینترنت'],
  },
  {
    id: 'technical-transaction-invariants',
    domain: 'technical',
    reviewStatus: 'maintainer-review-required',
    source: 'A transaction must either commit all of its changes or leave the system unchanged. If validation fails, the operation must not partially update the index, even when the cache contains an older value.',
    proposedPersianReference: 'یک تراکنش باید یا همهٔ تغییرات خود را ثبت نهایی کند یا سیستم را بدون تغییر باقی بگذارد. اگر اعتبارسنجی شکست بخورد، عملیات نباید حتی در صورتی که حافظهٔ نهان مقدار قدیمی‌تری دارد، نمایه را به‌طور ناقص به‌روزرسانی کند.',
    terminology: [
      { source: 'transaction', preferred: 'تراکنش' },
      { source: 'commit', preferred: 'ثبت نهایی' },
      { source: 'validation', preferred: 'اعتبارسنجی' },
      { source: 'index', preferred: 'نمایه' },
      { source: 'cache', preferred: 'حافظهٔ نهان' },
    ],
    requiredMeaningChecks: ['must either', 'or leave', 'If validation fails', 'must not partially update'],
    requiredTargetMeaningChecks: ['یا همهٔ تغییرات خود را ثبت نهایی کند یا سیستم را بدون تغییر باقی بگذارد', 'اگر اعتبارسنجی شکست بخورد', 'نباید', 'به‌طور ناقص به‌روزرسانی کند'],
  },
  {
    id: 'general-qualified-claim',
    domain: 'general',
    reviewStatus: 'maintainer-review-required',
    source: 'Although the first explanation is plausible, the available evidence does not establish that it is correct. A second possibility should remain open until the missing measurements are collected.',
    proposedPersianReference: 'هرچند توضیح نخست معقول به نظر می‌رسد، شواهد موجود درستی آن را ثابت نمی‌کنند. تا زمانی که اندازه‌گیری‌هایِ انجام‌نشده گردآوری نشده‌اند، باید احتمال دوم را نیز همچنان در نظر داشت.',
    terminology: [],
    requiredMeaningChecks: ['Although', 'does not establish', 'should remain open', 'until'],
    requiredTargetMeaningChecks: ['هرچند', 'درستی آن را ثابت نمی‌کنند', 'باید احتمال دوم را نیز همچنان در نظر داشت', 'تا زمانی که']
  },
];

export const translationBenchmarkRubric = [
  'Meaning and proposition fidelity: preserve who did what, conditions, comparisons and causal relations.',
  'Negation and qualification: never drop or reverse not, only, merely, although, unless, may, or similar operators.',
  'Completeness: every sentence and paragraph is represented; no source claim is silently omitted.',
  'Terminology consistency: use the same preferred equivalent when a book-specific term retains the same sense.',
  'Persian readability: natural syntax and idiom without flattening technical or philosophical distinctions.',
  'No additions: do not insert explanations, context or claims into the translated passage.',
  'Ambiguity handling: preserve genuine source ambiguity instead of silently resolving it or inventing context.',
  'Review record: record semantic fidelity, readability and ambiguity handling separately with a named reviewer and review date.',
] as const;

export type TranslationBenchmarkReviewOutcome = 'accepted' | 'revision-required' | 'rejected';

export type TranslationBenchmarkReviewRecord =
  | { fixtureID: string; status: 'pending' }
  | {
      fixtureID: string;
      status: 'reviewed';
      reviewer: string;
      reviewedAt: string;
      semanticFidelity: TranslationBenchmarkReviewOutcome;
      readability: TranslationBenchmarkReviewOutcome;
      ambiguityHandling: TranslationBenchmarkReviewOutcome;
      notes: string;
    };

/**
 * Human-review records are intentionally pending until a subject-aware person
 * records their own assessment. Automated checks must never promote a fixture.
 */
export const translationBenchmarkReviewRecords: TranslationBenchmarkReviewRecord[] =
  translationBenchmarkFixtures.map((fixture) => ({ fixtureID: fixture.id, status: 'pending' }));

export const translationBenchmarkReviewDimensions = [
  'semantic-fidelity',
  'readability',
  'ambiguity-handling',
] as const;

export type TranslationBenchmarkReport = {
  fixtureCount: number;
  domainCounts: Record<TranslationBenchmarkFixture['domain'], number>;
  deterministicChecks: 'structure-markers-contamination-and-repetition';
  semanticReview: {
    status: 'pending-maintainer-review' | 'review-recorded';
    reviewedFixtures: number;
    pendingFixtureIDs: string[];
    reviewRecords: TranslationBenchmarkReviewRecord[];
    reviewDimensions: typeof translationBenchmarkReviewDimensions;
    noQualityScoreClaimed: true;
  };
};

/** A reproducible report which keeps deterministic checks separate from human review. */
export function createTranslationBenchmarkReport(): TranslationBenchmarkReport {
  const domainCounts = { philosophy: 0, technical: 0, general: 0 };
  for (const fixture of translationBenchmarkFixtures) domainCounts[fixture.domain] += 1;

  const reviewRecords = translationBenchmarkReviewRecords.map((record) => ({ ...record }));
  const pendingRecords = reviewRecords.filter((record) => record.status === 'pending');
  const reviewedFixtures = reviewRecords.length - pendingRecords.length;

  return {
    fixtureCount: translationBenchmarkFixtures.length,
    domainCounts,
    deterministicChecks: 'structure-markers-contamination-and-repetition',
    semanticReview: {
      status: pendingRecords.length > 0 ? 'pending-maintainer-review' : 'review-recorded',
      reviewedFixtures,
      pendingFixtureIDs: pendingRecords.map((record) => record.fixtureID),
      reviewRecords,
      reviewDimensions: translationBenchmarkReviewDimensions,
      noQualityScoreClaimed: true,
    },
  };
}

export type TranslationBenchmarkFinding = {
  code:
    | 'empty-output'
    | 'paragraph-count'
    | 'sentence-count'
    | 'missing-meaning-marker'
    | 'missing-terminology'
    | 'forbidden-target-content'
    | 'repeated-sentence'
    | 'repeated-paragraph';
  detail: string;
};

export type TranslationBenchmarkEvaluation = {
  fixtureID: string;
  passed: boolean;
  findings: TranslationBenchmarkFinding[];
  deterministicOnly: true;
  semanticReviewRequired: true;
};

/** Normalize common Persian/Arabic spelling and spacing variants for marker checks. */
function normalizeBenchmarkTargetText(value: string): string {
  return value
    .normalize('NFKC')
    .replace(/[يى]/g, 'ی')
    .replace(/ك/g, 'ک')
    .replace(/[\u064B-\u065F\u0670\u0640]/g, '')
    .replace(/\u200C/g, '')
    .replace(/[^\p{L}\p{N}]+/gu, ' ')
    .trim()
    .replace(/\s+/g, ' ');
}

function findRepeatedSegments(value: string, separator: RegExp, minimumLength: number) {
  const segments = new Map<string, { text: string; count: number }>();
  for (const rawSegment of value.split(separator)) {
    const text = rawSegment.trim();
    const normalized = normalizeBenchmarkTargetText(text);
    if ([...normalized].length < minimumLength) continue;
    const existing = segments.get(normalized);
    segments.set(normalized, { text: existing?.text ?? text, count: (existing?.count ?? 0) + 1 });
  }
  return [...segments.values()].filter((segment) => segment.count > 1);
}

function countBenchmarkSentences(value: string): number {
  return value
    .split(/(?<=[.!?؟۔])\\s+/u)
    .map((sentence) => sentence.trim())
    .filter(Boolean).length;
}

/**
 * Apply deterministic checks to a candidate translation for a fixture.
 *
 * The gate catches known omissions, marker drift, fixture-specific contamination,
 * and verbatim repetition. It is not a semantic-equivalence score: passing output
 * still requires a subject-aware human review.
 */
export function evaluateTranslationBenchmarkCandidate(
  fixture: TranslationBenchmarkFixture,
  candidate: string,
): TranslationBenchmarkEvaluation {
  const output = candidate.trim();
  const findings: TranslationBenchmarkFinding[] = [];
  if (!output) {
    return {
      fixtureID: fixture.id,
      passed: false,
      findings: [{ code: 'empty-output', detail: 'The candidate translation is empty.' }],
      deterministicOnly: true,
      semanticReviewRequired: true,
    };
  }

  const normalizedOutput = normalizeBenchmarkTargetText(output);
  const expectedParagraphs = fixture.proposedPersianReference
    .trim()
    .split(/\n\s*\n/)
    .filter(Boolean).length;
  const actualParagraphs = output.split(/\n\s*\n/).filter(Boolean).length;
  if (actualParagraphs !== expectedParagraphs) {
    findings.push({
      code: 'paragraph-count',
      detail: `Expected ${expectedParagraphs} paragraphs, received ${actualParagraphs}.`,
    });
  }

  const expectedSentences = countBenchmarkSentences(fixture.proposedPersianReference);
  const actualSentences = countBenchmarkSentences(output);
  if (actualSentences !== expectedSentences) {
    findings.push({
      code: 'sentence-count',
      detail: `Expected ${expectedSentences} sentences, received ${actualSentences}.`,
    });
  }

  for (const marker of fixture.requiredTargetMeaningChecks) {
    if (!normalizedOutput.includes(normalizeBenchmarkTargetText(marker))) {
      findings.push({
        code: 'missing-meaning-marker',
        detail: `Missing required target-language marker: ${marker}`,
      });
    }
  }

  for (const term of fixture.terminology) {
    if (!normalizedOutput.includes(normalizeBenchmarkTargetText(term.preferred))) {
      findings.push({
        code: 'missing-terminology',
        detail: `Missing preferred equivalent for "${term.source}": ${term.preferred}`,
      });
    }
  }

  for (const marker of fixture.forbiddenTargetMeaningChecks ?? []) {
    if (normalizedOutput.includes(normalizeBenchmarkTargetText(marker))) {
      findings.push({
        code: 'forbidden-target-content',
        detail: `Contains fixture-specific unrelated content marker: ${marker}`,
      });
    }
  }

  for (const repeated of findRepeatedSegments(output, /\n\s*\n/u, 40)) {
    findings.push({
      code: 'repeated-paragraph',
      detail: `A paragraph is repeated ${repeated.count} times: ${repeated.text.slice(0, 120)}`,
    });
  }

  for (const repeated of findRepeatedSegments(output, /(?<=[.!?؟۔])\s+/u, 24)) {
    findings.push({
      code: 'repeated-sentence',
      detail: `A sentence is repeated ${repeated.count} times: ${repeated.text.slice(0, 120)}`,
    });
  }

  return {
    fixtureID: fixture.id,
    passed: findings.length === 0,
    findings,
    deterministicOnly: true,
    semanticReviewRequired: true,
  };
}
