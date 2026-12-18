/**
 * <bx-admin-imports> — the admin console's Imported tiles section, in
 * workspace → settings (D290; tabs/settings.js draws it when GET
 * /workspace-settings carries the `imports` key — an xbind without imported
 * tiles carries none, and the section isn't there):
 *  - the workspace's defaults for updating imported tiles — whether a
 *    version installs by itself or tile managers are told, how long a
 *    version must have been seen first (the wait), and how often each
 *    import is checked — saved as each control changes (PUT
 *    /workspace-settings {imports}, the whole object);
 *  - which private hosts imports may reach (D295): the hosts a workspace
 *    admin lists — a name, *.name, an address, a range — each with Remove,
 *    a field with Add, saved as the whole list (PUT {imports: {allowHosts}});
 *    and under it "Allow every private host" (imports.privateHosts, D293;
 *    off by default), saved alone (PUT {imports: {privateHosts}}). Neither
 *    goes with the defaults, which an xbind from before them would refuse.
 *    Drawn when xbind's import-model.js has their words (ALLOW_HOSTS; an
 *    xbind of D293 has the switch's words alone: the switch, in the
 *    defaults, as it drew it);
 *  - under them, the sign-ins for private repositories (D296,
 *    settings-signins.js): the workspace's, Add a sign-in, the tiles' own;
 *  - every imported tile the admin can see (GET /imports): its source, the
 *    version it runs and its state in a word or two, with Check (POST
 *    /imports/check) and, where the item says this admin may, Update now
 *    (POST /imports/update, the version waiting).
 * The words are xbind's (/vendor/import-model.js), imported once the
 * section is drawn: only an xbind that has the key ships the module.
 * docs/protocol/imports.md.
 */
import { LitElement, html, css, nothing } from 'lit';
import { xbinApi as api, jbody, sandboxed } from '/vendor/bx-kit.js';
import { base } from '../admin-css.js';
import { tileIcon } from '../shared.js';
import { importDefaults, importsRequest, privateHostsRequest } from './settings-view.js';
import './settings-signins.js';

async function call(path) {
  const f = sandboxed() && window.xbin?.fetch ? window.xbin.fetch : fetch;
  const r = await f('/api/xbin' + path);
  const body = await r.json().catch(() => null);
  return { status: r.status, ok: r.ok, body };
}

export class BxAdminImports extends LitElement {
  static properties = {
    state: { attribute: false },  // the settings tab's loadSettings() answer (its `imports`)
    _M: { state: true },          // /vendor/import-model.js
    _items: { state: true },      // GET /imports items: null loading, undefined unavailable
    _busy: { state: true },       // '' or what is being done ('defaults', 'check:<tile>', 'update:<tile>')
    _err: { state: true },
    _said: { state: true },
    _host: { state: true },       // the Add field
    _hostErr: { state: true },    // why xbind refused the list
  };
  static styles = [base, css`
    /* (widths sized for the product's type, D305: a tile's path and its source keep their lines in the table) */
    section { max-width: 912px; margin-bottom: 18px; }
    section > h3 { margin: 0 0 4px; font: inherit; letter-spacing: inherit; font-weight: 600; }
    .hint { color: var(--bx-muted); }
    .card { border: 1px solid var(--bx-border); border-radius: var(--bx-radius); padding: var(--bx-pad); background: var(--bx-panel); margin: 8px 0 12px; max-width: 744px; }
    .form { display: grid; grid-template-columns: 116px minmax(0, 1fr); gap: 8px 12px; align-items: center; }
    .form .k { color: var(--bx-muted); }
    .radios { display: flex; flex-wrap: wrap; gap: 4px 16px; }
    .radios label { display: inline-flex; gap: 6px; align-items: center; cursor: pointer; }
    .radios input { margin: 0; accent-color: var(--bx-accent); }
    select { box-sizing: border-box; min-height: var(--bx-control-h); padding: 0 6px; font: inherit; letter-spacing: inherit; color: var(--bx-text);
      background: var(--bx-panel); border: 1px solid var(--bx-border-strong); border-radius: var(--bx-radius); }
    .form .sub { grid-column: 2; color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
    .form label.sw { display: inline-flex; gap: 8px; align-items: baseline; cursor: pointer; }
    .form label.sw input { margin: 0; accent-color: var(--bx-accent); }
    .bad { display: flex; gap: 6px; align-items: baseline; color: var(--bx-danger); margin: 8px 0; }
    .said { color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); min-height: 16px; }
    td .src { overflow-wrap: anywhere; }
    td.st { white-space: nowrap; }
    .st bx-icon { --bx-icon-size: 12px; margin-right: 4px; }
    .st.ok bx-icon { color: var(--bx-ok); } .st.info bx-icon { color: var(--bx-info); } .st.warn bx-icon { color: var(--bx-warn); } .st.danger bx-icon { color: var(--bx-danger); }
    td.acts { white-space: nowrap; text-align: right; }
    .empty { color: var(--bx-muted); padding: 8px 0; }
    .card > h4 { margin: 0 0 2px; font: inherit; letter-spacing: inherit; font-weight: 600; }
    .card > .sub, .ph .sub { display: block; color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
    ul.hosts { list-style: none; margin: 8px 0; padding: 0; border-top: 1px solid var(--bx-border); }
    ul.hosts li { display: flex; gap: 8px; align-items: center; justify-content: space-between; min-height: var(--bx-control-h); padding: 2px 0;
      border-bottom: 1px solid var(--bx-border); }
    ul.hosts li .mono { min-width: 0; overflow-wrap: anywhere; }
    form.addhost { display: flex; gap: 8px; margin: 8px 0 0; }
    form.addhost input { flex: 1; min-width: 0; box-sizing: border-box; min-height: var(--bx-control-h); padding: 0 6px; color: var(--bx-text);
      background: var(--bx-panel); border: 1px solid var(--bx-border-strong); border-radius: var(--bx-radius); }
    .ph { margin: 12px 0 0; padding: 10px 0 0; border-top: 1px solid var(--bx-border); }
    .ph label.sw { display: inline-flex; gap: 8px; align-items: baseline; cursor: pointer; }
    .ph label.sw input { margin: 0; accent-color: var(--bx-accent); }
    /* a phone: each tile a block of labelled lines */
    @media (max-width: 600px) {
      .form { grid-template-columns: 1fr; gap: 4px; }
      .form .sub { grid-column: 1; }
      table, tbody, tr, td { display: block; width: 100%; }
      thead { display: none; }
      tr { border-top: 1px solid var(--bx-border); padding: 6px 0; }
      td { border: 0; height: auto; padding: 2px 0; }
      td[data-l]::before { content: attr(data-l); display: inline-block; width: 72px; color: var(--bx-muted); font: var(--bx-font-micro);
        letter-spacing: var(--bx-tracking-micro); text-transform: uppercase; }
      td.acts { text-align: left; }
    }
  `];

  constructor() { super(); this._M = null; this._items = null; this._busy = ''; this._err = ''; this._said = ''; this._host = ''; this._hostErr = ''; }

  connectedCallback() {
    super.connectedCallback();
    import('/vendor/import-model.js').then((M) => { this._M = M; }, () => { this._err = 'This xbind\'s words for imported tiles didn\'t load: reload the console.'; });
    this._load();
    this._off = window.xbin?.events.on((e) => { if (e?.type === 'imports') this._load(); });
  }
  disconnectedCallback() { super.disconnectedCallback(); this._off?.(); }

  async _load() {
    try {
      const r = await call('/imports');
      this._items = r.ok ? (r.body?.items ?? []) : undefined;
    } catch { this._items = undefined; }
  }

  async _saveDefaults(patch) {
    const { path, body } = importsRequest(this.state, patch);
    this._busy = 'defaults'; this._err = '';
    try {
      await api(path, jbody(body, 'PUT'));
      this.dispatchEvent(new CustomEvent('bx-admin-notice', { bubbles: true, composed: true, detail: 'the defaults for imported tiles are saved' }));
      this.dispatchEvent(new CustomEvent('bx-admin-imports-saved', { bubbles: true, composed: true }));
    } catch (e) { this._err = String(e?.message || e); }
    this._busy = '';
  }

  async _savePrivateHosts(on) {
    const { path, body } = privateHostsRequest(on);
    this._busy = 'defaults'; this._err = '';
    try {
      await api(path, jbody(body, 'PUT'));
      this.dispatchEvent(new CustomEvent('bx-admin-notice', { bubbles: true, composed: true,
        detail: on ? 'imports from private hosts are allowed' : 'imports come from public hosts only' }));
      this.dispatchEvent(new CustomEvent('bx-admin-imports-saved', { bubbles: true, composed: true }));
    } catch (e) { this._err = String(e?.message || e); }
    this._busy = '';
  }

  // _saveHosts({add} | {remove}): the list written whole, with one host
  // added or taken off; xbind answers what it keeps, each host in its one
  // form, or why it refuses one (said under the field)
  async _saveHosts(change) {
    this._busy = 'hosts'; this._hostErr = '';
    try {
      await api('/workspace-settings', jbody(this._M.hostsBody(this.state?.imports?.allowHosts, change), 'PUT'));
      if (change.add) this._host = '';
      this.dispatchEvent(new CustomEvent('bx-admin-notice', { bubbles: true, composed: true,
        detail: change.add ? `imports from ${change.add} are allowed` : `imports from ${change.remove} are no longer allowed` }));
      this.dispatchEvent(new CustomEvent('bx-admin-imports-saved', { bubbles: true, composed: true }));
    } catch (e) { this._hostErr = String(e?.message || e).replace(/^imports\.allowHosts: /, ''); } // (the field says which setting)
    this._busy = '';
  }
  _addHost() {
    const h = this._host.trim();
    if (h && !this._busy) this._saveHosts({ add: h });
  }

  // focusPrivateHosts(): the switch in view and focused (the console opened
  // at #settings/imports) — once it is drawn: the words load first
  focusPrivateHosts() { this._wantFocus = true; this.requestUpdate(); }
  // focusSignIns(): the sign-ins for private repositories in view (#settings/signins)
  focusSignIns() { this.updateComplete.then(() => this.renderRoot.querySelector('bx-admin-signins')?.focusSignIns?.()); }
  updated() {
    const el = this._wantFocus && this.renderRoot.querySelector('[data-private-hosts]');
    if (!el) return;
    this._wantFocus = false;
    el.scrollIntoView?.({ block: 'center' });
    el.focus?.();
  }

  async _post(what, tile, body) {
    this._busy = `${what}:${tile}`; this._err = ''; this._said = '';
    try {
      await api(`/imports/${what}`, jbody({ tile, ...body }, 'POST'));
      this._said = what === 'check' ? `${tile}: checked.` : `${tile}: the update is being installed.`;
    } catch (e) { this._err = `${tile}: ${String(e?.message || e)}`; }
    this._busy = '';
    this._load();
  }

  _defaults() {
    const M = this._M, d = importDefaults(this.state?.imports), busy = !!this._busy;
    if (!M) return html`<div class="hint">loading…</div>`;
    return html`<div class="card" data-imports-defaults>
      <div class="form">
        <span class="k" id="upd">Updates</span>
        <div class="radios" role="radiogroup" aria-labelledby="upd">
          <label><input type="radio" name="mode" value="auto" .checked=${d.mode === 'auto'} ?disabled=${busy} @change=${() => this._saveDefaults({ mode: 'auto' })}>Install by themselves</label>
          <label><input type="radio" name="mode" value="notify" .checked=${d.mode === 'notify'} ?disabled=${busy} @change=${() => this._saveDefaults({ mode: 'notify' })}>Tell tile managers</label>
        </div>
        <label class="k" for="wait">Wait</label>
        <span><select id="wait" ?disabled=${busy || d.mode === 'notify'} @change=${(e) => this._saveDefaults({ wait: e.target.value })}>
          ${M.choices(M.WAITS, d.wait).map((o) => html`<option value=${o.value} ?selected=${o.selected}>${o.label}</option>`)}</select></span>
        <span class="sub">${d.mode === 'notify' ? 'Tile managers are told about each new version and install it themselves.'
          : 'A version is installed once this workspace has seen it for that long, and only if the repository still publishes it.'}</span>
        <label class="k" for="every">Check every</label>
        <span><select id="every" ?disabled=${busy} @change=${(e) => this._saveDefaults({ every: e.target.value })}>
          ${M.choices(M.EVERY, d.every).map((o) => html`<option value=${o.value} ?selected=${o.selected}>${o.label}</option>`)}</select></span>
        <span class="sub">Each import is checked once in that time, at a moment of its own. A tile manager can give a tile its own setting.</span>
        ${M.PRIVATE_HOSTS && !M.ALLOW_HOSTS ? html`<span class="k" id="ph">Private hosts</span>
          <label class="sw"><input type="checkbox" data-private-hosts aria-describedby="ph-says" .checked=${!!this.state?.imports?.privateHosts} ?disabled=${busy}
            @change=${(e) => this._savePrivateHosts(e.target.checked)}><span>${M.PRIVATE_HOSTS.switch}</span></label>
          <span class="sub" id="ph-says">${M.PRIVATE_HOSTS.says}</span>` : nothing}
      </div>
    </div>`;
  }

  // the private hosts imports may reach (D295): the list, Add, and the switch under it
  _hosts() {
    const M = this._M;
    if (!M?.ALLOW_HOSTS) return nothing;
    const A = M.ALLOW_HOSTS, list = this.state?.imports?.allowHosts || [], busy = !!this._busy;
    return html`<div class="card" data-imports-hosts>
      <h4 id="ah">${A.title}</h4>
      <span class="sub" id="ah-says">${A.says}</span>
      ${list.length ? html`<ul class="hosts" aria-labelledby="ah">${list.map((h) => html`<li data-host=${h}><span class="mono">${h}</span>
          <button class="act quiet" data-act="remove-host" aria-label=${`${A.remove} ${h}`} ?disabled=${busy}
            @click=${() => this._saveHosts({ remove: h })}>${A.remove}</button></li>`)}</ul>`
        : html`<p class="empty" data-hosts-empty>${A.empty}</p>`}
      <form class="addhost" @submit=${(e) => { e.preventDefault(); this._addHost(); }}>
        <input class="mono" data-host-field aria-label=${A.field} aria-describedby="ah-says" placeholder=${A.placeholder} autocomplete="off" spellcheck="false"
          .value=${this._host} ?disabled=${busy} @input=${(e) => { this._host = e.target.value; this._hostErr = ''; }}>
        <button class="act" type="submit" data-act="add-host" ?disabled=${busy || !this._host.trim()}>${A.add}</button>
      </form>
      ${this._hostErr ? html`<div class="bad" role="alert" data-host-error><bx-icon name="error"></bx-icon><span>${this._hostErr}</span></div>` : nothing}
      <div class="ph">
        <label class="sw"><input type="checkbox" data-private-hosts aria-describedby="ph-says" .checked=${!!this.state?.imports?.privateHosts} ?disabled=${busy}
          @change=${(e) => this._savePrivateHosts(e.target.checked)}><span>${M.PRIVATE_HOSTS.switch}</span></label>
        <span class="sub" id="ph-says">${M.PRIVATE_HOSTS.says}</span>
      </div>
    </div>`;
  }

  _table() {
    const M = this._M, items = this._items;
    if (items === undefined) return html`<div class="hint">This xbind doesn't list imported tiles.</div>`;
    if (!M || items === null) return html`<div class="hint">loading…</div>`;
    if (!items.length) return html`<div class="empty">No imported tiles yet. Import one from the shell: right-click → Create a new tile → Import from git.</div>`;
    const ICON = { ok: 'ok', info: 'clock', warn: 'warning', danger: 'error' };
    return html`<table data-imports>
      <thead><tr><th>Tile</th><th>Source</th><th>Version</th><th>State</th><th></th></tr></thead>
      <tbody>${items.map((it) => {
        const st = M.adminState(it), can = it.can || {}, may = (c) => c === true || c?.ok === true;
        // what Update now installs: the version waiting, else the one that failed or waits for a person
        const cur = it.import?.current?.commit, next = [it.next?.commit, it.state?.failed?.commit, it.state?.review?.commit].find((c) => c && c !== cur) || '';
        return html`<tr data-import=${it.tile}>
          <td data-l="Tile">${tileIcon(it.tile)}<span class="mono">${it.tile}</span></td>
          <td data-l="Source"><span class="mono src">${it.import?.spec || ''}</span></td>
          <td data-l="Version"><span class="mono">${M.versionText(it.import?.current)}</span></td>
          <td data-l="State" class=${'st ' + st.tone}>${ICON[st.tone] ? html`<bx-icon name=${ICON[st.tone]}></bx-icon>` : nothing}${st.text}</td>
          <td class="acts">
            ${may(can.check) ? html`<button class="act quiet" data-act="check" ?disabled=${!!this._busy} @click=${() => this._post('check', it.tile, {})}>Check</button>` : nothing}
            ${may(can.update) && next ? html`<button class="act quiet" data-act="update" ?disabled=${!!this._busy}
              @click=${() => this._post('update', it.tile, { to: next, ...(it.import?.current?.commit ? { expect: it.import.current.commit } : {}) })}>Update now</button>` : nothing}
          </td></tr>`;
      })}</tbody></table>`;
  }

  render() {
    return html`<section data-group="imports" data-group-state="ok">
      <h3>Imported tiles</h3>
      <p class="hint">Tiles whose code comes from a git repository, or a folder of one. xbind checks each for a newer version and installs it as set here.</p>
      ${this._defaults()}
      ${this._hosts()}
      ${this._M?.ALLOW_HOSTS ? html`<bx-admin-signins></bx-admin-signins>` : nothing}
      ${this._err ? html`<div class="bad" role="alert"><bx-icon name="error"></bx-icon><span>${this._err}</span></div>` : nothing}
      <div class="said" aria-live="polite">${this._said}</div>
      ${this._table()}
    </section>`;
  }
}
if (!customElements.get('bx-admin-imports')) customElements.define('bx-admin-imports', BxAdminImports);
