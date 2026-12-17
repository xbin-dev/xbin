/**
 * trace/views/analyses.js — the Analyses view (D355, D356; kit revision 2):
 * a model's reading of the trajectory. "Summarise this trajectory" (an
 * overview: its phases, how they led on, the decisions, the problems) and
 * "Ask why" (claims about a call, a tool call or a sentence, each citing the
 * request's own words) start one through the source's `analyse`; a
 * finished one is drawn here — the phases as a graph, each selecting its
 * calls; every citation a link that shows the cited words in the request
 * and the prompts, verified or shown as not supported. A source that does
 * not analyse says so here, and nothing else breaks.
 */
import { html, svg, render, nothing } from '/vendor/lit-all.min.js';
import { styleTag } from './css.js';
import { dur, usd, stamp, pct, refParts, kindWords } from '../words.js';

const CSS = `
.ask { flex: none; padding: 8px 12px; border-bottom: 1px solid var(--bx-border); display: flex; flex-direction: column; gap: 6px; }
.ask .row { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.ask textarea { min-height: 54px; }
.state { padding: 6px 12px; border-bottom: 1px solid var(--bx-border); }
.al { flex: none; max-height: 34%; overflow: auto; border-bottom: 1px solid var(--bx-border); }
.ar { display: flex; gap: 8px; align-items: center; min-height: 28px; padding: 2px 12px; cursor: pointer; border-left: 3px solid transparent; }
.ar:hover { background: var(--bx-hover); }
.ar.on { background: var(--bx-selection); color: var(--bx-selection-text); border-left-color: var(--bx-focus); }
.ar .q { flex: 1; min-width: 0; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.det { padding: 10px 12px; display: flex; flex-direction: column; gap: 12px; }
.det h3 { margin: 0; font: var(--bx-font-title); letter-spacing: var(--bx-tracking-ui); }
.det h4 { margin: 0 0 4px; color: var(--bx-subtle); font: var(--bx-font-micro); letter-spacing: var(--bx-tracking-micro); text-transform: uppercase; }
.pg { position: relative; padding-top: 34px; }
.pg svg { position: absolute; left: 0; top: 0; width: 100%; height: 34px; overflow: visible; }
.pg .ph { display: flex; gap: 6px; }
.pg .p { min-width: 92px; padding: 6px 8px; border: 1px solid var(--bx-border); border-top: 4px solid var(--bx-muted); border-radius: var(--bx-radius); background: var(--bx-panel-2);
  cursor: pointer; display: flex; flex-direction: column; gap: 2px; }
.pg .p:hover { background: var(--bx-hover); }
.pg .p b { font: var(--bx-font-ui); letter-spacing: var(--bx-tracking-ui); }
.pg .p .m { white-space: nowrap; }
.pg .p .s { color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.pg .lab { position: absolute; top: 0; transform: translateX(-50%); color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); white-space: nowrap; }
.it { display: flex; flex-direction: column; gap: 3px; padding: 6px 0 6px 10px; border-left: 3px solid var(--bx-border); }
.it.bad { border-left-color: var(--bx-danger); } .it.warn { border-left-color: var(--bx-warn); } .it.info { border-left-color: var(--bx-info); }
.it.no { border-left-color: var(--bx-danger); }
.cites { display: flex; flex-direction: column; gap: 3px; }
.cite { display: flex; gap: 8px; align-items: baseline; text-align: left; background: none; border: 0; padding: 0; cursor: pointer; color: inherit; }
.cite q { font: var(--bx-font-code); letter-spacing: var(--bx-tracking-code); padding: 0 3px; background: var(--bx-ok-bg); outline: 1px solid var(--bx-ok); border-radius: var(--bx-radius); }
.cite.no q { background: var(--bx-danger-bg); outline-color: var(--bx-danger); text-decoration: line-through; }
.cite:hover q { outline-width: 2px; }
`;
const PHASE_TOKEN = { explore: '--bx-term-blue', implement: '--bx-term-green', verify: '--bx-term-cyan', detour: '--bx-term-yellow', stuck: '--bx-term-red', recover: '--bx-term-magenta', wait: '--bx-subtle' };
const REFUSED = {
  unsupported: 'Analyses are not served for this trajectory yet: the analyst arrives with a later update.',
  forbidden: 'You may read this trajectory, but starting an analysis is a participant\'s.',
};

export function mount(el, api) {
  const root = el.attachShadow({ mode: 'open' });
  root.innerHTML = `${styleTag(CSS)}<div class="v"></div>`;
  const v = root.querySelector('.v');
  const d = api.dbg;
  const S = { open: '', model: '', question: '', target: null, busy: '', state: '', err: '' };
  let raf = 0;
  const later = () => { if (!raf) raf = requestAnimationFrame(() => { raf = 0; paint(); }); };

  function targetNow() {
    if (S.target) return S.target;
    const [k, id] = refParts(api.selection());
    const n = api.current();
    const r = api.range();
    if (k === 'part' && r?.h === id) return { call: n || undefined, part: id, start: r.start, end: r.end };
    if (k === 'tool') return { tool: id, call: n || undefined };
    if (k === 'finding') { const f = api.findings().find((x) => x.id === id); if (f?.calls) return { calls: f.calls }; }
    return n ? { call: n } : {};
  }
  const targetWords = (t) => {
    if (!t || !Object.keys(t).length) return 'the whole trajectory';
    const w = [];
    if (t.call) w.push(`call ${t.call}`);
    if (t.calls) w.push(`calls ${t.calls[0]}–${t.calls[1]}`);
    if (t.tool) { const s = api.steps.tools.get(t.tool); w.push(`tool call ${s ? s.name : t.tool}`); }
    if (t.msg) w.push(`message ${t.msg}`);
    if (t.part) { const m = api.parts.meta(t.part); w.push(`${m ? kindWords(m.kind) : 'a part'}${t.start !== undefined ? `, units ${t.start}–${t.end}: "${api.parts.text(t.part).slice(t.start, Math.min(t.end, t.start + 80))}"` : ''}`); }
    return w.join(', ');
  };

  async function start(kind) {
    const target = kind === 'overview' ? {} : targetNow();
    const req = { kind, target };
    if (kind === 'why') { if (!S.question.trim()) { S.err = 'Say what you want to know: the question is what the analyst answers.'; later(); return; } req.question = S.question.trim(); }
    if (S.model) req.model = S.model;
    S.busy = kind; S.err = ''; S.state = 'queued';
    later();
    try {
      const a = await d.analyse(req, { onState: (x) => { S.state = x.status; later(); } });
      if (a) { S.open = a.id; if (kind === 'why') { S.question = ''; S.target = null; } }
    } catch (e) {
      S.err = REFUSED[e?.body?.code] || e?.body?.error || e?.message || String(e);
    }
    S.busy = ''; S.state = '';
    later();
  }

  /** Show a cited range in the request and the prompts. */
  function goCite(c, call) {
    if (call) { d.cur = call; d._lastCall = call; }
    api.selectRange(`part:${c.part}`, { h: c.part, start: c.start, end: c.end });
  }
  const citeView = (c, call) => html`<button class="cite ${c.ok ? '' : 'no'}" title=${c.ok ? `verified${c.fixed ? ' (the range was moved to where the quote is)' : ''}: show it in the request` : `not verified: ${c.why || 'the quote is not at its range'}`}
      @click=${() => goCite(c, call)}><q>${c.quote}</q><span class="m">${c.ok ? (c.fixed ? 'verified, moved' : 'verified') : 'not supported by the request'}</span></button>`;

  function phaseGraph(a) {
    const ov = a.overview;
    const total = ov.phases.reduce((s, p) => s + weight(p), 0) || 1;
    const centers = new Map();
    let acc = 0;
    for (const p of ov.phases) { const w = weight(p); centers.set(p.id, ((acc + w / 2) / total) * 100); acc += w; }
    const arcs = ov.edges.filter((e) => e.kind !== 'then' && centers.has(e.from) && centers.has(e.to));
    return html`<div class="pg">
      <svg viewBox="0 0 100 34" preserveAspectRatio="none" aria-hidden="true">${arcs.map((e) => {
        const x0 = centers.get(e.from), x1 = centers.get(e.to);
        return svg`<path d=${`M ${x0} 34 C ${x0} 4, ${x1} 4, ${x1} 34`} fill="none" stroke="var(--bx-warn)" stroke-width="1.5" vector-effect="non-scaling-stroke" stroke-dasharray=${e.kind === 'detour' ? '4 3' : ''}></path>`;
      })}</svg>
      ${arcs.map((e) => html`<span class="lab" style="left:${(centers.get(e.from) + centers.get(e.to)) / 2}%">${e.kind}: ${e.from} to ${e.to}</span>`)}
      <div class="ph">${ov.phases.map((p) => html`<div class="p" style="flex:${weight(p)} 1 0;border-top-color:var(${PHASE_TOKEN[p.kind] || '--bx-muted'})" tabindex="0" role="button"
          title=${p.summary} @click=${() => focusCalls(p.calls)} @keydown=${(e) => { if (e.key === 'Enter') focusCalls(p.calls); }}>
        <b>${p.title}</b><span class="m">${p.kind}, calls ${p.calls[0]}–${p.calls[1]}</span><span class="s">${p.outcome}</span><span class="m">${pct(p.confidence)} sure</span></div>`)}</div>
    </div>`;
    function weight(p) { return Math.max(1, p.calls[1] - p.calls[0] + 1); }
  }
  function focusCalls(r) { d.select(`call:${r[0]}`); d.emit('focus', r); api.show('graph'); }

  function detail(a) {
    if (!a) return nothing;
    const meta = html`<div class="m">${a.model}, asked by ${a.by || 'someone'} ${a.at ? `on ${stamp(a.at)}` : ''}, took ${dur(a.ms)}, ${usd(a.cost)}${a.rounds > 1 ? ', after one repair round' : ''}</div>`;
    if (a.status !== 'done') return html`<div class="det"><h3>${a.kind === 'overview' ? 'Overview' : 'Why'}: ${a.status}</h3>${meta}${a.error ? html`<div class="err">${a.error}</div>` : nothing}</div>`;
    if (a.overview) {
      const ov = a.overview;
      return html`<div class="det"><h3>How this trajectory went</h3>${meta}
        ${phaseGraph(a)}
        ${ov.decisions.length ? html`<div><h4>Decisions</h4>${ov.decisions.map((x) => html`<div class="it"><span><button class="lnk" @click=${() => d.select(`call:${x.call}`)}>call ${x.call}</button> ${x.text}</span>
          <div class="cites">${x.cites.map((c) => citeView(c, x.call))}</div></div>`)}</div>` : nothing}
        ${ov.problems.length ? html`<div><h4>Problems</h4>${ov.problems.map((x) => html`<div class="it ${x.severity}"><span><button class="lnk" @click=${() => focusCalls(x.calls)}>calls ${x.calls[0]}–${x.calls[1]}</button> ${x.text}</span>
          <div class="cites">${x.cites.map((c) => citeView(c, x.calls[0]))}</div></div>`)}</div>` : nothing}
        ${rejected(a)}</div>`;
    }
    if (a.answer) {
      const call = a.target?.call;
      return html`<div class="det"><h3>${a.question || 'Why'}</h3>${meta}<div class="m">About ${targetWords(a.target)}.</div>
        ${a.answer.claims.map((c) => html`<div class="it ${c.supported ? '' : 'no'}"><span>${c.text}${c.supported ? nothing : html` <span class="chip bad">not supported by the request</span>`}</span>
          <div class="cites">${c.cites.map((x) => citeView(x, call))}</div></div>`)}
        ${rejected(a)}</div>`;
    }
    return html`<div class="det">${meta}<p class="m">It wrote nothing.</p></div>`;
  }
  const rejected = (a) => (a.rejected?.length ? html`<div><h4>Citations the host rejected</h4>${a.rejected.map((c) => html`<div class="it no"><q>${c.quote}</q><span class="m">${c.why || ''}</span></div>`)}</div>` : nothing);

  function paint() {
    const h = api.head;
    const can = !!h?.caps?.analyse;
    const models = [...new Set([h?.agent?.model, ...(h?.models || [])].filter(Boolean))];
    const list = d.analyses;
    if (!S.open && list.length) S.open = list[0].id;
    const open = S.open ? d.analysis.get(S.open) : null;
    if (S.open && !open && !S.reading) { S.reading = S.open; d.readAnalysis(S.open).then(() => { S.reading = ''; later(); }); }
    const t = targetNow();
    render(html`
      <div class="ask">
        <div class="row">
          <select aria-label="The model that analyses" @change=${(e) => { S.model = e.target.value; }}>
            <option value="">the workspace's agent model</option>${models.map((m) => html`<option value=${m} ?selected=${S.model === m}>${m}</option>`)}
          </select>
          <button class="ib primary" ?disabled=${!can || !!S.busy} @click=${() => start('overview')} title=${can ? 'A model reads the trajectory and writes its phases, decisions and problems' : 'Starting an analysis is a participant\'s'}>Summarise this trajectory</button>
        </div>
        <textarea placeholder="Ask why the agent did this here…" aria-label="Your question" .value=${S.question} ?disabled=${!can}
          @input=${(e) => { S.question = e.target.value; }} @keydown=${(e) => { if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) start('why'); }}></textarea>
        <div class="row"><span class="m">About ${targetWords(t)}</span>${S.target ? html`<button class="lnk" @click=${() => { S.target = null; later(); }}>use the selection instead</button>` : nothing}
          <span style="flex:1"></span><button class="ib" ?disabled=${!can || !!S.busy} @click=${() => start('why')}>Ask why</button></div>
        ${!can && h ? html`<div class="m">${h.source === 'acp' ? 'Nothing to analyse: no request of this trajectory was seen.' : 'You may read this trajectory, but starting an analysis is a participant\'s.'}</div>` : nothing}
      </div>
      ${S.busy ? html`<div class="state bx-working">${S.busy === 'overview' ? 'Summarising' : 'Asking'}: ${S.state || 'starting'}…</div>` : nothing}
      ${S.err ? html`<div class="err">${S.err}</div>` : nothing}
      ${d.analysesError ? html`<div class="err">${d.analysesError}</div>` : nothing}
      ${list.length ? html`<div class="al" role="list">${list.map((a) => html`<div class="ar ${S.open === a.id ? 'on' : ''} ${a.status === 'running' || a.status === 'queued' ? 'bx-working' : ''}" role="listitem" tabindex="0"
          @click=${() => { S.open = a.id; later(); }} @keydown=${(e) => { if (e.key === 'Enter') { S.open = a.id; later(); } }}>
          <span class="chip ${a.kind === 'overview' ? 'info' : ''}">${a.kind === 'overview' ? 'overview' : 'why'}</span>
          <span class="q">${a.question || (a.kind === 'overview' ? 'How the trajectory went' : targetWords(a.target))}</span>
          <span class="m">${a.status === 'done' ? a.model : a.status}</span></div>`)}</div>`
        : html`<div class="empty"><b>No analyses yet</b>${can ? 'Summarise the trajectory, or select a call, a tool call or words of a part and ask why.' : 'None were written for this trajectory.'}</div>`}
      <div class="scroll">${detail(open)}</div>`, v);
  }
  const offs = [api.on('analyses', later), d.on('why', (t) => { S.target = t; later(); requestAnimationFrame(() => root.querySelector('textarea')?.focus()); })];
  if (d.whyTarget) S.target = d.whyTarget;
  paint();
  return {
    select() { later(); },
    update() { later(); },
    focus() { root.querySelector('textarea, button')?.focus({ preventScroll: true }); },
    destroy() { for (const f of offs) f(); cancelAnimationFrame(raf); },
    test() { return { open: S.open, list: d.analyses.length, busy: S.busy, err: S.err }; },
  };
}
