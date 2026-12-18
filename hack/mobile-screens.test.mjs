// hack/mobile-screens.test.mjs — the xbin app's screens in the web shell's
// layout pref (D348), run by `make js-test`:
//   - shell/modes.js: what the current shell keeps aside and writes back,
//     and the screen icon rule (the same lists as broker's
//     TestValidScreenIcon, so the two rules agree);
//   - a v0.3.79 shell (the compat baseline, docs/compat.md) meeting a layout
//     that holds mobile screens: its load, tab list and save, FROZEN below
//     from that release's workspace-template/shell/bx-shell.js and
//     grid-layout.js (git show v0.3.79:…) — an old workspace's scaffold
//     stays that code until `bx builtin update`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { splitScreens, joinScreens, isMobileScreen, screenIcon, screenMode, MODES } from '../workspace-template/shell/modes.js';

test('a screen icon is one emoji (the broker\'s lists)', () => {
  for (const ok of ['🚦', '📦', '☀️', '☀', '👍🏽', '🧑‍💻', '👩🏽‍💻', '🏳️‍🌈', '🇵🇱', '🏴󠁧󠁢󠁳󠁣󠁴󠁿', '1️⃣', '#⃣', '❤️', '👨‍👩‍👧']) {
    assert.equal(screenIcon({ icon: ok }), ok, `${ok} refused`);
  }
  for (const bad of ['', 'a', 'ab', 'Ops', '1', '🚦🚦', ' 🚦', '🚦 ', '🚦a', '‍🚦', '🚦‍', '🇵', '🇵🇱🇵', '👨‍👩‍👧‍👦👨‍👩‍👧‍👦', '\x00', '🏴󠁧󠁢', '<b>', 7, null]) {
    assert.equal(screenIcon({ icon: bad }), '', `${JSON.stringify(bad)} accepted`);
  }
  assert.equal(screenIcon(undefined), '');
});

test('mobile is not a web mode: the Layout menu never offers it', () => {
  assert.ok(!MODES.includes('mobile'));
  assert.ok(isMobileScreen({ mode: 'mobile' }) && !isMobileScreen({ mode: 'tiled' }) && !isMobileScreen({}));
});

// A layout as the app (and a later editor) writes it: two web screens, a
// personal mobile screen (parked, its tiles canvas-valid, each with its
// mobile placement), one whose tile an old app added without a placement,
// and a key at the top level a newer client might add.
const mobileA = {
  id: 'k3x9q2a', name: 'Ops', icon: '🚦', mode: 'mobile', parked: true,
  tiles: [
    { path: 'apps/deploys', x: 0, y: 0, w: 576, h: 384, mobile: { i: 0, span: 4, rows: 3 } },
    { path: 'apps/counter', x: 576, y: 0, w: 576, h: 384, mobile: { i: 1, span: 2, rows: 2 } },
  ],
  arrange: { mobile: { v: 1 } },
};
const mobileB = { id: 'm2', name: 'Phone', mode: 'mobile', parked: true, tiles: [{ path: 'apps/x', mobile: { i: 0, span: 2, rows: 3 } }] };
const web1 = { id: 'w1', name: 'Home', tiles: [{ path: 'apps/a', x: 0, y: 0, w: 576, h: 384 }] };
const web2 = { id: 'w2', name: 'Ops desk', mode: 'tiled', parked: true, tiles: [], arrange: { tiling: { leaf: 'apps/a' } } };
const layout = () => structuredClone({
  screens: [web1, mobileA, web2, mobileB], active: 'w1', tabOrder: ['w1', 'k3x9q2a'], recent: [], hiddenOrg: {},
  side: { width: 224, collapsed: false, folders: [{ id: 'f', name: 'F', items: ['#screen:w2', '#mobile:k3x9q2a', 'apps/a'] }] },
  drafts: { org: {}, folders: {} }, mobileFolders: [{ id: 'mf', name: 'Work', items: ['#mobile:k3x9q2a'] }],
});

test('the current shell keeps the app\'s screens aside and writes them back untouched', () => {
  const { web, mobile } = splitScreens(layout().screens);
  assert.deepEqual(web.map((s) => s.id), ['w1', 'w2']);
  assert.deepEqual(mobile, [mobileA, mobileB], 'every field of every mobile screen, in order');
  const saved = joinScreens(web, mobile);
  assert.equal(saved.length, 4);
  assert.deepEqual(saved.filter(isMobileScreen), [mobileA, mobileB]);
  assert.deepEqual(splitScreens(saved), { web, mobile }, 'a reload after a save holds the same screens');
  assert.deepEqual(splitScreens(undefined), { web: [], mobile: [] });
  // never a canvas here: a mobile screen read as a mode would be the canvas, which is why it is never read as one
  assert.equal(screenMode(mobileA), 'canvas');
});

// ---- v0.3.79, frozen (workspace-template/shell/grid-layout.js, bx-shell.js) ----
const GRID = 48, DEF_W = 12 * GRID, DEF_H = 8 * GRID, MIN_H = 3 * GRID;
const snap = (v) => Math.max(0, Math.round(v / GRID) * GRID);
function gridMigrate(tiles) { // bx-shell.js:101
  const nextY = {};
  return (tiles ?? []).map((o) => {
    if (o.x != null && o.w != null) return o;
    const { col = 0, height, pinned, ...rest } = o;
    if (o.float) return { x: 0, y: 0, w: DEF_W, h: DEF_H, ...rest };
    const x = col * DEF_W;
    const y = nextY[col] ?? 0;
    const h = snap(Math.max(MIN_H, Math.min(height ?? DEF_H, 16 * GRID)));
    nextY[col] = y + h;
    return { x, y, w: DEF_W, h, ...rest };
  });
}
class OldShell { // the parts of v0.3.79's BxShell that read and write the layout pref
  constructor(orgScreens = []) { this._screens = []; this._orgScreens = orgScreens; this._tabOrder = []; this._side = { width: 224, collapsed: false, folders: [] }; }
  load(l) { // _loadLayout, bx-shell.js:509-530 (drafts' and recents' lines elided: unchanged by mobile screens)
    if (Array.isArray(l?.tabOrder)) this._tabOrder = l.tabOrder.filter((x) => typeof x === 'string');
    if (Array.isArray(l?.recent)) this._recent = l.recent.filter((x) => typeof x === 'string').slice(0, 20);
    if (l?.hiddenOrg && typeof l.hiddenOrg === 'object') this._hiddenOrg = l.hiddenOrg;
    if (Array.isArray(l?.screens) && l.screens.length) {
      this._screens = l.screens.map((s) => ({ ...s, tiles: gridMigrate(s.tiles ?? []) }));
      const known = l.screens.some((s) => s.id === l.active) || (this._orgScreens ?? []).some((s) => s.id === l.active);
      this._active = known ? l.active : l.screens[0].id;
      const vis = this._visibleTabs();
      if (vis.length && !vis.some((t) => t.id === this._active)) this._active = vis[0].id;
    }
    if (l?.side && typeof l.side === 'object') this._side = { width: 224, collapsed: false, folders: [], ...l.side };
    return this;
  }
  _tabList() { // bx-shell.js:1253
    const all = [...this._screens.map((s) => ({ kind: 'personal', id: s.id, s })), ...(this._orgScreens ?? []).map((s) => ({ kind: 'org', id: s.id, s }))];
    const by = new Map(all.map((t) => [t.id, t]));
    const out = [], seen = new Set();
    for (const id of this._tabOrder ?? []) { const t = by.get(id); if (t && !seen.has(id)) { out.push(t); seen.add(id); } }
    for (const t of all) if (!seen.has(t.id)) { out.push(t); seen.add(t.id); }
    return out;
  }
  _visibleTabs() { return this._tabList().filter((t) => (t.kind === 'personal' ? !t.s.parked : !this._hiddenOrg?.[t.id])); }
  get _screen() { return this._screens.find((s) => s.id === this._active); } // what the canvas draws
  // the tree's screen rows: a folder item '#screen:<id>' naming one of _screens (bx-side.js _folderTemplate);
  // any other item is a component path, shown only when it is a listed component
  treeScreens(components) {
    const rows = [];
    for (const f of this._side.folders ?? []) {
      for (const it of f.items ?? []) {
        if (it.startsWith('#screen:')) { const s = this._screens.find((x) => x.id === it.slice(8)); if (s) rows.push(s.id); } else if (!it.startsWith('#orgscreen:') && components.includes(it)) rows.push(it);
      }
    }
    return rows;
  }
  save() { // _saveNow, bx-shell.js:583: the whole object, the keys it knows
    return JSON.parse(JSON.stringify({ screens: this._screens, active: this._active, side: this._side,
      tabOrder: this._tabOrder, hiddenOrg: this._hiddenOrg, recent: this._recent, drafts: { org: {}, folders: {} } }));
  }
}

test('a v0.3.79 shell shows no mobile screen anywhere and keeps every one, with every field, on save', () => {
  const sh = new OldShell().load(layout());
  assert.deepEqual(sh._visibleTabs().map((t) => t.id), ['w1'], 'tabs: the web screens that aren\'t parked');
  assert.equal(sh._active, 'w1');
  assert.equal(sh._screen.id, 'w1', 'the canvas draws a web screen');
  assert.deepEqual(sh.treeScreens(['apps/a']), ['w2', 'apps/a'], 'the tree: a #screen: ref to a web screen, never a #mobile: item');
  const saved = sh.save();
  assert.deepEqual(saved.screens.map((s) => s.id), ['w1', 'k3x9q2a', 'w2', 'm2'], 'every screen, in its order');
  assert.deepEqual(saved.screens[1], mobileA, 'a mobile screen\'s fields survive: mode, parked, icon, arrange, each tile\'s mobile placement');
  assert.deepEqual(saved.screens[3].tiles[0].mobile, { i: 0, span: 2, rows: 3 }, 'a tile without a canvas place gets one and keeps its mobile placement');
  assert.equal(saved.screens[3].mode, 'mobile');
  assert.deepEqual(saved.side.folders[0].items, ['#screen:w2', '#mobile:k3x9q2a', 'apps/a'], 'a folder\'s #mobile: item is kept');
  assert.equal(saved.mobileFolders, undefined, 'the study is right: a top-level key the old shell doesn\'t know is dropped by its save — so nothing of D348 lives at the top level');
  // and the current shell reads that save back with nothing lost
  assert.deepEqual(splitScreens(saved.screens).mobile.map((s) => s.id), ['k3x9q2a', 'm2']);
});

test('a v0.3.79 shell with a #screen: ref to a mobile screen would list it — the app never files one that way', () => {
  const l = layout();
  l.side.folders[0].items.push('#screen:k3x9q2a');
  assert.ok(new OldShell().load(l).treeScreens([]).includes('k3x9q2a'), 'why a mobile screen is filed as #mobile:<id>, never #screen:<id> (docs/protocol/workspace.md)');
});

test('a layout of mobile screens alone would be drawn by a v0.3.79 shell — so a writer seeds a web screen first', () => {
  const sh = new OldShell().load({ screens: [mobileA], active: 'k3x9q2a' });
  assert.equal(sh._visibleTabs().length, 0);
  assert.equal(sh._screen?.id, 'k3x9q2a', 'with no tab to fall back on, the old shell draws the mobile screen as a canvas');
  // with a web screen beside it — the rule (docs/protocol/workspace.md §Mobile screens) — it never does
  const ok = new OldShell().load({ screens: [web1, mobileA], active: 'k3x9q2a' });
  assert.equal(ok._screen.id, 'w1');
});

test('a v0.3.79 shell\'s view of org screens never holds a mobile one: they come in orgMobile, which it never reads', () => {
  // GET /screens → {default, org, orgMobile, folders}; the old shell maps d.org alone (bx-shell.js:361)
  const answer = { org: [{ id: 'o1', org: 'sales', name: 'Desk', tiles: [] }], orgMobile: [{ id: 'o2', org: 'sales', name: 'Ops', mode: 'mobile', tiles: [] }] };
  const orgScreens = (answer.org ?? []).map((x) => ({ ...x, tiles: gridMigrate(x.tiles ?? []) }));
  const sh = new OldShell(orgScreens).load(layout());
  assert.deepEqual(sh._tabList().filter((t) => t.kind === 'org').map((t) => t.id), ['o1']);
});

// ---- the writer (web/mobile-screens.js): what the editor and /xbin/mobile write (P4) ----
import * as W from '../web/mobile-screens.js';
import { readingOrder } from '../workspace-template/shell/mobile-order.js';

const comps = new Map([
  ['apps/deploys', { path: 'apps/deploys', native: { entry: 'native.js' }, mobile: { card: { span: 4, rows: 3, min: { span: 2, rows: 2 }, max: { span: 4, rows: 6 } } } }],
  ['apps/counter', { path: 'apps/counter', native: { entry: 'native.js' } }],
  ['apps/notes', { path: 'apps/notes' }],
  ['apps/list', { path: 'apps/list', native: { entry: 'native.js' }, mobile: { card: { span: 4, rows: 'auto', min: { span: 4, rows: 'auto' } } } }],
]);
const compOf = (p) => comps.get(p) ?? null;
const home = () => ({ id: 'h1', name: 'Home', tiles: [{ path: 'apps/notes', x: 0, y: 0, w: 576, h: 384 }] });
// a layout as the editor leaves it: built only through the writer's functions
function edited() {
  let l = {};
  let s = W.newMobileScreen({ id: 'mA', name: 'Ops', icon: '🚦' });
  for (const p of ['apps/deploys', 'apps/counter', 'apps/notes']) s = W.addCard(s, p, compOf);
  s = W.moveCard(s, 'apps/notes', 0, compOf);
  s = W.resizeCard(s, 'apps/counter', { span: 3, rows: 4 }, compOf);
  l = W.putMobile(l, s, home);
  l = W.putMobile(l, W.newMobileScreen({ id: 'mB', name: 'Phone' }), home);
  l.side = { width: 224, collapsed: false, folders: [{ id: 'f', name: 'F', items: [W.mobileItem('mA'), 'apps/notes'] }] };
  return l;
}

test('every rule of the protocol page holds for what the editor writes (writerProblems is empty)', () => {
  const l = edited();
  assert.deepEqual(W.writerProblems(l), []);
  assert.deepEqual(l.screens.map((s) => s.id), ['h1', 'mA', 'mB'], 'the first mobile screen of an empty layout gets the web Home before it');
  assert.equal(l.active, 'h1', 'active names the web Home, never a mobile screen');
  for (const s of W.mobileOf(l)) {
    assert.equal(s.mode, 'mobile');
    assert.equal(s.parked, true, 'parked: a shell before D348 shows it in no tab');
    assert.deepEqual(s.arrange, { mobile: { v: 1 } });
  }
  assert.deepEqual(Object.keys(l).filter((k) => !W.LAYOUT_KEYS.includes(k)), [], 'per-screen fields only: nothing new at the top level');
});

test('each rule, broken on purpose, is caught', () => {
  const ok = edited();
  const broken = (fn) => { const l = structuredClone(ok); fn(l); return W.writerProblems(l); };
  assert.match(broken((l) => { l.mobileFolders = []; }).join(), /top-level key mobileFolders/);
  assert.match(broken((l) => { delete l.screens[1].parked; }).join(), /parked/);
  assert.match(broken((l) => { l.active = 'mA'; }).join(), /active names the mobile screen/);
  assert.match(broken((l) => { l.screens = l.screens.filter((s) => s.mode === 'mobile'); }).join(), /mobile screens alone/);
  assert.match(broken((l) => { l.side.folders[0].items.push('#screen:mA'); }).join(), /#mobile:<id>/);
  assert.match(broken((l) => { l.drafts = { org: { mA: { tiles: [] } } }; }).join(), /drafts\.org/);
  assert.match(broken((l) => { l.screens[1].tiles[0].mobile.i = 5; }).join(), /mobile\.i/);
  assert.match(broken((l) => { delete l.screens[1].tiles[0].x; }).join(), /canvas place/);
  assert.match(broken((l) => { l.screens[1].icon = 'Ops'; }).join(), /not one emoji/);
  assert.match(W.writerProblems({ screens: [home()], drafts: { org: { o9: {} } } }, { orgMobileIds: ['o9'] }).join(), /drafts\.org holds o9/);
});

test('a v0.3.79 shell meets what the editor wrote: shows it nowhere, keeps every field on its save', () => {
  const l = edited();
  const sh = new OldShell().load(structuredClone(l));
  assert.deepEqual(sh._visibleTabs().map((t) => t.id), ['h1'], 'its tabs: the web Home alone');
  assert.equal(sh._screen.id, 'h1', 'its canvas draws the web Home');
  assert.deepEqual(sh.treeScreens(['apps/notes']), ['apps/notes'], 'its tree: no row for a #mobile: item');
  const saved = sh.save();
  assert.deepEqual(saved.screens.filter((s) => s.mode === 'mobile'), W.mobileOf(l), 'every mobile screen, every field, in order');
  assert.deepEqual(saved.side.folders[0].items, l.side.folders[0].items, 'the #mobile: item is kept');
  assert.deepEqual(W.writerProblems(saved), [], 'and what it saved still keeps every rule');
  // the current shell reads that save back with nothing lost, and writes it back as it came
  const { web, mobile } = splitScreens(saved.screens);
  assert.deepEqual(joinScreens(web, mobile), saved.screens);
});

test('an org mobile screen\'s draft lives in the mobileDrafts pref, never the layout\'s drafts.org (which a shell forks into web screens)', () => {
  assert.equal(W.DRAFTS_PREF, 'mobileDrafts');
  let v = W.withDraftEntry(null, 'o1', { tiles: [{ path: 'apps/x', mobile: { i: 0, span: 2, rows: 3 } }], baseRev: 3, dirty: true });
  v = W.withDraftEntry(v, 'o2', { tiles: [], baseRev: 1 });
  assert.deepEqual(Object.keys(W.draftsOf(v)), ['o1', 'o2']);
  assert.equal(W.draftsOf(v).o1.baseRev, 3);
  assert.deepEqual(Object.keys(W.draftsOf(W.withDraftEntry(v, 'o1', null))), ['o2'], 'a published or discarded draft goes, the others stay');
  assert.deepEqual(W.draftsOf({ org: { bad: { tiles: 'x', baseRev: 1 }, nobase: { tiles: [] } } }), {}, 'a malformed entry is not a draft');
  // the layout an editor of an org screen writes is untouched by its draft
  const l = edited();
  assert.equal(l.drafts, undefined);
  assert.deepEqual(new OldShell().load(l).save().drafts, { org: {}, folders: {} });
});

test('the cards: ordered by mobile.i, then tiles without a placement at their default size; a path once', () => {
  const s = { id: 'm', mode: 'mobile', parked: true, tiles: [
    { path: 'apps/notes' },                                                 // added by a web shell: no placement
    { path: 'apps/counter', mobile: { i: 1, span: 3, rows: 2 } },
    { path: 'apps/deploys', mobile: { i: 0, span: 4, rows: 3 } },
    { path: 'apps/counter', mobile: { i: 0, span: 1, rows: 1 } },          // a duplicate: the first stands
    { path: 'apps/list' },
  ] };
  assert.deepEqual(W.cardsOf(s, compOf).map((c) => [c.path, c.span, c.rows, c.placed]),
    [['apps/deploys', 4, 3, true], ['apps/counter', 3, 2, true], ['apps/notes', 2, 2, false], ['apps/list', 4, 'auto', false]]);
  assert.deepEqual(W.defaultCard(compOf('apps/counter')), { span: 2, rows: 3 }, 'native code, no proposal: today\'s small widget');
  assert.deepEqual(W.defaultCard(compOf('apps/notes')), { span: 2, rows: 2 }, 'no native code: the default card');
  assert.deepEqual(W.defaultCard(null), { span: 2, rows: 2 });
  assert.deepEqual(W.defaultCard(compOf('apps/deploys')), { span: 4, rows: 3 }, 'the manifest\'s proposal');
});

test('withCards writes the order, the sizes and a canvas place two to a row, and keeps what it doesn\'t know', () => {
  const s = { id: 'm', name: 'M', mode: 'mobile', parked: true, tiles: [
    { path: 'a', x: 9, y: 9, w: 9, h: 9, float: { x: 1, y: 1, w: 1, h: 1 }, note: 'kept', mobile: { i: 1, span: 2, rows: 2, theme: 'kept too' } },
    { path: 'b' }] };
  const n = W.withCards(s, [{ path: 'b', span: 4, rows: 1 }, { path: 'a', span: 2, rows: 'auto' }, { path: 'c', span: 1, rows: 1 }]);
  assert.deepEqual(n.tiles.map((t) => [t.path, t.x, t.y, t.w, t.h]), [['b', 0, 0, 576, 384], ['a', 576, 0, 576, 384], ['c', 0, 384, 576, 384]]);
  assert.deepEqual(n.tiles[1].mobile, { i: 1, span: 2, rows: 'auto', theme: 'kept too' });
  assert.equal(n.tiles[1].note, 'kept');
  assert.equal(n.tiles[1].float, undefined, 'a card never floats');
  assert.equal(s.tiles[0].x, 9, 'the screen given is not changed');
});

test('add, move, resize and remove a card; sizes stay in the tile\'s range', () => {
  let s = W.newMobileScreen({ id: 'm', name: 'M' });
  s = W.addCard(s, 'apps/notes', compOf);
  s = W.addCard(s, 'apps/deploys', compOf);
  s = W.addCard(s, 'apps/notes', compOf);
  assert.deepEqual(W.cardsOf(s, compOf).map((c) => c.path), ['apps/notes', 'apps/deploys'], 'a tile is on a screen once');
  s = W.moveCard(s, 'apps/deploys', 0, compOf);
  assert.deepEqual(W.cardsOf(s, compOf).map((c) => c.path), ['apps/deploys', 'apps/notes']);
  s = W.moveCard(s, 'apps/deploys', 99, compOf);
  assert.deepEqual(W.cardsOf(s, compOf).map((c) => c.path), ['apps/notes', 'apps/deploys'], 'a move past the end is the end');
  s = W.resizeCard(s, 'apps/deploys', { span: 1, rows: 8 }, compOf);
  assert.deepEqual(W.cardsOf(s, compOf).find((c) => c.path === 'apps/deploys'), { path: 'apps/deploys', span: 2, rows: 6, placed: true }, 'within min 2×2 and max 4×6');
  s = W.resizeCard(s, 'apps/deploys', { rows: 'auto' }, compOf);
  assert.equal(W.cardsOf(s, compOf).find((c) => c.path === 'apps/deploys').rows, 6, '"auto" is not in its range (max 6 rows): its most');
  s = W.resizeCard(s, 'apps/notes', { span: 4, rows: 'auto' }, compOf);
  assert.equal(W.cardsOf(s, compOf)[0].rows, 'auto', 'no range: "auto" is allowed');
  s = W.addCard(s, 'apps/list', compOf);
  s = W.resizeCard(s, 'apps/list', { span: 4, rows: 3 }, compOf);
  assert.equal(W.cardsOf(s, compOf).find((c) => c.path === 'apps/list').rows, 'auto', 'min rows "auto": only its content\'s height');
  s = W.removeCard(s, 'apps/notes', compOf);
  assert.deepEqual(W.cardsOf(s, compOf).map((c) => c.path), ['apps/deploys', 'apps/list']);
  assert.deepEqual(s.tiles.map((t) => t.mobile.i), [0, 1], 'i stays 0…n−1');
  const r = W.cardRange(compOf('apps/deploys'));
  assert.deepEqual(r, { minSpan: 2, maxSpan: 4, minRows: 2, maxRows: 6, auto: false, onlyAuto: false });
  assert.deepEqual(W.cardRange(null), { minSpan: 1, maxSpan: 12, minRows: 1, maxRows: 8, auto: true, onlyAuto: false });
});

test('a screen\'s name and emoji: an emoji is one emoji (the rule of modes.js screenIcon), "" clears it', () => {
  const s = W.newMobileScreen({ id: 'm', name: 'M', icon: '🚦' });
  assert.equal(s.icon, '🚦');
  assert.equal(W.newMobileScreen({ id: 'm', name: 'M', icon: 'nope' }).icon, undefined);
  assert.equal(W.withMeta(s, { icon: '📦' }).icon, '📦');
  assert.equal(W.withMeta(s, { icon: '' }).icon, undefined);
  assert.equal(W.withMeta(s, { icon: 'xx' }), s, 'refused: the screen as it was');
  assert.equal(W.withMeta(s, { name: '  Deploys \u0007 ' }).name, 'Deploys');
  assert.equal(W.withMeta(s, { name: '   ' }).name, 'M', 'a blank name is no rename');
  for (const v of ['🚦', '📦', '☀️', '👍🏽', '🧑‍💻', '🏳️‍🌈', '🇵🇱', '🏴󠁧󠁢󠁳󠁣󠁴󠁿', '1️⃣', '#⃣', '', 'a', 'Ops', '🚦🚦', ' 🚦', '‍🚦', '🇵', '<b>', 7, null]) {
    assert.equal(W.validIcon(v), screenIcon({ icon: v }), `the editor and the shell agree on ${JSON.stringify(v)}`);
  }
});

test('a mobile copy is a new screen: the web screen\'s name, emoji and tiles in reading order; the web screen untouched', () => {
  const web = { id: 'w1', name: 'Ops desk', icon: '🧰', mode: 'tiled', tiles: [
    { path: 'apps/notes', x: 0, y: 0, w: 576, h: 384 }, { path: 'apps/deploys', x: 576, y: 0, w: 576, h: 384 }, { path: 'apps/counter', x: 0, y: 384, w: 576, h: 384 }],
  arrange: { tiling: { a: { leaf: 'apps/counter' }, b: { a: { leaf: 'apps/notes' }, b: { leaf: 'apps/deploys' }, dir: 'v', r: 0.5 }, dir: 'h', r: 0.5 } } };
  const before = structuredClone(web);
  const paths = readingOrder(web);
  assert.deepEqual(paths, ['apps/counter', 'apps/notes', 'apps/deploys'], 'Tiled reads its split tree');
  const m = W.mobileCopy(web, { id: 'mc', paths, compOf });
  assert.deepEqual(web, before, 'kinds never convert: the web screen is as it was');
  assert.equal(m.id, 'mc');
  assert.equal(m.name, 'Ops desk');
  assert.equal(m.icon, '🧰');
  assert.equal(m.mode, 'mobile');
  assert.equal(m.parked, true);
  assert.deepEqual(W.cardsOf(m, compOf).map((c) => [c.path, c.span, c.rows]), [['apps/counter', 2, 3], ['apps/notes', 2, 2], ['apps/deploys', 4, 3]]);
  assert.deepEqual(W.writerProblems(W.putMobile({ screens: [web], active: 'w1' }, m, home)), []);
  assert.deepEqual(W.mobileCopy(web, { id: 'x', paths: ['a', 'a', '', null, 'b'] }).tiles.map((t) => t.path), ['a', 'b'], 'a path once');
});

test('reading order follows the screen\'s mode', () => {
  const t = (path, x, y, extra = {}) => ({ path, x, y, w: 576, h: 384, ...extra });
  const tiles = [t('c', 0, 384), t('b', 576, 0), t('a', 0, 0), t('f', 0, 0, { float: { x: 1, y: 1, w: 1, h: 1 } })];
  assert.deepEqual(readingOrder({ tiles }), ['a', 'b', 'c', 'f'], 'Canvas: top to bottom, left to right, floats last');
  assert.deepEqual(readingOrder({ mode: 'fixed', tiles: [t('a', 0, 0, { fixed: { x: 0, y: 480, w: 576, h: 384 } }), t('b', 576, 0, { fixed: { x: 0, y: 0, w: 576, h: 384 } })] }), ['b', 'a'],
    'Fixed width: the places in its 48 columns');
  assert.deepEqual(readingOrder({ mode: 'doc', tiles: [t('a', 0, 0, { doc: { row: 1, col: 0, cols: 1 } }), t('b', 0, 0, { doc: { row: 0, col: 0, cols: 1 } })] }), ['b', 'a'],
    'Document: its rows');
  assert.deepEqual(readingOrder({ tiles: [t('a', 0, 0), t('a', 9, 9)] }), ['a']);
  assert.deepEqual(readingOrder(null), []);
});

test('putMobile and dropMobile keep the rest of the layout as another writer left it', () => {
  const l = { screens: [home()], active: 'h1', side: { width: 300, folders: [{ id: 'f', items: ['#mobile:mA', 'x'] }] }, tabOrder: ['h1'], recent: ['x'], hiddenOrg: { o: true }, drafts: { org: {}, folders: {} } };
  const a = W.putMobile(l, W.newMobileScreen({ id: 'mA', name: 'A' }), home);
  assert.deepEqual({ ...a, screens: undefined }, { ...l, screens: undefined });
  const b = W.putMobile(a, { ...W.mobileOf(a)[0], name: 'A2' }, home);
  assert.deepEqual(b.screens.map((s) => s.name), ['Home', 'A2'], 'replaced in place');
  const c = W.dropMobile(b, 'mA');
  assert.deepEqual(c.screens.map((s) => s.id), ['h1']);
  assert.deepEqual(c.side.folders[0].items, ['x'], 'its #mobile: item goes with it');
  assert.equal(c.side.width, 300);
  assert.deepEqual(W.putMobile({ screens: [], active: 'gone' }, W.newMobileScreen({ id: 'm', name: 'M' }), home).active, 'h1');
  const h = W.homeScreen('hh', { tiles: [{ path: 'apps/a', x: 0, y: 0, w: 1, h: 1 }, { path: 'apps/secret' }], mode: 'tiled', arrange: { tiling: { leaf: 'apps/a' } } }, new Set(['apps/a']));
  assert.deepEqual(h, { id: 'hh', name: 'Home', tiles: [{ path: 'apps/a', x: 0, y: 0, w: 1, h: 1 }], mode: 'tiled', arrange: { tiling: { leaf: 'apps/a' } } },
    'Home seeds from the workspace default: the tiles this person may read, its mode and arrange');
  assert.deepEqual(W.homeScreen('hh', null), { id: 'hh', name: 'Home', tiles: [] });
});

// ---- a card's tile switched off or no longer in the workspace (D351) ----
import { unlisted, openTileItems } from '../workspace-template/shell/menus.js';
import { dateWords } from '../web/tile-delete-words.js';

const lifecycle = [
  { path: 'root' }, { path: 'apps/on', title: 'On' }, { path: 'apps/off', title: 'Off', state: 'disabled' }, { path: 'apps/hid', state: 'hidden' },
  { path: 'apps/arch', state: 'offloaded' }, { path: 'apps/tpl', template: true }, { path: 'apps/en', state: 'enabled', title: 'Enabled' },
];

test('the editor\'s picker leaves switched-off tiles out (disabled and hidden), as the shell\'s Open tile does', () => {
  const rows = W.pickRows({ components: lifecycle, tiles: [{ path: 'apps/en' }], recent: ['apps/off', 'apps/on', 'apps/hid'] });
  assert.deepEqual(rows.map((r) => [r.path, r.recent, r.on]), [['apps/on', true, false], ['apps/en', false, true]], 'neither disabled nor hidden — nor offloaded, a template or root — even when recent');
  assert.deepEqual(W.pickRows({ components: lifecycle, q: 'off' }), [], 'not found by a query either');
  // the shell's own picker (menus.js Open tile, which the shell hands the editor) agrees
  const shell = openTileItems({ components: lifecycle, tiles: [], recent: [] }, { openTile() {} }).filter((it) => !it.kind).map((it) => it.keywords.split(' ')[0]);
  assert.deepEqual(shell.sort(), rows.map((r) => r.path).sort());
  for (const c of lifecycle) assert.equal(!!W.switchedOff(c), unlisted(c), `${c.path}: the editor's switched off is the shell's unlisted`);
});

test('a card\'s kind: a listed tile, switched off (never a frame), or no longer a component', () => {
  const by = new Map(lifecycle.map((c) => [c.path, c]));
  const recs = [
    { id: 'd1', tile: 'apps/gone', state: 'deleted', at: '2026-12-10T09:00:00Z', wipesAt: '2026-12-17T09:00:00Z' },
    { id: 'd2', tile: 'apps/gone', state: 'deleted', at: '2026-12-14T09:00:00Z', wipesAt: '2026-12-21T09:00:00Z' },
    { id: 'd3', tile: 'apps/gone', state: 'restoring', at: '2026-12-15T09:00:00Z' },
    { id: 'd4', tile: 'apps/other', state: 'deleted', at: '2026-12-15T09:00:00Z' },
  ];
  assert.equal(W.deletedRecord(recs, 'apps/gone').id, 'd2', 'the newest record still held (state deleted)');
  assert.equal(W.deletedRecord(recs, 'apps/none'), null);
  assert.equal(W.deletedRecord(null, 'apps/gone'), null, 'no records (not an admin, an older xbind)');
  assert.deepEqual(W.cardKind(by.get('apps/on')), { kind: 'tile' });
  assert.deepEqual(W.cardKind(by.get('apps/en')), { kind: 'tile' });
  assert.deepEqual(W.cardKind(by.get('apps/off')), { kind: 'off', state: 'disabled' });
  assert.deepEqual(W.cardKind(by.get('apps/hid')), { kind: 'off', state: 'hidden' });
  assert.deepEqual(W.cardKind(null), { kind: 'gone' }, 'not a component: deleted, or not readable by this person');
  assert.deepEqual(W.cardKind(null, W.deletedRecord(recs, 'apps/gone')), { kind: 'gone', at: '2026-12-14T09:00:00Z', wipesAt: '2026-12-21T09:00:00Z', wiping: false });
  // the dates as every surface of a delete says them (the shell's route strip, the admin console's Deleted tiles)
  assert.deepEqual(W.cardKind(null, { tile: 'x', state: 'deleted', at: '2026-12-14T09:00:00Z', committed: '2026-12-14T09:00:02Z', wipesAt: '2026-12-21T09:00:02Z', wipe: { at: '2026-12-22T09:00:02Z', state: 'scheduled' } }),
    { kind: 'gone', at: '2026-12-14T09:00:02Z', wipesAt: '2026-12-22T09:00:02Z', wiping: false }, 'the commit, and the wipe\'s own time once it has one');
  assert.equal(W.cardWords(W.cardKind(by.get('apps/off'))).line,
    'Switched off (disabled): an admin enables it again in the admin console. Its terminals and agent sessions keep working.');
  assert.equal(W.cardWords(W.cardKind(by.get('apps/hid'))).head, 'Switched off (hidden)');
  assert.equal(W.cardWords({ kind: 'gone' }).line, 'No longer in this workspace, or not shared with you.');
  const w = W.cardWords(W.cardKind(null, W.deletedRecord(recs, 'apps/gone')));
  assert.equal(w.line, `No longer in this workspace: deleted on ${dateWords('2026-12-14T09:00:00Z')}; it can be restored until ${dateWords('2026-12-21T09:00:00Z')}.`);
  assert.match(w.line, /deleted on \w{3} 1[34] Dec 2026; it can be restored until \w{3} 2[01] Dec 2026\.$/);
  assert.equal(w.head + w.rest, w.line);
  assert.equal(W.cardWords({ kind: 'gone', at: '2026-12-14T09:00:00Z', wipesAt: '' }).line, `No longer in this workspace: deleted on ${dateWords('2026-12-14T09:00:00Z')}.`);
  assert.equal(W.cardWords({ kind: 'gone', at: '2026-12-14T09:00:00Z', wipesAt: '2026-12-21T09:00:00Z', wiping: true }).line,
    `No longer in this workspace: deleted on ${dateWords('2026-12-14T09:00:00Z')}.`, 'a wipe running: no restore offered');
  assert.equal(W.cardWords({ kind: 'tile' }).line, '');
});

test('a switched-off or gone card keeps its place: a move or resize of another card writes it back as it was', () => {
  const compOfL = (p) => lifecycle.find((c) => c.path === p) ?? null;
  let s = W.newMobileScreen({ id: 'm', name: 'M' });
  for (const p of ['apps/on', 'apps/off', 'apps/gone', 'apps/en']) s = W.addCard(s, p, compOfL);
  s = W.resizeCard(s, 'apps/off', { span: 3, rows: 2 }, compOfL);
  s = W.moveCard(s, 'apps/en', 0, compOfL);
  s = W.resizeCard(s, 'apps/on', { span: 4, rows: 4 }, compOfL);
  assert.deepEqual(W.cardsOf(s, compOfL).map((c) => [c.path, c.span, c.rows]),
    [['apps/en', 2, 2], ['apps/on', 4, 4], ['apps/off', 3, 2], ['apps/gone', 2, 2]], 'their order and sizes kept');
  assert.deepEqual(W.writerProblems(W.putMobile({}, s, home)), []);
});

test('the mobile editor\'s store says who reads its layout — on the load and on the fresh read before each save (D363)', async () => {
  const { MobileStore } = await import('../web/mobile-store.js');
  const calls = [];
  const was = globalThis.fetch;
  globalThis.fetch = async (url, init = {}) => { calls.push({ url, method: init.method || 'GET', writer: (init.headers || {})['X-Prefs-Writer'] || '' }); return { ok: true, status: 200, json: async () => ({ screens: [] }) }; };
  try {
    const s = new MobileStore();
    s.components = [{ path: 'apps/notes' }];
    await s._layout();
    s._put({ id: 'm1', name: 'On call', mode: 'mobile', parked: true, tiles: [], arrange: { mobile: { v: 1 } } });
    await s.flush();
    const layoutCalls = calls.filter((c) => c.url === '/api/xbin/prefs/layout');
    assert.deepEqual(layoutCalls.map((c) => c.method), ['GET', 'GET', 'PUT']);
    assert.ok(layoutCalls.every((c) => c.writer === s._writer && /^mobile-/.test(c.writer)), JSON.stringify(layoutCalls));
  } finally { globalThis.fetch = was; }
});
