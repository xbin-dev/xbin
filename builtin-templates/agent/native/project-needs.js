// native/project-needs.js — what waits for you across your projects, atop the
// Projects list (#56): a row per task question, approval, sign-in or failure
// and per coordinator's question, whatever project it is in; a tap opens the
// conversation it waits in, where the dock answers it. A project's own are
// the first part of its list (native/project-board.js). The words are
// model/project-needs.js's.
import { html, nothing, repeat } from '/vendor/xb-native.js';
import { ctx } from './ui.js';
import { needRows } from '../model/project-needs.js';
import { taskGroups } from '../model/project-rows.js';

/** needLine(r): why it waits, as a row's second line. */
const lineOf = (r) => (taskGroups([], { needs: [{ ...r, n: 0 }] })[0].rows[0].line);

/** needsAcrossTpl(): the section, or nothing while nothing waits. */
export function needsAcrossTpl() {
  const app = ctx.app;
  const items = (app.needs || []).filter((n) => n.project && n.project.id);
  const rows = needRows(items);
  if (!rows.length) return nothing;
  const of = new Map(items.map((n) => [`${n.reason}:${n.run.id}:${n.subRun || ''}`, n.project]));
  return html`<section title="Needs you" badge=${String(rows.length)}>${repeat(rows, (r) => r.key, (r) => {
    const p = of.get(r.key) || {};
    return html`<row title=${r.title || 'Coordinator'} titleLines="1" subtitle=${`${p.name || `Project ${p.id}`}${r.n ? ` #${r.n}` : ''}: ${lineOf(r)}`} subtitleLines="1" text=${r.text || nothing} textLines="2"
      detailAt=${r.since || nothing} detailPlace="title" live="needs" nav @tap=${() => app.select(r.run)}/>`;
  })}</section>`;
}
