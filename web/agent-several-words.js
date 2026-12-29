/**
 * agent-several-words.js — a workspace agent's start on several tiles, as
 * xbin's approval sheet, its rows and a plan's review say it
 * (/vendor/agent-several-words.js, D441; docs/protocol/delegation.md §A
 * start on several tiles). One approval with everything in it: what the
 * tile agent is to do, a row for each tile with its tick, then the pickers
 * and the one home question. Pure: no DOM, no lit; node tests hold it
 * (hack/agent-several-words.test.mjs) and the app's port is held to it by
 * vectors (native/tools/several-words.mjs).
 *
 * Everything is xbind's answer: `tiles` of the request, a row for each in
 * preview.session.tiles ({tile, name, reason?, level, others?, trusted?,
 * working?, first?, has?, new?}), preview.session.continue's `adds`, and
 * preview.session.leftOut once some are left out.
 */
import { isSeveral, shortNames, tilesWord } from './several.js';

const sess = (req) => (req && req.preview && req.preview.session) || {};
const rowsOf = (req) => (Array.isArray(sess(req).tiles) ? sess(req).tiles : []);
const contOf = (req) => { const c = sess(req).continue; return c && c.session ? c : null; };

/** KNOWS_TILES: the approve's word that its sheet shows every tile of a start with its tick: without it xbind decides none on several. */
export const KNOWS_TILES = 'tiles';

/** setTiles(req): every tile of a start on several, or of the session a message goes to, the first first; [] for one. */
export function setTiles(req) {
  if (isSeveral(req)) return req.tiles;
  const rows = rowsOf(req).map((r) => r.tile);
  return rows.length > 1 ? rows : [];
}
/** isSet(req): it is about several tiles. */
export const isSet = (req) => setTiles(req).length > 1;

/** setNeed(req): such a request as a row's title — "Start an agent on 6 tiles". */
export function setNeed(req) {
  const n = setTiles(req).length;
  if (req.kind === 'message') { const m = (req.preview && req.preview.message) || {}; return `Send a message to ${m.providerName || m.provider || 'the tile agent'} on ${tilesWord(n)}`; }
  const c = contOf(req), adds = (c && c.adds) || [];
  if (adds.length) return `Give an agent ${more(adds.length)}`;
  return `${c || sess(req).resume ? 'Continue' : 'Start'} an agent on ${tilesWord(n)}`;
}
const more = (n) => `${n} more tile${n === 1 ? '' : 's'}`;

/**
 * setHeading(req, on, continuing): the sheet's heading for the tiles left
 * ticked (on, their number) — {before, strong, after}. A session it goes on
 * in is given what it adds.
 */
export function setHeading(req, on = setTiles(req).length, continuing = !!contOf(req)) {
  if (req.kind === 'message') { const m = (req.preview && req.preview.message) || {}; return { before: `Send this message to the ${m.providerName || m.provider || 'tile agent'} session on `, strong: tilesWord(setTiles(req).length), after: '?' }; }
  const c = continuing ? contOf(req) : null, adds = c ? on - ((c.tiles || []).length) : 0;
  if (adds > 0) return { before: 'Give this agent ', strong: more(adds), after: '?' };
  if (req.state === 'failed' && req.failure && req.failure.retry) return { before: 'Try again to start an agent on ', strong: tilesWord(on), after: '?' };
  return { before: c || sess(req).resume ? 'Continue the agent on ' : 'Start an agent on ', strong: tilesWord(on), after: '?' };
}

/** othersCan(others): who else can change a tile's code — "bob can change it", "bob and 2 more can change it" ('' nobody). */
export function othersCan(others) {
  const o = Array.isArray(others) ? others : [];
  return o.length ? `${o[0]}${o.length > 1 ? ` and ${o.length - 1} more` : ''} can change it` : '';
}
/** worksThere(n): "an agent works there now", "2 agents work there now" ('' none). */
export const worksThere = (n) => (n > 1 ? `${n} agents work there now` : n === 1 ? 'an agent works there now' : '');

/**
 * setRows(req, off, continuing): the rows of the sheet — [{tile, name, reason,
 * on, locked, facts: [{key, text, tip?}]}]. off: the tiles its person took
 * out ({path: true}). locked: its tick can't be taken away — the tile the
 * session starts in, and what a session it goes on in has already. name: the
 * end of its path no other of them ends in. Of a session it goes on in, what
 * it is given comes first, and what it has already says no reason again.
 */
export function setRows(req, off = {}, continuing = !!contOf(req)) {
  const rows = rowsOf(req), names = shortNames(rows.map((r) => r.tile));
  const adds = continuing ? (contOf(req) || {}).adds || [] : [];
  const out = rows.map((r) => {
    const has = continuing && r.has === true, locked = r.first === true || has;
    const facts = [
      adds.includes(r.tile) ? { key: 'adds', text: 'new to it' } : !continuing && r.first ? { key: 'first', text: 'starts here' } : null,
      r.new ? { key: 'new', text: 'made by this plan' } : null,
      othersCan(r.others) ? { key: 'others', text: othersCan(r.others), tip: `${r.others.join(', ')}${r.trusted ? '. You trust it.' : ''}` } : null,
      worksThere(r.working) ? { key: 'working', text: worksThere(r.working) } : null,
    ].filter(Boolean);
    return { tile: r.tile, name: names.get(r.tile), reason: has ? '' : String(r.reason || ''), on: locked || !off[r.tile], locked, facts };
  });
  return adds.length ? [...out.filter((r) => adds.includes(r.tile)), ...out.filter((r) => !adds.includes(r.tile))] : out; // (what it is given, then what it has)
}

/** saidInRows(req, brief): how many characters of the brief say again what the rows say: its lines of why each tile is needed ("- apps/a: why"). */
export function saidInRows(req, brief) {
  const said = new Set(rowsOf(req).filter((r) => r.reason && !(r.has && contOf(req))).map((r) => `- ${r.tile}: ${r.reason}`));
  return said.size ? String(brief ?? '').split('\n').reduce((n, l) => (said.has(l) ? n + [...l].length + 1 : n), 0) : 0;
}

/** ticked(req, off, continuing): the tiles left ticked, in the request's order. */
export const ticked = (req, off = {}, continuing = !!contOf(req)) => { const on = setRows(req, off, continuing).filter((r) => r.on).map((r) => r.tile); return rowsOf(req).map((r) => r.tile).filter((t) => on.includes(t)); };

/** leftOut(req): the tiles a start was drawn again without, and xbind's line its brief then ends with — {tiles, line} or null. */
export function leftOut(req) {
  const l = sess(req).leftOut;
  return l && typeof l.line === 'string' && l.line ? { tiles: l.tiles || [], line: l.line } : null;
}

/**
 * asksHome(req, continuing): the sheet asks which home the session gets. One
 * it goes on in has its home, and asks only where it is given a tile more
 * and is on the person's own: a fresh one stays fresh.
 */
export function asksHome(req, continuing = !!contOf(req)) {
  const c = continuing ? contOf(req) : null;
  return !c || ((c.adds || []).length > 0 && c.home !== 'fresh');
}

/** trustOf(req): the tiles the start's home asks its person to trust — xbind's question for each ([] none). */
export function trustOf(req) {
  const h = sess(req).home || {}, q = (h.mode === 'fresh' || h.mode === 'copy') && h.trust ? h.trust : sess(req).signInTrust;
  if (!q || typeof q !== 'object') return [];
  return Array.isArray(q.tiles) && q.tiles.length ? q.tiles : [q];
}

/**
 * setBody(req, body, off, continuing): what an approve (a Try again) of a
 * start on several tiles says besides — the word, the tiles left ticked where
 * some are not, and, where it trusts, which questions the sheet showed. req:
 * the start as the sheet shows it now (drawn again for the ticks), from: the
 * request it was filed as.
 */
export function setBody(req, body, { from = req, off = {}, continuing = !!contOf(req) } = {}) {
  if (!isSet(from)) return body;
  const on = ticked(from, off, continuing);
  const out = { ...body, knows: [...new Set([...(body.knows || []), KNOWS_TILES])] };
  if (on.length < rowsOf(from).length) out.tiles = on;
  if (body.home === 'trust' || body.trust) out.seen = { ...(body.seen || {}), trust: trustOf(req).map((q) => String(q.basis || '')) };
  return out;
}

/** SET: the sheet's words around the rows. */
export const SET = Object.freeze({
  legend: 'Tiles',
  unseen: 'Scroll to the last tile to allow it',
  unseenPlan: 'Scroll to the last tile to apply it',
  drawing: 'Reading it again',
  adds: 'and, from xbin:',
  acts: 'Edits files and runs commands in all of these tiles',
  calls: 'It can call the tile APIs these tiles are granted',
});
