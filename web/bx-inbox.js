/**
 * <bx-inbox> — the person's notification inbox (D347; docs/elements.md §The
 * notification inbox): xbind's own chrome, served at /vendor/bx-inbox.js,
 * so every workspace gets it with xbind. A shell hooks it (the scaffold's
 * shell/shell-inbox.js: the top bar's chip, this panel under it, the
 * popups) and /xbin/inbox shows it as a page for a shell without the chip.
 *
 *   <bx-inbox open .titleOf=${(tile) => title} .tileState=${(tile) => state}>   under the chip (full: the page under the top bar)
 *   <bx-inbox page>                               /xbin/inbox (full under 600 px: inbox-page.js)
 *
 * The list: what waits for the person first (Needs you, the needs-you
 * mark), then each source — a tile, xbind (agent sessions, scheduled
 * jobs), the workspace agent — and the places in it (a conversation, a
 * session, a job), important and unread first, then newest. A row is its
 * level's glyph (unread: filled), its title, one line of its body, a count
 * when later sends collapsed into it, its time, and Dismiss. Opening a row
 * reads it everywhere and goes to its place: the cancelable, composed
 * event bx-inbox-open {row, target} lets a shell land there itself
 * (inbox-model.js targetOf); untaken, the row's link is followed. Filters:
 * All, Unread, Needs you, Important, a source. Mark read and Dismiss act on
 * what is shown (everything, or the filter's rows), a source or a place;
 * dismissing many can be undone for a while. History (30 days): dismissed,
 * resolved and expired rows, each with Restore. Opening the panel reads
 * nothing: the count stays until rows are opened or marked read.
 *
 * A tile's buttons (D423) stand under their row (inbox-acts.js); in History
 * a row says the one that settled it.
 *
 * A row its push went wrong for — something the person did not choose and
 * would not expect: a phone to register again, a budget, the send queue,
 * the relay, Apple, a phone gone, a restart (push-model.js BADGE) — says so
 * among its facts: "not sent to a phone" (trail `none`), "not delivered"
 * (`failed`); xbind's sentence is its title and is read with the row (D393;
 * the trail: Row.push, D391). Push off, no phone, a muted tile, a quiet row,
 * a kind the phones don't take and an alert taken back say nothing here:
 * the preferences say the first two once, the devices page's log the rest.
 * A change of the trail alone is the event's op `push`: swept like any.
 *
 * A row whose tile is switched off or no longer in the workspace (D351;
 * the host's tileState, else the page's own read of GET /components) stays
 * listed and readable, wearing a mark beside its source ("switched off",
 * "deleted" where the deleted record is known, "no longer here"); opening
 * it where no host takes the row (/xbin/inbox) says so in one line instead
 * of following its link. A shell lands as it does any row: its route strip
 * says it.
 *
 * Keys: ↑ ↓ Home End move between rows, Enter opens, Delete (or Backspace)
 * dismisses, Esc closes (the host's focus goes back to its chip). Events:
 * bx-inbox-open {row, target} (cancelable), bx-inbox-close, and the window
 * event bx-open-settings {section: 'notifications'} for the settings link
 * (a shell takes it; else /xbin/settings#notifications). testApi() for the
 * harness.
 */
import { LitElement, html, nothing, unsafeCSS, repeat } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import { inboxStore } from '/vendor/inbox-client.js';
import { groupRows, filterRows, sourcesOf, targetOf, actOf, ago, when, sourceTitle, FILTERS, reachOf, tileReach, reachWords, goneOf } from '/vendor/inbox-model.js';
import { inboxCssText } from '/vendor/inbox-css.js';
import '/vendor/inbox-acts.js'; // <bx-inbox-acts>: a tile's buttons on its notification (D423)
import '/vendor/inbox-popups.js'; // <bx-inbox-popups>, which a shell puts beside the panel
import { feedTileIcons } from '/vendor/bx-tile-icon.js'; // a source tile's icon on its heading (D369)
import { trailMarks } from '/vendor/push-model.js'; // where a row's push went (D391, D393)

const FOLD = 6;           // rows a place shows before "N more"
const UNDO_MS = 10_000;   // how long Undo stays after dismissing many
const FILTER_KEY = 'xbin-inbox-filter';
const FILTER_WORDS = { all: 'All', unread: 'Unread', needs: 'Needs you', important: 'Important' };
const STATE_WORDS = { dismissed: 'Dismissed', resolved: 'Resolved', expired: 'Expired' };
const LEVEL_WORDS = { important: 'Important', normal: '', quiet: 'Quiet' };

const remembered = () => { try { const f = localStorage.getItem(FILTER_KEY); return FILTERS.includes(f) ? f : 'all'; } catch { return 'all'; } };
const plural = (n, one, many) => `${n} ${n === 1 ? one : many}`;
const now = () => Date.now() / 1000;

export class BxInbox extends LitElement {
  static properties = {
    open: { type: Boolean, reflect: true },
    page: { type: Boolean, reflect: true },
    full: { type: Boolean, reflect: true },
    titleOf: { attribute: false },
    tileState: { attribute: false }, // (tile) → null | {state: disabled | hidden | gone, at?, wipesAt?} (inbox-model.js tileReach)
    _view: { state: true },   // 'inbox' | 'history'
    _note: { state: true },   // what opening a row said instead of following its link {id, text}
    _filter: { state: true },
    _source: { state: true },
    _wide: { state: true },   // places shown whole (their keys)
    _undo: { state: true },   // {ids, text, until}
    _rev: { state: true },
  };

  static styles = [unsafeCSS(inboxCssText)];

  constructor() {
    super();
    this.open = false;
    this.page = false;
    this.full = false;
    this.titleOf = null;
    this.tileState = null;
    this._note = null;
    this._comps = null;        // the page's own tiles (no host gave tileState): path → lifecycle state
    this._gone = new Set();    // …the paths a read after they were first missed confirmed missing
    this._missed = new Set();  // …the paths missed, waiting for that read
    this._deleted = [];        // …GET /tiles/deleted's records (an admin's, a tile manager's)
    this._view = 'inbox';
    this._filter = remembered();
    this._source = '';
    this._wide = new Set();
    this._undo = null;
    this._rev = 0;
    this._cur = '';            // the row the keys are on
    this._titles = null;       // the page's own titles of tiles (no host gave titleOf)
    this.store = inboxStore();
    this._outside = (e) => {
      if (!this.open || this.page) return;
      const path = e.composedPath();
      if (path.includes(this) || path.some((n) => n && n.dataset && 'inboxChip' in n.dataset)) return;
      this.close('outside');
    };
    // Esc closes it from anywhere on the page while it is open (inside, the panel's own keys take it first)
    this._esc = (e) => { if (e.key === 'Escape' && this.open && !this.page && !e.defaultPrevented) { e.preventDefault(); this.close('key'); } };
  }

  connectedCallback() {
    super.connectedCallback();
    this._off = this.store.subscribe(() => { this._rev++; });
    this.store.start();
    this._tick = setInterval(() => { if (this.open || this.page) this._rev++; }, 30_000); // the ages move
    addEventListener('pointerdown', this._outside, true);
    addEventListener('keydown', this._esc);
    if (this.page || !this.titleOf) this._loadTitles();
  }

  disconnectedCallback() {
    super.disconnectedCallback();
    this._off?.();
    clearInterval(this._tick);
    clearTimeout(this._missT);
    removeEventListener('pointerdown', this._outside, true);
    removeEventListener('keydown', this._esc);
  }

  willUpdate(ch) {
    if (ch.has('open') && this.open) {
      this._view = 'inbox';
      if (!this.store.prefsV) this.store.prefs();
      this._focusNext = true;
    }
    if (ch.has('page') && this.page && !this.store.prefsV) this.store.prefs();
  }

  updated() {
    if (this._focusNext && (this.open || this.page)) {
      this._focusNext = false;
      (this._rowEl(this._cur) || this.renderRoot.querySelector('.row .open') || this.renderRoot.querySelector('.win'))?.focus();
    }
  }

  // the tiles' titles and states, for a page with no shell to ask (GET /components: the person's own list)
  async _loadTitles() {
    try {
      const r = await fetch('/api/xbin/components', { credentials: 'same-origin' });
      if (!r.ok) return false;
      const list = (await r.json()) || [];
      const all = (Array.isArray(list) ? list : []).filter((c) => c && c.path);
      if (this.page) feedTileIcons(all); // the page's one read: its icons' tags too
      this._titles = new Map(all.filter((c) => c.title).map((c) => [c.path, String(c.title).slice(0, 80)]));
      this._comps = new Map(all.map((c) => [c.path, c.state || 'enabled']));
      this._rev++;
      return true;
    } catch { return false; /* paths, then */ }
  }

  // The page's own tileState: a tile missing from the list is gone only once a read made after the page first
  // missed it says so (a tile created since the list was read, and that sent a row, is no gone one); a missed tile
  // also reads the deleted records (an admin's, its managers').
  _pageState(p) {
    const st = this._comps.get(p);
    if (st !== undefined) return st === 'disabled' || st === 'hidden' ? { state: st } : null;
    if (!this._gone.has(p)) {
      if (!this._missed.has(p)) { this._missed.add(p); clearTimeout(this._missT); this._missT = setTimeout(() => this._recheck(), 300); }
      return null;
    }
    let rec = null;
    for (const d of this._deleted) if (d && d.tile === p && d.state === 'deleted' && (!rec || Date.parse(d.at) > Date.parse(rec.at))) rec = d;
    return goneOf(rec);
  }
  async _recheck() {
    const asked = [...this._missed];
    const [ok, del] = await Promise.all([this._loadTitles(), fetch('/api/xbin/tiles/deleted', { credentials: 'same-origin' })
      .then((r) => (r.ok ? r.json() : null)).catch(() => null)]);
    if (!ok) { this._missT = setTimeout(() => this._recheck(), 10_000); return; } // xbind away: the same tiles later
    this._deleted = Array.isArray(del?.deleted) ? del.deleted : [];
    for (const p of asked) { this._missed.delete(p); if (!this._comps.has(p)) this._gone.add(p); }
    this._rev++;
  }
  // the tiles' states: the host's, else the page's own once its list is read
  get _ts() {
    if (typeof this.tileState === 'function') return this.tileState;
    return this._comps ? (p) => this._pageState(p) : null;
  }

  _title(tile) {
    if (typeof this.titleOf === 'function') { try { const t = this.titleOf(tile); if (t) return t; } catch { /* the path */ } }
    return (this._titles && this._titles.get(tile)) || '';
  }

  /** close(how): the panel goes (a page doesn't close); how — key | button | outside | open — rides on bx-inbox-close. */
  close(how = 'button') {
    if (this.page || !this.open) return;
    this.open = false;
    this.dispatchEvent(new CustomEvent('bx-inbox-close', { bubbles: true, composed: true, detail: { how } }));
  }

  _setFilter(f) {
    this._filter = f;
    try { localStorage.setItem(FILTER_KEY, f); } catch { /* this page only */ }
  }

  // ---- acting ----

  _activate(e, r) {
    const t = targetOf(r);
    this.store.open(r);
    this._cur = r.id;
    if (e && (e.ctrlKey || e.metaKey || e.shiftKey || e.button === 1)) return; // a new tab or window: the browser's, the row read here
    this._note = null;
    const ask = new CustomEvent('bx-inbox-open', { cancelable: true, bubbles: true, composed: true, detail: { row: r, target: t } });
    this.dispatchEvent(ask);
    if (ask.defaultPrevented) { e?.preventDefault(); this.close('open'); return; }
    // no host landed it (the page): a tile switched off or gone is said here, never followed (D351)
    const reach = reachOf(r, this._ts);
    if (reach?.opens) { e?.preventDefault(); this._note = { id: r.id, text: reachWords(reach).line }; return; }
    if (!t.href) e?.preventDefault(); // nothing to go to: it is read, and that is all
  }

  async _change(op, sel, what) {
    const res = await this.store.change(op, sel);
    if (res.ok && op === 'dismiss' && res.ids.length > 1) this._undo = { ids: res.ids, text: `Dismissed ${plural(res.ids.length, 'notification', 'notifications')}${what ? ` ${what}` : ''}.`, until: Date.now() + UNDO_MS };
    clearTimeout(this._undoT);
    if (this._undo) this._undoT = setTimeout(() => { this._undo = null; }, UNDO_MS);
    return res;
  }

  _dismissRow(r, move = true) {
    if (move) {
      const all = [...this.renderRoot.querySelectorAll('.row .open')], i = all.findIndex((a) => a.dataset.id === r.id);
      const next = all[i + 1] || all[i - 1];
      this._cur = next ? next.dataset.id : '';
      this._focusNext = true;
    }
    return this._change(this._view === 'history' ? 'restore' : 'dismiss', { ids: [r.id] });
  }

  _undoIt() {
    const u = this._undo;
    this._undo = null;
    if (u) this.store.change('restore', { ids: u.ids.slice(0, 500) });
  }

  _settings() {
    const ask = new CustomEvent('bx-open-settings', { cancelable: true, detail: { section: 'notifications' } });
    dispatchEvent(ask);
    if (ask.defaultPrevented) { this.close('open'); return; }
    if (this.page) location.assign('/xbin/settings#notifications');
    else open('/xbin/settings#notifications', '_blank', 'noopener');
  }

  _history(on) {
    this._view = on ? 'history' : 'inbox';
    this._note = null;
    this._cur = '';
    this._focusNext = true;
    if (on) this.store.loadHistory(false);
  }

  _mute(source, on) { return this.store.setCap(source, on ? 'quiet' : 'all'); }

  // ---- keys ----

  _rowEl(id) { return id ? this.renderRoot.querySelector(`.row .open[data-id="${CSS.escape(id)}"]`) : null; }

  _key(e) {
    if (e.key === 'Escape' && !this.page) { e.preventDefault(); e.stopPropagation(); this.close('key'); return; }
    const all = [...this.renderRoot.querySelectorAll('.row .open')];
    const path = e.composedPath();
    const at = path.find((n) => n && n.classList && n.classList.contains('open'));
    if (!at && !path.some((n) => n && n.classList && n.classList.contains('list'))) return; // the keys of the header, a filter, the source picker
    const i = at ? all.indexOf(at) : -1;
    const go = (j) => { const a = all[Math.max(0, Math.min(all.length - 1, j))]; if (a) { e.preventDefault(); this._cur = a.dataset.id; this._rev++; a.focus(); a.scrollIntoView({ block: 'nearest' }); } };
    if (e.key === 'ArrowDown') go(i < 0 ? 0 : i + 1);
    else if (e.key === 'ArrowUp') go(i < 0 ? 0 : i - 1);
    else if (e.key === 'Home' && i >= 0) go(0);
    else if (e.key === 'End' && i >= 0) go(all.length - 1);
    else if ((e.key === 'Delete' || e.key === 'Backspace') && i >= 0) {
      e.preventDefault();
      const r = this._byId(all[i].dataset.id);
      if (r) this._dismissRow(r);
    }
  }

  _byId(id) { return this.store.inbox.rows.get(id) || this.store.inbox.history.get(id) || null; }

  // ---- drawing ----

  _glyph(r) {
    const words = [r.state === 'unread' ? 'Unread' : 'Read', LEVEL_WORDS[r.level], r.needs ? 'waits for you' : ''].filter(Boolean).join(', ');
    return html`<span class="g" role="img" aria-label=${words} title=${words}>${r.level === 'important' ? html`<bx-icon name="bolt"></bx-icon>` : html`<span class="dot"></span>`}</span>`;
  }

  // the mark of a tile switched off or gone (D351), as a separate element: "switched off", "deleted", "no longer here"
  _mark(reach) {
    if (!reach) return nothing;
    const w = reachWords(reach), kind = reach.state === 'gone' ? (w.mark === 'deleted' ? 'deleted' : 'gone') : 'off';
    return html`<span class="gone" data-gone=${kind} title=${w.line}>${w.mark}</span>`;
  }

  // where its push went wrong (D393): "not sent to a phone", "not delivered" — an element, xbind's words its title
  _trail(marks) {
    return marks.map((m) => html`<span class="trail" data-trail=${m.kind} title=${m.words}>${m.text}</span>`);
  }

  // head: the tile whose mark the row's section heading wears (its rows don't repeat it)
  _row(r, cur, place, head = '') {
    const t = targetOf(r), hist = this._view === 'history', reach = reachOf(r, this._ts), marks = trailMarks(r.push);
    const cls = `row ${r.state === 'unread' ? 'unread' : ''} ${r.level} ${r.needs && !hist ? 'bx-needs-you' : ''} ${hist ? 'hist' : ''}`;
    const words = reach ? `${reachWords(reach).line} ` : '';
    const said = marks.map((m) => m.words || m.text).join(' ');
    return html`<li class=${cls} data-row=${r.id}>
      <a class="open" data-id=${r.id} href=${t.href || '#'} tabindex=${r.id === cur ? '0' : '-1'} aria-label=${`${r.title}${r.body ? `: ${r.body}` : ''}${reach ? `. ${reachWords(reach).line}` : ''}${said ? `. ${said}` : ''}`}
        title=${`${words}${r.title}${r.body ? `\n${r.body}` : ''}${said ? `\n${said}` : ''}`} @click=${(e) => this._activate(e, r)} @focus=${() => { this._cur = r.id; }}
        @auxclick=${(e) => { if (e.button === 1) this.store.open(r); }}>
        ${hist ? html`<span class="st">${STATE_WORDS[r.state] || r.state}</span>` : this._glyph(r)}
        <span class="t">${r.title || r.kind || 'Notification'}</span>
        <span class="b">${reach && reach.tile !== head ? this._mark(reach) : nothing}${this._trail(marks)}${hist && actOf(r).did ? html`<span class="did" data-did title="The button that settled it">${actOf(r).did}</span>` : nothing}${place ? html`<span class="pl">${place}</span> ` : nothing}${r.body}</span>
        ${r.count > 1 ? html`<span class="n" title=${`sent ${r.count} times: the latest is shown`}>${r.count}</span>` : html`<span></span>`}
        <time datetime=${new Date((hist ? r.at || r.updated : r.updated) * 1000).toISOString()} title=${when(hist ? r.at || r.updated : r.updated)}>${ago(hist ? r.at || r.updated : r.updated, now())}</time>
      </a>
      ${hist ? html`<button class="restore" data-restore=${r.id} tabindex="-1" @click=${() => this._dismissRow(r, false)}>Restore</button>`
        : html`<button class="x" data-dismiss=${r.id} tabindex="-1" title="Dismiss: it goes to History" aria-label=${`Dismiss ${r.title}`}
          @click=${() => this._dismissRow(r, false)}><bx-icon name="xmark"></bx-icon></button>`}
      ${hist || !r.actions.length ? nothing : html`<bx-inbox-acts .row=${r} .quietTab=${r.id !== cur} .onOpen=${(e, x) => this._activate(e, x)}></bx-inbox-acts>`}
    </li>`;
  }

  _rows(rows, key, cur, placeOf, head = '') {
    const wide = this._wide.has(key) || rows.length <= FOLD + 1;
    const shown = wide ? rows : rows.slice(0, FOLD);
    return html`<ul class="rows">${repeat(shown, (r) => r.id, (r) => this._row(r, cur, placeOf ? placeOf(r) : '', head))}</ul>
      ${wide ? nothing : html`<div class="more"><button class="quiet" data-more=${key} @click=${() => { this._wide = new Set([...this._wide, key]); }}>${plural(rows.length - FOLD, 'more', 'more')}</button></div>`}`;
  }

  _sourceHead(s) {
    const cap = this.store.capOf(s.source), muted = cap === 'quiet' || cap === 'off';
    const sel = { source: s.source };
    const path = s.tile && s.title !== s.tile ? s.tile : '';
    return html`<div class="sh" data-source=${s.source}>
      ${s.tile ? html`<bx-tile-icon tile=${s.tile} size="16"></bx-tile-icon>` : nothing}<span class="name">${s.title}</span>${path ? html`<span class="path">${path}</span>` : nothing}${this._mark(tileReach(s.tile, this._ts))}
      <span class=${`cnt ${s.unread ? 'on' : ''}`} title=${s.unread ? `${s.unread} unread` : plural(s.rows.length, 'notification', 'notifications')}>${s.unread || s.rows.length}</span>
      ${muted ? html`<span class="cnt" title="Muted: its notifications are kept here, quiet, and never pushed to your phone">muted</span>` : nothing}
      <span class="acts">
        ${s.unread ? html`<button class="quiet" data-read-source=${s.source} title=${`Mark everything from ${s.title} read`} @click=${() => this.store.change('read', sel)}><bx-icon name="check"></bx-icon>Read</button>` : nothing}
        <button class="quiet icon" data-mute=${s.source} title=${muted ? `Unmute ${s.title}: its notifications count and reach your phone again` : `Mute ${s.title}: keep its notifications here, quiet — no count, no popup, nothing pushed to your phone`}
          aria-label=${muted ? `Unmute ${s.title}` : `Mute ${s.title}`} @click=${() => this._mute(s.source, !muted)}><bx-icon name=${muted ? 'bell' : 'bell-slash'}></bx-icon></button>
        <button class="quiet icon" data-dismiss-source=${s.source} title=${`Dismiss everything from ${s.title}`} aria-label=${`Dismiss everything from ${s.title}`}
          @click=${() => this._change('dismiss', sel, `from ${s.title}`)}><bx-icon name="xmark"></bx-icon></button>
      </span></div>`;
  }

  _list(rows, cur) {
    const st = this.store;
    if (st.state === 'loading' || (st.state === 'idle')) {
      return html`<div class="skel" role="status" aria-label="Loading notifications"><ul class="rows">${[1, 2, 3, 4].map(() => html`<li class="row"><span class="open"><span class="g"></span><span class="t"></span><span class="b"></span><span></span><span></span></span></li>`)}</ul></div>`;
    }
    if (st.state === 'off' || st.state === 'error') return html`<div class="empty" role="status"><p>${st.state === 'off' ? st.why : `The inbox didn't load: ${st.why}`}</p></div>`;
    if (this._view === 'history') {
      const past = st.inbox.past();
      if (!past.length) return html`<div class="empty" role="status">${st.historyBusy ? html`<p>Loading…</p>` : html`<p>Nothing in History.</p><p>What you dismiss, what its source settles and what expires stays here for 30 days.</p>`}</div>`;
      return html`${this._rows(past, 'history', cur, (r) => sourceTitle(r.source, (t) => this._title(t)))}
        ${st.inbox.historyCursor ? html`<div class="more"><button class="quiet" data-history-more ?disabled=${st.historyBusy} @click=${() => st.loadHistory(true)}>Load older</button></div>` : nothing}`;
    }
    if (!rows.length) {
      const any = st.inbox.rows.size > 0;
      return html`<div class="empty" role="status" data-empty>${any ? html`<p>Nothing ${this._filter === 'all' ? 'here' : FILTER_WORDS[this._filter].toLowerCase()} ${this._source ? `from ${sourceTitle(this._source, (t) => this._title(t))}` : ''}.</p>
          <button class="quiet" @click=${() => { this._setFilter('all'); this._source = ''; }}>Show all</button>`
        : html`<p>No notifications.</p><p>What tiles, their agents and xbind send you lands here, and stays until you dismiss it.</p>`}</div>`;
    }
    const g = groupRows(rows, { titleOf: (t) => this._title(t) });
    return html`
      ${g.needs.length ? html`<section class="sec needs" data-section="needs">
        <div class="sh needs bx-needs-you"><span class="name">Needs you</span><span class="cnt on">${g.needs.length}</span></div>
        ${this._rows(g.needs, 'needs', cur, (r) => sourceTitle(r.source, (t) => this._title(t)))}</section>` : nothing}
      ${repeat(g.sources, (s) => s.source, (s) => html`<section class="sec" data-section=${s.source}>${this._sourceHead(s)}
        ${s.groups.map((grp) => html`${grp.key && grp.title !== s.title ? html`<div class="gh" data-group=${grp.key}><span class="name">${grp.title}</span>${grp.unread ? html`<span class="cnt">${grp.unread}</span>` : nothing}
            <button class="quiet" data-dismiss-group=${grp.key} title=${`Dismiss everything in ${grp.title}`} aria-label=${`Dismiss everything in ${grp.title}`}
              @click=${() => this._change('dismiss', { source: s.source, group: grp.key }, `in ${grp.title}`)}><bx-icon name="xmark"></bx-icon></button></div>` : nothing}
          ${this._rows(grp.rows, `${s.source}\n${grp.key}`, cur, null, tileReach(s.tile, this._ts) ? s.tile : '')}`)}</section>`)}`;
  }

  _bar(live, acts) {
    const srcs = sourcesOf(live, (t) => this._title(t));
    const n = { all: live.length, unread: live.filter((r) => r.state === 'unread').length, needs: live.filter((r) => r.needs).length, important: live.filter((r) => r.level === 'important').length };
    return html`<div class="bar">
      <span class="seg" role="group" aria-label="Show">${FILTERS.map((f) => html`<button data-filter=${f} aria-pressed=${this._filter === f ? 'true' : 'false'}
        @click=${() => this._setFilter(f)}>${FILTER_WORDS[f]}<span class="k">${n[f]}</span></button>`)}</span>
      <select aria-label="Source" data-source-filter @change=${(e) => { this._source = e.target.value; }}>
        <option value="" ?selected=${!this._source}>All sources</option>
        ${srcs.map((s) => html`<option value=${s.source} ?selected=${this._source === s.source}>${s.title}${s.unread ? ` (${s.unread})` : ''}</option>`)}
      </select>
      ${acts}
    </div>`;
  }

  render() {
    if (!this.open && !this.page) return nothing;
    void this._rev;
    const st = this.store, live = st.inbox.live(), c = st.inbox.counts;
    if (this._source && !live.some((r) => r.source === this._source)) this._source = '';
    const rows = this._view === 'history' ? [] : filterRows(live, { filter: this._filter, source: this._source });
    const filtered = this._filter !== 'all' || !!this._source;
    const shownIds = rows.map((r) => r.id);
    const cur = this._cur && (rows.some((r) => r.id === this._cur) || st.inbox.history.has(this._cur)) ? this._cur : (this._view === 'history' ? st.inbox.past()[0]?.id : rows[0]?.id) || '';
    const unreadShown = rows.some((r) => r.state === 'unread');
    const hist = this._view === 'history';
    // Read all and Dismiss all act on what is shown: in the header on a desktop, beside the filters on a phone
    const acts = hist || st.state !== 'ready' || !live.length ? nothing : html`<span class="acts">
        <button class="quiet" data-read-all ?disabled=${!unreadShown} title=${filtered ? 'Mark the notifications shown read' : 'Mark every notification read'}
          aria-label=${filtered ? 'Mark the notifications shown read' : 'Mark every notification read'}
          @click=${() => this.store.change('read', filtered ? { ids: shownIds.slice(0, 500) } : { all: true })}><bx-icon name="check"></bx-icon><span class="lbl">${filtered ? 'Read shown' : 'Read all'}</span></button>
        <button class="quiet" data-dismiss-all ?disabled=${!rows.length} title=${filtered ? 'Dismiss the notifications shown: they go to History' : 'Dismiss every notification: they go to History'}
          aria-label=${filtered ? 'Dismiss the notifications shown' : 'Dismiss every notification'}
          @click=${() => this._change('dismiss', filtered ? { ids: shownIds.slice(0, 500) } : { all: true })}><bx-icon name="xmark"></bx-icon><span class="lbl">${filtered ? 'Dismiss shown' : 'Dismiss all'}</span></button></span>`;
    return html`<div class="win" role=${this.page ? 'main' : 'dialog'} aria-label="Notifications" tabindex="-1" @keydown=${(e) => this._key(e)}>
      <header>
        ${hist ? html`<button class="quiet" data-back @click=${() => this._history(false)}><bx-icon name="arrow-left"></bx-icon>Inbox</button><h1>History</h1>`
          : html`<h1>Notifications</h1><span class="sum" data-sum>${c.unread ? `${c.unread} unread` : 'Nothing unread'}</span>`}
        <span class="grow"></span>${this.full ? nothing : acts}
        ${hist ? nothing : html`<button class="quiet" data-history @click=${() => this._history(true)} title="Dismissed, resolved and expired notifications, 30 days" aria-label="History"><bx-icon name="clock"></bx-icon><span class="lbl">History</span></button>`}
        <button class="quiet icon" data-settings title="Notification settings" aria-label="Notification settings" @click=${() => this._settings()}><bx-icon name="settings"></bx-icon></button>
        ${this.page ? html`<a class="home" href="/" title="Back to the workspace" aria-label="Workspace"><bx-icon name="arrow-left"></bx-icon><span class="lbl">Workspace</span></a>`
          : html`<button class="quiet icon x" data-close title="Close (Esc)" aria-label="Close notifications" @click=${() => this.close()}><bx-icon name="xmark"></bx-icon></button>`}
      </header>
      ${hist || st.state !== 'ready' || !live.length ? nothing : this._bar(live, this.full ? acts : nothing)}
      ${this._undo ? html`<div class="msg" role="status" data-undo><span>${this._undo.text}</span><button data-undo-btn @click=${() => this._undoIt()}>Undo</button></div>` : nothing}
      ${st.error ? html`<div class="msg bad" role="alert" data-error><bx-icon name="warning"></bx-icon><span>${st.error}</span></div>` : nothing}
      ${this._note ? html`<div class="msg note" role="status" data-note><bx-icon name="info"></bx-icon><span>${this._note.text}</span>
        <button class="quiet icon" data-note-close title="Close" aria-label="Close this line" @click=${() => { this._note = null; }}><bx-icon name="xmark"></bx-icon></button></div>` : nothing}
      <div class="list" tabindex="-1">${this._list(rows, cur)}</div>
    </div>`;
  }

  // the harness's handle (hack/ui-harness/passes/inbox.js): what the panel shows, and acting as a person would
  testApi() {
    const s = this, st = this.store;
    const rowOf = (r) => ({ id: r.id, title: r.title, body: r.body, state: r.state, level: r.level, needs: r.needs, source: r.source, group: r.group ? r.group.key : '', count: r.count, link: r.link });
    return {
      get view() { return s._view; },
      get filter() { return s._filter; },
      get source() { return s._source; },
      get state() { return st.state; },
      get counts() { return { ...st.inbox.counts }; },
      get seq() { return st.inbox.seq; },
      get calls() { return [...st.calls]; },
      get undo() { return s._undo ? s._undo.text : ''; },
      live: () => st.inbox.live().map(rowOf),
      history: () => st.inbox.past().map(rowOf),
      // what the list draws, in order: [{section, row}]
      // (mark: the row's tile is switched off or gone — "switched off", "deleted", "no longer here" — drawn on the row or its source's heading)
      drawn: () => [...s.renderRoot.querySelectorAll('.row .open')].map((a) => ({ id: a.dataset.id, section: a.closest('section')?.dataset.section ?? '', group: a.closest('.rows')?.previousElementSibling?.dataset?.group ?? '',
        mark: reachWords(reachOf(s._byId(a.dataset.id), s._ts)).mark,
        markShown: (a.querySelector('[data-gone]') || a.closest('section')?.querySelector('.sh [data-gone]'))?.textContent ?? '',
        // its buttons, as drawn (D423): their ids, the busy one, what the last press failed for
        acts: ((el) => (el ? { ids: [...el.renderRoot.querySelectorAll('[data-act]')].map((b) => b.dataset.act), busy: el.renderRoot.querySelector('.bx-working')?.dataset.act ?? '',
          why: el.renderRoot.querySelector('[data-act-why]')?.textContent ?? '' } : null))(a.closest('.row').querySelector('bx-inbox-acts')),
        did: a.querySelector('[data-did]')?.textContent ?? '',
        // where its push went wrong, as drawn (D393): [{kind: none | failed, text, title}]
        trail: [...a.querySelectorAll('[data-trail]')].map((m) => ({ kind: m.dataset.trail, text: m.textContent, title: m.title })) })),
      // what opening a row said instead of following its link ('' none)
      get note() { return s._note ? s._note.text : ''; },
      setFilter: (f) => { s._setFilter(f); return s.updateComplete; },
      setSource: (src) => { s._source = src; return s.updateComplete; },
      showHistory: (on = true) => { s._history(on); return s.updateComplete; },
      open: (id) => s._rowEl(id)?.click(),
      dismiss: (id) => { const r = s._byId(id); return r ? s._dismissRow(r, false) : null; },
      restore: (id) => s.store.change('restore', { ids: [id] }),
      sync: () => st.sync(),
    };
  }
}

if (!customElements.get('bx-inbox')) customElements.define('bx-inbox', BxInbox);

export { inboxStore } from '/vendor/inbox-client.js';
export { chipCssText } from '/vendor/inbox-css.js';
export { targetOf } from '/vendor/inbox-model.js';
