// hack/agent-template-ws-turn.test.mjs — which of what waits in the
// workspace agent's conversation the turn running now filed (D381), run by
// `make js-test`: ws/place.js compose() marks it (`turn`), the page tells
// xbin's chrome (ws/dock.js waitsMessage `turn`), and the chrome holds
// exactly those until that turn ends — never an earlier turn's
// (web/agent-foot-words.js footState; hack/agent-foot.test.mjs).
import { test } from 'node:test';
import assert from 'node:assert/strict';

const T = new URL('../builtin-templates/agent/', import.meta.url);
const W = await import(new URL('ws/words.js', T));
const { compose } = await import(new URL('ws/place.js', T));
// a tool call's line as the fold gives it (as hack/agent-template-ws-page.test.mjs does)
const tool = (id, name, result, extra = {}) => ({ k: 'tool', id: 'c' + id, callId: id, name, result, args: '{}', created: 100 + Number(String(id).replace(/\D/g, '') || 0), state: 'done', ...extra });

test('compose: what the turn running now filed is marked turn — never an earlier turn\'s, whatever runs (D381)', () => {
  const A = '0123456789abcdef01234567', B = 'fedcba9876543210fedcba98';
  const first = [
    { k: 'user', id: 'm1', text: 'propose the plan' },
    tool('c1', 'plan_propose', 'Change set ' + B + ' — "P": proposed.'),
    { k: 'assistant', id: 'x1', text: 'One plan waits for you.' },
  ];
  const plan = { id: 1, kind: 'changeset', ref: B, callId: 'c1', state: 'proposed', createdMs: 0 };
  const call = { id: 2, kind: 'call', ref: A, callId: 'c2', state: 'pending', createdMs: 5 };
  const marks = (L) => L.waits.map((w) => `${w.id === A ? 'A' : 'B'}${w.turn ? '*' : ''}`);
  // filed by the turn running now: marked; its card says so (busy: no "Show it")
  let L = compose(first, { requests: [plan] }, { status: 'running' }, { words: W.W });
  assert.deepEqual(marks(L), ['B*']);
  assert.equal(L.tail[0].data.busy, true);
  // that turn ended: nothing marked
  L = compose(first, { requests: [plan] }, { status: 'idle' }, { words: W.W });
  assert.deepEqual(marks(L), ['B']);
  assert.equal(L.at.get('x1').after[0].data.busy, undefined);
  // a later turn runs — xbin's update, a turn that files nothing: the earlier plan is not this turn's
  const update = [...first, { k: 'user', id: 'u2', text: '[workspace updates — 10:02]\na tile agent finished' }, { k: 'assistant', id: 'x2', text: 'Noted.' }];
  L = compose(update, { requests: [plan] }, { status: 'running' }, { words: W.W });
  assert.deepEqual(marks(L), ['B'], 'an earlier turn\'s plan while a later turn runs: never marked');
  assert.equal(L.at.get('x1').after[0].data.busy, undefined, '…and its card keeps its "Show it"');
  // the later turn files a call: only that one is marked
  const files = [...update.slice(0, 4), tool('c2', 'tile_call', 'Pending — request 2 waits'), update[4]];
  L = compose(files, { requests: [plan, call] }, { status: 'running' }, { words: W.W });
  assert.deepEqual(marks(L), ['B', 'A*']);
});
