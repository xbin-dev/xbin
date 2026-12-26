// hack/agent-template-native-resandbox.test.mjs — a project's Settings in the
// agent template's native view (API-projects.md §Projects in the UI, D284):
// the sandbox's settings (each a row of a disclosure), Recreate sandbox… — a
// pushed screen of the new sandbox's manager, image, size and network, from
// the ones it has (the wizard's pickers), saying what stays, its one
// Recreate in the toolbar posting the settings chosen with force — and a
// workspace that could not be made: Retry (nothing new) and Change
// settings… (the screen, Create). Rendered in node with hack/xbn/node.mjs
// over the browser tests' stubs (test/native-projects-stub.mjs), as
// agent-template-native-projects.test.mjs does. Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { runNative } from './xbn/node.mjs';
import { PHONE } from './agent-template-native-caps.mjs';
import { installHooks } from './xbn/hooks.mjs';

installHooks(); // /vendor/<name> as xbind serves it: the kit the template's models import (web/<name>)
const { projSeed } = await import('../builtin-templates/agent/test/projects-stub.mjs');

const TPL = new URL('../builtin-templates/agent/', import.meta.url).pathname;
const NOW = Date.UTC(2026, 8, 21, 12);

async function run(seed, steps = [], hash = '') {
  const r = await runNative({ caps: PHONE, entry: TPL + 'native.js', data: { now: NOW, self: 'apps/agent', setup: TPL + 'test/native-projects-stub.mjs', seed },
    steps: [{ wait: 60 }, ...steps], state: hash ? { hash } : null });
  assert.equal(r.fatal, null);
  assert.deepEqual(r.errors, [], 'no runtime errors');
  assert.deepEqual(r.diagnostics.filter((d) => d.level !== 'info'), [], 'no diagnostics');
  r.calls = (r.extra && r.extra.calls) || [];
  return r;
}

// all/find: nodes of a tree by type and props (a subset, compared as JSON)
function all(root, m, out = []) {
  if (!root) return out;
  if ((!m.t || root.t === m.t) && Object.entries(m.p || {}).every(([k, v]) => JSON.stringify((root.p || {})[k]) === JSON.stringify(v))) out.push(root);
  for (const c of root.c || []) all(c, m, out);
  return out;
}
const find = (tree, m) => all(tree.root || tree, m)[0] || null;
const bodies = (r, method, re) => r.calls.filter((c) => c.method === method && re.test(c.url)).map((c) => JSON.parse(c.body));
const btn = (label) => ({ t: 'button', p: { label } });
const topScreen = (tree) => { const n = find(tree, { t: 'nav' }); return n.c[n.c.length - 1]; };

// the manager offers two sizes: Recreate sandbox picks the bigger one
const MGR2 = { provider: 'apps/coding-sandbox', title: 'Coding sandboxes', ok: true, caps: ['exec', 'files'], egress: ['none', 'internet'],
  images: [{ id: 'base', title: 'Debian', default: true }, { id: 'go', title: 'Go' }],
  sizes: [{ id: 'small', memMiB: 2048, vcpus: 2, diskGiB: 20, default: true }, { id: 'large', memMiB: 8192, vcpus: 8, diskGiB: 80 }], limits: {} };

test('Projects: settings — the sandbox\'s settings; Recreate sandbox… a screen of them, from the ones it has, then one Recreate', async () => {
  const r = await run(projSeed({ sbxManagers: [MGR2] }), [
    { tap: btn('Project settings') },
    { wait: 60 },
    { snapshot: 'settings' },
    { tap: btn('Recreate sandbox…') },
    { wait: 60 },
    { snapshot: 'form' },
    { event: [{ t: 'picker', p: { label: 'Size' } }, 'change', { value: 'large' }] },
    { wait: 30 },
    { snapshot: 'changed' },
    { tap: btn('Recreate') },
    { wait: 80 },
    { snapshot: 'after' },
  ], 'proj=7');
  const s = topScreen(r.snapshots.settings);
  const set = find(s, { t: 'disclosure', p: { title: 'Its settings' } });
  assert.deepEqual(all(set, { t: 'row' }).map((x) => [x.p.title, x.p.subtitle]),
    [['Manager', 'Coding sandboxes'], ['Image', 'Go'], ['Size', 'small (2 vCPU, 2 GiB RAM, 20 GiB disk)'], ['Network', 'internet']], 'each setting its own row');
  assert.ok(!JSON.stringify(set).includes('·'), 'no middle dots');
  const f = topScreen(r.snapshots.form);
  assert.deepEqual([f.p.title, f.p.subtitle], ['Recreate the sandbox', 'Web']);
  const val = (screen, label) => find(screen, { t: 'picker', p: { label } }).p.value;
  assert.deepEqual(['Image', 'Size', 'Network'].map((l) => val(f, l)), ['go', 'small', 'internet'], 'the sandbox\'s own settings, not the manager\'s defaults');
  assert.equal(find(f, { t: 'picker', p: { label: 'Manager' } }), null, 'one manager: nothing to pick');
  assert.deepEqual(find(f, { t: 'picker', p: { label: 'Size' } }).p.options.map((o) => o.label), ['small (2 vCPU, 2 GiB RAM, 20 GiB disk)', 'large (8 vCPU, 8 GiB RAM, 80 GiB disk)']);
  const stays = find(f, { t: 'notice', p: { title: 'The old sandbox stays' } });
  assert.match(stays.p.text, /web stays, without the project's credentials\. What was never pushed stays only there/);
  assert.equal(val(topScreen(r.snapshots.changed), 'Size'), 'large');
  assert.deepEqual(bodies(r, 'POST', /\/projects\/7\/sandbox\/recreate$/),
    [{ force: true, new: { provider: 'apps/coding-sandbox', image: 'go', size: 'large', egress: 'internet' } }], 'one Recreate: the settings chosen, force — the screen said it stays');
  assert.equal(topScreen(r.snapshots.after).p.title, 'Settings', 'done: back to Settings');
  assert.equal(find(find(topScreen(r.snapshots.after), { t: 'disclosure', p: { title: 'Its settings' } }), { t: 'row', p: { title: 'Size' } }).p.subtitle,
    'large (8 vCPU, 8 GiB RAM, 80 GiB disk)', '…its settings read again');
});

test('Projects: settings — a workspace that could not be made: Retry (the same settings), Change settings… (the screen, to make it)', async () => {
  const failedSeed = () => {
    const seed = projSeed({ sbxManagers: [MGR2] });
    seed.status[7] = { ...seed.status[7], sandbox: { ref: '', provider: 'apps/coding-sandbox', image: 'go', size: 'large', egress: 'internet' }, creds: [],
      workspace: { failed: true, text: 'couldn\'t create the project\'s workspace — the sandbox service is at its limit of sandboxes or running commands. Retry to try again', detail: 'Aurora POST /instances: 429' } };
    return seed;
  };
  const r = await run(failedSeed(), [
    { tap: btn('Project settings') },
    { wait: 60 },
    { snapshot: 'settings' },
    { tap: btn('Retry') },
    { wait: 60 },
  ], 'proj=7');
  const s = topScreen(r.snapshots.settings);
  assert.match(find(s, { t: 'notice', p: { title: 'Workspace' } }).p.text, /couldn't create the project's workspace/);
  assert.ok(find(s, btn('Change settings…')) && !find(s, btn('Recreate sandbox…')), 'Change settings… in place of Recreate sandbox…');
  assert.ok(find(s, { t: 'disclosure', p: { title: 'Details' } }));
  assert.deepEqual(bodies(r, 'POST', /\/projects\/7\/sandbox\/recreate$/), [{}], 'Retry: nothing new — the same settings, the same clientId');
  const c = await run(failedSeed(), [
    { tap: btn('Project settings') },
    { wait: 60 },
    { tap: btn('Change settings…') },
    { wait: 60 },
    { snapshot: 'form' },
  ], 'proj=7');
  const f = topScreen(c.snapshots.form);
  assert.equal(f.p.title, 'A sandbox for the project');
  assert.ok(find(f, btn('Create')), 'its toolbar: Create');
  assert.equal(find(f, { t: 'picker', p: { label: 'Size' } }).p.value, 'large', 'from the settings it asked for');
  assert.match(find(f, { t: 'notice' }).p.text, /no sandbox/);
});
