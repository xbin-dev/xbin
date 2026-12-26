// native/dock.js — what waits for the person, over the composer while the
// conversation scrolls (D425, D428): an approval with all of what would run,
// a coding agent's request, its question, its sign-in — this conversation's
// own or a subagent's, the newest first, one at a time ("2 of 3") — else what
// a turn that stopped before its end can do, and what stops everything. Which
// waits is model/waits.js; a coding agent's cards are its modules' (the
// `waits` seam: native/harness-ask.js, native/terminal.js).
import { html, nothing } from '/vendor/xb-native.js';
import { ui, ctx, guard } from './ui.js';
import { waitsOf, askOf, endOf, GO_ON } from '../model/waits.js';
import { openChild } from './chat.js';
import { hostedDockTpl } from './hosted.js';
import { brokenTpl } from './sandboxes.js';
import { toast } from './caps.js';

// what was answered here, by its key: it leaves at once, and is back if the answer was refused
const answered = new Set();
// what came up last, and when: a thumb on its way to the list, or the second tap on the one before it in this place, is
// no answer to it
const SEEN = 350;
let up = { key: '', at: 0 };
/** cameUp(w): what is asked in w's place is another thing now (is it sure?). */
export const cameUp = (w) => { up = { key: w.key, at: Date.now() }; };
/** answer(w, fn): the person decided: the next one takes its place while the call goes. */
export const answer = (w, fn) => guard(async () => {
  if (up.key === w.key && Date.now() - up.at < SEEN) return;
  answered.add(w.key);
  ctx.paint();
  try { await fn(); } catch (e) { answered.delete(w.key); throw e; }
})();

let at = ''; // the one looked at, by its key ('' the newest)

/** waiting(v, blocks): what waits now, the newest first. */
export const waiting = (v, blocks) => waitsOf(v, blocks, { held: ctx.app.session.runs, flows: ctx.app.session.flows }).filter((w) => !answered.has(w.key));

/** waitsWord(w): the state of a turn that waits, as its line says it. */
export const waitsWord = (w) => (!w ? 'Waits for you' : { approval: 'Needs your approval', permission: 'Needs your approval', question: 'Asks you', login: 'Needs you to sign in' }[w.kind]);

function approvalTpl(w, v) {
  const { rules, session, me } = ctx.app, grant = rules.grantAsk(w.r, me), talk = rules.access(v).talk, a = askOf(w.ps.toolCalls);
  const options = !talk ? [] : !grant ? [{ id: 'approve', label: 'Approve', kind: 'allow_once' }, { id: 'deny', label: 'Deny', kind: 'reject_once' }]
    : [...(grant.canAllow ? [{ id: 'once', label: 'Allow once', kind: 'allow_once' }, { id: 'hour', label: 'Allow for 1 hour', kind: 'allow_always' }] : []), { id: 'deny', label: 'Deny', kind: 'reject_once' }];
  const lead = grant ? grant.lead.replace(/^The agent asks to /, 'Let the agent ') : a.title;
  return html`<approval title=${lead} icon=${grant ? 'unlock' : a.icon} text=${(grant ? (grant.canAllow ? '' : grant.note) : a.text) || nothing} code=${a.code || nothing} options=${options}
    note=${talk ? nothing : 'Someone who may write here answers it.'}
    @choose=${(e) => answer(w, () => session.approve(w.run, e.id !== 'deny', grant && e.id !== 'deny' ? e.id : undefined, w.park || undefined))}/>`;
}

// a turn that ended before its end, and what goes on from there. One judged unfinished goes on by its mark (`at`), so a
// turn begun since isn't told twice; the step cap is no such mark: a message
function endTpl(v, t) {
  const app = ctx.app, id = v.run.id, root = v.run.rootId || id, row = app.convs.find(root), mark = (row && row.unfinished) || v.run.unfinished;
  const e = endOf(v, { retry: t.retry, unfinished: mark, talk: t.talk });
  const w = { key: `end:${root}:${(mark && mark.at) || ''}` };
  if (!e || (!e.acts.length && !e.text) || (e.key === 'unfinished' && answered.has(w.key))) return null;
  const act = {
    retry: () => html`<button icon="refresh" style="filled" @tap=${guard(() => app.actions.control(id, 'resume'))}>Retry</button>`,
    'go-on': () => html`<button icon="play" style="filled" @tap=${() => (e.key === 'unfinished' ? answer(w, () => app.actions.continueUnfinished(root, mark.at)) : app.send(GO_ON))}>Go on</button>`,
    dismiss: () => html`<button @tap=${guard(async () => { await app.actions.dismissUnfinished(root); toast({ text: 'Marked as finished', icon: 'check' }); })}>It is finished</button>`,
  };
  return html`<notice tone=${e.tone} title=${e.title} text=${e.text || nothing}>${e.acts.map((x) => act[x]())}</notice>`;
}

/** dockTpl(v, t, waits): the dock, or nothing. waits: waiting()'s. */
export function dockTpl(v, t, waits) {
  const app = ctx.app, n = waits.length;
  let i = waits.findIndex((w) => w.key === at);
  if (i < 0) i = 0;
  const w = waits[i], out = [];
  let tone = nothing;
  if (ui.err) out.push(html`<notice tone="danger" text=${ui.err} @dismiss=${() => { ui.err = ''; ctx.paint(); }}/>`);
  if (ui.note) out.push(html`<notice tone="ok" text=${ui.note} @dismiss=${() => { ui.note = ''; ctx.paint(); }}/>`);
  if (app.halted) {
    out.push(html`<notice tone="warn" title="Every agent is stopped">${app.me.manager ? html`<button icon="power" @tap=${guard(() => app.setHalt(false))}>Resume them</button>` : nothing}</notice>`);
  }
  if (w && up.key !== w.key) cameUp(w);
  if (w) {
    // whose it is, and which of how many: a tap brings the next one
    if (n > 1 || w.who) {
      out.push(html`<row title=${w.who || 'This conversation'} titleLines=${1} icon=${w.who ? 'branch' : 'chat'} detail=${n > 1 ? `${i + 1} of ${n}` : nothing} nav
        @tap=${n > 1 ? () => { at = waits[(i + 1) % n].key; ctx.paint(); } : () => openChild(w.run)}/>`);
    }
    out.push(ctx.ext.waits(w, v) || approvalTpl(w, v));
    tone = 'warn';
  } else {
    const own = hostedDockTpl(v) || endTpl(v, t);
    if (own) out.push(own);
    const broken = brokenTpl(v);
    if (broken !== nothing) out.push(broken);
  }
  return out.length ? html`<dock tone=${tone}>${out}</dock>` : nothing;
}
