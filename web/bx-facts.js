/**
 * bx-facts.js — a row of facts (the middle-dot sweep, 2026-12-20): two facts
 * shown side by side are two elements, never one string with a separator
 * glyph between them.
 *
 *   .bx-facts       an inline flex row: its children sit on the line it is
 *                   on, on one baseline, a gap of three grid steps (12px)
 *                   apart. Nothing is drawn between them. Each child keeps
 *                   to one line and ellipsizes when the row is narrower than
 *                   its facts (min-width: 0), the last ones first, as the
 *                   end of one joined string gave way; so the row never
 *                   grows wider or taller than the line that held it.
 *   .bx-facts.wrap  the same row where the line may wrap: a fact that does
 *                   not fit goes to the next line whole, and a long one
 *                   breaks anywhere; nothing is clipped there (a control's
 *                   focus ring inside a fact shows whole). In a row that
 *                   ellipsizes, a control is a fact itself, never inside one.
 *
 *   html`<span class="bx-facts"><span>${who}</span><span>${when}</span></span>`
 *
 * Documents get the rules from /vendor/theme.css (between its bx-facts
 * markers). A shadow root can't see a document's sheet, so the same rules are
 * here as a string — lit: `unsafeCSS(factsCssText)` in the component's styles
 * (hack/facts-css.test.mjs keeps the two identical). Dependency-free.
 */

export const factsCssText = `
.bx-facts { display: inline-flex; align-items: baseline; gap: 0 calc(3 * var(--bx-grid, 4px)); min-width: 0; max-width: 100%; white-space: nowrap; }
.bx-facts > * { flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.bx-facts > * + * { flex-shrink: 1000; }
.bx-facts.wrap { flex-wrap: wrap; white-space: normal; }
.bx-facts.wrap > * { white-space: normal; overflow: visible; overflow-wrap: anywhere; }
`;
