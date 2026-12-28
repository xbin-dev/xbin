// shell/side-model.js — what the sidebar's sections list (D405): Tiles,
// Screens and Mobile screens, each as an organised tree or, with A–Z on, as
// one alphabetical list of everything in it. Pure: hack/side-model.test.mjs
// runs it under node (`make js-test`); bx-side.js draws it.
//
// A tree is the person's own folders, then one group per owner: mine, each
// organisation, the workspace. The three sections share one list of folders
// (the layout's side.folders), whose items are tile paths, `#screen:<id>`,
// `#orgscreen:<id>`, `#mobile:<id>` and `#tabs:<id>`, a tab group (D434): a
// folder shows in every section it holds something of, with that section's
// items alone; so does a tab group. An empty folder shows where it was made
// (`for`, a field older shells keep and ignore).

export const SECTIONS = ['tiles', 'screens', 'mobile'];
const PREFIX = { '#screen:': 'screens', '#orgscreen:': 'screens', '#mobile:': 'mobile' };

/** sectionOfItem(item) → the section a folder's item belongs to. */
export function sectionOfItem(it) {
  const m = /^#[a-z]+:/.exec(String(it));
  return m ? PREFIX[m[0]] ?? '' : 'tiles';
}
/** itemId('#screen:x') → 'x'; a tile's path as it is. */
export const itemId = (it) => (/^#[a-z]+:/.test(it) ? it.slice(it.indexOf(':') + 1) : it);
/** itemsFor(folder, section) → its items of that section, in their order. */
export const itemsFor = (f, sec) => (f.items ?? []).filter((it) => sectionOfItem(it) === sec);

/** groupSections(group) → the sections a tab group's screens are of: the web ones', the mobile ones'. */
export const groupSections = (g) => ['screens', 'mobile'].filter((k) => g.tabs.some((t) => (t.kind === 'mobile') === (k === 'mobile')));

/**
 * folderSections(folders, groups) → Map(folder id → Set of sections it shows in): of
 * its own items, a tab group's (groups: those in the sidebar, by the item naming each)
 * and of the folders under it; an empty one's `for`, else tiles.
 */
export function folderSections(folders, groups = new Map()) {
  const kids = new Map();
  for (const f of folders ?? []) kids.set(f.parent ?? null, [...(kids.get(f.parent ?? null) ?? []), f]);
  const out = new Map();
  const walk = (f, depth) => {
    if (out.has(f.id)) return out.get(f.id);
    const s = new Set();
    out.set(f.id, s);
    for (const it of f.items ?? []) for (const k of groups.has(it) ? groupSections(groups.get(it)) : [sectionOfItem(it)]) if (k) s.add(k);
    if (depth < 32) for (const c of kids.get(f.id) ?? []) for (const k of walk(c, depth + 1)) s.add(k);
    if (!s.size) s.add(SECTIONS.includes(f.for) ? f.for : 'tiles');
    return s;
  };
  for (const f of folders ?? []) walk(f, 0);
  return out;
}

const orgKey = (o) => `org:${o}`;
/** ownerLabel(key) → 'Mine', 'Workspace' or the organisation's name. */
export const ownerLabel = (key) => (key === 'mine' ? 'Mine' : key === 'workspace' ? 'Workspace' : key.slice(4));

/**
 * screenGroups(own, org, filed, orgs) → [{key, items: [{org, s}]}]: the
 * person's screens (those in none of their folders), then each
 * organisation's, in the order of their memberships.
 */
export function screenGroups(own, org, filed, orgs = []) {
  const mine = (own ?? []).filter((s) => !filed.has(s.id)).map((s) => ({ org: '', s }));
  const by = new Map(orgs.map((o) => [o, []]));
  for (const s of org ?? []) { if (!by.has(s.org)) by.set(s.org, []); by.get(s.org).push({ org: s.org, s }); }
  return [{ key: 'mine', items: mine }, ...[...by].filter(([, l]) => l.length).map(([o, l]) => ({ key: orgKey(o), items: l }))]
    .filter((g) => g.items.length);
}

const cmp = (a, b) => a.localeCompare(b, undefined, { sensitivity: 'base', numeric: true });
/** byName(list, name) → the list sorted by name(x), case and accents aside, 2 before 10. */
export const byName = (list, name) => [...list].sort((a, b) => cmp(String(name(a) ?? ''), String(name(b) ?? '')));

/** matches(query, ...texts): every word of the query is in one of the texts. */
export function matches(q, ...texts) {
  const words = String(q ?? '').toLowerCase().split(/\s+/).filter(Boolean);
  if (!words.length) return true;
  const hay = texts.filter(Boolean).join('\n').toLowerCase();
  return words.every((w) => hay.includes(w));
}

// ---- how a person left the sections (side.sec and side.tab, in the layout's side) ----
const CLOSED = { sys: true };
/** secState(side, key) → {closed, az, h}: the defaults where nothing was chosen. */
export function secState(side, key) {
  const s = side?.sec?.[key] ?? {};
  return { closed: s.closed ?? CLOSED[key] ?? false, az: !!s.az, h: Number(s.h) > 0 ? Number(s.h) : 0 };
}
/** withSec(side, key, patch) → the patch for side: {sec: …}. */
export const withSec = (side, key, patch) => ({ sec: { ...(side?.sec ?? {}), [key]: { ...(side?.sec?.[key] ?? {}), ...patch } } });
/**
 * views(side) → {tabs, tab, split}: the sections in the switcher at the top,
 * the one it shows, and those pulled out into panes of their own under it
 * (side.sec.<key>.split). One always stays in the switcher.
 */
export function views(side) {
  let split = SECTIONS.filter((k) => side?.sec?.[k]?.split);
  if (split.length === SECTIONS.length) split = split.slice(1);
  const tabs = SECTIONS.filter((k) => !split.includes(k));
  return { tabs, tab: tabs.includes(side?.tab) ? side.tab : tabs[0], split };
}
/** pullOut(side, key) → the patch for side that gives key a pane of its own; null for the switcher's last. */
export function pullOut(side, key) {
  const v = views(side);
  return !v.tabs.includes(key) || v.tabs.length < 2 ? null : { ...withSec(side, key, { split: true, closed: false }), tab: v.tab === key ? v.tabs.find((k) => k !== key) : v.tab };
}
/** putBack(side, key) → the patch that takes key's pane back into the switcher, shown. */
export const putBack = (side, key) => ({ ...withSec(side, key, { split: false }), tab: key });

// ---- the mobile screens open as tabs (side.mobileTabs) ----
/** mobileTabIds(side, screens) → their ids, those that exist, once each. */
export function mobileTabIds(side, screens) {
  const have = new Set((screens ?? []).map((s) => s.id));
  return [...new Set(Array.isArray(side?.mobileTabs) ? side.mobileTabs : [])].filter((id) => have.has(id));
}
/** orderTabs(tabs, order) → tabs by the person's order of ids, the others after them as they came. */
export function orderTabs(tabs, order) {
  const by = new Map(tabs.map((t) => [t.id, t])), out = [];
  for (const id of order ?? []) { const t = by.get(id); if (t) { out.push(t); by.delete(id); } }
  return [...out, ...by.values()];
}
