/**
 * xb/card-grid.js — the grid of the xbin app's mobile screens (D348): how a
 * screen's width is cut into columns, how big a card of a span and a row
 * count is, and where each card of a screen goes. One description for every
 * drawer of it: the web editor (/vendor/bx-mobile-screen.js), the preview
 * host's card box (/vendor/xb/preview-host.js, `&card=`) and, written down in
 * docs/native.md §Mobile screens, the app. Pure and dependency-free, so
 * hack/card-grid.test.mjs runs it under node.
 *
 * All sizes are points (a CSS pixel at 1×):
 *   columns  cols = max(4, floor(width / 96)), down to an even number, at
 *            most 12 — 4 on a phone, 8 on an iPad in portrait, 12 wider;
 *            each column (width − 2·margin − (cols − 1)·gap) / cols wide
 *            (87.5 pt on a 390 pt phone, 93.5 on an 820 pt iPad)
 *   rows     44 pt, 1–8 to a card, or "auto" (a full-width card whose
 *            height follows its content, up to 8)
 *   gap      8 pt between columns and rows; margin 8 pt at the screen's edges
 *   card     span·col + (span − 1)·gap wide, rows·44 + (rows − 1)·gap tall:
 *            a 28 pt title bar (the app's chrome: the tile's name and its
 *            marks) over the body, whose content is inset 8 pt; corners 2 pt
 *   flow     in order, never reordered: each card takes the first place at
 *            or after the one before it (row by row, left to right) where
 *            its span and rows are free — holes stay holes (CSS grid's
 *            sparse auto-placement)
 */

export const GRID = Object.freeze({
  col: 96,       // the column a width is cut into (target width)
  row: 44,       // one row's height
  gap: 8,        // between columns and between rows
  margin: 8,     // at the screen's edges
  title: 28,     // the card's title bar
  inset: 8,      // the card body's padding
  radius: 2,     // the card's corners (Base Two)
  minCols: 4,
  maxCols: 12,
  maxSpan: 12,   // the manifest's bound (registry CardSpanMax)
  maxRows: 8,    // the manifest's bound (registry CardRowsMax)
  phone: 390,    // the editor's phone width (an iPhone's portrait points)
  ipad: 820,     // the editor's iPad width (an iPad Air in portrait)
});

const clamp = (v, lo, hi) => Math.max(lo, Math.min(hi, v));

/** colsFor(width) → how many columns a screen of that width has. */
export function colsFor(width) {
  const n = Math.max(GRID.minCols, Math.floor((Number(width) || 0) / GRID.col));
  return clamp(n - (n % 2), GRID.minCols, GRID.maxCols);
}

/** colWidth(width) → one column's width on a screen of that width. */
export function colWidth(width) {
  const cols = colsFor(width);
  return (width - 2 * GRID.margin - (cols - 1) * GRID.gap) / cols;
}

/** spanWidth(span, width) → a card's width: span columns and the gaps between them. */
export function spanWidth(span, width) {
  const s = clamp(Math.round(span) || 1, 1, colsFor(width));
  return s * colWidth(width) + (s - 1) * GRID.gap;
}

/** rowsHeight(rows) → a card's height: rows of 44 and the gaps between them. */
export const rowsHeight = (rows) => {
  const r = clamp(Math.round(rows) || 1, 1, GRID.maxRows);
  return r * GRID.row + (r - 1) * GRID.gap;
};

/** rowsFor(px) → the rows a card needs to be at least px tall (1–8). */
export const rowsFor = (px) => clamp(Math.ceil(((Number(px) || 0) + GRID.gap) / (GRID.row + GRID.gap)), 1, GRID.maxRows);

/** autoRows(contentPx) → the rows of an "auto" card whose body content is contentPx tall. */
export const autoRows = (contentPx) => rowsFor(GRID.title + 2 * GRID.inset + Math.max(0, Number(contentPx) || 0));

/** validRows(v) → v as a row count (1–8) or 'auto'; null when it is neither. */
export function validRows(v) {
  if (v === 'auto') return 'auto';
  const n = Number(v);
  return Number.isInteger(n) && n >= 1 && n <= GRID.maxRows ? n : null;
}
/** validSpan(v) → v as a span (1–12), or null. */
export function validSpan(v) {
  const n = Number(v);
  return Number.isInteger(n) && n >= 1 && n <= GRID.maxSpan ? n : null;
}

/** parseCard('2x3' | '4xauto') → {span, rows} or null (the preview host's &card=). */
export function parseCard(s) {
  const m = /^(\d{1,2})x(\d|auto)$/.exec(String(s ?? ''));
  if (!m) return null;
  const span = validSpan(m[1]), rows = validRows(m[2] === 'auto' ? 'auto' : Number(m[2]));
  return span && rows ? { span, rows } : null;
}
/** cardParam({span, rows}) → '2x3' (the inverse of parseCard). */
export const cardParam = (c) => `${c.span}x${c.rows}`;

/** widgetSizeOf(span) → the size class an app before cards tells a widget: span ≤ 2 small, wider wide. */
export const widgetSizeOf = (span) => (span <= 2 ? 'small' : 'wide');

/**
 * cardBox({span, rows}, width, autoPx?) → the card's box on a screen that
 * wide: {span, rows, w, h, bodyW, bodyH, innerW, innerH}. span is clamped
 * to the screen's columns; rows 'auto' takes the whole width and the rows
 * autoPx of body content needs (3 while unknown).
 */
export function cardBox(card, width, autoPx = null) {
  const cols = colsFor(width);
  const auto = card?.rows === 'auto';
  const span = auto ? cols : clamp(validSpan(card?.span) ?? 2, 1, cols);
  const rows = auto ? (autoPx == null ? 3 : autoRows(autoPx)) : (validRows(card?.rows) ?? 2);
  const w = spanWidth(span, width), h = rowsHeight(rows);
  return { span, rows, w, h, bodyW: w, bodyH: h - GRID.title, innerW: w - 2 * GRID.inset, innerH: h - GRID.title - 2 * GRID.inset };
}

/**
 * flow(cards, cols) → [{col, row, span, rows}] for cards [{span, rows}] (rows
 * a number: an "auto" card's resolved rows), in their order: each card goes
 * to the first place at or after the previous card's start — scanning right
 * along a row, then the next row from its left — where span columns and rows
 * rows are free. A span wider than the screen takes the whole width. Also
 * returns .height, the rows the screen uses.
 */
export function flow(cards, cols) {
  const taken = []; // taken[row] = Set of columns
  const free = (r, c, span, rows) => {
    if (c + span > cols) return false;
    for (let y = r; y < r + rows; y++) for (let x = c; x < c + span; x++) if (taken[y]?.has(x)) return false;
    return true;
  };
  let r = 0, c = 0, height = 0;
  const out = cards.map((card) => {
    const span = clamp(Math.round(card.span) || 1, 1, cols);
    const rows = clamp(Math.round(card.rows) || 1, 1, GRID.maxRows);
    while (!free(r, c, span, rows)) { c++; if (c + span > cols) { c = 0; r++; } }
    for (let y = r; y < r + rows; y++) { taken[y] ??= new Set(); for (let x = c; x < c + span; x++) taken[y].add(x); }
    const at = { col: c, row: r, span, rows };
    height = Math.max(height, r + rows);
    c += span;
    if (c >= cols) { c = 0; r++; }
    return at;
  });
  out.height = height;
  return out;
}

/** cellBox({col, row, span, rows}, width) → {x, y, w, h} in points from the screen's top-left (margins included). */
export function cellBox(at, width) {
  const cw = colWidth(width);
  return {
    x: GRID.margin + at.col * (cw + GRID.gap), y: GRID.margin + at.row * (GRID.row + GRID.gap),
    w: at.span * cw + (at.span - 1) * GRID.gap, h: rowsHeight(at.rows),
  };
}

/** screenHeight(rows) → the height a screen of that many used rows draws (margins included). */
export const screenHeight = (rows) => 2 * GRID.margin + (rows > 0 ? rows * GRID.row + (rows - 1) * GRID.gap : 0);

/** snapSpan(px, width) → the span a card dragged to px wide snaps to (1–cols). */
export function snapSpan(px, width) {
  return clamp(Math.round(((Number(px) || 0) + GRID.gap) / (colWidth(width) + GRID.gap)), 1, colsFor(width));
}
/** snapRows(px) → the rows a card dragged to px tall snaps to (1–8). */
export const snapRows = (px) => clamp(Math.round(((Number(px) || 0) + GRID.gap) / (GRID.row + GRID.gap)), 1, GRID.maxRows);
