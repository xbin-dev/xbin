// model/session.js — the chat's state: the selected run, the views it shows
// (the run and any subagent whose card is open), the model calls in flight,
// and the run list — all kept current by ONE live stream (stream.js), never
// polled. No lit, no DOM: shown() is what a view draws (chat-view.js adds the
// web's template(); a native view draws the same blocks). In a person's
// partition a conversation has one of two homes (model/homes.js): every call
// about it goes to its own, and so does the stream following it; the other
// home's stream follows the run list only — the person's own always, the
// shared space's while the list wants it (wantGlobalList).
import { jbody } from '/vendor/bx-kit.js';
import { homeOf, twoHomes } from './homes.js';
import { runApi as api, homeFetch } from './home-api.js';
import { fold, activity, busy, FoldCache, splitAttachments } from './fold.js';
import { Live } from './stream.js';
import { imagePath, previewsAre, WIDTHS } from './shown.js';
import { Flows } from './flows.js'; // the workflows of what is held (D411)

const cid = () => Math.random().toString(36).slice(2) + Date.now().toString(36);
// nextFrame batches repaints: one per display frame in a browser, ~60 Hz
// where there is no requestAnimationFrame (a view may pass its own: on.frame).
const nextFrame = (f) => (typeof requestAnimationFrame === 'function' ? requestAnimationFrame(f) : setTimeout(f, 16));

/** A page of the open conversation, as this template's views read it: this many messages, this heavy at most (D417). */
export const VIEW_PAGE = Object.freeze({ page: 60, bytes: 128 << 10 });

export class Session {
  /**
   * @param {string} base  this backend's prefix (/api/<self>)
   * @param {object} on    {change(), runs(), gone(id, movedTo?, row?), lost?(id), event(ev), reset(), frame?(fn)} — the
   *                       page repaints on change; the conversation list takes every event
   * @param {object} opts  {deltas, page, bytes, compacted}: stream drafts as deltas (API.md "Deltas"), and
   *                       read the open conversation's view in pages of `page` messages, weighing
   *                       `bytes` at most (D417: the first is what its reader waits for)
   *                       (API.md "Paging the view"; loadOlder() reads the next older one,
   *                       keep() lets go of what lies far from the reader, loadNewer()
   *                       reads it back). Off by default (whole views, full drafts);
   *                       both of this tile's views turn them on. `compacted` (D322):
   *                       compacted messages are shown messages too, flagged — the pages
   *                       ask for them (`compacted=1`), they count where a page's size is
   *                       counted, and every block the fold makes of one says
   *                       `summarised`; a compaction the stream reports reads the held
   *                       pages again, so they arrive flagged. Off by default: the
   *                       template's own page and its native view leave them out; the
   *                       workspace agent's page turns it on.
   */
  constructor(base, on, opts = {}) {
    this.on = on;
    this.base = base;
    this.deltas = !!opts.deltas;
    this.pageSize = Math.max(0, Math.floor(Number(opts.page) || 0));
    this.pageBytes = Math.max(0, Math.floor(Number(opts.bytes) || 0));
    this.keepCompacted = !!opts.compacted;
    // a message a page holds and counts (API.md "Paging the view"): with keepCompacted, a compacted one too
    this.shownMsg = this.keepCompacted ? shownWithCompacted : shown;
    this.thumbs = new Map(); // an attached picture's preview (its path here) → object URL ('' while loading)
    this.sel = null;
    this.views = new Map();  // run id → view (GET /runs/{id}/view, kept current)
    this.drafts = new Map(); // run id → the model call in flight
    this.runs = new Map();   // run id → summary (the run list, plus what events told us)
    this.open = new Map();   // ui id → explicitly opened/closed
    this.folds = new Map();  // run id → its FoldCache (fold.js): blocks rebuilt only when they change
    this.loading = new Set();
    this.undos = new Map();   // run id → a compaction's undo asked for here: {step, busy, err} (model/compacted.js)
    this.notices = new Map(); // a notification's id → "it is done", said here: {busy, done, err} (model/told.js)
    this.rereads = new Map(); // run id → the events the stream brought while its view was read again (reread)
    this.failed = new Failures(); // a card's child whose view read failed: not read again at every paint
    this.flows = new Flows(this); // the workflows the conversations held started: their views
    this.version = 0;        // moves on every change: a view drawing a window knows it is stale
    this.following = true;   // the reader is at the open conversation's end (the view says: follow())
    this.conn = 'live';
    const feed = (home) => ({
      event: (ev) => this.apply(ev),
      reset: () => this.reload(),
      state: (s) => { if (home === homeOf(this.sel) && s !== this.conn) { this.conn = s; this.changed(); } },
      // the open conversation's stream answered 404: it is no more at that home (model/stream.js)
      lost: (run) => { if (this.sel === run && home === homeOf(run)) this.on.lost?.(run); },
    });
    this.live = new Live(base, feed(''), { deltas: this.deltas });
    this.liveG = twoHomes() ? new Live(base, feed('global'), { deltas: this.deltas, home: 'global' }) : null;
    this.wantGlobalList = () => false; // the app's: does the list need the shared space's rows live
    this.ui = {
      isOpen: (id, dflt) => (this.open.has(id) ? this.open.get(id) : dflt),
      toggle: (id, dflt) => { this.open.set(id, !this.ui.isOpen(id, dflt)); this.changed(); },
      act: {}, // filled by the page: select, approve, openFile, loadChild
    };
    this.ui.act.loadChild = (id) => this.loadChild(id);
    // a card whose child could not be read says why ('' = nothing failed), and offers Retry
    this.ui.readError = (id) => this.failed.why(id);
    this.ui.act.retryRead = (id) => this.retryRead(id);
    this.ui.file = (msgId, f) => this.fileState(msgId, f);
    // a refused verdict (the ask is gone: 409) is said by the card, never thrown at the page
    this.ui.act.approve = (id, yes, grant, park) => this.approve(id, yes, grant, park).catch((e) => this.noteApprove(id, e));
    this.approveNotes = new Map(); // run id → why its last verdict was refused ({text, timer})
    this.ui.approveNote = (id) => this.approveNotes.get(id)?.text || '';
    this.ui.who = () => null; // the page's GET /me (the app sets it): who may allow a grant
    this.pending = false;
  }

  // --- loading ------------------------------------------------------------

  // start opens the stream; the conversation list (conv-list.js) loads itself.
  async start() {
    this.stream(null, '');
  }

  // view: the answer of its GET /runs/{id}/view, when the caller has it already (ws/store.js boot).
  async select(id, view = null) {
    this.sel = id;
    this.following = true;
    if (id == null) {
      this.stream(null, '');
      this.changed();
      return;
    }
    let v;
    // a read that fails once another select took over (a move followed meanwhile) leaves that one's place alone
    try { v = await this.fetchView(id, view ? { view } : {}); } catch (e) { if (this.sel === id) this.sel = null; throw e; }
    if (this.sel !== id) return;
    this.stream(id, v.cursor);
    this.changed();
  }

  // cq: what a page read adds to ask for the compacted messages too (keepCompacted; D322).
  cq() { return this.keepCompacted ? '&compacted=1' : ''; }

  // pq: a page read's query — `n` messages before seq `before` (null: the newest), or as many of them as weigh
  // pageBytes (light). An older page is asked for its transcript alone: the run's state is the newest page's
  // (D417; a backend from before either word answers a whole page of n messages, as it always did).
  pq(n, before = null, light = true) {
    return `?limit=${n}${light && this.pageBytes ? `&bytes=${this.pageBytes}` : ''}${before != null ? `&before=${before}&part=transcript` : ''}${this.cq()}`;
  }

  // liveOf: the stream of the home run id lives in.
  liveOf(id) { return this.liveG && homeOf(id) === 'global' ? this.liveG : this.live; }

  // stream follows run id's tree (null: the run list) at its home; the
  // other home's stream follows the list only (homes()).
  stream(id, cursor) {
    this.liveOf(id).follow(id, cursor);
    this.homes();
  }

  // homes: the stream not following the open conversation follows the run
  // list — the person's own always, the shared space's while the list wants
  // it, else it is closed (a background home isn't kept running).
  homes() {
    if (!this.liveG) return;
    const busy = this.liveOf(this.sel);
    for (const lv of [this.live, this.liveG]) {
      if (lv === busy) continue;
      if (lv === this.live || this.wantGlobalList()) {
        if (!lv.following || lv.run != null) lv.follow(null, '');
      } else if (lv.following) lv.close();
    }
  }

  // fetchView reads a run's view (paged: its newest page — the open
  // conversation's, when the session pages). A new read replaces what was
  // held, older pages included (opening a conversation, "jump to latest");
  // a reset or resync re-reads what is held instead (reread). limit: a page
  // of another size (a coding agent's card reads its child's newest few).
  // view: that answer, read already.
  async fetchView(id, { paged = !!this.pageSize && id === this.sel, limit = this.pageSize, view = null } = {}) {
    const v = view || await api(`/runs/${id}/view${paged ? this.pq(limit || 50) : ''}`);
    if (paged && this.pageBytes) previewsAre(v.previews); // (said to who asks by weight; an older backend says nothing)
    v.messages = v.messages || [];
    v.steps = v.steps || [];
    v.links = v.links || [];
    v.queued = v.queued || [];
    v.paged = paged;
    if (this.keepCompacted) { v.keepCompacted = true; v.summaries = v.summaries || []; }
    v.below = [];       // pages let go below what is held ({from, n}: first message seq, shown messages), oldest first
    v.detached = false; // the live tail is among them: live messages are counted (fresh), not held
    v.fresh = 0;
    this.views.set(id, v);
    this.failed.clear(id);
    this.runs.set(id, { ...(this.runs.get(id) || {}), ...v.run });
    // With deltas the stream drives a live draft: a view read meanwhile must
    // not rewind it (a delta that no longer fits would force a reconnect).
    for (const d of v.drafts || []) if (!(this.deltas && this.drafts.has(d.run))) this.drafts.set(d.run, draftOf(d));
    return v;
  }

  // loadOlder reads the page before the oldest one held (the transcript's
  // "more") and merges it in: messages, steps and links upsert by id.
  async loadOlder(id = this.sel) {
    const v = this.views.get(id);
    const key = 'older:' + id;
    if (!v || !v.hasOlder || !this.pageSize || this.loading.has(key)) return;
    this.loading.add(key);
    try {
      const before = v.nextBefore;
      const p = await api(`/runs/${id}/view${this.pq(this.pageSize, before)}`);
      if (this.views.get(id) !== v || v.nextBefore !== before) return; // re-read, or let go, meanwhile
      merge(v, [p]);
      v.hasOlder = !!p.hasOlder;
      v.nextBefore = p.nextBefore;
    } finally {
      this.loading.delete(key);
      this.changed();
    }
  }

  // loadNewer reads back the first page let go below what is held (keep()):
  // a page ending where the next one starts — or, for the old live tail,
  // everything from where it started to the newest, and live messages are
  // held again. The run's messages and steps that arrive meanwhile wait and
  // apply after. True when a page came back.
  async loadNewer(id = this.sel) {
    const v = this.views.get(id);
    const key = 'newer:' + id;
    if (!v || !v.below || !v.below.length || this.loading.has(key)) return false;
    this.loading.add(key);
    v.held = [];
    const [c, next] = v.below;
    try {
      // (all of what went: a lighter page would leave a hole)
      const pages = next ? [await api(`/runs/${id}/view${this.pq(c.n, next.from, false)}`)] : await this.pagesDownTo(id, null, c.from);
      if (this.views.get(id) !== v || v.below[0] !== c) return false;
      merge(v, pages, (m) => m.seq >= c.from && (!next || m.seq < next.from));
      if (next) { const at = cutCalls(v, next.from); next.n += next.from - at; next.from = at; } // (a page of reach()'s ends anywhere)
      v.below.shift();
      if (!next) { v.detached = false; v.fresh = 0; }
      return true;
    } finally {
      const held = v.held || [];
      v.held = null;
      for (const ev of held) this.take(v, ev);
      this.loading.delete(key);
      this.changed();
    }
  }

  // reach(seq): the messages around message `seq` of the open conversation, far above what is held (a search's hit): the
  // pages between are noted as let go below (each `pageSize` numbers of seq, so no more messages than that), and the
  // live tail with them, so the end is latest() away and reading down brings one page at a time. True when seq's place
  // is held now, whether or not anything had to be read.
  async reach(seq, id = this.sel) {
    const v = this.views.get(id), first = v && v.messages.find(this.shownMsg);
    if (!first || !(seq > 0) || seq >= first.seq || !v.hasOlder || !v.paged || !this.pageSize) return !!first && seq >= first.seq;
    const tail = first.seq, p = await api(`/runs/${id}/view${this.pq(AROUND * 2, Math.min(tail, seq + AROUND), false)}`);
    if (this.views.get(id) !== v || v.messages.find(this.shownMsg)?.seq !== tail) return false; // read again, or let go, meanwhile
    if (!(p.messages || []).length) return false;
    const n = v.messages.filter(this.shownMsg).length, held = { messages: v.messages, steps: v.steps, below: v.below || [] };
    Object.assign(v, { messages: [], steps: [], hasOlder: !!p.hasOlder, nextBefore: p.nextBefore });
    merge(v, [p]);
    const from = cutCalls(v, Math.min(tail, seq + AROUND));
    if (from >= tail) { // side by side: nothing between them
      merge(v, [held]);
    } else {
      const between = [];
      for (let s = from; s < tail; s += this.pageSize) between.push({ from: s, n: this.pageSize });
      v.below = [...between, { from: tail, n }, ...held.below];
      v.detached = true;
      v.fresh = 0;
    }
    this.changed();
    return true;
  }

  // pagesDownTo reads pages newest first (before `top`, or from the newest)
  // until one reaches down to message seq `to`, or the first message: what
  // a re-read of the held range, or of the old live tail, needs. At most 40.
  async pagesDownTo(id, top, to) {
    const pages = [];
    let before = top;
    for (let i = 0; i < 40; i++) {
      const p = await api(`/runs/${id}/view${this.pq(this.pageSize, before, false)}`);
      pages.push(p);
      const ms = p.messages || [];
      if (!p.hasOlder || !ms.length || ms[0].seq <= to) break;
      before = p.nextBefore;
    }
    return pages;
  }

  // reread reads a held view again (a reset, a resync, an edit the stream
  // does not carry) and keeps what the reader has: a paged view reads the
  // pages it holds — from its newest (or from where the pages let go below
  // start) down to its oldest message — so the rows on screen stay, with
  // their keys; a whole view is read whole. What the stream brings while it
  // is read — a reset's stream goes on live at once — is taken into the view
  // read when it is newer than the read (its cursor): the read replaces the
  // view those events went into (a tool call after a backend swap was lost).
  async reread(id) {
    const seen = [];
    this.rereads.set(id, seen);
    try {
      const nv = await this.readAgain(id);
      const at = Number(String(nv?.cursor ?? '').split('.').pop()) || 0;
      if (nv && this.views.get(id) === nv) for (const ev of seen) if (!(ev.seq <= at)) this.retake(nv, ev);
      return nv;
    } finally {
      if (this.rereads.get(id) === seen) this.rereads.delete(id);
    }
  }

  // retake: an event the stream brought while view nv was read, taken into it.
  retake(nv, ev) {
    const d = ev.data || {};
    if (ev.type === 'message' || ev.type === 'step') this.take(nv, ev);
    else if (ev.type === 'link') upsert(nv.links, d);
    else if (ev.type === 'inbox') nv.queued = d.queued || [];
    else if (ev.type === 'undo') nv.undo = d.undo || null;
  }

  async readAgain(id) {
    const v = this.views.get(id);
    if (!v || !v.paged || !this.pageSize) return this.fetchView(id, { paged: false });
    const held = v.messages.filter(this.shownMsg);
    // (down to what is held, whatever is older: turns a compaction had folded may be back above it)
    const to = held.length ? held[0].seq : -1;
    const top = v.detached && v.below.length ? v.below[0].from : null;
    const pages = await this.pagesDownTo(id, top, to);
    if (this.views.get(id) !== v) return v;
    const nv = { undo: pages[0].run ? null : v.undo, ...pages[0], messages: [], steps: [], links: [], messageFiles: {}, ...(this.keepCompacted ? { summaries: [], keepCompacted: true } : {}) };
    nv.queued = nv.queued || [];
    merge(nv, pages);
    const last = pages[pages.length - 1];
    Object.assign(nv, { paged: true, hasOlder: !!last.hasOlder, nextBefore: last.nextBefore, below: v.below, detached: v.detached, fresh: v.fresh });
    if (to >= 0 && v.hasOlder) cutOlder(nv, to, this.shownMsg); // the last page reached below what was held
    this.views.set(id, nv);
    this.runs.set(id, { ...(this.runs.get(id) || {}), ...nv.run });
    for (const d of nv.drafts || []) if (!(this.deltas && this.drafts.has(d.run))) this.drafts.set(d.run, draftOf(d));
    return nv;
  }

  // refresh re-reads a view's state — memory, files, config, the run —
  // after an edit the stream does not carry, keeping its transcript (a paged
  // view reads one message's page for it).
  async refresh(id = this.sel) {
    const v = this.views.get(id);
    if (!v) return;
    if (!v.paged) { await this.fetchView(id, { paged: false }); return; }
    const p = await api(`/runs/${id}/view?limit=1`);
    if (this.views.get(id) !== v) return;
    for (const [k, x] of Object.entries(p)) if (!TRANSCRIPT.has(k)) v[k] = x;
    v.queued = v.queued || [];
    v.undo = p.undo || null; // (none: the key is not there)
    this.runs.set(id, { ...(this.runs.get(id) || {}), ...v.run });
    this.changed();
  }

  // tell: a part of a held view that was read by itself — its files, its
  // memory (conv-panel.js) — as it is now; the rest stays.
  tell(id, part) {
    const v = this.views.get(id);
    if (!v) return;
    Object.assign(v, part);
    this.changed();
  }

  // latest: the newest page again, as when the conversation opened (the
  // "jump to latest" pill): whatever was held goes.
  async latest(id = this.sel) {
    if (id == null) return;
    await this.fetchView(id);
    this.changed();
  }

  // --- a window of the transcript ----------------------------------------------
  //
  // A view that draws a window of the open conversation's blocks lets go of
  // the messages far from it and reads them back as the reader nears them
  // (API.md "Paging the view": the union of the pages held folds as the
  // whole view does). Cuts fall at a message — never between a message's
  // blocks, nor between a call and its result — and only a page or more
  // goes at a time, so what goes is what a page read brings back.

  // keep(lo, hi, canDetach): let go of the messages whose blocks lie outside
  // block indices [lo, hi) of blocks(id) — older ones when a page or more of
  // them lies above lo; newer ones only when canDetach (the reader is away
  // from the bottom): the live tail goes with them, and live messages are
  // then counted (v.fresh) until loadNewer() or latest() brings it back.
  // True when anything went.
  keep(lo, hi, canDetach, id = this.sel) {
    const v = this.views.get(id);
    if (!v || !v.paged || !this.pageSize) return false;
    const blocks = this.blocks(id) || [];
    const seqOf = blockSeqs(v);
    let went = false;
    if (lo > 0 && lo < blocks.length) {
      // at a message block at or above lo (a step above it goes with what is above)
      let i = lo;
      while (i > 0 && seqOf.get(blocks[i].id) == null) i--;
      const s = seqOf.get(blocks[i].id);
      if (i > 0 && s != null && count(v, (m) => m.seq < s, this.shownMsg) >= this.pageSize) went = this.dropOlder(id, s);
    }
    if (canDetach && hi > 0 && hi < blocks.length) {
      // at the first message below hi none of whose blocks is above it
      let top = -Infinity, s = null;
      for (let i = 0; i < hi; i++) { const q = seqOf.get(blocks[i].id); if (q != null && q > top) top = q; }
      for (let i = hi; i < blocks.length && s == null; i++) { const q = seqOf.get(blocks[i].id); if (q != null && q > top) s = q; }
      if (s != null && count(v, (m) => m.seq >= s, this.shownMsg) >= this.pageSize) went = this.dropNewer(id, s) || went;
    }
    return went;
  }

  // dropOlder lets go of the messages before message seq `seq` and of the
  // steps before its time — what the page read with before=<seq> brings
  // back (loadOlder). A cut at a call's result is refused.
  dropOlder(id = this.sel, seq) {
    const v = this.views.get(id);
    if (!v || !v.paged || !cutOlder(v, seq, this.shownMsg)) return false;
    this.changed();
    return true;
  }

  // dropNewer lets go of the messages from message seq `seq` on, the live
  // tail with them, noted in v.below as pages to read back (loadNewer), and
  // of the steps from its time on. A cut at a call's result is refused.
  dropNewer(id = this.sel, seq) {
    const v = this.views.get(id);
    if (!v || !v.paged || !this.pageSize) return false;
    const cut = v.messages.find((m) => m.seq >= seq && this.shownMsg(m));
    if (!cut || cut.role === 'tool') return false;
    const pages = [];
    let cur = null;
    for (const m of v.messages) {
      if (m.seq < cut.seq || !this.shownMsg(m)) continue;
      if (!cur || (cur.n >= this.pageSize && m.role !== 'tool')) pages.push(cur = { from: m.seq, n: 0 });
      cur.n++;
    }
    v.messages = v.messages.filter((m) => m.seq < cut.seq);
    v.steps = v.steps.filter((s) => s.created < cut.created);
    v.messageFiles = filesOf(v.messageFiles, v.messages);
    v.below = [...pages, ...(v.below || [])];
    v.detached = true;
    this.changed();
    return true;
  }

  // loadChild reads a subagent's view for its open card — its newest page
  // where the session pages (the card's first line reads the one before:
  // fold.js OLDER_STEPS), else all of it. Once: a read that fails is not
  // tried again at the next paint but after a while (Failures), or on the
  // card's Retry (retryRead).
  loadChild(id) {
    if (!id || this.views.has(id) || this.loading.has(id) || !this.failed.due(id)) return undefined;
    this.loading.add(id);
    return this.fetchView(id, { paged: !!this.pageSize }).catch((e) => this.failed.fail(id, e)).finally(() => { this.loading.delete(id); this.flows.rev++; this.changed(); });
  }

  // loadChildren: the subagents among blocks whose steps aren't held, the newest first and two at a time — what Recent
  // media looks through, beside the pictures it draws meanwhile.
  async loadChildren(blocks, most = 20) {
    const ids = (blocks || []).filter((b) => b.k === 'agent' && b.childId && !b.blocks).slice(-most).map((b) => b.childId).reverse();
    const next = async () => { for (let id = ids.shift(); id; id = ids.shift()) await this.loadChild(id); };
    await Promise.all([next(), next()]);
  }

  // retryRead: a card's Retry — its child is read again at the next paint.
  retryRead(id) {
    this.failed.clear(id);
    this.flows.rev++;
    this.changed();
  }

  // reload re-reads every view shown (the stream said it cannot replay),
  // keeping what each holds — the reader's place stays (reread). A child
  // whose read failed is read again too: the backend is back.
  reload() {
    this.failed.clear();
    this.on.reset?.();
    this.flows.reload();
    for (const id of [...this.views.keys()]) this.reread(id).then(() => this.changed()).catch(() => {});
  }

  // --- events --------------------------------------------------------------

  apply(ev) {
    const d = ev.data || {};
    const v = this.views.get(ev.run);
    this.on.event?.(ev);
    // the run moved (and the backend answers): a child whose read failed is tried again soon
    if (ev.type === 'run' || ev.type === 'harness' || ev.type === 'link') this.failed.soon(ev.type === 'link' ? d.childId : ev.run);
    this.rereads.get(ev.type === 'link' ? d.parentId : ev.run)?.push(ev); // its view is being read again (reread)
    this.flows.touch(ev);
    // what a run nobody looks at streams (eight subagents at once do) changes nothing on the screen: held, not drawn
    if (ev.type !== 'link' && ev.type !== 'inbox' && ev.type !== 'draft.end' && this.drafts.get(ev.run)?.ended) this.drafts.delete(ev.run);
    if (!v && DRAFTS.has(ev.type)) { if (ev.type === 'draft.end') this.drafts.delete(ev.run); else if (ev.type.endsWith('.delta')) this.delta(ev); else this.draft(ev); return; }
    switch (ev.type) {
      case 'run':
        if (d.deleted) {
          const was = this.runs.get(ev.run);
          this.runs.delete(ev.run);
          this.views.delete(ev.run);
          this.flows.drop(ev.run);
          if (this.sel === ev.run) this.on.gone?.(ev.run, d.movedTo, was); // movedTo: it moved to its owner's own space (model/moves.js)
          this.on.runs?.();
          break;
        }
        this.runs.set(ev.run, { ...(this.runs.get(ev.run) || {}), ...d });
        if (v) v.run = { ...v.run, ...d };
        if (!d.parentId) this.on.runs?.();
        break;
      case 'message': case 'step':
        // (a compaction's step comes again with what the provider then counted: nothing moved in the rows)
        const again = !!v && ev.type === 'step' && v.steps.some((s) => s.id === d.id);
        if (v) this.take(v, ev);
        if (v && !again && ev.type === 'step' && this.keepCompacted && folded(d)) this.reread(ev.run).then(() => this.changed()).catch(() => {}); // (D322)
        break;
      case 'workflow':
        this.flows.event(ev);
        break;
      case 'inbox':
        if (v) v.queued = d.queued || [];
        break;
      case 'undo': // which compaction can be undone now (its rows come back with the resync that follows one)
        if (v) v.undo = d.undo || null;
        this.undos.delete(ev.run);
        break;
      case 'link': {
        const pv = this.views.get(d.parentId);
        if (pv) upsert(pv.links, d);
        if (d.child) this.runs.set(d.childId, { ...(this.runs.get(d.childId) || {}), ...d.child });
        const cv = this.views.get(d.childId);
        if (cv && d.child) cv.run = { ...cv.run, ...d.child };
        break;
      }
      case 'harness': {
        // a coding harness's whole summary (D147 §4.3.3): it
        // replaces run.harness wherever the run is held — a child's card too
        if (this.runs.has(ev.run)) this.runs.set(ev.run, { ...this.runs.get(ev.run), harness: d });
        if (v) v.run = { ...v.run, harness: d };
        for (const pv of this.views.values()) {
          const i = (pv.links || []).findIndex((l) => l.childId === ev.run);
          if (i >= 0) pv.links[i] = { ...pv.links[i], child: { ...(pv.links[i].child || {}), harness: d } };
        }
        break;
      }
      case 'text': case 'thinking': case 'tool':
        this.draft(ev);
        break;
      case 'text.delta': case 'thinking.delta': case 'tool.delta':
        this.delta(ev);
        break;
      case 'draft.end': {
        // its message comes next, as an event of its own: the words stay until then, or a paint between the two would
        // take them away and bring them back
        const dr = this.drafts.get(ev.run);
        if (dr) dr.ended = true;
        break;
      }
      case 'resync':
        if (v) this.reread(ev.run).then(() => this.changed()).catch(() => {});
        break;
    }
    this.changed();
  }

  // follow: the reader is at the open conversation's end (true), or away
  // from it — then new messages are counted in v.fresh (the view's "N new")
  // until they come back to it.
  follow(at) {
    at = !!at;
    if (at === this.following) return;
    this.following = at;
    const v = at && this.views.get(this.sel);
    if (v && v.fresh && !v.detached) { v.fresh = 0; this.changed(); }
  }

  // take holds a message or step event in its view. A paged view holds a
  // run of consecutive pages: a message older than the oldest held is left
  // for its page to bring; while the live tail is let go (detached), new
  // messages and steps are only counted — and while it is being read back
  // (loadNewer), they wait for it.
  take(v, ev) {
    const d = ev.data || {};
    if (v.held && v.detached) { v.held.push(ev); return; }
    if (ev.type === 'step') {
      const at = v.steps.findIndex((s) => s.id === d.id);
      if (at >= 0) { v.steps[at] = d; return; }
      if (v.detached) return;
      v.steps.push(d);
      return;
    }
    const i = v.messages.findIndex((m) => m.id === d.id);
    if (i >= 0) { v.messages[i] = { ...v.messages[i], ...d }; return; }
    if (v.paged && v.hasOlder && v.messages.length && d.seq < v.messages[0].seq) return;
    const counted = this.shownMsg(d) && d.role !== 'tool';
    if (v.detached) {
      if (counted) v.fresh++;
      return;
    }
    if (counted && !this.following && v.paged) v.fresh = (v.fresh || 0) + 1;
    // a message that arrives live carries its files linked (the engine links
    // them as it writes the message): its chips aren't drawn as deleted
    // until a reread; a reread still shows a later deletion
    if (d.role === 'user' && !(v.messageFiles || {})[d.id]) {
      const paths = splitAttachments(d.content || '').files.map((f) => f.path);
      if (paths.length) v.messageFiles = { ...(v.messageFiles || {}), [d.id]: paths };
    }
    if (v.messages.length && d.seq < v.messages[v.messages.length - 1].seq) {
      v.messages.push(d);
      v.messages.sort(bySeq);
    } else v.messages.push(d);
  }

  draft(ev) {
    const d = this.drafts.get(ev.run) || { text: '', thinking: '', tools: {}, thinkStart: 0, thinkEnd: 0 };
    const x = ev.data || {};
    if (ev.type === 'thinking') {
      d.thinking = x.text || '';
      if (!d.thinkStart) d.thinkStart = x.started || ev.ts;
    } else {
      if (d.thinkStart && !d.thinkEnd && (x.text || ev.type === 'tool')) d.thinkEnd = ev.ts;
      if (ev.type === 'text') d.text = x.text || '';
      else d.tools[x.index] = { index: x.index, id: x.id, name: x.name, args: x.args };
    }
    this.drafts.set(ev.run, d);
  }

  // delta appends what a draft added (API.md "Deltas"): `at` is the length
  // the text (a tool call's arguments) had before it. A delta that does not
  // fit what is held (a view replaced the draft meanwhile, an event was
  // coalesced away) reconnects the stream, which then sends every live draft
  // in full.
  delta(ev) {
    const x = ev.data || {};
    if (ev.type === 'tool.delta') {
      const d = this.drafts.get(ev.run);
      const t = d && d.tools[x.index];
      if (!t || (t.args || '').length !== x.at) { this.liveOf(ev.run).resync(); return; }
      d.tools[x.index] = { ...t, args: (t.args || '') + (x.delta || '') };
      if (d.thinkStart && !d.thinkEnd) d.thinkEnd = ev.ts;
      return;
    }
    const field = ev.type === 'text.delta' ? 'text' : 'thinking';
    let d = this.drafts.get(ev.run);
    if (!d && x.at === 0) d = { text: '', thinking: '', tools: {}, thinkStart: 0, thinkEnd: 0 };
    if (!d || d[field].length !== x.at) { this.liveOf(ev.run).resync(); return; }
    d[field] += x.delta || '';
    if (field === 'thinking') { if (!d.thinkStart) d.thinkStart = ev.ts; }
    else if (d.thinkStart && !d.thinkEnd && x.delta) d.thinkEnd = ev.ts;
    this.drafts.set(ev.run, d);
  }

  changed() {
    this.version++;
    if (this.pending) return;
    this.pending = true;
    (this.on.frame || nextFrame)(() => { this.pending = false; this.on.change?.(); });
  }

  // --- what the page draws ------------------------------------------------------

  // merged is a view with its call in flight attached (not while the live
  // tail is let go: the draft belongs after it, not after what is held).
  merged(id) {
    const v = this.views.get(id);
    if (!v) return null;
    return { ...v, flows: this.flows, run: { ...v.run, ...(this.runs.get(id) || {}) }, draft: (!v.detached && this.drafts.get(id)) || null };
  }

  current() { return this.sel == null ? null : this.merged(this.sel); }

  // blocks is a held run's transcript as blocks (fold.js), cached per block:
  // what did not change since the last paint is the same objects. The few
  // runs folded lately (the open one, a subagent's parents) keep a cache each.
  blocks(id, v = this.merged(id)) {
    if (!v) return null;
    const c = this.folds.get(id) || new FoldCache();
    this.folds.delete(id); // most recently used last
    this.folds.set(id, c);
    if (this.folds.size > 8) this.folds.delete(this.folds.keys().next().value);
    const out = fold(v, (x) => this.merged(x), 0, c);
    this.flows.want(out);
    return out;
  }

  // shown is what the chat of the selected run shows: its run, the breadcrumb
  // chain (a subagent's parents), the blocks (fold.js), the activity line, the
  // connection state, whether compaction hid earlier turns, and what is not
  // held: older pages (hasOlder), pages let go below (hasNewer), the live
  // tail among them (detached) and what arrived meanwhile (fresh).
  shown() {
    const v = this.current();
    if (!v) return { blocks: [], run: {} };
    const blocks = this.blocks(this.sel, v);
    return {
      run: v.run, chain: v.chain, blocks, activity: v.detached ? '' : activity(v, blocks), conn: this.conn,
      // a page leaves compacted messages out and counts them instead (with keepCompacted they are shown: nothing is hidden)
      olderHidden: this.keepCompacted ? false : v.paged ? (v.compacted || 0) > 0 : v.messages.some((m) => m.compacted && m.role !== 'system'),
      hasOlder: !!v.hasOlder,
      hasNewer: !!(v.below && v.below.length), detached: !!v.detached, fresh: v.fresh || 0,
    };
  }

  queued() { const v = this.current(); return v ? v.queued : []; }
  busy() { const v = this.current(); return !!(v && busy(v.run.status)); }

  // fileState says whether a sent message's attachment still exists (the
  // message_files link) and, for an image, its thumbnail — the smallest
  // preview, fetched once as an object URL (a sandboxed frame has no other
  // way to authenticate an <img>), then kept. One with no preview keeps its
  // glyph: the file itself is never read for it.
  fileState(msgId, f) {
    const v = this.current();
    const linked = !!(v && ((v.messageFiles || {})[msgId] || []).includes(f.path));
    if (!linked || !/^image\/(png|jpeg|gif|webp)$/.test(f.mime)) return { linked, thumb: '' };
    const key = imagePath(f.pic || { run: v.run.id, path: f.path }, WIDTHS[0]);
    if (!this.thumbs.has(key)) {
      this.thumbs.set(key, '');
      homeFetch(this.base + key)
        .then((r) => (r.ok ? r.blob() : Promise.reject(new Error(r.status))))
        .then((b) => { this.thumbs.set(key, URL.createObjectURL(b)); this.changed(); })
        .catch(() => {});
    }
    return { linked, thumb: this.thumbs.get(key) };
  }

  // --- actions ---------------------------------------------------------------------

  // send posts a message. While the run works it is queued (and shown above
  // the composer) until the agent's next step; a retried post is deduplicated
  // by its client id. interrupt: a coding harness's turn is cut short first.
  async send(text, files, { interrupt = false } = {}) {
    const v = this.current();
    if (!v) throw new Error('no run selected');
    const r = await api(`/runs/${v.run.id}/message`, jbody({ text, files, clientId: cid(), ...(interrupt ? { interrupt: true } : {}) }, 'POST'));
    return r;
  }

  // stop interrupts the run; queued messages come back for the composer.
  async stop() {
    const v = this.current();
    if (!v) return [];
    // a workflow has no turn to interrupt: it is stopped, and its agents with it
    if (v.run.engine === 'workflow') { await api(`/runs/${v.run.id}/cancel`, jbody({ scope: 'subtree', reason: 'stopped from the tile' }, 'POST')); return []; }
    const r = await api(`/runs/${v.run.id}/interrupt`, { method: 'POST' });
    return (r && r.returned) || [];
  }

  // undoCompaction takes back run's compaction step (API.md "Undoing a compaction"): at once, or when the turn ends.
  // A refusal's words stay on its line (model/compacted.js undoOf) while the view reads what stands now. Only what the
  // view offers is asked for, and an answer changes that at once: a second press on a line not drawn again yet is nothing.
  async undoCompaction(run, step) {
    const offered = () => { const v = this.views.get(run), u = v && v.undo; return u && String(u.step) === String(step) ? v : null; };
    if (this.undos.get(run)?.busy || !offered()?.undo.ok || offered().undo.queued) return;
    const say = (x) => { this.undos.set(run, { step, ...x }); this.changed(); };
    say({ busy: true });
    try {
      const r = await api(`/runs/${run}/compact`, jbody({ undo: Number(step) }, 'POST'));
      const v = offered(); // (null: its event came first)
      if (v) v.undo = r && r.queued ? { ...v.undo, queued: true } : null;
      this.undos.delete(run);
      this.changed();
    } catch (e) {
      say({ err: String((e && e.message) || e || 'It was not undone.') });
      await this.refresh(run).catch(() => {});
    }
  }

  // noticeDone: what the agent told is done (API-notifications.md "Telling a person"): it goes from everyone's notifications, and its
  // card says so as the answer comes, before its event does.
  async noticeDone(id) {
    const k = String(id), v = this.current(), say = (x) => { this.notices.set(k, x); this.changed(); };
    if (!v || (this.notices.get(k) || {}).busy) return;
    say({ busy: true });
    try {
      await api(`/runs/${v.run.id}/notices/${id}/done`, { method: 'POST' });
      say({ done: true });
    } catch (e) {
      say({ err: String((e && e.message) || e || 'It was not marked as done.') });
      await this.refresh(v.run.id).catch(() => {});
    }
  }

  async removeQueued(iid) {
    if (this.sel == null) return;
    const id = this.sel;
    await api(`/runs/${id}/inbox/${iid}`, { method: 'DELETE' });
    const v = this.views.get(id); // the stored view, not current()'s merged copy
    if (v) v.queued = v.queued.filter((q) => q.id !== iid);
    this.changed();
  }

  // approve answers a parked approval; grant ('once' | 'hour') is how long
  // the owner allows a grant it asks for (D111). park names the ask it
  // answers (pendingState.park; else the one the run's view shows): if the
  // agent has moved on to another ask, the server refuses (409) rather than
  // spend the click on that one.
  async approve(runId, yes, grant, park) {
    this.clearApproveNote(runId);
    park = park || this.views.get(runId)?.run?.pendingState?.park;
    const body = { approve: yes };
    if (grant) body.grant = grant;
    if (park) body.park = park;
    await api(`/runs/${runId}/approve`, jbody(body, 'POST'));
  }

  // noteApprove keeps why a verdict was refused — typically a 409: the ask
  // it answered is gone (answered by someone else, or the agent moved on) —
  // for the view to say beside the card for a few seconds; the run event
  // that follows redraws the card itself.
  noteApprove(runId, e) {
    this.clearApproveNote(runId, false);
    const text = String((e && e.message) || e || 'the verdict was not sent');
    const timer = setTimeout(() => this.clearApproveNote(runId), 8000);
    this.approveNotes.set(runId, { text: text.charAt(0).toUpperCase() + text.slice(1), timer });
    this.changed();
  }

  clearApproveNote(runId, repaint = true) {
    const n = this.approveNotes.get(runId);
    if (!n) return;
    clearTimeout(n.timer);
    this.approveNotes.delete(runId);
    if (repaint) this.changed();
  }

  // revokeGrant takes a grant back before it expires; the run event that
  // follows clears it from the view.
  async revokeGrant(runId, cap) {
    await api(`/runs/${runId}/grants/${encodeURIComponent(cap)}`, { method: 'DELETE' });
  }
}

// Failures: the children a card reads (Session.loadChild; a coding agent's
// card, model/harness-child.js loadTail) whose read failed — the backend
// restarting, or refusing — so that a paint does not read them again at
// once: every paint would, and a failed read ends in a paint. One is read
// again once its wait is over — 15 s, doubling to 2 min at each failure in a
// row — at the next paint; sooner (2 s after it failed) once an event says
// its run moved; at once after a clear (a success, a stream reset, Retry).
// now: the clock (a test's).
export const RETRY_WAIT = 15e3, RETRY_MAX = 120e3, RETRY_SOON = 2e3;
export class Failures {
  constructor(now = () => Date.now()) {
    this.m = new Map(); // id → {err, at, n (failures in a row), soon}
    this.now = now;
  }
  // fail notes a failed read of id (e: why).
  fail(id, e) {
    const f = this.m.get(id);
    this.m.set(id, { err: String((e && e.message) || e || 'the read failed'), at: this.now(), n: f ? f.n + 1 : 1, soon: false });
  }
  // due: id may be read (nothing failed, or its wait is over).
  due(id) {
    const f = this.m.get(id);
    if (!f) return true;
    return this.now() - f.at >= (f.soon ? RETRY_SOON : Math.min(RETRY_WAIT * 2 ** (f.n - 1), RETRY_MAX));
  }
  // why its last read failed ('' = none did).
  why(id) { const f = this.m.get(id); return f ? f.err : ''; }
  // soon: its run moved — read it again 2 s after it failed rather than after the whole wait.
  soon(id) { const f = this.m.get(id); if (f) f.soon = true; }
  // clear forgets id's failure (no id: every one's).
  clear(id) { if (id === undefined) this.m.clear(); else this.m.delete(id); }
}

// what the stream says of a model call in flight
const DRAFTS = new Set(['text', 'thinking', 'tool', 'text.delta', 'thinking.delta', 'tool.delta', 'draft.end']);

function upsert(list, item) {
  const i = list.findIndex((x) => x.id === item.id);
  if (i >= 0) list[i] = { ...list[i], ...item };
  else list.push(item);
}

// What a page holds of the transcript; the rest of a view is the run's state.
const TRANSCRIPT = new Set(['messages', 'steps', 'links', 'messageFiles', 'hasOlder', 'nextBefore', 'compacted', 'linkCount',
  'paged', 'below', 'detached', 'fresh', 'held', 'summaries', 'keepCompacted']);
// shown: a message a page may hold (API.md "Paging the view"); shownWithCompacted: one a page with compacted=1 holds (D322).
const shown = (m) => m.role !== 'system' && !m.compacted;
const shownWithCompacted = (m) => m.role !== 'system';
// folded: a compaction step that folded messages into a summary (its detail's `messages`) — what moves rows into the summarised part
const folded = (s) => s && s.kind === 'compaction' && (() => { try { return (JSON.parse(s.detail || '{}') || {}).messages > 0; } catch { return false; } })();
const bySeq = (a, b) => a.seq - b.seq || a.id - b.id;
const AROUND = 16; // reach(): this many numbers of seq after the message looked for, and as many messages before it
const count = (v, f, sh = shown) => v.messages.reduce((n, m) => n + (sh(m) && f(m) ? 1 : 0), 0);

// merge folds pages into a view: messages (those `keep` passes) and links
// upsert by id, steps are added once, message files join; messages stay in
// seq order.
function merge(v, pages, keep = () => true) {
  for (const p of pages) {
    for (const m of p.messages || []) if (keep(m)) upsert(v.messages, m);
    for (const s of p.steps || []) if (!v.steps.some((x) => x.id === s.id)) v.steps.push(s);
    for (const l of p.links || []) upsert(v.links, l);
    v.messageFiles = { ...(p.messageFiles || {}), ...(v.messageFiles || {}) };
    // what each compaction step folded its messages into (a page with compacted=1; D322), by the step's id
    if (p.summaries && v.summaries) for (const x of p.summaries) { const i = v.summaries.findIndex((y) => y.step === x.step); if (i >= 0) v.summaries[i] = x; else v.summaries.push(x); }
  }
  for (let i = 1; i < v.messages.length; i++) if (bySeq(v.messages[i - 1], v.messages[i]) > 0) { v.messages.sort(bySeq); break; }
}

// cutOlder: v without its messages before the shown message at or after
// seq, and the steps before that one's time (a cut at a call's result is
// refused: false). sh: what is shown (Session.shownMsg).
function cutOlder(v, seq, sh = shown) {
  const first = v.messages.find((m) => m.seq >= seq && sh(m));
  if (!first || first.role === 'tool' || !v.messages.some((m) => m.seq < first.seq)) return false;
  v.messages = v.messages.filter((m) => m.seq >= first.seq);
  v.steps = v.steps.filter((s) => s.created >= first.created);
  v.messageFiles = filesOf(v.messageFiles, v.messages);
  v.hasOlder = true;
  v.nextBefore = first.seq;
  return true;
}

// filesOf: the message_files entries of the messages held.
function filesOf(files, msgs) {
  const out = {};
  for (const m of msgs) if (files && files[m.id]) out[m.id] = files[m.id];
  return out;
}

// cutCalls: v ends before message seq `end`; a last call whose results lie from there on goes with them, so nothing is
// drawn as running that isn't. → where what is held ends now.
function cutCalls(v, end) {
  const i = v.messages.findLastIndex((m) => (m.toolCalls || []).length), m = v.messages[i];
  if (i < 1 || v.messages.slice(i + 1).some((x) => x.role !== 'tool') || m.toolCalls.every((c) => v.messages.some((x) => x.toolCallId === c.id))) return end;
  v.messages = v.messages.slice(0, i);
  v.steps = v.steps.filter((s) => s.created < m.created);
  v.messageFiles = filesOf(v.messageFiles, v.messages);
  return m.seq;
}

// blockSeqs maps the ids of a view's message blocks (fold.js: m<id> the
// text, r<id> the reasoning, c<call> a call and its result) to their
// message's seq; a step's block has none.
function blockSeqs(v) {
  const out = new Map();
  for (const m of v.messages) {
    out.set('m' + m.id, m.seq);
    out.set('r' + m.id, m.seq);
    for (const c of m.toolCalls || []) out.set('c' + c.id, m.seq);
  }
  return out;
}

function draftOf(d) {
  const tools = {};
  for (const t of d.tools || []) tools[t.index] = t;
  return { text: d.text || '', thinking: d.thinking || '', thinkStart: d.thinkStart || 0, thinkEnd: d.thinkEnd || 0, tools };
}
