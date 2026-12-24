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
