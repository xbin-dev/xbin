// tabs/runtime-components.js — runtime → components, a part of
// <bx-admin-runtime> (runtime.js; split out by view, D323): the tile roster
// (the /auth-overview manifest/principal view merged with the polled
// backend state). A control row filters it by org, state, runtime, sandbox
// and text, and orders it by name, state, runtime, org, created or last
// change — all in the hash (#components/org=…&sort=-changed), composed; a
// row expands into what it uses and what uses it (one index for the whole
// list, built once per overview), a failed start's retry, who can reach it
// and the backend's process, namespaces and egress. ComponentsView(Base) is
// a mixin over the element's shared state.
import { html, nothing } from 'lit';
import { xbinApi as api } from '/vendor/bx-kit.js';
import { stateBadge, tileIcon } from '../shared.js';
import {
  COMP_SORTS, LIFE_WORDS, ago, compLife, compSbx, compState, facets, hasTimes, nextSort, ownerOf, retryWords, sortComponents, usedByIndex, usesOf, when,
} from './runtime-model.js';

// How a backend is isolated, in words with its glyph: a VM, the rootless
// namespace sandbox, or the host (no sandbox — a warning).
const SBX = { vm: ['vm', 'VM'], namespace: ['lock', 'ns'], host: ['warning', 'host'] };
// the components list's view state in the hash (runtime.js writes it)
export const COMP_STATE = { q: '', org: '', state: '', runtime: '', sbx: '', life: '', sort: '' };
// the rows drawn before "show more": a list of thousands stays cheap to paint
const PAGE = 400;
// the table's columns (caret, component, owner, runtime, state, sandbox,
// exposes, vault, created, changed, lifecycle): a row's detail spans the rest
const COLS = 11;

// an owner ref in words with its glyph: an org, a person, the workspace
const ownerCell = (o) => {
  if (!o || o === 'workspace') return html`<span class="muted">workspace</span>`;
  const [kind, id] = o.includes(':') ? o.split(/:(.*)/s) : ['', o];
  return html`<span class="mono" title=${o}>${kind === 'org' || kind === 'user'
    ? html`<bx-icon name=${kind === 'org' ? 'org' : 'person'} label=${kind === 'org' ? 'org' : 'person'}></bx-icon> ` : nothing}${id}</span>`;
};

export const ComponentsView = (Base) => class extends Base {
  // ---- the data a render reuses, computed once per overview / snapshot ----
  _bkByPath() {
    if (this._bkMemo && this._bkMemo.rt === this._rt) return this._bkMemo.m;
    const m = {};
    for (const b of (this._rt?.backends ?? [])) m[b.path] = b;
    this._bkMemo = { rt: this._rt, m };
    return m;
  }
  // Tile deployments (docs/tile-deployments.md): backends[] keeps one row per
  // tile, its primary's; the other deployments' backends come in
  // deploymentBackends[] (the same shape plus `deployment`), absent from an
  // xbind without them. Keyed by tile, in name order.
  _depByPath() {
    if (this._depMemo && this._depMemo.rt === this._rt) return this._depMemo.m;
    const m = {};
    for (const d of (this._rt?.deploymentBackends ?? [])) if (d?.deployment) (m[d.path] ??= []).push(d);
    for (const l of Object.values(m)) l.sort((a, b) => a.deployment.localeCompare(b.deployment));
    this._depMemo = { rt: this._rt, m };
    return m;
  }
  // what uses each component, and the paths there are: once per overview
  _rel() {
    if (this._relMemo && this._relMemo.ov === this.ov) return this._relMemo;
    const all = this.ov?.components ?? [];
    this._relMemo = { ov: this.ov, usedBy: usedByIndex(all), known: new Set(all.map((k) => k.path)) };
    return this._relMemo;
  }

  _toggleComp(path) {
    const s = new Set(this._rtOpen); s.has(path) ? s.delete(path) : s.add(path); this._rtOpen = s;
    if (s.has(path) && this._access[path] === undefined) this._loadAccess(path);
  }
  async _loadAccess(path) {
    this._access = { ...this._access, [path]: null }; // mark loading
    try {
      const d = await api('/access?tile=' + encodeURIComponent(path));
      this._access = { ...this._access, [path]: d };
    } catch (e) { this._access = { ...this._access, [path]: { error: String(e.message ?? e) } }; }
  }

  _compState(patch) { this._cs = { ...this._cs, ...patch }; this._compLimit = PAGE; this._writeHash(); }

  // Go to a component's row from another's uses / used by: the filters that
  // hide it are cleared (the order kept), it opens and scrolls into view.
  _goComp(path) {
    const k = (this.ov?.components ?? []).find((c) => c.path === path);
    if (!k) return;
    if (k.state === 'hidden' && !this.showHidden) this._emit('bx-admin-show-hidden', true);
    if (!this._compRows().rows.includes(k)) this._compState({ ...COMP_STATE, sort: this._cs.sort });
    if (!this._rtOpen.has(path)) this._toggleComp(path);
    this._hit = path;
    this.updateComplete.then(() => {
      const idx = this._compRows().live.indexOf(k);
      if (idx >= this._compLimit) { this._compLimit = idx + 1; return this.updateComplete; }
      return null;
    }).then(() => {
      const row = this.renderRoot.querySelector(`tr[data-comp="${CSS.escape(path)}"]`);
      row?.scrollIntoView({ block: 'center' });
      row?.querySelector('a.path')?.focus({ preventScroll: true });
    });
  }

  // The rows the control row selects, in its order, and its facets: each
  // facet counted over the rows every other filter keeps.
  _compRows() {
    const all = this.ov?.components ?? [];
    const bk = this._bkByPath(), iso = !!this._rt?.host?.isolate;
    this._ownersKnown = all.some((k) => k.owner !== undefined); // this xbind sends owners ("" the workspace's)
    const owners = this._ownersKnown ? null : (p) => this._catOf(p); // an older xbind: the path's category
    const vals = new Map();
    for (const k of all) {
      const b = bk[k.path];
      vals.set(k, { org: ownerOf(k, owners), state: compState(k, b), runtime: k.runtime || 'static', sbx: compSbx(k, b, iso) || 'none', life: compLife(k) });
    }
    const f = this._cs, q = (f.q || '').trim().toLowerCase();
    const hit = (k) => !q || k.path.toLowerCase().includes(q) || (k.runtime || '').toLowerCase().includes(q) || (vals.get(k).org || '').toLowerCase().includes(q);
    const dims = ['org', 'state', 'runtime', 'sbx', 'life'];
    const keeps = (k, skip) => dims.every((d) => d === skip || !f[d] || vals.get(k)[d] === f[d]);
    const searched = all.filter(hit);
    const fac = {};
    for (const d of dims) fac[d] = facets(searched.filter((k) => keeps(k, d)), (k) => vals.get(k)[d]);
    const rows = sortComponents(searched.filter((k) => keeps(k)), f.sort, (k) => vals.get(k));
    // a hidden tile is behind "show hidden", except where the person asked for the switched-off ones (D351)
    const live = rows.filter((k) => !this._isOffloaded(k) && (this.showHidden || k.state !== 'hidden' || f.life === 'off'));
    return { all, rows, live, vals, fac, hiddenN: rows.filter((k) => k.state === 'hidden').length, off: rows.filter((k) => this._isOffloaded(k)),
      offN: all.filter((k) => compLife(k) === 'off').length };
  }

  _componentsView() {
    const ov = this.ov; if (!ov) return html`<span class="muted">loading…</span>`;
    const c = ov.counts;
    const deps = this._depByPath(), bk = this._bkByPath();
    const r = this._compRows();
    const shown = r.live.slice(0, this._compLimit);
    return html`
      ${this._vaultBanner()}
      <div class="cards">
        <div class="stat"><div class="n">${c.components}</div><div class="l">components</div></div>
        <div class="stat"><div class="n">${c.exposed}</div><div class="l">expose APIs</div></div>
        <div class="stat"><div class="n">${c.grants}</div><div class="l">grants</div></div>
        <div class="stat ${c.pending ? 'warn' : ''}"><div class="n">${c.pending ? html`<bx-icon name="warning"></bx-icon>` : nothing}${c.pending}</div><div class="l">pending</div></div>
        ${r.offN ? html`<button class="stat ${this._cs.life === 'off' ? 'on' : ''}" aria-pressed=${this._cs.life === 'off' ? 'true' : 'false'} data-comp-off title="show the switched-off tiles: the shell lists none of them; enable one here"
          @click=${() => this._compState({ life: this._cs.life === 'off' ? '' : 'off' })}><div class="n">${r.offN}</div><div class="l">switched off</div></button>` : nothing}
      </div>
      ${this._ctlRow(r)}
      ${r.hiddenN ? html`<label class="muted" style="display:inline-flex;gap:6px;align-items:center;margin:-4px 0 8px">
        <input type="checkbox" .checked=${!!this.showHidden}
          @change=${(e) => { this._emit('bx-admin-show-hidden', e.target.checked); }}> Show hidden (${r.hiddenN})</label>` : nothing}
      <table class="comps" data-comps>
        <tr>${this._compTh('', '')}${this._compTh('name', 'component')}${this._compTh('org', 'owner')}${this._compTh('runtime', 'runtime')}${this._compTh('state', 'state')}<th>sandbox</th>
          <th class="wide-only">exposes</th><th class="wide-only">vault</th>${this._compTh('created', 'created', 'wide-only')}${this._compTh('changed', 'changed', 'mid-only')}<th>lifecycle</th></tr>
        ${shown.map((k) => html`${this._compRow(k, bk[k.path])}${(deps[k.path] ?? []).map((d) => this._depRow(k, d))}`)}
        ${r.live.length === 0 ? html`<tr><td></td><td class="muted" colspan=${COLS - 1}>no matching components</td></tr>` : nothing}
        ${r.live.length > shown.length ? html`<tr class="more-row"><td colspan=${COLS}>
          <button class="act" data-comp-more @click=${() => { this._compLimit += PAGE; }}>Show ${Math.min(PAGE, r.live.length - shown.length)} more of ${r.live.length - shown.length}</button></td></tr>` : nothing}
      </table>
      ${r.off.length ? html`<h4>Offloaded <span class="muted" style="font-weight:400;text-transform:none;letter-spacing:0">— archived, not running</span></h4>
        <table>
          <tr><th>component</th><th>state</th><th></th></tr>
          ${r.off.map((k) => html`<tr data-comp=${k.path}>
            <td class="mono">${tileIcon(k.path)}${k.path}</td>
            <td><span class="badge"><bx-icon name="archive"></bx-icon>${k.state}</span></td>
            <td style="text-align:right"><a class="link" @click=${() => this._emit('bx-admin-tab', 'backup')}>restore in Backup →</a></td>
          </tr>`)}
        </table>` : nothing}`;
  }

  // a sortable header: a button with the order's arrow (the usage table's)
  _compTh(col, label, cls = '') {
    if (!col) return html`<th class=${cls}></th>`;
    const t = hasTimes(this.ov?.components ?? []);
    if ((col === 'created' || col === 'changed') && !t[col]) {
      return html`<th class=${cls} title="this xbind doesn't send it">${label}</th>`;
    }
    const s = this._cs.sort, on = s === col || s === `-${col}` || (col === 'name' && !s), desc = s === `-${col}`;
    const first = col === 'created' || col === 'changed'; // the newest first
    return html`<th class="sortable ${cls}" data-comp-sort=${col} aria-sort=${on ? (desc ? 'descending' : 'ascending') : 'none'}
        title=${col === 'created' ? "when the tile's directory was made on this filesystem (its birth time): a restore or a copy makes a new one"
          : col === 'changed' ? "the newest of: a save in the tile while this xbind runs, its xbin.json's and index.html's modification times" : ''}>
      <button @click=${() => this._compState({ sort: nextSort(s || 'name', col, first) === 'name' ? '' : nextSort(s || 'name', col, first) })}>${label}${on
        ? html` <bx-icon name=${desc ? 'chevron-down' : 'chevron-up'} label=${desc ? 'descending' : 'ascending'}></bx-icon>` : nothing}</button></th>`;
  }

  // The control row: text, then a select per facet (its values with their
  // counts), the order, how many match and one control to clear them all.
  _ctlRow(r) {
    const f = this._cs;
    const sel = (key, all, words = (v) => v) => html`<select data-comp-filter=${key} aria-label=${`filter by ${all}`}
        @change=${(e) => this._compState({ [key]: e.target.value })}>
      <option value="" ?selected=${!f[key]}>${`Every ${all}`}</option>
      ${(r.fac[key] || []).map(([v, n]) => html`<option value=${v} ?selected=${f[key] === v}>${words(v)} (${n})</option>`)}
      ${f[key] && !(r.fac[key] || []).some(([v]) => v === f[key]) ? html`<option value=${f[key]} selected>${words(f[key])} (0)</option>` : nothing}
    </select>`;
    const t = hasTimes(r.all);
    const sorts = Object.entries(COMP_SORTS).filter(([k]) => (k !== 'created' && k !== 'changed') || t[k]);
    const any = ['q', 'org', 'state', 'runtime', 'sbx', 'life'].some((k) => f[k]);
    return html`<div class="ctl" data-comp-ctl>
      <input class="q" type="search" placeholder="filter tiles by path, runtime or owner…" aria-label="filter tiles" .value=${f.q}
        @input=${(e) => this._compState({ q: e.target.value })}>
      ${sel('org', 'owner')}
      ${sel('state', 'state')}
      ${sel('runtime', 'runtime')}
      ${sel('sbx', 'sandbox', (v) => ({ vm: 'VM', namespace: 'namespace', host: 'host', none: 'no backend' }[v] || v))}
      ${sel('life', 'lifecycle', (v) => LIFE_WORDS[v] || v)}
      <select data-comp-order aria-label="order" @change=${(e) => this._compState({ sort: e.target.value })}>
        ${sorts.flatMap(([k, w]) => (k === 'created' || k === 'changed'
          ? [[`-${k}`, `${w}, newest first`], [k, `${w}, oldest first`]]
          : [[k === 'name' ? '' : k, `by ${w}`], [`-${k}`, `by ${w}, reversed`]]))
          .map(([v, w]) => html`<option value=${v} ?selected=${(f.sort || '') === v}>${w[0].toUpperCase() + w.slice(1)}</option>`)}
      </select>
      <span class="count-note" data-comp-count>${r.live.length} of ${r.all.length}</span>
      ${any ? html`<button class="act quiet" data-comp-clear @click=${() => this._compState({ ...COMP_STATE, sort: f.sort })}>
        <bx-icon name="xmark"></bx-icon> Clear filters</button>` : nothing}
    </div>`;
  }

  _compRow(k, b) {
    const open = this._rtOpen.has(k.path);
    const st = compState(k, b);
    const owner = ownerOf(k, this._ownersKnown ? null : (p) => this._catOf(p));
    return html`
      <tr class="comp-row ${this._hit === k.path ? 'hit' : ''}" data-comp=${k.path}>
        <td><span class="caret ${open ? 'o' : ''}" role="button" tabindex="0" aria-expanded=${open ? 'true' : 'false'} aria-label=${`details of ${k.path}`}
          @click=${() => this._toggleComp(k.path)} @keydown=${(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); this._toggleComp(k.path); } }}><bx-icon name=${open ? 'caret-down' : 'caret-right'}></bx-icon></span></td>
        <td class="mono">${tileIcon(k.path)}<a class="path" tabindex="0" @click=${() => this._openCode(k.path)} title="view code and history">${k.path}</a>${k.manifestError ? html` <bx-icon class="st-failed" name="error" label="manifest error" title=${k.manifestError}></bx-icon>` : nothing}${b?.deployment ? html` <span class="pill" title=${`the primary: the deployment ${k.path} serves`}>${b.deployment}</span>` : nothing}</td>
        <td style="white-space:nowrap">${ownerCell(owner)}</td>
        <td class="muted">${k.runtime || 'static'}</td>
        <td data-comp-state=${st}>${stateBadge(st, st === 'failed' ? b?.retry : null)}</td>
        <td>${this._sbxCell(k, b)}</td>
        <td class="wide-only">${k.roles ? Object.keys(k.roles).map((r) => html`<span class="pill">${r}</span>`) : html`<span class="muted">—</span>`}</td>
        <td class="wide-only">${k.hasVault ? html`<bx-icon class="lock" name="key" label="has a vault" title="has a vault"></bx-icon>` : ''}</td>
        <td class="age wide-only" title=${when(k.createdAt)} data-comp-created=${k.createdAt || ''}>${ago(k.createdAt) || '—'}</td>
        <td class="age mid-only" title=${when(k.changedAt)} data-comp-changed=${k.changedAt || ''}>${ago(k.changedAt) || '—'}</td>
        <td class="acts">${this._lifecycleCell(k)}</td>
      </tr>
      ${open ? html`<tr data-comp-detail=${k.path}><td></td><td colspan=${COLS - 1}>${this._compDetail(k, b)}</td></tr>` : nothing}`;
  }

  // One non-primary deployment's backend, indented under its tile's row:
  // name, state, sandbox, gen and the code it runs; it expands into the same
  // process detail as the primary's.
  _depRow(k, d) {
    const key = `${k.path}+${d.deployment}`, openKey = `\n${key}`, open = this._rtOpen.has(openKey); // never a tile path
    return html`
      <tr data-deployment=${key}>
        <td><span class="caret ${open ? 'o' : ''}" role="button" tabindex="0" aria-expanded=${open ? 'true' : 'false'} aria-label="details"
          @click=${() => this._toggleBk(openKey)} @keydown=${(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); this._toggleBk(openKey); } }}><bx-icon name=${open ? 'caret-down' : 'caret-right'}></bx-icon></span></td>
        <td class="mono" style="padding-left:18px" title="a tile deployment of ${k.path}, at /c/${key}/">└ ${d.deployment}</td>
        <td></td>
        <td class="muted">${d.runtime || 'static'}</td>
        <td>${stateBadge(d.state || 'idle', d.state === 'failed' ? d.retry : null)}</td>
        <td>${this._sbxCell(k, d)}</td>
        <td class="mono muted" colspan=${COLS - 6}><span class="parts"><span>gen ${d.gen}</span> <span>${d.checkpoint ? `pinned to c:${d.checkpoint.slice(0, 7)}` : html`<bx-icon name="live"></bx-icon> work tree`}</span></span></td>
      </tr>
      ${open ? html`<tr><td></td><td colspan=${COLS - 1}>${this._bkDetail(d)}</td></tr>` : nothing}`;
  }

  // _sbxCell: how the backend is isolated (D112) — a VM, the namespace
  // sandbox, or host (no --isolate) — for a running generation, else how it
  // would start (muted): the manifest's "vm" ask where isolation is on.
  _sbxCell(k, b) {
    const mode = compSbx(k, b, !!this._rt?.host?.isolate);
    if (!mode) return html`<span class="muted">—</span>`;
    const running = b && b.state === 'healthy';
    const [icon, word] = SBX[mode] || ['', mode];
    const title = mode === 'vm' ? (b?.vm ? `a VM: ${b.vm.memMiB} MiB, ${b.vm.vcpus} vCPU, ${b.vm.emulated ? 'emulated (no KVM)' : 'KVM'}` : 'runs in a VM (D89)')
      : mode === 'namespace' ? 'the rootless namespace sandbox'
      : k.vm ? 'asks for a VM ("vm" in xbin.json), but isolation is off here: it runs on the host' : 'no sandbox: xbind runs without --isolate';
    return html`<span class="sbxmode ${mode} ${running ? '' : 'idle'}" data-sbx-cell=${mode} title=${title}>${icon ? html`<bx-icon name=${icon}></bx-icon>` : nothing}${word}</span>${running ? nothing : html` <span class="muted hint">when it starts</span>`}`;
  }

  // What a component uses and what uses it: a target that names a component
  // is a link to its row; xbin, a capability or a path no tile has is shown
  // as written.
  _relLists(k) {
    const { usedBy, known } = this._rel();
    const uses = usesOf(k, known), by = usedBy.get(k.path) || [];
    const link = (p, label = p) => html`<a class="path" tabindex="0" data-comp-go=${p} @click=${() => this._goComp(p)}
      @keydown=${(e) => { if (e.key === 'Enter') this._goComp(p); }}>${label}</a>`;
    const none = html`<li class="muted">nothing</li>`;
    return html`<div class="rel">
      <div data-comp-uses>
        <h5>Uses</h5>
        <ul>${uses.length ? uses.map((u) => html`<li data-use=${u.target}>
          ${u.comp === u.target ? link(u.target) : u.comp === k.path ? html`<span class="mono">${u.target}</span> <span class="muted">its own</span>`
            : u.comp ? html`<span class="mono">${u.target}</span> <span class="muted">in</span> ${link(u.comp)}` : html`<span class="mono">${u.target}</span>`}
          <span class="role">${u.role}</span></li>`) : none}</ul>
      </div>
      <div data-comp-usedby>
        <h5>Used by</h5>
        <ul>${by.length ? by.map((u) => html`<li data-used-by=${u.from}>${link(u.from)} <span class="role">${u.role}</span></li>`) : none}</ul>
      </div>
    </div>`;
  }

  // Component detail (expanded): its state and times in words, what it uses
  // and what uses it, who can reach it (the access relations — the reverse
  // of the access map, per tile) and the live backend runtime.
  _compDetail(k, b) {
    const acc = this._access[k.path];
    const st = compState(k, b);
    const fact = (key, val, attr = '') => html`<span data-fact=${attr || key}><span class="k">${key}</span> <span>${val}</span></span> `;
    return html`<div class="detail" style="grid-template-columns:1fr">
      <div class="facts">
        ${fact('state', st)}
        ${st === 'failed' && b?.retry ? retryWords(b.retry).map((w, i) => fact(i ? 'attempt' : 'retry', w, i ? 'attempt' : 'retry')) : nothing}
        ${st === 'failed' && b?.error ? fact('error', html`<span class="err-pill">${b.error}</span>`) : nothing}
        ${k.createdAt ? fact('created', html`<span class="mono" title="when its directory was made on this filesystem">${when(k.createdAt)}</span>`) : nothing}
        ${k.changedAt ? fact('last change', html`<span class="mono">${when(k.changedAt)}</span>`, 'changed') : nothing}
      </div>
      ${this._relLists(k)}
      <div>
        <h5>Access: who can reach this tile</h5>
        ${acc === undefined || acc === null ? html`<span class="muted">loading…</span>`
          : acc.error ? html`<span class="err-pill">${acc.error}</span>`
          : html`
            ${acc.org ? html`<div class="mono" style="margin-bottom:4px">org: ${acc.org}</div>` : nothing}
            ${(acc.entries ?? []).length === 0 ? html`<span class="muted">no users or teams have access (admins always do)</span>` : html`
            <table class="tbl"><tr><th>who</th><th>level</th><th>via</th></tr>
              ${acc.entries.map((e) => html`<tr>
                <td><bx-icon name=${e.kind === 'team' ? 'people' : 'person'} label=${e.kind === 'team' ? 'team' : 'person'}></bx-icon> <span class="mono">${e.id}</span></td>
                <td><span class="pill">${e.level}</span></td>
                <td class="muted">${e.source}</td></tr>`)}
            </table>`}
            <a class="link" @click=${() => this._emit('bx-admin-tab', 'map')}>full access map →</a>`}
      </div>
      ${b ? html`<div style="margin-top:8px"><h5>Runtime</h5>${this._bkDetail(b)}</div>` : nothing}
    </div>`;
  }

  // Vault banner at the top of the overview: unmissable when the barrier is
  // sealed/unconfigured (stateful components are held), quiet when healthy.
  _vaultBanner() {
    const st = this.vaultStatus;
    if (!st) return nothing;
    const goVault = () => this._emit('bx-admin-tab', 'vault');
    if (st.mode === 'sealed') {
      return html`<div class="vault-banner sealed" @click=${goVault}
        title="open the vault tab to unseal">
        <bx-icon name="lock"></bx-icon><span>VAULT SEALED — encrypted resources are unmounted and stateful components are HELD.
        Click to unseal.</span></div>`;
    }
    if (st.mode === 'unconfigured') {
      return html`<div class="vault-banner sealed" @click=${goVault}
        title="open the vault tab to set a passphrase">
        <bx-icon name="lock"></bx-icon><span>VAULT UNCONFIGURED — secret & resource storage is refused until a passphrase is set.
        Click to set one.</span></div>`;
    }
    if (st.mode === 'plaintext') {
      return html`<div class="vault-banner warn" @click=${goVault}>
        <bx-icon name="warning"></bx-icon><span>vault: plaintext at rest (dev mode) — click to encrypt.</span></div>`;
    }
    return html`<div class="vault-banner ok"><bx-icon name="ok"></bx-icon><span>vault unsealed — encryption at rest active</span></div>`;
  }

  _isOffloaded(k) { return k.state === 'offloaded' || k.state === 'offloaded-full'; }
};
