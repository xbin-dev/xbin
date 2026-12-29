// hack/row-builds.test.mjs — what the sidebar says a tile's backend is doing
// when the tile has no window (workspace-template/shell/row-builds.js): the
// newer of its last build event and its /components row.
import test from 'node:test';
import assert from 'node:assert/strict';
import { RowBuilds, phaseOf } from '../workspace-template/shell/row-builds.js';

const row = (state, path = 'apps/log') => ({ path, ...(state ? { backend: { state } } : {}) });
const ev = (type, component = 'apps/log', x = {}) => ({ type, component, ...x });

test('a row that was read while its backend started is over it once the build ends', () => {
  const b = new RowBuilds();
  b.answered(b.asked());
  assert.equal(b.of(row('starting')), 'starting');
  assert.equal(b.event(ev('build-ok')), true);
  assert.equal(b.of(row('starting')), '');
  assert.equal(b.of(row('starting', 'apps/mail')), 'starting'); // another tile's
});

test('each step of a build, and its failure', () => {
  const b = new RowBuilds(), said = [];
  for (const e of [ev('build-start', 'apps/log', { text: 'setup' }), ev('build-start'), ev('backend-starting'), ev('build-error', 'apps/log', { text: 'main.go:1' })]) { b.event(e); said.push(b.of(row('ready'))); }
  assert.deepEqual(said, ['env', 'compile', 'starting', '']);
  assert.equal(b.event(ev('build-error')), false); // the same again draws nothing
});

test('the person\'s own partition of a tile says it in a partitions event; other events say nothing', () => {
  assert.equal(phaseOf(ev('partitions', 'apps/log', { data: { op: 'state', event: 'backend-starting' } })), 'starting');
  assert.equal(phaseOf(ev('partitions', 'apps/log', { data: { op: 'deleted' } })), undefined);
  for (const t of ['reload', 'status', 'deployments', undefined]) assert.equal(phaseOf(ev(t)), undefined);
  const b = new RowBuilds();
  assert.equal(b.event(ev('reload')), false);
  assert.equal(b.event({ type: 'build-start' }), false); // of no tile
});

test('an answer asked for after an event is newer than it; one asked for before is not', () => {
  const b = new RowBuilds();
  const early = b.asked();
  b.event(ev('build-start'));
  b.answered(early);
  assert.equal(b.of(row('ready')), 'compile'); // the build began while the rows were on their way
  // the end was missed (the socket was away): the rows are read again
  b.answered(b.asked());
  assert.equal(b.of(row('ready')), '');
  assert.equal(b.of(row('building')), 'compile');
});
