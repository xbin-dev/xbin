// inbox-model.js (/vendor/inbox-model.js) — the notification inbox's state
// in a page (D347, docs/protocol/notifications.md): the person's live rows
// as xbind last said them, reconciled from the list, the sweep
// (?since=<seq>) and the `notifications` event; their counts, filters and
// grouping; where a row's link leads, and what a row whose tile is switched
// off or deleted says (D351); which rows raise a popup. Pure — no DOM, one
// import as pure (tile-delete-words.js: its dates) — so
// hack/inbox-model.test.mjs runs it under node (`make js-test`); the wire is
// inbox-client.js, the views bx-inbox.js and inbox-popups.js.
//
// Reconciliation. Every row carries `seq`, the person's change counter at
// its last change, and every answer and event the person's counter now. A
// row is taken only when its seq is at least the one held (answers that
// cross on the wire can't put a row back into an older state); the counts
// are taken from the answer or event with the highest seq. A sweep's
// `reset` (its cursor was older than rows deleted since) lists every live
// row: a held row it doesn't list, and that nothing newer has changed, is
// gone.

import { dateWords } from './tile-delete-words.js'; // (pure, as this module is: node runs both)

export const LIVE = new Set(['unread', 'read']);
export const HISTORY = new Set(['dismissed', 'resolved', 'expired']);
export const LEVELS = ['quiet', 'normal', 'important'];
export const FILTERS = ['all', 'unread', 'needs', 'important'];
const ZERO = Object.freeze({ unread: 0, needs: 0, important: 0, badge: 0 });

const num = (v) => (Number.isFinite(Number(v)) ? Number(v) : 0);
const isLive = (r) => !!r && LIVE.has(r.state);

/** cleanActions(v): a tile's buttons (D423), whole and well-formed or none: {id, label, icon, destructive, input: {placeholder, button} | null, open}. */
function cleanActions(v) {
  if (!Array.isArray(v) || v.length > 4) return [];
  const s = (x, n) => (typeof x === 'string' ? x.slice(0, n) : '');
  const out = v.map((a) => (a && typeof a === 'object' && typeof a.id === 'string' && a.id && typeof a.label === 'string' && a.label.trim()
    ? { id: s(a.id, 32), label: s(a.label, 40), icon: s(a.icon, 32), destructive: a.destructive === true, open: s(a.open, 2048),
      input: a.input && typeof a.input === 'object' ? { placeholder: s(a.input.placeholder, 60), button: s(a.input.button, 40) } : null }
    : null));
  return out.every(Boolean) && new Set(out.map((a) => a.id)).size === out.length ? out : [];
}

/** cleanActed(v): what became of the button pressed: {action, state: running | done | failed, via, at, why} or null. */
function cleanActed(v) {
  if (!v || typeof v !== 'object' || typeof v.action !== 'string' || !['running', 'done', 'failed'].includes(v.state)) return null;
  return { action: v.action, state: v.state, via: typeof v.via === 'string' ? v.via : '', at: num(v.at), why: typeof v.why === 'string' ? v.why.slice(0, 400) : '' };
}

/**
 * actOf(row, here) — what a row's buttons say: {busy, why, did}. busy: the id
 * of the button being carried out (here: this page's own press, before
 * xbind's word on it); why: the last press's failure or refusal, until
 * another; did: the label of the one that was done. here: {busy?, why?,
 * count?} — what this page knows of a send (its count) of the row.
 */
export function actOf(row, here = null) {
  const a = row?.acted, h = here && here.count === row?.count ? here : null;
  const label = (id) => row.actions?.find((x) => x.id === id)?.label || '';
  return {
    busy: h?.busy || (a?.state === 'running' ? a.action : ''),
    why: h?.busy || a?.state === 'running' ? '' : h?.why || (a?.state === 'failed' ? a.why || 'It failed.' : ''),
    did: a?.state === 'done' ? label(a.action) : '',
  };
}

/** cleanRow(r): a row as the views use it — strings where strings belong, a level from the three. */
export function cleanRow(r) {
  if (!r || typeof r !== 'object' || typeof r.id !== 'string' || !r.id) return null;
  const s = (v, n = 2048) => (typeof v === 'string' ? v.slice(0, n) : '');
  const g = r.group && typeof r.group === 'object' && typeof r.group.key === 'string' && r.group.key ? { key: s(r.group.key, 256), title: s(r.group.title, 200) } : null;
  return {
    ...r,
    sender: s(r.sender, 16), source: s(r.source, 512) || s(r.sender, 16), tile: s(r.tile, 512).replace(/^\/+|\/+$/g, ''),
    group: g, ref: s(r.ref, 128), kind: s(r.kind, 64), title: s(r.title, 200), body: s(r.body, 1000), link: s(r.link, 2048),
    level: LEVELS.includes(r.level) ? r.level : 'normal', needs: !!r.needs, state: s(r.state, 16) || 'unread',
    at: num(r.at), created: num(r.created), updated: num(r.updated) || num(r.created), count: Math.max(1, num(r.count) || 1), seq: num(r.seq),
    actions: cleanActions(r.actions), acted: cleanActed(r.acted),
  };
}

/** countsOf(rows): the counts xbind keeps, from live rows — unread (not quiet), needs (waiting, read or not), important (unread), badge (counted or waiting, once each). */
export function countsOf(rows) {
  const c = { unread: 0, needs: 0, important: 0, badge: 0 };
  for (const r of rows) {
    if (!isLive(r)) continue;
    const counted = r.state === 'unread' && r.level !== 'quiet';
    if (counted) c.unread++;
    if (r.needs) c.needs++;
    if (r.state === 'unread' && r.level === 'important') c.important++;
    if (counted || r.needs) c.badge++;
  }
  return c;
}

/** needsYou(rows): a live row that waits for the person is unread — the chip's one needs-you mark. */
export const needsYou = (rows) => [...rows].some((r) => isLive(r) && r.needs && r.state === 'unread');

/**
 * Inbox: the live rows (and history, once a view asked for it) held in a
 * page. Every apply* returns {fresh: [rows that arrived unread — new, or a
 * new send collapsed into one], changed: bool}.
 */
export class Inbox {
  constructor() {
    this.rows = new Map();    // id → live row
    this.history = new Map(); // id → history row (once loaded)
    this.historyLoaded = false;
    this.historyCursor = '';
    this.gone = new Map();    // id → seq: rows that left the live set (history not held), so a stale answer can't bring them back
    this.pending = new Map(); // id → the row before the person's own change (local), until xbind's word on it
    this.seq = 0;             // the highest seq any answer or event carried
    this.counts = { ...ZERO };
    this.countsSeq = -1;
    this.loaded = false;
  }

  _counts(c, seq) {
    if (c && typeof c === 'object' && num(seq) >= this.countsSeq) {
      this.counts = { unread: num(c.unread), needs: num(c.needs), important: num(c.important), badge: num(c.badge) };
      this.countsSeq = num(seq);
    }
  }

  _seenSeq(id) {
    const r = this.rows.get(id) || this.history.get(id);
    const g = this.gone.has(id) ? this.gone.get(id) : -1;
    return r ? Math.max(r.seq, g) : g;
  }

  /**
   * put(row): take one row as xbind says it is now — only when its seq is
   * higher than the one held (the same seq is the same change; a lower one
   * an answer that crossed a newer one on the wire). → {fresh, changed, row}:
   * fresh when it is unread and new here, or a new send collapsed into it.
   */
  put(raw) {
    const row = cleanRow(raw);
    if (!row) return { fresh: false, changed: false };
    if (row.seq <= this._seenSeq(row.id)) return { fresh: false, changed: false };
    const prev = this.rows.get(row.id) || this.history.get(row.id) || null;
    let fresh = false;
    this.pending.delete(row.id);
    if (isLive(row)) {
      fresh = row.state === 'unread' && (!prev || row.count !== prev.count || row.created !== prev.created);
      this.rows.set(row.id, row);
      this.history.delete(row.id);
      this.gone.delete(row.id);
    } else {
      this.rows.delete(row.id);
      if (this.historyLoaded) this.history.set(row.id, row);
      this.gone.set(row.id, row.seq);
    }
    if (row.seq > this.seq) this.seq = row.seq;
    return { fresh: fresh && this.loaded, changed: true, row };
  }

  _many(items) {
    const fresh = [];
    let changed = false;
    for (const it of Array.isArray(items) ? items : []) {
      const r = this.put(it);
      if (r.changed) changed = true;
      if (r.fresh) fresh.push(r.row);
    }
    return { fresh, changed };
  }

  /**
   * applyList(answer, {first}): GET /notifications?view=inbox — the live
   * rows at answer.seq. The first page of a full read replaces what is held
   * (rows changed after answer.seq by a newer answer stay); later pages add.
   */
  applyList(a, { first = true } = {}) {
    if (!a || typeof a !== 'object') return { fresh: [], changed: false };
    const seq = num(a.seq);
    let changed = false;
    if (first && !a.cursor) { // (a list that takes more than one page leaves held rows alone: the sweep corrects them)
      const ids = new Set((a.items || []).map((r) => r && r.id));
      for (const [id, r] of this.rows) {
        if (!ids.has(id) && r.seq <= seq) { this.rows.delete(id); this.gone.set(id, seq); changed = true; }
      }
    }
    const out = this._many(a.items);
    if (seq > this.seq) this.seq = seq;
    this._counts(a.counts, seq);
    const wasLoaded = this.loaded;
    if (!a.cursor) this.loaded = true;
    return { fresh: wasLoaded ? out.fresh : [], changed: changed || out.changed || !wasLoaded };
  }

  /** applySweep(answer): GET /notifications?since= — the rows changed after the cursor, each as it is now; reset: every live row. */
  applySweep(a) {
    if (!a || typeof a !== 'object') return { fresh: [], changed: false };
    const seq = num(a.seq);
    let changed = false;
    if (a.reset) {
      const ids = new Set((a.items || []).map((r) => r && r.id));
      for (const [id, r] of this.rows) {
        if (!ids.has(id) && r.seq <= seq) { this.rows.delete(id); this.gone.set(id, seq); changed = true; }
      }
    }
    const out = this._many(a.items);
    if (seq > this.seq) this.seq = seq;
    this._counts(a.counts, seq);
    return { fresh: out.fresh, changed: changed || out.changed };
  }

  /** applyEvent(data): the notifications event — its counts; → true when rows changed that this page hasn't read (sweep from this.seq). */
  applyEvent(d) {
    if (!d || typeof d !== 'object') return false;
    this._counts(d.counts, d.seq);
    return num(d.seq) > this.seq;
  }

  /** applyCounts(answer): a change's or a count's answer {counts, seq}. */
  applyCounts(a) { if (a) this._counts(a.counts, a.seq); }

  /** applyHistory(answer, {first}): GET /notifications?view=history — a page of history rows, newest first. */
  applyHistory(a, { first = true } = {}) {
    if (first) { this.history.clear(); }
    this.historyLoaded = true;
    for (const it of (a && a.items) || []) {
      const row = cleanRow(it);
      if (!row || !HISTORY.has(row.state)) continue;
      const live = this.rows.get(row.id);
      if (live && live.seq >= row.seq) continue; // brought back since this page was read
      this.history.set(row.id, row);
    }
    this.historyCursor = (a && a.cursor) || '';
    if (a) this._counts(a.counts, a.seq);
  }

  /**
   * local(ids, op): the person's own change, drawn before xbind answers —
   * read: unread rows read; dismiss: live rows to history; restore:
   * history rows back, read. The row keeps its seq and is marked `local`:
   * xbind's next word on it (its seq at least as high) replaces it.
   */
  local(ids, op) {
    const n = [];
    for (const id of ids) {
      const r = this.rows.get(id) || this.history.get(id);
      if (!r) continue;
      const keep = () => { if (!this.pending.has(id)) this.pending.set(id, { row: r, gone: this.gone.get(id) }); n.push(id); };
      if (op === 'read' && r.state === 'unread') { keep(); this.rows.set(id, { ...r, state: 'read', local: true }); }
      else if (op === 'dismiss' && isLive(r)) {
        keep();
        this.rows.delete(id);
        this.gone.set(id, r.seq); // an answer still carrying it live (the same seq) doesn't bring it back
        if (this.historyLoaded) this.history.set(id, { ...r, state: 'dismissed', local: true });
      } else if (op === 'restore' && HISTORY.has(r.state)) {
        keep();
        this.history.delete(id);
        this.rows.set(id, { ...r, state: 'read', local: true, expires: 0 });
      }
    }
    return n;
  }

  /** revert(ids): xbind refused the person's change: those rows as they were before it. */
  revert(ids) {
    for (const id of ids) {
      const p = this.pending.get(id);
      if (!p) continue;
      this.pending.delete(id);
      const cur = this.rows.get(id) || this.history.get(id);
      if (cur && !cur.local) continue; // xbind has said more since
      this.rows.delete(id); this.history.delete(id);
      if (p.gone === undefined) this.gone.delete(id); else this.gone.set(id, p.gone);
      if (isLive(p.row)) this.rows.set(id, p.row); else if (this.historyLoaded) this.history.set(id, p.row);
    }
  }

  /** live(): the live rows, newest first. */
  live() { return [...this.rows.values()].sort(newest); }
  /** past(): the history rows held, newest first. */
  past() { return [...this.history.values()].sort(newest); }
}

const newest = (a, b) => b.updated - a.updated || (b.seq - a.seq) || (a.id < b.id ? 1 : -1);

/** select(rows, selector): the rows a selector names — {ids} | {source?, tile?, group?, link?} (all must match; link: the page's own) | {all}. */
export function select(rows, sel) {
  if (!sel) return [];
  if (Array.isArray(sel.ids)) { const s = new Set(sel.ids); return rows.filter((r) => s.has(r.id)); }
  if (sel.all) return rows;
  if (!sel.source && !sel.tile && !sel.group && !sel.link) return [];
  return rows.filter((r) => (!sel.source || r.source === sel.source) && (!sel.tile || r.tile === sel.tile) && (!sel.group || (r.group && r.group.key === sel.group))
    && (!sel.link || r.link === sel.link));
}

/** filterRows(rows, {filter, source}): the panel's filters — all | unread | needs | important, and one source. */
export function filterRows(rows, { filter = 'all', source = '' } = {}) {
  return rows.filter((r) => {
    if (source && r.source !== source) return false;
    if (filter === 'unread') return r.state === 'unread';
    if (filter === 'needs') return r.needs;
    if (filter === 'important') return r.level === 'important';
    return true;
  });
}

/** sourceTitle(source, titleOf): a source as people know it — a tile's title (else its last part), xbind, their workspace agent. */
export function sourceTitle(source, titleOf) {
  if (source === 'xbin') return 'xbin';
  if (source === 'wsagent') return 'Your workspace agent';
  const t = typeof titleOf === 'function' ? titleOf(source) : '';
  return t || String(source || '').split('/').filter(Boolean).pop() || 'Workspace';
}

// a row's rank: important and unread first, then unread, then read
const rank = (r) => (r.state === 'unread' ? (r.level === 'important' ? 2 : 1) : 0);
const byRank = (a, b) => rank(b) - rank(a) || newest(a, b);
const top = (rows) => rows.reduce((m, r) => Math.max(m, rank(r)), 0);
const last = (rows) => rows.reduce((m, r) => Math.max(m, r.updated), 0);
const byTop = (a, b) => top(b.rows) - top(a.rows) || last(b.rows) - last(a.rows);

/**
 * groupRows(rows, {titleOf}) → {needs, sources}: the panel's list. Rows
 * that wait for the person first (needs: unread first, then newest);
 * the rest by source — {source, title, tile, sender, rows, unread,
 * groups: [{key, title, rows, unread}]} — each source, each group in it
 * and each row in a group ordered important-and-unread first, then
 * unread, then newest. A row with no group is in the group with key ''.
 */
export function groupRows(rows, { titleOf } = {}) {
  const needs = rows.filter((r) => r.needs).sort(byRank);
  const bySource = new Map();
  for (const r of rows) {
    if (r.needs) continue;
    let s = bySource.get(r.source);
    if (!s) bySource.set(r.source, (s = { source: r.source, sender: r.sender, tile: r.sender === 'tile' ? r.tile : '', rows: [], groups: new Map() }));
    s.rows.push(r);
    const key = r.group ? r.group.key : '';
    let g = s.groups.get(key);
    if (!g) s.groups.set(key, (g = { key, title: '', rows: [] }));
    g.rows.push(r);
  }
  const sources = [...bySource.values()].map((s) => {
    const groups = [...s.groups.values()].map((g) => {
      g.rows.sort(byRank);
      const named = g.rows.find((r) => r.group && r.group.title);
      return { ...g, title: g.key ? (named ? named.group.title : g.key) : '', unread: g.rows.filter((r) => r.state === 'unread').length };
    }).sort(byTop);
    s.rows.sort(byRank);
    return { source: s.source, sender: s.sender, tile: s.tile, title: sourceTitle(s.source, titleOf), rows: s.rows, groups,
      unread: s.rows.filter((r) => r.state === 'unread' && r.level !== 'quiet').length };
  }).sort(byTop);
  return { needs, sources };
}

/** sourcesOf(rows, titleOf): the sources the rows come from, for the source filter — [{source, title, n, unread}], by title. */
export function sourcesOf(rows, titleOf) {
  const m = new Map();
  for (const r of rows) {
    const s = m.get(r.source) || { source: r.source, title: sourceTitle(r.source, titleOf), n: 0, unread: 0 };
    s.n++;
    if (r.state === 'unread') s.unread++;
    m.set(r.source, s);
  }
  return [...m.values()].sort((a, b) => a.title.localeCompare(b.title));
}

// ---- where a row leads (the protocol page's "Opening a row") ----

const CTL = /[\u0000-\u001f\u007f]/g; // eslint-disable-line no-control-regex
const enc = (v) => encodeURIComponent(v).replace(/%2F/gi, '/').replace(/%3A/gi, ':').replace(/%40/g, '@').replace(/%2C/gi, ',');
const goodTile = (p) => !!p && p.length <= 512 && !CTL.test(p) && p.split('/').every((s) => s && s !== '.' && s !== '..');
const goodId = (v) => /^[A-Za-z0-9_-]{1,64}$/.test(v);

/**
 * targetOf(row) → where opening it goes, for the shell and as a link:
 *   {kind: 'tile', tile, at}          c/<tile>/…: the tile, its page at the link's fragment
 *   {kind: 'session', tile, session}  agent/<session>: the session on its tile (the row's)
 *   {kind: 'wsagent', review?, view?, conversation?}
 *                                     xbin/agent#r= | #cs= | #needs | #c=: the workspace agent's dock, on the
 *                                     request, the change set, Needs you, or that conversation (D347)
 *   {kind: 'jobs', tile, job}         agent-jobs/<job>: the tile's Scheduled tab, that job open (the shell's
 *                                     ?tile=&job= link)
 *   {kind: 'page', page}              xbin/<page>: one of xbind's own pages (the partitions page at the row's
 *                                     tile's card)
 *   {kind: 'none'}                    nothing to open
 * each with `href`: the same place as a URL a plain page follows.
 */
export function targetOf(row) {
  const link = String((row && row.link) || '').replace(CTL, '');
  const tile = String((row && row.tile) || '').replace(/^\/+|\/+$/g, '');
  const [path, ...fr] = link.split('#');
  const frag = fr.join('#').slice(0, 2048);
  if (link.startsWith('c/')) {
    const rest = link.slice(2);
    let t = '';
    if (tile && (rest === tile || [`${tile}/`, `${tile}#`, `${tile}?`].some((p) => rest.startsWith(p)))) t = tile;
    else t = rest.split(/[?#]/)[0].replace(/\/+$/, '');
    if (!goodTile(t)) return { kind: 'none', href: '' };
    return { kind: 'tile', tile: t, at: frag, href: `/?tile=${enc(t)}${frag ? `&at=${enc(frag)}` : ''}` };
  }
  let m = /^agent\/([A-Za-z0-9_-]{1,64})$/.exec(path);
  if (m) {
    if (!goodTile(tile)) return { kind: 'none', href: '' };
    return { kind: 'session', tile, session: m[1], href: `/?tile=${enc(tile)}&session=${m[1]}` };
  }
  m = /^agent-jobs\/([a-f0-9]{8,32})$/.exec(path); // (a job's id as xbind mints it, and the shell's link takes it: route.js jobId)
  if (m) {
    if (!goodTile(tile)) return { kind: 'none', href: '' };
    return { kind: 'jobs', tile, job: m[1], href: `/?tile=${enc(tile)}&job=${m[1]}` };
  }
  if (path === 'xbin/agent') {
    const kv = /^(r|cs|c)=([A-Za-z0-9_-]{1,64})$/.exec(frag);
    if (kv && kv[1] === 'r') return { kind: 'wsagent', review: ['request', kv[2]], href: `/xbin/agent?request=${kv[2]}` };
    if (kv && kv[1] === 'cs') return { kind: 'wsagent', review: ['changeset', kv[2]], href: `/xbin/agent?changes=${kv[2]}` };
    if (kv && kv[1] === 'c' && /^[0-9]{1,15}$/.test(kv[2])) return { kind: 'wsagent', conversation: kv[2], href: `/xbin/agent#c=${kv[2]}` };
    if (frag === 'needs') return { kind: 'wsagent', view: 'needs', href: '/xbin/agent?view=needs' };
    return { kind: 'wsagent', href: '/xbin/agent' };
  }
  m = /^xbin\/([a-z][a-z0-9-]{0,40})$/.exec(path);
  // (the partitions page at the card of the tile a notice is about: its #tile=, partitions-page.js)
  if (m && m[1] === 'partitions' && !frag && goodTile(tile)) return { kind: 'page', page: m[1], href: `/xbin/partitions#tile=${enc(tile)}` };
  if (m) return { kind: 'page', page: m[1], href: `/xbin/${m[1]}${frag ? `#${enc(frag)}` : ''}` };
  return { kind: 'none', href: '' };
}

// ---- a row whose tile the person can't reach now (D351) ----
//
// A row stays the person's whatever happens to its tile (rows are xbind's):
// a deleted tile's history stays readable. What changes is where it leads.
// The host knows the tiles: tileState(path) → null (listed, or not known
// yet) | {state: 'disabled' | 'hidden'} (switched off) | {state: 'gone',
// at?, wipesAt?, wiping?} (no longer a component — deleted, or not readable
// by this person; from its deleted record where the host holds one: goneOf).

const OFF = ['disabled', 'hidden', 'gone'];

/** tileReach(tile, tileState) → null, or {tile, state, at, wipesAt}: the tile when tileState says it is switched off or gone. */
export function tileReach(tile, tileState) {
  if (!tile || typeof tileState !== 'function') return null;
  let s = null;
  try { s = tileState(tile); } catch { s = null; }
  if (!s || !OFF.includes(s.state)) return null;
  return { tile, state: s.state, at: typeof s.at === 'string' ? s.at : '', wipesAt: typeof s.wipesAt === 'string' ? s.wipesAt : '', wiping: !!s.wiping };
}

/** goneOf(record) → a tileState answer for a tile that is no longer a component: its GET /tiles/deleted record's dates (null: none known). */
export function goneOf(rec) {
  if (!rec) return { state: 'gone' };
  return { state: 'gone', at: rec.committed || rec.at || '', wipesAt: (rec.wipe && rec.wipe.at) || rec.wipesAt || '', wiping: !!(rec.wipe && rec.wipe.state === 'wiping') };
}

/**
 * reachOf(row, tileState) → null, or {tile, state, at, wipesAt, opens}: the
 * tile a row is about — its link's (a tile, a session, a job) or, for a
 * link to one of xbind's pages, the row's own `tile` — when it is switched
 * off or gone. opens: opening the row would land on that tile (not on
 * xbind's page, which says what it says about it).
 */
export function reachOf(row, tileState) {
  const t = targetOf(row);
  const tile = t.kind === 'tile' || t.kind === 'session' || t.kind === 'jobs' ? t.tile
    : t.kind === 'page' ? String((row && row.tile) || '').replace(/^\/+|\/+$/g, '') : '';
  const r = tileReach(tile, tileState);
  return r ? { ...r, opens: t.kind !== 'page' } : null;
}

/**
 * reachWords(reach) → {mark, line}: the small mark beside the row's source
 * — "deleted" (its record known), "no longer here", "switched off" — and
 * the line a page says instead of opening it (the dates as every surface
 * of a delete says them: tile-delete-words.js dateWords).
 */
export function reachWords(r) {
  if (!r) return { mark: '', line: '' };
  if (r.state === 'gone') {
    const on = dateWords(r.at), until = r.wiping ? '' : dateWords(r.wipesAt);
    if (on) return { mark: 'deleted', line: `${r.tile} was deleted on ${on}${until ? `; it can be restored until ${until}` : ''}.` };
    return { mark: 'no longer here', line: `${r.tile} is no longer in this workspace, or isn't shared with you.` };
  }
  return { mark: 'switched off', line: `${r.tile} is switched off (${r.state}): an admin enables it again in the admin console. Its terminals and agent sessions keep working.` };
}

/** placeOf(row): the read selector of the place a row is about, for "already there" — {source, tile?, group?}. */
export function placeOf(row) {
  const t = targetOf(row);
  if (t.kind === 'session') return { source: row.source, group: `agent/${t.session}` };
  if (t.kind === 'wsagent') return { source: 'wsagent' };
  if (t.kind === 'tile') return { source: row.source, tile: t.tile };
  return null;
}

// ---- time, in few characters ----

const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

/** ago(at, now): unix seconds as a short age — now, 5m, 3h, 2d, then the date (Dec 3; with the year when it isn't this one). */
export function ago(at, now = Date.now() / 1000) {
  const s = Math.max(0, num(now) - num(at));
  if (!num(at)) return '';
  if (s < 45) return 'now';
  if (s < 3600) return `${Math.max(1, Math.round(s / 60))}m`;
  if (s < 86400) return `${Math.floor(s / 3600)}h`;
  if (s < 7 * 86400) return `${Math.floor(s / 86400)}d`;
  const d = new Date(num(at) * 1000), y = new Date(num(now) * 1000).getFullYear();
  return `${MONTHS[d.getMonth()]} ${d.getDate()}${d.getFullYear() !== y ? ` ${d.getFullYear()}` : ''}`;
}

/** when(at): the full date and time, for a title. */
export const when = (at) => (num(at) ? new Date(num(at) * 1000).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' }) : '');

// ---- popups ----

/**
 * Popups: what the page raises as rows arrive (the protocol page's levels).
 *   normal     a short popup (ttl), not when the person is already at its source
 *   important  one that stays until the row is opened, read or dismissed
 *              anywhere, or closed here
 *   quiet      nothing
 * A popup is keyed by its row and that row's latest send (`updated`): one
 * closed here stays closed (closed: a Set the host keeps per browser), and
 * a new send into the same row raises it again. sync(inbox) drops every
 * popup whose row is no longer unread. shown() → {items: the first `max`,
 * more: how many more wait in the inbox}.
 */
export class Popups {
  constructor({ max = 3, ttl = 6500, closed = new Set() } = {}) {
    this.max = max;
    this.ttl = ttl;
    this.closed = closed;
    this.list = []; // {key, id, row, sticky, until}
  }

  static keyOf(row) { return `${row.id}:${row.updated}`; }

  /** arrive(row, {atSource, shownHere, now}): a row that arrived unread; → true when it raised one. */
  arrive(row, { atSource = false, shownHere = false, now = Date.now() } = {}) {
    if (!row || row.state !== 'unread' || row.level === 'quiet' || shownHere) return false;
    const sticky = row.level === 'important';
    if (!sticky && atSource) return false;
    const key = Popups.keyOf(row);
    if (this.closed.has(key)) return false;
    this.list = this.list.filter((p) => p.id !== row.id);
    this.list.push({ key, id: row.id, row, sticky, until: sticky ? 0 : now + this.ttl });
    return true;
  }

  /** pin(rows): the important unread rows a page starts with, as sticky popups (none closed here). */
  pin(rows) {
    for (const r of rows) {
      if (r.state !== 'unread' || r.level !== 'important' || this.closed.has(Popups.keyOf(r)) || this.list.some((p) => p.id === r.id)) continue;
      this.list.push({ key: Popups.keyOf(r), id: r.id, row: r, sticky: true, until: 0 });
    }
    this.list.sort((a, b) => a.row.updated - b.row.updated);
  }

  /** sync(inbox, now): popups whose row is no longer unread (read, dismissed, gone) go; a short one goes when its time is up. */
  sync(inbox, now = Date.now()) {
    const before = this.list.length;
    this.list = this.list.filter((p) => {
      const r = inbox.rows.get(p.id);
      if (!r || r.state !== 'unread') return false;
      if (!p.sticky && p.until <= now) return false;
      p.row = r;
      return true;
    });
    return this.list.length !== before;
  }

  /** close(id): the person put it away here; it stays in the inbox. → its key (the host remembers it). */
  close(id) {
    const p = this.list.find((x) => x.id === id);
    this.list = this.list.filter((x) => x.id !== id);
    if (p) this.closed.add(p.key);
    return p ? p.key : '';
  }

  /** hold(id, on, now): the pointer or focus on a short popup holds it; leaving gives it its time again. */
  hold(id, on, now = Date.now()) {
    const p = this.list.find((x) => x.id === id);
    if (p && !p.sticky) p.until = on ? Infinity : now + this.ttl;
  }

  /** next(): when the next short popup's time is up (ms epoch), or 0. */
  next() { return this.list.reduce((m, p) => (!p.sticky && Number.isFinite(p.until) && (!m || p.until < m) ? p.until : m), 0); }

  /** shown(): the important ones first (newest first), then the short ones (newest first); the first `max`, and how many more. */
  shown() {
    const order = [...this.list].sort((a, b) => (b.sticky - a.sticky) || (b.row.updated - a.row.updated));
    return { items: order.slice(0, this.max), more: Math.max(0, order.length - this.max) };
  }
}
