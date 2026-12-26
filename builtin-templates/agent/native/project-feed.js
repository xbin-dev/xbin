// native/project-feed.js — a project's feed in the app: what happened as an
// inbox, newest first, a line before each day, what came since one last
// looked marked. A tap opens the task it is about (its pull request's page on
// the platform: the long press). Looking at it is reading it: the marks stay
// for this look and are gone at the next.
import { html, nothing, repeat } from '/vendor/xb-native.js';
import { ctx } from './ui.js';
import { rev } from './caps.js';
import { projectFeed } from '../model/project-feed.js';
import { projectSeen } from '../model/project-seen.js';
import { feedRow, feedDays, hostName } from '../model/project-rows.js';
import { openUrl } from './projects.js';
import { openTask, loadingRows } from './project-acts.js';

/** feedTpl(s, pv): the list (s: the screen's entry: from where on it is new). */
export function feedTpl(s, pv) {
  const app = ctx.app, f = projectFeed(app), st = f.ensure(pv.id), seen = projectSeen(app);
  if (s.newFrom == null) s.newFrom = seen.of(pv.id);
  const titles = new Map((app.projects.taskList(pv.id).items || []).map((t) => [t.n, t.title]));
  const rows = f.items(pv.id).map((ev) => feedRow(ev, titles.get(ev.n)));
  if (rows.length) seen.look(pv.id, rows[0].id);
  if (!rows.length) return st.loading || !st.loaded ? loadingRows(8) : html`<section>${st.err ? html`<notice tone="danger" text=${st.err}/>` : html`<empty icon="bell" title="Nothing has happened yet"/>`}</section>`;
  const days = rev('separator') ? feedDays(rows, { seen: s.newFrom }) : rows.map((row) => ({ key: row.key, row: { ...row, unread: s.newFrom && row.id > s.newFrom } }));
  const host = hostName(pv);
  return html`<list style="plain">
    ${st.err ? html`<notice tone="danger" text=${st.err}/>` : nothing}
    ${st.more ? html`<row title="Read newer" icon="refresh" ?disabled=${st.loading} @tap=${() => f.load(pv.id)}/>` : nothing}
    ${repeat(days, (x) => x.key, ({ day, row: r }) => (day ? html`<separator at=${day}/>` : html`<row title=${r.title} titleLines="1" subtitle=${r.line} subtitleLines="1" text=${r.text && r.text !== r.title ? r.text : nothing} textLines="2"
        icon=${r.icon} tone=${r.tone} detailAt=${r.at || nothing} detailFormat="time" detailPlace="title" ?unread=${r.unread} marks=${r.woke ? [{ icon: 'agent', label: 'the coordinator was told' }] : nothing}
        ?nav=${!!(r.n || r.url)} @tap=${() => { if (r.n && titles.has(r.n)) openTask(pv.id, r.n); else if (r.url) openUrl(r.url); }}>
      ${r.url ? html`<actions menu="press"><button icon="external" @tap=${() => openUrl(r.url)}>${`Open on ${host}`}</button></actions>` : nothing}
    </row>`))}
  </list>`;
}
