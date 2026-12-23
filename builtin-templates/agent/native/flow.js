// native/flow.js — a workflow in the app (D411): the card of the call that
// started it, and the screens over it. The web draws the same figures as one
// table (xbind's /vendor/chat/workflow.js); a phone gets the parts of it
// that fit a card — how far each phase is, what is at work now, what failed,
// what it came to — and the rest one tap away: every agent by phase, an
// agent with its answer and its steps, the script. Both native views draw
// with this: the template's (native/chat.js, native/tools.js) and a
// workspace agent's (native/ws-chat.js, native/ws.js).
//
//   flowTpl(b, o)     the card of a block with a workflow's view (b.workflow)
//   flowScreens       the pushed screens by kind: flow {run}, flow-agent
//                     {run, key}, flow-script {run} — entries of ui.stack
//   wsFlowScreens()   the same for the ws view's own list of screens
//
// Every primitive here is one an app in the store has: `plan` rev 2 for the
// phases (rev 1: their figures in the line), `step`, `row`. The words are
// xbind's (model/flows.js flowKit); until they are here, or on an older
// xbind, the call is drawn as the call it is (native/blocks.js).
import { html, repeat, nothing, native } from '/vendor/xb-native.js';
import { ui, ctx, push, clip } from './ui.js';
import { isOpen, setOpen, thinkTpl, assistantTpl, noticeTpl, toolTpl, agentTpl } from './blocks.js';
import { flowKit } from '../model/flows.js';
import { cancelTree } from '../model/actions.js';
import { access } from '../model/rules.js';

const has = (name, rev) => { try { return !!native.supports?.(name, rev); } catch { return false; } };
const TONE = { bad: 'danger', warn: 'warn', ok: 'ok' };
const STATE = { running: 'running', done: 'ok', failed: 'error', canceled: 'canceled' };
const PHASE = { none: 'pending', running: 'in_progress', done: 'completed' };
const ROW_TONE = { waiting: 'warn', running: 'accent', failed: 'danger', done: 'ok', reused: 'ok', queued: 'muted', canceled: 'muted' };
const AT_WORK = 8;  // agents at work named on the card (a workflow runs at most 16 at once)
const FAILED = 3;   // …and failed ones
const LOG = 3;      // the last lines of its log

const flows = () => ctx.app.session.flows;
const now = () => Date.now() / 1000;
const nameOf = (v) => v.name || 'Workflow';

// "running 2:41", "done in 3:35" (as of this drawing: a running one is drawn again as it moves)
function stateWords(K, v) {
  const t = K.spent(v, now()), s = K.stateOf(v);
  const at = t == null || (s !== 'running' && !v.ended) ? '' : K.clock(t);
  return `${K.WF.state[s]}${at ? (s === 'running' ? ' ' : s === 'done' ? ' in ' : ' after ') + at : ''}`;
}
const factWords = (K, v) => [stateWords(K, v), ...K.headFacts(v).map((f) => f.text)].join(', ');

// the phases as a plan: where each stands, its count as its tag
function phasesTpl(K, v) {
  const ps = K.phasesOf(v);
  if (!ps.length) return nothing;
  const words = ps.map((p) => { const w = K.phaseWords(p, v); return { text: [w.text, w.failed].filter(Boolean).join(', '), tone: w.waiting ? 'warn' : w.failed ? 'danger' : p.state === 'done' ? 'ok' : undefined }; });
  if (!has('plan', 2)) return html`<plan entries=${ps.map((p, i) => ({ text: `${p.title}: ${words[i].text}`, status: PHASE[p.state] }))}/>`;
  return html`<plan title="Phases" entries=${ps.map((p) => ({ text: p.title, status: PHASE[p.state] }))} tags=${words.map((w) => (w.tone ? w : { text: w.text }))}/>`;
}

const agentsOf = (K, v) => (v.phases || []).flatMap((p, n) => (p.agents || []).map((a, i) => ({ a, key: K.agentKey(a, n, i), s: K.agentState(a, v), phase: p.title || '' })));
const GLYPH = { running: '•', waiting: '!', failed: '×' };

/** flowTpl(b, o): the card. o: {muted, approval(calls, run, lead)} as the other rows take them. */
export function flowTpl(b, o = {}) {
  const K = flowKit(), v = b.workflow, s = K.stateOf(v), live = s === 'running';
  const open = isOpen(b.id, live || s === 'failed' || !!b.whole);
  const all = agentsOf(K, v);
  const work = all.filter((r) => r.s === 'waiting' || r.s === 'running'), failed = all.filter((r) => r.s === 'failed');
  const res = live ? null : K.resultOf(v);
  const chips = [{ text: stateWords(K, v), ...(s === 'failed' ? { tone: 'danger' } : live ? { tone: 'accent' } : {}) }, ...K.headFacts(v).map((f) => ({ text: f.text, ...(TONE[f.tone] ? { tone: TONE[f.tone] } : {}) }))];
  const line = (r) => html`<step glyph=${GLYPH[r.s]} tone=${r.s === 'running' ? 'muted' : ROW_TONE[r.s]} text=${clip([r.a.label || 'agent', r.s === 'waiting' ? K.WF.agent.waiting : r.a.last].filter(Boolean).join(': '), 160)}/>`;
  const asks = o.approval ? work.map((r) => r.a.run && flows().waits(r.a.run)).filter(Boolean) : [];
  return html`<toolcard title=${`Workflow: ${nameOf(v)}`} icon="branch" family="agent" state=${STATE[s]} chips=${chips} open=${open} @toggle=${setOpen(b.id)}
      @open=${() => push({ kind: 'flow', run: b.childId })} muted=${o.muted ? true : nothing} live=${live && has('toolcard', 2) ? 'agent' : nothing}>
    ${v.description ? html`<text style="footnote" tone="muted">${v.description}</text>` : nothing}
    ${v.error ? html`<notice tone="danger" text=${v.error}/>` : nothing}
    ${res && res.text ? (res.value === undefined ? html`<markdown source=${clip(res.text, 1200)}/>` : html`<text>${res.gist}</text>`) : nothing}
    <transcript>
      ${phasesTpl(K, v)}
      ${repeat(work.slice(0, AT_WORK), (r) => r.key, line)}
      ${work.length > AT_WORK ? html`<text style="footnote" tone="muted">${`${work.length - AT_WORK} more at work`}</text>` : nothing}
      ${repeat(failed.slice(-FAILED), (r) => r.key, line)}
      ${asks.map((r) => o.approval(r.pendingState.toolCalls || [], r.id, `${r.title || 'An agent of the workflow'} wants to run`))}
    </transcript>
    ${(v.log || []).length ? html`<text style="footnote" tone="muted">${v.log.slice(-LOG).map((l) => l.text).join('\n')}</text>` : nothing}
  </toolcard>`;
}

// ---- over the conversation ---------------------------------------------------------------------

// a screen's own error (Stop refused), kept on its entry
const act = (s, fn) => async () => { s.err = ''; try { await fn(); } catch (e) { s.err = e.message; } ctx.paint(); };
const gone = (title) => html`<screen title=${title}><empty icon="branch" title="not here any more"/></screen>`;
const mayStop = () => { const v = ctx.app.session.current(); return !!v && access(v).talk; };

const rowOf = (K, v, r, run) => {
  const settled = r.s !== 'running' && r.s !== 'waiting';
  const sub = r.s === 'queued' ? '' : settled && r.a.answer ? K.gistOf(K.jsonOf(r.a.answer) ?? r.a.answer) : r.a.last;
  return html`<row title=${r.a.label || 'agent'} subtitle=${clip([r.s === 'done' ? '' : K.WF.agent[r.s], r.a.fork ? 'fork' : '', sub].filter(Boolean).join(', '), 160) || nothing}
    subtitleLines=${has('row', 3) ? 2 : nothing} detail=${K.tokenWords(r.a.tokens) || nothing} tone=${ROW_TONE[r.s]} nav @tap=${() => push({ kind: 'flow-agent', run, key: r.key })}/>`;
};

// every agent: those at work first, then the phases in order, a finished one folded
function flowScreen(s) {
  const K = flowKit(), v = flows().view(s.run);
  if (!K || !v) { flows().load(s.run); const why = flows().why(s.run); return why ? html`<screen title="Workflow"><section><notice tone="danger" text=${`Couldn't read it: ${why}`}/></section></screen>` : html`<screen title="Workflow"><progress label="loading…"/></screen>`; }
  const all = agentsOf(K, v), work = all.filter((r) => r.s === 'waiting' || r.s === 'running');
  const live = K.stateOf(v) === 'running', res = live ? null : K.resultOf(v);
  let n = 0;
  return html`<screen title=${nameOf(v)} subtitle=${factWords(K, v)} style="list" refreshable @refresh=${() => flows().reload()}>
    ${live && mayStop() ? html`<toolbar><button icon="stop" role="destructive" confirm=${{ title: K.WF.stopTitle, label: 'Stop it', destructive: true }} @tap=${act(s, () => cancelTree(s.run))}>${K.WF.stop}</button></toolbar>` : nothing}
    ${s.err || v.error ? html`<section>${s.err ? html`<notice tone="danger" text=${s.err}/>` : nothing}${v.error ? html`<notice tone="danger" text=${v.error}/>` : nothing}</section>` : nothing}
    ${res && res.text ? html`<section title="Result">${res.value === undefined ? html`<markdown source=${res.text}/>` : html`<code text=${JSON.stringify(res.value, null, 2)} copy wrap/>`}</section>` : nothing}
    ${work.length ? html`<section title="At work">${repeat(work, (r) => 'w' + r.key, (r) => rowOf(K, v, r, s.run))}</section>` : nothing}
    ${K.phasesOf(v).map((p) => {
    const mine = all.slice(n, n + p.agents.length); n += p.agents.length;
    const k = `flow:${s.run}:p${p.i}`, w = K.phaseWords(p, v), folded = !isOpen(k, p.state === 'running' && p.agents.length <= K.ROWS);
    return html`<section title=${p.title} badge=${[w.text, w.failed].filter(Boolean).join(', ')} footer=${p.detail || nothing} collapsible=${p.agents.length ? true : nothing} collapsed=${p.agents.length ? folded : nothing}
        @toggle=${(e) => setOpen(k)({ open: !e.collapsed })}>${folded ? nothing : repeat(mine, (r) => r.key, (r) => rowOf(K, v, r, s.run))}</section>`;
  })}
    ${(v.log || []).length ? html`<section title="Log">${v.log.slice(-12).map((l) => html`<row title=${l.text} detail=${v.started && l.at ? K.clock(l.at - v.started) : nothing}/>`)}</section>` : nothing}
    <section><row title="Script" icon="code" nav @tap=${() => { flows().load(s.run); push({ kind: 'flow-script', run: s.run }); }}/></section>
  </screen>`;
}

const stepTpl = (b, depth = 0) => (b.k === 'think' ? thinkTpl(b) : b.k === 'assistant' ? assistantTpl(b) : b.k === 'notice' ? noticeTpl(b) : b.k === 'tool' ? toolTpl(b, depth, stepTpl) : b.k === 'agent' ? agentTpl(b, depth, stepTpl) : nothing);

// one agent: what it did, what it answered, its steps once asked for — and, where conversations open, its own
function flowAgentScreen(s) {
  const K = flowKit(), v = K && flows().view(s.run), r = v && agentsOf(K, v).find((x) => x.key === s.key);
  if (!r) return gone('Agent');
  const { a } = r, over = r.s === 'done' || r.s === 'failed' || r.s === 'reused';
  if (over && a.answer == null) flows().load(s.run);
  const why = over && a.answer == null ? flows().why(s.run) : '';
  const facts = [K.WF.agent[r.s], a.fork ? 'a fork' : '', r.phase, a.started && a.ended ? `took ${K.clock(a.ended - a.started)}` : '', K.stepWords(a.steps), K.tokenWords(a.tokens) ? `${K.tokenWords(a.tokens)} tokens` : ''].filter(Boolean).join(', ');
  const session = ctx.app.session, blocks = s.steps && a.run ? flows().blocks(a.run) : null;
  if (s.steps && a.run && !blocks) session.loadChild(a.run);
  const err = s.steps && a.run && !blocks ? session.failed.why(a.run) : '';
  const value = a.answer ? K.jsonOf(a.answer) : undefined;
  return html`<screen title=${a.label || 'Agent'} subtitle=${facts} style="scroll">
    ${!over && a.last ? html`<text style="footnote" tone="muted">${a.last}</text>` : nothing}
    ${over ? (a.answer ? (value === undefined ? html`<markdown source=${a.answer}/>` : html`<code text=${JSON.stringify(value, null, 2)} copy wrap/>`)
      : why ? html`<notice tone="danger" text=${`Couldn't read its answer: ${why}`}/>` : html`<text tone="muted">${a.answer === '' ? K.WF.noAnswer : K.WF.reading}</text>`) : nothing}
    ${a.run && ctx.app.select ? html`<button icon="chat" @tap=${() => ctx.app.select(a.run)}>Open its conversation</button>` : nothing}
    ${a.run ? html`<button icon="list" @tap=${() => { s.steps = !s.steps; ctx.paint(); }}>${s.steps ? 'Hide its steps' : 'Show its steps'}</button>` : nothing}
    ${s.steps ? (blocks ? html`<transcript>${repeat(blocks, (x) => x.id, (x) => stepTpl(x))}</transcript>` : err ? html`<notice tone="danger" text=${`Couldn't read its steps: ${err}`}/>` : html`<progress label="loading…"/>`) : nothing}
  </screen>`;
}

function flowScriptScreen(s) {
  const v = flowKit() && flows().view(s.run);
  if (!v) return gone('Script');
  const args = v.args == null || v.args === '' ? '' : typeof v.args === 'string' ? v.args : JSON.stringify(v.args, null, 2);
  return html`<screen title="Script" subtitle=${nameOf(v)} style="scroll">
    ${v.script ? html`<code text=${v.script} copy/>` : html`<progress label="loading…"/>`}
    ${args ? html`<text style="caption" tone="muted">arguments</text><code text=${args} copy wrap/>` : nothing}
  </screen>`;
}

export const flowScreens = { flow: flowScreen, 'flow-agent': flowAgentScreen, 'flow-script': flowScriptScreen };

/** wsFlowScreens(): the ws view's screens of those entries (native/ws.js), each {key, tpl, back}. */
export function wsFlowScreens() {
  return ui.stack.filter((s) => flowScreens[s.kind]).map((s, i) => ({
    key: `${s.kind}:${i}:${s.key || s.run}`,
    back: () => { const j = ui.stack.indexOf(s); if (j >= 0) ui.stack.splice(j, 1); },
    tpl: () => flowScreens[s.kind](s),
  }));
}
