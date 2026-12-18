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
 *
 * Rev. 3: the model picker offers what the source says an analysis may use
 * (AnalysesPage.offer) and the budget each kind may spend is said before it
 * starts; a running one shows what it is doing and what it spent, under the
 * one working mark, with Stop (a source with stopAnalysis); the kit's own
 * findings go with a start as hints (store.js hintsOf).
 *
 * Rev. 4: the element a Why is about is shown under "About …" — in the ask
 * form before asking and in a Why's detail beside its answer: a message's
 * or the reasoning's text, a tool call (its name and arguments) and its
 * result, a part's selected range, a call's answer — a few lines with Show
 * all, in the kit's text block, read lazily from the source ("not kept"
 * when it can't be read). A failed or stopped analysis says so once, in its
 * detail, with Ask again.
 */
import { html, svg, render, nothing } from '/vendor/lit-all.min.js';
import { styleTag } from './css.js';
import { dur, usd, stamp, pct, refParts, kindWords, tok } from '../words.js';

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
.budget { color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.budget.big { color: var(--bx-warn); }
.state { display: flex; gap: 8px; align-items: center; }
.state .grow { flex: 1; min-width: 0; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.det .err { white-space: pre-wrap; margin: 0; }
.el { display: flex; flex-direction: column; gap: 4px; }
.el .eh { display: flex; gap: 8px; align-items: baseline; }
.el pre.txt { max-height: 9.5em; overflow: hidden; position: relative; }
.el pre.txt.all { max-height: 50vh; overflow: auto; }
.el .eh .lnk { margin-left: auto; }
.again { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
`;
const PHASE_TOKEN = { explore: '--bx-term-blue', implement: '--bx-term-green', verify: '--bx-term-cyan', detour: '--bx-term-yellow', stuck: '--bx-term-red', recover: '--bx-term-magenta', wait: '--bx-subtle' };
const REFUSED = {
  unsupported: 'Analyses are not served for this trajectory',
  forbidden: 'You may read this trajectory, but starting an analysis is a participant\'s.',
};
/** A refused start in words: the source says why (xbind: what was not kept, what it can't run); unsupported leads with that it isn't served. */
const refusedWords = (e) => {
  const code = e?.body?.code, why = e?.body?.error || '';
  if (code === 'unsupported') return `${REFUSED.unsupported}${why ? `: ${why}` : '.'}`;
  return why || REFUSED[code] || e?.message || String(e);
};
/** What an AnalysisBudget comes to, in words. */
const budgetWords = (b) => (b ? `up to ${b.calls} model calls and ${tok(b.tokens)} prompt tokens${b.windows ? `, ${b.windows} windows read side by side` : ''}` : '');
const usedWords = (u, b) => (u ? `${u.calls}${b ? ` of ${b.calls}` : ''} calls, ${tok(u.tokens)} tokens` : '');

export function mount(el, api) {
  const root = el.attachShadow({ mode: 'open' });
  root.innerHTML = `${styleTag(CSS)}<div class="v"></div>`;
  const v = root.querySelector('.v');
  const d = api.dbg;
  const S = { open: '', model: '', question: '', target: null, busy: '', busyId: '', state: '', progress: '', used: null, budget: null, err: '' };
  const all = new Set(); // element blocks shown whole (Show all), by key
  const calls = new Map(); // n → a call read whole for its answer (null: not kept), or a promise
  const followed = new Set(); // running analyses this view polls (one it started, or one found running)
  let raf = 0;
  const later = () => { if (!raf) raf = requestAnimationFrame(() => { raf = 0; paint(); }); };
  // a test that reads this view's state then reads its DOM must see one moment: a paint that is owed is made first
  const flush = () => { if (raf) { cancelAnimationFrame(raf); raf = 0; paint(); } };

  function targetNow() {
    if (S.target) return S.target;
    const [k, id] = refParts(api.selection());
    const n = api.current();
    const r = api.range();
    if (k === 'part' && r?.h === id) return { call: n || undefined, part: id, start: r.start, end: r.end };
    if (k === 'tool') return { tool: id, call: n || undefined };
    if (k === 'msg') return { msg: id, call: n || undefined };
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

  // ---- the element a Why is about: its text, read lazily ----
  const LINES = 6; // the lines a block shows before Show all
  const FIRST = 4000; // units of a part read first; Show all reads the rest
  /** A part's text as far as it is read, asking for more when it wants more: a string, null while it is read, false when the source does not keep it. */
  function partText(h, want = FIRST) {
    const m = api.parts.meta(h);
    if (m === undefined) { api.parts.ensure([h]).then(later); return null; }
    if (m === null) return false;
    const t = api.parts.text(h);
    if (!api.parts.done(h) && t.length < Math.min(want, m.units ?? want)) { api.parts.more(h, want).then(later, later); return t || null; }
    return t;
  }
  /** A call read whole (its answer), kept: the call, null while it is read, false when it can't be. */
  function callOf(n) {
    const c = calls.get(n);
    if (c !== undefined) return c && typeof c.then === 'function' ? null : c;
    calls.set(n, api.whole(n).then((x) => { calls.set(n, x); later(); }, () => { calls.set(n, false); later(); }));
    return null;
  }
  /** The blocks that show a target's element: [{key, label, text (null reading, false not kept), mark?: [a, b], whole?: h}]. */
  function blocksOf(t) {
    if (!t) return [];
    const out = [];
    const part = (key, label, h, range) => {
      const whole = all.has(key);
      const text = partText(h, whole ? Infinity : range ? Math.max(FIRST, range[1] + 200) : FIRST);
      out.push({ key, label, h, text: typeof text === 'string' && range && !whole ? text.slice(range[0], range[1]) : text, mark: whole && range ? range : null, range });
    };
    if (t.part) {
      const m = api.parts.meta(t.part);
      const what = m ? kindWords(m.kind) : 'the part';
      part(`p:${t.part}`, t.start !== undefined ? `${what}, the words asked about (units ${t.start}–${t.end})` : what, t.part, t.start !== undefined ? [t.start, t.end] : null);
    } else if (t.tool) {
      const s = api.steps.tools.get(t.tool);
      if (!s) out.push({ key: `t:${t.tool}`, label: `tool call ${t.tool}`, text: false });
      else {
        out.push({ key: `t:${t.tool}`, label: `tool call: ${s.name}`, text: prettyArgs(s.argsPreview) });
        if (s.result) part(`r:${t.tool}`, 'its result', s.result);
        else out.push({ key: `r:${t.tool}`, label: 'its result', text: s.status === 'running' ? 'still running' : 'none' });
      }
    } else if (t.msg) {
      const st = api.steps.list.find((x) => (x.kind === 'msg' || x.kind === 'steer') && x.msg === t.msg);
      if (st?.part) part(`m:${t.msg}`, st.role === 'user' || st.kind === 'steer' ? 'the person\'s message' : st.role === 'thought' ? 'the agent\'s thought' : 'the agent\'s message', st.part);
      else out.push({ key: `m:${t.msg}`, label: `message ${t.msg}`, text: false });
    } else if (t.call) {
      const c = callOf(t.call);
      if (!c) out.push({ key: `c:${t.call}`, label: 'its answer', text: c });
      else {
        const r = c.response || {};
        if (r.reasoning && api.parts.meta(r.reasoning)?.kind === 'reasoning.opaque') out.push({ key: `cr:${t.call}`, label: 'its reasoning', text: false, opaque: true });
        else if (r.reasoning) part(`cr:${t.call}`, 'its reasoning', r.reasoning);
        if (r.part) part(`ca:${t.call}`, 'its answer', r.part);
        for (const id of (r.toolCalls || []).slice(0, 4)) {
          const s = api.steps.tools.get(id);
          out.push({ key: `ct:${id}`, label: `the tool call it asked for: ${s ? s.name : id}`, text: s ? prettyArgs(s.argsPreview) : false });
        }
        if (!r.reasoning && !r.part && !(r.toolCalls || []).length) out.push({ key: `c:${t.call}`, label: 'its answer', text: false });
      }
    }
    return out;
  }
  const prettyArgs = (a) => { if (!a) return ''; try { return JSON.stringify(JSON.parse(a), null, 2); } catch { return a; } };
  /** The element, under "About …": a few lines each, Show all; "not kept" when the source can't say. */
  function elementView(t, where) {
    const blocks = blocksOf(t);
    if (!blocks.length) return nothing;
    return html`<div class="el" data-el=${where}>${blocks.map((b) => {
      const key = `${where}:${b.key}`, whole = all.has(b.key);
      const long = typeof b.text === 'string' && (b.text.split('\n').length > LINES || b.text.length > LINES * 90 || (b.range && !whole));
      const body = b.text === null ? html`<span class="m bx-working">reading</span>`
        : b.opaque ? html`<span class="m">opaque: the provider sent it encrypted, its words are not known</span>`
        : b.text === false ? html`<span class="m">not kept: the source does not hold it</span>`
        : b.mark ? html`${b.text.slice(0, b.mark[0])}<mark>${b.text.slice(b.mark[0], b.mark[1])}</mark>${b.text.slice(b.mark[1])}` : b.text || html`<span class="m">empty</span>`;
      return html`<div class="eh"><span class="m">${b.label}</span>${long || whole ? html`<button class="lnk" data-key=${key} @click=${() => { if (whole) all.delete(b.key); else all.add(b.key); later(); }}>${whole ? 'Show less' : b.range ? 'Show the whole part' : 'Show all'}</button>` : nothing}</div>
        <pre class="txt ${whole ? 'all' : ''}" data-block=${b.key}>${body}</pre>`;
    })}</div>`;
  }

  /** Ask again: the same question about the same element (a failed or stopped one). */
  function again(a) {
    if (a.kind === 'overview') { start('overview'); return; }
    S.question = a.question || '';
    S.target = a.target || null;
    start('why');
  }

  async function start(kind) {
    const target = kind === 'overview' ? {} : targetNow();
    const req = { kind, target };
    if (kind === 'why') { if (!S.question.trim()) { S.err = 'Say what you want to know: the question is what the analyst answers.'; later(); return; } req.question = S.question.trim(); }
    if (S.model) req.model = S.model;
    S.busy = kind; S.busyId = ''; S.err = ''; S.state = 'starting'; S.progress = ''; S.used = null; S.budget = d.offer?.[kind] || null;
    later();
    try {
      const a = await d.analyse(req, { onState: (x) => { S.busyId = x.id; S.open = x.id; S.state = x.status; S.progress = x.progress || ''; S.used = x.used || null; later(); } });
      if (a) {
        S.open = a.id;
        if (a.status === 'done' && kind === 'why') { S.question = ''; S.target = null; }
        // failed or stopped: said once, in its detail (opened above), with Ask again
      }
    } catch (e) {
      S.err = refusedWords(e);
    }
    S.busy = ''; S.busyId = ''; S.state = ''; S.progress = '';
    later();
  }

  /** Stop a running analysis: the one being started here, or the one open. */
  async function stop(id) {
    if (!id) return;
    try { await d.stopAnalysis(id); } catch (e) { S.err = `Could not stop it: ${e?.body?.error || e?.message || e}`; }
    later();
  }
  /** A running analysis found in the list (started elsewhere, or before a reload): follow it so its progress shows. */
  function followRunning() {
    for (const a of d.analyses) {
      if ((a.status === 'running' || a.status === 'queued') && !followed.has(a.id) && a.id !== S.busyId) {
        followed.add(a.id);
        d.follow(a.id).catch(() => null).finally(() => { followed.delete(a.id); later(); });
      }
    }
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
    const meta = html`<div class="m">${a.model}, asked by ${a.by || 'someone'} ${a.at ? `on ${stamp(a.at)}` : ''}, took ${dur(a.ms)}${a.used ? `, ${usedWords(a.used)}` : ''}${a.cost != null ? `, ${usd(a.cost)}` : ''}${a.rounds > 1 ? ', after one repair round' : ''}</div>`;
    const live = a.status === 'running' || a.status === 'queued';
    const about = a.kind === 'why' ? html`<div class="m">About ${targetWords(a.target)}.</div>${elementView(a.target, 'detail')}` : nothing;
    if (a.status !== 'done') {
      const words = { running: 'running', queued: 'waiting to start', error: 'failed', stopped: 'stopped' }[a.status] || a.status;
      const ended = a.status === 'error' || a.status === 'stopped';
      return html`<div class="det" data-status=${a.status}><h3>${a.kind === 'overview' ? 'Overview' : a.question || 'Why'} <span class="chip ${ended ? 'bad' : ''}">${words}</span></h3>${meta}${about}
        ${live && a.id !== S.busyId ? html`<div class="state bx-working"><span class="grow">${a.progress || 'reading the trajectory'}</span>${typeof d.src.stopAnalysis === 'function' ? html`<button class="ib" @click=${() => stop(a.id)}>Stop</button>` : nothing}</div>` : nothing}
        ${ended ? html`<div class="err" role="alert">${a.error || (a.status === 'stopped' ? 'It was stopped before it answered.' : 'It ended without an answer.')}</div>
          <div class="again"><button class="ib primary" ?disabled=${!api.head?.caps?.analyse || !!S.busy} @click=${() => again(a)}>${a.kind === 'overview' ? 'Summarise again' : 'Ask again'}</button>
            <span class="m">${a.kind === 'overview' ? 'A new overview' : 'The same question about the same element'}, on your quota.</span></div>` : nothing}</div>`;
    }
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
      return html`<div class="det"><h3>${a.question || 'Why'}</h3>${meta}${about}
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
    const offer = d.offer;
    const models = offer?.models?.length ? offer.models : [...new Set([h?.agent?.model, ...(h?.models || [])].filter(Boolean))];
    const list = d.analyses;
    followRunning();
    const running = list.find((a) => a.id === S.busyId) || null;
    const big = (offer?.overview?.windows || 0) > 0;
    if (!S.open && list.length) S.open = list[0].id;
    const open = S.open ? d.analysis.get(S.open) : null;
    if (S.open && !open && !S.reading) { S.reading = S.open; d.readAnalysis(S.open).then(() => { S.reading = ''; later(); }); }
    const t = targetNow();
    render(html`
      <div class="ask">
        <div class="row">
          <select aria-label="The model that analyses" ?disabled=${!can} @change=${(e) => { S.model = e.target.value; }}>
            <option value="">${offer?.model ? `the conversation's model (${offer.model})` : 'the workspace\'s agent model'}</option>${models.filter((m) => m !== offer?.model).map((m) => html`<option value=${m} ?selected=${S.model === m}>${m}</option>`)}
          </select>
          <button class="ib primary" ?disabled=${!can || !!S.busy} @click=${() => start('overview')} title=${can ? 'A model reads the trajectory and writes its phases, decisions and problems' : 'Starting an analysis is a participant\'s'}>Summarise this trajectory</button>
        </div>
        <textarea placeholder="Ask why the agent did this here…" aria-label="Your question" .value=${S.question} ?disabled=${!can}
          @input=${(e) => { S.question = e.target.value; }} @keydown=${(e) => { if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) start('why'); }}></textarea>
        <div class="row"><span class="m">About ${targetWords(t)}</span>${S.target ? html`<button class="lnk" @click=${() => { S.target = null; later(); }}>use the selection instead</button>` : nothing}
          <span style="flex:1"></span><button class="ib" ?disabled=${!can || !!S.busy} @click=${() => start('why')}>Ask why</button></div>
        ${elementView(t, 'ask')}
        ${can && offer ? html`<div class="budget ${big ? 'big' : ''}">Summarising ${big ? 'this long trajectory' : 'it'}: ${budgetWords(offer.overview)}. Asking why: ${budgetWords(offer.why)}. On your quota.</div>` : nothing}
        ${!can && h ? html`<div class="m">${h.source === 'acp' ? 'Nothing to analyse: no request of this trajectory was seen.' : api.host?.id === 'xbind' ? 'An analysis can\'t be started here now: this workspace runs one on its LLM connector, with xbin Agent, and one of them isn\'t available to you.' : 'You may read this trajectory, but starting an analysis is a participant\'s.'}</div>` : nothing}
      </div>
      ${S.busy ? html`<div class="state bx-working" role="status"><span class="grow">${S.busy === 'overview' ? 'Summarising' : 'Asking'}: ${S.progress || S.state || 'starting'}${S.used ? `, ${usedWords(S.used, S.budget)}` : ''}</span>
        ${S.busyId && typeof d.src.stopAnalysis === 'function' && running ? html`<button class="ib" @click=${() => stop(S.busyId)}>Stop</button>` : nothing}</div>` : nothing}
      ${S.err ? html`<div class="err">${S.err}</div>` : nothing}
      ${d.analysesError ? html`<div class="err">${d.analysesError}</div>` : nothing}
      ${list.length ? html`<div class="al" role="list">${list.map((a) => html`<div class="ar ${S.open === a.id ? 'on' : ''} ${a.status === 'running' || a.status === 'queued' ? 'bx-working' : ''}" role="listitem" tabindex="0"
          @click=${() => { S.open = a.id; later(); }} @keydown=${(e) => { if (e.key === 'Enter') { S.open = a.id; later(); } }}>
          <span class="chip ${a.kind === 'overview' ? 'info' : ''}">${a.kind === 'overview' ? 'overview' : 'why'}</span>
          <span class="q">${a.question || (a.kind === 'overview' ? 'How the trajectory went' : targetWords(a.target))}</span>
          <span class="m">${a.status === 'done' ? a.model : a.status === 'error' ? 'failed' : a.status}</span></div>`)}</div>`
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
    test() {
      flush();
      const a = S.open ? d.analysis.get(S.open) : null;
      const cites = (l) => (l || []).map((c) => ({ ok: !!c.ok, fixed: !!c.fixed, part: c.part, start: c.start, end: c.end }));
      const els = (where) => [...root.querySelectorAll(`[data-el=${where}] pre[data-block]`)].map((x) => ({ block: x.dataset.block, text: x.textContent }));
      return { open: S.open, list: d.analyses.length, busy: S.busy, busyId: S.busyId, err: S.err, progress: S.progress, offer: d.offer ? { models: d.offer.models, model: d.offer.model, overview: d.offer.overview } : null,
        element: { ask: els('ask'), detail: els('detail') },
        statuses: d.analyses.map((x) => x.status),
        detail: a ? { status: a.status, kind: a.kind, rounds: a.rounds, rejected: (a.rejected || []).length, error: a.error || '',
          claims: (a.answer?.claims || []).map((c) => ({ supported: !!c.supported, cites: cites(c.cites) })),
          phases: (a.overview?.phases || []).length, decisions: (a.overview?.decisions || []).map((x) => cites(x.cites)) } : null };
    },
  };
}
