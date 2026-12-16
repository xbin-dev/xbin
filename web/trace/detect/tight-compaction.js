/**
 * trace/detect/tight-compaction.js — tight or rapid compactions (the
 * study's finding 9): a compaction whose budget left less room than it
 * should (`tight`, our engine's word), or two of one run T.rapidCalls calls
 * apart or closer — the budget does not hold what the run needs, and each
 * compaction costs a summary call and the cache. A second one the person
 * asked for (/compact) is theirs to choose; a pair read from requests that
 * shrank (a connector capture: reason `inferred`) is said as possible —
 * the harness may have been asked too.
 */
import { T } from './thresholds.js';
import { span, groupBy } from './util.js';

export const tightCompaction = {
  id: 'tight-compaction',
  title: 'A tight or rapid compaction',
  severity: 'warn',
  needs: ['steps'],
  run(m, emit, t = T) {
    for (const [, list] of groupBy(m.of('compaction'), (c) => c.run)) {
      for (let i = 0; i < list.length; i++) {
        const c = list[i];
        if (c.tight) {
          emit({
            key: `tight-${c.id}`, title: 'A compaction ran on a tight budget',
            text: `Compaction ${c.id} kept to a budget of ${c.budget ?? 'an unknown number of'} tokens${c.budgetFrom ? ` (${c.budgetFrom})` : ''}, which left less room than the run needs: the agent's own part of the prompt${c.overheadTokens ? ` (${c.overheadTokens} tokens)` : ''} takes most of it.`,
            refs: [`cmp:${c.id}`], calls: span(c.before, c.after || c.before),
            data: { compaction: c.id, budget: c.budget, overheadTokens: c.overheadTokens, window: c.window },
          });
        }
        const p = list[i - 1];
        // the person asking for the second (/compact) is their choice, not the budget's
        if (p && p.before > 0 && c.before > 0 && c.before - p.before <= t.rapidCalls && c.reason !== 'asked') {
          emit({
            key: `rapid-${c.id}`, title: `Two compactions ${c.before - p.before} ${c.before - p.before === 1 ? 'call' : 'calls'} apart`,
            possible: [p, c].some((x) => x.reason === 'inferred'),
            text: `Compaction ${c.id} came ${c.before - p.before === 0 ? 'right after' : `${c.before - p.before} calls after`} ${p.id}: what the first freed did not last a turn — the budget is too small for what this run carries.`,
            refs: [`cmp:${p.id}`, `cmp:${c.id}`], calls: span(p.before, c.after || c.before),
            data: { first: p.id, second: c.id, calls: c.before - p.before },
          });
        }
      }
    }
  },
};
