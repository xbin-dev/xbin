// native/project-needs.js — what waits for you across your projects, atop the
// Projects list (#56): a row per task question, approval, sign-in or failure
// and per coordinator's question, whatever project it is in, as the chats'
// list has them (native/convs.js needRow: an approval that says all of what
// would run is answered there) with its project's name. A project's own are
// the first part of its list (native/project-board.js).
import { html, nothing, repeat } from '/vendor/xb-native.js';
import { ctx } from './ui.js';
import { waiting, needKey } from '../model/places.js';
import { needRow } from './convs.js';

/** needsAcrossTpl(): the section, or nothing while nothing waits. */
export function needsAcrossTpl() {
  const items = waiting(ctx.app.needs).filter((n) => n.project && n.project.id && n.reason !== 'review');
  if (!items.length) return nothing;
  return html`<section title="Needs you" badge=${String(items.length)}>${repeat(items, needKey, (n) => needRow(n, n.project.name || ''))}</section>`;
}
