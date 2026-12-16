/**
 * trace/detect/big-part.js — one part over T.bigShare of a prompt (the
 * study's finding 12): a tool output, a pasted log, an instruction file
 * that crowds out everything else the model reads.
 *
 * A part's share of a prompt is greatest at the call it entered (prompts
 * grow until a compaction), so only the calls where something large can
 * have entered are read whole: each conversation's first call, a call right
 * after a compaction, and a call whose prompt grew by T.bigShare at once.
 * Each part is named once, at its largest share; prompts under
 * T.bigMinPrompt tokens are not judged. Shares are of the provider's
 * total, the part's tokens estimated (the recipe says so); an event log
 * has no prompts.
 */
import { T } from './thresholds.js';
import { span } from './util.js';

export const bigPart = {
  id: 'big-part',
  title: 'One part is most of a prompt',
  severity: 'info',
  needs: ['calls', 'call'],
  async run(m, emit, t = T) {
    const { col, count } = m.calls;
    const best = new Map(); // part → {n, tokens, share, kind}
    for (let n = 1; n <= count; n++) {
      const inN = col.in[n - 1];
      if (!(inN >= t.bigMinPrompt)) continue;
      const p = m.prev(n);
      const grew = p ? inN - Math.max(0, col.in[p - 1]) : inN;
      if (p && !(col.flags[n - 1] & 8) && grew < t.bigShare * inN) continue;
      const c = await m.call(n);
      if (!c) continue;
      const sum = new Map();
      for (const e of c.request.recipe) if (e.h) { const x = sum.get(e.h) || { tokens: 0, kind: e.kind }; x.tokens += e.tokens || 0; sum.set(e.h, x); }
      for (const [h, x] of sum) {
        const share = x.tokens / inN;
        if (share <= t.bigShare) continue;
        const was = best.get(h);
        if (!was || share > was.share) best.set(h, { n, tokens: x.tokens, share, kind: x.kind, prompt: inN });
      }
      await m.tick();
    }
    for (const [h, x] of best) {
      const pct = Math.round(x.share * 100);
      emit({
        key: h.slice(0, 16), severity: x.share >= t.bigWarn ? 'warn' : 'info',
        title: `One ${x.kind} part is ${pct}% of a prompt`,
        text: `A ${x.kind} part of about ${x.tokens} tokens (estimated) was ${pct}% of call ${x.n}'s ${x.prompt}-token prompt: the model read it more than anything else there.`,
        refs: [`part:${h}`, `call:${x.n}`], calls: span(x.n),
        data: { part: h, kind: x.kind, tokens: x.tokens, share: Math.round(x.share * 1000) / 1000, call: x.n, prompt: x.prompt },
      });
    }
  },
};
