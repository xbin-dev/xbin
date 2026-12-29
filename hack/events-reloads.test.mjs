// hack/events-reloads.test.mjs — a page whose event socket was closed for a
// while (web/events-socket.js): it comes back with the mark of the last reload
// it had, and hands on what xbind says it missed (docs/protocol/events.md,
// "Missed reloads"). Run by `make js-test` under node, over a socket made here.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { TileStates } from '../web/several-live.js';

test('the socket comes back with the last mark it had, and what it missed reloads', async (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const socks = [];
  globalThis.location = { protocol: 'https:', host: 'ws.example' };
  globalThis.WebSocket = class { constructor(url) { this.url = url; socks.push(this); } };
  const { onEvent, onReconnect } = await import('../web/events-socket.js?reloads');
  const seen = [];
  onEvent((e) => seen.push(`${e.type} ${e.component || ''}`.trim()));
  onReconnect(() => seen.push('(back)'));
  const last = () => socks[socks.length - 1], say = (e) => last().onmessage({ data: JSON.stringify(e) });
  const drop = () => { last().onclose(); t.mock.timers.tick(15000); };

  assert.equal(last().url, 'wss://ws.example/ws/events?images=ref&reloads=', 'its first time it asks for marks and has missed nothing');
  last().onopen(); say({ type: 'mark', mark: 'h.4' });
  drop();
  assert.match(last().url, /&reloads=h\.4$/, 'nothing reloaded: the mark it began with');
  last().onopen(); say({ type: 'mark', mark: 'h.4' });
  say({ type: 'reload', component: 'apps/a', mark: 'h.5' }); say({ type: 'build-ok', component: 'apps/a' });
  drop();
  assert.match(last().url, /&reloads=h\.5$/, 'the last reload it had');
  seen.length = 0;
  last().onopen(); say({ type: 'reload', component: 'apps/b', mark: 'h.9' }); // and its network goes again
  drop();
  assert.match(last().url, /&reloads=h\.9$/);
  last().onopen(); say({ type: 'reload', component: 'apps/c', mark: 'h.11' }); say({ type: 'mark', mark: 'h.11' });
  assert.deepEqual(seen, ['(back)', 'reload apps/b', '(back)', 'reload apps/c', 'mark'], 'a missed reload is handed on like any other, once');
});

test('the list of a session\'s tiles asks again after that: what xbind answers then is newer than what it had heard', () => {
  const s = new TileStates(['apps/a', 'apps/b']), key = (t) => s.of(t).key;
  s.event({ type: 'build-ok', component: 'apps/a' }); s.event({ type: 'build-error', component: 'apps/b', text: 'x' });
  s.hold('apps/a', { liveReload: 'main', failed: 'no table' });
  assert.equal(key('apps/a'), 'live', 'an event is newer than an answer that was under way');
  s.event({ type: 'reload', component: 'apps/b' }); assert.equal(s.event({ type: 'mark', mark: 'h.3' }), false);
  s.listing([{ path: 'apps/a' }, { path: 'apps/b' }]); s.hold('apps/a', { liveReload: 'main', failed: 'no table' }); s.hold('apps/b', { liveReload: 'main' });
  assert.deepEqual([key('apps/a'), key('apps/b')], ['failed', 'live'], 'a failed while the socket was closed, b was mended');
});

// The order of a tile that fails when a session's tiles go live together: its
// pages reload, then its failure is said. A reload after it would end it.
test('a tile that fails beside others that go live stays failed', () => {
  const s = new TileStates(['apps/a', 'apps/b']);
  for (const e of ['build-start apps/a', 'build-start apps/b', 'reload apps/b', 'build-error apps/b', 'build-ok apps/a', 'reload apps/a']) {
    const [type, component] = e.split(' '); s.event({ type, component, text: 'syntax error' });
  }
  assert.deepEqual([s.of('apps/a').key, s.of('apps/b').key, s.worst()], ['live', 'failed', 'failed']);
});
