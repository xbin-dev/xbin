// model/spent.js — what an answer took in tokens, for the line under it
// (D425): the model calls of its turn, counted as a run's are
// (model/fold.js spentBy): what was written, and what was read that no cache
// answered. Pure: node-tested in hack/agent-template-spent.test.mjs.
import { flowKit } from './flows.js';

/** turnTokens(messages, {from, t}): the tokens of the model calls between when a turn began and when its answer was stored. */
export function turnTokens(messages, { from = 0, t = 0 } = {}) {
  let n = 0;
  for (const m of messages || []) {
    if (!m.usage || m.role !== 'assistant' || m.created < from || m.created > t) continue;
    const u = m.usage, cached = (u.prompt_tokens_details || {}).cached_tokens ?? u.cached_tokens;
    n += (Number(u.completion_tokens) || 0) + (cached == null ? 0 : Math.max(0, (Number(u.prompt_tokens) || 0) - (Number(cached) || 0)));
  }
  return n;
}

const memo = new WeakMap(); // a row (one object for what it says) → its words
/** tokenWords(messages, row): "12k tokens" under a turn's last answer; '' where it is not worth a word (under a thousand) or not known. */
export function tokenWords(messages, row) {
  if (!row.foot || !row.from) return '';
  let w = memo.get(row);
  if (w === undefined) {
    const n = turnTokens(messages, row), K = flowKit();
    if (n >= 1000 && !K) return ''; // (its words are on their way: asked again)
    memo.set(row, (w = n >= 1000 ? `${K.tokenWords(n)} tokens` : ''));
  }
  return w;
}
