/**
 * <bx-tiles-deleted> — the admin console's runtime → deleted tiles tab
 * (D351, D352; tiles/admin/tabs/deleted.js hosts it), and xbind's page
 * /xbin/deleted (deleted-page.js, nx-fix-b B2) for everyone else: every
 * deleted tile the viewer may see (GET /tiles/deleted scopes them), newest
 * first — its tile, who deleted it and when, its wipe
 * as a date and a countdown, its state (scheduled; waiting its 24 hours
 * after a start that found it overdue; wiping, with the working mark;
 * failed, with why) — and the acts on each:
 *
 *   Restore    in place, at once; then the bindings and grants the delete
 *              unbound that the person may re-apply, as a checklist every
 *              row of which is ticked, one button to re-apply them (each
 *              through POST /bindings or /grants as the person driving the
 *              console or the page); what only an admin may, listed apart
 *   Download…  the recovery archive (an optional password with Generate,
 *              a GPG key where offered; the browser's own download)
 *   Download my data…  a person's own partition data in it (part: mine)
 *   Postpone…  the wipe, 1–30 days later (a workspace admin)
 *   Wipe now…  the very red confirmation: what is destroyed, the path typed
 *              (a workspace admin)
 *
 * Only the acts xbind allows the viewer are drawn (recordView's acts):
 * `admin` (default true: the admin console, which only an admin drives)
 * false draws no Postpone or Wipe now, and the whole tile's archive only
 * where the record says it is theirs.
 *
 * Each act's sheet is <bx-deleted-sheet> (/vendor/tiles-deleted-sheets.js).
 * A route this xbind doesn't have says so on its sheet (an older xbind:
 * the wipe's routes come with D352). Live: the `deleted-tiles` event (a
 * delete, restore, wipe, failure or postponement anywhere) and a tile's
 * `reload`; while a wipe runs, the list is read again every 3 s.
 *
 *   <bx-tiles-deleted .fetcher .urlOf .events .sub ?admin>
 *     fetcher(url, init) → Response; urlOf(path) → a download's URL;
 *     events(cb) → off: the host's event stream; sub: a record id to open
 *     (#deleted=<id>, the link of xbind's inbox rows about it)
 *   testApi(): {state, ids, row(id), open(id), act(id, kind), sheet(), hit}
 */
import { LitElement, html, nothing, unsafeCSS } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import { liveCssText } from '/vendor/bx-live.js';
import { tdBaseCssText, tdTableCssText } from '/vendor/tile-delete-css.js';
import '/vendor/tiles-deleted-sheets.js';
import {
  routes, answer, missingWords, recordView, dateTimeWords, untilWords, agoWords, byWords, bindingLine, grantLine, plural, sentence,
} from '/vendor/tile-delete-words.js';

export class BxTilesDeleted extends LitElement {
  static properties = {
    fetcher: { attribute: false },
    urlOf: { attribute: false },
    events: { attribute: false },
    sub: { type: String },
    admin: { type: Boolean },
    _recs: { state: true },     // null while loading
    _unread: { state: true },
    _st: { state: true },       // loading | ready | missing | failed
    _err: { state: true },
    _open: { state: true },
    _hit: { state: true },
    _busy: { state: true },     // the record a restore runs on
    _sheet: { state: true },    // {kind, rec, offer?}
    _note: { state: true },     // a sheet's outcome, one line
    _now: { state: true },
  };

  static styles = [unsafeCSS(liveCssText), unsafeCSS(tdBaseCssText), unsafeCSS(tdTableCssText)];

  constructor() {
    super();
    this.fetcher = (u, i) => fetch(u, i);
    this.urlOf = (u) => u;
    this.events = null;
    this.sub = '';
    this.admin = true;
    this._recs = null;
    this._unread = {};
    this._st = 'loading';
    this._err = '';
    this._open = new Set();
    this._hit = '';
    this._busy = '';
    this._sheet = null;
    this._note = null;
    this._now = Date.now();
    this._timer = 0;
    this._poll = 0;
    this._landed = '';
  }

  connectedCallback() {
    super.connectedCallback();
    this.load();
    this._off = this.events?.((e) => {
      if (e?.type === 'deleted-tiles') this.#soon();
      else if (e?.type === 'reload' && e.component && (this._recs ?? []).some((r) => r.tile === e.component)) this.#soon();
    }) ?? null;
    this._tick = setInterval(() => { this._now = Date.now(); }, 60000); // the countdowns
  }
  disconnectedCallback() {
    super.disconnectedCallback();
    this._off?.();
    clearInterval(this._tick);
    clearTimeout(this._timer);
    clearTimeout(this._poll);
  }
  #soon() { clearTimeout(this._timer); this._timer = setTimeout(() => this.load(), 200); }

  async load() {
    try {
      const a = await answer(await this.fetcher(routes.list));
      if (a.missing) { this._st = 'missing'; this._recs = []; return; }
      if (!a.ok) { this._st = 'failed'; this._err = a.error; return; }
      this._recs = a.data?.deleted ?? [];
      this._unread = a.data?.unreadable ?? {};
      this._st = 'ready';
      this._err = '';
    } catch {
      this._st = this._recs ? 'ready' : 'failed';
      this._err = 'xbind could not be reached.';
    }
    this._now = Date.now();
    clearTimeout(this._poll);
    if ((this._recs ?? []).some((r) => r.state === 'deleting' || r.state === 'restoring' || r.wipe?.state === 'wiping')) this._poll = setTimeout(() => this.load(), 3000);
    this.#land();
  }

  // the record a link names (#deleted=<id>): opened, marked, in view — once per id
  #land() {
    const id = this.sub || '';
    if (!id || id === this._landed || !this._recs) return;
    this._landed = id;
    if (!this._recs.some((r) => r.id === id)) { this._note = { level: 'warn', text: 'The deleted tile in this link is no longer held: it was restored or wiped.' }; return; }
    this._open = new Set([...this._open, id]);
    this._hit = id;
    this.updateComplete.then(() => this.renderRoot.querySelector(`tr[data-rec="${CSS.escape(id)}"]`)?.scrollIntoView({ block: 'center' }));
  }
  updated(ch) { if (ch.has('sub')) this.#land(); }

  #toggle(id) { const s = new Set(this._open); s.has(id) ? s.delete(id) : s.add(id); this._open = s; }

  async #restore(rec) {
    this._busy = rec.id;
    this._note = null;
    try {
      const a = await answer(await this.fetcher(routes.restore(rec.id), { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' }));
      if (a.ok) this._sheet = { kind: 'restored', rec, offer: a.data };
      else this._note = { level: 'error', text: a.missing ? missingWords('restore') : `${rec.tile} wasn’t restored: ${a.error}` };
    } catch { this._note = { level: 'error', text: 'xbind could not be reached: nothing was restored.' }; }
    this._busy = '';
    this.load();
  }

  #closed(e) {
    const { kind, done } = e.detail ?? {}, rec = this._sheet?.rec;
    this._sheet = null;
    if (done && rec) {
      const text = kind === 'wipe' ? `${rec.tile}: the wipe runs now.` : kind === 'postpone' ? `${rec.tile}: the wipe is postponed.`
        : kind === 'restored' ? `${rec.tile} is restored.` : '';
      if (text) this._note = { level: 'ok', text };
    }
    this.load();
  }

  render() {
    // (the host says what this is: the console's tab its own line)
    return html`${this._note ? html`<p class="note ${this._note.level}" role=${this._note.level === 'error' ? 'alert' : 'status'} data-note>
        <bx-icon name=${this._note.level === 'ok' ? 'ok' : this._note.level === 'error' ? 'error' : 'warning'}></bx-icon><span>${this._note.text}</span></p>` : nothing}
      ${this._st === 'loading' ? this.#skeleton()
        : this._st === 'missing' ? html`<p class="note" data-missing><bx-icon name="info"></bx-icon><span>${missingWords('list')}</span></p>`
        : this._st === 'failed' ? html`<p class="err" role="alert"><bx-icon name="error"></bx-icon><span>${this._err}</span></p>`
        : this.#table()}
      ${this._sheet ? html`<bx-deleted-sheet kind=${this._sheet.kind} .rec=${this._sheet.rec} .offer=${this._sheet.offer} .fetcher=${this.fetcher} .urlOf=${this.urlOf} ?mine=${!!this._sheet.mine}
        @bx-deleted-sheet-close=${(e) => this.#closed(e)}></bx-deleted-sheet>` : nothing}`;
  }

  #skeleton() {
    return html`<table aria-busy="true"><tr><th></th><th>tile</th><th>deleted</th><th>wipe</th><th>state</th><th></th></tr>
      ${[0, 1, 2].map(() => html`<tr><td></td><td colspan="5"><div class="skel"><i></i></div></td></tr>`)}</table>`;
  }

  #table() {
    const recs = this._recs ?? [], bad = Object.entries(this._unread ?? {});
    return html`<table data-deleted>
        <tr><th></th><th>tile</th><th class="wide">deleted</th><th>wipe</th><th>state</th><th></th></tr>
        ${recs.length ? recs.map((r) => this.#row(r)) : html`<tr><td></td><td colspan="5" class="empty" data-empty>${this.admin ? 'No deleted tiles: nothing is held.' : 'No deleted tiles of yours: nothing you managed, and nothing with your data in it, is held.'}</td></tr>`}
      </table>
      ${bad.length ? html`<div class="unread"><h4>Records xbind couldn’t read</h4>
        <ul class="lines">${bad.map(([id, why]) => html`<li><bx-icon name="error"></bx-icon><span><span class="mono">${id}</span> ${why}</span></li>`)}</ul></div>` : nothing}`;
  }

  #row(r) {
    const v = recordView(r, this._now, { admin: this.admin }), open = this._open.has(r.id), busy = this._busy === r.id;
    const at = v.wipeAt;
    // the working mark on the cell that names the tile (on a <tr> its line would be a cell of its own)
    return html`<tr class="rec ${this._hit === r.id ? 'hit' : ''}" data-rec=${r.id} data-tile=${r.tile} data-state=${v.state}>
        <td><button class="caret" aria-expanded=${open ? 'true' : 'false'} aria-label=${`details of ${r.tile}`} @click=${() => this.#toggle(r.id)}>
          <bx-icon name=${open ? 'caret-down' : 'caret-right'}></bx-icon></button></td>
        <td class="tile mono ${v.working ? 'bx-working' : ''}">${r.tile}</td>
        <td class="wide"><span class="when"><span>${r.mine ? 'your data is in it' : byWords(r.by)}</span><span class="rel" title=${dateTimeWords(r.committed || r.at)}>${agoWords(r.committed || r.at, this._now)}</span></span></td>
        <td data-wipe-at=${at}><span class="when ${v.tone === 'warn' ? 'soon' : ''}"><span>${dateTimeWords(at)}</span><span class="rel" data-countdown>${untilWords(at, this._now)}</span></span></td>
        <td><span class="state ${v.tone}" data-state-word>${v.tone === 'danger' ? html`<bx-icon name="error"></bx-icon>` : v.tone === 'warn' ? html`<bx-icon name="clock"></bx-icon>` : nothing}${v.word}</span>
          ${v.tone === 'danger' ? html`<div class="detail danger-t" data-why>${v.detail}</div>` : nothing}</td>
        <td class="acts">
          ${this.admin || v.acts.restore ? html`<button class="quiet" data-act="restore" ?disabled=${!v.acts.restore || busy} @click=${() => this.#restore(r)}><bx-icon name="refresh"></bx-icon>${busy ? 'Restoring…' : 'Restore'}</button>` : nothing}
          ${this.admin || v.acts.archive ? html`<button class="quiet" data-act="archive" ?disabled=${!v.acts.archive || busy} @click=${() => { this._sheet = { kind: 'archive', rec: r }; }}><bx-icon name="download"></bx-icon>Download…</button>` : nothing}
          ${!this.admin && v.acts.mine ? html`<button class="quiet" data-act="mine" ?disabled=${busy} @click=${() => { this._sheet = { kind: 'archive', rec: r, mine: true }; }}><bx-icon name="download"></bx-icon>Download my data…</button>` : nothing}
          ${this.admin ? html`<button class="quiet" data-act="postpone" ?disabled=${!v.acts.postpone || busy} @click=${() => { this._sheet = { kind: 'postpone', rec: r }; }}><bx-icon name="clock"></bx-icon>Postpone…</button>
          <button class="danger" data-act="wipe" ?disabled=${!v.acts.wipe || busy} @click=${() => { this._sheet = { kind: 'wipe', rec: r }; }}>Wipe now…</button>` : nothing}
        </td>
      </tr>
      ${open ? html`<tr class="more" data-more=${r.id}><td colspan="6">${this.#detail(r, v)}</td></tr>` : nothing}`;
  }

  #detail(r, v) {
    const u = r.unbound ?? {}, binds = (u.bindings ?? []).map(bindingLine), grants = (u.grants ?? []).map(grantLine);
    const fact = (k, val) => html`<span><span class="k">${k}</span><span>${val}</span></span>`;
    return html`<div class="facts">
        ${fact('id', html`<span class="mono">${r.id}</span>`)}
        ${fact('deleted', `${dateTimeWords(r.committed || r.at)} by ${byWords(r.by)}`)}
        ${r.owner ? fact('owner', html`<span class="mono">${r.owner}</span>`) : nothing}
        ${fact('held', plural(r.stores ?? 0, 'store'))}
        ${r.backupKeys ? fact('backup keys', String(r.backupKeys)) : nothing}
        ${r.partitions ? fact('people’s partitions', String(r.partitions)) : nothing}
        ${r.wipeNow ? fact('wipe', 'asked at once') : nothing}
      </div>
      ${v.tone === 'danger' ? nothing : html`<div class="detail">${v.detail}</div>`}
      <h4>Unbound by the delete<span class="n">${plural(binds.length, 'binding')}, ${plural(grants.length, 'grant')}</span></h4>
      ${binds.length + grants.length ? html`<ul class="lines">
        ${binds.map((b) => html`<li><bx-icon name=${b.mine ? 'plug' : 'link'}></bx-icon><span class="bind"><span class="mono">${b.consumer}</span><span class="pill">${b.slot}</span>
          <span class="arrow">bound to</span><span class="mono">${b.provider}</span>${b.route ? html`<span class="pill">${b.route}</span>` : nothing}</span></li>`)}
        ${grants.map((g) => html`<li><bx-icon name="key"></bx-icon><span class="bind"><span class="mono">${g.from}</span><span class="arrow">may use</span>
          <span class="mono">${g.target}</span><span class="pill">${g.role}</span></span></li>`)}
      </ul>` : html`<p class="muted">Nothing.</p>`}
      ${(r.kept ?? []).length ? html`<h4>Never held or wiped</h4><ul class="lines">${r.kept.map((k) => html`<li><bx-icon name="info"></bx-icon><span>${sentence(k)}</span></li>`)}</ul>` : nothing}`;
  }

  testApi() {
    const el = this;
    return {
      get state() { return el._st; },
      get ids() { return (el._recs ?? []).map((r) => r.id); },
      get tiles() { return (el._recs ?? []).map((r) => r.tile); },
      row: (id) => { const r = (el._recs ?? []).find((x) => x.id === id); return r ? { ...recordView(r, el._now, { admin: el.admin }), tile: r.tile } : null; },
      get acts() { return [...el.renderRoot.querySelectorAll('[data-act]')].map((b) => `${b.closest('tr')?.dataset.rec ?? ''}:${b.dataset.act}`); },
      get hit() { return el._hit; },
      get opened() { return [...el._open]; },
      get note() { return el._note; },
      sheet: () => el.renderRoot.querySelector('bx-deleted-sheet')?.testApi() ?? null,
      reload: () => el.load(),
    };
  }
}

customElements.define('bx-tiles-deleted', BxTilesDeleted);
