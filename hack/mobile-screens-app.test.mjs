// hack/mobile-screens-app.test.mjs — what the xbin app writes into the layout
// pref (D348), held to the rules every writer of mobile screens keeps
// (docs/protocol/workspace.md §Mobile screens), run by `make js-test`:
//
//   the app's writer (XbinCore MobileLayout) is required by its Swift tests
//   (MobileLayoutTests.goldens) to produce exactly the files in
//   native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/mobile-screens/
//   out-*.json from the inputs beside them (hack/mobile-screens.test.mjs's
//   layout, and the legacy fixture of internal/obs); here each one meets
//   the shell of the compat baseline, v0.3.79 (docs/compat.md) — FROZEN
//   below from that release, as in hack/mobile-screens.test.mjs — and the
//   current shell (shell/modes.js).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { splitScreens, isMobileScreen, screenIcon } from '../workspace-template/shell/modes.js';

const DIR = new URL('../native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/mobile-screens/', import.meta.url);
const read = (name) => JSON.parse(readFileSync(new URL(name, DIR), 'utf8'));
const outs = readdirSync(DIR).filter((f) => f.startsWith('out-') && f.endsWith('.json')).sort();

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
  constructor() { this._screens = []; this._orgScreens = []; this._tabOrder = []; this._side = { width: 224, collapsed: false, folders: [] }; }
  load(l) { // _loadLayout, bx-shell.js:509-530
    if (Array.isArray(l?.tabOrder)) this._tabOrder = l.tabOrder.filter((x) => typeof x === 'string');
    if (Array.isArray(l?.recent)) this._recent = l.recent.filter((x) => typeof x === 'string').slice(0, 20);
    if (l?.hiddenOrg && typeof l.hiddenOrg === 'object') this._hiddenOrg = l.hiddenOrg;
    if (Array.isArray(l?.screens) && l.screens.length) {
      this._screens = l.screens.map((s) => ({ ...s, tiles: gridMigrate(s.tiles ?? []) }));
      const known = l.screens.some((s) => s.id === l.active);
      this._active = known ? l.active : l.screens[0].id;
      const vis = this._visibleTabs();
      if (vis.length && !vis.some((t) => t.id === this._active)) this._active = vis[0].id;
    }
    if (l?.side && typeof l.side === 'object') this._side = { width: 224, collapsed: false, folders: [], ...l.side };
    return this;
  }
  _tabList() { // bx-shell.js:1253
    const all = this._screens.map((s) => ({ kind: 'personal', id: s.id, s }));
    const by = new Map(all.map((t) => [t.id, t]));
    const out = [], seen = new Set();
    for (const id of this._tabOrder ?? []) { const t = by.get(id); if (t && !seen.has(id)) { out.push(t); seen.add(id); } }
    for (const t of all) if (!seen.has(t.id)) { out.push(t); seen.add(t.id); }
    return out;
  }
  _visibleTabs() { return this._tabList().filter((t) => !t.s.parked); }
  get _screen() { return this._screens.find((s) => s.id === this._active); }
  treeScreens() { // bx-side.js _folderTemplate: a '#screen:<id>' item naming one of _screens is a tree row
    const rows = [];
    for (const f of this._side.folders ?? []) for (const it of f.items ?? []) if (it.startsWith('#screen:') && this._screens.some((x) => x.id === it.slice(8))) rows.push(it.slice(8));
    return rows;
  }
  save() { // _saveNow, bx-shell.js:583: the whole object, the keys it knows
    return JSON.parse(JSON.stringify({ screens: this._screens, active: this._active, side: this._side,
      tabOrder: this._tabOrder, hiddenOrg: this._hiddenOrg, recent: this._recent, drafts: { org: {}, folders: {} } }));
  }
}

test('the app\'s goldens are there (MobileLayoutTests writes them)', () => {
  assert.ok(outs.length >= 10, `only ${outs.length} goldens`);
});

// the layout each golden was written over (its screens the app didn't write stay exactly as they came)
const canon = (v) => (Array.isArray(v) ? `[${v.map(canon).join(',')}]`
  : v && typeof v === 'object' ? `{${Object.keys(v).sort().map((k) => `${JSON.stringify(k)}:${canon(v[k])}`).join(',')}}` : JSON.stringify(v));
const inputOf = (name) => (name.includes('old-shell') ? read('input-old-save.json') : name.startsWith('out-new-empty') ? { screens: [] } : read('input-shell-test.json'));

for (const name of outs) {
  test(`${name}: a v0.3.79 shell shows no mobile screen and keeps each, field for field, on save`, () => {
    const l = read(name);
    const before = new Map(inputOf(name).screens.map((s) => [s.id, canon(s)]));
    const written = (s) => before.get(s.id) !== canon(s);
    const mobile = l.screens.filter((s) => s.mode === 'mobile');
    const ids = new Set(mobile.map((s) => s.id));
    assert.ok(l.screens.some((s) => s.mode !== 'mobile'), 'never a layout of mobile screens alone');
    for (const s of mobile) {
      assert.equal(s.parked, true, `${s.id} parked`);
      assert.notEqual(l.active, s.id, `${s.id} never active`);
      if ('icon' in s) assert.equal(screenIcon(s), s.icon, `${s.id}: its icon is one emoji`);
    }
    const sh = new OldShell().load(l);
    assert.ok(!sh._visibleTabs().some((t) => ids.has(t.id)), 'no tab');
    assert.ok(sh._screen && !ids.has(sh._screen.id), 'the canvas draws a web screen');
    assert.ok(!sh.treeScreens().some((id) => ids.has(id)), 'no tree row: filed as #mobile:, never #screen:');
    const saved = sh.save();
    for (const s of mobile) {
      const back = saved.screens.find((x) => x.id === s.id);
      assert.ok(back, `${s.id} kept`);
      assert.deepEqual({ ...back, tiles: back.tiles.map(({ x, y, w, h, ...rest }) => rest) },
        { ...s, tiles: s.tiles.map(({ x, y, w, h, ...rest }) => rest) }, `${s.id}: every field, each card's place`);
      if (written(s)) {
        for (const t of s.tiles) {
          assert.ok(['x', 'y', 'w', 'h'].every((k) => typeof t[k] === 'number'), `${s.id}/${t.path} canvas-valid`);
          assert.ok(Number.isInteger(t.mobile?.i), `${s.id}/${t.path}: its place (mobile.i)`);
        }
      }
    }
    // …and the current shell keeps them aside, in order, and reads its save back the same
    assert.deepEqual(splitScreens(l.screens).mobile.map((s) => s.id), mobile.map((s) => s.id));
    assert.deepEqual(splitScreens(saved.screens).mobile.map((s) => s.id), mobile.map((s) => s.id));
    assert.ok(splitScreens(l.screens).web.every((s) => !isMobileScreen(s)));
  });
}

test('the app\'s writes keep what other clients wrote (the inputs\' other screens and keys)', () => {
  const input = read('input-shell-test.json');
  for (const [name, touched] of [['out-set-cards.json', 'k3x9q2a'], ['out-rename.json', 'm2'], ['out-new-beside.json', 'mnew003']]) {
    const out = read(name);
    for (const s of input.screens) if (s.id !== touched) assert.deepEqual(out.screens.find((x) => x.id === s.id), s, `${name}: ${s.id}`);
    for (const k of ['active', 'tabOrder', 'recent', 'hiddenOrg', 'drafts', 'side', 'mobileFolders']) assert.deepEqual(out[k], input[k], `${name}: ${k}`);
  }
  const removed = read('out-removed.json');
  assert.ok(!removed.screens.some((s) => s.id === 'k3x9q2a'));
  assert.deepEqual(removed.side.folders[0].items, ['#screen:w2', 'apps/a'], 'its #mobile: item goes with it');
});
