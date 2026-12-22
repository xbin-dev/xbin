/**
 * trace/views/findings.js — the Findings view (D355; kit revision 2): what
 * the deterministic detectors found — the source's own (`findings`) and the
 * ones the kit runs in the browser with the runner it was handed (the
 * built-in detectors and every extension's `x.<name>`) — grouped by
 * severity. Selecting one selects it in every view: the graph marks its
 * calls, the inspector opens its call; each of its refs is a link.
 */
import { html, render, nothing } from '/vendor/lit-all.min.js';
import { styleTag } from './css.js';
import { SEVERITIES, SEVERITY_WORDS, refParts, stepWords, kindWords } from '../words.js';

const CSS = `
.grp h4 { position: sticky; top: 0; z-index: 1; margin: 0; padding: 6px 12px; background: var(--bx-panel); border-bottom: 1px solid var(--bx-border);
  font: var(--bx-font-micro); letter-spacing: var(--bx-tracking-micro); text-transform: uppercase; }
.grp.bad h4 { color: var(--bx-danger); } .grp.warn h4 { color: var(--bx-warn); } .grp.info h4 { color: var(--bx-info); }
.f { display: flex; flex-direction: column; gap: 3px; padding: 7px 12px 8px 14px; border-bottom: 1px solid var(--bx-border); cursor: pointer; border-left: 3px solid transparent; }
.f:hover { background: var(--bx-hover); }
.f.bad { border-left-color: var(--bx-danger); } .f.warn { border-left-color: var(--bx-warn); } .f.info { border-left-color: var(--bx-info); }
.f.on { background: var(--bx-selection); color: var(--bx-selection-text); }
.f:focus-visible { outline: var(--bx-focus-outline); outline-offset: -2px; }
.f .l1 { display: flex; gap: 8px; align-items: center; }
.f .l1 b { flex: 1; min-width: 0; }
.f .tx { color: var(--bx-muted); }
.f.on .tx { color: var(--bx-selection-text); }
.f .refs { display: flex; gap: 4px 10px; flex-wrap: wrap; font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.grp.skip h4 { color: var(--bx-subtle); }
.sk { display: flex; gap: 10px; padding: 4px 12px 4px 17px; border-bottom: 1px solid var(--bx-border); color: var(--bx-muted); }
.sk code { color: var(--bx-text); white-space: nowrap; }
`;

export function mount(el, api) {
  const root = el.attachShadow({ mode: 'open' });
  root.innerHTML = `${styleTag(CSS)}<div class="v"></div>`;
  const v = root.querySelector('.v');
  const S = { det: '', q: '', focus: -1 };
  let raf = 0;
  const later = () => { if (!raf) raf = requestAnimationFrame(() => { raf = 0; paint(); }); };
  const flush = () => { if (raf) { cancelAnimationFrame(raf); raf = 0; paint(); } }; // what a test reads is what is painted

  const refWords = (r) => {
    const [k, id] = refParts(r);
    if (k === 'step') { const s = api.steps.bySeq.get(Number(id)); return s ? stepWords(s) : r; }
    if (k === 'tool') { const s = api.steps.tools.get(id); return s ? `${s.name} (${id})` : r; }
    if (k === 'part') {
      const m = api.parts.meta(id);
      if (!m) return `part ${id.slice(0, 10)}`;
      return m.source?.kind && m.source.kind !== 'unknown' ? `${kindWords(m.kind)}: ${api.provLabel(m)}` : kindWords(m.kind);
    }
    if (k === 'cmp') return `compaction ${id}`;
    if (k === 'msg') return `message ${id}`;
    return r;
  };
  function list() {
    const q = S.q.trim().toLowerCase();
    return api.findings().filter((f) => (!S.det || f.detector === S.det) && (!q || `${f.title} ${f.text} ${f.detector}`.toLowerCase().includes(q)));
  }
  function choose(f) { api.select(`finding:${f.id}`); }
  function paint() {
    const all = api.findings();
    const shown = list();
    const dets = [...new Set(all.map((f) => f.detector))].sort();
    const sel = api.selection();
    const parts = all.flatMap((f) => f.refs.filter((r) => r.startsWith('part:')).map((r) => r.slice(5)));
    if (parts.length) api.parts.ensure(parts.slice(0, 200));
    const d = api.dbg || {};
    const errs = [d.findingsError, ...(d.detectErrors || []).map((e) => `The detector ${e.id} failed: ${e.error}`)].filter(Boolean);
    const skipped = d.skipped || [];
    let k = -1;
    render(html`
      <div class="bar">
        <select aria-label="Only this detector" @change=${(e) => { S.det = e.target.value; later(); }}>
          <option value="">Every detector (${dets.length})</option>${dets.map((d) => html`<option value=${d} ?selected=${S.det === d}>${d}</option>`)}
        </select>
        <input type="text" placeholder="Filter" aria-label="Filter the findings" .value=${S.q} @input=${(e) => { S.q = e.target.value; later(); }}>
        <span class="sp"></span><span class="m">${shown.length} of ${all.length}</span>
        <span class="m"><kbd>n</kbd> next</span>
      </div>
      ${d.detecting ? html`<div class="note bx-working" role="status">Running the detectors: ${d.detecting.done} of ${d.detecting.total}${d.detecting.detector ? `, ${d.detecting.detector}` : ''}</div>` : nothing}
      ${errs.map((e) => html`<div class="err">${e}</div>`)}
      <div class="scroll" data-keys="own" @keydown=${key}>
        ${!all.length ? html`<div class="empty"><b>${api.head?.caps?.findings || api.dbg?.runDetectors ? 'Nothing found' : 'No detectors ran'}</b>${api.head?.caps?.findings || api.dbg?.runDetectors
          ? 'The detectors found nothing worth a look in this trajectory.' : 'This trajectory\'s source runs no detectors, and none were wired into this debugger.'}</div>` : nothing}
        ${SEVERITIES.map((sev) => {
          const l = shown.filter((f) => f.severity === sev);
          if (!l.length) return nothing;
          return html`<div class="grp ${sev}"><h4>${SEVERITY_WORDS[sev]} <span>${l.length}</span></h4>${l.map((f) => {
            k++;
            const kk = k;
            return html`<div class="f ${sev} ${sel === `finding:${f.id}` ? 'on' : ''}" tabindex=${kk === Math.max(0, S.focus) ? '0' : '-1'} data-id=${f.id} role="button"
              @click=${() => { S.focus = kk; choose(f); }} @contextmenu=${(e) => api.menu(`finding:${f.id}`, e)}>
              <div class="l1"><b>${f.title || f.detector}</b>${f.possible ? html`<span class="chip info">possible</span>` : nothing}<span class="chip">${f.detector}</span>
                ${f.calls ? html`<span class="m">${f.calls[0] === f.calls[1] ? `call ${f.calls[0]}` : `calls ${f.calls[0]}–${f.calls[1]}`}</span>` : nothing}</div>
              <div class="tx">${f.text}</div>
              <div class="refs">${f.refs.slice(0, 12).map((r) => html`<button class="lnk" @click=${(e) => { e.stopPropagation(); if (r.startsWith('part:') && f.calls) { api.dbg.cur = f.calls[0]; api.dbg._lastCall = f.calls[0]; } api.select(r); }}>${refWords(r)}</button>`)}
                ${f.refs.length > 12 ? html`<span class="m">and ${f.refs.length - 12} more</span>` : nothing}${f.from === 'kit' ? html`<span class="m">found in the browser</span>` : nothing}</div>
            </div>`;
          })}</div>`;
        })}
        ${skipped.length ? html`<div class="grp skip"><h4>Not run here <span>${skipped.length}</span></h4>
          ${skipped.map((x) => html`<div class="sk"><code>${x.id}</code><span>${x.why}</span></div>`)}</div>` : nothing}
      </div>`, v);
  }
  function key(e) {
    const rows = [...root.querySelectorAll('.f')];
    if (!rows.length) return;
    let i = rows.indexOf(root.activeElement);
    if (e.key === 'ArrowDown') i = Math.min(rows.length - 1, i + 1);
    else if (e.key === 'ArrowUp') i = Math.max(0, i - 1);
    else if (e.key === 'Enter' || e.key === ' ') { rows[i]?.click(); e.preventDefault(); return; }
    else return;
    e.preventDefault();
    S.focus = i;
    rows[i].focus();
  }
  const offs = [api.on('findings', later), api.on('steps', later)];
  const offParts = api.parts.on(later);
  paint();
  return {
    select() {
      later();
      const [k, id] = refParts(api.selection());
      if (k === 'finding') requestAnimationFrame(() => root.querySelector(`.f[data-id="${CSS_ESC(id)}"]`)?.scrollIntoView({ block: 'nearest' }));
    },
    update() { later(); },
    focus() { (root.querySelector('.f.on') || root.querySelector('.f'))?.focus({ preventScroll: true }); },
    destroy() { for (const f of offs) f(); offParts(); cancelAnimationFrame(raf); },
    test() { flush(); return { shown: list().length, all: api.findings().length }; },
  };
}
const CSS_ESC = (s) => String(s).replace(/["\\]/g, '\\$&');
