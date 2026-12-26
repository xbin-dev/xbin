/**
 * xb/render-calls.js — what the app shows when a tile's code asks (D421,
 * tree.md §5): the toast's bar and the choice's sheet of actions, drawn over
 * an <xb-view> by the reference (the preview host's; the app's are
 * TileToast and the system's own action sheet). The rest of a tile's calls
 * end in screens of the system's, which a browser has none of: the preview
 * says in words what the app would show.
 *
 *   const c = document.createElement('xb-calls');
 *   c.view = view;                  the <xb-view> it lies over
 *   c.theme, c.text                 as the view's
 *   await c.toast(args)             → 'action' | 'gone' | 'replaced'
 *   await c.choose(args)            → an option's id, or null
 *   c.keep(id, label), c.drop(id)   an undo the tile offers, taken back
 *   c.onundo(id)                    one asked for: the toast's button, ⌘Z
 */
import { LitElement, css, nothing } from '/vendor/lit-all.min.js';
import { html, icon, str, cls } from '/vendor/xb/render-base.js';
import { TOKENS } from '/vendor/xb/render-theme.js';
import { OVERLAY_CSS } from '/vendor/xb/render-controls.js';
import { UNDO_MAX } from '/vendor/xb/calls.js';

// What a toast's tone draws when the tile named no icon: a colour alone says nothing.
const TONE_ICON = { ok: 'check-circle', warn: 'warning', danger: 'error' };
// How long a toast stays: 4 s, 8 with a button (XbinCore NativeToast.seconds).
export const toastSeconds = (t) => t.seconds ?? (t.action ? 8 : 4);

export class XbCalls extends LitElement {
  static properties = { theme: { reflect: true }, text: { reflect: true }, _toast: { state: true }, _choice: { state: true }, _foot: { state: true } };

  static styles = [TOKENS, OVERLAY_CSS, css`
    :host { position: absolute; inset: 0; z-index: 8; pointer-events: none; overflow: hidden; color: var(--xb-text); }
    * { box-sizing: border-box; }
    button { font: inherit; letter-spacing: inherit; color: inherit; background: none; border: 0; padding: 0; margin: 0; cursor: pointer; }
    button:focus-visible { outline: 2px solid color-mix(in srgb, var(--xb-accent) 70%, transparent); outline-offset: 1px; }
    .ic { width: var(--xb-icon); height: var(--xb-icon); flex: none; display: block; }
    .ov { pointer-events: auto; }
    .toast { position: absolute; left: 12px; right: 12px; margin: 0 auto; max-width: 480px; pointer-events: auto; display: flex; flex-wrap: wrap; align-items: center;
      gap: 4px 10px; min-height: 44px; padding: 6px 6px 6px 12px; background: var(--xb-surface); border: 1px solid var(--xb-border);
      border-radius: var(--xb-radius); box-shadow: var(--xb-shadow); animation: xb-rise 0.22s cubic-bezier(0.2, 0.9, 0.3, 1); }
    .toast-t { flex: 1 1 60%; min-width: 0; padding: 4px 6px 4px 0; font: var(--xb-font-subheadline); overflow-wrap: anywhere; }
    .toast .ic { color: var(--tt, var(--xb-muted)); }
    .toast-b { min-height: 32px; padding: 0 10px; margin-left: auto; font: var(--xb-font-subheadline); font-weight: 600; color: var(--xb-accent-text); }
    .as { max-width: 480px; margin: 0 auto; }
    .as-btn + .as-btn { border-top: 0.5px solid var(--xb-separator); }
    .as-btn:disabled { opacity: 0.4; cursor: default; }
    @keyframes xb-rise { from { transform: translateY(24px); opacity: 0; } }
    @keyframes xb-fade { from { opacity: 0; } }
    @media (prefers-reduced-motion: reduce) { .toast, .as, .ov-scrim { animation: none; } }
  `];

  constructor() {
    super();
    this.view = null;
    this.theme = '';
    this.text = '';
    this.onundo = () => {};
    this.undos = []; // [{id, label}], the newest last
    this._toast = null; // {args, done}
    this._choice = null;
    this._foot = 12;
    this._timer = 0;
  }

  connectedCallback() {
    super.connectedCallback();
    // ⌘Z: the newest undo — in a field, its own first
    this._key = (e) => {
      if (!(e.metaKey || e.ctrlKey) || e.shiftKey || e.key.toLowerCase() !== 'z' || !this.undos.length) return;
      if (e.composedPath().some((x) => x instanceof HTMLInputElement || x instanceof HTMLTextAreaElement)) return;
      e.preventDefault();
      this.ask(this.undos.at(-1).id);
    };
    addEventListener('keydown', this._key);
  }
  disconnectedCallback() { removeEventListener('keydown', this._key); clearTimeout(this._timer); super.disconnectedCallback(); }

  // ── undo ────────────────────────────────────────────────────────────────
  keep(id, label) {
    this.drop(id);
    this.undos.push({ id, label });
    if (this.undos.length > UNDO_MAX) this.undos.shift();
  }
  drop(id) { this.undos = this.undos.filter((u) => u.id !== id); }
  ask(id) {
    if (!this.undos.some((u) => u.id === id)) return;
    this.drop(id);
    this.onundo(id);
    if (this._toast?.args.undo === id) this._end('action');
  }

  // ── the toast ───────────────────────────────────────────────────────────
  toast(args) {
    this._end('replaced');
    if (args.undo) this.keep(args.undo, args.text);
    this._foot = this._free();
    return new Promise((done) => { this._toast = { args, done }; this._count(); });
  }
  _count(on = true) {
    clearTimeout(this._timer);
    if (on && this._toast) this._timer = setTimeout(() => this._end('gone'), toastSeconds(this._toast.args) * 1000);
  }
  _end(how) {
    const t = this._toast;
    clearTimeout(this._timer);
    this._toast = null;
    t?.done(how);
  }
  _press() {
    const { undo } = this._toast.args;
    if (undo) this.ask(undo); else this._end('action');
  }
  // above what the screen in front keeps at its foot: a tab bar, a bottom bar, a composer
  _free() {
    const root = this.view?.renderRoot;
    if (!root) return 12;
    const box = this.view.getBoundingClientRect();
    let top = box.bottom;
    for (const el of root.querySelectorAll('.tabbar, .bottombar, .docks, .docked, xb-composer')) {
      const r = el.getBoundingClientRect();
      const shown = r.height > 0 && r.bottom >= box.bottom - 40 && el.checkVisibility?.({ visibilityProperty: true }) !== false;
      if (shown) top = Math.min(top, r.top);
    }
    return Math.round(box.bottom - top) + 12;
  }

  // ── the choice ──────────────────────────────────────────────────────────
  choose(args) {
    if (this._choice) return Promise.resolve(null); // one at a time
    return new Promise((done) => { this._choice = { args, done }; });
  }
  _pick(id) { const c = this._choice; this._choice = null; c?.done(id); }

  render() {
    const t = this._toast?.args, c = this._choice?.args;
    const glyph = t && (t.icon || TONE_ICON[t.tone]);
    return html`${t ? html`<div class="toast" role="status" style=${`bottom:${this._foot}px;${t.tone ? `--tt:var(--xb-${t.tone === 'accent' ? 'accent-text' : t.tone})` : ''}`}
        @pointerenter=${() => this._count(false)} @pointerleave=${() => this._count()} @focusin=${() => this._count(false)} @focusout=${() => this._count()}>
        ${glyph ? icon(glyph) : nothing}<span class="toast-t">${t.text}</span>
        ${t.action ? html`<button class="toast-b" @click=${() => this._press()}>${t.action}</button>` : nothing}</div>` : nothing}${
      c ? html`<div class="ov"><div class="ov-scrim" @click=${() => this._pick(null)}></div>
        <div class="as" role="dialog" aria-label=${str(c.title) || 'Choose'}>
          <div class="as-group">
            ${c.title || c.message ? html`<div class="as-head">${c.title ? html`<div class="as-t">${c.title}</div>` : nothing}${c.message ? html`<div class="as-m" style="white-space:pre-line">${c.message}</div>` : nothing}</div>` : nothing}
            ${c.options.map((o) => html`<button class=${cls('as-btn', o.role === 'destructive' && 'danger')} ?disabled=${!!o.disabled} @click=${() => this._pick(o.id)}>${o.label}</button>`)}
          </div>
          <button class="as-btn as-cancel" @click=${() => this._pick(null)}>${c.cancel}</button>
        </div></div>` : nothing}`;
  }
}
if (!customElements.get('xb-calls')) customElements.define('xb-calls', XbCalls);

const when = (v) => (typeof v === 'number' ? new Date(v).toISOString() : v);
/** callWords(what, args) → what the app would show, for a preview that can't. */
export function callWords(what, a) {
  switch (what) {
    case 'haptic': return `haptic: ${a.kind}`;
    case 'preview': return `preview: ${a.files.map((f) => f.name || f.src).join(', ')} in the viewer`;
    case 'contact': return `contact: the person's contacts, for ${a.multiple ? 'some' : 'one'} (${a.kind})`;
    case 'scan': return 'scan: the camera, for a code';
    case 'addEvent': return `addEvent: ${a.title}, ${when(a.start)} to ${when(a.end)}, in the system's calendar sheet`;
    default: return what;
  }
}
