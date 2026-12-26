// native/flow.js — a workflow in the app (D411): the line of the call that
// started it, and the screens over it. A workflow is read as a line of time:
// its phases in order, in each who is at work and on what, what failed and
// why, how many are done and how long that took, and the whole against its
// limits — sixty agents are a count and the few worth a look
// (model/flow-view.js). Both native views draw with this: the template's
// (native/blocks.js, native/tools.js) and a workspace agent's (native/ws-chat.js,
// native/ws.js).
//
//   flowTpl(b, o)     what the conversation shows of it (b.workflow, a block's view)
//   flowScreens       the pushed screens by kind: flow {run}, flow-agent
//                     {run, key}, flow-script {run} — entries of ui.stack
//   wsFlowScreens()   the same for the ws view's own list of screens
//
// An app from before `steps` gets the card it had: a plan of the phases, a
// line for each agent worth one. The words are xbind's (model/flows.js
// flowKit); until they are here, or on an older xbind, the call is drawn as
// the call it is (native/blocks.js).
import { html, repeat, nothing } from '/vendor/xb-native.js';
import { ui, ctx, push, clip } from './ui.js';
import { rev } from './caps.js';
import { isOpen, setOpen, thinkTpl, assistantTpl, noticeTpl, toolTpl, agentTpl, olderTpl } from './blocks.js';
import { flowKit } from '../model/flows.js';
import { flowView, agentsOf } from '../model/flow-view.js';
import { cancelTree } from '../model/actions.js';
import { access } from '../model/rules.js';

const TONE = { bad: 'danger', warn: 'warn', ok: 'ok' };
const STATE = { running: 'running', done: 'ok', failed: 'error', canceled: 'canceled' };
const PHASE = { none: 'pending', running: 'in_progress', done: 'completed' };
const WORD = { running: 'Running', done: 'Done', failed: 'Failed', canceled: 'Stopped' };
const AT_WORK = 8;  // agents at work named in the conversation (a workflow runs at most 16 at once)
const FAILED = 3;   // …and failed ones
const LOG = 3;      // the last lines of its log

const flows = () => ctx.app.session.flows;
const now = () => Date.now() / 1000;
const nameOf = (v) => v.name || 'Workflow';
const lines = () => rev('steps') && rev('toolcard', 3);

// ---- in the conversation ------------------------------------------------------------------------

/** flowTpl(b, o): the call that started it. o: {muted, approval(calls, run, lead)} as the other rows take them. */
export function flowTpl(b, o = {}) {
  const K = flowKit(), v = b.workflow, f = flowView(K, v, now()), open = isOpen(b.id, f.live || f.state === 'failed' || !!b.whole);
  const res = f.live ? null : K.resultOf(v), work = f.phases.flatMap((p) => p.work);
  const asks = o.approval ? work.map((r) => r.a.run && flows().waits(r.a.run)).filter(Boolean) : [];
  const inside = html`${v.error && f.state !== 'canceled' ? html`<notice tone="danger" text=${v.error}/>` : nothing}
    ${res && res.text ? (res.value === undefined ? html`<markdown source=${clip(res.text, 1200)}/>` : html`<text>${res.gist}</text>`) : nothing}`;
  const said = asks.map((r) => o.approval(r.pendingState.toolCalls || [], r.id, `${r.title || 'An agent of the workflow'} wants to run`));
  const all = () => push({ kind: 'flow', run: b.childId });
  if (!lines()) return cardTpl(b, o, { K, v, f, open, inside, said, all });
  const count = f.total ? `${f.done} of ${f.total}` : '';
  return html`<toolcard style="line" title=${nameOf(v)} icon="branch" family="agent" state=${STATE[f.state]} detail=${[count, f.live ? '' : f.took].filter(Boolean).join(', ') || nothing} open=${open} @toggle=${setOpen(b.id)}
      @open=${all} muted=${o.muted ? true : nothing} live=${f.waiting ? 'needs' : f.live ? 'agent' : nothing}
      chips=${K.headFacts(v).filter((x) => !['done'].includes(x.id)).map((x) => ({ text: x.text, ...(TONE[x.tone] ? { tone: TONE[x.tone] } : {}) }))}>
    ${inside}
    <transcript>${repeat(f.phases, (p) => p.key, (p) => phaseTpl(b, p))}${said}</transcript>
  </toolcard>`;
}

// a phase in the conversation: one line of time; opened, who works and what failed
function phaseTpl(b, p) {
  const k = `${b.id}:${p.key}`, worth = [...p.failed.slice(-FAILED), ...p.work.slice(0, AT_WORK)], more = p.work.length - AT_WORK;
  if (p.state === 'none') return html`<steps title=${p.title} detail=${p.count} muted/>`;
  return html`<steps title=${p.title} detail=${[p.count, p.state === 'done' ? p.took : ''].filter(Boolean).join(', ')} at=${p.state === 'running' && p.since ? p.since * 1000 : nothing} live=${p.work.some((r) => r.s === 'waiting') ? 'needs' : p.state === 'running' ? 'agent' : nothing}
      tone=${p.failed.length ? 'danger' : nothing} peek="2" open=${isOpen(k, false)} @toggle=${setOpen(k)}>
    ${repeat(worth, (r) => r.key, (r) => html`<toolcard style="line" title=${r.label} icon="agent" state=${STATE[r.s] || (r.s === 'waiting' ? 'running' : 'ok')} live=${r.live || nothing} detail=${r.took || nothing}
      @toggle=${() => push({ kind: 'flow-agent', run: b.childId, key: r.key })}><text>${r.line || ' '}</text></toolcard>`)}
    ${more > 0 ? html`<text style="footnote" tone="muted">${`${more} more at work`}</text>` : nothing}
  </steps>`;
}

// an app from before `steps`: the card
const GLYPH = { running: '•', waiting: '!', failed: '×' };
function cardTpl(b, o, { K, v, f, open, inside, said, all }) {
  const work = f.phases.flatMap((p) => p.work), failed = f.phases.flatMap((p) => p.failed), ps = K.phasesOf(v);
  const words = ps.map((p) => { const w = K.phaseWords(p, v); return { text: [w.text, w.failed].filter(Boolean).join(', '), tone: w.waiting ? 'warn' : w.failed ? 'danger' : p.state === 'done' ? 'ok' : undefined }; });
  const plan = !ps.length ? nothing : !rev('plan', 2) ? html`<plan entries=${ps.map((p, i) => ({ text: `${p.title}: ${words[i].text}`, status: PHASE[p.state] }))}/>`
    : html`<plan title="Phases" entries=${ps.map((p) => ({ text: p.title, status: PHASE[p.state] }))} tags=${words.map((w) => (w.tone ? w : { text: w.text }))}/>`;
  const state = `${K.WF.state[f.state]}${f.took ? (f.live ? ' ' : f.state === 'done' ? ' in ' : ' after ') + f.took : ''}`;
  const chips = [{ text: state, ...(f.state === 'failed' ? { tone: 'danger' } : f.live ? { tone: 'accent' } : {}) }, ...K.headFacts(v).map((x) => ({ text: x.text, ...(TONE[x.tone] ? { tone: TONE[x.tone] } : {}) }))];
  const line = (r) => html`<step glyph=${GLYPH[r.s]} tone=${r.s === 'running' ? 'muted' : r.tone || 'muted'} text=${clip([r.label, r.s === 'waiting' ? K.WF.agent.waiting : r.a.last].filter(Boolean).join(': '), 160)}/>`;
  return html`<toolcard title=${`Workflow: ${nameOf(v)}`} icon="branch" family="agent" state=${STATE[f.state]} chips=${chips} open=${open} @toggle=${setOpen(b.id)}
      @open=${all} muted=${o.muted ? true : nothing} live=${f.live && rev('toolcard', 2) ? 'agent' : nothing}>
    ${v.description ? html`<text style="footnote" tone="muted">${v.description}</text>` : nothing}
    ${inside}
    <transcript>${plan}
      ${repeat(work.slice(0, AT_WORK), (r) => r.key, line)}
      ${work.length > AT_WORK ? html`<text style="footnote" tone="muted">${`${work.length - AT_WORK} more at work`}</text>` : nothing}
      ${repeat(failed.slice(-FAILED), (r) => r.key, line)}
      ${said}</transcript>
    ${(v.log || []).length ? html`<text style="footnote" tone="muted">${v.log.slice(-LOG).map((l) => l.text).join('\n')}</text>` : nothing}
  </toolcard>`;
}

// ---- over the conversation ---------------------------------------------------------------------

// a screen's own error (Stop refused), kept on its entry
const act = (s, fn) => async () => { s.err = ''; try { await fn(); } catch (e) { s.err = e.message; } ctx.paint(); };
const gone = (title) => html`<screen title=${title}><empty icon="branch" title="Not here any more"/></screen>`;
const mayStop = () => { const v = ctx.app.session.current(); return !v || access(v).talk; };

const ICON = { running: 'agent', waiting: 'hand', failed: 'error', done: 'check-circle', reused: 'copy', canceled: 'stop', queued: 'waiting' };
const rowOf = (r, run) => html`<row title=${r.label} titleLines="1" subtitle=${r.line || nothing} subtitleLines=${r.s === 'failed' ? 3 : 1} icon=${ICON[r.s]} tone=${r.tone || 'muted'} live=${r.live || nothing}
  detail=${r.took || nothing} detailPlace="title" nav @tap=${() => push({ kind: 'flow-agent', run, key: r.key })}/>`;

// a phase: how far, who is at work, what failed; those that are done and those that wait are a line each
function phaseSection(s, p) {
  const k = (part) => `flow:${s.run}:${p.key}:${part}`, all = isOpen(k('done'), false);
  const few = p.all.length <= 3 && p.state === 'done';
  return html`<section title=${p.title} badge=${[p.count, p.took].filter(Boolean).join(', ')}>
    ${p.all.length > 1 && p.state === 'running' ? html`<meter value=${p.share} detail=${[p.work.length ? `${p.work.length} at work` : '', p.queued ? `${p.queued} in line` : '', p.failed.length ? `${p.failed.length} failed` : ''].filter(Boolean).join(', ')} tone=${p.failed.length ? 'warn' : nothing}/>` : nothing}
    ${repeat(p.work, (r) => r.key, (r) => rowOf(r, s.run))}
    ${repeat(p.failed, (r) => r.key, (r) => rowOf(r, s.run))}
    ${few ? repeat(p.done, (r) => r.key, (r) => rowOf(r, s.run)) : p.done.length ? html`<row title=${`${p.done.length} done`} icon="check-circle" tone="ok" level=${rev('row', 4) ? 0 : nothing} open=${all} @tap=${() => { setOpen(k('done'))({ open: !all }); }}/>
      ${all ? repeat(p.done, (r) => r.key, (r) => rowOf(r, s.run)) : nothing}` : nothing}
    ${p.stopped ? html`<text tone="muted">${`${p.stopped} stopped`}</text>` : nothing}
    ${p.state === 'none' && p.detail ? html`<text tone="muted">${p.detail}</text>` : nothing}
  </section>`;
}

function flowScreen(s) {
  const K = flowKit(), v = flows().view(s.run);
  if (!K || !v) { flows().load(s.run); const why = flows().why(s.run); return html`<screen title="Workflow" style="list">${why ? html`<notice tone="danger" text=${`Couldn't read it: ${why}`}/>` : html`<list style="plain"><section><skeleton kind="row"/><skeleton kind="row"/><skeleton kind="row"/></section></list>`}</screen>`; }
  const f = flowView(K, v, now()), res = f.live ? null : K.resultOf(v), log = v.log || [];
  return html`<screen title=${nameOf(v)} subtitle=${v.description || nothing} style="list" refreshable @refresh=${() => flows().reload()}>
    ${f.live && mayStop() ? html`<toolbar><button icon="stop" role="destructive" confirm=${{ title: K.WF.stopTitle, label: 'Stop it', destructive: true }} @tap=${act(s, () => cancelTree(s.run))}>${K.WF.stop}</button></toolbar>` : nothing}
    ${s.err ? html`<notice tone="danger" text=${s.err}/>` : nothing}${v.error && f.state !== 'canceled' ? html`<notice tone="danger" text=${v.error}/>` : nothing}
    <list style="plain">
      <section>
        <row title=${WORD[f.state]} icon=${f.live ? 'agent' : { done: 'check-circle', failed: 'error', canceled: 'stop' }[f.state]} tone=${f.tone || 'accent'} live=${f.waiting ? 'needs' : f.live ? 'agent' : nothing} detail=${f.took || nothing}
          subtitle=${[f.waiting ? `${f.waiting} wait${f.waiting === 1 ? 's' : ''} for you` : '', f.failed ? `${f.failed} failed` : '', !f.limit && f.tokens ? `${K.tokenWords(f.tokens)} tokens` : ''].filter(Boolean).join(', ') || nothing}/>
        ${f.total > 1 ? html`<meter label="Agents" value=${f.done + f.failed} max=${f.total} detail=${`${f.done} of ${f.total}`} tone=${f.failed ? 'warn' : nothing}/>` : nothing}
        ${f.limit ? html`<meter label="Tokens" value=${f.tokens} max=${f.limit.max} detail=${f.limit.words} tone=${f.limit.tone || nothing} marks=${f.limit.warn && f.limit.warn < f.limit.max ? [{ at: f.limit.warn, label: `large from ${K.tokenWords(f.limit.warn)}` }] : nothing}/>` : nothing}
      </section>
      ${res && res.text ? html`<section title="Result">${res.value === undefined ? html`<markdown source=${res.text} ?selectable=${rev('markdown', 2)}/>` : html`<code text=${JSON.stringify(res.value, null, 2)} copy wrap/>`}</section>` : nothing}
      ${repeat(f.phases, (p) => p.key, (p) => phaseSection(s, p))}
      ${log.length ? html`<section title="Log" badge=${String(log.length)} collapsible ?collapsed=${!s.log} @toggle=${(e) => { s.log = !e.collapsed; ctx.paint(); }}>${s.log ? log.slice(-40).map((l) => html`<row title=${l.text} titleLines="3" detail=${v.started && l.at ? K.clock(l.at - v.started) : nothing} detailPlace="title"/>`) : nothing}</section>` : nothing}
      <section><row title="Script" icon="code" nav @tap=${() => { flows().load(s.run); push({ kind: 'flow-script', run: s.run }); }}/></section>
    </list>
  </screen>`;
}

const stepTpl = (b, depth = 0) => (b.k === 'think' ? thinkTpl(b) : b.k === 'assistant' ? assistantTpl(b) : b.k === 'notice' ? noticeTpl(b) : b.k === 'tool' ? toolTpl(b, depth, stepTpl) : b.k === 'agent' ? agentTpl(b, depth, stepTpl) : b.kind === 'older' ? olderTpl(b) : nothing);

// the steps of one agent on its page, the newest first asked for. No transcript: one makes a conversation of the page, where
// what stands beside it has no margin
const STEPS = 120;
function stepsTpl(s, blocks) {
  const from = s.all ? 0 : Math.max(0, blocks.length - STEPS);
  return html`<stack gap="m">${from ? html`<button size="s" style="tinted" @tap=${() => { s.all = true; ctx.paint(); }}>${`Show ${from} earlier`}</button>` : nothing}
    ${repeat(blocks.slice(from), (x) => x.id, (x) => stepTpl(x))}</stack>`;
}

// one agent: how it stands, what it answered, its steps — there at once while it works
function flowAgentScreen(s) {
  const K = flowKit(), v = K && flows().view(s.run), r = v && agentsOf(K, v, now()).find((x) => x.key === s.key);
  if (!r) return gone('Agent');
  const { a } = r, over = r.s === 'done' || r.s === 'failed' || r.s === 'reused', answer = K.answerOf(a);
  if (over && answer === undefined) flows().load(s.run);
  const why = over && answer === undefined ? flows().why(s.run) : '';
  if (s.steps == null) s.steps = !over && !!a.run;
  const session = ctx.app.session, blocks = s.steps && a.run ? flows().blocks(a.run) : null;
  if (s.steps && a.run && !blocks) session.loadChild(a.run);
  const err = s.steps && a.run && !blocks ? session.failed.why(a.run) : '';
  const value = answer ? K.jsonOf(answer) : undefined;
  const word = K.WF.agent[r.s], facts = [{ label: 'State', value: word[0].toUpperCase() + word.slice(1), ...(r.tone ? { tone: r.tone } : {}) }, r.phase && { label: 'Phase', value: r.phase }, r.took && { label: over ? 'Took' : 'For', value: r.took },
    a.steps && { label: 'Steps', value: String(a.steps) }, a.tokens && { label: 'Tokens', value: K.tokenWords(a.tokens) }, a.fork && { label: 'Began with', value: 'the whole conversation' }].filter(Boolean);
  return html`<screen title=${a.label || 'Agent'} subtitle=${nameOf(v)} style="scroll">
    ${a.run && ctx.app.select ? html`<toolbar><button icon="chat" @tap=${() => ctx.app.select(a.run)}>Open its conversation</button></toolbar>` : nothing}
    <kv rows=${facts}/>
    ${!over && a.last ? html`<text style="footnote" tone="muted" mono>${a.last}</text>` : nothing}
    ${over ? html`<divider/>${answer ? (value === undefined ? html`<markdown source=${answer} ?selectable=${rev('markdown', 2)}/>` : html`<code text=${JSON.stringify(value, null, 2)} copy wrap/>`)
      : why ? html`<notice tone="danger" text=${`Couldn't read its answer: ${why}`}/>` : answer === '' ? html`<text tone="muted">${K.WF.noAnswer}</text>` : html`<skeleton kind="text" lines="4"/>`}` : nothing}
    ${a.run ? html`<button icon="list" size="s" style="tinted" @tap=${() => { s.steps = !s.steps; ctx.paint(); }}>${s.steps ? 'Hide its steps' : 'Show its steps'}</button>` : nothing}
    ${s.steps ? (blocks ? stepsTpl(s, blocks) : err ? html`<notice tone="danger" text=${`Couldn't read its steps: ${err}`}/>` : html`<skeleton kind="text" lines="6"/>`) : nothing}
  </screen>`;
}

function flowScriptScreen(s) {
  const v = flowKit() && flows().view(s.run);
  if (!v) return gone('Script');
  const args = flowKit().argsText(v.args);
  return html`<screen title="Script" subtitle=${nameOf(v)} style="scroll">
    ${v.script ? html`<code text=${v.script} copy/>` : html`<skeleton kind="text" lines="12"/>`}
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
