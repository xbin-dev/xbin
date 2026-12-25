/**
 * <bx-inbox-popups> — what the person's inbox raises as rows arrive (D347;
 * docs/elements.md §The notification inbox), stacked under the top bar's
 * chip, in today's toast look:
 *
 *   normal     a short popup (6.5 s; the pointer or focus on it holds it),
 *              not when the person is already at its source (the host's
 *              atSource) or the place is on screen (inbox-seen.js)
 *   important  one that stays until the row is opened, read or dismissed
 *              anywhere (another tab, the phone: the `notifications` event,
 *              and a sweep after a reconnect), or closed here — at most
 *              three, then "N more in your inbox"
 *   quiet      nothing
 *
 * A tile's buttons (D423) are on it too; one with a reply open, or a press
 * under way, stays.
 *
 * Closing one (×) puts it away in this browser — every tab of it — and
 * leaves the row in the inbox, unread; a new send into the row raises it
 * again. Opening one does what opening its row in the panel does
 * (bx-inbox-open {row, target}, cancelable; untaken, its link). "N more"
 * fires bx-inbox-show: the host opens the panel. Tile toasts (xbin.notify)
 * are the shell's own and stay as they are.
 *
 *   <bx-inbox-popups ?full=${narrow} ?hidden=${panelOpen}></bx-inbox-popups>
 */
import { LitElement, html, nothing, unsafeCSS, repeat } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import '/vendor/bx-tile-icon.js'; // the source tile's icon before its name (D369)
import '/vendor/inbox-acts.js'; // a tile's buttons on its notification (D423)
import { inboxStore } from '/vendor/inbox-client.js';
import { targetOf, sourceTitle } from '/vendor/inbox-model.js';
import { popupsCssText } from '/vendor/inbox-css.js';

export class BxInboxPopups extends LitElement {
  static properties = {
    full: { type: Boolean, reflect: true },
    titleOf: { attribute: false },
    _rev: { state: true },
  };

  static styles = [unsafeCSS(popupsCssText)];

  constructor() {
    super();
    this.full = false;
    this.titleOf = null;
    this._rev = 0;
    this.store = inboxStore();
    this._busy = new Set(); // the popups whose buttons hold them (bx-acts-hold)
  }

  _hold(id, on) { this.store.holdPopup(id, on || this._busy.has(id)); }

  connectedCallback() {
    super.connectedCallback();
    this._off = this.store.subscribe(() => { this._rev++; });
    this.store.start();
  }

  disconnectedCallback() { super.disconnectedCallback(); this._off?.(); }

  _title(tile) { try { return (typeof this.titleOf === 'function' && this.titleOf(tile)) || ''; } catch { return ''; } }

  _open(e, r) {
    const t = targetOf(r);
    this.store.open(r);
    if (e.ctrlKey || e.metaKey || e.shiftKey) return;
    const ask = new CustomEvent('bx-inbox-open', { cancelable: true, bubbles: true, composed: true, detail: { row: r, target: t } });
    this.dispatchEvent(ask);
    if (ask.defaultPrevented || !t.href) e.preventDefault();
  }

  render() {
    void this._rev;
    const { items, more } = this.store.popups.shown();
    for (const id of this._busy) if (!items.some((p) => p.id === id)) this._busy.delete(id);
    if (!items.length) return nothing;
    return html`<div role="region" aria-label="New notifications" aria-live="polite" style="display: contents">
      ${repeat(items, (p) => p.key, (p) => {
        const r = p.row, t = targetOf(r);
        const src = sourceTitle(r.source, (x) => this._title(x));
        return html`<div class=${`pop ${r.level} unread`} data-pop=${r.id} data-sticky=${p.sticky ? 'true' : 'false'}
            @pointerenter=${() => this._hold(r.id, true)} @pointerleave=${() => this._hold(r.id, false)}
            @focusin=${() => this._hold(r.id, true)} @focusout=${() => this._hold(r.id, false)}
            @bx-acts-hold=${(e) => { this._busy[e.detail.on ? 'add' : 'delete'](r.id); this._hold(r.id, e.detail.on); }}>
          <a class="open" href=${t.href || '#'} @click=${(e) => this._open(e, r)} title="Open">
            <span class="g">${r.level === 'important' ? html`<bx-icon name="bolt" label="Important"></bx-icon>` : html`<span class="dot"></span>`}</span>
            <span class="txt">
              <span class="src">${r.sender === 'tile' && r.tile ? html`<bx-tile-icon tile=${r.tile} size="16"></bx-tile-icon>` : nothing}<b>${src}</b>${r.group && r.group.title ? html`<span>${r.group.title}</span>` : nothing}${r.level === 'important' ? html`<span class="lv">Important</span>` : nothing}</span>
              <span class="t">${r.title}</span>
              ${r.body ? html`<span class="b">${r.body}</span>` : nothing}
            </span>
          </a>
          <button class="x" data-close-pop=${r.id} title=${p.sticky ? 'Close: it stays in your inbox, unread' : 'Close'} aria-label=${`Close ${r.title}`}
            @click=${() => this.store.closePopup(r.id)}><bx-icon name="xmark"></bx-icon></button>
          ${r.actions?.length ? html`<bx-inbox-acts .row=${r} .onOpen=${(e, x) => this._open(e, x)}></bx-inbox-acts>` : nothing}
        </div>`;
      })}
      ${more ? html`<button class="more" data-more-pops @click=${() => this.dispatchEvent(new CustomEvent('bx-inbox-show', { bubbles: true, composed: true }))}>
        <bx-icon name="bell"></bx-icon>${more} more in your inbox</button>` : nothing}
    </div>`;
  }

  testApi() {
    const s = this;
    return {
      shown: () => s.store.popups.shown().items.map((p) => ({ id: p.id, title: p.row.title, level: p.row.level, sticky: p.sticky })),
      get more() { return s.store.popups.shown().more; },
      close: (id) => s.store.closePopup(id),
      open: (id) => s.renderRoot.querySelector(`[data-pop="${CSS.escape(id)}"] a.open`)?.click(),
    };
  }
}

if (!customElements.get('bx-inbox-popups')) customElements.define('bx-inbox-popups', BxInboxPopups);
