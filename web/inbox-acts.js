/**
 * <bx-inbox-acts .row=${row}> — the buttons of a tile's notification
 * (D423; docs/protocol/notifications.md §Buttons), under its row in the
 * panel and on its popup. A press is xbind's to carry out (the store's
 * act: POST /notifications/<id>/act): the page never has what a button
 * calls. While one runs — pressed here, on the phone, in another tab — the
 * pressed button wears the working mark and none can be pressed; done, the
 * row leaves the inbox; a failure is said in xbind's words, and the buttons
 * are there again. A button that takes words opens a field in place: Enter
 * sends, Shift+Enter is a line, Esc closes it; what was typed stays until
 * it is sent. One that opens a place is a link, handed to `onOpen` (event,
 * the row with that link) as the row's own is to the host.
 *
 *   row      the row (inbox-model.js cleanRow)
 *   onOpen   (event, row) → the host goes there, or lets the link be followed
 *   quietTab the buttons leave the Tab order (a list's rows but the current one)
 *
 * Fires bx-acts-hold {on} while a field is open or a press runs: a popup
 * stays up for it.
 */
import { LitElement, html, nothing, unsafeCSS } from '/vendor/lit-all.min.js';
import { hasIcon } from '/vendor/bx-icons.js';
import { inboxStore } from '/vendor/inbox-client.js';
import { actOf, targetOf } from '/vendor/inbox-model.js';
import { actsCssText } from '/vendor/inbox-css.js';

const TEXT_MAX = 4000; // xbind's bound of a person's words

export class BxInboxActs extends LitElement {
  static properties = {
    row: { attribute: false },
    onOpen: { attribute: false },
    quietTab: { type: Boolean },
    _reply: { state: true }, // the id of the button whose field is open
    _rev: { state: true },
  };

  static styles = [unsafeCSS(actsCssText)];

  constructor() {
    super();
    this.row = null;
    this.onOpen = null;
    this.quietTab = false;
    this._reply = '';
    this._text = '';
    this._held = false;
    this.store = inboxStore();
  }

  connectedCallback() { super.connectedCallback(); this._off = this.store.subscribe(() => { this._rev = {}; }); }
  disconnectedCallback() { super.disconnectedCallback(); this._off?.(); this._hold(false); }

  _hold(on) {
    if (on === this._held) return;
    this._held = on;
    this.dispatchEvent(new CustomEvent('bx-acts-hold', { bubbles: true, composed: true, detail: { on } }));
  }

  updated(ch) {
    if (ch.has('_reply') && this._reply) this.renderRoot.querySelector('textarea')?.focus();
    this._hold(!!this._reply || !!this.row && !!actOf(this.row, this.store.actsNow(this.row)).busy);
  }

  async _press(a, text) {
    const r = await this.store.act(this.row, a.id, text);
    if (r.ok) { this._reply = ''; this._text = ''; }
  }

  _send(e, a) {
    e.preventDefault();
    const text = this._text.trim();
    if (text) this._press(a, text);
  }

  _close(focus) {
    const id = this._reply;
    this._reply = '';
    if (focus) this.updateComplete.then(() => this.renderRoot.querySelector(`[data-act="${CSS.escape(id)}"]`)?.focus());
  }

  // the field's keys are its own: the list's arrows, Delete and Esc stay out
  _key(e, a) {
    e.stopPropagation();
    if (e.key === 'Escape') { e.preventDefault(); this._close(true); }
    else if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) this._send(e, a);
  }

  _button(a, busy) {
    const cls = `${a.destructive ? 'danger' : ''} ${busy === a.id ? 'bx-working' : ''}`;
    const icon = a.icon && hasIcon(a.icon) ? html`<bx-icon name=${a.icon}></bx-icon>` : nothing;
    const tab = this.quietTab ? '-1' : '0';
    if (a.open) {
      const r = { ...this.row, link: a.open };
      return html`<a class=${cls} data-act=${a.id} tabindex=${tab} href=${targetOf(r).href || '#'} @click=${(e) => { e.stopPropagation(); this.onOpen?.(e, r); }}>${icon}${a.label}</a>`;
    }
    return html`<button class=${cls} data-act=${a.id} tabindex=${tab} ?disabled=${!!busy} aria-busy=${busy === a.id ? 'true' : 'false'}
      @click=${(e) => { e.stopPropagation(); if (a.input) this._reply = a.id; else this._press(a, ''); }}>${icon}${a.label}</button>`;
  }

  _field(a, busy) {
    return html`<form class=${busy ? 'bx-working' : ''} @submit=${(e) => this._send(e, a)} @keydown=${(e) => this._key(e, a)} @click=${(e) => e.stopPropagation()}>
      <textarea rows="1" maxlength=${TEXT_MAX} aria-label=${a.label} placeholder=${a.input.placeholder || a.label} ?disabled=${!!busy} .value=${this._text}
        @input=${(e) => { this._text = e.target.value; this._rev = {}; }}></textarea>
      <button data-send ?disabled=${!!busy || !this._text.trim()}>${a.input.button || 'Send'}</button>
      <button type="button" class="icon" data-cancel aria-label="Close" title="Close" ?disabled=${!!busy} @click=${() => this._close(true)}><bx-icon name="xmark"></bx-icon></button>
    </form>`;
  }

  render() {
    const r = this.row;
    if (!r?.actions?.length) return nothing;
    const { busy, why } = actOf(r, this.store.actsNow(r));
    const reply = r.actions.find((a) => a.id === this._reply && a.input);
    return html`${reply ? this._field(reply, busy) : html`<div class="btns" role="group" aria-label="Actions">${r.actions.map((a) => this._button(a, busy))}</div>`}
      ${why ? html`<span class="why" role="status" data-act-why>${why}</span>` : nothing}`;
  }
}

if (!customElements.get('bx-inbox-acts')) customElements.define('bx-inbox-acts', BxInboxActs);
