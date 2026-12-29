/**
 * agent-pages.js — the part of an agent session's log a client holds (D130).
 *
 * The server pages the log (GET …/events?limit= the tail, ?before=<seq> the
 * page before it; docs/protocol.md §Agent session events → Pages), each page
 * cut where no card spans the cut. A Transcript holds a run of consecutive
 * SEGMENTS — each a page (or a piece split off the live tail at a cut the
 * server gave) folded on its own (agent-fold.js) — so it can load pages
 * above the reader, drop whole segments far from them in either direction,
 * and fetch them back, with the same blocks and keys every time.
 *
 * The last segment is the live tail while `detached` is false: live events
 * fold into it. Once it is dropped (the reader is far up), live events only
 * move the status digest and the `fresh` count, until loadNewer() fetches the
 * tail back or openTail() starts over from it. A late event (a seq below the
 * newest applied, never seen) refolds only the segment it belongs to.
 *
 * Events the server no longer had when they were asked for (its ring moved
 * past them) are kept as `lost`: ranges of seqs, each drawn as a gap where
 * they would stand, in whatever fold holds that place. A late event of the
 * range takes its part of it back; the gap goes with the last. Only what an
 * answer said is lost: a number missing in the log is no gap.
 *
 * Against an xbind that does not page (it ignores the parameters and answers
 * the whole replay, without `hasOlder`), the transcript is one segment holding
 * everything, and nothing unloads. Pure (fetch is passed in): node-tested in
 * hack/agent-fold.test.mjs.
 *
 * What a page weighs is what a slow link waits for (D417): pictures come by
 * reference (REFS, on every read), and a page ends at so many events or so
 * many bytes, whichever is first (an xbind before that ignores both, and
 * sends what it always did). The FIRST page is small, a screen or two of
 * the conversation's end, there at once; the ones before it are asked for
 * as the reader nears them.
 *
 * A page older than the session's ring comes from its kept log on disk
 * (docs/protocol/agents.md §The kept log): it may take a moment. While one
 * that is taking longer than LOADING_AFTER is on its way, `loadingOlder` is
 * true (onLoading() asks the host to draw it); `truncatedBy` says why the
 * oldest page has nothing before it (ring | cap | reader | disk).
 */
import { Fold, foldStatus, nameStray, newStatus } from './agent-fold.js';

export const PAGE_LIMIT = 200; // events per page asked for
/** The page a conversation opens with, and the ones before it: events, and bytes as sent before they are compressed. */
export const FIRST = Object.freeze({ limit: 60, bytes: 128 << 10 });
export const OLDER = Object.freeze({ limit: PAGE_LIMIT, bytes: 256 << 10 });
/** Asked with every read: pictures by reference (docs/protocol/agents.md). */
export const REFS = 'images=ref';
/** pageQuery(page): its size as the events route's parameters; a number alone is events, without a bound in bytes. */
export const pageQuery = (page) => (typeof page === 'number' ? `limit=${page}` : `limit=${page.limit}&bytes=${page.bytes}`);
export const LOADING_AFTER = 120; // ms: a page still on its way after this is drawn as loading

// whether an event opens an entry (the "N new" count while the tail is not
// folded; a message run counts once)
const opens = (e, prev) => {
  switch (e.type) {
    case 'tool.call': case 'permission.request': case 'elicitation.request': case 'turn.end': return !(e.data || {}).parent;
    case 'message.delta': case 'thought.delta': {
      const d = e.data || {}, p = (prev && prev.data) || {};
      return !d.parent && (!prev || prev.type !== e.type || p.role !== d.role || p.messageId !== d.messageId);
    }
  }
  return false;
};

// a lost range as the event a fold draws: its key is the first seq it lacks,
// which no event has
const gapEvent = (g) => ({ seq: g.from, type: 'gap', data: { from: g.from, to: g.to } });

export class Transcript {
  // get(query) → the events route's JSON for a query string ('limit=200',
  // 'before=41&limit=200', 'since=40'); it throws on a failed request
  constructor(get) {
    this.get = get;
    this.onLoading = null; // () → the host draws loadingOlder
    this.loadingAfter = LOADING_AFTER;
    this.reset();
  }

  reset() {
    this.segs = []; // {first: the seq it starts at, events, fold}, oldest first, consecutive
    this.st = newStatus(); // the session's status digest now (the tail's, and every live event's)
    this.statusSeq = 0; // the seq of the last status event with a status
    this.lastSeq = 0; // the newest seq applied (the follow cursor)
    this.seen = new Set();
    this.lost = []; // {from, to}: seqs the server no longer had, ascending, apart from each other
    this.names = new Map(); // a sub-agent's call let go of → what its card said (nameStray)
    this._views = new Map(); // a workflow's call → the event that has its newest view
    this.hasOlder = false; // the server holds events before the first segment
    this.truncated = false; // …and the events before those are not there
    this.truncatedBy = ''; // why: ring | cap | reader | disk ('' while not truncated)
    this.loadingOlder = false; // an older page is on its way, and slow
    this.paged = true; // the server pages (an older xbind answers everything)
    this.detached = false; // the live tail is not loaded
    this.below = []; // the first seqs of dropped segments after the last loaded one, ascending
    this.fresh = 0; // entries that arrived while the reader was away from the bottom
    this.follow = true; // the reader is at the bottom (the host says)
    this.meta = null; // a past session's meta (history)
    this.version = 0; // moves on every change the host renders
    this._blocks = null;
    this._last = null; // the last live event (for the entry count)
    return this;
  }

  // ---- loading ----

  // openTail: start over from the tail page — on open, on a replay, on
  // "jump to latest". An xbind that does not page answers the whole log.
  async openTail(page = FIRST) {
    const r = await this.get(pageQuery(page));
    this.reset();
    this.meta = r.meta || null;
    const evs = r.events || [];
    if (!('hasOlder' in r)) { // an older xbind: the whole replay
      this.paged = false;
      this._truncated(!!r.truncated, r);
      this.segs = [this._seg(this._read(evs), null)];
      for (const e of evs) this._status(e);
    } else {
      this.hasOlder = !!r.hasOlder;
      this._truncated(!!r.truncated, r);
      const st = r.state || {};
      if (st.status) this._status({ seq: 0, type: 'status', data: st.status });
      if (st.usage) this.st.usage = st.usage;
      if (Array.isArray(st.queue)) this.st.queue = st.queue; // held now (D197); the page's queue events are newer
      if (st.restart) this.st.restart = st.restart; // a restart that waits for the turn's end, the same way
      if (st.llm) [this.st.llm, this.st.llmOffered] = [st.llm, !!st.llmOffered]; // who serves its model calls, and whether only offered (D226)
      this.segs = [this._seg(this._read(evs), st, evs.length ? evs[0].seq : (r.next || 0) + 1)];
      for (const e of evs) this._status(e);
    }
    const next = typeof r.next === 'number' ? r.next : 0;
    this.lastSeq = Math.max(next, evs.length ? evs[evs.length - 1].seq : 0);
    return this._changed();
  }

  // loadOlder: the page before the first segment, prepended (false: nothing
  // older, or an xbind that does not page)
  async loadOlder(page = OLDER) {
    if (!this.paged || !this.hasOlder || !this.segs.length) return false;
    const first = this.segs[0].first;
    const slow = setTimeout(() => { this.loadingOlder = true; this.onLoading?.(); }, this.loadingAfter); // from disk, say
    let r;
    try {
      r = await this.get(`before=${first}&${pageQuery(page)}`);
    } finally {
      clearTimeout(slow);
      if (this.loadingOlder) { this.loadingOlder = false; this._changed(); }
    }
    if (!this.segs.length || this.segs[0].first !== first) return false; // reset meanwhile
    const evs = (r.events || []).filter((e) => e.seq < first && !this.seen.has(e.seq));
    this.hasOlder = !!r.hasOlder && evs.length > 0;
    this._truncated(!this.hasOlder && !!r.truncated, r);
    if (!evs.length) return this._changed();
    this.segs.unshift(this._seg(this._read(evs), null, evs[0].seq));
    return this._changed();
  }

  // loadNewer: fetch back the first dropped segment below the last loaded
  // one — a page ending where the next one starts, or, for the old tail,
  // everything after it (the tail is live again)
  async loadNewer(limit = PAGE_LIMIT) {
    if (!this.below.length || !this.segs.length) return false;
    const from = this.below[0];
    const until = this.below[1];
    const r = until ? await this.get(`before=${until}&limit=${Math.max(1, until - from)}`) : await this.get(`since=${from - 1}`);
    if (this.below[0] !== from) return false; // moved meanwhile
    const evs = (r.events || []).filter((e) => e.seq >= from && (!until || e.seq < until));
    if (evs.length && evs[0].seq > from) this._lose(from, evs[0].seq - 1); // the ring lost some: say so
    this.segs.push(this._seg(this._read(evs), null, from, until));
    this.below.shift();
    if (!until) {
      this.detached = false;
      this.below = [];
      const last = evs.length ? evs[evs.length - 1].seq : 0;
      if (last > this.lastSeq) this.lastSeq = last;
    }
    return this._changed();
  }

  // splitTail: the live tail grew past a few pages while followed — ask the
  // server where a page may start about a page from its end (the smallest
  // page that ends there: what it holds is here already) and split the
  // segment there, so its older part can unload like any page. The blocks
  // move; none refolds.
  async splitTail(limit = PAGE_LIMIT) {
    const tail = this.segs[this.segs.length - 1];
    if (!this.paged || this.detached || !tail || tail.events.length <= 3 * limit) return false;
    const r = await this.get(`before=${tail.events[tail.events.length - limit].seq}&limit=1`);
    const cut = r.nextBefore;
    if (this.segs[this.segs.length - 1] !== tail || !r.hasOlder || !(cut > tail.first) || !tail.events.some((e) => e.seq >= cut)) return false;
    const i = tail.events.findIndex((e) => e.seq >= cut);
    const before = (b) => b && b.key > 0 && b.key < cut;
    const old = new Fold();
    old.blocks = tail.fold.blocks.filter(before);
    tail.fold.blocks = tail.fold.blocks.filter((b) => !before(b));
    for (const m of ['tools', 'byId', 'perms', 'asks', 'strays']) for (const [k, b] of tail.fold[m]) if (before(b)) { tail.fold[m].delete(k); old[m].set(k, b); }
    this.segs.splice(this.segs.length - 1, 0, { first: tail.first, events: tail.events.slice(0, i), fold: old, state: tail.state });
    tail.events = tail.events.slice(i);
    tail.first = cut;
    tail.state = r.state || null; // a refold of the tail starts from the cut's state
    return this._changed();
  }

  // ---- live events ----

  // apply: events from the live stream or a ?since= catch-up. New ones fold
  // into the tail (or, detached, only move the digest and the count); a
  // late one refolds its own segment. True when anything changed.
  apply(events, truncated) {
    let changed = false, late = null;
    const tail0 = this.segs[this.segs.length - 1];
    if (truncated && tail0 && !this.detached && events && events.length) { // the ring moved past our cursor: what lies before its first event and was not seen
      const to = events.reduce((m, e) => Math.min(m, e.seq), Infinity) - 1;
      const from = Math.max(tail0.first, (tail0.events.findLast((e) => e.seq <= to)?.seq || 0) + 1);
      if (from <= to) {
        this._lose(from, to);
        if (from > this.lastSeq) tail0.fold.push(gapEvent({ from, to })); else (late = new Set()).add(tail0);
        changed = true;
      }
    }
    for (const e of events || []) {
      if (typeof e.seq !== 'number' || this.seen.has(e.seq)) continue;
      if (e.seq > this.lastSeq) {
        this.seen.add(e.seq);
        this.lastSeq = e.seq;
        this._status(e);
        const tail = this.segs[this.segs.length - 1];
        if (this.detached || !tail) {
          if (opens(e, this._last)) this.fresh++;
        } else {
          const n = tail.fold.blocks.length;
          tail.events.push(e);
          tail.fold.push(e);
          this._newestView(e);
          if (!this.follow) this.fresh += tail.fold.blocks.length - n;
        }
        this._last = e;
        changed = true;
        continue;
      }
      const seg = this._segOf(e.seq);
      if (!seg) continue; // before or after what is loaded: a page will bring it
      this.seen.add(e.seq);
      this._found(e.seq);
      let i = seg.events.length;
      while (i > 0 && seg.events[i - 1].seq > e.seq) i--;
      seg.events.splice(i, 0, e);
      (late ||= new Set()).add(seg);
      changed = true;
    }
    for (const seg of late || []) this._refold(seg);
    if (truncated && !this.paged) this._truncated(true, {});
    return changed ? !!this._changed() : false;
  }

  // a running workflow says its whole view about once a second (D411): only the newest is worth keeping, as in
  // xbind's log — an earlier event of the call keeps everything else it said
  _newestView(e) {
    const d = e.data;
    if (!d || !d.workflow || !d.id) return;
    const old = this._views.get(d.id);
    if (old && old !== e && old.data && old.data.workflow) { const { workflow, ...rest } = old.data; old.data = rest; }
    this._views.set(d.id, e);
  }

  // the reader reached the bottom: nothing is new any more
  seenAll() { if (this.fresh) { this.fresh = 0; this._changed(); } }

  // ---- unloading ----

  // keep(lo, hi): drop the segments whose blocks all lie outside block
  // indices [lo, hi) of blocks(); the tail only while detached is allowed
  // (canDetach). Returns whether anything went.
  keep(lo, hi, canDetach) {
    if (!this.paged || this.segs.length < 2) return false;
    let i = 0, dropTop = 0, dropBottom = this.segs.length;
    const ends = this.segs.map((s) => (i += s.fold.blocks.length));
    while (dropTop < this.segs.length - 1 && ends[dropTop] <= lo) dropTop++;
    while (dropBottom - 1 > dropTop && ends[dropBottom - 2] >= hi) dropBottom--;
    if (dropBottom < this.segs.length && !canDetach && !this.detached) dropBottom = this.segs.length;
    if (!dropTop && dropBottom === this.segs.length) return false;
    const gone = [...this.segs.slice(0, dropTop), ...this.segs.slice(dropBottom)];
    if (dropBottom < this.segs.length) {
      const tailGoes = !this.detached;
      this.below = [...this.segs.slice(dropBottom).map((s) => s.first), ...this.below];
      if (tailGoes) this.detached = true;
    }
    if (dropTop) { this.hasOlder = true; this._truncated(false); }
    this.segs = this.segs.slice(dropTop, dropBottom);
    for (const s of gone) {
      for (const e of s.events) this.seen.delete(e.seq);
      for (const [id, t] of s.fold.byId) if (t.children && t.title) this.names.set(id, { title: t.title, tk: t.tk, name: t.name, label: t.label, rawInput: t.rawInput, subagent: t.subagent });
    }
    const [lo0, hi0] = [this.segs[0].first, this.below.length ? this.below[0] : Infinity]; // (what was lost there is asked for again with its page)
    this.lost = this.lost.filter((g) => g.from >= lo0 && g.from < hi0);
    return !!this._changed();
  }

  // ---- reading ----

  // every loaded block, in order (cached until the next change)
  blocks() {
    if (!this._blocks) this._blocks = this.segs.length === 1 ? this.segs[0].fold.blocks : this.segs.flatMap((s) => s.fold.blocks);
    return this._blocks;
  }

  // whether data lies beyond the loaded blocks below them
  get hasNewer() { return this.detached || this.below.length > 0; }

  // the status after seq `after`, if a status event came since (the plan
  // feedback waits for the rejected turn to settle)
  statusAfter(after) { return this.statusSeq > after ? this.st.status : ''; }

  // ---- inside ----

  // a page's events, taken in: seen, and the holes a kept log says (a gap
  // event stands for the seqs it lacks) among the lost
  _read(events) {
    const out = [];
    for (const e of events) {
      if (e.type === 'gap') { if (e.data?.from) this._lose(e.data.from, e.data.to); continue; }
      if (typeof e.seq !== 'number') continue;
      this.seen.add(e.seq);
      out.push(e);
    }
    return out;
  }

  // a segment of these events, from seq `first`; before `end` (none: whatever follows)
  _seg(events, state, first, end) {
    const seg = { first: first ?? events[0]?.seq ?? 0, events, fold: null, state };
    seg.fold = this._folded(seg, end ?? Infinity);
    return seg;
  }

  // seg's events folded, a gap where some of its part of the log are lost
  _folded(seg, end) {
    const fold = new Fold();
    if (seg.state) fold.seed(seg.state);
    const lost = this.lost.filter((g) => g.from >= seg.first && g.from < end);
    let i = 0;
    for (const e of seg.events) {
      while (i < lost.length && lost[i].from < e.seq) fold.push(gapEvent(lost[i++]));
      fold.push(e);
    }
    while (i < lost.length) fold.push(gapEvent(lost[i++]));
    return fold;
  }

  // the seqs from..to are lost, but for what was seen of them
  _lose(from, to) {
    const all = [...this.lost, { from, to }].sort((a, b) => a.from - b.from);
    this.lost = [];
    for (const g of all) {
      const last = this.lost[this.lost.length - 1];
      if (last && g.from <= last.to + 1) last.to = Math.max(last.to, g.to); else this.lost.push({ ...g });
    }
  }

  // one of them came after all
  _found(seq) {
    this.lost = this.lost.flatMap((g) => (seq < g.from || seq > g.to ? [g]
      : [{ from: g.from, to: seq - 1 }, { from: seq + 1, to: g.to }].filter((x) => x.from <= x.to)));
  }

  // the seq the loaded segment i ends before
  _endOf(i) { return i < this.segs.length - 1 ? this.segs[i + 1].first : this.below.length ? this.below[0] : Infinity; }

  // name the cards of calls that began in an earlier page (agent-fold.js
  // nameStray), from that page or what it said when it was let go
  _name() {
    this.segs.forEach((seg, i) => {
      for (const [id, t] of seg.fold.strays) {
        let from = null;
        for (let j = i - 1; j >= 0 && !from; j--) from = this.segs[j].fold.byId.get(id) || null;
        if (from ||= this.names.get(id)) nameStray(t, from);
      }
    });
  }

  // the loaded segment a seq belongs to (null: before them, or in a
  // dropped one below)
  _segOf(seq) {
    for (let i = this.segs.length - 1; i >= 0; i--) {
      if (seq >= this.segs[i].first) return seq < this._endOf(i) ? this.segs[i] : null;
    }
    return null;
  }

  // a segment folded again (a late event): same keys, new objects; the
  // tail's folding state goes with it
  _refold(seg) { seg.fold = this._folded(seg, this._endOf(this.segs.indexOf(seg))); }

  // the oldest page has nothing before it, and why (a page from an xbind before the kept log says no why: the ring)
  _truncated(on, r) {
    this.truncated = on;
    this.truncatedBy = on ? (r && r.truncatedBy) || 'ring' : '';
  }

  _status(e) {
    foldStatus(this.st, e);
    if (e.type === 'status' && e.data && e.data.status && e.seq) this.statusSeq = e.seq;
  }

  _changed() { this._name(); this._blocks = null; this.version++; return true; }
}
