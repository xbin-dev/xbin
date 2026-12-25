/**
 * chat/workflow.js — the workflow card (/vendor/chat/workflow.js, revision
 * 13; D411): a script that started and combines many agents, watched while
 * it runs and read when it is done. It is a tool call's card — cards.js
 * toolView draws it for a `tool` block that has `workflow`, the view
 * /vendor/chat/workflow-model.js describes — and not a kind of its own: a
 * page with an older kit draws the same block as the call it is, in words.
 *
 * What it answers at a glance, in this order: is it moving (the live line,
 * "running 2:41"), how far (agents answered of all), what went wrong, what
 * it cost — its line — then what it is doing now: the phases, each a row
 * with a cell per agent, the agents at work under it with their last step,
 * and the last lines of its log. Finished phases are their row alone.
 *
 *   few agents (workflow-model.js ROWS) are a row each. A phase of more is
 *   its cells, with rows for those worth one: the ones at work, each in a
 *   row that holds still (lanes), the ones that failed, and any whose cell
 *   was pressed or has the keyboard. Every one of them on request.
 *
 *   an agent, pressed, says what it did and what it answered, where the
 *   host has that: its answer (ChatCtx.loadWorkflow asks for the detail),
 *   its own transcript, folded (ctx.agentBlocks, loadAgent), its
 *   conversation (openAgent). None of it is asked for before that.
 *
 *   done, the card is its line and what it came to, two lines of it; it
 *   stays open for a reader who opened something in it.
 *
 * What the reader opened inside is kept in the block's bag (ChatCtx.state),
 * for a host's folds may only ever open; wfRev is what a row is drawn again
 * for. A time that moves moves by itself (ticking): once a second its text
 * is set, and nothing is drawn.
 */
import { html, nothing, repeat, directive, AsyncDirective } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import { md } from '/vendor/chat/md.js';
import { inlineCall } from '/vendor/chat/pretty-model.js';
import { inlinePretty } from '/vendor/chat/pretty.js';
import { textView, clipView, prettyView, diagnoseButton } from '/vendor/chat/cards.js';
import {
  WF, ROWS, FAILED_ROWS, over, stateOf, agentState, agentKey, agentWords, phasesOf, phaseWords, phaseTitle, headFacts, tokenWords, stepWords, clock, spent, lanes, scriptName,
  resultOf, answerOf, jsonOf, gistOf, argsText,
} from '/vendor/chat/workflow-model.js';

// ---- a time that moves -------------------------------------------------------------------------

const clocks = new Set();
let timer = 0;
const nowS = () => Date.now() / 1000;

function tick() {
  if (globalThis.document && document.hidden) return;
  for (const c of [...clocks]) c.tick();
  if (!clocks.size) { clearInterval(timer); timer = 0; }
}

/** ticking(started, ended): how long, as a clock, kept true once a second while it has not ended (seconds since the epoch). */
class Ticking extends AsyncDirective {
  render(started, ended) { return started ? clock(spent({ started, ended }, nowS())) : ''; }
  update(part, [started, ended]) {
    this.node = part.parentNode;
    this.from = started;
    this.live = !!started && !ended;
    this.hold();
    return this.render(started, ended);
  }
  hold() {
    if (!this.live) { clocks.delete(this); return; }
    clocks.add(this);
    timer ||= setInterval(tick, 1000);
  }
  tick() {
    if (!this.isConnected || (this.node && !this.node.isConnected)) { clocks.delete(this); return; } // (drawn again, it takes hold again)
    this.setValue(clock(spent({ started: this.from }, nowS())));
  }
  disconnected() { clocks.delete(this); }
  reconnected() { this.hold(); }
}
export const ticking = directive(Ticking);

// ---- what the reader opened in it ----------------------------------------------------------------

const bags = new WeakMap(); // a ctx without `state`: its blocks' bags here
function mem(ctx, b) {
  let bag;
  if (ctx.state) bag = ctx.state(b);
  else {
    let m = bags.get(ctx);
    if (!m) bags.set(ctx, (m = new Map()));
    bag = m.get(b.k);
    if (!bag) m.set(b.k, (bag = {}));
  }
  return bag.wf || (bag.wf = { open: new Map(), lanes: new Map(), cur: '', cell: new Map(), kept: new Map(), rev: 0, touched: false, stopping: false, err: '' });
}

/** wfRev(b, ctx): what the card is drawn again for beside its block's version (views.js rowDeps). */
export const wfRev = (b, ctx) => (viewOf(b) ? mem(ctx, b).rev : 0);

const isOpen = (m, slot, dflt) => (m.open.has(slot) ? m.open.get(slot) : dflt);

// the reader opened or closed something inside: remembered here, and told the host, which keeps their view where it is
function flip(b, ctx, m, slot, open) {
  m.open.set(slot, open);
  m.touched = true;
  m.rev++;
  ctx.setOpen(b, 'wf:' + slot, open, false);
  ctx.repaint?.();
}

/** keep(m, key, src, fn): fn()'s value while src is the same: an answer laid out is the same element through every update of the card (a selection in it holds). */
function keep(m, key, src, fn) {
  const had = m.kept.get(key);
  if (had && had.src === src) return had.val;
  const val = fn();
  m.kept.set(key, { src, val });
  return val;
}
const again = (ctx, m) => { m.rev++; ctx.repaint?.(); };

// ---- the card ------------------------------------------------------------------------------------

/** viewOf(b): a tool block's workflow view (its reducer's, else its record's), or null. */
export function viewOf(b) {
  const v = b && (b.workflow || (b.rec && b.rec.workflow));
  return v && typeof v === 'object' ? v : null;
}

const scriptOf = (b, v) => {
  const raw = b.rec && b.rec.rawInput;
  return typeof v.script === 'string' && v.script ? v.script : raw && typeof raw === 'object' && typeof raw.script === 'string' ? raw.script : '';
};
const argsOf = (b, v) => { const raw = b.rec && b.rec.rawInput; return v.args !== undefined && v.args !== null && v.args !== '' ? v.args : raw && typeof raw === 'object' ? raw.args : undefined; };

const AFTER = { running: '', done: 'in', failed: 'after', canceled: 'after' };
const mark = (s) => html`<span class="bxc-wf-m" data-s=${s} aria-hidden="true"></span>`;
const carets = html`<bx-icon class="bxc-cr" name="caret-right"></bx-icon><bx-icon class="bxc-cd" name="caret-down"></bx-icon>`;

/**
 * workflowView(b, ctx, depth, child): a tool block's workflow as its card.
 * child draws a nested block (an agent's transcript, a request it waits on).
 */
export function workflowView(b, ctx, depth = 0, child = () => nothing) {
  const v = viewOf(b), m = mem(ctx, b), st = stateOf(v), live = st === 'running';
  if (!live) m.stopping = false;
  const phases = phasesOf(v), facts = headFacts(v);
  const waits = facts.some((f) => f.id === 'waiting');
  const dflt = live || st === 'failed' || m.touched || !!b.whole;
  const open = ctx.isOpen(b, 'body', dflt);
  const name = String(v.name || '') || keep(m, 'name', scriptOf(b, v), () => scriptName(scriptOf(b, v)));
  const res = live ? null : keep(m, 'res', v.result, () => resultOf(v));
  const toggle = (e) => { if (e.target !== e.currentTarget) return; const o = e.target.open; if (o !== ctx.isOpen(b, 'body', dflt)) ctx.setOpen(b, 'body', o, dflt); };
  const t = v.started && (live || v.ended) ? html` <span class="bxc-muted">${AFTER[st]} </span><time role="timer" aria-live="off">${ticking(v.started, live ? 0 : v.ended)}</time>` : nothing;
  return html`<details class="bxc-tool bxc-sub bxc-wf ${waits && !open ? 'bx-needs-you' : live ? 'bx-working agent' : ''}" data-state=${st} data-wf=${v.id || nothing} ?open=${open} @toggle=${toggle}>
    <summary title=${v.description || nothing}><bx-icon class="bxc-ic" name="branch"></bx-icon>
      <span class="bxc-title"><span class="bxc-muted">${WF.noun}</span> <b>${name}</b>${v.id ? html` <span class="bxc-ref">#${v.id}</span>` : nothing}${v.description ? html`<span class="bxc-sub">${v.description}</span>` : nothing}</span>
      <span class="bxc-wf-facts"><span class="bxc-wf-st">${st === 'failed' ? html`<bx-icon class="bxc-bad" name="error"></bx-icon>` : st === 'done' ? html`<bx-icon class="bxc-ok" name="ok"></bx-icon>` : nothing}<span role="status" class=${st === 'failed' ? 'bxc-bad' : ''}><span class="bxc-wf-vh">${WF.noun} ${name} </span>${WF.state[st]}</span>${t}</span>
        ${facts.map((f) => html`<span data-fact=${f.id} class=${f.tone ? 'bxc-' + f.tone : ''} title=${f.title}>${f.id === 'large' ? html`<bx-icon name="warning"></bx-icon>` : nothing}${f.text}</span>`)}</span>
      ${live && ctx.stopWorkflow && !ctx.readonly ? html`<button class="bxc-more bxc-wf-stop" type="button" title=${WF.stopTitle} ?disabled=${m.stopping} @click=${(e) => stop(e, b, ctx, m)}>${m.stopping ? WF.stopping : WF.stop}</button>` : nothing}
      ${carets}
      ${res && res.gist && st === 'done' ? html`<span class="bxc-wf-gist"><span class="bxc-k">${WF.result}</span> ${res.gist}</span>` : st === 'failed' && v.error ? html`<span class="bxc-wf-gist bxc-bad">${gistOf(v.error)}</span>` : nothing}</summary>
    ${open ? html`<div class="bxc-body bxc-wf-body">
      ${m.err ? html`<div class="bxc-wf-sec"><div class="bxc-wf-err" role="alert">${m.err}</div></div>` : nothing}
      ${v.error ? html`<div class="bxc-wf-sec"><div class="bxc-wf-err" data-wf-error>${v.error}</div></div>` : nothing}
      ${res && res.text ? resultView(b, ctx, m, res, name) : nothing}
      ${phases.length ? html`<div class="bxc-wf-sec bxc-wf-tbl ${(v.log || []).length ? 'bxc-wf-two' : ''}"><div class="bxc-wf-grid" @focusout=${(e) => left(e, ctx, m)}>
        <div class="bxc-wf-row bxc-wf-hr" aria-hidden="true"><span>steps</span><span>tokens</span><span>time</span></div>
        ${phases.map((p) => phaseView(b, ctx, m, v, p, depth, child))}</div></div>` : nothing}
      ${logView(b, ctx, m, v)}
      ${ranView(b, ctx, m, v)}
    </div>` : nothing}
  </details>`;
}

async function stop(e, b, ctx, m) {
  e.preventDefault(); e.stopPropagation();
  m.stopping = true; m.err = '';
  again(ctx, m);
  let ok = true;
  try { ok = await ctx.stopWorkflow(b); } catch (x) { ok = false; m.err = String((x && x.message) || x || ''); }
  if (ok === false) { m.stopping = false; again(ctx, m); }
}

// what the script returned: a small value laid out, a text as it is, and the way to all of it laid out for reading
function resultView(b, ctx, m, res, name) {
  const laid = res.value === undefined ? null : laidOut(m, 'res', res.text);
  return html`<div class="bxc-wf-sec" data-wf-result><div class="bxc-wf-sechd"><span class="bxc-k">${WF.result}</span>${laid ? nothing : prettyView(() => (res.value === undefined ? res.text : res.value), `${WF.noun} ${name}`)}</div>
    ${laid || (res.value === undefined ? textView(res.text, b, 'wftext') : clipView(res.text, b, ctx, 'wfall'))}</div>`;
}

// a small JSON value laid out in place, as a call's answer is (D399); null: too much of it for that
const laidOut = (m, key, text) => keep(m, 'laid:' + key, text, () => {
  const parts = inlineCall({ kind: 'other', args: null, answers: [text] });
  return parts ? html`<div class="bxc-pvw">${parts.map((p) => (p.as === 'value' ? inlinePretty(p.value) : html`<pre class="bxc-res">${p.value}</pre>`))}</div>` : null;
});

// ---- a phase ---------------------------------------------------------------------------------------

function phaseView(b, ctx, m, v, p, depth, child) {
  const slot = 'p' + p.i, w = phaseWords(p, v), many = p.agents.length > ROWS;
  const dflt = p.state === 'running' || (stateOf(v) === 'failed' && p.counts.failed > 0);
  const open = p.agents.length > 0 && isOpen(m, slot, dflt);
  const keyed = p.agents.map((a, i) => ({ a, key: agentKey(a, p.i, i), s: agentState(a, v) }));
  const { rows, failedMore, hidden } = rowsOf(m, v, p, keyed, open, many);
  const said = phaseTitle(p, v);
  const label = html`<span class="bxc-wf-l">${p.title}</span>`;
  return html`<div class="bxc-wf-row bxc-wf-ph" data-phase=${p.i} data-state=${p.state} title=${p.detail || nothing}>
      ${p.agents.length ? html`<button class="bxc-wf-b" type="button" aria-expanded=${open ? 'true' : 'false'} aria-label=${said} title=${said} @click=${() => flip(b, ctx, m, slot, !open)}><bx-icon name=${open ? 'caret-down' : 'caret-right'}></bx-icon>${label}</button>`
        : html`<span class="bxc-wf-b">${label}</span>`}
      ${p.agents.length ? cellsView(b, ctx, m, v, p, keyed) : html`<span class="bxc-wf-mid">${p.detail}</span>`}
      <span class="bxc-wf-cnt">${w.waiting && !open ? html`<span class="bxc-warn">${w.waiting}</span>` : nothing}${w.failed ? html`<span class="bxc-bad">${w.failed}</span>` : nothing}<span>${w.text}</span></span>
      ${figures(p.steps, p.tokens, p.started, p.ended)}
    </div>
    ${repeat(rows, (r) => r.key, (r) => agentRow(b, ctx, m, v, r, depth, child))}
    ${open && many ? html`<div class="bxc-wf-more">${failedMore ? html`<button class="bxc-more" type="button" @click=${() => flip(b, ctx, m, slot + ':failed', true)}>${WF.moreFailed(failedMore)}</button>` : nothing}${
      hidden || isOpen(m, slot + ':all', false) ? html`<button class="bxc-more" type="button" data-wf-all @click=${() => flip(b, ctx, m, slot + ':all', !isOpen(m, slot + ':all', false))}>${isOpen(m, slot + ':all', false) ? WF.fewRows : WF.allRows(p.agents.length)}</button>` : nothing}</div>` : nothing}`;
}

const figures = (steps, tokens, started, ended) => html`<span class="bxc-wf-n bxc-wf-steps">${steps ? html`${Math.round(steps)}<span class="bxc-wf-u"> ${Math.round(steps) === 1 ? 'step' : 'steps'}</span>` : nothing}</span><span
  class="bxc-wf-n bxc-wf-tok">${tokens ? html`${tokenWords(tokens)}<span class="bxc-wf-u"> tokens</span>` : nothing}</span><span class="bxc-wf-n bxc-wf-time">${started ? html`<time>${ticking(started, ended)}</time>` : nothing}</span>`;

// which of a phase's agents are a row now: all of a small one's; of a large one's those at work (each holding its row),
// those that failed (the first few), and always one the reader asked for by its cell
function rowsOf(m, v, p, keyed, open, many) {
  const asked = (r) => isOpen(m, 'a:' + r.key, false) || m.cur === r.key;
  if (!open) return { rows: keyed.filter(asked), failedMore: 0, hidden: 0 };
  if (!many || isOpen(m, 'p' + p.i + ':all', false)) return { rows: keyed, failedMore: 0, hidden: 0 };
  const by = new Map(keyed.map((r) => [r.key, r]));
  const had = m.lanes.get(p.i) || [];
  // (one the reader opened keeps its row when it is done: it does not jump from under them)
  const work = keyed.filter((r) => r.s === 'running' || r.s === 'waiting' || (had.includes(r.key) && isOpen(m, 'a:' + r.key, false))).map((r) => r.key);
  const now = lanes(had, work);
  m.lanes.set(p.i, now);
  const failed = keyed.filter((r) => r.s === 'failed' && !now.includes(r.key));
  const some = isOpen(m, 'p' + p.i + ':failed', false) ? failed : failed.slice(0, FAILED_ROWS);
  const shown = new Set([...now, ...some.map((r) => r.key)]);
  const rows = [...keyed.filter((r) => !shown.has(r.key) && asked(r)), ...now.map((k) => by.get(k)), ...some];
  return { rows, failedMore: failed.length - some.length, hidden: keyed.length - rows.length };
}

// a cell per agent. One of them is in the tab order; the arrows move among them, and the one with the keyboard has its row
function cellsView(b, ctx, m, v, p, keyed) {
  const cur = keyed.some((r) => r.key === m.cell.get(p.i)) ? m.cell.get(p.i) : (keyed.find((r) => r.s === 'waiting' || r.s === 'running') || keyed[0]).key;
  const keyOf = (e) => { const el = e.target.closest('[data-a]'); return el ? el.dataset.a : ''; };
  const press = (e) => { const k = keyOf(e); if (k) flip(b, ctx, m, 'a:' + k, !isOpen(m, 'a:' + k, false)); };
  const focus = (e) => {
    const k = keyOf(e);
    if (!k) return;
    m.cell.set(p.i, k);
    // (a pointer's focus draws nothing: it comes between its down and its up, and a host that follows the end of its
    // transcript could move the cell from under it; the press itself opens the agent)
    if (!e.target.matches(':focus-visible') || m.cur === k) return;
    m.cur = k;
    again(ctx, m);
  };
  const keys = (e) => {
    const els = [...e.currentTarget.children], i = els.indexOf(e.target.closest('[data-a]'));
    if (i < 0) return;
    const perLine = Math.max(1, els.filter((x) => x.offsetTop === els[0].offsetTop).length);
    const to = { ArrowRight: i + 1, ArrowLeft: i - 1, ArrowDown: i + perLine, ArrowUp: i - perLine, Home: 0, End: els.length - 1 }[e.key];
    if (to === undefined) return;
    e.preventDefault();
    els[Math.max(0, Math.min(els.length - 1, to))].focus();
  };
  return html`<div class="bxc-wf-mid bxc-wf-cells" role="group" aria-label=${`the agents of ${p.title}`} @click=${press} @focusin=${focus} @keydown=${keys}>${repeat(keyed, (r) => r.key, (r) => {
    const words = agentWords(r.a, v);
    return html`<button class="bxc-wf-m" type="button" data-s=${r.s} data-a=${r.key} tabindex=${r.key === cur ? '0' : '-1'} aria-label=${words} title=${words} aria-expanded=${isOpen(m, 'a:' + r.key, false) ? 'true' : 'false'}></button>`;
  })}</div>`;
}

// the keyboard left the table: the row its cell had goes with it
function left(e, ctx, m) {
  if (!m.cur || (e.relatedTarget && e.currentTarget.contains(e.relatedTarget))) return;
  m.cur = '';
  again(ctx, m);
}

// ---- an agent --------------------------------------------------------------------------------------

const SETTLED = new Set(['done', 'failed', 'reused']);

function agentRow(b, ctx, m, v, r, depth, child) {
  const { a, key, s } = r, slot = 'a:' + key, open = isOpen(m, slot, false), answer = answerOf(a);
  // what it does now while it works; what it answered once it has, in a line, where that is held
  const mid = s === 'running' || s === 'waiting' ? a.last : open ? '' : answer ? gistOf(jsonOf(answer) ?? answer) : s === 'failed' ? a.last : '';
  const word = s === 'running' || s === 'done' ? '' : WF.agent[s];
  const press = (e) => { if (!e.target.closest('a')) flip(b, ctx, m, slot, !open); };
  const tail = s === 'waiting' && a.run && ctx.agentTail ? ctx.agentTail(a.run) : null;
  return html`<div class="bxc-wf-row bxc-wf-ag ${s === 'waiting' ? 'bx-needs-you' : ''}" data-s=${s} data-agent=${key} @click=${press}>
      <button class="bxc-wf-b" type="button" aria-expanded=${open ? 'true' : 'false'} aria-label=${agentWords(a, v)} title=${a.label || ''}>${mark(s)}<span class="bxc-wf-l">${a.label || 'agent'}</span>${a.fork ? html`<span class="bxc-wf-fork" title="it started with the whole conversation">fork</span>` : nothing}</button>
      <span class="bxc-wf-mid" title=${mid || nothing}>${mid || nothing}</span>
      <span class="bxc-wf-cnt" title=${s === 'reused' ? WF.reusedTitle : nothing}>${word || nothing}</span>
      ${figures(a.steps, a.tokens, a.ended || s === 'running' || s === 'waiting' ? a.started : 0, a.ended)}
    </div>${open ? agentPanel(b, ctx, m, v, r, depth, child) : nothing}${tail && tail.length ? html`<div class="bxc-wf-tail">${tail.map((x) => child(x, ctx, depth + 1))}</div>` : nothing}`;
}

// an agent, opened. Its transcript is the host's to hold: the kit's own `agent` block stands for it (its ref: the run),
// so the host's loadAgent, agentError, openAgent and diagnose are asked as for any sub-agent
function agentPanel(b, ctx, m, v, r, depth, child) {
  const { a, key, s } = r, held = !!(a.run && ctx.agentBlocks), answer = answerOf(a);
  const settled = SETTLED.has(s);
  if (settled && answer === undefined && ctx.loadWorkflow) ctx.loadWorkflow(b);
  const err = settled && answer === undefined && ctx.workflowError ? ctx.workflowError(b) : '';
  const run = held ? { k: `${b.k}:${key}`, v: 0, kind: 'agent', title: a.label || '', ref: a.run, state: s === 'waiting' ? 'approval' : s === 'reused' ? 'done' : s === 'failed' ? 'error' : s === 'canceled' ? 'stopped' : s, blocks: null } : null;
  const steps = held && isOpen(m, 's:' + key, false);
  const blocks = steps ? ctx.agentBlocks(a.run) : null;
  const why = steps && !blocks && ctx.agentError ? ctx.agentError(run) : '';
  if (steps && !blocks && !why && ctx.loadAgent) ctx.loadAgent(run);
  const said = [WF.agent[s], a.started && v.started ? `started at ${clock(a.started - v.started)}` : '', a.started && a.ended ? `took ${clock(spent(a, a.ended))}` : '', stepWords(a.steps), a.tokens ? `${tokenWords(a.tokens)} tokens` : '', a.run ? `#${a.run}` : ''].filter(Boolean);
  return html`<div class="bxc-wf-ap" data-panel=${key}>
    <div class="bxc-wf-aph"><span class="bxc-facts bxc-wrap">${said.map((x) => html`<span>${x}</span>`)}</span><span class="bxc-wf-acts">${run && ctx.diagnose ? diagnoseButton(run, ctx) : nothing}${run && ctx.openAgent
      ? html`<button class="bxc-more bxc-wf-open" type="button" title="open this conversation on its own" @click=${() => ctx.openAgent(run)}>open<bx-icon name="popout"></bx-icon></button>` : nothing}</span></div>
    ${!settled && a.last ? html`<div class="bxc-muted">${a.last}</div>` : nothing}
    ${settled ? (answer ? answerView(b, ctx, m, answer, key) : err ? html`<div class="bxc-muted bxc-err"><span>Couldn't read its answer: ${err}</span> <button class="bxc-more" type="button" @click=${() => ctx.loadWorkflow(b, true)}>Retry</button></div>`
      : html`<div class="bxc-muted">${answer === '' ? WF.noAnswer : ctx.loadWorkflow ? WF.reading : WF.answerElsewhere}</div>`) : nothing}
    ${held ? html`<div><button class="bxc-more" type="button" data-wf-steps aria-expanded=${steps ? 'true' : 'false'} @click=${() => flip(b, ctx, m, 's:' + key, !steps)}>${steps ? 'Hide its steps' : 'Show its steps'}</button></div>` : nothing}
    ${steps ? (blocks ? html`<div class="bxc-children">${blocks.map((x) => child(x, ctx, depth + 1))}</div>`
      : why ? html`<div class="bxc-muted bxc-err"><span>Couldn't read its steps: ${why}</span> <button class="bxc-more" type="button" @click=${() => ctx.loadAgent(run, true)}>Retry</button></div>` : html`<div class="bxc-muted">loading…</div>`) : nothing}
  </div>`;
}

function answerView(b, ctx, m, answer, key) {
  if (jsonOf(answer) === undefined) return html`<div class="bxc-md" .innerHTML=${keep(m, 'md:' + key, answer, () => md(answer))}></div>`;
  return laidOut(m, key, answer) || clipView(answer, b, ctx, 'wfa' + key);
}

// ---- its log, its script ------------------------------------------------------------------------------

const LOG_ROWS = 3;      // the last lines of its log in a pane
const LOG_BESIDE = 12;   // …and beside the table, in a wide one (css: .bxc-wf-early)

function logView(b, ctx, m, v) {
  const all = Array.isArray(v.log) ? v.log.filter((l) => l && l.text) : [];
  if (!all.length) return nothing;
  const open = isOpen(m, 'log', false), list = open ? all : all.slice(-LOG_BESIDE), early = open ? 0 : list.length - LOG_ROWS;
  return html`<div class="bxc-wf-sec" data-wf-log><div class="bxc-wf-sechd"><span class="bxc-k">${WF.log}</span>${all.length > LOG_ROWS ? html`<button class="bxc-more ${all.length <= LOG_BESIDE ? 'bxc-wf-few' : ''}" type="button" aria-expanded=${open ? 'true' : 'false'} @click=${() => flip(b, ctx, m, 'log', !open)}>${open ? 'Show the last lines' : `Show all ${all.length} lines`}</button>` : nothing}</div>
    <div class="bxc-wf-log">${list.map((l, i) => html`<time class=${i < early ? 'bxc-wf-early' : ''} title=${l.at ? new Date(l.at * 1000).toLocaleTimeString() : nothing}>${v.started && l.at ? clock(l.at - v.started) : ''}</time><span class=${i < early ? 'bxc-wf-early' : ''}>${l.text}</span>`)}</div></div>`;
}

// what it ran: the script, coloured as code, and the arguments it was given
function ranView(b, ctx, m, v) {
  const script = scriptOf(b, v), args = keep(m, 'args', argsOf(b, v), () => argsText(argsOf(b, v))), raw = b.rec && b.rec.rawInput;
  const file = !script && raw && typeof raw === 'object' && typeof raw.path === 'string' ? raw.path : '';
  if (!script && !args && !file) return nothing;
  const open = ctx.isOpen(b, 'wfscript', false);
  return html`<div class="bxc-wf-sec"><details class="bxc-raw" ?open=${open} @toggle=${(e) => { e.stopPropagation(); if (e.target.open !== ctx.isOpen(b, 'wfscript', false)) ctx.setOpen(b, 'wfscript', e.target.open, false); }}>
    <summary>${file ? html`${WF.script} <span class="bxc-mono">${file}</span>` : script ? WF.script : WF.args}</summary>
    ${open ? html`${script ? html`<div class="bxc-md" .innerHTML=${keep(m, 'js', script, () => md(fence(script)))}></div>` : nothing}${args ? html`${script ? html`<div class="bxc-k">${WF.args}</div>` : nothing}<pre class="bxc-res">${args}</pre>` : nothing}` : nothing}</details></div>`;
}
// (the fence is longer than any run of backticks in the script: a prompt in a template string may hold one)
const fence = (s) => { const n = Math.max(2, ...[...s.matchAll(/`+/g)].map((x) => x[0].length)); const f = '`'.repeat(n + 1); return `${f}js\n${s.replace(/\n+$/, '')}\n${f}`; };

