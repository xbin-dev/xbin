// ws/plan-table.js — a decided plan's lines on its card as one table of
// elements (D337; the rows are ws/plan-rows.js planRows). One grid for the
// whole list — its columns the line's number, the action's glyph, the tile
// it is about, its details, its status — each line a row of it (a subgrid),
// so a template's name, a coding agent, a slot and every status sit at one x
// however much a row's details wrap (xbind's sentence, where a line has no
// parts, spans the tile's and the details' columns). Where the table is
// narrow (the dock) the details follow the tile in one column, so a row
// stays as low as its words allow; the status keeps its own. What a status means
// beyond its word is a line under the details. From the dock's narrowest
// (432 px) up: the details wrap inside their column, a long path breaks with
// its full text in a title, nothing scrolls sideways, and a status never
// wraps under the text.
import { html, nothing } from '/vendor/lit-all.min.js';
import { planRows, TEMPLATE_GLYPH } from './plan-rows.js';
import { tileIcon } from './tile-icon.js'; // a line that names a tile wears its icon (D369)

const icon = (name, label) => (name ? html`<bx-icon name=${name} aria-hidden=${label ? nothing : 'true'} label=${label || nothing}></bx-icon>` : nothing);
const TONE = { ok: 'wsc-ok', warn: 'wsc-warn', bad: 'wsc-bad' };

function el(e) {
  switch (e.t) {
    case 'tpl': return html`<span class="wsc-ptpl" title=${`made from the template ${e.of}`}>${icon(TEMPLATE_GLYPH)}<span>${e.text}</span></span>`;
    case 'chip': return html`<span class="wsc-chip ${e.part === 'harness' ? 'wsc-harness' : ''}" data-part=${e.part}>${e.text}</span>`;
    case 'slot': return html`<span class="wsc-pslot" title="the slot">${e.text}</span>`;
    case 'arrow': return html`<span class="wsc-parrow">${icon('arrow-right', 'to')}</span>`;
    case 'prov': return html`<span class="wsc-pprov" title=${e.text}>${e.text}</span>`;
  }
  return nothing;
}

function rowView(r) {
  return html`<li data-n=${r.n} data-result=${r.result} data-kind=${r.kind} data-shape=${r.shape}>
    <span class="wsc-pn">${r.n}</span>
    <span class="wsc-pact" title=${r.act.label}>${icon(r.act.glyph, r.act.label)}</span>
    ${r.shape === 'parts' ? html`<span class="wsc-pmain"><b class="wsc-ptile" title=${r.tile}>${tileIcon(r.tile)}${r.tile}</b><span class="wsc-pwhat">${r.els.map(el)}</span></span>`
    : html`<span class="wsc-ptext">${r.text}</span>`}
    <span class="wsc-pst ${TONE[r.status.tone] || ''}">${icon(r.status.glyph)}<span>${r.status.word}</span></span>
    ${r.subs.map((s) => html`<span class="wsc-psub ${TONE[s.tone] || ''}">${s.text}</span>`)}
  </li>`;
}

/** planTable(q): the table of a decided plan's request row (nothing for a row with no lines). */
export function planTable(q) {
  const rows = planRows(q);
  if (!rows.length) return nothing;
  return html`<div class="wsc-ptabw"><ol class="wsc-ptab" data-lines aria-label="the plan’s lines">${rows.map(rowView)}</ol></div>`;
}
