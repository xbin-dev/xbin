// native/head.js — an open conversation's bar (D413), as the web's head.js: a
// state only while there is one, the few things worth a button, and one ⋯
// with the rest, each with its icon, in groups, Delete apart. What the next
// message goes to (the model, the effort, the sandbox, a coding agent's mode
// and how full its context is) is the composer's own row (controlsTpl), and
// what there is to pin lies over the transcript (pinsTpl).
//
//   subtitleOf(v, t)   the line under the title: where it is from, its state,
//                      what warns. Idle says nothing
//   barTpl(v, t)       a phone's bar: New chat and the ⋯; a wide screen's,
//                      whose list is beside it: Files, Runs, Share, the ⋯. What
//                      is a button there is not in the ⋯
//   controlsTpl(v)     the composer's `toolbar` (composer rev 3); an older
//                      app keeps the same choices in its bar, or in the ⋯
//   pinsTpl(v, t)      a line each: the task when there is more to it than
//                      the request on screen, and the seams' (ext.pins)
//
// Who may do what is model/rules.js topBar; the state model/head.js.
import { html, repeat, nothing, native } from '/vendor/xb-native.js';
import { ui, ctx, guard, push } from './ui.js';
import { headState, taskPinned } from '../model/head.js';
import { hostingOf } from '../model/hosted.js';
import { chip as effortChip, DEFAULT as EFFORT_DEFAULT } from '../model/effort.js'; // the reasoning effort beside the model (D249)
import { loadNames } from '../model/model-name.js';
import { DEBUG_WORDS } from '../model/debug-menu.js';
import { newChat, openAutos, compact, wide } from './nav.js';
import { folds } from './caps.js';
import { openDetails } from './details.js';
import { pickTpl } from './pick.js';
import { sandboxPickerTpl, sandboxMenuTpl } from './sandboxes.js';
import { openPublish } from './homes.js'; // one of a person's own conversations: shared by a copy
import { mediaCount, openMedia } from './media.js'; // Recent media (D398)
import { nativeTraceReady, openTrace } from './debug.js'; // Diagnose context (D355)

loadNames().then(() => { if (ctx.app) ctx.paint(); }); // xbind's rule for a model's short name

const can = (name, rev) => { try { return !!native.supports?.(name, rev); } catch { return false; } };
/** inComposer(): the composer holds its own controls (composer rev 3); an older app has no row there. */
export const inComposer = () => can('composer', 3);

const list = (x) => (Array.isArray(x) ? x.flat() : [x]).filter((y) => y && y !== nothing);
const count = (word, n) => (n ? `${word} ${n}` : word);

/** choicesOf(v): what the next message goes to, as a form's rows with their names (native/details.js). */
export const choicesOf = (v) => list([modelPickerTpl(v, false, true), effortPickerTpl(v, false, true), sandboxPickerTpl(), ctx.ext.controls(v, { fold: true })]);

/** subtitleOf(v, t): the line under the title, its facts with commas (one text: a subtitle holds no element). */
export function subtitleOf(v, t) {
  const chain = (v.chain || []).map((c) => c.title || '#' + c.id);
  const st = headState(v.run);
  if (folds()) return stateLine(v, t, chain, st);
  return [chain.length ? 'in ' + chain.join(' › ') : '', ...(ctx.ext.subtitle(v) || []), st ? st.word : '', hostingOf(v) ? 'not private' : '', t.cls.warn,
    t.viewOnly ? 'view only' : '', ...t.grants.map((g) => g.label)].filter(Boolean).join(', ');
}

// stateLine: under the title of an app whose title opens the details (D425): what is the matter now, else where it is
// from — one or two things, as there is room for no more.
function stateLine(v, t, chain, st) {
  const app = ctx.app;
  if (app.session.conn === 'reconnecting') return 'Reconnecting';
  const now = st ? st.word : t.viewOnly ? 'view only' : '';
  const from = [hostingOf(v) ? 'not private' : '', ...(ctx.ext.subtitle(v) || []), chain.length ? `in ${chain[chain.length - 1]}` : '', t.cls.warn].filter(Boolean);
  const line = [now, ...from].filter(Boolean).slice(0, 2).join(', ');
  return line.charAt(0).toUpperCase() + line.slice(1);
}

// --- the bar ------------------------------------------------------------------------------

const openFiles = (v) => () => push({ kind: 'files', run: v.run.id });
const openRuns = (v) => () => push({ kind: 'tree', root: v.run.rootId || v.run.id });
const openShare = (t) => () => { ui.share = { run: t.shareRun }; ctx.paint(); };

export function barTpl(v, t) {
  if (folds()) return shortBarTpl(v, t);
  const phone = compact(), side = wide();
  // an app whose composer holds no controls: they stay in its bar, or a phone's ⋯
  const old = inComposer() ? [] : choices(v, phone);
  return html`<toolbar>
    ${side ? nothing : html`<button icon="pencil" @tap=${newChat}>New chat</button>`}
    ${phone ? nothing : old}
    ${side ? html`<button icon="folder" @tap=${openFiles(v)}>${count('Files', t.files)}</button>
      ${t.tree ? html`<button icon="branch" @tap=${openRuns(v)}>${count('Runs', t.runs)}</button>` : nothing}` : nothing}
    ${ctx.ext.toolbar(v) || nothing}
    ${side && t.sharing ? html`<button icon="people" @tap=${openShare(t)}>${t.share.action}</button>` : nothing}
    <menu icon="ellipsis" label="More">${phone && old.length ? html`${old}<divider/>` : nothing}${menuTpl(v, t, side)}</menu>
  </toolbar>`;
}

// shortBarTpl: the bar of an app whose title opens the details: the ⋯ with the five things done most; beside a list
// (an iPad) two of them have their own buttons.
function shortBarTpl(v, t) {
  const side = wide(), id = v.run.id, app = ctx.app;
  const files = html`<button icon="folder" @tap=${openFiles(v)}>${count('Files', t.files)}</button>`;
  const share = !t.sharing ? nothing : html`<button icon=${side ? 'people' : 'person-plus'} @tap=${openShare(t)}>${t.share.action}</button>`;
  return html`<toolbar>
    ${side ? html`${files}${share}` : nothing}
    ${ctx.ext.toolbar(v) || nothing}
    <menu icon="ellipsis" label="More">
      <button icon="compose" @tap=${newChat}>New chat</button>
      ${side ? nothing : files}
      ${t.tree ? html`<button icon="branch" @tap=${openRuns(v)}>${count('Runs', t.runs)}</button>` : nothing}
      ${side ? nothing : share}
      ${sandboxMenuTpl(v) !== nothing ? sandboxMenuTpl(v) : t.compact ? html`<button icon="archive" @tap=${guard(() => app.actions.control(id, 'compact'))}>Compact</button>` : nothing}
      <divider/>
      <button icon="info" @tap=${openDetails(v)}>Details</button>
    </menu>
  </toolbar>`;
}

// menuTpl: the ⋯. The seams' items (ext.menu) come as {open, act, end}: what
// opens a place of the conversation, what is done to it, what ends something;
// a template alone is an act.
function menuTpl(v, t, side) {
  const app = ctx.app, id = v.run.id;
  const control = (what) => guard(() => app.actions.control(id, what));
  const theirs = (ctx.ext.menu(v, t) || []).map((x) => (x && (x.open || x.act || x.end) ? x : { act: x }));
  const of = (k) => theirs.flatMap((x) => list(x[k]));
  const media = mediaCount(id);
  const groups = [
    // its class: a fact, not an action (a wide web head's icon and tip)
    [t.cls.name ? html`<button icon=${t.cls.nativeIcon || 'tag'} disabled>${t.cls.name}</button>` : null],
    [side ? null : html`<button icon="folder" @tap=${openFiles(v)}>${count('Files', t.files)}</button>`,
      !side && t.tree ? html`<button icon="branch" @tap=${openRuns(v)}>${count('Runs', t.runs)}</button>` : null,
      ...of('open'), sandboxMenuTpl(v),
      t.memory != null ? html`<button icon="database" @tap=${() => push({ kind: 'memory', run: id })}>${count('Memory', t.memory)}</button>` : null,
      media ? html`<button icon="photo" @tap=${() => openMedia(id)}>${count('Recent media', media)}</button>` : null],
    [t.compact ? html`<button icon="archive" @tap=${control('compact')}>Compact</button>` : null,
      t.learn ? html`<button icon="doc" @tap=${control('learn')}>Learn skill</button>` : null,
      ...of('act')],
    [t.own ? html`<button icon="pencil" @tap=${() => { ui.rename = { id: t.shareRun.id, title: t.shareRun.title || '' }; ctx.paint(); }}>Rename…</button>` : null,
      !side && t.sharing ? html`<button icon="people" @tap=${openShare(t)}>${t.share.action}</button>` : null,
      t.publish && t.own ? html`<button icon="people" @tap=${() => openPublish(t.shareRun)}>Share a copy…</button>` : null,
      ...t.grants.filter((g) => g.revoke).map((g) => html`<button icon="unlock" @tap=${guard(() => app.session.revokeGrant(g.run, g.cap))}>${`Revoke: ${g.label}`}</button>`),
      t.crumb ? html`<button icon="clock" @tap=${() => openAutos(t.crumb.kind, t.crumb.id)}>Its automation</button>` : null],
    [nativeTraceReady() ? html`<button icon="chart" @tap=${() => openTrace(id, v.run.title || '')}>${DEBUG_WORDS.item}</button>` : null],
    [...of('end'), t.del ? html`<button icon="trash" role="destructive"
      confirm=${{ title: 'Delete this conversation and its history?', label: 'Delete', destructive: true }}
      @tap=${guard(async () => { await app.actions.deleteRun(id); app.session.runs.delete(id); app.home(); })}>Delete</button>` : null],
  ].map((g) => g.filter((x) => x && x !== nothing)).filter((g) => g.length);
  return groups.map((g, i) => html`${i ? html`<divider/>` : nothing}${g}`);
}

// --- what the next message goes to --------------------------------------------------------

// choices: the model, the effort, the sandbox and a coding agent's own (ext.controls), in order; fold: as a phone's ⋯
// holds them (native/pick.js)
const choices = (v, fold = false) => list([modelPickerTpl(v, fold), effortPickerTpl(v, fold), sandboxPickerTpl(fold), ctx.ext.controls(v, { fold })]);

/** controlsTpl(v, extra): the composer's own row; extra: what the new chat screen puts first. */
export function controlsTpl(v, extra = []) {
  if (!inComposer()) return nothing;
  const xs = [...list(extra), ...choices(v), ...(v ? list(ctx.ext.gauge(v)) : [])];
  return xs.length ? html`<toolbar>${xs}</toolbar>` : nothing;
}

// modelPickerTpl: the model (model/rules.js modelPicker), by its short name (D414): the open
// conversation's from its next turn, or at home the next new chat's.
export function modelPickerTpl(v, fold = false, named = false) {
  const app = ctx.app;
  const p = app.rules.modelPicker(v, app.model, app.catalog);
  if (!p.shown || p.disabled) return nothing;
  return pickTpl({ label: 'Model', icon: 'cpu', fold, named, value: p.value, options: p.options.map((o) => ({ value: o.value, label: !o.value && !named && folds() ? 'Default' : o.short || o.label, ...(named && p.groups.length && o.group ? { section: (p.groups.find((g) => g.path === o.group) || {}).label } : {}) })),
    change: (e) => guard(() => app.pickModel(e.value))() });
}

// effortPickerTpl: the conversation's reasoning effort (D249, model/effort.js
// chip) — a picker beside Model: Default (named after the model's own) and
// the model's own levels, Off first where it can be turned off; none for a
// model nothing describes or without reasoning. The native vocabulary has
// no slider: the web's notched track is this menu here.
export function effortPickerTpl(v, fold = false, named = false) {
  const app = ctx.app;
  if (!v) return nothing;
  const c = effortChip(v, { catalog: app.catalog, tileDefault: app.catalog && app.catalog.defaultEffort, talk: app.rules.access(v).talk });
  if (!c.shown || c.disabled) return nothing;
  const options = [{ value: EFFORT_DEFAULT, label: c.def }, ...c.notches.map((n) => ({ value: n.value, label: n.label }))];
  return pickTpl({ label: 'Effort', icon: 'sparkles', fold, named, value: c.value, options,
    change: (e) => guard(() => app.pickEffort(e.value))() });
}

// --- what is pinned over the transcript ------------------------------------------------------

// Pinned or not is settled when a conversation opens: a line that came and
// went as pages are read and let go would move what the reader looks at. One
// not pinned yet is once there is more to it, while they are at the chat's end.
let pinned = { id: 0, on: false };
function isPinned(v, task, more, atEnd) {
  const want = taskPinned(v, task, more);
  if (pinned.id !== v.run.id) pinned = { id: v.run.id, on: want };
  else if (want && !pinned.on && atEnd) pinned.on = true;
  return !!task && pinned.on;
}

/**
 * pinsTpl(v, t, atEnd): the lines over the transcript, a tap opening the
 * whole. A seam's (ext.pins) is {key, icon, title, detail?, sub?, tone?, tap,
 * actions?: templates of buttons, body?: a template under the line, task?:
 * true where it stands for the pinned task}.
 */
export function pinsTpl(v, t, atEnd) {
  const pins = (ctx.ext.pins(v) || []).flat().filter(Boolean);
  const more = !!(ctx.ext.task({ kind: 'task', run: v.run.id }) || []).length;
  // (an app that folds a turn's work has the request a line above its answer: nothing to pin; every one of them is among the details)
  if (!folds() && !pins.some((p) => p.task) && isPinned(v, t.task, more, atEnd)) {
    pins.unshift({ key: 'task', icon: 'pin', title: t.task.line, detail: t.task.more ? `+${t.task.more}` : '', name: 'Task', tap: () => push({ kind: 'task', run: v.run.id }) });
  }
  const one = can('row', 3);
  return repeat(pins, (p) => p.key, (p) => html`<row icon=${p.icon} tone=${p.tone || nothing} title=${one ? p.title : p.title.slice(0, 60)} titleLines=${one ? 1 : nothing}
      subtitle=${p.sub || nothing} subtitleLines=${one && p.sub ? 2 : nothing} detail=${p.detail || nothing} nav @tap=${p.tap}>
    ${p.actions && p.actions.length ? html`<actions>${p.actions}</actions>` : nothing}${p.body || nothing}
  </row>`);
}
