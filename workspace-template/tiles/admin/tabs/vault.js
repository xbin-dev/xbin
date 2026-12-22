/**
 * <bx-admin-vault> — the admin console's vault tab: the encryption barrier
 * (unseal / set passphrase / rekey / seal) and every component's secret key
 * names (values are never readable here — set/rotate/delete only). A tab
 * element of tiles/admin (see admin.js); data arrives as properties, writes
 * report through bx-admin-err / bx-admin-refresh.
 */
import { LitElement, html, nothing } from 'lit';
import { xbinApi as api } from '/vendor/bx-kit.js';
import { base, listsCss } from '../admin-css.js';
import { WithRouter } from '../shared.js';
import { filterVaults } from './vault-model.js';

export class BxAdminVault extends WithRouter(LitElement) {
  static properties = {
    vaults: { attribute: false },      // [{component, keys}] (null while sealed)
    vaultStatus: { attribute: false }, // {initialized, sealed, mode, insecure}
    components: { attribute: false },  // the roster (for the component datalist)
    _secretEdit: { state: true },      // {comp, key} being re-set inline
    _vq: { state: true },              // the search (D323): component, org or key name
    _err: { state: true }, // the last refusal (reported to the router's slot)
  };
  static styles = [base, listsCss];

  constructor() { super(); this._vq = ''; }
  // owners by component path (the overview's rows carry them; an older xbind's don't)
  _owners() {
    if (this._ownMemo && this._ownMemo.c === this.components) return this._ownMemo.m;
    const m = new Map((this.components ?? []).filter((k) => k.owner).map((k) => [k.path, k.owner]));
    this._ownMemo = { c: this.components, m };
    return m;
  }

  // fail(e) reports a refusal to the router's global slot; ok() clears it.

  // The admin console never reads secret values back — they're private to the
  // owning element (the vault lockdown). It can only list keys and set/rotate.
  async _setSecret(comp, key, value) {
    await api(`/vault/${comp}/${encodeURIComponent(key)}`,
      { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ value }) });
    this._emit('bx-admin-refresh');
  }
  async _delSecret(comp, key) {
    if (!confirm(`Delete secret ${comp} / ${key}?`)) return;
    await api(`/vault/${comp}/${encodeURIComponent(key)}`, { method: 'DELETE' });
    this._emit('bx-admin-refresh');
  }

  // ---- barrier (seal state / unseal / passphrase) ----
  async _unseal(pass) {
    try {
      await api('/vault-unseal', { method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ passphrase: pass }) });
      this._ok();
    } catch (e) { this._fail(e); }
    this._emit('bx-admin-refresh');
  }
  async _sealVault() {
    if (!confirm('Seal the vault? Encrypted resources unmount and stateful components stop until an admin unseals again.')) return;
    try { await api('/vault-seal', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' }); this._ok(); }
    catch (e) { this._fail(e); }
    this._emit('bx-admin-refresh');
  }
  async _rekeyVault(current, nw) {
    try {
      await api('/vault-rekey', { method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ current, new: nw }) });
      this._ok();
      alert('Passphrase changed (data key unchanged — nothing re-encrypted).');
    } catch (e) { this._fail(e); }
    this._emit('bx-admin-refresh');
  }

  _barrierView() {
    const st = this.vaultStatus;
    if (!st) return nothing;
    // the state in words, its status icon and colour (D184: never colour alone)
    const badge = {
      unsealed:     ['unsealed — encryption at rest active', 'ok', 'st-healthy'],
      sealed:       ['sealed — encrypted and locked', 'lock', 'warn-ic'],
      unconfigured: ['unconfigured — no passphrase set, secret storage refused', 'error', 'st-failed'],
      plaintext:    ['plaintext — NO encryption at rest (dev mode)', 'error', 'st-failed'],
    }[st.mode] ?? [st.mode, 'info', 'muted'];
    const firstTime = st.mode === 'unconfigured' || st.mode === 'plaintext';
    return html`
      <h4>Encryption barrier</h4>
      <p class=${badge[2]} style="margin:0 0 8px; display:flex; gap:6px; align-items:center"><bx-icon name=${badge[1]}></bx-icon><span>${badge[0]}</span></p>

      ${st.mode === 'sealed' ? html`
        <form class="inline" @submit=${(e) => { e.preventDefault(); const f = e.target;
            if (f.pass.value) this._unseal(f.pass.value); f.reset(); }}>
          <input name="pass" type="password" placeholder="vault passphrase" size="24"
            autocomplete="off" required>
          <button class="act go">Unseal</button>
        </form>
        <p class="muted hint" style="margin-top:8px">Encrypted resources and secrets
          come back once unsealed. Also works from a terminal: <span class="mono">bx vault unseal</span>.</p>` : nothing}

      ${firstTime ? html`
        <form class="inline" @submit=${(e) => { e.preventDefault(); const f = e.target;
            if (f.pass.value !== f.confirm.value) { this._fail('passphrases do not match'); return; }
            this._unseal(f.pass.value); f.reset(); }}>
          <input name="pass" type="password" placeholder="new vault passphrase" size="20"
            autocomplete="new-password" required>
          <input name="confirm" type="password" placeholder="repeat" size="12"
            autocomplete="new-password" required>
          <button class="act go">${st.mode === 'plaintext' ? 'Encrypt now' : 'Set passphrase & unseal'}</button>
        </form>
        <p class="muted hint" style="margin-top:8px">Creates the barrier and encrypts
          existing secrets. <b>The passphrase cannot be recovered</b> — losing it loses the data.
          To have xbind unseal itself on boot, put <span class="mono">XBIN_VAULT_PASSPHRASE</span>
          in <span class="mono">/etc/xbin/xbin.env</span> (mode 600).</p>` : nothing}

      ${st.mode === 'unsealed' ? html`
        <form class="inline" @submit=${(e) => { e.preventDefault(); const f = e.target;
            if (f.nw.value !== f.confirm.value) { this._fail('new passphrases do not match'); return; }
            this._rekeyVault(f.cur.value, f.nw.value); f.reset(); }}>
          <input name="cur" type="password" placeholder="current passphrase" size="17"
            autocomplete="off" required>
          <input name="nw" type="password" placeholder="new passphrase" size="15"
            autocomplete="new-password" required>
          <input name="confirm" type="password" placeholder="repeat" size="10"
            autocomplete="new-password" required>
          <button class="act">Change passphrase</button>
          <button class="act rm" type="button" @click=${() => this._sealVault()}>Seal now</button>
        </form>
        <p class="muted hint" style="margin-top:8px">Changing the passphrase re-wraps the
          data key — nothing is re-encrypted. If auto-unseal is configured, update
          <span class="mono">/etc/xbin/xbin.env</span> to match.</p>` : nothing}`;
  }

  // The search: what the page lists narrowed as it is typed — a vault's
  // component path or org keeps all its keys, else the key names that match.
  // Values are never here to search (GET /vaults sends names only).
  _search(found) {
    return html`<div class="ctl" data-vault-search>
      <input class="q" type="search" placeholder="search by tile, org or key name…" aria-label="search the vaults" .value=${this._vq}
        @input=${(e) => { this._vq = e.target.value; }} @keydown=${(e) => { if (e.key === 'Escape' && this._vq) { e.preventDefault(); this._vq = ''; } }}>
      <span class="count-note" data-vault-count>${this._vq.trim() ? `${found.count} of ${found.total} keys, in ${found.vaults.length} vault${found.vaults.length === 1 ? '' : 's'}`
        : `${found.total} keys, in ${found.vaults.length} vault${found.vaults.length === 1 ? '' : 's'}`}</span>
      ${this._vq ? html`<button class="act quiet" data-vault-clear @click=${() => { this._vq = ''; this.renderRoot.querySelector('[data-vault-search] input')?.focus(); }}>
        <bx-icon name="xmark"></bx-icon> Clear</button>` : nothing}
    </div>`;
  }

  render() {
    const sealedOff = this.vaults == null && !!this.vaultStatus?.sealed;
    const all = this.vaults ?? [];
    const found = filterVaults(all, this._vq, this._owners());
    const vs = found.vaults;
    return html`
      ${this._barrierView()}
      ${sealedOff ? html`<h4>Secrets</h4><span class="muted">unavailable while sealed — unseal above to browse and edit.</span>` : nothing}
      ${!sealedOff && all.length === 0 ? html`<h4>Secrets</h4><span class="muted">no vaults hold secrets yet — set one with
        <span class="mono">bx vault set &lt;component&gt; &lt;key&gt;</span> or below.</span>` : nothing}
      ${all.length && !sealedOff ? html`<p class="muted hint">
        Secret <b>values are private to the element that owns them</b> — the admin
        console can list and set/rotate secrets but can't read them back.</p>
        ${this._search(found)}
        ${!vs.length ? html`<p class="muted" data-vault-none>nothing matches “${this._vq.trim()}”</p>` : nothing}` : nothing}
      ${vs.map((v) => html`
        <h4 data-vault=${v.component}>${v.component}${v.owner ? html` <span class="muted" style="text-transform:none;letter-spacing:0">${v.owner}</span>` : nothing}</h4>
        <table>
          ${v.keys.map((k) => html`<tr data-vault-key=${k}>
              <td class="mono" style="width:30%">${k}</td>
              <td class="secret">${this._secretEdit?.comp === v.component && this._secretEdit?.key === k ? html`
                <form style="display:inline-flex; gap:4px" @submit=${(e) => { e.preventDefault();
                    const nv = e.target.nv.value; this._secretEdit = null;
                    if (nv) this._setSecret(v.component, k, nv); }}>
                  <input name="nv" type="password" size="16" placeholder="new value (can't read the old one)" autofocus>
                  <button class="act" type="submit">Save</button>
                  <button class="act" type="button" @click=${() => { this._secretEdit = null; }}>Cancel</button>
                </form>` : '••••••••'}</td>
              <td style="text-align:right; white-space:nowrap">
                ${this._secretEdit?.comp === v.component && this._secretEdit?.key === k ? nothing
                  : html`<button class="act quiet" @click=${() => { this._secretEdit = { comp: v.component, key: k }; }}>Set</button>`}
                <button class="act quiet rm" @click=${() => this._delSecret(v.component, k)}>Delete</button>
              </td></tr>`)}
        </table>`)}
      ${sealedOff ? nothing : html`<form class="inline" @submit=${(e) => { e.preventDefault();
          const f = e.target;
          if (f.comp.value && f.key.value) this._setSecret(f.comp.value.trim(), f.key.value.trim(), f.val.value);
          f.reset(); }}>
        <input name="comp" placeholder="component" size="16" list="admin-comps">
        <input name="key" placeholder="key" size="12">
        <input name="val" placeholder="value" size="18" type="password">
        <button class="act go">Set secret</button>
      </form>`}
      <datalist id="admin-comps">
        ${(this.components ?? []).map((k) => html`<option value=${k.path}></option>`)}
      </datalist>`;
  }
}

customElements.define('bx-admin-vault', BxAdminVault);
