// hack/agent-template-native-media.test.mjs — the images an agent looked at
// in the agent template's native view (D398): model/media.js held to the
// chat kit's rules and words, and native/media.js — a card's picture, one
// large, Recent media — rendered in node against the fake backend as
// hack/agent-template-native.test.mjs does. Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { runNative } from './xbn/node.mjs';
import { BEFORE as PHONE } from './agent-template-native-caps.mjs'; // an app from before a turn folds (D425): what it draws stays; today's is agent-template-native-turns.test.mjs

registerHooks({ resolve: (s, c, n) => (s.startsWith('/vendor/') ? { url: new URL(`../web/${s.slice(8)}`, import.meta.url).href, shortCircuit: true } : n(s, c)) });
const M = await import('../builtin-templates/agent/model/media.js');
const { fold, blockOf } = await import('../builtin-templates/agent/model/fold.js');
const K = await import('../web/chat/media-model.js');

const TPL = new URL('../builtin-templates/agent/', import.meta.url).pathname;
const NOW = Date.UTC(2026, 11, 22, 12), now = NOW / 1000;
const call = (id, name, args) => ({ id, type: 'function', function: { name, arguments: JSON.stringify(args) } });
const msg = (id, runId, role, content, extra = {}) => ({ id, runId, seq: id, role, content, created: now - 600 + id, ...extra });
const shot = (path, version, more = {}) => ({ path, version, mime: 'image/png', bytes: 217088, w: 1600, h: 900, ...more });

const views = {
  1: {
    access: 'owner', hasOlder: true, nextBefore: 1,
    run: { id: 1, title: 'check the board', status: 'idle', parentId: 0, rootId: 1 },
    messages: [
      msg(1, 1, 'user', 'look at it'),
      msg(2, 1, 'assistant', 'Looking.', { toolCalls: [call('a', 'file_view', { path: 'shots/before.png' }), call('b', 'browser_check', { url: 'http://x' }), call('c', 'file_view', { path: 'old.png' }), call('s', 'subagent_spawn', { task: 'check the floats', label: 'floats' })] }),
      msg(3, 1, 'tool', 'Showing shots/before.png (image/png, 212 KB) — the image is attached.', { toolCallId: 'a', name: 'file_view', images: [shot('shots/before.png', 3)] }),
      msg(4, 1, 'tool', 'browser_check x — ok', { toolCallId: 'b', name: 'browser_check', images: [shot('w/one.png', 1, { sha: 'ab12' }), shot('w/two.webp', 2, { mime: 'image/webp', w: 0, h: 0 })] }),
      msg(5, 1, 'tool', 'Showing old.png (image/png, 3 KB) — the image is attached.', { toolCallId: 'c', name: 'file_view' }),
      msg(6, 1, 'tool', 'done', { toolCallId: 's', name: 'subagent_spawn' }),
      msg(7, 1, 'assistant', 'Fine.'),
    ],
    links: [{ id: 1, parentId: 1, childId: 2, toolCallId: 's', mode: 'fg', state: 'done', label: 'floats', result: 'ok', child: { id: 2, title: 'floats', status: 'done', parentId: 1, llmCalls: 1 } }],
  },
  2: {
    access: 'owner', run: { id: 2, title: 'floats', status: 'done', parentId: 1, rootId: 1 }, chain: [{ id: 1, title: 'check the board' }],
    messages: [msg(1, 2, 'user', 'check the floats'), msg(2, 2, 'assistant', '', { toolCalls: [call('k', 'file_view', { path: 'float.png' })] }),
      msg(3, 2, 'tool', 'Showing float.png (image/png, 9 KB)', { toolCallId: 'k', name: 'file_view', images: [shot('float.png', 1)] })],
  },
};
const seed = () => ({ me: { kind: 'user', user: 'admin', level: 'terminal', manager: true, halted: false, epochMs: 0 },
  runs: [{ id: 1, title: 'check the board', status: 'idle', parentId: 0, rootId: 1, activityMs: NOW - 1000 }], views: structuredClone(views),
  routes: [['GET', '/runs/1/thumb\\?path=old', { error: 'gone' }, 410]] });

async function run(steps, caps = PHONE) {
  const r = await runNative({ caps, entry: TPL + 'native.js', data: { now: NOW, self: 'apps/agent', setup: TPL + 'test/native-stub.mjs', seed: seed(), hash: '#c=1' }, steps });
  assert.equal(r.fatal, null);
  assert.deepEqual(r.errors, []);
  assert.deepEqual(r.diagnostics.filter((d) => d.level !== 'info'), []);
  return r;
}
const all = (n, t, out = []) => { if (n) { if (n.t === t) out.push(n); for (const c of n.c || []) all(c, t, out); } return out; };
const top = (tree) => { const nav = all(tree.root || tree, 'nav')[0]; return nav.c[nav.c.length - 1]; };
const srcs = (tree) => all(top(tree), 'image').map((i) => i.p.src.replace(/^.*?\/runs/, '/runs'));

test('the native model has the chat kit\'s words, facts and items', () => {
  for (const [k, w] of Object.entries(M.WORDS)) if (typeof w === 'string') assert.equal(w, K.MEDIA_WORDS[k], k);
  assert.equal(M.WORDS.of(2, 7), K.MEDIA_WORDS.of(2, 7));
  for (const n of ['x', '']) assert.equal(M.WORDS.subWho(n), K.MEDIA_WORDS.subWho(n));
  for (const i of [shot('a.png', 1), shot('a', 1, { mime: 'image/webp', w: 0, h: 0, bytes: 3e6 }), shot('a', 1, { mime: 'image/gif', bytes: 10 })]) assert.deepEqual(M.factsOf(i), K.factsOf(i));
  for (const s of ['seen', 'now', 'unseen', 'path']) assert.equal(M.standingWords(s), K.MEDIA_WORDS[s]);
  // a conversation, a subagent's run in it, and a coding agent's row that keeps a path alone
  const acp = { ...views[1], messages: [...views[1].messages, msg(8, 1, 'assistant', '', { toolCalls: [call('h', 'acp:read', { summary: 'Read design/logo.png' })] }),
    msg(9, 1, 'tool', 'done', { toolCallId: 'h', name: 'acp:read', acp: { kind: 'read', status: 'completed', title: 'Read design/logo.png', locations: [{ path: 'design/logo.png' }] } })] };
  const blocks = fold(acp, (id) => views[id]);
  const mine = M.mediaItems(blocks, 'The agent'), shelf = new K.Shelf();
  shelf.put(K.mediaOf(blocks.map((b) => blockOf(b)), { who: 'The agent' }));
  const sum = (x) => [x.name, x.who, x.sub, x.img ? x.img.standing || 'seen' : 'path'];
  assert.deepEqual(mine.map(sum).sort(), shelf.items().map((x) => [x.name, x.who, x.sub, x.standing]).sort());
  assert.deepEqual(mine.map((x) => x.name), ['design/logo.png', 'float.png', 'old.png', 'w/two.webp', 'w/one.png', 'shots/before.png'], 'newest first');
});

test('a card says its picture\'s size, and opens to the version the call showed', async () => {
  const r = await run([]);
  const cards = all(top(r.tree), 'toolcard'), chips = cards.map((c) => (c.p.chips || []).map((x) => x.text));
  assert.deepEqual(chips.slice(0, 3), [['1600 × 900'], ['no errors', '2 images'], []]);
  const [a, , c] = cards;
  const said = (card) => all(card, 'text').map((t) => t.p.text);
  assert.match(all(a, 'image')[0].p.src, /\/runs\/1\/thumb\?path=shots%2Fbefore\.png&v=3&w=512&fmt=auto$/);
  assert.ok(said(a).includes('PNG, 1600 × 900, 212 KB, As the agent saw it'), said(a).join('|'));
  // a row from before versions: the file as it is now, and said so
  assert.doesNotMatch(all(c, 'image')[0].p.src, /v=/);
  assert.ok(said(c).includes('The file as it is now'));
});

test('Recent media: the conversation\'s and its subagents\', by whose; one large, the newer and the older a swipe away; a version gone says so; the call that looked', async () => {
  const chips = { t: 'picker', p: { style: 'chips' } }, turn = (key) => ({ event: [{ t: 'pager' }, 'change', { key }] });
  const r = await run([
    { tap: { t: 'button', p: { label: 'Recent media 4' } } }, { snapshot: 'all' },
    { event: [chips, 'change', { value: 'sub' }] }, { snapshot: 'sub' },
    { event: [chips, 'change', { value: 'all' }] },
    { event: [{ t: 'files' }, 'open', { id: 'ck:0' }] }, { wait: 20 }, { snapshot: 'newest' },
    turn('cc:0'), { wait: 20 }, { snapshot: 'gone' },
    turn('cb:1'), { wait: 20 }, { snapshot: 'webp' },
    { tap: { t: 'button', p: { label: 'The call' } } }, { snapshot: 'call' },
  ]);
  const { all: g, sub, newest, gone, webp, call: c } = r.snapshots, cells = (t) => all(top(t), 'files')[0].p.files;
  assert.equal(top(g).p.title, 'Recent media');
  assert.deepEqual(all(top(g), 'picker')[0].p.options.map((o) => [o.label, o.badge]), [['All', '5'], ['This agent', '4'], ['Sub-agents', '1']], 'the subagent\'s were read as it opened');
  assert.deepEqual(cells(g).map((f) => f.low.replace(/^.*?\/runs/, '/runs')), ['/runs/2/thumb?path=float.png&v=1&w=512&fmt=auto', '/runs/1/thumb?path=old.png&w=512&fmt=auto', '/runs/1/thumb?path=w%2Ftwo.webp&v=2&w=512&fmt=auto', '/runs/1/thumb?path=w%2Fone.png&v=1&sha=ab12&w=512&fmt=auto', '/runs/1/thumb?path=shots%2Fbefore.png&v=3&w=512&fmt=auto'], 'small copies, newest first');
  assert.deepEqual([cells(g)[0].src.replace(/^.*?\/runs/, '/runs'), cells(g)[0].w, cells(g)[0].h], ['/runs/2/raw?path=float.png&v=1', 1600, 900]);
  assert.ok(all(top(g), 'button').some((b) => b.p.label === 'Load older'));
  assert.deepEqual(cells(sub).map((f) => f.id), ['ck:0']);
  assert.deepEqual([top(newest).p.title, top(newest).p.subtitle], ['float.png', '1 of 5']);
  assert.deepEqual(srcs(newest), ['/runs/2/raw?path=float.png&v=1', '/runs/1/raw?path=old.png'], 'the file itself, at its version, and the next one: none past it');
  assert.equal(all(top(newest), 'image')[0].p.preview, true);
  assert.equal(all(top(newest), 'notice').length, 0);
  assert.equal(all(top(gone), 'notice')[0].p.text, 'The version it read is no longer kept');
  assert.deepEqual(srcs(gone), ['/runs/2/raw?path=float.png&v=1', '/runs/1/raw?path=w%2Ftwo.webp&v=2']);
  assert.ok(srcs(webp).includes('/runs/1/raw?path=w%2Ftwo.webp&v=2'));
  assert.equal(top(c).p.subtitle, 'browser_check');
});

test('Recent media in an app without `files` and `pager`: a grid of images, Newer and Older', async () => {
  const { files, pager, ...prims } = PHONE.prims;
  void files; void pager;
  const r = await run([
    { tap: { t: 'button', p: { label: 'Recent media 4' } } }, { snapshot: 'all' },
    { tap: { t: 'image', in: { t: 'grid' } } }, { snapshot: 'newest' },
    { tap: { t: 'button', p: { label: 'Older' } } }, { snapshot: 'gone' },
    { tap: { t: 'button', p: { label: 'Older' } } }, { snapshot: 'webp' },
  ], { ...PHONE, prims });
  const { all: g, newest, gone, webp } = r.snapshots;
  assert.deepEqual(all(top(g), 'picker')[0].p.options.map((o) => o.label), ['All 5', 'This agent 4', 'Sub-agents 1']);
  assert.equal(srcs(g).length, 5);
  assert.deepEqual(srcs(newest), ['/runs/2/raw?path=float.png&v=1'], 'the file itself, at its version');
  assert.equal(all(top(newest), 'button').find((b) => b.p.label === 'Newer').p.disabled, true);
  assert.deepEqual(srcs(gone), []);
  assert.equal(all(top(gone), 'notice')[0].p.text, 'The version it read is no longer kept');
  assert.deepEqual(srcs(webp), ['/runs/1/raw?path=w%2Ftwo.webp&v=2']);
});

test('no image, no Recent media', async () => {
  const s = seed();
  s.views[1].messages = s.views[1].messages.filter((m) => !m.images && !/^Showing/.test(m.content) && m.id !== 2);
  const r = await runNative({ caps: PHONE, entry: TPL + 'native.js', data: { now: NOW, self: 'apps/agent', setup: TPL + 'test/native-stub.mjs', seed: s, hash: '#c=1' }, steps: [] });
  assert.ok(!JSON.stringify(r.tree).includes('Recent media'));
});

test('a picture the request left out is said so in its card and is not in Recent media', () => {
  const v = structuredClone(views[1]);
  v.messages[2].images = [shot('shots/before.png', 3), shot('shots/late.png', 1, { unseen: true })];
  const blocks = fold(v, (id) => views[id]);
  assert.ok(!M.mediaItems(blocks, 'The agent').some((x) => x.name === 'shots/late.png'));
  const b = blocks.find((x) => x.k === 'tool' && (x.images || []).length === 2 && x.images[1].path === 'shots/late.png');
  assert.equal(M.standingWords(M.imagesOf(b)[1].standing), K.MEDIA_WORDS.unseen);
});
