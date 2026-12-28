/**
 * <bx-inbox-prefs> — Settings › Notifications, xbind's rows (D347;
 * docs/elements.md §The notification inbox): the person's preferences of
 * their inbox (GET / PUT /api/xbin/notifications/prefs), saved as they
 * change.
 *
 *   Sources       each source the person has heard from (and each one they
 *                 set a cap for): its name, when it last sent, how many of
 *                 its notifications are kept, and its cap — All (as it
 *                 sends), Up to normal (an important one comes as normal),
 *                 Quiet (in the list only: no pop-up, not counted, never
 *                 pushed), Off (nothing kept or pushed). A tile muted from the phone is a
 *                 tile capped Quiet: Unmute lifts it.
 *   Quiet ones on your phone   phoneQuiet (D438): Without a sound, in its
 *                 Notification Center (silent, what xbind answers for one
 *                 who never chose), or Not at all (none).
 *   Quiet hours   stored with the preferences; nothing follows them yet,
 *                 and the row says so.
 *   Phone notifications   first, whenever GET /push/status answers (D393,
 *                 D396): xbind's sentence (`words`) as it is, and Phones and
 *                 log, the way to /xbin/devices#push (the phones, the log,
 *                 Turn off) — the inbox's rows don't repeat it. Push off: a
 *                 warning, and for one who may turn it on (`admin`) Turn on,
 *                 one click (PUT /push/config {}; a refusal in the section's
 *                 message line), after which the status is read again and
 *                 the window asked for its Notifications mark again
 *                 (settings.rebadge). Push on, with a phone of theirs
 *                 registered: Send a test notification (POST /push/test),
 *                 each phone's answer under the row, verbatim, or a
 *                 refusal's words. No Turn off here: these are a person's
 *                 preferences. Nothing on a 403 or 404 (a view-as, an xbind
 *                 without the route).
 *
 * The settings window joins this section with the shell's own Notifications
 * rows (what was dismissed: shell-alerts.js), which follow these.
 * testApi(): the view, rows(), setCap(source, cap), message, the push row's
 * state (push, pushWords, pushBusy, test) and acts (turnOn, sendTest).
 */
import { LitElement, html, nothing, unsafeCSS, css } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import '/vendor/bx-tile-icon.js'; // a tile source named with its icon (D369)
import { settingsCssText } from '/vendor/settings-css.js';
import { factsCssText } from '/vendor/bx-facts.js';
import { inboxStore } from '/vendor/inbox-client.js';
import { ago, when, sourceTitle } from '/vendor/inbox-model.js';
import { statusOf, testOf } from '/vendor/push-model.js';

const CAPS = [
  ['all', 'All', 'As it sends them'],
  ['normal', 'Up to normal', 'An important one comes as normal: it waits for a Focus on your phone to end'],
  ['quiet', 'Quiet', 'In the list only: no pop-up, no count, nothing on your phone'],
  ['off', 'Off', 'Nothing from it'],
];
const SENDER_WORDS = { xbin: 'Agent sessions and scheduled jobs', wsagent: 'Requests, questions and reports', tile: '' };
const zone = () => { try { return Intl.DateTimeFormat().resolvedOptions().timeZone || ''; } catch { return ''; } };
const TIME = /^([01]\d|2[0-3]):[0-5]\d$/;

// pushCall(path, init) → {status, ok, body}: an /api/xbin call with the person's own session (phone notifications
// are theirs: a tile's credential, a view-as or a preview is refused)
async function pushCall(path, init = {}) {
  try {
    const r = await fetch(`/api/xbin${path}`, { credentials: 'same-origin', ...init,
      headers: { Accept: 'application/json', ...(init.body ? { 'Content-Type': 'application/json' } : {}) } });
    return { status: r.status, ok: r.ok, body: (await r.json().catch(() => ({}))) ?? {} };
  } catch (e) { return { status: 0, ok: false, body: { error: `xbind didn't answer: ${e.message}` } }; }
}

export class BxInboxPrefs extends LitElement {
  static properties = {
    _v: { state: true }, _msg: { state: true }, _busy: { state: true }, _titles: { state: true },
    _push: { state: true },     // GET /push/status (D391), or null: no row (403, 404, unreadable)
    _pushBusy: { state: true }, // '' | 'on' | 'test'
    _test: { state: true },     // testOf(): the last test's answer
  };

  static styles = [unsafeCSS(settingsCssText), unsafeCSS(factsCssText), css`
    :host { display: block; }
    .src { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
    .src .nm { font-weight: 600; overflow-wrap: anywhere; }
    .src .nm bx-tile-icon { margin-right: 6px; }
    .src .mono { color: var(--bx-muted, #A3A6B6); overflow-wrap: anywhere; }
    td.num { white-space: nowrap; color: var(--bx-muted, #A3A6B6); }
    .bxs-seg button { min-height: 24px; padding: 0 8px; }
    .qh { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
    .qh input[type=time] { width: 112px; }
    .qh .tz { min-width: 0; color: var(--bx-muted, #A3A6B6); }
    .bxs-rows > [data-setting="push"] { border-top: 0; }
    /* each phone's answer to a test, as /xbin/devices#push lists them */
    .bxs-block[data-setting="push-test"] { border-top: 0; padding-top: 0; }
    .tw { margin: 0; }
    .tw.bad { color: var(--bx-danger, #FF7A7A); }
    ul.results { list-style: none; margin: 4px 0 0; padding: 0; }
    ul.results li { display: flex; align-items: baseline; gap: 6px; padding: 2px 0; }
    ul.results li bx-icon { flex: none; align-self: center; }
    ul.results li.ok bx-icon { color: var(--bx-ok, #A3CF5E); }
    ul.results li.bad bx-icon { color: var(--bx-danger, #FF7A7A); }
    ul.results li.wait bx-icon { color: var(--bx-muted, #A3A6B6); }
    ul.results .nm { font-weight: 600; overflow-wrap: anywhere; }
  `];

  constructor() {
    super();
    this.store = inboxStore();
    this._v = null;
    this._msg = null;
    this._busy = '';
    this._titles = new Map();
    this._push = null;
    this._pushBusy = '';
    this._test = null;
  }

  connectedCallback() {
    super.connectedCallback();
    this._off = this.store.subscribe((st) => { if (st.prefsV && st.prefsV !== this._v) this._v = st.prefsV; });
    this.reload();
    this._loadTitles();
    this._pushRead = this._loadPush();
  }

  disconnectedCallback() { super.disconnectedCallback(); this._off?.(); }

  async reload() {
    const v = await this.store.prefs();
    if (!v) this._msg = { bad: true, text: 'Your notification settings could not be read.' };
  }

  async _loadTitles() {
    try {
      const r = await fetch('/api/xbin/components', { credentials: 'same-origin' });
      if (r.ok) { const list = await r.json(); this._titles = new Map((Array.isArray(list) ? list : []).filter((c) => c && c.path && c.title).map((c) => [c.path, String(c.title).slice(0, 80)])); }
    } catch { /* paths, then */ }
  }

  // whether the person's notifications reach a phone at all (D393, D396): the row, whenever xbind answers; nothing
  // where it has no such route or this isn't the person's own session
  async _loadPush() {
    const r = await pushCall('/push/status');
    if (r.ok && r.body && typeof r.body === 'object') this._push = r.body;
    else if (r.status === 403 || r.status === 404) this._push = null; // (a read again that failed otherwise keeps the row it had)
  }

  // Turn on (D396): one click, the relay and key xbind keeps (else its default relay); the status again, and the
  // window's mark on Notifications
  async turnOn() {
    if (this._pushBusy) return;
    this._pushBusy = 'on';
    const r = await pushCall('/push/config', { method: 'PUT', body: '{}' });
    if (r.ok) { if (this._msg && this._msg.push) this._msg = null; } else this._msg = { bad: true, push: true, text: r.body.error || `error ${r.status}` };
    await this._loadPush();
    this._pushBusy = '';
    this.settings?.rebadge?.('notifications');
  }

  // Send a test notification: each phone's answer, named from the person's sign-in devices (GET /devices)
  async sendTest() {
    if (this._pushBusy) return;
    this._pushBusy = 'test';
    const [r, d] = await Promise.all([pushCall('/push/test', { method: 'POST', body: '{}' }), pushCall('/devices')]);
    this._test = testOf(r.status, r.body, (d.ok && d.body && d.body.devices) || [], this._push);
    await this._loadPush();
    this._pushBusy = '';
  }

  // the sources a person can set: those they've heard from, then those they set a cap for
  _sources() {
    const v = this._v || {}, out = [], seen = new Set();
    for (const k of v.known || []) { if (!k || !k.source || seen.has(k.source)) continue; seen.add(k.source); out.push(k); }
    for (const src of Object.keys(v.sources || {})) if (!seen.has(src)) { seen.add(src); out.push({ source: src, sender: src === 'xbin' || src === 'wsagent' ? src : 'tile', tile: src.includes('/') ? src : '' }); }
    return out;
  }

  async _save(p, what) {
    this._busy = what;
    const res = await this.store.setPrefs(p);
    this._busy = '';
    this._msg = res.ok ? { text: 'Saved.' } : { bad: true, text: res.error };
  }

  _full(patch) {
    const v = this._v || {};
    return { sources: { ...(v.sources || {}) }, ...(v.quietHours ? { quietHours: v.quietHours } : {}), ...(v.phoneQuiet ? { phoneQuiet: v.phoneQuiet } : {}), ...patch };
  }

  setCap(source, cap) {
    const p = this._full({});
    if (cap === 'all') delete p.sources[source]; else p.sources[source] = cap;
    return this._save(p, `cap:${source}`);
  }

  _quiet(on, from, to) {
    const v = this._v || {}, cur = v.quietHours || {};
    const p = this._full({});
    if (!on) delete p.quietHours;
    else {
      const f = TIME.test(from || '') ? from : (cur.from || '22:00'), t = TIME.test(to || '') ? to : (cur.to || '07:00');
      p.quietHours = { from: f, to: t, tz: cur.tz || zone() };
    }
    return this._save(p, 'quiet');
  }

  _phone(v) { return this._save(this._full({ phoneQuiet: v }), 'phone'); }

  _row(k) {
    const v = this._v || {}, cap = (v.sources || {})[k.source] || 'all', muted = cap === 'quiet' || cap === 'off';
    const title = k.sender === 'tile' || (k.tile && k.source === k.tile) ? (this._titles.get(k.source) || sourceTitle(k.source, () => '')) : sourceTitle(k.source, () => '');
    const sub = k.sender === 'tile' || k.source.includes('/') ? k.source : SENDER_WORDS[k.source] || '';
    const busy = this._busy === `cap:${k.source}`;
    return html`<tr data-bxs-row data-source=${k.source}>
      <td><span class="src"><span class="nm">${k.sender === 'tile' || (k.tile && k.source === k.tile) ? html`<bx-tile-icon tile=${k.tile || k.source} size="16"></bx-tile-icon>` : nothing}${title}</span>${sub ? html`<span class=${k.source.includes('/') ? 'mono' : 'bxs-note'}>${sub}</span>` : nothing}</span></td>
      <td class="num" title=${k.last ? when(k.last) : ''}>${k.last ? ago(k.last) : ''}</td>
      <td class="num bxs-num">${k.rows != null ? k.rows : ''}</td>
      <td><span class="bxs-seg" role="group" aria-label=${`${title}: what reaches you`}>${CAPS.map(([id, word, about]) => html`<button data-cap=${id}
        aria-pressed=${cap === id ? 'true' : 'false'} title=${about} ?disabled=${busy} @click=${() => this.setCap(k.source, id)}>${word}</button>`)}</span></td>
      <td class="act">${muted ? html`<button data-unmute=${k.source} ?disabled=${busy} title="Lift the cap: everything it sends reaches you as it is sent"
        @click=${() => this.setCap(k.source, 'all')}><bx-icon name="bell"></bx-icon>Unmute</button>` : nothing}</td>
    </tr>`;
  }

  render() {
    const v = this._v;
    if (!v) return html`<div class="bxs-rows"><div class="bxs-row"><div class="bxs-label"><span class="bxs-name">Sources</span>
      <span class="bxs-about">${this._msg ? this._msg.text : 'Loading…'}</span></div><div class="bxs-ctl"></div></div></div>`;
    const srcs = this._sources(), qh = v.quietHours;
    return html`<div class="bxs-rows">
      ${this._pushRow()}
      <div class="bxs-group">Sources</div>
      ${srcs.length ? html`<div class="bxs-block" data-setting="sources">
        <table class="bxs-table"><thead><tr><th>Source</th><th>Last</th><th>Kept</th><th>What reaches you</th><th></th></tr></thead>
          <tbody>${srcs.map((k) => this._row(k))}</tbody></table>
        <p class="bxs-note">Muting a tile on your phone caps it Quiet. xbind's own notices about your partitions and your account always come as they are sent.</p></div>`
        : html`<div class="bxs-row" data-setting="sources"><div class="bxs-label"><span class="bxs-name">Sources</span>
          <span class="bxs-about">No source has sent you a notification yet. Each one that does is listed here, with what reaches you from it.</span></div><div class="bxs-ctl"></div></div>`}
      <div class="bxs-row" data-setting="phone-quiet">
        <div class="bxs-label"><span class="bxs-name" id="nt-pq">Quiet ones on your phone</span></div>
        <div class="bxs-ctl"><span class="bxs-seg" role="group" aria-labelledby="nt-pq">${[['silent', 'Without a sound'], ['none', 'Not at all']].map(([id, word]) => html`<button data-phone-quiet=${id}
          aria-pressed=${(v.phoneQuiet === 'none') === (id === 'none') ? 'true' : 'false'} ?disabled=${this._busy === 'phone'} @click=${() => this._phone(id)}>${word}</button>`)}</span></div></div>
      <div class="bxs-row bxs-start" data-setting="quiet-hours">
        <div class="bxs-label"><span class="bxs-name" id="nt-qh">Quiet hours</span>
          <span class="bxs-about">Kept with your settings. Nothing follows them yet: notifications still reach your phone at any hour.</span></div>
        <div class="bxs-ctl col" role="group" aria-labelledby="nt-qh">
          <label class="bxs-switch"><input type="checkbox" role="switch" data-quiet-on .checked=${!!qh} ?disabled=${this._busy === 'quiet'}
            @change=${(e) => this._quiet(e.target.checked)}><span class="bxs-track"></span>${qh ? 'On' : 'Off'}</label>
          ${qh ? html`<span class="qh"><label>From <input type="time" data-quiet-from .value=${qh.from || '22:00'} @change=${(e) => this._quiet(true, e.target.value, qh.to)}></label>
            <label>To <input type="time" data-quiet-to .value=${qh.to || '07:00'} @change=${(e) => this._quiet(true, qh.from, e.target.value)}></label>
            <span class="tz">${qh.tz || zone()}</span></span>` : nothing}
        </div></div>
      ${this._msg ? html`<div class=${`bxs-msg ${this._msg.bad ? 'bad' : 'ok'}`} role="status" data-msg><bx-icon name=${this._msg.bad ? 'warning' : 'check'}></bx-icon>${this._msg.text}</div>` : nothing}
    </div>`;
  }

  // the row: xbind's sentence, a warning while push is off; Turn on for one who may; a test for one with a phone
  _pushRow() {
    const p = this._push;
    if (!p) return nothing;
    const st = statusOf(p), off = !st.enabled, busy = !!this._pushBusy, t = this._test;
    const phones = Array.isArray(p.devices) ? p.devices.length : 0;
    return html`<div class="bxs-row" data-setting="push" data-push=${off ? 'off' : 'on'}>
        <div class="bxs-label"><span class="bxs-name" id="nt-push">Phone notifications</span>
          <span class=${`bxs-about ${off ? 'warn' : ''}`} data-push-words ?data-push-off=${off}>${off ? html`<bx-icon name="warning" label="Warning"></bx-icon>` : nothing}<span>${st.words}</span></span></div>
        <div class="bxs-ctl" role="group" aria-labelledby="nt-push">
          ${off && st.admin ? html`<button class="primary" data-push-on ?disabled=${busy} title="Turn phone notifications on for this workspace"
            @click=${() => this.turnOn()}>${this._pushBusy === 'on' ? 'Turning on…' : 'Turn on'}</button>` : nothing}
          ${!off && phones ? html`<button data-push-test ?disabled=${busy} @click=${() => this.sendTest()}>${this._pushBusy === 'test' ? 'Sending…' : 'Send a test notification'}</button>` : nothing}
          <a class="bxs-btn" href="/xbin/devices#push" data-push-link title="/xbin/devices: your phones, what became of each notification, and for an admin Turn off">Phones and log</a>
        </div></div>
      ${t && (t.words || t.results.length) ? html`<div class="bxs-block" data-setting="push-test">
        ${t.words ? html`<p role="status" data-test-words class=${`tw bxs-note ${t.ok ? '' : 'bad'}`}>${t.words}</p>` : nothing}
        ${t.results.length ? html`<ul class="results" data-test-results>${t.results.map((r) => html`<li data-test-device=${r.deviceId} data-result=${r.result} class=${r.ok ? 'ok' : r.waiting ? 'wait' : 'bad'}>
          <bx-icon name=${r.ok ? 'check' : r.waiting ? 'clock' : 'warning'} label=${r.ok ? 'Accepted' : r.waiting ? 'No answer yet' : 'Not delivered'}></bx-icon>
          <span class="bx-facts wrap"><span class="nm" title=${r.deviceId}>${r.name || r.deviceId}</span><span data-words>${r.words}</span></span></li>`)}</ul>` : nothing}
      </div>` : nothing}`;
  }

  testApi() {
    const s = this;
    return {
      get prefs() { return s._v; },
      get message() { return s._msg ? s._msg.text : ''; },
      get push() { return s._push ? { ...statusOf(s._push), devices: Array.isArray(s._push.devices) ? s._push.devices.length : 0 } : null; }, // GET /push/status as the row reads it, or null: no row
      get pushWords() { return s._push ? statusOf(s._push).words : null; },
      get pushBusy() { return s._pushBusy; },
      test: () => s._test,
      turnOn: () => s.turnOn(),
      sendTest: () => s.sendTest(),
      whenPush: () => Promise.resolve(s._pushRead).then(() => s.updateComplete), // …once its GET /push/status is answered and drawn
      rows: () => s._sources().map((k) => ({ source: k.source, cap: ((s._v && s._v.sources) || {})[k.source] || 'all' })),
      setCap: (src, cap) => s.setCap(src, cap),
      reload: () => s.reload(),
    };
  }
}

if (!customElements.get('bx-inbox-prefs')) customElements.define('bx-inbox-prefs', BxInboxPrefs);
