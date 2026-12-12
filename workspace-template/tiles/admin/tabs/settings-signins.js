/**
 * <bx-admin-signins> — the admin console's "Sign-ins for private
 * repositories", under the hosts imports may reach in workspace → settings
 * → Imported tiles (D296, ui-2.md §3; docs/imported-tiles.md "Private
 * repositories"):
 *  - the workspace's sign-ins (GET /imports/signins: an admin reads them) —
 *    where each serves (a host, or a host and a path), its kind, who made it
 *    and when — each with Remove, an ssh key's with Show key (the key box:
 *    the public key to add at the host, its type, the host's keys);
 *  - Add a sign-in: Where, Kind (Token, SSH key), then the fields of the
 *    import dialogs' form (<bx-import-signin> mode workspace), one act;
 *  - below, collapsed: the tiles' own sign-ins (GET /imports/signins?all=1
 *    names them for an admin; an xbind that doesn't answers the workspace's
 *    alone, and the list isn't drawn), so an admin sees and revokes them;
 *  - a sign-in whose secret is gone (`lost`, `broken`): its sentence, and
 *    Remove alone;
 *  - the vault sealed or not set up: the list stays (metadata), the
 *    sentence says why nothing can be added, and Add is off with the
 *    reason as its title.
 * Drawn only when this xbind ships the words (/vendor/import-signin.js) and
 * answers GET /imports/signins: an xbind without sign-ins draws nothing.
 */
import { LitElement, html, css, nothing } from 'lit';
import { sandboxed } from '/vendor/bx-kit.js';
import { base } from '../admin-css.js';

async function call(path, opts) {
  const f = sandboxed() && window.xbin?.fetch ? window.xbin.fetch : fetch;
  try {
    const r = await f('/api/xbin' + path, { cache: 'no-store', ...(opts || {}) });
    const body = await r.json().catch(() => null);
    return { status: r.status, ok: r.ok, body, error: r.ok ? '' : body?.error || `error ${r.status}` };
  } catch (e) { return { status: 0, ok: false, body: null, error: String(e?.message || e) }; }
}

export class BxAdminSignins extends LitElement {
  static properties = {
    _S: { state: true },          // /vendor/import-signin.js; null: this xbind has no sign-ins
    _list: { state: true },       // the workspace's sign-ins (GET /imports/signins), null loading
    _vault: { state: true },
    _tiles: { state: true },      // the tiles' own (?all=1)
    _add: { state: true },        // the Add form: {where, kind} | null
    _show: { state: true },       // the sign-in whose key is shown ('' none)
    _made: { state: true },       // a key just made by Add: its box stays until closed
    _busy: { state: true },
    _err: { state: true },
  };
  static styles = [base, css`
    :host { display: block; }
    .card { border: 1px solid var(--bx-border); border-radius: var(--bx-radius); padding: var(--bx-pad); background: var(--bx-panel); margin: 8px 0 12px; max-width: 620px; }
    .card > h4 { margin: 0 0 2px; font: inherit; letter-spacing: inherit; font-weight: 600; }
    .sub { display: block; color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
    table { width: 100%; margin: 8px 0 0; }
    td .mono, .mono { font-family: var(--bx-mono); letter-spacing: var(--bx-tracking-code); font-size: var(--bx-mono-size, 13px); overflow-wrap: anywhere; }
    td.acts { white-space: nowrap; text-align: right; }
    td.key { padding: 0 0 8px; }
    .empty { color: var(--bx-muted); padding: 8px 0; margin: 0; }
    .vault { color: var(--bx-warn); margin: 8px 0 0; overflow-wrap: anywhere; }
    .pq { display: block; color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
    .pq.lost { color: var(--bx-warn); }
    .addbar { display: flex; gap: 8px; margin: 8px 0 0; }
    .add { margin: 8px 0 0; padding: 10px 0 0; border-top: 1px solid var(--bx-border); display: grid; grid-template-columns: 72px minmax(0, 1fr); gap: 8px 12px; align-items: center; }
    .add .k { color: var(--bx-muted); }
    .add input.where { box-sizing: border-box; width: 100%; min-height: var(--bx-control-h); padding: 0 6px; color: var(--bx-text);
      background: var(--bx-panel); border: 1px solid var(--bx-border-strong); border-radius: var(--bx-radius); }
    .add .radios { display: flex; gap: 4px 16px; flex-wrap: wrap; }
    .add .radios label { display: inline-flex; gap: 6px; align-items: center; cursor: pointer; }
    .add .radios input { margin: 0; accent-color: var(--bx-accent); }
    .add .form { grid-column: 1 / -1; }
    .add .form bx-import-signin { margin: 0; }
    .add .fb { grid-column: 1 / -1; display: flex; justify-content: flex-end; gap: 8px; }
    details { margin: 12px 0 0; padding: 8px 0 0; border-top: 1px solid var(--bx-border); }
    summary { cursor: pointer; font-weight: 600; }
    .bad { display: flex; gap: 6px; align-items: baseline; color: var(--bx-danger); margin: 8px 0; }
    .bad > span { min-width: 0; overflow-wrap: anywhere; }
    @media (max-width: 600px) {
      table, tbody, tr, td { display: block; width: 100%; }
      thead { display: none; }
      tr { border-top: 1px solid var(--bx-border); padding: 6px 0; }
      td { border: 0; height: auto; padding: 2px 0; }
      td[data-l]::before { content: attr(data-l); display: inline-block; width: 72px; color: var(--bx-muted); font: var(--bx-font-micro);
        letter-spacing: var(--bx-tracking-micro); text-transform: uppercase; }
      td.acts { text-align: left; white-space: normal; }
      .add { grid-template-columns: 1fr; gap: 4px; }
    }
  `];

  constructor() {
    super();
    this._S = undefined; this._list = null; this._vault = ''; this._tiles = []; this._add = null; this._show = ''; this._made = null; this._busy = ''; this._err = '';
  }

  connectedCallback() {
    super.connectedCallback();
    Promise.all([import('/vendor/import-signin.js'), import('/vendor/bx-import-signin.js')]).then(([S]) => { this._S = S; this._load(); }, () => { this._S = null; });
    this._off = window.xbin?.events.on((e) => { if (e?.type === 'imports' && this._S) this._load(); });
  }
  disconnectedCallback() { super.disconnectedCallback(); this._off?.(); }

  // the workspace's and every tile's (?all=1, an admin's), the vault
  async _load() {
    const r = await call('/imports/signins?all=1');
    if (r.status === 404 || r.status === 405 || r.status === 501) { this._S = null; return; }
    if (!r.ok) { this._err = r.error; this._list = []; return; }
    const all = r.body?.signins || [];
    this._vault = String(r.body?.vault || '');
    this._list = all.filter((s) => s.scope === 'workspace');
    this._tiles = all.filter((s) => s.scope === 'tile');
  }

  async _remove(sg) {
    this._busy = `remove:${sg.id}`; this._err = '';
    const r = await call(`/imports/signins/${encodeURIComponent(sg.id)}`, { method: 'DELETE' });
    this._busy = '';
    if (!r.ok) { this._err = r.error; return; }
    if (this._show === sg.id) this._show = '';
    this.dispatchEvent(new CustomEvent('bx-admin-notice', { bubbles: true, composed: true, detail: this._S.ADMIN.removed(sg.tile || this._S.placeText(sg)) }));
    await this._load();
  }

  // a sign-in Add made: a token's closes the form; a key's box stays (it is added at the host next)
  _added(sg) {
    if (!sg) return;
    this.dispatchEvent(new CustomEvent('bx-admin-notice', { bubbles: true, composed: true, detail: this._S.ADMIN.added(this._S.placeText(sg)) }));
    if (sg.kind === 'ssh') this._made = sg; else this._add = null;
    this._load();
  }

  // focusSignIns(): the section in view, its title focused (the console opened at
  // #settings/signins: a tile's Source section's Manage) — once it is drawn
  focusSignIns() {
    const h = this.renderRoot.querySelector('#sg-h');
    if (!h) { this.updateComplete.then(() => setTimeout(() => this.focusSignIns(), 200)); return; }
    h.scrollIntoView?.({ block: 'start' });
    h.focus?.();
  }

  _table() {
    const S = this._S, rows = S.adminRows(this._list || []), busy = !!this._busy;
    if (!rows.length) return html`<p class="empty" data-signins-empty>${S.ADMIN.empty}</p>`;
    return html`<table data-signins>
      <thead><tr>${S.ADMIN.cols.map((c) => html`<th>${c}</th>`)}<th></th></tr></thead>
      <tbody>${rows.map((r) => {
        const sg = this._list.find((x) => x.id === r.id);
        return html`<tr data-signin=${r.id}>
          <td data-l=${S.ADMIN.cols[0]}><span class="mono">${r.where}</span></td>
          <td data-l=${S.ADMIN.cols[1]}>${r.kind}${r.lost ? html`<span class="pq lost" data-lost>${r.lost}</span>` : r.pq ? html`<span class="pq">${r.pq}</span>` : nothing}</td>
          <td data-l=${S.ADMIN.cols[2]}>${r.made}</td>
          <td class="acts">${r.ssh ? html`<button class="act quiet" data-act="show-key" aria-pressed=${String(this._show === r.id)}
              @click=${() => { this._show = this._show === r.id ? '' : r.id; }}>${this._show === r.id ? S.SIGNIN.hideKey : S.SIGNIN.showKey}</button>` : nothing}
            <button class="act quiet" data-act="remove-signin" aria-label=${`${S.SIGNIN.remove} the sign-in for ${r.where}`} ?disabled=${busy} @click=${() => this._remove(sg)}>${S.SIGNIN.remove}</button></td>
        </tr>${this._show === r.id ? html`<tr><td colspan="4" class="key"><bx-import-signin mode="show" .signin=${sg}></bx-import-signin></td></tr>` : nothing}`;
      })}</tbody></table>`;
  }

  _addForm() {
    const S = this._S, f = this._add;
    if (!f) return nothing;
    const p = S.splitPlace(f.where), offer = p.host ? { kind: f.kind, host: p.host, prefix: p.prefix } : null;
    return html`<div class="add" data-signin-add role="group" aria-label=${S.ADMIN.add}>
      <label class="k" for="sg-where">${S.ADMIN.where}</label>
      <input id="sg-where" class="where mono" data-signin-where autocomplete="off" spellcheck="false" placeholder=${S.ADMIN.wherePlaceholder} .value=${f.where}
        ?disabled=${!!this._made} @input=${(e) => { this._add = { ...this._add, where: e.target.value }; }}>
      <span class="k" id="sg-kind">${S.ADMIN.kind}</span>
      <div class="radios" role="radiogroup" aria-labelledby="sg-kind">${S.ADMIN.kinds.map(([v, label]) => html`<label><input type="radio" name="sg-kind" value=${v}
        .checked=${f.kind === v} ?disabled=${!!this._made} @change=${() => { this._add = { ...this._add, kind: v }; }}>${label}</label>`)}</div>
      <div class="form">${offer ? html`<bx-import-signin mode="workspace" .offer=${offer} .place=${f.where} .signin=${this._made}
          @bx-signin-made=${(e) => this._added(e.detail?.signin)}></bx-import-signin>` : html`<span class="sub">${S.ADMIN.noPlace}</span>`}</div>
      <div class="fb"><button class="act" data-act="add-close" @click=${() => { this._add = null; this._made = null; }}>${this._made ? 'Done' : S.SIGNIN.cancel}</button></div>
    </div>`;
  }

  // the tiles' own, collapsed: drawn when the answer names any (an xbind without ?all names none)
  _tilesList() {
    const S = this._S, rows = S.tileRows(this._tiles);
    if (!rows.length) return nothing;
    return html`<details data-tile-signins>
      <summary>${S.ADMIN.tiles}</summary>
      ${html`<table>
        <thead><tr>${S.ADMIN.tileCols.map((c) => html`<th>${c}</th>`)}<th></th></tr></thead>
        <tbody>${rows.map((r) => html`<tr data-tile-signin=${r.id}>
          <td data-l=${S.ADMIN.tileCols[0]}><span class="mono">${r.tile}</span></td><td data-l=${S.ADMIN.tileCols[1]}>${r.kind}${r.lost ? html`<span class="pq lost" data-lost>${r.lost}</span>` : nothing}</td><td data-l=${S.ADMIN.tileCols[2]}>${r.made}</td>
          <td class="acts"><button class="act quiet" data-act="remove-tile-signin" aria-label=${`${S.SIGNIN.remove} ${r.tile}'s sign-in`} ?disabled=${!!this._busy}
            @click=${() => this._remove(this._tiles.find((x) => x.id === r.id))}>${S.SIGNIN.remove}</button></td></tr>`)}</tbody></table>`}
    </details>`;
  }

  render() {
    const S = this._S;
    if (!S || this._list === null) return nothing;
    const why = S.addDisabled(this._vault);
    return html`<div class="card" data-imports-signins>
      <h4 id="sg-h" tabindex="-1">${S.ADMIN.title}</h4>
      <span class="sub">${S.ADMIN.says}</span>
      ${this._table()}
      ${why ? html`<p class="vault" role="status" data-vault>${why}</p>` : nothing}
      ${this._add ? this._addForm() : html`<div class="addbar"><button class="act" data-act="add-signin" ?disabled=${!!why} title=${why || nothing}
        @click=${() => { this._add = { where: '', kind: 'token' }; this._made = null; this.updateComplete.then(() => this.renderRoot.querySelector('[data-signin-where]')?.focus()); }}>${S.ADMIN.add}</button></div>`}
      ${this._err ? html`<div class="bad" role="alert" data-signin-admin-error><bx-icon name="error"></bx-icon><span>${this._err}</span></div>` : nothing}
      ${this._tilesList()}
    </div>`;
  }
}
if (!customElements.get('bx-admin-signins')) customElements.define('bx-admin-signins', BxAdminSignins);
