// hack/agent-several-words.test.mjs — a workspace agent's start on several
// tiles as xbin says it (web/agent-several-words.js, D441): the row that
// waits, the sheet's question and its rows, and what Allow sends.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as V from '../web/agent-several-words.js';
import { needTitle, heading, sessionRows, needs } from '../web/agent-chrome-words.js';
import { batch, inPlace, sheetHeading, startView, pickOf, repick, sheetBody, allowBase } from '../web/agent-start-words.js';
import { rowAllow } from '../web/agent-row-words.js';
import { homeSetWords, homeBody, trustWords } from '../web/agent-signins.js';
import { fromWords } from '../web/chat/blocks.js';

const [A, B, C, D] = ['apps/orders', 'apps/shop', 'crm/shop', 'lib/items'];
const HS = [{ id: 'xbin', name: 'xbin Agent', models: [{ id: '' }, { id: 'm1' }], modes: [{ id: 'auto', asks: false }, { id: 'ask', asks: true }] }, { id: 'fake', name: 'Fake', models: [{ id: '' }], modes: [{ id: 'auto', asks: false }] }];
const rows = (...x) => x;
const start = (tiles, over = {}) => ({ id: 'r1', kind: 'session', state: 'pending', method: 'POST', target: '/api/xbin/term/sessions', tile: A, tiles: tiles.map((t) => t.tile), created: '2026-12-29T10:00:00Z',
  preview: { class: 'coding', tile: A, session: { tile: A, provider: 'xbin', model: '', mode: 'auto', asks: false, net: 'none', prompt: 'One order number.', name: 'One order number', tiles, choices: { harnesses: HS }, ...over } } });
const FOUR = rows({ tile: A, name: 'orders', level: 'terminal', reason: 'it makes the number', first: true, working: 1 }, { tile: B, name: 'shop', others: ['bob'], reason: 'it shows it' },
  { tile: C, name: 'shop', others: ['bob', 'carol', 'dan'], trusted: true, working: 2 }, { tile: D, name: 'items', new: true });

test('the row that waits: how many tiles, its title, and Review only', () => {
  const r = start(FOUR);
  assert.equal(needTitle(r), 'Start an agent on 4 tiles');
  assert.equal(rowAllow(r), null, 'a row never allows it: each tile has a tick on the sheet');
  assert.equal(inPlace(r), null);
  const row = batch({ requests: [r] })[0];
  assert.deepEqual([row.title, row.parts[0], row.action], ['Start an agent on 4 tiles', 'One order number', 'Review…']);
  const one = start([FOUR[0]]); one.tiles = undefined; one.preview.session.tiles = undefined;
  assert.equal(V.isSet(one), false);
  assert.equal(needTitle(one), 'Start a tile agent in Orders', 'one tile is said as ever');
  assert.ok(rowAllow(one), 'and allowed on its row as ever');
});

test('the sheet: a row a tile, all ticked, the first one fixed', () => {
  const r = start(FOUR), v = V.setRows(r);
  assert.deepEqual(v.map((x) => [x.name, x.on, x.locked]), [['orders', true, true], ['apps/shop', true, false], ['crm/shop', true, false], ['items', true, false]], 'two that end alike are told apart');
  assert.deepEqual(v.map((x) => x.facts.map((f) => f.text)), [['starts here', 'an agent works there now'], ['bob can change it'], ['bob and 2 more can change it', '2 agents work there now'], ['made by this plan']]);
  assert.equal(v[2].facts[0].tip, 'bob, carol, dan. You trust it.');
  assert.equal(v[0].reason, 'it makes the number');
  assert.deepEqual(V.ticked(r, { [B]: true, [A]: true }), [A, C, D], 'the first stays, whatever is said of it');
  assert.deepEqual([heading(r).strong, sheetHeading(r, startView(r, pickOf(r)), 3)], ['4 tiles', { before: 'Start an agent on ', strong: '3 tiles', after: '?' }]);
  assert.equal(V.setHeading({ ...r, state: 'failed', failure: { retry: true } }, 4).before, 'Try again to start an agent on ');
  assert.equal(startView(r, pickOf(r)).remember.shown, false, 'nothing is remembered from a start on several');
  assert.equal(startView(r, pickOf(r)).fact, 'Edits files and runs commands in all of these tiles');
  assert.equal(sessionRows(r).others, 'It can call the tile APIs these tiles are granted');
});

test('what Allow sends: the word always, the ticks where some are gone, the trust it showed', () => {
  const r = start(FOUR), pick = pickOf(r), base = sheetBody(r, pick, 'One order number.', allowBase(r, pick));
  const all = V.setBody(r, base);
  assert.ok(all.knows.includes('tiles') && all.knows.includes('continue') && all.knows.includes('seen-text'));
  assert.equal('tiles' in all, false, 'all of them: none named');
  assert.equal('trust' in all.seen, false);
  const some = V.setBody(r, base, { off: { [C]: true } });
  assert.deepEqual(some.tiles, [A, B, D]);
  // the home question is about the two others can change; drawn again without one, about the other
  const q = (t, basis) => ({ tile: t, at: t, owner: 'ada', ownerKind: 'you', editors: ['bob'], basis });
  const home = (...tiles) => start(FOUR, { home: { mode: 'fresh', trust: { ...tiles[0], tiles } } });
  const both = home(q(B, 'b1'), q(C, 'c1')), left = home(q(B, 'b1'));
  assert.deepEqual(V.setBody(both, homeBody(both, { home: 'trust' }, base)).seen.trust, ['b1', 'c1']);
  assert.deepEqual(V.setBody(left, homeBody(left, { home: 'trust' }, base), { from: both, off: { [C]: true } }), { ...homeBody(left, { home: 'trust' }, base), knows: all.knows, tiles: [A, B, D], seen: { ...base.seen, trust: ['b1'] } });
  assert.equal('trust' in V.setBody(both, homeBody(both, {}, base)).seen, false, 'a fresh home trusts nothing');
  assert.equal(homeSetWords(V.trustOf(both)).trust.label, 'Trust these 2 tiles');
  assert.equal(homeSetWords(V.trustOf(left)).trust.label, 'Trust apps/shop');
  assert.deepEqual(V.setBody(start([FOUR[0]]), { grant: 'once' }), { grant: 'once' }, 'a start on one tile is sent as ever');
});

test('it goes on in a session that has some of them: what is added comes first', () => {
  const cont = { session: 's1', provider: 'xbin', tiles: [A, B], adds: [D], started: '2026-12-29T09:00:00Z', asks: false, mode: 'auto' };
  const r = start(rows({ ...FOUR[0], has: true }, { ...FOUR[1], has: true }, { tile: D, name: 'items', reason: 'the invoice prints it' }), { continue: cont });
  assert.equal(needTitle(r), 'Give an agent 1 more tile');
  assert.deepEqual(sheetHeading(r, { continuing: true }), { before: 'Give this agent ', strong: '1 more tile', after: '?' });
  assert.deepEqual(V.setRows(r).map((x) => [x.tile, x.locked, x.facts[0] && x.facts[0].text]), [[D, false, 'new to it'], [A, true, 'an agent works there now'], [B, true, 'bob can change it']]);
  assert.deepEqual(V.setRows(r).map((x) => x.reason), ['the invoice prints it', '', ''], 'why it has the others was said when it got them');
  assert.deepEqual(V.ticked(r), [A, B, D], 'sent in the request’s order');
  assert.deepEqual(sheetHeading(r, { continuing: true }, 2), { before: 'Continue the agent on ', strong: '2 tiles', after: '?' });
  const at = (home, adds = cont.adds) => ({ ...r, preview: { ...r.preview, session: { ...r.preview.session, continue: { ...cont, home, adds } } } });
  assert.deepEqual([V.asksHome(at('own')), V.asksHome(at('fresh')), V.asksHome(at('own', [])), V.asksHome(at('fresh'), false)], [true, false, false, true], 'which home: only where a tile is added to a session on the person’s own');
  // a new session instead: the person may take any out but the first
  assert.deepEqual(V.setRows(r, {}, false).filter((x) => x.locked).map((x) => x.tile), [A]);
  assert.deepEqual(sheetHeading(r, { continuing: false }), { before: 'Start an agent on ', strong: '3 tiles', after: '?' });
  assert.equal(needTitle(start(rows({ ...FOUR[0], has: true }, { ...FOUR[1], has: true }), { continue: { ...cont, adds: [] } })), 'Continue an agent on 2 tiles');
});

test('drawn again: a pick stays where it can be had', () => {
  const r = start(FOUR), mine = { ...pickOf(r), harness: 'fake', model: '', mode: 'auto', changed: ['harness'] };
  assert.equal(repick(mine, r), mine);
  const without = start(FOUR, { choices: { harnesses: [HS[0]] } });
  assert.equal(repick(mine, without).harness, 'xbin', 'a coding agent these tiles don’t allow is not kept');
  assert.equal(repick(pickOf(r), start(FOUR, { provider: 'fake' })).harness, 'fake', 'nothing picked: what xbind preselects now');
});

test('what was left out, in xbind’s line; a message and a session on several; who sent it', () => {
  assert.equal(V.leftOut(start(FOUR)), null);
  assert.deepEqual(V.leftOut(start(FOUR, { leftOut: { tiles: [C], line: 'ada left crm/shop out.' } })), { tiles: [C], line: 'ada left crm/shop out.' });
  const m = { kind: 'message', state: 'pending', tile: A, tiles: [A, B], preview: { tile: A, message: { session: 's1', provider: 'claude', providerName: 'Claude Code', text: 'Go on.' } } };
  assert.equal(needTitle(m), 'Send a message to Claude Code on 2 tiles');
  assert.deepEqual(heading(m), { before: 'Send this message to the Claude Code session on ', strong: '2 tiles', after: '?' });
  assert.equal(inPlace(m).kind, 'message', 'a message is still sent from its row');
  const s = { id: 's1', cwd: A, tiles: [A, B], name: 'One order number', providerName: 'Claude Code', pending: 1, status: 'waiting_permission', origin: 'agent' };
  const row = batch({ sessions: [s] })[0];
  assert.deepEqual([row.title, row.chips], ['One order number: Claude Code asks permission', ['2 tiles', 'started by your agent']]);
  assert.match(needs({ sessions: [{ ...s, name: '' }] })[0].title, /^Orders and 1 more: Claude Code asks permission$/);
  assert.equal(fromWords({ from: 'xbin' }), 'sent by xbin');
  assert.equal(fromWords({ from: 'agent' }), 'sent by your workspace agent');
});

test('the sign-in’s own trust line names each tile', () => {
  const t = (tile, id) => ({ tile, at: tile, owner: 'ada', ownerKind: 'you', editors: [id] });
  const w = trustWords({ ...t(B, 'bob'), tiles: [t(B, 'bob'), t(C, 'carol')] }, 'Claude Code');
  assert.equal(w.whose, 'Others can change 2 of these tiles: apps/shop (bob), crm/shop (carol)');
  assert.equal(w.line, "I trust these tiles' source");
});

test('what the rows say again isn\'t text that waits to be read', async () => {
  const { briefShown, CLIP } = await import('../web/agent-chrome-words.js');
  const why = 'x'.repeat(100), tiles = Array.from({ length: 20 }, (_, i) => ({ tile: `apps/t${i}`, name: `t${i}`, reason: why }));
  const lines = tiles.map((t) => `- ${t.tile}: ${why}`).join('\n'), r = start(tiles);
  const brief = `${'g'.repeat(CLIP - 100)}\nWhy each tile:\n${lines}\n`, said = V.saidInRows(r, brief);
  assert.equal(said, [...lines].length + 1);
  assert.equal(briefShown({ brief }, false, CLIP + said).clipped, false, 'the rest fits');
  assert.equal(briefShown({ brief }, false, CLIP + said).text, brief, 'and all of it is drawn');
  assert.equal(briefShown({ brief: brief + 'g'.repeat(200) }, false, CLIP + said).clipped, true, 'a longer one waits as ever');
  assert.equal(V.saidInRows(r, brief.replaceAll(why, `${why}!`)), 0, 'another reason than the row\'s is text');
  assert.equal(V.saidInRows(start([FOUR[0]]), brief), 0);
});
