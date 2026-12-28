/**
 * mobile-page.js — /xbin/mobile (web/mobile.html, D348): the xbin app's
 * mobile screens of the signed-in person, and the editor of one, for any
 * shell — an old one included, which has no mobile screens of its own. The
 * fragment names the screen shown and follows it: /xbin/mobile#k3x9q2a.
 *
 * <bx-mobile-page>: a top bar, the list of the person's mobile screens and
 * their organisations' (each with its emoji), New screen and From a web
 * screen, and <bx-mobile-screen> for the one shown, on MobileStore
 * (mobile-store.js): the layout pref read-modify-write, org screens' drafts
 * and publish.
 */
import { LitElement, html, nothing, unsafeCSS } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import '/vendor/bx-mobile-screen.js';
import { MobileStore } from '/vendor/mobile-store.js';
import { feedTileIcons } from '/vendor/bx-tile-icon.js'; // the cards' and the picker's tile icons, from the store's one read (D369)
import { screenIcon, iconText } from '/vendor/mobile-screens.js';
import { pageCssText } from '/vendor/mobile-screen-css.js';
import { emojiCss } from '/vendor/bx-emoji.js';

const fragment = () => { try { return decodeURIComponent(location.hash.replace(/^#/, '')); } catch { return ''; } };

class BxMobilePage extends LitElement {
  static properties = { _id: { state: true }, _rev: { state: true } };
  static styles = [unsafeCSS(pageCssText), emojiCss];

  constructor() {
    super();
    this.store = new MobileStore();
    this._id = fragment(); this._rev = 0;
    let fed = null;
    this.store.subscribe(() => { this._rev++; if (this.store.components !== fed) feedTileIcons((fed = this.store.components)); });
    this.store.busyWhen(() => !!document.querySelector('[data-drag-shield]'));
    this.store.onOpen = (id) => this._open(id);
    // (after the page drew the tiles as read again: a switched-off tile's card has no frame to reload)
    this.store.onTileReload = (path) => this.updateComplete.then(() => this.renderRoot.querySelector('bx-mobile-screen')?.reload(path));
    addEventListener('hashchange', () => { this._id = fragment(); });
  }
  connectedCallback() { super.connectedCallback(); this.store.load(); }

  _open(id, focusName = false) {
    this._id = id;
    history.replaceState(null, '', `#${encodeURIComponent(id)}`);
    if (focusName) this.updateComplete.then(() => this.renderRoot.querySelector('bx-mobile-screen')?.updateComplete).then(() => {
      const n = this.renderRoot.querySelector('bx-mobile-screen')?.renderRoot.querySelector('.name');
      n?.focus(); n?.select();
    });
  }
  _new() { this._open(this.store.create({ name: `Mobile screen ${this.store.screens.length + 1}` }), true); }
  _copy(e) { const id = e.target.value; e.target.value = ''; if (id) this._open(this.store.copyWeb(id), true); }

  _row(s, org = '') {
    const icon = screenIcon(s);
    return html`<button class="it ${s.id === this._shown ? 'on' : ''}" data-screen=${s.id} aria-current=${s.id === this._shown ? 'page' : 'false'} @click=${() => this._open(s.id)}>
      <span class="ic">${icon ? html`<span class="emo" data-bx-content>${iconText(icon)}</span>` : html`<bx-icon name="device"></bx-icon>`}</span><span class="nm">${s.name}</span>${org ? html`<span class="ob">${org}</span>` : nothing}</button>`;
  }

  render() {
    const st = this.store, mine = st.screens, orgs = [...new Set(st.org.map((s) => s.org))];
    const all = [...mine, ...st.org];
    // the fragment's screen, else the first; none while there is none
    this._shown = all.some((s) => s.id === this._id) ? this._id : all[0]?.id ?? '';
    const v = this._shown ? st.view(this._shown) : null;
    return html`
      <div class="top"><img src="/vendor/favicon.svg" alt=""><span class="t">Mobile screens</span><span style="flex:1"></span>
        <a href="/">Open the workspace</a></div>
      ${st.error ? html`<div class="msg" role="alert">${st.error}</div>` : nothing}
      <div class="cols">
        <nav class="list" aria-label="mobile screens">
          <div class="hd">Yours</div>
          ${mine.map((s) => this._row(s))}
          <button class="new primary" @click=${() => this._new()}><bx-icon name="plus"></bx-icon>New screen</button>
          ${st.webScreens.length ? html`<label class="from note"><span class="hd" style="padding:0">From a web screen</span>
            <select aria-label="a mobile copy of a web screen" @change=${(e) => this._copy(e)}><option value="">A copy of…</option>
              ${st.webScreens.map((w) => html`<option value=${w.id}>${w.name}</option>`)}</select></label>` : nothing}
          ${orgs.map((o) => html`<div class="hd"><bx-icon name="org"></bx-icon>${o}</div>${st.org.filter((s) => s.org === o).map((s) => this._row(s, ''))}`)}
        </nav>
        <div class="pick-row">
          <select aria-label="the mobile screen shown" @change=${(e) => this._open(e.target.value)}>
            ${mine.map((s) => html`<option value=${s.id} ?selected=${s.id === this._shown}>${screenIcon(s) ? `${screenIcon(s)} ` : ''}${s.name}</option>`)}
            ${st.org.map((s) => html`<option value=${s.id} ?selected=${s.id === this._shown}>${screenIcon(s) ? `${screenIcon(s)} ` : ''}${s.name} (${s.org})</option>`)}
          </select>
          <button class="primary" @click=${() => this._new()}><bx-icon name="plus"></bx-icon>New</button>
        </div>
        <div class="ed">
          ${v ? html`<bx-mobile-screen .data=${v.data} .ops=${v.ops}></bx-mobile-screen>`
            : st.loaded ? html`<div class="nothing"><b>No mobile screens yet.</b>
                <span>A mobile screen is one of the xbin app's screens: the cards your phone shows, each a tile's own card or its status line. Build one here; the app lists it with its emoji.</span>
                <button class="primary" @click=${() => this._new()}><bx-icon name="plus"></bx-icon>New screen</button></div>`
              : html`<div class="nothing"><span>Loading your screens…</span></div>`}
        </div>
      </div>`;
  }
}
customElements.define('bx-mobile-page', BxMobilePage);
