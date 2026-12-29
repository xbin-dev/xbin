// hack/tile-runtime-words.test.mjs — every word the Runtime tool says
// (web/tile-runtime-words.js, D388), run by `make js-test`: every cause of
// a start, a stop and a wake-up; every kind of peer, a hidden one; the
// state's facts; a sandbox whose name is withheld; the confirmations of an
// end, a kill, a restart and a stop; the failures — and no separator glyph
// anywhere.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  causeWords, peerWords, HIDDEN_PEER, stateFacts, sandboxName, sandboxFacts, othersWords, endAsk, killAsk, restartAsk, stopAsk,
  failWords, actFail, DENIED, stopInsteadAsk, stopInsteadButton, span, ago, count, cores, bytes, dash, clock, UNIT_WORDS, RANGE_WORDS, ACT, EMPTY,
} from '../web/tile-runtime-words.js';

process.env.TZ = 'UTC';
const names = { 'apps/crm': 'CRM' };
const nameOf = (k) => names[k];

test('every cause: a wake-up, a start, a stop', () => {
  const w = (kind, cause, by) => causeWords({ kind, cause, by }, nameOf);
  assert.equal(w('wake', 'request', 'apps/crm'), 'woke by a request from CRM');
  assert.equal(w('wake', 'request', 'apps/unknown'), 'woke by a request from apps/unknown', 'a tile without a known name: its path');
  assert.equal(w('wake', 'request', 'people'), 'woke by a request from a person');
  assert.equal(w('wake', 'request', 'agents'), 'woke by a request from an agent');
  assert.equal(w('wake', 'request', 'hidden'), "woke by a request from a tile you can't see");
  assert.equal(w('wake', 'request'), 'woke by a request from a caller');
  assert.equal(w('wake', 'cron'), 'woke by cron');
  assert.equal(w('wake', 'bus'), 'woke by a bus message');
  assert.equal(w('start', 'request', 'cron'), 'started by a request from cron');
  assert.equal(w('start', 'request', 'xbind'), 'started by a request from xbind');
  assert.equal(w('start', 'cron'), 'started by cron');
  assert.equal(w('start', 'bus'), 'started by a bus message');
  assert.equal(w('start', 'always-on'), 'started: always on');
  assert.equal(w('start', 'deploy'), 'restarted by a deploy');
  assert.equal(w('start', 'reload'), 'restarted by a reload');
  assert.equal(w('start', 'retry'), 'restarted after it stopped');
  assert.equal(w('start', 'terminal'), 'started: terminal', 'no start is a terminal\'s (as built): said as it is, were one sent');
  assert.equal(w('start', 'manual'), 'started by hand');
  assert.equal(w('start', 'manual', 'ana'), 'started by ana');
  assert.equal(w('stop', 'idle'), 'stopped: idle');
  assert.equal(w('stop', 'crash'), 'stopped: it crashed');
  assert.equal(w('stop', 'oom'), 'stopped: out of memory');
  assert.equal(w('stop', 'stop'), 'stopped by hand');
  assert.equal(w('stop', 'stop', 'ana'), 'stopped by ana');
  assert.equal(w('stop', 'reload'), 'stopped for a reload');
  assert.equal(w('stop', 'deploy'), 'stopped for a deploy');
  // a cause a newer xbind has: said as it is
  assert.equal(w('stop', 'evicted'), 'stopped: evicted');
  assert.equal(w('start', 'migrate'), 'started: migrate');
  assert.equal(w('wake', 'webhook'), 'woke: webhook');
  assert.equal(w('stop'), 'stopped');
  assert.equal(w('start'), 'started');
  assert.equal(causeWords(null), 'started');
});

test('every kind of peer, a tile and one you can\'t see', () => {
  const p = (row) => { const w = peerWords(row); return [w.label, w.icon, w.tile ?? null]; };
  assert.deepEqual(p({ peer: 'people' }), ['People', 'people', null]);
  assert.deepEqual(p({ peer: 'agents' }), ['Agents', 'agent', null]);
  assert.deepEqual(p({ peer: 'cron' }), ['Cron', 'clock', null]);
  assert.deepEqual(p({ peer: 'bus' }), ['Bus', 'signal', null]);
  assert.deepEqual(p({ peer: 'xbind' }), ['xbind', 'server', null]);
  assert.deepEqual(p({ peer: 'internet', kind: 'egress' }), ['Internet', 'globe', null]);
  assert.deepEqual(p({ peer: 'other' }), ['All others', 'ellipsis', null]);
  assert.deepEqual(p({ peer: 'apps/crm', name: 'CRM' }), ['CRM', 'window', 'apps/crm']);
  assert.deepEqual(p({ peer: 'org/acme/apps/billing' }), ['billing', 'window', 'org/acme/apps/billing'], 'no name: the path\'s last part');
  assert.deepEqual(p({ peer: '', hidden: true }), [HIDDEN_PEER, 'eye-slash', null]);
  assert.deepEqual(p({ peer: 'apps/x', hidden: true }), [HIDDEN_PEER, 'eye-slash', null], 'hidden wins');
  assert.equal(HIDDEN_PEER, "a tile you can't see");
  assert.equal(peerWords({ peer: 'apps/crm', name: 'CRM' }).title, 'apps/crm');
});

test('the state now: separate facts, each plain', () => {
  const now = 1797789600; // 2026-12-20 18:00 UTC
  assert.deepEqual(stateFacts({ running: true, since: now - 600, restarts: 3, lastRequest: now - 1 }, now, { wakes: 0 }).map((f) => f.text),
    ['Running since 17:50', '3 restarts', 'last request just now', 'no wake-ups in range']);
  assert.deepEqual(stateFacts({ running: false, since: now - 86400 * 2, restarts: 1, lastRequest: now - 7300 }, now, { wakes: 19, since: now - 3600, t0: now - 86400 }).map((f) => f.text),
    ['Stopped since 18 Dec 18:00', '1 restart', 'last request 2 h 1 min ago', '19 wake-ups in range', 'kept since 17:00']);
  assert.deepEqual(stateFacts({ running: true }, now).map((f) => f.text), ['Running'], 'what the answer leaves out is not said');
  assert.deepEqual(stateFacts({ running: true, restarts: 0 }, now).map((f) => f.text), ['Running', 'no restarts']);
  assert.deepEqual(stateFacts({ running: true }, now, { wakes: 1 }).map((f) => f.text), ['Running', '1 wake-up in range']);
  assert.deepEqual(stateFacts(null, now), []);
  assert.equal(stateFacts({ running: true, since: now - 600 }, now)[0].tone, 'ok');
});

test('a sandbox: its name, or whose it is when the name is withheld; its facts', () => {
  assert.equal(sandboxName({ kind: 'backend', name: 'backend' }), 'backend');
  assert.equal(sandboxName({ kind: 'backend' }), 'backend');
  assert.equal(sandboxName({ kind: 'terminal', name: 'shell', mine: true }), 'shell');
  assert.equal(sandboxName({ kind: 'terminal', mine: false }), "another person's terminal");
  assert.equal(sandboxName({ kind: 'agent', mine: false }), "another person's agent session");
  assert.equal(sandboxName({ kind: 'tile', mine: false }), "another person's tile sandbox");
  assert.equal(sandboxName({ kind: 'terminal', mine: true }), 'your terminal');
  assert.equal(sandboxName({ kind: 'weird' }), "another person's sandbox");
  assert.deepEqual(sandboxFacts({ kind: 'backend', deployment: 'dev', mode: 'namespace', status: 'running', usage: { pids: 2 } }).map((f) => f.text), ['dev', 'namespace', '2 processes']);
  assert.deepEqual(sandboxFacts({ kind: 'agent', owner: 'carol', partition: 'user:carol', mode: 'vm', status: 'starting', usage: { pids: 1 } }).map((f) => f.text), ['user:carol', 'carol', 'VM', 'starting', '1 process']);
  assert.deepEqual(sandboxFacts({ kind: 'terminal', owner: 'ana', mine: true, mode: 'host' }).map((f) => f.text), ['ana (you)', 'host']);
  // one on several tiles (D441) says how many, and which in the tooltip
  const six = { kind: 'agent', owner: 'ana', mine: true, mode: 'host', tiles: ['apps/a', 'apps/b', 'lib/c'] };
  assert.deepEqual(sandboxFacts(six).map((f) => f.text), ['3 tiles', 'ana (you)', 'host']);
  assert.equal(sandboxFacts(six)[0].title, 'apps/a\napps/b\nlib/c');
  assert.equal(othersWords(1), "1 other person's sandbox isn't listed");
  assert.equal(othersWords(3), "3 other people's sandboxes aren't listed");
});

test('the confirmations say what the button will do', () => {
  assert.equal(endAsk({ pid: 412, name: 'node' }), 'End node (pid 412)? It gets TERM and may save its work.');
  assert.equal(killAsk({ pid: 412, name: 'node' }), 'Kill node (pid 412)? It gets KILL and stops at once, saving nothing.');
  assert.equal(endAsk({ pid: 9 }), 'End pid 9 (pid 9)? It gets TERM and may save its work.');
  assert.equal(restartAsk({ kind: 'backend' }), 'Restart the backend? It stops, then starts again; requests wait for it meanwhile.');
  assert.equal(restartAsk({ kind: 'backend', deployment: 'dev' }), 'Restart the dev backend? It stops, then starts again; requests wait for it meanwhile.');
  assert.equal(stopAsk({ kind: 'backend' }), 'Stop the backend? It stays stopped until a request, cron or a deploy starts it again.');
  assert.equal(stopAsk({ kind: 'backend', partition: 'user:ana' }), 'Stop the backend of user:ana? It stays stopped until a request, cron or a deploy starts it again.');
  assert.deepEqual(Object.values(ACT).map((a) => a.button), ['End', 'Kill', 'Restart', 'Stop']);
  // a refused kill's offer: the sandbox's own stop
  assert.equal(stopInsteadAsk({ kind: 'terminal', name: 'shell', mine: true }), "End shell instead? The terminal's session ends, and every process in it.");
  assert.equal(stopInsteadAsk({ kind: 'terminal', mine: false }), "End another person's terminal instead? The terminal's session ends, and every process in it.");
  assert.equal(stopInsteadAsk({ kind: 'agent', name: 'Fix the cart total' }), 'End Fix the cart total instead? The agent session ends, and every process in it.');
  assert.equal(stopInsteadAsk({ kind: 'tile', name: 'build-cache' }), 'Stop build-cache instead? The sandbox stops, and every process in it.');
  assert.equal(stopInsteadAsk({ kind: 'backend', deployment: 'dev' }), 'Stop the dev backend instead? It stays stopped until a request, cron or a deploy starts it again.');
  assert.deepEqual([stopInsteadButton({ kind: 'terminal' }), stopInsteadButton({ kind: 'agent' }), stopInsteadButton({ kind: 'tile' }), stopInsteadButton({ kind: 'backend' })], ['End it', 'End it', 'Stop it', 'Stop it']);
});

test('what went wrong: which part, and why', () => {
  assert.equal(DENIED, "Only people who can open this tile's terminal see its runtime.");
  assert.equal(failWords('hist', { status: 404, said: '' }), "The charts didn't load: xbind answered 404 (not found).");
  assert.equal(failWords('procs', { status: 500, said: 'the registry is busy.' }), "The processes didn't load: the registry is busy.");
  assert.equal(failWords('peers', { status: 502 }), "The peers didn't load: xbind answered 502.");
  assert.equal(failWords('peers', { message: 'Failed to fetch' }), "The peers didn't load: no answer from xbind.");
  assert.equal(failWords('procs', { status: 403 }), "The processes didn't load: xbind answered 403 (not allowed).");
  assert.equal(failWords('x', null), "This part didn't load: no answer from xbind.");
  assert.equal(actFail({ status: 409, said: 'pid 412 is no longer in this sandbox' }), 'Not done: pid 412 is no longer in this sandbox.');
  assert.equal(actFail({ status: 403 }), 'Not done: xbind answered 403 (not allowed).');
  // the server's refusal: its error, as written (docs/protocol/runtime.md §Ending a process)
  assert.equal(actFail({ status: 409, said: 'this sandbox has no cgroup of its own, so xbind can\'t be sure a process is its: end the sandbox instead (its first process)' }),
    "Not done: this sandbox has no cgroup of its own, so xbind can't be sure a process is its: end the sandbox instead (its first process).");
  assert.ok(EMPTY.procs && EMPTY.in && EMPTY.out);
});

test('amounts and times: plain, null as an em dash, never 0', () => {
  assert.deepEqual([span(45), span(720), span(3600 * 3 + 300), span(3600 * 3), span(86400 * 4 + 7200), span(86400), span(null), span(-3)], ['45 s', '12 min', '3 h 5 min', '3 h', '4 d 2 h', '1 d', '—', '0 s']);
  assert.deepEqual([ago(99, 100), ago(90, 100), ago(null, 100)], ['just now', '10 s ago', '—']);
  assert.deepEqual([count(12), count(1234), count(51200), count(3.4e6), count(null)], ['12', '1.2k', '51k', '3.4M', '—']);
  assert.deepEqual([999.4, 999.6, 9949, 9951, 999499, 999999, 9.96e6, -999999].map(count), ['999', '1.0k', '9.9k', '10k', '999k', '1.0M', '10M', '-1.0M'], 'a number that rounds up to the next tier is written in it');
  assert.deepEqual([cores(0), cores(0.004), cores(0.48), cores(12.3), cores(null)], ['0', '<0.01', '0.48', '12.3', '—']);
  assert.deepEqual([bytes(0), bytes(900), bytes(1536), bytes(233 * 1048576), bytes(1.1 * 1073741824), bytes(null)], ['0 B', '900 B', '1.5 KB', '233 MB', '1.1 GB', '—']);
  assert.deepEqual([dash(0), dash(61), dash(null), dash(undefined)], ['0', '61', '—', '—']);
  assert.equal(clock(1797789600, 1797789600 + 60), '18:00');
  assert.equal(clock(1797789600 - 86400 * 3, 1797789600), '17 Dec 18:00');
  assert.deepEqual(UNIT_WORDS, { 'per-s': 'per second', 'per-min': 'per minute', 'per-h': 'per hour' });
  assert.deepEqual(Object.values(RANGE_WORDS), ['1h', '24h', '30d']);
});

test('no separator glyph between facts, anywhere in the words', async () => {
  const src = (await import('node:fs')).readFileSync(new URL('../web/tile-runtime-words.js', import.meta.url), 'utf8');
  assert.doesNotMatch(src, new RegExp('[\\u00b7\\u2022\\u2219\\u22c5\\u2027\\u30fb]', 'u'), 'no middle dot or bullet');
  // and no words joined by a glyph: no quoted string with a lone bar or slash between words
  for (const lit of src.match(/'[^'\n]*'|"[^"\n]*"/g) || []) assert.doesNotMatch(lit, / [|/] /, lit);
});
