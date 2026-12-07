// hack/deploy-import.test.mjs — unit tests for web/deploy-import.js (D290),
// run by `make js-test`: an imported tile's Deployments panel leaves out
// what would put other code on its primary — Deploy, Promote onto it, live
// reload onto it, Reload now, reassigning and protecting it, Roll back from
// its deploy log — and its primary's row runs the import; a tile that isn't
// imported gets the panel's own view models back untouched.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as DI from '../web/deploy-import.js';
import { panelRows, panelHeader, panelActions, logRows } from '../web/deploy-panel.js';
import { opts, paused, onDev, mainPinned, devLive, at } from './deploy-fixtures.mjs';

const ids = (l) => l.map((a) => a.id);

test('a tile that is not imported: everything as it was', () => {
  for (const s of [paused(), onDev()]) {
    const r = panelRows(s, opts), h = panelHeader(s, opts);
    assert.equal(DI.rows(r, false), r);
    assert.equal(DI.header(h, s, false), h);
    for (const n of ['', 'main', ...(s.liveReload === 'dev' ? ['dev'] : [])]) {
      const a = panelActions(s, n, opts);
      assert.equal(DI.actions(a, s, n, false), a);
    }
  }
});

test('the primary runs the import', () => {
  const r = DI.rows(panelRows(onDev(), opts), true);
  assert.deepEqual(r.map((x) => [x.name, x.code, x.icon]), [['main', 'runs the import', 'download'], ['dev', 'work tree', 'live']]);
});

test('no editable deployment: no live reload sentence, no action onto main', () => {
  const s = paused({ workTree: undefined });
  const h = DI.header(panelHeader(s, opts), s, true);
  assert.equal(h.text, '');
  assert.deepEqual(h.actions, []);
  assert.deepEqual(DI.editables(s), []);
});

test('an editable deployment: its live reload stays, main is never a target', () => {
  const s = onDev();
  const before = panelHeader(s, opts), h = DI.header(before, s, true);
  assert.equal(h.text, before.text);
  assert.ok(ids(h.actions).includes('pause'), 'pause live reload on dev stays');
  for (const a of h.actions) for (const x of a.items || []) assert.ok(!x.id.endsWith('/main'), x.id);
  assert.deepEqual(DI.editables(s).map((d) => d.name), ['dev']);
});

test('the actions: main has neither Deploy nor Promote; dev may not promote onto main; the primary stays put', () => {
  const s = onDev();
  const main = ids(DI.actions(panelActions(s, 'main', opts), s, 'main', true));
  assert.ok(!main.includes('deploy') && !main.includes('promote'), main.join());
  assert.ok(main.includes('limits') && main.includes('open'));
  const dev = ids(DI.actions(panelActions(s, 'dev', opts), s, 'dev', true));
  assert.ok(dev.includes('deploy') && !dev.includes('promote'), dev.join());
  const wide = ids(DI.actions(panelActions(s, '', opts), s, '', true));
  assert.ok(!wide.includes('reassign') && !wide.includes('protect') && !wide.includes('unprotect'), wide.join());
});

test('the primary\'s deploy log has no Roll back; dev\'s keeps its own', () => {
  const s = paused({ deployments: [mainPinned(), devLive()] });
  const entries = [{ id: 3, how: 'import', result: 'ok', checkpoint: 'c:3f2a1c9', requestedAt: at(5), by: 'xbind' },
    { id: 2, how: 'import', result: 'ok', checkpoint: 'c:1e9d0aa', requestedAt: at(60), by: 'xbind' }];
  const before = logRows(s, 'main', entries, opts);
  assert.ok(before.some((r) => r.rollback), 'the panel offers one');
  assert.ok(DI.logRows(before, s, 'main', true).every((r) => !r.rollback));
  assert.equal(DI.logRows(before, s, 'dev', true), before);
});
