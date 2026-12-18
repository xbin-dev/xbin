// native/tools/screen-words.mjs — what the web says of the workspace agent's
// screen lines (D362), for the app's port (XbinCore: DelegationPlanWords,
// DelegationWords, DelegationOutline, AgentPlanRows; ScreenWordsTests):
// plans of `screen.new`, `screen.layout` and `screen.set` lines as xbind
// answers them (internal/broker screenline*.go), each line's tag, whether
// it is known and named in an Apply's knows, its state, its before and
// after (xbind's outline, a line a block with its indent kept), its
// warnings and its notes (a note without a caps tag of its own is a NOTE:
// web/bx-agent-changes.js `noteOf`, read out of that file — a Lit module
// node can't import); the person's log's row; a decided plan's rows on the
// agent's page (ws/plan-rows.js); the Preferences switch (web/agent-prefs.js
// SCREENS; XbinCore AgentScreensWords). Run after any of them changes:
//
//   node native/tools/screen-words.mjs > native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/screen-words.json
//
// hack/delegation-words.test.mjs fails while the checked-in file differs.
import fs from 'node:fs';

const W = await import(new URL('../../web/agent-chrome-words.js', import.meta.url).href);
const P = await import(new URL('../../web/agent-plan-words.js', import.meta.url).href);
const PR = await import(new URL('../../builtin-templates/agent/ws/plan-rows.js', import.meta.url).href);
const PF = await import(new URL('../../web/agent-prefs.js', import.meta.url).href); // the Preferences switch (SCREENS, screensOn, screensPatch)

const CH = fs.readFileSync(new URL('../../web/bx-agent-changes.js', import.meta.url), 'utf8');
const noteSrc = /^const noteOf = (\(w\) => .*);$/m.exec(CH);
if (!noteSrc) throw new Error('web/bx-agent-changes.js: noteOf is not where it was — port it again');
const noteOf = new Function('warning', `return ${noteSrc[1]};`)(W.warning);
// bx-agent-changes.js outlined(): a state of more than one line is drawn a line a block, its indent kept ('\u00a0' for an empty one)
if (!/function outlined\(t\) \{\n {2}if \(typeof t !== 'string' \|\| !t\.includes\('\\n'\)\) return t;\n {2}return t\.split\('\\n'\)\.map\(\(l\) => html`<span class="ol" style=\$\{`--i:\$\{l\.length - l\.trimStart\(\)\.length\}`\}>\$\{l\.trimStart\(\) \|\| '\\u00a0'\}<\/span>`\);/.test(CH)) {
  throw new Error('web/bx-agent-changes.js: outlined() changed — port it again');
}
const outlined = (t) => (typeof t !== 'string' || !t.includes('\n') ? null : t.split('\n').map((l) => ({ indent: l.length - l.trimStart().length, text: l.trimStart() || '\u00a0' })));

const t = (s) => `2026-12-18T${s}Z`;
const SHARED = 'SHARED: everyone in Sales sees this screen: the change is theirs too';
const EVERYONE = 'EVERYONE: every new person starts with this screen as their Home';
const MODE_NOTE = 'the screen is a Canvas: its mode places the tiles by its own rule (drag to arrange, or make the screen Tiled)';
const HOME_FIRST = 'your screens are empty: xbin adds your Home screen first (the workspace default screen, as your shell would)';
const CLAMPED = 'apps/crm: 8×2 is outside what its card allows, so 4×2';
const TILED = 'Side by side:\n  apps/note (size 2)\n  One above the other:\n    apps/crm\n    apps/mail';
const TILED_BEFORE = 'Side by side:\n  apps/note\n  apps/crm';
const CARDS = '1. apps/note (4×3)\n2. apps/crm (4×2)\n3. apps/mail (4 wide, height by its content)';
const PS = (id, items, o = {}) => ({ id, user: 'ana', agent: 'xbin/wsagent', plan: true, session: 'h1', title: 'Screens for the sales work', state: 'proposed',
  created: t('09:00:00'), expires: '2026-12-25T09:00:00Z', items, ...o });
const NEW = (n, o = {}) => ({ n, kind: 'screen.new', args: { name: 'Sales', layout: { row: [{ tile: 'apps/note', size: 2 }, { col: ['apps/crm', 'apps/mail'] }] } },
  line: 'Add the screen “Sales” to your screens: Tiled, 3 tiles', before: { tiles: [] }, after: { tiles: ['apps/note', 'apps/crm', 'apps/mail'] }, afterText: TILED,
  undoByHand: 'close the screen “Sales” (its tab’s ×)', why: 'The three you use together.', ...o });
const PHONE = (n, o = {}) => ({ n, kind: 'screen.new', args: { name: 'Pager', phone: true, layout: ['apps/note', { tile: 'apps/crm', span: 8, rows: 2 }, { tile: 'apps/mail', rows: 'auto' }] },
  line: 'Add the phone screen “Pager” to your screens: 3 cards', before: { tiles: [] }, after: { tiles: ['apps/note', 'apps/crm', 'apps/mail'] }, afterText: CARDS,
  notes: [CLAMPED], why: 'On call from the phone.', ...o });
const LAYOUT = (n, o = {}) => ({ n, kind: 'screen.layout', args: { screen: 'me/home', layout: { row: [{ tile: 'apps/note', size: 2 }, { col: ['apps/crm', 'apps/mail'] }] } },
  line: 'Arrange your screen “Home”: adds apps/mail', before: { tiles: ['apps/note', 'apps/crm'] }, after: { tiles: ['apps/note', 'apps/crm', 'apps/mail'] },
  beforeText: TILED_BEFORE, afterText: TILED, inverse: { kind: 'screen.layout', args: { screen: 'me/home', layout: { row: ['apps/note', 'apps/crm'] } } }, ...o });
const sets = [
  // the person's own: a Tiled screen, a phone screen with a size clamped, one arranged, one renamed, a Canvas with the mode's note
  PS('sc_own', [NEW(1), PHONE(2), LAYOUT(3),
    { n: 4, kind: 'screen.set', args: { screen: 'me/home', name: 'Start', icon: '🚦' }, line: 'Rename your screen “Home” to “Start”; give it the emoji 🚦',
      before: { name: 'Home', mode: 'tiled' }, after: { name: 'Start', icon: '🚦', mode: 'tiled' }, beforeText: 'Tiled, “Home”', afterText: 'Tiled, “Start”' },
    { n: 5, kind: 'screen.layout', args: { screen: 'me/board', layout: ['apps/note', 'apps/crm'] }, line: 'Arrange your screen “Board”: adds apps/crm',
      before: { tiles: ['apps/note'] }, after: { tiles: ['apps/note', 'apps/crm'] }, beforeText: 'apps/note', afterText: 'apps/note\napps/crm', notes: [MODE_NOTE],
      undoByHand: 'take apps/crm off the screen “Board”' }]),
  // a first screen into an empty layout (Home seeded first); a phone screen beside it
  PS('sc_first', [PHONE(1, { notes: [HOME_FIRST, CLAMPED] })]),
  // shared screens: an org's (its warning: unticked), the workspace default (an admin's line, warned), one a member may not change,
  // one whose tiles the agent may not all see (the count kept), one blocked
  PS('sc_shared', [
    LAYOUT(1, { args: { screen: 'org/sales/s1', layout: ['apps/crm', 'apps/note'] }, line: 'Arrange the screen “Support” of Sales: adds apps/note', warnings: [SHARED],
      before: { tiles: ['apps/crm'], others: 2 }, after: { tiles: ['apps/crm', 'apps/note'], others: 2 }, beforeText: 'apps/crm\nand 2 more tiles your agent can\'t see, kept as they are',
      afterText: 'apps/crm\napps/note\nand 2 more tiles your agent can\'t see, kept as they are', notes: [MODE_NOTE.replace('a Canvas', 'Document')] }),
    NEW(2, { args: { for: 'everyone', mode: 'doc', layout: ['apps/note'] }, line: 'Set up the workspace default screen: Document, 1 tile', admin: true, warnings: [EVERYONE],
      after: { tiles: ['apps/note'] }, afterText: 'apps/note', notes: ['the workspace default screen has no name of its own: it shows as Home'] }),
    NEW(3, { args: { name: 'Board', for: 'org:sales', layout: ['apps/crm'] }, line: 'Add the screen “Board” to Sales\'s screens: Tiled, 1 tile', needsAdmin: true, warnings: [SHARED],
      after: { tiles: ['apps/crm'] }, afterText: 'apps/crm' }),
    LAYOUT(4, { blocked: 'apps/payroll is not a tile your agent may use in this conversation', line: 'Arrange the screen me/home', before: undefined, after: undefined, beforeText: undefined, afterText: undefined }),
  ], { user: 'ana' }),
  // decided: applied with what xbind made, one failed as stale, one rejected
  PS('sc_done', [NEW(1, { result: 'applied', out: { screen: 'me/k3j2x9a' } }), PHONE(2, { result: 'applied', out: { screen: 'me/p8q2' } }),
    LAYOUT(3, { result: 'stale', error: 'the screen changed since the plan was proposed: nothing was applied — ask your agent to propose it again' }),
    { n: 4, kind: 'screen.set', args: { screen: 'me/home', mode: 'tiled' }, line: 'Make your screen “Home” Tiled (it is a Canvas now)', result: 'rejected',
      before: { name: 'Home', mode: 'canvas' }, after: { name: 'Home', mode: 'tiled' }, beforeText: 'Canvas, “Home”', afterText: 'Tiled, “Home”' }], { state: 'partial', decided: t('09:30:00') }),
].map((c) => JSON.parse(JSON.stringify(c)));

// the person's log: a screen line applied as them, one that failed
const audit = [
  { ts: t('10:00:00'), method: 'PUT', path: '/api/xbin/prefs/layout', class: 'changeset:screen.new', effect: true, status: 200 },
  { ts: t('10:00:01'), method: 'PUT', path: '/api/xbin/screens/org', class: 'changeset:screen.layout', effect: true, status: 409 },
  { ts: t('10:00:02'), method: 'PUT', path: '/api/xbin/prefs/layout', class: 'changeset:screen.set', effect: true, status: 200 },
  { ts: t('10:00:03'), method: 'POST', path: '/api/xbin/grants', class: 'changeset:grant.add', effect: true, status: 200 },
];

// a decided plan's card on the agent's page (D337), as the backend keeps its lines (wsPlanLines: args a row draws)
const card = { id: 7, kind: 'changeset', state: 'partial', plan: true, lines: [
  { n: 1, kind: 'screen.new', line: 'Add the screen “Sales” to your screens: Tiled, 3 tiles', result: 'applied', args: { name: 'Sales' } },
  { n: 2, kind: 'screen.new', line: 'Add the phone screen “Pager” to your screens: 3 cards', result: 'applied', args: { name: 'Pager', phone: true } },
  { n: 3, kind: 'screen.new', line: 'Add the screen “Board” to Sales\'s screens: Tiled, 1 tile', result: 'applied', args: { name: 'Board', for: 'org:sales' } },
  { n: 4, kind: 'screen.new', line: 'Set up the workspace default screen: Document, 1 tile', result: 'rejected', args: { for: 'everyone', mode: 'doc' } },
  { n: 5, kind: 'screen.layout', line: 'Arrange your screen “Home”: adds apps/mail', result: 'stale', args: { screen: 'me/home' } },
  { n: 6, kind: 'screen.set', line: 'Rename your screen “Home” to “Start”', result: 'applied', args: { screen: 'me/home', name: 'Start' } },
] };

export const screenWords = {
  kinds: ['screen.new', 'screen.layout', 'screen.set'].map((k) => ({ kind: k, tag: W.kindTag(k), known: P.knownKind(k), newer: P.NEWER_KINDS.includes(k) })),
  newerKinds: [...P.NEWER_KINDS],
  sets: sets.map((c) => ({ json: c, ticks: P.planTicks(c),
    items: c.items.map((it) => ({ n: it.n, tag: W.kindTag(it.kind), state: P.lineState(it), result: W.resultOf(it),
      before: W.stateText(it, 'before') ?? null, after: W.stateText(it, 'after') ?? null,
      beforeLines: outlined(W.stateText(it, 'before')), afterLines: outlined(W.stateText(it, 'after')),
      warnings: (it.warnings || []).map(W.warning), notes: (it.notes || []).map(noteOf) })) })),
  // a note's reading on its own: tagged ones as a warning reads them, the rest a NOTE
  notes: [MODE_NOTE, HOME_FIRST, CLAMPED, "CODE: it runs that repository's code", 'EVERYONE SEES IT: a long tag', 'A: one letter', 'Not caps: x', 'NO COLON', 'TWENTY ONE CHARS LONG: x',
    'TWENTY TWO CHARS LONGER: x', ':leading', ''].map((w) => ({ w, note: noteOf(w) })),
  audit: audit.map((row) => { const d = W.did(row); return { json: row, text: d.text, strong: d.strong, detail: d.detail, icon: d.icon, group: d.group }; }),
  card: { json: card, rows: PR.planRows(card) },
  // the workspace agent's Preferences: "Let my agent see and arrange my screens" (agentprefs `screens`, on by default)
  prefs: {
    title: PF.SCREENS.title, label: PF.SCREENS.label, line: PF.SCREENS.line,
    on: [{}, { screens: true }, { screens: false }, { screens: null }, { nudge: false }].map((prefs) => ({ prefs, on: PF.screensOn(prefs) })),
    patches: [[{}, true], [{}, false], [{ screens: false }, true], [{ screens: false }, false], [{ screens: true }, false], [{ screens: true }, true]]
      .map(([prefs, on]) => ({ prefs, on, patch: PF.screensPatch(prefs, on) })),
  },
};

export default screenWords;

if (import.meta.url === `file://${process.argv[1]}`) process.stdout.write(`${JSON.stringify(screenWords, null, 1)}\n`);
