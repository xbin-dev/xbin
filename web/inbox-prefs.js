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
 *                 Quiet (kept, not counted, no popup, never pushed), Off
 *                 (nothing kept or pushed). A tile muted from the phone is a
 *                 tile capped Quiet: Unmute lifts it.
 *   Quiet hours   stored with the preferences; nothing follows them yet,
 *                 and the row says so.
 *   Phone         one line, only while push is off for the workspace or
 *                 none of the person's phones is registered (GET
 *                 /push/status `why` off or no-device): xbind's sentence
 *                 and the way to /xbin/devices#push (D393) — the inbox's
 *                 rows don't repeat it. Nothing on an xbind without that
 *                 route.
 *
 * The settings window joins this section with the shell's own Notifications
 * rows (what was dismissed: shell-alerts.js), which follow these.
 * testApi(): the view, rows(), setCap(source, cap), message.
 */
import { LitElement, html, nothing, unsafeCSS, css } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import '/vendor/bx-tile-icon.js'; // a tile source named with its icon (D369)
import { settingsCssText } from '/vendor/settings-css.js';
import { inboxStore } from '/vendor/inbox-client.js';
import { ago, when, sourceTitle } from '/vendor/inbox-model.js';
import { saidOnce } from '/vendor/push-model.js';

const CAPS = [
  ['all', 'All', 'As its source sends them: important ones pop up until you open them'],
  ['normal', 'Up to normal', 'An important one comes as normal: counted, a short popup'],
  ['quiet', 'Quiet', 'Kept in your inbox, not counted: no popup, never pushed to your phone'],
  ['off', 'Off', 'Nothing kept or pushed from it'],
];
const SENDER_WORDS = { xbin: 'Agent sessions and scheduled jobs', wsagent: 'Requests, questions and reports', tile: '' };
const zone = () => { try { return Intl.DateTimeFormat().resolvedOptions().timeZone || ''; } catch { return ''; } };
const TIME = /^([01]\d|2[0-3]):[0-5]\d$/;

export class BxInboxPrefs extends LitElement {
  static properties = { _v: { state: true }, _msg: { state: true }, _busy: { state: true }, _titles: { state: true }, _pushOff: { state: true } };

  static styles = [unsafeCSS(settingsCssText), css`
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
  `];

  constructor() {
    super();
    this.store = inboxStore();
    this._v = null;
    this._msg = null;
    this._busy = '';
    this._titles = new Map();
    this._pushOff = null; // xbind's words while push is off for the workspace, or no phone of the person's is registered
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

  // whether the person's notifications can reach a phone at all (D393): a line only while push is off or no phone
  // of theirs is registered; nothing where xbind has no such route
  async _loadPush() {
    try {
      const r = await fetch('/api/xbin/push/status', { credentials: 'same-origin' });
      const words = saidOnce(r.ok ? await r.json() : null);
      this._pushOff = words ? { words } : null;
    } catch { this._pushOff = null; }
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
    const srcs = this._sources(), qh = v.quietHours, off = this._pushOff;
    return html`<div class="bxs-rows">
      ${off ? html`<div class="bxs-row" data-setting="push"><div class="bxs-label"><span class="bxs-name">Phone notifications</span>
        <span class="bxs-about" data-push-off>${off.words}</span></div>
        <div class="bxs-ctl"><a class="bxs-btn" href="/xbin/devices#push" data-push-link aria-label="Open phone notifications on the devices page" title="/xbin/devices: phone notifications">Open</a></div></div>` : nothing}
      <div class="bxs-group">Sources</div>
      ${srcs.length ? html`<div class="bxs-block" data-setting="sources">
        <table class="bxs-table"><thead><tr><th>Source</th><th>Last</th><th>Kept</th><th>What reaches you</th><th></th></tr></thead>
          <tbody>${srcs.map((k) => this._row(k))}</tbody></table>
        <p class="bxs-note">Muting a tile on your phone caps it Quiet. xbind's own notices about your partitions and your account always come as they are sent.</p></div>`
        : html`<div class="bxs-row" data-setting="sources"><div class="bxs-label"><span class="bxs-name">Sources</span>
          <span class="bxs-about">No source has sent you a notification yet. Each one that does is listed here, with what reaches you from it.</span></div><div class="bxs-ctl"></div></div>`}
      <div class="bxs-row bxs-start" data-setting="quiet-hours">
        <div class="bxs-label"><span class="bxs-name" id="nt-qh">Quiet hours</span>
          <span class="bxs-about">Kept with your settings. Nothing follows them yet: notifications still reach your phone at any hour.</span></div>
        <div class="bxs-ctl col" role="group" aria-labelledby="nt-qh">
          <label class="bxs-switch"><input type="checkbox" role="switch" data-quiet-on .checked=${!!qh} ?disabled=${this._busy === 'quiet'}
            @change=${(e) => this._quiet(e.target.checked)}><span class="bxs-track"></span>${qh ? 'On' : 'Off'}</label>
          ${qh ? html`<span class="qh"><label>From <input type="time" data-quiet-from .value=${qh.from || '22:00'} @change=${(e) => this._quiet(true, e.target.value, qh.to)}></label>
            <label>to <input type="time" data-quiet-to .value=${qh.to || '07:00'} @change=${(e) => this._quiet(true, qh.from, e.target.value)}></label>
            <span class="tz">${qh.tz || zone()}</span></span>` : nothing}
        </div></div>
      ${this._msg ? html`<div class=${`bxs-msg ${this._msg.bad ? 'bad' : 'ok'}`} role="status" data-msg><bx-icon name=${this._msg.bad ? 'warning' : 'check'}></bx-icon>${this._msg.text}</div>` : nothing}
    </div>`;
  }

  testApi() {
    const s = this;
    return {
      get prefs() { return s._v; },
      get message() { return s._msg ? s._msg.text : ''; },
      get pushOff() { return s._pushOff ? s._pushOff.words : null; }, // xbind's words while push is off or no phone is registered (D393), else null
      whenPush: () => Promise.resolve(s._pushRead).then(() => s.updateComplete), // …once its GET /push/status is answered and drawn
      rows: () => s._sources().map((k) => ({ source: k.source, cap: ((s._v && s._v.sources) || {})[k.source] || 'all' })),
      setCap: (src, cap) => s.setCap(src, cap),
      reload: () => s.reload(),
    };
  }
}

if (!customElements.get('bx-inbox-prefs')) customElements.define('bx-inbox-prefs', BxInboxPrefs);
