/**
 * trace/views/inspector.js — the Request view (D355; kit revision 2): the
 * selected call's request exactly as it was sent.
 *
 * Its head: the call, its run and purpose, the model (and the one that
 * answered when the connector moved it), how it ended, the truth chip with
 * its drift list, the totals; Why? and Copy request. Its tabs: Parts (the
 * recipe in order, insp-parts.js), Wire, Diff, Tokens, Response, Attempts
 * (insp-tabs.js). The call is read whole once (`whole(n)`, cached), the
 * parts' metadata and text only as they come into view.
 */
import { html, render, nothing } from '/vendor/lit-all.min.js';
import { styleTag } from './css.js';
import { PartsTab, PARTS_CSS } from './insp-parts.js';
import { wireTab, diffTab, tokensTab, responseTab, attemptsTab, TABS_CSS } from './insp-tabs.js';
import { attribute } from '../model/attribution.js';
import { diffCalls } from '../model/diff.js';
import { tok, bytes, dur, usd, pct, truthOf, refParts, kindWords, provWords } from '../words.js';

const CSS = `
.hd { flex: none; padding: 6px 10px; border-bottom: 1px solid var(--bx-border); display: flex; flex-direction: column; gap: 4px; }
.hd .l1 { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.hd .l1 b { font: var(--bx-font-title); letter-spacing: var(--bx-tracking-ui); }
.hd .l2 { display: flex; gap: 14px; flex-wrap: wrap; color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.hd .l2 span b { color: var(--bx-text); font-variant-numeric: tabular-nums; }
.hd .sp { flex: 1; }
.drift { margin: 2px 0 0; padding: 6px 10px 6px 26px; background: var(--bx-warn-bg); border-left: 3px solid var(--bx-warn); }
.drift li code { color: var(--bx-text); }
.itabs { flex: none; display: flex; gap: 2px; padding: 0 6px; border-bottom: 1px solid var(--bx-border); }
.itabs button { height: 28px; padding: 0 10px; border: 0; background: none; color: var(--bx-muted); cursor: pointer; border-bottom: 2px solid transparent; }
.itabs button[aria-selected=true] { color: var(--bx-text); border-bottom-color: var(--bx-accent); }
.pb, .ob { flex: 1; min-height: 0; display: flex; flex-direction: column; }
.pb[hidden], .ob[hidden] { display: none; }
`;
const TABS = [['parts', 'Parts'], ['wire', 'Wire'], ['diff', 'Diff'], ['tokens', 'Tokens'], ['response', 'Response'], ['attempts', 'Attempts']];

export function mount(el, api) {
  const root = el.attachShadow({ mode: 'open' });
  root.innerHTML = `${styleTag(CSS + PARTS_CSS + TABS_CSS)}<div class="v"><div class="hd"></div><div class="itabs" role="tablist"></div><div class="pb"></div><div class="ob" hidden></div></div>`;
  const hd = root.querySelector('.hd'), tabsEl = root.querySelector('.itabs'), pb = root.querySelector('.pb'), ob = root.querySelector('.ob');
  const parts = new PartsTab(pb, api, { copy: (t) => copy(t) });
  const I = {
    api, n: 0, call: null, err: null, tab: 'parts', drift: false, t0: 0, openMs: null, att: null, attTop: [],
    wire: { client: null, upstream: null, pretty: false }, diff: { vs: 0, res: null, ms: 0, err: '', open: new Set(), auto: true },
    paint, setDiff, goPart, label, copyBody, bodyText, moreBody, toggleVersion,
  };
  const copy = (t) => { if (api.ctx?.copy) api.ctx.copy(t); else navigator.clipboard?.writeText(t).catch(() => {}); };

  function label(h) {
    const m = api.parts.meta(h);
    if (m === undefined) { api.parts.ensure([h]); return '…'; }
    if (m === null) return 'not held by the source';
    const t = api.parts.text(h).slice(0, 90).replace(/\s+/g, ' ');
    return `${api.provLabel(m) || provWords(m.source)}${t ? `: ${t}` : ''}`;
  }

  async function load(n, part) {
    if (!n) { I.n = 0; I.call = null; paint(); return; }
    if (n === I.n && I.call) { if (part) parts.reveal(part); return; }
    I.n = n; I.call = null; I.err = null; I.t0 = performance.now(); I.openMs = null;
    I.wire = { client: null, upstream: null, pretty: I.wire.pretty };
    I.diff = { vs: 0, res: null, ms: 0, err: '', open: new Set(), auto: true };
    I.respAsked = false;
    paint();
    try {
      const call = await api.whole(n);
      if (I.n !== n) return;
      I.call = call;
      I.att = attribute(call, { top: 40 });
      I.attTop = I.att.parts;
      parts.setCall(call, part);
      paint();
      requestAnimationFrame(() => { if (I.n === n && I.openMs === null) I.openMs = performance.now() - I.t0; });
      if (I.tab === 'wire') loadWire();
      if (I.tab === 'diff') setDiff(api.calls.before(n));
    } catch (e) {
      if (I.n !== n) return;
      I.err = e?.body?.code === 'unsupported' ? 'This trajectory is known from its event log only: the request was not seen.' : e?.body?.error || e?.message || String(e);
      paint();
    }
  }

  function setTab(t) {
    I.tab = t;
    if (t === 'wire') loadWire();
    if (t === 'diff' && !I.diff.vs && I.call) setDiff(api.calls.before(I.call.n));
    paint();
  }

  // ---- wire ----
  async function loadWire() {
    if (!I.call || !api.head?.caps?.body) return;
    for (const w of I.call.upstream ? ['client', 'upstream'] : ['client']) if (!I.wire[w]) { I.wire[w] = { text: '', end: 0, total: 0, sha: '', truth: '', err: '' }; moreBody(w); }
  }
  async function moreBody(w) {
    const b = I.wire[w];
    if (!b || b.busy || (b.total && b.end >= b.total)) return;
    b.busy = true;
    const n = I.n;
    try {
      const a = await api.source.bodyRange({ n, offset: b.end, limit: 65536, wire: w === 'client' ? undefined : w });
      if (I.n !== n) return;
      b.text += a.text; b.end = a.end; b.total = a.total; b.sha = a.sha256; b.truth = a.truth;
    } catch (e) { b.err = e?.body?.error || e?.message || String(e); }
    b.busy = false;
    paint();
  }
  async function copyBody(w) {
    const t = await bodyText(w).catch(() => null); // (a failed read says so in the tab)
    if (t !== null) copy(t);
  }
  /** bodyText(w): the whole body as sent (read on to its end), or null when a read failed */
  async function bodyText(w) {
    const b = I.wire[w];
    const n = I.n;
    while (b && b.end < b.total && I.n === n) { await moreBody(w); if (b.err) throw new Error(b.err); }
    return b ? b.text : null;
  }

  // ---- diff ----
  async function setDiff(vs) {
    const n = I.n;
    I.diff = { ...I.diff, vs, res: null, err: '', ms: 0 };
    paint();
    if (!vs || !I.call) return;
    try {
      const [a, b] = vs < n ? [await api.whole(vs), I.call] : [I.call, await api.whole(vs)];
      if (I.n !== n) return;
      const run = () => { const t = performance.now(); const res = diffCalls(a, b, { meta: (h) => api.parts.meta(h), compactions: api.steps.compactions }); return [res, performance.now() - t]; };
      let [res, ms] = run();
      I.diff.res = res; I.diff.ms = ms;
      paint();
      if (res.need.length) {
        await api.parts.ensure(res.need);
        if (I.n !== n || I.diff.vs !== vs) return;
        [res] = run();
        I.diff.res = res;
        paint();
      }
    } catch (e) { I.diff.err = e?.body?.error || e?.message || String(e); paint(); }
  }
  function toggleVersion(c) { if (I.diff.open.has(c.to.h)) I.diff.open.delete(c.to.h); else I.diff.open.add(c.to.h); paint(); }

  /** Show a part in the Parts tab (of call n, this one by default). */
  function goPart(h, n) {
    if (n && n !== I.n) { api.dbg.cur = n; api.dbg._lastCall = n; api.select(`part:${h}`); return; }
    I.tab = 'parts';
    api.dbg.cur = I.n; api.dbg._lastCall = I.n;
    api.select(`part:${h}`);
    parts.reveal(h);
    paint();
  }

  // ---- drawing ----
  function head() {
    const c = I.call, n = I.n;
    if (!n) return nothing;
    const calls = api.calls;
    const prev = calls.stepInRun(n, -1), next = calls.stepInRun(n, 1);
    const status = c?.status ?? calls.str('status', n);
    const tr = c ? truthOf(c.request.truth, c.request.drift) : null;
    const inn = c?.usage.in ?? calls.num('in', n), cached = c ? c.usage.cached : calls.num('cached', n);
    return html`<div class="l1">
        <button class="ib" title="The call before in its run (←)" aria-label="Previous call" ?disabled=${!prev} @click=${() => api.select(`call:${prev}`)}><bx-icon name="chevron-left"></bx-icon></button>
        <b>Call ${n}</b>
        <button class="ib" title="The next call in its run (→)" aria-label="Next call" ?disabled=${!next} @click=${() => api.select(`call:${next}`)}><bx-icon name="chevron-right"></bx-icon></button>
        <span class="chip">${c?.run ?? calls.str('run', n)}</span><span class="chip">${c?.purpose ?? calls.str('purpose', n)}</span>
        <span>${c?.model ?? calls.str('model', n)}${c?.served ? html` <span class="m">answered by</span> ${c.served}` : nothing}</span>
        ${status && status !== 'ok' ? html`<span class="chip ${status === 'error' ? 'bad' : 'warn'}">${status}</span>` : nothing}
        ${tr ? html`<button class="chip ${tr.tone}" data-truth title=${tr.long} aria-expanded=${I.drift ? 'true' : 'false'} @click=${() => { I.drift = !I.drift; paint(); }}>${tr.label}</button>` : nothing}
        <span class="sp"></span>
        ${api.head?.caps?.analyse ? html`<button class="ib" title="Ask why the agent did what it did at this call" @click=${() => api.why({ call: n })}>Why?</button>` : nothing}
        ${api.head?.caps?.body && c ? html`<button class="ib" title="The raw JSON as sent, on the clipboard" @click=${async () => { setTab('wire'); await loadWire(); copyBody('client'); }}>Copy request</button>` : nothing}
      </div>
      <div class="l2">
        <span><b>${tok(inn)}</b> in${cached !== null && cached >= 0 && inn > 0 ? html`, <b>${pct(cached / inn)}</b> cached` : ''}</span>
        <span><b>${tok(c?.usage.out ?? calls.num('out', n))}</b> out${c?.usage.reasoning ? `, ${tok(c.usage.reasoning)} reasoning` : ''}</span>
        <span><b>${dur(c?.ms ?? calls.num('ms', n))}</b></span>
        <span><b>${usd(c?.cost ?? (calls.num('cost', n) >= 0 ? calls.num('cost', n) / 1e6 : null))}</b></span>
        ${c ? html`<span><b>${bytes(c.request.bodyLen)}</b> body</span><span><b>${c.request.parts}</b> parts</span>` : nothing}
        ${c && c.attempts.length > 1 ? html`<span class="chip warn">${c.attempts.length} attempts</span>` : nothing}
        ${c?.held ? html`<span class="chip warn">held ${dur(c.held)}</span>` : nothing}
        ${c?.retryOf ? html`<span class="chip warn">sends call ${c.retryOf} again</span>` : nothing}
      </div>
      ${I.drift && tr ? html`<div class="drift"><b>${tr.long}.</b>${tr.notes.length ? html`<ul>${tr.notes.map((d) => html`<li><code>${d.code}</code> ${d.text}${d.part ? html` <button class="lnk" @click=${() => goPart(d.part)}>the part</button>` : nothing}</li>`)}</ul>` : html` Nothing is known to differ.`}</div>` : nothing}`;
  }

  function paint() {
    render(head(), hd);
    const has = !!I.call;
    render(I.n ? TABS.map(([id, t]) => html`<button role="tab" aria-selected=${I.tab === id ? 'true' : 'false'} @click=${() => setTab(id)}>${t}</button>`) : nothing, tabsEl);
    pb.hidden = !(I.tab === 'parts' && has);
    ob.hidden = !pb.hidden;
    if (!I.n) {
      render(api.calls.count ? html`<div class="empty"><b>No call selected</b>Click a column of the graph, or press → for the next call.</div>`
        : html`<div class="empty"><b>No request was seen</b>This trajectory is known from its event log only. What the agent did is in the graph; what it sent to its model is not visible to xbind.</div>`, ob);
      return;
    }
    if (I.err) { render(html`<div class="err">${I.err}</div>`, ob); return; }
    if (!has) { render(html`<span class="skel" style="width:70%"></span><span class="skel" style="width:50%"></span><span class="skel" style="width:62%"></span><span class="skel" style="width:40%"></span>`, ob); return; }
    if (I.tab === 'parts') { parts.paint(); return; }
    const tab = { wire: wireTab, diff: diffTab, tokens: tokensTab, response: responseTab, attempts: attemptsTab }[I.tab];
    render(tab ? tab(I) : nothing, ob);
  }

  function follow() {
    const [k, id] = refParts(api.selection());
    load(api.current(), k === 'part' ? id : null);
    if (I.call && k !== 'part') parts.paint();
  }
  const offs = [api.on('search', () => { if (I.tab === 'parts') parts.paint(); }), api.on('analyses', () => { if (I.tab === 'parts') parts.paint(); })];
  const offParts = api.parts.on(() => { if (I.tab !== 'parts' && I.call) schedule(); });
  let raf = 0;
  const schedule = () => { if (!raf) raf = requestAnimationFrame(() => { raf = 0; paint(); }); };
  follow();
  paint();
  return {
    select() { follow(); },
    update() { if (I.call && I.call.status === 'running') { I.n = 0; follow(); } },
    focus() { (root.querySelector('.pl') || root.querySelector('.itabs button'))?.focus({ preventScroll: true }); },
    destroy() { parts.destroy(); offParts(); for (const f of offs) f(); cancelAnimationFrame(raf); },
    test() {
      return { n: I.n, loaded: !!I.call, openMs: I.openMs, tab: I.tab, rows: parts.rows.length, shown: parts.shown, renderMs: parts.renderMs, diffMs: I.diff.ms,
        diff: I.diff.res ? { entered: I.diff.res.entered.length, left: I.diff.res.left.length, masked: I.diff.res.masked.length, summarised: I.diff.res.summarised.length, changed: I.diff.res.changed.length, need: I.diff.res.need.length } : null,
        tabs: (t) => setTab(t), diffWith: (vs) => setDiff(vs), expanded: [...parts.exp], kind: kindWords };
    },
  };
}
