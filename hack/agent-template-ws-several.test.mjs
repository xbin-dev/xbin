// hack/agent-template-ws-several.test.mjs — a tile agent on several tiles on
// the workspace agent's own page (builtin-templates/agent/ws, D441): its
// brief, its request and its card are named by the goal and how many tiles,
// and one on a single tile as ever.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { agentCard, requestCard, briefCard } from '../builtin-templates/agent/ws/words.js';
import { planRows } from '../builtin-templates/agent/ws/plan-rows.js';

const names = { 'apps/orders': 'Orders', 'apps/shop': 'Shop' }, nameOf = (p) => names[p] || '';
const TILES = ['apps/orders', 'apps/shop', 'lib/items'];

test('its card: the goal, and how many tiles; one on a tile by the tile', () => {
  const a = { id: 1, session: 's1', tile: TILES[0], tiles: TILES, harness: 'claude', status: 'idle', briefLine: 'One order number everywhere' };
  const c = agentCard(a, 0, nameOf);
  assert.deepEqual([c.title, c.on, c.onTip, c.tile], ['One order number everywhere', '3 tiles', TILES.join('\n'), 'Orders']);
  assert.equal(agentCard({ ...a, briefLine: '' }, 0, nameOf).title, 'Orders and 2 more');
  const one = agentCard({ ...a, tiles: undefined }, 0, nameOf);
  assert.deepEqual([one.title, one.on], ['Orders', '']);
});

test('its brief: how many tiles, and why each', () => {
  const b = { id: 1, tile: TILES[0], tiles: [{ tile: TILES[0], why: 'it makes the number' }, { tile: TILES[1], why: 'it shows it' }], goal: 'x', state: 'draft' };
  const c = briefCard(b, nameOf);
  assert.equal(c.title, 'Brief for 2 tiles');
  assert.deepEqual(c.tiles, [{ tile: TILES[0], name: 'Orders', why: 'it makes the number' }, { tile: TILES[1], name: 'Shop', why: 'it shows it' }]);
  const one = briefCard({ ...b, tiles: undefined }, nameOf);
  assert.deepEqual([one.title, one.tiles], ['Brief for Orders’ agent', []]);
});

test('its request, and a plan’s line', () => {
  const r = { id: 1, kind: 'session', state: 'pending', tile: TILES[0], tiles: TILES };
  assert.deepEqual([requestCard(r, 0, nameOf).what, requestCard(r, 0, nameOf).tile], ['start a tile agent on 3 tiles', '3 tiles']);
  assert.equal(requestCard({ ...r, kind: 'message' }, 0, nameOf).what, 'send a message to the tile agent on 3 tiles');
  assert.equal(requestCard({ ...r, tiles: undefined }, 0, nameOf).what, 'start a tile agent in Orders');
  const line = { n: 1, kind: 'agent.start', result: 'applied', args: { tile: TILES[0], tiles: TILES }, start: { provider: 'claude', providerName: 'Claude Code', mode: 'auto', asks: false, tiles: TILES.map((tile) => ({ tile })) }, line: 'x' };
  const row = planRows({ lines: [line] })[0];
  assert.deepEqual([row.tile, row.els[0].text, row.els[1].text], [TILES[0], 'and 2 more tiles', 'Claude Code']);
  assert.equal(planRows({ lines: [{ ...line, args: { tile: TILES[0] }, start: { ...line.start, tiles: undefined } }] })[0].els[0].text, 'Claude Code');
});
