// ws/commands.js — xbin's own slash commands on the workspace agent's page
// (D316): what its composer (the chat kit's <bx-chat-composer>, which lists
// them, parses the draft and sends nothing for one) offers, and how the page
// runs each — a shortcut to what the page already has:
//   /compact   POST /runs/{id}/compact (open in workspace mode): earlier turns
//              summarised now; while a turn runs it waits for its end
//   /clear     a new session, as the sessions pop-over's "New session" makes
//              one (the scope and model of the one in view); the earlier one
//              stays in the list (/new too)
//   /stop      Stop
//   /model     the scope panel's model view; with a model named, what
//              switching to it would change (the panel's own next step)
//   /help      drawn by the composer
// The table, the parse and the words are the kit's (/vendor/chat/commands.js,
// kit revision 6). This page ships with xbind, so the two match; its words
// are still loaded guarded, as the normal page's are (model/commands.js
// loadKit).
import { ws } from './api.js';
import { errOf } from './store.js';
import { loadKit } from '../model/commands.js';

let K = null;
loadKit().then((m) => { K = m; });

/** offer(store): [{name, disabled}] for the session in view. */
export function offer(store) {
  const { S } = store;
  const v = store.session.current();
  if (S.sel == null || !v) return [];
  const cs = store.composerNow();
  const off = cs.disabled ? cs.placeholder || 'the agent can’t take a message now' : '';
  return [
    { name: 'compact', disabled: off || (store.hasUserMessage() ? '' : 'there is nothing to compact yet') },
    { name: 'clear', disabled: store.offline() ? 'xbin can’t be reached' : '' },
    { name: 'stop', disabled: store.busy() ? '' : 'nothing is running' },
    { name: 'model', disabled: store.models().length ? '' : 'no models are listed' },
    { name: 'help' },
  ];
}

/** run(store, {name, args, say}): a command the composer was sent. */
export async function run(store, d) {
  const { S } = store;
  const say = d.say;
  const SAY = (K && K.SAY) || {};
  if (d.name === 'compact') {
    say(SAY.compacting || 'Compacting earlier turns…');
    const r = await ws.compact(S.sel);
    if (!r.ok) say(r.status === 0 ? SAY.offline : errOf(r, 'Earlier turns were not summarised.'), 'bad');
    else if (r.data && r.data.queued) say(SAY.compactQueued);
    return;
  }
  if (d.name === 'clear') {
    const from = S.sel;
    S.ses.err = '';
    await store.sessions.create();
    if (S.ses.err) { say(S.ses.err, 'bad'); S.ses.err = ''; return; }
    if (S.sel !== from) say('A new session was started; the earlier one is in Sessions.', 'ok');
    return;
  }
  if (d.name === 'stop') {
    say(SAY.stopping || 'Stopping the running turn…');
    const r = await store.stop();
    if (r && !r.ok) say(errOf(r, 'The turn was not stopped.'), 'bad');
    return;
  }
  if (d.name === 'model') {
    await store.openScope({ models: true });
    if (!d.args || !K) return;
    const r = K.pickName(store.models().map((m) => ({ value: m.id, name: m.name || m.id })), d.args);
    if (r.pick) { store.scope.pick(r.pick.value); return; }
    say(r.many ? SAY.several('model', d.args, r.many.map((c) => c.name)) : SAY.noSuch('model', d.args), 'bad');
  }
}
