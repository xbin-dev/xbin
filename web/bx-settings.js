/**
 * <bx-settings> — the settings window (D341; docs/elements.md §The settings
 * window): xbind's own chrome, served at /vendor/bx-settings.js, so every
 * workspace gets it with xbind. A shell hooks it (the scaffold's
 * shell/shell-settings.js) and hands it its own sections; /xbin/settings
 * shows it as a page with xbind's sections alone.
 *
 * The frame: a centred window over a scrim, min(1120 px, 100vw − 48 px) by
 * min(780 px, 100vh − 48 px) — the whole page under 720 px wide, the
 * section list first, then a section with Back. A header with "Settings",
 * the filter (it narrows the rows of every section, by their names and
 * explanations; a section with no row that matches is dimmed in the
 * navigation) and Close; the navigation, two groups — You and, for a
 * workspace admin, Workspace — whose items may carry a count chip and the
 * needs-you mark; the section's title, its one line, and its element.
 *
 *   <bx-settings open .hostSections=${[{id, group, order, title, about, el, count?, needs?, note?}]} .me=${whoami}>
 *   <bx-settings page>                                (/xbin/settings)
 *
 * Properties: open (shown; the host sets it, Close and Esc clear it),
 * page (the page variant: always shown, no scrim, no Close), section (the
 * section shown: the host's opening choice; the person's afterwards),
 * hostSections (the host's own sections, each an element it built and
 * keeps current), me (GET /whoami, when the host has it; read otherwise).
 * Methods: show(id) (that section, the filter cleared), close(),
 * whenReady() (xbind's own sections known and drawn), testApi(). Events
 * (bubbling, composed): bx-settings-close (Close, Esc, the scrim),
 * bx-settings-section {id} (another section shown).
 *
 * xbind's own sections are settings-registry.js's list, each loaded when
 * first shown. The last section shown is remembered per browser.
 * Keyboard: Esc closes — after it cancels an edit: the filter's text, or a
 * field's unsaved text, first; the arrow keys (and Home, End) move in the
 * navigation; Tab stays inside the window; focus goes back where it was.
 */
import { LitElement, html, nothing, unsafeCSS, repeat } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import { liveCssText } from '/vendor/bx-live.js';
import { scrollCssText } from '/vendor/bx-scroll.js';
import { deepActive } from '/vendor/bx-kit.js';
import { settingsCssText, frameCssText } from '/vendor/settings-css.js';
import { SECTIONS, GROUPS } from '/vendor/settings-registry.js';

const LAST = 'xbin-settings-section'; // the last section shown, per browser
const NARROW = '(max-width: 720px)';
const ROW = '.bxs-row, [data-bxs-row]';
const FOCUSABLE = 'a[href], button, input, select, textarea, [tabindex]';
const NOT_TEXT = new Set(['checkbox', 'radio', 'range', 'button', 'submit', 'reset', 'color', 'file', 'image', 'hidden']);

const remembered = () => { try { return localStorage.getItem(LAST) || ''; } catch { return ''; } };
const remember = (id) => { try { localStorage.setItem(LAST, id); } catch { /* storage off: this page alone */ } };
const whoami = () => fetch('/api/xbin/whoami', { credentials: 'same-origin' }).then((r) => (r.ok ? r.json() : null)).catch(() => null);

/** words(q): the filter's words, lower case. hit(text, words): every word is in the text. */
export const words = (q) => String(q || '').toLowerCase().split(/\s+/).filter(Boolean);
export const hit = (text, ws) => { const t = String(text || '').toLowerCase().replace(/\s+/g, ' '); return ws.every((w) => t.includes(w)); };

// rowsOf(el): the rows a section draws, in its light DOM and its open shadow roots
function rowsOf(root, out = []) {
  if (root.shadowRoot) rowsOf(root.shadowRoot, out);
  for (const n of root.querySelectorAll('*')) {
    if (n.matches(ROW)) out.push(n);
    if (n.shadowRoot) rowsOf(n.shadowRoot, out);
  }
  return out;
}

// focusables(node): what Tab reaches in it, in order, through open shadow roots
function focusables(node, out = []) {
  for (const c of (node.shadowRoot || node).children) {
    if (c.hidden || c.hasAttribute('data-bxs-hide') || c.localName === 'iframe' || c.classList.contains('trap')) continue;
    if (c.matches(FOCUSABLE) && !c.disabled && c.tabIndex >= 0 && c.checkVisibility?.() !== false) out.push(c);
    focusables(c, out);
  }
  return out;
}

const textField = (t) => !!t && (t.isContentEditable || t.localName === 'textarea' || (t.localName === 'input' && !NOT_TEXT.has(t.type)));

// marks(s) → {count, needs, note, title} | null: a navigation item's chip and mark. A host's section: its own. One
// of xbind's: its badge; joined with a host's, the host's count chip too when xbind's has none, and the needs-you
// mark from either (Notifications: xbind's mark while push waits for this admin, D396; the shell's dismissed count)
function marks(s) {
  if (!s.own) return s;
  const a = s.b, h = s.hb;
  if (!a || !h || !(Number(h.count) || h.needs)) return a || h || null;
  const c = Number(a.count) ? a : h;
  return { count: c.count, needs: !!(a.needs || h.needs), note: c.note, title: [a.note, h.note].filter(Boolean).join(' ') };
}
const groupAt = (g) => { const i = GROUPS.findIndex((x) => x.id === g); return i < 0 ? 0 : i; };

export class BxSettings extends LitElement {
  static properties = {
    open: { type: Boolean, reflect: true },
    page: { type: Boolean, reflect: true },
    section: { type: String },
    hostSections: { attribute: false },
    me: { attribute: false },
    _q: { state: true },      // the filter's text
    _narrow: { state: true }, // under 720 px: the whole page
    _list: { state: true },   // narrow: the section list is shown, not a section
    _own: { state: true },    // xbind's own sections for this person: registry entries, with `b` their badge
    _hits: { state: true },   // filtering: section id → rows that match
    _who: { state: true },    // GET /whoami
    _ready: { state: true },  // xbind's own sections are resolved
  };

  static styles = [unsafeCSS(scrollCssText), unsafeCSS(liveCssText), unsafeCSS(settingsCssText), unsafeCSS(frameCssText)];

  constructor() {
    super();
    this.open = false;
    this.page = false;
    this.section = '';
    this.hostSections = [];
    this.me = null;
    this._q = '';
    this._list = false;
    this._own = [];
    this._hits = null;
    this._who = null;
    this._ready = false;
    this._readyP = new Promise((r) => { this._readyR = r; });
    this._badging = Promise.resolve();
    this._els = new Map();      // own section id → its element (created once)
    this._fail = new Map();     // own section id → why it didn't load
    this._loading = new Set();
    this._run = 0;
    this._mq = window.matchMedia(NARROW);
    this._narrow = this._mq.matches;
    this._onMq = (e) => { this._narrow = e.matches; };
    this._onKey = (e) => this._key(e);
    // a text field's value when focus came to it: Esc takes back what was typed since (and not yet saved: a change
    // event moves it). A move of focus inside one shadow root never leaves it (the event stops at its host), so each
    // shadow root focus has entered is listened to from then on
    this._watched = new WeakSet();
    this._onFocus = (e) => {
      const path = e.composedPath(), t = path[0];
      for (const n of path) {
        if (n === this.renderRoot) break;
        if (n instanceof ShadowRoot && !this._watched.has(n)) { this._watched.add(n); n.addEventListener('focusin', this._onFocus, true); }
      }
      if (!textField(t) || this._edit?.t === t) return;
      const edit = this._edit = { t, v: t.value };
      t.addEventListener('change', () => { edit.v = t.value; });
    };
    // a row a section draws after the filter matched (its data read late) is filtered as it is drawn: in the
    // observer's own callback, a microtask after the change — before any frame, and before any reader. Waiting for
    // the next animation frame left it unfiltered meanwhile, and painted it for a frame when it was drawn inside one
    // (D347: settingsWindow@light, 2026-12-16). _match changes attributes only, which this observer doesn't watch
    this._mo = new MutationObserver(() => { if (this._q) this._match(); });
    const self = this;
    this._api = { get me() { return self._who; }, get page() { return self.page; }, close: () => self.close(), show: (id) => self.show(id),
      rebadge: (id) => { const s = self._own.find((x) => x.id === id && x.badge); if (s) self._badge(s); } };
  }

  connectedCallback() {
    super.connectedCallback();
    this._mq.addEventListener('change', this._onMq);
    this._narrow = this._mq.matches;
    this.addEventListener('keydown', this._onKey);
  }

  firstUpdated() { this.renderRoot.addEventListener('focusin', this._onFocus, true); }

  disconnectedCallback() {
    super.disconnectedCallback();
    this._mq.removeEventListener('change', this._onMq);
    this.removeEventListener('keydown', this._onKey);
    this._mo.disconnect();
  }

  get _shown() { return this.open || this.page; }
  get _admin() { return !!(this._who && this._who.admin); }

  willUpdate(changed) {
    if ((changed.has('open') || changed.has('page')) && this._shown && !this._started) this._start();
    if (changed.has('open') && !this._shown) this._started = false;
    if (changed.has('me') && this.me) this._who = this.me;
  }

  // the window opens: where focus was, the section to show, who is looking, xbind's own sections
  _start() {
    this._started = true;
    this._back = this.page ? null : deepActive();
    this._q = '';
    if (!this.section) this.section = remembered();
    this._list = this._narrow && !this._explicit;
    this._explicit = false;
    this._focusNext = true;
    this._resolving = this._resolve(); // (testApi().whenBadges: this opening's, not an earlier one's)
  }

  async _resolve() {
    const run = ++this._run;
    const me = this.me || (await whoami());
    if (run !== this._run) return;
    this._who = me;
    const ctx = this._ctx();
    const own = await Promise.all(SECTIONS.map(async (s, i) => {
      if ((s.admin || s.group === 'workspace') && !(me && me.admin)) return null;
      let ok = true;
      try { ok = s.when ? !!(await s.when(ctx)) : true; } catch { ok = false; }
      return ok ? { ...s, own: true, i } : null;
    }));
    if (run !== this._run) return;
    this._own = own.filter(Boolean);
    this._ready = true;
    this._readyR();
    for (const s of this._own) if (s.badge) this._badge(s, ctx);
  }

  // a section's badge, asked for (again: its element's settings.rebadge(), after something it did changed it)
  _badge(s, ctx = this._ctx()) {
    const p = Promise.resolve().then(() => s.badge(ctx)).then((b) => { s.b = b || null; this.requestUpdate(); }, () => {});
    this._badging = Promise.all([this._badging, p]); // (testApi().whenBadges)
  }

  _ctx() { return { me: this._who, page: this.page }; }

  // every section, the host's and xbind's, in the groups' order, then each one's order; a host section and one of
  // xbind's with the same id: the host's — unless xbind's `joins` it, when they are one section, xbind's rows first
  get _all() {
    const host = (Array.isArray(this.hostSections) ? this.hostSections : []).filter((s) => s && s.id && s.el)
      .map((s, i) => ({ order: 100, ...s, group: GROUPS.some((g) => g.id === s.group) ? s.group : 'you', i: 100 + i }));
    const joins = new Map(this._own.filter((s) => s.joins).map((s) => [s.id, s]));
    const ids = new Set(host.filter((s) => !joins.has(s.id)).map((s) => s.id));
    const own = this._own.filter((s) => !ids.has(s.id)).map((s) => { const h = host.find((x) => x.id === s.id); return h ? { ...s, hostEl: h.el, hb: h } : s; });
    return [...host.filter((s) => !joins.has(s.id)), ...own]
      .filter((s) => s.group !== 'workspace' || this._admin)
      .sort((a, b) => groupAt(a.group) - groupAt(b.group) || (a.order ?? 100) - (b.order ?? 100) || a.i - b.i);
  }

  _cur(all = this._all) {
    return all.find((s) => s.id === this.section) || (this._ready || !this.section ? all[0] : null) || null;
  }

  _elOf(s) { return s ? (s.own ? this._els.get(s.id) : s.el) : null; }

  // every element a section shows: its own, and the host's it joins
  _elsOf(s) { return [this._elOf(s), s && s.hostEl].filter(Boolean); }

  _ensure(s) {
    if (!s || !s.own || this._els.has(s.id) || this._loading.has(s.id) || this._fail.has(s.id)) return;
    this._loading.add(s.id);
    Promise.resolve().then(() => s.load(this._ctx()))
      .then((el) => { if (el) this._els.set(s.id, el); else this._fail.set(s.id, 'nothing to show'); },
        (e) => { this._fail.set(s.id, String((e && e.message) || e)); })
      .finally(() => { this._loading.delete(s.id); this.requestUpdate(); });
  }

  /** whenReady(): settles once xbind's own sections are known and drawn (a host's openSettings awaits it). */
  whenReady() { return this._readyP.then(() => this.updateComplete); }

  /** show(id): that section, the filter cleared (a host's openSettings, the page's #fragment). */
  show(id) {
    if (!id) return;
    if (!this._started) this._explicit = true; // before the window starts: open on it, the list too on a phone
    this._q = '';
    this._pick(id);
  }

  _pick(id) {
    const changed = id !== this.section;
    this.section = id;
    this._list = false;
    remember(id);
    if (changed) this.dispatchEvent(new CustomEvent('bx-settings-section', { detail: { id }, bubbles: true, composed: true }));
    this.updateComplete.then(() => { const m = this.renderRoot.querySelector('main'); if (m && !this._q) m.scrollTop = 0; });
  }

  // a navigation item: while filtering, its section in the results; else that section
  _navTo(id, focusMain = false) {
    if (this._q) {
      this.section = id;
      remember(id);
      this.updateComplete.then(() => this.renderRoot.querySelector(`.sec[data-sec="${CSS.escape(id)}"]`)?.scrollIntoView({ block: 'start' }));
      return;
    }
    this._pick(id);
    if (focusMain || this._narrow) this.updateComplete.then(() => this.renderRoot.querySelector(this._narrow ? 'button.back' : 'main')?.focus());
  }

  /** close(): the window goes, focus back where it was (a page doesn't close). */
  close() {
    if (this.page || !this.open) return;
    const back = this._back;
    this.open = false;
    this.dispatchEvent(new CustomEvent('bx-settings-close', { bubbles: true, composed: true }));
    if (back && back.isConnected) back.focus?.();
  }

  _key(e) {
    if (e.key !== 'Escape' || e.defaultPrevented) return;
    const t = e.composedPath()[0];
    const find = this.renderRoot.querySelector('header .find input');
    if (t === find && find.value) {
      find.value = ''; this._q = '';
    } else if (t !== find && this._edit && this._edit.t === t && !t.isContentEditable && t.value !== this._edit.v) {
      t.value = this._edit.v; // what was typed and not yet saved: Esc takes it back first
      t.dispatchEvent(new Event('input', { bubbles: true, composed: true }));
    } else if (this.page) {
      return;
    } else {
      this.close();
    }
    e.preventDefault();
    e.stopPropagation();
  }

  _navKey(e) {
    const items = [...this.renderRoot.querySelectorAll('nav button.item')];
    const i = items.indexOf(e.composedPath()[0]);
    if (i < 0) return;
    const j = { ArrowDown: (i + 1) % items.length, ArrowUp: (i - 1 + items.length) % items.length, Home: 0, End: items.length - 1 }[e.key];
    if (j === undefined) return;
    e.preventDefault();
    items[j].focus();
    if (!this._narrow) this._navTo(items[j].dataset.id);
  }

  // Tab at either end of the window comes back in at the other
  _edge(dir) {
    const list = focusables(this.renderRoot.querySelector('.win'));
    (dir > 0 ? list[0] : list[list.length - 1])?.focus();
  }

  // the filter: every section's rows that match, the rest hidden; a section's own words show it whole
  _match() {
    const ws = words(this._q);
    const hits = {};
    for (const s of this._all) {
      const els = this._elsOf(s);
      const rows = els.flatMap((el) => rowsOf(el));
      const each = rows.map((r) => hit(r.textContent, ws));
      // the rows that have the words; none, and the section's own words have them: all of it
      const whole = !each.some(Boolean) && hit(`${s.title} ${s.about || ''} ${s.terms || ''}`, ws);
      let n = 0;
      rows.forEach((r, i) => {
        const on = whole || each[i];
        if (r.hasAttribute('data-bxs-hide') === on) r.toggleAttribute('data-bxs-hide', !on);
        if (on) n++;
      });
      hits[s.id] = rows.length ? n : whole ? 1 : 0;
      for (const el of els) { this._mo.observe(el, { childList: true, subtree: true, characterData: true }); if (el.shadowRoot) this._mo.observe(el.shadowRoot, { childList: true, subtree: true, characterData: true }); }
    }
    this._marked = true;
    if (JSON.stringify(hits) !== JSON.stringify(this._hits)) this._hits = hits;
  }

  _unmark() {
    for (const s of this._all) for (const el of this._elsOf(s)) for (const r of rowsOf(el)) r.removeAttribute('data-bxs-hide');
    this._marked = false;
    this._mo.disconnect();
    this._hits = null;
  }

  updated() {
    if (!this._shown) return;
    const all = this._all, cur = this._cur(all);
    for (const s of this._q ? all : [cur]) this._ensure(s);
    // each section's element into its place
    for (const slot of this.renderRoot.querySelectorAll('[data-slot], [data-slot-host]')) {
      const s = all.find((x) => x.id === (slot.dataset.slot ?? slot.dataset.slotHost)), el = slot.dataset.slot != null ? this._elOf(s) : s && s.hostEl;
      if (!el) continue;
      el.settings = this._api;
      if (el.parentNode !== slot) slot.replaceChildren(el);
    }
    if (this._q) this._match(); else if (this._marked) this._unmark();
    if (this._focusNext && (this._ready || this.hostSections?.length)) {
      this._focusNext = false;
      const to = this._narrow ? this.renderRoot.querySelector(this._list ? 'nav button.item[tabindex="0"]' : 'button.back') : this.renderRoot.querySelector('header .find input');
      (to || this.renderRoot.querySelector('.win'))?.focus();
    }
  }

  _navItem(s, cur) {
    const b = marks(s), count = Number(b && b.count) || 0, needs = !!(b && b.needs);
    const dim = !!(this._q && this._hits && !this._hits[s.id]);
    const on = cur && cur.id === s.id;
    return html`<li><button class="item ${needs ? 'bx-needs-you' : ''} ${dim ? 'dim' : ''}" data-id=${s.id} data-dim=${dim ? 'true' : nothing}
      aria-current=${on && !this._narrow ? 'page' : nothing} tabindex=${on ? '0' : '-1'} title=${b && (b.title || b.note) ? (b.title || b.note) : nothing}
      @click=${() => this._navTo(s.id)}><span class="t">${s.title}</span>${count ? html`<span class="cnt" aria-label=${b.note || `${count}`}>${count}</span>` : nothing}${
        this._narrow ? html`<bx-icon name="chevron-right"></bx-icon>` : nothing}</button></li>`;
  }

  _nav(all, cur) {
    return html`<nav aria-label="Settings sections" @keydown=${(e) => this._navKey(e)}>${GROUPS.map((g) => {
      const items = all.filter((s) => s.group === g.id);
      return items.length ? html`<h2 id=${`st-g-${g.id}`}>${g.title}</h2><ul aria-labelledby=${`st-g-${g.id}`}>${items.map((s) => this._navItem(s, cur))}</ul>` : nothing;
    })}</nav>`;
  }

  _sec(s, filtering) {
    const el = this._elOf(s), why = this._fail.get(s.id);
    const hidden = filtering && this._hits && !this._hits[s.id];
    return html`<section class="sec" data-sec=${s.id} aria-labelledby=${`st-${s.id}`} ?hidden=${hidden}>
      <h2 id=${`st-${s.id}`}>${s.title}</h2>${s.about ? html`<p class="about">${s.about}</p>` : nothing}
      ${el ? nothing : html`<div class="loading" role="status">${why ? `This section didn't load: ${why}` : 'Loading…'}</div>`}
      <div class="body" data-slot=${s.id}></div>${s.hostEl ? html`<div class="body" data-slot-host=${s.id}></div>` : nothing}</section>`;
  }

  _main(all, cur) {
    if (this._q) {
      const total = this._hits ? Object.values(this._hits).reduce((a, n) => a + n, 0) : null;
      return html`<main tabindex="-1" class="filtering" aria-label="Settings that match">
        ${repeat(all, (s) => s.id, (s) => this._sec(s, true))}
        ${total === 0 ? html`<div class="empty" role="status" data-nomatch>No setting matches “${this._q}”.</div>` : nothing}</main>`;
    }
    if (!cur) return html`<main tabindex="-1">${this._ready ? html`<div class="empty">Nothing to set here.</div>` : html`<div class="loading" role="status">Loading…</div>`}</main>`;
    return html`<main tabindex="-1">${repeat([cur], (s) => s.id, (s) => this._sec(s, false))}</main>`;
  }

  _header(cur) {
    const section = this._narrow && !this._list && !this._q;
    const total = this._q && this._hits ? Object.values(this._hits).reduce((a, n) => a + n, 0) : null;
    return html`<header>
      ${section ? html`<button class="back" @click=${() => { this._list = true; this.updateComplete.then(() => this.renderRoot.querySelector('nav button.item[tabindex="0"]')?.focus()); }}
          aria-label="Back to the sections"><bx-icon name="arrow-left"></bx-icon>Settings</button>`
        : html`<h1>Settings</h1>`}
      ${section ? html`<span class="grow"></span>` : html`<label class="find"><bx-icon name="search"></bx-icon>
        <input type="search" .value=${this._q} placeholder="theme, password, sign-in" aria-label="Filter settings" spellcheck="false" autocomplete="off"
          @input=${(e) => { this._q = e.target.value.trim() ? e.target.value : ''; }}></label>
        ${total != null ? html`<span class="hits" role="status">${total} ${total === 1 ? 'setting' : 'settings'}</span>` : nothing}<span class="grow"></span>`}
      ${this.page ? html`<a class="home" href="/"><bx-icon name="arrow-left"></bx-icon>Workspace</a>`
        : html`<button class="x" title="Close (Esc)" aria-label="Close settings" @click=${() => this.close()}><bx-icon name="xmark"></bx-icon></button>`}
    </header>`;
  }

  render() {
    if (!this._shown) return nothing;
    const all = this._all, cur = this._cur(all);
    const showNav = !this._narrow || (this._list && !this._q);
    const showMain = !this._narrow || !this._list || this._q;
    return html`<div class="${this._narrow ? 'narrow' : ''}">
      ${this.page ? nothing : html`<div class="scrim" @click=${() => this.close()} @wheel=${{ handleEvent: (e) => e.preventDefault(), passive: false }}></div>`}
      <div class="win" role=${this.page ? 'main' : 'dialog'} aria-modal=${this.page ? nothing : 'true'} aria-label="Settings" tabindex="-1">
        ${this.page ? nothing : html`<span class="trap" tabindex="0" @focus=${() => this._edge(-1)}></span>`}
        ${this._header(cur)}
        ${showNav ? this._nav(all, cur) : nothing}
        ${showMain ? this._main(all, cur) : nothing}
        ${this.page ? nothing : html`<span class="trap" tabindex="0" @focus=${() => this._edge(1)}></span>`}
      </div></div>`;
  }

  // the harness's handle (hack/ui-harness): what the window shows, and acting as a person would
  testApi() {
    const s = this;
    return {
      get section() { return s._cur()?.id ?? ''; },
      get narrow() { return s._narrow; },
      get list() { return s._narrow && s._list; },
      get ready() { return s._ready; },
      whenReady: () => s.whenReady(),
      whenBadges: () => Promise.resolve(s._resolving).then(() => s._badging).then(() => s.updateComplete), // this opening's sections known, each badge asked for answered and drawn
      get filter() { return s._q; },
      get hits() { return s._hits ? { ...s._hits } : null; },
      sections: () => s._all.map((x) => {
        const b = marks(x);
        return { id: x.id, group: x.group, title: x.title, own: !!x.own, joined: !!x.hostEl, count: Number(b && b.count) || 0, needs: !!(b && b.needs), dim: !!(s._q && s._hits && !s._hits[x.id]) };
      }),
      setFilter(q) { const i = s.renderRoot.querySelector('header .find input'); if (i) i.value = q; s._q = String(q || '').trim() ? String(q) : ''; return s.updateComplete; },
      show: (id) => s.show(id),
      element: (id) => s._elOf(s._all.find((x) => x.id === id)) ?? null,
    };
  }
}

if (!customElements.get('bx-settings')) customElements.define('bx-settings', BxSettings);
