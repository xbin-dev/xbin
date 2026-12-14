// native/ws-commands.js — xbin's own slash commands in the workspace agent's
// native view (D316; in the app D324), as its web page runs them: the same
// offer and handlers (ws/commands.js — /compact, /clear and /new, /stop,
// /model, /help, each a shortcut to what the view already has) and the chat
// kit's rules (/vendor/chat/commands.js, loaded guarded by model/commands.js:
// on an xbind before kit revision 6 there are none, and "/compact" is a
// message, as before). The composer primitive lists them in its `slash`
// (xbin's say so in their description: the primitive has no chip); Send runs
// an exact one instead of sending it — nothing of it goes to the model. A
// disabled one keeps the text in the box and says why; "//" or a leading
// space sends the line as it is. What a command came to is said at the
// conversation's end, where the person is looking (`said`); /help is drawn
// there too, a line each.
import { html, nothing } from '/vendor/xb-native.js';
import { offer, run } from '../ws/commands.js';
import { loadKit } from '../model/commands.js';
import { jump } from './win.js';

let K = null;
let st = null;
let paint = () => {};

/** bind(store, paint): the store the view draws, and its repaint. */
export function bind(store, repaint) {
  st = store;
  paint = repaint;
  loadKit().then((m) => { K = m; if (m) paint(); });
}

// what the last command came to: {text, tone: '' | 'ok' | 'bad', help?: {title, lines}} — gone after a while, or at the
// next send. It is drawn at the conversation's end, and the conversation goes there (a reader scrolled up would not see
// it: the page draws /help by the composer, where the person is)
const said = { text: '', tone: '', help: null };
let saidT = null;
function say(text, tone = '', help = null) {
  Object.assign(said, { text: String(text || ''), tone: tone || '', help });
  clearTimeout(saidT);
  saidT = setTimeout(() => { Object.assign(said, { text: '', tone: '', help: null }); paint(); }, help ? 30000 : 8000);
  paint();
  try { jump(); } catch { /* no conversation in view */ }
}
/** forget(): what a command said goes (a message was sent). */
export function forget() { if (said.text || said.help) { Object.assign(said, { text: '', tone: '', help: null }); clearTimeout(saidT); } }

// the session's offer as the kit's menu: the workspace agent has no coding agent of its own, so xbin's rows alone
const menu = () => (K && st ? K.commandMenu(offer(st), [], { thing: 'session' }) : []);

/** slashOf(): the composer's `slash` — xbin's commands for the session in view, a disabled one with why ([] before the kit answers). */
export function slashOf() {
  return menu().map((r) => ({ name: r.name, ...(r.hint ? { hint: r.hint } : {}),
    description: `xbin: ${r.disabled ? `not now: ${r.disabled}` : r.description}` }));
}

/**
 * typed(text) → true when the text is an exact xbin command here: it runs
 * (or says why it can't), nothing is sent; false: a message — send it as
 * ever.
 */
export function typed(text) {
  if (!K || !st) return false;
  const c = K.commandOf(text, offer(st), []);
  if (!c || c.by !== 'xbin') return false;
  const S = st.S;
  if (c.disabled) { say(`/${c.name}: ${c.disabled}`, 'bad'); return true; }
  S.drafts.set(S.sel, '');
  if (c.name === 'help') {
    const h = K.helpOf(menu(), {});
    say(h.title, '', { title: h.title, lines: [...K.helpText(h).split('\n').slice(1)] });
    return true;
  }
  run(st, { name: c.name, args: c.args, say: (t, tone) => say(t, tone === 'bad' ? 'bad' : tone === 'ok' ? 'ok' : '') })
    .catch((e) => say(String((e && e.message) || e), 'bad'))
    .finally(paint);
  paint();
  return true;
}

const TONE = { bad: 'danger', ok: 'ok' };

/** saidTpl(): what the last command came to, at the conversation's end (nothing when it said nothing). */
export function saidTpl() {
  if (said.help) return html`<notice tone="info" title=${said.help.title} text=${said.help.lines.join('\n')}/>`;
  if (!said.text) return nothing;
  return html`<notice tone=${TONE[said.tone] || 'info'} text=${said.text}/>`;
}

/** testApi: what a test reads. */
export const testApi = () => ({ kit: !!K, said: { ...said } });
