// hack/agent-template-media.test.mjs — the pictures the agent template's own
// tools showed the model (D398): builtin-templates/agent/model/shown.js (the
// row's `images`, and the text of a row from before them), and the fold that
// puts them on the kit's record. Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { registerHooks } from 'node:module';

registerHooks({ resolve: (s, c, n) => (s.startsWith('/vendor/') ? { url: new URL(`../web/${s.slice(8)}`, import.meta.url).href, shortCircuit: true } : n(s, c)) });
const S = await import('../builtin-templates/agent/model/shown.js');
const { fold, blockOf } = await import('../builtin-templates/agent/model/fold.js');
const { mediaOf } = await import('../web/chat/media-model.js');

test('a row says what it showed: the version, so what the agent saw', () => {
  const [i] = S.shownBy({ runId: 7, content: 'Showing a.png (image/png, 1 KB)', images: [{ path: 'a b.png', version: 3, mime: 'image/png', bytes: 1000, w: 160, h: 90, sha: 'ab12' }] }, 'file_view');
  assert.deepEqual(i, { mime: 'image/png', bytes: 1000, w: 160, h: 90, path: 'a b.png', version: 3, sha: 'ab12', standing: 'seen', run: 7 });
  assert.equal(S.imagePath(i), '/runs/7/raw?path=a%20b.png&v=3&sha=ab12');
  assert.equal(S.imagePath(i, 71.2), '/runs/7/thumb?path=a%20b.png&v=3&sha=ab12&w=128&fmt=auto', 'a copy of the first width the backend makes that will do');
  assert.deepEqual([20, 64, 91, 92, 280, 366, 900, 9000].map(S.previewWidth), [64, 64, 64, 128, 256, 512, 512, 512], 'a preview is never wider than 512, nor the next step for a few pixels');
  S.previewsAre(undefined);
  assert.equal(S.imagePath(i, 71.2), '/runs/7/thumb?path=a%20b.png&v=3&sha=ab12&w=128', 'a backend from before fmt=auto refuses the word');
  S.previewsAre('auto');
});

test('one the request left out is not seen, and no item of the gallery', () => {
  const [i] = S.shownBy({ runId: 7, images: [{ path: 'a.png', version: 1, unseen: true }] }, 'file_view');
  assert.equal(i.standing, 'unseen');
  assert.deepEqual(mediaOf([{ k: '1', kind: 'tool', rec: { kind: 'read', status: 'completed', images: [i] } }]), []);
});

test('a row from before that names its files in its text: the file as it is now', () => {
  const say = (name, content) => (S.shownBy({ runId: 1, content }, name) || []).map((x) => [x.path, x.standing, x.version]);
  assert.deepEqual(say('file_view', 'Showing charts/a.png (image/png, 3 KB) — the image is attached after these tool results.'), [['charts/a.png', 'now', 0]]);
  // the backend's own words for a browser_check's line
  const lead = /browserShotsLead = "([^"]+)"/.exec(readFileSync(new URL('../builtin-templates/agent/_backend/browser_check.go', import.meta.url), 'utf8'))[1];
  assert.deepEqual(say('browser_check', `browser_check x — ok\n${lead}shots/a.png, shots/b.png\n{}`), [['shots/a.png', 'now', 0], ['shots/b.png', 'now', 0]]);
  assert.deepEqual(say('file_view', 'error: no such file'), []);
  assert.deepEqual(say('file_view', 'Showing ../../etc/a.png (x)'), []);
  assert.deepEqual(say('mcp:x:y', 'images (shown to you after these tool results): mcp/a.png'), [], 'an MCP server\'s text may name any file');
  assert.deepEqual(say('file_read', 'Showing a.png (x)'), []);
});

test('the fold puts them on the call\'s record; the gallery finds them, a subagent\'s too', () => {
  const v = (run, id, extra = {}) => ({ run: { id: run }, messages: [
    { id: 1, seq: 1, runId: run, role: 'user', content: 'task', created: 1 }, { id: 2, seq: 2, runId: run, role: 'assistant', content: '', created: 2, toolCalls: [{ id, function: { name: 'file_view', arguments: '{"path":"a.png"}' } }, ...(extra.calls || [])] },
    { id: 3, seq: 3, runId: run, role: 'tool', toolCallId: id, name: 'file_view', content: 'Showing a.png (image/png, 1 KB)', created: 2, images: [{ path: 'a.png', version: 2, mime: 'image/png', bytes: 9, w: 4, h: 3 }] }], links: extra.links || [], steps: [] });
  const child = v(2, 'c9');
  const top = v(1, 'c1', { calls: [{ id: 's1', function: { name: 'subagent_spawn', arguments: '{"label":"look"}' } }], links: [{ id: 1, childId: 2, toolCallId: 's1', label: 'look', state: 'done' }] });
  const items = mediaOf(fold(top, (id) => (id === 2 ? child : null)).map((b) => blockOf(b)), { who: 'The agent' });
  assert.deepEqual(items.map((x) => [x.k, x.row, x.name, x.standing, x.who, x.sub, x.img.run]), [['cc1', 'cc1', 'a.png', 'seen', 'The agent', false, 1], ['cc9', 'cs1', 'a.png', 'seen', 'Sub-agent: look', true, 2]]);
});

test('what the page reads for a picture: a copy as wide as the kit asks, the file only for the large view; a kit from before copies asks for any width', async () => {
  const asked = [];
  let answer = () => new Response('x');
  globalThis.xbin = { self: 'apps/agent', fetch: async (u, o) => { asked.push([u.replace('/api/apps/agent/runs/7', ''), o.signal]); return answer(u); } };
  const words = { MEDIA_WORDS: { show: 'Show it large', bad: 'bad', gone: 'gone', goneVersion: 'goneVersion' } };
  const img = (path, more = {}) => ({ run: 7, path, version: 2, sha: 'ab', mime: 'image/png', bytes: 2e6, w: 2880, h: 1800, ...more });
  const paths = () => asked.splice(0).map(([u]) => u);
  for (const kit of [14, 15]) {
    // (a page of its own for each kit: the module keeps the one it met)
    const P = await import(`../builtin-templates/agent/page-media.js?kit=${kit}`);
    assert.ok(await P.loadMedia(async () => ({ KIT: kit }), async () => [{}, words]));
    await Promise.all([P.loadImage(img('a.png'), { w: 512 }), P.loadImage(img('a.png'), { w: 512 })]);
    assert.deepEqual(paths(), ['/thumb?path=a.png&v=2&sha=ab&w=512&fmt=auto'], 'asked once, however many ask');
    await P.loadImage(img('a.png'), { w: kit === 14 ? 1248 : 1024 });
    assert.deepEqual(paths(), kit === 14 ? [] : ['/thumb?path=a.png&v=2&sha=ab&w=1024&fmt=auto'], 'the wider one is the new kit\'s large view asking; an old kit\'s box of three pixels a point has the preview');
    const { signal } = new AbortController();
    await P.loadImage(img('a.png'), { signal });
    assert.deepEqual(asked.splice(0), [['/raw?path=a.png&v=2&sha=ab', signal]]);
    // no copy to be had: a plate, and never the megabytes
    answer = () => new Response('{}', { status: 422 });
    await assert.rejects(P.loadImage(img('b.webp'), { w: 256 }), (e) => e.plate === true && e.word === 'Show it large');
    assert.equal(paths().length, 1);
    answer = () => new Response('{}', { status: 410 });
    await assert.rejects(P.loadImage(img('c.png'), { w: 256 }), (e) => e.word === 'goneVersion' && !e.plate && !e.again);
    answer = () => new Response('{}', { status: 503 });
    await assert.rejects(P.loadImage(img('c.png'), { w: 256 }), (e) => e.again === true);
    answer = () => { throw new TypeError('no network'); };
    await assert.rejects(P.loadImage(img('c.png'), { w: 256 }), (e) => e.again === true);
    assert.equal(paths().length, 3, 'one that failed is asked for again');
    answer = () => new Response('x');
    await P.loadImage(img('c.png'), { w: 256 });
    assert.equal(paths().length, 1);
  }
  // a backend from before fmt=auto refuses to scale a WebP: the file, while it is light
  const P = await import('../builtin-templates/agent/page-media.js?kit=15');
  S.previewsAre(undefined);
  answer = (u) => (/thumb/.test(u) ? new Response('{}', { status: 415 }) : new Response('x'));
  await P.loadImage(img('light.webp', { bytes: 9000 }), { w: 256 });
  assert.deepEqual(paths(), ['/thumb?path=light.webp&v=2&sha=ab&w=256', '/raw?path=light.webp&v=2&sha=ab']);
  await assert.rejects(P.loadImage(img('heavy.webp'), { w: 256 }), (e) => e.plate === true);
  assert.equal(paths().length, 1);
  S.previewsAre('auto');
});
