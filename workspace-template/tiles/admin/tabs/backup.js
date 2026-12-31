/**
 * <bx-admin-backup> — the admin console's backup tab: the sealed backups'
 * key status and bundle export, the default archiver,
 * per-component archiver override, guided lifecycle (disable → back up →
 * offload), schedules, versions, restore. A tab element of tiles/admin (see
 * admin.js): the roster arrives as a property; bindings, schedules and
 * versions it loads itself; writes report through bx-admin-err /
 * bx-admin-refresh.
 */
import { LitElement, html, nothing } from 'lit';
import { xbinApi as api } from '/vendor/bx-kit.js';
import { base } from '../admin-css.js';
import { fmtBytes, notRestored, setLifecycle, WithRouter } from '../shared.js';

export class BxAdminBackup extends WithRouter(LitElement) {
  static properties = {
    components: { attribute: false }, // the roster (path, state, stateAt …)
    _ifaces: { state: true },    // /bindings (archivers + @archive bindings)
    _schedules: { state: true }, // [{component, schedule, retention}]
    _versions: { state: true },  // comp → [{version, time, size}] (lazy)
    _verOpen: { state: true },   // comps whose version list is expanded
    _busy: { state: true },      // comp mid heavy op
    _keys: { state: true },      // GET /backup-keys: sealing mode + export status (null: an older xbind)
    _err: { state: true }, // the last refusal (reported to the router's slot)
  };
  static styles = [base];

  // fail(e) reports a refusal to the router's global slot; ok() clears it.

  constructor() {
    super();
    this._schedules = []; this._versions = {}; this._verOpen = new Set(); this._busy = null;
  }
  connectedCallback() {
    super.connectedCallback();
    this.load();
  }
  refresh() { return this.load(); }

  // Lifecycle from the backup table: the shared confirm + write, then the
  // roster (router) and this tab's schedules/versions reload.
  async _setLifecycle(path, state) {
    this._busy = path;
    try {
      if (await setLifecycle(path, state)) { this._emit('bx-admin-refresh'); await this.load(); }
      else this.requestUpdate(); // declined: re-render reverts the control
    } catch (e) { this._fail(e); }
    finally { this._busy = null; }
  }

  async load() {
    try {
      const [ifaces, sched, keys] = await Promise.all([api('/bindings'), api('/backup-schedule'),
        api('/backup-keys').catch(() => null)]);
      this._ifaces = ifaces;
      this._schedules = sched.schedules || [];
      this._keys = keys;
      this._ok();
      // Load versions for disabled components so the offload gate is computable
      // (does a post-disable backup exist?) without expanding each one.
      const disabled = (this.components || []).filter((c) => c.state === 'disabled');
      await Promise.all(disabled.map((c) => this._loadVersions(c.path)));
    } catch (e) { this._fail(e); }
  }

  // Components that provide an `archive` interface (candidate archivers).
  _archivers() {
    const out = [];
    for (const c of (this._ifaces?.components || []))
      for (const def of Object.values(c.provides || {}))
        if (def.kind === 'archive') out.push(c.component);
    return out;
  }

  // '*' sets the workspace default; provider '' clears an override.
  async _setArchiver(comp, provider) {
    try {
      const body = JSON.stringify(provider ? { component: comp, slot: '@archive', provider } : { component: comp, slot: '@archive' });
      await api('/bindings', { method: provider ? 'POST' : 'DELETE', headers: { 'Content-Type': 'application/json' }, body });
      await this.load();
    } catch (e) { this._fail(e); }
  }

  async _toggleVersions(comp) {
    const s = new Set(this._verOpen);
    if (s.has(comp)) { s.delete(comp); this._verOpen = s; return; }
    s.add(comp); this._verOpen = s;
    await this._loadVersions(comp);
  }
  async _loadVersions(comp) {
    try {
      const d = await api('/backups?component=' + encodeURIComponent(comp));
      this._versions = { ...this._versions, [comp]: d.versions || [] };
    } catch (e) { this._versions = { ...this._versions, [comp]: [] }; this._fail(e); }
  }

  async _backupNow(comp) {
    this._busy = comp;
    try {
      const r = await api('/backup', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ component: comp }) });
      this._verOpen = new Set(this._verOpen).add(comp);
      await this._loadVersions(comp);
      // a partitioned tile: each person's partition gets an archive of its own (docs/partitions.md §Backups);
      // said after the versions' load, whose own error can't cover it
      const p = r?.partitions;
      const people = [...(p?.failed || []).map((f) => `a person's partition wasn't archived — ${f}`), p?.skipped].filter(Boolean);
      const lacks = [people.length && `${comp}: ${people.join('; ')}`,
        r?.unreadable?.length && `backed up without what can't be read: ${r.unreadable.join('; ')}`].filter(Boolean); // (each says whose it is)
      if (lacks.length) this._fail(lacks.join('. '));
      else if (p?.archived) this._emit('bx-admin-notice', `${comp} backed up, with ${p.archived} ${p.archived === 1 ? "person's partition" : "people's partitions"} in archives of their own`);
    } catch (e) { this._fail(e); }
    finally { this._busy = null; }
  }

  // The disaster-recovery key bundle (docs/overview/14-lifecycle.md §Sealed archives): downloaded,
  // and recorded as an export, which clears the backup-keys alert.
  async _exportKeys() {
    if (!confirm('Download the backup key bundle? Keep it safe and apart from the vault passphrase: with the passphrase in force now it opens this workspace\'s data key (every secret and all data at rest, not only the backups), and without the bundle a new machine can\'t restore sealed backups.')) return;
    try {
      const bundle = await api('/backup-keys/export', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' });
      const day = (bundle.created || new Date().toISOString()).slice(0, 10);
      xbin.download(`xbin-backup-keys-${day}.xbk`, new Blob([JSON.stringify(bundle, null, 2)], { type: 'application/json' }));
      this._keys = await api('/backup-keys');
      this._ok();
      this._emit('bx-admin-refresh'); // the alerts banner
    } catch (e) { this._fail(e); }
  }

  async _restoreVersion(comp, version) {
    if (!confirm(`Restore ${comp} from ${version}? This replaces its current data/source.`)) return;
    this._busy = comp;
    try {
      const d = await api('/restore', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ component: comp, version }) });
      if (notRestored(d)) this._emit('bx-admin-notice', `${comp}: ${notRestored(d)}`);
      this._emit('bx-admin-refresh');
      await this.load();
    } catch (e) { this._fail(e); }
    finally { this._busy = null; }
  }

  // Restore one file from a version — streamed back and offered as a download.
  async _restoreFile(comp, version) {
    const path = prompt('File path within the archive (e.g. source/index.html or data/kv.json):');
    if (!path) return;
    try {
      const r = await xbin.fetch('/api/xbin/restore', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ component: comp, version, file: path }),
      });
      if (!r.ok) throw new Error((await r.json()).error || r.status);
      xbin.download(path.split('/').pop() || 'file', await r.blob());
      const lacks = r.headers.get('X-XBin-Unreadable');
      if (lacks) this._emit('bx-admin-notice', `${path}: ${lacks} couldn't be read when it was backed up, so there are zeros in the file`);
    } catch (e) { this._fail(e); }
  }

  async _setSchedule(comp, every, keep) {
    if (!every.trim()) return;
    try {
      await api('/backup-schedule', { method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ component: comp, schedule: '@every ' + every.trim(), retention: parseInt(keep, 10) || 0 }) });
      await this.load();
    } catch (e) { this._fail(e); }
  }
  async _clearSchedule(comp) {
    try { await api('/backup-schedule?component=' + encodeURIComponent(comp), { method: 'DELETE' }); await this.load(); }
    catch (e) { this._fail(e); }
  }

  render() {
    const ov = this.components ? { components: this.components } : null, ifaces = this._ifaces;
    if (!ov || !ifaces) return html`<div class="muted">loading…</div>`;
    const archivers = this._archivers();
    if (archivers.length === 0)
      return html`<p class="muted">No archiver installed. Import the <b>S3 Archiver</b> tile (or another
        <code>archive</code> provider) from the Tile Manager, then pick it as the default below.</p>`;
    const defArch = ifaces.bindings?.['*']?.['@archive'] || '';
    const comps = (ov.components || []).filter((c) => !archivers.includes(c.path)); // an archiver isn't its own target
    const schedFor = (p) => this._schedules.find((s) => s.component === p);
    return html`
      <p class="muted">Back up a component (its source + data + terminal layer) to an archiver, offload to
        free disk, or restore a version/file. Vault is not backed up. See
        <a href="/docs/overview/14-lifecycle.md" target="_blank">the lifecycle overview</a>.</p>
      ${this._keysStatus()}
      <h3>Default archiver</h3>
      <select @change=${(e) => this._setArchiver('*', e.target.value)}>
        <option value="" ?selected=${!defArch}>— none —</option>
        ${archivers.map((a) => html`<option value=${a} ?selected=${defArch === a}>${a}</option>`)}
      </select>
      <span class="muted" style="margin-left:8px">used unless a component overrides it</span>

      <h3>Components</h3>
      <table class="tbl">
        <tr><th>component</th><th>lifecycle</th><th>archiver</th><th>schedule</th><th></th></tr>
        ${comps.map((c) => this._backupRow(c, archivers, defArch, schedFor(c.path)))}
      </table>`;
  }

  // Sealed backups: how archives are sealed, and how the key bundle exports
  // stand. Nothing against an older xbind (no /backup-keys).
  _keysStatus() {
    const k = this._keys;
    if (!k) return nothing;
    if (k.mode === 'plaintext') return html`<p class="muted">Archives are plain tars: the plaintext-vault mode
      (--insecure-vault / --no-auth) seals nothing.</p>`;
    if (k.mode === 'vault-locked') return html`<p><b class="warn-ic"><bx-icon name="warning"></bx-icon> No backup runs: the vault
      isn't set up yet</b>, and every archive is sealed under a key it holds. Set it up on the Vault tab
      (or <code>bx vault unseal</code>).</p>`;
    const when = k.lastExport ? new Date(k.lastExport).toLocaleString() : 'never';
    return html`
      <h3>Sealed backups</h3>
      <p class="muted">Every archive is sealed under a backup key; archivers see only the key's name. Restoring on a
        new machine needs the exported key bundle and the vault passphrase.
        ${k.mode === 'vault-sealed' ? html`<b>The vault is sealed: no backup runs until it is unsealed.</b>` : nothing}</p>
      <div class="keys-status facts">
        <span class="mono">${k.keys} key${k.keys === 1 ? '' : 's'}</span>
        <span>last export: <span class="mono">${when}</span></span>
        ${k.unexported ? html`<b class="warn-ic"><bx-icon name="warning"></bx-icon> ${k.unexported} not in any export yet</b>` : nothing}
        ${k.lastExport ? html`<span>erased since your last export: <span class="mono">${k.erasedSinceExport}</span></span>` : nothing}
        <button class="act quiet" @click=${() => this._exportKeys()}>Export key bundle</button>
      </div>
      ${k.passphraseChanged && k.keys ? html`<p><b class="warn-ic"><bx-icon name="warning"></bx-icon> The vault passphrase changed
        after the last export</b>: export a fresh bundle and destroy the older ones — they still open with the old
        passphrase.</p>` : nothing}
      ${k.lastExport && k.erasedSinceExport ? html`<p class="muted">Export again and destroy older bundles: they still hold
        the erased keys.</p>` : nothing}`;
  }

  _backupRow(c, archivers, defArch, sched) {
    const override = this._ifaces.bindings?.[c.path]?.['@archive'] || '';
    const busy = this._busy === c.path;
    const open = this._verOpen.has(c.path);
    return html`
      <tr>
        <td class="mono">${c.path}</td>
        <td>${this._lifecycleControls(c)}</td>
        <td><select @change=${(e) => this._setArchiver(c.path, e.target.value)}>
          <option value="" ?selected=${!override}>Default${defArch ? ' (' + defArch + ')' : ''}</option>
          ${archivers.map((a) => html`<option value=${a} ?selected=${override === a}>${a}</option>`)}
        </select></td>
        <td class="mono">${sched
          ? html`<span class="facts"><span>${sched.schedule}</span>${sched.retention ? html`<span>keep ${sched.retention}</span>` : nothing}</span>
              <button class="act quiet rm icon" title="remove schedule" aria-label="remove schedule" @click=${() => this._clearSchedule(c.path)}><bx-icon name="xmark"></bx-icon></button>`
          : this._scheduleForm(c.path)}</td>
        <td style="white-space:nowrap">
          <button class="act quiet" ?disabled=${busy} @click=${() => !busy && this._backupNow(c.path)}>${busy ? 'Working…' : 'Back up'}</button>
          <button class="act quiet" aria-expanded=${open ? 'true' : 'false'} @click=${() => this._toggleVersions(c.path)}>Versions <bx-icon name=${open ? 'caret-down' : 'caret-right'}></bx-icon></button>
        </td>
      </tr>
      ${open ? html`<tr><td colspan="5">${this._versionsList(c.path)}</td></tr>` : nothing}`;
  }

  // Guided lifecycle controls (docs/overview/14-lifecycle.md). Offload is deliberately a
  // two-step, safe flow: you must DISABLE first (stops the backend → a consistent
  // db), then take a backup, and only then does offload un-gray — so you never
  // free local data without a verified, stopped-state snapshot.
  _lifecycleControls(c) {
    const st = c.state || 'enabled';
    const busy = this._busy === c.path;
    const act = (label, state, opts = {}) => html`<button
      class="act quiet ${opts.gated ? 'gated' : ''}" title=${opts.title || ''} aria-disabled=${opts.gated ? 'true' : 'false'}
      @click=${() => !busy && !opts.gated && this._setLifecycle(c.path, state)}>${busy ? '…' : label}</button>`;

    if (st === 'enabled') return html`<span class="facts"><span>enabled</span>${act('disable', 'disabled')}</span>`;
    if (st === 'disabled') {
      const ready = this._hasPostDisableBackup(c);
      const why = ready ? 'Archive + remove local data (source kept).'
        : 'Back up first — offload needs a backup taken while disabled (a consistent snapshot).';
      const whyFull = ready ? 'Archive + remove data AND source.' : why;
      return html`<span class="facts"><span>disabled</span>${act('enable', 'enabled')}
        ${act('offload', 'offloaded', { gated: !ready, title: why })}
        ${act('offload+src', 'offloaded-full', { gated: !ready, title: whyFull })}
        ${ready ? nothing : html`<span class="muted hint">(back up to enable offload)</span>`}</span>`;
    }
    // offloaded / offloaded-full
    return html`<span class="facts"><span>${st}</span>${act('restore', 'enabled')}</span>`;
  }

  // Offload is allowed only once a backup exists that was taken AFTER the tile was
  // disabled (its snapshot is consistent because the backend is stopped).
  _hasPostDisableBackup(c) {
    if ((c.state || 'enabled') !== 'disabled' || !c.stateAt) return false;
    const since = Date.parse(c.stateAt);
    const vers = this._versions[c.path];
    return Array.isArray(vers) && vers.some((v) => Date.parse(v.time) >= since);
  }

  _scheduleForm(comp) {
    return html`<span>
      <input class="ev" placeholder="24h" style="width:56px">
      <input class="kp" placeholder="keep" style="width:64px">
      <button class="act quiet" @click=${(e) => { const s = e.currentTarget.parentElement; this._setSchedule(comp, s.querySelector('.ev').value, s.querySelector('.kp').value); }}>Set</button>
    </span>`;
  }

  _versionsList(comp) {
    const vers = this._versions[comp];
    if (!vers) return html`<span class="muted">loading…</span>`;
    if (vers.length === 0) return html`<span class="muted">no backups yet</span>`;
    return html`<table class="tbl" style="margin:2px 0 4px 16px">
      ${vers.map((v) => html`<tr>
        <td class="mono">${v.version}</td>
        <td class="muted">${v.time}</td>
        <td class="mono">${fmtBytes(v.size)}</td>
        <td title="A part of the data couldn't be read when it was made">${v.incomplete ? 'incomplete' : ''}</td>
        <td style="white-space:nowrap">
          <button class="act quiet" @click=${() => this._restoreVersion(comp, v.version)}>Restore</button>
          <button class="act quiet" @click=${() => this._restoreFile(comp, v.version)}>File…</button>
        </td>
      </tr>`)}
    </table>`;
  }
}

customElements.define('bx-admin-backup', BxAdminBackup);
