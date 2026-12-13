/**
 * agent-commands.js — xbin's own slash commands in the Agent tab (D316): what
 * <bx-agent> offers its composer, and how it runs them. The table, the menu,
 * the parse and the clash rule are the chat kit's (/vendor/chat/commands.js);
 * the composer lists the commands and sends nothing for one — it emits
 * 'bx-chat-command', which runXbin answers here.
 *
 * Each command is a shortcut to what the tab already does:
 *   /clear (/new)  a new session of the same coding agent in this one's
 *                  place, as the launcher starts one (bx-frame _startKind:
 *                  its mode and model are the person's last picks for that
 *                  agent, D229). This session is ended — a session left
 *                  running in a tab nobody looks at keeps its process and
 *                  counts toward the person's session limit — and its
 *                  transcript stays in History, where it can be continued.
 *                  Not while a turn runs: /stop first
 *   /stop          Stop (agent-queue.js stop: what waits comes back first)
 *   /model /mode /effort  the picker over the box, or the choice named
 *   /compact       the coding agent's own when it advertises one (its row
 *                  and its text, as before); xbin has no compaction of its
 *                  own for a coding agent, so its row says so
 *   /help          drawn by the composer
 * The agent's own command of the same name always wins: the composer lists
 * its row and sends its text, as before.
 */
import { SAY, pickName } from '/vendor/chat/commands.js';
import { modeConfirm } from '/vendor/chat/ask.js';
import { stop } from '/vendor/agent-queue.js';

// xbinOffer(a): the commands the tab offers now — [{name, disabled}], `disabled` why one can't run now
export function xbinOffer(a) {
  if (a.history || a.ended) return [];
  const name = a._provName();
  const live = !!a.session && !a.restarting;
  const st = a._status();
  const busy = live && (st === 'running' || st === 'waiting_permission' || st === 'cancelling');
  const notYet = live ? '' : 'the session has not started';
  const has = (k) => notYet || (pickerOf(a, k) ? '' : `${name} offers no ${k === 'effort' ? 'effort setting' : k === 'mode' ? 'modes' : 'model choice'}`);
  return [
    { name: 'compact', disabled: SAY.noCompact(name) },
    { name: 'clear', disabled: !a.session ? notYet : busy ? 'a turn is running: /stop it first' : '' },
    { name: 'stop', disabled: busy ? '' : SAY.nothingRuns },
    { name: 'model', disabled: has('model') },
    { name: 'mode', disabled: has('mode') },
    { name: 'effort', disabled: has('effort') },
    { name: 'help' },
  ];
}

// pickerOf(a, kind): the picker a command opens — {id, choices: [{value, name, explicit}]} — or null: the agent
// offers none. A mode is a config option of category mode, else its modes (session/set_mode), as the pickers show it.
export function pickerOf(a, kind) {
  const opts = a._options().filter((o) => o.type === 'select' && Array.isArray(o.options) && o.options.length);
  const of = (o) => o && { id: o.id, choices: o.options.map((v) => ({ value: v.value, name: v.name || v.value })) };
  if (kind === 'model') return of(opts.find((o) => o.category === 'model' || o.id === 'model'));
  if (kind === 'effort') return of(opts.find((o) => o.category === 'thought_level' || /effort|reasoning|thought/i.test(`${o.id} ${o.name || ''}`)));
  const mo = opts.find((o) => o.category === 'mode' || o.id === 'mode' || (o.name || '').toLowerCase() === 'mode');
  if (mo) return of(mo);
  const ms = a._modes();
  return ms.length ? { id: 'mode', choices: ms.map((m) => ({ value: m.id, name: m.name || m.id, explicit: !!m.explicit })) } : null;
}

// runXbin(a, {name, args, say}): a command the composer was sent
export async function runXbin(a, d) {
  const name = a._provName();
  if (d.name === 'clear') {
    // the launcher's start, in this tab's place: the window takes it (bx-frame _startKind), ends this session and closes
    // its tab once the new one is there (`replace`), and says it took it by preventDefault. The new tab is the answer.
    const ev = new CustomEvent('bx-new-agent', { detail: { provider: a.provider || a._provider || a._tx.meta?.provider || '', replace: true }, bubbles: true, cancelable: true });
    a.dispatchEvent(ev);
    if (ev.defaultPrevented) d.say(`Starting a new ${name} session; this one is ended and kept in History.`, 'ok');
    else d.say('A new session can’t be started from here: start one with + in the window.', 'bad');
    return;
  }
  if (d.name === 'stop') { d.say(SAY.stopping); await stop(a); return; }
  if (d.name === 'model' || d.name === 'mode' || d.name === 'effort') await pickBy(a, d);
}

// /model, /mode, /effort: without a name the picker over the box opens; with one that names exactly one choice it
// is picked (a mode that stops the agent asking is confirmed first, in the kit's words)
async function pickBy(a, d) {
  const p = pickerOf(a, d.name);
  if (!p) return;
  if (!d.args) { if (openPicker(a, p.id)) d.say(SAY.pickerOpen(d.name)); return; }
  const r = pickName(p.choices, d.args);
  if (!r.pick) { openPicker(a, p.id); d.say(r.many ? SAY.several(d.name, d.args, r.many.map((c) => c.name)) : SAY.noSuch(d.name, d.args), 'bad'); return; }
  if (r.pick.explicit && !(await a.chatCtx.confirm(modeConfirm(a._provName(), r.pick)))) return;
  if (await a._setOption(p.id, r.pick.value)) d.say(SAY.picked(d.name, r.pick.name), 'ok');
  else d.say(a._error || `The ${d.name} was not changed.`, 'bad');
}

// the composer's <select> for a picker, focused and opened where the browser lets it
function openPicker(a, id) {
  const sel = a.renderRoot?.querySelector(`bx-chat-composer label[data-picker="${CSS.escape(id)}"] select`);
  if (!sel) return false;
  sel.focus();
  try { sel.showPicker?.(); } catch { /* no gesture to open it from: focused, the arrow keys pick */ }
  return true;
}
