// hack/agent-template-native-light.test.mjs — the agent template's native
// view on a slow link (D417): what opening a conversation of screenshots
// asks for, counted — the requests before its first words, what each picture
// is asked at, what the app is told of its size — on an app of today and one
// from before. Rendered in node against the fake backend, as
// hack/agent-template-native.test.mjs does. Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { runNative } from './xbn/node.mjs';
import { BEFORE as PHONE } from './agent-template-native-caps.mjs'; // an app from before a turn folds (D425): what it draws stays; today's is agent-template-native-turns.test.mjs

const TPL = new URL('../builtin-templates/agent/', import.meta.url).pathname;
const NOW = Date.UTC(2026, 11, 24, 12), now = NOW / 1000;
const LIGHT = { ...PHONE, prims: { ...PHONE.prims, image: 2, message: 3 } }, BARE = (() => { const { files, pager, ...prims } = PHONE.prims; void files; void pager; return { ...PHONE, prims: { ...prims, image: 2, message: 3 } }; })();

const msg = (id, runId, role, content, extra = {}) => ({ id, runId, seq: id, role, content, created: now - 6000 + id, ...extra });
const call = (id, name, args) => ({ id, type: 'function', function: { name, arguments: JSON.stringify(args) } });
const pic = (i, more = {}) => ({ path: `step-${i}.png`, version: 1, mime: 'image/png', bytes: 1424973, w: 2880, h: 1800, sha: `ab${i}`, ...more });
// a day's work: `n` screenshots looked at, one a person sent, a subagent's steps
function seed({ n = 44, previews = 'auto' } = {}) {
  const messages = [msg(1, 1, 'user', 'go on\n\n[attached: mine.png (image/png, 1.4 MB)]', { pictures: [pic(0, { path: 'mine.png', sha: 'cd' })] })];
  for (let i = 1; i <= n; i++) {
    messages.push(msg(i * 2, 1, 'assistant', `Step ${i}.`, { toolCalls: [call(`c${i}`, 'file_view', { path: `step-${i}.png` })] }));
    messages.push(msg(i * 2 + 1, 1, 'tool', `Showing step-${i}.png (image/png, 1.4 MB)`, { toolCallId: `c${i}`, name: 'file_view', images: [pic(i, i === n ? { mime: 'image/webp', path: 'last.webp', w: 0, h: 0 } : {})] }));
  }
  messages.push(msg(900, 1, 'assistant', '', { toolCalls: [call('s', 'subagent_spawn', { task: 'look', label: 'look' })] }), msg(901, 1, 'tool', 'done', { toolCallId: 's', name: 'subagent_spawn' }));
  const older = { messages: [msg(1, 2, 'user', 'look'), msg(2, 2, 'assistant', 'the first step')], steps: [], links: [], messageFiles: {}, hasOlder: false, compacted: 0 };
  return { me: { kind: 'user', user: 'admin', level: 'terminal', manager: true, halted: false, epochMs: 0 }, runs: [{ id: 1, title: 'a day', status: 'idle', parentId: 0, rootId: 1, activityMs: NOW }],
    views: { 1: { access: 'owner', run: { id: 1, title: 'a day', status: 'idle', parentId: 0, rootId: 1 }, messages, messageFiles: { 1: ['mine.png'] },
      links: [{ id: 1, parentId: 1, childId: 2, toolCallId: 's', mode: 'fg', state: 'done', label: 'look', result: 'ok', child: { id: 2, title: 'look', status: 'idle', parentId: 1 } }] },
    2: { access: 'owner', run: { id: 2, title: 'look', status: 'idle', parentId: 1, rootId: 1 }, messages: [msg(8, 2, 'assistant', 'the last step')] } },
    pages: { 1: { previews }, 2: { previews, hasOlder: true, nextBefore: 8 } },
    routes: [['GET', '/runs/2/view\\?limit=60&bytes=131072&before=8&part=transcript$', older]] };
}
async function run(steps, caps = LIGHT, s = seed()) {
  const r = await runNative({ caps: { ...caps, width: 'compact' }, entry: TPL + 'native.js', data: { now: NOW, self: 'apps/agent', setup: new URL('./agent-template-native-light-setup.mjs', import.meta.url).pathname, seed: s, hash: '#c=1' }, steps });
  assert.equal(r.fatal, null);
  assert.deepEqual(r.errors, []);
  assert.deepEqual(r.diagnostics.filter((d) => d.level !== 'info'), []);
  r.asked = r.extra.calls.map((c) => `${c.method} ${c.url.replace('/api/apps/agent', '')}`);
  return r;
}
const all = (n, t, out = []) => { if (n) { if (n.t === t) out.push(n); for (const c of n.c || []) all(c, t, out); } return out; };
const top = (tree) => { const nav = all(tree.root || tree, 'nav')[0]; return nav.c[nav.c.length - 1]; };

test('opening a conversation: one page, by its weight, and not a byte of a picture but previews', async () => {
  const r = await run([{ wait: 100 }]);
  const mine = r.asked.filter((c) => /\/runs\/1\//.test(c) && !/\/runs\/1\/(read|view)$/.test(c)); // (the stub answers a page from its whole view, which it notes too)
  assert.deepEqual(mine, ['GET /runs/1/view?limit=60&bytes=131072'], mine.join('\n'));
  assert.ok(!r.asked.some((c) => /\/raw\?|\/runs\/2\//.test(c)), 'nor a closed subagent\'s steps');
  const images = all(top(r.tree), 'image');
  assert.ok(images.length >= 20);
  for (const i of images) assert.match(i.p.src, /\/thumb\?.*&w=512&fmt=auto$/);
  const [f] = all(top(await (await run([{ event: [{ t: 'transcript' }, 'more', {}] }, { event: [{ t: 'transcript' }, 'more', {}] }])).tree), 'message').flatMap((m) => m.p.files || []);
  assert.deepEqual(f, { name: 'mine.png (1.4 MB)', mime: 'image/png', src: '/api/apps/agent/runs/1/thumb?path=mine.png&v=1&sha=cd&w=512&fmt=auto', w: 2880, h: 1800 });
});

test('a picture\'s box: its size with it, so nothing moves; not known (a WebP nobody measured): not said', async () => {
  const images = all(top((await run([])).tree), 'image');
  assert.ok(images.slice(0, -1).every((i) => i.p.w === 2880 && i.p.h === 1800 && !i.p.height), 'a wide one\'s box is of its own shape');
  const { w, h, src, height } = images.at(-1).p;
  assert.deepEqual([w, h, height], [undefined, undefined, 'l']);
  assert.match(src, /last\.webp.*fmt=auto$/, 'the backend answers a light one as it is');
});

test('Recent media: a thumbnail each at half a phone\'s width, which the app loads as they come on the screen; large: the picture itself over the copy that is there', async () => {
  const r = await run([
    { tap: { t: 'button', has: 'Recent media' } }, { snapshot: 'grid' },
    { event: [{ t: 'files' }, 'open', { id: 'cc42:0' }] }, { snapshot: 'large' },
  ]);
  const cells = all(top(r.snapshots.grid), 'files')[0].p.files;
  assert.equal(cells.length, 44, 'what is held is shown');
  assert.ok(cells.every((i) => /&w=256&fmt=auto$/.test(i.low)), 'about 10 KB each');
  const pages = all(top(r.snapshots.large), 'image'), big = pages[1];
  assert.equal(pages.length, 3, 'the picture, and the one on each side of it: no more is asked for');
  assert.match(big.p.src, /\/raw\?path=step-42\.png&v=1&sha=ab42$/);
  assert.equal(big.p.low, cells[2].low, 'the copy the gallery drew');
  assert.deepEqual([big.p.w, big.p.h, big.p.preview], [2880, 1800, true]);
});

test('Recent media in an app without `files`: forty at a time, then the next', async () => {
  const r = await run([
    { tap: { t: 'button', has: 'Recent media' } }, { snapshot: 'grid' },
    { tap: { t: 'button', p: { label: 'Load older' } } }, { snapshot: 'more' },
  ], BARE);
  assert.equal(all(top(r.snapshots.grid), 'image').length, 40);
  assert.equal(all(top(r.snapshots.more), 'image').length, 44);
});

test('an app from before a picture\'s size: nothing it doesn\'t know, previews all the same', async () => {
  const r = await run([{ tap: { t: 'button', has: 'Recent media' } }, { tap: { t: 'image', in: { t: 'grid' } } }], { ...BARE, prims: { ...BARE.prims, image: 1, message: 2 } });
  const said = JSON.stringify(r.tree);
  assert.ok(!/"low":|"w":2880/.test(said));
  assert.ok(/"height":"xl"/.test(said) && /"height":"m"/.test(said));
  assert.ok(/fmt=auto/.test(said));
});

test('a backend from before fmt=auto: its own previews, and the WebP it refuses to scale as the file', async () => {
  const images = all(top((await run([], LIGHT, seed({ previews: null }))).tree), 'image');
  assert.ok(images.slice(0, -1).every((i) => /&w=512$/.test(i.p.src)));
  assert.match(images.at(-1).p.src, /\/raw\?path=last\.webp/);
});

test('a subagent\'s card reads its newest page; its first line reads the one before', async () => {
  const card = { t: 'toolcard', p: { family: 'agent' } }, line = { t: 'toolcard', p: { title: 'Load earlier steps' } };
  const r = await run([{ event: [card, 'toggle', { open: true }] }, { snapshot: 'card' }, { event: [line, 'open', {}] }, { snapshot: 'all' }]);
  const said = (snap) => all(all(top(r.snapshots[snap]), 'toolcard').find((c) => c.p.family === 'agent'), 'message').map((m) => m.p.text);
  assert.deepEqual(said('card'), ['the last step']);
  assert.deepEqual(said('all'), ['the first step', 'the last step']);
  assert.ok(!JSON.stringify(r.snapshots.all).includes('Load earlier steps'));
  assert.deepEqual(r.asked.filter((c) => /\/runs\/2\/view\?/.test(c)), ['GET /runs/2/view?limit=60&bytes=131072', 'GET /runs/2/view?limit=60&bytes=131072&before=8&part=transcript']);
});
