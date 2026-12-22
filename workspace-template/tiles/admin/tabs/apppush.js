/**
 * <bx-admin-apppush> — the "xbin app" tab's phone notifications (D396),
 * drawn by tabs/nativeapp.js between the native-runtime card and the iroh
 * tunneling section: the workspace's switch for push and an admin's facts
 * about it (/docs/protocol/devices.md §Push notifications).
 *
 *   the switch   Send notifications to phones. On is PUT /push/config {}
 *                (the relay and key xbind keeps, else its default relay;
 *                the first time, xbind registers the workspace with the
 *                relay); off is DELETE /push/config. Neither asks: off keeps
 *                the relay key and every registration, so on again needs
 *                nothing in the apps. A refusal puts the box back and says
 *                why. Where the environment sets the relay (`source: env`)
 *                the box is on and greyed, and says where it is set.
 *   the facts    GET /push/config: the relay's host, who turned push on or
 *                off and when, the relay key's last check, the
 *                registrations (and how many wait for a new handle), the
 *                counts since xbind started, and the last errors — when,
 *                who, which phone, xbind's words.
 *
 * The console's frame token carries xbin:admin, which those routes take. An
 * xbind without them (404) draws nothing; one from before the trail (D391)
 * has no errors to list, and the card lists none. Nothing new is imported from
 * /vendor/: a workspace's copy of this file meets whatever xbind it runs
 * on, so its few formatters are its own.
 */
import { LitElement, html, css, nothing } from 'lit';
import { base } from '../admin-css.js';
import { WithRouter, agoCoarse } from '../shared.js';
import { sandboxed } from '/vendor/bx-kit.js';

// at(path, init) → {status, ok, body}: an admin call whose status matters (404: no such route here), with the
// credential the document has — in the sandboxed console, the frame token through the in-frame client
async function at(path, init = {}) {
  const f = sandboxed() && window.xbin?.fetch ? window.xbin.fetch : fetch;
  const r = await f(`/api/xbin${path}`, {
    ...init, headers: { Accept: 'application/json', ...(init.body ? { 'Content-Type': 'application/json' } : {}) },
  });
  return { status: r.status, ok: r.ok, body: (await r.json().catch(() => ({}))) ?? {} };
}
const num = (v) => (Number.isFinite(Number(v)) ? Number(v) : 0);
const plural = (n, one, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;
const when = (t) => (num(t) ? new Date(num(t) * 1000).toLocaleString() : '');
// a relay URL's host (and port)
const hostOf = (u) => {
  const s = typeof u === 'string' ? u : '';
  if (!s) return '';
  try { return new URL(s).host; } catch { return s.replace(/^[a-z]+:\/\//i, '').split('/')[0]; }
};
// the counts in few words: sent and failed always, the rest when not 0
const counts = (s = {}) => [['sent', 'sent'], ['failed', 'failed'], ['limited', 'held back'], ['dropped', 'dropped'], ['retried', 'retried'], ['queued', 'queued']]
  .filter(([k], i) => i < 2 || num(s[k])).map(([k, w]) => ({ key: k, text: `${num(s[k])} ${w}` }));
// since when they are counted: "since 07:30" today, else "since Dec 20"
function since(at) {
  if (!num(at)) return '';
  const d = new Date(num(at) * 1000), n = new Date();
  if (d.toDateString() === n.toDateString()) return `since ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
  return `since ${d.toLocaleDateString('en-US', { month: 'short', day: 'numeric' })}`;
}

export class BxAdminAppPush extends WithRouter(LitElement) {
  static properties = {
    _c: { state: true },    // GET /push/config; null = loading, false = this xbind has none (404)
    _busy: { state: true }, // '' | 'on' | 'off'
    _err: { state: true },
  };
  static styles = [base, css`
    :host { display: block; margin-top: 16px; }
    .card { max-width: 560px; border: 1px solid var(--bx-border); border-radius: var(--bx-radius); padding: var(--bx-pad); background: var(--bx-panel); }
    .card h4 { margin: 0 0 8px; }
    .card h5 { margin: 16px 0 6px; font: var(--bx-font-micro); letter-spacing: var(--bx-tracking-micro); text-transform: uppercase; color: var(--bx-muted); }
    label.sw { display: flex; gap: 8px; align-items: flex-start; margin-top: 8px; }
    label.sw input { margin-top: 2px; flex: none; }
    .hint { color: var(--bx-muted); }
    .hint.env { margin-top: 8px; }
    .kv { display: grid; grid-template-columns: max-content minmax(0, 1fr); gap: 4px 12px; margin-top: 12px; }
    .kv > .k { color: var(--bx-muted); }
    .kv > .v { overflow-wrap: anywhere; }
    .bad { color: var(--bx-danger); }
    table.errs td { height: auto; }
    table.errs td.when { white-space: nowrap; color: var(--bx-muted); width: 1%; }
    table.errs td.who { white-space: nowrap; }
  `];

  constructor() { super(); this._c = null; this._busy = ''; }

  connectedCallback() { super.connectedCallback(); this._load(); }

  async _load() {
    try {
      const r = await at('/push/config');
      if (r.ok) this._c = r.body;
      else if (r.status === 404) this._c = false;
      else this._fail(r.body.error || `phone notifications: error ${r.status}`);
    } catch (e) { this._fail(e); }
  }

  async _set(el) {
    const on = el.checked;
    this._busy = on ? 'on' : 'off';
    try {
      const r = on ? await at('/push/config', { method: 'PUT', body: '{}' }) : await at('/push/config', { method: 'DELETE' });
      if (!r.ok) throw new Error(r.body.error || `error ${r.status}`);
      this._ok();
      this._emit('bx-admin-notice', on ? 'phone notifications are on: the xbin app gets this workspace\'s notifications'
        : 'phone notifications are off: the relay key and every registration stay');
      this._emit('bx-admin-refresh'); // the console's alerts: push off while phones wait for it (D396) comes or goes
    } catch (e) { this._fail(e); }
    await this._load();
    el.checked = !!this._c?.enabled; // a refusal puts the box back
    this._busy = '';
  }

  _facts(c) {
    const host = hostOf(c.relay) || hostOf(c.defaultRelay);
    // (an xbind from before the trail, D391, keeps no errors: no list then, rather than "none")
    const st = c.stats ?? {}, errs = Array.isArray(c.errors) ? [...c.errors].sort((a, b) => num(b.at) - num(a.at)) : null;
    return html`<div class="kv" data-push-facts>
        ${host ? html`<span class="k">Relay</span><span class="v facts" data-push-relay><span class="mono">${host}</span>${c.relay ? nothing
          : html`<span class="muted">the default relay</span>`}</span>` : nothing}
        ${num(c.set) ? html`<span class="k">${c.enabled ? 'turned on' : 'turned off'}</span><span class="v facts" data-push-set>${c.by
          ? html`<span>by <span class="mono">${c.by}</span></span>` : nothing}<span title=${when(c.set)}>${agoCoarse(num(c.set))}</span></span>` : nothing}
        ${num(c.keyChecked) || c.keyError ? html`<span class="k">Relay key</span><span class="v" data-push-key>${c.keyError
          ? html`<span class="bad" title=${num(c.keyChecked) ? `checked ${when(c.keyChecked)}` : ''}>${c.keyError}</span>`
          : html`<span title=${when(c.keyChecked)}>checked ${agoCoarse(num(c.keyChecked))}</span>`}</span>` : nothing}
        <span class="k">Registrations</span><span class="v facts" data-push-devices><span>${plural(num(c.devices), 'phone')} registered</span>${num(c.staleDevices)
          ? html`<span class="warn-ic" title="the relay no longer delivers to their handle: each app makes a new one when it next opens">${num(c.staleDevices)} ${num(c.staleDevices) === 1 ? 'waits' : 'wait'} for a new handle</span>` : nothing}</span>
        <span class="k">Counts</span><span class="v facts" data-push-counts>${counts(st).map((x) => html`<span data-count=${x.key}>${x.text}</span>`)}${num(st.since)
          ? html`<span class="muted" title=${`counted since ${when(st.since)}`}>${since(st.since)}</span>` : nothing}</span>
      </div>
      ${errs ? html`<h5>Last errors</h5>` : nothing}
      ${!errs ? nothing : errs.length ? html`<table class="errs" data-push-errors>
        <thead><tr><th>When</th><th>Who</th><th>Phone</th><th>What happened</th></tr></thead>
        <tbody>${errs.map((e) => html`<tr data-error=${e.code ?? ''}>
          <td class="when" title=${when(e.at)}>${agoCoarse(num(e.at))}</td>
          <td class="who">${e.user ?? ''}</td>
          <td class="mono">${e.deviceId ?? ''}</td>
          <td>${e.words ?? ''}</td>
        </tr>`)}</tbody></table>` : html`<div class="muted" data-push-errors-none>none</div>`}`;
  }

  render() {
    const c = this._c;
    if (c === false) return nothing; // an xbind without these routes
    if (!c) return html`<div class="card"><div class="hint">loading…</div></div>`;
    const env = c.source === 'env';
    return html`<div class="card" data-apppush=${c.enabled ? 'on' : 'off'}>
      <h4>Phone notifications</h4>
      <div class="hint">Notifications reach the xbin app (iPhone, iPad) through a push relay: it holds the key for Apple's
        push service, hands each notification to Apple for the phone it is for, and never sees what one says, which is
        sealed to that phone's own key. Turning this off keeps the relay key and every phone's registration, so turning it
        on again needs nothing in the apps. Your own phones, a test notification and your log are on
        <a href="/xbin/devices#push" target="_blank" rel="noopener">your devices page</a>
        (<a href="/docs/protocol/devices.md" target="_blank" rel="noopener">how push works</a>).</div>
      <label class="sw"><input type="checkbox" data-push-enable .checked=${!!c.enabled} ?disabled=${!!this._busy || env}
          @change=${(e) => this._set(e.target)}>
        <span><b>Send notifications to phones</b> with the xbin app${this._busy
          ? html` <span class="muted" data-push-busy>${this._busy === 'on' ? 'turning on…' : 'turning off…'}</span>` : nothing}</span></label>
      ${env ? html`<div class="hint env" data-push-env><bx-icon name="info"></bx-icon> The relay is set by this xbind's environment
        (<span class="mono">XBIN_PUSH_RELAY</span>, <span class="mono">XBIN_PUSH_RELAY_KEY</span>): it is turned on and off there
        (<a href="/docs/config.md" target="_blank" rel="noopener">config</a>).</div>` : nothing}
      ${this._facts(c)}
    </div>`;
  }
}
customElements.define('bx-admin-apppush', BxAdminAppPush);
