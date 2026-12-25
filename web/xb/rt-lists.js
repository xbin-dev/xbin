/**
 * xb/rt-lists.js — a list's rows by key: what the person picked and where a
 * row was dropped (D419, native/spec/tree.md §6 "Rows by key").
 *
 * A tile names its rows by its own keys (`key=`, or the key of the `repeat`
 * item a row comes from); the wire names them by wire keys, which nobody may
 * parse (tree.md §3) — a row of an item with a day's heading over it is
 * `r.0.1:m-7.1`. The runtime knows both, so it translates: `selected` goes
 * out as wire keys, `select` and `move` come in as wire keys and reach the
 * tile's handlers as its own. Pure functions; the reference renderer moves a
 * dropped row in its copy of the tree with the same moveRow the runtime uses
 * for its own.
 */

/** groupsOf(list) → the nodes whose children are rows: the list itself, then its sections. */
export const groupsOf = (list) => [list, ...(list.c || []).filter((c) => c.t === 'section')];

/** rowsOf(list) → its rows, those of its sections too, in the list's order. */
export const rowsOf = (list) => (list.c || []).flatMap((c) => (c.t === 'section' ? (c.c || []).filter((r) => r.t === 'row') : c.t === 'row' ? [c] : []));

/**
 * wireKeys(list, keys, own) → a tile's `selected` as wire keys (own: wire key
 * → the tile's). A key no row has now stays as it is — a picked row that is
 * filtered out is still picked.
 */
export function wireKeys(list, keys, own) {
  const byOwn = new Map();
  for (const r of rowsOf(list)) {
    const o = own.get(r.k);
    if (o === undefined) continue;
    if (byOwn.has(o)) byOwn.get(o).push(r.k); else byOwn.set(o, [r.k]);
  }
  return [...new Set(keys.flatMap((k) => byOwn.get(k) ?? [k]))];
}

/** ownEvent(type, payload, own) → a list's event as its handler gets it: rows by the tile's keys. */
export function ownEvent(type, payload, own) {
  const of = (k) => own.get(k) ?? k;
  if (type === 'select' && Array.isArray(payload.keys)) return { ...payload, keys: [...new Set(payload.keys.map(of))] };
  if (type === 'move') return { ...payload, key: of(payload.key), before: payload.before == null ? null : of(payload.before) };
  return payload;
}

/**
 * moveRow(list, key, before) → the group whose child `key` now stands right
 * before `before` (null: last), or null when they are not in one group (a row
 * moves within the list, or within its section). Moves the node in place.
 */
export function moveRow(list, key, before) {
  const group = groupsOf(list).find((g) => (g.c || []).some((c) => c.k === key));
  if (!group || key === before) return null;
  const at = before == null ? null : group.c.find((c) => c.k === before);
  if (before != null && !at) return null;
  const node = group.c.find((c) => c.k === key);
  const rest = group.c.filter((c) => c !== node);
  rest.splice(at ? rest.indexOf(at) : rest.length, 0, node);
  group.c = rest;
  return group;
}

/**
 * dropBefore(group, key, to) → what `before` says when the row `key` is let
 * go in front of the child at `to` (an index in the group's children as they
 * are, children.length: at the end): the next row from there on, null when
 * there is none, undefined when it stays where it was.
 */
export function dropBefore(group, key, to) {
  const c = group.c || [];
  const from = c.findIndex((x) => x.k === key);
  const next = (i) => c.slice(Math.max(0, i)).find((x) => x.t === 'row' && x.k !== key)?.k ?? null;
  if (from < 0) return undefined;
  return next(to) === next(from) ? undefined : next(to);
}

/** orderOps(list) → `move` ops that put every group's children in the order they have here, whatever order the app has them in. */
export const orderOps = (list) => groupsOf(list).flatMap((g) => ((g.c || []).length > 1 ? g.c.map((c, i) => ['move', c.k, g.k, i]) : []));

/**
 * pick(list, selected, keys, on) → `selected` with the rows `keys` picked or
 * let go: the rows of the list in its order, then what is picked and has no
 * row now.
 */
export function pick(list, selected, keys, on) {
  const set = new Set(selected);
  for (const k of keys) if (on) set.add(k); else set.delete(k);
  const rows = rowsOf(list).map((r) => r.k);
  const known = new Set(rows);
  return [...rows.filter((k) => set.has(k)), ...[...set].filter((k) => !known.has(k))];
}
