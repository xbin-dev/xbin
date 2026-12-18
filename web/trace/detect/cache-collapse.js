/**
 * trace/detect/cache-collapse.js — the prompt cache collapsed after a
 * stable prefix (the study's finding 11), and the earliest part that
 * changed.
 *
 * In one conversation (a run's calls on one purpose and model), after
 * T.stableCalls calls whose prompts were mostly cached (T.stableShare), a
 * call whose cached tokens fell to about nothing (T.collapseShare of the
 * call before) while its prompt kept its size (T.keptPrompt): something
 * near the start of the prompt changed, and every token after it was paid
 * in full again. Not judged: a call right after a compaction (its prompt
 * was rewritten on purpose), or after a pause longer than a provider keeps
 * a prefix (T.cacheTtlMs: the cache expired). The two calls' parts are
 * compared in the order the provider reads them (model/order.js); the first that differs is named — a note
 * rewritten into the system prompt, a tool list that moved, a date line.
 * It needs cached tokens, which only a captured call has.
 */
import { T } from './thresholds.js';
import { dur } from './util.js';
import { firstChange, cacheVerdict } from '../model/cache.js';

const ok = (v) => typeof v === 'number' && v >= 0;

/** The first recipe entry where two recipes differ (model/cache.js; re-exported here, where kit revision 2 had it). */
export { firstChange };

export const cacheCollapse = {
  id: 'cache-collapse',
  title: 'The prompt cache collapsed',
  severity: 'warn',
  needs: ['calls', 'call'],
  async run(m, emit, t = T) {
    const { col, count } = m.calls;
    for (let n = 1; n <= count; n++) {
      if (!['turn', 'harness'].includes(col.purpose[n - 1]) || (col.flags[n - 1] & 8)) continue;
      const p = m.prev(n);
      if (!p) continue;
      const cn = col.cached[n - 1], cp = col.cached[p - 1], inN = col.in[n - 1], inP = col.in[p - 1];
      if (!ok(cn) || !ok(cp) || !ok(inN) || inP <= 0) continue;
      if (cn > t.collapseShare * cp || inN < t.keptPrompt * inP) continue;
      // a stable prefix before it
      let stable = true;
      for (let q = p, k = 0; k < t.stableCalls; k++, q = m.prev(q)) {
        if (!q || !ok(col.cached[q - 1]) || col.cached[q - 1] < t.stableShare * col.in[q - 1]) { stable = false; break; }
      }
      if (!stable) continue;
      const gap = m.calls.start(n) - (m.calls.start(p) + Math.max(0, col.ms[p - 1]));
      if (gap > t.cacheTtlMs) continue;
      const [a, b] = [await m.call(p), await m.call(n)];
      if (!a || !b) continue;
      // a break (model/cache.js): the prefix changed inside what the call before sent; unchanged, it is a miss (cache-miss)
      // a break (model/cache.js): the prompt changed inside what the call before sent, in the order the provider reads it
      const v = cacheVerdict(a, b, { gap, T: t });
      if (v.kind !== 'break' || v.cause === 'model') continue;
      const ch = { at: v.at, a: v.was ? { kind: v.partKind } : undefined, b: v.part ? { kind: v.partKind } : undefined };
      const was = v.was, now = v.part;
      let what = 'the request\'s envelope (its JSON around the parts)';
      if (now || was) {
        const meta = await m.parts([now, was].filter(Boolean));
        const pn = meta.get(now), pw = meta.get(was);
        const kind = (pn || pw)?.kind || ch.b?.kind || ch.a?.kind || 'part';
        const from = (pn || pw)?.source;
        what = `${now && was ? 'a new version of ' : now ? 'a new ' : 'the loss of '}${kind}${from?.name ? ` (${from.name})` : from?.file ? ` (${from.file})` : ''}, entry ${ch.at} of the recipe`;
      }
      emit({
        key: `${n}`,
        title: `The prompt cache collapsed at call ${n}`,
        text: `Cached tokens fell from ${cp} to ${cn} at call ${n} although the prompt kept its size (${inP} → ${inN} tokens) and the call came ${dur(Math.max(0, gap))} after the one before: the earliest change is ${what}, and every token after it was paid in full again.`,
        refs: [`call:${n}`, ...(now ? [`part:${now}`] : []), ...(was && was !== now ? [`part:${was}`] : []), `call:${p}`],
        calls: [p, n],
        data: { call: n, prev: p, cachedBefore: cp, cachedAfter: cn, in: inN, part: now, was, entry: ch ? ch.at : -1 },
      });
    }
  },
};
