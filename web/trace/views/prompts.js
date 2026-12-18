/**
 * trace/views/prompts.js — the Prompts view (D355; kit revision 2): the
 * system prompt and the tool prompts as the model saw them at a call,
 * section by section, with where each came from — the constant of the
 * build (file and line), the class, the instruction file (and whether a
 * cap cut it), the MCP server, the note's key, the summary that replaced
 * messages, a tool's origin — what share of the context each took, when it
 * entered and left the context over the whole trajectory (its presence
 * strip), and its versions (the same source with other bytes: an AGENTS.md
 * edited mid-run, the notes rewritten), each a diff from the one before.
 * The text shows the analyses' citations in place.
 */
import { html, render, nothing } from '/vendor/lit-all.min.js';
import { lineDiff } from '/vendor/chat/tools.js';
import { styleTag, GROUP_TOKENS } from './css.js';
import { markedText, marksOf, selectionIn, prettyBtn, diffSides } from './text.js';
import { groupOf } from '../model/index.js';
import { tok, pct, kindWords, refParts, provWords } from '../words.js';

const CSS = `
.sum { flex: none; padding: 8px 12px; border-bottom: 1px solid var(--bx-border); display: flex; flex-direction: column; gap: 6px; }
.sum .bar2 { height: 12px; }
.cat h4 { position: sticky; top: 0; z-index: 1; margin: 0; padding: 6px 12px; background: var(--bx-panel); border-bottom: 1px solid var(--bx-border);
  color: var(--bx-subtle); font: var(--bx-font-micro); letter-spacing: var(--bx-tracking-micro); text-transform: uppercase; }
.sec2 { border-bottom: 1px solid var(--bx-border); }
.sec2 > .ln { display: grid; grid-template-columns: 12px minmax(140px, 1.1fr) minmax(160px, 2fr) 54px 44px 170px 70px; gap: 8px; align-items: center; min-height: 28px;
  padding: 0 12px; cursor: pointer; }
.sec2 > .ln:hover { background: var(--bx-hover); }
.sec2.on > .ln { background: var(--bx-selection); color: var(--bx-selection-text); }
.sec2 .src { color: var(--bx-muted); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.sec2 .nm { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.strip { position: relative; height: 10px; background: var(--bx-panel-2); border-radius: var(--bx-radius); overflow: hidden; }
.strip i { position: absolute; top: 0; bottom: 0; background: var(--bx-muted); }
.strip b { position: absolute; top: -2px; bottom: -2px; width: 2px; background: var(--bx-focus); }
.vers { font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); color: var(--bx-warn); white-space: nowrap; }
.body2 { padding: 4px 12px 10px 32px; }
.body2 pre { max-height: 420px; overflow: auto; }
.vl { display: flex; gap: 6px; flex-wrap: wrap; margin: 6px 0; align-items: center; }
.dd { margin: 6px 0; font: var(--bx-font-code); letter-spacing: var(--bx-tracking-code); white-space: pre-wrap; background: var(--bx-code-bg); border: 1px solid var(--bx-border); padding: 4px 8px; max-height: 300px; overflow: auto; }
.dd .a { color: var(--bx-diff-add); background: var(--bx-diff-add-bg); display: block; }
.dd .d { color: var(--bx-diff-del); background: var(--bx-diff-del-bg); display: block; }
.dd .h { color: var(--bx-diff-hunk); display: block; }
`;

const CATS = [
  ['sys', 'System prompt', (k) => groupOf(k) === 'sys' && !k.startsWith('harness.')],
  ['instr', 'Instruction files', (k) => k === 'instr.file'],
  ['mcp', 'MCP instructions', (k) => k === 'mcp.instr'],
  ['tools', 'Tool definitions', (k) => k === 'tool.def'],
  ['summary', 'Summaries', (k) => k === 'sys.summary'],
  ['harness', 'The harness\'s own', (k) => k.startsWith('harness.')],
];
const catOf = (k) => (CATS.find(([, , f]) => f(k)) || [null])[0];

export function mount(el, api) {
  const root = el.attachShadow({ mode: 'open' });
  root.innerHTML = `${styleTag(CSS)}<div class="v"></div>`;
  const v = root.querySelector('.v');
  const S = { n: 0, pinned: false, call: null, err: '', open: new Set(), cat: '', q: '', vers: new Map(), diffOpen: new Set(), whyAt: null };
  let raf = 0;
  const later = () => { if (!raf) raf = requestAnimationFrame(() => { raf = 0; paint(); }); };
  const flush = () => { if (raf) { cancelAnimationFrame(raf); raf = 0; paint(); } }; // what a test reads is what is painted
  const offParts = api.parts.on(later);

  async function load(n) {
    if (!n || (n === S.n && S.call)) return;
    S.n = n; S.call = null; S.err = '';
    paint();
    try {
      const c = await api.whole(n);
      if (S.n !== n) return;
      S.call = c;
      await api.parts.ensure(sections(c).map((e) => e.h));
      if (S.n !== n) return;
      for (const e of sections(c)) versions(e.h);
    } catch (e) { S.err = e?.body?.error || e?.message || String(e); }
    paint();
  }
  /** The call's parts that are prompt, not conversation, in order, each once. */
  function sections(c) {
    const seen = new Set();
    const out = [];
    (c?.request?.recipe || []).forEach((e, i) => { if (e.h && catOf(e.kind) && !seen.has(e.h)) { seen.add(e.h); out.push({ ...e, i }); } });
    return out;
  }
  /** A part's versions, oldest first, ending with it: the versionOf chain. */
  async function versions(h) {
    if (S.vers.has(h)) return S.vers.get(h);
    const chain = [h];
    S.vers.set(h, chain);
    let cur = api.parts.meta(h);
    for (let i = 0; cur?.versionOf && i < 12; i++) {
      await api.parts.ensure([cur.versionOf]);
      chain.unshift(cur.versionOf);
      cur = api.parts.meta(cur.versionOf);
    }
    later();
    return chain;
  }

  function strip(m) {
    const N = Math.max(1, api.calls.count);
    return html`<div class="strip" title=${m ? `in ${m.uses} calls: ${m.spans.map(([a, b]) => (a === b ? a : `${a}–${b}`)).join(', ')}` : ''}>
      ${(m?.spans || []).map(([a, b]) => html`<i style="left:${((a - 1) / N) * 100}%;width:${Math.max(0.3, ((b - a + 1) / N) * 100)}%"></i>`)}
      ${S.n ? html`<b style="left:calc(${((S.n - 1) / N) * 100}% - 1px)"></b>` : nothing}</div>`;
  }

  function row(e) {
    const m = api.parts.meta(e.h);
    const on = api.selection() === `part:${e.h}`;
    const open = S.open.has(e.h);
    const chain = S.vers.get(e.h) || [e.h];
    const name = e.kind === 'tool.def' ? (m?.source?.name || toolName(api.parts.text(e.h))) : kindWords(e.kind);
    const share = S.call.usage.in > 0 ? e.tokens / S.call.usage.in : 0;
    return html`<div class="sec2 ${on ? 'on' : ''}" data-h=${e.h}>
      <div class="ln" @click=${() => toggle(e.h)} @contextmenu=${(ev) => { api.dbg.cur = S.n; api.menu(`part:${e.h}`, ev); }} tabindex="0" @keydown=${(ev) => { if (ev.key === 'Enter' || ev.key === ' ') { toggle(e.h); ev.preventDefault(); } }}>
        <i class="sw" style="background:var(${GROUP_TOKENS[groupOf(e.kind)]})"></i>
        <span class="nm">${name}</span>
        <span class="src">${m ? api.provLabel(m) : m === null ? 'not held by the source' : '…'}${m?.source?.cut ? html` <span class="chip warn">cut by a cap</span>` : nothing}</span>
        <span class="num">${tok(e.tokens)}</span><span class="num m">${pct(share)}</span>
        ${strip(m)}
        <span class="vers">${chain.length > 1 ? `${chain.length} versions` : ''}</span>
      </div>
      ${open ? body(e, m, chain) : nothing}
    </div>`;
  }
  function body(e, m, chain) {
    const text = api.parts.text(e.h);
    if (!api.parts.done(e.h)) api.parts.more(e.h, 200000).then(later);
    const range = api.range();
    const marks = marksOf(text, { cites: api.dbg?.cites?.get(e.h), range: range?.h === e.h ? range : null, q: api.dbg?.search?.q || '' });
    const open = m && api.provOpen(m);
    return html`<div class="body2">
      <div class="vl">
        ${m ? html`<span class="m">first in call ${m.first}, last in call ${m.last}, in ${m.uses} calls</span>` : nothing}
        ${m?.source?.kind === 'go' ? html`<span class="chip mono">${m.source.file}:${m.source.line}</span>` : nothing}
        ${m?.source?.sha256 ? html`<span class="chip mono" title=${m.source.sha256}>sha256 ${m.source.sha256.slice(0, 10)}</span>` : nothing}
        ${open ? html`<button class="ib" @click=${open}>Open ${m.source?.kind === 'file' ? 'the file' : 'its source'}</button>` : nothing}
        <button class="ib" @click=${() => { api.dbg.cur = S.n; api.select(`part:${e.h}`); }}>Show in the request</button>
        ${m?.enc === 'b64' ? nothing : prettyBtn(api, () => api.parts.more(e.h, Infinity), nameOf(e, m))}
      </div>
      ${chain.length > 1 ? html`<div class="vl"><span class="m">Versions:</span>${chain.map((h, i) => {
        const vm = api.parts.meta(h);
        return html`<button class="chip ${h === e.h ? 'info' : ''}" title=${h} @click=${() => { api.dbg.cur = vm?.last || S.n; api.select(`part:${h}`); }}>v${i + 1}${vm ? `, calls ${vm.first}–${vm.last}` : ''}</button>`;
      })}<button class="ib" @click=${() => { if (S.diffOpen.has(e.h)) S.diffOpen.delete(e.h); else S.diffOpen.add(e.h); later(); }}>${S.diffOpen.has(e.h) ? 'Hide' : 'Show'} the change from v${chain.length - 1}</button></div>
        ${S.diffOpen.has(e.h) ? verDiff(chain[chain.length - 2], e.h) : nothing}` : nothing}
      ${m?.enc === 'b64' ? html`<p class="m">An image.</p>` : html`<pre class="txt" @mouseup=${(ev) => picked(ev, e.h)}>${markedText(text, marks, 200000)}${!api.parts.done(e.h) ? html`<span class="m"> …</span>` : nothing}</pre>`}
      ${S.whyAt?.h === e.h ? html`<div class="vl"><span class="m">Selected ${S.whyAt.end - S.whyAt.start} units:</span>
        ${api.head?.caps?.analyse ? html`<button class="ib primary" @click=${() => { const w = S.whyAt; S.whyAt = null; api.why({ call: S.n, part: w.h, start: w.start, end: w.end }); }}>Why?</button>` : nothing}
        <button class="ib" @click=${() => { const w = S.whyAt; S.whyAt = null; api.dbg.cur = S.n; api.selectRange(`part:${w.h}`, { h: w.h, start: w.start, end: w.end }); }}>Link to this</button></div>` : nothing}
    </div>`;
  }
  function verDiff(a, b) {
    if (!api.parts.done(a) || !api.parts.done(b)) { Promise.all([api.parts.more(a), api.parts.more(b)]).then(later); return html`<div class="dd m">reading both versions…</div>`; }
    const d = lineDiff('', api.parts.text(a), api.parts.text(b));
    return html`${diffSides(api, a, b)}<div class="dd">${d.lines.map((l) => html`<span class=${l.t === '+' ? 'a' : l.t === '-' ? 'd' : l.t === '@' ? 'h' : ''}>${l.t === '@' ? l.text : `${l.t}${l.text}`}</span>`)}</div>`;
  }
  function picked(ev, h) {
    const r = selectionIn(ev.currentTarget);
    S.whyAt = r ? { h, start: r[0], end: r[1] } : null;
    later();
  }
  function toggle(h) { if (S.open.has(h)) S.open.delete(h); else S.open.add(h); later(); }

  function paint() {
    if (!api.calls.count) {
      render(html`<div class="empty"><b>The prompt was not seen</b>This trajectory is known from its event log only: the system prompt and the tools its agent sent to its model are not visible to xbind.</div>`, v);
      return;
    }
    if (S.err) { render(html`<div class="err">${S.err}</div>`, v); return; }
    if (!S.call) { render(html`<span class="skel" style="width:60%"></span><span class="skel" style="width:40%"></span><span class="skel" style="width:52%"></span>`, v); return; }
    const secs = sections(S.call);
    const q = S.q.trim().toLowerCase();
    const shown = secs.filter((e) => (!S.cat || catOf(e.kind) === S.cat) && (!q || `${kindWords(e.kind)} ${provWords(api.parts.meta(e.h)?.source)} ${api.parts.text(e.h).slice(0, 2000)}`.toLowerCase().includes(q)));
    const total = Math.max(1, S.call.usage.in);
    const byCat = CATS.map(([id, title]) => [id, title, secs.filter((e) => catOf(e.kind) === id)]).filter(([, , l]) => l.length);
    const catTok = (l) => l.reduce((s, e) => s + e.tokens, 0);
    render(html`
      <div class="bar">
        <span class="lbl">At call</span>
        <input type="number" min="1" max=${api.calls.count} .value=${String(S.n)} style="width:84px" aria-label="The call whose prompt is shown"
          @change=${(e) => { S.pinned = true; load(Number(e.target.value)); }}>
        <label class="m"><input type="checkbox" .checked=${!S.pinned} @change=${(e) => { S.pinned = !e.target.checked; if (!S.pinned) load(api.current()); }}> follow the selection</label>
        <span class="sp"></span>
        <input type="text" placeholder="Filter sections" aria-label="Filter the sections" .value=${S.q} @input=${(e) => { S.q = e.target.value; later(); }}>
      </div>
      <div class="sum">
        <div class="bar2">${byCat.map(([id, , l]) => html`<i style="width:${(catTok(l) / total) * 100}%;background:var(${GROUP_TOKENS[groupOf(l[0].kind)]})" title=${id}></i>`)}</div>
        <div style="display:flex;gap:6px;flex-wrap:wrap">
          <button class="chip" aria-pressed=${!S.cat ? 'true' : 'false'} @click=${() => { S.cat = ''; later(); }}>All ${secs.length}, ${tok(catTok(secs))} (${pct(catTok(secs) / total)} of the context)</button>
          ${byCat.map(([id, title, l]) => html`<button class="chip ${S.cat === id ? 'info' : ''}" @click=${() => { S.cat = S.cat === id ? '' : id; later(); }}>${title} ${l.length}, ${tok(catTok(l))}</button>`)}
        </div>
      </div>
      <div class="scroll">${byCat.filter(([id]) => !S.cat || S.cat === id).map(([id, title]) => {
        const list = shown.filter((e) => catOf(e.kind) === id);
        return list.length ? html`<div class="cat"><h4>${title}</h4>${list.map(row)}</div>` : nothing;
      })}</div>`, v);
  }

  function follow() {
    const [k, id] = refParts(api.selection());
    if (!S.pinned) load(api.current());
    if (k === 'part' && S.call && sections(S.call).some((e) => e.h === id)) { S.open.add(id); later(); requestAnimationFrame(() => root.querySelector(`.sec2[data-h="${id}"]`)?.scrollIntoView({ block: 'nearest' })); }
    else later();
  }
  const offs = [api.on('analyses', later), api.on('search', later)];
  follow();
  return {
    select() { follow(); },
    update() { later(); },
    focus() { root.querySelector('.sec2 .ln')?.focus({ preventScroll: true }); },
    destroy() { offParts(); for (const f of offs) f(); cancelAnimationFrame(raf); },
    test() { flush(); return { n: S.n, sections: S.call ? sections(S.call).length : 0, open: [...S.open], versions: [...S.vers.values()].filter((c) => c.length > 1).length }; },
  };
}

/** A section's name: a tool's, else its kind's words */
function nameOf(e, m) { return e.kind === 'tool.def' ? `Tool definition: ${m?.source?.name || 'tool'}` : kindWords(e.kind); }
function toolName(text) { const m = /"name":"([^"]+)"/.exec(text || ''); return m ? m[1] : 'tool'; }
