// hack/coding-sandbox-ui.test.mjs — the coding-sandbox template's page
// (builtin-templates/coding-sandbox): its shared model (model/) in node with
// no DOM and no lit, the feature parity of its two views (model/features.js,
// D96's mechanism), and the native view's trees rendered with hack/xbn
// against the web tests' fake backend (test/stub.mjs, test/seed.mjs). Run by
// `make js-test`. The web view's own browser test is the template's
// test/web.mjs, run by `make agent-ui-check` (as coding-sandbox/web; CI's
// agent-ui job and make prepush run it).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { existsSync, readFileSync, readdirSync } from 'node:fs';
import { runNative } from './xbn/node.mjs';

const TPL = new URL('../builtin-templates/coding-sandbox/', import.meta.url).pathname;
const F = await import(TPL + 'model/format.js');
const O = await import(TPL + 'model/ops.js');
const M = await import(TPL + 'model/mine.js');
const B = await import(TPL + 'model/boxes.js');
const E = await import(TPL + 'model/edit.js');
const { createApp } = await import(TPL + 'model/app.js');
const { AREAS, FEATURES, DIFFERENCES, gaps } = await import(TPL + 'model/features.js');
const { IMPLEMENTS: WEB } = await import(TPL + 'web-features.js');
const { IMPLEMENTS: NATIVE } = await import(TPL + 'native-features.js');
const { STUB } = await import(TPL + 'test/stub.mjs');
const { SEED, READER, NOW } = await import(TPL + 'test/seed.mjs');
const { demo } = await import(TPL + 'test/demo.mjs');
const { fullCaps } = await import('../web/xb/vocab.js');

// --- the model ----------------------------------------------------------------------

test('format: states, networks, sizes, bytes, times, paths', () => {
  assert.equal(F.stateTone('running'), 'ok');
  assert.equal(F.stateTone('creating'), 'muted');
  assert.equal(F.egressText({ egress: 'internet', egressNext: 'none' }), 'internet → no network at the next start');
  assert.equal(F.sizeText({ memMiB: 3072, vcpus: 2, diskGiB: 20 }), '3 GiB RAM, 2 vCPU, 20 GiB disk');
  assert.equal(F.bytes(734003200), '700 MiB');
  assert.equal(F.ago(NOW - 3 * 3600e3, NOW), '3 h ago');
  assert.equal(F.ownerText({ user: 'alice', asserted: true }), 'alice (asserted)');
  assert.deepEqual(F.parseUsers('alice, bob alice'), ['alice', 'bob']);
  assert.equal(F.parseUsers(' '), '*');
  assert.equal(F.cleanPath('work/../etc//x/.'), '/etc/x');
  assert.equal(F.parentPath('/work/src/'), '/work');
  assert.deepEqual(F.crumbs('/a/b').map((c) => c.path), ['/', '/a', '/a/b']);
  assert.ok(F.looksBinary('PNG\u0000x') && !F.looksBinary('hello\n'));
  assert.deepEqual(F.whoParts({ visibility: 'private', members: ['bob'], shares: [{ consumer: 'apps/term', users: ['carol'] }] }), ['its owner and bob', 'apps/term (carol)']);
  assert.deepEqual(F.whoParts({ visibility: 'team', shares: [] }), ['everyone its consumer serves']);
  // a partitioned consumer's user partition (its opaque id, shortened)
  assert.deepEqual(F.whoParts({ visibility: 'team', shares: [{ consumer: 'apps/agent', partitionId: 'u-0123456789abcdef', users: '*' }] }),
    ['everyone its consumer serves', 'apps/agent/u-012345 (everyone it serves)']);
  assert.equal(F.consumerText('apps/agent', ''), 'apps/agent');
});

test('ops: rows, usage, the substrate, the mode, images', () => {
  const rows = O.sandboxRows(SEED.ops, NOW);
  assert.deepEqual(rows.map((r) => r.id), ['sb-node', 'sb-api', 'sb-term', 'sb-own', 'sb-rusty', 'sb-web']);
  const act = (id) => rows.find((r) => r.id === id).actions.map((a) => a.id);
  assert.deepEqual(act('sb-api'), ['stop', 'snapshots', 'delete'], 'operators never change who may use a sandbox');
  assert.deepEqual(act('sb-web'), ['start', 'snapshots', 'delete']);
  assert.deepEqual(act('sb-node'), ['delete'], 'a creating sandbox: no lifecycle, no snapshots');
  assert.deepEqual(rows.find((r) => r.id === 'sb-term').who, ['everyone its consumer serves', 'apps/agent (everyone it serves)'], 'who may use it, shown');
  const u = O.usageRows(SEED.ops).find((x) => x.who === 'apps/agent');
  assert.ok(u.override && u.cells[0].text === '4 / 6' && !u.full);
  const b = O.backendInfo(SEED.ops);
  assert.deepEqual(b.classes.map((c) => [c.slot, c.offered]), [['internet', true], ['open', false]]);
  assert.match(b.classes[1].bind, /^bx bind apps\/coding-sandbox open=/);
  assert.equal(O.modeInfo(SEED.ops).now, 'vm');
  const refused = O.backendInfo({ ...SEED.ops, runtimeError: 'no cap:sandboxes', listError: 'no cap:sandboxes' });
  assert.deepEqual(refused.errors, ['no cap:sandboxes'], 'one error, said once');
  assert.match(refused.hint, /workspace admin/);
  const noVM = { ...SEED.ops, config: { ...SEED.ops.config, mode: 'vm' }, runtime: { ...SEED.ops.runtime, modes: [{ mode: 'namespace' }], unavailable: [{ mode: 'vm', reason: 'no KVM' }] } };
  const mi = O.modeInfo(noVM);
  assert.ok(mi.now === '' && mi.blocked === 'no KVM', 'a chosen mode the substrate lacks: none, never another');
  const imgs = O.imageRows(SEED.ops, NOW);
  assert.deepEqual(imgs.map((i) => [i.id, i.tone, i.canBuild]), [['base', 'muted', false], ['node', 'ok', true], ['rust', 'warn', true]]);
  assert.deepEqual(imgs.map((i) => i.agents.join()), ['Claude Code,Codex', '', ''], 'an image\'s coding agents (hello.images[].harnesses)');
  const rust = imgs.find((i) => i.id === 'rust');
  assert.equal(rust.buildText, 'the rebuild failed');
  assert.equal(rust.kept, 'The previous build (3 d ago), of the setup before, is kept until a build succeeds.');
  const same = O.imageRows({ ...SEED.ops, images: [{ ...SEED.ops.images[0], state: 'building', previous: { ...SEED.ops.images[0], built: NOW - 7200e3 } }] }, NOW)
    .find((i) => i.id === 'node');
  assert.deepEqual([same.buildText, same.tone, same.kept], ['rebuilding…', 'muted', 'The previous build (2 h ago) is kept: new sandboxes clone it until a build succeeds.']);
  const plain = O.imageRows({ ...SEED.ops, images: [{ ...SEED.ops.images[0], state: 'error' }] }, NOW).find((i) => i.id === 'node');
  assert.deepEqual([plain.buildText, plain.tone, plain.kept], ['the build failed', 'danger', '']);
});

test('ops: the editors — images, sizes, quotas, shares, mounts', () => {
  const images = SEED.ops.config.images;
  assert.match(O.applyImage(images, { ...O.imageForm(), id: 'node' }).error, /already/);
  const r = O.applyImage(images, { ...O.imageForm(images[1]), title: 'Node 24', default: true });
  assert.equal(r.images.find((i) => i.id === 'node').title, 'Node 24');
  assert.deepEqual(r.images.filter((i) => i.default).map((i) => i.id), ['node']);
  const base = O.applyImage(images, { ...O.imageForm(images[0]), title: 'Base', tools: 'git', buildEgress: '' }).images[0];
  assert.deepEqual([base.title, base.tools, base.harnesses.map((h) => h.id)], ['Base', ['git'], ['claude', 'codex']], 'an edit keeps what the form doesn\'t hold');
  const renamed = O.applyImage(images, { ...O.imageForm(images[1]), buildEgress: '' }).images[1];
  assert.ok(!('buildEgress' in renamed), 'a cleared build network is gone, not kept');
  // an image's sudo (D182): set, kept by an edit that doesn't touch it, cleared
  const sudo = O.applyImage(images, { ...O.imageForm(images[1]), sudo: true }).images[1];
  assert.equal(sudo.sudo, true);
  assert.equal(O.imageForm(sudo).sudo, true);
  const kept = O.applyImage([images[0], sudo], { ...O.imageForm(sudo), title: 'Node again' }).images[1];
  assert.equal(kept.sudo, true, 'an edit of another field keeps sudo');
  assert.ok(!('sudo' in O.applyImage([images[0], sudo], { ...O.imageForm(sudo), sudo: false }).images[1]), 'a cleared sudo is gone');
  const withSudo = { ...SEED.ops, config: { ...SEED.ops.config, images: [images[0], sudo] } };
  assert.deepEqual(O.imageRows(withSudo, NOW).map((i) => [i.id, i.sudo, i.sudoWhy]), [['base', false, ''], ['node', true, '']]);
  const nsOnly = { ...withSudo, config: { ...withSudo.config, mode: 'auto' }, runtime: { ...SEED.ops.runtime, modes: [{ mode: 'namespace' }] } };
  assert.equal(O.imageRows(nsOnly, NOW)[1].sudoWhy, O.SUDO_WHY, 'namespace sandboxes now: the image says its sudo gives nothing');
  const emulated = { ...nsOnly, runtime: { ...nsOnly.runtime, modes: [{ mode: 'vm', accel: 'emulate' }] } };
  assert.equal(O.imageRows(emulated, NOW)[1].sudoWhy, O.SUDO_WHY_EMULATED, 'emulated VMs now: sudo is for KVM only');
  const kvm = { ...nsOnly, runtime: { ...nsOnly.runtime, modes: [{ mode: 'vm', accel: 'kvm' }] } };
  assert.equal(O.imageRows(kvm, NOW)[1].sudoWhy, '', 'VMs on KVM: the sudo works');
  assert.equal(O.sandboxRows({ ...SEED.ops, sandboxes: [{ ...SEED.ops.sandboxes[0], sudo: true }] }, NOW)[0].sudo, true);
  assert.ok(O.removeImage([images[0]], 'base').error);
  assert.match(O.applySizes([{ id: 'x', memMiB: 64, vcpus: 1, diskGiB: 1 }]).error, /128/);
  const q = O.setQuota(SEED.ops.config.quotas, 'person', 'alice', { running: '5', sandboxes: 0 });
  assert.deepEqual(q.people, { alice: { running: 5 } });
  assert.deepEqual(O.setQuota(q, 'person', 'alice', null).people, {});
  assert.deepEqual(O.shareWith([{ consumer: 'apps/a', users: '*' }], 'apps/a', 'bob').shares, [{ consumer: 'apps/a', users: ['bob'] }]);
  // a share with one user partition is kept by the page's own, and removed by its id
  const part = { consumer: 'apps/a', partitionId: 'u-1', users: '*' };
  assert.deepEqual(O.shareWith([part], 'apps/a', '*').shares, [part, { consumer: 'apps/a', users: '*' }]);
  assert.deepEqual(O.unshare([part, { consumer: 'apps/a', users: '*' }], 'apps/a'), [part]);
  assert.deepEqual(O.unshare([part, { consumer: 'apps/a', users: '*' }], 'apps/a', 'u-1'), [{ consumer: 'apps/a', users: '*' }]);
  assert.equal(O.sandboxRows({ sandboxes: [{ id: 'sb-p', name: 'apps/agent/u-012345 #1', consumer: 'apps/agent', state: 'stopped',
    owner: { user: 'alice', via: 'apps/agent', partitionId: 'u-0123456789abcdef', partition: 'user:alice' } }] })[0].consumer, 'apps/agent/u-012345');
  assert.deepEqual(O.parseMount('res:apps/cs/cache:go /cache ro').mount, { res: 'res:apps/cs/cache', at: '/cache', path: 'go', ro: true });
  assert.ok(O.parseMount('apps/cs/cache /cache').error);
});

test('mine: rows, the create form, terminals, files', () => {
  const rows = M.myRows(SEED.mine, SEED.me, NOW);
  assert.deepEqual(rows.map((r) => [r.id, r.mine, r.actions.map((a) => a.id).join()]), [['sb-own', true, 'stop,delete'], ['sb-team', false, 'start']]);
  const f = M.createForm(SEED.hello, { name: '' });
  assert.deepEqual([f.f.image, f.f.size, f.f.egress, f.error], ['base', 'small', 'none', 'name it']);
  assert.equal(M.createForm({ ...SEED.hello, caps: ['files'] }, {}).cant, 'the substrate runs no commands yet');
  assert.equal(M.terminalSrc('apps/cs', 'sb-1', '/work'), '/api/apps/cs/sbx/sandboxes/sb-1/tty?cwd=%2Fwork');
  assert.equal(M.attachSrc('sb-1', 'e9'), 'sbx/sandboxes/sb-1/execs/e9/tty');
  assert.deepEqual(M.fileRows(SEED.files['/work'], NOW).map((e) => e.name), ['src', 'logo.bin', 'README.md']);
  const own = rows.find((r) => r.id === 'sb-own');
  assert.ok(own.canFiles && own.canTerminal && own.canShare && own.canChange && !own.readOnly && !own.termWhy);
  assert.equal(rows.find((r) => r.id === 'sb-team').shareWhy, 'only its owner changes who may use it');
});

test('mine: with read access to the tile, you look and never change — and the page says why', () => {
  assert.ok(M.lookOnly(READER.me) && !M.lookOnly(SEED.me) && !M.lookOnly({ user: 'x' }), 'an older manager (no write in /me) is not read-only');
  const rows = M.myRows(SEED.mine, READER.me, NOW);
  assert.deepEqual(rows.map((r) => [r.id, r.mine, r.actions.length]), [['sb-own', false, 0], ['sb-team', true, 0]], 'no lifecycle, no delete');
  const own = rows.find((r) => r.id === 'sb-own');
  assert.ok(own.readOnly && own.canFiles && !own.canChange && !own.canTerminal && !own.canShare);
  assert.equal(own.termWhy, 'a terminal needs write access to this tile');
  assert.equal(own.shareWhy, 'changing who may use it needs write access to this tile');
  const team = rows.find((r) => r.id === 'sb-team');
  assert.equal(team.canFiles, false, 'a stopped sandbox: reading it would start it');
  assert.equal(team.filesWhy, 'it is stopped, and starting it needs write access to this tile');
  assert.equal(M.createForm(SEED.hello, {}, READER.me).cant, 'making a sandbox needs write access to this tile');
  assert.match(M.READ_ONLY, /read access.*write access/s);
});

test('the app: reads, acts, files — against the fake backend', async () => {
  STUB(SEED);
  const app = createApp();
  let changes = 0;
  app.on(() => changes++);
  await app.load();
  assert.ok(app.operator && app.ops && app.hello && app.mine.length === 2 && changes > 0);
  await app.opAct('sb-api', 'stop');
  assert.equal(app.opSandbox('sb-api').state, 'stopped');
  await app.opSnapshot('sb-api', 'first');
  assert.equal(app.snaps.list[0].name, 'first');
  await app.saveConfig({ mode: 'namespace' });
  assert.equal(app.ops.config.mode, 'namespace');
  const s = await app.create({ name: 'scratch', image: 'node', size: 'small', egress: 'internet', visibility: 'team' });
  assert.ok(app.mySandbox(s.id) && s.image.id === 'node');
  await app.browse('sb-own', '/work');
  assert.equal(app.files.listing.entries.length, 3);
  await app.readFile('sb-own', '/work/README.md');
  assert.match(app.files.file.text, /run `make`/);
  await app.upload('sb-own', '/work', 'n.txt', 'hi');
  assert.ok(app.files.listing.entries.some((e) => e.name === 'n.txt'));
  const sh = await app.startShell('sb-own', '/work');
  assert.match(sh.src, /^sbx\/sandboxes\/sb-own\/execs\/e\d+\/tty$/);
  const calls = globalThis.__calls;
  const exec = calls.find((c) => c.method === 'POST' && /\/execs$/.test(c.url));
  assert.deepEqual(JSON.parse(exec.body), { argv: ['/bin/bash', '-l'], cwd: '/work', tty: true, label: 'terminal' });
  await assert.rejects(app.opAct('sb-nope', 'start'), /no such sandbox/);
  await assert.rejects(app.request('/ops/sandboxes/sb-api', { method: 'PATCH', body: { shares: [] } }), /operators don't change who may use/);
});

test('the app: a reader looks — the manager refuses their changes', async () => {
  STUB(READER);
  const app = createApp();
  await app.load();
  assert.ok(app.readOnly && !app.operator && app.mine.length === 2 && !app.ops);
  await app.browse('sb-own', '/work');
  assert.equal(app.files.listing.entries.length, 3, 'reading works');
  await assert.rejects(app.act('sb-own', 'stop'), (e) => e.status === 403 && e.refusal === 'not-allowed' && /write access/.test(e.message));
  await assert.rejects(app.create({ name: 'x' }), /write access/);
});

// --- the phone's rows and forms -----------------------------------------------------------

test('boxes: one row a sandbox, yours and everyone\'s — what works in it, how full, what may be done', () => {
  const D = demo(NOW);
  const rows = B.all(D, NOW);
  assert.equal(rows.length, 10, 'the operators\' answer and the page\'s own list are of the same sandboxes: each once');
  const api = rows.find((r) => r.name === 'api-dev');
  assert.ok(api.here && api.op && api.owned && api.canTerminal && api.canFiles && api.canStop && !api.canStart && api.snapshots);
  assert.deepEqual([api.line, api.live, api.memory.detail, api.disk.detail, api.cpu.detail], ['Running, 3 commands', 'work', '2.9 of 4 GiB', '7.4 of 40 GiB', '1.8 of 4 cores']);
  const other = rows.find((r) => r.name === 'docs-site');
  assert.ok(!other.here && other.canStop && other.canDelete && !other.canTerminal && !other.canFiles, 'someone else\'s: its lifecycle, never what is in it');
  assert.ok(B.tight(other) && !B.tight(api), 'a memory near its end is drawn');
  const bad = rows.find((r) => r.failed);
  assert.match(bad.line, /did not build/);
  assert.equal(rows.find((r) => r.name === 'load-test').line, 'Being made: copying the image');
  assert.deepEqual(B.filters(rows, true).map((f) => [f.value, f.badge]), [['mine', '4'], ['all', '10']]);
  assert.deepEqual(B.filters(rows, false), []);
  assert.deepEqual(B.sections(B.shown(rows, { filter: 'all' })).map((x) => [x.id, x.rows.length]), [['look', 1], ['runs', 5], ['rest', 4]]);
  assert.deepEqual(B.shown(rows, { filter: 'all', query: 'cleo' }).map((r) => r.name).sort(), ['docs-site', 'load-test']);
  // under a header that says Stopped a row doesn't say it again
  assert.deepEqual(B.rowWords(rows.find((r) => r.name === 'release-notes'), { headed: true }), { line: 'Ubuntu with git, Go, Node and Python, small', text: '' });
  assert.deepEqual(B.rowWords(rows.find((r) => r.name === 'release-notes')).line, 'Stopped');
  // a stop asks only when something runs in it
  assert.equal(B.stopAsk(api).message, '3 commands run in it and end.');
  assert.equal(B.stopAsk(rows.find((r) => r.name === 'bo\'s shell')), undefined);
  assert.match(B.deleteAsk(other).message, /everyone who uses it in apps\/agent/);
  assert.equal(B.suggestName([{ name: 'dev' }, { name: 'Dev-2' }]), 'dev-3');
  // an older manager says neither: idle, no figures
  const old = B.all({ ...SEED, ops: null }, NOW).find((r) => r.id === 'sb-own');
  assert.deepEqual([old.line, old.live, old.memory, old.cpu], ['Running, idle', '', null, null]);
});

test('boxes: what runs in one, its last hour, what is wrong with the manager, usage as meters', () => {
  const D = demo(NOW);
  const x = B.execRows(D.execs['sb-3f2a91c0d4']);
  assert.deepEqual(x.map((e) => [e.title, e.live, e.icon]), [['go test ./...', 'work', 'bolt'], ['Claude Code', 'agent', 'agent'], ['Terminal', 'work', 'terminal']], 'the ended one is no row');
  assert.deepEqual(B.execRows([{ id: 'e', state: 'running', cmd: 'codex-acp', argv: [], started: 1 }]).map((e) => e.title), ['Codex']);
  const s = B.usageSeries({ size: { vcpus: 4, memMiB: 4096 }, usage: { series: [{ t: 1, cpu: 200, mem: 2 ** 31 }, { t: 2, cpu: 400, mem: 2 ** 32 }] } });
  assert.deepEqual(s.map((l) => l.points.map((p) => p[1])), [[0.5, 1], [0.5, 1]]);
  assert.equal(B.usageSeries({ usage: { series: [{ t: 1, cpu: 1, mem: 1 }] } }), null);
  assert.equal(B.problem({ ops: SEED.ops, opsErr: '', mineErr: '', helloErr: '' }), null);
  assert.ok(B.problem({ ops: null, mineErr: 'xbind refused: cap:sandboxes', opsErr: '', helloErr: '' }).grant);
  assert.deepEqual(B.problem({ ops: null, mineErr: 'gone', opsErr: 'gone', helloErr: '' }).text, 'gone', 'said once');
  const u = B.usageMeters(O.usageRows(D.ops).find((r) => r.who === 'apps/agent'));
  assert.deepEqual(u.meters.map((m) => [m.label, m.detail, m.tone]), [['Sandboxes', '6 of 6', 'warn'], ['Running', '2 of 4', 'accent'], ['Disk', '300 of 400 GiB', 'accent']]);
  assert.equal(u.words, '18 GiB memory, 10 cores');
});

test('edit: the forms as a phone fills them — ids from names, GiB, what is dirty', () => {
  const cfg = demo(NOW).ops.config;
  assert.equal(E.slug('Node 24 + pnpm!', ['node-24-pnpm']), 'node-24-pnpm-2');
  assert.equal(E.slug('«»'), 'new');
  const d = E.sizeDraft(cfg.sizes[0]);
  assert.ok(!E.dirty(d, { ...d }) && E.dirty({ ...d, mem: 3 }, d));
  assert.deepEqual(E.saveSize(cfg.sizes, { ...d, mem: 3, title: 'Little' }).sizes[0], { id: 'small', title: 'Little', memMiB: 3072, vcpus: 2, diskGiB: 20, default: true });
  const more = E.saveSize(cfg.sizes, { ...E.sizeDraft(), title: 'Huge', default: true }).sizes;
  assert.deepEqual(more.filter((s) => s.default).map((s) => s.id), ['huge'], 'one is the default');
  assert.equal(E.saveSize(cfg.sizes, d, true).sizes.length, 2);
  assert.ok(E.saveSize(cfg.sizes, E.sizeDraft()).error);
  const row = O.quotaRows(cfg).find((r) => r.key === 'apps/agent');
  assert.equal(E.quotaWords(row.values), '6 sandboxes, 4 running, 400 GiB disk');
  assert.equal(E.quotaWords({}), 'No limit');
  assert.deepEqual(E.saveQuota(cfg.quotas, { ...E.quotaDraft(row), mem: 8 }).quotas.consumers['apps/agent'], { sandboxes: 6, running: 4, memMiB: 8192, diskGiB: 400 });
  assert.ok(!('apps/agent' in E.saveQuota(cfg.quotas, E.quotaDraft(row), true).quotas.consumers));
  assert.ok(E.saveQuota(cfg.quotas, { ...E.quotaDraft(row, true), key: '' }).error);
  const im = E.imageDraft(cfg.images[0]);
  assert.deepEqual(E.saveImage(cfg.images, { ...im, tools: ['git'] }).images[0].harnesses.length, 2, 'the coding agents an image has are kept');
  assert.equal(E.saveImage(cfg.images, { ...E.imageDraft(), title: 'Go 1.27' }).images.at(-1).id, 'go-1-27');
  const words = O.imageRows(demo(NOW).ops, NOW).map((i) => E.buildWord(i).text);
  assert.deepEqual(words, ['The base, ready', 'Built', 'Building', 'The build failed']);
  assert.equal(E.idleOptions(45).find((o) => o.value === 45).label, '45 minutes');
  assert.equal(E.layoutError(E.layoutDraft(cfg)), '');
  assert.ok(E.layoutError({ ...E.layoutDraft(cfg), home: 'home' }) && E.layoutError({ ...E.layoutDraft(cfg), uid: 'x' }));
});

// --- the views are level --------------------------------------------------------------

test('feature keys are <area>.<feature>[.<detail>] in a known area, each described', () => {
  for (const [k, what] of Object.entries(FEATURES)) {
    assert.match(k, /^[a-z]+(\.[a-zA-Z]+){1,2}$/, `malformed key ${k}`);
    assert.ok(k.split('.')[0] in AREAS, `${k}: unknown area`);
    assert.ok(typeof what === 'string' && what.length > 3, `${k}: describe it`);
  }
});

for (const [view, implemented] of Object.entries({ web: WEB, native: NATIVE })) {
  test(`the ${view} view implements every feature, or says why not — in files that exist`, () => {
    const g = gaps(view, implemented);
    assert.deepEqual(g.missing, [], `${view} misses features (implement them, or list them in DIFFERENCES.${view} with the reason)`);
    assert.deepEqual(g.unknown, [], `${view} implements keys model/features.js does not have`);
    assert.deepEqual(g.stale, [], `DIFFERENCES.${view} lists keys that are implemented or gone`);
    for (const [k, where] of Object.entries(implemented)) {
      const files = String(where).match(/[\w/-]+\.(?:js|html)\b/g) || [];
      assert.ok(files.length, `${k}: name the file that implements it`);
      for (const f of files) assert.ok(existsSync(TPL + f), `${k}: ${f} does not exist in the template`);
    }
    for (const [k, why] of Object.entries(DIFFERENCES[view])) assert.ok(k in FEATURES && why.length > 10, `DIFFERENCES.${view}.${k}: say why`);
  });
}

test('the model has no lit and no DOM; the native view imports the model and the runtime, not the web view', () => {
  const strip = (src) => src.replace(/\/\*[\s\S]*?\*\//g, '').replace(/(^|[^:'"`\\])\/\/.*$/gm, '$1');
  for (const f of readdirSync(TPL + 'model')) {
    const src = strip(readFileSync(TPL + 'model/' + f, 'utf8'));
    assert.doesNotMatch(src, /lit-all|\bdocument\.|\bwindow\.|\b(alert|confirm|prompt)\(/, `model/${f}: no lit, no DOM, no dialogs`);
  }
  const files = ['native.js', 'native-features.js', ...readdirSync(TPL + 'native').map((f) => 'native/' + f)];
  // /vendor/bx-kit.js: the card's kept answers (cachedApi, peekCached — D350), plain functions, no view
  const allowed = (spec) => spec === '/vendor/xb-native.js' || spec === '/vendor/bx-kit.js' || /^(model|native)\//.test(spec);
  for (const f of files) {
    const src = strip(readFileSync(TPL + f, 'utf8'));
    assert.doesNotMatch(src, /lit-all|\b(document|window)\.|\b(alert|confirm|prompt)\(|innerHTML|querySelector/, `${f}: no lit, no DOM`);
    for (const [, spec] of src.matchAll(/from '([^']+)'/g)) {
      const rel = spec.startsWith('.') ? new URL(spec, 'file:///t/' + f).pathname.slice(3) : spec;
      assert.ok(allowed(rel), `${f} imports ${spec}: the native view shares the model, not the web's views`);
    }
  }
});

// --- the native view's trees ---------------------------------------------------------------

const D = demo(NOW);
async function run(seed, steps = [], more = {}) {
  const r = await runNative({ entry: TPL + 'native.js', data: { now: NOW, self: 'apps/coding-sandbox', setup: TPL + 'test/native-stub.mjs', seed, ...more.data }, steps, store: true, caps: more.caps });
  assert.equal(r.fatal, null);
  assert.deepEqual(r.errors, [], 'no runtime errors');
  assert.deepEqual(r.diagnostics.filter((d) => d.level !== 'info'), [], 'no diagnostics');
  r.sent = (r.extra && r.extra.calls) || [];
  return r;
}
function all(root, m, out = [], inside = !m.in) {
  if (!root) return out;
  const hit = (n, q) => (!q.t || n.t === q.t) && Object.entries(q.p || {}).every(([k, v]) => JSON.stringify((n.p || {})[k]) === JSON.stringify(v));
  if (inside && hit(root, m)) out.push(root);
  const deeper = inside || hit(root, m.in);
  for (const c of root.c || []) all(c, m, out, deeper);
  return out;
}
const find = (tree, m) => all(tree.root || tree, m)[0] || null;
const topScreen = (tree) => { const nav = find(tree, { t: 'nav' }); return nav.c[nav.c.length - 1]; };
const called = (r, method, re) => r.sent.filter((c) => c.method === method && re.test(c.url));
const tab = (key) => ({ event: [{ t: 'tabs' }, 'change', { key }] });
const chip = (value) => ({ event: [{ t: 'picker', p: { style: 'chips' } }, 'change', { value }] });
const row = (title) => ({ t: 'row', p: { title } });
const tapRow = (title) => ({ tap: row(title) });
const btn = (label, inside) => ({ tap: { t: 'button', p: { label }, ...(inside ? { in: inside } : {}) } });
const screen = (title) => ({ t: 'screen', p: { title } });
const sheet = { t: 'sheet', p: { open: true } };
const back = (depth) => ({ event: [{ t: 'nav' }, 'pop', { depth }] });
const toasts = (r) => r.messages.filter((m) => m.op === 'call' && m.what === 'toast').map((m) => (m.args[0] ?? m.args).text);
const titles = (scr) => all(scr, { t: 'row' }).map((n) => n.p.title);

test('native: the list — yours, everyone\'s, a swipe that stops and its way back', async () => {
  const r = await run(D, [
    { snapshot: 'mine' }, chip('all'), { snapshot: 'all' },
    btn('Stop', row('web-preview')), { wait: 100 },
  ], { data: { calls: { toast: 'action' } } });
  const mine = find(r.snapshots.mine, screen('Sandboxes'));
  assert.deepEqual(all(mine, { t: 'section' }).map((s) => [s.p.title, s.p.badge]), [['Running', '2'], ['Stopped', '2']]);
  assert.deepEqual(titles(mine), ['api-dev', 'web-preview', 'release-notes', 'postgres-upgrade-rehearsal']);
  const api = find(mine, row('api-dev'));
  assert.deepEqual([api.p.subtitle, api.p.live, api.p.text], ['Running, 3 commands', 'work', '2.9 of 4 GiB, Ubuntu with git, Go, Node and Python, medium']);
  assert.match(find(api, { t: 'button', p: { label: 'Stop' } }).p.confirm.message, /3 commands/);
  assert.equal(all(mine, { t: 'actions' }).filter((a) => a.p.menu !== 'press').length, 0, 'no ⋯ on a row');
  const every = find(r.snapshots.all, screen('Sandboxes'));
  assert.deepEqual(all(every, { t: 'section' }).map((s) => s.p.title), ['Needs a look', 'Running', 'Stopped', 'Unknown to this manager']);
  assert.equal(find(every, { t: 'button', p: { label: 'Terminal' }, in: row('docs-site') }), null, 'no terminal in someone else\'s');
  assert.equal(called(r, 'POST', /\/sbx\/sandboxes\/sb-77c1e0a9b2\/stop\?wait=30$/).length, 1);
  assert.deepEqual(toasts(r), ['web-preview stopped']);
  assert.equal(called(r, 'POST', /\/sb-77c1e0a9b2\/start\?wait=30$/).length, 1, 'Undo starts it again');
});

test('native: one sandbox — what works in it, how full, its snapshots, its ports, who may use it', async () => {
  const r = await run(D, [
    tapRow('api-dev'), { wait: 50 }, { snapshot: 'box' },
    tapRow('Snapshots'), { wait: 20 }, { snapshot: 'snaps' }, btn('Take a snapshot', screen('Snapshots')), { input: [{ t: 'field', p: { label: 'Name' }, in: sheet }, 'nightly'] }, btn('Take', sheet), { wait: 20 },
    { snapshot: 'taken' }, back(2),
    tapRow('Ports'), { wait: 20 }, btn('8000'), { wait: 20 }, { snapshot: 'port' }, back(2),
    { event: [{ t: 'picker', p: { label: 'On this page' } }, 'change', { value: 'team' }] },
    btn('Share with a tile'), { input: [{ t: 'field', p: { label: 'Tile' } }, 'apps/sandbox-terminal'] }, btn('Share', sheet), { wait: 20 },
    btn('End', row('go test ./...')), { wait: 20 },
  ]);
  const box = topScreen(r.snapshots.box);
  assert.deepEqual([box.p.title, box.p.subtitle], ['api-dev', 'Running']);
  assert.deepEqual(all(box, { t: 'row', in: { t: 'section', p: { title: 'Works in it now' } } }).map((n) => [n.p.title, n.p.live]), [['go test ./...', 'work'], ['Claude Code', 'agent'], ['Terminal', 'work']]);
  assert.deepEqual(all(box, { t: 'meter' }).map((m) => [m.p.label, m.p.detail]), [['Processor', '1.8 of 4 cores'], ['Memory', '2.9 of 4 GiB'], ['Disk', '7.4 of 40 GiB']]);
  assert.equal(find(box, { t: 'chart' }).p.series.length, 2, 'the last hour');
  assert.ok(find(box, { t: 'button', p: { label: 'Terminal', style: 'filled' }, in: { t: 'toolbar', p: { place: 'bottom' } } }), 'the filled button for now');
  assert.ok(find(box, { t: 'button', p: { label: 'Delete' } }).p.confirm.destructive);
  assert.deepEqual(titles(topScreen(r.snapshots.snaps)), ['green tests', 'before the migration'], 'the newest first');
  assert.equal(JSON.parse(called(r, 'POST', /\/ops\/sandboxes\/sb-3f2a91c0d4\/snapshots$/)[0].body).name, 'nightly');
  assert.ok(find(topScreen(r.snapshots.taken), row('nightly')) && !find(r.snapshots.taken, sheet));
  assert.ok(find(topScreen(r.snapshots.port), { t: 'row', p: { title: 'It answers' } }));
  const patches = called(r, 'PATCH', /\/sbx\/sandboxes\/sb-3f2a91c0d4$/).map((c) => JSON.parse(c.body));
  assert.deepEqual(patches, [{ visibility: 'team' }, { shares: [{ consumer: 'apps/agent', users: ['ada'] }, { consumer: 'apps/sandbox-terminal', users: '*' }] }]);
  assert.equal(called(r, 'DELETE', /\/execs\/e8$/).length, 1);
});

test('native: images — build again by a swipe, edit on a sheet that saves once it differs, remove with a way back', async () => {
  const r = await run(D, [
    tab('images'), { snapshot: 'list' }, tapRow('Rust'), { snapshot: 'rust' },
    btn('Build again', { t: 'toolbar', p: { place: 'bottom' } }), { wait: 20 },
    btn('Edit', { t: 'toolbar', p: {} }), { snapshot: 'clean' },
    { input: [{ t: 'field', p: { label: 'Name' } }, 'Rust nightly'] }, { event: [{ t: 'toggle', p: { label: 'Its user may sudo' } }, 'change', { value: true }] },
    { event: [{ t: 'tokenfield' }, 'add', { text: 'rustfmt' }] }, { snapshot: 'dirty' }, btn('Save', sheet), { wait: 20 }, back(1),
    btn('Remove', row('Node 24 and pnpm')), { wait: 20 },
  ], { data: { calls: { toast: 'action' } } });
  assert.deepEqual(all(find(r.snapshots.list, screen('Images')), { t: 'row' }).map((n) => [n.p.title, n.p.subtitle]),
    [['Ubuntu with git, Go, Node and Python', 'The base, ready'], ['Node 24 and pnpm', 'Built'], ['xbin development: sudo, podman, Node 24', 'Building'], ['Rust', 'The build failed']]);
  assert.match(find(find(r.snapshots.rust, screen('Rust')), { t: 'notice' }).p.text, /could not resolve host/);
  assert.equal(called(r, 'POST', /\/ops\/images\/rust\/build$/).length, 1);
  assert.equal(find(r.snapshots.clean, { t: 'button', p: { label: 'Save' }, in: sheet }).p.disabled, true, 'nothing to save yet');
  const dirty = find(r.snapshots.dirty, sheet);
  assert.ok(dirty.p.hold === true && !find(dirty, { t: 'button', p: { label: 'Save' } }).p.disabled);
  const puts = called(r, 'PUT', /\/ops\/config$/).map((c) => JSON.parse(c.body));
  const rust = puts[0].images.find((i) => i.id === 'rust');
  assert.deepEqual([rust.title, rust.sudo, rust.tools], ['Rust nightly', true, ['cargo', 'rustfmt']]);
  assert.ok(!puts[1].images.some((i) => i.id === 'node') && puts[2].images.some((i) => i.id === 'node'), 'removed, and back by Undo');
});

test('native: settings — the mode and the idle stop at once, a size, a quota, a mount', async () => {
  const r = await run(D, [
    tab('settings'), { event: [{ t: 'picker', p: { label: 'Sandboxes are' } }, 'change', { value: 'namespace' }] }, { wait: 20 },
    { event: [{ t: 'picker', p: { label: 'An idle one stops after' } }, 'change', { value: 60 }] }, { wait: 20 },
    tapRow('Medium'), { snapshot: 'size' }, { event: [{ t: 'stepper', p: { label: 'Memory' } }, 'change', { value: 6 }] }, btn('Save', sheet), { wait: 20 },
    { event: [{ t: 'section', p: { title: 'Quotas' } }, 'more', {}] }, { event: [{ t: 'picker', p: { label: 'For' } }, 'change', { value: 'person' }] },
    { input: [{ t: 'field', p: { label: 'User' } }, 'bo'] }, { event: [{ t: 'stepper', p: { label: 'Running at once' } }, 'change', { value: 5 }] }, btn('Save', sheet), { wait: 20 },
    { event: [{ t: 'section', p: { title: 'Mounts' } }, 'more', {}] }, { input: [{ t: 'field', p: { label: 'Resource' } }, 'res:apps/coding-sandbox/cache'] }, { input: [{ t: 'field', p: { label: 'Appears at' } }, '/cache'] }, btn('Add', sheet), { wait: 20 },
    { snapshot: 'settings' }, tapRow('In use'), { snapshot: 'usage' }, back(1), tapRow('The host'), { snapshot: 'host' },
  ]);
  const puts = called(r, 'PUT', /\/ops\/config$/).map((c) => JSON.parse(c.body));
  assert.deepEqual(puts.slice(0, 2), [{ mode: 'namespace' }, { autoStopMin: 60 }]);
  assert.equal(puts[2].sizes.find((s) => s.id === 'medium').memMiB, 6144);
  assert.deepEqual(puts[3].quotas.people.bo, { sandboxes: 6, running: 5 }, 'a new one starts from everyone\'s');
  assert.deepEqual(puts[4].mounts.at(-1), { res: 'res:apps/coding-sandbox/cache', at: '/cache' });
  const st = find(r.snapshots.settings, screen('Settings'));
  assert.equal(find(st, row('Open network')).p.detail, 'Not bound');
  assert.match(find(st, row('Open network')).p.action.copy, /^bx bind apps\/coding-sandbox open=/);
  assert.ok(find(find(r.snapshots.usage, screen('In use')), { t: 'meter', p: { label: 'Sandboxes', detail: '6 of 6' } }));
  assert.ok(find(find(r.snapshots.host, screen('The host')), { t: 'meter', p: { label: 'Running', detail: '5 of 8' } }));
});

test('native: a new sandbox in one tap, its files (in, a text, a picture, a share), a terminal and its end', async () => {
  const r = await run(D, [
    btn('New sandbox'), { snapshot: 'new' }, { event: [{ t: 'toggle', p: { label: 'Internet' } }, 'change', { value: true }] }, btn('Create', sheet), { wait: 50 }, { snapshot: 'made' }, back(1),
    tapRow('api-dev'), tapRow('Files'), { wait: 20 }, { snapshot: 'files' },
    tapRow('notes.txt'), { wait: 20 }, { snapshot: 'file' }, btn('Share', screen('notes.txt')), back(3), { wait: 20 },
    tapRow('roof.jpg'), back(2), btn('Terminal', { t: 'toolbar', p: { place: 'bottom' } }), { wait: 20 }, { snapshot: 'term' }, btn('End', { t: 'toolbar', p: {} }),
  ]);
  const first = find(r.snapshots.new, sheet);
  assert.deepEqual([first.p.detents, find(first, { t: 'field', p: { label: 'Name' } }).p.value, find(first, { t: 'button', p: { label: 'Create' } }).p.disabled], ['fit', 'dev', false], 'ready to be made as it opens');
  assert.deepEqual(JSON.parse(called(r, 'POST', /\/sbx\/sandboxes\?wait=2$/)[0].body), { name: 'dev', image: 'base', size: 'small', egress: 'internet', visibility: 'private' });
  assert.equal(topScreen(r.snapshots.made).p.title, 'dev', 'its screen');
  assert.equal(r.store.create.egress, 'internet', 'the next one is offered the same');
  const files = topScreen(r.snapshots.files);
  assert.deepEqual([files.p.subtitle, titles(files).slice(0, 3)], ['/work', ['api', 'web', 'notes.txt']]);
  assert.equal(find(files, { t: 'button', p: { label: 'Add files' } }).p.attach.path, 'sbx/sandboxes/sb-3f2a91c0d4/files/content?path=%2Fwork%2F{name}&mkdirs=1');
  assert.match(find(topScreen(r.snapshots.file), { t: 'code' }).p.text, /staging database/);
  const call = (what) => r.messages.find((m) => m.op === 'call' && m.what === what);
  assert.ok(JSON.stringify(call('share')).includes('/api/apps/coding-sandbox/sbx/sandboxes/sb-3f2a91c0d4/files/content?path=%2Fwork%2Fnotes.txt'));
  assert.ok(JSON.stringify(call('preview')).includes('roof.jpg'), 'a picture opens in the app\'s viewer');
  const term = find(find(r.snapshots.term, screen('api-dev')) && topScreen(r.snapshots.term), { t: 'terminal' });
  assert.match(term.p.src, /^sbx\/sandboxes\/sb-3f2a91c0d4\/execs\/e\d+\/tty$/, 'the terminal attaches to its own shell, on this tile\'s route');
  assert.equal(called(r, 'DELETE', new RegExp(`/execs/${term.p.src.split('/')[4]}$`)).length, 1, 'End ends the shell');
});

test('native: someone who isn\'t an operator sees only theirs — with read access nothing that changes', async () => {
  const r = await run(READER, [
    { snapshot: 'root' }, tapRow('mine'), { snapshot: 'own' }, tapRow('Files'), { wait: 20 }, { snapshot: 'files' }, back(1), tapRow('team box'), { snapshot: 'team' },
  ]);
  const root = r.snapshots.root;
  assert.equal(find(root, { t: 'tabs' }), null, 'no Images, no Settings');
  assert.equal(find(root, { t: 'picker' }), null);
  assert.equal(called(r, 'GET', /\/ops\//).length, 0);
  assert.equal(find(root, screen('Sandboxes')).p.subtitle, 'Read only');
  assert.equal(find(root, { t: 'button', p: { label: 'New sandbox' } }), null);
  assert.deepEqual([...new Set(all(root, { t: 'button', in: { t: 'actions' } }).map((b) => b.p.label))], [], 'no row changes anything');
  const own = topScreen(r.snapshots.own);
  assert.deepEqual(all(own, { t: 'button' }).map((b) => b.p.label), ['Copy its id', 'Files']);
  const files = topScreen(r.snapshots.files);
  assert.deepEqual(titles(files), ['src', 'logo.bin', 'README.md']);
  assert.deepEqual([...new Set(all(files, { t: 'button' }).map((b) => b.p.label))], ['Share'], 'a download stays');
  assert.equal(find(topScreen(r.snapshots.team), row('Files')).p.subtitle, 'it is stopped, and starting it needs write access to this tile');
  assert.equal(r.sent.filter((c) => c.method !== 'GET').length, 0, 'nothing changed');
});

test('native: an operator sees who may use someone\'s sandbox, and changes nothing about it', async () => {
  const r = await run(SEED, [chip('all'), tapRow('shell box'), { snapshot: 'op' }]);
  const op = topScreen(r.snapshots.op);
  const who = find(op, { t: 'section', p: { title: 'Who may use it' } });
  assert.deepEqual(titles(who), ['Everyone its tile serves', 'apps/agent']);
  assert.equal(find(op, { t: 'button', p: { label: 'Share with a tile' } }), null);
  assert.equal(find(op, { t: 'button', p: { label: 'Stop sharing' } }), null);
  assert.equal(find(op, row('Files')), null);
});

test('native: its addresses — one of yours, everyone\'s, the images, the new sandbox sheet (the card\'s inner screens)', async () => {
  const r = await run(D, [
    { navigate: '#mine=sb-77c1e0a9b2' }, { snapshot: 'own' }, { navigate: '#ops' }, { snapshot: 'ops' }, { navigate: '#images' }, { snapshot: 'images' }, { navigate: '#new' }, { snapshot: 'new' }, { navigate: '#elsewhere' },
  ], { data: { hash: '#settings' } });
  assert.equal(topScreen(r.snapshots.own).p.title, 'web-preview');
  assert.equal(find(r.snapshots.ops, { t: 'picker', p: { style: 'chips' } }).p.value, 'all');
  assert.equal(find(r.snapshots.images, { t: 'tabs' }).p.selected, 'images');
  assert.equal(find(r.snapshots.new, sheet).p.title, 'New sandbox');
  assert.ok(find(r.tree, sheet), 'an unknown address leaves the view where it is');
});

test('native: grey shapes at once, what was kept before the answer, and one button where nothing can be read', async () => {
  const never = await runNative({ entry: TPL + 'native.js', data: { now: NOW, self: 'apps/coding-sandbox', routes: { 'GET /api/apps/coding-sandbox/me': { json: D.me, delay: 60000 } } }, steps: [] });
  assert.ok(find(never.tree, { t: 'skeleton' }) && !find(never.tree, { t: 'progress' }));
  const kept = await runNative({ entry: TPL + 'native.js', data: { now: NOW, self: 'apps/coding-sandbox', routes: { 'GET /api/apps/coding-sandbox/me': { json: D.me, delay: 60000 } } }, steps: [],
    store: { kept: { me: D.me, hello: D.hello, mine: D.mine, ops: D.ops } } });
  assert.ok(find(kept.tree, row('api-dev')), 'drawn from what is kept');
  const down = await run({ ...D, me: D.me }, [], { data: {} });
  assert.ok(find(down.tree, row('api-dev')));
  const refused = 'xbind refused: this tile does not hold cap:sandboxes';
  const un = await run({ ...D, mine: [], ops: { ...D.ops, sandboxes: [], orphans: [], runtime: null, offer: null, runtimeError: refused } });
  const n = find(un.tree, { t: 'notice' });
  assert.deepEqual([n.p.title, all(n, { t: 'button' }).map((b) => b.p.label)], ['Waits for a workspace admin', ['Check again']]);
  const none = await run({ ...D, me: { ...D.me, operator: false }, ops: null, mine: [] });
  assert.deepEqual(all(find(none.tree, { t: 'empty' }), { t: 'button' }).map((b) => b.p.label), ['New sandbox']);
});

test('native: an iPad has the list beside what is chosen; an older app loses nothing it needs', async () => {
  const wide = await run(D, [tapRow('api-dev'), { snapshot: 'box' }, chip('images'), { snapshot: 'images' }], { caps: { ...fullCaps(), width: 'regular' } });
  const split = find(wide.snapshots.box, { t: 'split' });
  assert.deepEqual([split.c[0].p.title, split.c[1].c[0].p.title, find(split, row('api-dev')).p.selected], ['Sandboxes', 'api-dev', true]);
  assert.deepEqual(find(split, { t: 'picker', p: { style: 'chips' } }).p.options.map((o) => o.value), ['mine', 'all', 'images', 'settings']);
  assert.equal(find(wide.snapshots.images, { t: 'split' }).c[0].p.title, 'Images');
  const caps = fullCaps();
  Object.assign(caps.prims, { picker: 3, sheet: 2, button: 5, row: 4, section: 2, notice: 1, empty: 1, actions: 2, list: 2, screen: 3, field: 2 });
  delete caps.prims.tokenfield;
  const old = await run(D, [btn('New sandbox'), { event: [{ t: 'sheet' }, 'dismiss', {}] }, tab('images'), btn('Edit', row('Rust'))], { caps });
  assert.ok(find(old.tree, { t: 'field', p: { label: 'Tools' } }), 'no unsupported, and the tools as words');
});
