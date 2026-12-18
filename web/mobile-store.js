/**
 * mobile-store.js — the mobile screens a person reads and writes (D348):
 * the /xbin/mobile page's store, and the org half every host shares.
 *
 * Writes keep docs/protocol/workspace.md §Mobile screens (mobile-screens.js
 * holds the rules): a person's mobile screen in the layout pref, read-
 * modify-write — each save reads the pref again and puts back only the
 * screens this page changed, every other field as the other writer left it
 * (the shell, the app, another tab), with X-Prefs-Writer so the page skips
 * its own `prefs` events; an org's through PUT /screens/org (D55: a draft,
 * published naming the revision it was based on; name and emoji meta-only,
 * the org's admins'). Drafts persist in the person's mobileDrafts pref, never
 * under the layout's drafts.org.
 *
 *   orgView(os, draft, me)   an org mobile screen as the editor's data.org
 *   orgPublish(os, draft, force) / orgMetaPut(os, patch) / orgDelete(os) / orgShare(screen, org) → {ok, message, body?}
 *   readDrafts(fetcher) / writeDraft(id, draft, fetcher, writer)   the mobileDrafts pref
 *   readDeleted(fetcher)      GET /tiles/deleted's records ([] for anyone it gives none)
 *   class MobileStore         the page's: load(), subscribe(fn), and the ops the editor takes
 */
import { DRAFTS_PREF, isMobileScreen, putMobile, dropMobile, homeScreen, mobileOf, newMobileScreen, withMeta, draftsOf, withDraftEntry, mobileCopy, withCards, cardsOf } from './mobile-screens.js';

const uid = () => Math.random().toString(36).slice(2, 9);
const J = { 'Content-Type': 'application/json' };
const errOf = async (r, what) => { const d = await r.json().catch(() => ({})); return d.error || `${what} failed (${r.status})`; };

// ---- an org's mobile screens (D55's draft and publish) ----

/** orgView(os, draft, me) → {org, rev, updatedBy, updatedAt, canEdit, canMeta, draft, newer} for the editor. */
export function orgView(os, draft, { admin = false, adminOrgs = [] } = {}) {
  return { org: os.org, rev: os.rev ?? 1, updatedBy: os.updatedBy, updatedAt: os.updatedAt, canEdit: !!os.canEdit,
    canMeta: !!admin || adminOrgs.includes(os.org), draft: draft ? { baseRev: draft.baseRev, dirty: !!draft.dirty } : null,
    newer: !!draft && (os.rev ?? 1) > draft.baseRev };
}
/** orgScreenOf(os, draft) → the screen the editor shows: the draft's tiles over the org's. */
export const orgScreenOf = (os, draft) => (draft ? { ...os, tiles: draft.tiles, ...(draft.arrange ? { arrange: draft.arrange } : {}) } : os);

async function put(body) {
  try {
    const r = await fetch('/api/xbin/screens/org', { method: 'PUT', headers: J, body: JSON.stringify(body) });
    const d = await r.json().catch(() => ({}));
    if (r.status === 409) return { ok: false, conflict: true, body: d, message: `rev ${d.rev} was saved by someone else first` };
    if (!r.ok) return { ok: false, message: d.error || `save failed (${r.status})` };
    return { ok: true, body: d };
  } catch { return { ok: false, message: 'offline: try again' }; }
}
/** orgPublish(os, draft, force) — Save and update for everyone: the draft's tiles, naming its base revision. */
export const orgPublish = (os, d, force = false) => put({ id: os.id, org: os.org, tiles: d.tiles, ...(d.arrange ? { arrange: d.arrange } : {}), rev: d.baseRev, force });
/** orgMetaPut(os, {name?, icon?}) — meta-only (an org admin's; never a revision). */
export const orgMetaPut = (os, patch) => put({ id: os.id, org: os.org, ...patch });
/** orgShare(screen, org) — a new org mobile screen from a person's (an org admin's). */
export const orgShare = (s, org) => put({ org, name: s.name, ...(s.icon ? { icon: s.icon } : {}), mode: 'mobile', tiles: s.tiles ?? [], arrange: s.arrange ?? { mobile: { v: 1 } } });
/** orgDelete(os) — gone for every member (an org admin's). */
export async function orgDelete(os) {
  try {
    const r = await fetch('/api/xbin/screens/org', { method: 'DELETE', headers: J, body: JSON.stringify({ id: os.id, org: os.org }) });
    return r.ok ? { ok: true } : { ok: false, message: await errOf(r, 'delete') };
  } catch { return { ok: false, message: 'offline: try again' }; }
}

// ---- the mobileDrafts pref ----
/** readDrafts(fetcher) → {<id>: {tiles, arrange?, baseRev, dirty: true}} (a kept draft is a dirty one). */
export async function readDrafts(fetcher = fetch) {
  try {
    const r = await fetcher(`/api/xbin/prefs/${DRAFTS_PREF}`);
    if (!r?.ok) return {};
    return Object.fromEntries(Object.entries(draftsOf(await r.json())).map(([id, d]) => [id, { ...d, dirty: true }]));
  } catch { return {}; }
}
/** writeDraft(id, draft|null, fetcher, writer) — that draft kept (or dropped), the person's others as they are. */
export async function writeDraft(id, d, fetcher = fetch, writer = '') {
  try {
    const r = await fetcher(`/api/xbin/prefs/${DRAFTS_PREF}`);
    const cur = r?.ok ? await r.json() : null;
    await fetcher(`/api/xbin/prefs/${DRAFTS_PREF}`, { method: 'PUT', headers: { ...J, ...(writer ? { 'X-Prefs-Writer': writer } : {}) },
      body: JSON.stringify(withDraftEntry(cur, id, d && d.dirty ? d : null)) });
  } catch { /* the draft stays in this tab; the next change writes it again */ }
}

// ---- deleted tiles (D351) ----
/**
 * readDeleted(fetcher) → GET /tiles/deleted's records: a card whose tile is
 * no longer a component says when it was deleted and until when it can be
 * restored. Only a workspace admin (every record) and the people recorded
 * as a tile's managers get any; anyone else an empty list or 403, an xbind
 * from before it 404/405 — all of them [].
 */
export async function readDeleted(fetcher = fetch) {
  try {
    const r = await fetcher('/api/xbin/tiles/deleted', { credentials: 'same-origin' });
    if (!r?.ok) return [];
    const d = await r.json();
    return Array.isArray(d?.deleted) ? d.deleted : [];
  } catch { return []; }
}

// ---- the page's store ----
export class MobileStore {
  constructor() {
    this.layout = null; this.components = []; this.status = {}; this.building = {}; this.org = []; this.def = null; this.who = null;
    this.deleted = []; this._goneKey = '';
    this.drafts = {}; this.loaded = false; this.error = '';
    this._subs = new Set(); this._pending = new Map(); this._writer = `mobile-${uid()}`; this._saveTimer = 0; this._busy = () => false;
    this.onTileReload = null;
  }
  subscribe(fn) { this._subs.add(fn); return () => this._subs.delete(fn); }
  _changed() { for (const f of this._subs) { try { f(); } catch (e) { console.error(e); } } }
  /** busyWhen(fn): fn() true while an edit is under way here (a drag): another client's write waits for it. */
  busyWhen(fn) { this._busy = fn; }

  get screens() { return mobileOf(this.layout); }
  get webScreens() { return (this.layout?.screens ?? []).filter((s) => !isMobileScreen(s)); }
  get recent() { return Array.isArray(this.layout?.recent) ? this.layout.recent : []; }
  get adminOrgs() { return (this.who?.orgs ?? []).filter((o) => o.admin).map((o) => o.id); }
  compOf = (p) => this.components.find((c) => c.path === p) ?? null;

  async load() {
    await Promise.all([this._who(), this._components(), this._screens(), this._layout(), this._status(), readDrafts().then((d) => { this.drafts = d; })]);
    this.loaded = true;
    this._changed();
    this._gone();
    if (!this._off) this._follow();
  }
  // the deleted records, read only while a screen holds a tile that is no longer a component — again when that set
  // changes, or (force) when a tile was deleted or restored
  async _gone(force = false) {
    const have = new Set(this.components.map((c) => c.path));
    const tiles = [...this.screens, ...this.org, ...Object.values(this.drafts)].flatMap((s) => (Array.isArray(s?.tiles) ? s.tiles : []));
    const key = [...new Set(tiles.map((t) => t?.path).filter((p) => p && !have.has(p)))].sort().join('\n');
    if (key === this._goneKey && !force) return;
    this._goneKey = key;
    const list = key ? await readDeleted() : [];
    if (key !== this._goneKey) return; // asked again since
    this.deleted = list;
    this._changed();
  }
  async _get(url) { try { const r = await fetch(url); return r.ok ? await r.json() : null; } catch { return null; } }
  async _who() { this.who = await this._get('/api/xbin/whoami'); }
  async _components() { const c = await this._get('/api/xbin/components'); if (Array.isArray(c)) this.components = c; this.building = Object.fromEntries(this.components.filter((x) => x.backend?.state === 'building' || x.backend?.state === 'starting').map((x) => [x.path, x.backend.state === 'building' ? 'compile' : 'starting'])); }
  async _screens() { const d = await this._get('/api/xbin/screens'); if (d) { this.org = Array.isArray(d.orgMobile) ? d.orgMobile : []; this.def = d.default ?? null; } }
  async _layout() {
    try {
      const r = await fetch('/api/xbin/prefs/layout', { headers: { 'X-Prefs-Writer': this._writer } }); // (who reads: D363)
      if (r.ok) this.layout = await r.json();
      else if (r.status === 404) this.layout = {};
      else this.error = await errOf(r, 'reading your screens');
    } catch { this.error = 'offline: reload to try again'; }
  }
  async _status() { const d = await this._get('/api/xbin/tile-report'); if (d?.statuses) this.status = d.statuses; }

  async _follow() {
    const { onEvent, onReconnect } = await import('/vendor/events-socket.js');
    const later = (fn) => { clearTimeout(this._waitT); this._waitT = setTimeout(fn, 1000); };
    const layout = () => { if (this._busy() || this._pending.size || this._saveTimer) { later(layout); return; } this._layout().then(() => this._changed()); };
    this._off = onEvent((e) => {
      if (e.type === 'prefs' && e.component === 'root' && e.data?.writer !== this._writer) {
        if (e.data?.key === 'layout') layout();
        if (e.data?.key === DRAFTS_PREF) readDrafts().then((d) => { this.drafts = { ...d, ...Object.fromEntries(Object.entries(this.drafts).filter(([, x]) => x.held)) }; this._changed(); });
      }
      if (e.type === 'users') Promise.all([this._who(), this._screens()]).then(() => this._changed());
      // (a card is reloaded once the tiles are read again: a lifecycle change's reload never loads a frame of a tile switched off)
      if (e.type === 'reload' || e.type === 'grants') this._components().then(() => { this._changed(); this._gone(); if (e.type === 'reload' && e.component) this.onTileReload?.(e.component); });
      if (e.type === 'deleted-tiles') this._components().then(() => { this._changed(); this._gone(true); }); // (an admin's: a tile deleted or restored)
      if (e.type === 'status' && e.component && !e.data?.transient) {
        const d = e.data || {}, next = { ...this.status };
        if ((!d.level || d.level === 'ok') && !d.message) delete next[e.component]; else next[e.component] = { level: d.level, message: d.message || '' };
        this.status = next; this._changed();
      }
      if (['build-start', 'backend-starting', 'build-ok', 'build-error'].includes(e.type) && e.component) {
        const next = { ...this.building };
        if (e.type === 'build-start') next[e.component] = 'compile'; else if (e.type === 'backend-starting') next[e.component] = 'starting'; else delete next[e.component];
        this.building = next; this._changed();
      }
    });
    onReconnect(() => this.load());
  }

  // ---- a person's mobile screens: the layout pref, read-modify-write ----
  _home() { return homeScreen(uid(), this.def, new Set(this.components.map((c) => c.path))); }
  _put(screen) {
    this.layout = putMobile(this.layout ?? {}, screen, () => this._home());
    this._pending.set(screen.id, 'put');
    this._save();
  }
  _save() { clearTimeout(this._saveTimer); this._saveTimer = setTimeout(() => this.flush(), 400); this._changed(); }
  /** flush() — the pending changes written now (→ the request). */
  async flush() {
    clearTimeout(this._saveTimer); this._saveTimer = 0;
    if (!this._pending.size) return;
    const pending = this._pending; this._pending = new Map();
    try {
      const r = await fetch('/api/xbin/prefs/layout', { headers: { 'X-Prefs-Writer': this._writer } }); // (read fresh, saying who reads: D363)
      let fresh = r.ok ? await r.json() : {};
      if (!fresh || typeof fresh !== 'object' || Array.isArray(fresh)) fresh = {};
      for (const [id, op] of pending) {
        const mine = this.screens.find((s) => s.id === id);
        fresh = op === 'drop' || !mine ? dropMobile(fresh, id) : putMobile(fresh, mine, () => this._home());
      }
      const w = await fetch('/api/xbin/prefs/layout', { method: 'PUT', headers: { ...J, 'X-Prefs-Writer': this._writer }, body: JSON.stringify(fresh) });
      if (!w.ok) throw new Error(await errOf(w, 'saving'));
      this.layout = fresh; this.error = '';
    } catch (e) {
      for (const [id, op] of pending) if (!this._pending.has(id)) this._pending.set(id, op); // kept for the next try
      this.error = String(e?.message ?? e);
    }
    this._changed();
  }

  /** create({name, icon?, cards?}) → the new screen's id. */
  create(opts) { const s = newMobileScreen({ id: uid(), ...opts }); this._put(s); return s.id; }
  /** copyWeb(id) → a mobile copy of a web screen of the layout (its tiles top to bottom, left to right). */
  copyWeb(id) {
    const w = this.webScreens.find((s) => s.id === id);
    if (!w) return '';
    const paths = [...(w.tiles ?? [])].filter((t) => t?.path).sort((a, b) => (!!a.float - !!b.float) || (a.y ?? 0) - (b.y ?? 0) || (a.x ?? 0) - (b.x ?? 0)).map((t) => t.path);
    const s = mobileCopy(w, { id: uid(), paths, compOf: this.compOf });
    this._put(s);
    return s.id;
  }

  // ---- the editor's data and ops for one screen (personal or org) ----
  view(id) {
    const own = this.screens.find((s) => s.id === id);
    const common = { components: this.components, status: this.status, building: this.building, recent: this.recent, deleted: this.deleted,
      whoLabel: (u) => (!u ? 'someone' : u === this.who?.id ? 'you' : u) };
    if (own) return { data: { ...common, screen: own, kind: 'personal', adminOrgs: this.adminOrgs }, ops: this._personalOps(id) };
    const os = this.org.find((s) => s.id === id);
    if (!os) return null;
    const d = this.drafts[id];
    return { data: { ...common, screen: orgScreenOf(os, d), kind: 'org', org: orgView(os, d, { admin: !!this.who?.admin, adminOrgs: this.adminOrgs }), adminOrgs: [] }, ops: this._orgOps(id) };
  }
  _personalOps(id) {
    const cur = () => this.screens.find((s) => s.id === id);
    return {
      edit: (fn) => { const s = cur(); if (s) this._put(fn(s)); },
      meta: async (patch) => { const s = cur(); if (!s) return { ok: false }; const n = withMeta(s, patch); if (n === s && patch.icon !== undefined) return { ok: false, message: 'One emoji, or nothing.' }; this._put(n); return { ok: true }; },
      remove: async () => { this.layout = dropMobile(this.layout, id); this._pending.set(id, 'drop'); this._save(); await this.flush(); return { ok: !this.error, message: this.error }; },
      share: async (org) => { const s = cur(); const r = await orgShare(s, org); if (r.ok) { await this._screens(); this._changed(); return { ok: true, message: `Shared with ${org}.` }; } return r; },
    };
  }
  _orgOps(id) {
    const os = () => this.org.find((s) => s.id === id);
    const keep = (d) => { this.drafts = { ...this.drafts, [id]: d }; clearTimeout(this._draftT); this._draftT = setTimeout(() => writeDraft(id, this.drafts[id] ?? null, fetch, this._writer), 400); this._changed(); };
    const drop = () => { const { [id]: _, ...rest } = this.drafts; this.drafts = rest; writeDraft(id, null, fetch, this._writer); this._changed(); };
    return {
      edit: (fn) => { const o = os(), d = this.drafts[id]; if (!o || !d) return; const n = fn(orgScreenOf(o, d)); keep({ ...d, tiles: n.tiles, held: true, dirty: true }); },
      meta: async (patch) => { const o = os(); const r = await orgMetaPut(o, patch); if (r.ok) { await this._screens(); this._changed(); } return r; },
      remove: async () => { const r = await orgDelete(os()); if (r.ok) { drop(); await this._screens(); this._changed(); } return r; },
      enterDraft: () => { const o = os(); if (!o?.canEdit || this.drafts[id]) return; this.drafts = { ...this.drafts, [id]: { tiles: withCards(o, cardsOf(o, this.compOf)).tiles, baseRev: o.rev ?? 1, dirty: false, held: true } }; this._changed(); },
      discardDraft: () => drop(),
      publish: async (force = false) => {
        const o = os(), d = this.drafts[id];
        if (!o || !d) return { ok: false };
        const r = await orgPublish(o, d, force);
        if (r.ok) { drop(); await this._screens(); this._changed(); return { ok: true, message: `Saved: everyone in ${o.org} sees rev ${r.body.rev}.` }; }
        if (r.conflict) { await this._screens(); this._changed(); }
        return r;
      },
      copy: async () => { const o = os(); if (!o) return { ok: false }; const nid = this.create({ name: `${o.name} (copy)`, icon: o.icon, cards: cardsOf(orgScreenOf(o, this.drafts[id]), this.compOf) }); this.onOpen?.(nid); return { ok: true }; },
    };
  }
}
