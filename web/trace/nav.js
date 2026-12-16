/**
 * trace/nav.js — the debugger's keyboard paths over a trajectory
 * (/vendor/trace/nav.js, D355; kit revision 2): from where the selection
 * is, the ref of the next or previous call, turn, compaction or finding.
 * No DOM.
 */
import { refParts } from './words.js';

/**
 * @param {object} dbg   the store (store.js Dbg)
 * @param {string} what  call | turn | cmp | finding | first | last
 * @param {number} dir   1 next, -1 previous
 * @param {{anyRun?: boolean}} [o]  calls: step over every run's calls, not the current run's
 * @returns {string|null} the ref to select
 */
export function navTarget(dbg, what, dir = 1, o = {}) {
  const N = dbg.calls.count;
  const cur = dbg.cur || 0;
  switch (what) {
    case 'first': return N ? 'call:1' : stepRef(dbg, 0, 1);
    case 'last': return N ? `call:${N}` : stepRef(dbg, dbg.steps.list.length + 1, -1);
    case 'call': {
      if (!N) return stepRef(dbg, curStep(dbg), dir);
      if (!cur) return `call:${dir > 0 ? 1 : N}`;
      const n = o.anyRun ? cur + dir : dbg.calls.stepInRun(cur, dir) || 0;
      return n >= 1 && n <= N ? `call:${n}` : null;
    }
    case 'turn': {
      const run = dbg.calls.str('run', cur || 1) || undefined;
      const turns = dbg.steps.turns(dbg.calls, run);
      if (!turns.length) return null;
      let i = turns.findIndex((t) => t.from <= cur && cur <= t.to);
      if (i < 0) i = dir > 0 ? -1 : turns.length;
      else if (dir < 0 && cur > turns[i].from) i += 1; // back to this turn's start first
      const t = turns[i + dir];
      return t ? `call:${t.from}` : null;
    }
    case 'cmp': {
      const list = dbg.steps.compactions.slice().sort((a, b) => posOf(a) - posOf(b));
      const [k, id] = refParts(dbg.sel);
      const i = k === 'cmp' ? list.findIndex((c) => c.id === id) : -1;
      const c = i >= 0 ? list[i + dir]
        : dir > 0 ? list.find((x) => posOf(x) > cur) : list[findLastIndex(list, (x) => posOf(x) < cur)];
      return c ? `cmp:${c.id}` : null;
    }
    case 'finding': {
      const list = dbg.findings;
      if (!list.length) return null;
      const [k, id] = refParts(dbg.sel);
      let i = k === 'finding' ? list.findIndex((f) => f.id === id) : -1;
      if (i < 0) {
        const byCall = list.slice().sort((a, b) => (a.calls?.[0] ?? 0) - (b.calls?.[0] ?? 0));
        const f = dir > 0 ? byCall.find((x) => (x.calls?.[0] ?? 0) > cur) || byCall[0] : [...byCall].reverse().find((x) => (x.calls?.[0] ?? 0) < cur) || byCall[byCall.length - 1];
        return `finding:${f.id}`;
      }
      const f = list[(i + dir + list.length) % list.length];
      return `finding:${f.id}`;
    }
    default: return null;
  }
}

const posOf = (c) => (c.after > 0 ? c.after - 0.5 : c.before > 0 ? c.before + 0.5 : 0);
function findLastIndex(a, f) { for (let i = a.length - 1; i >= 0; i--) if (f(a[i])) return i; return -1; }
function curStep(dbg) { const [k, id] = refParts(dbg.sel); return k === 'step' ? Number(id) : 0; }
function stepRef(dbg, seq, dir) {
  const l = dbg.steps.list;
  if (!l.length) return null;
  const i = l.findIndex((s) => s.seq === seq);
  const j = i < 0 ? (dir > 0 ? 0 : l.length - 1) : i + dir;
  return l[j] ? `step:${l[j].seq}` : null;
}
