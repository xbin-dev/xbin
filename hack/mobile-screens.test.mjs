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
