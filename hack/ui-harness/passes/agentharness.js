// hack/ui-harness/passes/agentharness.js — coding agents in the agent
// template (D147, plans/agtt-harness.md §7.2, §7.3, §8 U9), end to end
// on a real xbind: the seeded apps/agent with its `sandboxes` slot bound to
// apps/fakesbx (seed.sh), whose image advertises the scripted ACP agent
// "fake" (run.sh: FSB_HARNESS_FAKE = bin/fakeacp --steer --auto-mode
// --require-login --persist, a host process in a host-directory sandbox),
// and hack/fakeopenai scripting the AgTT agent ("harness fan out", "harness
// steer"). It drives the real UI, web and native (the reference renderer
// playing the app: /c/apps/agent/?native=1&preview=1), and asserts:
//   1. home → "Who answers" → Fake agent → a sandbox (the setup card's
//      Create) → "cards": a card per ACP kind; "todo": the 📋 plan pin; usage;
//   2. "perm": the permission card with the agent's own options → Allow
//      once → the turn completes; a rejection with feedback (the next
//      prompt); "plan": the plan approval;
//   3. "ask": the question form → answered;
//   4. a sandbox with no credentials: the sign-in card → the login terminal
//      (the terminal dock; `fake-code`) → "Signed in? Retry" → the held
//      prompt answers; the API-key method, the key never echoed; the
//      guided sign-in (D179: the fake signs in as Claude Code does —
//      fakebin/claude's `auth login` in the sandbox): the link joined from
//      its OSC 8 rows, a malformed code asked again, the right one answers
//      the held message, the sign-in's exec deleted, no Remember
//      (unpartitioned);
//   5. the AgTT agent: "harness fan out" → three coding agents → the
//      parent's child cards → the Coding agents board (chip, "needs you") →
//      a child's park answered from the board → "harness steer"; a person's
//      direct message to a child → the parent's notice;
//   6. #hctl: a bypass mode (⚠, confirmed, the owner's), Auto / Always
//      approve; Enter steers a running turn, ⌘⏎ interrupts it.
// Screenshots at 1280 and 480 px (and the native view at 390 × 844) go to
// out/agent-harness-*.png. The sandboxes not used for the sign-in shots are
// signed in by writing ~/.fakeacp/credentials in their HOME (the manager's
// files API, as the person).
const { login, log, shot, checker, noGocryptfs, settle } = require('../lib');

const URL = process.env.URL || 'http://127.0.0.1:8697';

const until = (page, fn, arg, timeout = 20000) => page.waitForFunction(fn, arg ?? null, { timeout, polling: 50 });
const text = (page, sel) => page.$$eval(sel, (els) => els.map((e) => e.textContent.replace(/\s+/g, ' ').trim()));
const call = (page, p, opt) => page.evaluate(async ([p, opt]) => {
  const r = await xbin.fetch(p, opt || {});
  const t = await r.text();
  let body = t;
  try { body = JSON.parse(t); } catch { /* text */ }
  return { status: r.status, body };
}, [p, opt]);
const json = (method, body) => ({ method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
const convId = (page) => page.evaluate(() => +(/c=(\d+)/.exec(location.hash)?.[1] || 0));
// say: a message typed and sent — once the page can send: while its last send is on its way it takes no other (Send
// is disabled for it), and a message's first effects can be on the page before that send's answer is
const say = async (a, t) => { await until(a, () => !document.getElementById('send').disabled); await a.fill('#msg', t); await a.press('#msg', 'Enter'); };
// answered: an assistant row (not the live draft) holding t
const answered = (a, t, timeout = 30000) => until(a, (t) => [...document.querySelectorAll('#timeline .msg.assistant:not(.live)')]
  .some((e) => e.textContent.includes(t)), t, timeout);
// resting: the open conversation's turn is over (Stop hidden)
const resting = (a, timeout = 20000) => until(a, () => document.getElementById('stop').hidden, null, timeout);
const viewOf = async (a, id) => (await call(a, `/api/apps/agent/runs/${id}/view`)).body;
const runOf = async (a, id) => (await viewOf(a, id)).run || {};

async function wide(a, w) {
  await a.setViewportSize({ width: w, height: 900 });
  await settle(a);
}
// both widths of the state on screen
async function shots(a, name) {
  await shot(a, `agent-harness-${name}`, { fullPage: false });
  await wide(a, 480);
  await a.waitForTimeout(150);
  await shot(a, `agent-harness-${name}-480`, { fullPage: false });
  await wide(a, 1280);
}

// home: "Who answers" → id ('agent': the built-in)
async function whoAnswers(a, id) {
  await a.click('#home');
  await a.waitForSelector('#abtn');
  if (!(await a.$('.clsmenu'))) await a.click('#abtn');
  await a.waitForSelector(`.clsmenu .mi[data-agent="${id}"]`);
  await a.click(`.clsmenu .mi[data-agent="${id}"]`);
  await until(a, () => !document.querySelector('.clsmenu'));
}

// newSandbox: the create form (the home's setup card's Create when it offers
// one, else the picker's ＋ New sandbox) → a sandbox with internet access,
// the next new chat's; signed: its HOME gets the fake agent's credentials.
async function newSandbox(a, name, { signed, viaSetup = false }) {
  if (viaSetup) await a.click('#hsetup-create');
  else {
    await whoAnswers(a, 'fake'); // at home, the picker of the sandboxes it fits
    await a.selectOption('#ssel', '+new');
  }
  await a.waitForSelector('#sbx-form');
  const form = { egress: await a.$eval('#sbxf-egress', (s) => s.value), name: await a.$eval('#sbxf-name', (s) => s.value) };
  await a.fill('#sbxf-name', name);
  await a.selectOption('#sbxf-egress', 'internet');
  await a.click('#sbxf-create');
  await until(a, (n) => [...document.querySelectorAll('#sbxdlg .sbxrow .nm')].some((e) => e.textContent.trim() === n) || !!document.querySelector('#sbxf-err'), name, 30000)
    .catch(async (e) => { // what the dialog showed instead, and what the manager says it has
      const shown = await a.evaluate(() => ({ rows: [...document.querySelectorAll('#sbxdlg .sbxrow .nm')].map((x) => x.textContent.trim()),
        msg: document.querySelector('#sbxdlg .msg, #sbxdlg .ok, #sbxdlg .hint')?.textContent?.trim().slice(0, 200) || '', busy: document.querySelector('#sbxf-create')?.textContent || '',
        form: !!document.querySelector('#sbx-form') })).catch((x) => x.message);
      const listed = await call(a, '/sandboxes?fresh=1').catch((x) => ({ error: x.message }));
      log(`agentHarness: no row ${name} in the dialog: ${JSON.stringify(shown)}; the list now: ${JSON.stringify(listed).slice(0, 600)}`);
      throw e;
    });
  const err = await a.$('#sbxf-err');
  if (err) throw new Error(`create ${name}: ${await err.textContent()}`);
  const ref = await a.$$eval('#sbxdlg .sbxrow', (els, n) => els.find((e) => e.querySelector('.nm').textContent.trim() === n).dataset.ref, name);
  await a.click('#sbx-close');
  const id = ref.split('|').pop();
  const box = (await call(a, `/api/apps/fakesbx/sbx/sandboxes/${id}`)).body;
  if (signed) {
    const put = await call(a, `/api/apps/fakesbx/sbx/sandboxes/${id}/files/content?path=${encodeURIComponent(box.home + '/.fakeacp/credentials')}&mkdirs=1`,
      { method: 'PUT', body: 'signed in by the UI harness\n' });
    if (put.status !== 200) throw new Error(`sign ${name} in: ${put.status} ${JSON.stringify(put.body)}`);
  }
  return { ref, id, name, home: box.home, form };
}

// start: at home, with the fake agent answering, in sandbox ref: say t → the
// new conversation's id
async function start(a, ref, t) {
  await whoAnswers(a, 'fake');
  if ((await a.$eval('#ssel', (s) => s.value)) !== ref) await a.selectOption('#ssel', ref);
  await until(a, (r) => document.getElementById('ssel').value === r, ref);
  const before = await convId(a);
  await say(a, t);
  await until(a, (b) => { const m = /c=(\d+)/.exec(location.hash); return m && +m[1] !== b; }, before, 20000);
  return convId(a);
}

// the cards of the open conversation, by ACP kind
const cards = (a) => a.$$eval('#timeline .tcard.hcard', (els) => els.map((e) => ({ kind: (e.dataset.tool || '').replace(/^acp:/, ''), status: e.dataset.status, k: e.dataset.k,
  hl: e.querySelector('.bxc-title')?.textContent.replace(/\s+/g, ' ').trim() || '', oc: e.querySelector('.bxc-oc')?.textContent.trim() || '',
  st: e.querySelector('.bxc-st')?.textContent.trim() || '' })));

// ---- 1. start, the transcript ----
async function transcript(a, check, box) {
  const id = await start(a, box.ref, 'cards');
  await answered(a, 'cards done');
  await resting(a);
  const cs = await cards(a);
  const kinds = cs.map((c) => c.kind);
  check(['read', 'edit', 'delete', 'move', 'search', 'execute', 'fetch', 'think', 'other'].every((k) => kinds.includes(k)) && cs.length === 9,
    `"cards": a card per ACP kind (${kinds.join(', ')})`);
  check(cs.every((c) => c.status === 'completed'), `every card completed (${cs.map((c) => c.status).join(', ')})`);
  const ex = cs.find((c) => c.kind === 'execute'), ed = cs.find((c) => c.kind === 'edit'), rd = cs.find((c) => c.kind === 'read');
  check(ex && ex.hl.includes('go test') && ex.oc === 'exit 0', `the execute card: its command and exit 0 (${ex && `${ex.hl} · ${ex.oc}`})`);
  check(ed && ed.hl === 'Edit hello.txt' && ed.oc === '+1 −1', `the edit card: its file and +1 −1 (${ed && `${ed.hl} · ${ed.oc}`})`);
  check(rd && rd.hl === 'Read hello.txt', `the read card: its file (${rd && rd.hl})`);
  // its monogram and who answers; at rest no state is said
  const chip = await a.$eval('#hchip', (e) => JSON.stringify([e.querySelector('.kind')?.textContent.trim(), e.querySelector('.w')?.textContent.trim(), document.querySelector('#top .hstate')?.textContent.trim() || ''])).catch(() => '');
  check(chip === JSON.stringify(['FA', 'Fake agent (tests)', '']), `the head's mark: who answers, and no state at rest (${chip})`);
  // open the edit's patch and the command's output
  await a.click('#timeline .tcard[data-tool="acp:edit"] summary');
  await a.click('#timeline .tcard[data-tool="acp:execute"] summary');
  await a.waitForSelector('#timeline .tcard[data-tool="acp:edit"] .bxc-diff');
  const patch = await a.textContent('#timeline .tcard[data-tool="acp:edit"] .bxc-diff');
  check(/@@ -1 \+1 @@\s*-hello\s*\+hello, world/.test(patch), `the edit's patch, from the backend's diff (${patch.replace(/\s+/g, ' ').slice(-120)})`);
  const out = await a.textContent('#timeline .tcard[data-tool="acp:execute"] .bxc-body');
  check(/ok\s+example/.test(out) && /exit 0/.test(out), `the execute card's output and exit (${out.replace(/\s+/g, ' ').slice(0, 120)})`);
  await a.$eval('#timeline .tcard[data-tool="acp:edit"]', (e) => e.scrollIntoView({ block: 'start' }));
  await shots(a, 'cards');
  await a.click('#timeline .tcard[data-tool="acp:edit"] summary');
  await a.click('#timeline .tcard[data-tool="acp:execute"] summary');

  // the plan: live while the turn runs, then 3/3
  await say(a, 'todo');
  await until(a, () => !!document.querySelector('.planpin'), null, 15000);
  const live = await a.textContent('.planpin .tasktoggle');
  const liveFacts = await a.$$eval('.planpin .tasktoggle .fact', (els) => els.map((e) => e.textContent));
  await answered(a, 'todo done');
  await resting(a);
  await until(a, () => /3\/3/.test(document.querySelector('.planpin .tasktoggle')?.textContent || ''), null, 10000);
  check(liveFacts.length === 2 && liveFacts[0] === 'Plan' && /^[0-3]\/3$/.test(liveFacts[1]), `"todo": the plan pin shows while the turn runs, its word and its count each an element (${live.trim()})`);
  await a.click('.planpin .tasktoggle');
  const entries = await text(a, '.planpin .pe');
  check(entries.length === 3 && (await a.$$('.planpin .pe.completed')).length === 3, `…and unfolds to its 3 entries, all done (${entries.join(' | ')})`);
  const gauge = await a.$eval('.husage .bxc-ring', (e) => e.getAttribute('aria-valuetext')).catch(() => '');
  check(/^Context: \S+ \/ \S+$/.test(gauge), `the context in use, a gauge (${gauge})`);
  const did = await a.$eval('.husage', (e) => e.dataset.tip).catch(() => '');
  check(did.includes('9 tool calls, 1 file +1 −1'), `…its tip says what the conversation did (${did})`);
  await shots(a, 'plan-pin');
  await a.click('.planpin .tasktoggle');
  // no "steered" note for messages sent while no turn ran
  check(!(await a.$('#hsteer .hsn')), 'messages sent between turns are not said to be steered');

  // the pictures it looks at (D398): kept as its run's files, drawn from them, in each adapter's shape
  await say(a, 'media');
  await answered(a, 'media: looked at them');
  await resting(a);
  await until(a, () => [...document.querySelectorAll('#timeline .tcard[data-tool="acp:read"] summary bx-chat-image')].filter((e) => e.dataset.state === 'ok').length >= 2, null, 20000);
  const sizes = await text(a, '#timeline .tcard[data-tool="acp:read"] summary .bxc-imsize');
  check(sizes.includes('1600 × 900') && sizes.includes('1280 × 800'), `"media": the line of a read that came with its picture ends with it (${sizes.join(', ')})`);
  const kept = await a.evaluate(async (r) => { const v = await (await xbin.fetch(`/api/${xbin.self}/runs/${r}/view`)).json(); return { raw: JSON.stringify(v).includes('iVBOR'), images: v.messages.flatMap((m) => (m.images || []).map((x) => `${x.path} v${x.version}`)) }; }, id);
  check(!kept.raw && kept.images.join(' ') === 'seen/board-before.png v1 seen/board-after.jpg v1 seen/float.png v1 seen/minimized.png v1', `…its rows name files, no base64 (${kept.images.join(', ')})`);
  await a.click('#head-more');
  const media = (await a.textContent('.rowmenu [data-action="media"]')).trim();
  await a.keyboard.press('Escape');
  check(media === 'Recent media 7', `Recent media has them, its sub-agent's, and the three reads that left a path alone (two reported no more; an SVG is not kept) (${media})`);
  return id;
}

// ---- 2. permissions ----
async function permissions(a, check) {
  await say(a, 'perm');
  await a.waitForSelector('.hask:not(.hq)', { timeout: 20000 });
  const opts = await a.$$eval('.hask .bxc-btns button', (els) => els.map((e) => `${e.dataset.option}:${e.dataset.kind}:${e.textContent.trim()}`));
  check(opts.join(' ') === 'no:reject_once:Reject always:allow_always:Allow always once:allow_once:Allow once', `"perm": the card offers the agent's own options — the rejection left, its first allow right (D250) (${opts.join(' ')})`);
  const lead = await a.textContent('.hask .bxc-q');
  const asked = await a.textContent('.hask pre.bxc-cmd');
  check(/Fake agent \(tests\) asks to run a command/.test(lead.replace(/\s+/g, ' ')) && asked.trim() === 'run ls', `…saying what it asks (${lead.replace(/\s+/g, ' ').trim()}: ${asked.trim()})`);
  const card = (await cards(a)).pop();
  check(card && card.kind === 'execute' && card.st === 'needs approval', `its call's card waits for the approval (${card && `${card.hl} · ${card.st}`})`);
  const status = (await runOf(a, await convId(a))).status;
  check(status === 'waiting_input', `the run waits for a person (${status})`);
  await shots(a, 'permission');
  await a.click('.hask .bxc-btns button[data-option="once"]');
  await answered(a, 'listed');
  await resting(a);
  const done = (await cards(a)).pop();
  check(done && done.status === 'completed' && !(await a.$('.hask')), `Allow once: the call completes, the turn ends, the card goes (${done && done.status})`);
  // a rejection with a word: the next prompt
  await say(a, 'perm again');
  await a.waitForSelector('.hask:not(.hq)', { timeout: 20000 });
  const n = (await cards(a)).length;
  await a.fill('.hask .bxc-word', 'use ls -la instead');
  await a.click('.hask .bxc-btns button[data-option="no"]');
  await answered(a, 'echo: use ls -la instead');
  await resting(a);
  const users = await text(a, '#timeline .msg.user');
  check(users.at(-1) === 'use ls -la instead', `Reject with a word: it is the next message (${users.slice(-2).join(' | ')})`);
  const all = await cards(a);
  check(all.length === n && all.at(-1).status === 'failed' && all.at(-2).status === 'completed',
    `the rejected call is a card of its own, the approved one still completed (${all.slice(-2).map((c) => c.status).join(', ')})`);
  await shots(a, 'rejected');
  // plan approval: the plan, its options, "keep planning"
  await say(a, 'plan');
  await a.waitForSelector('.hask.hplan', { timeout: 20000 });
  const plan = await a.$eval('.hask.hplan', (e) => ({ md: e.querySelector('.bxc-plan-md')?.textContent || '', opts: [...e.querySelectorAll('.bxc-btns button')].map((b) => b.textContent.trim()) }));
  check(/Fake plan/.test(plan.md) && plan.opts.length >= 2, `"plan": the plan approval — the plan and its options (${plan.opts.join(' | ')})`);
  await shots(a, 'plan-approval');
  await a.click('.hask.hplan .bxc-btns button.bxc-primary');
  await answered(a, 'plan approved');
  await resting(a);
  check(true, 'approving the plan ends the turn');
}

// ---- 3. a question ----
async function questionPark(a, check) {
  await say(a, 'ask');
  await a.waitForSelector('.hask.hq', { timeout: 20000 });
  const fields = await a.$$eval('.hask.hq .bxc-field', (els) => els.map((e) => e.dataset.field));
  check(fields.join(',') === 'question_0,question_1', `"ask": the question form's fields (${fields.join(', ')})`);
  await a.click('.hask.hq .bxc-field[data-field="question_0"] label.bxc-opt:has-text("SQLite") input');
  await a.click('.hask.hq .bxc-field[data-field="question_1"] label.bxc-opt:has-text("Tracing") input');
  await shots(a, 'question');
  await a.click('.hask.hq .bxc-btns button:has-text("Submit")');
  await answered(a, 'answers:');
  await resting(a);
  const ans = (await text(a, '#timeline .msg.assistant:not(.live)')).filter((t) => t.startsWith('answers:')).pop() || '';
  check(/"question_0":"SQLite"/.test(ans) && /"question_1":\["Tracing"\]/.test(ans), `Submit: the agent got the answers (${ans})`);
}

// ---- 4. sign-in ----
async function signIn(a, check, stamp) {
  // (a) the terminal method
  const box = await newSandbox(a, `harness-login-${stamp}`, { signed: false });
  const id = await start(a, box.ref, 'hello after sign-in');
  await a.waitForSelector('#hlogin', { timeout: 30000 });
  const methods = await a.$$eval('#hlogin .hlm [data-method]', (els) => els.map((e) => `${e.dataset.method}:${e.dataset.kind}`));
  check(['fake-login:terminal', 'fake-api-key:api-key', 'fake-device:device-code'].every((m) => methods.includes(m)), `a signed-out agent: the sign-in card offers its methods (${methods.join(', ')})`);
  check(/Kept in .*'s home/.test(await a.textContent('#hl-warn')), `…warning where the credentials go (${(await a.textContent('#hl-warn')).trim().slice(0, 100)})`);
  const r0 = await runOf(a, id);
  check(r0.status === 'waiting_input' && r0.pendingState?.kind === 'login' && r0.harness?.state === 'login', `the run waits on a sign-in (${r0.status} · ${r0.pendingState?.kind} · ${r0.harness?.state})`);
  await shots(a, 'signin');
  // at home it Needs you, in the sign-in's words; the row opens it again
  await a.click('#home');
  await a.waitForSelector(`.need[data-r="${id}"]`, { timeout: 15000 });
  const need = (await a.textContent(`.need[data-r="${id}"]`)).replace(/\s+/g, ' ').trim();
  check(/needs you to sign in to Fake agent \(tests\)/.test(need), `Needs you at home: its sign-in (${need})`);
  await a.click(`.need[data-r="${id}"]`);
  await a.waitForSelector('#hlogin', { timeout: 15000 });
  await a.click('#hlogin button[data-method="fake-login"]');
  await a.waitForSelector('#sbxterm-pane bx-terminal');
  const term = () => a.$eval('#sbxterm-pane bx-terminal', (t) => t.testApi().text()).catch(() => '');
  await until(a, () => /paste the code/.test(document.querySelector('#sbxterm-pane bx-terminal')?.testApi().text() || ''), null, 20000);
  check(true, 'the login terminal runs the agent\'s sign-in in its sandbox');
  await a.click('#sbxterm-pane bx-terminal');
  await a.keyboard.type('fake-code');
  await a.keyboard.press('Enter');
  await until(a, () => /Signed in\./.test(document.querySelector('#sbxterm-pane bx-terminal')?.testApi().text() || ''), null, 15000);
  check(/Signed in\./.test(await term()), 'fake-code: "Signed in."');
  await shots(a, 'login-terminal');
  await a.click('#sbxterm-retry');
  await answered(a, 'echo: hello after sign-in', 30000);
  await resting(a);
  check(!(await a.$('#hsteer .hsn')), 'a new conversation\'s first message is not said to be steered');
  const r1 = await runOf(a, id);
  check(r1.status === 'idle' && r1.harness?.state === 'ready', `Signed in? Retry: the held prompt answers (${r1.status} · ${r1.harness?.state})`);
  check(!(await a.$('#sbxterm-pane')), 'the login tab goes with the retry');
  await shots(a, 'signed-in');

  // (b) the API-key method: the key is sent once and never shown
  const kbox = await newSandbox(a, `harness-key-${stamp}`, { signed: false });
  const kid = await start(a, kbox.ref, 'hello with a key');
  await a.waitForSelector('#hlogin form[data-method="fake-api-key"]', { timeout: 30000 });
  const KEY = `sk-harness-${stamp}-secret`;
  const sent = [];
  a.on('request', (r) => { if (r.url().includes('/harness/authenticate')) sent.push(r.postData() || ''); });
  await a.fill('#hlogin form[data-method="fake-api-key"] input', KEY);
  await a.press('#hlogin form[data-method="fake-api-key"] input', 'Enter');
  await answered(a, 'echo: hello with a key', 30000);
  await resting(a);
  check(sent.length === 1 && sent[0].includes(KEY), `the key went once, to authenticate (${sent.length} request(s))`);
  const page = await a.evaluate(() => document.documentElement.outerHTML + [...document.querySelectorAll('input')].map((i) => i.value).join('\n'));
  const view = JSON.stringify(await viewOf(a, kid));
  const logTail = (await call(a, `/api/apps/agent/runs/${kid}/harness/log`)).body;
  check(!page.includes(KEY) && !view.includes(KEY) && !String(logTail).includes(KEY), 'the key is nowhere: not in the page, the conversation or the agent\'s log');
  await shots(a, 'api-key-signed-in');

  // (c) the guided sign-in (D179): the fake signs in as Claude Code does —
  // fakebin/claude's `auth login` runs in the sandbox (a host process here),
  // the card offers its link and takes the code
  const gbox = await newSandbox(a, `harness-guided-${stamp}`, { signed: false });
  const gid = await start(a, gbox.ref, 'hello guided');
  await a.waitForSelector('#hl-guided #hl-gstart', { timeout: 30000 });
  const terms = await a.$$eval('#hlogin .hlm [data-kind="terminal"]', (els) => els.map((e) => e.textContent.trim()));
  check(terms.length === 1 && terms[0] === 'Use a terminal instead', `beside the guided sign-in, one terminal: "Use a terminal instead" (${JSON.stringify(terms)})`);
  check(!(await a.$('#hl-remember')), 'an unpartitioned agent offers no Remember (saved sign-ins are a person\'s own partition\'s)');
  await shots(a, 'guided');
  await a.click('#hl-gstart');
  await a.waitForSelector('#hl-gopen', { timeout: 30000 });
  const href = await a.getAttribute('#hl-gopen', 'href');
  check(href === GUIDED_URL, `"Open sign-in page ↗" carries the whole URL, joined from the CLI's 60-column OSC 8 rows (${href})`);
  check(!!(await a.$('#hl-gcopy')) && /Paste the code the sign-in page shows/.test(await a.textContent('#hl-gstatus')), 'Copy link, and the status asks for the code');
  await shots(a, 'guided-link');
  await a.fill('#hl-gcode input', 'garbage');
  await a.press('#hl-gcode input', 'Enter');
  await until(a, () => /isn't the whole code/.test(document.getElementById('hl-gstatus')?.textContent || ''), null, 30000);
  check(!!(await a.$('#hl-gopen')), 'a malformed code: the CLI asks again, the link stands');
  await a.fill('#hl-gcode input', 'harness-code#harness-state');
  await a.press('#hl-gcode input', 'Enter');
  await answered(a, 'echo: hello guided', 30000);
  await resting(a);
  const g1 = await runOf(a, gid);
  check(g1.status === 'idle' && g1.harness?.state === 'ready', `signed in: the held message answers, no Retry needed (${g1.status} · ${g1.harness?.state})`);
  const execs = (await call(a, `/api/apps/fakesbx/sbx/sandboxes/${gbox.id}/execs`)).body;
  const left = ((execs && execs.execs) || []).filter((x) => /^sign-in /.test(x.label || ''));
  check(left.length === 0, `the sign-in's exec is deleted once it is over (${JSON.stringify(left).slice(0, 200)})`);
  await shots(a, 'guided-signed-in');
  return { box, id };
}

// fakebin/claude's sign-in page
const GUIDED_URL = 'https://claude.com/cai/oauth/authorize?code=true&client_id=harness-client-0123456789abcdef&response_type=code&redirect_uri=https%3A%2F%2Fplatform.claude.com%2Foauth%2Fcode%2Fcallback&scope=user%3Ainference&code_challenge=harnessChallenge0123456789&code_challenge_method=S256&state=harness-state';

// ---- 5. the AgTT agent's coding agents ----
async function children(a, check, box, stamp) {
  await whoAnswers(a, 'agent');
  if (!(await a.$('.clsmenu'))) await a.click('#tset');
  await a.click('.clsmenu .mi[data-class="coding"]');
  await until(a, () => !document.querySelector('.clsmenu'));
  await a.selectOption('#ssel', box.ref);
  await until(a, (r) => document.getElementById('ssel').value === r, box.ref);
  await say(a, `harness fan out ${stamp}`);
  await answered(a, 'Started three coding agents.', 60000);
  const parent = await convId(a);
  await until(a, () => document.querySelectorAll('#timeline .hkid').length >= 3, null, 30000);
  const kids = await a.$$eval('#timeline .hkid', (els) => els.map((e) => ({ id: +e.dataset.child, state: e.dataset.state, t: e.querySelector('.hl')?.textContent.replace(/\s+/g, ' ').trim() })));
  check(kids.length === 3 && kids.every((k) => k.id), `"harness fan out": three coding agent cards in the parent's chat (${kids.map((k) => `#${k.id} ${k.t} ${k.state}`).join(' | ')})`);
  // the perm child parks on a person
  await until(a, () => [...document.querySelectorAll('#timeline .hkid')].some((e) => e.dataset.state === 'approval'), null, 30000);
  const parked = await a.$eval('#timeline .hkid[data-state="approval"]', (e) => ({ id: +e.dataset.child, btns: [...e.querySelectorAll('.hask .bxc-btns button')].map((b) => b.dataset.option) }));
  check(parked.btns.includes('once'), `a child's permission is on its card, answerable there (#${parked.id}: ${parked.btns.join(', ')})`);
  await shots(a, 'children');
  // the board: chip, the needs-you filter, the park answered from it
  await a.waitForSelector('#hbchip', { timeout: 15000 });
  const chip = (await a.textContent('#hbchip')).trim();
  check(/3|need/.test(chip), `the head's Coding agents (${chip})`);
  await a.click('#hbchip');
  await a.waitForSelector('#hboard .hbrow', { timeout: 15000 });
  const rows = await a.$$eval('#hboard .hbrow', (els) => els.map((e) => `${e.dataset.row}:${e.dataset.section}`));
  check(rows.length === 3, `the board lists the three (${rows.join(', ')})`);
  await shots(a, 'board');
  let told = null; // the results the parent's chat held before the park was answered
  const f = await a.$('#hboard .hbfilter');
  check(!!f && /need/.test(await f.textContent()), `the board's "needs you" filter (${f ? (await f.textContent()).trim() : 'none'})`);
  if (f) {
    await f.click();
    await until(a, () => document.querySelectorAll('#hboard .hbrow').length === 1, null, 5000).catch(() => {});
    const only = await a.$$eval('#hboard .hbrow', (els) => els.map((e) => +e.dataset.row));
    check(only.length === 1 && only[0] === parked.id, `…shows only the one waiting for you (${only.join(', ')})`);
    await shots(a, 'board-needs');
    told = await a.$$eval('#timeline .notice', (els) => els.length);
    await a.click(`#hboard .hbrow[data-row="${parked.id}"] .hask .bxc-btns button[data-option="once"]`);
    await until(a, (id) => ![...document.querySelectorAll('#hboard .hbrow')].some((e) => +e.dataset.row === id && e.dataset.section === 'needs'), parked.id, 20000).catch(() => {});
    await a.click('#hboard .hbfilter').catch(() => {});
  }
  await until(a, (id) => document.querySelector(`#timeline .hkid[data-child="${id}"]`)?.dataset.state !== 'approval', parked.id, 20000).catch(() => {});
  const cr = await runOf(a, parked.id);
  const cs = await a.$eval(`#timeline .hkid[data-child="${parked.id}"]`, (e) => e.dataset.state).catch(() => '');
  check(cs !== 'approval' && cr.status !== 'waiting_input', `answered from the board: the child goes on (${cs}, ${cr.status})`);
  await a.click('#hboard [data-act="close"]').catch(() => {});

  // The allowed child's turn ends with its answer told to its parent — a message of its own, which wakes the
  // parent for a turn. Steer only once that has landed and the parent rests: the fake model answers the last
  // message it is given, and a result arriving inside the steer's turn is then the one it answers (this pass
  // once waited 60 s for "Steered it." that way).
  if (told != null) await until(a, (n) => document.querySelectorAll('#timeline .notice').length > n, told, 30000);
  // …and so do the other two's, whenever they finish: one that lands inside
  // the steer's turn is the last message the fake model answers ("Got your
  // steer: [subagent results …] #32 coder 3 (done)" once, never "Steered
  // it."). Every child's result in the parent's transcript first, then rest.
  const toldAll = async () => {
    const msgs = (await call(a, `/api/apps/agent/runs/${parent}`)).body?.messages || [];
    const users = msgs.filter((m) => m.role === 'user').map((m) => String(m.content || '')).join('\n');
    return kids.every((k) => users.includes(`--- #${k.id} `));
  };
  for (const end = Date.now() + 60000; !(await toldAll()); await new Promise((r) => setTimeout(r, 200))) {
    if (Date.now() > end) throw new Error(`the coding agents' results never all reached the parent (#${parent})`);
  }
  await resting(a, 30000);

  // "harness steer": the agent messages its newest coding agent
  await say(a, 'harness steer');
  await answered(a, 'Steered it.', 60000).catch(async (e) => {
    // what the parent's turn did instead: its last messages, for the next look
    const v = await call(a, `/api/apps/agent/runs/${await convId(a)}`).catch(() => null);
    const last = (v?.body?.messages || []).slice(-10).map((m) => `${m.role}: ${String(m.content || '').replace(/\s+/g, ' ').slice(0, 140)}`);
    throw new Error(`"harness steer" never answered "Steered it.": ${e.message}\n  the parent's last messages:\n  ${last.join('\n  ')}`);
  });
  const steerReply = await a.evaluate(() => [...document.querySelectorAll('#timeline .tcard[data-tool="subagent_message"]')].map((e) => e.textContent.replace(/\s+/g, ' ')).pop() || '');
  check(!!steerReply, `"harness steer": the agent messaged its coding agent (${steerReply.slice(0, 160)})`);

  // a person's direct message to a child: the parent's notice
  const target = kids.find((k) => k.id !== parked.id).id;
  await a.click(`#timeline .hkid[data-child="${target}"] .hkact [data-act="message"]`);
  await a.fill(`#timeline .hkid[data-child="${target}"] .hkin`, 'from a person: use tabs');
  await a.click(`#timeline .hkid[data-child="${target}"] .hkmsg [data-act="send"]`);
  await until(a, (id) => !!document.querySelector(`#timeline .hkid[data-child="${id}"] .hknote`), target, 15000).catch(() => {});
  const note = await a.$eval(`#timeline .hkid[data-child="${target}"] .hknote`, (e) => e.textContent.trim()).catch(() => '');
  check(!!note, `a person's message to a child from its card (${note})`);
  // the parent reads the notice at its next step: a turn of the parent shows it
  await say(a, 'quick, what now?');
  await until(a, (id) => [...document.querySelectorAll('#timeline .notice')].some((e) => e.textContent.includes(`direct message to #${id}`)), target, 60000).catch(() => {});
  const notice = await a.$$eval('#timeline .notice', (els) => els.map((e) => e.textContent.replace(/\s+/g, ' ').trim()).filter((t) => t.includes('direct message to #'))).catch(() => []);
  check(notice.length > 0 && notice.some((t) => t.includes(`#${target}`) && /admin/.test(t)), `…and the parent is told, as a notice (${notice.join(' | ').slice(0, 160)})`);
  await shots(a, 'parent-notice');
  return { parent, kids };
}

// ---- 6. controls ----
async function controls(a, check, conv, dialogs) {
  await a.goto(`${URL}/c/apps/agent/#c=${conv}`);
  await a.waitForSelector('#hctl button', { timeout: 30000 });
  await a.click('#hctl button');
  await a.waitForSelector('#hctl-pop .hmode');
  const modes = await a.$$eval('#hctl-pop .hmode', (els) => els.map((e) => `${e.dataset.mode}${e.classList.contains('hwarn') ? '⚠' : ''}${e.classList.contains('off') ? '(off)' : ''}`));
  check(modes.join(' ') === 'ask auto yolo⚠', `#hctl: the agent's modes, its bypass one marked ⚠ and open to the owner (${modes.join(' ')})`);
  await shots(a, 'hctl');
  const n0 = dialogs.length;
  await a.click('#hctl-pop .hmode[data-mode="yolo"] input');
  await until(a, () => /Yolo/.test(document.querySelector('#hctl button')?.textContent || ''), null, 15000).catch(() => {});
  check(dialogs.length === n0 + 1 && /bypass|without asking|Yolo/i.test(dialogs.at(-1) || ''), `choosing it asks to confirm (${(dialogs.at(-1) || 'no dialog').slice(0, 140)})`);
  const h = (await runOf(a, conv)).harness || {};
  check(h.mode?.current === 'yolo', `…then the conversation runs in it (${h.mode?.current})`);
  // back to ask
  if (!(await a.$('#hctl-pop .hmode'))) await a.click('#hctl button');
  await a.click('#hctl-pop .hmode[data-mode="ask"] input');
  await until(a, () => /Ask/.test(document.querySelector('#hctl button')?.textContent || ''), null, 15000).catch(() => {});
  // the setting: Auto / Always approve
  if (!(await a.$('#hctl-pop [data-setting]'))) await a.click('#hctl button');
  const set = await a.$$eval('#hctl-pop [data-setting]', (els) => els.map((e) => `${e.dataset.setting}:${e.getAttribute('aria-pressed')}`));
  // (a person's default is Auto since 2026-11-02 — unset reads as auto — so the stored setting is shown by choosing each)
  check(set.includes('auto:true') && set.includes('approve:false'), `your setting: Auto until you choose, Always approve offered (${set.join(' ')})`);
  await a.click('#hctl-pop [data-setting="approve"]');
  await until(a, () => document.querySelector('#hctl-pop [data-setting="approve"]')?.getAttribute('aria-pressed') === 'true', null, 10000).catch(() => {});
  let pref = (await call(a, '/api/apps/agent/prefs/harness-mode')).body;
  check(pref?.modes?.fake === 'approve', `Always approve: stored as your setting for the fake agent (${JSON.stringify(pref)})`);
  await a.click('#hctl-pop [data-setting="auto"]');
  await until(a, () => document.querySelector('#hctl-pop [data-setting="auto"]')?.getAttribute('aria-pressed') === 'true', null, 10000).catch(() => {});
  pref = (await call(a, '/api/apps/agent/prefs/harness-mode')).body;
  check(pref?.modes?.fake === 'auto', `Auto: stored as your setting for the fake agent (${JSON.stringify(pref)})`);
  await shots(a, 'setting');
  await a.click('#hctl-pop [data-setting="approve"]');
  await until(a, () => document.querySelector('#hctl-pop [data-setting="approve"]')?.getAttribute('aria-pressed') === 'true', null, 10000).catch(() => {});
  await a.keyboard.press('Escape');
  await a.click('#timeline');

  // steering: Enter sends into the running turn
  await say(a, 'steer me');
  await until(a, () => !document.getElementById('stop').hidden, null, 10000);
  const ph = await a.$eval('#msg', (m) => m.placeholder);
  check(/^steer Fake agent \(tests\) — sent into its running turn/.test(ph), `a running turn: the composer steers (${ph})`);
  await say(a, 'use tabs');
  await until(a, () => !!document.querySelector('#hsteer .hsn'), null, 10000).catch(() => {});
  const sn = await a.$eval('#hsteer .hsn', (e) => e.textContent.trim()).catch(() => '');
  await shots(a, 'steered');
  await answered(a, 'steers: use tabs', 30000);
  await resting(a);
  check(/steered into Fake agent \(tests\)'s running turn: use tabs/.test(sn), `Enter: steered into the running turn, and said so (${sn})`);
  // ⌘⏎ interrupts, then the message is the next prompt
  await say(a, 'slow');
  // ⌘⏎ cuts a turn that is running: before the page has one (Stop shown, the
  // agent's first words in), the key is Enter's usual send and the message
  // waits behind the whole slow turn. On a loaded machine that start takes
  // longer than the 10 s this wait once gave up after, silently.
  // …and the page must be able to send again (Send enabled): the agent's
  // first words come down the stream and can be on the page before the
  // answer to the page's own POST of "slow" is — while that send is on its
  // way a second one is not taken (app.send; Send is disabled for it), so a
  // ⌘⏎ pressed then does nothing, the text stays in the box and the slow
  // turn runs out: the failure this step had about one full run in six.
  await until(a, () => !document.getElementById('stop').hidden && !document.getElementById('send').disabled &&
    [...document.querySelectorAll('#timeline .msg.assistant.live')].some((e) => /tick/.test(e.textContent)), null, 60000);
  await a.fill('#msg', 'after the interrupt');
  await a.press('#msg', 'Control+Enter');
  await answered(a, 'echo: after the interrupt', 60000).catch(async (e) => {
    // what the page held when the answer didn't come: was the message sent at all?
    const st = await a.evaluate(() => ({
      box: document.getElementById('msg').value, sendOff: document.getElementById('send').disabled, stopHidden: document.getElementById('stop').hidden,
      focus: document.activeElement && document.activeElement.id, queued: [...document.querySelectorAll('#queue *, .queued')].map((q) => q.textContent.trim()).slice(0, 4),
      tail: [...document.querySelectorAll('#timeline .msg')].slice(-4).map((m) => `${m.className}: ${m.textContent.replace(/\s+/g, ' ').trim().slice(0, 120)}`),
      err: [...document.querySelectorAll('.toast, .err, [role="alert"]')].map((x) => x.textContent.trim()).filter(Boolean).slice(0, 3),
    })).catch((x) => ({ evaluate: String(x) }));
    throw new Error(`${e.message.split('\n')[0]} — after ⌘⏎: ${JSON.stringify(st)}`);
  });
  await resting(a);
  const tail = (await text(a, '#timeline .msg')).slice(-4).join(' | ');
  check(!/tick 9/.test(tail), `⌘⏎: the slow turn was cut short, the message answered next (${tail.slice(0, 200)})`);
}

// ---- native: the reference renderer playing the app ----
// The app's view on the real backend: /c/apps/agent/?native=1&preview=1 (web/xb
// preview-host.js) draws native.js's trees and turns clicks into the app's
// taps. Its terminal is a placeholder (previews never connect), so the login
// terminal is the tile's relay dialled from the page, as the app's would.
async function native(browser, check, box, parent, stamp) {
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 390, height: 844 } });
  const errs = [];
  await page.goto(`${URL}/c/apps/agent/`);
  await page.waitForSelector('#msg', { timeout: 30000 });
  const ask = async (text, ref) => (await call(page, '/api/apps/agent/ask', json('POST', { text, class: 'coding', harness: { provider: 'fake' }, sandbox: { ref } }))).body.id;
  const tree = () => page.evaluate(() => JSON.stringify(window.xbnPreview?.tree?.() || null));
  const has = async (want, timeout = 20000, quiet = false) => {
    let t = '';
    for (const end = Date.now() + timeout; Date.now() < end;) { t = await tree(); if (want.every((w) => t.includes(w))) return true; await page.waitForTimeout(200); }
    if (!quiet) log(`agentHarness native: missing ${want.filter((w) => !t.includes(w)).join(', ')}`);
    return false;
  };
  const open = async (id) => {
    await page.goto(`${URL}/c/apps/agent/?native=1&preview=1#c=${id}`);
    await page.waitForFunction(() => window.xbnPreview && window.xbnPreview.ready, null, { timeout: 30000 });
    await page.evaluate(() => window.xbnPreview.ready);
  };
  const tap = (name) => page.getByRole('button', { name, exact: true }).first().click();
  // the screens on the app's navigation stack, bottom first (their titles)
  const stack = () => page.evaluate(() => {
    const find = (n) => (!n ? null : n.t === 'nav' ? n : (n.c || []).map(find).find(Boolean) || null);
    const t = window.xbnPreview.tree();
    const nav = find(t && (t.root || t));
    return nav ? nav.c.map((x) => (x.p && x.p.title) || '') : [];
  });
  // a turn's work is one line (D425) until it is opened, its steps in place under it, each opened to what it said; work
  // of one step is that step's own line
  const unfold = async (step = '') => {
    const work = page.locator('.ss-head:visible').last(), line = page.locator('.tl-main:visible', { hasText: step || /./ }).last();
    await work.or(line).first().waitFor();
    // (a turn that ends just now turns its fold of one step into that step's line: whichever is there is the one to open)
    for (const end = Date.now() + 30000; ;) {
      if (!(await work.count())) break;
      if (await work.click({ timeout: 1000 }).then(() => true, () => false)) break;
      if (Date.now() > end) throw new Error('the work on a turn cannot be opened');
    }
    if (step) await line.click();
  };
  // what has just come up over the composer takes no answer for 350 ms (the template's native/dock.js: a thumb on its
  // way to the list is none): answered once it was there to be read, as a person does
  const seen = async (card) => { await page.locator(`xb-dock ${card}`).first().waitFor(); await page.waitForTimeout(400); };
  const done = () => page.evaluate(() => (window.xbnPreview.errors || []).map((e) => String(e.message || e))).then((e) => errs.push(...e));

  // a transcript of cards
  const cardsId = await ask('cards', box.ref);
  await open(cardsId);
  check(await has(['"steps"', 'cards done']), 'native: "cards" — the work on one line, and the answer');
  await unfold();
  check(await has(['"toolcard"', 'Edited hello.txt', 'go test ./...']), 'native: …opened: a step per call');
  await shot(page, 'agent-harness-native-cards', { fullPage: false });
  await done();
  // a permission, answered in the app
  const permId = await ask('perm', box.ref);
  await open(permId);
  check(await has(['"approval"', 'Allow once', 'Allow always', 'Reject']), 'native: "perm" — the approval with the agent\'s own options');
  await shot(page, 'agent-harness-native-permission', { fullPage: false });
  await seen('xb-approval');
  await tap('Allow once');
  check(await has(['listed']), 'native: Allow once — the call runs, the turn completes');
  await done();
  // a question
  const askId = await ask('ask', box.ref);
  await open(askId);
  check(await has(['"question"', 'Database', 'Extras: Metrics', 'Extras: Tracing']), 'native: "ask" — the question\'s fields, each choice named for its question');
  await shot(page, 'agent-harness-native-question', { fullPage: false });
  await seen('xb-question');
  await tap('Skip');
  await page.waitForFunction(() => !JSON.stringify(window.xbnPreview.tree()).includes('"t":"question"'), null, { timeout: 20000 });
  await unfold('AskUserQuestion');
  check(await has(['skipped']), 'native: skipping the question answers decline');
  await done();
  // the sign-in: the notice, the Sign in screen, the relay's login terminal, Retry
  const nb = await call(page, '/api/apps/agent/sandboxes', json('POST', { name: `native-login-${stamp}`, provider: 'apps/fakesbx', egress: 'internet' }));
  const loginId = await ask('native hello', nb.body.ref);
  await open(loginId);
  check(await has(['Sign in to Fake agent (tests)']), 'native: a signed-out agent — the sign-in notice');
  await shot(page, 'agent-harness-native-signin', { fullPage: false });
  await tap('Sign in');
  check(await has(['Sign in to Fake agent (tests)', 'Use a terminal instead', 'Signed in? Retry']), 'native: the Sign in screen — the guided sign-in first (D179), the login terminal as "Use a terminal instead", an API key, a device code, Retry');
  await shot(page, 'agent-harness-native-signin-screen', { fullPage: false });
  const relay = await page.evaluate(async (id) => new Promise((res) => {
    const w = xbin.ws(`/api/apps/agent/runs/${id}/harness/terminal?login=1&rows=24&cols=80`);
    w.binaryType = 'arraybuffer';
    let text = '', sent = false;
    const frames = [];
    w.onmessage = (e) => {
      if (typeof e.data === 'string') { frames.push(e.data); return; }
      text += new TextDecoder().decode(e.data);
      if (!sent && /paste the code/.test(text)) { sent = true; w.send(new TextEncoder().encode('fake-code\r')); }
    };
    w.onclose = () => res({ text, frames });
    setTimeout(() => { try { w.close(); } catch { /* gone */ } res({ text, frames, timeout: true }); }, 15000);
  }), loginId);
  check(/Signed in\./.test(relay.text) && relay.frames.some((f) => f.includes('"op":"session"')) && relay.frames.some((f) => f.includes('"op":"exit"')),
    `native's login terminal (the run's relay, as the person): the session frame, the sign-in, its exit (${JSON.stringify(relay).slice(0, 240)})`);
  await tap('Signed in? Retry');
  check(await has(['echo: native hello']), 'native: Signed in? Retry — the held prompt answers');
  const after = await stack();
  check(!after.some((t) => /^Sign in/.test(t)), `native: …and the Sign in screen leaves (${after.join(' › ')})`);
  await shot(page, 'agent-harness-native-signed-in', { fullPage: false });
  await done();
  // the parent with its coding agents, and the board
  await open(parent);
  check(await has(['coder 1', 'coder 2', 'coder 3', 'Started three coding agents.']), 'native: the parent — a card per coding agent');
  await shot(page, 'agent-harness-native-parent', { fullPage: false });
  // its coding agents are behind its title, with the rest about it (D425)
  await page.getByRole('button', { name: 'More', exact: true }).first().click();
  await tap('Details');
  await page.getByRole('button', { name: /^Coding agents/ }).first().click();
  await has(['"title":"Coding agents"'], 10000, true);
  const board = await stack();
  check(board.at(-1) === 'Coding agents' && await has(['coder 1', 'coder 2', 'coder 3']), `native: Details → Coding agents — the board (${board.join(' › ')})`);
  await shot(page, 'agent-harness-native-board', { fullPage: false });
  // those of every conversation are a place of their own (D424): a tab beside the chats, under what is pushed
  for (let n = board.length; n > 1; n--) {
    await page.locator('button.back:visible').last().click();
    await page.waitForFunction((d) => { const t = window.xbnPreview.tree(), f = (x) => (!x ? null : x.t === 'nav' ? x : (x.c || []).map(f).find(Boolean) || null); return f(t && (t.root || t)).c.length === d; }, n - 1);
  }
  await page.getByRole('tab', { name: /^Agents/ }).click();
  check(await has(['"title":"Agents"', 'fake: native hello', 'echo: native hello', 'fake: cards']), `native: Agents, a place beside the chats — a coding agent's chat, and what it said last (${(await stack()).join(' › ')})`);
  await shot(page, 'agent-harness-native-agents', { fullPage: false });
  await done();
  check(!errs.length, `native: no errors (${errs.join(' | ').slice(0, 300)})`);
  await ctx.close();
}

async function agentHarness(browser) {
  const { check, skip, done } = checker('agent-harness');
  if (noGocryptfs()) { skip(`apps/agent is held: ${noGocryptfs()}`); return done(); }
  if (process.env.HARNESS_ISOLATE) { skip('the fake coding agent is a host path (run.sh FSB_HARNESS_FAKE): not under HARNESS_ISOLATE'); return done(); }
  const stamp = Date.now().toString(36);
  const { ctx, page: a } = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 900 } });
  const errors = [], dialogs = [];
  a.on('pageerror', (e) => errors.push(e.message));
  a.on('dialog', (d) => { dialogs.push(d.message()); d.accept().catch(() => {}); });
  a.on('response', (r) => { if (r.status() >= 400 && r.url().includes('/api/apps/agent/')) log(`agentHarness: ${r.status()} ${r.request().method()} ${r.url()}`); });
  await a.goto(`${URL}/c/apps/agent/`);
  await a.waitForSelector('#msg', { timeout: 30000 });
  // what the other passes expect back: the built-in agent answering, the class
  // new chats start in (both remembered per person)
  await whoAnswers(a, 'agent');
  await a.click('#tset');
  await a.waitForSelector('.clsmenu .mi');
  const classBefore = await a.$eval('.clsmenu .mi.on', (e) => e.dataset.class).catch(() => '');
  await a.keyboard.press('Escape');
  await until(a, () => !document.querySelector('.clsmenu'), null, 5000).catch(() => a.click('#tset'));
  const out = {};
  try {
    // ---- 1. "Who answers" ----
    await a.click('#abtn');
    await a.waitForSelector('.clsmenu .mi[data-agent="fake"]');
    const rows = await a.$$eval('.clsmenu .mi', (els) => els.map((e) => ({ id: e.dataset.agent, off: e.classList.contains('off'), t: e.textContent.replace(/\s+/g, ' ').trim() })));
    const fake = rows.find((r) => r.id === 'fake'), cc = rows.find((r) => r.id === 'claude');
    check(!!fake && !fake.off && /in ▣ Coding/.test(fake.t), `"Who answers" offers the fake agent, in the coding class (${fake && fake.t})`);
    check(!!cc && cc.off && /no bound sandbox manager's image has it/.test(cc.t), `…and says why Claude Code isn't there (${cc && cc.t})`);
    await shots(a, 'picker');
    await a.click('.clsmenu .mi[data-agent="fake"]');
    await until(a, () => !document.querySelector('.clsmenu'));
    await until(a, () => ![...document.getElementById('ssel').options].some((o) => o.value === '+loading'), null, 15000);
    const setup = await a.$('#hsetup-create');
    if (setup) check(/Create fake-dev/.test(await setup.textContent()), `no sandbox fits yet: the setup card offers to create one (${(await setup.textContent()).trim()})`);
    else skip('a sandbox already fits (a rerun on the same workspace): no setup card');
    await shots(a, 'setup');
    const box = out.box = await newSandbox(a, `harness-fake-${stamp}`, { signed: true, viaSetup: !!setup });
    if (setup) check(box.form.egress === 'internet' && box.form.name === 'fake-dev', `the create form comes filled in for it (${JSON.stringify(box.form)})`);
    out.cards = await transcript(a, check, box);
    await permissions(a, check);
    await questionPark(a, check);
    out.signin = await signIn(a, check, stamp);
    out.kids = await children(a, check, box, stamp);
    await controls(a, check, out.cards, dialogs);
  } finally {
    await whoAnswers(a, 'agent').catch((e) => log(`agentHarness: putting "Who answers" back: ${e.message}`));
    if (classBefore) {
      await (async () => {
        if (!(await a.$('.clsmenu'))) await a.click('#tset');
        await a.click(`.clsmenu .mi[data-class="${classBefore}"]`);
        await until(a, () => !document.querySelector('.clsmenu'), null, 5000);
      })().catch((e) => log(`agentHarness: putting the class back: ${e.message}`));
    }
  }
  // a fresh page (the built-in agent answering, no sandbox list read yet):
  // the picker names the sandbox the fake agent last started in, not its id
  await a.reload();
  await a.waitForSelector('#abtn', { timeout: 30000 });
  await a.click('#abtn');
  await until(a, () => / signed in on (?!sb-\d)/.test(document.querySelector('.clsmenu .mi[data-agent="fake"]')?.textContent || ''), null, 5000).catch(() => {});
  const seen = (await a.textContent('.clsmenu .mi[data-agent="fake"]')).replace(/\s+/g, ' ').trim();
  check(/(not )?signed in on /.test(seen) && !/ on sb-\d+\b/.test(seen), `"Who answers" says where it is signed in, by the sandbox's name (${seen})`);
  await a.keyboard.press('Escape');
  check(errors.length === 0, `no page errors (${errors.join(' | ')})`);
  await ctx.close();
  await native(browser, check, out.box, out.kids.parent, stamp);
  done();
}

module.exports = { agentHarness };
