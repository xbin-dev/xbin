// compacted-seeds.mjs — a conversation whose earlier turns a compaction
// summarised, in each state its line has (model/compacted.js): the run views
// the page scripts (ws-compacted.mjs, compacted.mjs), the pictures
// (native-shots-ws.mjs) and hack/agent-template-compacted.test.mjs seed the
// fakes with. Each is a function: a fresh view, as GET /runs/{id}/view has it.

const past = { compacted: true };
const T = () => Math.floor(Date.now() / 1000) - 600;
const call = (id, name, args) => ({ id, type: 'function', function: { name, arguments: JSON.stringify(args) } });

// the compaction's step: id 5, after the first four messages
const base = { messages: 4, summaryTokens: 310, summaryId: 1, promptTokens: 41213, afterTokens: 14102, budget: 985000, overheadTokens: 12000, seq: 8 };
const SUMMARY = 'They asked which orders are late: **17**, Acme, by nine days; **21**, Globex, by four; **30**, Initech, by two.';

function talk(detail, { undo, step = {}, status = 'idle', more = [], extra = {} } = {}) {
  const t = T(), m = (id, role, content, x = {}) => ({ id, seq: id, runId: 1, role, content, created: t + id, ...x });
  const folded = !detail.undone;
  return { run: { id: 1, status },
    messages: [m(1, 'user', 'Which orders are late, and is anybody working on it?', folded ? past : {}),
      m(2, 'assistant', '', { toolCalls: [call('a', 'tile_call', { tile: 'sales/orders', method: 'GET', path: '/late' })], ...(folded ? past : {}) }),
      m(3, 'tool', '[{"id":17},{"id":21},{"id":30}]', { toolCallId: 'a', name: 'tile_call', ...(folded ? { ...past, masked: true } : {}) }),
      m(4, 'assistant', 'Three orders are late:\n\n- **17**, Acme, by nine days\n- **21**, Globex, by four\n- **30**, Initech, by two', folded ? past : {}),
      m(7, 'user', 'Who has the first?'), m(8, 'assistant', 'The agent of **Orders** is on it: the export stopped on Tuesday.'), ...more.map((x) => m(...x))],
    steps: [{ id: 5, runId: 1, seq: 4, kind: 'compaction', detail: JSON.stringify(detail), created: t + 5, ...step }],
    summaries: folded ? [{ step: 5, id: 1, uptoSeq: 4, messages: 4, at: t + 5, text: SUMMARY }] : [],
    ...(undo ? { undo } : {}), ...extra };
}

export const SCENES = {
  // after a rest, and it can be undone
  idle: () => talk({ ...base, reason: 'idle', idleMs: 9 * 3600e3 }, { undo: { step: 5, ok: true, tokens: 42300, limit: 985000 } }),
  // asked for
  asked: () => talk({ ...base, reason: 'asked' }, { undo: { step: 5, ok: true, tokens: 42300, limit: 985000 } }),
  // the budget's, on a model whose budget has room for it now
  budget: () => talk({ ...base, reason: 'budget', budget: 40000, budgetFrom: '60% of small\'s 66000-token window' }, { undo: { step: 5, ok: true, tokens: 42300, limit: 60000 } }),
  // …and as it mostly is: whole, it would be folded again at once
  cannot: () => talk({ ...base, promptTokens: 85100, reason: 'budget', budget: 60000, budgetFrom: '60% of small\'s 100000-token window' },
    { undo: { step: 5, ok: false, why: 'The whole conversation would be 86.2k tokens, and its context budget is 60k.', tokens: 86200, limit: 60000 } }),
  // asked for while a turn runs
  queued: () => talk({ ...base, reason: 'idle', idleMs: 9 * 3600e3 }, { status: 'running', undo: { step: 5, ok: true, tokens: 42300, limit: 985000, queued: true }, more: [[9, 'user', 'And the second?']] }),
  // undone
  undone: () => talk({ ...base, reason: 'idle', idleMs: 9 * 3600e3, undone: { at: T() + 9, step: 6, promptTokens: 15200, afterTokens: 42300 } }),
  // a step from before the figures, which can't be undone
  old: () => talk({ messages: 4, promptTokens: 985210, budget: 985000, reason: 'budget', budgetFrom: 'the workspace\'s setting (1000000)' }),
};
