// native/tools/app-words.mjs — the web's own words and rules for what the
// app shows of this release's agent and tile features, over corpora, for the
// Swift ports' parity tests (XbinCore: TraceSheet.swift, KeepRequests.swift,
// NoticeDismiss.swift, TileDeleteWords.swift; their *Tests). Run after the
// words or a corpus change, and port the change to Swift in the same commit:
//
//   node native/tools/app-words.mjs --trace > native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/trace-words.json
//   node native/tools/app-words.mjs --keep > native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/keep-words.json
//   node native/tools/app-words.mjs --dismiss > native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/dismiss-words.json
//   node native/tools/app-words.mjs --tile-delete > native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/tile-delete-words.json
//
// (the first: web/trace/words.js — tok, dur, usd, the truth chip; the
// second: web/keep-requests.js; the third: web/bx-dismiss.js's notices — the
// key, the bound, the renewal — and web/agent-fold.js noticeOffer; the
// fourth: web/tile-delete-words.js — the preview, the delete's body, the
// notice after it, the restore's checklist, a record's row.)
//
// hack/app-words.test.mjs fails while a checked-in file differs. Times are
// said in UTC here and in the Swift tests.
process.env.TZ = 'UTC';
const imp = (p) => import(new URL(p, import.meta.url).href);
const TW = await imp('../../web/trace/words.js');
const K = await imp('../../web/keep-requests.js');
const D = await imp('../../web/bx-dismiss.js');
const F = await imp('../../web/agent-fold.js');
const TD = await imp('../../web/tile-delete-words.js');

// ---- trace words (D355) ----
const nums = [-1, null, 0, 1, 12.4, 12.5, 999, 999.5, 1000, 1234, 1250, 1350, 9949, 9950, 9999, 10000, 12345, 99499, 99500, 999999, 1e6, 1234567, 9994999, 9995000, 12345678, 123456789];
const durs = [-1, null, 0, 12.4, 999.4, 1000, 4200, 9949, 9950, 59999, 60000, 72000, 192000, 3599000, 3600000, 7500000, 172799000, 172800000, 270000000];
const costs = [-1, null, 0, 0.00004, 0.0123, 0.09999, 0.1, 0.125, 2.675, 4.215, 99.994, 100, 1204.4, 1234567];
export const traceWords = {
  tok: nums.map((v) => [v, TW.tok(v)]),
  dur: durs.map((v) => [v, TW.dur(v)]),
  usd: costs.map((v) => [v, TW.usd(v)]),
  // the cached share beside Tokens in (D366: app-head.js's head, the app's compact sheet)
  pct: [-1, null, 0, 0.004, 0.0099, 0.01, 0.125, 0.5, 0.844, 0.995, 1].map((v) => [v, TW.pct(v)]),
  truth: Object.fromEntries(Object.entries(TW.TRUTH).map(([k, v]) => [k, { label: v.label, long: v.long, tone: v.tone }])),
  truthOf: [['exact', 0], ['reconstructed', 0], ['reconstructed', 1], ['reconstructed', 3], ['acp', 2], ['nonsense', 0]].map(([t, n]) => {
    const r = TW.truthOf(t, Array.from({ length: n }, (_, i) => ({ code: 'live.now', text: `way ${i}` })));
    return { truth: t, notes: n, label: r.label, long: r.long, tone: r.tone };
  }),
};

// ---- keep requests (D354) ----
const prefsCorpus = [null, {}, { keepRequests: true }, { keepRequests: false }, { keepRequests: null }, { harness: 'codex' }];
export const keepWords = {
  KEEP: K.KEEP,
  KEEP_WS: K.KEEP_WS,
  on: prefsCorpus.map((p) => [p, K.keepOn(p)]),
  patch: prefsCorpus.flatMap((p) => [true, false].map((on) => [p, on, K.keepPatch(p, on)])),
  ws: [null, {}, { sessions: {} }, { sessions: { keep: true } }, { sessions: { keep: false } }, { sessions: { keep: 'yes' } }].map((s) => [s, K.wsKeep(s)]),
};

// ---- notices' dismissals (bx-dismiss.js) ----
const NOW = '2026-12-16T12:00:00.000Z';
const ago = (days) => new Date(Date.parse(NOW) - days * 864e5).toISOString();
const many = Object.fromEntries(Array.from({ length: 104 }, (_, i) => [`line ${i}`, ago(i)]));
export const dismissWords = {
  NOTICES: D.NOTICES,
  now: NOW,
  key: ['', '  Using your saved sign-in  “work”.\n', 'a\tb c', { text: ' The workspace’s connector serves this session. ' }, { kind: 'notice' }].map((n) => [n, D.noticeKey(n)]),
  offer: [
    [{ kind: 'notice', text: 'Served by the connector.', info: true }, null],
    [{ kind: 'notice', text: 'Served by the connector.', info: true }, { notices: { 'Served by the connector.': ago(1) } }],
    [{ kind: 'notice', text: 'Your sign-in failed.' }, null],
    [{ kind: 'notice', text: '   ', info: true }, null],
    [{ kind: 'notice', text: 'x', info: true, tone: 'warn' }, null],
  ].map(([b, d]) => [b, d, F.noticeOffer(b, d)]),
  dismiss: [
    [null, 'New line'],
    [{ grants: { 'a|b|c': ago(3) }, extra: { keep: 1 }, notices: { old: ago(200), mid: ago(10) } }, 'New line'],
    [{ notices: many }, 'Newest'],
  ].map(([d, key]) => [d, key, D.dismissNotice(d, key, NOW)]),
  stale: [[{ notices: { a: ago(1) } }, 'a'], [{ notices: { a: ago(30) } }, 'a'], [{ notices: { a: ago(29.9) } }, 'a'], [{ notices: { a: 'junk' } }, 'a'], [{}, 'a']]
    .map(([d, key]) => [d, key, D.noticeStale(d, key, Date.parse(NOW))]),
  norm: [null, 'x', { grants: { k: 1, j: 'at' }, notices: [], other: { y: 2 } }].map((v) => [v, D.normDismissed(v)]),
};

// ---- deleting a tile (D351, D352) ----
const TNOW = Date.parse('2026-12-16T10:00:00Z');
const day = (n, h = 0) => new Date(TNOW + n * 864e5 + h * 36e5).toISOString();
const previews = [
  { tile: 'apps/old', refusal: 'apps/old holds other tiles (apps/old/sub): delete or move them first' },
  { tile: 'xbin/wsagent', refusal: 'a system component cannot be deleted' },
  { tile: 'apps/crm', consumers: [{ consumer: 'apps/reports', slot: 'crm', ref: 'apps/crm', provider: 'apps/crm' },
    { consumer: '*', slot: 'archiver', ref: { ref: 'apps/crm#main', host: 'crm.example.com' }, provider: 'apps/crm' }],
  own: [{ consumer: 'apps/crm', slot: 'llm', ref: 'xbin/llm', provider: 'xbin/llm', mine: true }],
  grants: [{ from: 'apps/bot', target: 'apps/crm', role: 'reader' }], people: 3, partitions: 2, deployments: ['main', 'staging'], jobs: 1, sandboxes: 2,
  backupKeys: 1, stores: 6, wipesAt: day(7), warnings: ['ARCHIVER: it is the archiver', 'PUBLIC: crm.example.com', "PEOPLE'S DATA: 2 partitions", 'a plain warning without a key'],
  kept: ['people\'s homes stay where they are', 'data it stored in other tiles.'] },
  { tile: 'apps/tiny', consumers: [], own: [], grants: [], people: 0, partitions: 0, deployments: ['main'], jobs: 0, sandboxes: 0, backupKeys: 0, wipesAt: day(7, 3),
    warnings: ['NO DATA OF ITS OWN: nothing held'], kept: [] },
  // a manager's preview (nx-fix-b B1): what only a workspace admin may put back after their restore
  { tile: 'apps/mine', consumers: [{ consumer: 'apps/z', slot: 'x', ref: 'apps/mine', provider: 'apps/mine', needsAdmin: true, why: 'not approvable by you' }],
    own: [{ consumer: 'apps/mine', slot: 'llm', ref: 'xbin:llm', provider: 'xbin:llm', mine: true, needsAdmin: true, why: 'binding the workspace\'s LLM connector (xbin:llm) is a workspace-admin act' },
      { consumer: 'apps/mine', slot: 'notes', ref: 'apps/w', provider: 'apps/w', mine: true }],
    grants: [{ from: 'apps/mine', target: 'apps/y', role: 'reader', needsAdmin: true, why: 'not approvable by you' }, { from: 'apps/w', target: 'apps/mine', role: 'reader' }],
    people: 0, partitions: 0, deployments: ['main'], jobs: 0, sandboxes: 0, backupKeys: 0, wipesAt: day(7),
    warnings: ['NEEDS AN ADMIN: after a restore by you, 3 bindings and grants only a workspace admin may put back: apps/z\'s slot x (bound to apps/mine), apps/mine\'s slot llm (bound to xbin:llm) and apps/mine\'s reader access to apps/y'], kept: [] },
];
const records = [
  { id: 'd1', tile: 'apps/a', state: 'deleted', at: day(-1), committed: day(-1), by: { user: 'ana', via: 'web' }, wipesAt: day(6) },
  { id: 'd2', tile: 'apps/b', state: 'deleted', at: day(-6, -20), by: { owner: true, via: 'bx' }, wipe: { at: day(0, 5), state: 'scheduled', shred: { viable: false, why: 'btrfs copies on write' } },
    archive: { available: true, partitions: 0, mine: false, recipient: false } },
  { id: 'd3', tile: 'apps/c', state: 'deleted', at: day(-9), by: {}, wipe: { at: day(0, 20), overdueSince: day(-2), state: 'grace' }, restoreError: 'the path is taken' },
  { id: 'd4', tile: 'apps/d', state: 'deleted', at: day(-7), by: { user: 'bo' }, wipe: { at: day(0, -1), state: 'wiping', steps: { done: 2, of: 7 } } },
  { id: 'd5', tile: 'apps/e', state: 'deleted', at: day(-7), by: { user: 'bo' }, wipe: { at: day(0, -2), state: 'failed', error: 'unlink: permission denied', nextTry: day(0, 1) } },
  { id: 'd6', tile: 'apps/f', state: 'failed', at: day(-1), by: { user: 'ana' }, error: 'a rollback could not move data back' },
  { id: 'd7', tile: 'apps/g', state: 'restoring', at: day(-1), by: { user: 'ana' }, wipesAt: day(6) },
  { id: 'd8', tile: 'apps/h', state: 'deleted', at: day(-1), by: { user: 'ana' }, wipe: { at: day(6), state: 'scheduled' }, archive: { available: false } },
  // nx-fix-b B2: what a person who is no admin sees — a record for their own data alone, and one of a tile they managed
  { id: 'd9', tile: 'apps/i', state: 'deleted', committed: day(-1), mine: true, wipe: { at: day(6), state: 'scheduled' }, archive: { available: false, mine: true, recipient: false } },
  { id: 'd10', tile: 'apps/j', state: 'deleted', at: day(-1), by: { user: 'ana' }, wipe: { at: day(6), state: 'scheduled' }, archive: { available: false, partitions: 1, mine: true, recipient: false } },
];
const offers = [
  { bindings: [{ consumer: 'apps/reports', slot: 'crm', ref: 'apps/crm', provider: 'apps/crm' }, { consumer: 'apps/reports', slot: 'crm', ref: 'apps/crm', provider: 'apps/crm' },
    { consumer: '*', slot: 'archiver', ref: { ref: 'apps/crm#main', zone: 'lan' } }, { consumer: '', slot: 'x', ref: 'y' }],
  grants: [{ from: 'apps/bot', target: 'apps/crm', role: 'reader' }, { from: 'apps/bot', target: '', role: 'reader' }], admin: ['the workspace default archiver binding'] },
  {},
  // xbind's verdict for the restorer (nx-fix-b B1): what they may not re-apply is apart, never ticked
  { bindings: [
    { consumer: 'apps/x', slot: 'llm', ref: 'xbin:llm', provider: 'xbin:llm', mine: true, may: false, needsAdmin: true, why: 'binding the workspace\'s LLM connector (xbin:llm) is a workspace-admin act' },
    { consumer: 'apps/x', slot: 'web', ref: { ref: 'runtime', host: 'x.example.com' }, provider: 'runtime', mine: true, may: false, why: 'apps/x exposes no slot web' },
    { consumer: 'apps/x', slot: 'notes', ref: 'apps/w', provider: 'apps/w', mine: true, may: true }],
  grants: [{ from: 'apps/x', target: 'apps/y', role: 'reader', may: false, needsAdmin: true, why: 'not approvable by you' },
    { from: 'apps/w', target: 'apps/x', role: 'reader', may: true }, { from: 'apps/x', target: 'apps/gone', role: 'reader', may: false }],
  admin: ['the default visibility: everyone'] },
];
const typed = [['apps/crm', 'apps/crm'], ['apps/crm', '  apps/crm '], ['apps/crm', 'Apps/crm'], ['apps/crm', ''], ['', '']];
export const tileDeleteWords = {
  now: new Date(TNOW).toISOString(),
  routes: { preview: TD.routes.preview('apps/a b'), del: TD.routes.del, list: TD.routes.list, restore: TD.routes.restore('d1'), wipe: TD.routes.wipe('d1'),
    postpone: TD.routes.postpone('d1'), archive: TD.routes.archive('d1'), bindings: TD.routes.bindings, grants: TD.routes.grants },
  routeMissing: [[404, null], [404, { error: 'no such deleted tile' }], [405, null], [501, { error: 'x' }], [409, null], [500, null]].map(([s, b]) => [s, b, TD.routeMissing(s, b)]),
  missing: ['delete', 'list', 'restore', 'wipe', 'postpone', 'archive', 'mine', 'other'].map((a) => [a, TD.missingWords(a)]),
  dates: [day(7), day(0, 5), '', 'junk', day(-3)].map((at) => ({ at, date: TD.dateWords(at), dateTime: TD.dateTimeWords(at), until: TD.untilWords(at, TNOW), ago: TD.agoWords(at, TNOW), soon: TD.soon(at, TNOW) })),
  moreUntil: [0.4, 1, 59, 60, 61, 90, 2879, 2880, 5000, -0.4, -1, -100, -3000].map((m) => [m, TD.untilWords(TNOW + m * 60000, TNOW)]),
  moreAgo: [0.4, 1, 59, 60, 2879, 2880, 5000].map((m) => [m, TD.agoWords(TNOW - m * 60000, TNOW)]),
  by: [{ user: 'ana' }, { owner: true }, {}, null].map((b) => [b, TD.byWords(b)]),
  refusalHint: ['a system component cannot be deleted', 'apps/x holds other tiles', 'it is offloaded', 'a backup runs on it', 'a store on another filesystem', 'the chrome stays', 'its storage name is taken', 'something else'].map((r) => [r, TD.refusalHint(r)]),
  previews: previews.flatMap((pv) => [false, true].map((admin) => ({ pv, admin, model: TD.previewModel(pv, { admin }) }))),
  wipeNowRecords: records.slice(1, 3).map((r) => [r, TD.wipeNowWords(r)]),
  typed: typed.map(([t, s]) => [t, s, TD.typedOK(t, s)]),
  body: [['apps/crm', 'apps/crm', false, ''], ['apps/crm', 'apps/crm', true, ''], ['apps/crm', 'apps/crm', true, 'apps/crm'], ['apps/crm', 'apps/cr', true, 'apps/crm']]
    .map(([t, s, wipeNow, typedWipe]) => [t, s, wipeNow, typedWipe, TD.deleteBody(t, s, { wipeNow, typedWipe })]),
  deleted: [{ tile: 'apps/crm', wipesAt: day(7) }, { tile: 'apps/crm', wipeNow: true }, { tile: 'apps/crm', wipesAt: day(0, 3) }].map((a) => [a, TD.deletedLine(a, TNOW)]),
  offers: offers.map((o) => [o, TD.offerRows(o)]),
  summaries: [
    [TD.offerRows(offers[0]), [{ key: TD.offerRows(offers[0])[0].key, ok: true }, { key: TD.offerRows(offers[0])[1].key, ok: true }, { key: TD.offerRows(offers[0])[2].key, ok: false }]],
    [TD.offerRows(offers[0]), []], [[], []],
  ].map(([rows, res]) => [rows.map((r) => ({ key: r.key, kind: r.kind })), res, TD.reapplySummary(rows, res)]),
  restored: [{ tile: 'apps/crm', lifecycle: 'enabled' }, { tile: 'apps/crm', lifecycle: 'disabled' }, { tile: 'apps/crm' }].map((a) => [a, TD.restoredLine(a)]),
  records: records.map((r) => [r, TD.recordView(r, TNOW)]),
  recordsPerson: records.map((r) => [r, TD.recordView(r, TNOW, { admin: false })]), // /xbin/deleted for a person who is no admin (nx-fix-b B2)
  postponeDays: ['1', ' 30 ', '31', '0', '2.5', 'x', ''].map((v) => [v, TD.postponeDays(v)]),
  postponedTo: [[day(1), 3], [day(-2), 1]].map(([at, n]) => [at, n, TD.postponedTo(at, n, TNOW)]),
  sentence: ['', 'held', 'held.', 'Ends here!'].map((s) => [s, TD.sentence(s)]),
};

const which = process.argv[2] || '';
const out = { '--trace': traceWords, '--keep': keepWords, '--dismiss': dismissWords, '--tile-delete': tileDeleteWords }[which];
if (import.meta.url === `file://${process.argv[1]}`) {
  if (!out) { console.error('usage: node native/tools/app-words.mjs --trace | --keep | --dismiss | --tile-delete'); process.exit(2); }
  process.stdout.write(`${JSON.stringify(out, null, 1)}\n`);
}
