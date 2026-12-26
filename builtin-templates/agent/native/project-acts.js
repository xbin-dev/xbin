// native/project-acts.js — what a person does with a task, from wherever it
// is seen: a row's swipe or long press (native/project-board.js), the task's
// own screen (native/project-task.js), its conversation. The acts and when
// each is there are model/project-rows.js taskActs; here each is done — at
// once, with a word that it was and a way back where there is one — and the
// sheet to write to a task (Send back) lives here, as every such screen can
// open it.
//
//   actBtn(pid, t, a, extra)   an act as a button (of a row's actions, a bar, a menu)
//   doAct(pid, t, a)           do it
//   writeSheet()               the open "Send back" sheet, drawn by the screen on top
import { html, nothing, repeat, native } from '/vendor/xb-native.js';
import { ctx, ui, push, fail } from './ui.js';
import { toast, rev } from './caps.js';
import { message } from '../model/actions.js';
import { followUpTask, openUrl } from './projects.js';
import { movedBefore, stateOf } from '../model/project-rows.js';
import { waitingOrder, orderTask } from '../model/project-order.js';

const pj = () => ctx.app.projects;

/** openTask(pid, n): a task's own screen. */
export const openTask = (pid, n) => push({ kind: 'project-task', pid: +pid, n: +n });
/** openChange(pid, n, file): what a task changed; file: its page in front. */
export const openChange = (pid, n, file = '') => push({ kind: 'project-change', pid: +pid, n: +n, file });

/** taskIn(pid, n): the task as the list holds it, else as its open conversation does. */
export function taskIn(pid, n) {
  const t = (pj().taskList(pid).items || []).find((x) => x.n === +n);
  if (t) return t;
  for (const v of ctx.app.session.views.values()) if (v.projectTask && v.projectTask.n === +n && v.project && +v.project.id === +pid) return v.projectTask;
  return null;
}

// said(ok, note): it was done — a word with its way back; it wasn't — why (the model keeps it in pj.err: taken from the page, said on top)
function said(ok, note) {
  if (ok) { toast(note); return; }
  if (pj().err) { fail(pj().err); pj().err = ''; }
}

export async function doAct(pid, t, a) {
  const p = pj();
  switch (a.id) {
    case 'details': openTask(pid, t.n); return;
    case 'change': openChange(pid, t.n); return;
    case 'chat': if (t.run) ctx.app.select(t.run); return;
    case 'link': openUrl(a.url); return;
    case 'write': write(pid, t); return;
    case 'first': await place(pid, t.n, waitingOrder(p, pid)[0]); return;
    case 'stop': said(await p.cancelTask(pid, t.n), { text: `Stopped #${t.n}`, icon: 'stop' }); return;
    case 'settle':
      said(await p.settleTask(pid, t.run, 'done'), { text: `Done: #${t.n}`, icon: 'check', undo: () => p.settleTask(pid, t.run, 'open') });
      return;
    case 'open': {
      const r = await p.backToWork(pid, t.run);
      if (r && r.followUp) followUpTask(pid, r.followUp);
      else if (r) write(pid, t);
      else said(false);
      return;
    }
    case 'retry': case 'pr':
      try { await p.taskAction(t.run, a.id, {}); toast({ text: a.id === 'pr' ? 'The pull request is being opened' : 'Trying again', icon: a.icon }); p.refresh(pid); } catch (e) { fail(e); }
  }
}

/** place(pid, n, before): task n stands before `before` in the line (null: last) — at once, with a way back. */
export async function place(pid, n, before) {
  const p = pj(), was = waitingOrder(p, pid);
  const next = movedBefore(was, n, before);
  if (next.join() === was.join()) { p.changed(); return; }
  const back = was[was.indexOf(n) + 1] ?? null;
  const ok = await orderTask(p, pid, n, before);
  said(ok, { text: before === was[0] ? `#${n} is next` : `Moved #${n}`, icon: 'sort', undo: () => orderTask(p, pid, n, back) });
}

/** actBtn: an act as a button. place: menu — in the long press alone; words: in a bar, which draws the icon alone where there is one. */
export const actBtn = (pid, t, a, { place: where = '', filled = false, words = false, size = '' } = {}) => html`<button size=${size || nothing} icon=${words ? nothing : a.icon} tone=${a.tone && a.tone !== 'danger' ? a.tone : nothing} role=${a.tone === 'danger' ? 'destructive' : filled ? 'primary' : nothing}
  style=${filled ? 'filled' : nothing} place=${where || nothing} confirm=${a.confirm || nothing} @tap=${() => doAct(pid, t, a)}>${a.label}</button>`;

/** rowActs(pid, t, r): a row's two swipes and its long press (r: model/project-rows.js taskRow). */
export function rowActs(pid, t, r) {
  if (!r.lead && !r.trail.length && !r.menu.length) return nothing;
  const old = !rev('actions', 3); // one line of actions behind a ⋯
  if (old) return html`<actions>${[r.lead, ...r.trail, ...r.menu].filter(Boolean).map((a) => actBtn(pid, t, a))}</actions>`;
  return html`${r.lead ? html`<actions edge="leading" full menu="press">${actBtn(pid, t, r.lead)}</actions>` : nothing}
    <actions menu="press">${r.trail.map((a) => actBtn(pid, t, a))}${r.menu.length && r.trail.length ? html`<divider/>` : nothing}
      ${r.menu.map((a) => actBtn(pid, t, a, { place: 'menu' }))}</actions>`;
}

// --- writing to a task ------------------------------------------------------------------------------

let open = null; // {pid, n, run, text, title, busy, err, id, hints}
let seq = 0;

/** write(pid, t): the sheet with the caret in it; what is sent is the task's next turn. */
export function write(pid, t) {
  const st = stateOf(t);
  const hints = t.state === 'ci-failed' ? ['Fix the failing checks.'] : t.column === 'pr' ? ['Update the branch from the default one.'] : [];
  if (!open || open.run !== t.run) open = { pid: +pid, n: t.n, run: t.run, text: '', title: t.title, busy: false, err: '', id: `w${++seq}`, hints, state: st.text };
  open.shown = true;
  open.id = `w${++seq}`;
  ctx.paint();
}

async function send(o) {
  const text = String(o.text || '').trim();
  if (!text || o.busy) return;
  o.busy = true; o.err = '';
  ctx.paint();
  try {
    await message(o.run, { text });
    open = null;
    if (rev('toast')) native.toast({ text: `Sent to #${o.n}`, icon: 'send', action: 'Open' }).then((did) => { if (did === 'action') ctx.app.select(o.run); });
    pj().refresh(o.pid);
  } catch (e) { o.err = e.message; }
  o.busy = false;
  ctx.paint();
}

export function writeSheet() {
  const o = open;
  if (!o || !o.shown) return nothing;
  const close = () => { o.shown = false; if (!o.text.trim()) open = null; ctx.paint(); }; // what was typed is there when it is opened again
  return html`<sheet open title=${`To #${o.n}`} detents=${rev('sheet', 3) ? 'fit' : 'medium'} @dismiss=${close}>
    <screen title=${`To #${o.n}`} subtitle=${o.title} style="scroll">
      <toolbar><button icon="send" role="primary" style="filled" ?busy=${o.busy} ?disabled=${!o.text.trim()} shortcut="cmd+return" @tap=${() => send(o)}>Send</button></toolbar>
      ${o.err ? html`<notice tone="danger" text=${o.err}/>` : nothing}
      <field kind="multiline" plain focus=${o.id} minLines="4" maxLines="12" placeholder="What to change" value=${o.text} @input=${(e) => { const had = !!o.text.trim(); o.text = e.value; if (had !== !!e.value.trim()) ctx.paint(); }}/>
      ${o.hints.length && !o.text ? html`<stack axis="h" gap="s" scroll>${repeat(o.hints, (h) => h, (h) => html`<button size="s" style="tinted" @tap=${() => { o.text = h; ctx.paint(); }}>${h}</button>`)}</stack>` : nothing}
    </screen>
  </sheet>`;
}

/** told(): the page's own errors and news as notices, for the top of a list. */
export const told = (p) => html`${ui.err ? html`<notice tone="danger" text=${ui.err}/>` : nothing}${p.err ? html`<notice tone="danger" text=${p.err}/>` : nothing}`;

/** loadingRows(n): the grey shapes of rows that are being read. */
export const loadingRows = (n = 6) => html`<list style="plain"><section>${Array.from({ length: n }, () => html`<skeleton kind="row"/>`)}</section></list>`;
