// native/conv-row.js — a conversation as a row (D427; what it says is
// model/conv-row.js): the title, bold while unread, and the time at its end;
// under it the state in a word while it has one, with how the last thing
// starts below, else who said the last thing and how it starts, two lines of
// it. The live mark in the margin while it works or waits. Every list of
// conversations draws it: your chats and what waits (native/convs.js), an
// automation's runs, a project's tasks.
import { html, nothing } from '/vendor/xb-native.js';
import { ctx } from './ui.js';
import { rowView } from '../model/conv-row.js';

/**
 * convRow(r, o): r a summary (GET /conversations, /needs, the stream's row).
 *   view      its rowView, when the caller has it (or changed it)
 *   need      its item of Needs you
 *   key       its key where rows are picked (list `selecting`)
 *   selected  it is the one open beside the list
 *   owner     say whose it is, by their initials before it (another's, in Shared)
 *   tap       what a tap does (default: opens it)
 *   actions   its <actions>
 *   body      what stands under its words (buttons, a hit's text)
 *   titleLines  its title's lines at most (default 1)
 */
export function convRow(r, { view = null, need = null, selected = false, owner = false, tap = null, actions = nothing, body = nothing, titleLines = 1 } = {}) {
  const v = view || rowView(r, { me: ctx.app.me, need });
  const two = !!v.text; // a state, and how it starts; else the last thing said, on two lines
  const whole = !!(v.run && v.run.whole); // what may be approved from here is read to its end, at any text size
  return html`<row title=${v.title} titleLines=${titleLines} ?unread=${v.unread} detailAt=${v.at || nothing} detailPlace="title"
      avatar=${owner && r.owner ? { name: r.owner } : nothing} live=${v.live || nothing} subtitle=${v.sub || nothing} subtitleLines=${two ? 1 : whole ? nothing : 2} text=${v.text || nothing} textLines=${1}
      marks=${v.marks.length ? v.marks : nothing} chips=${v.chips.length ? v.chips : nothing} ?selected=${selected}
      @tap=${tap || (() => ctx.app.select((need && need.subRun) || r.id))}>
    ${actions}${body}
  </row>`;
}
