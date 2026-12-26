// hack/agent-template-native-tile.test.mjs — the tile the app's UI tests of
// Projects open (builtin-templates/agent/test/native-tile.mjs, put at
// apps/projects by native/ios/scripts/e2e-xbind.sh): written to a directory of
// its own, it runs from there as the app runs it, with nothing of node's, and
// what is done in it stays done. And the one with sandboxes (apps/boxes).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mkdtempSync, readdirSync, readFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { runNative } from './xbn/node.mjs';
import { PHONE } from './agent-template-native-caps.mjs';
import { makeTile } from '../builtin-templates/agent/test/native-tile.mjs';

const walk = (d) => readdirSync(d, { withFileTypes: true }).flatMap((f) => (f.isDirectory() ? walk(join(d, f.name)) : [join(d, f.name)]));
const all = (n, t, p = {}, out = []) => {
  if (n && n.t === t && Object.entries(p).every(([k, v]) => JSON.stringify((n.p || {})[k]) === JSON.stringify(v))) out.push(n);
  for (const c of (n && n.c) || []) all(c, t, p, out);
  return out;
};
const top = (tree) => all(tree.root || tree, 'screen').at(-1);

test('apps/projects: the agent\'s Projects over the fake backend, as a tile of its own', async () => {
  const dir = mkdtempSync(join(tmpdir(), 'native-tile-'));
  try {
    makeTile(dir);
    for (const f of walk(dir)) if (f.endsWith('.js')) assert.doesNotMatch(readFileSync(f, 'utf8'), /^\s*import[^;]*['"](node:|\.\.\/test\/)/m, `${f}: nothing a page can't load`);
    const row = (title) => ({ t: 'row', p: { title } });
    const r = await runNative({ caps: PHONE, entry: join(dir, 'native.js'), data: { self: 'apps/projects' }, state: { hash: 'proj=7' }, steps: [{ wait: 200 }, { snapshot: 'board' },
      { tap: { t: 'button', p: { label: 'Approve' } } }, { wait: 600 }, { snapshot: 'answered' }, { tap: row('Prices in cents, everywhere') }, { wait: 100 }, { snapshot: 'task' }] });
    assert.equal(r.fatal, null);
    assert.deepEqual(r.errors, []);
    const needs = (snap) => all(all(top(snap), 'section', { title: 'Needs you' })[0], 'row').map((x) => x.p.title);
    assert.deepEqual(needs(r.snapshots.board), ['Which address provider', 'Clean up the staging database', 'Report on the slow search']);
    assert.deepEqual(needs(r.snapshots.answered), ['Which address provider', 'Report on the slow search'], 'answered: it is at work');
    assert.equal(top(r.snapshots.task).p.title, '#9');
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test('apps/boxes: a conversation beside sandboxes; what a terminal dials is the tile\'s own', async () => {
  const dir = mkdtempSync(join(tmpdir(), 'native-tile-'));
  try {
    makeTile(dir, 'sandboxes');
    assert.deepEqual(readdirSync(dir).sort(), ['debug', 'model', 'native', 'native.js', 'stub', 'view.js'], 'the rest stands there already');
    for (const f of walk(dir)) if (f.endsWith('.js')) assert.doesNotMatch(readFileSync(f, 'utf8'), /^\s*import[^;]*['"](node:|\.\.\/test\/)/m, `${f}: nothing a page can't load`);
    const r = await runNative({ caps: PHONE, entry: join(dir, 'native.js'), data: { self: 'apps/boxes' }, state: { hash: 'c=1' }, steps: [{ wait: 200 },
      { event: [{ t: 'screen', p: { title: 'Clean up the orders' } }, 'title', {}] }, { wait: 30 }, { tap: { t: 'row', p: { title: 'Sandbox' } } }, { wait: 60 }, { snapshot: 'here' },
      { tap: { t: 'row', p: { title: 'Terminal' } } }, { wait: 60 }, { snapshot: 'one' }, { tap: { t: 'button', p: { label: 'New shell' } } }, { wait: 60 }, { snapshot: 'two' },
      { event: [{ t: 'nav' }, 'pop', { depth: 3 }] }, { wait: 30 }, { snapshot: 'left' }, { tap: { t: 'row', p: { title: 'Terminal' } } }, { wait: 60 }, { snapshot: 'back' }] });
    assert.equal(r.fatal, null);
    assert.deepEqual(r.errors, []);
    const term = (snap) => all(top(r.snapshots[snap]), 'terminal').map((x) => x.p.src);
    assert.match(term('one').join(), /^sandboxes\/apps\/coding-sandbox%7Capi\/terminal\?.*tab=t\w+$/);
    assert.notEqual(term('two')[0], term('one')[0], 'a shell of its own');
    assert.deepEqual(all(top(r.snapshots.two), 'picker')[0].p.options.map((o) => o.label), ['api', 'api 2']);
    assert.equal(all(top(r.snapshots.left), 'row', { title: 'Terminal' })[0].p.detail, '2 open', 'Back leaves them running');
    assert.deepEqual([term('back'), all(top(r.snapshots.back), 'picker')[0].p.options.length], [term('two'), 2], 'Terminal goes back to the one shown last, and opens no third');
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});
