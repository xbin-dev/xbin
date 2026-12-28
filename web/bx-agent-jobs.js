/**
 * <bx-agent-jobs> — scheduled tile-agent jobs (D346; docs/agent-jobs.md):
 * the person's own jobs, as a dense table — name, cadence in words, next
 * run, the last outcome and its time, a switch, Run now — whose row opens
 * the job: its prompt, cadence, time zone, deployment, time limit, model and
 * when it notifies (D347: failures and its agent's own notify_user — a new
 * job's default, preselected — or every run's end; changed in place, Save),
 * and its last runs, each with its session. A
 * proposal (an agent's) shows Proposed with the needs-you mark, and Enable
 * as its one click; a job a run works on wears the working mark.
 *
 *   <bx-agent-jobs tile="apps/crm">           the tile window's Scheduled tab
 *   <bx-agent-jobs tile="apps/crm" compact>   its start page: the table alone (a row opens the tab), as wide as the column
 *                                             it is in — a narrow one drops the cadence, then the last run's time,
 *                                             then its outcome; [empty] while there is nothing to show
 *   <bx-agent-jobs all>                       Settings › Coding agents: every tile's, a Tile column
 *
 * open="<id>" opens that job, and show(id) does it again (a notification's
 * agent-jobs/<job>, D347: the tile window's open({job})) — never closing it
 * as a row's click would; its row is scrolled into view once listed. A
 * session's link asks the window to show it
 * (bx-agent-jobs-session, cancelable: a window that takes it calls
 * preventDefault) and else is a plain link to the tile with it. The compact
 * table asks for the tab (bx-agent-jobs-open {id?}).
 *
 * It reads again on the agent-jobs and workspace-settings events; nothing
 * polls. testApi(): the view, its rows, open(id), act(id, what), whenIdle().
 */
import { LitElement, html, css, nothing, unsafeCSS } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import '/vendor/bx-tile-icon.js'; // the Tile column names the tile with its icon (D369)
import { liveCssText } from '/vendor/bx-live.js';
import { settingsCssText } from '/vendor/settings-css.js';
import { tipCss } from '/vendor/agent-tip.js'; // data-tip (D414)
import { jobsApi, outcomeOf, WHO_RUNS, WHO_TIP, JOBS_DOC, liveClass, when, full, lastOf, openSessionHref, browserZone } from '/vendor/agent-jobs.js';
import { seenWhile } from '/vendor/inbox-seen.js';
import { openSessionTrace, TRACE_WORDS } from '/vendor/agent-trace.js'; // a run's session in the context debugger (D355)

const FIELDS = ['name', 'cadence', 'timezone', 'deployment', 'limitMinutes', 'model', 'notify', 'prompt'];
// a new job tells its person of failures, and when its agent tells them (D347): preselected
const EMPTY = { name: '', cadence: '0 9 * * 1-5', prompt: '', deployment: '', limitMinutes: 30, notify: 'failures' };
// when a job's person is told of a run (D347): its value, its words
const NOTIFY = [['failures', 'Failures, and when its agent tells me'], ['always', 'Every run’s end']];
// a job's field as the form edits it: what it says, else its default (a job from before D347 tells every run)
const fieldOf = (j, k) => j[k] ?? (k === 'limitMinutes' ? 30 : k === 'notify' ? 'always' : '');

export class BxAgentJobs extends LitElement {
  static properties = {
    tile: { type: String },
    all: { type: Boolean },
    compact: { type: Boolean },
    open: { type: String },
    fetcher: { attribute: false },
    events: { attribute: false },
    _v: { state: true },     // GET /agent/jobs (null: loading)
    _err: { state: true },   // why it can't be read
    _open: { state: true },  // the job opened (id)
    _draft: { state: true }, // the opened job's fields as edited
    _new: { state: true },   // the new job's fields (null: no form)
    _act: { state: true },   // the action under way: '<what>:<id>'
    _msg: { state: true },   // {id?, tone, text}
  };

  static styles = [unsafeCSS(settingsCssText), unsafeCSS(liveCssText), tipCss, css`
    :host { display: block; min-width: 0; color: var(--bx-text, #E9EAF0); font: var(--bx-font-ui, 450 14.5px/18px system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); }
    :host(:not([compact]):not([all])) { height: 100%; overflow: auto; box-sizing: border-box; padding: 12px 16px; background: var(--bx-panel, #1F2028); }
    :host { container-type: inline-size; }
    /* a narrow window (the tile window's pop-up): the last run's time under its outcome, Run now as its icon */
    @container (max-width: 900px) {
      td.last .t { display: block; }
      td.last .bxs-chip { margin-right: 0; }
      button[data-run] .rnl { display: none; }
      button[data-run] { padding: 0 8px; }
      td.name { max-width: 170px; }
      .bxs-table th, .bxs-table td { padding-right: 12px; }
    }
    /* the start page's table: the column's width whatever it is, the name giving way, then the columns that say least */
    :host([compact][empty]) { display: none; }
    :host([compact]) .jhead { margin: 0; min-height: 24px; }
    :host([compact]) .jhead .t { color: var(--bx-muted, #A3A6B6); font: var(--bx-font-micro, 800 13px/14px system-ui, sans-serif); letter-spacing: var(--bx-tracking-micro, 0.09em); text-transform: uppercase; }
    :host([compact]) .jhead button { min-height: 24px; height: 24px; padding: 0 8px; border-color: transparent; background: none; white-space: nowrap; }
    :host([compact]) .jhead button:hover { background: var(--bx-control-hover, #33353F); }
    :host([compact]) .note { margin: 4px 0; min-width: 0; }
    :host([compact]) .bxs-table th { padding: 0 0 2px 12px; border-bottom-width: 1px; font-weight: 450; color: var(--bx-muted, #A3A6B6);
      font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); border-color: var(--bx-border, #33353F); }
    :host([compact]) .bxs-table td { height: var(--bx-row, 28px); box-sizing: border-box; padding: 0 0 0 12px; }
    :host([compact]) .bxs-table :is(th, td):first-child { padding-left: 0; }
    :host([compact]) td.name { width: 100%; max-width: 0; overflow: hidden; }
    :host([compact]) td.name .n { font-weight: 450; }
    :host([compact]) td.last .t { display: inline; }
    @container (max-width: 560px) { :host([compact]) .c-cad { display: none; } }
    @container (max-width: 380px) { :host([compact]) td.last .t { display: none; } :host([compact]) td.last .bxs-chip { margin-right: 0; } }
    @container (max-width: 300px) { :host([compact]) .c-last { display: none; } :host([compact]) .jhead .long { display: none; } }
    .jhead { display: flex; align-items: center; gap: 8px; margin: 0 0 8px; }
    .jhead .t { font-weight: 600; }
    .jhead .grow { flex: 1; }
    .muted { color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
    .note { display: flex; align-items: flex-start; gap: 6px; margin: 0 0 8px; padding: 6px 10px; border: 1px solid var(--bx-border, #33353F);
      border-radius: var(--bx-radius, 2px); font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
    .note.warn { border-color: var(--bx-warn, #F2994A); background: var(--bx-warn-bg, #382F2C); }
    .note.bad { border-color: var(--bx-danger, #FF7A7A); color: var(--bx-danger, #FF7A7A); }
    .note.ok { color: var(--bx-ok, #A3CF5E); }
    tr.jrow { cursor: pointer; }
    tr.jrow:hover td { background: var(--bx-hover, #2A2B34); }
    tr.jrow.on td { background: var(--bx-panel-2, #262730); }
    td.name { max-width: 280px; }
    td.name .n { font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; display: block; }
    td.tile { white-space: nowrap; }
    td.when, td.cad { white-space: nowrap; }
    td.cad .zone { margin-left: 6px; }
    td.last { white-space: nowrap; }
    td.last .bxs-chip { margin-right: 6px; }
    .bxs-chip.bad { color: var(--bx-danger, #FF7A7A); border-color: currentColor; }
    th.c-on, td.c-on { width: 1%; white-space: nowrap; }
    tr.jdet > td { padding: 0 0 12px; background: var(--bx-panel-2, #262730); }
    .det { display: grid; grid-template-columns: max-content minmax(0, 1fr); gap: 6px 12px; align-items: center; padding: 10px 12px 0; }
    .det label { color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
    .det input, .det textarea { box-sizing: border-box; width: 100%; max-width: 520px; }
    .det input.short { max-width: 120px; }
    .det textarea { max-width: none; min-height: 96px; resize: vertical; font: var(--bx-font-code, 500 13px/18px ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); }
    .det .words { color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); margin-left: 8px; }
    .det .acts, .form .acts { grid-column: 1 / -1; display: flex; gap: 8px; align-items: center; }
    .det .acts .grow, .form .acts .grow { flex: 1; }
    button.danger { color: var(--bx-danger, #FF7A7A); }
    .runs { margin: 12px 12px 0; }
    .runs .h { margin: 0 0 4px; font: var(--bx-font-micro, 800 13px/14px system-ui, sans-serif); letter-spacing: var(--bx-tracking-micro, 0.09em); text-transform: uppercase; color: var(--bx-muted, #A3A6B6); }
    .runs td.said { max-width: 520px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .form { display: grid; grid-template-columns: max-content minmax(0, 1fr); gap: 6px 12px; align-items: center; margin: 0 0 12px; padding: 10px 12px;
      border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); }
    .form label { color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
    .form input, .form textarea { box-sizing: border-box; width: 100%; max-width: 520px; }
    .form textarea { max-width: none; min-height: 80px; font: var(--bx-font-code, 500 13px/18px ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); }
    .form .who { grid-column: 1 / -1; }
    a.open { color: var(--bx-link, var(--bx-accent, #8C9BFF)); }
    button.link { min-height: 0; height: auto; margin-left: 8px; padding: 0; border: 0; background: none; color: var(--bx-link, var(--bx-accent, #8C9BFF)); cursor: pointer;
      font: inherit; letter-spacing: inherit; }
    button.link:hover { text-decoration: underline; }
    .vh { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
  `];

  constructor() {
    super();
    this.tile = ''; this.all = false; this.compact = false; this.open = '';
    this.fetcher = null; this.events = null;
    this._v = null; this._err = ''; this._open = ''; this._draft = null; this._new = null; this._act = ''; this._msg = null;
    this._run = 0; this._scrollTo = '';
  }

  get _api() { return jobsApi(this.fetcher); }

  connectedCallback() {
    super.connectedCallback();
    this._load();
    this._follow();
    // a tile's jobs on screen, in xbin's own documents: their runs' notifications are read (D347)
    if (!this.fetcher && !this.all) this._offSeen = seenWhile(this, () => (this.tile && this._v ? (this._v.jobs || []).map((j) => ({ source: 'xbin', tile: this.tile, group: `agent-jobs/${j.id}` })) : null));
  }

  disconnectedCallback() {
    super.disconnectedCallback();
    this._offSeen?.(); this._offSeen = null;
    for (const off of this._offs || []) off();
    this._offs = [];
  }

  willUpdate(ch) {
    if (ch.has('tile') || ch.has('all')) { if (ch.get('tile') !== undefined || ch.get('all') !== undefined) this._load(); }
    if (ch.has('open') && this.open) { if (this.open !== this._open) this._openJob(this.open); this._scrollTo = this.open; }
  }

  /** show(id): that job open — never closed by it — and its row scrolled into view once listed (D347). */
  show(id) {
    if (!id || this.compact) return;
    if (this._open !== id) this._openJob(id);
    this._scrollTo = String(id);
    this.requestUpdate();
  }

  updated() {
    if (this.compact) this.toggleAttribute('empty', !(this._err && !this._v) && !(this._v?.jobs || []).length); // its place on the start page goes with it
    const id = this._scrollTo;
    if (!id || !this._v) return;
    const row = this.renderRoot.querySelector(`tr.jrow[data-job="${CSS.escape(id)}"]`);
    if (!row && this._job(id)) return; // listed, drawn on the next update
    this._scrollTo = '';
    if (!row) return; // not one of the person's (gone): the table as it is
    // the tab scrolls itself (its host); elsewhere the nearest scroller brings it in
    if (this.scrollHeight > this.clientHeight) this.scrollTop += row.getBoundingClientRect().top - this.getBoundingClientRect().top - (this.renderRoot.querySelector('thead')?.offsetHeight || 0) - 8;
    else row.scrollIntoView({ block: 'nearest' });
    row.focus({ preventScroll: true });
  }

  async _follow() {
    const on = (e) => {
      if (!e || !e.type) return;
      if (e.type === 'agent-jobs' && (this.all || !e.data || e.data.tile === this.tile)) this._load();
      else if (e.type === 'workspace-settings') this._load();
    };
    this._offs = [];
    if (typeof this.events === 'function') { this._offs.push(this.events(on)); return; }
    try {
      const es = await import('/vendor/events-socket.js');
      if (!this.isConnected) return;
      this._offs.push(es.onEvent(on), es.onReconnect(() => this._load()));
    } catch { /* no socket: every act reads again */ }
  }

  // read the list; a later read wins
  async _load() {
    const run = ++this._run;
    const r = await this._api.list(this.all ? '' : this.tile);
    if (run !== this._run) return;
    if (!r.ok) { this._err = r.status === 404 ? 'Scheduled jobs need a newer xbind' : r.error; return; }
    this._err = '';
    this._v = r.data;
    if (this._open && !(r.data.jobs || []).some((j) => j.id === this._open)) { this._open = ''; this._draft = null; }
  }

  _job(id) { return ((this._v && this._v.jobs) || []).find((j) => j.id === id) || null; }

  _openJob(id) {
    if (this.compact) { this._ask('bx-agent-jobs-open', { id }); return; }
    if (this._open === id) { this._open = ''; this._draft = null; return; }
    const j = this._job(id);
    this._open = id;
    this._draft = j ? Object.fromEntries(FIELDS.map((k) => [k, fieldOf(j, k)])) : null;
    if (!j) this._load().then(() => { const k = this._job(id); if (k && this._open === id) this._draft = Object.fromEntries(FIELDS.map((f) => [f, fieldOf(k, f)])); });
  }

  _ask(type, detail) {
    const ev = new CustomEvent(type, { bubbles: true, composed: true, cancelable: true, detail: { tile: this.tile, ...detail } });
    return !this.dispatchEvent(ev); // true: someone took it
  }

  // run one act; its answer is said, the list read again
  async _do(key, fn, ok) {
    if (this._act) return;
    this._act = key;
    const id = key.split(':')[1] || '';
    try {
      const r = await fn();
      this._msg = r.ok ? (ok ? { id, tone: 'ok', text: ok(r.data) } : null) : { id, tone: 'bad', text: r.error };
      if (r.ok && this._open === id && r.data && r.data.id) this._draft = Object.fromEntries(FIELDS.map((k) => [k, fieldOf(r.data, k)]));
      return r;
    } finally {
      this._act = '';
      await this._load();
    }
  }

  _switch(j, on) {
    return this._do(`switch:${j.id}`, () => (on ? this._api.on(j.id) : this._api.off(j.id)),
      (v) => (on ? `${v.name} is on: next run ${when(v.next) || 'when its cadence comes'}.` : `${v.name} is off.`));
  }

  _runNow(j) { return this._do(`run:${j.id}`, () => this._api.run(j.id), (v) => `${v.name} runs now.`); }

  _save(j) {
    const d = this._draft, patch = {};
    for (const k of FIELDS) {
      const cur = fieldOf(j, k);
      const v = k === 'limitMinutes' ? Number(d[k]) || 0 : String(d[k] ?? '');
      if (v !== cur) patch[k] = v;
    }
    if (!Object.keys(patch).length) return null;
    return this._do(`save:${j.id}`, () => this._api.update(j.id, patch), () => 'Saved.');
  }

  async _remove(j) {
    if (!window.confirm(`Remove the scheduled job “${j.name}”?${j.running ? ' Its run is ended with it.' : ''}`)) return;
    await this._do(`remove:${j.id}`, () => this._api.remove(j.id), null);
    if (this._open === j.id) { this._open = ''; this._draft = null; }
  }

  _create() {
    const d = this._new;
    const body = { tile: this.tile, name: d.name, cadence: d.cadence, prompt: d.prompt, limitMinutes: Number(d.limitMinutes) || 30, notify: d.notify };
    if (d.deployment) body.deployment = d.deployment;
    return this._do('create:', () => this._api.create(body), (v) => `${v.name}: ${v.every}, next run ${when(v.next)}.`).then((r) => { if (r && r.ok) this._new = null; });
  }

  _openSession(e, tile, session) {
    if (this._ask('bx-agent-jobs-session', { tile, session })) e.preventDefault();
  }

  // a run's session in the context debugger (D355): live, or — once it ended — its history; a session the debugger
  // shows (a sub-agent of it) opens where this list's host opens sessions
  _diagnose(j, r) {
    openSessionTrace({ kind: 'session', id: r.session }, { title: `${j.name}: ${when(r.start)}`, show: (id) => this._ask('bx-agent-jobs-session', { tile: j.tile, session: id }) });
  }

  // ---- drawing ----

  render() {
    if (this._err && !this._v) return html`<div class="note bad" role="status"><bx-icon name="error"></bx-icon><span>${this._err}</span></div>`;
    const v = this._v;
    if (!v && this.compact) return nothing; // most tiles have none: nothing is drawn, last on its page, until there is something
    if (!v) return html`<div class="muted" role="status">Reading the scheduled jobs…</div>`;
    const jobs = v.jobs || [];
    if (this.compact && !jobs.length) return nothing;
    const top = this._msg && !this._msg.id ? this._msg : null;
    return html`
      <div class="jhead">
        <span class="t">${this.all ? 'Your scheduled jobs' : 'Scheduled'}</span>${jobs.length ? html`<span class="bxs-chip">${jobs.length}</span>` : nothing}
        <span class="grow"></span>
        ${this.compact ? html`<button data-open-tab aria-label="All scheduled jobs" @click=${() => this._ask('bx-agent-jobs-open', {})}>All<span class="long"> scheduled jobs</span></button>`
          : !this.all ? html`<button class="primary" data-new ?disabled=${!v.on || !!this._new} data-tip=${v.on ? 'A prompt xbin Agent runs here on a schedule.' : nothing} data-tip-doc=${JOBS_DOC}
              @click=${() => { this._new = { ...EMPTY }; }}><bx-icon name="plus"></bx-icon>New job</button>` : nothing}
      </div>
      ${!v.on ? html`<div class="note warn" role="status" data-switched-off><bx-icon name="warning"></bx-icon><span class="tipped" data-tip="A workspace admin turns them on in Settings, Workspace, Coding agents." data-tip-doc=${JOBS_DOC}>Scheduled jobs are switched off for this workspace: nothing runs</span></div>` : nothing}
      ${top ? html`<div class=${`note ${top.tone}`} role="status">${top.text}</div>` : nothing}
      ${this._new ? this._form(v) : nothing}
      ${jobs.length ? this._table(v, jobs) : html`<div class="muted" data-empty>${this.all ? 'No scheduled jobs' : 'No scheduled jobs of yours here'}</div>`}`;
  }

  _table(v, jobs) {
    const cols = (this.all ? 1 : 0) + (this.compact ? 4 : 6);
    return html`<table class="bxs-table" aria-label="Scheduled jobs">
      <thead><tr>${this.all ? html`<th>Tile</th>` : nothing}<th>Name</th><th class="c-cad">Cadence</th><th>Next run</th><th class="c-last">Last</th>${this.compact ? nothing : html`<th class="c-on">On</th>${this.all ? nothing : html`<th class="c-on"><span class="vh">Run now</span></th>`}`}</tr></thead>
      <tbody>${jobs.map((j) => [this._row(v, j), !this.compact && this._open === j.id ? html`<tr class="jdet" data-detail=${j.id}><td colspan=${this.all ? cols - 1 : cols}>${this._detail(v, j)}</td></tr>` : nothing])}</tbody>
    </table>`;
  }

  _row(v, j) {
    const last = lastOf(j), o = last ? outcomeOf(last.outcome) : null, busy = this._act.endsWith(`:${j.id}`);
    const stop = (e) => e.stopPropagation();
    return html`<tr class=${`jrow ${liveClass(j)} ${this._open === j.id ? 'on' : ''}`} data-job=${j.id} data-state=${j.state} tabindex="0"
        @click=${() => this._openJob(j.id)} @keydown=${(e) => { if (e.key === 'Enter' && e.target === e.currentTarget) this._openJob(j.id); }}>
      ${this.all ? html`<td class="tile mono"><bx-tile-icon tile=${j.tile} size="16" style="margin-right:6px;vertical-align:-3px"></bx-tile-icon>${j.tile}</td>` : nothing}
      <td class="name"><span class="n" data-tip-title="" data-tip=${j.name}>${j.name}</span>${j.state === 'proposed' ? html`<span class="bxs-chip warn" data-proposed>Proposed</span>` : nothing}</td>
      <td class="cad c-cad" data-tip=${`${j.cadence}${j.timezone ? ` (${j.timezone})` : ''}`}>${j.every}${j.timezone && j.timezone !== browserZone() ? html`<span class="muted zone">${j.timezone}</span>` : nothing}</td>
      <td class="when" data-tip=${full(j.next) || nothing}>${j.next ? when(j.next) : html`<span class="muted">none</span>`}</td>
      <td class="last c-last" data-last=${last ? last.outcome : ''}>${j.queued && !j.running ? html`<span class="bxs-chip">Waiting its turn</span>`
        : last ? html`<span class=${`bxs-chip ${o.tone}`}>${o.word}</span><span class="muted t" data-tip=${full(last.start)}>${when(last.start)}</span>` : html`<span class="muted">never ran</span>`}</td>
      ${this.compact ? nothing : html`<td class="c-on" @click=${stop}>${j.state === 'proposed'
        ? html`<button class="primary" data-enable ?disabled=${busy || !v.on} @click=${() => this._switch(j, true)}>Enable</button>`
        : html`<label class="bxs-switch" data-tip=${j.state === 'on' ? 'Switch it off' : 'Switch it on'}><input type="checkbox" role="switch" data-switch .checked=${j.state === 'on'}
            ?disabled=${busy || (!v.on && j.state !== 'on')} aria-label=${`${j.name}: on`} @change=${(e) => this._switch(j, e.target.checked)}><span class="bxs-track"></span></label>`}</td>
      ${this.all ? nothing : html`<td class="c-on" @click=${stop}><button data-run ?disabled=${busy || j.state !== 'on' || !!j.running || j.queued || !v.on}
          data-tip=${j.state !== 'on' ? 'Switch it on first' : j.running ? 'It runs now' : 'Run it now, outside its schedule'} aria-label="Run now" @click=${() => this._runNow(j)}><bx-icon name="play"></bx-icon><span class="rnl">Run now</span></button></td>`}`}
    </tr>`;
  }

  _detail(v, j) {
    const d = this._draft || {}, busy = this._act.endsWith(`:${j.id}`);
    const msg = this._msg && this._msg.id === j.id ? this._msg : null;
    const set = (k) => (e) => { this._draft = { ...this._draft, [k]: e.target.value }; };
    const changed = this._draft && FIELDS.some((k) => String(this._draft[k] ?? '') !== String(fieldOf(j, k)));
    const runs = [...(j.running ? [j.running] : []), ...(j.runs || [])];
    return html`
      ${j.state === 'proposed' ? html`<div class="note warn bx-needs-you" data-proposal><span>Proposed by xbin Agent${j.proposedIn ? html` in <a class="open" href=${openSessionHref(j.tile, j.proposedIn)} @click=${(e) => this._openSession(e, j.tile, j.proposedIn)}>its session</a>` : nothing}: off until you enable it</span>
          <button class="primary" data-enable ?disabled=${busy || !v.on} @click=${() => this._switch(j, true)}>Enable</button></div>` : nothing}
      ${j.offWhy && j.state === 'off' ? html`<div class="note warn" data-off-why>Switched off after three skips in a row: ${j.offWhy}</div>` : nothing}
      ${j.running && j.running.outcome === 'needs-you' ? html`<div class="note warn bx-needs-you" data-waits>Its run waits for you <a class="open" href=${openSessionHref(j.tile, j.running.session)} @click=${(e) => this._openSession(e, j.tile, j.running.session)}>open its session</a></div>` : nothing}
      ${msg ? html`<div class=${`note ${msg.tone}`} role="status">${msg.text}</div>` : nothing}
      <div class="det">
        <label for="jn">Name</label><input id="jn" .value=${d.name ?? ''} maxlength="80" @input=${set('name')}>
        <label for="jc">Cadence</label><div><input id="jc" class="mono" style="max-width:240px" .value=${d.cadence ?? ''} @input=${set('cadence')}><span class="words">${j.every}</span></div>
        <label for="jz">Time zone</label><input id="jz" .value=${d.timezone ?? ''} placeholder=${v.timezone || 'xbind’s'} @input=${set('timezone')}>
        <label for="jd">Deployment</label><input id="jd" .value=${d.deployment ?? ''} placeholder="the default" @input=${set('deployment')}>
        <label for="jl">Time limit</label><div><input id="jl" class="short" type="number" min="1" max=${v.maxLimitMinutes || 120} .value=${String(d.limitMinutes ?? 30)} @input=${set('limitMinutes')}><span class="words">minutes</span></div>
        <label for="jm">Model</label><input id="jm" .value=${d.model ?? ''} placeholder="the workspace’s default" @input=${set('model')}>
        <label for="jt">Notify me</label>${this._notifyPick('jt', d.notify ?? 'always', set('notify'))}
        <label for="jp">Prompt</label><textarea id="jp" .value=${d.prompt ?? ''} @input=${set('prompt')}></textarea>
        <div class="acts"><button class="primary" data-save ?disabled=${!changed || busy} @click=${() => this._save(j)}>Save</button>
          <span class="muted tipped" data-tip=${WHO_TIP} data-tip-doc=${JOBS_DOC}>${WHO_RUNS}</span><span class="grow"></span>
          <button class="danger" data-remove ?disabled=${busy} @click=${() => this._remove(j)}><bx-icon name="trash"></bx-icon>Remove</button></div>
      </div>
      <div class="runs"><div class="h">Last runs</div>${runs.length ? html`<table class="bxs-table" aria-label="Last runs">
        <thead><tr><th>Started</th><th>Outcome</th><th>Why or summary</th><th>Session</th></tr></thead>
        <tbody>${runs.map((r) => {
          const o = outcomeOf(r.outcome);
          return html`<tr data-run-row=${r.id} class=${r.outcome === 'needs-you' ? 'bx-needs-you' : r.outcome === 'running' ? 'bx-working agent' : ''}>
            <td class="when" data-tip=${full(r.start)}>${when(r.start)}</td>
            <td><span class=${`bxs-chip ${o.tone}`}>${o.word}</span>${r.trigger === 'now' ? html` <span class="muted">Run now</span>` : r.trigger === 'missed' ? html` <span class="muted">missed while xbind was down</span>` : nothing}</td>
            <td class="said" data-tip-title="" data-tip=${r.reason || r.summary || ''}>${r.reason || (r.summary || '').split('\n')[0] || html`<span class="muted">none</span>`}</td>
            <td>${r.session ? html`<a class="open" data-session=${r.session} href=${openSessionHref(j.tile, r.session)} @click=${(e) => this._openSession(e, j.tile, r.session)}>Open</a>
              <button class="link" data-diagnose=${r.session} data-tip=${TRACE_WORDS.itemTitle} @click=${() => this._diagnose(j, r)}>${TRACE_WORDS.item}</button>` : html`<span class="muted">none</span>`}</td></tr>`;
        })}</tbody></table>` : html`<div class="muted">It hasn’t run yet.</div>`}</div>`;
  }

  _form(v) {
    const d = this._new, busy = this._act === 'create:';
    const set = (k) => (e) => { this._new = { ...this._new, [k]: e.target.value }; };
    return html`<div class="form" data-new-form>
      <label for="nn">Name</label><input id="nn" .value=${d.name} maxlength="80" placeholder="Nightly dependency check" @input=${set('name')}>
      <label for="nc">Cadence</label><div><input id="nc" class="mono" style="max-width:240px" .value=${d.cadence} @input=${set('cadence')}>
        <span class="muted tipped" data-tip="Minute, hour, day, month, weekday.">cron, or @every 6h; at least ${v.minEvery || '15 minutes'} apart</span></div>
      <label for="np">Prompt</label><textarea id="np" .value=${d.prompt} placeholder="What each run is asked" data-tip="Each run starts with no memory of this: say all it needs." @input=${set('prompt')}></textarea>
      <label for="nd">Deployment</label><input id="nd" .value=${d.deployment} placeholder="the default" @input=${set('deployment')}>
      <label for="nl">Time limit</label><div><input id="nl" class="short" type="number" min="1" max=${v.maxLimitMinutes || 120} .value=${String(d.limitMinutes)} @input=${set('limitMinutes')}><span class="muted"> minutes</span></div>
      <label for="nt">Notify me</label>${this._notifyPick('nt', d.notify, set('notify'))}
      <div class="who muted"><span class="tipped" data-tip=${WHO_TIP} data-tip-doc=${JOBS_DOC}>${WHO_RUNS}</span></div>
      <div class="acts"><button class="primary" data-create ?disabled=${busy || !d.name.trim() || !d.prompt.trim() || !d.cadence.trim()} @click=${() => this._create()}>Create and switch on</button>
        <button data-cancel @click=${() => { this._new = null; }}>Cancel</button></div>
    </div>`;
  }

  // when its person is told of a run (D347): one compact choice, the job's value (a new job's default) chosen
  _notifyPick(id, value, onChange) {
    return html`<div><select id=${id} data-notify .value=${value} @change=${onChange}>${NOTIFY.map(([k, w]) => html`<option value=${k} ?selected=${k === value}>${w}</option>`)}</select>
      <span class="words">${value === 'always' ? 'once a run' : 'when its agent has something to say'}</span></div>`;
  }

  // the harness's handle (hack/ui-harness): what it shows, from its state
  testApi() {
    const s = this;
    return {
      get view() { return s._v; },
      get opened() { return s._open; },
      get message() { return s._msg; },
      rows: () => ((s._v && s._v.jobs) || []).map((j) => ({ id: j.id, name: j.name, state: j.state, every: j.every, next: j.next || '', live: liveClass(j), last: lastOf(j)?.outcome || '',
        notify: fieldOf(j, 'notify') })),
      open: (id) => { if (s._open !== id) s._openJob(id); return s.updateComplete; },
      act: (id, what) => { const j = s._job(id); return what === 'run' ? s._runNow(j) : s._switch(j, what === 'on'); },
      reload: () => s._load(),
      whenIdle: () => s.updateComplete,
    };
  }
}

if (!customElements.get('bx-agent-jobs')) customElements.define('bx-agent-jobs', BxAgentJobs);
