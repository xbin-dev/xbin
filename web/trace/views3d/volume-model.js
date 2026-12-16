/**
 * trace/views3d/volume-model.js — the context volume's geometry (pure):
 * for one lane of calls, each call's prompt as a stack of its parts by
 * token offset; each part a ribbon across the calls that hold it at the
 * same place; where each request first differs from the one before (its
 * divergence: everything above it was sent anew, so a provider's prompt
 * cache can hold at most what is below); the cache line the provider
 * reported; and the marks of what changed the prompt (compactions, notes
 * written, model switches, sub-runs).
 *
 * Coordinates: x is a lane position (0 … lane length; a call covers
 * [x, x + 1) — a sampled call covers up to the next sample), y is tokens.
 */
import { GROUPS, GROUP_INDEX } from '../gl/colors.js';
import { FLAG, fmtTok } from './lod.js';

const G = GROUPS.length;

/**
 * @param {object} a
 * @param {object} a.index        data.js loadIndex()
 * @param {number[]} a.lane       rows of the index, in call order
 * @param {Map<number, object>} a.loaded   row → data.js recipeOf()
 * @param {object[]} [a.steps]    the timeline
 * @param {number} [a.t0]         Head.t0 (steps' times are since the epoch)
 */
export function buildVolume({ index, lane, loaded, steps = [], t0 = 0 }) {
  const col = index.col;
  const pos = new Map(lane.map((r, i) => [index.n[r], i]));
  const L = lane.length;
  const sampled = [];
  for (let i = 0; i < L; i++) if (loaded.has(lane[i])) sampled.push(i);
  const coarse = sampled.length === 0;
  const present = new Uint8Array(G);
  const columns = [];
  // ribbons, struct of arrays
  const R = { g: [], y: [], h: [], xa: [], xb: [], hash: [], kind: [] };
  let maxTok = 1;

  if (coarse) {
    // the index alone: each call's tokens by group, stacked in GROUPS' order
    for (let i = 0; i < L; i++) {
      const r = lane[i];
      let y = 0;
      for (let g = 0; g < G; g++) {
        const t = col[`g.${GROUPS[g][0]}`]?.[r];
        if (!(t > 0)) continue;
        R.g.push(g); R.y.push(y); R.h.push(t); R.xa.push(i); R.xb.push(i + 1); R.hash.push(''); R.kind.push(GROUPS[g][0]);
        present[g] = 1;
        y += t;
      }
      const total = Math.max(y, col.in[r] > 0 ? col.in[r] : 0);
      columns.push({ row: r, n: index.n[r], x0: i, x1: i + 1, total, cached: col.cached[r], div: null, exact: false, recipe: null });
      maxTok = Math.max(maxTok, total);
    }
  } else {
    let prev = new Map();
    let prevCol = null;
    for (let s = 0; s < sampled.length; s++) {
      const i = sampled[s], x1 = s + 1 < sampled.length ? sampled[s + 1] : Math.max(i + 1, L);
      const r = lane[i], rc = loaded.get(r);
      const cur = new Map();
      for (let k = 0; k < rc.h.length; k++) {
        const key = `${rc.h[k]}|${Math.round(rc.off[k])}`;
        let id = prev.get(key);
        if (id !== undefined && R.xb[id] === i) R.xb[id] = x1;
        else {
          id = R.g.length;
          R.g.push(rc.g[k]); R.y.push(rc.off[k]); R.h.push(rc.tok[k]); R.xa.push(i); R.xb.push(x1); R.hash.push(rc.h[k]); R.kind.push(rc.kind[k]);
          present[rc.g[k]] = 1;
        }
        cur.set(key, id);
      }
      prev = cur;
      const c = { row: r, n: index.n[r], x0: i, x1, total: rc.total, cached: col.cached[r], div: null, divAt: -1, exact: true, adjacent: false, recipe: rc };
      if (prevCol) {
        const a = prevCol.recipe;
        let k = 0;
        const m = Math.min(a.h.length, rc.h.length);
        while (k < m && a.h[k] === rc.h[k]) k++;
        c.div = k < rc.h.length ? rc.off[k] : rc.total;
        c.divAt = k < rc.h.length ? k : -1;
        c.prevTotal = a.total;
        c.adjacent = prevCol.x0 === i - 1;
      }
      columns.push(c);
      prevCol = c;
      maxTok = Math.max(maxTok, rc.total);
    }
  }

  // what changed the prompt, where
  const xOfCall = (n) => pos.get(n);
  const xAfter = (at) => { // the first lane call at or after a time (ms since the epoch)
    let lo = 0, hi = L;
    while (lo < hi) { const m = (lo + hi) >> 1; if (col.at[lane[m]] + t0 < at) lo = m + 1; else hi = m; }
    return lo < L ? lo : null;
  };
  const marks = [];
  for (const s of steps) {
    if (s.kind === 'compaction') {
      const x = xOfCall(s.after) ?? (s.before ? (xOfCall(s.before) ?? -1) + 1 : null);
      if (x == null || x < 0) continue;
      const after = s.after && pos.has(s.after) ? col.in[lane[pos.get(s.after)]] : null;
      marks.push({ kind: 'compaction', x, ref: `cmp:${s.id}`, text: `compaction ${s.id} (${s.reason})${s.promptTokens ? `: ${fmtTok(s.promptTokens)}${after ? ` → ${fmtTok(after)}` : ''}` : ''}` });
    } else if (s.kind === 'memory') {
      const x = xAfter(s.at);
      if (x != null) marks.push({ kind: 'memory', x, ref: s.part ? `part:${s.part}` : `step:${s.seq}`, text: `note written: ${s.key}` });
    } else if (s.kind === 'switch') {
      const x = xOfCall(s.call);
      if (x != null) marks.push({ kind: 'switch', x, ref: `call:${s.call}`, text: `${s.reason}: ${s.from} → ${s.to}` });
    } else if (s.kind === 'hold' || s.kind === 'retry') {
      const x = xOfCall(s.call);
      if (x == null) continue;
      const m = marks.find((v) => v.kind === 'held' && v.x === x);
      if (s.kind === 'hold') { if (m) { m.ms += s.ms; m.n++; } else marks.push({ kind: 'held', x, ref: `call:${s.call}`, ms: s.ms, n: 1 }); } else marks.push({ kind: 'retry', x, ref: `call:${s.call}`, text: `call ${s.call} failed: sent again (${s.reason})` });
    } else if (s.kind === 'spawn' || s.kind === 'deliver') {
      const x = xAfter(s.at);
      if (x != null) marks.push({ kind: s.kind, x, ref: s.ref, text: `${s.kind === 'spawn' ? 'started' : 'delivered'} ${s.ref}` });
    }
  }
  for (const m of marks) if (m.kind === 'held') m.text = `held ${Math.round(m.ms / 1000)} s (${m.n} time${m.n > 1 ? 's' : ''})`;
  const compactAt = new Set(marks.filter((m) => m.kind === 'compaction').map((m) => m.x));

  // requests re-sent from early on, that no compaction explains: the cache-killers
  const callouts = [];
  for (const c of columns) {
    if (c.div == null || !c.prevTotal) continue;
    const early = c.prevTotal - c.div;
    if (early < Math.max(1500, 0.25 * c.prevTotal)) continue;
    if (compactAt.has(c.x0) || (col.flags[c.row] & FLAG.compacted)) continue;
    const k = c.divAt;
    callouts.push({ x: c.x0, n: c.n, div: c.div, early, kind: k >= 0 ? c.recipe.kind[k] : '', h: k >= 0 ? c.recipe.h[k] : '',
      uncached: c.cached >= 0 ? c.total - c.cached : null, adjacent: c.adjacent });
  }
  callouts.sort((a, b) => b.early - a.early);

  // the same part added to the prompt three times in three calls running: the same output again and again (a loop's mark on the context)
  const repeats = new Map(); // hash → {h, count, x, n, kind}
  const last = new Map(), adds = new Map();
  for (const c of columns) {
    const rc = c.recipe;
    if (!rc) continue;
    const seen = new Map();
    for (let k = 0; k < rc.h.length; k++) if (rc.tok[k] >= 16) seen.set(rc.h[k], (seen.get(rc.h[k]) || 0) + 1);
    const known = c.x0 === 0 || c.adjacent; // past a sampling gap, copies may have come one call at a time or all at once: not known
    for (const [h, n] of seen) {
      const was = last.get(h) || 0;
      if (n > was && known) { // copies added here (a compaction re-lays a prompt without adding any: the count stays)
        const list = adds.get(h) || [];
        for (let j = was; j < n; j++) list.push(c.x0);
        adds.set(h, list);
        const recent = list.filter((x) => x > c.x0 - 3).length; // three copies added in three calls running: a loop's mark
        if (n >= 3 && recent >= 3 && !repeats.has(h)) repeats.set(h, { h, count: n, x: c.x0, n: c.n, kind: rc.kind[rc.h.indexOf(h)] });
      }
      const r = repeats.get(h);
      if (r && n > r.count) r.count = n;
    }
    for (const h of last.keys()) if (!seen.has(h)) last.delete(h);
    for (const [h, n] of seen) last.set(h, n);
  }

  return {
    L, coarse, maxTok, columns, marks, callouts: callouts.slice(0, 6), present, repeats,
    ribbons: { count: R.g.length, g: Uint8Array.from(R.g), y: Float32Array.from(R.y), h: Float32Array.from(R.h),
      xa: Float32Array.from(R.xa), xb: Float32Array.from(R.xb), hash: R.hash, kind: R.kind },
    sampled: sampled.length,
  };
}

/**
 * The parts to mark: those a finding names (its severity, its title), and a
 * part held three times or more in one request (the same output again).
 */
export function markedParts(vol, findings) {
  const out = new Map();
  // a part a compaction dropped is named where it ends; any other at the calls its finding is about, or where it repeated
  const xOf = (n) => vol.columns.find((c) => c.n >= n)?.x0 ?? null;
  for (const f of findings) for (const r of f.refs || []) if (r.startsWith('part:')) out.set(r.slice(5), { sev: f.severity, title: f.title, end: f.detector === 'compaction-lost', x: f.calls ? xOf(f.calls[0]) : null });
  for (const r of vol.repeats.values()) if (!out.has(r.h)) out.set(r.h, { sev: 'warn', title: `the same ${r.kind} ${r.count} times in one request`, end: false, x: r.x });
  return out;
}

/** The column covering a lane position (binary search), or null. */
export function columnAt(vol, x) {
  const cs = vol.columns;
  let lo = 0, hi = cs.length - 1, best = null;
  while (lo <= hi) {
    const m = (lo + hi) >> 1;
    if (cs[m].x0 <= x) { best = cs[m]; lo = m + 1; } else hi = m - 1;
  }
  return best && x < best.x1 ? best : null;
}

/** The part of a column at a token offset: {k, h, kind, off, tok} or null. */
export function partAt(c, y) {
  const rc = c?.recipe;
  if (!rc || !rc.h.length || y < 0) return null;
  let lo = 0, hi = rc.h.length - 1, k = -1;
  while (lo <= hi) { const m = (lo + hi) >> 1; if (rc.off[m] <= y) { k = m; lo = m + 1; } else hi = m - 1; }
  if (k < 0 || y > rc.off[k] + Math.max(rc.tok[k], 1)) return null;
  return { k, h: rc.h[k], kind: rc.kind[k], off: rc.off[k], tok: rc.tok[k], g: rc.g[k] };
}

/** The group planes a volume uses, back to front: [group index, …]. */
export const planesOf = (vol) => GROUPS.map((_, g) => g).filter((g) => vol.present[g]);
export { GROUP_INDEX };
