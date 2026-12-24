/**
 * <bx-agent-usage> — a person's coding agent's account and plan usage, as
 * the running adapter last reported it (D360; GET /agent/usage, the
 * `agent-usage` event; words: agent-usage-words.js). The person's own:
 * the route answers only them (an admin, view-as, a tile get their own or
 * nothing), so the element draws nothing where it is refused.
 *
 *   face="row"    (Settings → You → Coding agents, a sign-in's row) the
 *                 plan, the account (email, else name), compact meters
 *                 with their reset times, how old it is; key="saved:<id>"
 *                 or "home:<harness>", kind = the saved sign-in's kind
 *                 (label: what it is, drawn only with something to say)
 *   face="chip"   the binding meter alone (the table's Sign-in column)
 *   face="header" (the Agent tab) session=<id>: the plan and the binding
 *                 meter of what that session runs on, or "Plan limit
 *                 reached" and when it resets
 *
 * One snapshot list per page, read once and kept by the event; "Show my
 * account's email" is this device's choice (localStorage), off for a
 * shared screen — emailRow() is its switch.
 */
import { LitElement, html, css, nothing } from '/vendor/lit-all.min.js';
import { USAGE, usageView, headerView } from '/vendor/agent-usage-words.js';
import '/vendor/chat/tip.js';

const EMAIL_KEY = 'xbin.usage.showEmail';
const listeners = new Set();
const snaps = new Map(); // key → snapshot
let loaded = null; // the one GET /agent/usage of this page
let refused = false;

/** showEmail(): this device shows accounts' emails (the default). */
export function showEmail() {
  try { return localStorage.getItem(EMAIL_KEY) !== '0'; } catch { return true; }
}

/** setShowEmail(on): this device's choice; every drawn sign-in follows. */
export function setShowEmail(on) {
  try { if (on) localStorage.removeItem(EMAIL_KEY); else localStorage.setItem(EMAIL_KEY, '0'); } catch { /* the page's choice alone */ }
  notify();
}

function notify() { for (const f of listeners) f(); }

async function getJSON(path) {
  const r = await fetch(`/api/xbin${path}`, { credentials: 'same-origin' });
  if (r.status === 403 || r.status === 501) { refused = true; return null; }
  if (!r.ok) return null;
  return r.json();
}

function load() {
  if (!loaded) {
    loaded = (async () => {
      try {
        const es = await import('/vendor/events-socket.js');
        es.onEvent((e) => { if (e && e.type === 'agent-usage' && e.data && e.data.key) { snaps.set(e.data.key, e.data); notify(); } });
      } catch { /* no socket: what was read stands */ }
      try {
        const d = await getJSON('/agent/usage');
        for (const s of (d && d.usage) || []) snaps.set(s.key, s);
      } catch { /* none to show */ }
      notify();
    })();
  }
  return loaded;
}

/** sessionKey(id): the key a session of the caller's reports into ("" none). */
async function sessionKey(id) {
  try {
    const d = await getJSON(`/agent/usage?session=${encodeURIComponent(id)}`);
    if (d && d.usage) snaps.set(d.key, d.usage);
    return (d && d.key) || '';
  } catch { return ''; }
}

/** emailRow(): Settings' "Show my account's email" switch (this device). */
export function emailRow() {
  const id = 'au-email';
  return html`<div class="bxs-row" data-setting="usage-email" data-tip=${USAGE.showEmailTip}>
    <div class="bxs-label"><span class="bxs-name" id=${id}>${USAGE.showEmail}</span></div>
    <div class="bxs-ctl"><label class="bxs-switch"><input type="checkbox" role="switch" data-usage-email aria-labelledby=${id} .checked=${showEmail()}
      @change=${(e) => setShowEmail(e.target.checked)}><span class="bxs-track"></span></label></div></div>`;
}

class BxAgentUsage extends LitElement {
  static properties = {
    key: { type: String },
    kind: { type: String },
    label: { type: String },
    session: { type: String },
    face: { type: String, reflect: true },
    _key: { state: true },
    _tick: { state: true },
  };

  static styles = css`
    :host { display: inline-flex; flex-wrap: wrap; align-items: center; gap: 4px 10px; min-width: 0; font: var(--bx-font-meta, 12.5px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); color: var(--bx-muted, #A3A6B6); }
    :host([hidden]), .none { display: none; }
    :host([face="row"]) { display: flex; margin-top: 2px; }
    :host([face="chip"]) { margin-left: 8px; vertical-align: middle; }
    .plan { color: var(--bx-text, #E9EAF0); }
    .acct { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 28ch; }
    .m { display: inline-flex; align-items: center; gap: 5px; white-space: nowrap; }
    .bar { position: relative; display: inline-block; width: 44px; height: 5px; border-radius: var(--bx-radius, 2px); background: var(--bx-border-strong, #666A7E); overflow: hidden; }
    .bar > i { position: absolute; inset: 0 auto 0 0; background: var(--bx-ok, #A3CF5E); }
    .warn .bar > i { background: var(--bx-warn, #F2994A); }
    .bad .bar > i { background: var(--bx-danger, #FF7A7A); }
    .warn .amt { color: var(--bx-warn, #F2994A); }
    .bad, .bad .amt { color: var(--bx-danger, #FF7A7A); }
    .reset, .seen, .note { color: var(--bx-muted, #A3A6B6); }
    .ex { display: inline-flex; align-items: center; gap: 6px; color: var(--bx-danger, #FF7A7A); }
  `;

  constructor() {
    super();
    this.face = 'row';
    // a change (an agent-usage event, the first load, the minute's tick): a
    // header whose session has no key yet asks again — xbind answers "none"
    // until the session's sign-in is settled, moments after its id is known,
    // and an ask that early was the only one: the header stayed empty
    this._on = () => { this._tick = (this._tick || 0) + 1; if (this.session && !this._key) this._resolve(); };
  }

  connectedCallback() {
    super.connectedCallback();
    listeners.add(this._on);
    load().then(() => this._resolve());
    this._timer = setInterval(this._on, 60000); // "seen … ago", "resets in …" move on
  }

  disconnectedCallback() {
    super.disconnectedCallback();
    listeners.delete(this._on);
    clearInterval(this._timer);
  }

  updated(changed) {
    if (!changed.has('session') && !changed.has('key')) return;
    if (changed.has('session')) this._key = ''; // another session: its own key, asked for below
    this._resolve();
  }

  async _resolve() {
    if (!this.session) { this._key = this.key || ''; return; }
    const want = this.session, gen = (this._gen = (this._gen || 0) + 1);
    const k = await sessionKey(want);
    // the newest ask for this session answers; a "none" that was asked earlier and came back later never takes a key away
    if (want !== this.session || gen !== this._gen || (!k && this._key)) return;
    this._key = k;
  }

  render() {
    if (refused || !this._key && !this.kind) return nothing;
    const snap = (this._key && snaps.get(this._key)) || null, now = Date.now();
    if (this.face === 'header') return this._header(snap, now);
    const v = usageView(snap, { kind: this.kind || '', showEmail: showEmail(), now });
    if (this.face === 'chip') {
      const m = v.exceeded ? null : v.meters.slice().sort((a, b) => (b.fill ?? -1) - (a.fill ?? -1))[0];
      if (v.exceeded) return html`<span class="ex" data-usage-exceeded data-tip=${v.exceeded.reset || nothing}>${v.exceeded.text}</span>`;
      return m ? this._meter(m, true) : nothing;
    }
    if (!v.plan && !v.account && !v.meters.length && !v.note) return nothing;
    return html`${this.label ? html`<span class="what">${this.label}</span>` : nothing}
      ${v.plan ? html`<span class="plan" data-usage-plan>${v.plan}</span>` : nothing}
      ${v.account ? html`<span class="acct" data-usage-account data-tip-title="" data-tip=${v.account}>${v.account}</span>` : nothing}
      ${v.exceeded ? html`<span class="ex" data-usage-exceeded>${v.exceeded.text}${v.exceeded.reset ? html`<span>${v.exceeded.reset}</span>` : nothing}</span>` : nothing}
      ${v.meters.map((m) => this._meter(m, false))}
      ${v.note ? html`<span class="note" data-usage-note>${v.note}</span>` : nothing}
      ${v.seen && (v.meters.length || v.account) ? html`<span class="seen" data-usage-seen>${v.seen}</span>` : nothing}`;
  }

  _meter(m, compact) {
    return html`<span class="m ${m.tone}" data-usage-meter=${m.id} data-tip=${`${m.label}: ${m.amount}${m.reset ? `, ${m.reset}` : ''}`}>
      <span class="lbl">${m.label}</span>${m.fill != null ? html`<span class="bar" aria-hidden="true"><i style=${`width:${m.fill}%`}></i></span>` : nothing}<span class="amt">${m.amount}</span>${!compact && m.reset ? html`<span class="reset">${m.reset}</span>` : nothing}</span>`;
  }

  _header(snap, now) {
    const v = headerView(snap, now);
    if (!v) return nothing;
    if (v.exceeded) {
      return html`<span class="ex" data-usage-exceeded role="status">${v.plan ? html`<span class="plan">${v.plan}</span>` : nothing}<span>${v.exceeded.text}</span>${v.exceeded.reset ? html`<span>${v.exceeded.reset}</span>` : nothing}</span>`;
    }
    return html`${v.plan ? html`<span class="plan" data-usage-plan data-tip=${USAGE.usageTitle}>${v.plan}</span>` : nothing}${v.meter ? this._meter(v.meter, false) : nothing}`;
  }
}

if (!customElements.get('bx-agent-usage')) customElements.define('bx-agent-usage', BxAgentUsage);

/** testApi(): the page's snapshots, for the harness. */
export const usageTestApi = () => ({ snaps: () => Object.fromEntries(snaps), refused: () => refused, showEmail });

/** usageKeyOf(signins, harness): the source a new session of harness most likely runs on — its default saved sign-in, else the home login. */
export function usageKeyOf(sig, harness) {
  const h = sig && (sig.harnesses || []).find((x) => x.id === harness);
  const d = h && (h.signins || []).find((s) => s.default);
  return d ? `saved:${d.id}` : `home:${harness}`;
}
