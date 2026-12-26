// native/auto-acts.js — what may be done to an automation from its row (a
// swipe, the long press) and from its own screen's bar: run it now, pause it
// or let it go on, edit, start afresh, delete — the same acts for every kind,
// each through its kind's model (model/auto.js, auto-channels.js,
// auto-triggers.js). What can be taken back is done at once with an Undo; what
// can't asks first.
import { html, nothing, native } from '/vendor/xb-native.js';
import { ctx } from './ui.js';
import { toast, rev, since } from './caps.js';
import { scheduleCan } from '../model/auto.js';
import * as channels from '../model/auto-channels.js';
import * as triggers from '../model/auto-triggers.js';
import { startTrigger } from './auto-triggers.js';
import { openRules } from './auto-channels.js';

export const buzz = (what) => { try { native.haptic?.(what); } catch { /* no app */ } };

// KIND: a kind's rights and calls, in one shape. can: {run, toggle, edit, reset, del}
const KIND = {
  clock: {
    can: (it) => { const c = scheduleCan(it); return { run: c.runNow, toggle: c.toggle, edit: c.edit, reset: c.reset, del: c.del }; },
    run: (p, it) => p.runNow(it), toggle: (p, it) => p.toggle(it), edit: (p, it) => p.editSchedule(it), reset: (p, it) => p.reset(it), del: (p, it) => p.del(it),
  },
  trigger: {
    can: (it) => { const c = triggers.triggerCan(it); return { run: c.test, toggle: c.toggle, edit: c.edit, reset: c.reset, del: c.del }; },
    run: (p, it) => triggers.test(it, p), toggle: (p, it) => triggers.toggle(it, p), edit: (p, it) => startTrigger(p, it), reset: (p, it) => triggers.reset(it, p), del: (p, it) => triggers.del(it, p),
  },
  channel: {
    can: (it) => { const c = channels.channelCan(it); return { run: false, toggle: c.manage && !c.claim, edit: c.owner, reset: false, del: c.manage && !c.claim }; },
    toggle: (p, it) => channels.toggle(it, p), edit: (p, it) => openRules(it), del: (p, it) => channels.del(it, p),
  },
};
const of = (it) => KIND[it.kind] || KIND.clock;
export const can = (it) => of(it).can(it);

const busy = new Set(); // `${kind}:${id}`: started from here, its run not told yet
const key = (it) => `${it.kind}:${it.id}`;
/** starting(it): Run now was pressed and its run hasn't shown yet. */
export const starting = (it) => busy.has(key(it));

/** runNow(p, it): a run of it now (a trigger: a test event). */
export async function runNow(p, it) {
  if (busy.has(key(it))) return;
  busy.add(key(it));
  buzz('light');
  ctx.paint();
  await of(it).run(p, it);
  busy.delete(key(it));
  if (!p.err) {
    buzz('success');
    const said = it.kind === 'trigger' ? triggers.st.note : '';
    triggers.st.note = '';
    if (!said || said.startsWith('Test event fired')) toast({ text: it.kind === 'trigger' ? 'Test event sent' : 'Started', icon: 'play' });
    else p.err = said; // refused, in its words
  }
  ctx.paint();
}

/** pause(p, it): paused, or on again, with an Undo either way. */
export async function pause(p, it) {
  buzz('light');
  await of(it).toggle(p, it);
  if (!p.err) toast({ text: it.enabled ? 'Paused' : 'On again', icon: it.enabled ? 'pause' : 'play', undo: () => { of(it).toggle(p, { ...it, enabled: !it.enabled }); } });
  ctx.paint();
}

async function reset(p, it) {
  await of(it).reset(p, it);
  triggers.st.note = '';
  if (!p.err) toast({ text: 'Its next run starts afresh', icon: 'refresh' });
  ctx.paint();
}

async function del(p, it) {
  await of(it).del(p, it);
  if (!p.err) toast({ text: 'Deleted', icon: 'trash' });
  ctx.paint();
}

const LOSS = { channel: 'Its conversations stay. While its bridge is bound it comes back, unclaimed.' };
export const delTpl = (p, it, place = nothing) => html`<button icon="trash" role="destructive" place=${place}
  confirm=${{ title: `Delete "${it.name}"?`, message: LOSS[it.kind] || 'Its runs stay.', label: 'Delete', destructive: true }} @tap=${() => del(p, it)}>Delete</button>`;
const runTpl = (p, it) => html`<button icon=${it.kind === 'trigger' ? 'bolt' : 'play'} tone="accent" @tap=${() => runNow(p, it)}>${it.kind === 'trigger' ? 'Test' : 'Run now'}</button>`;
const pauseTpl = (p, it, place = nothing) => html`<button icon=${it.enabled ? 'pause' : 'play'} tone=${it.enabled ? 'warn' : 'ok'} place=${place} @tap=${() => pause(p, it)}>${it.enabled ? 'Pause' : 'Resume'}</button>`;
const editTpl = (p, it, place = nothing) => html`<button icon=${it.kind === 'channel' ? 'sliders' : 'pencil'} place=${place} @tap=${() => of(it).edit(p, it)}>${it.kind === 'channel' ? 'Rules' : 'Edit'}</button>`;
const afreshTpl = (p, it, place = nothing) => html`<button icon="refresh" place=${place} @tap=${() => reset(p, it)}>Start afresh next time</button>`;

/** actionsTpl(p, it): its row's swipes and long press. */
export function actionsTpl(p, it) {
  const c = can(it);
  if (!rev('actions', 2)) return html`<actions>${c.run ? runTpl(p, it) : nothing}${c.toggle ? pauseTpl(p, it) : nothing}${c.del ? delTpl(p, it) : nothing}</actions>`; // an app without the edges: one ⋯
  return html`${c.run ? html`<actions edge="leading" full menu="press">${runTpl(p, it)}</actions>` : nothing}
    ${c.toggle || c.del ? html`<actions ?full=${c.toggle} menu="press">
      ${c.toggle ? pauseTpl(p, it) : nothing}
      ${c.edit ? editTpl(p, it, 'menu') : nothing}
      ${c.reset ? afreshTpl(p, it, 'menu') : nothing}
      ${c.del ? delTpl(p, it) : nothing}
    </actions>` : nothing}`;
}

/** barTpl(p, it): its own screen's bar: Run now, filled, and the rest in one ⋯. */
export function barTpl(p, it) {
  const c = can(it);
  const on = starting(it) || it.state === 'running';
  return html`<toolbar>
    ${c.run ? html`<button icon=${it.kind === 'trigger' ? 'bolt' : 'play'} style=${since('button', 3, 'filled')} ?busy=${starting(it)} ?disabled=${on && it.kind !== 'trigger'} @tap=${() => runNow(p, it)}>${it.kind === 'trigger' ? 'Test' : 'Run now'}</button>` : nothing}
    ${c.toggle || c.edit || c.reset || c.del ? html`<menu icon="ellipsis" label="More">
      ${c.edit ? editTpl(p, it) : nothing}
      ${c.toggle ? pauseTpl(p, it) : nothing}
      ${c.reset ? afreshTpl(p, it) : nothing}
      ${c.del ? html`<divider/>${delTpl(p, it)}` : nothing}
    </menu>` : nothing}
  </toolbar>`;
}
