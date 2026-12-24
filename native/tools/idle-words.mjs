// native/tools/idle-words.mjs — the words and choices of the workspace
// agent's "Summarise a conversation after it has rested" preference
// (web/agent-prefs.js IDLE, idleChoice, idleMs, idleSpan, idlePatch; D327)
// over a corpus of values, for the Swift port's parity test (XbinCore:
// AgentIdleWords.swift, AgentIdleWordsTests). Run after either changes:
//
//   node native/tools/idle-words.mjs > native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/idle-words.json
//
// hack/agent-prefs.test.mjs fails while the checked-in file differs.
const P = await import(new URL('../../web/agent-prefs.js', import.meta.url).href);

// what a person's preferences may hold: unset, each choice, the same length written otherwise, an API's own durations,
// the engine's other words for never, and what it wouldn't take (xbind refuses it; a hand-edited file)
const VALUES = [undefined, '', '1h', '6h', '1d', '7d', 'off', 'never', '0', ' 1D ', '24h', '60m', '168h', '360m', '0.25d',
  '90m', '1h30m', '12h', '36h', '1.5d', '2d', '14d', '45m', '1m', '366d', '61m', '+2h',
  '30s', '367d', '1w', 'soon', '-1h', 'd', '1.5.5h', '0s'];

export const idleWords = {
  title: P.IDLE.title,
  line: P.IDLE.tip, // (the web's tip; the app's line)
  unset: P.IDLE.unset,
  choices: P.IDLE.choices,
  customExample: P.IDLE.custom('90 minutes'),
  values: VALUES.map((v) => ({ idleCompact: v ?? null, ms: P.idleMs(v), choice: P.idleChoice(v === undefined ? {} : { idleCompact: v }) })),
  spans: [60000, 90 * 60000, 3600000, 2 * 3600000, 36 * 3600000, 86400000, 2 * 86400000, 7 * 86400000, 61 * 60000, 90500].map((ms) => ({ ms, span: P.idleSpan(ms) })),
  // a pick on the control: what it saves (null: nothing changes)
  patches: [[{}, '6h'], [{}, '1d'], [{}, 'off'], [{}, '90m'], [{ idleCompact: '1d' }, '1d'], [{ idleCompact: '24h' }, '1d'],
    [{ idleCompact: '24h' }, '6h'], [{ idleCompact: '90m' }, '90m'], [{ idleCompact: '90m' }, '1h'], [{ idleCompact: 'never' }, 'off'],
    [{ idleCompact: 'off' }, '7d']].map(([prefs, value]) => ({ prefs, value, patch: P.idlePatch(prefs, value) })),
};

export default idleWords;

if (import.meta.url === `file://${process.argv[1]}`) process.stdout.write(`${JSON.stringify(idleWords, null, 1)}\n`);
