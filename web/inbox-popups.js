/**
 * <bx-inbox-popups> — the notifications that stand in front of the person
 * (D347, D438; docs/elements.md §The notification inbox): one small stack
 * under the top bar's chip, a pop-up for every notification that isn't quiet.
 *
 * It stays until it is done (its sender says so, it expires, one of its
 * buttons did it) or the person presses its ×, which puts it away on the web:
 * in every tab and browser of theirs, over reloads; what the phone shows is
 * the phone's. Opening one (the press on it, as on its row in the list:
 * bx-inbox-open {row, target}, cancelable; untaken, its link) leaves it. While
 * the place it leads to is on screen it is held back, and stands again when
 * the person leaves with the thing undone (inbox-seen.js).
 *
 * What just came is drawn whole for a few seconds: its title, who sent it,
 * two lines, its picture. Then it is one line, the title and as much of the
 * rest as fits, with its buttons (D423) if it has any. Three at most, important first (inbox-model.js Popups), then "N
 * more", which fires bx-inbox-show: the host opens the list.
 *
 * It keeps out of the way: one window's title bar below the top bar, so a
 * window's own buttons stay free; beside the workspace agent's dock, never
 * over it, and not at all while that covers a phone and asks for a decision;
 * beside a window the host opened over the tab right where they stand (a tile
 * pinned in the top bar), while there is room;
 * under menus, dialogs and the settings window. Where it still covers what
 * the person works on, they drag it along the edge, and it stays there in this
 * browser. When a line comes or goes the
 * stack takes no press for a moment, so one meant for what was there before
 * lands on nothing.
 *
 *   <bx-inbox-popups anchored ?full=${narrow} ?hidden=${panelOpen}></bx-inbox-popups>
 *   windows    the host's: () → the boxes ({left, top, right, bottom}, in the window) of what it shows over the tab
 *   anchored   under the element that holds it, wherever a banner has moved it (it is positioned); else under the window's top bar
 */
import { LitElement, html, nothing, unsafeCSS, repeat, keyed } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import { dragPointer } from '/vendor/bx-kit.js';
import '/vendor/inbox-acts.js'; // a tile's buttons on its notification (D423)
import { inboxStore } from '/vendor/inbox-client.js';
import { targetOf, aboutTitle, whoOf, ago, when } from '/vendor/inbox-model.js';
import { onLook } from '/vendor/inbox-seen.js';
import { tileMark, pictureMark, marksCssText } from '/vendor/inbox-marks.js';
import { popupsCssText } from '/vendor/inbox-css.js';

const EDGE = 12; // px from the edge, or from what they stand beside (inbox-css.js)
const DOWN = 'xbin-inbox-down'; // how far down its edge the person dragged the stack, px

export class BxInboxPopups extends LitElement {
  static properties = {
    full: { type: Boolean, reflect: true },
    anchored: { type: Boolean, reflect: true },
    titleOf: { attribute: false },
    windows: { attribute: false },
    _rev: { state: true },
    _aside: { state: true }, // the dock covers the page and asks for a decision
  };

  static styles = [unsafeCSS(popupsCssText), unsafeCSS(marksCssText)];

  constructor() {
    super();
    this.full = false;
    this.anchored = false;
    this.titleOf = null;
    this.windows = null;
    this._rev = 0;
    this._aside = false;
    this.store = inboxStore();
    this._over = false;   // the pointer or the keyboard is on them
    this._drawn = '';     // the lines as they were drawn last, and how often they changed
    this._moves = 0;
    this._down = 0;
    try { this._down = Number(localStorage.getItem(DOWN)) || 0; } catch { /* storage off: where it starts */ }
    this._onDock = () => this._beside();
    this._onSize = () => this._place();
  }

  connectedCallback() {
    super.connectedCallback();
    this._off = this.store.subscribe(() => { this._rev++; });
    this._offLook = onLook(this._onDock);
    this._tick = setInterval(() => { this._rev++; }, 30_000); // the ages move
    addEventListener('bx-agent-dock', this._onDock);
    addEventListener('resize', this._onSize);
    this.store.start();
  }

  disconnectedCallback() {
    super.disconnectedCallback();
    this._off?.(); this._offLook?.();
    clearInterval(this._tick);
    removeEventListener('bx-agent-dock', this._onDock);
    removeEventListener('resize', this._onSize);
    this._hold(false);
  }

  // the shell's zoom (a person's font size): the screen's px over its own
  get _zoom() { return (this.offsetWidth && this.getBoundingClientRect().width / this.offsetWidth) || 1; }

  // beside the workspace agent's dock: what it asks for is decided there, with nothing over it; and beside a window that
  // was opened right where they stand
  _beside() {
    const dock = this.getRootNode().querySelector?.('bx-agent-dock[open]'), whole = !!dock && (dock.full || dock.hasAttribute('data-narrow'));
    const home = dock && !whole ? dock.offsetWidth : 0, z = this._zoom, box = this.getBoundingClientRect(), w = box.width;
    let at = home;
    const boxes = this.full || !this._now?.items.length ? [] : this.windows?.() || [];
    for (let i = 0; i <= boxes.length; i++) {
      const right = innerWidth - (EDGE + at) * z, over = boxes.find((b) => b.left < right && b.right > right - w && b.top < box.bottom && b.bottom > box.top);
      if (!over) break;
      at = (innerWidth - over.left) / z;
      if (innerWidth - (EDGE + at) * z - w < 8) { at = home; break; } // no room there
    }
    this.style.setProperty('--beside', `${Math.round(at)}px`);
    this._aside = whole && !!dock.deciding;
  }

  // as far down as it was dragged, and still all in the window (the shell's zoom: its px, not the screen's)
  _place(down = this._down) {
    const zoom = this._zoom, was = parseFloat(this.style.getPropertyValue('--down')) || 0;
    const top = this.getBoundingClientRect().top / zoom - was, at = Math.max(0, Math.min(down, innerHeight / zoom - top - this.offsetHeight - 8));
    this.style.setProperty('--down', `${Math.round(at)}px`);
    return Math.round(at);
  }

  _grab(e) {
    if (e.button !== 0 || e.composedPath().some((n) => n.matches?.('button, bx-inbox-acts'))) return;
    const y = e.clientY, zoom = this._zoom, from = this._place();
    const off = () => { removeEventListener('pointermove', move); removeEventListener('pointerup', off); removeEventListener('pointercancel', off); };
    const move = (m) => {
      if (Math.abs(m.clientY - y) < 5) return; // a press that opens one
      off();
      let at = from;
      dragPointer({ ev: m, onMove: (n) => { at = this._place(from + (n.clientY - y) / zoom); }, onCancel: () => this._place(from),
        onUp: () => { this._down = at; try { localStorage.setItem(DOWN, String(at)); } catch { /* this page only */ } } });
    };
    addEventListener('pointermove', move); addEventListener('pointerup', off); addEventListener('pointercancel', off);
  }

  // the pointer or the keyboard is on them. Looked at again while it is: a line that went from under the pointer
  // takes the word of its leaving with it
  _hold(on = this._over) {
    if (on !== this._over) {
      this._over = on;
      clearInterval(this._watch);
      if (on) this._watch = setInterval(() => { if (!this.renderRoot.querySelector('.stack:is(:hover, :focus-within)')) this._hold(false); }, 1000);
    }
    this.store.holdPopups(on || this.store.popups.busy.size > 0);
  }

  _busy(e, id) { this.store.popups.busy[e.detail.on ? 'add' : 'delete'](id); this._hold(); this._rev++; }

  _title(tile) { try { return (typeof this.titleOf === 'function' && this.titleOf(tile)) || ''; } catch { return ''; } }

  _open(e, r) {
    const t = targetOf(r);
    this.store.open(r);
    if (e.ctrlKey || e.metaKey || e.shiftKey) return;
    const ask = new CustomEvent('bx-inbox-open', { cancelable: true, bubbles: true, composed: true, detail: { row: r, target: t } });
    this.dispatchEvent(ask);
    if (ask.defaultPrevented || !t.href) e.preventDefault();
  }

  _putAway(e, r) {
    const all = [...this.renderRoot.querySelectorAll('.pop .x')], i = all.indexOf(e.currentTarget);
    this.store.putAway(r);
    if (e.detail === 0) this.updateComplete.then(() => { const left = this.renderRoot.querySelectorAll('.pop .x'); (left[Math.min(i, left.length - 1)] || this.renderRoot.querySelector('.more'))?.focus(); }); // by the keyboard: it goes on to the next
  }

  willUpdate() {
    this._now = this._aside ? { items: [], more: 0 } : this.store.standing();
    const drawn = JSON.stringify([this._now.items.map((p) => [p.id, p.whole]), !!this._now.more]);
    if (drawn !== this._drawn) { this._drawn = drawn; this._moves++; }
  }

  firstUpdated() { this._beside(); }
  updated() { if (this._now.items.length) { this._place(); this._beside(); } this._hold(this._over && this._now.items.length > 0); }

  _pop({ row: r, whole }) {
    const t = targetOf(r), src = aboutTitle(r, (x) => this._title(x)), who = whoOf(r), group = r.group?.title || '';
    const cls = `pop ${whole ? 'whole' : ''} ${r.picture ? 'pictured' : ''} ${r.level} ${r.opened ? 'opened' : ''} ${r.needs ? 'bx-needs-you' : ''}`;
    return html`<div class=${cls} data-pop=${r.id} @bx-acts-hold=${(e) => this._busy(e, r.id)}>
      <a class="open" href=${t.href || '#'} draggable="false" title=${[[src, group].filter(Boolean).join(', '), r.title, r.body].filter(Boolean).join('\n')} @click=${(e) => this._open(e, r)}>
        <span class="m">${whole && r.picture ? nothing : tileMark(r)}${pictureMark(r)}</span>
        <span class="t"><span class="tt">${r.level === 'important' ? html`<bx-icon name="bolt" size="14" label="Important"></bx-icon>` : nothing}${who ? html`<span class="by">${who}</span>` : nothing}${r.title}</span>${!whole && r.body ? html`<span class="rest">${r.body}</span>` : nothing}</span>
        <time title=${when(r.updated)}>${ago(r.updated)}</time>
        ${whole ? html`<span class="src">${r.picture ? tileMark(r) : nothing}<b>${src}</b>${group && group !== src ? html`<span>${group}</span>` : nothing}</span>
          ${r.body ? html`<span class="b">${r.body}</span>` : nothing}` : nothing}
      </a>
      <button class="x" data-put-away=${r.id} title="Dismiss" aria-label=${`Dismiss ${r.title}`} @click=${(e) => this._putAway(e, r)}><bx-icon name="xmark"></bx-icon></button>
      ${r.actions.length ? html`<bx-inbox-acts .row=${r} .onOpen=${(e, x) => this._open(e, x)}></bx-inbox-acts>` : nothing}
    </div>`;
  }

  render() {
    void this._rev;
    const { items, more } = this._now;
    return html`<div class="sr" aria-live="polite">${items.filter((p) => p.whole).map((p) => html`<p>${p.row.title}</p>`)}</div>
      ${items.length ? html`<div class="stack" role="region" aria-label="Notifications" @pointerdown=${(e) => this._grab(e)} @pointerenter=${() => this._hold(true)} @pointerleave=${() => this._hold(false)}
          @focusin=${() => this._hold(true)} @focusout=${() => this._hold(false)}>
        ${repeat(items, (p) => p.id, (p) => this._pop(p))}
        ${more ? html`<button class="more" data-more-pops @click=${() => this.dispatchEvent(new CustomEvent('bx-inbox-show', { bubbles: true, composed: true }))}>${more} more</button>` : nothing}
        ${keyed(this._moves, html`<i class="still"></i>`)}
      </div>` : nothing}`;
  }

  testApi() {
    const s = this;
    return {
      shown: () => (s.hidden || s._aside ? [] : s.store.standing().items.map((p) => ({ id: p.id, title: p.row.title, level: p.row.level, needs: p.row.needs, whole: p.whole }))),
      get more() { return s._aside ? 0 : s.store.standing().more; },
      get held() { return [...s.store.popups.held]; },
      putAway: (id) => s.renderRoot.querySelector(`[data-put-away="${CSS.escape(id)}"]`)?.click(),
      open: (id) => s.renderRoot.querySelector(`[data-pop="${CSS.escape(id)}"] a.open`)?.click(),
    };
  }
}

if (!customElements.get('bx-inbox-popups')) customElements.define('bx-inbox-popups', BxInboxPopups);
