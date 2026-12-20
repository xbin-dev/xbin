/**
 * agent-log-words.js — the small words of the person's log
 * (/vendor/agent-log-words.js): agent-chrome-words.js's grantWords,
 * underWords and asking, split from it for the size budget (D219) and used
 * by its did(), so the elements, the vectors
 * (native/tools/delegation-words.mjs → audit-words.json) and the app's port
 * (DelegationWords.swift) read them as part of the chrome's words. Pure: no
 * DOM, no lit, no imports. Said from xbind's own fields only.
 */

const GRANT = { once: 'once', hour: 'for one hour', always: 'until you take it back' };
/** grantWords(under): how wide and how long a decision's grant is — "for one hour, every change" ('' none). */
export const grantWords = (u) => { const [g, sc] = String(u || '').split(' '); return GRANT[g] ? `${GRANT[g]}${sc === 'tile' ? ', every change' : sc === 'call' ? ', this action' : ''}` : ''; };
/** underWords(row): under what an act of the agent's ran — the person's preference, a standing approval, a one-time allow ('' none). */
export const underWords = (row) => { const u = String(row.under || '');
  return u === 'preference' ? 'without asking: your preference' : u.startsWith('approval:') ? 'under a standing approval of yours' : u ? `under “always, ${u === 'tile' ? 'every change' : 'this action'}”` : row.ticket ? 'you allowed it once' : ''; };
/**
 * asking(row): the agent's own asking and record-keeping at xbind — a request
 * filed or withdrawn, a change set proposed, its session's handle opened, kept
 * and closed, what a turn filed announced at its end (D383: the notifications
 * it held go; it decides and changes nothing). Nothing of the person's was
 * changed: the log lists these under Everything ('' for a row that is none).
 */
export function asking(row) {
  if (row.path === '/api/xbin/delegate/announce' && row.method === 'POST' && !row.dryRun) return "Announced what it asked at its turn's end";
  const m = /^\/api\/xbin\/delegate\/(requests|changesets|sessions)(\/.*)?$/.exec(row.path || '');
  if (!m || row.dryRun || !row.method || row.method === 'GET') return '';
  const [, what, rest] = m;
  if (what === 'sessions') return row.method === 'POST' && !rest ? 'Began a session' : row.method === 'DELETE' ? 'Ended a session' : "Updated its session's record";
  if (row.method === 'POST' && !rest) return what === 'requests' ? 'Asked for your approval' : 'Proposed admin changes';
  if (row.method === 'DELETE' && row.under === 'replaced') return what === 'requests' ? 'Replaced a request with a new one' : 'Replaced proposed changes with new ones'; // (D265)
  return row.method === 'DELETE' ? (what === 'requests' ? 'Withdrew a request' : 'Withdrew proposed admin changes') : '';
}
