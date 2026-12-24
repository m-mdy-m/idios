import assert from 'node:assert/strict';
import { getPDFRenderOutputScale } from '../src/features/shelf/model/pdf-render-quality.ts';

const budget = 12_000_000;

// Standard-DPI displays still get 2x supersampling instead of a 1x jagged raster.
assert.equal(getPDFRenderOutputScale(612, 792, 1, budget), 2);
assert.equal(getPDFRenderOutputScale(612, 792, 1.5, budget), 2);

// Dense displays can use 3x, but the ratio never exceeds the configured maximum.
assert.equal(getPDFRenderOutputScale(612, 792, 3, budget), 3);
assert.equal(getPDFRenderOutputScale(612, 792, 4, budget), 3);

// Large pages automatically reduce oversampling to stay within the raster budget.
const largePageRatio = getPDFRenderOutputScale(3000, 3000, 3, budget);
assert.ok(largePageRatio > 1 && largePageRatio < 2);
assert.ok(3000 * 3000 * largePageRatio * largePageRatio <= budget + 1);

// Extremely large pages remain at least native resolution rather than being downsampled.
assert.equal(getPDFRenderOutputScale(5000, 5000, 3, budget), 1);

// Invalid geometry falls back safely.
assert.equal(getPDFRenderOutputScale(0, 792, 2, budget), 1);
assert.equal(getPDFRenderOutputScale(612, Number.NaN, 2, budget), 1);

console.log('PDF render quality checks passed.');
