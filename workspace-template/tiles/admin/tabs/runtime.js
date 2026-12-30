/**
 * <bx-admin-runtime view="components|resources" sub="…"> — the admin
 * console's runtime group. components (runtime-components.js): the tile
 * roster (manifest/principal view from /auth-overview merged with live
 * backend state), filtered and ordered from a control row, each row
 * expanding into what it uses and what uses it, who can reach it and the
 * backend's process/namespaces/egress detail, a tile's non-primary
 * deployments indented under its row, with lifecycle links and a code &
 * history drill-in (files, commits, diffs; here). resources
 * (runtime-resources.js): live usage — host health, the active sandboxes,
 * workspace totals, the live per-tile stats table (CPU / memory / I/O
 * sampled by xbind) — and the brokered resources by type, as two tabs. One
 * element for both sub-tabs: they share the /runtime snapshot this element
 * polls and the bus-rate ring sampled from it, so switching between them
 * keeps the history. Each view's filters, order and tab live in the hash
 * (`sub`, the router's drill-in: #components/org=org%3Asales&sort=-changed,
 * #resources/tab=brokered), so a deep link survives a reload (D323).
 * Reports through bx-admin-err / bx-admin-tab / bx-admin-refresh /
 * bx-admin-show-hidden.
 */
import { LitElement, html, nothing } from 'lit';
import { unsafeHTML } from 'lit';
import { xbinApi as api } from '/vendor/bx-kit.js';
import { diffHTML, hl, langFor } from '/vendor/bx-code.js';
import { base, runtimeCss, listsCss, severalCss, capacityCss } from '../admin-css.js';
import { fmtBytes, fmtDur, setLifecycle, WithFilter, WithRouter } from '../shared.js';
import { readState, writeState } from './runtime-model.js';
import { LongCache } from './sbx-model.js';
import { CapacityPoll } from './capacity.js';
import { ComponentsView, COMP_STATE } from './runtime-components.js';
import { ResourcesView, RES_STATE } from './runtime-resources.js';

export class BxAdminRuntime extends ResourcesView(ComponentsView(WithRouter(WithFilter(LitElement)))) {
  static properties = {
    view: { type: String },            // components | resources
    sub: { attribute: false },         // the hash's drill-in: the view's state (a query string)
    ov: { attribute: false },          // /auth-overview (components, counts)
    vaultStatus: { attribute: false }, // {initialized, sealed, mode, insecure} — the banner
    showHidden: { attribute: false },  // reveal hidden (state=hidden) tiles (D42)
    _rt: { state: true },       // /runtime snapshot {host, backends, stats, resources}
    _vm: { state: true },       // /vm (resources: the host card's VM line)
    _cap: { state: true },      // /capacity (resources: the gauges; null: this xbind has none)
    _rtOpen: { state: true },   // set of expanded component paths
    _busy: { state: true },     // comp path mid lifecycle change
    _codeComp: { state: true }, // component being browsed in the drill-in
    _codeTree: { state: true }, // its files
    _codeFile: { state: true }, // {path, content|binary|truncated}
    _codeLog: { state: true },  // its commits
    _codeDiff: { state: true }, // {rev, diff}
    _codeMode: { state: true }, // 'file' | 'diff'
    _cs: { state: true },       // components: filters and order (COMP_STATE)
    _rs: { state: true },       // resources: tab, type, order (RES_STATE)
    _compLimit: { state: true }, // components: rows drawn before "show more"
    _hit: { state: true },      // components: the row a uses / used-by link went to
    _stSort: { state: true },   // live-stats table sort {col, dir}
    _stTotOrg: { state: true }, // totals charts: split lines per org
    _stFilter: { state: true }, // live-stats name-prefix filter
    _stGroup: { state: true },  // live-stats: group rows by org
    _stOpen: { state: true },   // live-stats: tile (or a session on several) expanded into big charts
    _ending: { state: true },   // sessions stopped here that a snapshot still has (several.js)
    _q: { state: true },
    _cats: { state: true },
    _err: { state: true },
  };
  static styles = [base, runtimeCss, listsCss, severalCss, capacityCss];

  constructor() {
    super();
    this._rtOpen = new Set();
    this._q = ''; this._cats = new Set();
    this._access = {}; // per-component access relations, lazily loaded
    this._cs = { ...COMP_STATE }; this._rs = { ...RES_STATE }; this._compLimit = 400;
    this._long = new LongCache(); // the active sandboxes' day-long points, asked for at most once a minute
    this._capPoll = new CapacityPoll();
    this._stSort = { col: 'cpu', dir: -1 };
    this._stFilter = '';
    this._stGroup = false;
    this._stOpen = null;
  }
  connectedCallback() {
    super.connectedCallback();
    this.load();
    this._timer = setInterval(() => this.load(), 2000);
    // a link or Back to this view's drill-in: the router may not hand it over
    // (it compares with the drill-in it last wrote, not the one we did)
    this._onHashChange = () => {
      const sub = this._hashSub();
      if (sub === null) return;
      if (this.view === 'resources') this._rs = readState(sub, RES_STATE);
      else this._cs = readState(sub, COMP_STATE);
    };
    addEventListener('hashchange', this._onHashChange);
  }
  disconnectedCallback() {
    super.disconnectedCallback(); clearInterval(this._timer);
    removeEventListener('hashchange', this._onHashChange);
  }
  // A view's state comes from the hash: on the first render, on a switch of
  // sub-tab (the router hands over the new hash's drill-in, '' after a click
  // — a fresh view) and when the hash moves under us (Back, a link).
  willUpdate(changed) {
    if (changed.has('view') && changed.get('view') !== undefined) { this._codeComp = null; this._hit = null; }
    if (changed.has('view') || changed.has('sub')) {
      // a drill-in the router hands over came from the hash (a link, Back);
      // none: the hash, where closeCode put the state back after a click
      const sub = this.sub || (this._hashSub() ?? '');
      if (this.view === 'resources') this._rs = readState(sub, RES_STATE);
      else this._cs = readState(sub, COMP_STATE);
    }
  }
  // the hash's drill-in when it names this view (null: it names another, or an alias)
  _hashSub() {
    const [tab, ...rest] = location.hash.replace(/^#/, '').split('/');
    return tab === (this.view === 'resources' ? 'resources' : 'components') ? rest.join('/') : null;
  }
  // The router calls this on every change of tab, after it wrote the new
  // hash: a click on this view's tab (again: back to the list) wrote a bare
  // '#<tab>', and the view's state is put back; a hash with a drill-in (a
  // link, Back) is the router's to hand over, and stays.
  closeCode() {
    this._codeComp = null;
    const view = this.view === 'resources' ? 'resources' : 'components';
    if (location.hash === `#${view}`) this._writeHash();
  }

  // #<view>/<state>, replacing the entry (the router's convention); only
  // while the hash names this view (a click on another tab moved it on).
  _writeHash() {
    const view = this.view === 'resources' ? 'resources' : 'components';
    if (!location.hash.replace(/^#/, '').startsWith(view)) return;
    const q = view === 'resources' ? writeState(this._rs, RES_STATE) : writeState(this._cs, COMP_STATE);
    try { history.replaceState(null, '', `#${view}${q ? `/${q}` : ''}`); } catch { /* sandboxed */ }
  }

  // Polled every 2 s while the element is on screen (backend state, host
  // health, per-tile stats). Bus resources keep a ring of cumulative event
  // counts → events/min; a failed poll reports once per failure, a good one
  // does not clear the slot (the router's errors are not ours to clear).
  async load() {
    try {
      const usage = this.view === 'resources' && this._rs.tab !== 'brokered';
      // (the gauges with the first snapshot: nothing moves under them later)
      const [rt, cap] = await Promise.all([api('/runtime'), usage ? this._capPoll.get() : this._cap]);
      this._cap = cap;
      // the active sandboxes' day-long points, by a request of their own
      // while a long range is drawn (LongCache: at most once a minute)
      if (usage && this._long.need(this._rs.range, rt.stats?.active)) {
        this._long.take((await api('/runtime?long=1')).stats?.active);
      }
      if (rt.stats?.active) rt.stats.active = this._long.merge(rt.stats.active);
      const now = Date.now();
      this._busRing = this._busRing || new Map();
      for (const r of rt.resources || []) {
        if (r.type !== 'bus') continue;
        const ring = this._busRing.get(r.id) || [];
        ring.push({ t: now, n: r.events || 0 });
        while (ring.length > 40) ring.shift();
        this._busRing.set(r.id, ring);
      }
      this._rt = rt;
      this._severalEnded(rt);
      if (this.view === 'resources') this._vm = await api('/vm');
    } catch (e) { this._fail(e); }
  }
  refresh() { return this.load(); }

  render() {
    if (this.view === 'resources') return this._resourcesView();
    return this._codeComp ? this._codeView() : this._componentsView();
  }

  // ---- code & history (a drill-in from the component list) ----
  async _openCode(comp) {
    this._codeComp = comp; this._codeFile = null; this._codeDiff = null; this._codeMode = 'file';
    await this._loadCode();
    const files = this._codeTree?.files ?? [];
    const def = files.find((f) => f.path === 'index.html') || files.find((f) => f.path === 'xbin.json') || files[0];
    if (def) this._loadFile(def.path);
  }
  async _loadCode() {
    const c = encodeURIComponent(this._codeComp);
    try {
      const [tree, log] = await Promise.all([api(`/code/tree?component=${c}`), api(`/git/log?component=${c}`)]);
      this._codeTree = tree; this._codeLog = log;
    } catch (e) { this._fail(e); }
  }
  async _loadFile(path) {
    try {
      this._codeFile = await api(`/code/file?component=${encodeURIComponent(this._codeComp)}&file=${encodeURIComponent(path)}`);
      this._codeMode = 'file';
    } catch (e) { this._fail(e); }
  }
  async _loadDiff(rev) {
    try {
      const d = await api(`/git/diff?component=${encodeURIComponent(this._codeComp)}&rev=${encodeURIComponent(rev)}`);
      this._codeDiff = { rev, diff: d.diff ?? '' }; this._codeMode = 'diff';
    } catch (e) { this._fail(e); }
  }
  _fmtDate(iso) { try { return new Date(iso).toLocaleDateString(); } catch { return iso; } }

  _codeView() {
    if (!this._codeComp) return this._componentsView(); // reached only defensively; the list is the picker
    const tree = this._codeTree?.files ?? [];
    const log = this._codeLog?.commits ?? [];
    const noRepo = this._codeLog?.repo === false;
    return html`
      <div class="hd">
        <a class="link" @click=${() => { this._codeComp = null; }}>← components</a>
        <span class="path">${this._codeComp}</span>
        ${this._codeLog?.remote ? html`<span class="muted mono" title="git remote (origin)">${this._codeLog.remote.replace(/^https:\/\/|\.git$/g, '')}</span>` : nothing}
      </div>
      <div class="code">
        <div class="side">
          <div class="files">
            <div class="grouphd">files</div>
            ${tree.length ? tree.map((f) => html`
              <div class="row ${this._codeMode === 'file' && this._codeFile?.path === f.path ? 'on' : ''}"
                   @click=${() => this._loadFile(f.path)}>${f.path}</div>`)
              : html`<div class="row muted">—</div>`}
          </div>
          <div class="hist">
            <div class="grouphd">history</div>
            <div class="row ${this._codeMode === 'diff' && this._codeDiff?.rev === '' ? 'on' : ''}"
                 @click=${() => this._loadDiff('')}><bx-icon name="live"></bx-icon> uncommitted changes</div>
            ${noRepo ? html`<div class="row muted">not a git repo</div>`
              : log.length ? log.map((c) => html`
                <div class="row ${this._codeMode === 'diff' && this._codeDiff?.rev === c.hash ? 'on' : ''}"
                     @click=${() => this._loadDiff(c.hash)}>
                  <div>${c.subject}</div><div class="s parts"><span>${c.short}</span> <span>${c.author}</span> <span>${this._fmtDate(c.date)}</span></div>
                </div>`)
              : html`<div class="row muted">no commits touch this component</div>`}
          </div>
        </div>
        <div class="main">
          ${this._codeMode === 'diff'
            ? html`<pre class="diff hljs">${unsafeHTML(diffHTML(this._codeDiff?.diff))}</pre>`
            : this._codeFile
              ? (this._codeFile.binary ? html`<span class="muted">binary file (${this._codeFile.size} bytes)</span>`
                : this._codeFile.truncated ? html`<span class="muted">file too large to display (${this._codeFile.size} bytes)</span>`
                : html`<pre class="hljs"><code>${unsafeHTML(hl(this._codeFile.content ?? '', langFor(this._codeFile.path ?? '')))}</code></pre>`)
              : html`<span class="muted">select a file or a commit</span>`}
        </div>
      </div>`;
  }

  // ---- runtime detail (a component's, a deployment's) ----
  _toggleBk(path) {
    const s = new Set(this._rtOpen); s.has(path) ? s.delete(path) : s.add(path); this._rtOpen = s;
  }
  _flowTime(f) {
    const ageS = Math.max(0, (Date.now() - f.start) / 1000);
    const age = ageS < 60 ? (ageS | 0) + 's ago' : fmtDur(ageS) + ' ago';
    const dur = f.end ? (f.end - f.start) / 1000 : 0;
    return html`<span class="parts"><span>${age}</span> ${!f.end ? html` <span>open</span>` : dur >= 0.05 ? html` <span>${dur.toFixed(1)}s</span>` : nothing}</span>`;
  }

  _bkDetail(b) {
    const act = b.activity;
    const P = (...xs) => html`<span class="parts">${xs.filter((x) => x !== '' && x != null && x !== false).map((x) => html`<span>${x}</span> `)}</span>`;
    return html`<div class="detail">
      <div>
        <h5>Sandbox</h5>
        <div class="mono">${P({ vm: html`<bx-icon name="vm"></bx-icon> VM`, namespace: html`<bx-icon name="lock"></bx-icon> namespace sandbox`, host: 'none: host (no --isolate)' }[b.sandbox] || '—',
          b.vm && `${b.vm.memMiB} MiB`, b.vm && `${b.vm.vcpus} vCPU`, b.vm && (b.vm.emulated ? 'emulated' : 'KVM'))}</div>
        ${b.sandbox === 'vm' ? html`<div class="muted hint">pid, threads and namespaces here are the VM's host-side jail (the shim); its VMM holds the guest's memory — the cgroup line is what the VM uses</div>` : nothing}
        <a class="link hint" @click=${() => this._emit('bx-admin-tab', 'sandboxes')}>all sandboxes →</a>
      </div>
      <div>
        <h5>Process</h5>
        <div class="mono">${P(`runtime ${b.runtime || 'static'}`, `gen ${b.gen}`, `up ${fmtDur(b.uptimeSec)}`)}</div>
        <div class="mono">${P(`threads ${b.threads || '—'}`, `restarts ${b.restarts}`, `last req ${b.lastReqSec < 0 ? 'never' : fmtDur(b.lastReqSec) + ' ago'}`)}</div>
        ${b.cgroup ? html`<div class="mono">${P(`cgroup: ${fmtBytes(b.cgroup.memCurrent)}${b.cgroup.memMax > 0 ? ' / ' + fmtBytes(b.cgroup.memMax) : ''}`,
          `cpu ${(b.cgroup.cpuUsec / 1e6).toFixed(1)}s`, `${b.cgroup.pidsCurrent} pid(s)`)}</div>` : nothing}
        ${b.error ? html`<div class="err-pill"><bx-icon name="error"></bx-icon>${b.error}</div>` : nothing}
      </div>
      <div>
        <h5>Namespaces</h5>
        ${b.namespaces
          ? Object.entries(b.namespaces).map(([k, v]) => html`<div class="nsrow">${k}: <span class=${v.isolated ? 'iso' : 'shared'}>${v.isolated ? 'isolated' : 'shared'}</span> <span class="muted mono">${v.id}</span></div>`)
          : html`<span class="muted">shared with host (not sandboxed)</span>`}
      </div>
      <div>
        <h5>${act ? P('egress', `${fmtBytes(act.txBytes)}↑ ${fmtBytes(act.rxBytes)}↓`, `${act.active} active`) : 'egress'}</h5>
        ${b.netRef ? html`<div class="mono">${P(html`net ${b.netRef === 'org'
            ? html`<span class="pill" title=${(b.netRules ?? []).join('\n') || 'org network (no relay rules)'}><bx-icon name="org"></bx-icon>${b.netSource || 'org network'}</span>`
            : b.netRef}`, b.net && html`<span class="muted">${b.net}</span>`)}</div>` : nothing}
        ${b.netNote ? html`<div class="warn-line"><bx-icon name="warning"></bx-icon><span>${b.netNote}</span></div>` : nothing}
        ${(b.egress && b.egress.length) ? html`<div class="mono">${b.egress.join(', ')}</div>` : html`<span class="muted">${b.isolated ? 'no egress granted (deny-all)' : 'unrestricted (host network)'}</span>`}
        ${act && act.recent && act.recent.length ? html`
          <table class="flowtab"><tbody>
            ${act.recent.slice(0, 12).map((f) => html`<tr>
              <td class=${f.allowed ? 'flow-allow' : 'flow-deny'}>${f.allowed ? html`<bx-icon name="check" label="allowed"></bx-icon>` : html`<bx-icon name="error" label="denied"></bx-icon>`}</td>
              <td class="mono">${f.proto} ${f.dst}:${f.port}</td>
              <td class="mono">${fmtBytes(f.txBytes)}↑ ${fmtBytes(f.rxBytes)}↓</td>
              <td class="muted">${this._flowTime(f)}</td>
            </tr>`)}
          </tbody></table>` : nothing}
      </div>
    </div>`;
  }

  // Lifecycle toggle (docs/overview/14-lifecycle.md). Static components with no backend
  // still list, but only a running-backend runtime benefits — offer the toggle
  // for any runtime the owner may want paused.
  _lifecycleCell(k) {
    const st = k.state || 'enabled';
    const disabled = st !== 'enabled';
    // the row's actions are quiet buttons (product-ui §9: the accent is for
    // primary actions, not a column of links)
    return html`${disabled ? html`<span class="badge" title="not running">${st}</span> ` : nothing}
      <button class="act quiet" ?disabled=${this._busy === k.path}
        @click=${() => this._setLifecycle(k.path, disabled ? 'enabled' : 'disabled')}>${st === 'hidden' ? 'Unhide' : disabled ? 'Enable' : 'Disable'}</button>
      ${st !== 'hidden' ? html`<button class="act quiet" ?disabled=${this._busy === k.path} title="disabled and removed from sidebars until unhidden (D42)"
        @click=${() => this._setLifecycle(k.path, 'hidden')}>Hide</button>` : nothing}`;
  }

  async _setLifecycle(path, state) {
    this._busy = path;
    try {
      if (!await setLifecycle(path, state)) return; // declined
      this._emit('bx-admin-refresh');
    } catch (e) { this._fail(e); }
    finally { this._busy = null; }
  }
}

customElements.define('bx-admin-runtime', BxAdminRuntime);
