// hack/agent-template-native-turns.test.mjs — a conversation in an app that
// folds a turn's work (D425, D426, D428): builtin-templates/agent/native/
// talk.js, rows.js, dock.js, box.js, details.js, a coding agent's lines and
// cards among them, rendered in node against the web tests' fake backend.
// The conversations are test/native-shots-chat.mjs's, whose pictures one
// looks at. What an app from before draws is the other native tests'.
// Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { runNative } from './xbn/node.mjs';
import { PHONE, WIDE } from './agent-template-native-caps.mjs';
import { SETTLE } from '../builtin-templates/agent/model/turns.js';
import { chatScenes } from '../builtin-templates/agent/test/native-shots-chat.mjs';

const TPL = new URL('../builtin-templates/agent/', import.meta.url).pathname;
const NOW = Date.UTC(2026, 8, 21, 14, 13, 20), now = Math.floor(NOW / 1000);
const ME = { kind: 'user', user: 'admin', level: 'terminal', manager: true, halted: false, epochMs: 0 };
const SCENES = chatScenes({ NOW });

function all(root, m, out = [], inside = !m.in) {
  if (!root) return out;
  const hit = (n, q) => (!q.t || n.t === q.t) && Object.entries(q.p || {}).every(([k, v]) => JSON.stringify((n.p || {})[k]) === JSON.stringify(v));
  if (inside && hit(root, m)) out.push(root);
  for (const c of root.c || []) all(c, m, out, inside || hit(root, m.in));
  return out;
}
const find = (tree, m) => all(tree.root || tree, m)[0] || null;
const labels = (n) => (n ? all(n, { t: 'button' }).map((b) => b.p.label) : []);
const chat = (t) => all(t.root || t, { t: 'screen' }).pop();
const rows = (t) => find(t, { t: 'transcript', p: { follow: true } }).c.map((n) => (n.t === 'steps' ? `steps: ${n.p.title}` : n.t === 'message' ? `${n.p.role}: ${n.p.text}` : `${n.t}: ${n.p.title || n.p.text || ''}`));

// scene(name, steps): a conversation of native-shots-chat.mjs's, opened; then steps
async function scene(name, steps = [], { caps = PHONE, seed = (s) => s } = {}) {
  const [state, first, change] = SCENES[name];
  const sd = seed(change({ me: ME, runs: [], views: {}, routes: [] }));
  const r = await runNative({ caps, entry: TPL + 'native.js', state, data: { now: NOW, self: 'apps/agent', setup: TPL + 'test/native-stub.mjs', seed: sd }, steps: [...first, { wait: 60 }, ...steps] });
  assert.equal(r.fatal, null);
  assert.deepEqual(r.errors, [], `${name}: no runtime errors`);
  assert.deepEqual(r.diagnostics.filter((d) => d.level !== 'info'), [], `${name}: no diagnostics`);
  r.calls = (r.extra && r.extra.calls) || [];
  return r;
}
const called = (r, method, re) => r.calls.filter((c) => c.method === method && re.test(c.url)).map((c) => (c.body ? JSON.parse(c.body) : null));
const push = (type, run, data, root = run) => ({ call: ['push', { type, run, root, data }] });
const open = (m) => ({ event: [m, 'toggle', { open: true }] });
const G = { t: 'steps' };
const SEEN = { wait: 400 }; // what has come up takes an answer once it was there to be seen (native/dock.js)

test('a finished turn: what was asked, one line, the answer; under it what it took and four glyphs, nothing on a row but there', async () => {
  const r = await scene('turn-done', [open(G), { snapshot: 'open' }, open({ t: 'toolcard', p: { title: 'Ran the auth tests' } }), { snapshot: 'line' }]);
  const s = chat(r.tree);
  const [asked, work, said] = rows({ root: s });
  assert.match(asked, /^user: Sessions expire/);
  assert.equal(work, 'steps: Worked for 1 min 43 s');
  assert.match(said, /^assistant: The check compared/);
  const answer = find(s, { t: 'message', p: { role: 'assistant' } });
  const last = find({ root: s }, { t: 'transcript', p: { follow: true } }).c.at(-1);
  assert.equal(last.p.meta, '12k tokens');
  assert.equal(last.c[0].p.menu, 'foot');
  assert.deepEqual(labels(last), ['Copy as Markdown', 'Share…', 'Quote', 'Why?']);
  assert.deepEqual(last.p.selectionMenu.map((x) => x.label), ['Ask about this', 'Quote']);
  assert.equal(find(s, { t: 'message', p: { role: 'user' } }).c[0].p.menu, 'press', 'no glyph by what one said oneself');
  assert.ok(answer);
  // opened: a line each, in words; nothing of what they returned until one is opened
  const g = find(r.snapshots.open, G);
  assert.deepEqual(g.c.filter((n) => n.t === 'toolcard').map((n) => [n.p.title, n.p.detail ?? '', n.p.icon]), [['Searched for ErrExpired', '2 matches', 'search'], ['Read auth/store.go', '3 lines', 'file'],
    ['Read auth/auth_test.go', '1 line', 'file'], ['Compared the dates as dates', '', 'pencil'], ['Ran the auth tests', 'exit 1', 'terminal'], ['Parsed both sides in UTC', '', 'pencil'], ['Ran all the tests', '31s', 'terminal']]);
  assert.ok(g.c.every((n) => n.t !== 'toolcard' || n.p.style === 'line'));
  assert.equal(g.c.find((n) => n.p.title === 'Ran the auth tests').p.state, 'error', 'a command that exited with an error failed');
  assert.equal(all(g, { t: 'code' }).length, 0, 'results are built when they are asked for');
  const line = find(r.snapshots.line, { t: 'toolcard', p: { title: 'Ran the auth tests' } });
  assert.deepEqual(all(line, { t: 'code' }).map((c) => c.p.text.split('\n')[0]), ['$ go test ./internal/auth/...', '--- FAIL: TestLeapDay (0.00s)']);
});

test('a turn that did one thing: its line is the work\'s, said once; a thought before it is in it; a thought alone opens to its words', async () => {
  const VET = { t: 'toolcard', p: { title: 'Ran go vet ./...' } }, THOUGHT = { t: 'steps', p: { title: 'Thought for 4 s' } };
  const r = await scene('lone', [{ snapshot: 'open' }, open(THOUGHT), { snapshot: 'thought' }, open({ t: 'toolcard', p: { title: 'Read store.go' } }), { snapshot: 'read' }]);
  assert.deepEqual(rows(r.snapshots.open), ['user: Is it clean?', 'toolcard: Ran go vet ./...', 'assistant: Nearly: `store.go` has a line nothing reaches.', 'user: And who wrote it?',
    'steps: Thought for 4 s', 'assistant: Nora, in March.', 'user: Read it again.', 'toolcard: Read store.go', 'assistant: Done.']);
  const vet = find(r.snapshots.open, VET);
  assert.deepEqual([vet.p.style, vet.p.state, vet.p.detail, vet.p.chips], ['line', 'error', 'exit 1', [{ text: 'exit 1, 9s, job 3', tone: 'danger' }]]);
  const why = find(vet, { t: 'steps' });
  assert.deepEqual([why.p.title, why.p.open, why.c.map((n) => n.p.text)], ['Thought for 2 s', false, ['Vet says it soonest, and it takes no build of the tests.']]);
  assert.equal(find(vet, { t: 'code' }).p.text, '$ go vet ./...');
  const thought = find(r.snapshots.thought, THOUGHT);
  assert.deepEqual(thought.c.map((n) => [n.t, n.p.text]), [['text', 'The blame of store.go line 12 was in the last answer.']], 'its line said the rest');
  assert.ok(find(find(r.snapshots.read, { t: 'toolcard', p: { title: 'Read store.go' } }), { t: 'code' }));
});

test('one opened while it goes on stays the work\'s line with its steps in it once it is over', async () => {
  const id = 50, seed = (s) => { const v = s.views[id]; v.messages = v.messages.filter((m) => m.seq <= 3); return s; };
  const call = { id: 'k9', type: 'function', function: { name: 'read', arguments: '{"path":"a.go"}' } };
  const live = [push('run', id, { id, status: 'running' }), push('message', id, { id: 99001, seq: 9001, runId: id, role: 'user', content: 'Read a.go.', sender: 'admin', created: now }),
    push('message', id, { id: 99002, seq: 9002, runId: id, role: 'assistant', content: '', toolCalls: [call], created: now }), push('message', id, { id: 99003, seq: 9003, runId: id, role: 'tool', toolCallId: 'k9', name: 'read', content: '(running…)', created: now }), { wait: 30 }];
  const end = [push('message', id, { id: 99003, seq: 9003, runId: id, role: 'tool', toolCallId: 'k9', name: 'read', content: 'package a', created: now }),
    push('message', id, { id: 99004, seq: 9004, runId: id, role: 'assistant', content: 'Read.', created: now + 1 }), push('run', id, { id, status: 'idle' }), { wait: 30 }];
  let r = await scene('lone', [...live, ...end], { seed });
  assert.equal(rows(r.tree).at(-2), 'toolcard: Read a.go');
  r = await scene('lone', [...live, open({ t: 'steps', p: { live: 'work' } }), ...end], { seed });
  assert.equal(rows(r.tree).at(-2), 'steps: Read a.go');
  assert.equal(find(r.tree, { t: 'steps', p: { title: 'Read a.go' } }).p.open, true);
});

test('a turn at work: what it is at, since when, the newest step under it; its first words are a step, then stand where the answer will; done, the same line says how long', async () => {
  const id = 50, ANSWER = 'It was the comparison: the dates were compared as text, so a token of September came before one of August and was refused although it was good for weeks.';
  const keyOf = (t) => find(t, G).k;
  const r = await scene('turn-live', [{ snapshot: 'live' },
    push('message', id, { id: 99001, seq: 9001, runId: id, role: 'tool', toolCallId: 'k50-7', name: 'bash', content: 'ok', created: now }), { wait: 30 }, { snapshot: 'between' },
    push('text', id, { text: '' }), push('text.delta', id, { at: 0, delta: ANSWER.slice(0, 40) }), { wait: 30 }, { snapshot: 'few' }, { wait: SETTLE + 100 }, { snapshot: 'stood' },
    push('text.delta', id, { at: 40, delta: ANSWER.slice(40) }), { wait: 30 }, { snapshot: 'answer' },
    push('draft.end', id, null), { wait: 30 }, { snapshot: 'ended' },
    push('message', id, { id: 99002, seq: 9002, runId: id, role: 'assistant', content: ANSWER, created: now }), push('run', id, { id, status: 'idle' }), { wait: 30 }, { snapshot: 'done' }]);
  const at = (n) => { const g = find(r.snapshots[n], G); return [g.p.title, g.p.live ?? '', !!g.p.at]; };
  assert.deepEqual(at('live'), ['Running a command', 'work', true]);
  assert.equal(find(r.snapshots.live, G).c.at(-1).p.title, 'Running all the tests');
  assert.deepEqual(at('between'), ['Thinking', 'work', true]);
  assert.deepEqual(at('few'), ['Writing', 'work', true], 'its first words are the newest step');
  assert.equal(find(r.snapshots.few, G).c.at(-1).p.text, ANSWER.slice(0, 40));
  assert.deepEqual(at('stood'), ['Writing', 'work', true], 'a moment later, though not another word came: they stand by themselves, the line live over them');
  assert.deepEqual(rows(r.snapshots.stood).slice(1), ['steps: Writing', `assistant: ${ANSWER.slice(0, 40)}`]);
  assert.equal(find(r.snapshots.stood, G).c.at(-1).p.title, 'Ran all the tests');
  assert.deepEqual(rows(r.snapshots.answer).map((x) => x.split(':')[0]), ['user', 'steps', 'assistant'], 'an answer: the same place');
  assert.deepEqual(at('answer')[1], '', 'the work is over');
  assert.deepEqual(rows(r.snapshots.ended), rows(r.snapshots.answer), 'nothing blinks between the draft\'s end and its message');
  assert.match(at('done')[0], /^Worked for /);
  for (const n of ['between', 'few', 'stood', 'answer', 'ended', 'done']) assert.equal(keyOf(r.snapshots[n]), keyOf(r.snapshots.live), 'one line all along');
  const say = find(r.snapshots.done, { t: 'transcript', p: { follow: true } }).c.at(-1);
  assert.deepEqual([say.p.streaming, say.c[0].p.menu], [undefined, 'foot']);
});

test('three approvals of two subagents and its own: docked, the newest first, one at a time; one answered goes at once and the next takes its place', async () => {
  const own = { kind: 'approval', park: 'p61', since: NOW - 60000, toolCalls: [{ function: { name: 'bash', arguments: '{"command":"make"}' } }] };
  const seed = (s) => { s.views[61].run = { ...s.views[61].run, status: 'waiting_input', pendingState: own }; return s; };
  const dock = (t) => { const d = find(t, { t: 'dock' }); const row = find(d, { t: 'row' }), a = find(d, { t: 'approval' }); return [row && row.p.title, row && row.p.detail, a && a.p.title]; };
  const r = await scene('dock-three', [{ snapshot: 'a' }, { tap: { t: 'row', in: { t: 'dock' } } }, { snapshot: 'b' }, { tap: { t: 'row', in: { t: 'dock' } } }, { snapshot: 'c' }, { tap: { t: 'row', in: { t: 'dock' } } },
    { event: [{ t: 'approval' }, 'choose', { id: 'approve' }] }, { snapshot: 'early' }, SEEN,
    { event: [{ t: 'approval' }, 'choose', { id: 'approve' }] }, { event: [{ t: 'approval' }, 'choose', { id: 'approve' }] }, { snapshot: 'd' }], { seed });
  assert.deepEqual(dock(r.snapshots.early), dock(r.snapshots.a), 'a tap as it comes up is no answer to it');
  assert.deepEqual(dock(r.snapshots.a), ['books', '1 of 3', 'Send the reminder for invoice 17']);
  assert.deepEqual(dock(r.snapshots.b), ['mail', '2 of 3', 'Send message with mail']);
  assert.deepEqual(dock(r.snapshots.c), ['This conversation', '3 of 3', 'Run a command']);
  const a = find(r.snapshots.a, { t: 'approval' });
  assert.match(a.p.code, /^POST \/api\/apps\/books\/reminders\n/, 'what would run, all of it');
  assert.deepEqual(a.p.options.map((o) => o.label), ['Approve', 'Deny']);
  assert.equal(find(r.snapshots.a, { t: 'dock' }).p.tone, 'warn');
  assert.deepEqual(dock(r.snapshots.d), ['mail', '1 of 2', 'Send message with mail'], 'gone at once: the next one');
  assert.deepEqual(called(r, 'POST', /\/runs\/64\/approve$/), [{ approve: true, park: 'p64' }], 'to the run that asked, the ask that was read');
  assert.equal(find(r.snapshots.a, { t: 'transcript', p: { follow: true } }).c.some((n) => n.t === 'approval'), false, 'nothing scrolls away');
});

test('an approval refused by the backend is back, with why', async () => {
  const r = await scene('dock-approval', [SEEN, { event: [{ t: 'approval' }, 'choose', { id: 'deny' }] }, { wait: 40 }], { seed: (s) => ({ ...s, routes: [...s.routes, ['POST', '/runs/60/approve$', { error: 'the agent has moved on' }, 409]] }) });
  const d = find(r.tree, { t: 'dock' });
  assert.ok(find(d, { t: 'approval' }));
  assert.equal(find(d, { t: 'notice', p: { tone: 'danger' } }).p.text, 'the agent has moved on');
});

test('a coding agent: its plan names the line, its context a ring past a half; a permission, a plan and a question are docked', async () => {
  let r = await scene('coder-live');
  const g = find(r.tree, G);
  assert.deepEqual([g.p.title, g.p.detail, g.p.live], ['Move the users routes', '2 of 3', 'agent']);
  assert.equal(find(r.tree, { t: 'button', in: { t: 'composer' } }).p.gauge?.value ?? all(find(r.tree, { t: 'composer' }), { t: 'button' }).find((b) => b.p.gauge).p.gauge.value, 0.64);
  r = await scene('coder-permit', [SEEN, { event: [{ t: 'approval' }, 'choose', { id: 'a' }] }, { wait: 30 }]);
  assert.deepEqual(called(r, 'POST', /\/runs\/70\/approve$/).map((b) => [b.option, b.park]), [['a', 'pk']]);
  r = await scene('coder-permit');
  const p = find(r.tree, { t: 'approval' });
  assert.deepEqual([p.p.title, p.p.code, p.p.options.map((o) => o.label)], ['Apply the migration', '$ psql -f migrations/0007_users.sql', ['Allow once', 'Always allow psql', 'Reject']]);
  assert.equal(p.p.note, undefined, 'the option says what it covers');
  r = await scene('coder-always');
  assert.equal(find(r.tree, { t: 'approval' }).p.note, 'Always allow: this command, in this conversation');
  // one that raises it is asked twice, and the second of two taps in one place is no yes
  const bypass = (s) => { s.views[70].run.pendingState.harness.options.push({ optionId: 'd', name: 'Allow everything', kind: 'allow_always', explicit: true }); return s; };
  const pick = (id) => ({ event: [{ t: 'approval' }, 'choose', { id }] });
  r = await scene('coder-permit', [SEEN, pick('d'), pick('yes'), { snapshot: 'sure' }, SEEN, pick('yes'), { wait: 30 }], { seed: bypass });
  assert.equal(find(r.snapshots.sure, { t: 'approval' }).p.title, 'Allow everything?');
  assert.deepEqual(called(r, 'POST', /\/runs\/70\/approve$/).map((b) => b.option), ['d']);
  r = await scene('coder-plan');
  const d = find(r.tree, { t: 'dock' });
  assert.ok(find(d, { t: 'card', p: { title: 'Plan' } }).c.some((n) => n.t === 'markdown'));
  assert.deepEqual([find(d, { t: 'approval' }).p.title, find(d, { t: 'approval' }).p.feedback], ['Go ahead with this plan?', true]);
  r = await scene('coder-question');
  assert.deepEqual([find(r.tree, { t: 'question' }).p.style, find(r.tree, { t: 'question' }).p.title], ['rows', 'Which router library should it use?']);
  assert.equal(find(r.tree, { t: 'question' }).p.schema.properties.lib.default, 'std', 'the one it recommends is marked: Answer is one tap');
  r = await scene('coder-question', [SEEN, { event: [{ t: 'question' }, 'submit', { content: { lib: 'chi' } }] }, { wait: 30 }]);
  assert.deepEqual(called(r, 'POST', /\/runs\/70\/harness\/answer$/).map((b) => b.content), [{ lib: 'chi' }]);
});

test('a turn that stopped before its end: what happened stands in the conversation, what goes on is docked', async () => {
  let r = await scene('ended-error', [{ tap: { t: 'button', p: { label: 'Retry' } } }, { wait: 30 }]);
  assert.deepEqual(rows(r.tree).slice(1).map((x) => x.split('\n')[0]), ['steps: Failed after 16 s', 'notice: The model provider refused the call: this month\'s allowance is used up. Your admin can raise it.', 'toolcard: What came back']);
  assert.equal(called(r, 'POST', /\/runs\/52\/resume$/).length, 1);
  r = await scene('ended-cap', [{ tap: { t: 'button', p: { label: 'Go on' } } }, { wait: 30 }]);
  assert.equal(called(r, 'POST', /\/runs\/52\/message$/)[0].text, 'Go on.');
  assert.equal(called(r, 'POST', /unfinished/).length, 0, 'the cap is no judged turn: a message');
  // judged unfinished: by its mark, once, so a turn begun since isn't told twice; one that did begin is no error
  const mark = { reason: 'It made a plan and stopped.', at: 1790000000123 }, go = { tap: { t: 'button', p: { label: 'Go on' } } };
  const seed = (s) => { s.views[52].run = { ...s.views[52].run, status: 'idle', result: 'So:', unfinished: mark }; return s; };
  r = await scene('ended-cap', [{ snapshot: 'dock' }, go, { snapshot: 'gone' }, { wait: 30 }], { seed });
  assert.equal(find(r.snapshots.gone, { t: 'dock' }), null, 'it leaves at the tap');
  assert.equal(find(r.snapshots.dock, { t: 'notice', in: { t: 'dock' } }).p.text, mark.reason);
  assert.deepEqual(called(r, 'POST', /\/runs\/52\/unfinished\/continue$/), [{ at: mark.at }]);
  assert.equal(called(r, 'POST', /\/runs\/52\/message$/).length, 0);
  r = await scene('ended-cap', [go, { wait: 30 }], { seed: (s) => ({ ...seed(s), routes: [['POST', '/unfinished/continue$', { error: 'it no longer waits to go on' }, 409]] }) });
  assert.equal(find(r.tree, { t: 'dock' }), null);
  r = await scene('ended-cap', [go, { wait: 30 }], { seed: (s) => ({ ...seed(s), routes: [['POST', '/unfinished/continue$', { error: 'the model provider is not set' }, 500]] }) });
  assert.deepEqual(all(find(r.tree, { t: 'dock' }), { t: 'notice' }).map((n) => n.p.tone), ['danger', 'warn'], 'refused: why, and it is back');
  r = await scene('ended-stopped');
  assert.equal(find(r.tree, { t: 'dock' }), null, 'the person stopped it: nothing to say about it');
  assert.deepEqual(find(r.tree, { t: 'composer' }).p.replies.map((x) => x.label), ['Go on']);
});

test('where the reader left off: it opens at New; the way back to the end counts what came, and only once they are away', async () => {
  const id = 51, T = { t: 'transcript', p: { follow: true } };
  const r = await scene('news', [{ snapshot: 'open' }, { event: [T, 'edge', { edge: 'end', at: false }] }, { wait: 20 }, { snapshot: 'away' },
    push('message', id, { id: 99001, seq: 9001, runId: id, role: 'assistant', content: 'And one more.', created: now }), { wait: 30 }, { snapshot: 'more' }, { event: [T, 'latest', {}] }, { wait: 30 }, { snapshot: 'back' }]);
  const t = (n) => find(r.snapshots[n], T);
  const s = t('open');
  assert.deepEqual(s.c.map((n) => (n.t === 'separator' ? n.p.text || 'day' : n.t)), ['day', 'message', 'message', 'New', 'toolcard', 'steps', 'message']);
  assert.match(s.p.anchor, /new$/, 'it opens there');
  assert.equal(s.p.latest, undefined, 'the app hasn\'t said yet whether the end is in view');
  assert.deepEqual(t('away').p.latest, {}, 'the arrow alone: nothing came');
  assert.deepEqual(t('more').p.latest, { count: 1 });
  assert.equal(t('back').p.latest, undefined);
  assert.notEqual(t('back').p.scrollTo, t('open').p.scrollTo, 'a jump');
});

test('a message about words of the conversation: a chip, the caret, a quote at the head of what is sent; one queued is a chip that can be taken back', async () => {
  let r = await scene('asked-about', [{ snapshot: 'asked' }, { event: [{ t: 'composer' }, 'send', { value: 'Since when?' }] }, { wait: 30 }, { snapshot: 'sent' }]);
  const c = find(r.snapshots.asked, { t: 'composer' });
  assert.deepEqual(c.p.context, [{ id: 'quote', label: 'every session older than a month was re…', icon: 'quote' }]);
  assert.ok(c.p.focus, 'the caret is in the box');
  assert.deepEqual([c.p.style, c.p.dictate], ['box', true]);
  assert.equal(called(r, 'POST', /\/message$/)[0].text, '> every session older than a month was refused\n\nSince when?');
  assert.equal(find(r.snapshots.sent, { t: 'composer' }).p.context, undefined);
  r = await scene('queued', [{ event: [{ t: 'composer' }, 'context', { id: 'queued:7' }] }, { wait: 30 }], { seed: (s) => ({ ...s, routes: [...s.routes, ['DELETE', '/runs/50/inbox/7$', { ok: true }]] }) });
  assert.equal(called(r, 'DELETE', /\/inbox\/7$/).length, 1);
  assert.equal(find(r.tree, { t: 'composer' }).p.value, 'also look at the refresh tokens\n\nSince when is it like that, and who else calls it?', 'back in the box, before what stood there');
  r = await scene('chat-plain');
  assert.deepEqual(find(r.tree, { t: 'composer' }).p.replies.map((x) => x.label), ['Yes', 'No'], 'a plain question: answered by a tap');
  assert.deepEqual(all(r.tree.root, { t: 'message', p: { role: 'user' } }).map((m) => [m.p.text, m.p.quote?.text]), [['Three names for a grey cat, please.', undefined], ['Which one would you take?', 'Ash, Pewter, or Smoke.']]);
});

test('the person\'s last message once more: back in the box; the one before it can\'t be', async () => {
  const r = await scene('chat-plain', [{ tap: { t: 'button', p: { label: 'Edit and send again' } } }, { wait: 20 }]);
  assert.equal(all(r.tree.root, { t: 'button', p: { label: 'Edit and send again' } }).length, 1);
  assert.match(find(r.tree, { t: 'composer' }).p.value, /Which one would you take\?$/);
});

test('the title opens the details: the name in place, what it has, what it runs on, who sees it, what ends it; the ⋯ has five things', async () => {
  const r = await scene('details', [{ snapshot: 'open' }, { event: [{ t: 'field', p: { label: 'Title' } }, 'input', { value: 'The token check' }] }, { event: [{ t: 'field', p: { label: 'Title' } }, 'submit', { value: 'The token check' }] }, { wait: 30 }, { snapshot: 'renamed' },
    { tap: { t: 'row', p: { title: 'Files' } } }, { wait: 30 }, { snapshot: 'files' }]);
  const s = find(r.snapshots.open, { t: 'sheet', p: { title: 'Details' } });
  assert.deepEqual(all(s, { t: 'row' }).map((x) => [x.p.title, x.p.detail]).filter(([t]) => t !== 'Diagnose'), [['Files', '2'], ['Memory', '1'], ['Class', 'Internal'], ['Tokens spent', '78k'], ['Share', 'Private']]);
  assert.deepEqual(labels(s), ['Done', 'Compact', 'Learn a skill from it', 'Archive', 'Delete']);
  assert.ok(find(s, { t: 'picker', p: { label: 'Model' } }));
  assert.deepEqual(called(r, 'PATCH', /\/runs\/50$/), [{ title: 'The token check' }]);
  assert.equal(chat(r.snapshots.renamed) && find(r.snapshots.renamed, { t: 'screen', p: { title: 'The token check' } }) !== null, true);
  assert.equal(find(r.snapshots.files, { t: 'sheet', p: { title: 'Details' } }), null, 'a place of it: the sheet goes, its screen comes');
  assert.ok(find(r.snapshots.files, { t: 'screen', p: { title: 'Files' } }));
  const bar = all(r.snapshots.open.root, { t: 'menu', p: { label: 'More' } }).pop();
  assert.deepEqual(labels(bar), ['New chat', 'Files 2', 'Share', 'Compact', 'Details']);
});

test('someone who may only read: no words to put in, no answers to give', async () => {
  const r = await scene('view-only-turn');
  const c = find(r.tree, { t: 'composer' });
  assert.deepEqual([c.p.disabled, c.p.placeholder, c.p.dictate], [true, 'View only', false]);
  const last = find(r.tree, { t: 'transcript', p: { follow: true } }).c.at(-1);
  assert.deepEqual([labels(last).includes('Quote'), last.p.selectionMenu], [false, undefined]);
});

test('subagents started together are one line by their names; each its own, what it is at, its answer and its steps once opened', async () => {
  const kid = { access: 'owner', run: { id: 63, title: 'calendar', status: 'running', parentId: 61, rootId: 61 }, steps: [], links: [],
    messages: [{ id: 1, seq: 1, runId: 63, role: 'user', content: 'Look through the calendar', created: now - 90 },
      { id: 2, seq: 2, runId: 63, role: 'assistant', content: '', created: now - 80, toolCalls: [{ id: 'z1', type: 'function', function: { name: 'read', arguments: '{"path":"/work/cal.ics"}' } }] }, { id: 3, seq: 3, runId: 63, role: 'tool', toolCallId: 'z1', name: 'read', content: '(running…)', created: now - 80 }] };
  const r = await scene('kids-open', [open({ t: 'toolcard', p: { title: 'calendar' } }), { wait: 60 }], { seed: (s) => { s.views[63] = kid; return s; } });
  const crowd = all(r.tree.root, G)[1];
  assert.deepEqual([crowd.p.title, crowd.p.detail, crowd.p.live, crowd.p.open], ['mail, calendar, books', '0 of 3 done', 'needs', true]);
  assert.deepEqual(crowd.c.map((n) => n.p.title), ['mail: needs your approval', 'calendar: Reading a file', 'books']);
  const inner = find(crowd.c[1], G);
  assert.deepEqual([inner.p.title, inner.c.at(-1).p.title], ['Reading a file', 'Reading work/cal.ics']);
  assert.equal(find(r.tree, { t: 'dock' }) !== null, true);
  // one whose steps nobody read says what the conversation's own `now` said of it
  const q = await scene('kids-open', [push('run', 61, { id: 61, status: 'awaiting', now: 'books: Look up open invoices' }), { wait: 30 }, push('run', 61, { id: 61, status: 'awaiting', now: 'calendar: List the week' }), { wait: 30 }]);
  assert.deepEqual(all(q.tree.root, G)[1].c.map((n) => n.p.title), ['mail: needs your approval', 'calendar: Listing the week', 'books: Looking up open invoices']);
  assert.equal(called(q, 'GET', /\/runs\/6[234]\/view/).length, 0, 'no steps were read for it');
});

test('a turn longer than what is held: how many steps so far, and older pages are read for a reader who asks, not for a short screen', async () => {
  const page = (from) => ({ messages: Array.from({ length: 6 }, (_, i) => (i % 2 ? { id: from + i, seq: from + i, runId: 50, role: 'tool', content: 'ok', toolCallId: `c${from + i - 1}`, name: 'bash', created: now - 4000 + from + i }
    : { id: from + i, seq: from + i, runId: 50, role: 'assistant', content: '', created: now - 4000 + from + i, toolCalls: [{ id: `c${from + i}`, type: 'function', function: { name: 'bash', arguments: '{"command":"make"}' } }] })), steps: [], links: [], messageFiles: {}, hasOlder: true, nextBefore: from, compacted: 0 });
  const T = { t: 'transcript', p: { follow: true } }, more = { event: [T, 'more', {}] };
  const seed = (s) => { s.views[50] = { ...s.views[50], messages: page(700).messages.concat([{ id: 706, seq: 706, runId: 50, role: 'assistant', content: 'Done.', created: now }]) }; s.pages = { 50: { hasOlder: true, nextBefore: 700, compacted: 0 } };
    s.routes = [...s.routes, ...Array.from({ length: 20 }, (_, i) => 694 - i * 6).map((n) => ['GET', `/runs/50/view\\?limit=60&bytes=131072&before=${n + 6}&part=transcript$`, page(n)])]; return s; };
  const r = await scene('turn-done', [{ wait: 100 }, { snapshot: 'open' }, more, { wait: 20 }, more, { wait: 20 }, more, { wait: 20 }, { snapshot: 'short' }, { tap: { t: 'toolcard', p: { title: 'Earlier messages' } }, type: 'open' }].slice(0, 9), { seed });
  const g = find(r.snapshots.open, G);
  assert.deepEqual([g.p.title, / and more$/.test(g.p.detail)], ['Worked', true]);
  const t = find(r.snapshots.short, T);
  assert.deepEqual([t.p.older, t.c[0].p.title], [false, 'Earlier messages'], 'three pages unasked: from there on the reader asks');
  assert.equal(all(r.snapshots.short.root, G)[0].k, g.k, 'the same line, longer');
});

test('an iPad: Files and Share beside the ⋯, everything else the same', async () => {
  const r = await scene('turn-done', [], { caps: WIDE });
  const bar = all(r.tree.root, { t: 'screen', p: { title: 'Fix the token check' } }).pop().c.find((c) => c.t === 'toolbar');
  assert.deepEqual(bar.c.map((c) => c.p.label), ['Files', 'Share', 'More']);
});

const T = { t: 'transcript', p: { follow: true } };
test('what a search found: the conversation opens there, the turn unfolded when it is a step, and the button goes back to the end', async () => {
  let r = await scene('found-step');
  let t = find(chat(r.tree), T);
  const g = t.c.find((n) => n.t === 'steps');
  assert.equal(g.p.open, true);
  assert.match(t.p.scrollTo, new RegExp(`^${t.p.anchor}#`), 'it starts at the turn');
  const said = g.c.findIndex((n) => n.t === 'message' && n.p.text.startsWith('Dates are compared as strings'));
  assert.equal(said, 3, `after "N earlier steps" and two steps: ${g.c.map((n) => n.p.title || n.p.text)}`);
  assert.match(g.c[0].p.title, /^\d+ earlier steps$/);

  r = await scene('found-far', [{ snapshot: 'there' }, { event: [T, 'edge', { edge: 'end', at: false }] }, { wait: 20 }, { snapshot: 'away' },
    { event: [T, 'edge', { edge: 'end', at: true }] }, { wait: 60 }, { snapshot: 'down' }, { event: [T, 'edge', { edge: 'end', at: false }] }, { event: [T, 'latest', {}] }, { wait: 60 }, { snapshot: 'end' }]);
  const at = (n) => find(chat(r.snapshots[n].root), T), words = (n) => at(n).c.filter((x) => x.t === 'message').map((x) => x.p.text);
  const views = r.calls.filter((c) => /\/runs\/50\/view\?/.test(c.url)).map((c) => c.url.split('view')[1]);
  assert.match(views[1], /^\?limit=32&before=\d+&part=transcript$/, 'one page is read, around it');
  const key = at('there').p.anchor, i = at('there').c.findIndex((n) => n.t === 'message' && n.p.text.startsWith('Package 21 '));
  assert.ok(i > 1 && i < at('there').c.length - 2, 'what was said before it and after');
  assert.ok(at('there').c[i].k.endsWith(key), `${at('there').c[i].k} is where it starts`);
  assert.equal(at('there').p.scrollTo, `${key}#0`);
  assert.deepEqual(at('there').p.latest, {}, 'the end isn\'t held: the way to it is there at once');
  assert.ok(!words('there').some((x) => x.startsWith('Package 90 ')), 'the end is not held');
  assert.deepEqual(at('away').p.latest, {}, 'the way back to it');
  assert.ok(words('down').length > words('there').length, 'reading down brings what follows');
  assert.ok(words('end').at(-1).startsWith('Package 90 '));
  assert.match(at('end').p.scrollTo, /^end#1$/);
  assert.equal(at('end').p.anchor, undefined);
});

test('what a search found in a subagent opens its conversation; what a summary took out opens at the end, and says so', async () => {
  const far = (m) => (s) => ({ ...s, hits: { 50: { ...s.hits[50], ...m } } });
  let r = await scene('found-step', [], { seed: (s) => ({ ...far({ run: 77, msgId: 77002, seq: 2 })(s), views: { ...s.views, 77: { ...s.views[50], run: { ...s.views[50].run, id: 77, rootId: 50, parentId: 50, title: 'The helper' },
    messages: [{ id: 77001, runId: 77, seq: 1, role: 'user', content: 'Compare.', created: now }, { id: 77002, runId: 77, seq: 2, role: 'assistant', content: 'As strings.', created: now }] } } }) });
  assert.equal(chat(r.tree).p.title, 'The helper');
  r = await scene('found-far', [], { seed: far({ msgId: 1, seq: 1, compacted: true }) });
  assert.equal(r.calls.filter((c) => /\/runs\/50\/view\?.*before=/.test(c.url) && /limit=32/.test(c.url)).length, 0, 'nothing is read for it');
  assert.match(find(chat(r.tree), T).p.scrollTo, /^end#/);
});
