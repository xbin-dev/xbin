// hack/menus.test.mjs — unit tests for the shell's context-menu builders
// (workspace-template/shell/menus.js), run by `make js-test` (part of
// `make check`): node's built-in runner, no dependencies. The builders are
// pure over a state view + an actions object, so every branch the shell
// can show is a fixture here: org-screen draft lines, what "Open tile"
// lists/disables, the create-tile variants by owner count, the admin block
// per lifecycle state, which action each line fires, and the optional
// tile deployments line (absent in the zero state).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { canvasMenuItems, openTileItems, tileMenuItems, offloaded, hidden, unlisted, shownTiles, keepUnlisted, disableQuestion, deletable,
  useDeployLookup, deploySummary, deployHint, deployCheckpoint, deployFailed,
  deployNames, shownDeployment, deployMenu } from '../workspace-template/shell/menus.js';

const comps = [
  { path: 'root' },
  { path: 'apps/a', state: 'enabled' },
  { path: 'apps/b', state: 'enabled', owner: 'org:sales' },
  { path: 'apps/c', state: 'hidden' },
  { path: 'apps/d', state: 'offloaded' },
  { path: 'lib/t', template: true },
  { path: 'apps/e', state: 'enabled' },
  { path: 'apps/f', state: 'disabled' },
];
const state = (over = {}) => ({
  orgScreen: null, draft: null, owners: [{ value: 'user:me', label: '— me (personal) —' }], components: comps,
  tiles: [{ path: 'apps/a' }], recent: ['apps/e', 'apps/a', 'apps/zzz'], showHidden: false, canMutate: true,
  prs: { 'apps/a': 2 }, canAdminTile: () => false, ...over,
});
// An actions object that records every call and answers true (confirm included).
const spy = (over = {}) => {
  const calls = [];
  const a = new Proxy({}, { get: (_, k) => over[k] ?? ((...args) => { calls.push([k, ...args]); return true; }) });
  return { a, calls };
};
const labels = (items) => items.map((it) => (it.kind ? `<${it.kind}>` : it.label));
const byLabel = (items, l) => items.find((it) => it.label === l);
// Add heading or text ▸ (D247): the two block lines behind one row
const addRow = (items) => byLabel(items, 'Add heading or text');
const addLine = (items, l) => byLabel(addRow(items)?.items ?? [], l);
// Admin ▸ (D247): the admin lines behind one row; null without it
const adminLines = (items) => { const r = byLabel(items, 'Admin'); return r ? labels(r.items) : null; };
const adminLine = (items, l) => byLabel(byLabel(items, 'Admin')?.items ?? [], l);
// Label-based lookups for the tile menu, so a line or square added elsewhere
// in it doesn't shift what an assertion reads: the grid by kind, a square by
// its label, a header's section by the header's label.
const grid = (items) => items.find((it) => it.kind === 'grid');
const cell = (items, l) => grid(items)?.cells.find((c) => c.label === l);
const section = (items, header) => { // the lines under a header, up to the next separator or header; null without it
  const at = items.findIndex((it) => it.kind === 'header' && it.label === header);
  if (at < 0) return null;
  const end = items.findIndex((it, i) => i > at && (it.kind === 'sep' || it.kind === 'header'));
  return labels(items.slice(at + 1, end < 0 ? items.length : end));
};
// `want`'s labels all appear in `items`, in this order; other lines may sit between them
const assertInOrder = (items, want, msg) => {
  const got = labels(items);
  let at = -1;
  for (const l of want) {
    const i = got.indexOf(l, at + 1);
    assert.ok(i > at, `${msg}: "${l}" missing or out of order in ${JSON.stringify(got)}`);
    at = i;
  }
};

test('lifecycle predicates', () => {
  assert.equal(offloaded({ state: 'offloaded-full' }), true);
  assert.equal(offloaded({ state: 'enabled' }), false);
  assert.equal(hidden({ state: 'hidden' }), true);
  assert.equal(hidden(undefined), false);
});

test('canvas menu on a personal screen, one owner', () => {
  const { a, calls } = spy();
  const items = canvasMenuItems(state(), a);
  assert.deepEqual(labels(items), ['Open tile', 'Create a new tile…', 'Add heading or text', 'New screen', '<sep>', 'Bring windows on-screen']);
  const create = byLabel(items, 'Create a new tile…');
  assert.equal(create.hint, 'me (personal)');
  create.action();
  addLine(items, 'Add heading').action();
  addLine(items, 'Add text').action();
  byLabel(items, 'New screen').action();
  byLabel(items, 'Bring windows on-screen').action();
  assert.deepEqual(calls, [['newTileDialog', '', '', 'user:me', { fixed: true }], ['addBlock', 'heading'], ['addBlock', 'text'], ['addScreen'], ['fitWindows', true]]);
  assert.ok(Array.isArray(byLabel(items, 'Open tile').items), 'Open tile carries a submenu');
});

test('canvas menu: Add heading / Add text (D192) — only with the action; an org screen per its draft', () => {
  const none = canvasMenuItems(state(), { addScreen() {}, fitWindows() {}, newTileDialog() {}, openTile() {} });
  assert.ok(!addRow(none), 'a caller without addBlock gets no row');
  const { a } = spy();
  const view = canvasMenuItems(state({ orgScreen: { id: 's1', canEdit: false } }), a);
  assert.equal(addLine(view, 'Add heading').disabled, true, 'a read-only org screen: disabled');
  assert.equal(addLine(view, 'Add text').hint, 'view mode');
  assert.ok(addRow(view).disabled && addRow(view).hint === 'view mode', 'both lines off: the row is off too, saying why');
  const editor = canvasMenuItems(state({ orgScreen: { id: 's1', canEdit: true } }), a);
  assert.equal(addLine(editor, 'Add heading').disabled, false);
  assert.equal(addLine(editor, 'Add heading').hint, 'starts a draft');
  assert.ok(!addRow(editor).disabled && addRow(editor).hint === 'starts a draft');
  const draft = canvasMenuItems(state({ orgScreen: { id: 's1', canEdit: true }, draft: { dirty: false } }), a);
  assert.equal(addLine(draft, 'Add text').hint, '');
});

test('create-tile variants by owner count', () => {
  const { a } = spy();
  const two = canvasMenuItems(state({ owners: [{ value: 'user:me', label: '— me (personal) —' }, { value: 'org:sales', label: 'org: Sales' }] }), a);
  const sub = byLabel(two, 'Create a new tile');
  assert.deepEqual(sub.items.map((i) => i.label), ['me (personal)', 'org: Sales']);
  const none = canvasMenuItems(state({ owners: [] }), a);
  const dis = byLabel(none, 'Create a new tile…');
  assert.equal(dis.disabled, true);
  assert.match(dis.hint, /org-only policy/);
  // the account's own switch (D88) says so instead
  const off = byLabel(canvasMenuItems(state({ owners: [], ownerHint: 'personal tiles are off for your account — ask an admin' }), a), 'Create a new tile…');
  assert.match(off.hint, /off for your account/);
});

test('canvas menu on an org screen: edit / draft lines', () => {
  const { a, calls } = spy();
  const os = { id: 'sales:1', canEdit: true };
  const view = canvasMenuItems(state({ orgScreen: os }), a);
  assert.deepEqual(labels(view).slice(0, 3), ['Edit this org screen', 'Copy to my screens', '<sep>']);
  byLabel(view, 'Edit this org screen').action();
  const clean = canvasMenuItems(state({ orgScreen: os, draft: { dirty: false } }), a);
  assert.deepEqual(labels(clean).slice(0, 4), ['Save and update for everyone', 'Discard draft', 'Copy to my screens', '<sep>']);
  assert.equal(byLabel(clean, 'Save and update for everyone').disabled, true, 'a clean draft has nothing to save');
  const dirty = canvasMenuItems(state({ orgScreen: os, draft: { dirty: true } }), a);
  assert.equal(byLabel(dirty, 'Save and update for everyone').disabled, false);
  byLabel(dirty, 'Save and update for everyone').action();
  byLabel(dirty, 'Discard draft').action();
  byLabel(dirty, 'Copy to my screens').action();
  const viewer = canvasMenuItems(state({ orgScreen: { id: 'x', canEdit: false } }), a);
  assert.deepEqual(labels(viewer).slice(0, 2), ['Copy to my screens', '<sep>'], 'no edit line without canEdit');
  assert.deepEqual(calls, [['enterEdit', 'sales:1'], ['saveOrgDraft', 'sales:1'], ['discardDraft', 'sales:1'], ['copyOrgScreen', 'sales:1']]);
});

test('open-tile submenu: find box, recents, the rest sorted, open ones disabled', () => {
  const { a, calls } = spy();
  const items = openTileItems(state(), a);
  assert.equal(items[0].kind, 'input');
  assert.deepEqual(labels(items).slice(1), ['<header>', 'e', 'a', 'b'], 'recent e (closed) first; a is open so not recent; root/template/hidden/offloaded gone');
  const open = byLabel(items, 'a');
  assert.equal(open.disabled, true);
  assert.equal(open.hint, 'open');
  assert.equal(byLabel(items, 'b').hint, 'apps', 'the dir is the hint');
  assert.equal(byLabel(items, 'b').keywords, 'apps/b', 'the full path is searchable');
  byLabel(items, 'e').action();
  assert.deepEqual(calls, [['openTile', 'apps/e']]);
  // a switched-off tile (disabled f, hidden c) is never offered: opened, it would draw no card (D351)
  const shown = openTileItems(state({ showHidden: true }), a);
  assert.equal(byLabel(shown, 'c'), undefined, 'show-hidden lists no hidden tile here');
  assert.equal(byLabel(shown, 'f'), undefined, 'nor a disabled one');
  const many = openTileItems(state({ recent: ['apps/e', 'apps/b', 'apps/c', 'apps/f'], tiles: [] }), a);
  assert.deepEqual(labels(many).slice(1), ['<header>', 'e', 'b', 'a'], 'recents keep their order; hidden c and disabled f are not readable');
});

test('tile menu: panels, open/closed lines, view mode', () => {
  const { a, calls } = spy();
  const open = tileMenuItems('apps/a', state(), a);
  assert.equal(open[0].kind, 'grid', 'the squares lead the menu');
  // exactly four squares: the phone sheet's grid is four columns (web/bx-menu.js), so a fifth would wrap
  assert.deepEqual(grid(open).cells.map((c) => c.label), ['Terminal', 'Logs', 'Source', 'Proposals']);
  assert.equal(cell(open, 'Proposals').badge, 2);
  assertInOrder(open, ['Close on this screen', 'Unpin into a window', 'Open full page'], 'an open tile\'s lines');
  assert.equal(adminLines(open), null, 'no Admin row without canAdminTile');
  assert.equal(byLabel(open, 'Disable'), undefined);
  cell(open, 'Terminal').action();
  byLabel(open, 'Close on this screen').action();
  byLabel(open, 'Unpin into a window').action();
  byLabel(open, 'Open full page').action();
  assert.deepEqual(calls, [['frameOpen', 'apps/a', 'term'], ['toggle', 'apps/a'], ['togglePin', 'apps/a'], ['openFullPage', 'apps/a']]);
  const floating = tileMenuItems('apps/a', state({ tiles: [{ path: 'apps/a', float: { x: 1 } }] }), a);
  assert.ok(byLabel(floating, 'Pin to the grid'));
  const view = tileMenuItems('apps/a', state({ canMutate: false }), a);
  assert.equal(byLabel(view, 'Close on this screen').disabled, true);
  assert.equal(byLabel(view, 'Close on this screen').hint, 'view mode');
  assert.equal(byLabel(view, 'Unpin into a window').disabled, true);
  const closed = tileMenuItems('apps/b', state(), a);
  assert.ok(byLabel(closed, 'Open on this screen'));
  assert.ok(byLabel(tileMenuItems('apps/b', state({ orgScreen: { id: 'x', canEdit: false } }), a), 'Open on my screen'));
  assert.ok(byLabel(tileMenuItems('apps/b', state({ orgScreen: { id: 'x', canEdit: true } }), a), 'Open here (starts a draft)'));
  assert.ok(byLabel(tileMenuItems('apps/b', state({ orgScreen: { id: 'x', canEdit: true }, draft: { dirty: false } }), a), 'Open on this screen'));
});

test('tile menu: Maximize and Minimize (D397): a reader of a shared screen has them too; absent without the actions', () => {
  const { a: w, calls } = spy();
  assert.equal(byLabel(tileMenuItems('apps/a', state(), {}), 'Maximize'), undefined, 'a phone: no line');
  const grid1 = tileMenuItems('apps/a', state({ canMutate: false }), w);
  assert.ok(!byLabel(grid1, 'Maximize').disabled, 'view mode: this browser tab\'s own view');
  assert.equal(byLabel(grid1, 'Minimize'), undefined, 'a grid tile would leave a hole');
  byLabel(grid1, 'Maximize').action();
  byLabel(tileMenuItems('apps/a', state({ maximized: 'apps/a' }), w), 'Restore').action();
  const tiles = [{ path: 'apps/a', float: { x: 1 } }];
  byLabel(tileMenuItems('apps/a', state({ tiles }), w), 'Minimize').action();
  byLabel(tileMenuItems('apps/a', state({ tiles, minimized: ['apps/a'] }), w), 'Bring back').action();
  assert.deepEqual(calls, [['maximize', 'apps/a'], ['maximize', 'apps/a'], ['minimize', 'apps/a'], ['bringBack', 'apps/a']]);
  assert.equal(byLabel(tileMenuItems('apps/b', state(), w), 'Maximize'), undefined, 'a tile not on the screen');
  assert.equal(byLabel(tileMenuItems('apps/a', state({ tiles }), w), 'Pin to the grid').icon, 'pin');
  assert.equal(byLabel(grid1, 'Unpin into a window').icon, 'popout');
});

test('tile menu: the admin block per lifecycle state', () => {
  const admin = { canAdminTile: () => true };
  const { a, calls } = spy();
  const enabled = tileMenuItems('apps/a', state(admin), a);
  assert.deepEqual(adminLines(enabled), ['Disable', 'Delete…', '<sep>',
    'Access…', 'Runtime…', 'Vault…', 'Roles & grants…', 'Interfaces…', 'Backup…', 'Cron…']);
  assertInOrder(enabled, ['Open full page', '<sep>', '<header>', 'New screen', '<sep>', 'Admin'], 'Admin ▸ is last, under the workspace section');
  assert.equal(labels(enabled).at(-1), 'Admin');
  assert.equal(byLabel(enabled, 'Disable'), undefined, 'no admin line at the top level');
  assert.equal(adminLine(enabled, 'Disable').danger, true);
  adminLine(enabled, 'Disable').action();
  adminLine(enabled, 'Interfaces…').action();
  adminLine(enabled, 'Delete…').action();
  assert.deepEqual(calls.filter((c) => c[0] !== 'confirm'), [['lifecycle', 'apps/a', 'disabled'], ['openAdminWin', 'apps/a', 'interfaces'], ['deleteTile', 'apps/a']]);
  assert.deepEqual(calls.filter((c) => c[0] === 'confirm'), [['confirm', disableQuestion('apps/a')]], 'Disable asks first, in the owner\'s words');
  assert.match(disableQuestion('apps/a'), /stops now.*leaves everyone's screens.*admin console.*terminals and agent sessions keep working/);
  assert.equal(adminLine(enabled, 'Hide'), undefined, 'Hide is offered no more: Disable takes a tile out of every listing');
  const disabledT = tileMenuItems('apps/f', state({ ...admin, tiles: [{ path: 'apps/a' }, { path: 'apps/f' }] }), a);
  assert.ok(adminLine(disabledT, 'Enable'), 'a disabled tile is offered Enable');
  assert.deepEqual(grid(disabledT).cells.map((c) => c.label), ['Terminal', 'Logs', 'Source', 'Proposals'], 'its terminals still open');
  for (const l of ['Close on this screen', 'Open on this screen', 'Unpin into a window']) {
    assert.equal(byLabel(disabledT, l), undefined, `no card to open or close: no ${l}`);
  }
  const hiddenT = tileMenuItems('apps/c', state(admin), a);
  assert.ok(adminLine(hiddenT, 'Unhide'));
  assert.equal(byLabel(hiddenT, 'Admin').hint, 'hidden', 'the Admin row names a state other than enabled');
  assert.equal(adminLine(hiddenT, 'Hide'), undefined, 'a hidden tile is not offered Hide');
  const off = tileMenuItems('apps/d', state(admin), a);
  assert.ok(adminLine(off, 'Enable'));
  assert.equal(adminLine(off, 'Hide'), undefined, 'an offloaded tile is not offered Hide');
  const declined = spy({ confirm: () => false });
  adminLine(tileMenuItems('apps/a', state(admin), declined.a), 'Disable').action();
  assert.deepEqual(declined.calls, [], 'a declined confirm fires nothing');
});

// ---- tile deployments: the tile menu's optional ⇈ line ----
// A tile with a deployment record carries the primary summary on its
// /components row; the viewer's view comes from its deployments state
// (GET /api/xbin/deployments), which the state view's deployState answers.
const DEP = 'Deployments…';
const withSummary = (sum) => comps.map((c) => (c.path === 'apps/a' ? { ...c, deployments: sum } : c));
const pinnedSum = { primary: 'main', pinned: true, protected: false };
const liveSum = { primary: 'main', pinned: false, protected: false };
// a deployments state in the viewer's view (11-contract §1.1, §1.3)
const depState = ({ view = 'full', level = 'terminal', pinned = true, record = true, failed = false } = {}) => ({
  tile: 'apps/a', record, view, primary: 'main', liveReload: pinned ? '' : 'main', protectedPrimary: false,
  deployments: record ? [{ name: 'main', primary: true, liveReload: !pinned,
    checkpoint: pinned ? { id: 'c:3f2a1c9', hash: '3f2a1c9e' } : null,
    lastDeploy: { result: failed ? 'failed' : 'ok' } }] : [],
  caller: { level },
});

// covers D119c — a tile without a deployment record (no summary on its row)
// gets exactly today's tile menu, whatever the lookup answers: the
// Deployments line needs the summary an older xbind never sends.
test('tile menu: no deployments line in the zero state', () => {
  const { a } = spy();
  const today = labels(tileMenuItems('apps/a', state(), a));
  assert.ok(!today.includes(DEP));
  for (const deployState of [() => undefined, () => null, () => ({ tile: 'apps/a', record: false })]) {
    assert.deepEqual(labels(tileMenuItems('apps/a', state({ deployState }), a)), today, 'no summary: today\'s lines');
  }
  const admin = { canAdminTile: () => true };
  assert.deepEqual(labels(tileMenuItems('apps/a', state({ ...admin, deployState: () => undefined }), a)),
    labels(tileMenuItems('apps/a', state(admin), a)), 'the admin block is today\'s too');
});

// covers 10-ux §7 — the summary alone (the state not loaded yet) offers one
// line after "Open full page", never a fifth square, hinting at the
// primary's state; it opens the terminal window's Deployments layout, and
// the menu asks the lookup for the tile's state so it loads.
test('tile menu: the deployments line from the summary', () => {
  const { a, calls } = spy();
  const asked = [];
  const deployState = (p, c) => { asked.push([p, c?.deployments]); return undefined; };
  const items = tileMenuItems('apps/a', state({ components: withSummary(pinnedSum), deployState }), a);
  assert.deepEqual(asked, [['apps/a', pinnedSum]], 'the lookup gets the path and the row');
  assert.deepEqual(grid(items).cells.map((c) => c.label), ['Terminal', 'Logs', 'Source', 'Proposals'], 'still four squares');
  assertInOrder(items, ['Open full page', DEP], 'the line follows Open full page');
  const line = byLabel(items, DEP);
  assert.equal(line.icon, 'deploy');
  assert.equal(line.hint, 'main pinned');
  line.action();
  assert.deepEqual(calls, [['frameOpen', 'apps/a', 'deployments']]);
  const live = byLabel(tileMenuItems('apps/a', state({ components: withSummary(liveSum), deployState: () => undefined }), a), DEP);
  assert.equal(live.hint, 'main follows the work tree');
  const admin = tileMenuItems('apps/a', state({ components: withSummary(pinnedSum), deployState: () => undefined, canAdminTile: () => true }), a);
  assertInOrder(admin, ['Open full page', DEP, '<sep>', '<header>', 'Open tile', 'Admin'], 'among the tile\'s own lines, before the workspace section and Admin');
  assert.deepEqual(adminLines(admin), ['Disable', 'Delete…', '<sep>', 'Access…', 'Runtime…', 'Vault…', 'Roles & grants…', 'Interfaces…', 'Backup…', 'Cron…']);
});

// covers 10-ux §7 — once the state is loaded it decides: the checkpoint in
// the hint, no line for a viewer with read access only (the reader view:
// nothing to operate), none for a tile that opted out since the row was
// fetched, and the row's summary again when this xbind couldn't answer.
test('tile menu: the deployments line from the state', () => {
  const { a } = spy();
  const menu = (st, sum = pinnedSum) => tileMenuItems('apps/a', state({ components: withSummary(sum), deployState: () => st }), a);
  assert.equal(byLabel(menu(depState()), DEP).hint, 'main pinned to c:3f2a1c9');
  assert.equal(byLabel(menu(depState({ level: 'write' })), DEP).hint, 'main pinned to c:3f2a1c9');
  assert.equal(byLabel(menu(depState({ pinned: true }), liveSum), DEP).hint, 'main pinned to c:3f2a1c9', 'the state is fresher than the row');
  assert.equal(byLabel(menu(depState({ pinned: false }), pinnedSum), DEP).hint, 'main follows the work tree');
  assert.equal(byLabel(menu(depState({ view: 'reader', level: 'read' })), DEP), undefined, 'a reader has nothing to operate');
  assert.equal(byLabel(menu(depState({ level: 'read' })), DEP), undefined);
  assert.equal(byLabel(menu(depState({ record: false })), DEP), undefined, 'opted out since: the zero state');
  assert.equal(byLabel(menu(null), DEP).hint, 'main pinned', 'no answer: the row decides');
});

// covers 10-ux §7 — without a deployState in the view (the shell's own
// _menuState has none) the lookup shell-kit.js installs answers.
test('tile menu: the installed deployments lookup', () => {
  const { a } = spy();
  try {
    useDeployLookup((p) => (p === 'apps/a' ? depState() : undefined));
    assert.equal(byLabel(tileMenuItems('apps/a', state({ components: withSummary(pinnedSum) }), a), DEP).hint, 'main pinned to c:3f2a1c9');
    useDeployLookup(() => depState({ view: 'reader', level: 'read' }));
    assert.equal(byLabel(tileMenuItems('apps/a', state({ components: withSummary(pinnedSum) }), a), DEP), undefined);
  } finally { useDeployLookup(() => undefined); }
});

// covers D119c — the summary helpers the ⇈ badges share: the row's summary
// until a state is loaded, none for a tile without a record, the primary's
// checkpoint and a failed last deploy onto it.
test('deployments summary helpers', () => {
  assert.equal(deploySummary({ path: 'apps/a' }, undefined), null);
  assert.equal(deploySummary({ path: 'apps/a' }, null), null);
  assert.deepEqual(deploySummary({ deployments: liveSum }, undefined), liveSum);
  assert.deepEqual(deploySummary({ deployments: liveSum }, depState()), pinnedSum);
  assert.equal(deploySummary({ deployments: pinnedSum }, depState({ record: false })), null);
  assert.deepEqual(deploySummary(null, { ...depState(), primary: 'dev', protectedPrimary: true,
    deployments: [{ name: 'dev', liveReload: false, checkpoint: { id: 'c:77aa01b' } }] }), { primary: 'dev', pinned: true, protected: true });
  assert.equal(deployCheckpoint(depState()), 'c:3f2a1c9');
  assert.equal(deployCheckpoint(depState({ pinned: false })), '');
  assert.equal(deployCheckpoint(undefined), '');
  assert.equal(deployFailed(depState({ failed: true })), true);
  assert.equal(deployFailed(depState()), false);
  assert.equal(deployHint({ primary: 'dev', pinned: true }, undefined), 'dev pinned');
});

// ---- the deployment a tile's window shows (the head's ⇈ menu, +name tag) ----
const withDev = (over = {}) => {
  const s = depState(over);
  return { ...s, liveReload: 'dev', deployments: [...s.deployments, { name: 'dev', liveReload: true, checkpoint: null }] };
};

// covers D127j — what a window may show: the primary first, then every
// deployment the viewer's state lists; nothing to switch to while unknown,
// without a record, or for a reader (whose state names the primary only).
test('window deployments: the names a window may show', () => {
  assert.deepEqual(deployNames(withDev()), ['main', 'dev']);
  assert.deepEqual(deployNames({ ...withDev(), primary: 'dev' }), ['dev', 'main']);
  assert.deepEqual(deployNames(depState()), ['main']);
  assert.deepEqual(deployNames(undefined), []);
  assert.deepEqual(deployNames(null), []);
  assert.deepEqual(deployNames(depState({ record: false })), []);
});

// covers D127j — the layout's pick shows only while it is a non-primary
// deployment the state lists; the primary's own name (its alias) and a
// removed one show the primary; the layout wins while the state is unknown.
test('window deployments: which one a window shows', () => {
  assert.equal(shownDeployment('dev', withDev()), 'dev');
  assert.equal(shownDeployment('main', withDev()), '');
  assert.equal(shownDeployment('dev', { ...withDev(), primary: 'dev' }), '');
  assert.equal(shownDeployment('gone', withDev()), '');
  assert.equal(shownDeployment('dev', depState()), '');
  assert.equal(shownDeployment('dev', undefined), 'dev');
  assert.equal(shownDeployment('', withDev()), '');
  assert.equal(shownDeployment('dev', null), '');
});

// covers D127j — the ⇈ menu: a pick per deployment (the one shown checked;
// picking the primary clears the pick), the full page of what's shown, and
// the Deployments panel for anyone who may operate.
test('window deployments: the head menu', () => {
  const { a, calls } = spy();
  let items = deployMenu('apps/a', { deployments: pinnedSum }, withDev(), '', a);
  assert.deepEqual(labels(items), ['<header>', 'main', 'dev', '<sep>', 'Deployments…']);
  assert.equal(byLabel(items, 'main').checked, true);
  assert.equal(byLabel(items, 'dev').checked, false);
  assert.equal(byLabel(items, 'main').hint, 'primary (pinned to c:3f2a1c9)');
  assert.equal(byLabel(items, 'dev').hint, 'live reload');
  byLabel(items, 'dev').action();
  byLabel(items, 'Deployments…').action();
  assert.deepEqual(calls, [['show', 'dev'], ['openPanel']]);

  calls.length = 0;
  items = deployMenu('apps/a', { deployments: pinnedSum }, withDev(), 'dev', a);
  assert.deepEqual(labels(items), ['<header>', 'main', 'dev', 'Open apps/a+dev full page', '<sep>', 'Deployments…']);
  assert.equal(byLabel(items, 'dev').checked, true);
  byLabel(items, 'main').action();
  byLabel(items, 'Open apps/a+dev full page').action();
  assert.deepEqual(calls, [['show', ''], ['openPage', 'apps/a+dev']]);

  // a pinned primary alone: the status line, and the panel
  items = deployMenu('apps/a', { deployments: pinnedSum }, depState(), '', a);
  assert.deepEqual(labels(items), ['<header>', 'main', '<sep>', 'Deployments…']);
  // a reader: the primary only, no panel
  items = deployMenu('apps/a', { deployments: pinnedSum }, depState({ view: 'reader', level: 'read' }), '', a);
  assert.deepEqual(labels(items), ['<header>', 'main']);
});

test('Document mode (D187): the canvas menu Layout submenu and a tile Row submenu', () => {
  const layout = [{ kind: 'header', label: 'Layout' }, { label: 'Canvas', checked: false }, { label: 'Document', checked: true }];
  const cm = canvasMenuItems(state({ layoutItems: layout }), spy().a);
  assert.equal(byLabel(cm, 'Layout').hint, 'Document');
  assert.equal(byLabel(cm, 'Layout').items, layout);
  assert.equal(byLabel(canvasMenuItems(state(), spy().a), 'Layout'), undefined, 'no layout lines given: none shown');

  const tiles = [{ path: 'apps/a', x: 0, y: 0 }, { path: 'apps/b', x: 0, y: 400 }];
  assert.equal(byLabel(tileMenuItems('apps/a', state({ tiles }), spy().a), 'Row'), undefined, 'canvas mode: no Row lines');
  const { a, calls } = spy();
  const row = byLabel(tileMenuItems('apps/a', state({ tiles, docMode: true }), a), 'Row');
  assert.equal(row.hint, '1 column');
  assert.deepEqual(labels(row.items), ['1 column', '2 columns', '4 columns', '<sep>', 'Move up', 'Move down']);
  assert.ok(byLabel(row.items, '1 column').checked);
  assert.ok(byLabel(row.items, 'Move up').disabled, 'the first row alone cannot go up');
  assert.ok(!byLabel(row.items, 'Move down').disabled);
  byLabel(row.items, '2 columns').action();
  byLabel(row.items, 'Move down').action();
  assert.deepEqual(calls, [['docCols', 'apps/a', 2], ['docStep', 'apps/a', 1]]);
  // a fixed height offers fitting the content again; view mode disables the lot
  const fixed = [{ ...tiles[0], doc: { row: 0, col: 0, cols: 1, h: 300 } }, tiles[1]];
  assert.equal(byLabel(byLabel(tileMenuItems('apps/a', state({ tiles: fixed, docMode: true }), spy().a), 'Row').items, 'Fit height to content').hint, '300 px now');
  assert.ok(byLabel(tileMenuItems('apps/a', state({ tiles, docMode: true, canMutate: false }), spy().a), 'Row').disabled);
});

test("Tiled (D193): a placed tile's menu takes the screen's Tiled lines; a float, and other screens, none", () => {
  const tiles = [{ path: 'apps/a', x: 0, y: 0 }, { path: 'apps/f', x: 0, y: 0, float: { x: 1, y: 1, w: 300, h: 200 } }];
  const asked = [];
  const tiledItems = (p) => { asked.push(p); return [{ label: 'Rotate split' }, { label: 'Swap with sibling' }]; };
  assert.ok(byLabel(tileMenuItems('apps/a', state({ tiles, tiledItems }), spy().a), 'Rotate split'));
  assert.ok(byLabel(tileMenuItems('apps/a', state({ tiles, tiledItems }), spy().a), 'Swap with sibling'));
  assert.equal(byLabel(tileMenuItems('apps/f', state({ tiles, tiledItems }), spy().a), 'Rotate split'), undefined, 'a float is not in the tree');
  assert.equal(byLabel(tileMenuItems('apps/a', state({ tiles, tiledItems: null }), spy().a), 'Rotate split'), undefined);
  assert.deepEqual(asked, ['apps/a', 'apps/a']);
  // the canvas menu's Add lines are off: a Tiled screen draws no blocks
  const add = addLine(canvasMenuItems(state({ tiledItems }), spy().a), 'Add heading');
  assert.ok(add.disabled && add.hint === 'not in Tiled');
  const row = addRow(tileMenuItems('apps/a', state({ tiles, tiledItems }), spy().a));
  assert.ok(row.disabled && row.hint === 'not in Tiled', 'the tile menu\'s row says the same');
});

test('the workspace section (D247): the same lines in the canvas menu and every tile menu, above Admin', () => {
  const ws = ['Open tile', 'Create a new tile…', 'Add heading or text', 'New screen'];
  const { a, calls } = spy();
  assert.deepEqual(labels(canvasMenuItems(state(), a)).slice(0, 4), ws, 'the canvas menu leads with it');
  for (const over of [{}, { docMode: true }, { tiledItems: () => [{ label: 'Rotate split' }] }, { canAdminTile: () => true }]) {
    const items = tileMenuItems('apps/a', state(over), a);
    assert.deepEqual(section(items, 'Workspace'), ws, `a tile menu holds it under a "workspace" header (${JSON.stringify(Object.keys(over))})`);
    assert.ok(labels(items).indexOf('<header>') > labels(items).indexOf('Open full page'), 'after the tile\'s own lines');
  }
  assert.deepEqual(section(tileMenuItems('apps/b', state(), a), 'Workspace'), ws, 'a tile not on this screen (a sidebar row) too');
  const items = tileMenuItems('apps/a', state({ owners: [] }), a);
  assert.ok(byLabel(items, 'Create a new tile…').disabled, 'no owner: disabled there as on the canvas');
  byLabel(items, 'New screen').action();
  byLabel(byLabel(items, 'Open tile').items, 'e').action();
  assert.deepEqual(calls, [['addScreen'], ['openTile', 'apps/e']]);
  // the top level stays short: the panels square row, the tile's lines, four workspace lines, Admin
  // (thirteen with Maximize, D397; fourteen with Pin to the top bar, D437)
  const busiest = tileMenuItems('apps/a', state({ canAdminTile: () => true, tiles: [{ path: 'apps/a' }], tiledItems: () => [{ label: 'Rotate split' }, { label: 'Swap with sibling' }],
    components: withSummary(pinnedSum), deployState: () => undefined }), a);
  assert.ok(busiest.filter((it) => !it.kind || it.kind === 'grid').length <= 14, `at most fourteen rows (${JSON.stringify(labels(busiest))})`);
});

test('Pin to the top bar (D437): on every tile that can be opened, on the screen or not; gone where the shell has no pins', () => {
  const { a, calls } = spy(), pins = new Set(['apps/b', 'apps/f']);
  const line = (p, over = {}, acts = a) => labels(tileMenuItems(p, state({ topPins: pins, ...over }), acts)).filter((l) => /top bar/.test(l)).join();
  assert.equal(line('apps/a'), 'Pin to the top bar');
  assert.equal(line('apps/b'), 'Unpin from the top bar');
  assert.equal(line('apps/f'), 'Unpin from the top bar', 'switched off, a pin of it is kept: it can be let go of');
  assert.equal(line('apps/f', { topPins: new Set() }), '', 'but not made');
  assert.equal(line('apps/a', {}, new Proxy({}, { get: (_, k) => (k === 'topPin' ? undefined : () => true) })), '');
  byLabel(tileMenuItems('apps/b', state({ topPins: pins }), a), 'Unpin from the top bar').action();
  assert.deepEqual(calls, [['topPin', 'apps/b']]);
});

// covers D351 phase 0 (the owner's ruling of 2026-12-16): a disabled or hidden
// tile leaves every listing and the screens' cards, and a screen keeps its
// place, so enabling brings the card back where it was
test('switched-off tiles: unlisted, not drawn, kept in the screen', () => {
  assert.deepEqual(comps.filter(unlisted).map((c) => c.path), ['apps/c', 'apps/f'], 'disabled and hidden; offloaded is its own case');
  assert.equal(unlisted(undefined), false);
  const screen = [{ path: 'apps/a', x: 0, y: 0 }, { path: 'apps/f', x: 24, y: 0 }, { path: 'apps/e', x: 0, y: 12 }];
  assert.deepEqual(shownTiles(screen, comps).map((o) => o.path), ['apps/a', 'apps/e'], 'the disabled card is not drawn');
  assert.equal(shownTiles(screen, comps.filter((c) => !unlisted(c))), screen, 'nothing switched off: the same array');
  // the canvas moved a and closed e: f stays where it was
  const next = keepUnlisted([{ path: 'apps/a', x: 4, y: 0 }], screen, comps);
  assert.deepEqual(next, [{ path: 'apps/a', x: 4, y: 0 }, { path: 'apps/f', x: 24, y: 0 }]);
  // enabled again: the card is drawn where it was
  const back = comps.map((c) => (c.path === 'apps/f' ? { ...c, state: 'enabled' } : c));
  assert.deepEqual(shownTiles(next, back).map((o) => [o.path, o.x]), [['apps/a', 4], ['apps/f', 24]]);
});

// covers D351 (phase 3, the surfaces) — Admin ▸ Delete…: a danger line
// under Disable/Enable in every lifecycle state, firing deleteTile(path)
// with no question of its own (the dialog shows the plan and asks for the
// path typed); never for the chrome and the essential tiles; absent when
// the shell has no deleteTile (an older shell's actions).
test('tile menu: Admin ▸ Delete…', () => {
  const admin = { canAdminTile: () => true };
  const { a, calls } = spy();
  for (const p of ['apps/a', 'apps/f', 'apps/c', 'apps/d']) {
    const line = adminLine(tileMenuItems(p, state(admin), a), 'Delete…');
    assert.ok(line, `${p}: Delete… offered`);
    assert.equal(line.danger, true);
    assert.equal(line.icon, 'trash');
  }
  adminLine(tileMenuItems('apps/a', state(admin), a), 'Delete…').action();
  assert.deepEqual(calls, [['deleteTile', 'apps/a']], 'no confirm of its own: the dialog asks');
  for (const p of ['root', 'shell', 'tiles/admin', 'tiles/organisations']) {
    assert.equal(deletable(p), false, `${p} is never deleted`);
    assert.equal(adminLine(tileMenuItems(p, state(admin), a), 'Delete…'), undefined, `${p}: no Delete…`);
  }
  assert.equal(deletable('xbin/wsagent'), true, 'a system component is asked: the dialog says why it is refused');
  const older = new Proxy({}, { get: (_, k) => (k === 'deleteTile' ? undefined : () => true) }); // an older shell's actions
  assert.equal(adminLine(tileMenuItems('apps/a', state(admin), older), 'Delete…'), undefined, 'no deleteTile action: no line');
  assert.equal(adminLines(tileMenuItems('apps/a', state(), a)), null, 'a non-manager has no Admin row at all');
});

// covers D351 — a deleted tile (the shell's gone set) is drawn on no screen
// and keeps its place: a restore brings the card back where it was.
test('shownTiles / keepUnlisted: deleted tiles keep their place', () => {
  const tiles = [{ path: 'apps/a', x: 0 }, { path: 'apps/gone', x: 4 }, { path: 'apps/f', x: 8 }];
  const gone = new Set(['apps/gone']);
  assert.deepEqual(shownTiles(tiles, comps, gone).map((o) => o.path), ['apps/a'], 'neither the deleted nor the disabled one is drawn');
  assert.deepEqual(shownTiles(tiles, comps).map((o) => o.path), ['apps/a', 'apps/gone'], 'without the gone set, as before');
  const kept = keepUnlisted([{ path: 'apps/a', x: 2 }], tiles, comps, gone);
  assert.deepEqual(kept.map((o) => o.path), ['apps/a', 'apps/gone', 'apps/f'], 'a move of another card keeps the deleted one');
  assert.equal(kept.find((o) => o.path === 'apps/gone').x, 4, 'in its place');
});
