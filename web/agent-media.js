/**
 * agent-media.js — the images of the Agent tab's session (D398): Recent
 * media in its status row, what the kit asks of its host for a picture
 * (/vendor/chat/media.js), and the way from a picture to its call.
 *
 * What it shows is what the page has read: the pages of the log it holds
 * (agent-pages.js), and — kept on a Shelf — the ones it let go of since.
 * Older ones come with "Load older", folded only for their images: the
 * transcript stays where it is. The gallery opens with a view's worth of
 * them, read back at once where the transcript holds fewer.
 *
 * Pictures come by reference (D416): the log's pages, and the shelf, hold
 * what a picture is and where it lies, and its bytes are asked for by who
 * draws it — a copy as wide as it is drawn, the picture itself once it is
 * opened large (loadImage: GET …/image of the session, or of its history
 * entry once it ended). An xbind before that sends them in the events: the
 * shelf then keeps up to 64 MB of base64, as it did.
 *
 * Sub-agents: Claude's Task calls run in this log, under their call. A
 * sub-agent xbin started (D345) is a session of its own: its newest page is
 * read once the gallery opens, by the same routes and the same rights as its
 * own tab (GET …/events of a session or a past one: the person's).
 *
 * A read that reported a path alone (Codex, xbin Agent): the file as it is
 * now, asked of the tile's own file route (/c/<tile>/<path>: whoever may
 * view the tile) when the path lies in the tile; its bytes say whether it is
 * an image. Nothing is fetched until the person asks.
 */
import { html, nothing } from '/vendor/lit-all.min.js';
import { Fold, blockOf } from '/vendor/agent-fold.js';
import { OLDER, REFS, pageQuery } from '/vendor/agent-pages.js';
import { MEDIA_WORDS as W, Shelf, mediaOf, tileFile } from '/vendor/chat/media-model.js';
import { openMedia, imageFrom } from '/vendor/chat/media.js';

const enc = encodeURIComponent;
const pics = (b) => b.kind === 'tool' || b.kind === 'sub'; // the fold's blocks a picture can be in
const VIEW = 12, MORE = 4, TURNS = 4; // the pictures a gallery opens with where there are as many, and Load older brings; pages read for them at most

export class AgentMedia {
  constructor(a) {
    this.a = a;
    this.shelf = new Shelf();
    this.memo = new WeakMap(); // a fold's block → {v, items}
    this.nows = new Map(); // a path → its file as it is now ({state, img?, note?, open})
    this.view = null; // the pop-up, while it is up
    this.reset();
  }

  reset() {
    this.shelf.clear();
    this.nows.clear();
    this.seen = -1; // the transcript's version last read
    this.back = 0; // the oldest seq "Load older" read back to
    this.more = false; // …whether there is more before it
    this.filled = new Set(); // gaps read back from the kept log, by their keys (a refold makes a gap's block anew, with the same key)
    this.holeAt = new Map(); // …and how far back a gap was read
    this.busy = false;
    this.kids = new Map(); // a sub-agent's session → 'read' | 'loading' | 'failed'
    this.past = new Set(); // sessions that ended: their pictures are their history entry's
  }

  // the session the tab shows, live or past
  _own() { return this.a.history || this.a.session || ''; }

  // the items of some of a fold's blocks
  _of(blocks, opts = {}) {
    const out = [];
    for (const b of blocks) {
      if (!pics(b)) continue;
      let m = this.memo.get(b);
      if (!m || m.v !== b.v || m.who !== opts.who) {
        this.memo.set(b, (m = { v: b.v, who: opts.who, items: mediaOf([blockOf(b)], { tile: this.a.component, ...opts }) }));
        for (const { img } of m.items) if (img && img.ref && !img.from) img.from = opts.from || this._own(); // whose log its ref is a place in
      }
      out.push(...m.items);
    }
    return out;
  }

  /**
   * loadImage(img, want): the bytes of a picture the log has by reference —
   * with want.w a copy about that wide. A session that ended has its under
   * the same refs in its history. An Error says what the box shows: `plate`
   * (no copy that small can be had: the box alone), `word`, and `again` where
   * it is worth asking once more first (the network, a busy xbind, a session
   * that ended a moment ago and whose entry isn't written yet).
   */
  async loadImage(img, want = {}) {
    const id = img.from || this._own(), q = `${enc(id)}/image?ref=${enc(img.ref)}${want.w ? `&w=${want.w}` : ''}`;
    const ask = (past) => fetch(`/api/xbin/${past ? 'agent/history' : 'term/sessions'}/${q}`, want.signal ? { signal: want.signal } : {});
    let r, ending = false;
    try {
      const past = this.past.has(id) || id === this.a.history;
      r = await ask(past);
      if (r.status === 404 && !past) { const p = await ask(true); if (p.status === 404) ending = true; else { this.past.add(id); r = p; } }
      if (r.ok) return await r.blob();
    } catch (e) { throw Object.assign(new Error(String(e)), { again: true }); }
    if (r.status === 422 && want.w) throw Object.assign(new Error('no copy'), { plate: true });
    throw Object.assign(new Error(String(r.status)), r.status >= 500 || r.status === 429 ? { again: true }
      : { word: r.status === 403 ? W.refused : r.status === 404 || r.status === 410 ? W.goneVersion : W.bad, ...(ending ? { again: true } : {}) });
  }

  /** sync(): the images of what the transcript holds now (before every render; nothing when it did not move). */
  sync() {
    const tx = this.a._tx;
    if (tx.version === this.seen) return;
    this.seen = tx.version;
    if (this.shelf.put(this._of(tx.blocks(), { who: this.a._provName() }), true)) this.view?.update();
  }

  /** button(): the status row's Recent media, with how many — nothing while there is none, without a number while only the events not loaded yet, or a sub-agent's own session, may have some. */
  button() {
    const n = this.shelf.items().length;
    // (known once the gallery opens: it reads the log back, and a sub-agent's that is a session of its own)
    const maybe = !n && (this.canOlder() || this.a._blocks().some((b) => b.kind === 'sub' || b.sub));
    return n || maybe ? html`<button class="media" data-media data-tip=${W.buttonTitle} @click=${(e) => this.open(e.currentTarget)}><bx-icon name="photo"></bx-icon>${W.button}${n ? html`<span class="n">${n}</span>` : nothing}</button>` : nothing;
  }

  /** open(from, key): the gallery — or, with an item's key, that image large. */
  open(from = null, key = '') {
    this.view = openMedia({
      items: () => this.shelf.items(),
      loadImage: (img, want) => this.loadImage(img, want),
      now: (it) => this.now(it.path),
      goTo: (it) => this.goTo(it),
      older: () => ({ can: this.canOlder(), busy: this.busy, load: () => this._fill(this.shelf.items().length + MORE) }),
      note: () => ([...this.kids.values()].includes('failed') ? W.partial : ''),
    }, { from, large: !!key, key, onClose: () => { this.view = null; } });
    if (key) return;
    this.children();
    this._fill();
  }

  // older pages until the gallery has n pictures: as it opens (the transcript's first page is small), and at a press of
  // Load older, which a page without a picture must not leave unanswered
  async _fill(n = VIEW) {
    for (let i = 0; i < TURNS && this.view && this.shelf.items().length < n && this.canOlder(); i++) await this.older();
  }

  /** openImage(b, img): a card's picture, large, the others beside it. */
  openImage(b, img) {
    const at = this.shelf.items().filter((x) => x.k === b.k), it = at.find((x) => x.img === img || (img.ref && x.img && x.img.ref === img.ref)) || at[0];
    if (it) { this.open(null, it.key); return; }
    openMedia({ items: () => mediaOf([b], { who: this.a._provName(), tile: this.a.component }).map((x) => ({ ...x, img: x.img || img, standing: x.img ? x.standing : 'now' })), loadImage: (i, want) => this.loadImage(i, want) }, { large: true });
  }

  // ---- older pages, for their images alone ----

  // (the transcript reads older pages too as its reader nears the top: whichever went further back knows)
  canOlder() {
    const tx = this.a._tx;
    return !!this._hole() || (this.back && tx.segs.length && this.back < tx.segs[0].first ? this.more : tx.hasOlder);
  }

  // events the page missed in its middle: the ring moved past what a slow page had read (a burst of big pictures does
  // that), and the transcript says so with a gap. The session's kept log may have them: → {gap, from, before}, its key and the seqs to read
  _hole() {
    const g = this.a._blocks().findLast((b) => b.kind === 'gap' && b.from && !this.filled.has(b.key));
    return g ? { gap: g.key, from: g.from, before: this.holeAt.get(g.key) || g.to + 1 } : null;
  }

  async older() {
    const tx = this.a._tx;
    if (this.busy || !tx.segs.length || !this.canOlder()) return;
    this.busy = true;
    this.view?.update();
    try {
      const hole = this._hole(), first = tx.segs[0].first, before = hole ? hole.before : this.back ? Math.min(this.back, first) : first;
      const r = await this.a._get(`before=${before}&${pageQuery(OLDER)}`);
      const evs = r.events || [];
      if (evs.length) this.shelf.put(this._of(new Fold(evs).blocks, { who: this.a._provName() }));
      const more = !!r.hasOlder && evs.length > 0;
      if (hole) {
        if (more && evs[0].seq > hole.from) this.holeAt.set(hole.gap, evs[0].seq); else this.filled.add(hole.gap);
      } else {
        if (evs.length) this.back = evs[0].seq;
        this.more = more;
      }
    } catch { /* the button stays: asked again */ }
    this.busy = false;
    this.view?.update();
    this.a.requestUpdate(); // the count
  }

  // ---- sub-agents that are sessions of their own ----

  async children() {
    const refs = new Map();
    for (const b of this.a._blocks()) { const d = b.kind === 'sub' ? b.d : b.sub; if (d && d.id) refs.set(String(d.id), d.label || d.harnessName || ''); }
    await Promise.all([...refs].map(async ([id, label]) => {
      if (this.kids.get(id) === 'loading') return;
      this.kids.set(id, 'loading');
      try {
        const q = `events?${pageQuery(OLDER)}&${REFS}`;
        let r = await fetch(`/api/xbin/term/sessions/${enc(id)}/${q}`);
        if (r.status === 404) { this.past.add(id); r = await fetch(`/api/xbin/agent/history/${enc(id)}/${q}`); }
        if (!r.ok) throw new Error(String(r.status));
        const who = W.subWho(label);
        this.shelf.put(this._of(new Fold((await r.json()).events || []).blocks, { who, sub: true, from: id }));
        this.kids.set(id, 'read');
      } catch { this.kids.set(id, 'failed'); }
    }));
    if (refs.size) { this.view?.update(); this.a.requestUpdate(); }
  }

  // ---- the file as it is now ----

  /** now(path, touch): the state of a path's file as it is now — null: it isn't a file of this tile's as far as the path says. */
  now(path, touch = null) {
    const tile = this.a.component, rel = tileFile(path, tile);
    if (!rel) return null;
    let n = this.nows.get(path);
    if (!n) this.nows.set(path, (n = { state: 'idle', open: null, touch: new Set() }));
    if (touch) n.touch.add(touch);
    n.open ||= async () => {
      if (n.state !== 'idle') return;
      n.state = 'loading';
      const said = () => { for (const f of n.touch) f(); this.view?.update(); };
      said();
      try {
        const r = await fetch(`/c/${`${tile}/${rel}`.split('/').map(enc).join('/')}`, { cache: 'no-store' });
        n.img = r.ok ? await imageFrom(await r.blob(), { standing: 'now' }) : null;
        n.state = n.img ? 'ok' : 'gone';
        if (!n.img) n.note = r.ok ? W.bad : r.status === 404 ? W.gone : W.refused;
      } catch { n.state = 'idle'; }
      said();
    };
    return n;
  }

  // ---- to the call ----

  /** goTo(item): its call in the transcript, opened — its page read back when it was let go; another session's: that session. */
  async goTo(it) {
    const a = this.a, tx = a._tx, win = a._win;
    if (it.from) { a.dispatchEvent(new CustomEvent('bx-agent-open', { detail: { id: it.from }, bubbles: true, composed: true })); return; }
    const seq = Number(it.row), at = () => a._blocks().findIndex((b) => b.key === seq);
    if (at() < 0) {
      win.all = true; // nothing is let go meanwhile
      const last = a._blocks().at(-1);
      if (last && last.key < seq) { while (at() < 0 && tx.hasNewer && await tx.loadNewer()); } else while (at() < 0 && tx.hasOlder && await tx.loadOlder());
    }
    const blocks = a._blocks(), i = at();
    if (i < 0) return;
    const end = Math.min(blocks.length, i + 30);
    win.all = false;
    win.fromKey = blocks[Math.max(0, i - 2)].key;
    win.toKey = end < blocks.length ? blocks[end - 1].key : null;
    a._opened.add(`${it.row}:body`);
    a._opened.add(`${it.k}:body`);
    a._openSlot(blockOf(blocks[i]), 'body');
    await a.updateComplete;
    const el = a.renderRoot.querySelector(`[data-k="${it.k}"]`);
    if (!el) return;
    for (let d = el.querySelector('details'), n = d; n && n !== a.renderRoot; n = n.parentElement) if (n.localName === 'details') n.open = true;
    win.sw.atBottom = false;
    el.scrollIntoView({ block: 'center' });
    const sum = el.querySelector('summary');
    sum?.focus({ preventScroll: true });
  }
}
