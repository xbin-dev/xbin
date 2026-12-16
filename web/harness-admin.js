/**
 * <bx-harness-admin> — the workspace's coding agents (D339, D340;
 * docs/harnesses.md): the settings window's Workspace → Coding agents, and
 * the admin console's workspace → coding agents tab. A workspace admin's,
 * in their own session (docs/protocol/harnesses.md).
 *
 * One first row — auto-update (its switch, what it does, what xbin sends
 * while it is off), Check now, when the last check was — and one for the
 * turn hold (D344: agentTurnHold, saves wait for a coding agent's turn to
 * end; shown by an xbind that has it) and one for scheduled jobs (D346:
 * agentJobs, people's scheduled tile-agent jobs run) and one for keeping
 * agent sessions' model requests for their people (D354: the LLM
 * connector's sessions.keep, GET/PUT /llm/config; shown where the
 * connector says it, read-only where the host's file sets it) — then one table, a
 * row a coding agent: Shown (the workspace's bound, GET/PUT /agents/policy
 * `harnesses`), the coding agent, In use (the CLI's version, "Built in" or
 * "Updated <date>"), Latest, and its state as one element (Update, Up to
 * date, the working mark with Installing 2.1.350 or Checking, Failed and
 * Try again — its reason a line under the row). A row opens to its
 * packages and its releases, side by side: the image's own, each kept
 * release and the latest, with Use built-in, Use previous and Use.
 * Unavailable (no isolation…): the reason, and the Shown switches alone.
 *
 * It reads again on the `harnesses`, `workspace-settings` and `agents`
 * events and never polls while nothing runs; `poll` (ms) re-reads while an
 * install or a check runs, for a page whose socket the `harnesses` event
 * doesn't reach (the admin console's frame).
 *
 *   <bx-harness-admin>                                   the settings window
 *   <bx-harness-admin .fetcher=${xbin.fetch} .events=${(cb) => xbin.events.on(cb)} poll="2000">   a tile
 *
 * testApi(): the view it shows, its rows' states, open(id), whenIdle().
 */
import { LitElement, html, nothing, unsafeCSS } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import { liveCssText } from '/vendor/bx-live.js';
import { settingsCssText } from '/vendor/settings-css.js';
import { harnessCssText } from '/vendor/harness-css.js';
import {
  AUTO, NONE_SHOWN, checkedWords, stateOf, working, inUse, latestOf, notesOf, olderWords, busyWords, sources, pkgCols, keptWords, shownValue, full, PART_OF,
} from '/vendor/harness-words.js';
import { KEEP_WS, wsKeep } from '/vendor/keep-requests.js';

const API = '/api/xbin';
const ICON = { bad: 'error', warn: 'warning', info: 'info', ok: 'ok' };
const plainFetch = (u, o) => fetch(u, { credentials: 'same-origin', ...o });
// sigOf(view, id): what a row's message was about — its state, its release, its latest
const sigOf = (v, id) => { const h = v && (v.harnesses || []).find((x) => x.id === id); return h ? JSON.stringify([v.busy, h.state, h.error, h.shown, h.active, h.latest, h.update]) : ''; };
const json = (body, method = 'POST') => ({ method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });

export class BxHarnessAdmin extends LitElement {
  static properties = {
    fetcher: { attribute: false }, // (url, init) → Response: fetch, or a tile's xbin.fetch
    events: { attribute: false },  // (cb) → off: the event stream (default: the page's /ws/events)
    poll: { type: Number },        // ms: re-read while something runs (0: the events alone)
    settings: { attribute: false }, // the settings window's {me, page, close, show}
    _v: { state: true },           // GET /agent/harnesses (null: loading)
    _err: { state: true },         // why it can't be read: {status, text}
    _pol: { state: true },         // GET /agents/policy
    _ws: { state: true },          // GET /workspace-settings (agentTurnHold, D344)
    _lc: { state: true },          // GET /llm/config: the connector's sessions.keep (D354)
    _open: { state: true },        // the ids opened
    _msg: { state: true },         // {id?, tone, text}: what an action came to
    _act: { state: true },         // the action on its way: 'auto' | 'check' | 'update:<id>' | 'use:<id>' | 'shown:<id>'
  };

  static styles = [unsafeCSS(settingsCssText), unsafeCSS(liveCssText), unsafeCSS(harnessCssText)];

  constructor() {
    super();
    this.fetcher = null; this.events = null; this.poll = 0; this.settings = null;
    this._v = null; this._err = null; this._pol = null; this._ws = null; this._lc = null; this._open = new Set(); this._msg = null; this._act = '';
    this._run = 0;
  }

  connectedCallback() {
    super.connectedCallback();
    this._load();
    this._follow();
  }

  disconnectedCallback() {
    super.disconnectedCallback();
    for (const off of this._offs || []) off();
    this._offs = [];
    clearTimeout(this._t);
  }

  async _follow() {
    const on = (e) => {
      if (!e || !e.type) return;
      if (e.type === 'harnesses' || e.type === 'workspace-settings') this._load(false);
      else if (e.type === 'agents') this._load(true);
    };
    this._offs = [];
    if (typeof this.events === 'function') { this._offs.push(this.events(on)); return; }
    try {
      const es = await import('/vendor/events-socket.js');
      if (!this.isConnected) return;
      this._offs.push(es.onEvent(on), es.onReconnect(() => this._load(true)));
    } catch { /* no socket here: Check now and the actions still read it again */ }
  }

  _f(path, init) { return (this.fetcher || plainFetch)(API + path, init); }

  // read the view (and the bound on harnesses, which the Shown switches write); a later read wins
  async _load(policy = true) {
    const run = ++this._run;
    try {
      const [r, p, ws, lc] = await Promise.all([this._f('/agent/harnesses'), policy || !this._pol ? this._f('/agents/policy').catch(() => null) : null,
        this._f('/workspace-settings').catch(() => null), this._f('/llm/config').catch(() => null)]);
      if (run !== this._run) return;
      this._lc = lc && lc.ok ? await lc.json().catch(() => null) : null;
      if (p && p.ok) this._pol = await p.json().catch(() => this._pol);
      if (ws && ws.ok) this._ws = await ws.json().catch(() => this._ws);
      if (!r.ok) {
        const b = await r.json().catch(() => ({}));
        this._err = { status: r.status, text: b.error || `GET /api/xbin/agent/harnesses answered ${r.status}` };
        return;
      }
      this._v = await r.json();
      this._err = null;
      // a row's message stays while its row is as it was when it was said: a change since makes it old news
      const m = this._msg;
      if (m && m.id && m.sig != null && m.sig !== sigOf(this._v, m.id)) this._msg = null;
    } catch (e) {
      if (run === this._run) this._err = { status: 0, text: 'xbind could not be reached. Check the connection and try again.' };
    } finally {
      if (run === this._run) this._schedule();
    }
  }

  // re-read while an install or a check runs, where the events don't come (poll); never while idle
  _schedule() {
    clearTimeout(this._t);
    const v = this._v;
    if (!this.poll || !v || !v.available || !(v.busy || (v.harnesses || []).some(working))) return;
    this._t = setTimeout(() => { if (this.isConnected) this._load(false); }, this.poll);
  }

  // one action: busy while it runs, its answer (or refusal) said, the view read again
  async _do(key, call, { id = '', ok = '' } = {}) {
    if (this._act) return;
    this._act = key;
    this._msg = null;
    try {
      const r = await call();
      const b = await r.json().catch(() => ({}));
      if (!r.ok) this._msg = { id, tone: 'bad', text: b.error || `That didn't work (${r.status}).` };
      else if (ok) this._msg = { id, tone: 'ok', text: ok };
      if (r.ok && b && Array.isArray(b.harnesses)) this._v = b;
    } catch {
      this._msg = { id, tone: 'bad', text: 'xbind could not be reached. Check the connection and try again.' };
    } finally {
      this._act = '';
    }
    await this._load(key.startsWith('shown:'));
    if (this._msg && this._msg.id) this._msg = { ...this._msg, sig: sigOf(this._v, this._msg.id) };
  }

  _auto(e) {
    const on = e.target.checked;
    this._do('auto', () => this._f('/workspace-settings', json({ harnessAutoUpdate: on }, 'PUT')));
  }

  _turnHold(e) {
    const on = e.target.checked;
    this._do('hold', () => this._f('/workspace-settings', json({ agentTurnHold: on }, 'PUT')));
  }

  _jobs(e) {
    const on = e.target.checked;
    this._do('jobs', () => this._f('/workspace-settings', json({ agentJobs: on }, 'PUT')));
  }

  // the connector's sessions.keep (D354): its own route, its own answer
  async _keepWs(e) {
    const box = e.target, on = box.checked;
    if (this._act) { box.checked = !on; return; }
    this._act = 'keep'; this._msg = null;
    try {
      const r = await this._f('/llm/config', json({ sessions: { keep: on } }, 'PUT'));
      const b = await r.json().catch(() => ({}));
      if (r.ok) this._lc = b && b.sessions ? b : { ...this._lc, sessions: { ...(this._lc || {}).sessions, keep: on } };
      else { box.checked = !on; this._msg = { tone: 'bad', text: b.error || `That didn't work (${r.status}).` }; }
    } catch {
      box.checked = !on;
      this._msg = { tone: 'bad', text: 'xbind could not be reached. Check the connection and try again.' };
    } finally { this._act = ''; }
  }

  _check() { this._do('check', () => this._f('/agent/harnesses/check', { method: 'POST' })); }

  _update(h) {
    const busy = busyWords(this._v, h);
    if (busy) { this._msg = { id: h.id, tone: 'warn', text: `${busy} ${h.name} can be updated when it is done.`, sig: sigOf(this._v, h.id) }; return; }
    this._do(`update:${h.id}`, () => this._f(`/agent/harnesses/${encodeURIComponent(h.id)}/update`, { method: 'POST' }), { id: h.id });
  }

  _use(h, release, label) {
    this._do(`use:${h.id}`, () => this._f(`/agent/harnesses/${encodeURIComponent(h.id)}/use`, json({ release })),
      { id: h.id, ok: `${h.name}: ${label === 'Use built-in' ? 'new sessions run the built-in version' : `new sessions run ${release}`}. Sessions already running keep theirs.` });
  }

  _shown(h, on, box) {
    const ids = (this._v.harnesses || []).map((x) => x.id);
    const next = shownValue(this._pol, ids, h.id, on);
    if (next === undefined) return;
    this._do(`shown:${h.id}`, async () => {
      const r = await this._f('/agents/policy', json({ harnesses: next }, 'PUT'));
      if (r.ok) this._pol = await r.clone().json().catch(() => this._pol);
      else box.checked = !on;
      return r;
    }, { id: h.id });
  }

  _toggle(id) {
    const s = new Set(this._open);
    if (s.has(id)) s.delete(id); else s.add(id);
    this._open = s;
  }

  // ---- drawing ----

  _first(v) {
    if (!v.available) {
      return html`<div class="bxs-block" data-setting="harness-updates"><div class="banner warn" role="status" data-unavailable><bx-icon name="warning"></bx-icon>
        <span><b>Updates are unavailable here.</b> ${v.reason} Nothing is looked up or installed; the Shown switches below still work.</span></div></div>`;
    }
    const checking = this._act === 'check' || (v.harnesses || []).some((h) => h.state === 'checking');
    return html`<div class="bxs-row" data-setting="harness-updates">
      <div class="bxs-label"><span class="bxs-name" id="ha-auto">${AUTO.name}</span><span class="bxs-about">${AUTO.about}</span></div>
      <div class="bxs-ctl" role="group" aria-labelledby="ha-auto">
        <label class="bxs-switch"><input type="checkbox" role="switch" data-auto .checked=${!!v.autoUpdate} ?disabled=${this._act === 'auto'} @change=${(e) => this._auto(e)}><span class="bxs-track"></span>${AUTO.label}</label>
        <button data-check ?disabled=${checking || !!this._act} @click=${() => this._check()}>${checking ? AUTO.checking : AUTO.check}</button>
        <span class="bxs-note bxs-num" data-checked title=${full(v.checkedAt) || nothing}>${checkedWords(v)}</span></div></div>`;
  }

  // the turn hold (D344): an xbind before it says nothing of it, and gets no row
  _hold() {
    const w = this._ws;
    if (!w || typeof w.agentTurnHold !== 'boolean') return nothing;
    return html`<div class="bxs-row" data-setting="agent-turn-hold">
      <div class="bxs-label"><span class="bxs-name" id="ha-hold">Builds while an agent works</span><span class="bxs-about">Hold: while a coding agent works on a tile, its saves and people's wait for the end of its turn, and the tile then reloads and rebuilds once; the tile window offers Reload now. Off: every save reloads and rebuilds at once.</span></div>
      <div class="bxs-ctl" role="group" aria-labelledby="ha-hold">
        <label class="bxs-switch"><input type="checkbox" role="switch" data-turn-hold .checked=${w.agentTurnHold} ?disabled=${this._act === 'hold'} @change=${(e) => this._turnHold(e)}><span class="bxs-track"></span>Hold until the turn ends</label></div></div>`;
  }

  // scheduled jobs (D346): an xbind before them says nothing of them, and gets no row
  _jobsRow() {
    const w = this._ws;
    if (!w || typeof w.agentJobs !== 'boolean') return nothing;
    return html`<div class="bxs-row" data-setting="agent-jobs">
      <div class="bxs-label"><span class="bxs-name" id="ha-jobs">Scheduled jobs</span><span class="bxs-about">On: people's scheduled jobs run as xbin Agent sessions of theirs at their times, on the workspace's models. Off: no job runs, and none can be created or switched on.</span></div>
      <div class="bxs-ctl" role="group" aria-labelledby="ha-jobs">
        <label class="bxs-switch"><input type="checkbox" role="switch" data-agent-jobs .checked=${w.agentJobs} ?disabled=${this._act === 'jobs'} @change=${(e) => this._jobs(e)}><span class="bxs-track"></span>Run scheduled jobs</label></div></div>`;
  }

  // keeping agent sessions' model requests (D354): an xbind or a connector that says nothing of it gets no row
  _keepRow() {
    const lc = this._lc, keep = wsKeep(lc);
    if (keep === null) return nothing;
    const locks = lc.locks || {}, lock = (locks['sessions.keep'] || locks['*'] || {}).locked;
    return html`<div class="bxs-row" data-setting="keep-requests">
      <div class="bxs-label"><span class="bxs-name" id="ha-keep">${KEEP_WS.name}</span><span class="bxs-about">${KEEP_WS.about}</span></div>
      <div class="bxs-ctl" role="group" aria-labelledby="ha-keep">
        <label class="bxs-switch"><input type="checkbox" role="switch" data-keep-ws .checked=${keep} ?disabled=${!!lock || this._act === 'keep'} @change=${(e) => this._keepWs(e)}><span class="bxs-track"></span>${KEEP_WS.label}</label>
        ${lock ? html`<span class="bxs-chip" data-keep-host>${KEEP_WS.host}</span>` : nothing}</div></div>`;
  }

  _state(h, v) {
    const s = stateOf(h, v), act = this._act === `update:${h.id}`;
    const busy = busyWords(v, h);
    switch (s.kind) {
      case 'update': return html`<button data-update aria-disabled=${busy || this._act ? 'true' : 'false'} title=${busy || nothing} @click=${() => this._update(h)}>${act ? 'Starting' : s.action}</button>`;
      case 'older': return html`<span class="st-cell"><span class="sw ok"><bx-icon name="ok"></bx-icon><span>${s.text}</span></span>
        <button data-update aria-disabled=${busy || this._act ? 'true' : 'false'} title=${busy || nothing} @click=${() => this._update(h)}>${act ? 'Starting' : s.action}</button></span>`;
      case 'working': return html`<span class="sw work bx-working" role="status" title=${s.title || nothing}><bx-icon name="clock"></bx-icon>${s.text}</span>`;
      case 'failed': return html`<span class="st-cell"><span class="sw bad"><bx-icon name="error"></bx-icon><span>${s.text}</span></span>
        <button data-retry aria-disabled=${busy || this._act ? 'true' : 'false'} title=${busy || nothing} @click=${() => this._update(h)}>${act ? 'Starting' : s.action}</button></span>`;
      case 'ok': return html`<span class="sw ok"><bx-icon name="ok"></bx-icon><span>${s.text}</span></span>`;
      case 'idle': return html`<span class="sw muted">${s.text}</span>`;
      default: return nothing;
    }
  }

  _notes(h, v, span) {
    const notes = notesOf(h, v);
    const m = this._msg && this._msg.id === h.id ? this._msg : null;
    if (m) notes.push(m);
    return notes.map((n) => html`<tr class="note"><td></td><td colspan=${span}><div class="why ${n.tone}" role=${n === m ? 'status' : nothing} data-note=${n.tone}>
      <bx-icon name=${ICON[n.tone] || 'info'}></bx-icon><span>${n.text}</span></div></td></tr>`);
  }

  _details(h) {
    if (h.partOf) return html`<div class="det" id=${`ha-more-${h.id}`}><p class="bxs-note" data-part-of>${PART_OF.details}</p></div>`; // xbin Agent (D342)
    const cols = pkgCols(h), rows = sources(h);
    const locked = working(h) || !!this._act;
    return html`<div class="det" id=${`ha-more-${h.id}`}>
      <div class="scroll-x"><table class="bxs-table srcs" aria-label=${`${h.name}: its versions`}>
        <thead><tr><th>Release</th>${cols.map((c) => html`<th title=${c.name}>${c.role}<span class="sub">${c.name.split('/').pop()}</span></th>`)}<th>Installed</th><th>Stopped</th><th class="act"><span class="vh">Use</span></th></tr></thead>
        <tbody>${rows.map((r) => html`<tr class=${r.active ? 'cur' : ''} data-source=${r.key}>
          <th scope="row">${r.mono ? html`<span class="mono">${r.label}</span>` : r.label}${r.active ? html` <span class="bxs-chip ok">In use</span>` : nothing}${
            r.forOlder ? html` <span class="bxs-chip" data-for-older title="In force for sandboxes on older images">Older images</span>` : nothing}</th>
          ${cols.map((c) => (r.pkgs[c.name] ? html`<td class="mono">${r.pkgs[c.name]}</td>` : html`<td class="unk">unknown</td>`))}
          <td title=${r.installedTitle || nothing}>${r.installed}</td><td title=${r.retiredTitle || nothing}>${r.retired}</td>
          <td class="act">${r.act ? html`<button data-use=${r.act.release} aria-disabled=${locked ? 'true' : 'false'} title=${working(h) ? `${h.name} is being installed: switch when it is done` : nothing}
            @click=${() => { if (!locked) this._use(h, r.act.release, r.act.label); }}>${r.act.label}</button>` : nothing}</td></tr>`)}</tbody>
      </table></div>
      <p class="bxs-note" data-kept>${keptWords(h)}</p>
    </div>`;
  }

  _row(h, v, span) {
    const shown = !!h.shown, open = this._open.has(h.id), avail = v.available;
    const use = inUse(h), lat = latestOf(h);
    return html`<tbody data-bxs-row data-harness=${h.id} class=${shown ? '' : 'off'}>
      <tr class="h">
        <td class="c-sw"><label class="bxs-switch" title=${shown ? `People in this workspace are offered ${h.name}` : `${h.name} is offered to nobody, and its sessions are refused`}>
          <input type="checkbox" role="switch" data-shown .checked=${shown} aria-label=${`Show ${h.name} to people in this workspace`}
            ?disabled=${this._act === `shown:${h.id}`} @change=${(e) => this._shown(h, e.target.checked, e.target)}><span class="bxs-track"></span></label></td>
        <th scope="row">${h.name}${shown ? nothing : html`<span class="bxs-chip nm-chip">Not shown</span>`}</th>
        ${avail ? html`
          <td class="ver c-in ${use.ver ? '' : 'none'}" data-label="In use" title=${use.title}>${use.ver || 'unknown'}</td>
          <td class="src c-in2"><span class="bxs-chip ${use.managed ? 'ok' : ''}" title=${use.title}>${use.chip}</span></td>
          <td class="ver c-wide ${lat.ver ? '' : 'none'}" data-label="Latest" title=${full(h.latest && h.latest.checkedAt) ? `Looked up ${full(h.latest.checkedAt)}` : nothing}>${lat.ver || lat.text}</td>
          <td class="st c-wide">${this._state(h, v)}</td>
          <td class="c-x"><button class="quiet x" aria-expanded=${open ? 'true' : 'false'} aria-controls=${`ha-more-${h.id}`} aria-label=${`${open ? 'Hide' : 'Show'} the versions of ${h.name}`}
            title="Packages and releases" @click=${() => this._toggle(h.id)}><bx-icon name="chevron-down"></bx-icon></button></td>` : html`<td class="c-wide"></td>`}
      </tr>
      ${this._notes(h, v, span)}
      ${avail && open ? html`<tr class="more"><td></td><td colspan=${span}>${this._details(h)}</td></tr>` : nothing}
    </tbody>`;
  }

  _table(v) {
    const hs = v.harnesses || [], span = v.available ? 6 : 2;
    // none shown: the bound lists none (another coding agent of the catalog, outside the store's, may still be)
    const pol = this._pol, none = pol && Array.isArray(pol.harnesses) ? pol.harnesses.length === 0 : hs.length > 0 && hs.every((h) => !h.shown);
    const top = this._msg && !this._msg.id ? this._msg : null;
    const older = olderWords(v); // said once for the table, however many rows it is true of
    return html`<div class="bxs-block" data-setting="harness-table">
      ${none ? html`<div class="banner warn" role="status" data-none-shown><bx-icon name="warning"></bx-icon><span>${NONE_SHOWN}</span></div>` : nothing}
      ${older ? html`<div class="why info older" data-older-images><bx-icon name="info"></bx-icon><span>${older}</span></div>` : nothing}
      ${top ? html`<div class="banner ${top.tone}" role="status"><bx-icon name=${ICON[top.tone] || 'info'}></bx-icon><span>${top.text}</span></div>` : nothing}
      <table class="bxs-table ht" aria-label="Coding agents">
        <thead><tr><th class="c-sw">Shown</th><th>Coding agent</th>${v.available
          ? html`<th colspan="2">In use</th><th>Latest</th><th>State</th><th class="c-x"><span class="vh">Details</span></th>` : html`<th></th>`}</tr></thead>
        ${hs.map((h) => this._row(h, v, span))}
      </table></div>`;
  }

  render() {
    if (this._err && !this._v) {
      const e = this._err;
      const text = e.status === 404 ? 'This xbind keeps no coding-agent versions: it is older than them. Update xbind to manage them here.'
        : e.status === 403 ? 'The coding agents\' versions are a workspace admin\'s, in their own session.' : e.text;
      return html`<div class="bxs-rows"><div class="bxs-block" data-unreadable=${e.status}><div class="banner ${e.status === 404 ? 'info' : 'bad'}" role="status">
        <bx-icon name=${e.status === 404 ? 'info' : 'error'}></bx-icon><span>${text}</span>${e.status === 404 || e.status === 403 ? nothing : html`<button @click=${() => this._load(true)}>Try again</button>`}</div></div></div>`;
    }
    const v = this._v;
    if (!v) return html`<div class="bxs-rows"><div class="bxs-block muted" role="status">Reading the coding agents' versions…</div></div>`;
    return html`<div class="bxs-rows">${this._first(v)}${this._hold()}${this._jobsRow()}${this._keepRow()}${this._table(v)}</div>`;
  }

  // the harness's handle (hack/ui-harness): what the section shows, read from its state
  testApi() {
    const s = this;
    return {
      get view() { return s._v; },
      get turnHold() { return s._ws && typeof s._ws.agentTurnHold === 'boolean' ? s._ws.agentTurnHold : null; }, // the D344 row's switch; null: no row
      get agentJobs() { return s._ws && typeof s._ws.agentJobs === 'boolean' ? s._ws.agentJobs : null; }, // the D346 row's switch; null: no row
      get error() { return s._err; },
      get message() { return s._msg; },
      rows: () => (s._v ? (s._v.harnesses || []).map((h) => ({ id: h.id, shown: !!h.shown, state: stateOf(h, s._v), inUse: inUse(h), latest: latestOf(h), notes: notesOf(h, s._v) })) : []),
      open: (id) => { if (!s._open.has(id)) s._toggle(id); return s.updateComplete; },
      setOpen: (ids) => { s._open = new Set(ids || []); return s.updateComplete; }, // exactly these rows open
      reload: () => s._load(true),
      whenIdle: () => s.updateComplete,
    };
  }
}

if (!customElements.get('bx-harness-admin')) customElements.define('bx-harness-admin', BxHarnessAdmin);

