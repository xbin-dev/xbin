// native/harness-child.js — a coding agent the agent started, as its card in
// the parent's chat in the native view (D147 §4.3.7, §4.3.13, §8 U6),
// the web's harness-child.js with the chat family:
//
//   block  the spawn's `toolcard` (family agent): its monogram, #id and state
//          as chips, what it does now, where it works and its counters, and —
//          open — its task, plan, last 3 blocks (the child's newest page, read
//          once the card is drawn open; a read that failed says why and is
//          tried again when the card is opened again — not at every paint)
//          and its answer; its permission,
//          plan approval or question (native/harness-ask.js's cards) inside
//          it, answered on the CHILD's run — the card opens by itself while
//          it waits — and its sign-in as a notice (Sign in is in its own chat)
//   menu   in a harness child's own chat: Cancel task (confirmed; for good)
//
//   steer  open, for a participant: Send / Interrupt and send (a message straight to
//          it — the agent that started it is told — the latter interrupting
//          its turn first), Stop (its turn) and Cancel task… (confirmed; for
//          good), as an approval card with a message field in the card's
//          transcript — a toolcard holds no field or button of its own; what
//          happened is said on it (the web's Stop, Cancel and Message links)
//
// ↗ opens the child's chat: its composer messages it too, and Stop
// interrupts its turn. The words are model/harness-child.js's.
import { html, repeat, nothing } from '/vendor/xb-native.js';
import { ext } from './ext.js';
import { ctx, guard } from './ui.js';
import { blockTpl, openChild } from './chat.js';
import { rowsOf, rowTpl } from './rows.js';
import { permissionTpl, questionTpl } from './harness-ask.js';
import { isHarnessChild, childRun, childCard, tailOf, loadTail, tailError, cancelWords, isChildRun, stopWords, messageWords } from '../model/harness-child.js';
import { permission, question, ownerOf } from '../model/harness-ask.js';
import { signIn } from '../model/terminals.js';
import { HARNESSES, findHarness, planEntries } from '../model/harness.js';

const TONE = { ok: 'ok', bad: 'danger', warn: 'warn', run: 'accent' };
const STATE = { starting: 'running', working: 'running', approval: 'running', question: 'running', login: 'running',
  lost: 'error', failed: 'error', canceled: 'canceled', done: 'ok', idle: 'ok' };

const isOpen = (id, dflt) => ctx.app.session.ui.isOpen(id, dflt);
const setOpen = (id) => (e) => { ctx.app.session.open.set(id, !!e.open); ctx.paint(); };
// reopen: opening a card again is its Retry when its child could not be read
// (a toolcard holds no button)
const reopen = (id, child) => (e) => { if (e.open && child) ctx.app.session.failed.clear(child); setOpen(id)(e); };

ext.register({
  // among a turn's steps (D425): one line — what it is at — that opens to the rest; what it waits for is docked
  line: (b, o) => (b.k === 'agent' && isHarnessChild(b) ? lineTpl(b, o) : null),
  block: (b, depth) => (b.k === 'agent' && isHarnessChild(b) ? cardTpl(b, depth) : null),
  menu(v) {
    const r = v && v.run;
    if (!isChildRun(r) || !ctx.app.rules.access(v).talk) return null;
    if (!['running', 'awaiting', 'sleeping', 'queued', 'blocked', 'waiting_input'].includes(r.status)) return null;
    const c = { name: (r.harness && r.harness.name) || 'the coding agent', id: r.id, parent: r.parentId };
    return { end: html`<button icon="xmark" role="destructive" confirm=${{ title: cancelWords(c), label: 'Cancel task', destructive: true }}
      @tap=${guard(() => ctx.app.harness.cancel(r.id))}>Cancel task</button>` };
  },
});

// the call's tool row (its acp carries the backend's patches), in the child's held blocks
function acpOf(blocks, callId) {
  for (const b of blocks || []) {
    if (b.k === 'tool' && b.id === 'c' + callId) return b.acp || null;
    if (b.kids) { const a = acpOf(b.kids, callId); if (a) return a; }
  }
  return null;
}

// parkTpl: the child's park, drawn with its own module's card and answered on the child
function parkTpl(b, run, c, w) {
  const ps = run.status === 'waiting_input' ? run.pendingState || {} : {};
  if (ps.harness && ps.kind === 'approval') return permissionTpl(run, permission(ps, { ...w, acp: acpOf(b.blocks, ps.harness.callId) }), w) || nothing;
  if (ps.harness && ps.kind === 'question') return questionTpl(run, question(ps), w) || nothing;
  if (ps.kind === 'login') {
    const app = ctx.app;
    const held = app.session.merged(run.id);
    const si = signIn(held ? { ...held, run: { ...held.run, ...run } } : { run, access: w.access, config: {} },
      { list: app.sbx.list, entry: findHarness(app.harness.catalog, c.provider), me: app.me });
    if (si) app.sbx.ensure(si.sandbox.ref); // one the list read before lacks: read again, not "gone"
    if (si) return html`<notice tone="warn" title=${`Sign in to ${c.name}`} text=${`${si.title} ${si.view || si.goneText || si.ask || 'Open it (↗) and tap Sign in.'}`}/>`;
  }
  return c.park ? html`<notice tone="warn" title=${c.name} text=${`${c.status}: open it to answer.`}/>` : nothing;
}

// --- steering it from its card -------------------------------------------------------

// boxes: each child's steering state — {v (bumped at every change: the
// card's memo), gen (a fresh card after a send: its field empties), busy,
// note, err, confirm (Cancel task asked)}.
const boxes = new Map();
const box = (id) => { let x = boxes.get(id); if (!x) boxes.set(id, x = { v: 0, gen: 0, busy: '', note: '', err: '', confirm: false }); return x; };
const touched = (x) => { x.v++; ctx.paint(); };

async function act(c, x, what, fn) {
  x.busy = what; x.err = ''; x.note = '';
  touched(x);
  try { await fn(); } catch (e) { x.err = (e && e.message) || String(e); }
  x.busy = '';
  touched(x);
}

function choose(c, x) {
  const H = ctx.app.harness;
  return (e) => {
    const send = (interrupt) => act(c, x, 'send', async () => {
      const text = String(e.feedback || '').trim();
      if (!text) { x.err = 'Write the message first.'; return; }
      await H.steer(c.id, text, { interrupt });
      x.gen++;
      x.note = messageWords(c).sent(interrupt);
    });
    switch (e.id) {
      case 'send': return send(false);
      case 'send-now': return send(true);
      case 'stop': return act(c, x, 'stop', async () => {
        const r = await H.stop(c.id);
        const back = ((r && r.returned) || []).map((q) => q.text).filter(Boolean).join('\n');
        x.note = `Stopped ${c.name}'s turn.${back ? ` Not sent: ${back}` : ''}`;
      });
      case 'cancel': x.confirm = true; x.err = ''; return touched(x);
      case 'keep': x.confirm = false; return touched(x);
      case 'cancel-yes': return act(c, x, 'cancel', async () => {
        x.confirm = false;
        await H.cancel(c.id);
        x.note = 'Canceled.';
      });
    }
    return null;
  };
}

// steerTpl: the card's controls while it may be steered (c.can) by a participant.
function steerTpl(c, w) {
  if (!w.talk || !c.id || !(c.can.stop || c.can.cancel || c.can.message)) return nothing;
  const x = box(c.id);
  const said = [x.err, x.note].filter(Boolean).join(' ');
  if (x.confirm) {
    return html`<approval title="Cancel task" text=${cancelWords(c)} options=${[{ id: 'cancel-yes', label: 'Cancel task', kind: 'cancel' }, { id: 'keep', label: 'Keep it', kind: 'allow_once' }]}
      @choose=${choose(c, x)}/>`;
  }
  const mw = messageWords(c);
  const options = [
    ...(c.can.message ? [{ id: 'send', label: x.busy === 'send' ? 'Sending…' : 'Send', kind: 'allow_once' }, ...(c.state.key === 'working' ? [{ id: 'send-now', label: 'Interrupt and send', kind: 'allow_always' }] : [])] : []),
    ...(c.can.stop ? [{ id: 'stop', label: x.busy === 'stop' ? 'Stopping…' : 'Stop', kind: 'interrupt' }] : []),
    ...(c.can.cancel ? [{ id: 'cancel', label: 'Cancel task…', kind: 'cancel' }] : []),
  ];
  const text = [said, c.can.message ? mw.placeholder : '', c.can.stop ? stopWords(c) : ''].filter(Boolean).join('\n');
  // keyed by gen: a sent message leaves a fresh card (an empty field)
  return repeat([x.gen], (g) => `steer${g}`, () => html`<approval title=${`Steer ${c.name}`} text=${text}
    ?feedback=${c.can.message} options=${options} @choose=${choose(c, x)}/>`);
}

// Built again every render (rowTpl asks the seams without its memo): a card
// that waits for no one is kept while its block, its summary and open state are.
const memo = new WeakMap(); // block → {held, open, tpl}
function cardTpl(b, depth) {
  const app = ctx.app;
  const held = app.session.runs.get(b.childId) || null;
  const run = childRun(b, held);
  const c = childCard(b, run);
  const open = isOpen(b.id, !!c.park); // opens by itself while it waits for you
  if (open) loadTail(app.session, c.id); // once: a read that failed waits (model/session.js Failures)
  const err = open && !b.blocks ? tailError(app.session, c.id) : '';
  const m = memo.get(b);
  const ci = ext.childStatus(run); // CI's words for what it pushed (native/ci.js keeps one template per words): part of the memo's key
  const sv = c.id ? box(c.id).v : 0; // its steering's state (steerTpl)
  if (!c.park && m && m.held === held && m.open === open && m.err === err && m.sv === sv && (m.ci || [])[0] === (ci || [])[0]) return m.tpl;
  const v = app.session.current();
  const w = { owner: ownerOf(v, app.me), talk: app.rules.access(v).talk, name: c.name, access: v && v.access };
  const tail = open ? tailOf(b) : null;
  const chips = [{ text: c.mono }, ...(c.id ? [{ text: '#' + c.id }] : []), { text: c.state.word, ...(TONE[c.state.tone] ? { tone: TONE[c.state.tone] } : {}) }];
  const tpl = html`<toolcard title=${c.title} icon=${(HARNESSES[c.provider] || {}).icon || 'agent'} family="agent" state=${STATE[c.state.key] || 'running'}
      chips=${chips} open=${open} @toggle=${reopen(b.id, c.id)} @open=${c.id ? () => openChild(c.id) : nothing}>
    <text tone=${c.state.tone === 'warn' ? 'warn' : c.state.tone === 'bad' ? 'danger' : nothing}>${c.status}</text>
    ${ci || nothing}
    <text style="footnote" tone="muted">${`${c.name}${c.where ? ` in ${c.where}` : ''}${c.meta.length ? ` (${c.meta.join(', ')})` : ''}`}</text>
    ${c.task ? html`<text style="footnote" tone="muted" lines=${3}>${'task: ' + c.task}</text>` : nothing}
    <transcript>
      ${c.plan ? html`<plan entries=${planEntries(run.harness.plan)}/>` : nothing}
      ${open ? (tail ? repeat(tail, (x) => x.id, (x) => blockTpl(x, depth + 1))
        : err ? html`<notice tone="danger" text=${`${err}. Fold the card and open it again to retry.`}/>` : html`<progress label="Loading…"/>`) : nothing}
      ${parkTpl(b, run, c, w)}
      ${open ? steerTpl(c, w) : nothing}
    </transcript>
    ${c.answer ? html`<text style="caption" tone="muted">answer</text><markdown source=${c.answer}/>` : nothing}
  </toolcard>`;
  memo.set(b, { held, open, err, ci, sv, tpl });
  return tpl;
}

// lineTpl: the same on a line among the steps of a turn (native/rows.js): its name and what it is at; opened, where it
// works, what it was asked, its newest steps (its conversation's own rows) and what can be said to it.
function lineTpl(b, o) {
  const app = ctx.app, run = childRun(b, app.session.runs.get(b.childId) || null), c = childCard(b, run), k = c.state.key;
  const open = isOpen(b.id, false), going = c.live && k !== 'lost', waits = ['approval', 'question', 'login'].includes(k);
  if (open) loadTail(app.session, c.id);
  const err = open && !b.blocks ? tailError(app.session, c.id) : '', v = app.session.current();
  const w = { owner: ownerOf(v, app.me), talk: app.rules.access(v).talk, name: c.name, access: v && v.access };
  const say = c.status.replace(/…$/, ''), at = going || k === 'lost' || k === 'failed' ? `${c.title}: ${waits ? c.state.word : say.charAt(0).toLowerCase() + say.slice(1)}` : c.title;
  const rows = open && b.blocks ? rowsOf(c.id, b.blocks, run, { cut: true }).slice(-3) : [];
  return html`<toolcard style="line" title=${at} icon=${(HARNESSES[c.provider] || {}).icon || 'agent'} family="agent" state=${STATE[k] || 'running'} detail=${going ? c.elapsed || nothing : c.counts[0] || c.elapsed || nothing}
      live=${waits ? 'needs' : going ? 'agent' : nothing} open=${open} @toggle=${reopen(b.id, c.id)} @open=${c.id ? () => openChild(c.id) : nothing} chips=${open ? [c.name, ...c.meta].map((text) => ({ text })) : nothing}>
    <text style="footnote" tone="muted" lines=${3}>${c.task || c.title}</text>
    ${!open ? nothing : html`${c.where ? html`<text style="footnote" tone="muted" mono>${c.where}</text>` : nothing}${ext.childStatus(run) || nothing}
      <transcript>
        ${c.plan ? html`<plan entries=${planEntries(run.harness.plan)}/>` : nothing}
        ${err ? html`<notice tone="danger" title="Couldn't read its steps" text=${err}/>` : rows.length ? repeat(rows, (r) => r.id, (r) => rowTpl(r, { ...o, talk: false, why: false, status: run.status, harness: true })) : nothing}
        ${steerTpl(c, w)}
      </transcript>`}
  </toolcard>`;
}

// the Coding agents board draws a parked child's park with this (native/harness-board.js)
export { parkTpl };
