/**
 * trace/model/diff.js — what changed between two calls' requests
 * (/vendor/trace/model/diff.js, D355; kit revision 2). Pure.
 *
 *   diffCalls(a, b, {meta, compactions}) → CallDiff
 *
 * `a` and `b` are `call` answers with their whole recipe (every page). Parts
 * are compared by hash, as multisets in recipe order: a part both requests
 * hold is kept; the rest of `b`'s entered, the rest of `a`'s left. Of what
 * entered and left, the diff says why where the trajectory tells:
 *   - masked: a message part left and its stub entered (a compaction
 *     between them listed the message in `masked`, the stub in `stubs`);
 *   - summarised: message parts left that a compaction between them
 *     `folded`, with the summary part that entered in their place;
 *   - changed: an entered part is a new version of a part that left
 *     (`versionOf`: an AGENTS.md edited, the notes rewritten);
 * and the rest is plainly new or dropped. Which message a part holds is in
 * its provenance (`source.kind` `msg`, `source.id`), so `meta(h)` — the
 * part's metadata when the kit has read it — refines the answer: `need`
 * lists the hashes whose metadata would (read them, then diff again).
 */
import { groupOf } from './index.js';

/** A call's part entries in recipe order: [{h, kind, tokens, i}] (i: the entry's index). */
export function partEntries(call) {
  const out = [];
  const recipe = call?.request?.recipe || [];
  const base = call?.request?.from || 0;
  for (let i = 0; i < recipe.length; i++) {
    const e = recipe[i];
    if (e && typeof e.h === 'string') out.push({ h: e.h, kind: e.kind, tokens: e.tokens || 0, bytes: e.len || 0, i: base + i });
  }
  return out;
}

/** The compactions that ran between calls a and b (a < b): one whose fold lies after a, at or before b. */
export function compactionsBetween(compactions, a, b) {
  const lo = Math.min(a, b), hi = Math.max(a, b);
  return compactions.filter((c) => {
    const at = c.after > 0 ? c.after : c.before > 0 ? c.before + 1 : 0; // the first call that saw it
    return at > lo && at <= hi;
  });
}

const sum = (l, f = (e) => e.tokens) => l.reduce((s, e) => s + f(e), 0);

/**
 * @param {object} a  the earlier call (Call, whole recipe)
 * @param {object} b  the later call
 * @param {{meta?: function(string): (object|null|undefined), compactions?: object[]}} [o]
 */
export function diffCalls(a, b, o = {}) {
  const meta = o.meta || (() => null);
  const pa = partEntries(a), pb = partEntries(b);
  const countA = new Map(), countB = new Map();
  for (const e of pa) countA.set(e.h, (countA.get(e.h) || 0) + 1);
  for (const e of pb) countB.set(e.h, (countB.get(e.h) || 0) + 1);
  let keptN = 0, keptT = 0;
  const left = [], entered = [];
  const seenA = new Map(), seenB = new Map();
  for (const e of pa) {
    const k = (seenA.get(e.h) || 0) + 1;
    seenA.set(e.h, k);
    if (k <= (countB.get(e.h) || 0)) { keptN++; keptT += e.tokens; } else left.push(e);
  }
  for (const e of pb) {
    const k = (seenB.get(e.h) || 0) + 1;
    seenB.set(e.h, k);
    if (k > (countA.get(e.h) || 0)) entered.push(e);
  }

  const cmps = compactionsBetween(o.compactions || [], a.n, b.n);
  const stubOf = new Map(); // stub hash → {cmp, msg}
  const maskedMsg = new Map(); // msg id → cmp
  const foldedMsg = new Map(); // msg id → cmp
  const summaryOf = new Map(); // summary hash → cmp
  for (const c of cmps) {
    (c.stubs || []).forEach((h, i) => stubOf.set(h, { cmp: c, msg: c.masked?.[i] || '' }));
    for (const m of c.masked || []) maskedMsg.set(m, c);
    for (const m of c.folded || []) foldedMsg.set(m, c);
    if (c.summary) summaryOf.set(c.summary, c);
  }

  const leftByHash = new Map(left.map((e) => [e.h, e]));
  const paired = new Set(); // left entries explained
  const need = new Set();
  const masked = [], changed = [], added = [];
  const sums = new Map(); // cmp id → {cmp, summary, folded: []}
  const sumOf = (c) => { let s = sums.get(c.id); if (!s) sums.set(c.id, (s = { cmp: c.id, summary: null, folded: [] })); return s; };

  for (const e of entered) {
    const st = stubOf.get(e.h);
    if (st) { masked.push({ msg: st.msg, cmp: st.cmp.id, stub: e, part: null }); continue; }
    const sc = summaryOf.get(e.h);
    if (sc) { sumOf(sc).summary = e; continue; }
    const m = meta(e.h);
    if (m === undefined || m === null) need.add(e.h);
    const prev = m?.versionOf && leftByHash.get(m.versionOf);
    if (prev && !paired.has(prev)) { changed.push({ from: prev, to: e }); paired.add(prev); continue; }
    added.push(e);
  }
  const maskedByMsg = new Map(masked.map((x) => [x.msg, x]));
  const dropped = [];
  const ofMasked = new Map(); // msg id → its parts that left (a stub stands for the largest)
  for (const e of left) {
    if (paired.has(e)) continue;
    const m = meta(e.h);
    if (m === undefined || m === null) { need.add(e.h); dropped.push(e); continue; }
    const src = m.source;
    const id = src && src.kind === 'msg' ? src.id : '';
    // its stub entered: masked; else folded into a summary (a compaction may mask a message and fold it too); else masked, its stub gone
    if (id && maskedByMsg.has(id)) { let l = ofMasked.get(id); if (!l) ofMasked.set(id, (l = [])); l.push(e); continue; }
    if (id && foldedMsg.has(id)) { sumOf(foldedMsg.get(id)).folded.push(e); continue; }
    if (id && maskedMsg.has(id)) { masked.push({ msg: id, cmp: maskedMsg.get(id).id, stub: null, part: e }); continue; }
    if (m.kind === 'sys.summary' || src?.kind === 'summary') { dropped.push(e); continue; }
    dropped.push(e);
  }
  for (const [id, parts] of ofMasked) {
    const x = maskedByMsg.get(id);
    parts.sort((p, q) => q.tokens - p.tokens);
    x.part = parts[0];
    for (const e of parts.slice(1)) masked.push({ msg: id, cmp: x.cmp, stub: null, part: e });
  }
  const summarised = [...sums.values()];
  const litA = a.request?.litTokens || 0, litB = b.request?.litTokens || 0;
  const maskedNet = sum(masked, (x) => (x.stub?.tokens || 0) - (x.part?.tokens || 0));
  const sumNet = sum(summarised, (s) => (s.summary?.tokens || 0) - sum(s.folded));
  return {
    a: a.n, b: b.n,
    kept: { count: keptN, tokens: keptT },
    entered: added, left: dropped, masked, summarised, changed,
    cmps: cmps.map((c) => c.id),
    tokens: {
      a: a.usage?.in ?? sum(pa) + litA,
      b: b.usage?.in ?? sum(pb) + litB,
      entered: sum(added),
      left: sum(dropped),
      masked: maskedNet,
      summarised: sumNet,
      changed: sum(changed, (c) => c.to.tokens - c.from.tokens),
      lit: litB - litA,
    },
    byGroup: byGroup(added, dropped),
    need: [...need],
  };
}

/** Tokens that entered and left, by group of the context stack: {group: {in, out}}. */
function byGroup(added, dropped) {
  const g = {};
  for (const e of added) { const k = groupOf(e.kind); (g[k] ||= { in: 0, out: 0 }).in += e.tokens; }
  for (const e of dropped) { const k = groupOf(e.kind); (g[k] ||= { in: 0, out: 0 }).out += e.tokens; }
  return g;
}

/** The first entry of b's recipe where it stops being a's: a request's stable prefix, in entries, bytes and tokens. */
export function commonPrefix(a, b) {
  const ra = a?.request?.recipe || [], rb = b?.request?.recipe || [];
  let i = 0, bytes = 0, tokens = 0;
  for (; i < ra.length && i < rb.length; i++) {
    const x = ra[i], y = rb[i];
    const same = 'lit' in x ? 'lit' in y && x.lit === y.lit : x.h === y.h && (x.s || 0) === (y.s || 0) && x.len === y.len;
    if (!same) break;
    bytes += 'lit' in x ? 0 : x.len;
    tokens += x.tokens || 0;
  }
  const at = i < rb.length ? rb[i].at : b?.request?.bodyLen ?? 0;
  return { entries: i, at, tokens, first: i < rb.length && rb[i].h ? rb[i].h : null };
}
