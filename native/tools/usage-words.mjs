// native/tools/usage-words.mjs — the words of a person's coding agents'
// account and plan usage (web/agent-usage-words.js, D360) over a corpus of
// GET /agent/usage snapshots, for the Swift port's parity test (XbinCore:
// AgentUsage.swift, AgentUsageTests). Run after either changes:
//
//   node native/tools/usage-words.mjs > native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/usage-words.json
//
// hack/agent-usage.test.mjs fails while the checked-in file differs.
const W = await import(new URL('../../web/agent-usage-words.js', import.meta.url).href);

const NOW = Date.parse('2026-12-17T12:00:00Z');
const at = (min) => new Date(NOW + min * 60000).toISOString().replace('.000Z', 'Z');
const meter = (id, label, pct, window, resetMin, status) => ({ meterId: id, ...(label ? { label } : {}), ...(pct != null ? { usedPercent: pct } : {}),
  ...(window ? { window } : {}), ...(resetMin != null ? { resetsAt: at(resetMin) } : {}), ...(status ? { status } : {}) });

// the snapshots a person may have: each adapter's, each sign-in's kind, a
// used-up plan, signed out, amounts without a percentage, nothing yet
export const SNAPS = {
  claudeMax: { key: 'home:claude', harness: 'claude', source: 'home', state: 'authenticated', accountAt: NOW - 12 * 60000, quotaAt: NOW - 3 * 60000,
    account: { label: 'Claude Max', email: 'ada@example.com', organization: 'Example Org', active: true, kind: 'account', plan: 'max' },
    quota: { pools: [{ poolId: 'plan', label: 'Plan usage', state: 'available', meters: [meter('five_hour', '5-hour limit', 23, 'PT5H', 134, 'ok'), meter('seven_day', 'Weekly limit', 41.5, 'P7D', 4 * 1440 + 30)] },
      { poolId: 'extra_usage', label: 'Extra usage', description: 'Extra usage is not set up', state: 'unavailable', meters: [] }] } },
  claudeToken: { key: 'saved:si_1', harness: 'claude', source: 'saved', signin: 'si_1', state: 'authenticated', accountAt: NOW - 30000,
    account: { label: 'Claude subscription', description: 'OAuth token', active: true, kind: 'account' }, quota: { pools: [] }, quotaAt: NOW - 30000 },
  claudeTokenTurned: { key: 'saved:si_1', harness: 'claude', source: 'saved', signin: 'si_1', state: 'authenticated', accountAt: NOW - 3 * 3600000, quotaAt: NOW - 2 * 86400000,
    account: { label: 'Claude subscription', description: 'OAuth token', active: true, kind: 'account' },
    quota: { pools: [{ poolId: 'plan', label: 'Plan usage', state: 'available', meters: [meter('five_hour', '5-hour limit', 87, 'PT5H', 45, 'warning'), meter('seven_day', 'Weekly limit', 12, 'P7D', 6 * 1440)] }] } },
  claudeKey: { key: 'saved:si_2', harness: 'claude', source: 'saved', signin: 'si_2', state: 'authenticated', accountAt: NOW - 60000,
    account: { label: 'Anthropic API key', description: 'ANTHROPIC_API_KEY', active: true, kind: 'api_key' } },
  codexPlus: { key: 'home:codex', harness: 'codex', source: 'home', state: 'authenticated', accountAt: NOW - 5 * 60000, quotaAt: NOW - 5 * 60000,
    account: { label: 'ChatGPT Plus', email: 'ada@example.com', organization: 'Example Workspace', active: true },
    quota: { pools: [{ poolId: 'codex', meters: [meter('primary', '5h limit', 62, 'PT5H', 90), meter('secondary', 'Weekly limit', 100, 'P7D', 2 * 1440, 'exceeded')] }] },
    exceeded: { poolId: 'codex', meterId: 'secondary', resetsAt: at(2 * 1440) }, exceededAt: NOW - 5 * 60000 },
  codexKey: { key: 'home:codex', harness: 'codex', source: 'home', state: 'authenticated', accountAt: NOW, account: { label: 'OpenAI API key', active: true }, quota: { pools: [] }, quotaAt: NOW },
  signedOut: { key: 'home:claude', harness: 'claude', source: 'home', state: 'unauthenticated', accountAt: NOW - 60000 },
  nameOnly: { key: 'home:gemini', harness: 'gemini', source: 'home', state: 'authenticated', accountAt: NOW - 90000, account: { label: 'Gemini', name: 'Ada L.', active: true } },
  amounts: { key: 'home:codex', harness: 'codex', source: 'home', state: 'authenticated', accountAt: NOW, quotaAt: NOW - 61 * 60000,
    account: { label: 'ChatGPT Team', email: 'ada@example.com' },
    quota: { pools: [{ poolId: 'credits', label: 'Credits', state: 'available', meters: [{ meterId: 'balance', unit: 'credits', remaining: 380 },
      { meterId: 'spend_cap', label: 'Monthly spend limit', window: 'P1M', unit: 'USD', used: 12.4, limit: 50, resetsAt: at(9 * 1440) }, { meterId: 'odd' }] }] } },
  pastReset: { key: 'home:claude', harness: 'claude', source: 'home', state: 'authenticated', accountAt: NOW - 2 * 86400000, quotaAt: NOW - 86400000,
    account: { label: 'Claude Pro', email: 'ada@example.com' }, quota: { pools: [{ poolId: 'plan', meters: [meter('five_hour', null, 100, 'PT5H', -10, 'exceeded')] }] },
    exceeded: { poolId: 'plan', meterId: 'five_hour', resetsAt: at(-10) } },
};

// the rows Settings draws: a snapshot (or none) with the sign-in's kind
const ROWS = [['claudeMax', ''], ['claudeToken', 'setup-token'], ['claudeTokenTurned', 'setup-token'], ['claudeKey', 'api-key'], ['codexPlus', ''], ['codexKey', ''],
  ['signedOut', ''], ['nameOnly', ''], ['amounts', ''], ['pastReset', ''], [null, 'setup-token'], [null, 'api-key'], [null, '']];

export const usageWords = {
  now: NOW,
  words: W.USAGE,
  snaps: SNAPS,
  rows: ROWS.flatMap(([name, kind]) => [true, false].map((showEmail) => ({ snap: name, kind, showEmail, view: W.usageView(name ? SNAPS[name] : null, { kind, showEmail, now: NOW }) }))),
  headers: [...Object.keys(SNAPS), null].map((name) => ({ snap: name, view: W.headerView(name ? SNAPS[name] : null, NOW) })),
  spans: [1, 30000, 60000, 59 * 60000, 3600000, 3600000 + 14 * 60000, 23 * 3600000 + 59 * 60000, 86400000, 36 * 3600000, 7 * 86400000].map((ms) => ({ ms, words: W.spanWords(ms) })),
  windows: ['PT5H', 'P7D', 'P1W', 'P1M', 'PT30M', 'P2D', 'P1Y', '', 'weekly', 'P'].map((w) => ({ window: w, words: W.windowWords(w) })),
  resets: [null, 'nope', at(-1), at(0), at(1), at(134), at(1440 * 4 + 30)].map((iso) => ({ resetsAt: iso, words: W.resetWords(iso, NOW) })),
  seen: [0, NOW, NOW - 59000, NOW - 60000, NOW - 12 * 60000, NOW - 3 * 3600000, NOW - 2 * 86400000].map((ms) => ({ ms, words: W.seenWords(ms, NOW) })),
};

export default usageWords;

if (import.meta.url === `file://${process.argv[1]}`) process.stdout.write(`${JSON.stringify(usageWords, null, 1)}\n`);
