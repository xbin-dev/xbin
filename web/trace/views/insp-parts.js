/**
 * trace/views/insp-parts.js — the request inspector's Parts tab: a call's
 * recipe as an ordered list, virtualised (a 200k-token request is a few
 * thousand entries; only the rows in view are drawn), each part's kind,
 * where it came from, its first words, tokens and bytes, and whether it is
 * in the cached prefix — expanded, its text (read by hash, a range at a
 * time) with the analyses' citations, the selected range and the search's
 * hits marked. Metadata is read for the rows in view only, in batches.
 */
import { html, render, nothing } from '/vendor/lit-all.min.js';
import { GROUP_TOKENS } from './css.js';
import { markedText, marksOf, selectionIn, prettyBtn } from './text.js';
import { groupOf } from '../model/index.js';
import { attribute } from '../model/attribution.js';
import { ledgerOf } from '../model/cache.js';
import { regionOf } from '../model/order.js';
import { tok, bytes, kindWords, GROUP_WORDS, provWords } from '../words.js';

const ROW = 26;
const BOUND = 22; // a boundary of the prompt cache above a row (D366)
const FIRST = 8000; // units of a part's text shown when it opens

export const PARTS_CSS = `
.pf { flex: none; display: flex; flex-wrap: wrap; gap: 4px 6px; padding: 6px 10px; border-bottom: 1px solid var(--bx-border); align-items: center; }
.pf .chip { cursor: pointer; }
.pf .chip[aria-pressed=true] { outline: 1px solid var(--bx-focus); color: var(--bx-text); }
.pf input[type=text] { width: 160px; }
.pl { flex: 1; min-height: 0; overflow: auto; position: relative; outline: none; }
.pl .sp { position: relative; width: 100%; }
.pr { position: absolute; left: 0; right: 0; border-bottom: 1px solid var(--bx-border); }
.pr .ln { height: ${ROW - 1}px; display: flex; align-items: center; gap: 8px; padding: 0 10px; cursor: pointer; white-space: nowrap; }
.pr .ln:hover { background: var(--bx-hover); }
.pr.on .ln { background: var(--bx-selection); color: var(--bx-selection-text); }
.pr.f .ln { box-shadow: inset 3px 0 0 var(--bx-focus); }
.pr .ix { width: 40px; flex: none; color: var(--bx-subtle); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); text-align: right; font-variant-numeric: tabular-nums; }
.pr .k { width: 112px; flex: none; overflow: hidden; text-overflow: ellipsis; }
.pr .pv { width: 30%; flex: none; overflow: hidden; text-overflow: ellipsis; color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.pr .tx { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; color: var(--bx-muted); font: var(--bx-font-code); letter-spacing: var(--bx-tracking-code); }
.pr .n1 { width: 52px; flex: none; text-align: right; font-variant-numeric: tabular-nums; }
.pr .n2 { width: 64px; flex: none; text-align: right; font-variant-numeric: tabular-nums; color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.pr .cz { width: 50px; flex: none; color: var(--bx-subtle); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.pr .cz.missed { color: var(--bx-warn); } .pr .cz.new { color: var(--bx-text); }
.pr .cb { height: ${BOUND - 2}px; margin-top: 2px; display: flex; align-items: center; gap: 6px; padding: 0 10px 0 58px; border-top: 2px solid var(--bx-text); background: var(--bx-panel-2);
  color: var(--bx-text); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.pr .cb.miss { border-top-color: var(--bx-warn); } .pr .cb.break { border-top-color: var(--bx-danger); }
@media (max-width: 600px) { .pr .pv, .pr .n2 { display: none; } } /* a phone: the tokens and the cache's word stay in view */
.pr.lit .ln { color: var(--bx-subtle); cursor: default; }
.pr .box { padding: 4px 10px 8px 58px; }
.pr .box pre { max-height: 300px; overflow: auto; }
.pr .acts { display: flex; gap: 6px; align-items: center; margin-top: 4px; flex-wrap: wrap; }
.whyb { position: absolute; z-index: 4; }
`;

export class PartsTab {
  constructor(el, api, o = {}) {
    this.el = el;
    this.api = api;
    this.o = o;
    this.call = null;
    this.rows = []; // recipe indexes shown
    this.exp = new Set(); // expanded recipe indexes
    this.focus = -1; // index into rows
    this.filter = { group: '', lits: false, q: '' };
    this.limit = new Map(); // h → units shown
    this.off = new Float64Array(1);
    this.bnd = new Map(); // row → the cache's boundaries above it
    this.width = 600;
    this.whyAt = null;
    this._raf = 0;
    this.renderMs = 0;
    this._offParts = api.parts.on(() => this.later());
  }
  destroy() { this._offParts(); cancelAnimationFrame(this._raf); }
  later() { if (!this._raf) this._raf = requestAnimationFrame(() => { this._raf = 0; this.paint(); }); }

  /** Show a call (whole recipe); `part` to scroll to and open. */
  setCall(call, part) {
    const same = this.call?.n === call?.n;
    this.call = call;
    if (!same) { this.exp.clear(); this.focus = -1; this.whyAt = null; }
    this.att = call ? attribute(call, { top: 0 }) : null;
    // the cache's verdict on this call (model/cache.js): where it ends, what was sent before unchanged, where a break is
    if (!same) this.cv = null;
    const L = call ? ledgerOf(this.api.dbg) : null;
    if (L?.readCall && call) L.read(call.n).then((v) => { if (this.call?.n === call.n && v?.exact) { this.cv = v; this.layout(); this.later(); } });
    this.computeRows();
    if (part) this.reveal(part);
    else if (!same) { const pl = this.el.querySelector('.pl'); if (pl) pl.scrollTop = 0; }
    this.paint();
  }

  computeRows() {
    const r = this.call?.request?.recipe || [];
    const f = this.filter;
    const q = f.q.trim().toLowerCase();
    const out = [];
    for (let i = 0; i < r.length; i++) {
      const e = r[i];
      if ('lit' in e) { if (f.lits && !f.group && !q) out.push(i); continue; }
      if (f.group && groupOf(e.kind) !== f.group) continue;
      if (q) {
        const m = this.api.parts.meta(e.h);
        const hay = `${kindWords(e.kind)} ${e.kind} ${m ? this.api.provLabel(m) : ''} ${this.api.parts.text(e.h).slice(0, 400)}`.toLowerCase();
        if (!hay.includes(q)) continue;
      }
      out.push(i);
    }
    this.rows = out;
    this.layout();
  }

  /** The cache's boundaries over the shown rows: row k → [{text, tone}] (the first shown row at or past each boundary's entry). */
  bounds() {
    const out = new Map();
    const at = this.att, v = this.cv, recipe = this.call?.request?.recipe || [], len = recipe.length;
    if (!at || at.cached === null || !len) return out;
    const list = [];
    // positions in the order the provider reads the request (model/order.js), entries by body index
    const couldPos = v ? (v.pos >= 0 ? v.pos : len) : -1, couldAt = couldPos >= 0 && couldPos < len ? at.order[couldPos] : -1;
    if (at.cachedUpTo > 0 && at.cachedUpTo < len) {
      list.push([at.cachedUpTo, v?.kind === 'miss' && couldPos > at.pos[at.cachedUpTo]
        ? 'The cache ends here (the provider\'s count; on the parts, estimated). After it, to where the call before stopped: sent before unchanged, not read from the cache'
        : 'The cache ends here: before it, read from the provider\'s cache (its count; on the parts, estimated); after it, new input', v?.kind === 'miss' ? 'miss' : '']);
    } else if (at.cachedUpTo === 0) list.push([0, 'Nothing was read from the cache: every entry is new input', v?.kind === 'miss' ? 'miss' : '']);
    if (v?.kind === 'break' && v.at >= 0 && v.cause !== 'model') list.push([v.at, `The prompt changed here (a cache break): everything after it is new input${v.at === at.cachedUpTo ? ', and the cache ends here' : ''}`, 'break']);
    else if (v?.kind === 'miss' && couldAt >= 0 && couldAt !== at.cachedUpTo) list.push([couldAt, `The call before (${v.prev}) sent the same up to here`, 'miss']);
    // the tools sent after the conversation (our engine's chat body): the provider reads them before it
    const firstTool = recipe.findIndex((e) => e.kind === 'tool.def' || e.kind === 'harness.tools');
    if (firstTool > 0 && recipe.slice(0, firstTool).some((e) => e.h && regionOf(e.kind) === 2)) {
      list.push([firstTool, 'The tool definitions: sent after the conversation, read by the provider before it (the system prompt, the tools, the conversation)', '']);
    }
    list.sort((a, b) => a[0] - b[0]);
    for (const [i, text, tone] of list) {
      const k = this.rows.findIndex((r) => r >= i);
      if (k < 0) continue;
      const l = out.get(k) || [];
      if (tone === 'break' && i === at.cachedUpTo) l.length = 0; // one line where both are
      l.push({ text, tone });
      out.set(k, l);
    }
    return out;
  }

  /** Row heights: a line each; an open part its text box too; a cache boundary above its row. */
  layout() {
    const n = this.rows.length;
    const off = new Float64Array(n + 1);
    this.bnd = this.bounds();
    const cpl = Math.max(20, Math.floor((this.width - 90) / 7.6));
    for (let k = 0; k < n; k++) {
      const i = this.rows[k];
      let h = ROW + (this.bnd.get(k)?.length || 0) * BOUND;
      if (this.exp.has(i)) {
        const e = this.call.request.recipe[i];
        const t = this.api.parts.text(e.h).slice(0, this.limit.get(e.h) || FIRST);
        let lines = 0;
        for (const ln of t.split('\n')) { lines += Math.max(1, Math.ceil(ln.length / cpl)); if (lines > 20) break; }
        h += Math.min(300, Math.max(36, lines * 18 + 18)) + 44;
      }
      off[k + 1] = off[k] + h;
    }
    this.off = off;
  }

  reveal(h) {
    const r = this.call?.request?.recipe || [];
    const i = r.findIndex((e) => e.h === h);
    if (i < 0) return;
    if (!this.rows.includes(i)) { this.filter = { group: '', lits: this.filter.lits, q: '' }; this.computeRows(); }
    this.exp.add(i);
    this.api.parts.more(h, Math.max(FIRST, (this.api.range()?.h === h ? this.api.range().end + 200 : 0))).then(() => { this.layout(); this.later(); });
    this.layout();
    const k = this.rows.indexOf(i);
    this.focus = k;
    requestAnimationFrame(() => {
      const pl = this.el.querySelector('.pl');
      if (pl) pl.scrollTop = Math.max(0, this.off[k] - 60);
      this.paint();
    });
  }

  toggle(k) {
    const i = this.rows[k];
    const e = this.call.request.recipe[i];
    if (!e || 'lit' in e) return;
    this.focus = k;
    if (this.exp.has(i)) this.exp.delete(i);
    else { this.exp.add(i); this.api.parts.more(e.h, this.limit.get(e.h) || FIRST).then(() => { this.layout(); this.later(); }); }
    this.layout();
    this.paint();
  }

  key(e) {
    const n = this.rows.length;
    if (!n) return;
    let k = this.focus < 0 ? 0 : this.focus;
    if (e.key === 'ArrowDown') k = Math.min(n - 1, k + 1);
    else if (e.key === 'ArrowUp') k = Math.max(0, k - 1);
    else if (e.key === 'PageDown') k = Math.min(n - 1, k + 20);
    else if (e.key === 'PageUp') k = Math.max(0, k - 20);
    else if (e.key === 'Home') k = 0;
    else if (e.key === 'End') k = n - 1;
    else if (e.key === 'Enter' || e.key === ' ') { this.toggle(k); e.preventDefault(); return; }
    else return;
    e.preventDefault();
    this.focus = k;
    const pl = this.el.querySelector('.pl');
    if (pl) {
      if (this.off[k] < pl.scrollTop) pl.scrollTop = this.off[k];
      else if (this.off[k + 1] > pl.scrollTop + pl.clientHeight) pl.scrollTop = this.off[k + 1] - pl.clientHeight;
    }
    this.paint();
  }

  paint() {
    const t0 = performance.now();
    const api = this.api, call = this.call;
    if (!call) { render(nothing, this.el); return; }
    const pl = this.el.querySelector('.pl');
    if (pl) this.width = pl.clientWidth || this.width;
    const top = pl ? pl.scrollTop : 0, hgt = pl ? pl.clientHeight || 600 : 600;
    const recipe = call.request.recipe;
    // the rows in view
    let a = 0, b = this.off.length - 1;
    while (a < b) { const m = (a + b) >> 1; if (this.off[m + 1] <= top - 200) a = m + 1; else b = m; }
    const vis = [];
    for (let k = a; k < this.rows.length && this.off[k] < top + hgt + 200; k++) vis.push(k);
    const want = vis.map((k) => recipe[this.rows[k]]).filter((e) => e && !('lit' in e) && api.parts.meta(e.h) === undefined).map((e) => e.h);
    if (want.length) api.parts.ensure(want);
    const selRef = api.selection() || '';
    const range = api.range();
    const cachedUpTo = this.att?.cachedUpTo ?? -1;
    const q = api.dbg?.search?.q || '';
    const cites = api.dbg?.cites;
    const f = this.filter;
    const bnd = (k) => (this.bnd.get(k) || []).map((b) => html`<div class="cb ${b.tone}" data-cache-bound=${b.tone || 'end'} title=${b.text}>${b.text}</div>`);
    const row = (k) => {
      const i = this.rows[k], e = recipe[i], y = this.off[k], h = this.off[k + 1] - y;
      if ('lit' in e) {
        return html`<div class="pr lit" style="top:${y}px;height:${h}px">${bnd(k)}<div class="ln"><span class="ix">${i}</span><span class="k">JSON</span><span class="tx">${e.lit.slice(0, 200)}</span><span class="n2">${bytes(e.lit.length)}</span></div></div>`;
      }
      const m = api.parts.meta(e.h);
      const text = api.parts.text(e.h);
      const g = groupOf(e.kind);
      const on = selRef === `part:${e.h}`;
      const ex = this.exp.has(i);
      const cached = cachedUpTo >= 0 && this.att.mask[i] === 1; // in the provider's order (attribution.js): a chat body's tools, sent last, are read first
      const cv = this.cv, missed = !cached && cachedUpTo >= 0 && cv?.kind === 'miss' && this.att.pos[i] < (cv.pos >= 0 ? cv.pos : recipe.length);
      const cword = cachedUpTo < 0 ? '' : cached ? 'cached' : missed ? 'missed' : 'new';
      const lim = this.limit.get(e.h) || FIRST;
      const marks = ex ? marksOf(text.slice(0, lim), { cites: cites?.get(e.h), range: range && range.h === e.h ? range : null, q }) : [];
      return html`<div class="pr ${on ? 'on' : ''} ${k === this.focus ? 'f' : ''}" style="top:${y}px;height:${h}px" data-h=${e.h} data-i=${i}>
        ${bnd(k)}
        <div class="ln" @click=${() => this.toggle(k)} @contextmenu=${(ev) => { api.dbg.cur = call.n; api.menu(`part:${e.h}`, ev); }} title=${`${kindWords(e.kind)}: ${tok(e.tokens)} tokens, ${bytes(e.len)}, from byte ${e.at}`}>
          <span class="ix">${i}</span><i class="sw" style="background:var(${GROUP_TOKENS[g]})"></i><span class="k">${kindWords(e.kind)}</span>
          <span class="pv">${m ? api.provLabel(m) : m === null ? 'not held by the source' : ''}</span>
          <span class="tx">${m?.enc === 'b64' ? `[image ${m.blob?.mime || ''} ${bytes(m.blob?.size ?? m.bytes)}]` : text.slice(0, 160).replace(/\s+/g, ' ')}</span>
          <span class="n1">${tok(e.tokens)}</span><span class="n2">${bytes(e.len)}</span><span class="cz ${cword}" title=${cword === 'cached' ? 'read from the provider\'s cache' : cword === 'missed' ? 'sent before unchanged, not read from the cache' : cword === 'new' ? 'new input: sent and billed in full' : ''}>${cword}</span>
        </div>
        ${ex ? html`<div class="box">
          ${m?.enc === 'b64' ? html`<div class="m">An image: ${m.blob?.mime} ${bytes(m.blob?.size ?? m.bytes)}${m.blob?.gone ? ', no longer stored' : ''}. Its bytes are base64 in the request.</div>`
            : html`<pre class="txt" data-h=${e.h} @mouseup=${(ev) => this.picked(ev, e.h)}>${markedText(text, marks, lim)}${text.length > lim || (m && !api.parts.done(e.h) && text.length < m.units) ? html`<span class="m"> … ${m ? `${(m.units - Math.min(lim, text.length)).toLocaleString('en-US')} more units` : ''}</span>` : nothing}</pre>`}
          <div class="acts">
            ${m && m.units > lim ? html`<button class="ib" @click=${() => this.showAll(e.h, m.units)}>Show all ${m.units.toLocaleString('en-US')} units</button>` : nothing}
            <button class="ib" @click=${() => { api.dbg.cur = call.n; api.select(`part:${e.h}`); }}>Select part</button>
            <button class="ib" @click=${() => this.copyPart(e.h)}>Copy text</button>
            ${m?.enc === 'b64' ? nothing : prettyBtn(api, () => api.parts.more(e.h, Infinity), `${kindWords(e.kind)}${m ? `: ${api.provLabel(m)}` : ''}`)}
            ${m && api.provOpen(m) ? html`<button class="ib" @click=${() => api.provOpen(m)()}>Open ${m.source?.kind === 'file' ? 'the file' : 'its source'}</button>` : nothing}
            ${m ? html`<span class="m">in ${m.uses} calls (${m.first}–${m.last})${m.versionOf ? ', a new version of an earlier part' : ''}${m.truth && m.truth !== 'exact' ? `, ${m.truth}` : ''}</span>` : nothing}
          </div></div>` : nothing}
      </div>`;
    };
    const groups = this.att?.groups || [];
    render(html`
      <div class="pf">
        <button class="chip" aria-pressed=${!f.group ? 'true' : 'false'} @click=${() => this.setFilter({ group: '' })}>All ${this.att?.partCount ?? ''} parts</button>
        ${groups.map((gr) => html`<button class="chip" aria-pressed=${f.group === gr.group ? 'true' : 'false'} title=${`${GROUP_WORDS[gr.group]}: ${gr.parts} entries, ${tok(gr.tokens)} tokens (estimated)`}
          @click=${() => this.setFilter({ group: f.group === gr.group ? '' : gr.group })}><i class="sw" style="background:var(${GROUP_TOKENS[gr.group]})"></i>${GROUP_WORDS[gr.group]} ${tok(gr.tokens)}</button>`)}
        <label class="m"><input type="checkbox" .checked=${f.lits} @change=${(ev) => this.setFilter({ lits: ev.target.checked })}> JSON around them</label>
        <input type="text" placeholder="Filter parts" aria-label="Filter the parts" .value=${f.q} @input=${(ev) => this.setFilter({ q: ev.target.value })}>
      </div>
      <div class="pl" tabindex="0" data-keys="own" role="list" aria-label="The request's parts, in order" @scroll=${() => this.later()} @keydown=${(ev) => this.key(ev)}>
        <div class="sp" style="height:${this.off[this.off.length - 1]}px">${vis.map(row)}</div>
        ${this.whyAt ? html`<div class="whyb" style="left:${this.whyAt.x}px;top:${this.whyAt.y}px">
          <button class="ib primary" @click=${() => { const w = this.whyAt; this.whyAt = null; api.why({ call: call.n, part: w.h, start: w.start, end: w.end }); }}>Why?</button>
          <button class="ib" @click=${() => { const w = this.whyAt; this.whyAt = null; api.dbg.cur = call.n; api.selectRange(`part:${w.h}`, { h: w.h, start: w.start, end: w.end }); }}>Link to this</button></div>` : nothing}
      </div>`, this.el);
    this.renderMs = performance.now() - t0;
    this.shown = vis.length;
  }

  setFilter(p) { this.filter = { ...this.filter, ...p }; this.computeRows(); this.paint(); }
  async showAll(h, units) { this.limit.set(h, units); await this.api.parts.more(h, units); this.layout(); this.paint(); }
  async copyPart(h) { const t = await this.api.parts.more(h, Infinity); this.o.copy?.(t); }
  picked(ev, h) {
    const pre = ev.currentTarget;
    const r = selectionIn(pre);
    if (!r || !this.api.head?.caps) { if (this.whyAt) { this.whyAt = null; this.paint(); } return; }
    const pl = this.el.querySelector('.pl');
    const box = pl.getBoundingClientRect();
    this.whyAt = { h, start: r[0], end: r[1], x: Math.min(box.width - 180, ev.clientX - box.left), y: ev.clientY - box.top + pl.scrollTop + 8 };
    this.paint();
  }
}

/** The kit's words for where a part came from, for a view that has no api (tests). */
export const provOf = (m) => provWords(m?.source);
