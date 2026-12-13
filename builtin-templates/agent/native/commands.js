// native/commands.js — xbin's own slash commands in the native view (D316),
// as the web's page-commands.js runs them, over the same model
// (model/commands.js) and the kit's rules (/vendor/chat/commands.js, loaded
// guarded: on an xbind before kit revision 6 there are none, and a typed
// "/compact" is a message, as before). The composer primitive lists them in
// its `slash` (xbin's say so in their description: the primitive has no
// chip); Send runs an exact one instead of sending it. What it came to is the
// view's notice (say), a refusal its error line (fail); /help is that notice,
// a line each.
import { ctx, say, fail, setDraft } from './ui.js';
import { newChat } from './nav.js';
import { offerOf, run, loadKit } from '../model/commands.js';

let K = null;
loadKit().then((m) => { K = m; if (m && ctx.app) ctx.paint(); });

const offer = (v, disabled) => (K && !disabled ? offerOf(ctx.app, v) : []);

/** slashOf(v, agent, disabled): the composer's `slash` — xbin's commands and the agent's own (`agent`: what the seams gave), one per name. */
export function slashOf(v, agent, disabled = false) {
  if (!K) return agent;
  return K.commandMenu(offer(v, disabled), agent).map((r) => ({ name: r.name, ...(r.hint ? { hint: r.hint } : {}),
    description: r.xbin ? `xbin: ${r.disabled ? `not now: ${r.disabled}` : r.description}` : r.description }));
}

/**
 * typed(v, text, key, agent) → true when the text is an exact xbin command
 * here: it runs, nothing is sent; false: a message (a coding agent's own
 * command too) — send it as ever.
 */
export function typed(v, text, key, agent = []) {
  const app = ctx.app;
  if (!K || !app) return false;
  const c = K.commandOf(text, offer(v, false), agent);
  if (!c || c.by !== 'xbin') return false;
  if (app.attach.here(app.place).length) { fail(K.SAY.files); return true; }
  if (c.disabled) { fail(`/${c.name}: ${c.disabled}`); return true; }
  setDraft('', key);
  if (c.name === 'help') { say(K.helpText(K.helpOf(K.commandMenu(offer(v, false), agent), {}))); return true; }
  run(K, app, v, c, { returned: (t) => setDraft(t, key) }).then((r) => {
    if (c.name === 'clear' && r.tone !== 'bad') newChat(); // the new chat's screen, set like the conversation
    if (r.text) (r.tone === 'bad' ? fail : say)(r.text);
    ctx.paint();
  });
  return true;
}
