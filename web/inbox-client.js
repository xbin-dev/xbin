/**
 * inbox-client.js (/vendor/inbox-client.js) — the person's notification
 * inbox in a page (D347, docs/protocol/notifications.md): one store a
 * document, shared by the top bar's chip, the panel, the popups and the
 * settings section. It reads the live rows once (GET
 * /api/xbin/notifications?view=inbox), follows the `notifications` event
 * (its counts inline; rows it hasn't read: the sweep ?since=<seq>), sweeps
 * again after the event socket reconnects and when the page comes back in
 * view, and draws the person's own changes at once (inbox-model.js
 * reconciles every answer by seq). The person's own session only: the
 * page's fetch with its cookie — never a tile's credential.
 *
 *   inboxStore()             the page's store (created on first use)
 *     .start()               read and follow (once); → a promise, settled when the first read is in
 *     .state                 'idle' | 'loading' | 'ready' | 'off' (no inbox for this person here: why) | 'error'
 *     .inbox                 the Inbox (inbox-model.js): live rows, history, counts, seq
 *     .popups                the Popups (inbox-model.js); .standing() → {items, more}: what they draw now
 *     .holdPopups(on)        the pointer or the keyboard is on them: what is whole stays whole
 *     .putAway(row)          their ×: dismissed on the web, the send as it was seen
 *     .subscribe(cb)         cb(store) now and after every change → off
 *     .open(row)             the person opened it (POST /notifications/<id>/read, kept alive across a navigation): it ends a quiet one, another stands
 *     .act(row, action, text)  press a tile's button on it (POST /notifications/<id>/act, D423) → {ok, error?}
 *     .actsNow(row)          what this page knows of its press: {busy, why, count} | null (inbox-model.js actOf)
 *     .change(op, selector)  read | dismiss | restore, drawn first; → {ok, changed, ids, error?}
 *     .loadHistory(more)     a page of history (100), or the next one
 *     .prefs() / .setPrefs(p)  GET / PUT /notifications/prefs
 *     .chip()                {shown, unread, needsYou, important, label}: the top bar's chip; unread: how many stand on the web
 */
import { onEvent, onReconnect } from '/vendor/events-socket.js';
import { Inbox, Popups, needsYou, select, stands, saidThere } from '/vendor/inbox-model.js';
import { shownOf, setOracle, onLook, refresh } from '/vendor/inbox-seen.js';

const API = '/api/xbin/notifications';
const OFF = { 404: 'This xbind has no notification inbox.', 403: 'Notifications are a signed-in person\'s own: not in a view of someone else.', 503: 'The inbox is unavailable on this xbind right now (its store could not be opened).' };

const num = (v) => Number(v) || 0;
const plural = (n) => `${n} notification${n === 1 ? '' : 's'}`;
const getJSON = async (url, init) => {
  const r = await fetch(url, { credentials: 'same-origin', ...init });
  const body = await r.json().catch(() => null);
  return { ok: r.ok, status: r.status, body };
};
const post = (path, data, extra = {}) => getJSON(API + path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(data), ...extra });

class InboxStore {
  constructor() {
    this.inbox = new Inbox();
    this.popups = new Popups();
    this.state = 'idle';
    this.why = '';
    this.error = '';
    this.prefsV = null;
    this._subs = new Set();
    this._syncing = null;
    this._again = false;
    this._timer = 0;
    this._ended = 0; // the latest expiry xbind was asked about
    this._started = null;
    this._acts = new Map(); // row id → {busy, why, count}: this page's presses of its buttons
    this.calls = []; // the routes this page called, for the harness: [method path]
  }

  subscribe(cb) {
    this._subs.add(cb);
    try { cb(this); } catch (e) { console.error('inbox subscriber', e); }
    return () => this._subs.delete(cb);
  }

  _emit() {
    this._schedule();
    for (const cb of this._subs) { try { cb(this); } catch (e) { console.error('inbox subscriber', e); } }
  }

  _log(m, p) { this.calls.push(`${m} ${p}`); if (this.calls.length > 200) this.calls.shift(); }

  /** start(): read the live rows and follow them (once). */
  start() {
    if (this._started) return this._started;
    this._started = this._load();
    onEvent((e) => { if (e && e.type === 'notifications') this._event(e.data); });
    onReconnect(() => { if (this.state === 'ready') this.sync(); else if (this.state === 'error') this._load(); });
    document.addEventListener('visibilitychange', () => {
      this._hold(); // nobody sees the page: what comes meanwhile is whole when they are back
      if (document.visibilityState !== 'visible' || this.state !== 'ready') return;
      if (this._place()) this._emit();
      this.sync();
    });
    this._hold();
    // what is quiet of a place on screen is read there; of what stands, the pop-up is held back while its own place is
    setOracle((place) => (this.state === 'ready' ? select(this.inbox.live(), place).filter((r) => r.state === 'unread' && r.level === 'quiet') : []));
    onLook(() => { if (this._place()) this._emit(); });
    try { localStorage.removeItem('xbin-inbox-closed'); } catch { /* (what was closed in one browser alone, before D438) */ }
    return this._started;
  }

  async _load() {
    this.state = this.state === 'ready' ? 'ready' : 'loading';
    this._emit();
    let cursor = '', first = true;
    try {
      for (let i = 0; i < 5; i++) {
        const path = `?view=inbox&limit=500${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}`;
        this._log('GET', path);
        const a = await getJSON(API + path);
        if (!a.ok) {
          if (OFF[a.status]) { this.state = 'off'; this.why = OFF[a.status]; this._emit(); return; }
          throw new Error((a.body && a.body.error) || `HTTP ${a.status}`);
        }
        this.inbox.applyList(a.body, { first });
        first = false;
        cursor = a.body && a.body.cursor;
        if (!cursor) break;
      }
      this.state = 'ready';
      this.why = '';
      this._place();
      this._emit();
      if (this._again) this.sync();
    } catch (e) {
      this.state = 'error';
      this.why = String((e && e.message) || e);
      this._emit();
    }
  }

  _event(d) {
    if (this.state !== 'ready' && this.state !== 'loading') return;
    if (d && d.op === 'prefs' && this.prefsV) this.prefs();
    if (this.inbox.applyEvent(d)) this.sync(); else this._emit();
  }

  /** sync(): every row changed since the seq held (one at a time; a call meanwhile runs once more after). */
  async sync() {
    if (this.state === 'loading') { this._again = true; return; }
    if (this._syncing) { this._again = true; return this._syncing; }
    this._syncing = (async () => {
      do {
        this._again = false;
        let fresh = [];
        for (let i = 0; i < 20; i++) {
          const path = `?since=${this.inbox.seq}&limit=500`;
          this._log('GET', path);
          let a;
          try { a = await getJSON(API + path); } catch { break; }
          if (!a.ok) break;
          fresh = fresh.concat(this.inbox.applySweep(a.body).fresh);
          if (!a.body || !a.body.more) break;
        }
        this._place();
        for (const r of fresh) this.popups.arrive(r);
        if (fresh.length) refresh(); // a place on screen reads its new rows
        this._emit();
      } while (this._again);
    })();
    try { await this._syncing; } finally { this._syncing = null; }
  }

  // the rows whose own place is on screen now: no pop-up for them meanwhile (inbox-seen.js); true when they changed
  _place() {
    if (document.visibilityState !== 'visible') return false;
    const held = shownOf(this.inbox.live().filter(stands)), was = this.popups.held;
    this.popups.held = held;
    for (const r of this.inbox.live()) if (held.has(r.id) && saidThere(r)) this.putAway(r); // its place says the same: nothing is left to say
    return held.size !== was.size || [...held].some((id) => !was.has(id));
  }

  // the next thing that happens by itself: a whole pop-up becomes a line; a row's time is over (xbind ends it as it is asked)
  _schedule() {
    clearTimeout(this._endT);
    const end = Math.min(...this.inbox.live().map((r) => num(r.expires) * 1000 || Infinity).filter((t) => t > this._ended));
    if (Number.isFinite(end)) this._endT = setTimeout(() => { if (Date.now() >= end) { this._ended = end; this.sync(); } else this._schedule(); }, Math.min(864e5, Math.max(0, end - Date.now()) + 1000));
    clearTimeout(this._timer);
    const at = this.popups.next();
    if (at) this._timer = setTimeout(() => { this.popups.tick(); this._emit(); }, Math.max(50, at - Date.now() + 20));
  }

  /** standing(): the pop-ups as they are drawn now: {items: [{id, row, whole}], more}. */
  standing() { return this.state === 'ready' ? this.popups.shown(this.inbox.live()) : { items: [], more: 0 }; }

  _hold() { this.popups.hold(!!this._on || document.visibilityState !== 'visible'); this._schedule(); }
  holdPopups(on) { this._on = on; this._hold(); }

  putAway(row) { return this.change('dismiss', { ids: [row.id], seen: { [row.id]: row.count } }); }

  /** open(row): the person opened it, said at once (kept alive: the page may navigate). */
  async open(row) {
    if (!row || !row.id) return;
    if (this.inbox.local([row.id], 'read').length) this._emit();
    const path = `/${encodeURIComponent(row.id)}/read`;
    this._log('POST', path);
    try {
      const a = await getJSON(API + path, { method: 'POST', keepalive: true });
      if (a.ok && a.body) { if (a.body.row) this.inbox.put({ ...a.body.row, seq: a.body.row.seq }); this.inbox.applyCounts(a.body); }
      else this.inbox.revert([row.id]);
    } catch { /* navigated away, or offline: the next sweep says */ }
    this._emit();
  }

  actsNow(row) { return (row && this._acts.get(row.id)) || null; }

  /**
   * act(row, action, text): the person pressed a button of the row as it is
   * shown (its count) — xbind makes the call; → {ok}: it was done, or goes
   * on (the event says how it ended). A refusal's or failure's words stand
   * by the buttons until the next press, or a new send.
   */
  async act(row, action, text = '') {
    const { id, count } = row;
    if (this._acts.get(id)?.busy) return { ok: false, error: '' };
    this._acts.set(id, { busy: action, why: '', count });
    this._emit();
    this._log('POST', `/${id}/act`);
    let a;
    try { a = await post(`/${encodeURIComponent(id)}/act`, { action, count, ...(text ? { text } : {}) }); } catch { a = { ok: false, status: 0, body: null }; }
    const b = a.body || {};
    if (b.row) this.inbox.put(b.row);
    if (a.ok) this.inbox.applyCounts(b);
    const failed = a.ok && b.row?.acted?.state === 'failed';
    const why = a.ok ? '' : b.error || (a.status ? `That didn't go through (HTTP ${a.status}).` : 'xbin can\'t be reached.');
    if (why) this._acts.set(id, { busy: '', why, count }); else this._acts.delete(id);
    this._emit();
    return { ok: a.ok && !failed, error: why || (failed ? b.row.acted.why : '') };
  }

  /** change(op, selector): read | dismiss | restore the rows the selector names, drawn first. */
  async change(op, sel) {
    const pool = op === 'restore' ? this.inbox.past() : this.inbox.live();
    const ids = this.inbox.local(select(pool, sel).map((r) => r.id), op);
    this.error = '';
    this._emit();
    this._log('POST', `/${op}`);
    let a;
    try { a = await post(`/${op}`, sel); } catch (e) { a = { ok: false, body: { error: String((e && e.message) || e) } }; }
    if (!a.ok) {
      this.inbox.revert(ids);
      this.error = (a.body && a.body.error) || `That didn't go through (HTTP ${a.status}).`;
      this._emit();
      return { ok: false, ids, error: this.error };
    }
    this.inbox.applyCounts(a.body);
    this.sync();
    return { ok: true, ids, changed: a.body ? a.body.changed : 0 };
  }

  /** loadHistory(more): the history's first page (100 rows), or its next. */
  async loadHistory(more = false) {
    const cur = more ? this.inbox.historyCursor : '';
    if (more && !cur) return;
    const path = `?view=history&limit=100${cur ? `&cursor=${encodeURIComponent(cur)}` : ''}`;
    this._log('GET', path);
    this.historyBusy = true;
    this._emit();
    try {
      const a = await getJSON(API + path);
      if (a.ok) this.inbox.applyHistory(a.body, { first: !more });
      else this.error = (a.body && a.body.error) || `History didn't load (HTTP ${a.status}).`;
    } catch (e) { this.error = String((e && e.message) || e); }
    this.historyBusy = false;
    this._emit();
  }

  /** prefs(): GET /notifications/prefs → the view (null when it can't be read). */
  async prefs() {
    this._log('GET', '/prefs');
    const a = await getJSON(`${API}/prefs`).catch(() => null);
    if (a && a.ok) this.prefsV = a.body;
    this._emit();
    return a && a.ok ? a.body : null;
  }

  /** setPrefs(p): PUT /notifications/prefs (it replaces: sources, quietHours, phoneQuiet) → {ok, error?}. */
  async setPrefs(p) {
    this._log('PUT', '/prefs');
    const a = await getJSON(`${API}/prefs`, { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(p) }).catch((e) => ({ ok: false, body: { error: String(e) } }));
    if (a.ok) this.prefsV = a.body;
    this._emit();
    return a.ok ? { ok: true } : { ok: false, error: (a.body && a.body.error) || `HTTP ${a.status}` };
  }

  /** capOf(source): the person's cap for a source ('all' when none is set). */
  capOf(source) { return (this.prefsV && this.prefsV.sources && this.prefsV.sources[source]) || 'all'; }

  /** setCap(source, cap): one source's cap, the rest of the preferences kept. */
  async setCap(source, cap) {
    const p = this.prefsV || (await this.prefs());
    if (!p) return { ok: false, error: 'The preferences could not be read.' };
    const sources = { ...(p.sources || {}) };
    if (cap === 'all') delete sources[source]; else sources[source] = cap;
    return this.setPrefs({ sources, ...(p.quietHours ? { quietHours: p.quietHours } : {}), ...(p.phoneQuiet ? { phoneQuiet: p.phoneQuiet } : {}) });
  }

  /** chip(): what the top bar's chip shows — shown once the inbox is there for this person. */
  chip() {
    const c = this.inbox.counts, live = this.inbox.live(), need = needsYou(live);
    const label = `${c.web ? plural(c.web) : 'Notifications'}${need ? ', something needs you' : ''}`;
    return { shown: this.state === 'ready', unread: c.web, important: c.important, needsYou: need, label };
  }
}

let one = null;
/** inboxStore(): the page's one store. */
export function inboxStore() { return (one ??= new InboxStore()); }
