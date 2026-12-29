/**
 * agent-several-rows.js — the tiles of a start on several tiles on xbin's
 * approval sheet (/vendor/agent-several-rows.js, D441;
 * docs/protocol/delegation.md §A start on several tiles): a row for each
 * with its tick, why it is needed, who else can change it and whether
 * another agent works there now. Every one starts ticked. One taken away is
 * left out: xbind draws the start again for the tiles left (who the home
 * question asks about, what may run), and the sheet shows that. It stays out
 * when the sheet is put away and opened again, as long as the page is. Allow
 * waits until every row was on screen, and for that answer.
 *
 *   SeveralStart   the sheet's controller: which are ticked, which were on
 *                  screen, the start as drawn again
 *   planTiles      the same rows in a plan's review, without ticks
 *   tilesRow(req)  the tiles named in one row, for a message to such a session
 */
import { html, nothing } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import '/vendor/bx-tile-icon.js';
import { shown, quoted } from '/vendor/agent-shown.js';
import { SET, isSet, setTiles, setRows, setBody, ticked, leftOut, trustOf } from '/vendor/agent-several-words.js';
import { shortNames } from '/vendor/several.js';

const bases = (req) => trustOf(req).map((q) => q.basis).join('\n');

/**
 * RowsSeen: which of a host's rows were on screen — both ends of each (its
 * [data-see] parts, in an element that says its data-row-key), inside
 * whatever scrolls around them. all(keys): every one was.
 */
export class RowsSeen {
  constructor(host) { this.host = host; this.keys = new Set(); this.reset(); host.addController(this); }
  reset() { this.keys = new Set(); this._ends = new Map(); this.hostDisconnected(); }
  hostDisconnected() { this._io?.disconnect(); this._io = null; this._parts = new Map(); }
  all(keys) { return keys.every((k) => this.keys.has(k)); }
  hostUpdated() {
    const els = [...this.host.renderRoot.querySelectorAll('[data-row-key] [data-see]')].filter((el) => !this._parts.has(el));
    if (!els.length) return;
    this._io ||= new IntersectionObserver((es) => {
      const n = this.keys.size;
      for (const e of es) {
        if (!e.isIntersecting || e.intersectionRatio < 0.9) continue;
        const key = this._parts.get(e.target), ends = this._ends.get(key) || new Set();
        ends.add(e.target.dataset.see); this._ends.set(key, ends);
        this._io.unobserve(e.target);
        if (ends.size === 2) this.keys.add(key);
      }
      if (this.keys.size !== n) this.host.requestUpdate();
    }, { threshold: [0.9] });
    for (const el of els) { this._parts.set(el, el.closest('[data-row-key]').dataset.rowKey); this._io.observe(el); }
  }
}

// what its person took out of a start they haven't decided, by request
const taken = new Map();

export class SeveralStart {
  /** host: the sheet ({request, store}); changed(drawn, asks): the start was drawn again (asks: the tiles it asks trust for aren't the same). */
  constructor(host, changed) {
    this.host = host; this.changed = changed; this.seen = new RowsSeen(host); this.reset();
  }

  /** reset(): another request, or the same one shown again — without what was taken out of it before. */
  reset() {
    this.off = { ...(this.on && taken.get(this.host.request.id)) }; this.drawn = null; this.drawing = 0; this.err = ''; this.seen.reset();
    if (Object.values(this.off).some(Boolean)) this._draw({});
  }

  /** decided(): the request is no longer open: nothing of it is kept. */
  decided() { taken.delete(this.host.request?.id); }

  /** on: the sheet's request is a start on several tiles. */
  get on() { return !!this.host.request && this.host.request.kind === 'session' && isSet(this.host.request); }
  /** req: the start as the sheet shows it — drawn again once a tile was taken out. */
  get req() { return this.drawn || this.host.request; }
  /** count(continuing): how many tiles are ticked. */
  count(continuing) { return ticked(this.host.request, this.off, continuing).length; }

  /** waits(): why Allow can't yet ('' it can): a row that wasn't on screen, or the start being drawn again. */
  waits() {
    if (!this.on) return '';
    if (this.drawing) return SET.drawing;
    return this.seen.all(setTiles(this.host.request)) ? '' : SET.unseen;
  }

  /** body(b, continuing): what Allow says of the tiles. */
  body(b, continuing) { return this.on ? setBody(this.req, b, { from: this.host.request, off: this.off, continuing }) : b; }

  hostDisconnected() { this._io?.disconnect(); this._io = null; this._parts = new Map(); }

  tick(tile, on, continuing) {
    const was = this.off;
    this.off = { ...this.off, [tile]: !on };
    return this._draw(was, continuing);
  }

  // the start as it is without the tiles that are off; was: what is off again where it can't be drawn
  async _draw(was, continuing) {
    this.err = '';
    taken.set(this.host.request.id, this.off);
    const from = this.host.request, tiles = ticked(from, this.off, continuing), asked = (this._asked = (this._asked || 0) + 1);
    this.drawing = asked; this.host.requestUpdate();
    const all = tiles.length === setTiles(from).length;
    const r = all ? { ok: true, request: null } : await this.host.store.requestOn(from.id, tiles);
    if (asked !== this.drawing || this.host.request !== from) return; // (another tick since, another request)
    this.drawing = 0;
    if (r.ok) {
      const before = bases(this.req);
      this.drawn = r.request;
      this.changed(this.req, bases(this.req) !== before);
    } else { this.off = was; taken.set(from.id, was); this.err = r.error; }
    this.host.requestUpdate();
  }

  /** rows(continuing): the fieldset. */
  rows(continuing) {
    const rows = setRows(this.host.request, this.off, continuing);
    return html`<h3>${SET.legend}</h3><fieldset class="tiles" data-tiles aria-label=${SET.legend}>
        ${rows.map((r) => html`<label class="tl ${r.on ? '' : 'off'}" data-tile=${r.tile} data-row-key=${r.tile}>
          <input type="checkbox" .checked=${r.on} ?disabled=${r.locked} @change=${(e) => this.tick(r.tile, e.target.checked, continuing)}>${rowText(r)}</label>`)}
      </fieldset>
      ${this.err ? html`<div class="banner bad" role="alert" data-tiles-err><bx-icon name="error"></bx-icon><span>${this.err}</span></div>` : nothing}`;
  }

  /** told(): xbind's line of what was left out, under the brief it ends (nothing: none is). */
  told() {
    const l = leftOut(this.req);
    return l ? html`<div class="small" data-left-out><span class="muted">${SET.adds}</span> ${l.line}</div>` : nothing;
  }
}

/** rowText(r): a row's words — the path and the agent's reason with what is hidden in them shown, the reason quoted: beside it stand xbin's own. */
export const rowText = (r) => html`<span class="tt"><span class="tn" data-see="name"><bx-tile-icon tile=${r.tile} size="16"><i class="noicon"></i></bx-tile-icon><span class="tp"><span class="muted">${shown(r.tile.slice(0, r.tile.lastIndexOf('/') + 1))}</span><b>${shown(r.tile.slice(r.tile.lastIndexOf('/') + 1))}</b></span>
    ${r.facts.map((f) => html`<span class="chip" data-fact=${f.key} data-tip=${f.tip || nothing}>${f.text}</span>`)}</span>
    <span class="tr small ${r.reason ? 'muted' : ''}" data-see="why">${quoted(r.reason)}</span></span>`;

/** planTiles(req, n): the tiles of line n of a plan, a start on several — read, not ticked: the line is taken or left whole. */
export const planTiles = (req, n) => html`<dt>${SET.legend}</dt><dd><div class="tiles" data-tiles>${setRows(req).map((r) => html`<div class="tl" data-tile=${r.tile} data-row-key=${`${n}:${r.tile}`}>${rowText(r)}</div>`)}</div></dd>`;
/** planKeys(req, n): what RowsSeen has to have seen of it. */
export const planKeys = (req, n) => (isSet(req) ? setTiles(req).map((t) => `${n}:${t}`) : []);

/** tilesRow(req): "Tiles" and each by its short name. */
export const tilesRow = (req) => {
  const names = shortNames(setTiles(req));
  return html`<dt>${SET.legend}</dt><dd data-row="tiles"><span class="chips">${[...names].map(([t, n]) => html`<span class="chip" data-tile=${t} data-tip=${n === t ? nothing : t}><bx-tile-icon tile=${t} size="14"></bx-tile-icon>${n}</span>`)}</span></dd>`;
};

/** severalCss: the rows' look (a string: the sheet's stylesheet takes it). */
export const severalCssText = `
  .sv { container-type: inline-size; }
  .svg { display: grid; grid-template-columns: minmax(0, 1fr); gap: 10px 16px; }
  .svg section { display: flex; flex-direction: column; gap: 4px; min-width: 0; }
  .svg .told .brief { max-height: 130px; margin: 0; }
  @container (min-width: 760px) { /* beside each other: what it is to do, and where */
    .svg { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); }
    .svg .told .brief { flex: 1 1 130px; max-height: 40vh; min-height: 130px; } /* (beside many tiles no higher than the screen: it scrolls) */
  }
  .tiles { display: flex; flex-direction: column; margin: 0; padding: 0; min-width: 0; border: 1px solid var(--bx-border, #33353F); border-radius: var(--bx-radius, 2px); }
  .tl { display: flex; gap: 8px; align-items: flex-start; padding: 5px 8px; }
  label.tl { cursor: pointer; }
  .tl + .tl { border-top: 1px solid var(--bx-border, #33353F); }
  .tl input { margin-top: 3px; flex: none; }
  .tl .tt { flex: 1; min-width: 0; display: flex; flex-direction: column; }
  .tl .tn { display: flex; gap: 2px 6px; align-items: center; flex-wrap: wrap; }
  .tl .tr { overflow-wrap: anywhere; min-height: 1px; }
  .tl bx-tile-icon { width: 16px; height: 16px; flex: none; }
  .tl .noicon { display: block; width: 16px; height: 16px; flex: none; } /* (a tile a plan is to make has none yet: its place stays) */
  .tl .tp { overflow-wrap: anywhere; }
  .tl.off .tp { text-decoration: line-through; color: var(--bx-muted, #A3A6B6); }
  .chip bx-tile-icon { margin-right: 4px; vertical-align: -2px; }
`;
