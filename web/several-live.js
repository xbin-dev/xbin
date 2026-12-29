/**
 * several-live.js — what the list behind a session's "6 tiles" says of each
 * tile (bx-session-tiles.js draws it): what the session changed in it, and
 * what the tile's code is doing — building, failed, held by another agent,
 * live.
 *
 * The lines are those of the last turn that changed something, as its
 * files.changed says them (docs/protocol/agents.md); while a turn runs, what
 * its calls reported so far. The state is the workspace's: the build events,
 * the hold (docs/protocol/runtime.md §Build now and the turn hold), and for
 * what happened before this page looked the components' listing and the
 * hold's own `failed`.
 *
 * Pure: no DOM, no lit, no fetch.
 */
import { tileOfPaths } from './several.js';

const add = (m, tile, a, d, n = 1) => { const e = m.get(tile) || { files: 0, add: 0, del: 0 }; e.files += n; e.add += Number(a) || 0; e.del += Number(d) || 0; m.set(tile, e); };

/**
 * changesOf(blocks, tiles) → {by: Map(tile → {files, add, del}), block, set, sofar}: the chat
 * kit's blocks of the transcript (as far as the page holds them), the newest last. block and set
 * are the turn's own, for its files' diffs; sofar: a turn that hasn't ended.
 */
export function changesOf(blocks, tiles) {
  const by = new Map(), first = tiles[0];
  for (let i = blocks.length - 1; i >= 0; i--) {
    const b = blocks[i];
    if (b.kind === 'changes') {
      if (by.size) break; // a turn that runs: its calls' are the answer
      const set = b.set || { files: [] };
      if (!set.files.length) continue;
      for (const c of set.files) add(by, c.tile || first, c.add, c.del);
      return { by, block: b, set, sofar: false };
    }
    if (b.kind === 'turn' && by.size) break;
    if (b.kind !== 'tool') continue;
    const r = b.rec || {};
    if (r.changed) for (const c of r.changed.files || []) add(by, c.tile || first, c.add, c.del);
    else for (const d of r.diffs || []) add(by, tileOfPaths(tiles, [d.path]) || first, d.add, d.del);
  }
  return { by, block: null, set: null, sofar: by.size > 0 };
}

const failed = (s) => s.build === 'failed' || (!s.build && !!s.was);
const firstLine = (s) => String(s || '').trim().split('\n')[0].slice(0, 200);

/** TileStates: what each of a session's tiles is doing, from what xbind says of it. */
export class TileStates {
  constructor(tiles = []) { this.set(tiles); }

  /** set(tiles): the session's tiles changed; what is known of those that stay is kept. */
  set(tiles) {
    const was = this.at || new Map();
    this.at = new Map(tiles.map((t) => [t, was.get(t) || {}]));
  }

  /** listing(rows): GET /components — a build, a start or a failure from before this page looked. An event said since is newer. */
  listing(rows) {
    for (const r of rows || []) {
      const s = r && this.at.get(r.path);
      if (!s || s.said) continue;
      const b = r.backend?.state;
      s.build = b === 'building' || b === 'starting' || b === 'failed' ? b : '';
    }
  }

  /** hold(tile, d): GET /tile-build's answer, or a hold event's data. */
  hold(tile, d) {
    const s = this.at.get(tile);
    if (!s || !d) return false;
    s.sessions = Number(d.sessions) || 0;
    s.changed = Number(d.changed) || 0;
    s.held = !!d.held;
    if (typeof d.liveReload !== 'string') return true; // the event: the rest is the answer's
    s.paused = d.liveReload === '';
    // a failure from before this page looked: the version before it may serve, and then the listing doesn't say it
    s.was = s.said ? '' : firstLine(d.failed);
    return true;
  }

  /** event(e) → whether it said something of one of the tiles. */
  event(e) {
    // the socket is open (again), its missed reloads told: events may have been lost, so what is asked for now is newer
    if (e?.type === 'mark') for (const x of this.at.values()) x.said = false;
    const s = e && this.at.get(e.component);
    if (!s) return false;
    if (e.type === 'hold') return this.hold(e.component, e.data);
    const build = { 'build-start': 'building', 'backend-starting': 'starting', 'build-error': 'failed', 'build-ok': '', reload: '' }[e.type];
    if (build === undefined || (e.type === 'reload' && s.build !== 'failed')) return false;
    s.build = build; s.said = true; s.was = ''; s.error = e.type === 'build-error' ? firstLine(e.text) : '';
    return true;
  }

  /**
   * of(tile, working) → {key, word, title}: working — this session's own turn runs, which is one
   * of the agents that hold it. key: building | starting | failed | other | held | paused | live.
   */
  of(tile, working = false) {
    const s = this.at.get(tile) || {};
    if (s.build === 'building' || s.build === 'starting') return { key: s.build, word: s.build, title: '' };
    if (failed(s)) return { key: 'failed', word: 'failed', title: s.error || s.was || 'It doesn’t build or start: the version before it goes on serving' };
    if ((s.sessions || 0) > (working ? 1 : 0)) return { key: 'other', word: 'another agent', title: 'Another coding agent works on it: saves wait for its turn too' };
    if (s.held && s.changed) return { key: 'held', word: 'held', title: `${s.changed} file${s.changed === 1 ? '' : 's'} saved, live when the turn ends` };
    if (s.paused) return { key: 'paused', word: 'paused', title: 'Live reload is paused' };
    return { key: 'live', word: 'live', title: '' };
  }

  /** worst(working): the state the chip itself wears — failed, else building, else ''. */
  worst() {
    let out = '';
    for (const s of this.at.values()) { if (failed(s)) return 'failed'; if (s.build) out = 'building'; }
    return out;
  }
}
