/**
 * trace/sources/cache.js — the debugger's reads, cached
 * (/vendor/trace/sources/cache.js, D355; kit revision 2).
 *
 *   const src = cachedSource(source);     // the same reads, and:
 *   src.store.ensure(hashes)              // parts' metadata (and their text's first units), batched
 *   src.store.meta(h)  src.store.text(h)  src.store.more(h, end)   // what is known; read on
 *   await src.whole(n)                    // a call with its whole recipe (its pages merged)
 *   await src.bodyRange({n, offset, limit, wire})
 *
 * Parts are content-addressed, so a part's text is the same in every
 * trajectory: it is kept once per page (one Map for every debugger open in
 * it, bounded: the least recently used text goes first) and read once —
 * a part is fetched once ever, and only as far as a view has asked for.
 * What a part is in this trajectory (its calls, its provenance, its
 * versions) is the source's: kept per source. A whole call is kept once its
 * status is no longer `running`; a body range, the last 32.
 */

const TEXT = new Map(); // hash → {text, done}: the page's texts, least recently used first
let textUnits = 0;
const TEXT_MAX = 8 * 1024 * 1024; // UTF-16 units kept (16 MB)

function keepText(h, text, done) {
  const old = TEXT.get(h);
  if (old) { textUnits -= old.text.length; TEXT.delete(h); }
  TEXT.set(h, { text, done });
  textUnits += text.length;
  for (const [k, v] of TEXT) { if (textUnits <= TEXT_MAX || k === h) break; TEXT.delete(k); textUnits -= v.text.length; }
}
function touchText(h) { const v = TEXT.get(h); if (v) { TEXT.delete(h); TEXT.set(h, v); } return v; }

/** What the page keeps of parts' text: for a test or a heap check. */
export const textCacheStats = () => ({ parts: TEXT.size, units: textUnits, max: TEXT_MAX });

const META_DROP = new Set(['text', 'offset', 'end', 'cut']);

export class PartStore {
  constructor(source) {
    this.source = source;
    this.limits = { hashes: 64, partRange: 262144 };
    this._meta = new Map(); // hash → Part without its text; null: the source does not hold it
    this._want = new Map(); // hash → [resolve…] waiting for the next batch
    this._flight = new Map(); // hash → Promise of its metadata
    this._more = new Map(); // hash → Promise of more text
    this._subs = new Set();
    this._timer = null;
    this.reads = 0; // parts reads made (tests)
  }

  /** The part's metadata (no text), undefined until read, null when the source does not hold it. */
  meta(h) { return this._meta.get(h); }
  /** The part's text as far as it was read (from 0). */
  text(h) { return touchText(h)?.text ?? ''; }
  /** Whether the whole text is known (a `b64` part has none: true). */
  done(h) { const m = this._meta.get(h); if (m && (m.enc === 'b64' || m.units === 0)) return true; return !!TEXT.get(h)?.done; }

  /** Call back with the hashes whose metadata or text arrived; returns the unsubscribe. */
  on(cb) { this._subs.add(cb); return () => this._subs.delete(cb); }
  _tell(hs) { for (const cb of this._subs) { try { cb(hs); } catch (e) { console.error(e); } } }

  /** Read the metadata of every hash not known yet, with the first `preview` units of each text. Batched per tick. */
  ensure(hashes, preview = 240) {
    const out = [];
    for (const h of hashes) {
      if (!h || this._meta.has(h)) continue;
      const f = this._flight.get(h);
      if (f) { out.push(f); continue; }
      const p = new Promise((resolve) => {
        let l = this._want.get(h);
        if (!l) this._want.set(h, (l = []));
        l.push(resolve);
      });
      this._flight.set(h, p);
      out.push(p);
    }
    if (this._want.size && !this._timer) {
      this._timer = Promise.resolve().then(() => this._flush(preview));
    }
    return Promise.all(out).then(() => undefined);
  }

  async _flush(preview) {
    this._timer = null;
    const want = [...this._want];
    this._want.clear();
    const per = Math.max(1, this.limits.hashes || 64);
    const batches = [];
    for (let i = 0; i < want.length; i += per) batches.push(want.slice(i, i + per));
    await Promise.all(batches.map(async (b) => {
      const hashes = b.map(([h]) => h);
      let ans = null;
      try { this.reads++; ans = await this.source.parts({ hashes, limit: preview }); } catch { ans = null; }
      const got = new Set();
      for (const p of ans?.parts || []) {
        got.add(p.h);
        const m = {};
        for (const [k, v] of Object.entries(p)) if (!META_DROP.has(k)) m[k] = v;
        this._meta.set(p.h, m);
        if (typeof p.text === 'string' && (p.offset ?? 0) === 0 && !TEXT.get(p.h)?.done && p.text.length >= this.text(p.h).length) {
          keepText(p.h, p.text, (p.end ?? p.text.length) >= p.units);
        }
      }
      for (const h of ans?.missing || []) { got.add(h); this._meta.set(h, null); }
      for (const [h, resolves] of b) {
        if (!got.has(h) && ans) this._meta.set(h, null); // not in the answer: as missing
        this._flight.delete(h);
        for (const r of resolves) r();
      }
      this._tell(hashes);
    }));
  }

  /**
   * Read a part's text on to `end` UTF-16 units (Infinity: all of it), in
   * ranges of `limits.partRange`; resolves to the text known after it.
   */
  async more(h, end = Infinity) {
    if (!this._meta.has(h)) await this.ensure([h]);
    for (;;) {
      const m = this._meta.get(h);
      if (!m || m.enc === 'b64') return '';
      const have = this.text(h);
      if (this.done(h) || have.length >= Math.min(end, m.units)) return have;
      let f = this._more.get(h);
      if (!f) {
        const want = Math.min(this.limits.partRange || 262144, Math.min(end, m.units) - have.length);
        f = (async () => {
          this.reads++;
          const ans = await this.source.parts({ hashes: [h], offset: have.length, limit: Math.max(1, want) });
          const p = ans?.parts?.[0];
          if (!p || typeof p.text !== 'string') throw new Error(p?.cut ? 'the part\'s text did not fit an answer' : 'the source did not serve the part\'s text');
          const at = p.offset ?? have.length;
          const cur = this.text(h);
          const add = at <= cur.length ? p.text.slice(cur.length - at) : '';
          if (at > cur.length) throw new Error('the source served text past what was asked');
          keepText(h, cur + add, (p.end ?? at + p.text.length) >= m.units);
        })().finally(() => this._more.delete(h));
        this._more.set(h, f);
      }
      await f;
      this._tell([h]);
      if (this.text(h).length <= have.length && !this.done(h)) return this.text(h); // no progress: stop asking
    }
  }
}

/**
 * @param {object} source  a TraceSource
 * @returns {object} the same reads, a PartStore (`store`), `whole`, `bodyRange`, `inner`
 */
export function cachedSource(source) {
  const store = new PartStore(source);
  const calls = new Map(); // n → Promise<Call>
  const bodies = new Map();
  const src = {
    inner: source,
    store,
    get caps() { return source.caps; },
    async head() { const h = await source.head(); if (h?.limits) store.limits = { ...store.limits, ...h.limits }; return h; },
    calls: (req) => source.calls(req),
    call: (req) => source.call(req),
    parts: (req) => source.parts(req),
    body: (req) => source.body(req),
    steps: (req) => source.steps(req),
    search: (req) => source.search(req),
    findings: (req) => source.findings(req),
    analyses: (req) => source.analyses(req),
    analyse: (req) => source.analyse(req),
    analysis: (req) => source.analysis(req),
    ...(typeof source.stopAnalysis === 'function' ? { stopAnalysis: (req) => source.stopAnalysis(req) } : {}), // rev. 3
    /** A call with its whole recipe: every page read and merged. */
    whole(n) {
      let p = calls.get(n);
      if (p) return p;
      p = (async () => {
        const first = await source.call({ n });
        const recipe = [...(first.request?.recipe || [])];
        let next = first.request?.next ?? null;
        for (let guard = 0; next !== null && guard < 1000; guard++) {
          const page = await source.call({ n, from: next });
          recipe.push(...(page.request?.recipe || []));
          next = page.request?.next ?? null;
        }
        const out = { ...first, request: { ...first.request, recipe, from: 0, next: null } };
        if (first.upstream) out.upstream = first.upstream; // its first page: read with bodyRange
        if (out.status === 'running') calls.delete(n);
        return out;
      })();
      calls.set(n, p);
      p.catch(() => calls.delete(n));
      return p;
    },
    /** A body range, kept (the last 32). */
    bodyRange(req) {
      const k = `${req.n}/${req.wire || 'client'}/${req.offset || 0}/${req.limit || 0}`;
      let p = bodies.get(k);
      if (!p) {
        p = source.body(req);
        bodies.set(k, p);
        p.catch(() => bodies.delete(k));
        if (bodies.size > 32) bodies.delete(bodies.keys().next().value);
      }
      return p;
    },
    /** Forget what may have changed: calls still running, and (all) when the trajectory moved on. */
    forget(all = false) { if (all) calls.clear(); else for (const [n, p] of calls) p.then((c) => { if (c.status === 'running') calls.delete(n); }, () => {}); },
  };
  if (typeof source.watch === 'function') src.watch = (cb) => source.watch(cb);
  return src;
}
