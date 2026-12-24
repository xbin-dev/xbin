// hack/agent-media.test.mjs — the Agent tab's pictures by reference
// (web/agent-media.js, D416, D417): which route a picture is asked of, live,
// ended or another session's; what a refusal means for its box; that opening
// Recent media reads pages of references back until a view is full, and
// Load older one more. The browser end is the UI harness's agentMedia and
// agentSlowLink passes. Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { installHooks } from './xbn/hooks.mjs';

// lit wants a browser's globals as it loads: the least of them (nothing is rendered here)
globalThis.window ??= globalThis;
globalThis.HTMLElement ??= class {};
globalThis.customElements ??= { define() {}, get() {} };
globalThis.document ??= { createTreeWalker: () => ({}), createElement: () => ({ content: {} }), createComment: () => ({}), addEventListener() {}, documentElement: {} };
installHooks(); // /vendor/<name> as xbind serves it
const { AgentMedia } = await import('../web/agent-media.js');
const { Transcript } = await import('../web/agent-pages.js');
const { readingRows } = await import('../web/agent-top.js');

const shot = (seq) => ({ seq, ts: seq * 1000, type: 'tool.call', data: { id: `r${seq}`, kind: 'read', status: 'completed', title: `Read ${seq}.png`, rawInput: { file_path: `shots/${seq}.png` },
  content: [{ type: 'content', content: { type: 'image', mimeType: 'image/png', ref: `${seq}.0`, bytes: 1e6, w: 1600, h: 900 } }] } });
const words = (seq) => ({ seq, ts: seq * 1000, type: 'message.delta', data: { role: 'agent', messageId: `m${seq}`, text: 'hm' } });

// a tab over a log of `log`, whose pages are `size` events whatever is asked; its fetches answered by `answer(url)`
function tab(log, size = 10, more = {}) {
  const calls = [];
  const a = { session: 's1', history: '', component: 'apps/crm', requestUpdate() {}, _provName: () => 'Claude Code', ...more,
    async _get(q) {
      calls.push(q);
      const before = Number(new URLSearchParams(q).get('before') || 0), all = before ? log.filter((e) => e.seq < before) : log;
      const events = all.slice(-size);
      return { events, hasOlder: all.length > size, nextBefore: all.length > size ? events[0].seq : 0, next: events.at(-1)?.seq || 0 };
    } };
  a._tx = new Transcript((q) => a._get(q));
  a._blocks = () => a._tx.blocks();
  a._media = new AgentMedia(a);
  return { a, m: a._media, calls };
}
function net(answer) {
  const asked = [], was = globalThis.fetch;
  globalThis.fetch = async (url) => { asked.push(url.replace('/api/xbin', '')); const r = answer(url); if (r instanceof Error) throw r; return { ok: r === 200, status: r, blob: async () => 'bytes', json: async () => ({ events: [] }) }; };
  return { asked, done: () => { globalThis.fetch = was; } };
}

test('a picture is asked of its own session, of its history entry once that ended', async () => {
  const { a, m } = tab([shot(1), words(2)]);
  await a._tx.openTail();
  m.sync();
  const { img } = m.shelf.items()[0];
  assert.deepEqual([img.ref, img.from, img.data], ['1.0', 's1', undefined]);
  const n = net((u) => (u.includes('/term/sessions/s1/') ? 200 : 404));
  assert.equal(await m.loadImage(img, { w: 256 }), 'bytes');
  assert.equal(await m.loadImage(img), 'bytes');
  n.done();
  assert.deepEqual(n.asked, ['/term/sessions/s1/image?ref=1.0&w=256', '/term/sessions/s1/image?ref=1.0']);
  const e = net((u) => (u.includes('/agent/history/s1/') ? 200 : 404));
  await m.loadImage(img, { w: 64 });
  await m.loadImage(img, { w: 64 });
  e.done();
  assert.deepEqual(e.asked, ['/term/sessions/s1/image?ref=1.0&w=64', '/agent/history/s1/image?ref=1.0&w=64', '/agent/history/s1/image?ref=1.0&w=64'], 'the session is asked once: it ended');
  const past = tab([], 10, { session: '', history: 'old' });
  const h = net(() => 200);
  await past.m.loadImage({ ref: '3.0' }, { w: 64 });
  await past.m.loadImage({ ref: '4.0', from: 'child' }, { w: 64 });
  h.done();
  assert.deepEqual(h.asked, ['/agent/history/old/image?ref=3.0&w=64', '/term/sessions/child/image?ref=4.0&w=64'], 'a past session\'s own; a sub-agent\'s from its session');
});

test('what a refusal means for the picture\'s box', async () => {
  const { m } = tab([]);
  const said = async (code, want) => { const n = net(() => code); try { await m.loadImage({ ref: '1.0', from: 's1' }, want); return null; } catch (e) { return { word: e.word, plate: e.plate, again: e.again }; } finally { n.done(); } };
  const W = { gone: 'The version it read is no longer kept', bad: 'This image could not be drawn' };
  assert.deepEqual(await said(422, { w: 256 }), { word: undefined, plate: true, again: undefined }, 'no copy that small: the box alone');
  assert.equal((await said(422, {})).word, W.bad, '…but not of the picture itself');
  assert.deepEqual(await said(410, { w: 256 }), { word: W.gone, plate: undefined, again: undefined });
  assert.deepEqual(await said(404, { w: 256 }), { word: W.gone, plate: undefined, again: true }, 'neither the session nor its entry: it may be ending just now, so once more before that is said');
  assert.equal((await said(403, {})).word, 'You may not open this file');
  for (const c of [429, 502, new TypeError('Failed to fetch')]) assert.equal((await said(c, { w: 64 })).again, true);
});

test('the gallery opens with a view of pictures, read back page by page; Load older reads one more', async () => {
  // a hundred events, a picture every fourth: the first page has two or three
  const log = Array.from({ length: 100 }, (_, i) => ((i + 1) % 4 ? words(i + 1) : shot(i + 1)));
  const { a, m, calls } = tab(log);
  await a._tx.openTail();
  m.sync();
  assert.equal(m.shelf.items().length, 3);
  m.view = { update() {} }; // the pop-up is up
  await m._fill();
  assert.equal(m.shelf.items().length, 13, 'twelve or more, and no page past that');
  assert.deepEqual(calls.slice(1).map((q) => q.replace(/^before=\d+&/, '')), Array(4).fill('limit=200&bytes=262144'));
  await m._fill(14); // Load older
  assert.equal(m.shelf.items().length, 15);
  assert.equal(calls.length, 6);
  assert.equal(a._tx.blocks().length, 10, 'the transcript stays where it is');
  assert.ok(m.shelf.items().every((x) => !x.img.data && x.img.from === 's1'), 'references, not megabytes');
  m.view = null;
  const closed = calls.length;
  await m._fill();
  assert.equal(calls.length, closed, 'closed: nothing more is read');
});

test('the button is there while older events, not loaded, may have pictures', async () => {
  const { a, m } = tab(Array.from({ length: 30 }, (_, i) => words(i + 1)));
  await a._tx.openTail();
  m.sync();
  assert.ok(m.button().strings, 'more lies before the first page');
  while (a._tx.hasOlder) await a._tx.loadOlder();
  m.sync();
  assert.equal(m.button().strings, undefined, 'all of it read, none found: no button');
});

test('a conversation that isn\'t here yet, or whose first page draws nothing, shows the grey layout, never an empty transcript', async () => {
  const drawn = (x) => !!readingRows(x).strings;
  const log = [words(1), words(2), { seq: 3, ts: 3, type: 'status', data: { status: 'idle' } }];
  const { a } = tab(log, 1); // (a page bounded in bytes: the card before the status is too heavy for it)
  assert.ok(drawn(a), 'not read yet');
  await a._tx.openTail();
  assert.equal(a._blocks().length, 0);
  assert.ok(drawn(a), 'a status alone, and more before it');
  await a._tx.loadOlder();
  assert.ok(!drawn(a));
  const fresh = tab(log.slice(2)).a;
  await fresh._tx.openTail();
  assert.ok(!drawn(fresh), 'a session nothing was said in yet: nothing is coming');
  assert.ok(!drawn(tab([], 1, { session: '' }).a) && !drawn(tab([], 1, { ended: true }).a), 'no session, or one that is gone');
});
