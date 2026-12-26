// model/conv-list.js — the conversation list's state (D83): your conversations
// from GET /conversations, paged, kept current by the one live stream (run
// rows, your own pin/archive/read state, revocations) — never polled.
// (conv-list.js at the tile's root re-exports it.) In a person's partition a
// view reads both homes (model/homes.js): Mine and the archive merge their
// own conversations with the shared ones they take part in; Shared is the
// shared space's.
import { jbody } from '/vendor/bx-kit.js';
import { homeOf, listHomes, splitRows, twoHomes } from './homes.js';
import { runApi as api, homeApi } from './home-api.js';
import { byActivity, isUnread } from './conv-groups.js';
import { rowGlyph } from './rules.js';

const CHAT = new Set(['', 'chat', 'api']); // the origins that are conversations

// what the list's filters count (GET /conversations' first page: counts, over all of Mine) and how a row says it
const TALLY = { unread: (r) => !!r.unread, working: (r) => rowGlyph(r) === 'spin' };
const mineOf = (r) => !!(r.mine || r.owner === '' || r.access === 'system');

export class ConvList {
  /**
   * @param {object} on  {change(), epoch() → the unread floor (GET /me), counts: ask what each filter holds (the app's list)}
   */
  constructor(on) {
    this.on = on;
    this.pinned = [];
    this.items = [];
    this.next = '';
    this.loading = false;
    this.scope = 'mine';     // mine | shared (both ways: yours and others') | team (older: others' team ones)
    this.archived = false;
    this.filter = '';        // '' | unread | working: a part of Mine (GET /conversations ?filter=)
    this.counts = null;      // of all of Mine, as last read: {unread, working, shared, archived} (tally says them now)
    this.seen = {};          // …how many of the rows read since are counted in them
    this.loaded = false;     // a page was read (what is shown before is kept: keep())
    this.err = '';           // why the list could not be read ('' : it was)
    this.q = '';
    this.results = null;     // search hits, while searching
    this.seq = 0;            // the latest load; older answers are dropped
    this.cursors = {};       // home → its next page's cursor ('' = no more)
    this.lasts = {};         // home → the oldest row read from it
    this.held = [];          // rows read below the horizon (model/homes.js splitRows)
    this.failed = null;      // the shared space didn't answer (the view shows the rest)
    this.caught = 0;         // when catchUp last read the shared space
    this.reading = 0;        // reads of pages in flight (load, more, search)
    this.gone = new Set();   // ids deleted while one was: left out of what it places (fresh)
    const d = typeof document !== 'undefined' ? document : null;
    if (d && twoHomes()) { // a person's partition: catch up with the shared space when the page is looked at again
      const again = () => { if (!d.hidden) this.catchUp().catch(() => {}); };
      d.addEventListener('visibilitychange', again);
      globalThis.addEventListener?.('focus', again);
    }
  }

  params(extra = {}) {
    const p = new URLSearchParams({ scope: this.scope, ...extra });
    if (this.archived) p.set('archived', '1');
    if (this.filter) p.set('filter', this.filter);
    if (this.on.counts && !p.has('cursor')) p.set('counts', '1');
    return p.toString();
  }

  changed() { this.on.change?.(); }

  // A read's pages may predate a delete that reached the stream while they
  // came (a moved conversation: global's page read before its delete, the
  // own page after its show), so what a read places leaves out the ids
  // deleted meanwhile — a delete is final; they are forgotten once no read
  // is in flight. Other events aren't replayed: an older event's row over a
  // newer page would set the row back.
  begin() { this.reading++; }
  end() { if (--this.reading === 0) this.gone.clear(); }
  fresh(rows) { return this.gone.size ? rows.filter((r) => !this.gone.has(r.id)) : rows; }

  // page reads one page of a view from a home. With two homes the shared
  // space may fail alone: its rows are missing and failed says why.
  page(home, homes, qs) {
    return homeApi(home, `/conversations?${qs}`).catch((e) => {
      if (home === '' || homes.length === 1) throw e;
      this.failed = e;
      return {};
    });
  }

  // took keeps what pages from homes said (their cursors and oldest rows —
  // as read: a live event moving that row on doesn't move the horizon) and
  // returns their rows.
  took(homes, ps) {
    const rows = [];
    homes.forEach((h, i) => {
      const items = (ps[i].items || []).map((r) => this.fix(r));
      this.cursors[h] = ps[i].next || '';
      if (items.length) { const l = items[items.length - 1]; this.lasts[h] = { id: l.id, activityMs: l.activityMs }; }
      rows.push(...items);
      if (ps[i].counts) for (const [k, n] of Object.entries(ps[i].counts)) this.counts = { ...this.counts, [k]: ((this.counts || {})[k] || 0) + (Number(n) || 0) };
    });
    this.count(rows, 1);
    return rows;
  }

  // count: rows the counts already hold (as read) — tally() goes by how they and the rows that came differ now.
  count(rows, by) {
    for (const k of Object.keys(TALLY)) this.seen[k] = (this.seen[k] || 0) + by * rows.filter((r) => this.counted(r) && TALLY[k](r)).length;
  }
  // counted: is a row among what the counts are over (all of Mine)? A row of that view is, whoever's it is.
  counted(r) { return !r.archivedAt && (this.scope === 'mine' || mineOf(r)); }

  /** tally(): how many of yours are unread and at work now, how many are shared and archived — as the backend counted
   * them, and what has changed since in the rows held here. */
  tally() {
    const c = this.counts || {};
    const rows = [...this.pinned, ...this.items, ...this.held].filter((r) => this.counted(r));
    const out = { shared: c.shared || 0, archived: c.archived || 0 };
    for (const k of Object.keys(TALLY)) out[k] = Math.max(0, (c[k] || 0) - (this.seen[k] || 0) + rows.filter(TALLY[k]).length);
    return out;
  }

  // place shows rows with what is held, newest first, down to the horizon —
  // each conversation once (the newest of its rows).
  place(rows) {
    const byId = new Map();
    for (const r of [...this.items, ...this.held, ...rows]) {
      const had = byId.get(r.id);
      if (!had || (r.activityMs || 0) > (had.activityMs || 0)) byId.set(r.id, r);
    }
    const all = [...byId.values()];
    const lasts = Object.keys(this.cursors).filter((h) => this.cursors[h]).map((h) => this.lasts[h]).filter(Boolean);
    const { shown, held } = splitRows(all, lasts, byActivity);
    this.items = shown;
    this.held = held;
    this.next = Object.values(this.cursors).find(Boolean) || '';
  }

  async load() {
    const my = ++this.seq;
    this.loading = true;
    this.begin();
    try {
      const homes = listHomes(this.scope);
      this.failed = null;
      const ps = await Promise.all(homes.map((h) => this.page(h, homes, this.params())));
      if (my !== this.seq) return;
      this.cursors = {};
      this.lasts = {};
      this.items = [];
      this.held = [];
      this.counts = null;
      this.seen = {};
      this.loaded = true;
      this.err = '';
      this.count(ps.flatMap((p) => p.pinned || []).map((r) => this.fix(r)), 1);
      this.pinned = this.fresh(ps.flatMap((p) => p.pinned || [])).map((r) => this.fix(r));
      if (homes.length > 1) this.pinned.sort((a, b) => (b.pinnedAt || 0) - (a.pinnedAt || 0));
      this.place(this.fresh(this.took(homes, ps)));
    } catch (e) {
      if (my === this.seq) this.err = (e && e.message) || String(e);
      throw e;
    } finally {
      this.end();
      if (my === this.seq) this.loading = false;
      this.changed();
    }
  }

  // keep: rows kept from the last time (model/conv-kept.js), shown until the first page is read.
  keep(k) {
    if (this.loaded || !k || this.pinned.length || this.items.length) return false;
    this.pinned = (k.pinned || []).map((r) => this.fix(r));
    this.items = (k.items || []).map((r) => this.fix(r));
    this.counts = k.counts || null;
    this.seen = {};
    this.count([...this.pinned, ...this.items], 1);
    this.changed();
    return true;
  }

  // drop: what keep() put there goes, unless it has been read since.
  drop() {
    if (this.loaded) return false;
    this.pinned = []; this.items = []; this.counts = null; this.seen = {};
    this.changed();
    return true;
  }

  async more() {
    if (!this.next || this.loading) return;
    const my = this.seq;
    this.loading = true;
    this.begin();
    try {
      const homes = Object.keys(this.cursors).filter((h) => this.cursors[h]);
      const ps = await Promise.all(homes.map((h) => this.page(h, homes, this.params({ cursor: this.cursors[h] }))));
      if (my !== this.seq) return;
      this.place(this.fresh(this.took(homes, ps)));
    } finally {
      this.end();
      this.loading = false;
      this.changed();
    }
  }

  // search: q's words, and what narrows it (by: {from: a person, has: 'files', kind: agents | automations | projects}).
  async search(q, by = null) {
    this.q = (q || '').trim();
    const my = ++this.seq;
    const extra = by ? Object.entries(by).filter(([, v]) => v).map(([k, v]) => `&${k}=${encodeURIComponent(v)}`).join('') : '';
    if (!this.q && !extra) { this.results = null; this.searching = false; this.changed(); return; }
    const homes = listHomes('mine');
    this.searching = true;
    this.begin();
    try {
      const ps = await Promise.all(homes.map((h) => this.page(h, homes, `q=${encodeURIComponent(this.q)}${extra}`)));
      if (my === this.seq) this.searching = false;
      if (my === this.seq && (this.q || extra)) { this.results = this.fresh(ps.flatMap((p) => p.items || [])).map((r) => this.fix(r)); this.changed(); }
    } finally {
      if (my === this.seq) this.searching = false;
      this.end();
    }
  }

  // ofKind: the conversations of a kind (agents | automations | projects), newest first — a list of their own.
  async ofKind(kind) {
    const homes = listHomes('mine');
    const ps = await Promise.all(homes.map((h) => homeApi(h, `/conversations?kind=${kind}`).catch((e) => { if (h === '') throw e; return {}; })));
    return ps.flatMap((p) => p.items || []).map((r) => this.fix(r)).sort(byActivity);
  }

  // wantsGlobal: should the shared space's stream keep this list current —
  // a person's partition showing the Shared view, or any shared row.
  wantsGlobal() {
    if (!twoHomes()) return false;
    return this.scope !== 'mine' || [...this.pinned, ...this.items, ...this.held].some((r) => homeOf(r.id) === 'global');
  }

  // catchUp: while Mine lists nothing shared the shared space's stream is
  // closed (wantsGlobal), so a conversation shared with the person since —
  // or one they joined elsewhere — arrives by no event. When the page shows
  // again or gains focus (at most every 15 s) the shared space's first page
  // is read again; anything there reloads the list, and the stream opens.
  async catchUp(now = Date.now()) {
    if (!twoHomes() || this.scope !== 'mine' || this.archived || this.q || this.loading || this.wantsGlobal()) return false;
    if (now - this.caught < 15000) return false;
    this.caught = now;
    const my = this.seq;
    const p = await homeApi('global', `/conversations?${this.params()}`).catch(() => null);
    if (!p || my !== this.seq || this.wantsGlobal() || !((p.pinned || []).length || (p.items || []).length)) return false;
    await this.load();
    return true;
  }

  view(scope, archived, filter = '') {
    this.scope = scope;
    this.archived = archived;
    this.filter = filter;
    this.results = null;
    this.q = '';
    return this.load().catch(() => {}); // (err says why)
  }

  // fix: what a row's own state makes of it, each time it changed; rev says it did (a view builds a row again only then).
  fix(r) {
    r.unread = isUnread(r, this.on.epoch?.());
    Object.defineProperty(r, 'rev', { value: (r.rev || 0) + 1, writable: true, configurable: true, enumerable: false });
    return r;
  }

  // find: a row this view holds — listed, or held below the horizon.
  find(id) { return this.pinned.find((r) => r.id === id) || this.items.find((r) => r.id === id) || this.held.find((r) => r.id === id); }
  all() { return [...this.pinned, ...this.items]; }

  remove(id) {
    this.pinned = this.pinned.filter((r) => r.id !== id);
    this.items = this.items.filter((r) => r.id !== id);
    this.held = this.held.filter((r) => r.id !== id);
    if (this.results) this.results = this.results.filter((r) => r.id !== id);
  }

  // belongs: would a conversation first seen on the stream be in this view?
  // (Shared with people only arrives by a reload: the stream's row has no
  // member count. One you archived says so: it stays where it is.)
  belongs(d) {
    if (this.archived || d.archivedAt || !CHAT.has(d.origin ?? '')) return false;
    if (this.filter && !TALLY[this.filter](this.fix({ ...d }))) return false; // (one that was in stays: rows don't go under a thumb)
    if (this.scope === 'shared') return d.visibility === 'team' && d.owner !== '';
    if (this.scope === 'team') return !d.mine && d.visibility === 'team' && d.owner !== '';
    return d.mine || d.owner === '' || d.access === 'system';
  }

  // apply takes a stream event (the app hands every one over, model/app.js).
  apply(ev) {
    const d = ev.data || {};
    if (ev.type === 'revoked') { this.remove(d.id ?? ev.run); this.changed(); return; }
    if (ev.type === 'ustate') {
      const r = this.find(d.id);
      if (!r) { if (d.pinnedAt) this.load(); return; }
      const moved = !!r.pinnedAt !== !!d.pinnedAt || !!r.archivedAt !== !!d.archivedAt;
      Object.assign(r, { pinnedAt: d.pinnedAt, archivedAt: d.archivedAt, readMs: d.readMs });
      this.fix(r);
      if (moved) this.reshelve(r);
      this.changed();
      return;
    }
    if (ev.type === 'harness' && ev.run === ev.root) { // a coding harness's summary (its row's chip)
      const r = this.find(ev.run);
      if (r) { r.harness = d; this.fix(r); this.changed(); }
      return;
    }
    if (ev.type !== 'run' || ev.run !== ev.root) return;
    if (d.deleted) {
      if (this.reading) this.gone.add(ev.run); // a read in flight may still bring it (fresh)
      this.remove(ev.run);
      this.changed();
      return;
    }
    const r = this.find(ev.run);
    if (r) {
      Object.assign(r, d);
      this.fix(r);
      if (d.archivedAt && !this.archived) this.reshelve(r);
      else if (this.held.includes(r)) this.place([]); // it may be above the horizon now
      else this.items.sort(byActivity);
    } else if (this.belongs(d)) {
      this.items.unshift(this.fix({ ...d }));
      this.items.sort(byActivity);
    } else return;
    this.changed();
  }

  // reshelve puts a row where its own state says: pinned, listed, or gone
  // (archived, while not looking at the archive).
  reshelve(r) {
    this.remove(r.id);
    if (!!r.archivedAt !== this.archived) return;
    if (r.pinnedAt && !this.archived) this.pinned = [r, ...this.pinned].sort((a, b) => b.pinnedAt - a.pinnedAt);
    else if (twoHomes()) this.place([r]); // listed, or held below the horizon (two homes)
    else this.items = [...this.items, r].sort(byActivity);
  }

  async patch(id, body) {
    const r = await api(`/runs/${id}`, jbody(body, 'PATCH'));
    const cur = this.find(id);
    if (cur && r) {
      Object.assign(cur, r);
      this.fix(cur);
      this.reshelve(cur);
    }
    this.changed();
    return r;
  }

  // change: your own state of several conversations at once (body: {archived?, pinned?, unread?}) — shown at once, sent
  // after; one the backend refuses is put back, and the first refusal thrown. Returns what puts them all back.
  // (which: ids, or rows — one from another list, a search's or Needs you's, may be none of this view's)
  async change(which, body) {
    const rows = which.map((x) => { const id = x && typeof x === 'object' ? x.id : x; return this.find(id) || (this.results || []).find((r) => r.id === id) || (x && typeof x === 'object' ? x : null); }).filter(Boolean);
    const was = rows.map((r) => ({ id: r.id, archivedAt: r.archivedAt || 0, pinnedAt: r.pinnedAt || 0, readMs: r.readMs || 0, unread: !!r.unread }));
    const now = Date.now();
    const put = (r, to) => {
      const moved = (to.archivedAt != null && !!to.archivedAt !== !!r.archivedAt) || (to.pinnedAt != null && !!to.pinnedAt !== !!r.pinnedAt);
      const here = !!this.find(r.id);
      Object.assign(r, to);
      this.fix(r);
      if (moved && here) this.reshelve(r);
      else if (moved && this.fits(r) && CHAT.has(r.origin ?? '')) this.reshelve(r); // (put back)
    };
    for (const r of rows) {
      put(r, { ...(body.archived != null ? { archivedAt: body.archived ? now : 0 } : {}), ...(body.pinned != null ? { pinnedAt: body.pinned ? now : 0 } : {}),
        ...(body.unread != null ? { readMs: body.unread ? (r.activityMs || 1) - 1 : now } : {}) });
    }
    const count = (n) => { if (this.counts && body.archived != null) this.counts.archived = Math.max(0, (this.counts.archived || 0) + (body.archived ? n : -n)); };
    count(rows.length);
    this.changed();
    let failed = null;
    const todo = rows.map((r, i) => [r, was[i]]);
    const send = async () => {
      for (let x = todo.shift(); x; x = todo.shift()) {
        const [r, w] = x;
        try { await api(`/runs/${r.id}`, jbody(body, 'PATCH')); } catch (e) { failed ||= e; put(r, w); count(-1); this.changed(); }
      }
    };
    await Promise.all([send(), send(), send(), send()]); // (forty are forty requests: four at a time)
    if (failed) throw failed;
    const back = new Map(was.map((w) => [w.id, w]));
    return () => Promise.all([...back.values()].map((w) => this.restore(w, body)));
  }

  // restore: one conversation's state as it was before change() — its row comes back where it stood.
  async restore(w, body) {
    const to = { ...(body.archived != null ? { archived: !!w.archivedAt } : {}), ...(body.pinned != null ? { pinned: !!w.pinnedAt } : {}), ...(body.unread != null ? { unread: w.unread } : {}) };
    const r = await api(`/runs/${w.id}`, jbody(to, 'PATCH'));
    const cur = this.find(w.id);
    const row = Object.assign(cur || {}, r);
    this.fix(row);
    if (this.counts && body.archived != null) this.counts.archived = Math.max(0, (this.counts.archived || 0) + (body.archived ? -1 : 1));
    if (cur || this.fits(row)) this.reshelve(row);
    this.changed();
  }

  // fits: does a conversation known to be yours belong in the view in front?
  fits(r) {
    if (!!r.archivedAt !== this.archived) return false;
    if (this.scope === 'shared') return r.visibility === 'team' || r.members > 0;
    return !this.filter || TALLY[this.filter](r);
  }

  // read: you have seen it (the selected conversation, while you look).
  async read(id) {
    const r = this.find(id);
    if (r && !r.unread) return;
    if (r) { r.readMs = Date.now(); this.fix(r); r.unread = false; this.changed(); }
    await api(`/runs/${id}/read`, { method: 'POST' }).catch(() => {});
  }
}
