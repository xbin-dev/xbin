// native/find.js — a conversation opened at what a search found in it: the
// message stands at the top, its turn's steps unfolded when it is one of
// them, and the round button (`latest`) goes back to the end. A message far
// above the newest page is read with what is around it (Session.reach); what
// lies between comes as the reader gets there.
import { ui, ctx } from './ui.js';
import { holds } from '../model/turns.js';
import { toast } from './caps.js';

const LEAD = 2; // steps shown before the one found; those before them are the group's "N earlier steps"

/** openHit(r, q): open a found conversation's row at its hit (the row's `match`, API.md) — in the subagent's conversation when one said it. */
export function openHit(r, q) {
  const { app } = ctx, m = r.match || {}, run = m.run || r.id;
  // (was: the view held from before, if any; the hit is looked for in the one that is read now)
  ui.find = { run, msgId: m.msgId, seq: m.seq, compacted: !!m.compacted, q, was: app.session.views.get(run) || null };
  return app.select(run);
}

/** foundAt(v, rows): the key of the row to open at, once; true while it is being read; '' for none. */
export function foundAt(v, rows) {
  const f = ui.find, { session } = ctx.app;
  if (!f) return '';
  if (f.run !== v.run.id) { ui.find = null; return ''; }
  if (f.reading || session.views.get(f.run) === f.was) return true;
  const h = holds(rows, f.msgId);
  if (h) {
    ui.find = null;
    if (h.step >= 0) {
      const { row, step } = h, x = row.items[step];
      session.open.set(row.id, true);
      if (x.k === 'notice' || x.k === 'crowd') session.open.set(x.id, true);
      if (step > LEAD + 1) (ui.more ||= new Map()).set(row.id, row.items.length - step + LEAD);
    }
    return h.row.id;
  }
  if (!f.compacted && !f.tried && f.seq && session.shown().hasOlder) {
    f.reading = f.tried = true;
    session.reach(f.seq, f.run).catch(() => {}).finally(() => { f.reading = false; ctx.paint(); });
    return true;
  }
  ui.find = null;
  if (f.compacted) toast({ text: 'It is in the summary of earlier turns', icon: 'archive' });
  return '';
}
