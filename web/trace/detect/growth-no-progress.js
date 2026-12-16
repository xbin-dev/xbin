/**
 * trace/detect/growth-no-progress.js — the prompt grew over calls that
 * changed nothing (the study's finding 6).
 *
 * Between two calls of one conversation (a run's calls on one purpose and
 * model; a compaction starts it again) something new may enter: a tool
 * result not seen before in the trajectory, a word of the agent's to the
 * person, a message of the person's. A stretch of T.growthCalls calls or
 * more where nothing new entered, over which the prompt grew by T.growth
 * and T.growthTokens, is growth without progress: the context fills with
 * repeats. It needs the call index (the prompt's size per call); an event
 * log has none.
 */
import { T } from './thresholds.js';
import { span } from './util.js';

export const growthNoProgress = {
  id: 'growth-no-progress',
  title: 'The prompt grew without progress',
  severity: 'warn',
  needs: ['calls', 'steps'],
  async run(m, emit, t = T) {
    const { col, count } = m.calls;
    // what entered before each call: progress marks, by the call the step falls before
    const progress = new Uint8Array(count + 2);
    const seen = new Set();
    let k = 0;
    for (const s of m.steps) {
      if (++k % 2000 === 0) await m.tick();
      let n = 0;
      if (s.kind === 'tool') {
        if (!s.result || seen.has(s.result)) continue;
        seen.add(s.result);
        n = s.call > 0 ? s.call + 1 : m.callAt(s.at) + 1;
      } else if ((s.kind === 'msg' && (s.role === 'assistant' || s.role === 'user')) || s.kind === 'steer') {
        n = m.callAt(s.at) + 1;
      } else continue;
      if (n >= 1 && n <= count + 1) progress[n] = 1;
    }
    // walk each conversation: runs of calls with no progress between them
    const done = new Set();
    for (let start = 1; start <= count; start++) {
      if (done.has(start) || !['turn', 'harness'].includes(col.purpose[start - 1])) continue;
      const chain = [start];
      for (let n = start + 1; n <= count; n++) if (m.prev(n) === chain.at(-1)) chain.push(n);
      for (const n of chain) done.add(n);
      let a = 0;
      const flush = (b) => {
        if (b - a + 1 < t.growthCalls) return;
        const from = chain[a], to = chain[b];
        const i0 = col.in[from - 1], i1 = col.in[to - 1];
        if (i0 < 0 || i1 < 0 || i1 - i0 < Math.max(t.growthTokens, i0 * t.growth)) return;
        emit({
          key: `${from}`,
          title: `The prompt grew ${Math.round((i1 / i0 - 1) * 100)}% over ${b - a + 1} calls that brought nothing new`,
          text: `From call ${from} to call ${to} the prompt grew from ${i0} to ${i1} tokens, and between those calls no tool gave a result it had not given before and the agent said nothing to the person: the context filled with repeats.`,
          refs: chain.slice(a, b + 1).map((n) => `call:${n}`), calls: span(from, to),
          data: { from, to, tokensFrom: i0, tokensTo: i1, calls: b - a + 1 },
        });
      };
      for (let i = 1; i < chain.length; i++) {
        const n = chain[i];
        const compacted = (col.flags[n - 1] & 8) !== 0;
        // progress between chain[i-1] and n: anything that entered after the previous call began
        let moved = compacted;
        for (let x = chain[i - 1] + 1; x <= n && !moved; x++) if (progress[x]) moved = true;
        if (moved) { flush(i - 1); a = i; }
      }
      flush(chain.length - 1);
    }
  },
};
