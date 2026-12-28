// native/told.js — what the agent told its person and stays in front of them
// until it is done, as a banner of its own in the app, outside the turn's
// folded work: they came here from it. Whether it is done, and "Mark as done"
// (model/told.js; the web's is told-line.js).
import { html, nothing } from '/vendor/xb-native.js';
import { ctx } from './ui.js';
import { rev } from './caps.js';
import { TOLD, toldOf } from '../model/told.js';
import { parseArgs } from '../model/tool-heads.js';

// sentences one after another, each with its stop (the button says by itself that it isn't done)
const said = (parts) => parts.filter(Boolean).map((p, i, all) => (i < all.length - 1 && !/[.!?…]$/.test(p) ? p + '.' : p)).join(' ');

/** toldTpl(b): the banner of a notify_user call, or nothing. */
export function toldTpl(b) {
  const s = ctx.app.session, t = toldOf(s, b);
  if (!t) return nothing;
  const a = parseArgs(b.args), open = t.state === 'open' || t.state === 'busy';
  const act = t.can || t.state === 'busy' ? html`<button icon="check" ?busy=${t.state === 'busy'} @tap=${() => s.noticeDone(t.id)}>${TOLD.act}</button>` : nothing;
  const inside = rev('notice', 2); // (before it a banner has no button: it stands under it)
  return html`<notice tone=${open ? (t.needs ? 'warn' : 'info') : t.state === 'done' ? 'ok' : 'muted'} title=${a.title || nothing}
      text=${said([t.state === 'done' ? '' : a.body, act === nothing ? t.words : '', t.err]) || nothing}>${inside ? act : nothing}</notice>${inside || act === nothing ? nothing : html`<stack axis="h">${act}</stack>`}`;
}
