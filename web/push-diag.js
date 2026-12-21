/**
 * <bx-push-diag> — Phone notifications on xbind's devices page,
 * /xbin/devices#push (D393; docs/auth.md §Device login): where a
 * notification went, for the person it was for, and push itself for an
 * admin. Served by xbind (/vendor/push-diag.js), so every workspace gets
 * it with the upgrade; the page (devices-page.js) mounts it under the
 * person's devices.
 *
 *   status        xbind's sentence (GET /push/status `words`), verbatim
 *   admin         Turn on (PUT /push/config {}: the stored relay and key,
 *                 else the default relay; no confirmation) and Turn off
 *                 (DELETE: asked once); none when the environment sets the
 *                 relay — said so (xbind's status says `admin: false`
 *                 there, so the page asks GET /whoami whether the person
 *                 is an admin before it reads the config). The relay's
 *                 host, the key's last check, the counts and the last
 *                 errors (when, who, which phone, xbind's words), from GET
 *                 /push/config
 *   your phones   each registration: its name (the sign-in device of its
 *                 id, else the id), what it takes, its last try and result
 *                 (xbind's words), sent, failed, needs a new handle
 *   test          Send a test notification (POST /push/test): each phone's
 *                 answer, verbatim, or the refusal's words (409)
 *   your log      the last notifications xbind made a row for or tried to
 *                 push: when, from, xbind's words — an alert taken back
 *                 since says so on the same row, as a second element
 *
 * Everything is read and written with the person's own session; xbind
 * judges every act. Against an xbind without GET /push/status (404) it
 * draws nothing. testApi() for the harness (through the page's
 * testApi().push()).
 */
import { LitElement, html, css, nothing, unsafeCSS } from '/vendor/lit-all.min.js';
import { factsCssText } from '/vendor/bx-facts.js';
import { liveCssText } from '/vendor/bx-live.js';
import '/vendor/bx-icons.js';
import { statusOf, phonesOf, logOf, tilesOf, testOf, adminOf, countFacts, keyFact, sinceWords, ago, when } from '/vendor/push-model.js';

// req(path, init) → {status, ok, body}: an /api/xbin call with the person's own session
async function req(path, init = {}) {
  try {
    const r = await fetch(`/api/xbin${path}`, {
      credentials: 'same-origin', ...init,
      headers: { Accept: 'application/json', ...(init.body ? { 'Content-Type': 'application/json' } : {}) },
    });
    return { status: r.status, ok: r.ok, body: (await r.json().catch(() => ({}))) ?? {} };
  } catch (e) { return { status: 0, ok: false, body: { error: `xbind didn't answer: ${e.message}` } }; }
}
const stamp = (at) => (at ? new Date(at * 1000).toISOString() : '');

const styles = css`
  ${unsafeCSS(factsCssText)}
  ${unsafeCSS(liveCssText)}
  :host { display: block; color: var(--bx-text, #E9EAF0); font: var(--bx-font, 14.5px/18px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); }
  :focus-visible { outline: var(--bx-focus-outline, 3px solid #3DD6F5); outline-offset: var(--bx-focus-offset, 2px); box-shadow: var(--bx-focus-halo, 0 0 0 2px #0B0C12); }
  section { container: push / inline-size; padding-top: 4px; }
  .head { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; min-height: var(--bx-control-h, 28px); }
  h2 { margin: 0; font: var(--bx-font-title, 780 17.5px/22px system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); display: flex; align-items: center; gap: 8px; }
  h2 bx-icon { color: var(--bx-muted, #A3A6B6); }
  .grow { flex: 1; }
  h3 { margin: 16px 0 4px; font: var(--bx-font-micro, 800 13px/14px system-ui, sans-serif); letter-spacing: var(--bx-tracking-micro, 0.09em); text-transform: uppercase; color: var(--bx-muted, #A3A6B6); }
  p { margin: 0; }
  .status { margin: 6px 0 2px; }
  .status.off { color: var(--bx-warn, #F2994A); }
  .meta, .t th, .note, .empty { font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
  .meta { color: var(--bx-muted, #A3A6B6); margin-top: 4px; }
  .note, .empty { color: var(--bx-muted, #A3A6B6); margin-top: 4px; }
  .mono { font-family: var(--bx-mono, ui-monospace, monospace); font-size: var(--bx-mono-size, 13px); letter-spacing: var(--bx-tracking-code, -0.025em); }
  .bad { color: var(--bx-danger, #FF7A7A); }
  .ok { color: var(--bx-ok, #A3CF5E); }
  .warn { color: var(--bx-warn, #F2994A); }
  .muted { color: var(--bx-muted, #A3A6B6); }
  .msg { display: flex; gap: 6px; align-items: flex-start; margin-top: 6px; }
  button { box-sizing: border-box; min-height: var(--bx-control-h, 28px); padding: 0 12px; cursor: pointer; font: inherit; letter-spacing: inherit; font-weight: 600;
    border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); background: var(--bx-panel, #1F2028); color: var(--bx-text, #E9EAF0); }
  button:hover:not(:disabled) { background: var(--bx-hover, #2A2B34); }
  button:disabled { cursor: default; color: var(--bx-muted, #A3A6B6); }
  button.primary { background: var(--bx-accent, #8C9BFF); border-color: var(--bx-accent, #8C9BFF); color: var(--bx-accent-ink, #0B0C12); }
  button.primary:hover:not(:disabled) { background: var(--bx-accent-hover, #A9B4FF); border-color: var(--bx-accent-hover, #A9B4FF); }
  button.rm { color: var(--bx-danger, #FF7A7A); border-color: var(--bx-danger, #FF7A7A); }
  .acts { display: flex; gap: 6px; }

  table.t { width: 100%; border-collapse: collapse; font-variant-numeric: tabular-nums; }
  .t th { text-align: left; font-weight: 600; color: var(--bx-muted, #A3A6B6); padding: 2px 12px 4px 0; border-bottom: 1px solid var(--bx-border, #33353F); white-space: nowrap; }
  .t td { padding: 5px 12px 5px 0; border-bottom: 1px solid var(--bx-border, #33353F); vertical-align: baseline; }
  .t th:last-child, .t td:last-child { padding-right: 0; }
  .t .num { text-align: right; white-space: nowrap; width: 1%; }
  .t .when { white-space: nowrap; color: var(--bx-muted, #A3A6B6); width: 1%; }
  .t .nm { font-weight: 600; white-space: nowrap; }
  .t .nm .mono { font-weight: 450; }
  .t .from { white-space: nowrap; }
  .t td .bx-facts { display: flex; }
  tr.failed td.res [data-last] { color: var(--bx-danger, #FF7A7A); }

  .test { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; margin-top: 8px; }
  ul.results { list-style: none; margin: 6px 0 0; padding: 0; }
  ul.results li { display: flex; align-items: baseline; gap: 6px; padding: 2px 0; }
  ul.results li bx-icon { flex: none; align-self: center; }
  ul.results li.ok bx-icon { color: var(--bx-ok, #A3CF5E); }
  ul.results li.bad bx-icon { color: var(--bx-danger, #FF7A7A); }
  ul.results li.wait bx-icon { color: var(--bx-muted, #A3A6B6); }
  ul.results .nm { font-weight: 600; }

  .skel .bar { display: block; height: 12px; margin: 8px 0; background: var(--bx-border, #33353F); border-radius: var(--bx-radius, 2px); }
  .skel .t td { height: 18px; }
  .skel .t td .bar { margin: 0; }
  .w30 { width: 30%; } .w50 { width: 50%; } .w70 { width: 70%; } .w90 { width: 90%; }
  .sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }

  /* a phone's width: each row of a table a block of its own facts, the long one on a line of its own */
  @container push (max-width: 560px) {
    .t thead { display: none; }
    .t, .t tbody { display: block; }
    .t tr { display: flex; flex-wrap: wrap; align-items: baseline; gap: 2px 12px; padding: 6px 0; border-bottom: 1px solid var(--bx-border, #33353F); }
    .t td { display: block; padding: 0; border: 0; }
    .t td.line { flex-basis: 100%; }
    .t .nm { white-space: normal; overflow-wrap: anywhere; }
    .t td[data-label]::before { content: attr(data-label) " "; color: var(--bx-muted, #A3A6B6); }
    .t .num { text-align: left; width: auto; }
    .t .when { width: auto; }
  }
`;

export class BxPushDiag extends LitElement {
  static properties = {
    devices: { attribute: false }, // the person's sign-in devices (GET /devices): a registration's name by its id
    settled: { attribute: false }, // the host page's own content above has loaded: #push scrolls here only then
    _st: { state: true },          // GET /push/status: undefined loading, null none here (404), {error} unreadable
    _cfg: { state: true },         // GET /push/config (admins)
    _busy: { state: true },        // '' | 'on' | 'off' | 'test'
    _confirm: { state: true },     // Turn off asked
    _test: { state: true },        // testOf(): the last test's answer
    _err: { state: true },         // what an act's refusal said
    _titles: { state: true },
  };
  static styles = styles;

  constructor() {
    super();
    this.devices = [];
    this.settled = true;
    this._st = undefined;
    this._cfg = null;
    this._busy = '';
    this._confirm = false;
    this._test = null;
    this._err = '';
    this._titles = new Map();
    this._scrolled = false;
  }

  connectedCallback() {
    super.connectedCallback();
    if (this._st === undefined) this.load();
  }

  /** load(): read the status (and, for an admin, the config) again. */
  async load() {
    const r = await req('/push/status');
    if (r.status === 404) { this._st = null; return; } // an xbind from before these diagnostics: nothing
    if (!r.ok) { this._st = { error: r.body.error || `error ${r.status}` }; return; }
    const st = r.body;
    // an admin's: the relay, the key, the counts, the errors. xbind's status says admin: false where the
    // environment sets the relay (nothing to turn on or off), so a workspace admin there is found by whoami
    if (st && (st.admin || await this._isAdmin())) {
      const c = await req('/push/config');
      this._cfg = c.ok ? c.body : null;
    } else this._cfg = null;
    this._st = st;
    const want = tilesOf(st).filter((t) => !this._titles.has(t));
    if (want.length && !this._askedTitles) this._loadTitles();
  }

  async _isAdmin() {
    if (this._whoAdmin === undefined) {
      const w = await req('/whoami');
      this._whoAdmin = !!(w.ok && w.body && (w.body.admin || w.body.owner) && !w.body.readOnly);
    }
    return this._whoAdmin;
  }

  async _loadTitles() {
    this._askedTitles = true;
    const r = await req('/components');
    if (r.ok && Array.isArray(r.body)) this._titles = new Map(r.body.filter((c) => c && c.path && c.title).map((c) => [c.path, String(c.title).slice(0, 80)]));
  }

  updated() {
    if (!this._scrolled && this._st && this.settled && location.hash === '#push') {
      this._scrolled = true;
      this.renderRoot.getElementById('push')?.scrollIntoView({ block: 'start' });
    }
  }

  async _turnOn() {
    this._busy = 'on'; this._err = '';
    const r = await req('/push/config', { method: 'PUT', body: '{}' });
    if (!r.ok) this._err = r.body.error || `error ${r.status}`;
    await this.load();
    this._busy = '';
  }

  async _turnOff() {
    this._confirm = false;
    this._busy = 'off'; this._err = '';
    const r = await req('/push/config', { method: 'DELETE' });
    if (!r.ok) this._err = r.body.error || `error ${r.status}`;
    await this.load();
    this._busy = '';
  }

  async _sendTest() {
    this._busy = 'test'; this._err = '';
    const r = await req('/push/test', { method: 'POST', body: '{}' });
    this._test = testOf(r.status, r.body, this.devices, this._st);
    await this.load(); // each phone's last result, and the log, as xbind has them now
    this._busy = '';
  }

  _acts(st, a) {
    if (!st.admin || !a || a.env) return nothing; // the environment's relay: said below, no button
    const busy = !!this._busy;
    if (!st.enabled) {
      return html`<button class="primary" data-push-on ?disabled=${busy} title="Turn phone notifications on for this workspace"
        @click=${() => this._turnOn()}>${this._busy === 'on' ? 'Turning on…' : 'Turn on'}</button>`;
    }
    return this._confirm ? html`<span class="acts"><button class="rm" data-push-off-yes ?disabled=${busy} @click=${() => this._turnOff()}>Turn off</button>
        <button data-push-off-no @click=${() => { this._confirm = false; }}>Keep on</button></span>`
      : html`<button data-push-off ?disabled=${busy} title="Turn phone notifications off for everyone in this workspace: the relay key and every registration stay, so Turn on brings them back"
        @click=${() => { this._confirm = true; }}>${this._busy === 'off' ? 'Turning off…' : 'Turn off…'}</button>`;
  }

  _admin(a) {
    if (!a) return nothing;
    const key = keyFact(a), counts = countFacts(a);
    return html`<div class="meta"><span class="bx-facts wrap" data-push-admin>
        ${a.host ? html`<span data-relay>relay <span class="mono">${a.host}</span></span>` : nothing}
        ${key ? html`<span data-key class=${key.ok ? '' : 'bad'} title=${key.title}>${key.text}</span>` : nothing}
        ${counts.map((c) => html`<span data-count=${c.key}>${c.text}</span>`)}
        ${a.since ? html`<span data-since title=${`counted since ${when(a.since)}`}>${sinceWords(a.since)}</span>` : nothing}
      </span></div>
      ${a.env ? html`<p class="note" data-push-env>The relay is set by this xbind's environment (XBIN_PUSH_RELAY, XBIN_PUSH_RELAY_KEY): it is turned on and off there.</p>` : nothing}`;
  }

  _phones(phones) {
    if (!phones.length) return html`<p class="empty" data-push-phones-empty>None of your phones is registered here.</p>`;
    return html`<table class="t phones" data-push-phones>
      <thead><tr><th>Phone</th><th>Takes</th><th>Last try</th><th>Last result</th><th class="num">Sent</th><th class="num">Failed</th></tr></thead>
      <tbody>${phones.map((p) => html`<tr data-phone=${p.deviceId} data-result=${p.lastResult} class=${p.ok === false ? 'failed' : ''}>
        <td class="nm line" title=${p.deviceId}>${p.name || html`<span class="mono">${p.deviceId}</span>`}</td>
        <td data-label="takes">${p.kinds}</td>
        <td class="when" data-label="last try" title=${when(p.lastTry)}>${p.lastTry ? html`<time datetime=${stamp(p.lastTry)}>${ago(p.lastTry)}</time>` : 'never'}</td>
        <td class="res line"><span class="bx-facts wrap">${p.lastWords ? html`<span data-last>${p.lastWords}</span>` : html`<span class="muted">none yet</span>`}${p.stale
          ? html`<span class="warn" data-stale title="The relay no longer delivers to this phone's handle: the app makes a new one when it next opens">needs a new handle</span>` : nothing}</span></td>
        <td class="num" data-label="sent">${p.sent}</td>
        <td class="num" data-label="failed">${p.failed}</td>
      </tr>`)}</tbody></table>`;
  }

  _testTpl() {
    const t = this._test;
    return html`<div class="test">
        <button data-push-test ?disabled=${!!this._busy} @click=${() => this._sendTest()}>${this._busy === 'test' ? 'Sending…' : 'Send a test notification'}</button>
        ${t && t.words ? html`<span role="status" data-test-words class=${t.ok ? '' : 'bad'}>${t.words}</span>` : nothing}
      </div>
      ${t && t.results.length ? html`<ul class="results" data-test-results>${t.results.map((r) => html`<li data-test-device=${r.deviceId} data-result=${r.result} class=${r.ok ? 'ok' : r.waiting ? 'wait' : 'bad'}>
        <bx-icon name=${r.ok ? 'check' : r.waiting ? 'clock' : 'warning'} label=${r.ok ? 'Accepted' : r.waiting ? 'No answer yet' : 'Not delivered'}></bx-icon>
        <span class="bx-facts wrap"><span class="nm" title=${r.deviceId}>${r.name || r.deviceId}</span><span data-words>${r.words}</span></span></li>`)}</ul>` : nothing}`;
  }

  _log(rows) {
    if (!rows.length) return html`<p class="empty" data-push-log-empty>Nothing was sent to you yet.</p>`;
    return html`<table class="t log" data-push-log>
      <thead><tr><th>When</th><th>From</th><th>What happened</th></tr></thead>
      <tbody>${rows.map((e) => html`<tr data-log=${e.id} data-row=${e.row} data-state=${e.state}>
        <td class="when" title=${when(e.at)}><time datetime=${stamp(e.at)}>${ago(e.at)}</time></td>
        <td class="from" title=${e.kind}>${e.from}</td>
        <td class="line"><span class="bx-facts wrap"><span data-words>${e.words}</span>${e.cleared ? html`<span class="muted" data-cleared>${e.cleared}</span>` : nothing}${e.others.map((o) => html`<span class="bad" data-other=${o.deviceId}>${o.name || o.deviceId}: ${o.words}</span>`)}</span></td>
      </tr>`)}</tbody></table>`;
  }

  _errors(a) {
    if (!a || !a.errors.length) return nothing;
    return html`<h3>Last errors</h3>
      <table class="t errs" data-push-errors>
      <thead><tr><th>When</th><th>Who</th><th>Phone</th><th>What happened</th></tr></thead>
      <tbody>${a.errors.map((e) => html`<tr data-error=${e.code}>
        <td class="when" title=${when(e.at)}><time datetime=${stamp(e.at)}>${ago(e.at)}</time></td>
        <td class="from">${e.user}</td>
        <td title=${e.deviceId}>${e.name || html`<span class="mono">${e.deviceId}</span>`}</td>
        <td class="line">${e.words}</td>
      </tr>`)}</tbody></table>`;
  }

  _skeleton() {
    const row = html`<tr><td><span class="bar w70"></span></td><td><span class="bar w50"></span></td><td><span class="bar w90"></span></td></tr>`;
    return html`<span class="sr" role="status">Loading phone notifications</span>
      <div class="skel" aria-hidden="true" data-push-loading><span class="bar w50"></span><span class="bar w30"></span>
        <table class="t"><tbody>${row}${row}</tbody></table></div>`;
  }

  render() {
    const st = this._st;
    if (st === null) return nothing;
    const loading = st === undefined;
    const working = loading || !!this._busy;
    if (!loading && st.error) {
      return html`<section id="push" data-push="error"><div class="head"><h2><bx-icon name="bell"></bx-icon>Phone notifications</h2></div>
        <p class="msg bad" role="alert" data-push-error>${st.error}</p></section>`;
    }
    const s = loading ? null : statusOf(st);
    const a = loading ? null : adminOf(this._cfg, this.devices);
    return html`<section id="push" class=${working ? 'bx-working' : ''} aria-busy=${working ? 'true' : 'false'} data-push=${loading ? 'loading' : s.enabled ? 'on' : 'off'}>
      <div class="head"><h2><bx-icon name="bell"></bx-icon>Phone notifications</h2><span class="grow"></span>${loading ? nothing : this._acts(s, a)}</div>
      ${loading ? this._skeleton() : html`
        <p class=${`status ${s.enabled ? '' : 'off'}`} data-push-status>${s.words}</p>
        ${a ? this._admin(a) : nothing}
        ${this._err ? html`<p class="msg bad" role="alert" data-push-error><bx-icon name="error"></bx-icon><span>${this._err}</span></p>` : nothing}
        <h3>Your phones</h3>
        ${this._phones(phonesOf(st, this.devices))}
        ${this._testTpl()}
        <h3>Your log</h3>
        ${this._log(logOf(st, { titleOf: (t) => this._titles.get(t) || '', devices: this.devices }))}
        ${a ? this._errors(a) : nothing}`}
    </section>`;
  }

  testApi() {
    const s = this;
    return {
      get state() { return s._st === undefined ? 'loading' : s._st === null ? 'none' : s._st.error ? 'error' : s._st.enabled ? 'on' : 'off'; },
      get busy() { return s._busy; },
      get confirming() { return s._confirm; },
      get error() { return s._err; },
      status: () => s._st,
      config: () => s._cfg,
      phones: () => phonesOf(s._st, s.devices),
      log: () => logOf(s._st, { titleOf: (t) => s._titles.get(t) || '', devices: s.devices }),
      test: () => s._test,
      reload: () => s.load(),
    };
  }
}

if (!customElements.get('bx-push-diag')) customElements.define('bx-push-diag', BxPushDiag);
