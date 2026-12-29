/**
 * <bx-agent-switch> — the Agent tab's sign-in line as a menu (D361): what
 * an open session signs in with, and the person's own switch to another of
 * their saved sign-ins for its coding agent, the CLI's own login in the
 * home it mounts, or the workspace's models. xbind decides what may be
 * chosen (GET /agent/signins?session=, docs/protocol/signins.md); the menu
 * draws it (agent-switch-words.js) and decides nothing.
 *
 *   <bx-agent-switch session=… harness=… provider="Claude Code" component=apps/x
 *     .sn=${row.signin} .waits=${row.restart} ?busy=${turnAtWork}></bx-agent-switch>
 *
 * A switch is the restart in place (frame-launcher.js restartAgent): this
 * element asks for it with `bx-agent-restart` {signin, quiet: true, what,
 * idle}. Only this session changes — not the default, not other sessions.
 * While a turn is at work it waits for the turn to end, which xbind sees to
 * (idle): what waits is drawn from what xbind says of the session (waits),
 * with the one working mark and Cancel (`bx-restart-cancel`), whoever asked
 * for it; with tiles beside it, bx-session-tiles.js says both. "Switch now"
 * stops the turn after a confirmation that names what is lost. A sign-in that waits for the tile's trust asks
 * that first (the existing card), then switches.
 */
import { LitElement, html, css, nothing } from 'lit';
import '/vendor/bx-menu.js';
import '/vendor/agent-signin.js';
import { signinChip } from '/vendor/agent-signins.js';
import { SWITCH, switchMenu, waitsWith } from '/vendor/agent-switch-words.js';

const SHEET = typeof matchMedia === 'function' ? matchMedia('(max-width: 820px)') : { matches: false };

export class BxAgentSwitch extends LitElement {
  static properties = {
    session: { type: String },
    harness: { type: String },
    provider: { type: String },
    component: { type: String },
    sn: { attribute: false }, // the session row's signin (SessionSignin)
    busy: { type: Boolean },
    _menu: { state: true },
    waits: { attribute: false }, // the restart that waits for the turn's end ({tiles?, signin?}, null: none)
    _trust: { state: true },   // {use, label}: the trust card asks first
    _err: { state: true },
  };

  static styles = css`
    :host { display: contents; }
    button.chip { display: inline-flex; align-items: center; gap: 2px; background: none; border: 0; padding: 0; min-height: 0; cursor: pointer;
      color: inherit; font: inherit; letter-spacing: inherit; }
    button.chip:hover, button.chip:focus-visible { color: var(--bx-text, #E9EAF0); text-decoration: underline; }
    button.chip.warn { color: var(--bx-warn, #F2994A); }
    button.chip bx-icon { width: 12px; height: 12px; }
    .pending { display: inline-flex; flex-wrap: wrap; align-items: center; gap: 2px 6px; }
    button.link { white-space: nowrap; background: none; border: 0; padding: 0; min-height: 0; color: var(--bx-accent, #8C9BFF); font: inherit; letter-spacing: inherit;
      text-decoration: underline; cursor: pointer; }
    .err { color: var(--bx-danger, #FF7A7A); }
    .card { flex-basis: 100%; }
  `;

  constructor() {
    super();
    this.busy = false;
    this._menu = null;
    this.waits = null;
    this._trust = null;
    this._err = '';
  }

  // {use, label}: the switch waits for the turn to end
  get _pending() { const w = this.waits; return w?.signin && !w.tiles ? { use: w.signin.use, label: waitsWith(w.signin) } : null; }

  updated(changed) {
    if (changed.has('session')) { this._trust = null; this._menu = null; }
  }

  async _open(e) {
    const anchor = e.currentTarget.getBoundingClientRect();
    this._err = '';
    let sw = null;
    try {
      const r = await fetch(`/api/xbin/agent/signins?session=${encodeURIComponent(this.session)}`);
      const j = await r.json().catch(() => ({}));
      if (!r.ok) throw new Error(j.error || `the sign-ins could not be read (${r.status})`);
      sw = j.switch || null;
    } catch (err) {
      this._err = String(err.message || err);
      return;
    }
    this._menu = { items: this._items(sw), anchor, sheet: SHEET.matches };
  }

  _items(sw) {
    const m = switchMenu(sw, { provider: this.provider || 'The agent' });
    const items = [];
    if (m && m.fixed) items.push({ kind: 'header', label: m.fixed }, { kind: 'sep' }); // a sub-agent, a job's run: not switched here
    else if (m) {
      items.push({ kind: 'header', label: SWITCH.title });
      for (const r of m.rows) {
        items.push({ label: r.label, hint: r.note || r.plan || r.kind, badge: r.meter ? r.meter.amount : '', checked: r.checked, disabled: r.disabled,
          keywords: [r.kind, r.plan, r.why].filter(Boolean).join(' '),
          action: r.checked || r.disabled ? undefined : () => this._choose(r) });
      }
      if (m.note) items.push({ kind: 'header', label: m.note });
      if (m.busy) items.push({ kind: 'header', label: SWITCH.busy });
      items.push({ kind: 'sep' });
    }
    items.push({ label: SWITCH.add, icon: 'plus', action: () => this._list(true) });
    items.push({ label: SWITCH.list, icon: 'key', action: () => this._list(false) });
    return items;
  }

  _choose(r) {
    if (r.trust) { this._trust = { use: r.use, label: r.label, tile: r.trust.tile }; return; } // the card asks first; its answer switches
    this._go(r.use, r.label, true);
  }

  _go(use, label, idle) {
    this._trust = null;
    this.dispatchEvent(new CustomEvent('bx-agent-restart', { bubbles: true, composed: true,
      detail: { quiet: true, what: `on ${label}`, signin: use, idle } }));
  }
  _cancel() { this.dispatchEvent(new CustomEvent('bx-restart-cancel', { bubbles: true, composed: true })); }

  async _now() {
    const p = this._pending;
    if (!p) return;
    let host = this; // the frame's own dialog, as every restart asks (frame-launcher.js restartAgent)
    do { host = host.getRootNode?.()?.host; } while (host && typeof host._confirm !== 'function');
    const ask = host ? host._confirm.bind(host) : async (t, b) => window.confirm(`${t}\n\n${b}`);
    if (await ask(SWITCH.confirmTitle(p.label), SWITCH.confirmBody, SWITCH.confirmOk) && this._pending) this._go(p.use, p.label, false);
  }

  _list(adding) {
    const el = this.renderRoot.querySelector('bx-agent-signin.list');
    if (el) el.openList(adding ? this.harness : '');
  }

  render() {
    const chip = signinChip(this.sn, this.provider) || { text: this.sn?.source === 'connector' ? SWITCH.connector : 'sign-in', tip: '', tone: '' };
    return html`<button class="chip ${chip.tone}" aria-haspopup="menu" data-switch data-tip=${chip.tip || 'Switch what this session signs in with'}
        @click=${(e) => this._open(e)}>${chip.text}<bx-icon name="chevron-down"></bx-icon></button>
      ${this._pending ? html`<span class="pending" data-switch-pending><span class="bx-working"></span><span>${SWITCH.pending(this._pending.label)}</span>
        <button class="link" @click=${() => this._cancel()}>${SWITCH.cancel}</button>
        <button class="link" @click=${() => this._now()}>${SWITCH.now}</button></span>` : nothing}
      ${this._err ? html`<span class="err">${this._err}</span>` : nothing}
      <bx-agent-signin class="list" view="list" harness=${this.harness || ''} component=${this.component || ''}></bx-agent-signin>
      ${this._trust ? html`<div class="card"><bx-agent-signin view="trust" harness=${this.harness || ''} provider=${this.provider || ''} component=${this._trust.tile || this.component || ''}
        @bx-signin-trusted=${() => this._choose({ use: this._trust.use, label: this._trust.label })}
        @bx-signin-declined=${() => { this._trust = null; }}></bx-agent-signin></div>` : nothing}
      ${this._menu ? html`<bx-menu open .items=${this._menu.items} .anchor=${this._menu.anchor} ?sheet=${this._menu.sheet}
        @bx-menu-close=${() => { this._menu = null; }}></bx-menu>` : nothing}`;
  }

  // the harness's handle (hack/ui-harness): what the menu offers, and a person's choice
  testApi() {
    const s = this;
    return {
      get open() { return !!s._menu; },
      get items() { return (s._menu?.items || []).map((i) => ({ kind: i.kind || 'item', label: i.label || '', hint: i.hint || '', badge: i.badge || '', checked: !!i.checked, disabled: !!i.disabled })); },
      get pending() { return s._pending ? s._pending.label : ''; },
      get trust() { return s._trust ? s._trust.label : ''; },
      get err() { return s._err; },
      openMenu: () => s.renderRoot.querySelector('button.chip')?.click(),
      choose(label) { const it = (s._menu?.items || []).find((i) => i.label === label); s._menu = null; if (it && it.action && !it.disabled) it.action(); return !!it?.action; },
      cancel: () => s._cancel(),
    };
  }
}

customElements.define('bx-agent-switch', BxAgentSwitch);
