/**
 * trace/detect/window-unknown.js — the model's window was assumed or not
 * known (the study's finding 10). Our engine budgets its compactions from
 * the window: an assumed one may compact too early (wasted context) or too
 * late (a refused request). Only our engine chooses a budget, so only its
 * trajectories are judged; a coding agent's window is its own business.
 */
import { span } from './util.js';

const GUESS = new Set(['assumed', 'unknown']);

export const windowUnknown = {
  id: 'window-unknown',
  title: 'The window was assumed or not known',
  severity: 'info',
  needs: ['steps'],
  run(m, emit) {
    if (m.flavor !== 'engine') return;
    const w = m.head.window;
    const guessed = m.of('compaction').filter((c) => c.windowFrom == null ? !w : GUESS.has(c.windowFrom));
    if (w && !GUESS.has(w.from) && !guessed.length) return;
    const how = !w ? 'not known' : w.from === 'assumed' ? `assumed (${w.tokens} tokens)` : w.from === 'unknown' ? 'not known' : `${w.tokens} tokens (${w.from})`;
    emit({
      key: 'window', severity: guessed.length ? 'warn' : 'info',
      text: `The model's window was ${how}${m.head.models?.length ? ` for ${m.head.models.join(', ')}` : ''}${guessed.length ? `, and ${guessed.length} ${guessed.length === 1 ? 'compaction' : 'compactions'} budgeted from a window that was ${guessed.length === 1 ? 'a guess' : 'guesses'}: they may have run too early or too late` : ''}. An admin can set it on /xbin/llm (the provider's context windows).`,
      refs: guessed.length ? guessed.map((c) => `cmp:${c.id}`) : [`run:${m.root}`],
      calls: guessed.length ? span(guessed[0].before || guessed[0].after, guessed.at(-1).after || guessed.at(-1).before) : null,
      data: { window: w ? w.tokens : null, from: w ? w.from : 'unknown', compactions: guessed.map((c) => c.id) },
    });
  },
};
