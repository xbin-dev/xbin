// hack/prepush.test.mjs — hack/prepush.sh's scheduler (make prepush), run by
// `make js-test` (part of `make check`): node's built-in runner plus bash,
// git and setsid — no go, no docker, nothing of the real set runs. Each test
// gets a throwaway git repo holding the real script and a table of FAKE
// steps (PREPUSH_TABLE): `ev`, which writes its start (with the CPUs it was
// given) and end to an event log, can hold until another step has started
// (bounded: a hold that times out fails the step and says so) and can fail;
// a fake taskset on PATH logs each pinning and execs the step; the machine
// is a fake topology (PREPUSH_SYS, PREPUSH_CPUS: 16 CPUs, cpu i and i+8 one
// core). Covered: two quiet steps never at once and a step not marked
// beside-quiet never beside one, while a beside-quiet pair step does run
// beside a quiet one (the hold proves it); the pairs (first threads of two
// cores, their siblings off everyone's list) never shared and the rest
// pinned off them; a named exclusion; a failing step reported, every other
// step still run, the exit status 1 and results.txt; --serial one at a time
// with the two-core steps on the first pair; --list, --only, an unknown
// step; a dirty tree refused unless --dirty; --failed refused on the same
// unchanged commit and, after a fix, running only what failed; what a step
// leaves running stopped and said; a step that stands still stopped, listed
// and failed, one that writes or uses its CPU left alone; SIGTERM stopping
// every step's session (exit 130); too few CPUs for the pairs; the real
// table's steps.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { execFileSync, spawn, spawnSync } from 'node:child_process';
import { mkdtempSync, readFileSync, writeFileSync, existsSync, mkdirSync, rmSync, copyFileSync, chmodSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const repo = join(dirname(fileURLToPath(import.meta.url)), '..');
const script = join(repo, 'hack/prepush.sh');
const root = mkdtempSync(join(tmpdir(), 'xbin-prepush-test-'));
process.on('exit', () => rmSync(root, { recursive: true, force: true }));

const bashOK = (() => {
  if (process.platform !== 'linux') return false;
  const p = spawnSync('bash', ['-c', '((BASH_VERSINFO[0] > 5 || (BASH_VERSINFO[0] == 5 && BASH_VERSINFO[1] >= 1))) && command -v setsid'], { encoding: 'utf8' });
  return p.status === 0;
})();
const skip = bashOK ? false : 'needs Linux, bash 5.1+ and setsid (hack/prepush.sh)';

const fakes = {
  // ev NAME SECONDS [hold:OTHER] [fail] [failunless:FILE] [leave]
  ev: `#!/usr/bin/env bash
n=$1 s=$2; shift 2
echo "start $n \${PREPUSH_STEP_CPUS:-all}" >> "$EV"
for a in "$@"; do case $a in hold:*)
  i=0; while [ ! -e "$EVDIR/started-\${a#hold:}" ]; do
    i=$((i + 1)); if [ $i -gt 400 ]; then echo "held too long $n" >> "$EV"; exit 9; fi; sleep 0.05
  done ;; esac; done
touch "$EVDIR/started-$n"
sleep "$s"
for a in "$@"; do case $a in leave) sleep 60 & echo $! > "$EVDIR/left-$n" ;; esac; done
echo "end $n" >> "$EV"
for a in "$@"; do case $a in fail) exit 3 ;; failunless:*) [ -e "\${a#failunless:}" ] || exit 3 ;; esac; done
exit 0
`,
  // taskset -c LIST cmd…: logged, then the command
  taskset: `#!/usr/bin/env bash
[ "$1" = -c ] || { echo "fake taskset: $*?" >&2; exit 2; }
echo "taskset $PREPUSH_STEP $2" >> "$EV"
shift 2
exec "$@"
`,
  // the real ps, but that the step \`works\` has used more CPU at every look
  ps: `#!/usr/bin/env bash
if [ "$1" = -s ] && [ "$3" = -o ] && tr '\\0' '\\n' < "/proc/$2/environ" | grep -qx PREPUSH_STEP=works; then
  echo "$2 $(date +%s%N)"; exit 0
fi
PATH=\${PATH#*:}
exec ps "$@"
`,
};

let n = 0;
function fixture(table) {
  const dir = join(root, `t${n++}`);
  const r = join(dir, 'repo');
  const bin = join(dir, 'bin');
  const evdir = join(dir, 'ev');
  const sys = join(dir, 'sys');
  for (const d of [join(r, 'hack'), bin, evdir, join(dir, 'tmp')]) mkdirSync(d, { recursive: true });
  copyFileSync(script, join(r, 'hack/prepush.sh'));
  chmodSync(join(r, 'hack/prepush.sh'), 0o755);
  writeFileSync(join(r, 'go.mod'), 'module example.com/x\n\ngo 1.26.3\n');
  for (const [name, body] of Object.entries(fakes)) {
    writeFileSync(join(bin, name), body);
    chmodSync(join(bin, name), 0o755);
  }
  // 16 CPUs: cpu i and cpu i+8 are one core's two threads
  for (let c = 0; c < 16; c++) {
    const t = join(sys, `devices/system/cpu/cpu${c}/topology`);
    mkdirSync(t, { recursive: true });
    writeFileSync(join(t, 'thread_siblings_list'), `${c % 8},${(c % 8) + 8}\n`);
  }
  writeFileSync(join(dir, 'table'), table);
  const env = {
    PATH: `${bin}:${process.env.PATH}`, HOME: dir, TMPDIR: join(dir, 'tmp'), GIT_CONFIG_NOSYSTEM: '1',
    PREPUSH_TABLE: join(dir, 'table'), PREPUSH_LOGS: join(dir, 'logs'), PREPUSH_SYS: sys, PREPUSH_CPUS: '0-15',
    PREPUSH_PAIRS: '2', EV: join(dir, 'events'), EVDIR: evdir,
  };
  const git = (...a) => execFileSync('git', ['-c', 'user.name=t', '-c', 'user.email=t@t', ...a], { cwd: r, stdio: 'pipe', env });
  git('init', '-q', '-b', 'master');
  git('add', '.');
  git('commit', '-q', '-m', 'fixture');
  const run = (args = [], extra = {}) => {
    const p = spawnSync('bash', [join(r, 'hack/prepush.sh'), ...args], { cwd: r, env: { ...env, ...extra }, encoding: 'utf8', timeout: 60_000 });
    return { code: p.status, out: p.stdout, err: p.stderr };
  };
  const events = () => (existsSync(env.EV) ? readFileSync(env.EV, 'utf8').trim().split('\n').filter(Boolean) : []);
  const results = () => readFileSync(join(env.PREPUSH_LOGS, 'results.txt'), 'utf8');
  return { dir, r, env, git, run, events, results };
}

// intervals from the event log: name → {cpus, open, close} (line numbers)
function intervals(events) {
  const iv = {};
  events.forEach((l, k) => {
    const [what, name, cpus] = l.split(' ');
    if (what === 'start') iv[name] = { cpus, open: k, close: Infinity };
    if (what === 'end') iv[name].close = k;
  });
  return iv;
}
const overlap = (a, b) => a.open < b.close && b.open < a.close;
// a process that still runs (a zombie waiting for its new parent to reap it does not)
const alive = (pid) => {
  try { return !/^State:\s+Z/m.test(readFileSync(`/proc/${pid}/status`, 'utf8')); } catch { return false; }
};

const graphTable = `
# name | needs              | command                    | catches
q1     | quiet              | ev q1 0.3 hold:p1          | a budget step, held until p1 runs beside it
q2     | quiet              | ev q2 0.2                  | another budget step
p1     | pair beside-quiet  | ev p1 0.5                  | a two-core step
p2     | pair beside-quiet  | ev p2 0.2                  | another
p3     | pair beside-quiet  | ev p3 0.1                  | a third: waits for a pair
loud   |                    | ev loud 0.1                | not measured beside the quiet ones
a      | beside-quiet x     | ev a 0.2                   | shares x with b
b      | beside-quiet x     | ev b 0.1 failunless:fixed  | fails until the fix
`;

test('a graph: quiet steps alone, pairs apart, the exclusions held, a failure reported and the rest run', { skip }, () => {
  const f = fixture(graphTable);
  const { code, out, err } = f.run();
  assert.equal(code, 1, out + err);
  const ev = f.events();
  assert.ok(!ev.some((l) => l.startsWith('held too long')), ev.join('\n'));
  const iv = intervals(ev);
  for (const s of ['q1', 'q2', 'p1', 'p2', 'p3', 'loud', 'a', 'b']) assert.ok(iv[s] && iv[s].close < Infinity, `${s} ran to its end:\n${ev.join('\n')}`);
  assert.ok(!overlap(iv.q1, iv.q2), 'two quiet steps at once');
  assert.ok(!overlap(iv.loud, iv.q1) && !overlap(iv.loud, iv.q2), 'a step without beside-quiet ran beside a quiet one');
  assert.ok(overlap(iv.q1, iv.p1), 'the beside-quiet pair step ran beside the quiet one');
  assert.ok(!overlap(iv.a, iv.b), 'the named exclusion x');
  const pairs = ['p1', 'p2', 'p3'];
  for (const p of pairs) assert.match(iv[p].cpus, /^(0,1|2,3)$/, `${p} on a pair`);
  for (const p of pairs) for (const q of pairs) {
    if (p < q && overlap(iv[p], iv[q])) assert.notEqual(iv[p].cpus, iv[q].cpus, `${p} and ${q} shared a pair`);
  }
  assert.ok(!(overlap(iv.p1, iv.p2) && overlap(iv.p1, iv.p3) && overlap(iv.p2, iv.p3)), 'three pair steps on two pairs');
  // the rest of the machine: off the pairs' cores (0-3 and their siblings 8-11)
  for (const s of ['q1', 'q2', 'loud', 'a', 'b']) assert.equal(iv[s].cpus, '4-7,12-15', s);
  assert.ok(ev.includes('taskset q1 4-7,12-15') && ev.some((l) => /^taskset p1 (0,1|2,3)$/.test(l)), 'pinned with taskset');
  assert.match(out, /two-core pairs 0,1 2,3 \(their siblings 8-11 idle\), every other step on 4-7,12-15/);
  assert.match(out, /FAIL  b .* exit 3: /);
  assert.match(out, /^wall \d+s; the steps took \d+s one after another/m);
  assert.match(out, /^prepush: FAILED: b$/m);
  const res = f.results();
  assert.match(res, /^# commit [0-9a-f]{40} clean, /);
  for (const s of ['q1', 'q2', 'p1', 'p2', 'p3', 'loud', 'a']) assert.match(res, new RegExp(`^${s}=0 \\(\\d+s\\)$`, 'm'));
  assert.match(res, /^b=3 \(\d+s\)$/m);
  assert.ok(readFileSync(join(f.env.PREPUSH_LOGS, 'b.log'), 'utf8').startsWith('# prepush b: ev b 0.1 failunless:fixed\n'));
});

test('--serial: one step at a time, the two-core steps on the first pair, the rest on every CPU', { skip }, () => {
  const f = fixture(graphTable.replace(' hold:p1', ''));
  const { code, out, err } = f.run(['--serial']);
  assert.equal(code, 1, out + err);
  const ev = f.events().filter((l) => !l.startsWith('taskset'));
  for (let k = 0; k < ev.length; k += 2) {
    assert.match(ev[k], /^start /);
    assert.equal(ev[k + 1], `end ${ev[k].split(' ')[1]}`, ev.join('\n'));
  }
  const iv = intervals(f.events());
  for (const p of ['p1', 'p2', 'p3']) assert.equal(iv[p].cpus, '0,1', p);
  for (const s of ['q1', 'loud', 'a']) assert.equal(iv[s].cpus, 'all', s);
});

test('--list, --only and an unknown step', { skip }, () => {
  const f = fixture(graphTable);
  const l = f.run(['--list']);
  assert.equal(l.code, 0, l.err);
  for (const s of ['q1', 'p3', 'loud', 'b']) assert.match(l.out, new RegExp(`^${s} `, 'm'));
  assert.match(l.out, /a third: waits for a pair\n +ev p3 0\.1\n/);
  const o = f.run(['--only', 'a,q2']);
  assert.equal(o.code, 0, o.out + o.err);
  assert.deepEqual(Object.keys(intervals(f.events())).sort(), ['a', 'q2']);
  assert.match(o.out, /^prepush: green /m);
  const u = f.run(['--only', 'a,nope']);
  assert.equal(u.code, 2);
  assert.match(u.err, /no step nope/);
});

test('a dirty tree is refused unless --dirty', { skip }, () => {
  const f = fixture(graphTable);
  writeFileSync(join(f.r, 'stray'), 'x\n');
  const d = f.run(['--only', 'q2']);
  assert.equal(d.code, 2);
  assert.match(d.err, /\?\? stray/);
  assert.match(d.err, /--dirty/);
  assert.equal(f.events().length, 0);
  const ok = f.run(['--only', 'q2', '--dirty']);
  assert.equal(ok.code, 0, ok.out + ok.err);
  assert.match(ok.out, /\(dirty\)/);
});

test('--failed: refused as a retry on the same commit; after a fix, only what failed', { skip }, () => {
  const f = fixture(graphTable.replace(' hold:p1', ''));
  const first = f.run([], { PREPUSH_LOGS: join(f.dir, 'logs1') });
  assert.equal(first.code, 1);
  const res1 = join(f.dir, 'logs1/results.txt');
  const again = f.run(['--failed', res1], { PREPUSH_LOGS: join(f.dir, 'logs2') });
  assert.equal(again.code, 2);
  assert.match(again.err, /retry/);
  // the fix: a commit
  writeFileSync(join(f.r, 'fixed'), 'yes\n');
  f.git('add', 'fixed');
  f.git('commit', '-q', '-m', 'fix');
  writeFileSync(f.env.EV, '');
  const fixed = f.run(['--failed', res1], { PREPUSH_LOGS: join(f.dir, 'logs3') });
  assert.equal(fixed.code, 0, fixed.out + fixed.err);
  assert.match(fixed.out, /after a fix, never as a retry/);
  assert.deepEqual(Object.keys(intervals(f.events())), ['b']);
  // nothing failed: nothing to run
  const none = f.run(['--failed', join(f.dir, 'logs3/results.txt')], { PREPUSH_LOGS: join(f.dir, 'logs4') });
  assert.equal(none.code, 0);
  assert.match(none.out, /nothing failed/);
});

test('what a step leaves running is stopped, and said', { skip }, () => {
  const f = fixture('leaver | beside-quiet | ev leaver 0 leave | leaves a sleep behind\n');
  const { code, out, err } = f.run();
  assert.equal(code, 0, out + err);
  assert.match(out, /ok    leaver .* — left processes running \(stopped\)/);
  const left = Number(readFileSync(join(f.env.EVDIR, 'left-leaver'), 'utf8'));
  assert.ok(left > 0);
  // …and named: its pid and command in <logs>/leaver.left
  const listed = readFileSync(join(f.env.PREPUSH_LOGS, 'leaver.left'), 'utf8');
  assert.match(listed, new RegExp(`^\\s*${left}\\s.*\\bsleep 60$`, 'm'), listed);
  let gone = false;
  for (let k = 0; k < 100 && !(gone = !alive(left)); k++) spawnSync('sleep', ['0.02']);
  assert.ok(gone, `pid ${left} still runs`);
});

// `works` says nothing and `talks` uses no CPU; both wait until `hang` was stopped, and are looked at before it.
test('a step that stands still is stopped, listed and fails; one that writes or works is left alone', { skip }, () => {
  const f = fixture(`works | beside-quiet | cat "$EVDIR/fifo" | silent, but its CPU time grows
talks | beside-quiet | exec 3<>"$EVDIR/idle"; while [ ! -e "$EVDIR/stopped" ]; do echo .; read -r -t 0.05 -u 3; done; true | no CPU to speak of, but its log grows
hang  | beside-quiet | trap 'touch "$EVDIR/stopped"; echo go > "$EVDIR/fifo"; exit 1' TERM; sleep 600 & wait | waits for what never comes
fine  | beside-quiet | trap 'exit 0' TERM; sleep 600 & wait | the same, and says all is well once stopped
deaf  | beside-quiet | trap '' TERM; sleep 600 | the same, and doesn't hear that it is to stop
`);
  for (const fifo of ['fifo', 'idle']) execFileSync('mkfifo', [join(f.env.EVDIR, fifo)]);
  const { code, out, err } = f.run([], { PREPUSH_STUCK: '2' });
  assert.equal(code, 1, out + err);
  const rc = Object.fromEntries([...f.results().matchAll(/^(\w+)=(\d+) /gm)].map((m) => [m[1], Number(m[2])]));
  assert.deepEqual(rc, { hang: 1, fine: 124, deaf: 137, works: 0, talks: 0 }, out);
  assert.match(out, /stuck hang .*no output and no CPU time for 2s: stopped/);
  assert.match(out, /^hang .* FAIL \(exit 1\); stood still for 2s \(stopped\)/m);
  assert.doesNotMatch(out, /stuck (works|talks)/);
  assert.match(readFileSync(join(f.env.PREPUSH_LOGS, 'hang.stuck'), 'utf8'), /\bsleep 600$/m);
});

test('SIGTERM stops every running step, its children with it', { skip }, async () => {
  const f = fixture(`slow  | beside-quiet y | sleep 60 & echo $! > "$EVDIR/child"; wait | a long step
later | beside-quiet y | ev later 0 | never starts: the run is stopped while slow runs
`);
  const p = spawn('bash', [join(f.r, 'hack/prepush.sh')], { cwd: f.r, env: f.env, stdio: ['ignore', 'pipe', 'pipe'] });
  let out = '';
  p.stdout.on('data', (d) => { out += d; });
  p.stderr.on('data', (d) => { out += d; });
  const childFile = join(f.env.EVDIR, 'child');
  for (let k = 0; k < 200 && !existsSync(childFile); k++) await new Promise((r) => setTimeout(r, 25));
  assert.ok(existsSync(childFile), out);
  const child = Number(readFileSync(childFile, 'utf8'));
  const t0 = Date.now();
  const code = await new Promise((resolve) => { p.on('exit', (c) => resolve(c)); p.kill('SIGTERM'); });
  assert.equal(code, 130, out);
  assert.ok(Date.now() - t0 < 10_000, `the run waited for its step to end by itself (${Date.now() - t0} ms)`);
  assert.match(out, /INTERRUPTED; not run: later/);
  let gone = false;
  for (let k = 0; k < 100 && !(gone = !alive(child)); k++) await new Promise((r) => setTimeout(r, 20));
  assert.ok(gone, `the step's child ${child} still runs`);
});

test('too few CPUs for the pairs beside the rest: refused, with the way out', { skip }, () => {
  const f = fixture(graphTable);
  const r = f.run([], { PREPUSH_CPUS: '0-1,8-9' });
  assert.equal(r.code, 2);
  assert.match(r.err, /too few .*--serial/);
});

test('the real table: the whole pre-push set, the duplicates gone', { skip }, () => {
  const p = spawnSync('bash', [script, '--list'], { cwd: repo, encoding: 'utf8', env: { PATH: process.env.PATH, HOME: root } });
  assert.equal(p.status, 0, p.stderr);
  const names = p.stdout.split('\n').slice(1).filter((l) => /^[a-z]/.test(l)).map((l) => l.split(/\s+/)[0]);
  assert.deepEqual(names.sort(), ['agentui', 'appcheck', 'cargodeny', 'check', 'cilocal', 'harness', 'iconcheck', 'icondeny',
    'integration', 'kdf_gomin', 'swiftstub', 'swifttest', 'test_gomin', 'tileall', 'tileall_gomin', 'twocore_agentui',
    'twocore_broker1', 'twocore_broker2', 'twocore_go1', 'twocore_go2', 'twocore_sdk', 'twocore_tiles', 'vulncheck']);
  const row = (s) => p.stdout.split('\n').find((l) => l.startsWith(`${s} `));
  assert.match(row('integration'), /^\S+\s+quiet\s/);
  for (const s of ['twocore_go1', 'twocore_go2', 'twocore_broker1', 'twocore_broker2', 'twocore_sdk', 'twocore_tiles', 'twocore_agentui']) assert.match(row(s), /^\S+\s+pair beside-quiet\s/);
  for (const s of ['check', 'test_gomin', 'tileall', 'tileall_gomin', 'agentui', 'swifttest', 'appcheck', 'vulncheck']) assert.match(row(s), /^\S+\s+beside-quiet heavy\s/);
  assert.match(row('harness'), /^\S+\s+quiet heavy\s/);
  for (const s of ['cargodeny', 'icondeny', 'iconcheck', 'swiftstub']) assert.match(row(s), /^\S+\s+beside-quiet build\s/);
});

test("the docker steps' engine: every build on the host's network, the rest as it is", { skip }, () => {
  const shim = join(repo, 'hack/docker-hostnet.sh');
  const engine = join(root, 'engine');
  writeFileSync(engine, '#!/bin/sh\necho "$@"\n');
  chmodSync(engine, 0o755);
  const run = (...a) => execFileSync(shim, a, { encoding: 'utf8', env: { PATH: process.env.PATH, XBIN_DOCKER: engine } });
  assert.equal(run('build', '--progress=plain', '-f', 'D', '.'), 'build --network host --progress=plain -f D .\n');
  assert.equal(run('run', '--rm', 'img'), 'run --rm img\n');
});

test("pkgshare: n shares of the main module's packages, each once", { skip }, () => {
  const f = fixture(['s1 | | pkgshare 1 3 > "$EVDIR/s1" | a share', 's2 | | pkgshare 2 3 > "$EVDIR/s2" | a share', 's3 | | pkgshare 3 3 > "$EVDIR/s3" | a share', ''].join('\n'));
  const pkgs = ['a', 'b', 'boot', 'c', 'd', 'e', 'f'].map((x) => `example.com/x/${x}`), broker = 'example.com/x/internal/broker';
  const bin = join(f.dir, 'bin');
  writeFileSync(join(bin, 'go'), `#!/bin/sh\n[ "$1 $2" = "list ./..." ] && printf '%s\\n' ${[...pkgs, broker].join(' ')} && exit 0\necho go1.27; exit 0\n`);
  chmodSync(join(bin, 'go'), 0o755);
  const r = f.run();
  assert.equal(r.code, 0, r.out + r.err);
  const share = (k) => readFileSync(join(f.env.EVDIR, `s${k}`), 'utf8').trim().split('\n');
  assert.deepEqual([1, 2, 3].flatMap(share).sort(), pkgs.slice().sort());
  assert.deepEqual(share(1), ['example.com/x/a', 'example.com/x/c', 'example.com/x/f']);
  assert.ok(![1, 2, 3].flatMap(share).includes(broker), 'internal/broker is testshare\'s');
});

test("testshare: n shares of a package's tests, each once; a package that doesn't build fails", { skip }, () => {
  const f = fixture(['s1 | | testshare 1 2 ./p > "$EVDIR/s1" | half', 's2 | | testshare 2 2 ./p > "$EVDIR/s2" | half', 's3 | | testshare 1 2 ./broken | fails', ''].join('\n'));
  const bin = join(f.dir, 'bin');
  writeFileSync(join(bin, 'go'), `#!/bin/sh
case "$*" in
  "test -list . ./p") printf '%s\\n' TestA TestB BenchmarkX TestC ExampleD "ok p 0.1s" ;;
  "test -list . ./broken") echo "build failed"; exit 1 ;;
  "test -count=1 -run "*) echo "$4 $5" ;;
  *) echo go1.27 ;;
esac
`);
  chmodSync(join(bin, 'go'), 0o755);
  const r = f.run();
  assert.equal(r.code, 1, 'the broken package fails its step');
  const share = (k) => readFileSync(join(f.env.EVDIR, `s${k}`), 'utf8').trim();
  assert.equal(share(1), '^(TestA|TestC)$ ./p');
  assert.equal(share(2), '^(TestB|ExampleD)$ ./p');
});
