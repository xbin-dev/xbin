/**
 * several-place.js — the tile a card of an agent session on several tiles is
 * about (the chat kit's ChatCtx.placeOf, revision 16): a tool call's, or a
 * permission request's — in the Agent tab and in the workspace agent's dock.
 *
 * xbind says it of what a call changed; of the rest it is read from the paths
 * the call names. A command that names no tile's path may reach all of them,
 * and a request to run it says so.
 *
 * Pure: no DOM, no lit.
 */
import { commandOf, inputPath } from './chat/tools.js';
import { isSeveral, shortNames, tileOfPaths, tilesInText, commandTiles, tilesWord, listWords } from './several.js';

const names = new WeakMap(); // a set of tiles → their short names
const nameOf = (tiles, t) => { let m = names.get(tiles); if (!m) names.set(tiles, (m = shortNames(tiles))); return m.get(t) || t; };

/** placeOfCall(tiles, b) → the tiles a block of the chat kit is about: one, several, or [] where nothing says. */
export function placeOfCall(tiles, b) {
  const perm = b.kind === 'perm', r = b.rec || {}, t = perm ? b.tool || {} : r;
  const changed = [...new Set((r.changed?.files || []).map((c) => c.tile).filter(Boolean))];
  if (changed.length) return changed;
  const kind = t.kind || '', cmd = perm && t.command ? t.command : kind === 'execute' ? commandOf({ kind, title: t.title, name: t.name, rawInput: t.rawInput }) : '';
  if (cmd) return perm ? commandTiles(tiles, cmd) : tilesInText(tiles, cmd);
  const paths = [inputPath(t.rawInput), ...(r.locations || []).map((l) => l.path), ...(r.diffs || []).map((d) => d.path), ...(Array.isArray(t.content) ? t.content.filter((c) => c?.type === 'diff').map((c) => c.path) : [])].filter((p) => typeof p === 'string' && p);
  const one = tileOfPaths(tiles, paths);
  return one ? [one] : [];
}

/**
 * placeOf(row, b): ChatCtx.placeOf for a session (row: whatever has its
 * `tiles`) — {name, title}, or null: its one tile, or nothing says.
 */
export function placeOf(a, b) {
  if (!isSeveral(a) || (b.kind !== 'perm' && b.kind !== 'tool')) return null;
  const at = placeOfCall(a.tiles, b);
  if (at.length === 1) return { name: nameOf(a.tiles, at[0]), title: at[0] };
  if (at.length) return { name: tilesWord(at.length), title: listWords(at) };
  return b.kind === 'perm' ? { name: tilesWord(a.tiles.length), title: listWords(a.tiles) } : null;
}
