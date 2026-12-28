/**
 * mobile-screens.js — the xbin app's mobile screens as every writer keeps
 * them (D348; docs/protocol/workspace.md §Mobile screens): the shape of one,
 * its cards' order and sizes, a mobile copy of a web screen, and the layout
 * pref's rules, and what a card of a tile that is switched off or no longer
 * in the workspace says (D351). Pure — no DOM, no fetch — so hack/mobile-screens.test.mjs
 * runs it under node beside the frozen v0.3.79 shell. Used by the editor
 * (/vendor/bx-mobile-screen.js), the /xbin/mobile page's store and, by a
 * dynamic import, the scaffold's shell (shell/shell-mobile.js).
 *
 * A mobile screen, in the layout pref's `screens` (a person's) or an org's
 * (GET /screens → orgMobile):
 *   {id, name, icon?, mode: "mobile", parked: true,
 *    tiles: [{path, x, y, w, h, mobile: {i, span, rows}}], arrange: {mobile: {v: 1}}}
 * Membership is `tiles`; order and size each entry's `mobile` (i from 0, in
 * order; span 1–12 columns; rows 1–8 or "auto"); x/y/w/h a canvas place,
 * two to a row in card order, so a client that reads the screen as a canvas
 * (an app from before the mobile screens) shows the cards in the same order.
 * A tile without `mobile` follows the ordered ones at its default size.
 *
 * The layout pref's rules (each one a check in writerProblems below):
 *   - per-screen fields only: nothing of a mobile screen at the top level;
 *   - parked: true on every mobile screen, and `active` never names one;
 *   - never a layout of mobile screens alone: the first one written to a
 *     layout without a web screen gets a web Home before it;
 *   - filed in a folder as #mobile:<id>, never #screen:<id>;
 *   - an org mobile screen's draft never under the layout's drafts.org (a
 *     shell forks those into web screens): drafts live in their own pref,
 *     `mobileDrafts` {v: 1, org: {<id>: {tiles, arrange?, baseRev}}}.
 */
import { GRID, validSpan, validRows } from './xb/card-grid.js';
import { dateWords } from './tile-delete-words.js'; // (the dates every surface of a delete says: "Wed 23 Dec 2026")

export const MOBILE = 'mobile';
export const DRAFTS_PREF = 'mobileDrafts';
export const isMobileScreen = (s) => s?.mode === MOBILE;
export const mobileItem = (id) => `#mobile:${id}`;
// what a shell before D348 writes back of the layout: anything else at the top level is lost on its next save
export const LAYOUT_KEYS = Object.freeze(['screens', 'active', 'side', 'tabOrder', 'hiddenOrg', 'recent', 'drafts']);

// a canvas place, two to a row (the shell's DEF_W × DEF_H)
const PLACE_W = 576, PLACE_H = 384;
const clamp = (v, lo, hi) => Math.max(lo, Math.min(hi, v));

// ---- the screen's emoji: the rule of shell/modes.js screenIcon and broker ValidScreenIcon ----
export const SCREEN_ICON_MAX = 32;
const ICON_PART = '\\p{Extended_Pictographic}[\\uFE0E\\uFE0F]?[\\u{1F3FB}-\\u{1F3FF}]?(?:[\\u{E0020}-\\u{E007E}]+\\u{E007F})?'; // theme-ok: code points of the emoji rule (skin tones, tags), never an emoji in the UI
const ICON_RE = new RegExp(`^(?:\\p{Regional_Indicator}{2}|[#*0-9]\\uFE0F?\\u20E3|${ICON_PART}(?:\\u200D${ICON_PART})*)$`, 'u');
/** validIcon(v) → v when it is one emoji (≤ 32 bytes), else ''. */
export const validIcon = (v) => (typeof v === 'string' && v !== '' && new TextEncoder().encode(v).length <= SCREEN_ICON_MAX && ICON_RE.test(v) ? v : '');
/** screenIcon(screen) → its emoji, or '' (none, or a value that isn't one emoji). */
export const screenIcon = (s) => validIcon(s?.icon);
/**
 * iconText(emoji) → how the chrome writes it, for the one-colour font it draws emoji in (--bx-emoji-font): without
 * U+FE0F, which has a browser take the system's colour font instead, and without a skin tone, which that font draws
 * alike. A flag that U+FE0F is part of keeps it: flags are the system's (hack/emoji-font.py).
 */
export const iconText = (e) => (/^[\u{1F3F3}\u{1F3F4}]\uFE0F?\u200D/u.test(e) ? e : String(e ?? '').replace(/[\uFE0E\uFE0F\u{1F3FB}-\u{1F3FF}]/gu, '')); // theme-ok: code points (flags, skin tones), never an emoji in the UI

/** cleanName(v) → a screen name: trimmed, control characters out, at most 80 characters. */
export const cleanName = (v) => String(v ?? '').replace(/[\u0000-\u001f\u007f]/g, '').trim().slice(0, 80);

// ---- a tile's card: its size, and the range a person may set ----

/** defaultCard(component) → the size a tile's card starts at: the manifest's proposal (mobile.card), else 2×3 for a tile with native code, 2×2 (the default card) without. */
export function defaultCard(c) {
  const k = c?.mobile?.card;
  if (k && validSpan(k.span) && validRows(k.rows)) return { span: k.span, rows: k.rows };
  return c?.native ? { span: 2, rows: 3 } : { span: 2, rows: 2 };
}

/**
 * cardRange(component) → {minSpan, maxSpan, minRows, maxRows, auto, onlyAuto}:
 * what the tile's manifest lets a person set (mobile.card min/max; none:
 * 1–12 columns, 1–8 rows or "auto"). auto: "auto" rows are allowed;
 * onlyAuto: they are the only rows allowed (min.rows "auto").
 */
export function cardRange(c) {
  const k = c?.mobile?.card ?? null, min = k?.min ?? null, max = k?.max ?? null;
  const minSpan = validSpan(min?.span) ?? 1, maxSpan = Math.max(minSpan, validSpan(max?.span) ?? GRID.maxSpan);
  const onlyAuto = min?.rows === 'auto';
  const minRows = typeof validRows(min?.rows) === 'number' ? min.rows : 1;
  const maxRows = Math.max(minRows, typeof validRows(max?.rows) === 'number' ? max.rows : GRID.maxRows);
  return { minSpan, maxSpan, minRows, maxRows, auto: onlyAuto || !max || max.rows === 'auto' || max.rows == null, onlyAuto };
}

/** clampCard({span, rows}, range) → the size within the range ("auto" kept only where allowed). */
export function clampCard(card, range) {
  const span = clamp(validSpan(card?.span) ?? range.minSpan, range.minSpan, range.maxSpan);
  if (range.onlyAuto) return { span, rows: 'auto' };
  if (card?.rows === 'auto') return { span, rows: range.auto ? 'auto' : range.maxRows };
  return { span, rows: clamp(validRows(card?.rows) ?? range.minRows, range.minRows, range.maxRows) };
}

// ---- a card's tile: listed, switched off, or no longer in the workspace (D351) ----

/** switchedOff(component) → 'disabled' | 'hidden' | '': a switched-off tile leaves every listing and draws no card; a screen keeps its place. */
export const switchedOff = (c) => (c?.state === 'disabled' || c?.state === 'hidden' ? c.state : '');
/** pickable(component) → a tile picker lists it: a tile (not root, not a template), neither offloaded nor switched off (the shell's Open tile rule). */
export const pickable = (c) => !!c?.path && c.path !== 'root' && !c.template && c.state !== 'offloaded' && c.state !== 'offloaded-full' && !switchedOff(c);

/**
 * pickRows({components, tiles, recent, q}) → [{path, title, dir, on, recent}]:
 * the editor's own tile picker (mobile-picker.js) — the recently opened
 * tiles not on the screen (five at most), then every other pickable one by
 * what it calls itself; on: its card is on the screen (tiles); q filters by
 * title and path.
 */
export function pickRows({ components, tiles, recent, q } = {}) {
  const comps = (Array.isArray(components) ? components : []).filter(pickable);
  const by = new Map(comps.map((c) => [c.path, c]));
  const on = new Set((Array.isArray(tiles) ? tiles : []).map((t) => t?.path));
  const base = (p) => p.slice(p.lastIndexOf('/') + 1), dir = (p) => (p.includes('/') ? p.slice(0, p.lastIndexOf('/')) : '');
  const title = (p) => by.get(p)?.title || base(p);
  const rec = (Array.isArray(recent) ? recent : []).filter((p) => by.has(p) && !on.has(p)).slice(0, 5);
  const rest = comps.filter((c) => !rec.includes(c.path)).sort((a, b) => title(a.path).localeCompare(title(b.path)));
  const rows = [...rec.map((p) => ({ path: p, recent: true })), ...rest.map((c) => ({ path: c.path, recent: false }))]
    .map((r) => ({ ...r, title: title(r.path), dir: dir(r.path), on: on.has(r.path) }));
  const k = String(q ?? '').trim().toLowerCase();
  return k ? rows.filter((r) => `${r.title} ${r.path}`.toLowerCase().includes(k)) : rows;
}

/**
 * deletedRecord(records, path) → the newest record of GET /tiles/deleted
 * for path whose tile is held (state "deleted"), or null. Only workspace
 * admins and the people recorded as the tile's managers get records; an
 * older xbind none.
 */
export function deletedRecord(records, path) {
  let best = null;
  for (const r of Array.isArray(records) ? records : []) {
    if (r?.tile !== path || r.state !== 'deleted') continue;
    if (!best || Date.parse(r.at) > Date.parse(best.at)) best = r;
  }
  return best;
}

/**
 * cardKind(component, record) → what a card of the tile is:
 *   {kind: 'tile'}                       listed: a live card or the default card
 *   {kind: 'off', state}                 switched off (disabled | hidden): a static card, never a frame
 *   {kind: 'gone', at?, wipesAt?, wiping?}  no longer a component (deleted, or not readable by
 *                                        this person); from its deleted record where one is
 *                                        known: when the delete committed, when its wipe is due
 *                                        (and whether it runs now: no restore then)
 */
export function cardKind(comp, rec = null) {
  if (comp) { const st = switchedOff(comp); return st ? { kind: 'off', state: st } : { kind: 'tile' }; }
  if (!rec) return { kind: 'gone' };
  return { kind: 'gone', at: rec.committed || rec.at || '', wipesAt: rec.wipe?.at || rec.wipesAt || '', wiping: rec.wipe?.state === 'wiping' };
}

/**
 * cardWords(kind) → {head, rest, line}: what a card that draws no tile says
 * — head (drawn strong), then rest (its own punctuation first); line the
 * two as one sentence. All '' for a listed tile's.
 */
export function cardWords(k) {
  const w = (head, rest) => ({ head, rest, line: head + rest });
  if (k?.kind === 'off') return w(`Switched off (${k.state})`, ': an admin enables it again in the admin console. Its terminals and agent sessions keep working.');
  if (k?.kind !== 'gone') return w('', '');
  const on = dateWords(k.at), until = k.wiping ? '' : dateWords(k.wipesAt);
  if (!on) return w('No longer in this workspace', ', or not shared with you.');
  return w('No longer in this workspace', `: deleted on ${on}${until ? `; it can be restored until ${until}` : ''}.`);
}

// ---- a screen's cards ----

/**
 * cardsOf(screen, compOf) → [{path, span, rows, placed}] in card order: the
 * entries with a mobile.i by it (ties by their place in tiles), then the
 * rest in their order at their tile's default size; a path once.
 * compOf(path) → the tile's /components row (or null).
 */
export function cardsOf(screen, compOf = () => null) {
  const seen = new Set();
  const all = (Array.isArray(screen?.tiles) ? screen.tiles : []).map((t, k) => ({ t, k }))
    .filter(({ t }) => typeof t?.path === 'string' && t.path !== '' && !seen.has(t.path) && seen.add(t.path));
  const ordered = all.filter(({ t }) => Number.isFinite(t.mobile?.i)).sort((a, b) => a.t.mobile.i - b.t.mobile.i || a.k - b.k);
  const rest = all.filter(({ t }) => !Number.isFinite(t.mobile?.i));
  return [...ordered, ...rest].map(({ t }) => {
    const def = defaultCard(compOf(t.path));
    return { path: t.path, span: validSpan(t.mobile?.span) ?? def.span, rows: validRows(t.mobile?.rows) ?? def.rows, placed: Number.isFinite(t.mobile?.i) };
  });
}

/**
 * withCards(screen, cards) → the screen with its tiles in that card order:
 * each entry keeps its other fields (a newer writer's too), gets its canvas
 * place (two to a row, in order) and mobile {…, i, span, rows}. A tile not
 * in cards is no longer on the screen.
 */
export function withCards(screen, cards) {
  const byPath = new Map((Array.isArray(screen?.tiles) ? screen.tiles : []).filter((t) => t?.path).map((t) => [t.path, t]));
  const tiles = cards.map((c, k) => {
    const { float, ...t } = byPath.get(c.path) ?? {}; // a card never floats
    return { ...t, path: c.path, x: (k % 2) * PLACE_W, y: Math.floor(k / 2) * PLACE_H, w: PLACE_W, h: PLACE_H,
      mobile: { ...(t.mobile && typeof t.mobile === 'object' ? t.mobile : {}), i: k, span: c.span, rows: c.rows } };
  });
  return { ...screen, mode: MOBILE, parked: true, tiles };
}

/** addCard(screen, path, compOf) → the screen with path's card last, at its default size (unchanged when it is there). */
export function addCard(screen, path, compOf = () => null) {
  const cards = cardsOf(screen, compOf);
  if (!path || cards.some((c) => c.path === path)) return screen;
  return withCards(screen, [...cards, { path, ...clampCard(defaultCard(compOf(path)), cardRange(compOf(path))) }]);
}
/** removeCard(screen, path) → the screen without path's card. */
export const removeCard = (screen, path, compOf = () => null) => withCards(screen, cardsOf(screen, compOf).filter((c) => c.path !== path));
/** moveCard(screen, path, to) → path's card at index `to` of the order (clamped). */
export function moveCard(screen, path, to, compOf = () => null) {
  const cards = cardsOf(screen, compOf), from = cards.findIndex((c) => c.path === path);
  if (from < 0) return screen;
  const [c] = cards.splice(from, 1);
  cards.splice(clamp(Math.round(to), 0, cards.length), 0, c);
  return withCards(screen, cards);
}
/** resizeCard(screen, path, {span, rows}, compOf) → path's card at that size, within its tile's range. */
export function resizeCard(screen, path, size, compOf = () => null) {
  const cards = cardsOf(screen, compOf);
  return withCards(screen, cards.map((c) => (c.path === path ? { ...c, ...clampCard({ ...c, ...size }, cardRange(compOf(path))) } : c)));
}

/** withMeta(screen, {name?, icon?}) → the screen renamed and/or with its emoji set ('' clears it). An icon that isn't one emoji is refused: the screen comes back unchanged. */
export function withMeta(screen, { name, icon } = {}) {
  const n = { ...screen };
  if (name !== undefined && cleanName(name)) n.name = cleanName(name);
  if (icon !== undefined) {
    if (icon === '') delete n.icon;
    else if (validIcon(icon)) n.icon = icon;
    else return screen;
  }
  return n;
}

/** newMobileScreen({id, name, icon?, cards?}) → a mobile screen as the layout keeps one. */
export function newMobileScreen({ id, name, icon = '', cards = [] }) {
  return withCards({ id, name: cleanName(name) || 'Mobile screen', ...(validIcon(icon) ? { icon } : {}),
    mode: MOBILE, parked: true, tiles: [], arrange: { mobile: { v: 1 } } }, cards);
}

/**
 * mobileCopy(web, {id, paths, compOf}) → a NEW mobile screen from a web
 * screen (kinds never convert, D348): its name and emoji, and its tiles in
 * the reading order `paths` gives (the shell's, for that screen's mode),
 * each at its default size. The web screen is not touched.
 */
export function mobileCopy(web, { id, paths, compOf = () => null }) {
  const seen = new Set();
  const cards = (paths ?? []).filter((p) => typeof p === 'string' && p && !seen.has(p) && seen.add(p))
    .map((p) => ({ path: p, ...clampCard(defaultCard(compOf(p)), cardRange(compOf(p))) }));
  return newMobileScreen({ id, name: web?.name || 'Mobile screen', icon: screenIcon(web), cards });
}

// ---- the layout pref (a person's mobile screens) ----

/** mobileOf(layout) → its mobile screens, in order. */
export const mobileOf = (layout) => (Array.isArray(layout?.screens) ? layout.screens.filter(isMobileScreen) : []);

/**
 * putMobile(layout, screen, seedHome) → a new layout with the screen in it
 * (replacing the one with its id, else last), parked; every other field as
 * it was. A layout with no web screen gets seedHome() — a web screen, the
 * workspace default's Home — first, and `active` naming it. `active` never
 * names a mobile screen.
 */
export function putMobile(layout, screen, seedHome) {
  const screens = Array.isArray(layout?.screens) ? layout.screens : [];
  const s = { ...screen, mode: MOBILE, parked: true };
  let next = screens.some((x) => x?.id === s.id) ? screens.map((x) => (x?.id === s.id ? s : x)) : [...screens, s];
  const out = { ...(layout && typeof layout === 'object' ? layout : {}) };
  if (!next.some((x) => !isMobileScreen(x))) {
    const home = seedHome();
    next = [home, ...next];
    out.active = home.id;
  }
  out.screens = next;
  const named = next.find((x) => x?.id === out.active);
  if (out.active !== undefined && (!named || isMobileScreen(named))) {
    out.active = (next.find((x) => !isMobileScreen(x) && !x.parked) ?? next.find((x) => !isMobileScreen(x))).id;
  }
  return out;
}

/** dropMobile(layout, id) → a new layout without that mobile screen, nor its #mobile: items in the person's folders. */
export function dropMobile(layout, id) {
  const out = { ...layout, screens: (layout?.screens ?? []).filter((x) => !(x?.id === id && isMobileScreen(x))) };
  if (Array.isArray(layout?.side?.folders)) {
    out.side = { ...layout.side, folders: layout.side.folders.map((f) => ({ ...f, items: (f.items ?? []).filter((it) => it !== mobileItem(id)) })) };
  }
  return out;
}

/**
 * homeScreen(id, def, readable) → the web Home a layout without one gets: the
 * workspace default screen's tiles (GET /screens → default) this person may
 * read, its blocks, mode and arrange — as the shell seeds a first screen.
 */
export function homeScreen(id, def, readable = null) {
  const tiles = (Array.isArray(def?.tiles) ? def.tiles : []).filter((t) => t?.path && (!readable || readable.has(t.path))).map((t) => ({ ...t }));
  const mode = ['fixed', 'doc', 'tiled'].includes(def?.mode) ? def.mode : '';
  const arrange = def?.arrange && typeof def.arrange === 'object' && !Array.isArray(def.arrange) && Object.keys(def.arrange).length ? def.arrange : null;
  return { id, name: 'Home', tiles, ...(tiles.length && def?.blocks?.length ? { blocks: def.blocks } : {}), ...(tiles.length && mode ? { mode } : {}), ...(tiles.length && arrange ? { arrange } : {}) };
}

// ---- org mobile screens' drafts (D55, in their own pref) ----

/** draftsOf(pref) → {<id>: {tiles, arrange?, baseRev}} from the mobileDrafts pref's value. */
export function draftsOf(v) {
  const org = v && typeof v === 'object' && v.org && typeof v.org === 'object' ? v.org : {};
  return Object.fromEntries(Object.entries(org).filter(([, d]) => d && Array.isArray(d.tiles) && Number.isFinite(d.baseRev)));
}
/** withDraftEntry(pref, id, draft|null) → the pref's next value: that draft set (or gone), the others kept. */
export function withDraftEntry(v, id, d) {
  const org = { ...draftsOf(v) };
  if (d) org[id] = { tiles: d.tiles, ...(d.arrange ? { arrange: d.arrange } : {}), baseRev: d.baseRev };
  else delete org[id];
  return { v: 1, org };
}

// ---- the rules, as checks (hack/mobile-screens.test.mjs runs every writer's output through them) ----

/** writerProblems(layout, {orgMobileIds}) → the rules a layout breaks ([] when it keeps them all). */
export function writerProblems(layout, { orgMobileIds = [] } = {}) {
  const out = [];
  const screens = Array.isArray(layout?.screens) ? layout.screens : [];
  const mobile = screens.filter(isMobileScreen), ids = new Set(mobile.map((s) => s.id));
  for (const k of Object.keys(layout ?? {})) if (!LAYOUT_KEYS.includes(k)) out.push(`top-level key ${k}: a shell before D348 drops it on its next save`);
  for (const s of mobile) {
    if (s.parked !== true) out.push(`${s.id}: a mobile screen without parked: true is a tab in a shell before D348`);
    const is = (s.tiles ?? []).map((t) => t?.mobile?.i);
    if (is.some((i) => !Number.isFinite(i)) || is.some((i, k) => i !== k)) out.push(`${s.id}: its cards' mobile.i are not 0…n−1 in order`);
    if ((s.tiles ?? []).some((t) => ![t?.x, t?.y, t?.w, t?.h].every(Number.isFinite))) out.push(`${s.id}: a card without a canvas place (x, y, w, h)`);
    if ((s.tiles ?? []).some((t) => !validSpan(t?.mobile?.span) || !validRows(t?.mobile?.rows))) out.push(`${s.id}: a card's span or rows out of range`);
    if (s.icon !== undefined && !validIcon(s.icon)) out.push(`${s.id}: icon ${JSON.stringify(s.icon)} is not one emoji`);
  }
  if (mobile.length && !screens.some((s) => !isMobileScreen(s))) out.push('a layout of mobile screens alone: a shell before D348 draws one as a canvas');
  if (ids.has(layout?.active)) out.push(`active names the mobile screen ${layout.active}`);
  for (const f of layout?.side?.folders ?? []) {
    for (const it of f?.items ?? []) if (typeof it === 'string' && it.startsWith('#screen:') && ids.has(it.slice(8))) out.push(`folder ${f.id} files ${it}: a mobile screen is #mobile:<id>`);
  }
  for (const id of Object.keys(layout?.drafts?.org ?? {})) {
    if (ids.has(id) || orgMobileIds.includes(id)) out.push(`drafts.org holds ${id}: a shell forks that into a web screen`);
  }
  return out;
}
