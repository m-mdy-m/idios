/**
 * Select a high-resolution backing-store scale for PDF.js canvas rendering.
 *
 * Text in PDFs is rasterized into the canvas, so rendering at CSS-pixel resolution
 * makes glyph edges visibly rough on ordinary displays. Supersample at 2x by
 * default, use up to 3x on dense displays, and reduce the factor for very large
 * pages to keep each page's backing store within the configured pixel budget.
 */
export function getPDFRenderOutputScale(
  viewportWidth: number,
  viewportHeight: number,
  devicePixelRatio: number,
  maxCanvasPixels: number,
): number {
  if (
    !Number.isFinite(viewportWidth) || viewportWidth <= 0 ||
    !Number.isFinite(viewportHeight) || viewportHeight <= 0 ||
    !Number.isFinite(maxCanvasPixels) || maxCanvasPixels <= 0
  ) {
    return 1;
  }

  const displayRatio = Number.isFinite(devicePixelRatio) && devicePixelRatio > 0
    ? devicePixelRatio
    : 1;
  const preferredRatio = Math.max(2, Math.min(3, displayRatio));
  const pagePixelBudgetRatio = Math.sqrt(maxCanvasPixels / (viewportWidth * viewportHeight));

  // Never render below the PDF's CSS-pixel dimensions: that would make large pages
  // softer than the source instead of merely reducing the supersampling benefit.
  return Math.max(1, Math.min(preferredRatio, pagePixelBudgetRatio));
}
