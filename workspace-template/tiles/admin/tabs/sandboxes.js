/**
 * <bx-admin-sandboxes> — the admin console's runtime → sandboxes tab (D112):
 * every sandbox xbind runs — each backend generation, terminal and agent
 * session, and the sandboxes a manager tile runs (D120), nested under its
 * backend — grouped by tile, and within a tile by deployment (main's rows
 * first, then each other deployment's under its name), with
 * how it is isolated (a VM, the namespace sandbox, or none on a host without
 * isolation), the host's health (isolation tier, guards, the host kernel and
 * whether a reboot into an installed one is pending, whether VMs can
 * start and what is missing), the VM budget in use per tile (and the tile
 * sandboxes' sub-budget, D120) and the VM policy editor, the VM disks on the
 * host, the tile sandboxes' definitions, health and policy
 * (<bx-admin-tile-sandboxes>, tilesbx.js), and what the sandbox layer
 * refused or failed at. Above the listing (D323): the active sandboxes
 * (active-chart.js: apps, terminals, sub-sandboxes, now and over the last
 * minutes) and the aggregate figures an operator reads first — by state,
 * isolation and org, the memory in use, the oldest — each a filter of the
 * listing (sbx-model.js), composed, in the hash (#sandboxes/cls=terminals);
 * the listing sorts its groups and, past GROUP_AT rows, opens folded by tile
 * or org. The sessions on several tiles (D441) are a group of their own, first
 * however it is grouped (several.js); Stop, on every terminal's and agent
 * session's row, ends it. Polls GET
 * /sandboxes every 2 s; the editor saves through PUT /vm/policy what the
 * admin set (zero = the default), never the effective values — the server
 * merges it onto the stored policy. Reports through bx-admin-err /
 * bx-admin-notice / bx-admin-tab.
 */
import { LitElement, html, nothing } from 'lit';
import { xbinApi as api, jbody } from '/vendor/bx-kit.js';
import { base, runtimeCss, sandboxesCss, activeCss, listsCss, severalCss } from '../admin-css.js';
import { fmtBytes, fmtDur, guardLines, rebootCell, rebootLines, WithRouter } from '../shared.js';
import { CLASSES, GROUP_AT, MODES, OPEN_ROWS, SEVERAL, SEVERAL_WORD, SORTS, LongCache, activeOf, aggregate, filterRows, groupRows, groupStats, isSession, isSeveral, placeOf, sortGroups, sortRows } from './sbx-model.js';
import { nextSort, readState, writeState } from './runtime-model.js';
import './tilesbx.js';
import './active-chart.js';
import { GROUPS } from './charts.js';
import { ended, ofMax, sinceWords, stopButton, tilesOf } from './several.js';

// a mode in words with its glyph (D184): a VM, the namespace sandbox, the host
const MODE_ICON = { vm: 'vm', namespace: 'lock', host: 'warning' };
const MODE_WORD = { vm: 'VM', namespace: 'ns', host: 'host' };
const modeLabel = (m) => (MODE_WORD[m] ? html`<bx-icon name=${MODE_ICON[m]}></bx-icon>${MODE_WORD[m]}` : m);
// a switch's state: its glyph and the word
const onOff = (b) => (b ? html`<bx-icon name="check"></bx-icon> on` : html`<bx-icon name="xmark"></bx-icon> off`);
// the listing's view state in the hash: one filter per figure, the text,
// the grouping (tile | org; '' = by tile, by org past GROUP_AT tiles) and
// the order (SORTS; '' = by name)
export const SBX_STATE = { cls: '', state: '', mode: '', org: '', q: '', group: '', sort: '', range: '' };
// the orgs the band names before "N more orgs"
const TOP_ORGS = 5;
const COLS = 11;
const FILTER_DIMS = ['cls', 'state', 'mode', 'org', 'q'];
const MODE_TITLE = {
  vm: 'a VM: its own kernel (D89)',
  namespace: 'the rootless namespace sandbox',
  host: 'no sandbox: xbind runs without --isolate',
};
// On a partitioned tile (docs/partitions.md): a person's partition's backend
// names its partition (metadata: who runs, never what it holds); a person's
// terminal or agent session is listed without its name (PD-09), and a
// person's terminal layer's disk without the person.
const PERSON_DISK = "a person's own terminal layer on a partitioned tile (the person isn't named)";
const partLabel = (e) => (e.partition ? html` <span class="pill sbx-part" data-sbx-partition=${e.partition}
    title="a person's partition's own instance: metadata only, never what it holds">${e.partition}</span>`
  : e.personal && !isSeveral(e) ? html` <span class="muted" data-sbx-personal title="a person's session on a partitioned tile: its name is theirs">a person's session</span>` : nothing);
// what a shared stat measures; a tile that runs no other deployment keeps one title
const scopeTitle = (s, split) => (s.scope === 'deployment' ? "this deployment's cgroup: every generation in it"
  : s.scope !== 'tile' ? '' : split ? "main's cgroup: every generation in it" : "the tile's cgroup: every generation");
const STAGE_TITLE = {
  refused: 'refused by policy: switched off, the VM budget or count, VMs unavailable here',
  start: "the sandbox or VM couldn't be set up or spawned",
  health: 'a VM backend never listened',
  exit: 'the sandbox layer itself died: the VM (exit 125) or the sandbox init (127)',
};
// The policy's fields, as the editor shows them.
const POLICY_FIELDS = [
  ['memMiB', 'memory per VM (MiB)'], ['vcpus', 'vCPUs per VM'], ['maxVMs', 'VMs at once'],
  ['budgetMiB', 'memory budget (MiB)'], ['diskGiB', 'VM terminal disk (GiB)'],
  ['tilesBudgetMiB', "tile sandboxes' budget (MiB)"],
];
// The policy's switches: terminals, backends, and the sandboxes manager tiles run (D120).
const POLICY_SWITCHES = ['terminals', 'backends', 'tiles', 'tilesEmulated'];
// The pieces a VM needs (GET /sandboxes health.vm.assets), by the VMM that needs them.
const PIECES = [
  ['kernel', 'vmlinux', 'both'], ['agent', 'xbin-vmagent', 'both'], ['mkfsErofs', 'mkfs.erofs', 'both'], ['bx', 'bx', 'both'],
  ['firecracker', 'firecracker', 'kvm'],
  ['qemu', 'qemu', 'emulation'], ['qemuBios', 'qemu bios', 'emulation'], ['qemuPvh', 'qemu pvh', 'emulation'], ['vhostVsock', 'vhost-vsock', 'emulation'],
];

export const mib = (n) => (n >= 1024 ? `${+(n / 1024).toFixed(1)} GiB` : `${n || 0} MiB`);
const ago = (t) => fmtDur((Date.now() - Date.parse(t)) / 1000) + ' ago';
// The tile deployment an entry runs for: '' for main, whose rows carry none.
// Generations count per deployment, so a tile's backends are keyed by
// (tile, deployment): each deployment has its own current generation.
const depOf = (e) => e.deployment ?? '';
// Stats of a leaf every generation of one deployment shares: "tile" on main's
// backends, "deployment" on another deployment's. Counted once per leaf (main's
// next generation moves to its own leaf once the tile runs another deployment,
// while the old one drains in the flat one), shown on that leaf's newest row.
const shared = (s) => s.scope === 'tile' || s.scope === 'deployment';
const statKey = (e) => (shared(e.stats) ? `${e.stats.scope}:${depOf(e)}:${e.leaf || ''}` : e.id);
// A tile's rows, main's (and every sandbox bound to no deployment) first, then
// each other deployment's in name order.
const byDeployment = (es) => {
  const m = new Map([['', []]]);
  for (const e of es) (m.get(depOf(e)) || m.set(depOf(e), []).get(depOf(e))).push(e);
  return [...m].sort(([a], [b]) => (a === b ? 0 : a === '' ? -1 : b === '' ? 1 : a < b ? -1 : 1));
};

export class BxAdminSandboxes extends WithRouter(LitElement) {
  static properties = {
    sub: { attribute: false },  // the hash's drill-in: the listing's state
    _d: { state: true },        // GET /sandboxes
    _pol: { state: true },      // the policy draft (null = not editing)
    _busy: { state: true },
    _f: { state: true },        // the listing's filters, grouping and order (SBX_STATE)
    _open: { state: true },     // groups opened (a folded listing) or closed (a short one)
    _all: { state: true },      // groups drawing every row, past OPEN_ROWS
    _allOrgs: { state: true },  // the band names every org
    _openFail: { state: true }, // failure rows opened to their whole error
    _ending: { state: true },   // sessions stopped here that a listing still has (several.js)
    _err: { state: true },
  };
  static styles = [base, runtimeCss, sandboxesCss, activeCss, listsCss, severalCss];

  constructor() {
    super();
    this._f = { ...SBX_STATE }; this._open = new Set(); this._all = new Set(); this._allOrgs = false;
    this._openFail = new Set(); this._pol = null;
    this._long = new LongCache(); // the active sandboxes' day-long points, asked for at most once a minute
  }
  willUpdate(changed) {
    if (changed.has('sub')) { // a drill-in from the hash (a link, Back) wins; none: the hash as this element left it
      const [tab, ...rest] = location.hash.replace(/^#/, '').split('/');
      this._f = readState(this.sub || (tab === 'sandboxes' ? rest.join('/') : ''), SBX_STATE);
    }
  }
  // a filter, the grouping or the order changed: the hash follows
  _set(patch) {
    this._f = { ...this._f, ...patch };
    this._open = new Set();
  }
  // #sandboxes/<state>, replacing the entry, after every render — also after
  // the router wrote a bare #sandboxes for a click on the tab it is on
  updated() {
    if (!location.hash.replace(/^#/, '').startsWith('sandboxes')) return;
    const q = writeState(this._f, SBX_STATE), want = `#sandboxes${q ? `/${q}` : ''}`;
    if (location.hash !== want) try { history.replaceState(null, '', want); } catch { /* sandboxed */ }
  }
  connectedCallback() {
    super.connectedCallback();
    this.load();
    this._timer = setInterval(() => this.load(), 2000);
    // a link or Back to a filter: the router may not hand it over (it
    // compares with the drill-in it last wrote, not the one we did)
    this._onHashChange = () => {
      const [tab, ...rest] = location.hash.replace(/^#/, '').split('/');
      if (tab === 'sandboxes') { this._f = readState(rest.join('/'), SBX_STATE); this._open = new Set(); }
    };
    addEventListener('hashchange', this._onHashChange);
  }
  disconnectedCallback() { super.disconnectedCallback(); clearInterval(this._timer); removeEventListener('hashchange', this._onHashChange); }

  async load() {
    try {
      const d = await api('/sandboxes');
      // the active sandboxes' day-long points, by a request of their own
      // while a long range is drawn (LongCache: at most once a minute)
      if (this._long.need(this._f.range, d.active)) this._long.take((await api('/sandboxes?long=1')).active);
      if (d.active) d.active = this._long.merge(d.active);
      this._d = d;
      ended(this, (d.sandboxes || []).map((e) => e.id));
    } catch (e) { this._fail(e); }
  }
  refresh() { return this.load(); }

  render() {
    const d = this._d;
    if (!d) return html`<span class="muted">loading…</span>`;
    const h = d.health || {};
    return html`
      ${this._healthCard(h)}
      ${h.isolation?.isolate ? this._budget(h.vm) : nothing}
      ${this._policy(h)}
      <h4>Active sandboxes</h4>
      <bx-admin-active group=${GROUPS.sandboxes} .active=${activeOf(d.active, d.sandboxes || [])} .on=${this._f.cls} .range=${this._f.range} pickTitle="Filter the listing to them"
        @bx-active-range=${(e) => { this._f = { ...this._f, range: e.detail }; this.load(); }}
        @bx-active-pick=${(e) => this._set({ cls: e.detail })}></bx-admin-active>
      ${this._band(d)}
      ${this._list(d)}
      ${h.isolation?.isolate || (d.tileSandboxes || []).length
        ? html`<bx-admin-tile-sandboxes .data=${d} .reload=${() => this.load()}></bx-admin-tile-sandboxes>` : nothing}
      ${this._disks(d.disks)}
      ${this._failures(d)}`;
  }

  // ---- health: isolation, guards, the host kernel, whether VMs can run here ----
  _healthCard(h) {
    const iso = h.isolation || {}, v = h.vm || {};
    const kv = (label, val) => html`<div class="kv"><span>${label}</span> <b>${val}</b></div>`;
    const p = iso.protections || {};
    const avail = v.available ? (v.emulated ? 'emulated' : 'kvm') : 'no';
    const hk = iso.hostKernel; // an older xbind sends none
    return html`<div class="hostcard" data-sbx-health>
        ${kv('isolation', iso.tier === 3 ? 'on (tier 3)' : iso.tier === 2 ? 'uids (tier 2)' : 'off (tier 1)')}
        ${iso.isolate ? kv('rootfs', iso.rootfs) : nothing}
        ${iso.isolate ? kv('terminal guard', html`<span class="parts" title="the seccomp mount guard, the Landlock read guard"><span>mount ${onOff(p.seccomp)}</span> <span>read ${onOff(p.landlock)}${p.landlock ? ` (ABI ${p.landlockAbi})` : ''}</span></span>`) : nothing}
        ${hk ? kv('kernel', hk.release || '—') : nothing}
        ${rebootCell(hk)}
        ${iso.isolate ? kv('uid range', iso.uidRange ? 'delegated' : html`<span class="st-failed" title=${iso.uidRangeNote || ''}><bx-icon name="warning"></bx-icon> single uid</span>`) : nothing}
        ${kv('tile limits', iso.cgroup ? html`<span title="each tile's memory, processes and share of the CPU (cgroup v2)">on</span>`
          : iso.isolate ? html`<span class="st-failed" data-limits-off title=${iso.cgroupNote || ''}><bx-icon name="warning"></bx-icon> off</span>` : html`<span title=${iso.cgroupNote || ''}>off</span>`)}
        ${kv('VM sandboxes', html`<span data-vm-avail=${avail}>${v.available ? (v.emulated ? 'yes — emulated (no KVM)' : 'yes — KVM') : 'no'}${v.forced ? ` (XBIN_VM_ACCEL=${v.forced})` : ''}</span>`)}
      </div>
      ${guardLines(p, iso.isolate)}
      ${rebootLines(hk)}
      ${!v.available && v.reason ? html`<div class="warn-line" data-vm-reason><bx-icon name="warning"></bx-icon><span>${v.reason}</span></div>` : nothing}
      ${v.available && v.emulated ? html`<div class="warn-line">${v.note}</div>` : nothing}
      ${this._assets(v)}`;
  }

  // What each VMM has here: a checklist of the pieces, and why a VMM can't run.
  _assets(v) {
    const have = v.assets || {};
    if (!Object.keys(have).length && !(v.missing || []).length) return nothing;
    const piece = ([k, label, who]) => html`<span class="sbx-piece ${have[k] ? 'ok' : 'no'}" data-piece=${k}
      title=${have[k] || `missing (${who === 'both' ? 'every VM' : who === 'kvm' ? 'VMs on KVM' : 'emulated VMs'} need it)`}><bx-icon name=${have[k] ? 'check' : 'xmark'}></bx-icon>${label}</span>`;
    return html`<div class="sbx-assets">
      ${PIECES.map(piece)}
      ${v.kvm ? html`<div class="muted sbx-why">KVM: ${v.kvm}</div>` : nothing}
      ${v.emulation ? html`<div class="muted sbx-why">emulation: ${v.emulation}</div>` : nothing}
    </div>`;
  }

  // ---- the VM budget: what running VMs hold, per tile ----
  _budget(v) {
    if (!v || !v.policy) return nothing;
    const p = v.policy, used = v.used || { vms: 0, memMiB: 0 }, tiles = v.usedTiles || { vms: 0, memMiB: 0 };
    const over = used.memMiB > p.budgetMiB || used.vms > p.maxVMs;
    const overTiles = tiles.memMiB > p.tilesBudgetMiB;
    const by = [...Object.entries(v.usedBy || {}), ...(v.usedSeveral ? [[SEVERAL_WORD, v.usedSeveral]] : [])].sort((a, b) => b[1].memMiB - a[1].memMiB);
    return html`<div class="sbx-budget" ?data-over=${over}>
      <div class="bar">${by.map(([t, u], i) => html`<span class="seg c${i % 6}"
        style="width:${Math.min(100, (u.memMiB / Math.max(1, p.budgetMiB)) * 100)}%"
        title="${t}: ${u.vms} VM${u.vms === 1 ? '' : 's'}, ${mib(u.memMiB)}"></span>`)}</div>
      <div class="lbl">VM memory <b>${mib(used.memMiB)}</b> of ${mib(p.budgetMiB)}, <b>${used.vms}</b> of ${p.maxVMs} VMs
        ${over ? html`<span class="warn-line"> — over the budget: it was lowered while these ran; new VMs are refused until they end</span>` : nothing}</div>
      ${p.tiles || tiles.vms ? html`<div class="lbl" data-vm-tiles-used>Tile sandboxes <b>${mib(tiles.memMiB)}</b> of ${mib(p.tilesBudgetMiB)}, <b>${tiles.vms}</b> VM${tiles.vms === 1 ? '' : 's'}
        ${overTiles ? html`<span class="warn-line"> — over their budget: new tile VMs are refused until these end</span>` : nothing}</div>` : nothing}
      ${by.length ? html`<div class="sbx-by">${by.map(([t, u], i) => html`<span class="pill"><span class="dot c${i % 6}"></span>${t} <b>${mib(u.memMiB)}</b></span>`)}</div>` : nothing}
    </div>`;
  }

  // ---- the VM policy (PUT /vm/policy) ----
  _policy(h) {
    const v = h.vm || {}, iso = h.isolation || {};
    if (!v.policy) return nothing;
    const p = v.policy;
    if (!iso.isolate) {
      return html`<div class="sbx-policy muted" data-vm-policy="off">VM sandboxes need isolation (<span class="mono">xbind --isolate</span>),
        so the policy can't be set here.</div>`;
    }
    if (!this._pol) {
      return html`<div class="sbx-policy" data-vm-policy="view">
        policy: terminals ${onOff(p.terminals)}, backends ${onOff(p.backends)},
        tile sandboxes ${onOff(p.tiles)}${p.tiles && v.emulated ? html` (emulated ${onOff(p.tilesEmulated)})` : ''}; ${mib(p.memMiB)} and ${p.vcpus} vCPU per VM,
        ${p.maxVMs} VMs, budget ${mib(p.budgetMiB)}${p.tiles ? ` (tiles ${mib(p.tilesBudgetMiB)})` : ''}, disk ${p.diskGiB} GiB
        <button class="act" data-edit-policy @click=${() => { this._pol = { ...(v.stored || {}) }; }}>Edit</button>
      </div>`;
    }
    const d = this._pol, stored = v.stored || {};
    const set = (patch) => { this._pol = { ...d, ...patch }; };
    const num = (k) => html`<input type="number" min="0" name=${k} .value=${d[k] ? String(d[k]) : ''} placeholder=${String(p[k])}
      @input=${(e) => set({ [k]: e.target.value === '' ? 0 : Number(e.target.value) })}>`;
    const effBudget = d.budgetMiB || (d.maxVMs || p.maxVMs) * (d.memMiB || p.memMiB);
    const warn = [];
    if (d.backends && v.emulated) warn.push('VMs run emulated here: a backend in a VM is several times slower.');
    if (stored.backends && !d.backends) warn.push('Running VM backends keep going; their next start fails with the reason.');
    if (effBudget < (v.used?.memMiB || 0)) warn.push(`The budget is below what running VMs hold (${mib(v.used.memMiB)}); new VMs are refused until they end.`);
    if (d.tilesBudgetMiB > effBudget) warn.push(`The tile sandboxes' budget can't exceed the VM budget (${mib(effBudget)}).`);
    if (d.tiles && v.emulated && !d.tilesEmulated) warn.push("VMs run emulated here: tile sandboxes can't use VM mode until emulation is allowed for them too.");
    if (d.tiles && v.emulated && d.tilesEmulated) warn.push('Emulated tile VMs are several times slower.');
    if ((stored.tiles && !d.tiles) || (v.emulated && stored.tilesEmulated && !d.tilesEmulated)) warn.push("Running tile VM sandboxes are stopped (their disks are kept); their next start is refused with the reason.");
    return html`<form class="sbx-policy editor" data-vm-policy="edit" @submit=${(e) => { e.preventDefault(); this._savePolicy(); }}>
      <label><input type="checkbox" name="terminals" .checked=${!!d.terminals} @change=${(e) => set({ terminals: e.target.checked })}> VM terminals and agent sessions</label>
      <label><input type="checkbox" name="backends" .checked=${!!d.backends} @change=${(e) => set({ backends: e.target.checked })}> VM backends (tiles with <span class="mono">"vm"</span> in xbin.json)</label>
      <label><input type="checkbox" name="tiles" .checked=${!!d.tiles} @change=${(e) => set({ tiles: e.target.checked })}> VM tile sandboxes (the sandboxes a manager tile with <span class="mono">cap:sandboxes</span> runs)</label>
      <label><input type="checkbox" name="tilesEmulated" .checked=${!!d.tilesEmulated} ?disabled=${!d.tiles} @change=${(e) => set({ tilesEmulated: e.target.checked })}> … also where VMs run emulated (no KVM)</label>
      <div class="sbx-fields">${POLICY_FIELDS.map(([k, label]) => html`<label>${label} ${num(k)}</label>`)}</div>
      <div class="muted hint">empty = the default (shown); the budget defaults to VMs × memory, the tile sandboxes' to half of it</div>
      ${warn.map((w) => html`<div class="warn-line"><bx-icon name="warning"></bx-icon><span>${w}</span></div>`)}
      <div>
        <button class="act go" type="submit" data-save-policy ?disabled=${this._busy}>Save</button>
        <button class="act" type="button" @click=${() => { this._pol = null; }}>Cancel</button>
      </div>
    </form>`;
  }

  async _savePolicy() {
    const d = this._pol;
    const body = {};
    for (const k of POLICY_SWITCHES) body[k] = !!d[k];
    for (const [k] of POLICY_FIELDS) body[k] = Number(d[k]) || 0;
    this._busy = true;
    try {
      await api('/vm/policy', jbody(body, 'PUT'));
      this._ok();
      this._pol = null;
      this._emit('bx-admin-notice', 'VM policy saved');
      await this.load();
    } catch (e) { this._fail(e); }
    this._busy = false;
  }

  // ---- the figures above the listing: each a filter (D323) ----
  _band(d) {
    const rows = d.sandboxes || [];
    const a = aggregate(rows, d.failureCounts);
    const f = this._f;
    const fig = (dim, val, n, word, lead = nothing, title = '') => html`<button class="fig ${f[dim] === val ? 'on' : ''}" data-sbx-fig=${`${dim}:${val}`}
        aria-pressed=${f[dim] === val ? 'true' : 'false'} title=${title || `filter the listing to ${word}`}
        @click=${() => this._set({ [dim]: f[dim] === val ? '' : val })}>${lead}<b class="n">${n}</b><span class="w">${word}</span></button>`;
    const modes = [...MODES.filter((m) => a.modes[m]), ...Object.keys(a.modes).filter((m) => !MODES.includes(m))];
    const orgs = this._allOrgs ? a.orgs : a.orgs.slice(0, TOP_ORGS);
    const more = a.orgs.length - orgs.length;
    const old = a.oldest;
    return html`<div class="agg" data-sbx-band>
      <span class="lbl">State</span><div class="figs">
        ${fig('state', 'running', a.states.running, 'running', nothing, "running: every sandbox listed, a backend's current generation included")}
        ${fig('state', 'draining', a.states.draining, 'draining', nothing, 'a backend generation a newer one replaced, still finishing its requests')}
        <button class="fig" data-sbx-fig="failed" title="what the sandbox layer refused or failed at since xbind started (not listed: see recent failures)"
          @click=${() => this.renderRoot.querySelector('#sbx-failures')?.scrollIntoView({ block: 'start' })}><b class="n">${a.failed}</b><span class="w">failed since start</span></button>
      </div>
      <span class="lbl">Isolation</span><div class="figs">
        ${modes.length ? modes.map((m) => fig('mode', m, a.modes[m], MODE_WORD[m] === 'ns' ? 'namespace' : MODE_WORD[m] || m,
          MODE_ICON[m] ? html`<bx-icon name=${MODE_ICON[m]}></bx-icon>` : nothing, MODE_TITLE[m])) : html`<span class="muted">nothing runs</span>`}
      </div>
      <span class="lbl">Org</span><div class="figs">
        ${orgs.map(([o, n]) => fig('org', o, n, o))}
        ${more > 0 ? html`<button class="fig" data-sbx-fig="more-orgs" @click=${() => { this._allOrgs = true; }}><b class="n">${more}</b><span class="w">more orgs</span></button>`
          : this._allOrgs && a.orgs.length > TOP_ORGS ? html`<button class="act quiet" @click=${() => { this._allOrgs = false; }}>Fewer</button>` : nothing}
        ${a.several ? fig('org', SEVERAL, a.several, SEVERAL_WORD, nothing, 'the sessions on several tiles: no one org\'s') : nothing}
        ${!a.orgs.length && !a.several ? html`<span class="muted">nothing runs</span>` : nothing}
      </div>
      <span class="lbl">Resources</span><div class="figs">
        <span class="fig plain" data-sbx-fig="mem" title=${a.measured ? "the memory the sampler measured, each cgroup leaf once" : 'nothing measured yet'}><b class="n">${a.measured ? fmtBytes(a.memBytes) : '—'}</b><span class="w">in use</span></span>
        ${a.reservedMiB ? html`<span class="fig plain" data-sbx-fig="reserved" title="the guest memory VMs reserve"><b class="n">${mib(a.reservedMiB)}</b><span class="w">reserved for VMs</span></span>` : nothing}
        ${old ? html`<button class="fig" data-sbx-fig="oldest" title="the sandbox up longest: order the listing by uptime" @click=${() => this._set({ sort: '-up' })}>
          <span class="w">Oldest</span><b class="n">${fmtDur(old.uptimeSec)}</b><span class="w mono">${placeOf(old)}</span></button>` : nothing}
      </div>
    </div>`;
  }

  // ---- the live list: groups (tiles, or orgs) of rows ----
  _list(d) {
    const all = d.sandboxes || [];
    const f = this._f;
    const rows = filterRows(all, f);
    const folded = rows.length > GROUP_AT;
    const tiles = new Set(rows.filter((e) => !isSeveral(e)).map((e) => e.tile)).size;
    const by = f.group || (folded && tiles > GROUP_AT ? 'org' : 'tile');
    const groups = sortGroups(groupRows(rows, by), f.sort);
    const isOpen = (k) => (folded ? this._open.has(k) : !this._open.has(k)); // folded: opened ones; short: all but closed ones
    const toggle = (k) => { const s = new Set(this._open); s.has(k) ? s.delete(k) : s.add(k); this._open = s; };
    const any = FILTER_DIMS.some((k) => f[k]);
    const nGroups = groups.filter((g) => g.key !== SEVERAL).length;
    const words = { org: (v) => (v === SEVERAL ? SEVERAL_WORD : v), cls: (v) => CLASSES.find((c) => c.id === v)?.word || v, mode: (v) => (v === 'namespace' ? 'namespace' : MODE_WORD[v] || v) };
    const th = (col, label, cls = '') => {
      const on = f.sort === col || f.sort === `-${col}` || (col === 'name' && !f.sort), desc = f.sort === `-${col}`;
      return html`<th class="sortable ${cls}" data-sbx-sort=${col} aria-sort=${on ? (desc ? 'descending' : 'ascending') : 'none'}
          title=${col === 'name' ? '' : `order the ${by === 'org' ? 'orgs' : 'tiles'} by their ${SORTS[col]}`}>
        <button @click=${() => { const n = nextSort(f.sort || 'name', col, col !== 'name'); this._set({ sort: n === 'name' ? '' : n }); }}>${label}${on
          ? html` <bx-icon name=${desc ? 'chevron-down' : 'chevron-up'} label=${desc ? 'descending' : 'ascending'}></bx-icon>` : nothing}</button></th>`;
    };
    return html`<h4>Sandboxes <span class="muted" style="font-weight:400">(${all.length})</span></h4>
      <div class="ctl" data-sbx-ctl>
        <input class="q" type="search" placeholder="filter by tile, user, name, owner or id…" aria-label="filter sandboxes" .value=${f.q}
          @input=${(e) => this._set({ q: e.target.value })}>
        <select data-sbx-group aria-label="group by" @change=${(e) => this._set({ group: e.target.value })}>
          <option value="" ?selected=${!f.group}>Grouped by ${folded && tiles > GROUP_AT ? 'org' : 'tile'} (default)</option>
          <option value="tile" ?selected=${f.group === 'tile'}>Grouped by tile</option>
          <option value="org" ?selected=${f.group === 'org'}>Grouped by org</option>
        </select>
        <select data-sbx-order aria-label="order" @change=${(e) => this._set({ sort: e.target.value })}>
          ${Object.entries(SORTS).flatMap(([k, w]) => (k === 'name' ? [['', 'By name'], ['-name', 'By name, reversed']] : [[`-${k}`, `Most ${w} first`], [k, `Least ${w} first`]]))
            .map(([v, w]) => html`<option value=${v} ?selected=${(f.sort || '') === v}>${w}</option>`)}
        </select>
        <span class="count-note" data-sbx-count>${rows.length} of ${all.length}${folded ? `, in ${nGroups} ${by === 'org' ? 'orgs' : 'tiles'}${nGroups < groups.length ? ` and ${SEVERAL_WORD}` : ''}` : ''}</span>
      </div>
      ${any ? html`<div class="filtered" data-sbx-filtered>filtered by
        ${FILTER_DIMS.filter((k) => f[k]).map((k) => html`<span class="pill" data-sbx-filter=${k}>${k === 'q' ? `“${f.q}”` : (words[k] || ((v) => v))(f[k])}</span>`)}
        <button class="act quiet" data-sbx-clear @click=${() => this._set({ cls: '', state: '', mode: '', org: '', q: '' })}><bx-icon name="xmark"></bx-icon> Clear filters</button></div>` : nothing}
      ${folded ? html`<p class="muted hint" data-sbx-folded>${rows.length} sandboxes: folded by ${by}. Open a ${by} to see its sandboxes, or narrow the listing with a figure or the filter.</p>` : nothing}
      <table class="sbx">
        <tr>${th('name', by === 'org' ? 'org, tile, kind' : 'tile, kind')}<th class="no-phone">mode</th><th>user</th><th class="no-phone">reserved</th>
          ${th('cpu', 'cpu', 'num')}${th('mem', 'mem', 'num')}${th('pids', 'pids', 'num no-phone')}${th('up', 'up', 'num')}<th class="gapl mid-only">pid</th><th class="mid-only">leaf</th><th></th></tr>
        ${groups.map((g) => this._groupBlock(g, by, isOpen(g.key), () => toggle(g.key)))}
        ${rows.length === 0 ? html`<tr><td class="muted" colspan=${COLS}>${all.length ? 'no matching sandboxes' : 'nothing is running in a sandbox right now'}</td></tr>` : nothing}
      </table>`;
  }

  // One group: its heading (a button: open or fold it) and, open, its rows —
  // a tile's nested as they belong (_tileRows), an org's under each tile.
  _groupBlock(g, by, open, toggle) {
    const st = groupStats(g.rows), several = g.key === SEVERAL, name = several ? SEVERAL_WORD : g.key;
    const owner = by === 'tile' && !several ? g.rows.find((e) => e.owner)?.owner : '';
    const head = html`<tr class="sbx-group ${several ? 'sbx-several' : by === 'tile' ? 'sbx-tile' : 'sbx-org'}" data-sbx-tile=${!several && by === 'tile' ? g.key : nothing} data-sbx-org=${!several && by === 'org' ? g.key : nothing} ?data-sbx-several=${several}><td colspan=${COLS}>
      <button class="grp" aria-expanded=${open ? 'true' : 'false'} data-sbx-group-key=${g.key} @click=${toggle}>
        <bx-icon name=${open ? 'caret-down' : 'caret-right'}></bx-icon>
        <span class="${several ? '' : 'mono'} gname">${name}</span>${owner ? html` <span class="muted">${owner}</span>` : nothing}
        <span class="muted parts"><span>${st.n} sandbox${st.n === 1 ? '' : 'es'}</span> ${st.reservedMiB ? html` <span>${mib(st.reservedMiB)} reserved</span>` : nothing}${st.mem ? html` <span>${fmtBytes(st.mem)} in use</span>` : nothing}${by === 'org' && !several ? html` <span>${new Set(g.rows.map((e) => e.tile)).size} tiles</span>` : nothing}</span>
      </button></td></tr>`;
    if (!open) return head;
    let body;
    if (several) body = sortRows(g.rows, this._f.sort).map((e) => this._row(e, 0, { curGen: () => 0, statsOn: new Set(), split: false }));
    else if (by === 'tile') body = this._tileRows(g.key, g.rows);
    else {
      body = groupRows(g.rows, 'tile').flatMap((t) => [html`<tr class="sbx-tile sbx-sub" data-sbx-tile=${t.key}><td colspan=${COLS} style="padding-left:18px">
        <span class="mono">${t.key}</span> <span class="muted">${t.rows.length} sandbox${t.rows.length === 1 ? '' : 'es'}</span></td></tr>`, ...this._tileRows(t.key, t.rows)]);
    }
    const cap = this._all.has(g.key) ? Infinity : OPEN_ROWS;
    return html`${head}${body.slice(0, cap)}${body.length > cap ? html`<tr class="more-row"><td colspan=${COLS}>
      <button class="act" data-sbx-more=${g.key} @click=${() => { this._all = new Set([...this._all, g.key]); }}>Show all ${body.length} rows of ${name}</button></td></tr>` : nothing}`;
  }

  // a tile's rows: main's first, then each other deployment's under its
  // name; a sandbox nested under the entry it belongs to
  _tileRows(tile, es) {
    // a deployment's backend generations share its cgroup leaf: count each
    // leaf once, and show its stats on its newest generation
    const leaves = new Map();
    for (const e of es) {
      if (!e.stats) continue;
      const k = statKey(e), had = leaves.get(k);
      if (!had || (e.gen || 0) >= (had.gen || 0)) leaves.set(k, e);
    }
    const statsOn = new Set([...leaves.values()].map((e) => e.id));
    // each deployment's highest generation is its current one — and each
    // person's partition's (a partitioned tile: its own instance, own gens)
    const genKey = (e) => (e.partition ? depOf(e) + '\u0000' + e.partition : depOf(e));
    const gens = new Map();
    for (const e of es) if (e.kind === 'backend') gens.set(genKey(e), Math.max(gens.get(genKey(e)) || 0, e.gen || 0));
    const curGen = (e) => gens.get(genKey(e)) || 0;
    // nest a sandbox under the entry it belongs to (parent) — a manager
    // tile's own sandboxes under its deployment's current backend
    // generation (D120); the rest at the top, main's first, then each other
    // deployment's under its name
    const ids = new Set(es.map((e) => e.id));
    const cur = (dep) => es.find((e) => e.kind === 'backend' && !e.partition && depOf(e) === dep && e.gen === (gens.get(dep) || 0))?.id;
    const parentOf = (e) => e.parent || (e.kind === 'tile' ? cur(depOf(e)) : undefined);
    const kids = new Map();
    for (const e of es) {
      const p = parentOf(e);
      if (p && ids.has(p)) (kids.get(p) || kids.set(p, []).get(p)).push(e);
    }
    const out = [];
    const split = es.some((e) => depOf(e));
    const at = { curGen, statsOn, split };
    const walk = (e, depth) => { out.push(this._row(e, depth, at)); for (const k of kids.get(e.id) || []) walk(k, depth + 1); };
    for (const [dep, top] of byDeployment(es.filter((e) => !parentOf(e) || !ids.has(parentOf(e))))) {
      if (dep) out.push(this._depHead(tile, dep, top));
      for (const e of top) walk(e, 0);
    }
    return out;
  }

  // a deployment beyond main: its name over its rows
  _depHead(tile, dep, top) {
    const gens = top.filter((e) => e.kind === 'backend').length;
    return html`<tr class="sbx-dep" data-sbx-tile=${tile} data-sbx-deployment=${dep}><td colspan=${COLS} class="hint" style="padding-left:14px">
        <span class="muted">deployment</span> <span class="pill mono">${dep}</span>
        <span class="muted parts"><span>${gens} generation${gens === 1 ? '' : 's'}</span> ${top.length > gens ? html` <span>${top.length - gens} other</span>` : nothing}</span>
      </td></tr>`;
  }

  // at: {curGen, statsOn: the rows that show a shared leaf's stats, split: the tile runs a deployment beyond main}
  _row(e, depth, at) {
    const s = e.stats, cur = e.gen === at.curGen(e), dep = depOf(e);
    // a backend's stats are its deployment's leaf (every generation there): shown on the newest
    const showStats = s && (!shared(s) || at.statsOn.has(e.id));
    const named = dep || (at.split ? 'main' : '');
    const m = (x) => (x ? html` <span class="muted">${x}</span>` : nothing);
    const kind = isSeveral(e) ? html`<span class="mtname"><span class="parts"><span>${e.kind}</span> ${m(e.label)}</span><span>${e.name || placeOf(e)}</span>${tilesOf(e.tiles)}${m(e.status)}</span>`
      : e.kind === 'backend' ? html`<span class="parts"><span>backend</span> ${m(named)}${m(`g${e.gen}`)}${cur ? nothing : m('draining')}</span> ${partLabel(e)}`
      : e.kind === 'agent' ? html`<span class="parts"><span>agent</span> ${m(e.label)}${m(e.name)}${m(e.status)}</span> ${partLabel(e)}`
      : e.kind === 'tile' ? html`<span class="parts"><span>tile sandbox</span> ${m(e.name)}${m(e.for && `for ${e.for}`)}${m(e.forUser)}</span>`
      : html`<span class="parts"><span>${e.kind}</span> ${m(e.name)}</span> ${partLabel(e)}`;
    return html`<tr data-sbx-id=${e.id} data-sbx-kind=${e.kind} data-sbx-mode=${e.mode} data-depth=${depth}
      data-sbx-deployment=${dep || nothing}>
      <td style="padding-left:${depth * 18}px">${depth ? html`<span class="muted">↳ </span>` : nothing}${kind}</td>
      <td class="no-phone"><span class="sbx-mode ${e.mode}" title=${MODE_TITLE[e.mode] || ''}>${modeLabel(e.mode)}</span>${e.accel === 'emulate' ? html` <span class="pill" title="QEMU's software emulation: no KVM here">emulated</span>` : nothing}${e.restricted ? html` <span class="pill" title="a restricted user's session: the D17d limits">limited</span>` : nothing}</td>
      <td class="mono">${e.user || '—'}</td>
      <td class="mono no-phone">${e.memMiB ? html`<span class="parts"><span>${mib(e.memMiB)}</span> <span>${e.vcpus} vCPU</span></span>` : '—'}</td>
      <td class="num">${showStats ? s.cpu.toFixed(1) + '%' : ''}</td>
      <td class="num" title=${showStats ? scopeTitle(s, at.split) : ''}>${showStats ? html`${fmtBytes(s.mem)}${ofMax(e.memMax)}` : ''}</td>
      <td class="num no-phone">${showStats ? s.pids : ''}</td>
      <td class="num" title=${sinceWords(e.started)}>${fmtDur(e.uptimeSec)}</td>
      <td class="mono muted gapl mid-only">${e.pid || '—'}</td>
      <td class="mono muted mid-only" title=${e.disk ? 'disk ' + e.disk : ''}>${e.leaf || ''}${e.disk ? html` <bx-icon name="database" label="has a disk"></bx-icon>` : ''}</td>
      <td class="acts">${isSession(e) ? stopButton(this, e) : nothing}</td>
    </tr>`;
  }

  // ---- VM disks on the host ----
  _disks(disks) {
    if (!disks || !disks.length) return nothing;
    return html`<h4>VM disks</h4>
      <table class="sbx">
        <tr><th>tile</th><th>size</th><th>on disk</th><th>in use</th><th>path</th></tr>
        ${disks.map((d) => html`<tr data-sbx-disk=${d.key}>
          <td class="mono">${d.tile || html`<span class="muted" title="no tile has this key now (deleted or renamed)">${d.key}</span>`}${d.sandbox
            ? html` <span class="muted" title=${"a tile sandbox's disk" + (d.sandboxUid ? ` (uid ${d.sandboxUid})` : '')} data-sbx-disk-sandbox=${d.sandbox}>sandbox ${d.sandbox}</span>` : nothing}${d.kind === 'person-terminal'
            ? html` <span class="muted" title=${PERSON_DISK} data-sbx-disk-person>a person's terminal layer</span>` : nothing}</td>
          <td class="num">${fmtBytes(d.apparentBytes)}</td>
          <td class="num" title="sparse: what it takes on the host">${fmtBytes(d.allocatedBytes)}</td>
          <td>${d.inUse ? html`<bx-icon name="check" label="in use"></bx-icon>` : html`<span class="muted">—</span>`}</td>
          <td class="mono muted">${d.path}</td>
        </tr>`)}
      </table>`;
  }

  // ---- what the sandbox layer refused or failed at ----
  _failures(d) {
    const fs = d.failures || [], c = d.failureCounts || {};
    const total = Object.values(c).reduce((a, b) => a + b, 0);
    const toggle = (i) => { const s = new Set(this._openFail); s.has(i) ? s.delete(i) : s.add(i); this._openFail = s; };
    return html`<h4 id="sbx-failures" data-sbx-failures>Recent failures <span class="muted" style="font-weight:400">
      ${total ? `since start: ${Object.entries(c).map(([k, n]) => `${k} ${n}`).join(', ')}` : '— none since start'}</span></h4>
      ${fs.length ? html`<table class="sbx">
        <tr><th>when</th><th>stage</th><th>tile</th><th>kind</th><th>mode</th><th>error</th></tr>
        ${fs.map((f, i) => html`<tr data-sbx-failure data-stage=${f.stage} style="cursor:pointer" @click=${() => toggle(i)}>
          <td class="mono">${ago(f.time)}${f.count > 1 ? html` <b title="the same failure, again">×${f.count}</b>` : nothing}</td>
          <td><span class="sbx-stage ${f.stage}" title=${STAGE_TITLE[f.stage] || ''}>${f.stage}</span></td>
          <td class="mono">${f.tile}${f.deployment ? html` <span class="pill" data-sbx-failure-deployment=${f.deployment}>${f.deployment}</span>` : nothing}${f.user ? html` <span class="muted">${f.user}</span>` : nothing}</td>
          <td>${f.kind}</td>
          <td>${modeLabel(f.mode)}</td>
          <td class="sbx-err">${this._openFail.has(i) || f.error.length <= 140 ? f.error : f.error.slice(0, 140) + '…'}</td>
        </tr>`)}
      </table>` : nothing}`;
  }
}
customElements.define('bx-admin-sandboxes', BxAdminSandboxes);
