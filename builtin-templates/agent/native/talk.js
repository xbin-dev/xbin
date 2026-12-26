// native/talk.js — an open conversation in an app that folds (D425): the
// turns (native/rows.js), what waits docked over the composer (native/
// dock.js), the message box (native/box.js), its title a way to everything
// else (native/details.js). An app from before is native/chat.js's screen.
//
// Where the reader is: at what a search found (native/find.js); at the end,
// and followed there; or, when something
// came since they last read it, at "New" — where that begins. Which row is
// new is settled when the conversation opens (model/turns.js firstNew) and
// stays until it is left.
import { html, repeat, nothing } from '/vendor/xb-native.js';
import { ctx } from './ui.js';
import { rowsOf, rowTpl } from './rows.js';
import { withDays, firstNew } from '../model/turns.js';
import { winOf, more, moreAsked, asksMore, edge, latestOf, jump, drawsRows, PAGE } from './win.js';
import { waiting, waitsWord, dockTpl } from './dock.js';
import { boxTpl } from './box.js';
import { foundAt } from './find.js';
import { barTpl, pinsTpl, subtitleOf } from './head.js';
import { detailsSheet, openDetails } from './details.js';
import { hostedNoticeTpl } from './hosted.js';
import { openRender, openLive } from './tools.js';
import { openChild, openFile } from './chat.js';
import { planOf, harnessOf } from '../model/harness.js';
import { tokenWords } from '../model/spent.js';

let opened = { run: 0, news: undefined }; // the conversation on screen and its first new row (undefined: not settled)
const busy = (r) => ['running', 'awaiting', 'sleeping'].includes(r.status);

// rowsIn(s): the rows of what Session.shown() says, days and New among them
function rowsIn(s) {
  const v = ctx.app.session.current(), id = v ? v.run.id : 0;
  const rows = rowsOf(id, s.blocks, s.run, { cut: !!s.hasOlder });
  if (opened.run !== id) opened = { run: id, news: undefined };
  if (opened.news === undefined && rows.length) opened.news = v && !busy(s.run) ? firstNew(rows, { seen: v.readMs || 0, me: meName(), cut: !!s.hasOlder }) : '';
  const key = `${opened.news}|${!!s.hasOlder}`;
  if (opened.rows === rows && opened.key === key) return opened.out;
  opened.rows = rows; opened.key = key;
  return (opened.out = withDays(rows, { cut: !!s.hasOlder, news: opened.news || '' }));
}
const meName = () => (ctx.app.me && ctx.app.me.user) || '';

/** talkScreen(v): the open conversation. */
export function talkScreen(v) {
  drawsRows(rowsIn);
  const app = ctx.app, { rules } = app, r = v.run, s = app.session.shown();
  const t = rules.topBar(v, app.convs.find(r.rootId || r.id), app.me);
  const rows = rowsIn(s), found = foundAt(v, rows);
  if (found === true) return comingScreen(t.title);
  const w = winOf({ blocks: rows }, r.id, found ? { at: found, go: true } : { at: opened.news ? 'new' : '' });
  const waits = waiting(v, s.blocks), own = waits.find((x) => x.run === r.id) || waits[0];
  const seen = w.start || w.end < rows.length ? rows.slice(w.start, w.end) : rows;
  const mine = [...rows].reverse().find((x) => x.k === 'user' && (!x.b.sender || x.b.sender === meName()));
  const said = [...rows].reverse().find((x) => x.k === 'say');
  const o = { talk: t.talk, me: meName(), status: r.status, harness: r.engine === 'harness', plan: planOf(harnessOf(r)), waits: own ? waitsWord(own) : '', openChild, openFile, openRender, openLive,
    spent: (x) => tokenWords(v.messages, x) };
  const older = w.start > 0 || s.hasOlder, by = asksMore(w);
  return html`<screen title=${t.title} subtitle=${subtitleOf(v, t) || nothing} style="scroll" @title=${openDetails(v)}>
    ${barTpl(v, t)}
    ${pinsTpl(v, t, !!w.atBottom)}
    <transcript follow ?older=${older && by} @more=${more} anchor=${!w.atBottom && w.anchor != null ? String(w.anchor) : nothing} scrollTo=${`${w.target || 'end'}#${w.jumps}`} @edge=${edge}
        latest=${latestOf(w, s) || nothing} @latest=${jump}>
      ${hostedNoticeTpl(v)}
      ${older && !by ? html`<toolcard style="line" title="Earlier messages" icon="arrow-up" state="ok" @open=${moreAsked}/>` : nothing}
      ${s.olderHidden && !w.start && !s.hasOlder ? html`<separator text="Earlier turns are in the summary"/>` : nothing}
      ${repeat(seen, (x) => x.id, (x) => rowTpl(x, x === mine ? { ...o, last: true } : o))}
      ${ctx.ext.end(v, s) || nothing}
    </transcript>
    ${dockTpl(v, t, waits)}
    ${boxTpl(v, t, { last: said && said.foot ? said.text : '', waits: waits.length })}
    ${detailsSheet(v, t)}
  </screen>`;
}

// a conversation under the open one: the end of it as it was last seen
const under = new Map(); // run id → {rows, title, tpl}
/** underScreen({id, title}): a subagent's parent, one another was opened from (back reads it again). */
export function underScreen(c) {
  const app = ctx.app, v = app.session.merged(c.id), rows = v ? rowsOf(c.id, app.session.blocks(c.id), v.run, { cut: !!v.hasOlder }) : null;
  const title = c.title || `#${c.id}`, m = under.get(c.id);
  if (m && m.rows === rows && m.title === title && rows) return m.tpl;
  const tpl = html`<screen title=${title} style="scroll"><transcript>${rows ? repeat(rows.slice(-PAGE), (x) => x.id, (x) => rowTpl(x, { me: meName(), status: v.run.status, why: false })) : nothing}</transcript></screen>`;
  if (under.size > 8) under.clear();
  under.set(c.id, { rows, title, tpl });
  return tpl;
}

// a conversation on its way: grey lines where its words come, in its layout, never a spinner
export const comingScreen = (title) => html`<screen title=${title || ' '} style="scroll">
  <skeleton lines=${2}/><skeleton lines=${5}/><skeleton lines=${3}/>
  <composer style="box" disabled placeholder="Follow up…"/>
</screen>`;
