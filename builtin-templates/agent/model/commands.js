// model/commands.js — xbin's own slash commands on the agent template's
// pages (D316), for both views (agent.js through page-commands.js, and the
// native view): what the composer offers where it is, and what each command
// does. Every one is a shortcut to what the page already has — Compact,
// Retry and Learn skill (POST /runs/{id}/compact | resume | learn), Stop,
// New chat, the model and effort pickers, a coding agent's mode and options
// (#hctl, PATCH /runs/{id}/harness).
//
// The table, the parse, the clash rule and the words are xbind's chat kit's
// (/vendor/chat/commands.js, kit revision 6). This file never imports it: an
// instance can be newer than the xbind it runs on, so the view loads the kit
// module itself, guarded (loadKit), and hands it in — where it is missing
// there are no commands, and a "/compact" is a message, as before.
//
//   offerOf(app, v)  [{name, disabled}] — `disabled` why one can't run now
//   agentCommands(v)  the coding agent's advertised ones (they win a clash)
//   choicesOf(app, v, kind)  what /model, /mode, /effort pick from
//   run(K, app, v, cmd, ui)  → {text, tone}: what came of it, for the view
//                    to say (ui.open(kind): open that picker; ui.picked(kind,
//                    choice): it was picked, for the view to follow)
//   newLike(app, v)  /clear: home, with the next new chat set like v
// No lit, no DOM.
import * as rules from './rules.js';
import * as actions from './actions.js';
import * as classes from './classes.js';
import { harnessOf, nameOf } from './harness.js';
import { controls, slashCommands, ownerOf } from './harness-ask.js';
import { chip, DEFAULT } from './effort.js';
import { bindingOf, splitRef } from './sandboxes.js';
import { AGENT } from './harness-store.js';

let kit = null;
/** loadKit(load): the kit's commands module (/vendor/chat/commands.js), or null on an xbind from before it (kit revision < 6). */
export function loadKit(load = () => import('/vendor/chat/commands.js')) {
  if (!kit) kit = Promise.resolve().then(load).then((m) => (m && typeof m.commandOf === 'function' ? m : null), () => null);
  return kit;
}

const READ_ONLY = 'you can only read this conversation';
const NO_CONV = 'no conversation is open';

// the effort chip's state for where the composer is (effort-chip.js asks the same)
function effortOf(app, v) {
  const cls = v ? v.class : app.classes && (app.classes.classes || []).find((c) => c.id === app.newClassId());
  return chip(v, { catalog: app.catalog, model: app.model, effort: app.effort, cls, tileDefault: app.catalog && app.catalog.defaultEffort,
    talk: v ? rules.access(v).talk : true });
}

// a coding agent's option of a kind: its model, its reasoning effort
function optionOf(c, kind) {
  const os = (c && c.options) || [];
  return kind === 'model' ? os.find((o) => o.category === 'model' || o.id === 'model')
    : os.find((o) => o.category === 'thought_level' || /effort|reasoning|thought/i.test(`${o.id} ${o.name}`));
}

/** offerOf(app, v): the commands the composer offers where it is (v: the open view; null at home). */
export function offerOf(app, v) {
  if (!v) {
    const mp = rules.modelPicker(null, app.model, app.catalog);
    const h = app.harness && app.harness.picked && app.harness.picked();
    const ef = effortOf(app, null);
    return [
      { name: 'compact', disabled: NO_CONV },
      { name: 'clear', disabled: 'this is a new conversation already' },
      { name: 'stop', disabled: NO_CONV },
      { name: 'model', disabled: mp.shown && !h ? '' : h ? `${nameOf(h)} answers new chats: its model is in its settings` : 'no models are listed' },
      { name: 'effort', disabled: ef.shown && !h ? '' : 'the model has no reasoning levels to pick' },
      { name: 'help' },
    ];
  }
  const r = v.run;
  const t = rules.topBar(v, app.convs && app.convs.find(r.rootId || r.id), app.me);
  const talk = t.talk;
  const busy = rules.composer(v, app.HOME).stop;
  const stop = { name: 'stop', disabled: busy ? '' : 'nothing is running' };
  const retry = { name: 'retry', disabled: t.retry ? '' : !talk ? READ_ONLY : 'it has not stopped or failed' };
  const h = harnessOf(v);
  if (h) {
    const name = nameOf(h);
    const c = controls(h, app.harness.find(h.provider), { owner: ownerOf(v, app.me), talk });
    const opt = (k, what) => (!talk ? READ_ONLY : optionOf(c, k) ? '' : `${name} offers no ${what}`);
    return [
      { name: 'compact', disabled: `${name} has no /compact` }, // its own, when it advertises one, takes this row (and is sent to it, as before)
      { name: 'clear' }, stop,
      { name: 'model', disabled: opt('model', 'model choice') },
      { name: 'mode', disabled: !talk ? READ_ONLY : c.modes.length ? '' : `${name} advertises no modes` },
      { name: 'effort', disabled: opt('effort', 'effort setting') },
      retry,
      { name: 'learn', disabled: 'a coding agent can’t learn a skill' },
      { name: 'help' },
    ];
  }
  const mp = rules.modelPicker(v, app.model, app.catalog);
  const ef = effortOf(app, v);
  return [
    { name: 'compact', disabled: t.compact ? '' : !talk ? READ_ONLY : 'a hosted conversation is compacted by the instance it runs on' },
    { name: 'clear' }, stop,
    { name: 'model', disabled: mp.shown && !mp.disabled ? '' : !talk ? READ_ONLY : 'no models are listed' },
    { name: 'effort', disabled: ef.shown && !ef.disabled ? '' : !talk ? READ_ONLY : 'the model has no reasoning levels to pick' },
    retry,
    { name: 'learn', disabled: t.learn ? '' : !talk ? READ_ONLY : 'a hosted conversation can’t learn a skill here' },
    { name: 'help' },
  ];
}

/** agentCommands(v): the coding agent's advertised commands on a harness run ({name, description, hint}; [] elsewhere or for a reader). */
export const agentCommands = (v) => { const h = v ? harnessOf(v) : null; return h && rules.access(v).talk ? slashCommands(h) : []; };

/** choicesOf(app, v, kind): what /model, /mode or /effort picks from — [{value, name, explicit}] — and on a coding agent's run the option's id. */
export function choicesOf(app, v, kind) {
  const h = v ? harnessOf(v) : null;
  if (h) {
    const c = controls(h, app.harness.find(h.provider), { owner: ownerOf(v, app.me) });
    if (kind === 'mode') return { id: 'mode', choices: c.modes.filter((m) => m.allowed).map((m) => ({ value: m.id, name: m.name, explicit: m.explicit })) };
    const o = optionOf(c, kind);
    return o ? { id: o.id, choices: o.choices.map((x) => ({ value: x.value, name: x.name })) } : { id: '', choices: [] };
  }
  if (kind === 'model') return { id: 'model', choices: rules.modelPicker(v, app.model, app.catalog).options.map((o) => ({ value: o.value, name: o.label })) };
  if (kind === 'effort') { const ef = effortOf(app, v); return { id: 'effort', choices: [{ value: DEFAULT, name: 'Default' }, ...ef.notches.map((n) => ({ value: n.value, name: n.label }))] }; }
  return { id: '', choices: [] };
}

// what a call's refusal says, in plain words
const why = (e, K) => (e && e.status === 0) || /failed to fetch|network/i.test(String(e && e.message)) ? K.SAY.offline : String((e && e.message) || e);

/**
 * run(K, app, v, cmd, ui) → Promise<{text, tone}>: an exact, offered command
 * (K.commandOf's {name, args}), run. K is the kit's commands module.
 */
export async function run(K, app, v, cmd, ui = {}) {
  const S = K.SAY;
  try {
    switch (cmd.name) {
      case 'compact': {
        const r = await actions.control(v.run.id, 'compact');
        return { text: r && r.queued ? S.compactQueued : S.compacting, tone: '' };
      }
      case 'stop': {
        const text = await app.stop();
        if (text && ui.returned) ui.returned(text); // what was still queued comes back into the composer
        return { text: S.stopping, tone: '' };
      }
      case 'retry': await actions.control(v.run.id, 'resume'); return { text: 'Driving the conversation again…', tone: '' };
      case 'learn': await actions.control(v.run.id, 'learn'); return { text: 'Distilling this conversation into a skill…', tone: '' };
      case 'clear': return newLike(app, v);
      case 'model': case 'mode': case 'effort': return await pick(K, app, v, cmd, ui);
    }
  } catch (e) { return { text: why(e, K), tone: 'bad' }; }
  return { text: '', tone: '' };
}

async function pick(K, app, v, cmd, ui) {
  const S = K.SAY, what = cmd.name;
  if (!cmd.args) { if (ui.open) { ui.open(what); return { text: S.pickerOpen(what), tone: '' }; } return { text: `Pick the ${what} with its picker, or name it: /${what} <name>.`, tone: '' }; }
  const p = choicesOf(app, v, what);
  const r = K.pickName(p.choices, cmd.args);
  if (!r.pick) { if (ui.open) ui.open(what); return { text: r.many ? S.several(what, cmd.args, r.many.map((c) => c.name)) : S.noSuch(what, cmd.args), tone: 'bad' }; }
  const h = v ? harnessOf(v) : null;
  if (h) {
    if (r.pick.explicit && !(ui.sure && await ui.sure(nameOf(h), r.pick))) return { text: '', tone: '' };
    if (what === 'mode') await app.harness.setMode(v.run.id, r.pick.value);
    else await app.harness.setOptionOf(v.run.id, p.id, r.pick.value);
  } else if (what === 'model') await app.pickModel(r.pick.value);
  else await app.pickEffort(r.pick.value);
  if (ui.picked) ui.picked(what, r.pick);
  return { text: S.picked(what, r.pick.name), tone: 'ok' };
}

/**
 * newLike(app, v): /clear — home (New chat), with the next new chat set
 * like the conversation v: its class, its model and effort, its sandbox;
 * on a coding agent's run that coding agent (its options) in the same
 * sandbox. Only for that chat: nothing is remembered as your default (a
 * pick at home is); v stays in the list as it was. → {text, tone}.
 */
export function newLike(app, v) {
  if (!v) return { text: '', tone: '' };
  const h = harnessOf(v);
  const cfg = v.config || {};
  const cls = v.class && v.class.id;
  if (cls && classes.find(app.classes, cls)) app.classId = cls;
  if (h && h.provider) {
    app.harness.pick = h.provider;
    const c = controls(h, app.harness.find(h.provider), { owner: true });
    for (const o of c.options) if (o.value !== '' && o.value != null) app.harness.setOption(h.provider, o.id, String(o.value));
  } else {
    if (app.harness.picked()) app.harness.pick = AGENT;
    app.model = cfg.pick || '';
    app.effort = cfg.effort || '';
  }
  const b = bindingOf(v);
  if (b && app.sbx) app.sbx.pick = { ref: b.ref, cwd: b.cwd || '', name: b.name || splitRef(b.ref).id };
  app.emit('class'); app.emit('model'); app.emit('sandboxes'); app.emit('harness');
  app.home();
  const who = h ? nameOf(h) : 'the agent';
  return { text: `New conversation with ${who}, set like the last one: your next message starts it. The earlier one stays in the list.`, tone: 'ok' };
}
