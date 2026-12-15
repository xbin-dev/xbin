/**
 * harness-css.js — the styles the two Coding agents sections add to the
 * settings window's (settings-css.js; D340): one table a section, a row a
 * coding agent on one line at desktop widths, each harness's rows (its
 * line, the notes under it, its details) in a <tbody> of its own so the
 * window's filter shows or hides them together; under 640 px of the
 * section, each harness a small block (the table's cells in a grid, each
 * labelled). The host is the size container, so the same rules hold in
 * the settings window, on /xbin/settings and in the admin console's tab.
 * Tokens only, Concrete Night's values as fallbacks.
 */

const F = {
  text: 'var(--bx-text, #E9EAF0)', muted: 'var(--bx-muted, #A3A6B6)', subtle: 'var(--bx-subtle, #8E91A2)', border: 'var(--bx-border, #33353F)',
  panel2: 'var(--bx-panel-2, #262730)', ok: 'var(--bx-ok, #A3CF5E)', warn: 'var(--bx-warn, #F2994A)', danger: 'var(--bx-danger, #FF7A7A)',
  info: 'var(--bx-info, #A9B4C6)', dangerBg: 'var(--bx-danger-bg, #3A2B32)', warnBg: 'var(--bx-warn-bg, #382F2C)', infoBg: 'var(--bx-info-bg, #30323B)',
  r: 'var(--bx-radius, 2px)', row: 'var(--bx-row, 28px)',
  meta: 'font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em);',
  mono: 'font-family: var(--bx-mono, ui-monospace, monospace); font-size: var(--bx-mono-size, 13px); letter-spacing: var(--bx-tracking-code, -0.025em);',
};

export const harnessCssText = `
/* (a page wider than the settings window, the admin console's: the columns stay near each other) */
:host { display: block; container-type: inline-size; max-width: 1040px; }
.vh { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
.muted { color: ${F.muted}; }
.ht { table-layout: auto; }
.ht th, .ht td { white-space: nowrap; }
.ht thead th { vertical-align: bottom; }
/* a hairline over each harness's line (each harness is a tbody of its own), none over the first */
.ht > tbody > tr.h > * { border-top: 1px solid ${F.border}; border-bottom: 0; }
.ht > tbody:first-of-type > tr.h > * { border-top: 0; }
.ht tr.h > th[scope=row] { font-weight: 600; text-align: left; padding: 6px 16px 6px 0; white-space: nowrap; }
.ht tr.h > * { height: ${F.row}; }
.ht .c-sw { width: 1%; padding-right: 12px; }
.ht .c-x { width: 1%; text-align: right; padding-right: 0; }
.ht .ver { ${F.mono} font-variant-numeric: tabular-nums; }
.ht .ver.none, .ht .unk { color: ${F.subtle}; font-family: inherit; font-size: inherit; letter-spacing: inherit; }
.ht .st { width: 1%; }
.ht .bxs-switch { min-height: 0; }
.ht tr.h .bxs-chip { vertical-align: middle; }
.ht th .nm-chip { margin-left: 8px; font-weight: 450; }
button.x { width: var(--bx-control-h, 28px); min-width: var(--bx-control-h, 28px); padding: 0; color: ${F.muted}; }
button.x bx-icon { transition: transform var(--bx-dur-ui, 120ms) var(--bx-ease-out, cubic-bezier(0.16, 1, 0.3, 1)); }
button.x[aria-expanded="true"] bx-icon { transform: rotate(180deg); }
button[aria-disabled="true"] { opacity: 0.5; cursor: default; }
/* the one element of a row's state: a button, or a glyph and its words */
.sw { display: inline-flex; align-items: center; gap: 6px; box-sizing: border-box; min-height: var(--bx-control-h, 28px); white-space: nowrap; vertical-align: middle; }
.sw.ok { color: ${F.ok}; }
.sw.ok span, .sw.bad span { color: ${F.text}; }
.sw.bad { color: ${F.danger}; }
.sw.work { padding: 0 8px; color: ${F.text}; background: ${F.panel2}; border: 1px solid ${F.border}; border-radius: ${F.r}; }
.sw.work bx-icon { color: ${F.muted}; }
.st-cell { display: inline-flex; align-items: center; gap: 8px; }
/* a harness the workspace doesn't show: dimmed, still managed */
tbody.off tr.h > th[scope=row], tbody.off tr.h > .ver, tbody.off tr.h > .src { color: ${F.subtle}; }
tbody.off tr.h .bxs-chip { color: ${F.subtle}; }
/* the lines under a row: a failure's reason, a check that couldn't read, whom Update changes */
.ht tr.note > td { padding-top: 0; white-space: normal; border-top: 0; }
.why { display: flex; align-items: flex-start; gap: 6px; ${F.meta} color: ${F.text}; overflow-wrap: anywhere; max-width: 96ch; }
.why bx-icon { flex: none; margin-top: 0; }
.why.bad bx-icon { color: ${F.danger}; }
.why.warn bx-icon { color: ${F.warn}; }
.why.info bx-icon { color: ${F.info}; }
.why.ok bx-icon { color: ${F.ok}; }
.why.older { max-width: none; margin: 0 0 8px; }
/* a row opened: its details under it, on the inset surface */
.ht tr.more > td { padding: 0 0 12px; white-space: normal; border-top: 0; }
/* contain: its tables' widths never widen the table it is in: what doesn't fit scrolls inside it */
.det { contain: inline-size; padding: 8px 12px 10px; background: ${F.panel2}; border: 1px solid ${F.border}; border-radius: ${F.r}; }
.det .bxs-table > tbody > tr > th { font-weight: 450; border-bottom: 0; border-top: 1px solid ${F.border}; padding: 6px 16px 6px 0; height: ${F.row}; }
.det .bxs-table > tbody > tr:first-child > th { border-top: 0; }
.det h4 { margin: 0 0 4px; font-weight: 600; font-size: inherit; }
.det .scroll-x { overflow-x: auto; }
.det table.bxs-table th, .det table.bxs-table td { white-space: nowrap; }
.det table.bxs-table th .sub { display: block; ${F.meta} ${F.mono} color: ${F.muted}; font-weight: 450; }
.det table.bxs-table td.act { text-align: right; }
.det tr.cur > * { font-weight: 600; }
.det .bxs-note { margin: 8px 0 0; }
.det.two { display: flex; flex-direction: column; gap: 12px; }
.det.two > section + section { padding-top: 10px; border-top: 1px solid ${F.border}; }
.dflt { grid-template-columns: minmax(0, 1fr) minmax(min(300px, 45%), max-content); column-gap: 24px; }
.dflt > .bxs-row { min-height: 0; padding: 6px 0; }
.dflt > .bxs-row:first-child { border-top: 0; }
.ht .c-dflt, .ht .c-mine { width: 1%; text-align: center; padding-right: 16px; }
.ht td.c-dflt input { vertical-align: middle; }
.ht.p tr.note > td { padding-left: 0; }
.ht.p tbody.off tr.h > th[scope=row], .ht.p tbody.off tr.h .off-why { color: ${F.subtle}; }
.sg td.act > * + * { margin-left: 6px; }
.sg input.rename { width: 240px; }
.banner { display: flex; align-items: flex-start; gap: 8px; margin: 0 0 8px; padding: 8px 12px; border-radius: ${F.r}; overflow-wrap: anywhere; }
.banner.warn { background: ${F.warnBg}; }
.banner.warn bx-icon { color: ${F.warn}; }
.banner.bad { background: ${F.dangerBg}; }
.banner.bad bx-icon { color: ${F.danger}; }
.banner.info { background: ${F.infoBg}; }
.banner.info bx-icon { color: ${F.info}; }
.banner bx-icon { flex: none; margin-top: 1px; }
.banner span { flex: 1; min-width: 0; }

@container (max-width: 640px) {
  .ht, .ht > tbody { display: block; }
  .ht > thead { display: none; }
  .ht tbody + tbody { border-top: 1px solid ${F.border}; }
  .ht tr.h { display: grid; grid-template-columns: 44px auto minmax(0, 1fr) var(--bx-control-h, 28px); column-gap: 8px; row-gap: 4px; align-items: center; padding: 8px 0; }
  .ht tr.h > * { display: block; height: auto; padding: 0; border: 0 !important; width: auto; white-space: normal; }
  .ht tr.h > .c-sw { grid-column: 1; grid-row: 1; }
  .ht tr.h > th[scope=row] { grid-column: 2 / 4; grid-row: 1; padding: 0; overflow-wrap: anywhere; }
  .ht tr.h > .c-x { grid-column: 4; grid-row: 1; }
  .ht tr.h > [data-label]::before { content: attr(data-label); display: inline-block; min-width: 64px; margin-right: 8px; ${F.meta} color: ${F.muted}; }
  .ht tr.h > .c-in { grid-column: 2; }
  .ht tr.h > .c-in2 { grid-column: 3 / 5; justify-self: start; }
  .ht tr.h > .c-wide { grid-column: 2 / 5; }
  .ht tr.note, .ht tr.more { display: block; }
  .ht tr.note > td, .ht tr.more > td { display: block; height: auto; padding: 0 0 8px 52px; }
  .ht tr.note > td:first-child:not(:only-child), .ht tr.more > td:first-child:not(:only-child) { display: none; }
  .ht tr.more > td { padding-left: 0; }
  .ht.p tr.h { grid-template-columns: auto minmax(0, 1fr) var(--bx-control-h, 28px); }
  .ht.p tr.h > th[scope=row] { grid-column: 1 / 3; }
  .ht.p tr.h > .c-x { grid-column: 3; }
  .ht.p tr.h > .c-in { grid-column: 1 / 4; }
  .ht.p tr.h > .c-wide { grid-column: 1 / 4; }
  .ht.p tr.note > td { padding-left: 0; }
  .ht.p tr.h > [data-label]::before { min-width: 104px; }
  .ht.p tr.h > .c-dflt, .ht.p tr.h > .c-mine { text-align: left; }
  .ht.p tr.h > .c-mine .bxs-switch { vertical-align: middle; }
}
`;
