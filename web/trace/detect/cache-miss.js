/**
 * trace/detect/cache-miss.js — the provider read much less from its prompt
 * cache than it could have, though the prefix was unchanged (D366;
 * model/cache.js says the terms).
 *
 * In one conversation (a run's calls on one purpose), a call whose cached
 * tokens fell well below the prompt the call before sent (the call index
 * alone: T.cacheSlack, T.missShare) has its two recipes compared entry by
 * entry. When the prefix changed inside what the call before sent, it is a
 * cache break (cache-collapse names the part, after a stable prefix); when
 * it did not, the provider could have read it all and did not: a miss, with
 * its likely cause — the gap since the call before when it is longer than a
 * provider is known to keep a prefix (T.cacheTtlMs: said as the gap), the
 * wire or the upstream changed, the conversation read nothing on almost
 * every call (caching likely off), else not known. It needs cached tokens,
 * which only a captured call has.
 */
import { T } from './thresholds.js';
import { dur } from './util.js';
import { tok } from '../words.js';
import { CacheLedger } from '../model/cache.js';

const CAUSE = {
  gap: (v) => `likely the gap: it came ${dur(v.gap)} after the call before, longer than a provider is known to keep a prefix`,
  upstream: () => 'likely the route: the wire or the upstream that served it changed',
  off: () => 'likely caching itself: this conversation read nothing from the cache on almost every call',
  unknown: () => 'the cause is not known from the trajectory (the provider routed it elsewhere, or evicted the prefix early)',
};

/** The TrajModel's columns as the ledger reads a CallIndex. */
function indexOf(m) {
  const { col, count } = m.calls;
  const get = (k, n) => col[k]?.[n - 1];
  return {
    count,
    num: (k, n) => { const v = get(k, n); return typeof v === 'number' ? v : -1; },
    str: (k, n) => String(get(k, n) ?? ''),
    ixOf: (k, n) => get(k, n) ?? '',
    flag: (n, f) => ((col.flags?.[n - 1] || 0) & (f === 'compacted' ? 8 : f === 'switched' ? 32 : 0)) !== 0,
  };
}

/**
 * The cache ledger of a detectors' run, one for every cache detector of it (the drops' two requests read once):
 * kept on the TrajModel, by the thresholds it judges with.
 */
export function ledgerFor(m, t = T) {
  const kept = m._cacheLedgers || (m._cacheLedgers = new Map());
  let L = kept.get(t);
  if (!L) kept.set(t, (L = new CacheLedger(indexOf(m), { read: (n) => m.call(n), T: t })));
  return L;
}

export const cacheMiss = {
  id: 'cache-miss',
  title: 'The provider read less from its cache than it could have',
  severity: 'warn',
  needs: ['calls', 'call'],
  cols: ['wire'],
  async run(m, emit, t = T) {
    const L = ledgerFor(m, t);
    for (const n of L.suspects(Infinity)) {
      const v = await L.read(n);
      if (v.kind !== 'miss') continue;
      const cause = CAUSE[v.cause] || CAUSE.unknown;
      emit({
        key: `${n}`,
        title: `Call ${n} read ${tok(v.cached)} from the cache; ${tok(v.could)} could have been`,
        severity: v.cause === 'gap' ? 'info' : 'warn',
        text: `The call before it (call ${v.prev}) sent the same first ${tok(v.could)} tokens (estimated from their entries), but the provider read only ${tok(v.cached)} of them from its cache: ${tok(v.missed)} tokens were sent and billed in full again. ${cause(v)}.`,
        refs: [`call:${n}`, `call:${v.prev}`],
        calls: [v.prev, n],
        data: { call: n, prev: v.prev, cached: v.cached, could: Math.round(v.could), missed: Math.round(v.missed), cause: v.cause, gap: v.gap },
      });
    }
  },
};
