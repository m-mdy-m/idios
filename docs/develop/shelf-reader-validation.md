# Shelf Reader manual validation

This checklist is the browser-level counterpart to the automated Reader checks. It covers behavior that source-level tests and a successful build cannot prove. Every item starts as **NOT RUN**; mark it **PASS** only after observing it in a real browser on the commit being validated.

## Preconditions

1. Build the current checkout with `make build`.
2. Start the built application with `make run-built`, or run `go run ./cmd/idios serve --no-open` from the repository root.
3. Open IDIOS in a desktop browser and connect or import a PDF in Shelf.
4. Configure an enabled AI provider and select an available translation model in the Reader.
5. Use a PDF with selectable text and more than one paragraph. Include a page with Latin terms, Western numerals and punctuation for the mixed-direction checks. A scanned or unusually large PDF is useful for the rendering checks.

Record the exact commit, browser/version, operating system, viewport, display scale and provider/model. Do not include API keys, access tokens or private book contents in the report.

## Automated checks

Run from `clients/web`:

```sh
node --experimental-strip-types scripts/check-reader-translation.mjs
node --experimental-strip-types scripts/check-pdf-render-quality.mjs
pnpm run build
pnpm run lint
```

The Web build also runs the two focused scripts, TypeScript project build and Vite production build. These checks do not replace the browser checklist below.

## Browser checklist

### 1. Companion visibility and job lifecycle

- [ ] **NOT RUN** — In Focus Mode, select a multi-sentence passage and click **Translate** in the selection card. Confirm the quick-translation panel opens without leaving the reading session, the exact selected text is prefilled, and the target-language selector and Translate action work. Press Escape and confirm only the panel closes while the focus session and timer remain active.
- [ ] **NOT RUN** — Open a PDF with the translation companion closed. Open the companion after the Reader has mounted and start a page translation. Confirm the page request starts without changing page or model settings.
- [ ] **NOT RUN** — While the translation is streaming, hide/close only the companion panel. Do not close the Reader. Wait for the request to finish, reopen the companion and confirm the same result and completed state are shown.
- [ ] **NOT RUN** — Repeat with a deliberately long page. Confirm hiding and reopening the panel does not start a second provider request or reset progress.
- [ ] **NOT RUN** — Navigate to another page while a request is active. Confirm late output from the previous page does not appear on the new page.

### 2. Explicit Stop and cancellation

- [ ] **NOT RUN** — Start a long translation and press **Stop** while tokens are still arriving. Confirm generation stops, progress reaches a terminal cancelled state and no further streamed text is appended.
- [ ] **NOT RUN** — After cancellation, start a fresh translation. Confirm the new job runs normally and is not blocked by the cancelled job.
- [ ] **NOT RUN** — Refresh the current page translation. Confirm stale page work is cancelled and a late response cannot repopulate the refreshed result.

### 3. Persian, Arabic and mixed-direction text

- [ ] **NOT RUN** — Select Persian. Confirm the companion exposes Persian language/direction semantics and that reading text, paragraphs, header controls and mode actions are laid out right-to-left.
- [ ] **NOT RUN** — Inspect a passage containing English terminology, Western numerals, parentheses, commas and page/section references. Confirm embedded left-to-right runs remain readable and punctuation stays with the intended phrase.
- [ ] **NOT RUN** — Repeat with Arabic.
- [ ] **NOT RUN** — Reduce the viewport to 520 CSS pixels or narrower. Confirm controls remain reachable, text does not force horizontal overflow and the panel remains usable.
- [ ] **NOT RUN** — Enable the operating system/browser reduced-motion preference and confirm panel transitions respect it.

### 4. PDF hover, selection and saved annotations

- [ ] **NOT RUN** — Hover a linked word or phrase in the PDF. Confirm its hover treatment is visible but does not capture pointer input or obstruct text selection.
- [ ] **NOT RUN** — Select a sentence that overlaps the previous hover target. Confirm the native selection remains selectable and visually distinct from the word-hover highlight.
- [ ] **NOT RUN** — Save the selected passage as a highlight and attach a note. Confirm the application reports success.
- [ ] **NOT RUN** — Close and reopen the same book/page. Confirm the saved highlight and note return at the correct passage without changing the PDF text.

### 5. PDF rendering quality

- [ ] **NOT RUN** — On a standard-DPI display, inspect small body text at normal zoom and at 125–150% zoom. Confirm glyphs are crisp and the page is not visibly blurred.
- [ ] **NOT RUN** — On a high-density display, inspect text sharpness and check that scrolling/zooming does not crop the canvas or misalign the selectable text layer.
- [ ] **NOT RUN** — Open a large page or scanned page. Confirm it renders without a blank canvas, tab crash or excessive memory growth; text should not be downsampled below its CSS-pixel size.

### 6. Source and result fidelity spot check

- [ ] **NOT RUN** — Translate a known passage with a clear page identity (the Rawls preface/page-21 fixture is suitable). Confirm the result follows the visible source rather than another passage or cached page.
- [ ] **NOT RUN** — Inspect the full result for dropped paragraphs, invented context and repeated sentences. Record any semantic issue even when deterministic checks pass.

## Result record

Use one status per item: **PASS**, **FAIL**, **BLOCKED** or **NOT RUN**.

| Field | Value |
|---|---|
| Commit SHA | NOT RUN |
| Date and time | NOT RUN |
| Operating system | NOT RUN |
| Browser and version | NOT RUN |
| Viewport and display scale | NOT RUN |
| Provider and model | NOT RUN |
| Overall result | NOT RUN |

For each failed or blocked item, record the checklist section, exact reproduction steps, expected behavior, observed behavior and relevant browser-console/network error. Keep private book text and credentials out of screenshots and logs.

## Completion rule

Issue #59 is not fully validated while any required browser item remains **NOT RUN** or **BLOCKED**. Passing the deterministic script, TypeScript build, Vite build, lint and CI proves the automated portion only; it does not prove browser behavior or semantic translation quality.
