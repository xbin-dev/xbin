// native/tools/nudge-words.mjs — the words of D334 the app ports: the
// workspace agent's Preferences switch "Let my agent send its tile agents
// on after a failure" (web/agent-prefs.js NUDGE, nudgeOn, nudgePatch), a
// tile agent's failure lines and their marks on its card
// (builtin-templates/agent/ws/words.js failureMark, failureLines,
// RESOLVED_BY) and the person's log's sentence for a preset
// (web/agent-chrome-words.js did) — over a corpus, for the Swift port's
// parity test (XbinCore: AgentNudgeWords.swift, AgentNudgeWordsTests). Run
// after any of them changes:
//
//   node native/tools/nudge-words.mjs > native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/nudge-words.json
//
// hack/agent-prefs.test.mjs fails while the checked-in file differs. Times
// are said in UTC (the Swift test reads them in UTC).
process.env.TZ = 'UTC';
const P = await import(new URL('../../web/agent-prefs.js', import.meta.url).href);
const W = await import(new URL('../../builtin-templates/agent/ws/words.js', import.meta.url).href);
const C = await import(new URL('../../web/agent-chrome-words.js', import.meta.url).href);

const NOW = Date.UTC(2026, 11, 14, 12, 0, 0);
const MIN = 60000, HOUR = 60 * MIN, DAY = 24 * HOUR;
const F = (id, o = {}) => ({ id, agent: 1, turn: id, atMs: NOW - id * 10 * MIN, error: `error ${id}: rate limit`, ...o });

// a tile agent's card at NOW: its state and its records (newest first, as the backend gives them)
const AGENTS = [
  { id: 1, status: 'failed', failures: [F(3, { msgId: 30 }), F(2, { resolvedMs: NOW - HOUR, resolvedBy: 'person' }), F(1, { resolvedMs: NOW - 2 * DAY, resolvedBy: 'preset', preset: 'resume' })] },
  { id: 2, status: 'idle', failures: [F(2, { msgId: 20, resolvedMs: NOW - MIN, resolvedBy: 'preset', preset: 'resume' })] },
  { id: 3, status: 'ended', failures: [F(4, { msgId: 40 })] },
  { id: 4, status: 'idle', failures: [F(5, { resolvedMs: NOW - 1000, resolvedBy: 'message' }), F(4, { resolvedMs: NOW - 2 * MIN, resolvedBy: 'resume' }),
    F(3, { resolvedMs: NOW - 3 * MIN }), F(2, { resolvedMs: NOW - 4 * MIN, resolvedBy: 'something new' })] },
  { id: 5, status: 'running' },
  { id: 6, status: 'failed', failures: [F(1)] },
  { id: 7, status: 'stopped', failures: [F(2, { msgId: 40 }), F(1, { msgId: 41, resolvedMs: NOW - DAY - MIN, resolvedBy: 'person' })] },
  { id: 8, status: 'idle', failures: [F(1, { resolvedMs: NOW - DAY + MIN, resolvedBy: 'person' })] },
];

const row = (preset, o = {}) => ({ ts: new Date(NOW).toISOString(), method: 'POST', path: '/api/xbin/delegate/term-sessions/3a27ea79ef90a827/nudge',
  tile: 'apps/invoices', class: 'act', effect: true, status: 200, sessions: ['3a27ea79ef90a827'], ...(preset ? { preset } : {}), ...o });

export const nudgeWords = {
  prefs: {
    title: P.NUDGE.title, label: P.NUDGE.label, line: P.NUDGE.line,
    on: [{}, { nudge: true }, { nudge: false }, { nudge: null }, { idleCompact: '1d' }].map((prefs) => ({ prefs, on: P.nudgeOn(prefs) })),
    patches: [[{}, true], [{}, false], [{ nudge: false }, true], [{ nudge: false }, false], [{ nudge: true }, false], [{ nudge: true }, true]]
      .map(([prefs, on]) => ({ prefs, on, patch: P.nudgePatch(prefs, on) })),
  },
  resolvedBy: W.RESOLVED_BY,
  recentMs: W.FAILURES.recentMs,
  max: W.FAILURES.max,
  now: NOW,
  cards: AGENTS.map((a) => ({ agent: a, lines: W.failureLines(a, NOW) })),
  marks: AGENTS.flatMap((a) => a.failures || []).map((f) => ({ failure: f, mark: W.failureMark(f) })),
  updates: [...W.updateMarks(AGENTS)].map(([msgId, marks]) => ({ msgId, marks, mark: W.updateMark(marks) })),
  did: [row('resume'), row('report'), row(''), row('resume', { refused: 'nothing was sent: a turn is running' }), row('resume', { dryRun: true })]
    .map((r) => ({ row: r, did: (({ text, strong, detail, icon, group }) => ({ text, strong, detail, icon, group }))(C.did(r)) })),
};

export default nudgeWords;

if (import.meta.url === `file://${process.argv[1]}`) process.stdout.write(`${JSON.stringify(nudgeWords, null, 1)}\n`);
