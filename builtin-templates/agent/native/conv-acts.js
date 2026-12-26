// native/conv-acts.js — what is done to a conversation from its row: swipes,
// the long press, several at once, and an answer to what waits. Which of them
// a person has is model/rules.js rowMenu's (the web's side bar offers the
// same). What can be taken back is done at once with an Undo; what can't asks
// first, in words that name it.
import { html, repeat, nothing, native } from '/vendor/xb-native.js';
import { ui, ctx, fail, guard } from './ui.js';
import { toast } from './caps.js';
import { rowMenu } from '../model/rules.js';
import { publishes } from '../model/homes.js';
import { openPublish } from './homes.js'; // a person's partition (two homes)
import { nativeTraceReady, openTrace } from './debug.js'; // Diagnose context (D355): the row's item, the debug page's screen

const buzz = (what) => { try { native.haptic?.(what); } catch { /* no app */ } };

/** itemsOf(r): the row's actions as rowMenu names them. */
export const itemsOf = (r) => rowMenu(r, { publish: true, trace: nativeTraceReady() });

const titleOf = (r) => r.title || 'run ' + r.id;

/** itemTpl(i, r, place): one of rowMenu's items as a button (place: swipe | menu; absent: both). */
export function itemTpl(i, r, place = nothing) {
  const app = ctx.app;
  const title = titleOf(r);
  switch (i.action) {
    case 'rename': return html`<button icon="pencil" place=${place} @tap=${() => { ui.rename = { id: r.id, title: r.title || '' }; ctx.paint(); }}>${i.label}</button>`;
    case 'pin': return html`<button icon="pin" tone="warn" place=${place} @tap=${() => pin(r)}>${i.label}</button>`;
    case 'share': return html`<button icon="people" place=${place} @tap=${() => {
      if (publishes(r.id)) return openPublish({ id: r.id, title: r.title }); // one of their own: a copy shares it
      ui.share = { run: { id: r.id, title: r.title, engine: r.engine, parentId: r.parentId } }; ctx.paint();
    }}>${i.label}</button>`;
    case 'archive': return html`<button icon="archive" tone="ok" place=${place} @tap=${() => archive([r], !r.archivedAt)}>${i.label}</button>`;
    case 'unfinished': return html`<button icon="check" place=${place} @tap=${guard(async () => { await app.actions.dismissUnfinished(r.id); app.loadNeeds(); })}>${i.label}</button>`;
    case 'diagnose': return html`<button icon="chart" place=${place} @tap=${() => openTrace(r.id, title)}>${i.label}</button>`;
    case 'delete': return html`<button icon="trash" role="destructive" place=${place} confirm=${{ title: `Delete "${title}" and its history?`, label: 'Delete', destructive: true }}
      @tap=${guard(() => remove([r]))}>${i.label}</button>`;
    case 'leave': return html`<button icon="xmark" role="destructive" place=${place} confirm=${{ title: `Leave "${title}"?`, label: 'Leave', destructive: true }}
      @tap=${guard(async () => { await app.actions.leave(app.convs, r, app.me.user); if (app.root === r.id) app.home(); })}>${i.label}</button>`;
  }
  return nothing;
}

// --- done at once -------------------------------------------------------------------------------

// undoable: a change of one's own state (ConvList.change), said with an Undo.
async function undoable(rows, body, text, icon) {
  const app = ctx.app;
  const waits = () => { if (rows.some((r) => app.needs.some((n) => n.run.id === r.id))) app.loadNeeds(); }; // its row there says it too
  buzz('light');
  try {
    const back = await app.convs.change(rows, body);
    waits();
    if (text) toast({ text, icon, undo: () => { back().then(waits, fail); } });
  } catch (e) { fail(e); }
}
const many = (n, one) => (n === 1 ? one : `${n} ${one[0].toLowerCase()}${one.slice(1)}`);

/** archive(rows, on): out of the list (or back in it), with an Undo. */
export const archive = (rows, on = true) => undoable(rows, { archived: on }, many(rows.length, on ? 'Archived' : 'Moved to chats'), 'archive');
/** mark(rows, unread): read, or unread again (what it was is a swipe away: nothing is said). */
export const mark = (rows, unread) => undoable(rows, { unread }, rows.length > 1 ? `${rows.length} marked as ${unread ? 'unread' : 'read'}` : '', 'mail-open');
/** pin(r): to the top of the list, or down again with an Undo. */
export const pin = (r) => undoable([r], { pinned: !r.pinnedAt }, r.pinnedAt ? 'Unpinned' : '', 'pin');

/** remove(rows): deleted with their history (asked before: a button's confirm). */
export async function remove(rows) {
  const app = ctx.app;
  let failed = null;
  for (const r of rows) {
    try {
      await app.actions.deleteRun(r.id);
      app.convs.remove(r.id);
      r.gone = true; // (a list of another's own drops it)
      if (app.root === r.id) app.home();
    } catch (e) { failed ||= e; }
  }
  app.loadNeeds();
  if (failed) throw failed;
}

// --- an answer to what waits --------------------------------------------------------------------

/** answering(n): an answer to this item is on its way. */
const sending = new Set();
export const answering = (key) => sending.has(key);

/**
 * answer(key, n, run, yes): what a run waits for, allowed or denied where it
 * is read (run: model/conv-row.js wouldRun). The one it waits on now: its park
 * goes along, so an answer to another ask changes nothing.
 */
export async function answer(key, n, run, yes) {
  if (sending.has(key)) return;
  const app = ctx.app;
  const id = n.subRun || n.run.id;
  const ps = n.pendingState || n.run.pendingState || {};
  sending.add(key);
  ctx.paint();
  try {
    if (ps.harness) {
      const sent = await app.harness.permit(id, { ...(yes && run && run.allow ? { option: run.allow } : { approve: yes }), park: (run && run.park) || ps.park });
      if (!sent) throw new Error(app.session.approveNotes?.get(id)?.text || 'Your answer was not taken.');
    } else {
      await app.session.approve(id, yes, undefined, (run && run.park) || ps.park);
    }
    buzz('success');
  } catch (e) { fail(e); } finally {
    await Promise.resolve(app.loadNeeds()).catch(() => {});
    sending.delete(key);
    ctx.paint();
  }
}

/** goOn(key, n): a turn that stopped part-way goes on. */
export async function goOn(key, n) {
  if (sending.has(key)) return;
  sending.add(key);
  ctx.paint();
  // (the mark it answers goes along: a turn begun since is not told to go on)
  try { await ctx.app.actions.continueUnfinished(n.run.id, (n.run.unfinished || {}).at); buzz('light'); } catch (e) { fail(e); } finally {
    await Promise.resolve(ctx.app.loadNeeds()).catch(() => {});
    sending.delete(key);
    ctx.paint();
  }
}

// --- as swipes and the long press ----------------------------------------------------------------

/** menuTpl(r, but): all of a row's actions for the long press alone, under a rule (a row whose swipes answer what it asks). */
export function menuTpl(r, but = []) {
  const items = itemsOf(r).filter((i) => !but.includes(i.action));
  const last = items.filter((i) => i.action === 'delete' || i.action === 'leave');
  return html`<divider/>${repeat(items.filter((i) => !last.includes(i)), (i) => i.action, (i) => itemTpl(i, r, 'menu'))}
    <divider/>${repeat(last, (i) => i.action, (i) => itemTpl(i, r, 'menu'))}`;
}

/**
 * actionsTpl(r): the two things done most at each edge — Read or Unread and
 * Pin leading, Archive and Delete trailing — and all of them by a long press.
 */
export function actionsTpl(r) {
  const items = itemsOf(r);
  const of = (...names) => items.filter((i) => names.includes(i.action));
  const lead = of('pin'), swiped = of('archive', 'delete', 'leave');
  const rest = items.filter((i) => !lead.includes(i) && !swiped.includes(i));
  return html`<actions edge="leading" full menu="press">
      <button icon=${r.unread ? 'mail-open' : 'mail'} tone="accent" @tap=${() => mark([r], !r.unread)}>${r.unread ? 'Read' : 'Unread'}</button>
      ${repeat(lead, (i) => i.action, (i) => itemTpl(i, r))}
    </actions>
    <actions full menu="press">
      ${repeat(of('archive'), (i) => i.action, (i) => itemTpl(i, r))}
      ${repeat(of('delete', 'leave'), (i) => i.action, (i) => itemTpl(i, r, 'swipe'))}
      ${rest.length ? html`<divider/>` : nothing}
      ${repeat(rest, (i) => i.action, (i) => itemTpl(i, r, 'menu'))}
      <divider/>
      ${repeat(of('delete', 'leave'), (i) => i.action, (i) => itemTpl(i, r, 'menu'))}
    </actions>`;
}
