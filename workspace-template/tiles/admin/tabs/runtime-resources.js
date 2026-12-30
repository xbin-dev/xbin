// tabs/runtime-resources.js — runtime → resources, a part of
// <bx-admin-runtime> (runtime.js; split out by view, D323). Two tabs of its
// own, deep-linked in the hash (#resources, #resources/tab=brokered): live
// usage — the host card, how near the server is to its ends (capacity.js),
// the active sandboxes (active-chart.js), the workspace totals, the live per-tile stats table (CPU / memory / I/O
// sampled by xbind) and under it the sessions on several tiles (several.js,
// D441), which are none of the tiles' — and the brokered resources by type, every column
// with an order sortable. ResourcesView(Base) is a mixin over the element's
// shared state (the /runtime snapshot it polls, the bus-rate ring).
//
// The charts of live usage are <bx-chart>s of one group (D389, charts.js):
// the active sandboxes, the totals, every tile's cells and its opened row
// share one cursor, each saying its value at that time; the samples of
// every tile sit on one grid of 2-second buckets (chart-model.js gridOf).
// On an xbind without /vendor/bx-chart.js they are drawn as before
// (FALLBACK below).
import { html, nothing, svg } from 'lit';
import { fmtBytes, fmtDur, guardLines, rebootCell, rebootLines } from '../shared.js';
import { activeOf } from './sbx-model.js';
import { nextSort, resCols, sortResources } from './runtime-model.js';
import { bucketsOf, gridOf, sumBuckets } from './chart-model.js';
import { GROUPS, hasChart, WithChart } from './charts.js';
import { ended, severalSection } from './several.js';
import { capacityBlock } from './capacity.js';
import './active-chart.js';

// the resources view's tabs, in the hash as tab=<id> (usage is the default)
export const RES_TABS = [['usage', 'Live usage'], ['brokered', 'Brokered resources']];
export const RES_STATE = { tab: 'usage', type: '', sort: '', range: '' };

// One metric's current value: read and write as two parts, never joined by
// a separator character.
const rw = (r, w) => html`<span class="parts"><span>r ${r}</span> <span>w ${w}</span></span>`;

export const ResourcesView = (Base) => class extends WithChart(Base) {
  // the Resources host card's VM line (GET /vm: availability, policy, use)
  _vmSummary() {
    const v = this._vm;
    if (!v) return '…';
    const st = v.status || {}, p = v.policy || {}, u = v.used || { vms: 0, memMiB: 0 };
    if (!st.available) return 'unavailable';
    const on = [p.terminals && 'terminals', p.backends && 'backends'].filter(Boolean).join(' + ') || 'switched off';
    return html`<span class="parts"><span>${st.emulated ? 'emulated' : 'KVM'}</span> <span>${on}</span> <span>${u.vms} of ${p.maxVMs} running</span></span>`;
  }

  // The terminal guards (docs/isolation.md): mount = seccomp (a terminal's
  // mount table is frozen), read = Landlock (the secret files can't be read
  // even if it weren't). Green when the kernel supports each; what a missing
  // one means is said under the card (guardLines).
  _guardStatus(p) {
    p = p || {};
    const mark = (on) => (on ? html`<bx-icon class="st-healthy" name="check" label="on"></bx-icon>` : html`<bx-icon class="st-failed" name="xmark" label="off"></bx-icon>`);
    const land = p.landlock ? html`${mark(true)} (ABI ${p.landlockAbi})` : mark(false);
    return html`<span class="parts" title="the seccomp mount guard, the Landlock read guard"><span>mount ${mark(p.seccomp)}</span> <span>read ${land}</span></span>`;
  }

  // One tab per resource type; per-type columns (bus: live events/min from
  // the cumulative counter sampled every poll — see load()).
  static resTypeOrder = ['filesystem', 'sqlite', 'kv', 'blob', 'bus', 'cron'];

  _busRate(id) {
    const ring = this._busRing?.get(id);
    if (!ring || ring.length < 2) return null;
    // events in the trailing ≤60s window, scaled to a minute
    const last = ring[ring.length - 1];
    let first = ring[0];
    for (const s of ring) { if (last.t - s.t <= 65000) { first = s; break; } }
    const dtMin = (last.t - first.t) / 60000;
    if (dtMin <= 0) return null;
    return Math.max(0, (last.n - first.n) / dtMin);
  }

  _resState(patch) { this._rs = { ...this._rs, ...patch }; this._writeHash(); }

  // The brokered resources by type: a table whose every column sorts (the
  // usage table's header), numbers as numbers; the API's order by default.
  _resourcesSection(resources) {
    if (!resources || !resources.length) {
      return html`<p class="muted" data-res-empty>no brokered resources provisioned yet — declare them in a <span class="mono">scope.json</span> (kv, blob, bus, cron, sqlite, filesystem). See <a href="/docs/resources.md" target="_blank">docs/resources.md</a>.</p>`;
    }
    const order = this.constructor.resTypeOrder;
    const types = order.filter((t) => resources.some((r) => r.type === t))
      .concat([...new Set(resources.map((r) => r.type))].filter((t) => !order.includes(t)));
    const active = types.includes(this._rs.type) ? this._rs.type : types[0];
    const cols = resCols(active);
    const rows = sortResources(resources.filter((r) => r.type === active), this._rs.sort, (id) => this._busRate(id));
    const cell = (r, c) => {
      switch (c) {
        case 'id': return html`<td class="mono" title=${r.id}>${r.id}</td>`;
        case 'size': return html`<td class="num mono">${r.size ? fmtBytes(r.size) : '—'}</td>`;
        case 'events/min': { const v = this._busRate(r.id);
          return html`<td class="num mono">${v == null ? '…' : v < 10 ? v.toFixed(1) : Math.round(v)}</td>`; }
        case 'events total': return html`<td class="num mono">${r.events || 0}</td>`;
        default: return html`<td class="muted">${r.detail || ''}</td>`;
      }
    };
    const th = (c) => {
      const s = this._rs.sort, on = s === c || s === `-${c}`, desc = s === `-${c}`;
      const num = c === 'size' || c === 'events/min' || c === 'events total';
      return html`<th class="sortable ${num ? 'num' : ''}" data-res-sort=${c}
          aria-sort=${on ? (desc ? 'descending' : 'ascending') : 'none'}>
        <button @click=${() => this._resState({ sort: nextSort(s, c, c !== 'id' && c !== 'detail') })}>${c}${on
          ? html` <bx-icon name=${desc ? 'chevron-down' : 'chevron-up'} label=${desc ? 'descending' : 'ascending'}></bx-icon>` : nothing}</button></th>`;
    };
    return html`
      <div class="strip" style="gap:4px" data-res-types>
        ${types.map((t) => html`<button class="chip ${t === active ? 'on' : ''}" aria-pressed=${t === active ? 'true' : 'false'} data-res-type=${t}
          @click=${() => this._resState({ type: t, sort: '' })}>${t}
          <span class="muted">${resources.filter((r) => r.type === t).length}</span></button>`)}
      </div>
      <table class="stats restab" data-res-table=${active}>
        <tr>${cols.map(th)}</tr>
        ${rows.map((r) => html`<tr data-res-row=${r.id}>${cols.map((c) => cell(r, c))}</tr>`)}
      </table>`;
  }

  // ---- live per-tile stats (runtime → resources) --------------------------
  // CPU / memory / I/O rates sampled by xbind (cgroup leaves, /proc fallback;
  // internal/runner/stats.go), polled with the rest of /runtime every 2s.

  // FALLBACK (an xbind without /vendor/bx-chart.js, D389): the drawing from
  // before the chart component, kept as it was — _stSpark, the cell over it,
  // _stSparkN and the totals and the opened row drawn with them.
  // Multi-line SVG sparkline over a stats series. keys/colors pick up to two
  // fields of each point; scaled to the window max (shared across lines).
  // colors are series classes (runtimeCss .s0–.s5: the ANSI chart order).
  _stSpark(series, keys, colors, w = 84, ht = 18) {
    if (!series || series.length < 2) return html`<span class="muted hint">—</span>`;
    let max = 0;
    for (const p of series) for (const k of keys) max = Math.max(max, p[k] || 0);
    const step = w / (series.length - 1);
    const pts = (k) => series.map((p, i) =>
      `${(i * step).toFixed(1)},${(ht - (max ? ((p[k] || 0) / max) : 0) * (ht - 2) - 1).toFixed(1)}`).join(' ');
    const p1 = pts(keys[0]);
    const p2 = keys[1] ? pts(keys[1]) : '';
    return html`<svg class="spark" width=${w} height=${ht} viewBox="0 0 ${w} ${ht}">
      <polyline class=${colors[0]} points=${p1} fill="none" stroke-width="1.2"></polyline>
      ${p2 ? svg`<polyline class=${colors[1]} points=${p2} fill="none" stroke-width="1.2"></polyline>` : nothing}
    </svg>`;
  }

  // ---- the charts (D389) --------------------------------------------------
  // a snapshot came: a session stopped here that it no longer has is gone
  _severalEnded(rt) { ended(this, (rt.stats?.several || []).map((s) => s.id)); }

  // the tab's grid: every tile's samples in 2-second buckets from the
  // oldest; one a snapshot
  _stGridOf(stats) {
    if (this._stGridFor !== stats) {
      this._stGridFor = stats;
      this._stGrid = gridOf([...(stats?.tiles || []), ...(stats?.several || [])].map((t) => t.series), stats?.active?.intervalSec || 2);
    }
    return this._stGrid;
  }

  // a metric of a tile as the chart's series: one a key (read, write)
  _stSeries(t, m, grid) {
    return m.keys.map((k, j) => ({ id: k, label: m.keys.length > 1 ? (j ? 'w' : 'r') : '', unit: m.unit, kind: 'line',
      tone: Number(m.colors[j].slice(1)), values: bucketsOf(t.series, grid, (p) => p[k] || 0) }));
  }

  // a cell: the value at the cursor (the latest at rest) over its sparkline
  _stChartCell(t, m, grid) {
    return html`<div class="stcell bxc"><bx-chart compact data-st-chart=${m.label} group=${GROUPS.resources}
      .t0=${grid.t0} .step=${grid.step} .series=${this._stSeries(t, m, grid)}></bx-chart></div>`;
  }

  // a chart of the opened row or of the totals: the metric's name, then
  // its values at the cursor; axes and the tooltip
  _stChart(m, series, grid, cls, id) {
    return html`<div class="stchart bxc ${cls}"><bx-chart data-st-chart=${id} group=${GROUPS.resources} heading=${m.label}
      .t0=${grid.t0} .step=${grid.step} .series=${series}></bx-chart></div>`;
  }

  // One metric cell: current value over its sparkline (FALLBACK).
  _stCell(t, keys, colors, fmt) {
    return html`<div class="stcell">
      <span class="stval">${fmt(t.cur)}</span>
      ${this._stSpark(t.series, keys, colors)}
    </div>`;
  }

  // Sort on a ~1-minute moving average (last 30 points at 2s), not the
  // instantaneous sample — otherwise rows reshuffle on every poll.
  _stAvg(t, keys) {
    const s = t.series || [];
    const tail = s.slice(-30);
    if (!tail.length) return 0;
    let sum = 0;
    for (const p of tail) for (const k of keys) sum += p[k] || 0;
    return sum / tail.length;
  }

  _stSortKey(t) {
    switch (this._stSort.col) {
      case 'tile': return t.path;
      case 'org': return t.owner || '';
      case 'mem': return this._stAvg(t, ['mem']);
      case 'io': return this._stAvg(t, ['rbps', 'wbps']);
      case 'iops': return this._stAvg(t, ['riops', 'wiops']);
      case 'pids': return this._stAvg(t, ['pids']);
      default: return this._stAvg(t, ['cpu']);
    }
  }

  // (a phone's width has no room for i/o, iops and pids: they are a wide one's)
  _stTh(col, label, title) {
    const s = this._stSort;
    return html`<th class="sortable ${['io', 'iops', 'pids'].includes(col) ? 'no-phone' : ''}" title=${title || ''}
      @click=${() => { this._stSort = { col, dir: s.col === col ? -s.dir : (col === 'tile' || col === 'org' ? 1 : -1) }; }}>
      ${label}${s.col === col ? html` <bx-icon name=${s.dir > 0 ? 'chevron-up' : 'chevron-down'} label=${s.dir > 0 ? 'ascending' : 'descending'}></bx-icon>` : ''}</th>`;
  }

  // The four chart specs shared by cells and the expanded view. I/O series
  // are syscall-level (all file activity incl. FUSE-backed resources).
  // Series colours are classes: the chart colours, the six normal ANSI tokens
  // in the order blue, magenta, cyan, green, yellow, red (D184).
  // `unit` is the chart's (bx-chart formatValue): cpu is a percent of a core.
  static stMetrics = [
    { label: 'cpu', keys: ['cpu'], colors: ['s0'], unit: 'percent', fmt: (c) => `${(c.cpu || 0).toFixed(1)}%` },
    { label: 'mem', keys: ['mem'], colors: ['s3'], unit: 'bytes', fmt: (c) => fmtBytes(c.mem || 0) },
    { label: 'i/o r+w', keys: ['rbps', 'wbps'], colors: ['s0', 's1'], unit: 'bytes-per-s', fmt: (c) => rw(`${fmtBytes(c.rbps || 0)}/s`, `${fmtBytes(c.wbps || 0)}/s`) },
    { label: 'iops r+w', keys: ['riops', 'wiops'], colors: ['s0', 's1'], unit: 'per-s', fmt: (c) => rw(Math.round(c.riops || 0), Math.round(c.wiops || 0)) },
  ];

  // N-line sparkline over precomputed numeric arrays (shared max). Used by
  // the totals charts, where one line per org can exceed _stSpark's two.
  _stSparkN(lines, w = 220, ht = 44) {
    const len = Math.max(0, ...lines.map((l) => l.vals.length));
    if (len < 2) return html`<span class="muted hint">gathering…</span>`;
    let max = 0;
    for (const l of lines) for (const v of l.vals) max = Math.max(max, v);
    const step = w / (len - 1);
    return html`<svg class="spark" width=${w} height=${ht} viewBox="0 0 ${w} ${ht}">
      ${lines.map((l) => svg`<polyline class=${l.color} fill="none" stroke-width="1.3"
        points=${l.vals.map((v, i) => `${((i + (len - l.vals.length)) * step).toFixed(1)},${(ht - (max ? v / max : 0) * (ht - 2) - 1).toFixed(1)}`).join(' ')}></polyline>`)}
    </svg>`;
  }

  // the i-th org's series: the chart colours in their order, cycling
  static orgSeries = (i) => i % 6;

  // Workspace totals: each metric summed across tiles point-by-point
  // (series share the sampler's cadence; aligned on the tail). "by org"
  // splits the sum into one line per owner.
  _stTotals(stats) {
    const tiles = stats?.tiles ?? [];
    if (!tiles.length) return nothing;
    const M = this.constructor.stMetrics;
    const val = (p, keys) => keys.reduce((s, k) => s + (p[k] || 0), 0);
    const sum = (list, keys) => {
      const len = Math.max(0, ...list.map((t) => (t.series || []).length));
      const out = new Array(len).fill(0);
      for (const t of list) {
        const ser = t.series || [];
        for (let i = 0; i < ser.length; i++) out[len - ser.length + i] += val(ser[i], keys);
      }
      return out;
    };
    let orgs = null;
    if (this._stTotOrg) {
      const buckets = new Map();
      for (const t of tiles) {
        const k = t.owner || 'workspace';
        if (!buckets.has(k)) buckets.set(k, []);
        buckets.get(k).push(t);
      }
      orgs = [...buckets.entries()];
    }
    if (hasChart) return this._stTotalsChart(stats, orgs);
    const chart = (m) => {
      const totalNow = tiles.reduce((s, t) => s + val(t.cur || {}, m.keys), 0);
      const lines = orgs
        ? orgs.map(([org, list], i) => ({ org, color: `s${this.constructor.orgSeries(i)}`, vals: sum(list, m.keys) }))
        : [{ color: m.colors[0], vals: sum(tiles, m.keys) }];
      return html`<div class="stchart">
        <div class="lbl">${m.label}
          <b> ${m.label === 'cpu' ? `${totalNow.toFixed(1)}%`
            : m.label.startsWith('iops') ? `${Math.round(totalNow)}/s`
            : `${fmtBytes(totalNow)}${m.label === 'mem' ? '' : '/s'}`}</b></div>
        ${this._stSparkN(lines)}
      </div>`;
    };
    return html`
      <h4 style="display:flex;align-items:center;gap:12px" title="the tiles' backends together: terminals and agent sessions aren't in them">Workspace totals
        <label class="muted" style="font:var(--bx-font-ui);letter-spacing:var(--bx-tracking-ui);text-transform:none;display:inline-flex;gap:6px;align-items:center">
          <input type="checkbox" .checked=${this._stTotOrg}
            @change=${(e) => { this._stTotOrg = e.target.checked; }}>
          By org</label></h4>
      <div class="stbig" style="padding:4px 0 2px">${M.map(chart)}</div>
      ${orgs && orgs.length > 1 ? html`<div class="strip" style="gap:12px;flex-wrap:wrap">
        ${orgs.map(([org], i) => html`<span class="muted mono">
          <span class="key-sq k${this.constructor.orgSeries(i)}"></span>${org}</span>`)}
      </div>` : nothing}`;
  }

  // the totals as charts (D389): a line, or a line an org, each summed a
  // bucket over the tab's grid
  _stTotalsChart(stats, orgs) {
    const tiles = stats.tiles;
    const M = this.constructor.stMetrics;
    const grid = this._stGridOf(stats);
    const val = (p, keys) => keys.reduce((s, k) => s + (p[k] || 0), 0);
    const sum = (list, keys) => sumBuckets(list.map((t) => bucketsOf(t.series, grid, (p) => val(p, keys))), grid.n);
    const chart = (m) => {
      const series = orgs
        ? orgs.map(([org, list], i) => ({ id: org, label: org, unit: m.unit, kind: 'line', tone: this.constructor.orgSeries(i), values: sum(list, m.keys) }))
        : [{ id: 'total', label: '', unit: m.unit, kind: 'line', tone: Number(m.colors[0].slice(1)), values: sum(tiles, m.keys) }];
      return this._stChart(m, series, grid, 'tot', `total ${m.label}`);
    };
    return html`
      <h4 style="display:flex;align-items:center;gap:12px" title="the tiles' backends together: terminals and agent sessions aren't in them">Workspace totals
        <label class="muted" style="font:var(--bx-font-ui);letter-spacing:var(--bx-tracking-ui);text-transform:none;display:inline-flex;gap:6px;align-items:center">
          <input type="checkbox" .checked=${this._stTotOrg}
            @change=${(e) => { this._stTotOrg = e.target.checked; }}>
          By org</label></h4>
      <div class="stbig" style="padding:4px 0 2px">${M.map(chart)}</div>
      ${orgs && orgs.length > 1 ? html`<div class="strip" style="gap:12px;flex-wrap:wrap">
        ${orgs.map(([org], i) => html`<span class="muted mono">
          <span class="key-sq k${this.constructor.orgSeries(i)}"></span>${org}</span>`)}
      </div>` : nothing}`;
  }

  _liveStatsSection(stats) {
    const tiles = stats?.tiles ?? [];
    const M = this.constructor.stMetrics;
    const f = (this._stFilter || '').trim();
    let rows = f ? tiles.filter((t) => t.path.startsWith(f) || (t.owner || '').startsWith(f)) : tiles.slice();
    const dir = this._stSort.dir;
    rows.sort((a, b) => {
      const ka = this._stSortKey(a); const kb = this._stSortKey(b);
      const c = typeof ka === 'string' ? ka.localeCompare(kb) : ka - kb;
      return c ? c * dir : a.path.localeCompare(b.path);
    });

    const head = html`<tr>
      ${this._stTh('tile', 'tile')}
      ${this._stGroup ? nothing : this._stTh('org', 'owner')}
      ${this._stTh('cpu', 'cpu %')}
      ${this._stTh('mem', 'memory')}
      ${this._stTh('io', 'i/o', 'read and write, syscall-level (includes resource and FUSE I/O)')}
      ${this._stTh('iops', 'iops', 'read and write operations per second')}
      ${this._stTh('pids', 'pids')}
    </tr>`;

    const grid = hasChart ? this._stGridOf(stats) : null;
    const row = (t) => {
      const open = this._stOpen === t.path;
      return html`<tr class="strow ${open ? 'on' : ''}" data-st-row=${t.path} @click=${() => { this._stOpen = open ? null : t.path; }}>
        <td class="mono">${t.path}</td>
        ${this._stGroup ? nothing : html`<td class="muted mono">${t.owner || '—'}</td>`}
        ${M.map((m) => html`<td class=${m.keys.length > 1 ? 'no-phone' : ''}>${grid ? this._stChartCell(t, m, grid) : this._stCell(t, m.keys, m.colors, (c) => m.fmt(c))}</td>`)}
        <td class="no-phone">${t.cur?.pids || 0}</td>
      </tr>
      ${open ? html`<tr><td colspan=${this._stGroup ? 6 : 7} class="stbig">
        ${M.map((m) => (grid ? this._stChart(m, this._stSeries(t, m, grid), grid, 'big', `${t.path} ${m.label}`) : html`<div class="stchart">
          <div class="lbl">${m.label}
            <b> ${m.fmt(t.cur || {})}</b></div>
          ${this._stSpark(t.series, m.keys, m.colors, 300, 56)}
        </div>`))}
      </td></tr>` : nothing}`;
    };

    // Group by org: bucket per owner ref ("org:…", "user:…", or workspace).
    let body;
    if (this._stGroup) {
      const buckets = new Map();
      for (const t of rows) {
        const k = t.owner || 'workspace';
        if (!buckets.has(k)) buckets.set(k, []);
        buckets.get(k).push(t);
      }
      const agg = (list, key) => list.reduce((s, t) => s + (this._aggVal(t, key)), 0);
      body = [...buckets.entries()].map(([org, list]) => html`
        <tr><td colspan="6" class="grouphd mono">${org} <span class="parts" style="float:right;font-weight:400">
          <span>${list.length} tile${list.length === 1 ? '' : 's'}</span> <span>cpu ${agg(list, 'cpu').toFixed(1)}%</span>
          <span>mem ${fmtBytes(agg(list, 'mem'))}</span> <span>i/o ${fmtBytes(agg(list, 'io'))}/s</span></span></td></tr>
        ${list.map(row)}`);
    } else {
      body = rows.map(row);
    }

    return html`
      <h4>Live tiles</h4>
      <div class="strip">
        <input placeholder="filter by name prefix…" .value=${this._stFilter}
          @input=${(e) => { this._stFilter = e.target.value; }} style="width:200px">
        <label class="muted" style="display:inline-flex;gap:6px;align-items:center">
          <input type="checkbox" .checked=${this._stGroup}
            @change=${(e) => { this._stGroup = e.target.checked; this._stSort = this._stGroup && this._stSort.col === 'org' ? { col: 'cpu', dir: -1 } : this._stSort; }}>
          Group by org</label>
        ${stats && !stats.cgroup ? html`<span class="muted hint" title="run under the installed service (systemd Delegate=yes) for exact whole-tree accounting">process-tree sampling</span>` : nothing}
      </div>
      ${rows.length === 0 ? html`<p class="muted">${tiles.length === 0
        ? 'no running backends — live stats appear when a tile’s backend runs.'
        : 'no tiles match the filter.'}</p>`
      : html`<table class="stats">${head}${body}</table>`}`;
  }

  _aggVal(t, key) {
    const c = t.cur || {};
    if (key === 'io') return (c.rbps || 0) + (c.wbps || 0);
    return c[key] || 0;
  }

  // ---- resources (runtime → resources): host health + brokered state ----
  // The host kernel (hostKernel; an older xbind sends none): its distribution
  // beside the release, the reboot cell beside the guard, and what says a
  // reboot is pending under the card.
  _resourcesView() {
    const rt = this._rt; if (!rt) return html`<span class="muted">loading…</span>`;
    const tab = RES_TABS.some(([id]) => id === this._rs.tab) ? this._rs.tab : 'usage';
    const n = (rt.resources || []).length;
    return html`
      <div class="subtabs" role="tablist" aria-label="resources">
        ${RES_TABS.map(([id, label]) => html`<button class="subtab" role="tab" data-res-tab=${id} aria-selected=${tab === id ? 'true' : 'false'}
          @click=${() => this._resState({ tab: id })}>${label}${id === 'brokered' ? html` <span class="muted">${n}</span>` : nothing}</button>`)}
      </div>
      ${tab === 'brokered' ? this._resourcesSection(rt.resources) : this._usageView(rt)}`;
  }

  _usageView(rt) {
    const h = rt.host || {};
    const kv = (label, val) => html`<div class="kv"><span>${label}</span> <b>${val}</b></div>`;
    return html`
      <div class="hostcard">
        ${kv('xbind', h.version)}
        ${kv('kernel', h.kernel || '—')}
        ${h.hostKernel?.distroName ? kv('os', h.hostKernel.distroName) : nothing}
        ${kv('pid', h.pid)}
        ${kv('euid', h.uid)}
        ${kv('cpus', h.numCPU)}
        ${kv('goroutines', h.goroutines)}
        ${kv('heap', fmtBytes((h.heapMB || 0) * 1e6))}
        ${kv('uptime', fmtDur(h.uptimeSec))}
        ${kv('isolation', h.isolate ? 'on (tier 3)' : (h.scopeUids ? 'uids (tier 2)' : 'off (tier 1)'))}
        ${h.isolate ? kv('rootfs', h.rootfs) : nothing}
        ${h.isolate ? kv('terminal guard', this._guardStatus(h.protections)) : nothing}
        ${rebootCell(h.hostKernel)}
        ${kv('VM sandboxes', html`<a class="link" data-vm-summary @click=${() => this._emit('bx-admin-tab', 'sandboxes')}
          title="runtime → sandboxes">${this._vmSummary()}</a>`)}
      </div>
      ${guardLines(h.protections, h.isolate)}
      ${rebootLines(h.hostKernel)}
      ${capacityBlock(this._cap)}
      <h4>Active sandboxes</h4>
      ${rt.stats?.active ? html`<bx-admin-active group=${GROUPS.resources} .active=${activeOf(rt.stats.active)} .range=${this._rs.range} pickTitle="Open them in runtime → sandboxes"
        @bx-active-range=${(e) => { this._resState({ range: e.detail }); this.load(); }}
        @bx-active-pick=${(e) => this._emit('bx-admin-tab', e.detail ? `sandboxes/cls=${e.detail}` : 'sandboxes')}></bx-admin-active>`
        : html`<p class="muted" data-active-none>this xbind doesn't count them here: <a class="link" @click=${() => this._emit('bx-admin-tab', 'sandboxes')}>runtime → sandboxes</a> lists every one</p>`}
      ${this._stTotals(rt.stats)}
      ${this._liveStatsSection(rt.stats)}
      ${severalSection(this, rt.stats?.several, hasChart ? this._stGridOf(rt.stats) : null, hasChart)}`;
  }
};
