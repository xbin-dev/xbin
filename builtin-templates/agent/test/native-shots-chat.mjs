// native-shots-chat.mjs — the scenes of a conversation for native-shots.mjs
// (D425): a turn at work and done, folded and opened, what waits docked, a
// turn that stopped, where the reader left off, a coding agent's. Each seed
// is one conversation the backend's stub answers.
import { SCENES as COMPACTED } from './compacted-seeds.mjs';

const T = (id, name, args) => ({ id, type: 'function', function: { name, arguments: JSON.stringify(args) } });

/** chatScenes({NOW}) → {name: [state, steps, change]}; change(seed) adds the conversation to a seed. */
export function chatScenes({ NOW }) {
  const tap = (m) => ({ tap: m });
  const now = Math.floor(NOW / 1000);
  // conv: a seed with one conversation: f(api) writes its rows, `t` the seconds before now
  const conv = (id, run, f, extra = {}) => (s) => {
    const messages = [], steps = [], links = [];
    let t = now - (run.ago || 600), n = 0, c = 0;
    const row = (role, content, x = {}) => { n++; messages.push({ id: id * 1000 + n, runId: id, seq: n, role, content, created: t, ...x }); return messages.at(-1); };
    const api = {
      wait: (secs) => { t += secs; },
      at: (secs) => { t = now - secs; },
      user: (text, x) => row('user', text, { sender: 'admin', ...x }),
      say: (text, x) => row('assistant', text, x),
      // calls: [name, args, result (null: running)]
      work: (text, calls, x = {}) => {
        const tc = calls.map(([name, args]) => T(`k${id}-${++c}`, name, args));
        row('assistant', text, { toolCalls: tc, ...x });
        calls.forEach(([name, , res], i) => { t += 2; row('tool', res === null ? '(running…)' : res ?? 'ok', { toolCallId: tc[i].id, name, ...(calls[i][3] ? { acp: calls[i][3] } : {}), ...(calls[i][4] ? { notice: calls[i][4] } : {}) }); });
        return tc;
      },
      step: (kind, detail) => { n++; steps.push({ id: id * 1000 + n, runId: id, kind, detail: JSON.stringify(detail), created: t }); },
      link: (l) => links.push({ parentId: id, mode: 'fg', ...l }),
    };
    f(api);
    const { ago, view = {}, others = {}, ...r } = { ...run, ...extra };
    const full = { id, rootId: id, parentId: 0, title: 'Fix the token check', status: 'idle', created: now - 900, ...r };
    return { ...s, runs: [{ ...full, activityMs: NOW - 60000 }, ...s.runs], views: { ...s.views, ...others, [id]: { access: 'owner', config: { pick: '' }, files: [], run: full, messages, steps, links, ...view } },
      routes: [...s.routes, ['GET', '/models$', { data: [{ id: 'qwen3-coder', ref: 'apps/llm-gw|qwen3-coder' }, { id: 'glm-5', ref: 'apps/llm-gw|glm-5' }] }]] };
  };
  const ANSWER = 'The check compared expiry dates as text, so a token from September sorted before one from August and every session older than a month was refused.\n\n**What I changed**\n\n- `store.go` parses both sides before it compares them\n- `auth_test.go` covers the turn of a month and a leap day\n\n```go\nif !exp.After(now) {\n\treturn ErrExpired\n}\n```\n\nAll 214 tests pass. The old tokens still in the table need nothing: they are read with the same parser.';
  const work = (a, { live = false, more = 0 } = {}) => {
    a.work('I will look at how the check works first.', [['grep', { pattern: 'ErrExpired', path: 'internal' }, 'internal/auth/store.go:12: var ErrExpired\ninternal/auth/store.go:58: return ErrExpired']], { reasoning: 'The error says expired; find where that is decided.', reasoningMs: 3200 });
    a.wait(6);
    a.work('', [['read', { path: '/work/api/internal/auth/store.go' }, '  1\tpackage auth\n  2\t\n  3\timport "time"'], ['read', { path: '/work/api/internal/auth/auth_test.go' }, '  1\tpackage auth']]);
    a.wait(9);
    for (let i = 0; i < more; i++) { a.work('', [[i % 3 ? 'read' : 'bash', i % 3 ? { path: `/work/api/internal/pkg${i}/file.go` } : { command: `go vet ./internal/pkg${i}` }, i % 3 ? '  1\tpackage p' : '[exit 0 · 2s · job 9]']]); a.wait(5); }
    a.work('Dates are compared as strings. That is it.', [['edit', { path: '/work/api/internal/auth/store.go', old_string: 'exp < now', new_string: '!exp.After(now)', summary: 'Compare the dates as dates' }, 'edited /work/api/internal/auth/store.go (1 replacement)']]);
    a.wait(8);
    a.work('', [['bash', { command: 'go test ./internal/auth/...', summary: 'Run the auth tests' }, '--- FAIL: TestLeapDay (0.00s)\n    auth_test.go:88: got expired\nFAIL\n[exit 1 · 14s · job 3]']]);
    a.wait(20);
    a.work('', [['edit', { path: '/work/api/internal/auth/store.go', old_string: 'a', new_string: 'b', summary: 'Parse both sides in UTC' }, 'edited']]);
    if (live) { a.work('', [['bash', { command: 'go test ./...', summary: 'Run all the tests' }, null]]); return; }
    a.wait(14);
    a.work('', [['bash', { command: 'go test ./...', summary: 'Run all the tests' }, 'ok  \tapi/internal/auth\t0.412s\n[exit 0 · 31s · job 4]']]);
    a.wait(30);
  };
  const ASK = 'Sessions expire at random since Tuesday, some after a day. Find out why and fix it.';
  const done = (o) => (a) => { a.user(ASK); a.wait(2); work(a, o); a.say(ANSWER, { usage: { prompt_tokens: 41000, completion_tokens: 12400 } }); };
  const G = { t: 'steps' }; // the first group
  const open = (m = G) => ({ event: [m, 'toggle', { open: true }] });
  const approval = (id, toolCalls, since, x = {}) => ({ id, status: 'waiting_input', pendingState: { kind: 'approval', park: 'p' + id, since, toolCalls, ...x } });
  const kid = (id, label, child, x = {}) => ({ id: id + 500, childId: id, toolCallId: x.call, state: 'running', label, child: { id, title: label, parentId: 61, rootId: 61, llmCalls: 4, ...child }, ...x });
  const POST = T('a', 'xbin_call', { method: 'POST', path: '/api/apps/books/reminders', body: { invoice: 17, to: 'accounts@acme.example', subject: 'Invoice 17 is 31 days late' }, summary: 'Send the reminder for invoice 17' });
  const kids = (a, one) => {
    a.user('Go through mail, calendar and the books for anything late, and send what has to be sent.'); a.wait(3);
    const tc = a.work('Three places to look, so three helpers.', [['subagent_spawn', { task: 'Look through the mail for anything late', label: 'mail' }, '(waiting for subagent #62…)'], ['subagent_spawn', { task: 'Look through the calendar', label: 'calendar' }, '(waiting for subagent #63…)'], ['subagent_spawn', { task: 'Look through the books', label: 'books' }, '(waiting for subagent #64…)']]);
    a.link(kid(62, 'mail', approval(62, [T('m', 'mcp:mail:send_message', { to: 'ada@example.com', subject: 'Your invoice', body: 'Hello Ada,\nthe invoice of May is still open.' })], NOW - 40000), { call: tc[0].id }));
    a.link(kid(63, 'calendar', { status: 'running' }, { call: tc[1].id }));
    a.link(kid(64, 'books', one ? { status: 'running' } : approval(64, [POST], NOW - 20000), { call: tc[2].id }));
  };
  const H = (x) => ({ provider: 'claude', name: 'Claude Code', state: 'working', steering: true, modes: { current: 'default', available: [{ id: 'default', name: 'Ask first' }, { id: 'acceptEdits', name: 'Accept edits' }] },
    usage: { used: 128000, size: 200000, cost: { amount: 0.42, currency: 'USD' } }, plan: { entries: [{ content: 'Read the router', status: 'completed' }, { content: 'Move the users routes', status: 'in_progress' }, { content: 'Update the tests', status: 'pending' }] }, ...x });
  const coder = (a, { live = true } = {}) => {
    a.user('Split the router into one file per resource.'); a.wait(2);
    a.say('I will read the router first.');
    a.work('', [['acp:read', {}, 'done', { kind: 'read', title: 'Read router.go', status: 'completed', locations: [{ path: '/work/api/router.go' }] }]]); a.wait(5);
    a.say('Users first: they have the fewest callers.');
    a.work('', [['acp:edit', {}, 'edited', { kind: 'edit', title: 'Edit users.go', status: 'completed', diffs: [{ path: 'users.go', status: 'added', add: 24, del: 0, patch: '@@ -0,0 +1,3 @@\n+package api\n+\n+func users() {}' }] }]]); a.wait(8);
    a.work('', [['acp:execute', { command: 'go vet ./...' }, live ? '(running…)' : 'ok', { kind: 'execute', title: 'go vet ./...', status: live ? 'in_progress' : 'completed', rawInput: { command: 'go vet ./...' }, ...(live ? {} : { exitCode: 0, output: '' }) }]]);
  };
  const long = 'Work out why the nightly import of orders from the old shop stops half way through on Mondays and only on Mondays';
  // a conversation opened from the search: what was said is the last thing with `words` in it
  const LIST = { t: 'screen', p: { title: 'Chats' } };
  const found = (q) => [{ event: [LIST, 'search', { value: q }] }, { wait: 250 }, tap({ t: 'row', in: LIST, p: { title: 'Fix the token check' } }), { wait: 60 }];
  const hit = (list, words) => { const m = list.findLast((x) => ['user', 'assistant'].includes(x.role) && x.content.includes(words)); return { msgId: m.id, seq: m.seq, snippet: `…${m.content.slice(0, 60).replace(words, `«${words}»`)}…` }; };
  // ninety turns, of which a page is read; the pages around `words` answer as the backend's do
  const ninety = (words) => (s) => {
    const x = conv(50, { ago: 90000 }, (a) => { for (let i = 1; i <= 90; i++) { a.user(`What does package ${i} do?`); a.wait(2); a.work('', [['read', { path: `/work/api/pkg${i}/doc.go` }, '  1\tpackage p']]); a.wait(4); a.say(`Package ${i} keeps the records of ${i % 7 ? 'orders' : 'invoices'}. It has ${i} files and no tests.`); a.wait(900); } })(s);
    const v = x.views[50], all = v.messages, h = hit(all, words);
    const page = (before, n) => { const o = all.filter((m) => m.seq < before), ms = o.slice(-n); return { ...v, messages: ms, hasOlder: o.length > ms.length, ...(o.length > ms.length ? { nextBefore: ms[0].seq } : {}) }; };
    const at = (before, n) => ['GET', `/runs/50/view\\?limit=${n}(&bytes=\\d+)?&before=${before}&`, page(before, n)];
    return { ...x, hits: { 50: h }, pages: { 50: page(Infinity, 60) }, routes: [...x.routes, at(h.seq + 16, 32), at(h.seq + 76, 60), at(h.seq - 16, 60)] };
  };
  // a permission of the coding agent's; the rule is the backend's: calls of this kind with this very title
  const permit = (title, command, always) => [{ hash: 'c=70' }, [], conv(70, { title: 'Split the router', status: 'waiting_input', engine: 'harness', harness: H(), ago: 70, pendingState: { kind: 'approval', park: 'pk', since: NOW, toolCalls: [{ function: { name: 'acp:execute' } }],
    harness: { pid: '1', callId: 'k70-4', tool: { kind: 'execute', title, command }, rule: { kind: 'execute', title },
      options: [{ optionId: 'a', name: 'Allow once', kind: 'allow_once' }, { optionId: 'b', name: always, kind: 'allow_always' }, { optionId: 'c', name: 'Reject', kind: 'reject_once' }] } } }, (a) => coder(a, { live: false }))];
  // a compaction's line (test/compacted-seeds.mjs), the turns it folded not held
  const folded = (name, status = 'idle') => [{ hash: 'c=50' }, [], (s) => { const run = { id: 50, title: 'Late orders', status, activityMs: NOW - 60000, readMs: NOW }, d = Math.floor(Date.now() / 1000) - now, v = COMPACTED[name]();
    const at = (x) => ({ ...x, runId: 50, created: x.created - d });
    return { ...s, runs: [run], views: { 50: { ...v, run, messages: v.messages.filter((m) => !m.compacted).map(at), steps: v.steps.map(at) } } }; }];
  // an automation's run that told its person something: what they come here for from the notification
  const told = (notice, args = { title: 'Pay invoice 17 by Friday', body: '4 200 € to Acme, 31 days late.', needs: true, key: 'invoice-17' }) => [{ hash: 'c=54' }, [], conv(54, { title: 'Late invoices', origin: 'schedule', originId: 3, ago: 7200 }, (a) => {
    a.user('Look for invoices that are late and tell me.', { origin: 'schedule', label: 'Late invoices', sender: '' }); a.wait(3);
    a.work('', [['xbin_call', { method: 'GET', path: '/api/apps/books/invoices?open=1', summary: 'Look up open invoices' }, 'HTTP 200\n[{"id":17}]']]); a.wait(4);
    a.work('', [['notify_user', args, 'Listed in admin\'s notifications as important. Opening it opens this conversation.', undefined, notice]]); a.wait(2);
    a.say('Invoice 17 from Acme is 31 days late: 4 200 €. The others are paid.');
  })];
  return {
    'told': told({ id: 9, state: 'open', level: 'important', needs: true }),
    'told-know': told({ id: 9, state: 'open', level: 'normal', needs: false }, { title: 'The import of orders was switched off', body: 'It failed five times since Monday.' }),
    'told-done': told({ id: 9, state: 'done', level: 'important', needs: true, by: 'agent', at: NOW - 60000 }),
    'compacted': folded('asked'),
    'compacted-cannot': folded('cannot'),
    'compacted-undone': folded('undone'),
    'turn-done': [{ hash: 'c=50' }, [], conv(50, {}, done())],
    'turn-open': [{ hash: 'c=50' }, [open(), { event: [{ t: 'toolcard', p: { title: 'Ran the auth tests' } }, 'toggle', { open: true }] }], conv(50, {}, done())],
    'turn-live': [{ hash: 'c=50' }, [], conv(50, { status: 'running', ago: 84 }, (a) => { a.user(ASK); a.wait(2); work(a, { live: true }); })],
    'turn-live-open': [{ hash: 'c=50' }, [open()], conv(50, { status: 'running', ago: 640, title: long }, (a) => { a.user(ASK); a.wait(2); work(a, { live: true, more: 50 }); })],
    'lone': [{ hash: 'c=50' }, [open({ t: 'toolcard', p: { title: 'Ran go vet ./...' } })], conv(50, {}, (a) => { a.user('Is it clean?'); a.wait(2);
      a.work('', [['bash', { command: 'go vet ./...' }, 'store.go:12: unreachable code\n[exit 1 · 9s · job 3]']], { reasoning: 'Vet says it soonest, and it takes no build of the tests.', reasoningMs: 2100 }); a.wait(9); a.say('Nearly: `store.go` has a line nothing reaches.'); a.wait(60);
      a.user('And who wrote it?'); a.wait(2); a.say('Nora, in March.', { reasoning: 'The blame of store.go line 12 was in the last answer.', reasoningMs: 4000 }); a.wait(60); a.user('Read it again.'); a.wait(2); a.work('', [['read', { path: 'store.go' }, 'package auth']]); a.wait(1); a.say('Done.'); })],
    'turn-begins': [{ hash: 'c=50' }, [{ call: ['push', { type: 'text', run: 50, root: 50, data: { text: ANSWER.slice(0, 84) } }] }, { wait: 900 }], conv(50, { status: 'running', ago: 110 }, (a) => { a.user(ASK); a.wait(2); work(a); })],
    'turn-writing': [{ hash: 'c=50' }, [{ call: ['push', { type: 'text', run: 50, root: 50, data: { text: ANSWER.slice(0, 330) } }] }], conv(50, { status: 'running', ago: 110 }, (a) => { a.user(ASK); a.wait(2); work(a); })],
    'turn-first': [{ hash: 'c=50' }, [], conv(50, { status: 'running', ago: 3 }, (a) => a.user(ASK))],
    'chat-plain': [{ hash: 'c=51' }, [], conv(51, { title: 'Names for the cat', ago: 90000 }, (a) => {
      a.user('Three names for a grey cat, please.'); a.wait(4); a.say('Ash, Pewter, or Smoke.', { reasoning: 'Short, grey things.', reasoningMs: 2100 });
      a.at(3600); a.user('> Ash, Pewter, or Smoke.\n\nWhich one would you take?'); a.wait(3); a.say('Pewter: nobody else in the street has one. Should I look up what a chip for it costs?');
    })],
    'news': [{ hash: 'c=51' }, [], conv(51, { title: 'Late invoices', ago: 200000, view: { readMs: NOW - 5000000 } }, (a) => {
      a.user('Tell me every morning what is late.'); a.wait(9); a.say('I will look every morning at eight.');
      a.at(3600); a.user('late.', { origin: 'schedule', label: 'What is late', sender: '' }); a.wait(5); a.work('', [['xbin_call', { method: 'GET', path: '/api/apps/books/invoices?open=1' }, 'HTTP 200\n[]'], ['xbin_call', { method: 'GET', path: '/api/apps/mail/inbox' }, 'HTTP 200\n[]']]); a.wait(12);
      a.say('Two things are late:\n\n- **Invoice 17**, 31 days, 4 200 €\n- The answer to Ada about the lease, since Friday');
    })],
    'dock-approval': [{ hash: 'c=60' }, [], conv(60, { title: 'Late invoices', ...approval(60, [POST], NOW - 9000), ago: 60 }, (a) => { a.user('Send a reminder for what is late.'); a.wait(2); a.work('', [['xbin_call', { method: 'GET', path: '/api/apps/books/invoices?open=1', summary: 'Look up open invoices' }, 'HTTP 200\n[{"id":17}]']]); a.wait(4); a.work('Invoice 17 is 31 days late.', [['xbin_call', JSON.parse(POST.function.arguments), '(awaiting your approval)']]); })],
    'dock-command': [{ hash: 'c=60' }, [], conv(60, { title: 'Clean the build', ...approval(60, [T('b', 'bash', { command: 'find . -name "*.o" -newer Makefile -print0 | xargs -0 rm -f\nrm -rf build dist\nmake clean\nmake -j8 all' })], NOW - 9000), ago: 30 }, (a) => { a.user('Build it from nothing.'); a.wait(2); a.work('', [['bash', { command: 'make' }, '(awaiting your approval)']]); })],
    'dock-three': [{ hash: 'c=61' }, [], conv(61, { title: 'What is late', status: 'awaiting', ago: 100 }, (a) => kids(a))],
    'kids-open': [{ hash: 'c=61' }, [open()], conv(61, { title: 'What is late', status: 'awaiting', ago: 100 }, (a) => kids(a, true))],
    'ended-error': [{ hash: 'c=52' }, [], conv(52, { status: 'error', title: 'Nightly import' }, (a) => { a.user('Import the orders.'); a.wait(3); a.work('', [['bash', { command: './import' }, 'error: exit 2'], ['read', { path: 'a' }]]); a.wait(9); a.step('error', { error: 'The model provider refused the call: this month\'s allowance is used up. Your admin can raise it.', more: 'HTTP 402 insufficient_quota' }); })],
    'ended-cap': [{ hash: 'c=52' }, [], conv(52, { title: 'Nightly import', result: 'stopped after 40 steps in one turn (maxTurnSteps) — send a message to continue' }, (a) => { a.user('Import the orders.'); a.wait(3); a.work('', [['bash', { command: './import' }], ['read', { path: 'a' }]]); a.wait(9); a.step('note', { text: 'stopped after 40 steps in one turn (maxTurnSteps) — send a message to continue' }); })],
    'ended-stopped': [{ hash: 'c=52' }, [], conv(52, { title: 'Nightly import', result: 'interrupted by the owner' }, (a) => { a.user('Import the orders.'); a.wait(3); a.work('', [['bash', { command: './import' }, '(interrupted by the owner)'], ['read', { path: 'a' }]]); a.wait(9); a.step('note', { text: 'interrupted by the owner' }); })],
    'made': [{ hash: 'c=53' }, [], conv(53, { title: 'The Q3 report' }, (a) => { a.user('Make the Q3 report as a page and a workbook.'); a.wait(3); a.work('', [['sheet_write', { path: 'q3.xlsx' }], ['render_html', { path: 'q3.html' }]]); a.step('render', { path: 'q3.xlsx.html', version: 2, doc: 'q3.xlsx', docVersion: 2 }); a.step('render', { path: 'q3.html', version: 3, bytes: 23110 }); a.wait(9); a.say('Both are here. The page has the three charts; the workbook has the numbers behind them.'); })],
    'asked-about': [{ hash: 'c=50' }, [{ event: [{ t: 'message', p: { role: 'assistant' }, in: { t: 'transcript' } }, 'selection', { id: 'ask', text: 'every session older than a month was refused' }] }], conv(50, {}, (a) => { a.user(ASK); a.wait(4); a.say(ANSWER); })],
    'jump': [{ hash: 'c=50' }, [{ event: [{ t: 'transcript', p: { follow: true } }, 'edge', { edge: 'end', at: false }] }, { call: ['push', { type: 'message', run: 50, root: 50, data: { id: 99001, seq: 9900, runId: 50, role: 'assistant', content: 'One more thing.', created: now } }] }], conv(50, {}, done())],
    'view-only-turn': [{ hash: 'c=50' }, [], conv(50, { view: { access: 'viewer' }, owner: 'bob' }, done())],
    'queued': [{ hash: 'c=50' }, [{ event: [{ t: 'composer' }, 'input', { value: 'Since when is it like that, and who else calls it?' }] }],
      conv(50, { status: 'running', ago: 84, view: { queued: [{ id: 7, text: 'also look at the refresh tokens' }] } }, (a) => { a.user(ASK); a.wait(2); work(a, { live: true }); })],
    'coder-live': [{ hash: 'c=70' }, [], conv(70, { title: 'Split the router', status: 'running', engine: 'harness', harness: H(), ago: 70 }, (a) => coder(a))],
    'coder-permit': permit('Apply the migration', 'psql -f migrations/0007_users.sql', 'Always allow psql'),
    'coder-always': permit('go test -run TestRouter ./...', 'go test -run TestRouter ./...', 'Always allow'),
    'coder-question': [{ hash: 'c=70' }, [], conv(70, { title: 'Split the router', status: 'waiting_input', engine: 'harness', harness: H(), ago: 70, pendingState: { kind: 'question', park: 'pk', since: NOW, harness: { eid: '1', message: 'Which router library should it use?', mode: 'form',
      schema: { type: 'object', required: ['lib'], properties: { lib: { type: 'string', title: 'Library', oneOf: [{ const: 'std', title: 'The standard library (Recommended)' }, { const: 'chi', title: 'chi' }, { const: 'gin', title: 'gin' }] } } } } } }, (a) => coder(a, { live: false }))],
    'coder-plan': [{ hash: 'c=70' }, [], conv(70, { title: 'Split the router', status: 'waiting_input', engine: 'harness', harness: H(), ago: 70, pendingState: { kind: 'approval', park: 'pk', since: NOW, toolCalls: [{ function: { name: 'acp:switch_mode' } }],
      harness: { pid: '1', planApproval: true, plan: '## The plan\n\n1. Move `users` into `users.go`\n2. Move `orders`, then `items`\n3. Delete what is left of `router.go`\n\nThe tests stay as they are: they call the handlers.', tool: { kind: 'switch_mode', title: 'Ready to code?' }, options: [{ optionId: 'a', name: 'Yes, and accept edits', kind: 'allow_always' }, { optionId: 'b', name: 'Yes, ask about each', kind: 'allow_once' }, { optionId: 'c', name: 'No, keep planning', kind: 'reject_once' }] } } }, (a) => coder(a, { live: false }))],
    'details': [{ hash: 'c=50' }, [{ event: [{ t: 'screen', p: { title: 'Fix the token check' } }, 'title', {}] }], conv(50, { completionTokens: 48200, promptTokens: 410000, cachedTokens: 380000, view: { files: [{ path: 'a' }, { path: 'b' }], memory: { goal: 'x' } } }, done())],
    'found-step': [{}, found('strings'), (s) => { const x = conv(50, {}, done({ more: 8 }))(s); return { ...x, hits: { 50: hit(x.views[50].messages, 'strings') } }; }],
    'found-far': [{}, found('Package 21 '), ninety('Package 21 ')],
    'halted': [{ hash: 'c=50' }, [], (s) => { const x = conv(50, {}, done())(s); return { ...x, routes: [...x.routes, ['GET', '/halt$', { on: true }]] }; }],
    'not-private': [{ hash: 'c=50' }, [{ wait: 60 }, tap({ t: 'button', p: { label: 'Open without sending' } })], conv(50, { owner: 'nora', hosted: { host: 'nora', state: 'active', resources: ['sandboxes', 'tiles'] },
      view: { access: 'participant', acl: { owner: 'nora', visibility: 'team', teamRole: 'participant', members: [{ user: 'admin', role: 'participant' }] } } }, done())],
    'coming': [{ hash: 'c=999' }, [], (s) => ({ ...s, runs: [{ id: 999, title: 'Fix the token check', status: 'idle', activityMs: NOW }, ...s.runs], hang: ['/runs/999/view'] })],
  };
}
