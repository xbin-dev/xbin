// shell/tab-groups.js — tab groups (D434): several of the strip's tabs as one,
// under a name. Pure: hack/tab-groups.test.mjs runs it under node (`make
// js-test`); shell-tabgroups.js keeps and draws them, tab-drag.js drags.
//
// The groups are the person's, in the layout's `side.tabGroups`, a key inside
// `side`, which every shell keeps whole:
//
//   {id, name, icon?, tabs: [screen ids], open?, listed?, shut?, last?, pinned?}
//
// tabs: its screens in their order, web, organisation's and mobile ones alike,
// closed ones too (a screen opened again is back in its group). open: unfolded
// in the strip. listed: in the sidebar (a folder's item `#tabs:<id>` puts it
// into that folder); shut: folded there. last: the screen of it shown last.
// The tab order keeps a group's tabs side by side, so a shell without groups
// shows the same tabs in the same order.
//
// Pinned tabs (D436) are drawn as their icon alone and stand first: a tab by
// its id in `side.pinnedTabs`, a group by its own `pinned`. A tab in a group
// is no pinned one: what is pinned is the group.

export const GROUP = '#tabs:'; // a sidebar folder's item naming a group
export const NAME_MAX = 60;

/** readGroups(side) → the groups, well formed: an id each, a screen in one of them at most, none empty. */
export function readGroups(side) {
  const ids = new Set(), held = new Set(), out = [];
  for (const g of Array.isArray(side?.tabGroups) ? side.tabGroups : []) {
    if (!g || typeof g.id !== 'string' || !g.id || ids.has(g.id)) continue;
    const tabs = (Array.isArray(g.tabs) ? g.tabs : []).filter((t) => typeof t === 'string' && t && !held.has(t) && held.add(t));
    if (!tabs.length) continue;
    ids.add(g.id);
    out.push({ ...g, name: typeof g.name === 'string' && g.name.trim() ? g.name : 'Group', tabs });
  }
  return out;
}
/** readPins(side, groups) → the ids of the pinned tabs, each once, those in a group left out. */
export const readPins = (side, groups) => [...new Set(Array.isArray(side?.pinnedTabs) ? side.pinnedTabs : [])].filter((t) => typeof t === 'string' && t && !groupOf(groups, t));
export const groupOf = (groups, tab) => groups.find((g) => g.tabs.includes(tab)) ?? null;
export const byId = (groups, id) => groups.find((g) => g.id === id) ?? null;

/** freeName(groups) → 'Group 2': the first number no group has. */
export function freeName(groups) {
  const have = new Set(groups.map((g) => g.name));
  for (let n = 1; ; n++) if (!have.has(`Group ${n}`)) return `Group ${n}`;
}

/**
 * strip(tabs, groups, pins) → [{tab, pin} | {group, tabs, pin}]: what the strip shows of tabs ([{id, …}], in
 * their order): the pinned ones first, a group where the first of its tabs stands.
 */
export function strip(tabs, groups, pins = []) {
  const by = new Map(tabs.map((t) => [t.id, t])), done = new Set(), out = [];
  for (const t of tabs) {
    const g = groupOf(groups, t.id);
    if (!g) out.push({ tab: t, pin: pins.includes(t.id) });
    else if (!done.has(g.id)) { done.add(g.id); out.push({ group: g, tabs: g.tabs.map((id) => by.get(id)).filter(Boolean), pin: !!g.pinned }); }
  }
  return [...out.filter((u) => u.pin), ...out.filter((u) => !u.pin)];
}
/** gather(ids, groups, pins) → ids in the order the strip has them. */
export const gather = (ids, groups, pins) => strip(ids.map((id) => ({ id })), groups, pins).flatMap((u) => (u.tab ? [u.tab.id] : u.tabs.map((t) => t.id)));

// ---- moving: a tab or a whole group, to a place in the strip ----
// What moves is {tab: id} or {group: id}; a place is {before: {tab} | {group} | null, group: ''}
// among the strip's tabs and groups (null: at the end), or with a group's id inside it, before one of its tabs.

const without = (groups, tab) => groups.map((g) => (g.tabs.includes(tab) ? { ...g, tabs: g.tabs.filter((t) => t !== tab) } : g));
const filled = (groups) => groups.filter((g) => g.tabs.length);
// before: the ids of what it goes before (some of them may be moving themselves), null: the end
function insert(ids, moving, before) {
  const rest = ids.filter((i) => !moving.includes(i)), from = before ? ids.findIndex((i) => before.includes(i)) : -1;
  const next = from < 0 ? -1 : rest.indexOf(ids.slice(from).find((i) => !moving.includes(i)));
  return next < 0 ? [...rest, ...moving] : [...rest.slice(0, next), ...moving, ...rest.slice(next)];
}

/** place({ids, groups, pins}, what, to) → the same, moved: ids every tab's id in order, closed ones too; a tab put into a group is pinned no more. */
export function place({ ids, groups, pins = [] }, what, to) {
  const at = to.before ? (to.before.group ? byId(groups, to.before.group)?.tabs : [to.before.tab]) : null;
  if (what.group) {
    const g = byId(groups, what.group);
    return g ? { groups, pins, ids: gather(insert(ids, g.tabs.filter((t) => ids.includes(t)), at), groups, pins) } : { ids, groups, pins };
  }
  const id = what.tab, into = to.group ? byId(groups, to.group) : null;
  if (!into) {
    const next = filled(without(groups, id));
    return { groups: next, pins, ids: gather(insert(ids, [id], at), next, pins) };
  }
  const next = filled(without(groups, id).map((g) => (g.id === into.id ? { ...g, tabs: insert(g.tabs, [id], at) } : g)));
  const mates = into.tabs.filter((t) => t !== id && ids.includes(t)), left = pins.filter((t) => t !== id); // the group stays where it is, whichever side the tab came from
  return { groups: next, pins: left, ids: gather(mates.length ? insert(ids, [id], [mates[0]]) : ids, next, left) };
}
/** pin({ids, groups, pins}, what, on) → the same with a tab ({tab: id}, out of its group) or a group ({group: id}) pinned, last of the pinned, or not any more, first of the others. */
export function pin({ ids, groups, pins = [] }, what, on) {
  if (what.group) { const next = groups.map((g) => (g.id === what.group ? { ...g, pinned: on } : g)); return { groups: next, pins, ids: gather(ids, next, pins) }; }
  const next = filled(without(groups, what.tab)), rest = pins.filter((t) => t !== what.tab), now = on ? [...rest, what.tab] : rest;
  return { groups: next, pins: now, ids: gather(on ? insert(ids, [what.tab], null) : [what.tab, ...ids.filter((i) => i !== what.tab)], next, now) };
}
/** make({ids, groups, pins}, group, on) → group (its tabs named) added where the tab `on` stands, each taken from the group it was in. */
export function make({ ids, groups, pins = [] }, group, on) {
  const next = [...filled(group.tabs.reduce(without, groups)), group], left = pins.filter((t) => !group.tabs.includes(t));
  return { groups: next, pins: left, ids: gather(insert(ids, group.tabs, [on]), next, left) };
}

// ---- dragging: what the pointer is on ----
// A box is a tab as drawn at rest: {kind: 'tab' | 'group', id, in: the group's id a tab is in, open: a group unfolded, pin: pinned, l, w}.

export const EDGE = 0.125; // each side of a tab, for a place beside it; the middle three quarters are the tab itself

const isMine = (b, drag) => (drag.group ? (b.kind === 'group' && b.id === drag.group) || b.in === drag.group : b.kind === 'tab' && b.id === drag.tab);
const ref = (b) => (b ? { [b.kind]: b.id } : null);

/**
 * hit(boxes, x, drag) → where what is dragged would go: {on: {tab} | {group}, group} onto one (a
 * new group; the group it is, or is in, joined), or a place (above); null over itself. A tab over
 * its own group's tabs, a pinned one over pinned ones and a group over anything has only places to go to:
 * halves, not edges. Pinned and not keep to their sides: over the other one, the place is where they meet.
 */
export function hit(boxes, x, drag) {
  if (!boxes.length) return { before: null, group: '' };
  const rest = boxes.filter((b) => !isMine(b, drag));
  const b = boxes.find((v) => x < v.l + v.w);
  const head = (v) => (v.in ? boxes.find((h) => h.kind === 'group' && h.id === v.in) ?? v : v);
  const place = (v, group = '') => ({ before: ref(v), group });
  const after = (v) => { // the next beside v's tab or group
    const u = head(v), i = boxes.findIndex((y) => y === u);
    return place(boxes.slice(i + 1).find((y) => !y.in && !isMine(y, drag) && (y.in || y.id) !== u.id));
  };
  const line = () => place(rest.find((v) => !v.in && !v.pin)); // where the pinned end
  if (!b) return drag.pin ? line() : place(null);
  if (isMine(b, drag)) return null;
  const across = !!head(b).pin !== !!drag.pin;
  if (drag.group) {
    if (across) return line();
    const h = head(b), all = boxes.filter((v) => v === h || (h.kind === 'group' && v.in === h.id)), last = all.at(-1);
    return x < (h.l + last.l + last.w) / 2 ? place(h) : after(h);
  }
  const f = (x - b.l) / b.w, inside = (v) => rest.filter((y) => y.in === v);
  if (b.kind === 'group') {
    if (f < EDGE) return across ? line() : place(b);
    if (b.open && (f > 1 - EDGE || drag.from === b.id)) return place(inside(b.id)[0], b.id);
    return f > 1 - EDGE ? (across ? line() : after(b)) : { on: ref(b), group: b.id };
  }
  if (across && !b.in) return line();
  const edge = (b.in ? b.in === drag.from : drag.pin) ? 0.5 : EDGE;
  if (f < edge) return place(b, b.in ?? '');
  if (f >= 1 - edge) { if (!b.in) return after(b); const l = inside(b.in); return place(l[l.indexOf(b) + 1], b.in); }
  return { on: ref(b), group: b.in ?? '' };
}

/** landing(to, group) → the place a drop onto a tab of a group, or onto a group, comes to: after that tab, at its end. */
export function landing(to, group) {
  if (!to.on) return to;
  const next = to.on.tab ? group.tabs[group.tabs.indexOf(to.on.tab) + 1] : null;
  return { before: next ? { tab: next } : null, group: group.id };
}

/**
 * preview(boxes, drag, to, w) → {dx: [px], ghost}: how far each box moves to stand in the order the
 * drop would make; ghost: the left edge of the w px held open for what isn't in the strip, else null.
 */
export function preview(boxes, drag, to, w = 0) {
  const still = { dx: boxes.map(() => 0), ghost: null };
  if (!to || to.on || !boxes.length) return still;
  const mine = boxes.filter((b) => isMine(b, drag)), rest = boxes.filter((b) => !isMine(b, drag));
  let at = to.before ? rest.findIndex((b) => b.kind === (to.before.group ? 'group' : 'tab') && b.id === (to.before.group ?? to.before.tab)) : -1;
  if (at < 0) at = to.group ? rest.findLastIndex((b) => b.in === to.group || (b.kind === 'group' && b.id === to.group)) + 1 : rest.length;
  const lefts = new Map();
  let x = boxes[0].l, ghost = null;
  for (const b of [...rest.slice(0, at), ...(mine.length ? mine : [null]), ...rest.slice(at)]) {
    if (b) { lefts.set(b, x); x += b.w; } else { ghost = x; x += w; }
  }
  return { dx: boxes.map((b) => lefts.get(b) - b.l), ghost };
}
