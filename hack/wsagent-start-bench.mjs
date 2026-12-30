#!/usr/bin/env node
// hack/wsagent-start-bench.mjs — how long the workspace agent takes from the
// click to a message sent (D415), each phase by itself. It builds this tree
// in a release's shape (bin/ with bin/sealed, sdk/), boots it without
// --dev, sandboxes on, on a fresh workspace, held to 8 CPUs (taskset), with
// no Go caches and the release's own files out of the page cache; sets the
// workspace up as the hosted product does (an admin, llm-gw imported and
// pointed at a provider, the LLM connector, the agent on for its owner), and
// clicks the agent's button in Chromium, which runs beside those CPUs, as a
// person's own computer does.
//
//   PLAYWRIGHT_DIR=… node hack/wsagent-start-bench.mjs --port 28000 \
//       [--rel DIR] [--dir DIR] [--disk DIR] [--cpus 0-7] [--go DIR] [--load] [--rtt MS] [--models MS] [--everyone] \
//       [--only new,settled,…] [--json FILE] [-v]
//
//   --rel   a release's files built before (one with bin/xbind): nothing is
//           built, so an older release is measured the same way
//   --disk  where the workspace lies, when that is another file system than
//           --dir's (default $TMPDIR): how long an fsync takes there counts
//   --load  every one of the CPUs is busy with something else throughout
//   --rtt   the browser is that many milliseconds away (a relay that holds
//           every byte half of it each way, and a new connection one more)
//   --models how many ms the provider takes to say which models it has
//           (default 1000: a hosted one's list is long and far away)
//   --everyone  the agent is given to everyone, not to the person by name:
//           nothing of theirs is made before their first click
//   --go    a Go toolchain's bin directory for xbind's PATH (default: this
//           machine's): an install's own compiles use it
//   -v      every request the page made, and xbind's log beside it
//
// The opens, in this order (one workspace, one browser context each):
//
//   new       clicked as soon as the set-up's last call answered, llm-gw
//             still to be compiled if it is
//   again     the page loaded again: the backend runs
//   idle      a shell open for a while, the backend stopped as the idle stop
//             does it
//   boot      xbind restarted, clicked as soon as the shell shows
//   settled   xbind restarted, clicked two seconds after the shell shows
//
// Columns, ms after the click: held — how long xbind held the page's first
// call of the backend; page — its document loaded; paint — its first message
// box, which takes keys; usable — the box that sends; sent — a message sent
// the moment it could be is accepted. llm-gw: from its import to its first
// answer. Needs what the harness needs: user namespaces, a rootfs, gocryptfs
// and fuse-overlayfs (hack/dev-setup.sh --check).
import { spawn, spawnSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import http from 'node:http';
import net from 'node:net';
import path from 'node:path';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

const REPO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const argv = process.argv.slice(2);
const opt = (name, dflt) => { const i = argv.indexOf(`--${name}`); return i < 0 ? dflt : argv[i + 1]; };
const has = (name) => argv.includes(`--${name}`);
const verbose = argv.includes('-v');
const PORT = Number(opt('port', 0));
if (!PORT) { console.error('usage: node hack/wsagent-start-bench.mjs --port P [--rel DIR] [--load] … (the head of the file)'); process.exit(2); }
const DIR = path.resolve(opt('dir', path.join(os.tmpdir(), `xbin-start-bench-${PORT}`)));
const ROOTFS = process.env.XBIN_TEST_ROOTFS || path.join(REPO, '.rootfs');
const ONLY = opt('only', '').split(',').filter(Boolean);
const RTT = Number(opt('rtt', 0)), MODELS = Number(opt('models', 1000));
const URL_ = `http://127.0.0.1:${PORT}`, FAKE = `127.0.0.1:${PORT + 1}`, UPSTREAM = `127.0.0.1:${PORT + 3}`;
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const say = (...a) => console.log(...a);
const pw = createRequire(import.meta.url)(process.env.PLAYWRIGHT_DIR ? path.join(path.resolve(process.env.PLAYWRIGHT_DIR), 'node_modules/playwright') : 'playwright');

function sh(cmd, args, o = {}) {
  const r = spawnSync(cmd, args, { cwd: REPO, encoding: 'utf8', ...o });
  if (r.status !== 0) throw new Error(`${cmd} ${args.join(' ')}: ${r.error || r.stderr || r.stdout}`);
  return r.stdout;
}

// ---- the release's shape -------------------------------------------------------------------------

function build() {
  const rel = path.join(DIR, 'rel'), bin = path.join(rel, 'bin');
  fs.mkdirSync(bin, { recursive: true });
  const env = { ...process.env, CGO_ENABLED: '0' };
  sh('go', ['build', '-ldflags', '-X main.version=v0.0.0-bench', '-o', path.join(bin, 'xbind'), './cmd/xbind'], { env });
  sh('go', ['build', '-o', path.join(bin, 'bx'), './cmd/bx'], { env });
  sh(path.join(bin, 'xbind'), ['sealed-build', '--tiles', '--out', path.join(bin, 'sealed'), '--sdk', 'sdk'], { env });
  fs.cpSync(path.join(REPO, 'sdk'), path.join(rel, 'sdk'), { recursive: true });
  for (const [v, f] of [['XBIN_GOCRYPTFS', 'gocryptfs'], ['XBIN_FUSE_OVERLAYFS', 'fuse-overlayfs']]) {
    const from = process.env[v] || path.join(REPO, 'bin', f);
    fs.copyFileSync(from, path.join(bin, f)); fs.chmodSync(path.join(bin, f), 0o755);
  }
  return rel;
}

// cold(dir): the files under dir out of the page cache, as after a reboot
function cold(dir) {
  for (const f of fs.readdirSync(dir, { recursive: true, withFileTypes: true })) {
    if (f.isFile()) spawnSync('dd', [`if=${path.join(f.parentPath, f.name)}`, 'iflag=nocache', 'count=0', 'status=none']);
  }
}

// ---- xbind and what stands beside it --------------------------------------------------------------

const WS = path.join(path.resolve(opt('disk', DIR)), 'ws'), HOME = path.join(DIR, 'home');
let xbind = null, REL = '', cpus = '';
const mounts = () => fs.readFileSync('/proc/self/mounts', 'utf8').split('\n').map((l) => l.split(' ')[1] || '').filter((m) => m.startsWith(WS + '/'));

function eightCPUs() { // eight as a VM has them: four cores and their siblings, the machine's last
  const want = opt('cpus', '');
  if (want) return want;
  const cores = new Set();
  for (const d of fs.readdirSync('/sys/devices/system/cpu')) {
    try { if (/^cpu\d+$/.test(d)) cores.add(fs.readFileSync(`/sys/devices/system/cpu/${d}/topology/thread_siblings_list`, 'utf8').trim()); } catch { /* offline */ }
  }
  return [...cores].sort((a, b) => parseInt(b, 10) - parseInt(a, 10)).join(',').split(',').slice(0, 8).join(',');
}

async function up() {
  cold(path.join(REL, 'bin'));
  const env = { PATH: [opt('go', ''), process.env.PATH].filter(Boolean).join(':'), HOME, LANG: 'C.UTF-8', TMPDIR: process.env.TMPDIR || '/tmp',
    XBIN_SDK_PATH: path.join(REL, 'sdk'), XBIN_BIN: path.join(REL, 'bin'), XBIN_VAULT_PASSPHRASE: 'start-bench-passphrase',
    XBIN_GOCRYPTFS: path.join(REL, 'bin/gocryptfs'), XBIN_FUSE_OVERLAYFS: path.join(REL, 'bin/fuse-overlayfs'),
    XBIN_GO_CACHE: 'own', // it compiles no shared Go caches beside what is measured
    XBIN_TEST_MACHINE: 'mem=16/12,disk=80/60', XBIN_HARNESS_NPM_REGISTRY: 'http://127.0.0.1:9', XBIN_HARNESS_GITHUB_API: 'http://127.0.0.1:9' };
  const log = fs.openSync(path.join(DIR, 'xbind.log'), 'a');
  const t0 = Date.now();
  xbind = spawn('taskset', ['-c', cpus, path.join(REL, 'bin/xbind'), '--isolate', '--rootfs', ROOTFS, '--workspace', WS, '--listen', `127.0.0.1:${PORT}`],
    { cwd: DIR, env, stdio: ['ignore', log, log] });
  for (;;) {
    if (xbind.exitCode !== null) throw new Error(`xbind exited: ${path.join(DIR, 'xbind.log')}`);
    const r = await fetch(`${URL_}/login`).catch(() => null);
    if (r && r.ok) return Date.now() - t0;
    if (Date.now() - t0 > 60000) throw new Error('xbind did not come up in a minute');
    await sleep(20);
  }
}

async function down() {
  if (!xbind) return;
  const x = xbind; xbind = null;
  x.kill('SIGTERM');
  for (let i = 0; i < 200 && x.exitCode === null && x.signalCode === null; i++) await sleep(100);
  if (x.exitCode === null && x.signalCode === null) x.kill('SIGKILL');
}

let token = '';
async function api(method, p, body, ok = []) {
  const r = await fetch(URL_ + p, { method, headers: { Authorization: `Bearer ${token}`, ...(body ? { 'Content-Type': 'application/json' } : {}) }, body: body ? JSON.stringify(body) : undefined });
  const text = await r.text();
  if (!r.ok && !ok.includes(r.status)) throw new Error(`${method} ${p}: ${r.status} ${text.slice(0, 300)}`);
  try { return JSON.parse(text); } catch { return text; }
}

// setUp(): what the hosted product's overlay does to a new workspace, in its order; llm-gw's settings — its first
// answer — go on beside the rest, as the node does it → {gw}: a promise of the ms from its import to that answer
async function setUp() {
  token = fs.readFileSync(path.join(WS, '.xbin/token'), 'utf8').trim();
  await api('POST', '/api/xbin/users', { id: 'ada', name: 'Ada', role: 'admin', password: 'start-bench-1' });
  const t0 = Date.now();
  await api('POST', '/api/xbin/builtins/import', { name: 'llm-gw', path: 'apps/llm-gw' });
  await api('POST', '/api/xbin/bindings', { component: 'apps/llm-gw', slot: 'net', provider: 'lan:127.0.0.1/32' });
  const gw = api('PUT', '/api/apps/llm-gw/config/backend', { name: 'xbin', baseURL: `http://${UPSTREAM}/v1`, token: 'sk-none' }).then(() => Date.now() - t0, (e) => String(e));
  await api('PUT', '/api/xbin/llm/upstreams/cloud', { baseURL: `http://${UPSTREAM}/v1`, models: ['fake-chat'] });
  await api('PUT', '/api/xbin/llm/config', { defaults: { model: 'cloud/fake-chat', roles: { agent: 'cloud/fake-chat' } } });
  await api('PUT', '/api/xbin/delegate/workspace', { enabled: true });
  if (has('everyone')) await api('PUT', '/api/xbin/delegate/workspace', { who: 'everyone' });
  else await api('PUT', '/api/xbin/access', { tile: 'xbin/wsagent', kind: 'user', id: 'ada', level: 'read' });
  return { gw };
}

// provider(): the scripted model, its /models MODELS ms away
function provider() {
  const srv = http.createServer((q, a) => {
    const on = http.request({ host: '127.0.0.1', port: PORT + 1, path: q.url, method: q.method, headers: q.headers }, (r) => { a.writeHead(r.statusCode, r.headers); r.pipe(a); });
    on.on('error', () => a.destroy());
    setTimeout(() => q.pipe(on), /\/models$/.test(q.url) ? MODELS : 0);
  });
  return new Promise((r) => srv.listen(PORT + 3, '127.0.0.1', () => r(srv)));
}

// far(): PAGE_, xbind RTT ms away
const PAGE_ = RTT ? `http://127.0.0.1:${PORT + 2}` : URL_;
function far() {
  const srv = net.createServer({ noDelay: true, allowHalfOpen: true }, (a) => {
    const b = net.connect({ host: '127.0.0.1', port: PORT, noDelay: true, allowHalfOpen: true });
    const late = (from, to, first) => {
      let at = Date.now() + first;
      const then = (f) => { at = Math.max(at, Date.now() + RTT / 2); setTimeout(f, at - Date.now()); };
      from.on('data', (d) => then(() => to.write(d)));
      from.on('end', () => then(() => to.end()));
      from.on('error', () => { from.destroy(); to.destroy(); });
    };
    late(a, b, RTT * 1.5); late(b, a, 0);
  });
  return new Promise((r) => srv.listen(PORT + 2, '127.0.0.1', () => r(srv)));
}

// ---- one open --------------------------------------------------------------------------------------

// in every document: the times of what the bench asks about, by the machine's clock
const MARKS = () => {
  const m = (globalThis.benchMarks = { origin: performance.timeOrigin });
  const mark = (k) => { if (!m[k]) m[k] = Date.now(); };
  document.addEventListener('click', (e) => { if (e.composedPath().some((n) => n.matches && n.matches('.chip.agent'))) m.click = Date.now(); }, true);
  document.addEventListener('DOMContentLoaded', () => mark('dcl'));
  if (globalThis.parent === globalThis) return;
  const look = () => {
    if (document.querySelector('#ws-loading textarea')) mark('grey');
    const ta = document.querySelector('#ws-page textarea');
    if (ta && !ta.disabled) mark('usable');
    if (document.querySelector('.wsp-banner.bad')) mark('error');
  };
  new MutationObserver(look).observe(document, { subtree: true, childList: true, attributes: true, attributeFilter: ['disabled'] });
};

async function open(browser, name, { settle = 0, before = null } = {}) {
  const ctx = await browser.newContext({ viewport: { width: 1400, height: 900 } });
  await ctx.addInitScript(MARKS);
  const page = await ctx.newPage();
  const log = [];
  page.on('requestfailed', (r) => log.push(`${r.url().slice(0, 120)} ${r.failure()?.errorText}`));
  page.on('pageerror', (e) => log.push(e.message));
  await page.goto(`${PAGE_}/login`);
  await page.fill('input[name=username]', 'ada');
  await page.fill('input[name=password]', 'start-bench-1');
  await Promise.all([page.waitForNavigation(), page.click('button')]);
  const chip = page.locator('.chip.agent');
  await chip.waitFor({ timeout: 60000 }).catch((e) => { throw new Error(`${name}: ${e.message}: ${log.join(' | ')}`); });
  // the runner's events of this person's instance, on their own socket: when a start of it began and ended
  await page.evaluate(() => { globalThis.benchEvents = []; const w = new WebSocket(`ws://${location.host}/ws/events`); w.onmessage = (e) => { const d = JSON.parse(e.data); if (d.component === 'xbin/wsagent') globalThis.benchEvents.push([d.type, Date.now()]); }; return new Promise((r) => { w.onopen = r; }); });
  if (settle) await sleep(settle);
  if (before) await before(page);
  await chip.click();
  const t = await page.evaluate(() => globalThis.benchMarks.click);
  const frame = await (async () => { for (;;) { const f = page.frames().find((x) => /\/c\/xbin\/wsagent\//.test(x.url())); if (f) return f; await sleep(5); if (Date.now() - t > 30000) { await page.screenshot({ path: path.join(DIR, 'failed.png') }); throw new Error(`${name}: no page in the dock (${path.join(DIR, 'failed.png')}): ${log.join(' | ')}`); }; } })();
  await frame.waitForFunction(() => globalThis.benchMarks && globalThis.benchMarks.usable, null, { timeout: 30000, polling: 10 });
  // a message, the moment one can be sent; its answer from the (scripted) model
  const ta = frame.locator('#ws-page textarea').first();
  await ta.fill('hello');
  await ta.press('Enter');
  await frame.getByText('Hello from the fake model.').first().waitFor({ timeout: 60000 });
  const answered = Date.now();
  const d = await frame.evaluate(() => ({ ...globalThis.benchMarks, reqs: performance.getEntriesByType('resource').map((e) => ({ url: e.name.replace(location.origin, ''), at: performance.timeOrigin + e.startTime, end: performance.timeOrigin + e.responseEnd })) }));
  const events = await page.evaluate(() => globalThis.benchEvents);
  await ctx.close();
  const calls = d.reqs.filter((r) => r.url.startsWith('/api/')), sent = calls.find((r) => /\/runs\/\d+\/message/.test(r.url)), first = calls.find((r) => /\/ws\/(state|boot)/.test(r.url));
  const row = { open: name, held: first ? Math.round(first.end - first.at) : NaN, page: Math.round(d.origin - t), paint: (d.grey || d.usable) - t, usable: d.usable - t,
    sent: sent ? Math.round(d.usable - t + sent.end - sent.at) : NaN, answered: answered - t,
    calls: calls.filter((r) => r.at < d.usable).length, started: events.filter((e) => e[1] >= t).map(([k, at]) => `${k} ${at - t}`).join(', ') };
  if (verbose) for (const r of d.reqs) say(`    ${String(Math.round(r.at - t)).padStart(6)} +${String(Math.round(r.end - r.at)).padEnd(5)} ${r.url.slice(0, 100)}`);
  return row;
}

// ---- the run ---------------------------------------------------------------------------------------

const cleanup = [];
const free = (port) => new Promise((ok, no) => { const s = net.createServer().once('error', () => no(new Error(`port ${port} is in use: another run, or --port`))).listen(port, '127.0.0.1', () => s.close(ok)); });
async function main() {
  for (const p of [PORT, PORT + 1, PORT + 2, PORT + 3]) await free(p);
  for (const m of mounts()) spawnSync('fusermount3', ['-uz', m]);
  if (fs.existsSync(WS)) { spawnSync('chmod', ['-R', 'u+rwX', WS]); }
  for (const d of [WS, HOME]) fs.rmSync(d, { recursive: true, force: true });
  fs.mkdirSync(HOME, { recursive: true });
  fs.rmSync(path.join(DIR, 'xbind.log'), { force: true });
  REL = opt('rel', '') ? path.resolve(opt('rel', '')) : build();
  cpus = eightCPUs();
  const fakeBin = path.join(DIR, 'fakeopenai');
  sh('go', ['build', '-o', fakeBin, './hack/fakeopenai']);
  const fake = spawn(fakeBin, ['-addr', FAKE], { stdio: 'ignore' });
  cleanup.push(() => fake.kill());
  if (has('load')) for (const c of cpus.split(',').flatMap((x) => { const [a, b] = x.split('-').map(Number); return b ? Array.from({ length: b - a + 1 }, (_, i) => a + i) : [a]; })) {
    const b = spawn('taskset', ['-c', String(c), 'sh', '-c', 'while :; do :; done'], { stdio: 'ignore' });
    cleanup.push(() => b.kill('SIGKILL'));
  }
  const prov = await provider();
  cleanup.push(() => { prov.closeAllConnections(); prov.close(); });
  if (RTT) { const srv = await far(); cleanup.push(() => { srv.close(); }); }
  const browser = await pw.chromium.launch();
  cleanup.push(() => browser.close());
  sh(path.join(REL, 'bin/xbind'), ['init', WS]);
  say(`CPUs ${cpus}${has('load') ? ', all busy' : ''}${RTT ? `; the browser ${RTT} ms away` : ''}; ${sh(path.join(REL, 'bin/xbind'), ['version']).trim()}`);
  const rows = [], want = (n) => !ONLY.length || ONLY.includes(n);
  const run = async (n, o) => { if (verbose) say(`  ${n}`); rows.push(await open(browser, n, o)); };
  const booted = await up();
  const { gw } = await setUp();
  if (want('new')) await run('new');
  const llmgw = await gw;
  if (want('again')) await run('again');
  if (want('idle')) await run('idle', { settle: 2500, before: async (page) => { await page.evaluate(async () => { const r = await fetch('/api/xbin/partitions/stop', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ tile: 'xbin/wsagent', partition: 'user:ada' }) }); if (!r.ok) throw new Error(`stop: ${r.status} ${await r.text()}`); }); await sleep(1500); } });
  let boot = 0;
  if (want('boot')) { await down(); boot = await up(); await run('boot'); }
  if (want('settled')) { await down(); boot = await up(); await run('settled', { settle: 2000 }); }
  await down();
  const out = { cpus, load: has('load'), booted, restarted: boot, llmgw, rows };
  say(`xbind answers ${booted} ms after its start on the new workspace, ${boot} ms after a restart; llm-gw's first answer ${out.llmgw} ms after its import`);
  console.table(Object.fromEntries(rows.map(({ open: n, ...r }) => [n, r])));
  if (opt('json', '')) fs.writeFileSync(opt('json', ''), JSON.stringify(out, null, 1) + '\n');
}

let rc = 0;
process.on('uncaughtException', (e) => { console.error(e); rc = 1; }); // (what was started is still ended, below)
try { await main(); } catch (e) { console.error(e); rc = 1; }
await down();
for (const f of cleanup.reverse()) { try { await f(); } catch { /* gone */ } }
for (const m of mounts()) spawnSync('fusermount3', ['-uz', m]);
process.exit(rc);
