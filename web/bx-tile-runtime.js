/**
 * <bx-tile-runtime tile="apps/x"> — one tile's runtime, the tile window's
 * Runtime tool (D388; docs/elements.md, "The window is an IDE"): a process
 * manager for the tile. Top to bottom:
 *
 *   1. the bar — the range (1h, 24h, 30d), the tile's state now (running or
 *      stopped since, restarts, last request, the wake-ups in range), the
 *      requests unit (per second, minute or hour: preselected as the one
 *      whose average over the range is nearest 10; a pick is the person's);
 *   2. the charts, one cursor for all (group `runtime:<tile>`): CPU, Memory,
 *      Requests (ok and errors stacked) and their average Duration, I/O,
 *      Network, Processes — each with the tile's active time shaded and its
 *      starts, stops and wake-ups marked (/vendor/bx-chart.js);
 *   3. the processes: the tile's sandboxes and their processes as a tree
 *      (tile-runtime-procs.js); a workspace admin ends, kills, restarts and
 *      stops from it, each asked in place;
 *   4. the peers: who calls this tile, whom it calls (egress through a tile
 *      and to the internet included), with a bar scaled to each list's
 *      largest;
 *   5. the limits: <bx-limits view="section">, as the tile's settings have it.
 *
 * Data: GET /api/xbin/tiles/runtime, …/runtime/peers, …/runtime/procs;
 * POST …/runtime/kill and …/runtime/backend — every call through `.fetcher`
 * (plain fetch by default: the signed-in person). A 403 on the history says
 * who may see this and nothing else is drawn; a part that fails says so and
 * offers Retry while the others stay. Refreshed only while the element is on
 * screen and the document visible — the history every 10 s, 1 min or 5 min
 * by range, the processes every 3 s while their table is in view, the peers
 * every 30 s — keeping the cursor, the scroll and an open question; the
 * charts are the same elements throughout (their properties change).
 *
 * `.pref` — {unit?, range?}, what the person picked for this tile (the frame
 * keeps it in its window pref); a pick sends `bx-runtime-pref` (bubbles,
 * composed; detail {unit?, range}). testApi() is the harness's surface.
 */
import { LitElement, html, nothing, repeat } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import '/vendor/bx-chart.js';
import { runtimeCss } from './tile-runtime-css.js';
import { RANGES, UNITS, HIST_MS, PROCS_MS, PEERS_MS, unitFor, chartsOf, activeBand, marksOf, sumOf, peerBars, num } from './tile-runtime-model.js';
import {
  RANGE_WORDS, RANGE_TITLE, UNIT_WORDS, DENIED, causeWords, stateFacts, peerWords, failWords, count, bytes, ago, EMPTY,
} from './tile-runtime-words.js';
import { procsBody, procsGhost } from './tile-runtime-procs.js';

const plainFetch = (...a) => fetch(...a);
const p2 = (n) => String(n).padStart(2, '0');
const hms = (t) => { const d = new Date(t * 1000); return `${p2(d.getHours())}:${p2(d.getMinutes())}:${p2(d.getSeconds())}`; };
const PARTS = ['hist', 'procs', 'peers'];
const fresh = () => ({ data: null, err: null, busy: false });
// the tile icon and the limits section load on the side: a tile's runtime
// draws without them, and <bx-limits> is drawn only once it is defined
let sideMods = null;
const loadSide = () => (sideMods ??= Promise.all([import('/vendor/bx-tile-icon.js'), import('/vendor/bx-limits.js')].map((p) => p.catch(() => null))));

class BxTileRuntime extends LitElement {
  static properties = {
    tile: { type: String },
    fetcher: { attribute: false },
    pref: { attribute: false },
  };
  static styles = runtimeCss;

  constructor() {
    super();
    this.tile = '';
    this.fetcher = null;
    this.pref = null;
    this._parts = { hist: fresh(), procs: fresh(), peers: fresh() };
    this._range = null;      // the person's pick this time, else the pref's, else 1h
    this._unit = null;       // the person's pick this time, else the pref's
    this._denied = false;    // the history answered 403
    this._folded = new Set();
    this._ask = null;
    this._sent = new Map();
    this._t = {};            // the parts' timers
    this._at = {};           // when each part last answered, ms
    this._gen = { hist: 0, procs: 0, peers: 0 };
    this._onScreen = true; this._treeIn = false;
    this._charts = [];       // [{id, heading, series, ceiling}], made again only when the data or the unit change
    this._chartsKey = null;
    this._vis = () => this._wake();
  }

  get _procs() { return this._parts.procs; }
  get _fetch() { return this.fetcher ?? plainFetch; }
  get range() { return this._range || (RANGES.includes(this.pref?.range) ? this.pref.range : '1h'); }
  get unit() { return unitFor(this._parts.hist.data, this._unit || this.pref?.unit); }

  connectedCallback() {
    super.connectedCallback();
    loadSide().then(() => { this._side = true; this.requestUpdate(); });
    document.addEventListener('visibilitychange', this._vis);
    if (typeof IntersectionObserver === 'function') {
      this._io = new IntersectionObserver((es) => {
        for (const e of es) {
          if (e.target === this) this._onScreen = e.isIntersecting;
          else this._treeIn = e.isIntersecting;
        }
        this._wake();
      });
      this._io.observe(this);
    } else this._treeIn = true;
    if (this.tile) this._loadAll();
  }

  disconnectedCallback() {
    super.disconnectedCallback();
    document.removeEventListener('visibilitychange', this._vis);
    this._io?.disconnect(); this._io = null; this._treeEl = null;
    for (const p of PARTS) { clearTimeout(this._t[p]); this._t[p] = 0; }
  }

  updated(changed) {
    if (changed.has('tile') && changed.get('tile') !== undefined && this.isConnected) {
      this._parts = { hist: fresh(), procs: fresh(), peers: fresh() };
      this._denied = false; this._at = {}; this._sent.clear(); this._ask = null;
      this._loadAll();
    }
    // the processes' table: observed once it is there
    const t = this.renderRoot.querySelector('section.procs');
    if (t && t !== this._treeEl && this._io) { if (this._treeEl) this._io.unobserve(this._treeEl); this._treeEl = t; this._io.observe(t); }
  }

  // ---- loading and refreshing ----
  _live(part) {
    if (!this.isConnected || this._denied || !this.tile) return false;
    if (typeof document !== 'undefined' && document.hidden) return false;
    if (!this._onScreen) return false;
    return part !== 'procs' || this._treeIn;
  }
  _every(part) { return part === 'hist' ? HIST_MS[this.range] : part === 'procs' ? PROCS_MS : PEERS_MS; }
  _arm(part) {
    clearTimeout(this._t[part]); this._t[part] = 0;
    if (!this._live(part) || this._parts[part].busy) return;
    const due = (this._at[part] || 0) + this._every(part) - Date.now();
    this._t[part] = setTimeout(() => this._load(part), Math.max(0, due));
  }
  // visible again, or the tree came into view: what is due is read now
  _wake() { for (const p of PARTS) this._arm(p); }

  _loadAll() {
    this._load('hist').then(() => { if (!this._denied) { this._load('procs'); this._load('peers'); } });
  }

  async _get(path) {
    let r;
    try { r = await this._fetch(`/api/xbin/${path}`, { headers: { Accept: 'application/json' } }); } catch (e) { throw { message: e?.message || 'no answer' }; }
    if (!r.ok) {
      let said = '';
      try { said = (await r.json())?.error || ''; } catch { /* not JSON */ }
      throw { status: r.status, said };
    }
    return r.json();
  }

  async _post(path, body) {
    try {
      const r = await this._fetch(`/api/xbin/${path}`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
      let data = null;
      try { data = await r.json(); } catch { /* not JSON */ }
      if (r.ok) return { ok: true, data };
      // a refusal: {error, refusal, docs, stop?} — its words, and the stop it offers instead
      const stop = data?.stop && typeof data.stop === 'object' ? data.stop : null;
      return { ok: false, err: { status: r.status, said: data?.error || '', refusal: data?.refusal || '' }, stop };
    } catch (e) {
      return { ok: false, err: { message: e?.message || 'no answer' } };
    }
  }

  // _load(part): one read of a part; an answer for a range no longer shown
  // is dropped. The part keeps what it had until the answer comes.
  async _load(part) {
    const st = this._parts[part];
    clearTimeout(this._t[part]); this._t[part] = 0;
    const gen = ++this._gen[part];
    const range = this.range, q = `tile=${encodeURIComponent(this.tile)}`;
    const path = part === 'hist' ? `tiles/runtime?${q}&range=${range}` : part === 'peers' ? `tiles/runtime/peers?${q}&range=${range}` : `tiles/runtime/procs?${q}`;
    st.busy = true;
    this.requestUpdate();
    try {
      const data = await this._get(path);
      if (gen !== this._gen[part]) return;
      this._parts[part] = { data, err: null, busy: false };
    } catch (err) {
      if (gen !== this._gen[part]) return;
      if (part === 'hist' && err?.status === 403) this._denied = true;
      this._parts[part] = { data: st.data, err, busy: false };
    }
    this._at[part] = Date.now();
    this.requestUpdate();
    this._arm(part);
  }

  // ---- the person's picks ----
  _setRange(r) {
    if (r === this.range) return;
    this._range = r;
    this._say();
    this._load('hist');
    this._load('peers');
  }
  _setUnit(u) {
    if (u === this.unit && this._unit === u) return;
    this._unit = u;
    this._say();
    this.requestUpdate();
  }
  _say() {
    const unit = this._unit || (UNITS.includes(this.pref?.unit) ? this.pref.unit : undefined);
    const detail = { ...(unit ? { unit } : {}), range: this.range };
    this.dispatchEvent(new CustomEvent('bx-runtime-pref', { bubbles: true, composed: true, detail }));
  }

  // ---- drawing ----
  render() {
    if (this._denied) return html`<div class="root"><p class="denied" role="note">${DENIED}</p></div>`;
    return html`<div class="root">
      ${this._bar()}
      <section class="charts-s" aria-label="use over time">${this._chartsTpl()}</section>
      <section class="procs" aria-label="processes">
        <div class="sh"><h2>Processes</h2>${this._procsFacts()}</div>
        ${this._partTpl('procs', () => procsBody(this), procsGhost)}
      </section>
      <section class="peers-s" aria-label="peers">
        <div class="sh"><h2>Peers</h2></div>
        ${this._partTpl('peers', () => this._peersTpl(), () => this._peersGhost())}
      </section>
      <section class="last limits-s" aria-label="limits">
        <div class="sh"><h2>Limits</h2></div>
        <div class="limits">${(this._parts.hist.data || this._parts.hist.err) && this._side // defined first: it reads its .fetcher as it connects
          ? html`<bx-limits view="section" tile=${this.tile} .fetcher=${this.fetcher || undefined}></bx-limits>`
          : html`<div class="grow" style="margin:0"><span class="ghost"></span></div>`}</div>
      </section>
    </div>`;
  }

  // a part: its body, its grey shape before the first answer, or its failure
  _partTpl(part, body, ghost) {
    const st = this._parts[part];
    const fail = st.err ? html`<div class="fail" role="alert" data-part=${part}><span><bx-icon name="error"></bx-icon> ${failWords(part, st.err)}</span>
      <button class="retry" @click=${() => this._load(part)} ?disabled=${st.busy}>Retry</button></div>` : nothing;
    if (st.data) return html`${fail}${body()}`;
    if (st.err) return fail;
    return ghost();
  }

  _bar() {
    const h = this._parts.hist;
    const d = h.data;
    const seg = (list, cur, words, on, label, title) => html`<span class="seg" role="group" aria-label=${label}>${list.map((v) => html`<button aria-pressed=${v === cur ? 'true' : 'false'}
        title=${title?.[v] || nothing} data-v=${v} @click=${() => on(v)}>${words[v]}</button>`)}</span>`;
    const facts = d ? stateFacts(d.state, this._now(), { wakes: sumOf(d, 'wakes') ?? undefined, since: num(d.since) ?? undefined, t0: num(d.t0) ?? undefined }) : null;
    return html`<div class=${`bar${h.busy && h.data ? ' bx-working' : ''}`}>
      ${seg(RANGES, this.range, RANGE_WORDS, (r) => this._setRange(r), 'range', RANGE_TITLE)}
      ${facts ? html`<span class="bx-facts wrap state">${facts.map((f) => html`<span class=${`st${f.tone ? ` ${f.tone}` : ''}`} title=${f.title || nothing}>${f.text}</span>`)}</span>`
        : h.err ? html`<span class="bx-facts"></span>` : html`<span class="bx-facts"><span class="ghost" style="width:180px;height:14px"></span><span class="ghost" style="width:90px;height:14px"></span></span>`}
      ${seg(UNITS, this.unit, UNIT_WORDS, (u) => this._setUnit(u), 'requests per')}
    </div>`;
  }

  _chartsTpl() {
    const h = this._parts.hist;
    if (!h.data) {
      if (h.err) return this._partTpl('hist', () => nothing, () => nothing);
      return html`<div class="charts">${[0, 1, 2, 3, 4, 5, 6].map(() => html`<div class="gchart"><span class="ghost gh"></span><span class="ghost gp"></span></div>`)}</div>`;
    }
    // made again only when what they are made of changed: the series and
    // bands with the history or the unit, the marks' words with the peers' names
    const d = h.data, unit = this.unit, peers = this._parts.peers.data;
    if (this._chartsKey?.d !== d || this._chartsKey?.unit !== unit) {
      const bandVals = activeBand(d);
      this._charts = chartsOf(d, unit);
      this._bands = bandVals ? [{ values: bandVals, label: 'active' }] : [];
    }
    if (this._chartsKey?.d !== d || this._chartsKey?.peers !== peers) {
      const names = new Map();
      for (const list of [peers?.in, peers?.out]) for (const r of list || []) if (r?.peer && r.name) names.set(r.peer, r.name);
      const nameOf = (k) => names.get(k) || (k.includes('/') ? k.slice(k.lastIndexOf('/') + 1) : k);
      this._marks = marksOf(d, (m) => causeWords(m, nameOf));
    }
    this._chartsKey = { d, unit, peers };
    const group = `runtime:${this.tile}`;
    const t0 = num(d.t0) ?? 0, step = num(d.step) ?? 1;
    return html`${this._partTpl('hist', () => nothing, () => nothing)}<div class="charts">${repeat(this._charts, (c) => c.id, (c) => html`<bx-chart data-chart=${c.id}
        .group=${group} .heading=${c.heading} .t0=${t0} .step=${step} .series=${c.series} .bands=${this._bands} .marks=${this._marks} .ceiling=${c.ceiling}></bx-chart>`)}</div>`;
  }

  // xbind's clock now: the history's `now`, moved on by the time since it
  // came (a browser's clock may be off; the answers' times are xbind's)
  _now() {
    const d = this._parts.hist.data;
    const n = num(d?.now);
    return n === null ? Date.now() / 1000 : n + (Date.now() - (this._at.hist || Date.now())) / 1000;
  }

  _procsFacts() {
    const d = this._procs.data;
    if (!d) return nothing;
    const n = (d.sandboxes || []).length;
    const at = num(d.at);
    return html`<span class="bx-facts meta"><span>${n === 1 ? '1 sandbox' : `${n} sandboxes`}</span>${at !== null ? html`<span title="when xbind read them">as of ${hms(at)}</span>` : nothing}</span>`;
  }

  _peersGhost() {
    const list = () => html`<div><h3><span class="ghost" style="display:inline-block;width:120px;height:14px"></span></h3>${[0, 1, 2, 3].map(() => html`<div class="grow" style="margin:0"><span class="ghost"></span></div>`)}</div>`;
    return html`<div class="peers">${list()}${list()}</div>`;
  }

  _peersTpl() {
    const d = this._parts.peers.data;
    const now = this._now();
    const list = (title, rows, empty, dir) => {
      const bars = peerBars(rows);
      return html`<div class="plist" data-dir=${dir}><h3>${title}</h3>${!bars.length ? html`<div class="empty">${empty}</div>` : html`<table aria-label=${title}>
        <thead><tr><th class="l" scope="col">Peer</th><th scope="col" title="requests, or connections for egress">Requests</th><th scope="col" title="5xx answers, or denied connections for egress">Errors</th>
          <th scope="col">Bytes</th><th class="wide" scope="col">Last</th></tr></thead>
        <tbody>${bars.map((r) => this._peerRow(r, now))}</tbody></table>`}</div>`;
    };
    return html`<div class="peers">${list('Calls this tile', d.in, EMPTY.in, 'in')}${list('This tile calls', d.out, EMPTY.out, 'out')}</div>`;
  }

  _peerRow(r, now) {
    const w = peerWords(r);
    const egress = r.kind === 'egress';
    const n = egress ? num(r.conns) ?? num(r.req) : num(r.req);
    const bad = egress ? num(r.denied) : num(r.err);
    const glyph = html`<bx-icon name=${w.icon}></bx-icon>`;
    const seen = num(r.last) !== null ? `last seen ${ago(r.last, now)}` : 'not seen';
    return html`<tr data-peer=${r.hidden ? '(hidden)' : r.peer} title=${seen}>
      <td class="nm l"><div class="nmw" title=${w.title}>${w.tile ? html`<bx-tile-icon tile=${w.tile} size="16">${glyph}</bx-tile-icon>` : glyph}<span class="nt">${w.label}</span>${egress ? html`<span class="tag" title="network through it, not its API">egress</span>` : nothing}</div>
        <span class="pbar" aria-hidden="true"><i style=${`width:${(r.share * 100).toFixed(1)}%`}></i></span></td>
      <td title=${egress ? 'connections' : 'requests'}>${count(n)}${egress ? html`<span class="meta wide"> conn</span>` : nothing}</td>
      <td>${bad > 0 ? html`<span class="bad" title=${egress ? 'connections denied' : 'answers 500 and up'}>${count(bad)}${egress ? html`<span class="wide"> denied</span>` : nothing}</span>` : nothing}</td>
      <td>${num(r.bytes) !== null ? bytes(r.bytes) : '—'}</td>
      <td class="meta wide" title=${num(r.last) !== null ? new Date(r.last * 1000).toLocaleString() : nothing}>${num(r.last) !== null ? ago(r.last, now) : '—'}</td>
    </tr>`;
  }

  // the harness's surface (hack/ui-harness): what is drawn, by part
  testApi() {
    const root = this.renderRoot;
    return {
      get denied() { return !!root.querySelector('.denied'); },
      range: this.range, unit: this.unit,
      parts: Object.fromEntries(PARTS.map((p) => [p, { loaded: !!this._parts[p].data, failed: root.querySelector(`.fail[data-part="${p}"]`)?.textContent.replace(/\s+/g, ' ').trim() || '' }])),
      charts: [...root.querySelectorAll('bx-chart')].map((c) => c.dataset.chart),
      // the answers drawn now, as the routes gave them (null before the first)
      answers: Object.fromEntries(PARTS.map((p) => [p, this._parts[p].data])),
      retry: (p) => root.querySelector(`.fail[data-part="${p}"] button.retry`)?.click(),
      refresh: (p) => this._load(p), // a part read again now, as its timer would
    };
  }
}

if (!customElements.get('bx-tile-runtime')) customElements.define('bx-tile-runtime', BxTileRuntime);
