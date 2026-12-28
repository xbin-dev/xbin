/**
 * agent-tiles.js — an agent session on several tiles, in the Agent tab
 * (<bx-agent>): the "6 tiles" of its status row, and the tile each of its
 * cards is about.
 *
 *   tilesChip(a, busy)   the status row's part: the chip and its list, and
 *                        what waits for the turn (bx-session-tiles.js); also
 *                        on a session of one tile, where it draws nothing
 *                        until a tile is added
 *   addTiles(a, anchor)  the list of tiles to add (the tab's menu asks)
 *   whereWords(a)        what a request for several approvals is headed with
 *   placeOf(a, b)        ChatCtx.placeOf: the tile a call or a permission
 *                        request is about, or how many it may reach
 *
 * What a call is about is read from the paths it names: xbind says it only of
 * what a call changed. A command that names no tile's path may reach all of
 * them, and a request to run it says so.
 */
import { html, nothing } from '/vendor/lit-all.min.js';
import '/vendor/bx-session-tiles.js';
import { blockOf } from '/vendor/agent-fold.js';
import { commandOf, inputPath } from '/vendor/chat/tools.js';
import { isSeveral, setName, shortNames, tileOfPaths, tilesInText, commandTiles, tilesWord, listWords } from '/vendor/several.js';

const live = (a) => a.session && !a.history && !a.restarting;

export function tilesChip(a, busy) {
  if (!live(a) && !isSeveral(a)) return nothing;
  return html`<bx-session-tiles agent cwd=${a.component || ''} .tiles=${a.tiles} session=${a.session || a.history || ''} ?busy=${busy} ?ended=${!!a.ended || !live(a)}
    .blocks=${() => a._blocks().map(blockOf)} .ctx=${a.chatCtx} .at=${{}}
    @bx-session-tiles=${(e) => { e.stopPropagation(); a.dispatchEvent(new CustomEvent('bx-agent-restart', { bubbles: true, detail: { quiet: true, what: e.detail.what, tiles: e.detail.tiles } })); }}></bx-session-tiles>`;
}

export const addTiles = (a, anchor = null) => a.renderRoot?.querySelector('bx-session-tiles')?.add(anchor);

export const whereWords = (a) => (isSeveral(a) ? setName(a.tiles) : a.component || '');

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

export function placeOf(a, b) {
  if (!isSeveral(a) || (b.kind !== 'perm' && b.kind !== 'tool')) return null;
  const at = placeOfCall(a.tiles, b);
  if (at.length === 1) return { name: nameOf(a.tiles, at[0]), title: at[0] };
  if (at.length) return { name: tilesWord(at.length), title: listWords(at) };
  return b.kind === 'perm' ? { name: tilesWord(a.tiles.length), title: listWords(a.tiles) } : null;
}
