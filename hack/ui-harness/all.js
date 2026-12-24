#!/usr/bin/env node
// hack/ui-harness/all.js — the UI harness as a test run (`run.sh --all`):
// every asserting pass on a fresh instance of the kind it declares
// (needs.js), as many at once as this machine holds, one summary at the
// end and a non-zero exit when any run FAILed, printed a SKIP needs.js
// doesn't expect, or couldn't run (a need unmet). README.md has the how.
//
//   run.sh --all [-j N] [pass[@profile]…]   every pass (or these), N at once
//   run.sh --changed REV [-j N]             the passes what changed since REV
//                                           can reach (when in doubt: all)
//   run.sh --list-runs [pass…]              the runs it would make, and why
//
// Options: -j/--jobs N (default from the cores, memory and scratch room),
// --root DIR (HARNESS_ROOT: where instances live; default the RAM
// filesystem with the most room for this user), --keep (keep every
// instance's tree, not only the failed ones'), --no-build (bin/ as it is),
// --iso-jobs N (HARNESS_ISO_JOBS: isolated instances at once, default 8),
// --timeout S (a run's limit; default from its timing), --repeat N (each
// run N times, side by side: a flake hunt), --write-timings
// (record this run's times as the defaults in timings.json).
//
// Each run: a port block of its own (PORT…PORT+9 in HARNESS_PORTS, default
// 22000-22999, leased as test/portlease leases them — an flock'ed file per
// port in /tmp/xbindtest-ports-<uid>, so Go harnesses and a second run
// beside this one never get the same port — and free when checked), its
// own HARNESS_DIR and TMPDIR under the run's directory, `run.sh --boot`,
// `run.sh --shots <pass>`, `run.sh --stop`, then a check that nothing of it
// is left running or mounted. A green run's tree is removed at once; a
// failed one's is kept and named in the summary.
//
// The runs that assert a wall-clock budget (needs.js alone) go last and
// alone: booted in the parallel phase's tail, each measured with nothing
// else of the harness running (scheduler), so a budget measures the
// product, not the instances beside it. The plan line names them; the
// summary marks them `alone` and says how long that phase took.
'use strict';
const fs = require('fs');
const os = require('os');
const net = require('net');
const path = require('path');
const { spawn, spawnSync } = require('child_process');
const { PROFILES, PASSES } = require('./needs');

const H = __dirname;
const REPO = path.resolve(H, '../..');
const RUN_SH = path.join(H, 'run.sh');
const GIB = 1 << 30;
const t0 = Date.now();
const secs = (ms) => (ms / 1000).toFixed(1);
const say = (...a) => console.log(`[all ${secs(Date.now() - t0).padStart(5)}s]`, ...a);

// ---------------------------------------------------------------- options
function parseArgs(argv) {
  const o = { mode: argv[0], names: [], jobs: 0, root: process.env.HARNESS_ROOT || '', keep: false, build: true, timeout: 0, writeTimings: false };
  for (let i = 1; i < argv.length; i++) {
    const a = argv[i];
    const val = () => { if (i + 1 >= argv.length) throw new Error(`${a} wants a value`); return argv[++i]; };
    if (a === '-j' || a === '--jobs') o.jobs = Number(val());
    else if (/^-j\d+$/.test(a)) o.jobs = Number(a.slice(2));
    else if (a === '--root') o.root = val();
    else if (a === '--keep') o.keep = true;
    else if (a === '--no-build') o.build = false;
    else if (a === '--timeout') o.timeout = Number(val());
    else if (a === '--write-timings') o.writeTimings = true;
    else if (a === '--repeat') o.repeat = Number(val());
    else if (a === '--iso-jobs') o.isoJobs = Number(val());
    else if (o.mode === '--changed' && !o.rev) o.rev = a;
    else if (a.startsWith('-')) throw new Error(`unknown option ${a} (hack/ui-harness/README.md)`);
    else o.names.push(...a.split(',').filter(Boolean));
  }
  if (o.mode === '--changed' && !o.rev) throw new Error('--changed wants a revision: run.sh --changed origin/master');
  if (o.jobs && !(o.jobs >= 1)) throw new Error('-j wants a number ≥ 1');
  return o;
}

// .dev.mk (hack/dev-setup.sh) holds this machine's environment for make;
// a run started by hand gets the same, unless the environment says otherwise
function devMk() {
  let text = '';
  try { text = fs.readFileSync(path.join(REPO, '.dev.mk'), 'utf8'); } catch { return; }
  for (const line of text.split('\n')) {
    const m = /^export\s+([A-Z_][A-Z0-9_]*)\s*:?=\s*(.*?)\s*$/.exec(line);
    if (m && !m[2].includes('$(') && process.env[m[1]] === undefined) process.env[m[1]] = m[2];
  }
}

// ------------------------------------------------------------------- runs
function runsOf(names) {
  const all = !names.length;
  const picked = all ? Object.keys(PASSES).filter((n) => PASSES[n].all !== false) : names;
  const runs = [];
  for (const spec of picked) {
    const [nameP, only] = spec.split('@');
    const [, name, onlyPart] = /^([^[]+)(?:\[(.+)\])?$/.exec(nameP);
    const p = PASSES[name];
    if (!p) throw new Error(`unknown pass ${name} (needs.js; node shots.js --list)`);
    const on = p.on || ['plain'];
    if (only && !on.includes(only)) throw new Error(`${name} doesn't run on ${only} (needs.js: ${on.join(', ')})`);
    for (const prof of only ? [only] : on) {
      const P = PROFILES[prof];
      if (!P) throw new Error(`${name}: no profile ${prof} (needs.js)`);
      for (const part of ((p.parts && p.parts[prof]) || ['']).filter((x) => !onlyPart || x === onlyPart)) {
        runs.push({
          id: `${name}${part ? `[${part}]` : ''}@${prof}`, pass: name, profile: prof, P,
          needs: [...new Set([...(P.needs || []), ...(p.needs || []), ...(P.boot === false ? [] : ['gocryptfs'])])],
          skips: (p.skips && p.skips[prof]) || [],
          env: { ...(P.passEnv || {}), ...(p.env || {}), ...(part ? { HARNESS_PART: part } : {}) },
          alone: p.alone === true || (Array.isArray(p.alone) && p.alone.includes(part)), // measured alone (scheduler)
        });
      }
    }
  }
  return runs;
}

// --changed REV: the files that differ from REV (committed, staged, in the
// work tree, untracked) → the passes they can reach. A pass's own module
// (and what it requires under passes/) reaches that pass; files nothing in
// the browser can see reach none; anything else reaches every pass.
const UNSEEN = [/^plans\//, /^native\/ios\//, /^website\//, /^\.github\//, /^deploy\//, /^test\//, /_test\.go$/,
  /^hack\/[^/]+\.test\.mjs$/, /^(AGENTS|CLAUDE|ARCHITECTURE|README)\.md$/, /^docs\/changes\//, /^docs\/changelog/];
function changedPasses(rev) {
  const git = (...a) => {
    const r = spawnSync('git', ['-C', REPO, ...a], { encoding: 'utf8' });
    if (r.status !== 0) throw new Error(`git ${a.join(' ')}: ${r.stderr.trim()}`);
    return r.stdout.split('\n').filter(Boolean);
  };
  const files = [...new Set([...git('diff', '--name-only', rev), ...git('ls-files', '--others', '--exclude-standard')])];
  return { files, ...mapChanged(files) };
}
function mapChanged(files) {
  // which pass modules each file under passes/ is required by
  const mods = fs.readdirSync(path.join(H, 'passes')).filter((f) => f.endsWith('.js'));
  const reqs = Object.fromEntries(mods.map((f) => [f, [...fs.readFileSync(path.join(H, 'passes', f), 'utf8').matchAll(/require\('\.\/([\w-]+)'\)/g)].map((m) => m[1] + '.js')]));
  const reaches = (f, seen = new Set()) => { // the modules that load f
    if (seen.has(f)) return seen;
    seen.add(f);
    for (const [m, r] of Object.entries(reqs)) if (r.includes(f)) reaches(m, seen);
    return seen;
  };
  const srcOf = (name) => { // the module a pass's function lives in
    const s = fs.readFileSync(path.join(H, 'shots.js'), 'utf8') + fs.readFileSync(path.join(H, 'passes-more.js'), 'utf8');
    const m = new RegExp(`\\{\\s*${name}\\s*\\}\\s*=\\s*require\\('\\./passes/([\\w-]+)'\\)|${name}\\s*=\\s*require\\('\\./passes/([\\w-]+)'\\)`).exec(s);
    return m ? (m[1] || m[2]) + '.js' : 'shots.js';
  };
  const picked = new Set();
  const why = [];
  for (const f of files) {
    if (UNSEEN.some((re) => re.test(f))) continue;
    const pm = /^hack\/ui-harness\/passes\/([\w-]+\.js)$/.exec(f);
    if (!pm) { why.push(`${f}: every pass`); return { names: [], why, every: true }; }
    const loaders = reaches(pm[1]);
    const hit = Object.keys(PASSES).filter((n) => PASSES[n].all !== false && loaders.has(srcOf(n)));
    hit.forEach((n) => picked.add(n));
    why.push(`${f}: ${hit.join(' ') || 'no pass'}`);
  }
  return { names: [...picked].sort(), why, none: picked.size === 0 };
}

// ---------------------------------------------------------------- timings
const TIMINGS = path.join(H, 'timings.json');
function readJSON(f) { try { return JSON.parse(fs.readFileSync(f, 'utf8')); } catch { return {}; } }

// ------------------------------------------------------------------ needs
const have = (cmd) => spawnSync('sh', ['-c', `command -v ${cmd}`], { stdio: 'ignore' }).status === 0;
const rootfs = () => process.env.ROOTFS || process.env.XBIN_TEST_ROOTFS || path.join(REPO, '.rootfs');
const NEEDS = {
  rootfs: () => fs.existsSync(path.join(rootfs(), 'bin/sh')) ? '' : `no rootfs at ${rootfs()} (make rootfs, or XBIN_TEST_ROOTFS)`,
  userns: () => spawnSync('unshare', ['-Ur', 'true'], { stdio: 'ignore' }).status === 0 ? '' : 'no unprivileged user namespaces (unshare -Ur true fails; hack/dev-setup.sh)',
  gocryptfs: () => {
    const g = process.env.XBIN_GOCRYPTFS;
    if (g) return fs.existsSync(g) ? '' : `XBIN_GOCRYPTFS=${g}: no such file`;
    return fs.existsSync(path.join(REPO, 'bin/gocryptfs')) || have('gocryptfs') ? '' : 'no gocryptfs (make gocryptfs, or XBIN_GOCRYPTFS): the seeded agent tiles would be held';
  },
  sealed: (b) => b.sealed ? '' : `bin/sealed: ${b.sealedErr || 'not built (--no-build)'}`,
  'xbind-sealedfixture': (b) => b.fixture ? '' : `the sealedfixture xbind: ${b.fixtureErr || 'not built (--no-build)'}`,
  'xbind-gitca': (b) => b.gitca ? '' : `the xbin_harness_gitca xbind: ${b.gitcaErr || 'not built (--no-build)'}`,
  'xbind-harnessfixture': (b) => b.hfix ? '' : `the harnessfixture xbind: ${b.hfixErr || 'not built (--no-build)'}`,
  openssl: () => have('openssl') ? '' : 'no openssl: the https git server\'s certificate is made with it',
  zbarimg: () => have('zbarimg') ? '' : 'no zbarimg (zbar): the QR codes would go undecoded',
  ssh: () => have('ssh') && have('ssh-keygen') ? '' : 'no ssh / ssh-keygen (OpenSSH client)',
};

// ------------------------------------------------------- scratch and room
// What a filesystem has for this user: statfs, and the user's quota where
// the filesystem keeps one (tmpfs usrquota: quotactl_fd, through python).
function quota(dir) {
  const py = `import ctypes,os,struct,sys
libc=ctypes.CDLL(None,use_errno=True); fd=os.open(sys.argv[1],os.O_RDONLY|os.O_DIRECTORY); b=ctypes.create_string_buffer(72)
r=libc.syscall(443,fd,ctypes.c_uint((0x800007<<8)|0),os.getuid(),b)
if r!=0: sys.exit(1)
v=struct.unpack("QQQQQQQQI",b.raw[:68]); print(v[0]*1024,v[2],v[3],v[5])`;
  const r = spawnSync('python3', ['-c', py, dir], { encoding: 'utf8', timeout: 5000 });
  if (r.status !== 0) return null;
  const [bhard, bcur, ihard, icur] = r.stdout.trim().split(' ').map(Number);
  return { bytes: bhard ? bhard - bcur : Infinity, inodes: ihard ? ihard - icur : Infinity };
}
function room(dir) {
  let d = dir;
  while (!fs.existsSync(d)) d = path.dirname(d);
  const s = fs.statfsSync(d);
  const q = quota(d) || { bytes: Infinity, inodes: Infinity };
  return { bytes: Math.min(s.bavail * s.bsize, q.bytes), inodes: Math.min(s.ffree, q.inodes) };
}
// one instance's footprint, per profile (measured at each run's end, kept
// in timings.json; these until then)
const FOOT = { plain: { bytes: 0.6 * GIB, inodes: 20000 }, iso: { bytes: 1.5 * GIB, inodes: 90000 } };
const footOf = (prof, t) => (t.foot && t.foot[prof]) || (PROFILES[prof].env.HARNESS_ISOLATE ? FOOT.iso : FOOT.plain);
function pickRoot(want, cand) {
  const ram = ['/dev/shm', `/run/user/${process.getuid()}`, os.tmpdir()].filter((d, i, a) => a.indexOf(d) === i && fs.existsSync(d));
  const fits = (d) => { const r = room(d); return { d, r, n: Math.min(r.bytes / want.bytes, r.inodes / want.inodes) }; };
  const rows = (cand ? [cand] : ram).map(fits).sort((a, b) => b.n - a.n);
  return rows[0];
}

// ------------------------------------------------------------------ ports
// a block of 10: PORT (xbind), +1 ingress, +2 sandbox-terminal's SSH relay,
// +3/+4 a journey's own xbind and its model, +5 sandbox-terminal's backend
// (unisolated), +6 fakeopenai, +7 systemPage's fake MCP (127.0.0.2), +8
// the fake push relay of pushDiag, devices and appPush (fakerelay.js; the
// harness xbind's XBIN_PUSH_RELAY)
const LEASES = `/tmp/xbindtest-ports-${process.getuid()}`;
function portRange() {
  const m = /^(\d+)-(\d+)$/.exec(process.env.HARNESS_PORTS || '22000-22999');
  if (!m) throw new Error('HARNESS_PORTS: lo-hi');
  return [Number(m[1]), Number(m[2])];
}
const AVOID = new Set((process.env.HARNESS_PORTS_AVOID || '').split(',').filter(Boolean).map(Number));
const bindable = (port, host) => new Promise((res) => {
  const s = net.createServer();
  s.once('error', () => res(false));
  s.listen(port, host, () => s.close(() => res(true)));
});
let nextBase = 0;
// A HARNESS_PORTS range inside the kernel's ephemeral one
// (/proc/sys/net/ipv4/ip_local_port_range, 32768–60999 by default) shares
// its ports with every outgoing connection on the machine: at a given
// moment each block may hold one of them, so the lease waits for a free
// block (LEASE_WAIT) rather than failing the run at once, and a port taken
// between the check and xbind's bind costs a boot, not the run (runOne).
const LEASE_WAIT = 120000;
async function leaseBlock() {
  for (const until = Date.now() + LEASE_WAIT; ;) {
    const got = await leaseOnce();
    if (got) return got;
    if (Date.now() >= until) {
      const [lo, hi] = portRange();
      throw new Error(`no free block of 10 ports in ${lo}-${hi} (HARNESS_PORTS) for ${LEASE_WAIT / 1000}s`);
    }
    await sleep(500);
  }
}
// A lock holder (a port lease, an isolated slot, the build lock) is a child
// that holds its locks until its stdin closes. holder() knows it; letGo()
// closes its stdin; holdersGone() lets every one go and waits until each
// has ended — the run ends only then, so nothing of it is alive after it. A
// holder let go and not waited for outlived the runner by a moment, and a
// caller that looks at once (`make prepush`: "left processes running") saw
// it (2026-12-21).
const holders = new Map(); // child → its exit
function holder(h) {
  const gone = new Promise((res) => h.once('exit', res));
  holders.set(h, gone);
  gone.then(() => holders.delete(h));
  return h;
}
function letGo(h) { try { h.stdin.end(); } catch { /* ended */ } }
async function holdersGone() {
  const all = [...holders];
  for (const [h] of all) letGo(h);
  await Promise.all(all.map(([, gone]) => gone));
}
// lostPort: the instance in dir lost a port of its block to someone else
// before binding it (xbind's or fakeopenai's log of this boot says so).
const lostPort = (dir) => ['xbind.log', 'fakeopenai.log'].some((f) => {
  try { return /bind: address already in use/.test(fs.readFileSync(path.join(dir, f), 'utf8')); } catch { return false; }
});
async function leaseOnce() {
  const [lo, hi] = portRange();
  const span = Math.floor((hi - lo + 1) / 10);
  fs.mkdirSync(LEASES, { recursive: true, mode: 0o700 });
  for (let k = 0; k < span; k++) {
    const base = lo + ((nextBase + k) % span) * 10;
    const ports = Array.from({ length: 10 }, (_, i) => base + i);
    if (ports.some((p) => AVOID.has(p))) continue;
    // one holder for the ten locks: a shell that takes them, says so, and
    // holds them until its stdin closes (this process ends or lets go)
    const script = ports.map((p, i) => `exec ${i + 3}>>"${LEASES}/${p}.lock" && flock -n ${i + 3} || exit 75`).join('\n') + '\necho held\nexec cat >/dev/null';
    const h = holder(spawn('bash', ['-c', script], { stdio: ['pipe', 'pipe', 'ignore'] }));
    const ok = await new Promise((res) => {
      h.stdout.once('data', (d) => res(String(d).includes('held')));
      h.once('exit', () => res(false));
    });
    if (!ok) { h.kill(); continue; }
    const free = (await Promise.all(ports.map((p) => bindable(p, '127.0.0.1')))).every(Boolean) && await bindable(base + 7, '127.0.0.2');
    if (!free) { letGo(h); continue; }
    nextBase = (nextBase + k + 1) % span;
    return { base, release: () => letGo(h) };
  }
  return null;
}

// ------------------------------------------------------------- processes
const children = new Set();
function run(cmd, args, { env, cwd = REPO, log, timeout = 0 } = {}) {
  return new Promise((resolve) => {
    const out = log ? fs.openSync(log, 'a') : 'ignore';
    const p = spawn(cmd, args, { env, cwd, stdio: ['ignore', out, out], detached: true });
    children.add(p);
    let timedOut = false, timer = null;
    if (timeout) timer = setTimeout(() => { timedOut = true; killGroup(p.pid); }, timeout);
    p.on('exit', (code, signal) => {
      clearTimeout(timer); children.delete(p);
      if (log) fs.closeSync(out);
      resolve({ code, signal, timedOut });
    });
    p.on('error', (e) => { clearTimeout(timer); children.delete(p); resolve({ code: -1, error: e.message }); });
  });
}
function killGroup(pid) {
  try { process.kill(-pid, 'SIGTERM'); } catch { /* gone */ }
  setTimeout(() => { try { process.kill(-pid, 'SIGKILL'); } catch { /* gone */ } }, 10000).unref();
}
// this user's processes that name dir (command line, working directory or
// environment): what an instance left running after its stop
function leftIn(dir) {
  const me = String(process.getuid()), hits = [];
  for (const pid of fs.readdirSync('/proc').filter((p) => /^\d+$/.test(p))) {
    if (Number(pid) === process.pid) continue;
    try {
      if (!fs.readFileSync(`/proc/${pid}/status`, 'utf8').includes(`\nUid:\t${me}\t`)) continue;
      const cmd = fs.readFileSync(`/proc/${pid}/cmdline`, 'utf8').replace(/\0/g, ' ');
      let cwd = ''; try { cwd = fs.readlinkSync(`/proc/${pid}/cwd`); } catch { /* */ }
      let envs = ''; try { envs = fs.readFileSync(`/proc/${pid}/environ`, 'utf8'); } catch { /* */ }
      if (cmd.includes(dir + '/') || cwd === dir || cwd.startsWith(dir + '/') || envs.includes(`=${dir}\0`) || envs.includes(`=${dir}/`)) hits.push({ pid: Number(pid), cmd: cmd.slice(0, 160) });
    } catch { /* gone */ }
  }
  return hits;
}
const mountsIn = (dir) => fs.readFileSync('/proc/self/mounts', 'utf8').split('\n').map((l) => l.split(' ')[1] || '')
  .map((m) => m.replace(/\\040/g, ' ')).filter((m) => m === dir || m.startsWith(dir + '/'));
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
// removeTree(dir): '' once dir is gone, else why not. A tile sandbox leaves
// directories without the owner's write or search bit (fuse-overlayfs'
// work/work): given back first, as `rm -rf` alone can't enter them.
function removeTree(dir) {
  spawnSync('chmod', ['-R', 'u+rwX', dir], { stdio: 'ignore' });
  try { fs.rmSync(dir, { recursive: true, force: true }); return ''; } catch (e) { return e.message; }
}
const SCRATCH_FULL = /no space left on device|disk quota exceeded|ENOSPC|EDQUOT/i;

// ------------------------------------------------------------- the builds
async function builds(runs, o, runDir) {
  const b = { sealed: false, fixture: false, gitca: false, hfix: false };
  const any = (pred) => runs.some(pred);
  const iso = any((r) => r.P.env.HARNESS_ISOLATE);
  const fixture = any((r) => r.needs.includes('xbind-sealedfixture'));
  const gitca = any((r) => r.needs.includes('xbind-gitca'));
  const hfix = any((r) => r.needs.includes('xbind-harnessfixture'));
  const sealed = any((r) => r.needs.includes('sealed'));
  if (!o.build) {
    b.sealed = fs.existsSync(path.join(REPO, 'bin/sealed/sealed.json'));
    b.fixture = fs.existsSync(path.join(REPO, 'bin/harness/sealedfixture/xbind'));
    b.gitca = fs.existsSync(path.join(REPO, 'bin/harness/xbin_harness_gitca/xbind'));
    b.hfix = fs.existsSync(path.join(REPO, 'bin/harness/harnessfixture/xbind')) && fs.existsSync(path.join(REPO, 'bin/harness/harnessfixture/fakeacp'));
    return b;
  }
  const cg0 = { CGO_ENABLED: '0' };
  const list = [
    ['xbind', ['build', '-o', 'bin/xbind', './cmd/xbind']],
    ['bx', ['build', '-o', 'bin/bx', './cmd/bx'], cg0],
    ['fakeacp', ['build', '-o', 'bin/fakeacp', './hack/fakeacp']],
    ['fakeopenai', ['build', '-o', 'bin/fakeopenai', './hack/fakeopenai']],
    ['fakeiroh', ['build', '-o', 'bin/fakeiroh', './hack/fakeiroh'], cg0],
    ['tunnelpair', ['build', '-o', 'bin/tunnelpair', './hack/tunnelpair']],
  ];
  if (iso) list.push(['xbin-vmagent', ['build', '-o', 'bin/xbin-vmagent', './cmd/xbin-vmagent'], cg0]);
  if (fixture) list.push(['xbind-sealedfixture', ['build', '-tags', 'sealedfixture', '-o', 'bin/harness/sealedfixture/xbind', './cmd/xbind']]);
  if (gitca) list.push(['xbind-gitca', ['build', '-tags', 'xbin_harness_gitca', '-o', 'bin/harness/xbin_harness_gitca/xbind', './cmd/xbind']]);
  // the coding agents' fixture harness (D339): its xbind, and the scripted agent its release holds — static, it runs in the sandboxes' root
  if (hfix) list.push(['xbind-harnessfixture', ['build', '-tags', 'harnessfixture', '-o', 'bin/harness/harnessfixture/xbind', './cmd/xbind']],
    ['harnessfixture-fakeacp', ['build', '-o', 'bin/harness/harnessfixture/fakeacp', './hack/fakeacp'], cg0]);
  if (sealed) list.push(['sealed', ['run', './cmd/xbind', 'sealed-build', '--tiles', '--out', 'bin/sealed', '--sdk', 'sdk', '--os', '', '--arch', ''], cg0]);
  // one build at a time per checkout: a second run beside this one waits
  // here rather than writing bin/ under this one's feet
  // (bin/ first: a fresh checkout has none, and flock can't open its lock file there — it exited and the run with it, silently)
  fs.mkdirSync(path.join(REPO, 'bin'), { recursive: true });
  const lock = holder(spawn('flock', [path.join(REPO, 'bin', '.ui-harness-build.lock'), '-c', 'echo held; exec cat >/dev/null'], { stdio: ['pipe', 'pipe', 'ignore'] }));
  await new Promise((res) => lock.stdout.once('data', res));
  const t = Date.now();
  const env = { ...process.env };
  delete env.GOOS; delete env.GOARCH;
  const results = await Promise.all(list.map(async ([name, args, extra]) => {
    const log = path.join(runDir, `build-${name}.log`);
    const r = await run('go', args, { env: { ...env, ...(extra || {}) }, log, timeout: 600000 });
    return { name, ok: r.code === 0, log };
  }));
  letGo(lock);
  const failed = results.filter((r) => !r.ok);
  for (const f of failed) say(`build ${f.name} failed:\n${fs.readFileSync(f.log, 'utf8').trim().split('\n').slice(-15).join('\n')}`);
  b.sealed = sealed && !failed.some((f) => f.name === 'sealed');
  b.sealedErr = sealed && !b.sealed ? 'its build failed (above)' : '';
  b.fixture = fixture && !failed.some((f) => f.name === 'xbind-sealedfixture');
  b.fixtureErr = fixture && !b.fixture ? 'its build failed (above)' : '';
  b.gitca = gitca && !failed.some((f) => f.name === 'xbind-gitca');
  b.gitcaErr = gitca && !b.gitca ? 'its build failed (above)' : '';
  b.hfix = hfix && !failed.some((f) => f.name === 'xbind-harnessfixture' || f.name === 'harnessfixture-fakeacp');
  b.hfixErr = hfix && !b.hfix ? 'its build failed (above)' : '';
  if (failed.some((f) => !['sealed', 'xbind-sealedfixture', 'xbind-gitca', 'xbind-harnessfixture', 'harnessfixture-fakeacp'].includes(f.name))) throw new Error('a harness binary did not build (above)');
  say(`built ${list.map((l) => l[0]).join(', ')} in ${secs(Date.now() - t)}s`);
  return b;
}

// ---------------------------------------------------------------- one run
function checks(out) { // the checker files' PASS / FAIL / SKIP lines (lib.js checker)
  const n = { PASS: 0, FAIL: 0, SKIP: 0 };
  let files = [];
  try { files = fs.readdirSync(out).filter((f) => f.endsWith('.txt')); } catch { return n; }
  for (const f of files) {
    const lines = fs.readFileSync(path.join(out, f), 'utf8').split('\n').filter(Boolean);
    if (!lines.length || !lines.every((l) => /^(PASS|FAIL|SKIP) /.test(l))) continue;
    for (const l of lines) n[l.slice(0, 4)]++;
  }
  return n;
}
// what a person may set for every run (the rest of HARNESS_* is the
// profile's to set: a shell's HARNESS_ISOLATE must not turn plain runs into
// isolated ones)
const KEEP_ENV = ['HARNESS_LOG_TIME', 'HARNESS_TRACE_TERM', 'HARNESS_HOST_NET', 'HARNESS_OLD_SCAFFOLD', 'HARNESS_IROH', 'HARNESS_LAYOUT_AUDIT'];
function baseEnv() {
  const env = { ...process.env };
  for (const k of Object.keys(env)) {
    if (KEEP_ENV.includes(k)) continue;
    if (/^(HARNESS_|JOURNEY_|QUIETNET_)/.test(k) || ['PORT', 'WS', 'URL', 'OUT', 'TOKEN', 'TILE_ASSETS', 'ISOLATE', 'ROOTFS',
      'FAKEOPENAI_ADDR', 'INGRESS_ADDR', 'SBXTERM_SSH_ADDR', 'SBXTERM_PORT', 'MCP_FAKE_PORT', 'LLM_HOST_FILE'].includes(k)) delete env[k];
  }
  return env;
}
// gate: the scheduler's (scheduler below) for a run measured alone — its boot and its measured part (the pass, its stop and
// cleanup) wait for their turn; null for the others
async function runOne(r, ctx, gate = null) {
  const res = { id: r.id, verdict: 'PASS', reason: '', boot: 0, pass: 0, checks: { PASS: 0, FAIL: 0, SKIP: 0 }, skips: [], alone: !!r.alone };
  const gated = r.alone && gate;
  let turn = false;
  const dir = path.join(ctx.runDir, r.id.replace(/[^\w@.-]/g, '_'));
  const fail = (verdict, reason) => { if (res.verdict === 'PASS') { res.verdict = verdict; res.reason = reason; } };
  let lease = await leaseBlock();
  fs.mkdirSync(path.join(dir, 'tmp'), { recursive: true });
  const envOf = (P) => {
    const e = {
      ...ctx.env, ...r.P.env, ...r.env,
      PORT: String(P), HARNESS_DIR: dir, TMPDIR: path.join(dir, 'tmp'), HARNESS_NO_BUILD: '1', HARNESS_GOCACHE: ctx.gocache,
      FAKEOPENAI_ADDR: `127.0.0.1:${P + 6}`, MCP_FAKE_PORT: String(P + 7),
    };
    // (run.sh builds nothing here: the profile's tags name all.js's build)
    if (r.P.env.HARNESS_GO_TAGS) e.HARNESS_XBIND = path.join(REPO, 'bin/harness', r.P.env.HARNESS_GO_TAGS, 'xbind');
    return e;
  };
  let env = envOf(lease.base);
  const log = path.join(dir, 'run.log');
  const scan = () => { // what the run's logs say of scratch
    for (const f of [log, path.join(dir, 'xbind.log'), path.join(dir, 'out/shots.log'), path.join(dir, 'out/seed.log')]) {
      try { if (SCRATCH_FULL.test(fs.readFileSync(f, 'utf8'))) return true; } catch { /* */ }
    }
    return false;
  };
  try {
    if (r.P.boot !== false) {
      if (gated) await gate.boot();
      const t = Date.now();
      let b;
      try {
        for (let attempt = 1; ; attempt++) {
          b = await run(RUN_SH, ['--boot'], { env, log, timeout: 300000 });
          // a port of the block taken between the lease's check and its bind
          // (leaseBlock): stop, another block, a fresh boot — as xbindtest
          // does for its daemons
          if (attempt >= 4 || !lostPort(dir)) break;
          const was = lease.base;
          await run(RUN_SH, ['--stop'], { env, log, timeout: 60000 });
          lease.release();
          lease = await leaseBlock();
          env = envOf(lease.base);
          fs.appendFileSync(log, `[all] boot ${attempt}: a port of ${was}-${was + 9} was taken before the instance bound it: booting again on ${lease.base}-${lease.base + 9}\n`);
        }
      } finally { if (gated) gate.booted(); }
      res.boot = (Date.now() - t) / 1000;
      if (b.code !== 0) {
        const tail = fs.readFileSync(log, 'utf8').trim().split('\n').slice(-6).join(' | ');
        fail('FAIL', `boot: ${b.timedOut ? 'timed out' : 'exit ' + b.code}: ${tail}`);
      }
    }
    if (res.verdict === 'PASS' && gated && !(turn = await gate.turn())) fail('NOT RUN', 'interrupted');
    if (res.verdict === 'PASS') {
      const t = Date.now();
      const s = await run(RUN_SH, ['--shots', r.pass], { env, log, timeout: ctx.timeoutFor(r) });
      res.pass = (Date.now() - t) / 1000;
      const shots = (() => { try { return fs.readFileSync(path.join(dir, 'out/shots.log'), 'utf8'); } catch { return ''; } })();
      res.checks = checks(path.join(dir, 'out'));
      for (const m of shots.matchAll(/^\[shots\] SKIP (.*)$/gm)) res.skips.push(m[1]);
      if (s.timedOut) fail('FAIL', `timed out after ${secs(ctx.timeoutFor(r))}s`);
      else if (s.code !== 0) {
        const err = /shots failed: ([\s\S]*)$/.exec(shots);
        fail('FAIL', (err ? err[1] : fs.readFileSync(log, 'utf8')).trim().split('\n').slice(0, 6).join(' | ').slice(0, 900));
      }
      const odd = res.skips.filter((s) => !r.skips.some((re) => re.test(s)));
      if (odd.length) fail('FAIL', `SKIP not expected here (needs.js): ${odd.join(' ‖ ')}`);
    }
  } finally {
    await run(RUN_SH, ['--stop'], { env, log, timeout: 60000 });
    // nothing of the instance may outlive its stop: wait for the stragglers
    // a moment (a backend's own shutdown), then end them and say so
    let left = leftIn(dir), mounts = mountsIn(dir);
    for (let i = 0; i < 40 && (left.length || mounts.length); i++) { await sleep(250); left = leftIn(dir); mounts = mountsIn(dir); }
    if (left.length || mounts.length) {
      fail('FAIL', `left behind after its stop: ${left.map((l) => `${l.pid} ${l.cmd}`).join('; ')} ${mounts.join(' ')}`.trim());
      for (const l of left) { try { process.kill(l.pid, 'SIGKILL'); } catch { /* */ } }
      for (const m of mountsIn(dir).reverse()) spawnSync('fusermount3', ['-uz', m]);
    }
    lease.release();
    if (res.verdict !== 'PASS' && scan()) { res.verdict = 'SCRATCH'; res.reason = `scratch full at ${ctx.root} (ENOSPC/EDQUOT in the logs): ${res.reason}`; }
    // the footprint, for sizing the next run
    const du = spawnSync('du', ['-s', '--inodes', dir], { encoding: 'utf8' });
    const du2 = spawnSync('du', ['-sb', dir], { encoding: 'utf8' });
    res.foot = { inodes: parseInt(du.stdout, 10) || 0, bytes: parseInt(du2.stdout, 10) || 0 };
    // a green run's tree goes at once; its log stays beside the summary
    try { fs.copyFileSync(log, path.join(ctx.runDir, 'logs', `${path.basename(dir)}.log`)); } catch { /* */ }
    try { fs.copyFileSync(path.join(dir, 'out/shots.log'), path.join(ctx.runDir, 'logs', `${path.basename(dir)}.shots.log`)); } catch { /* */ }
    // …and what the layout audit wrote down (HARNESS_LAYOUT_AUDIT, audit.js), where audit-diff.js reads it
    try { fs.copyFileSync(path.join(dir, 'out/layout-audit.jsonl'), path.join(ctx.runDir, 'logs', `${path.basename(dir)}.layout-audit.jsonl`)); } catch { /* none: the audit is off */ }
    // …and a run measured alone keeps its checks: their PASS lines carry the budgets' numbers (a first frame's
    // ms against its ≤), what a budget's margin is read from (hack/prepush.sh's runs compare them)
    if (r.alone) {
      let txt = [];
      try { txt = fs.readdirSync(path.join(dir, 'out')).filter((f) => f.endsWith('.txt')); } catch { /* no out/ */ }
      for (const f of txt) try { fs.copyFileSync(path.join(dir, 'out', f), path.join(ctx.runDir, 'logs', `${path.basename(dir)}.${f}`)); } catch { /* */ }
    }
    if (res.verdict === 'PASS' && !ctx.keep && !mountsIn(dir).length) {
      const why = removeTree(dir);
      if (why) { res.dir = dir; res.note = `its tree stays: ${why}`; }
    } else res.dir = dir;
    if (turn) gate.done();
  }
  return res;
}

// ------------------------------------------------------------- scheduling
// scheduler(todo, o): the runs on o.n workers in the order given (longest
// first); an isolated one only while fewer than o.iso are, and with a slot
// of the machine's (o.isoSlot() → its release).
// The ALONE runs (needs.js alone: they assert a wall-clock budget) measure
// on a machine that is theirs. They are taken last, once no other run waits
// to start: each boots in the parallel phase's tail (never while another
// is measured), and its measured part — between its gate's turn() and
// done(): the pass, its stop and its cleanup — begins only once every other
// run is done and no instance boots, one at a time.
// o.exec(r, gate) → r's result; it calls gate.boot() / booted() around its
// boot and turn() (false: stopped) / done() around its measured part, and a
// gate it leaves held is let go when it returns. o.onDone(r, res) as each
// ends; o.onAlone(k) as the quiet phase begins. → {run() → the quiet
// phase's ms, stop()}.
function scheduler(todo, { n, iso = Infinity, isoSlot = async () => () => {}, exec, onDone = () => {}, onAlone = () => {} }) {
  const isoRun = (r) => !!(r.P && r.P.env && r.P.env.HARNESS_ISOLATE);
  const Q = { loud: todo.filter((r) => !r.alone).length, alone: todo.filter((r) => r.alone).length, booting: 0, held: null, t0: 0, t1: 0 };
  let stopping = false, isoNow = 0, waits = [];
  const wake = () => { const w = waits; waits = []; for (const f of w) f(); };
  const until = async (ok) => { while (!ok()) await new Promise((res) => waits.push(res)); };
  // the next run a worker may start: one measured alone only once no other is left to start
  const next = () => {
    const loudLeft = todo.some((r) => !r.alone);
    const i = todo.findIndex((r) => (!r.alone || !loudLeft) && (!isoRun(r) || isoNow < iso));
    return i < 0 ? null : todo.splice(i, 1)[0];
  };
  // (each wait takes what it waited for in the same step that saw it free: two woken at once never both get it)
  const gateOf = (r) => {
    let booting = false, holds = false;
    return {
      async boot() { await until(() => { if (stopping) return true; if (Q.held) return false; booting = true; Q.booting++; return true; }); },
      booted() { if (booting) { booting = false; Q.booting--; wake(); } },
      async turn() {
        await until(() => { if (stopping) return true; if (Q.loud || Q.booting || Q.held) return false; holds = true; Q.held = r.id; return true; });
        if (!holds) return false;
        if (!Q.t0) { Q.t0 = Date.now(); onAlone(Q.alone); }
        return true;
      },
      done() { if (holds) { holds = false; Q.held = null; Q.t1 = Date.now(); wake(); } },
      release() { this.booted(); this.done(); },
    };
  };
  const failed = (r, e) => ({ id: r.id, verdict: 'FAIL', reason: `runner: ${e.message}`, boot: 0, pass: 0, checks: { PASS: 0, FAIL: 0, SKIP: 0 }, skips: [], alone: !!r.alone });
  const worker = async () => {
    while (todo.length && !stopping) {
      const r = next();
      if (!r) { await new Promise((res) => waits.push(res)); continue; } // (every isolated slot taken: one ends)
      if (isoRun(r)) isoNow++;
      const free = isoRun(r) ? await isoSlot() : () => {};
      const gate = gateOf(r);
      const res = await Promise.resolve().then(() => exec(r, gate)).finally(free).catch((e) => failed(r, e));
      gate.release();
      if (isoRun(r)) isoNow--;
      if (!r.alone) Q.loud--;
      onDone(r, res);
      wake();
    }
  };
  return {
    async run() { await Promise.all(Array.from({ length: Math.max(1, n) }, worker)); return Q.t0 ? Q.t1 - Q.t0 : 0; },
    stop() { stopping = true; wake(); },
  };
}

// ------------------------------------------------------------------- main
async function main() {
  const o = parseArgs(process.argv.slice(2));
  devMk();
  let names = o.names;
  if (o.mode === '--changed') {
    const c = changedPasses(o.rev);
    for (const w of c.why) say(w);
    if (c.none) { say(`nothing since ${o.rev} reaches a pass (${c.files.length} file(s) changed)`); return 0; }
    names = c.names;
  }
  let runs = runsOf(names);
  // --repeat N: each run N times over, side by side (hunting a flake under load)
  if (o.repeat > 1) runs = runs.flatMap((r) => Array.from({ length: o.repeat }, (_, k) => ({ ...r, id: `${r.id}#${k + 1}`, key: r.id })));
  const timings = readJSON(TIMINGS);
  let local = {};
  const expect = (r) => (local.runs && local.runs[r.key || r.id]) || (timings.runs && timings.runs[r.key || r.id]) || 60;
  if (o.mode === '--list-runs') {
    for (const r of runs) console.log(`${r.id.padEnd(34)} ~${String(Math.round(expect(r))).padStart(3)}s  needs ${r.needs.join(', ') || '-'}${r.skips.length ? `  expects ${r.skips.length} SKIP(s)` : ''}${r.alone ? '  alone: measures time' : ''}`);
    console.log(`${runs.length} run(s)`);
    return 0;
  }
  // the machine: N instances at once, from its cores, its memory and the
  // scratch room — each instance is an xbind, its backends and a Chromium
  const cores = os.availableParallelism ? os.availableParallelism() : os.cpus().length;
  const avail = os.freemem();
  const want = runs.reduce((m, r) => { const f = footOf(r.profile, timings); return { bytes: Math.max(m.bytes, f.bytes), inodes: Math.max(m.inodes, f.inodes) }; }, { bytes: 0, inodes: 0 });
  const pick = pickRoot(want, o.root);
  const root = pick.d === o.root ? o.root : path.join(pick.d, `xbin-ui-harness-${process.getuid()}`);
  local = readJSON(path.join(root, 'timings.json')); // this machine's last run: the order, the timeouts
  const [plo, phi] = portRange();
  // a sixth of the cores: at 48 at once on 192 the focus and drag passes
  // (reloadFocus, contextCopy, docMode) started failing on a starved
  // Chromium; 32 held
  const byMachine = Math.max(1, Math.min(Math.floor(cores / 6), Math.floor(avail / (3 * GIB))));
  const byScratch = Math.floor(pick.n * 0.8);
  let n = o.jobs || Math.min(byMachine, 48);
  n = Math.min(n, runs.length, Math.floor((phi - plo + 1) / 10));
  if (byScratch < 1) {
    say(`scratch full: ${pick.d} has ${(pick.r.bytes / GIB).toFixed(1)} GiB and ${pick.r.inodes} inodes for this user; one instance wants ${(want.bytes / GIB).toFixed(1)} GiB and ${want.inodes} (HARNESS_ROOT / --root to choose another)`);
    return 2;
  }
  if (n > byScratch) { say(`scratch at ${pick.d} holds ${byScratch} instance(s) at once (${(pick.r.bytes / GIB).toFixed(0)} GiB, ${pick.r.inodes} inodes free for this user): -j ${n} → ${byScratch}`); n = byScratch; }
  const runDir = path.join(root, `run-${new Date().toISOString().replace(/[:.]/g, '-')}-${process.pid}`);
  fs.mkdirSync(path.join(runDir, 'logs'), { recursive: true });
  // (the runs that assert a wall-clock budget: last, alone — scheduler)
  const alone = runs.filter((r) => r.alone).map((r) => r.id);
  say(`${runs.length} run(s), ${n} at once (isolated: at most ${Math.max(1, o.isoJobs || Number(process.env.HARNESS_ISO_JOBS) || 8)}; ${cores} cores, ${(avail / GIB).toFixed(0)} GiB free memory)${alone.length ? `, then ${alone.length} alone, measuring time (${alone.join(', ')})` : ''} in ${runDir}`);

  // what each run needs, met or said why not
  const b = await builds(runs, o, runDir);
  const results = [];
  const todo = [];
  for (const r of runs) {
    const why = r.needs.map((k) => NEEDS[k] ? NEEDS[k](b, root) : `unknown need ${k} (all.js NEEDS)`).filter(Boolean);
    if (why.length) results.push({ id: r.id, verdict: 'NOT RUN', reason: why.join('; '), boot: 0, pass: 0, checks: { PASS: 0, FAIL: 0, SKIP: 0 }, skips: [] });
    else todo.push(r);
  }
  // the shared Go build cache (run.sh HARNESS_GOCACHE), beside the runs: a
  // hard link needs one filesystem
  const gocache = path.join(root, 'gocache');
  fs.mkdirSync(gocache, { recursive: true });
  const ctx = {
    root, runDir, gocache, keep: o.keep, env: baseEnv(),
    timeoutFor: (r) => (o.timeout ? o.timeout : Math.min(900, Math.max(180, expect(r) * 4))) * 1000,
  };
  // longest first: the slowest runs start at once, the short ones fill in
  todo.sort((a, b) => expect(b) - expect(a));
  let stopping = false, sched = null;
  const onSignal = (sig) => {
    if (stopping) return;
    stopping = true;
    say(`${sig}: stopping the runs in flight`);
    if (sched) sched.stop();
    for (const p of children) killGroup(p.pid);
  };
  process.on('SIGINT', onSignal);
  process.on('SIGTERM', onSignal);
  // Isolated instances (and the passes that boot their own, isolated) at
  // most ISO at once: an isolated boot's sandbox launches serialise
  // machine-wide (over fuse-overlayfs, ~40 a second), so past that they only
  // queue — measured here: a boot 14 s alone, 22 s with 8 at once, 56 s
  // with 19. The unisolated runs take the cores meanwhile.
  // The ISO slots are the machine's, not this run's: a second --all beside
  // this one shares them (lock files, held as the port leases are), or the
  // two together boot twice as many and the journeys' own xbinds time out.
  const ISO = Math.max(1, o.isoJobs || Number(process.env.HARNESS_ISO_JOBS) || 8);
  const isoSlot = async () => {
    const dir = path.join(LEASES, 'ui-harness-isolated');
    fs.mkdirSync(dir, { recursive: true, mode: 0o700 });
    for (;;) {
      for (let k = 0; k < ISO; k++) {
        const h = holder(spawn('bash', ['-c', `exec 3>>"${dir}/${k}.lock" && flock -n 3 || exit 75\necho held\nexec cat >/dev/null`], { stdio: ['pipe', 'pipe', 'ignore'] }));
        const ok = await new Promise((res) => { h.stdout.once('data', (d) => res(String(d).includes('held'))); h.once('exit', () => res(false)); });
        if (ok) return () => letGo(h);
      }
      await sleep(500);
    }
  };
  let done = 0;
  sched = scheduler(todo, {
    n, iso: ISO, isoSlot,
    exec: (r, gate) => runOne(r, ctx, gate),
    onAlone: (k) => say(`alone: the parallel phase is over — ${k} run(s) that measure time (needs.js alone), one at a time, nothing else of the harness running`),
    onDone: (r, res) => {
      results.push(res);
      done++;
      say(`${res.verdict.padEnd(7)} ${r.id.padEnd(32)} ${secs(res.pass * 1000).padStart(6)}s  (boot ${secs(res.boot * 1000)}s)${r.alone ? '  alone' : ''}  [${done}/${runs.length}]${res.verdict === 'PASS' ? '' : '  ' + res.reason.slice(0, 300)}`);
    },
  });
  const aloneMs = await sched.run();
  for (const r of todo) results.push({ id: r.id, verdict: 'NOT RUN', reason: 'interrupted', boot: 0, pass: 0, checks: { PASS: 0, FAIL: 0, SKIP: 0 }, skips: [] });

  // the summary: every run, then the totals
  const wall = (Date.now() - t0) / 1000;
  const order = { 'NOT RUN': 0, SCRATCH: 1, FAIL: 2, PASS: 3 };
  results.sort((a, b) => order[a.verdict] - order[b.verdict] || b.pass - a.pass);
  const lines = results.map((x) => `${x.verdict.padEnd(7)} ${x.id.padEnd(32)} ${String(x.checks.PASS).padStart(4)} pass ${String(x.checks.FAIL).padStart(2)} fail ${String(x.checks.SKIP).padStart(2)} skip  ${secs(x.pass * 1000).padStart(6)}s  boot ${secs(x.boot * 1000).padStart(5)}s${x.alone ? '  alone' : ''}${x.verdict === 'PASS' ? (x.note ? `\n        ${x.note}` : '') : `\n        ${x.reason}${x.dir ? `\n        kept: ${x.dir}` : ''}`}`);
  const count = (v) => results.filter((x) => x.verdict === v).length;
  const bad = results.length - count('PASS');
  const total = `${results.length} run(s): ${count('PASS')} PASS, ${count('FAIL')} FAIL, ${count('NOT RUN')} NOT RUN${count('SCRATCH') ? `, ${count('SCRATCH')} SCRATCH FULL` : ''} — ${secs(wall * 1000)}s wall, ${n} at once${alone.length ? `, then ${alone.length} alone (${secs(aloneMs)}s)` : ''}; checks: ${results.reduce((s, x) => s + x.checks.PASS, 0)} PASS, ${results.reduce((s, x) => s + x.checks.FAIL, 0)} FAIL, ${results.reduce((s, x) => s + x.checks.SKIP, 0)} SKIP`;
  const summary = `${lines.join('\n')}\n\n${total}\n`;
  fs.writeFileSync(path.join(runDir, 'summary.txt'), summary);
  console.log(`\n${summary}summary: ${path.join(runDir, 'summary.txt')}`);

  // what this run measured: next run's order, timeouts and footprint
  const rec = readJSON(path.join(root, 'timings.json'));
  rec.runs = rec.runs || {}; rec.foot = rec.foot || {};
  for (const x of results) {
    if (x.verdict !== 'PASS') continue;
    const id = x.id.replace(/#\d+$/, '');
    rec.runs[id] = Math.round((x.pass + x.boot) * 10) / 10;
    const prof = id.split('@').pop();
    if (x.foot && x.foot.bytes) {
      const f = rec.foot[prof] || { bytes: 0, inodes: 0 };
      rec.foot[prof] = { bytes: Math.max(f.bytes, x.foot.bytes), inodes: Math.max(f.inodes, x.foot.inodes) };
    }
  }
  fs.writeFileSync(path.join(root, 'timings.json'), JSON.stringify(rec, null, 1) + '\n');
  if (o.writeTimings) {
    const keep = { runs: Object.fromEntries(Object.entries(rec.runs).sort()), foot: rec.foot };
    fs.writeFileSync(TIMINGS, JSON.stringify(keep, null, 1) + '\n');
    say(`wrote ${TIMINGS}`);
  }
  return bad ? 1 : 0;
}

if (require.main === module) {
  // (the holders first: holdersGone)
  main().then((code) => code, (e) => { console.error(`all.js: ${e.message}`); return 2; }).then(async (code) => { await holdersGone(); process.exit(code); });
}
module.exports = { runsOf, changedPasses, mapChanged, parseArgs, scheduler, NEEDS, holder, letGo, holdersGone };
