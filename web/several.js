/**
 * several.js — a session on several tiles, as the window knows it: which
 * tiles, what the session is called, which of a listing's sessions have their
 * tab here and which in another tile's window, and what the list of tiles
 * offers (bx-tile-picker.js draws it, frame-several.js and
 * bx-session-tiles.js use it).
 *
 * A session has one tile, or `tiles`: all of them, the one it starts in
 * first, the others sorted (docs/protocol/agents.md). The first tile's window
 * has its tab; it is a row in the others'. A session on one tile never says
 * `tiles`, and nothing here changes what is said of it.
 *
 * Pure: no DOM, no lit, no fetch.
 */

/** MOST: the tiles one session may have. */
export const MOST = 50;

const str = (v) => (typeof v === 'string' ? v : '');
const clean = (tiles) => [...new Set((tiles || []).filter((t) => typeof t === 'string' && t))];

/** baseOf(tile): the last part of its path. */
export const baseOf = (tile) => str(tile).split('/').pop() || str(tile);

/** setOf(first, others) → every tile of the session: the first, then the others sorted, each once. */
export const setOf = (first, others) => [first, ...clean(others).filter((t) => t !== first).sort()];

/** isSeveral(row): a session's (or a tab's, a past session's) row names more than one tile. */
export const isSeveral = (row) => Array.isArray(row?.tiles) && row.tiles.length > 1;

/** firstOf(row): the tile whose window has its tab. */
export const firstOf = (row) => (isSeveral(row) ? row.tiles[0] : str(row?.cwd));

/** isGuest(row, tile): a session that works on `tile` and has its tab in another tile's window. */
export const isGuest = (row, tile) => isSeveral(row) && row.tiles[0] !== tile && row.tiles.includes(tile);

/** splitRows(rows, tile) → {own, guests}: a listing with several=1, by whose tab is in this tile's window. */
export function splitRows(rows, tile) {
  const own = [], guests = [];
  for (const r of rows || []) (isGuest(r, tile) ? guests : own).push(r);
  return { own, guests };
}

/** eventHere(e, tile): an event of a session that has `tile` among its others (its component is the first one). */
export const eventHere = (e, tile) => !!e && e.component !== tile && isSeveral(e.data) && e.data.tiles.includes(tile);

/** tilesFields(row) → {tiles} for a tab, or nothing: what a tab of one tile has never had. */
export const tilesFields = (row) => (isSeveral(row) ? { tiles: [...row.tiles] } : {});

// ---- words ----

const more = (n, one, many) => `${n} more${n === 1 ? one : many}`;
/** setName(tiles): "orders and 5 more" — what a session is called until its agent (or the person) names it. */
export const setName = (tiles) => (tiles.length > 1 ? `${baseOf(tiles[0])} and ${more(tiles.length - 1, '', '')}` : baseOf(tiles[0]));
/** setShort(tiles): "orders +5", where that is too long. */
export const setShort = (tiles) => (tiles.length > 1 ? `${baseOf(tiles[0])} +${tiles.length - 1}` : baseOf(tiles[0]));
/** tilesWord(n): "6 tiles". */
export const tilesWord = (n) => `${n} tile${n === 1 ? '' : 's'}`;
/** worksOn(n): what the strip on a tile says of a session on n tiles — "works here and on 5 more tiles". */
export const worksOn = (n) => `works here and on ${more(n - 1, ' tile', ' tiles')}`;
/** listWords(tiles): a tooltip's list, one a line. */
export const listWords = (tiles, max = 20) => (tiles.length > max ? [...tiles.slice(0, max), `and ${tiles.length - max} more`] : tiles).join('\n');

/** shortNames(tiles) → Map(tile → the end of its path that no other of them ends in): "shop", or "crm/shop" beside "team/shop". */
export function shortNames(tiles) {
  const out = new Map();
  const end = (t, n) => t.split('/').slice(-n).join('/');
  for (const t of tiles || []) {
    const depth = t.split('/').length;
    let n = 1;
    while (n < depth && tiles.some((o) => o !== t && end(o, n) === end(t, n))) n++;
    out.set(t, end(t, n));
  }
  return out;
}

// ---- the list of tiles ----

/**
 * whyShort(why): why a tile can't be had, in a few words (xbind's sentence is the row's title).
 * One it doesn't know stays as it is.
 */
const WHY = [
  [/terminal access|terminal level|doesn't have (?:edit|terminal)/i, 'no terminal access'],
  [/\bfull\b|at most \d+/i, `${MOST} at most`],
  [/disabled|switched off/i, 'switched off'],
  [/offloaded|archived/i, 'archived'],
];
export function whyShort(why) {
  const s = str(why).trim();
  for (const [re, say] of WHY) if (re.test(s)) return say;
  return s || 'not available';
}

/** refusedTile(view, tiles): which of a session's tiles it can't have, and why, by the list — for a client that is told only that it was refused. '' none. */
export function refusedTile(view, tiles) {
  const no = (view?.tiles || []).find((r) => r && r.can === false && tiles.includes(r.tile));
  return no ? `${no.tile}: ${str(no.why) || 'not available'}` : '';
}

/** relation(row): what the tile is to the first one — "calls it", "called by it", "both ways", '' neither. */
export const relation = (row) => (row?.calls && row?.calledBy ? 'both ways' : row?.calls ? 'calls it' : row?.calledBy ? 'called by it' : '');

/** othersWord(row): who else edits it, as short as a row takes it — "bob", "bob +2", ''. */
export function othersWord(row) {
  const o = Array.isArray(row?.others) ? row.others : [];
  return o.length > 1 ? `${o[0]} +${o.length - 1}` : o[0] || '';
}

/**
 * pickerRows(view, first, ticked) → the rows of the list, the first tile left out: what is
 * ticked when it opens leads, in the order xbind gave (neighbours first); then the rest. A ticked
 * tile xbind doesn't list has a row of its own, so it can be taken out.
 */
export function pickerRows(view, first, ticked = []) {
  const on = new Set(ticked), seen = new Set([first]), top = [], rest = [];
  for (const r of view?.tiles || []) {
    if (!r || typeof r.tile !== 'string' || seen.has(r.tile)) continue;
    seen.add(r.tile);
    (on.has(r.tile) ? top : rest).push({ ...r, name: str(r.name) || baseOf(r.tile), can: r.can !== false });
  }
  for (const t of clean(ticked)) if (!seen.has(t)) top.push({ tile: t, name: baseOf(t), can: false, why: 'not listed any more' });
  return [...top, ...rest];
}

/** matches(row, q): every word of q is in its name, its path, or who else edits it. */
export function matches(row, q) {
  const hay = `${row.name} ${row.tile} ${relation(row)} ${(row.others || []).join(' ')}`.toLowerCase();
  return str(q).toLowerCase().split(/\s+/).filter(Boolean).every((w) => hay.includes(w));
}

/** presses(view, first) → [{key, label, tiles}]: what one press ticks, those that tick something. */
export function presses(view, first) {
  const can = new Set((view?.tiles || []).filter((r) => r && r.can !== false).map((r) => r.tile));
  const of = (fn) => (view?.tiles || []).filter((r) => r && r.tile !== first && r.can !== false && fn(r)).map((r) => r.tile);
  const out = [
    { key: 'last', label: 'Last time', tiles: clean(view?.last).filter((t) => t !== first && can.has(t)) },
    { key: 'calls', label: 'Calls it', tiles: of((r) => r.calls) },
    { key: 'calledBy', label: 'It calls', tiles: of((r) => r.calledBy) },
    { key: 'near', label: 'Same folder', tiles: of((r) => r.near) },
  ];
  return out.filter((p) => p.tiles.length);
}

/** allOn(ticked, tiles): each of them is ticked. */
export const allOn = (ticked, tiles) => tiles.length > 0 && tiles.every((t) => ticked.includes(t));

/**
 * tick(ticked, tiles, on) → {ticked, full}: with those tiles in or out. With the first tile there
 * are MOST at most: what doesn't fit stays out, and full says so.
 */
export function tick(ticked, tiles, on) {
  if (!on) return { ticked: ticked.filter((t) => !tiles.includes(t)), full: false };
  const add = tiles.filter((t) => !ticked.includes(t)), room = Math.max(0, MOST - 1 - ticked.length);
  return { ticked: [...ticked, ...add.slice(0, room)], full: add.length > room };
}

/** sameSet(a, b): the same tiles, in whatever order. */
export const sameSet = (a, b) => a.length === b.length && a.every((t) => b.includes(t));

/**
 * step(rows, at, key) → the row an arrow key (Page, Home, End) goes to from row `at` (-1: none
 * yet), or -1 when the key does nothing here. Home and End are the search field's own.
 */
export function step(n, at, key, page = 8) {
  if (!n) return -1;
  const to = { ArrowDown: at + 1, ArrowUp: at < 0 ? n - 1 : at - 1, PageDown: at + page, PageUp: at - page }[key];
  return to === undefined ? -1 : Math.max(0, Math.min(n - 1, to));
}

/**
 * fitChips(widths, room, gap, moreW) → how many of the chips stand on one line `room` wide: all,
 * or as many as leave room for the one that says how many more there are (moreW wide).
 */
export function fitChips(widths, room, gap = 4, moreW = 40) {
  let w = 0, n = 0, all = 0;
  for (const [i, x] of widths.entries()) all += x + (i ? gap : 0);
  if (all <= room) return widths.length;
  for (const x of widths) {
    if (w + x + gap + moreW > room) break;
    w += x + gap; n++;
  }
  return n;
}

// ---- which tile a call is about ----

// a tile's name in a path, whatever stands before the workspace's root: "/ws/apps/shop/main.go", "apps/shop/main.go"
const inPath = (path, tile) => path === tile || path.startsWith(`${tile}/`) || path.endsWith(`/${tile}`) || path.includes(`/${tile}/`);
// a relative path, from the directory a session starts in (its first tile): "../shop/main.go" → "apps/shop/main.go"
function fromFirst(tile, path) {
  const out = tile.split('/');
  for (const s of path.split('/')) if (s === '..') out.pop(); else if (s && s !== '.') out.push(s);
  return out.join('/');
}
// the tile a path lies in (the longest: a tile may lie in another's folder), '' for none
const tileOf = (tiles, path) => tiles.filter((t) => inPath(path, t)).sort((a, b) => b.length - a.length)[0] || '';
const rooted = (path) => /^[/~]/.test(path);

/**
 * tileOfPaths(tiles, paths) → the one tile those paths lie in, '' where they lie in more than
 * one or in none. A relative path starts in the first tile, unless it names a tile itself.
 */
export function tileOfPaths(tiles, paths) {
  const at = new Set();
  for (const p of paths) {
    if (!p) continue;
    const t = tileOf(tiles, p) || (rooted(p) ? '' : tileOf(tiles, fromFirst(tiles[0], p)));
    if (t) at.add(t);
  }
  return at.size === 1 ? [...at][0] : '';
}

/** tilesInText(tiles, text): the tiles a command names by a path, in the session's order. */
export function tilesInText(tiles, text) {
  const words = str(text).split(/[\s'"`;|&()=<>:,]+/).filter((w) => w.includes('/')).map((w) => w.replace(/\/+$/, ''));
  const at = new Set(words.map((w) => tileOf(tiles, w) || (/^\.\.(\/|$)/.test(w) ? tileOf(tiles, fromFirst(tiles[0], w)) : '')));
  return tiles.filter((t) => at.has(t));
}

/**
 * commandTiles(tiles, text) → the tiles a command that is asked for is about: those it names by a
 * path, with the one it runs in — the first, or where it goes first (`cd ../shop && …`). [] when it
 * names none: it may then write in any of them.
 */
export function commandTiles(tiles, text) {
  const named = tilesInText(tiles, text), cd = /^\s*cd\s+(\S+)\s*(?:&&|;|\n)/.exec(str(text));
  const dir = cd ? tileOfPaths(tiles, [cd[1].replace(/^['"]|['"]$/g, '')]) : tiles[0];
  return named.length ? tiles.filter((t) => t === dir || named.includes(t)) : [];
}
