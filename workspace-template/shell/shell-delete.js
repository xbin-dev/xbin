/**
 * shell-delete.js — the shell's one hook for deleting a tile (D351): the
 * tile menu's Admin, Delete… opens xbind's dialog (/vendor/bx-tile-delete.js,
 * loaded when first asked for); after a delete the tile's card leaves every
 * screen — its place kept, so a restore brings it back where it was — and a
 * notice with Undo stands above the canvas for as long as the record does
 * (until the wipe, a restore, or the person dismisses it). Undo restores the
 * tile in place and re-applies every binding and grant the delete unbound
 * that the person may (xbind's offer says which; the rest are said as left
 * for a workspace admin), as the person, through the ordinary routes; what
 * couldn't be re-applied is said, row by row.
 *
 * What the shell knows was deleted (goneOf): the records GET /tiles/deleted
 * lists for this person (every one for a workspace admin, the tiles they
 * managed for anyone else; read once at load, again on the person's own
 * `deleted-tiles` events and after their own acts), and a tile that left
 * /components while this page was open (someone else deleted it). A path
 * a tile stands at again is never gone: the path is free at once.
 *
 * The acts are the person's own: a raw fetch with the page's session
 * (xbin.fetch would act as the shell tile, which xbind refuses). On an
 * xbind from before deletes (no /vendor/tile-delete-words.js, or the routes
 * answer 404) nothing is gone, no notice stands, and Delete… says in one
 * line that this xbind doesn't offer it yet.
 *
 *   followDeletes(shell) → stop        load the words and the records, follow events
 *   openDelete(shell, path)            the dialog for path
 *   goneOf(shell) → Set                paths no screen draws (deleted)
 *   deletedWords(shell, path) → ''|…   the route strip's words for a deleted tile
 *   deleteUpdated(shell)               after each render: the components seen
 *   deleteBar(shell)                   the notices, above the canvas
 *   deleteLayer(shell)                 the dialog, when open
 *   deleteTestApi(shell)               the harness's handle (bx-shell's testApi)
 */
import { html, nothing } from 'lit';
import { onEvent, onReconnect } from '/vendor/events-socket.js';

const WORDS = '/vendor/tile-delete-words.js';
const DIALOG = '/vendor/bx-tile-delete.js';
const DISMISSED = 'xbin-deleted-dismissed'; // this browser's dismissed notices (record ids)

const raw = (u, i) => fetch(u, { credentials: 'same-origin', ...i });
const post = (u, body) => raw(u, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });

function dismissed() {
  try { return new Set(JSON.parse(localStorage.getItem(DISMISSED) || '[]')); } catch { return new Set(); }
}
function dismiss(id) {
  try { localStorage.setItem(DISMISSED, JSON.stringify([...dismissed(), id].slice(-200))); } catch { /* storage refused: dismissed for this page */ }
}

const st = (s) => (s._deletes ??= { m: null, failed: false, records: [], seen: new Set(), comps: null, dialog: null, results: [], hidden: new Set(), busy: new Set() });

export function followDeletes(s) {
  const d = st(s);
  let stopped = false, timer = 0;
  const soon = () => { clearTimeout(timer); timer = setTimeout(() => loadRecords(s), 250); };
  import(WORDS).then((m) => { if (stopped) return; d.m = m; loadRecords(s); }, () => { d.failed = true; });
  const offs = [
    onEvent((e) => {
      if (e?.type === 'deleted-tiles') soon(); // admins' own socket: a delete, restore or wipe anywhere
      else if (e?.type === 'reload' && e.component && d.records.some((r) => r.tile === e.component)) soon();
    }),
    onReconnect(() => soon()),
  ];
  return () => { stopped = true; clearTimeout(timer); offs.forEach((f) => f()); };
}

async function loadRecords(s) {
  const d = st(s);
  if (!d.m) return;
  try {
    const a = await d.m.answer(await raw(d.m.routes.list));
    d.records = a.ok ? (a.data?.deleted ?? []) : []; // 403 / 404: none this person may see, or an older xbind
  } catch { /* offline: keep what is known */ }
  // a link landed on a tile before the records were in: its strip says now that it was deleted
  const miss = s._routeMissing, words = miss ? deletedWords(s, miss) : '';
  if (words && s._routeMsg?.some((m) => m.includes(miss))) s._routeMsg = s._routeMsg.map((m) => (m.includes(miss) && !m.includes(' was deleted ') ? words : m));
  s.requestUpdate();
}

// deleteUpdated(shell): every path /components listed while this page was open
export function deleteUpdated(s) {
  const d = st(s);
  if (!s._compsLoaded || d.comps === s._components) return;
  d.comps = s._components;
  for (const c of s._components ?? []) d.seen.add(c.path);
}

export function goneOf(s) {
  const d = st(s);
  if (!s._compsLoaded) return new Set();
  const here = new Set((s._components ?? []).map((c) => c.path));
  const out = new Set();
  for (const r of d.records) if (r.state !== 'failed' && !here.has(r.tile)) out.add(r.tile);
  for (const p of d.seen) if (!here.has(p)) out.add(p);
  return out;
}

const recordOf = (s, path) => st(s).records.find((r) => r.tile === path && r.state === 'deleted') ?? null;

// deletedWords(shell, path): the route strip's line for a link to a deleted tile ('' when the shell knows no record)
export function deletedWords(s, path) {
  const d = st(s), r = recordOf(s, path);
  if (!r || !d.m) return '';
  const by = d.m.byWords(r.by), on = d.m.dateWords(r.wipe?.at || r.wipesAt);
  return `The tile ${path} was deleted on ${d.m.dateWords(r.committed || r.at)} by ${by}. It can be restored in place until ${on}`
    + (s._isAdmin ? ': the admin console’s Deleted tiles.' : ', by a workspace admin or its managers: Deleted tiles, /xbin/deleted.');
}

export function openDelete(s, path) {
  const d = st(s);
  import(DIALOG).then(() => { d.dialog = { tile: path }; s.requestUpdate(); },
    () => s._pushToast(path, { level: 'warn', message: 'this xbind does not offer deleting tiles yet: update xbind' }, 8000));
}

function closed(s, e) {
  const d = st(s), ans = e.detail?.deleted;
  d.dialog = null;
  if (ans?.id) {
    // the card goes now; the record (and the notice) as xbind lists it
    d.records = [{ id: ans.id, tile: ans.tile, state: 'deleted', by: { user: s._myId || '', owner: !s._myId }, at: new Date().toISOString(),
      committed: new Date().toISOString(), wipesAt: ans.wipesAt, wipeNow: !!ans.wipeNow, unbound: ans.unbound }, ...d.records.filter((r) => r.id !== ans.id)];
    // a wipe asked at once begins in the delete (D352) and its record goes with it, often before
    // the list is read again: its notice ("wiped now", no Undo) stays from the answer until dismissed
    if (ans.wipeNow) d.wipedNow = [...(d.wipedNow ?? []).filter((r) => r.id !== ans.id), { ...d.records[0], state: 'wiping' }];
    if (s._menu?.tile === ans.tile) s._menu = null;
    loadRecords(s);
  }
  s.requestUpdate();
}

// the notices: this person's own deletes whose record stands (not dismissed here), and the results of an Undo
function notices(s) {
  const d = st(s);
  if (!d.m) return [];
  const gone = dismissed();
  const mine = (r) => (r.by?.user ? r.by.user === s._myId : !!r.by?.owner && !s._myId);
  const shown = (r) => !gone.has(r.id) && !d.hidden.has(r.id);
  const local = new Set((d.wipedNow ?? []).map((r) => r.id));
  const held = d.records.filter((r) => r.state === 'deleted' && mine(r) && shown(r) && !local.has(r.id));
  return [...held, ...(d.wipedNow ?? []).filter(shown)];
}

async function undo(s, rec) {
  const d = st(s), m = d.m;
  d.busy.add(rec.id);
  s.requestUpdate();
  let result;
  try {
    const a = await m.answer(await post(m.routes.restore(rec.id), {}));
    if (!a.ok) {
      result = { id: rec.id, tile: rec.tile, level: 'error', text: a.missing ? m.missingWords('restore') : `${rec.tile} wasn’t restored: ${a.error}`, fails: [] };
    } else {
      const rows = m.offerRows(a.data?.offer);
      const res = await m.reapply(rows, post);
      const byKey = new Map(rows.map((r) => [r.key, r]));
      const fails = res.filter((r) => !r.ok).map((r) => ({ row: byKey.get(r.key), error: r.error }));
      // what the person may not put back (xbind's verdict): an admin's, or no one's as things stand (its text says so)
      const admin = rows.filter((r) => r.kind === 'admin').map((r) => (r.of && !r.needsAdmin ? r.text : `Only a workspace admin puts this back: ${r.text}`));
      result = { id: rec.id, tile: rec.tile, level: fails.length || rows.some((r) => r.of) ? 'warn' : 'ok', text: `${m.restoredLine(a.data)} ${m.reapplySummary(rows, res)}.`, fails, admin };
      d.records = d.records.filter((r) => r.id !== rec.id);
      if (s._routeMsg?.some((m) => m.includes(rec.tile))) { // the strip a link to it raised: it stands again
        const left = s._routeMsg.filter((m) => !m.includes(rec.tile));
        s._routeMsg = left.length ? left : null;
      }
      s._load();
    }
  } catch {
    result = { id: rec.id, tile: rec.tile, level: 'error', text: 'xbind could not be reached: nothing was restored. Try again.', fails: [] };
  }
  d.busy.delete(rec.id);
  d.results = [...d.results.filter((r) => r.id !== rec.id), result];
  if (result.level === 'ok') setTimeout(() => { d.results = d.results.filter((r) => r !== result); s.requestUpdate(); }, 12000);
  loadRecords(s);
  s.requestUpdate();
}

const rowWords = (r) => (r.kind === 'grant' ? `${r.line.from} may use ${r.line.target} (${r.line.role})` : `${r.line.consumer} ${r.line.slot} → ${r.line.provider}`);

export function deleteBar(s) {
  const d = st(s), m = d.m;
  if (!m || s._firstRun) return nothing;
  const list = notices(s);
  if (!list.length && !d.results.length) return nothing;
  return html`${list.map((r) => {
    const line = m.deletedLine({ ...r, wipesAt: r.wipe?.at || r.wipesAt });
    const busy = d.busy.has(r.id);
    return html`<div class="orgbar delnote" role="status" data-deleted-notice=${r.tile}>
      <bx-icon class="ico" name="trash"></bx-icon>
      <span class="txt">${line.text}</span><span class="spacer"></span>
      ${line.undo ? html`<button class="act go" data-undo ?disabled=${busy} @click=${() => undo(s, r)}>${busy ? 'Restoring…' : 'Undo'}</button>` : nothing}
      <button class="act" data-dismiss title="hide this notice in this browser; the record stays until its wipe"
        @click=${() => { dismiss(r.id); d.hidden.add(r.id); s.requestUpdate(); }}>dismiss</button>
    </div>`;
  })}${d.results.map((r) => html`<div class="orgbar delnote ${r.level}" role=${r.level === 'ok' ? 'status' : 'alert'} data-restored=${r.tile}>
      <bx-icon class="ico" name=${r.level === 'ok' ? 'ok' : r.level === 'warn' ? 'warning' : 'error'}></bx-icon>
      <span class="txt"><div>${r.text}</div>${(r.fails ?? []).map((f) => html`<div class="sub" data-reapply-failed>${rowWords(f.row)}: ${f.error}</div>`)}${
        (r.admin ?? []).map((a) => html`<div class="sub" data-left-for-admin>${a}</div>`)}</span>
      <span class="spacer"></span>
      <button class="act" @click=${() => { d.results = d.results.filter((x) => x !== r); s.requestUpdate(); }}>dismiss</button>
    </div>`)}`;
}

export function deleteLayer(s) {
  const d = st(s);
  if (!d.dialog) return nothing;
  return html`<bx-tile-delete .tile=${d.dialog.tile} .admin=${!!s._isAdmin} .fetcher=${raw}
    @bx-tile-delete-close=${(e) => closed(s, e)}></bx-tile-delete>`;
}

export function deleteTestApi(s) {
  const d = () => st(s);
  return {
    openDelete: (path) => openDelete(s, path),
    deleteDialog: () => s.renderRoot.querySelector('bx-tile-delete')?.testApi() ?? null,
    get deleteNotices() { return notices(s).map((r) => r.tile); },
    get goneTiles() { return [...goneOf(s)]; },
    get deletedRecords() { return d().records; },
    reloadDeleted: () => loadRecords(s),
  };
}
