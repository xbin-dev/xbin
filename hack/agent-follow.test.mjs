// hack/agent-follow.test.mjs — the shell after the person's own Apply in
// xbin's review (workspace-template/shell/agent-follow.js): the tiles the plan
// created open on the screen in view (D281) — but not one a screen line of
// the same Apply places — and the screen its lines made or arranged is shown
// once this tab has read its layout again, never while an edit is under way
// here (D362, D363). The browser end is the UI harness's wsScreens pass.
// Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { refOf, screensOf, unplaced, reread, showScreen, followApply } from '../workspace-template/shell/agent-follow.js';

// a shell as agent-follow.js sees it: what its reads bring is `served`; every call is logged in order
function shell(o = {}) {
  const s = {
    _layoutLoaded: true, _orgDrafts: {}, _folderDrafts: {}, _dialogs: [], _active: 'home', log: [],
    _screens: [{ id: 'home' }], _orgScreens: [], _mobileScreens: [], _orgMobile: [],
    served: null,
    async _loadLayout() { this.log.push('read layout'); if (this.served) Object.assign(this, this.served); this._active = this.served?.savedActive ?? this._active; },
    async _loadShared() { this.log.push('read shared'); },
    _openScreen(id) { this.log.push(`show ${id}`); this._active = id; },
    _openOrgScreen(id) { this.log.push(`show org ${id}`); this._active = id; },
    requestUpdate() {},
    ...o,
  };
  return s;
}
const openers = (s) => ({
  openCreated: async (sh, tiles) => { s.log.push(`open ${tiles.join(',') || '-'}`); },
  openMobile: (sh, id) => { s.log.push(`phone ${id}`); },
});

test('refOf: the person\'s own and an org\'s screens; the workspace default has no tab of its own', () => {
  assert.deepEqual(refOf('me/s1'), { own: true, id: 's1' });
  assert.deepEqual(refOf('org/sales/o-1'), { own: false, id: 'o-1' });
  for (const r of ['default', 'me/', 'me/a/b', 'org/sales', '', null]) assert.equal(refOf(r), null, String(r));
});

test('unplaced: a created tile a screen line of the same Apply places is not opened on the screen in view', () => {
  const d = { tiles: ['apps/notes', 'apps/x'], screens: [{ ref: 'me/s1', tiles: ['apps/notes', 'apps/crm'] }, { ref: 'bad' }, null, 'me/s2'] };
  assert.deepEqual(screensOf(d), [{ ref: 'me/s1', tiles: ['apps/notes', 'apps/crm'] }, { ref: 'bad', tiles: [] }]);
  assert.deepEqual(unplaced(d), ['apps/x']);
  assert.deepEqual(unplaced({ tiles: ['apps/a'] }), ['apps/a'], 'a dock from before screens: every created tile opens, as D281');
});

test('an Apply without a screen line: the created tiles open on the screen in view, nothing is read, nothing moves (D281 as it was)', async () => {
  const s = shell();
  assert.equal(await followApply(s, { tiles: ['apps/a', 'apps/b'] }, openers(s)), null);
  assert.deepEqual(s.log, ['open apps/a,apps/b']);
  assert.equal(s._active, 'home');
});

test('a screen the Apply made: read again first (the tab has seen the line), then the tiles no line places, then the screen shows', async () => {
  const s = shell({ served: { _screens: [{ id: 'home' }, { id: 's1' }], savedActive: 'home' } });
  const shown = await followApply(s, { tiles: ['apps/notes', 'apps/x'], screens: [{ ref: 'me/s1', tiles: ['apps/notes', 'apps/crm', 'apps/mail'] }] }, openers(s));
  assert.deepEqual(shown, { own: true, id: 's1', phone: false });
  assert.deepEqual(s.log, ['read layout', 'read shared', 'open apps/x', 'show s1']);
  assert.equal(s._active, 's1');
});

test('the screen in view is kept across the read — and a line that arranged it shows it again', async () => {
  const s = shell({ _active: 's1', _screens: [{ id: 'home' }, { id: 's1' }], served: { _screens: [{ id: 'home' }, { id: 's1' }], savedActive: 'home' } });
  assert.equal(await reread(s), true);
  assert.equal(s._active, 's1', 'the read keeps what the tab shows (layout-sync.js\'s rule)');
  const shown = await followApply(s, { tiles: [], screens: [{ ref: 'me/s1', tiles: ['apps/crm'] }] }, openers(s));
  assert.deepEqual(shown, { own: true, id: 's1', phone: false });
});

test('an edit under way here holds the read and the screen until it ends; one that never ends shows nothing', async () => {
  const s = shell({ _menu: {}, served: { _screens: [{ id: 'home' }, { id: 's1' }] } });
  let waits = 0;
  const wait = async () => { waits++; s.log.push('wait'); if (waits === 3) s._menu = null; };
  await followApply(s, { tiles: [], screens: [{ ref: 'me/s1', tiles: [] }] }, { ...openers(s), wait });
  assert.deepEqual(s.log, ['wait', 'wait', 'wait', 'read layout', 'read shared', 'open -', 'show s1'], 'no read while a menu is open: a reload would lose the edit');
  const busy = shell({ _saveTimer: 1, served: { _screens: [{ id: 'home' }, { id: 's1' }] } });
  let n = 0;
  assert.equal(await followApply(busy, { tiles: [], screens: [{ ref: 'me/s1', tiles: [] }] }, { ...openers(busy), wait: async () => { n++; } }), null);
  assert.equal(n, 240, 'a minute of quarter seconds');
  assert.ok(!busy.log.includes('read layout') && !busy.log.some((l) => l.startsWith('show')), busy.log.join(' | '));
});

test('a save of this tab\'s on its way lands before the read: a read served first would bring back what it changed', async () => {
  let land;
  const s = shell({ served: { _screens: [{ id: 'home' }, { id: 's1' }] } });
  s._saving = new Promise((r) => { land = () => { s.log.push('save landed'); r(); }; });
  const done = followApply(s, { tiles: [], screens: [{ ref: 'me/s1', tiles: [] }] }, openers(s));
  await new Promise((r) => setTimeout(r, 5));
  assert.deepEqual(s.log, [], 'nothing read while the save is on its way');
  land();
  await done;
  assert.deepEqual(s.log, ['save landed', 'read layout', 'read shared', 'open -', 'show s1']);
  const t = shell({ served: { _screens: [{ id: 'home' }, { id: 's1' }] } });
  t._saving = Promise.resolve().then(() => { t._menu = {}; }); // an edit began while it landed
  assert.equal(await followApply(t, { tiles: ['apps/x'], screens: [{ ref: 'me/s1', tiles: [] }] }, openers(t)), null);
  assert.deepEqual(t.log, ['open apps/x'], 'nothing read, nothing shown: the screen is among the tabs once the layout reloads');
});

test('which screen shows: the last web screen the Apply made or arranged, an org\'s too; else the last phone screen; never the workspace default', () => {
  const s = shell({ _screens: [{ id: 'home' }, { id: 's1' }, { id: 's2' }], _orgScreens: [{ id: 'o1' }], _mobileScreens: [{ id: 'p1' }], _orgMobile: [{ id: 'op1' }] });
  const o = openers(s);
  assert.deepEqual(showScreen(s, ['me/s1', 'me/s2', 'me/p1'], o.openMobile), { own: true, id: 's2', phone: false });
  assert.deepEqual(showScreen(s, ['me/s1', 'org/sales/o1'], o.openMobile), { own: false, id: 'o1', phone: false });
  assert.deepEqual(showScreen(s, ['me/p1', 'org/sales/op1'], o.openMobile), { own: false, id: 'op1', phone: true });
  assert.deepEqual(showScreen(s, ['me/p1'], o.openMobile), { own: true, id: 'p1', phone: true });
  assert.equal(showScreen(s, ['default'], o.openMobile), null);
  assert.equal(showScreen(s, ['me/gone', 'org/sales/s1'], o.openMobile), null, 'a screen the layout doesn\'t hold (an org screen is never among the person\'s own)');
  assert.deepEqual(s.log, ['show s2', 'show org o1', 'phone op1', 'phone p1']);
});
