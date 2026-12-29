// native/tools/several-words.mjs — what the web says of a session on several
// tiles (web/several.js, web/several-place.js), for the app's hand ports:
// XbinTerm's SessionTiles and TilePick (SeveralWordsTests), XbinAgent's
// TilePlace (TilePlaceTests). Run after either module changes, from the
// repository's root:
//
//   node native/tools/several-words.mjs
//
// It writes both files; hack/several.test.mjs fails while they differ.
import fs from 'node:fs';
import { pathToFileURL } from 'node:url';

const M = await import(new URL('../../web/several.js', import.meta.url).href);
const P = await import(new URL('../../web/several-place.js', import.meta.url).href);
const IOS = new URL('../ios/Packages/', import.meta.url);
export const FILES = {
  words: new URL('XbinTerm/Tests/XbinTermTests/Resources/several-words.json', IOS),
  places: new URL('XbinAgent/Tests/XbinAgentTests/Fixtures/several-places.json', IOS),
};

const SETS = [
  ['apps/orders'], ['apps/orders', 'apps/shop'], ['apps/orders', 'apps/invoices', 'apps/shop', 'apps/stock', 'crm/leads', 'lib/items'],
  ['apps/shop', 'crm/shop', 'team/shop', 'team/web'], ['a/x/shop', 'b/x/shop', 'shop', 'x/shop'], ['shop', 'apps/shop'], ['org/apps/shop', 'team/x/shop'],
];
const T = (tile, o = {}) => ({ tile, name: '', can: true, ...o });
const LIST = { tiles: [T('apps/shop', { name: 'Shop', calls: true, near: true, others: ['bob'] }), T('apps/stock', { calledBy: true, near: true, others: ['ann', 'bob', 'eve'] }),
  T('crm/leads', { calls: true, calledBy: true, trusted: true, others: ['ann'] }), T('apps/paid', { near: true, can: false, why: "your account doesn't have terminal access to this tile" }), T('lib/items')],
last: ['apps/orders', 'apps/shop', 'lib/items', 'apps/gone'] };

export function severalWords() {
  return {
    sets: SETS.map((tiles) => ({ tiles, name: M.setName(tiles), count: M.tilesWord(tiles.length), works: tiles.length > 1 ? M.worksOn(tiles.length) : '',
      labels: tiles.map((t) => M.shortNames(tiles).get(t)) })),
    list: LIST, first: 'apps/orders', most: M.MOST,
    relations: LIST.tiles.map((r) => M.relation(r)), others: LIST.tiles.map((r) => M.othersWord(r)),
    presses: M.presses(LIST, 'apps/orders'),
    rows: [[], ['lib/items', 'apps/gone']].map((ticked) => ({ ticked, order: M.pickerRows(LIST, 'apps/orders', ticked).map((r) => r.tile) })),
  };
}

const SIX = SETS[2], IN = ['apps/shop', 'apps/shop/admin', 'lib/items'];
const perm = (tool) => ({ kind: 'perm', tool: { id: 'c', kind: 'other', ...tool } });
const run = (command, o = {}) => perm({ kind: 'execute', title: command, rawInput: { command }, ...o });
const ASKS = [
  [SIX, run('go test ./...')], [SIX, run('cat /ws/apps/shop/main.go')], [SIX, run('cd ../shop && go build ./...')], [SIX, run('cd ../shop && diff ./a ../stock/a')],
  [SIX, run('cd /ws/apps/stock; rm -rf build')], [SIX, run("grep -r total 'apps/invoices/' apps/orders/main.go")], [SIX, run('ls /tmp/x')], [SIX, run('ls apps/shopping/x')],
  [SIX, run('cp a ../../lib/items/')], [SIX, run('echo ../elsewhere/x')], [IN, run('cat apps/shop/admin/a.js')], [IN, run('cd admin && ls')],
  [SIX, perm({ kind: 'execute', title: 'make all' })], [SIX, perm({ kind: 'execute', title: 'x', rawInput: { command: ['cat', '../stock/a'] } })],
  [SIX, perm({ kind: 'edit', rawInput: { file_path: '/ws/apps/shop/main.go' } })], [SIX, perm({ kind: 'edit', rawInput: { file_path: 'main.go' } })],
  [SIX, perm({ kind: 'edit', rawInput: { path: '../stock/a.go' } })], [SIX, perm({ kind: 'read', rawInput: { file_path: '/etc/hosts' } })],
  [SIX, perm({ kind: 'read', rawInput: { file_path: '~/x' } })], [IN, perm({ kind: 'edit', rawInput: { file_path: 'admin/a.js' } })],
  [SIX, perm({ kind: 'edit', content: [{ type: 'diff', path: '/ws/crm/leads/a.py', newText: 'x' }] })],
  [SIX, perm({ kind: 'edit', content: [{ type: 'diff', path: '/ws/crm/leads/a.py', newText: 'x' }, { type: 'diff', path: 'b.go', newText: 'x' }] })],
  [SIX, perm({ kind: 'fetch', rawInput: { url: 'https://x.test/apps/shop/a' } })], [['apps/shop'], run('make')],
];
export const severalPlaces = () => ASKS.map(([tiles, b]) => { const p = P.placeOf({ tiles }, b); return { tiles, tool: b.tool, name: p?.name || '', title: p ? p.title.split('\n') : [] }; });

export const text = { words: () => `${JSON.stringify(severalWords(), null, 1)}\n`, places: () => `${JSON.stringify(severalPlaces(), null, 1)}\n` };
if (import.meta.url === pathToFileURL(process.argv[1] || '').href) for (const k of Object.keys(FILES)) fs.writeFileSync(FILES[k], text[k]());
