/**
 * agent-end-words.js — the words of an end of the person's sessions their
 * workspace agent asks for (D321; docs/protocol/delegation.md §The person's
 * open sessions): each session as xbind previews it, the request's title
 * and heading, Allow's words for the sessions left ticked. Re-exported by
 * agent-chrome-words.js; it imports nothing of it (no cycle).
 */

const toMs = (v) => { const n = typeof v === 'number' ? (v > 1e12 ? v : v * 1000) : Date.parse(v || ''); return Number.isFinite(n) && n > 0 ? n : 0; };
const pad = (n) => String(n).padStart(2, '0');
const clock = (ms) => { const d = new Date(ms); return `${pad(d.getHours())}:${pad(d.getMinutes())}`; };
const lastOf = (path) => { const s = String(path || '').split('/').filter(Boolean).pop() || ''; return s ? s[0].toUpperCase() + s.slice(1) : ''; };

/** KNOWS_END: the approve's word that its sheet showed each session an end names, as a line the person could untick. */
export const KNOWS_END = 'end';

/**
 * endRows(req): the sessions an end's request names, as xbind previews them
 * (preview.end.sessions) — [{id, tile, kind, name, parts}]: kind "Terminal"
 * or the coding agent's session; name one a person or a start gave it ('':
 * none); parts each a fact of its own — when it started, when it was last
 * active, and for a coding agent whether it works or waits for you.
 */
export function endRows(req) {
  const e = (req && req.preview && req.preview.end) || {};
  const rows = Array.isArray(e.sessions) ? e.sessions : [];
  return rows.map((o) => {
    const at = (v) => (toMs(v) ? clock(toMs(v)) : '');
    const parts = [];
    if (at(o.started)) parts.push(`started ${at(o.started)}`);
    if (at(o.lastIO)) parts.push(o.kind === 'agent' ? `last active ${at(o.lastIO)}` : `last input or output ${at(o.lastIO)}`);
    if (o.kind === 'agent') parts.push(o.waits ? 'waits for you' : o.working ? 'working' : 'idle');
    return {
      id: String(o.id || ''), tile: String(o.tile || ''), name: String(o.name || ''), parts,
      kind: o.kind === 'agent' ? `${String(o.providerName || o.provider || 'Coding agent')} session` : 'Terminal',
      by: o.by === 'another agent' ? 'opened by another agent' : '',
    };
  });
}

/** endTitle(req): an end's request as a row of Needs you. */
export function endTitle(req) {
  const rows = endRows(req);
  if (rows.length === 1) return `End your ${rows[0].kind === 'Terminal' ? 'terminal' : rows[0].kind} in ${lastOf(rows[0].tile) || 'a tile'}`;
  return `End ${rows.length} of your sessions`;
}

/** endLabel(n): Allow's words on an end's sheet, for the n sessions ticked. */
export const endLabel = (n) => (n === 1 ? 'End 1 session' : `End ${n} sessions`);

/** END: the sheet's fixed words for an end. */
export const END = Object.freeze({
  group: 'Sessions to end',
  fact: 'Ended sessions stop for good, and their process with them. A coding agent’s transcript stays in your History. Untick any you want to keep.',
  none: 'Tick at least one session, or deny the request.',
});
