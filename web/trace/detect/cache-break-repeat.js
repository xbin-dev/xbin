/**
 * trace/detect/cache-break-repeat.js — one part keeps breaking the prompt
 * cache (D373; model/cache.js says the terms).
 *
 * In one conversation (a run's calls on one purpose), the same part — its
 * kind and where it came from — changed on T.breakRepeat calls or more, and
 * each time the provider could read the prompt from its cache only up to it:
 * everything after it was sent and billed again. One break is an edit (a
 * note written once); the same part breaking it again and again is how the
 * prompt is built — a live section, like a workspace agent's coordination
 * block 4.8k tokens into its system prompt, rewritten before every call
 * (the real-model run's s37). cache-collapse never names it: it wants a
 * stable prefix before the collapse, and this one is never stable.
 *
 * Quiet for what is expected to change: the conversation's own tail (a
 * change in the call before's last message: its text, its reminder), a
 * compaction's rewrite, a model switch. The breaks are the ledger's
 * verdicts from two recipes each, in the provider's order (model/order.js),
 * bounded by the provider's count. Severity by the share of the
 * conversation's input the breaks cost: T.breakRepeatWarn, T.breakRepeatBad.
 * Its place in the graph is the first break. It needs cached tokens, which
 * only a captured call has.
 */
import { T } from './thresholds.js';
import { ledgerFor } from './cache-miss.js';
import { tok, pct, kindWords, provWords } from '../words.js';

/** Where a part came from, as one key and in words: its kind and its provenance (the source's, when it holds the part). */
function identity(kind, meta) {
  const s = meta?.source;
  const from = s && s.kind && s.kind !== 'unknown' ? `${s.kind}:${s.name || s.file || s.id || ''}` : '';
  return { key: `${kind}|${from}`, words: `${kindWords(kind)}${from ? ` (${provWords(s)})` : ''}` };
}

export const cacheBreakRepeat = {
  id: 'cache-break-repeat',
  title: 'A part keeps breaking the prompt cache',
  severity: 'warn',
  needs: ['calls', 'call'],
  cols: ['wire'],
  async run(m, emit, t = T) {
    const L = ledgerFor(m, t);
    for (const n of L.suspects(Infinity)) await L.read(n);
    const conv = (n) => `${L.calls.ixOf('run', n)}\u0000${L.calls.ixOf('purpose', n)}`;
    // each conversation's input, the provider's count
    const input = new Map();
    for (let n = 1; n <= L.n; n++) input.set(conv(n), (input.get(conv(n)) || 0) + Math.max(0, L.calls.num('in', n)));
    // its breaks at a part, not at its tail
    const breaks = [];
    for (const [n, v] of L.verdicts) if (v.kind === 'break' && v.cause === 'part' && !v.tail && (v.part || v.was)) breaks.push(v);
    if (!breaks.length) return;
    const meta = await m.parts([...new Set(breaks.flatMap((v) => [v.part, v.was].filter(Boolean)))]);
    const groups = new Map();
    for (const v of breaks.sort((a, b) => a.n - b.n)) {
      const id = identity(v.partKind, meta.get(v.part) || meta.get(v.was));
      const key = `${conv(v.n)}\u0000${id.key}`;
      let g = groups.get(key);
      if (!g) groups.set(key, (g = { id, conv: conv(v.n), list: [] }));
      g.list.push(v);
    }
    for (const g of groups.values()) {
      if (g.list.length < t.breakRepeat) continue;
      const lost = g.list.reduce((s, v) => s + v.lost, 0), total = input.get(g.conv) || 0;
      const share = total > 0 ? lost / total : 0;
      const first = g.list[0], calls = g.list.map((v) => v.n);
      const run = L.calls.str('run', first.n);
      emit({
        key: `${run}|${L.calls.str('purpose', first.n)}|${g.id.key}`,
        title: `${g.id.words[0].toUpperCase()}${g.id.words.slice(1)} broke the prompt cache on ${calls.length} calls`,
        severity: share >= t.breakRepeatBad ? 'bad' : share >= t.breakRepeatWarn ? 'warn' : 'info',
        text: `In one conversation (run ${run}) ${g.id.words} changed on ${calls.length} calls (${calls.slice(0, 12).join(', ')}${calls.length > 12 ? ', …' : ''}): each time the provider could read the prompt from its cache only up to it, and everything after it was sent and billed again — ${tok(lost)} tokens in all (estimated from the parts), ${pct(share)} of the conversation's input. A part that changes on every call costs everything after it, every time.`,
        refs: [...calls.slice(0, 16).map((n) => `call:${n}`), ...[...new Set(g.list.map((v) => v.part).filter(Boolean))].slice(0, 8).map((h) => `part:${h}`)],
        calls: [first.n, first.n],
        data: { kind: first.partKind, from: g.id.words, calls, lost: Math.round(lost), in: total, share: Math.round(share * 1000) / 1000 },
      });
    }
  },
};
