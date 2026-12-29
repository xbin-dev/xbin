// native/tools/several-start-words.mjs — what the web says and sends of a
// workspace agent's start on several tiles (web/agent-several-words.js,
// agent-start-words.js, agent-chrome-words.js) over a corpus of xbind's
// answers, for the app's port (XbinCore: DelegationSeveralWords;
// SeveralStartWordsTests). Run after any of them changes:
//
//   node native/tools/several-start-words.mjs > native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/several-start-words.json
//
// hack/several.test.mjs fails while the checked-in file differs.
process.env.TZ = 'UTC';
import { pathToFileURL } from 'node:url';
const at = (p) => new URL(`../../web/${p}`, import.meta.url).href;
const V = await import(at('agent-several-words.js'));
const { briefShown, lengthNote } = await import(at('agent-brief-words.js'));
const S = await import(at('agent-start-words.js'));
const W = await import(at('agent-chrome-words.js'));
const { homeBody, homePeopleWords, homeSetWords } = await import(at('agent-signins.js'));

const T = (tile, o = {}) => ({ tile, name: tile.split('/').pop(), level: 'terminal', ...o });
const ORDERS = T('apps/orders', { reason: 'it owns the order', first: true }), SHOP = T('apps/shop', { reason: 'it creates orders', others: ['bob', 'ann', 'eve'] });
const STOCK = T('apps/stock', { others: ['bob'], trusted: true, working: 1 }), ITEMS = T('lib/items', { working: 3 }), MADE = T('apps/new', { new: true });
const HARNESSES = [{ id: 'claude', name: 'Claude Code', defaultMode: 'auto', modes: [{ id: 'auto', asks: false }, { id: 'default', asks: true }], models: [{ id: '' }, { id: 'opus' }], signIn: 'needed', signInId: 'si_1' },
  { id: 'codex', name: 'Codex', defaultMode: 'agent', modes: [{ id: 'agent', asks: false }], models: [{ id: '' }] }];
const Q = (tile, basis, o = {}) => ({ tile, basis, ownerKind: 'person', owner: 'bob', editors: ['bob'], allowed: true, ...o });
const start = (id, tiles, session = {}, o = {}) => ({ id, user: 'ana', kind: 'session', method: 'POST', target: 'xbin/term/sessions', tile: tiles[0].tile, tiles: tiles.map((t) => t.tile), state: 'pending',
  created: '2026-12-29T10:00:00Z', expires: '2026-12-30T10:00:00Z', summary: '',
  preview: { class: 'act', session: { tile: tiles[0].tile, name: 'Orders by customer id', provider: 'claude', providerName: 'Claude Code', mode: 'auto', asks: false, model: 'opus', net: 'internet', api: true, prompt: 'Goal: one API.',
    signIn: 'needed', signInId: 'si_1', signInWithStart: true, choices: { harnesses: HARNESSES }, tiles, ...session } }, ...o });
const cont = (tiles, adds) => ({ continue: { session: 'ts_1', provider: 'claude', providerName: 'Claude Code', mode: 'auto', asks: false, tiles, adds } });
const REQS = [
  start('six', [ORDERS, SHOP, STOCK, ITEMS], { home: { mode: 'fresh', trust: { ...Q('apps/shop', 'b1'), tiles: [Q('apps/shop', 'b1'), Q('apps/stock', 'b2')] } } }),
  start('mine', [ORDERS, STOCK, MADE], { home: { mode: 'own' } }),
  start('asks', [ORDERS, SHOP], { asks: true, mode: 'default', api: false, signInTrust: Q('apps/shop', 'b1') }),
  start('more', [{ ...ORDERS, has: true }, { ...SHOP, has: true }, STOCK, ITEMS], cont(['apps/orders', 'apps/shop'], ['apps/stock', 'lib/items'])),
  start('homes', [{ ...ORDERS, has: true }, SHOP], { ...cont(['apps/orders', 'apps/x'], ['apps/shop']), home: { mode: 'fresh', trust: Q('apps/shop', 'b1') } }),
  start('fresh', [{ ...ORDERS, has: true }, SHOP], { continue: { ...cont(['apps/orders', 'apps/x'], ['apps/shop']).continue, home: 'fresh' }, home: { mode: 'fresh', trust: Q('apps/shop', 'b1') } }),
  start('same', [{ ...ORDERS, has: true }, { ...SHOP, has: true }], cont(['apps/orders', 'apps/shop'], [])),
  start('resume', [ORDERS, SHOP], { resume: 'ts_0' }),
  start('again', [ORDERS, SHOP, ITEMS], {}, { state: 'failed', failure: { why: 'no room', retry: true }, chosen: { provider: 'claude', model: 'opus', mode: 'auto' } }),
  start('fewer', [ORDERS, SHOP], { leftOut: { tiles: ['apps/stock'], line: "ana left apps/stock out of this session: you can't change it. Where the work needed it, say so in your report." } }),
  { id: 'msg', user: 'ana', kind: 'message', tile: 'apps/orders', tiles: ['apps/orders', 'apps/shop'], state: 'pending', created: '2026-12-29T10:00:00Z', expires: '2026-12-30T10:00:00Z',
    preview: { message: { provider: 'codex', providerName: 'Codex', mode: 'agent', text: 'Go on.', tiles: ['apps/orders', 'apps/shop'] } } },
];
const OFF = [{}, { 'apps/shop': true, 'apps/orders': true }];

function one(req) {
  const out = { request: req, need: W.needTitle(req), heading: W.heading(req), parts: S.batch({ requests: [req] }, Date.parse('2026-12-29T10:05:00Z'))[0]?.parts || [] };
  if (req.kind !== 'session') return out;
  const pick = S.pickOf(req), rows = W.sessionRows(req);
  out.said = { mode: rows.mode.text, calls: rows.others, leftOut: V.leftOut(req)?.line || '', trust: V.trustOf(req).map((q) => q.basis), inPlace: !!S.inPlace(req), remember: S.startView(req, pick).remember.shown };
  out.sheets = [...new Set([pick.cont, false])].flatMap((c) => OFF.map((off) => {
    const p = c === pick.cont ? pick : S.contChoice(pick, req, false), left = V.ticked(req, off, c);
    const rs = V.setRows(req, off, c);
    const base = S.sheetBody(req, p, 'Goal: one API.', { grant: 'once' });
    return { continuing: c, off: Object.keys(off), left, asks: V.asksHome(req, c), order: rs.map((r) => r.tile), locked: rs.filter((r) => r.locked).map((r) => r.tile), facts: rs.map((r) => r.facts.map((f) => f.text)),
      heading: S.sheetHeading(req, S.startView(req, p), left.length), body: V.setBody(req, base, { off, continuing: c }), trusting: V.setBody(req, homeBody(req, { home: 'trust', trust: true }, base), { off, continuing: c }) };
  }));
  return out;
}
// who can change the tiles a start asks about, each person once: `at` is what the row calls the tile
const q = (tile, editors, x = {}) => ({ tile, name: tile.split('/').pop(), basis: `b:${tile}`, ownerKind: 'you', editors, names: { mia: 'Mia', bob: 'Bob Tran' }, allowed: true, ...x });
const PEOPLE = [
  [q('apps/orders', ['mia']), q('apps/returns', ['mia']), q('apps/shop', ['bob', 'mia']), q('apps/stock', ['bob', 'carol', 'dan', 'mia'])],
  [q('apps/a', ['org-ana'], { ownerKind: 'org', owner: 'fin', ownerName: 'Finance', through: { 'org-ana': 'org fin' }, past: ['gus', 'bob'], pastAdmins: ['gus'], pastMore: true }), q('apps/b', [], { ownerKind: 'workspace' })],
  [q('apps/a', ['ann', 'bob'], { ownerKind: 'person', owner: 'bob', ownerName: 'Bob Tran' }), q('apps/b', ['ann'], { ownerKind: 'person', owner: 'bob', ownerName: 'Bob Tran' }), q('apps/c', ['ann', 'bob'], { through: { ann: 'org ops' } })],
  [q('apps/a', ['ann'], { through: { ann: 'org ops' } }), q('apps/b', ['ann'], { through: { ann: 'org ops' } }), q('apps/c', ['ann'], { through: { ann: 'org ops' } })],
  [q('apps/a', ['ann'], { name: '' })],
];
const people = PEOPLE.map((tiles) => ({ tiles, people: homePeopleWords(tiles.map((t) => ({ ...t, at: t.name || t.tile })), true).facts.map((f) => ({ who: f.label, what: f.chips })) }));

// a start's brief as the sheets show it, by its length (é, so that bytes aren't characters), without and with xbin's standing lines
const LINES = '\n\nThe standing lines.';
const long = [4000, 4001, 16000, 16001].flatMap((n) => [false, true].flatMap((standing) => [false, true].map((all) => {
  const text = 'é'.repeat(n), b = briefShown(standing ? { brief: text + LINES, briefText: text, standing: LINES } : { brief: text }, all);
  return { n, standing, all, clipped: b.clipped, shown: b.shown, total: b.total, box: b.box.length, text: b.text.length, note: lengthNote(b) };
})));

export const severalStartWords = { words: V.SET, knows: V.KNOWS_TILES, requests: REQS.map(one), people, lines: LINES, long, fresh: [false, true].map((talk) => homeSetWords(PEOPLE[0], false, talk).fresh.line) };
export const text = () => `${JSON.stringify(severalStartWords, null, 1)}\n`;
if (import.meta.url === pathToFileURL(process.argv[1] || '').href) process.stdout.write(text());
