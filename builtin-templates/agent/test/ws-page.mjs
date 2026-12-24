// ws-page.mjs — the workspace agent's own page (ws/page.js) against a
// stubbed backend in workspace mode (test/ws-stub.mjs). What it pins:
//
//   - boot.js loads the workspace page when GET /ws/state says the mode,
//     and nothing of the normal app;
//   - the empty state: what the agent can and can't do, starters from the
//     person's tiles; a starter fills the composer (the cursor in its
//     blank) and sends nothing;
//   - a conversation: the plan with what each step does, a brief, a request
//     that waits, a refusal of xbin's, the agent's question as choices,
//     two tile agents' cards (working, waiting for the person);
//   - every way out of the page is a message to the chrome with ids only —
//     Review… → xbin:agent-open-request {id}, Open/Answer → xbin:open-session
//     {session, tile} — and the page draws no grant: no Allow, Approve or
//     Deny anywhere, whatever waits;
//   - a request's card from waiting to settled; the brief edited and
//     started; a question answered; the context chip from the chrome sent
//     with the next message and shown above it;
//   - the session switcher: Main always there, new, rename, archive;
//   - a compaction's line, and after how long when idleness did it (D317);
//     the session shown said to the backend once per open (PUT /ws/prefs
//     {lastSession}: what compacts a session idle past its mark);
//   - the turns a compaction summarised stay readable (D322): paged in with
//     the rest, dimmed as a whole (contrast measured, both themes), their
//     cards at their lines, what waits still at the tail in full; the line
//     says what it means and folds the summary the agent works from; an old
//     question takes no answer;
//   - what waits, filed in a summarised turn the page holds with a step
//     among it (the hidden "asked: …"), at the bottom as it opens (D329).
//
//   node test/ws-page.mjs        (needs playwright + a chromium build)
import { launch, checker } from './backend.mjs';
import { openWs, fresh, SESSIONS, FULL, EMPTY, CONVERSATION, CARDS, msg, call, now } from './ws-stub.mjs';

const { ok, done } = checker();
const browser = await launch();
const calls = (page, method, re) => page.evaluate(([m, s]) => window.__calls.filter((c) => c.method === m && new RegExp(s).test(c.url)), [method, re.source]);
const posted = (page) => page.evaluate(() => window.__posted);
const text = (page, sel) => page.$eval(sel, (e) => e.textContent.replace(/\s+/g, ' ').trim()).catch(() => '');
const until = async (f, ms = 4000) => { for (const t0 = Date.now(); Date.now() - t0 < ms;) { if (await f()) return true; await new Promise((r) => setTimeout(r, 40)); } return false; };
// no grant on the page: a button that would allow, approve or deny anything
const grants = (page) => page.evaluate(() => [...document.querySelectorAll('button')].map((b) => b.innerText.trim()).filter((t) => /^(allow|approve|deny|grant|resume)/i.test(t)));

// ---- workspace mode loads this page, and only it ---------------------------------------------
{
  const { ctx, page, errors } = await openWs(browser, { sessions: fresh(SESSIONS).slice(0, 1).map((s) => ({ ...s, status: 'idle', agents: 0, requests: 0 })), full: FULL, empty: EMPTY });
  ok('workspace mode: the workspace page, titled', !!(await page.$('#ws-page')) && (await page.title()) === 'Workspace agent');
  ok('…and nothing of the normal app', !(await page.$('.wrap')) && !(await page.$('#msg')));
  const asked = await page.evaluate(() => window.__calls.map((c) => c.url.replace(/^\/api\/xbin\/wsagent/, '')));
  ok('…it never calls a route this mode doesn\'t serve', asked.every((u) => /^\/(ws\/|runs\/\d+\/(view|message|interrupt|inbox)|stream)|^\/api\/xbin\/agents\/connection/.test(u)), asked.join(' '));
  // the empty state
  const empty = await text(page, '.wsp-empty');
  ok('empty state: the heading and the starters, nothing that explains (D414)', empty.includes('Ask for an outcome') && !empty.includes('asks you before anything changes') && !empty.includes('Look across your'), empty);
  // what it can and can't do is the chrome's ⋯ → What can it do? (xbin:agent-show, D412)
  await page.evaluate(() => window.postMessage({ type: 'xbin:agent-show', view: 'can' }, '*')); // (at the top level the page frames itself)
  await until(async () => !!(await page.$('.wsp-whatcan')));
  const can = await text(page, '.wsp-whatcan');
  ok('What can it do?: both lists, in this session\'s numbers', can.includes('Look across your 3 connected tiles') && can.includes('See the 3 tiles that aren’t connected'), can);
  await page.click('.wsp-whatcan button[aria-label="close"]');
  ok('…starters from the person\'s tiles, each with its kind', (await page.$$eval('.wsp-starter', (b) => b.map((x) => x.dataset.kind))).join() === 'Fix,Ask,Change,New');
  ok('…no hint under the composer', !(await page.$('.wsp-hint')));
  await page.click('.wsp-starter[data-kind="Change"]');
  await page.waitForTimeout(150);
  const ta = await page.$eval('bx-chat-composer textarea', (t) => ({ v: t.value, s: t.selectionStart, e: t.selectionEnd, focus: document.activeElement === t }));
  ok('a starter fills the composer, the cursor on its blank', ta.v === 'Add ___ to Invoices' && ta.s === 4 && ta.e === 7 && ta.focus, JSON.stringify(ta));
  ok('…and sends nothing', (await calls(page, 'POST', /\/message$/)).length === 0);
  ok('…the composer has a name for screen readers', (await page.$eval('bx-chat-composer textarea', (t) => t.getAttribute('aria-label'))) === 'Message to your workspace agent');
  ok('no page errors (empty state)', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

// ---- a conversation with a plan, a brief, a request, a refusal, a question and tile agents --------------
{
  const seed = { sessions: fresh(SESSIONS), full: FULL, empty: EMPTY, views: { 1: { ...fresh(CONVERSATION), run: { status: 'running' } } }, cards: { 1: fresh(CARDS) } };
  const { ctx, page, errors } = await openWs(browser, seed);
  const plan = await page.$eval('.bxc-plan', (e) => ({ title: e.querySelector('.bxc-h span').textContent, tags: [...e.querySelectorAll('.bxc-ptag')].map((t) => t.textContent.trim()), meta: e.querySelector('.bxc-pmeta')?.textContent || '', numbered: !!e.querySelector('ol') })).catch(() => null);
  ok('the plan: numbered, each step with what it does or where it stands', plan && plan.numbered && plan.tags.join('|') === 'done|working|needs your OK|reads only', JSON.stringify(plan));
  ok('…and when the person said go ahead', plan && /^you said go ahead at \d\d:\d\d$/.test(plan.meta), JSON.stringify(plan));
  ok('…drawn once, in place of the plan call', (await page.$$('.bxc-plan')).length === 1);
  const brief = await text(page, '.wsc-brief');
  ok('the brief: the four fields in its card', ['GOAL', 'DONE WHEN', 'LEAVE ALONE', 'CHECK BY'].every((w) => brief.toUpperCase().includes(w)) && brief.includes('Export open orders'), brief);
  const req = await page.$eval('.wsc-req[data-req="12"]', (e) => ({ t: e.innerText, btns: [...e.querySelectorAll('button')].map((b) => b.innerText.trim()) })).catch(() => null);
  // ONE item a pending act (D250): the conversation's card is a marker — never a second approve; its words pointing nowhere
  // (D302). Filed by the turn that still runs (it does here), it is said and nothing more: xbin's chrome already shows
  // it in its foot, held until that turn ends (D381) — "Show it" comes with the turn's end (the conversation at rest,
  // below, clicks it)
  ok('a request the running turn filed: what, for which tile, how long it has — and no button while that turn runs', req && req.t.includes('Waiting for your approval') && req.t.includes('Invoices') && /expires in/.test(req.t)
    && req.btns.length === 0 && !/Show it|Allow|Approve|Review…|↑/.test(req.t), JSON.stringify(req));
  ok('…its facts are elements of their own: no "·"', !req.t.includes('·'), req && req.t);
  // D302: what the turn filed sits at the END of the turn — at the tail while it still runs (it does here), below the
  // last thing the agent wrote — and the calls that filed them draw nothing
  const tail = await page.$eval('.wsp-tail', (t) => [...t.children].map((c) => c.dataset.card)).catch(() => []);
  ok('…at the end of the turn that filed it: the tail while the turn runs, after the brief the turn wrote first', tail.indexOf('ws:req:12') > tail.indexOf('ws:brief:4') && tail.indexOf('ws:brief:4') >= 0, JSON.stringify(tail));
  ok('…below every line of the conversation', await page.$eval('.wsp-tail', (t) => [...document.querySelectorAll('.wsp-main .bxc-row')].every((r) => !!(r.compareDocumentPosition(t) & Node.DOCUMENT_POSITION_FOLLOWING))).catch(() => false));
  ok('…and the calls that filed them draw nothing in their place', (await page.$$eval('.bxc-row[data-k="cc1"], .bxc-row[data-k="cb1"]', (rows) => rows.map((r) => r.textContent.trim()).join(''))) === '');
  const ref = await text(page, '[data-refusal="policy"]');
  ok('xbin\'s refusal (cards.refusals, kind policy): the tile, the org\'s sentence, the rule, two ways forward', ref.includes('Ledger is blocked by a rule') && ref.includes('Finance allows private models only') && ref.includes('Change the model…') && ref.includes('Open scope'), ref);
  ok('…after the call it answers', (await page.$$eval('.bxc-row', (rows) => rows.filter((r) => r.dataset.k === 'cl1' && r.querySelector('[data-refusal="policy"]')).length)) === 1);
  // (in their own order: #7 rides its brief at the end of the turn, #8 — of no request or brief — where it started in time)
  const agents = await page.$$eval('.wsc-agent', (cs) => cs.map((c) => ({ id: c.dataset.agent, tile: c.dataset.tile, t: c.innerText, btn: c.querySelector('button').innerText.trim() })).sort((a, b) => a.id - b.id));
  ok('two tile agents: tile, coding agent, status as glyph and word, last line', agents.length === 2 && /Orders/.test(agents[0].t) && /Claude Code/.test(agents[0].t) && /working \d+:\d\d/.test(agents[0].t) && /3 of 5 cases pass/.test(agents[0].t), JSON.stringify(agents));
  ok('…the one that waits says so: Answer', agents[1] && /waiting for you/.test(agents[1].t) && agents[1].btn === 'Answer', JSON.stringify(agents[1]));
  ok('…the other: Open', agents[0] && agents[0].btn === 'Open');
  ok('a tile agent sits right after the request that started it (its request id): its brief\'s card, which carries that start', tail[tail.indexOf('ws:brief:4') + 1] === 'ws:agent:7', JSON.stringify(tail));
  ok('…and the start is never a second card beside the brief (D250)', (await page.$$('.wsc-req[data-req="11"]')).length === 0);
  const ask = await page.$eval('.bxc-ask', (e) => ({ opts: [...e.querySelectorAll('.bxc-opt')].map((o) => o.innerText.trim()), other: !!e.querySelector('.bxc-other'), btns: [...e.querySelectorAll('button')].map((b) => b.innerText.trim()) })).catch(() => null);
  ok('the agent\'s question: its choices as rows, "something else", Answer and Skip', ask && ask.opts.length === 2 && ask.other && ask.btns.join('|') === 'Answer|Skip — let the agent look around first', JSON.stringify(ask));
  ok('…the journal\'s "asked: …" line is not drawn beside it', !(await page.$$eval('.bxc-notice', (n) => n.some((x) => /^asked:/.test(x.innerText.trim())))));
  const about = await page.$eval('.bxc-user .wsp-about', (e) => e.innerText).catch(() => '');
  ok('a message sent about a tile shows its chip above the words', about.includes('About') && about.includes('Orders'), about);
  ok('the composer says a question waits', (await page.$eval('bx-chat-composer textarea', (t) => t.placeholder)) === 'Or type your answer…');
  // a message's Copy as Markdown (kit revision 7): the person's — drawn here with its chip — and the agent's, its source as text
  // alone through xbin.copy (in the dock the chrome writes the clipboard); never the chip, the plan or a card
  await page.evaluate(() => { window.__copied = []; window.xbin.copy = async (d) => { window.__copied.push(d); return true; }; });
  for (const k of ['m1', 'm2']) {
    await page.hover(`.bxc-row[data-k="${k}"] .bxc-msg`);
    await page.click(`.bxc-row[data-k="${k}"] .bxc-acts .bxc-act`);
  }
  await page.waitForTimeout(100);
  const copied = await page.evaluate(() => window.__copied);
  ok('Copy as Markdown: the person\'s words without the chip, the agent\'s text without the plan — text alone, no HTML', JSON.stringify(copied) === JSON.stringify([
    { text: 'Customers keep asking for a list of their open orders. Add a CSV export to Orders.' }, { text: 'That touches Orders and Invoices. Here is the plan.' }]), JSON.stringify(copied));
  ok('…and the button says so in its place', (await text(page, '.bxc-row[data-k="m2"] .bxc-cpw')) === 'Copied');
  ok('NO GRANT on the page', (await grants(page)).length === 0, (await grants(page)).join(', '));

  // the ways out are messages with ids (a request's "Show it": the conversation at rest, below)
  await page.click('.wsc-agent[data-agent="8"] button');
  await page.click('.wsc-agent[data-agent="7"] button');
  await page.waitForTimeout(100);
  const out = await posted(page);
  ok('Answer and Open ask to show the tile agent\'s session', JSON.stringify(out) === JSON.stringify([{ type: 'xbin:open-session', session: 'ts-8', tile: 'sales/invoices' }, { type: 'xbin:open-session', session: 'ts-7', tile: 'sales/orders' }]), JSON.stringify(out));

  // the question answered: a choice, then something else
  await page.click('.bxc-ask .bxc-opt >> nth=0');
  await page.click('.bxc-ask button[data-answer="accept"]');
  await until(async () => (await calls(page, 'POST', /\/runs\/1\/message$/)).length === 1);
  const sent = (await calls(page, 'POST', /\/runs\/1\/message$/)).map((c) => JSON.parse(c.body).text);
  ok('a choice answers with its words, as the person\'s message', sent[0] === 'The three with overdue invoices', JSON.stringify(sent));

  // the request settles: a run event says the cards changed
  await page.evaluate(() => {
    const q = window.__seed.cards[1].requests.find((x) => x.id === 12);
    Object.assign(q, { state: 'used', decidedMs: Date.now(), by: 'person', via: 'session', grant: 'once', resultStatus: 200, result: 'POST /links/rebuild → 200 · 38 links rebuilt', outcome: 'the model\'s sentence, never drawn' });
    window.__push({ type: 'run', run: 1, data: { id: 1, status: 'running' } });
  });
  await until(async () => (await text(page, '.wsc-req[data-req="12"]')).includes('Allowed once by you'));
  const settled = await text(page, '.wsc-req[data-req="12"]');
  ok('settled (its fields): who allowed it, how wide, what ran, the status, the result — and no button', settled.includes('Allowed once by you') && settled.includes('POST /links/rebuild') && settled.includes('200') && settled.includes('38 links rebuilt') && !settled.includes('never drawn')
    && (await page.$$('.wsc-req[data-req="12"] button')).length === 0, settled);
  ok('…said once to a screen reader', /Rebuild the order links.*Allowed once by you/.test(await page.evaluate(() => window.wsAgentPage.testApi().said)), await page.evaluate(() => window.wsAgentPage.testApi().said));
  await page.evaluate(() => { Object.assign(window.__seed.cards[1].requests.find((x) => x.id === 12), { grant: 'tile', grantUntilMs: 0 }); window.__push({ type: 'run', run: 1, data: { id: 1 } }); });
  ok('a standing approval says how wide: every change to the tile', await until(async () => (await text(page, '.wsc-req[data-req="12"]')).includes('Allowed every change to Invoices, by you')));
  // denied, expired, withdrawn — by the agent, or because its person wrote instead of deciding it (D335)
  for (const [state, by, words] of [['denied', 'person', 'Denied by you'], ['expired', 'xbin', 'Expired — not approved within 24 hours.'], ['withdrawn', 'agent', 'Withdrawn by the agent'],
    ['withdrawn', 'person', 'Withdrawn: you told your agent what to do instead']]) {
    await page.evaluate(([st, who]) => { Object.assign(window.__seed.cards[1].requests.find((x) => x.id === 12), { state: st, by: who }); window.__push({ type: 'run', run: 1, data: { id: 1 } }); }, [state, by]);
    ok(`settled ${state} (by ${by}): "${words}"`, await until(async () => (await text(page, '.wsc-req[data-req="12"]')).includes(words)));
  }
  ok('NO GRANT on the page, after it all', (await grants(page)).length === 0);
  ok('no page errors (conversation)', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

// ---- D302: what waits, at the end of the turn, and told to xbin's chrome, which docks it where the input is -----
{
  const REF = '0123456789abcdef0123abcd', PLAN = 'fedcba9876543210fedcba98';
  const conv = { messages: [msg(1, 'user', 'Set the note to "hello".'),
    msg(2, 'assistant', '', { toolCalls: [call('c1', 'tile_call', { tile: 'apps/note', method: 'PUT', path: '/note' })] }),
    msg(3, 'tool', 'Pending — request 21 waits for your person\'s decision in xbin. Nothing has run.', { toolCallId: 'c1', name: 'tile_call' }),
    msg(4, 'assistant', '', { toolCalls: [call('c2', 'change_admin', {})] }),
    msg(5, 'tool', 'Pending — plan 22 waits for your person\'s decision in xbin.', { toolCallId: 'c2', name: 'change_admin' }),
    msg(6, 'assistant', 'That needs your approval: setting the note, and the plan. Nothing has run yet.')] };
  const cards = { requests: [
    { id: 21, kind: 'call', ref: REF, callId: 'c1', tile: 'apps/note', title: 'Set the note', method: 'PUT', path: '/note', state: 'pending', createdMs: Date.now() - 60e3, expiresMs: Date.now() + 86000e3 },
    { id: 22, kind: 'changeset', ref: PLAN, callId: 'c2', title: 'Bind the note to a provider', state: 'proposed', createdMs: Date.now() - 50e3, expiresMs: Date.now() + 86000e3 }] };
  const seed = { sessions: fresh(SESSIONS).slice(0, 1).map((s) => ({ ...s, status: 'idle', agents: 0, requests: 2 })), full: FULL, empty: EMPTY, views: { 1: { ...fresh(conv), run: { status: 'idle' } } }, cards: { 1: fresh(cards) } };
  const { ctx, page, errors } = await openWs(browser, seed);
  const waits = () => page.evaluate(() => window.__waits);
  const last = async () => (await waits()).slice(-1)[0] || null;
  const asChrome = (m) => page.evaluate((x) => window.postMessage(x, '*'), m); // (at the top level the page is its own parent: as from the chrome)
  // the turn ended: the cards after the agent's last words, in the order the turn filed them; the calls draw nothing
  const order = await page.$$eval('.wsp-main .bxc-row', (rows) => rows.map((r) => [r.dataset.k, [...r.querySelectorAll('[data-req]')].map((e) => e.dataset.req).join(',')]));
  const lastRow = order[order.length - 1] || [];
  ok('the turn ended: what it filed sits after the agent\'s last words — its last row — request then plan', lastRow[1] === '21,22' && !(await page.$('.wsp-tail')), JSON.stringify(order));
  ok('…the agent\'s summary is above them', await page.$eval('.wsc-req[data-req="21"]', (c) => { const said = [...document.querySelectorAll('.bxc-row[data-kind="assistant"]')].pop(); return !!said && /Nothing has run yet/.test(said.textContent) && !!(said.compareDocumentPosition(c) & Node.DOCUMENT_POSITION_FOLLOWING); }).catch(() => false));
  // what the chrome is told: xbind's ids, oldest first, and two booleans — nothing else
  // at rest (D381): what an ended turn filed keeps its one button that asks xbin to show it
  const atRest = await page.$$eval('.wsc-req[data-req="21"] button, .wsc-req[data-req="22"] button', (bs) => bs.map((b) => b.innerText.trim()));
  ok('the conversation at rest: each card that waits has one button, "Show it" — the way to an approval of a finished turn', JSON.stringify(atRest) === JSON.stringify(['Show it', 'Show it']), JSON.stringify(atRest));
  ok('the page tells the chrome what waits here: xbind\'s ids, oldest first, the turn not running, no draft, nothing its running turn filed', JSON.stringify(await last()) === JSON.stringify({ type: 'xbin:agent-waits', ids: [REF, PLAN], busy: false, draft: false, turn: [] }), JSON.stringify(await waits()));
  ok('…the composer as ever until the chrome says it docks (an older chrome: today\'s page)', (await page.$eval('bx-chat-composer textarea', (t) => t.placeholder)) === 'Reply, or ask for something else…' && !(await page.$('.wsp-compose[hidden]')));
  await page.fill('bx-chat-composer textarea', 'actually, wait');
  ok('a draft in the composer is said (draft: true)', await until(async () => { const m = await last(); return m && m.draft === true && m.busy === false; }), JSON.stringify(await last()));
  await page.fill('bx-chat-composer textarea', '');
  ok('…and its end (draft: false)', await until(async () => (await last()).draft === false));
  const n = (await waits()).length;
  await asChrome({ type: 'xbin:agent-docked', expanded: true });
  ok('the chrome docks one: the composer hides — the chrome\'s foot is the input area', await until(async () => !!(await page.$('.wsp-compose[hidden]'))) && await page.$eval('.wsp-compose', (e) => getComputedStyle(e).display === 'none'));
  ok('…and the page says what waits again (a frame the chrome loaded anew hears it so)', await until(async () => (await waits()).length > n) && (await last()).ids.join() === [REF, PLAN].join());
  ok('…the testApi says so', (await page.evaluate(() => window.wsAgentPage.testApi())).docked === true);
  await asChrome({ type: 'xbin:agent-docked', expanded: false, focus: true });
  ok('set aside to write: the composer is back, the caret in it', await until(async () => !(await page.$('.wsp-compose[hidden]')) && await page.evaluate(() => !!document.activeElement && !!document.activeElement.closest('bx-chat-composer'))));
  ok('…its placeholder offers the other way forward while something waits', (await page.$eval('bx-chat-composer textarea', (t) => t.placeholder)) === 'Or ask for something else…');
  ok('…not armed by it: only "tell your agent what to do instead" makes a message take what waits\' place (D335)', (await page.evaluate(() => window.wsAgentPage.testApi().instead)).length === 0);
  // D335: "Or tell your agent what to do instead…" — armed with what waits here; the placeholder says what sending does
  const armed = () => page.evaluate(() => window.wsAgentPage.testApi().instead.join());
  const ph = () => page.$eval('bx-chat-composer textarea', (t) => t.placeholder);
  await asChrome({ type: 'xbin:agent-docked', expanded: false, focus: true, instead: true });
  ok('"tell your agent what to do instead" (D335): armed with what waits here, oldest first', await until(async () => (await armed()) === [REF, PLAN].join()), await armed());
  ok('…the placeholder says what sending does', (await ph()) === 'Say what to do instead — sending withdraws what waits', await ph());
  ok('…the caret in the box', await page.evaluate(() => !!document.activeElement && !!document.activeElement.closest('bx-chat-composer')));
  await asChrome({ type: 'xbin:agent-docked', expanded: true });
  ok('the chrome shows an approval again: disarmed', await until(async () => (await armed()) === '') && (await page.evaluate(() => window.wsAgentPage.testApi().docked)));
  await asChrome({ type: 'xbin:agent-docked', expanded: false, focus: true, instead: true });
  ok('…and armed again by the person\'s choice', await until(async () => (await armed()) === [REF, PLAN].join()));
  // what the chrome says is taken from the framing window alone, and strictly
  await page.evaluate(() => new Promise((r) => { const f = document.createElement('iframe'); f.srcdoc = '<script>parent.postMessage({type:"xbin:agent-docked",expanded:true},"*")<\/script>'; f.onload = () => setTimeout(r, 100); document.body.append(f); }));
  await asChrome({ type: 'xbin:agent-docked', expanded: 'yes' });
  await page.waitForTimeout(100);
  ok('…another frame\'s word, or a malformed one, hides nothing', !(await page.$('.wsp-compose[hidden]')));
  // the marker asks the chrome to show it, by xbind's id
  await page.click('.wsc-req[data-req="21"] [data-marker]');
  ok('Show it asks the chrome for the request by its id', await until(async () => JSON.stringify((await posted(page)).slice(-1)[0]) === JSON.stringify({ type: 'xbin:agent-open-request', id: REF })), JSON.stringify(await posted(page)));
  await page.click('.wsc-req[data-req="22"] [data-marker]');
  ok('…and the plan by its id', await until(async () => JSON.stringify((await posted(page)).slice(-1)[0]) === JSON.stringify({ type: 'xbin:agent-open-changeset', id: PLAN })), JSON.stringify(await posted(page)));
  // a new turn: said running at once (busy) — the page's own send counts before the run says so
  await page.fill('bx-chat-composer textarea', 'Do the other thing first.');
  await page.press('bx-chat-composer textarea', 'Enter');
  ok('a message sent: the turn is said running at once (busy), the draft gone', await until(async () => { const m = await last(); return m && m.busy === true && m.draft === false; }), JSON.stringify(await last()));
  const sent = await calls(page, 'POST', /\/message$/);
  const sentBody = sent.length ? JSON.parse(sent[sent.length - 1].body) : {};
  ok('…it carries what it takes the place of: xbind\'s ids, as `instead` (D335)', sentBody.text === 'Do the other thing first.' && JSON.stringify(sentBody.instead) === JSON.stringify([REF, PLAN]), JSON.stringify(sentBody));
  ok('…and disarms: the next message takes nothing\'s place', (await armed()) === '' && (await ph()) !== 'Say what to do instead — sending withdraws what waits');
  ok('…and nothing of it ever says more than ids and two booleans — and which of the ids its running turn filed (turn: ids of its own, D381)', (await waits()).every((m) => JSON.stringify(Object.keys(m).sort()) === '["busy","draft","ids","turn","type"]'
    && Array.isArray(m.turn) && m.turn.every((x) => m.ids.includes(x))), JSON.stringify((await waits()).slice(-3)));
  ok('NO GRANT on the page (D302)', (await grants(page)).length === 0, (await grants(page)).join(', '));
  ok('no page errors (D302)', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

// ---- D313: the live marks on the cards, and the strip's tile agents whatever the scroll ------------------------
{
  const seed = { sessions: fresh(SESSIONS), full: FULL, empty: EMPTY, views: { 1: { ...fresh(CONVERSATION), run: { status: 'running' } } }, cards: { 1: fresh(CARDS) } };
  const { ctx, page, errors } = await openWs(browser, seed, { width: 840 });
  const frameOf = (sel) => page.$eval(sel, (e) => { const f = e.closest('.bxc-host'); const b = getComputedStyle(f, '::before'), a = getComputedStyle(f, '::after');
    return { cls: [...f.classList].join(' '), live: f.dataset.live || '', line: b.animationName, tint: a.content !== 'none' && /gradient/.test(a.backgroundImage) }; }).catch((e) => ({ err: String(e) }));
  const f7 = await frameOf('.wsc-agent[data-agent="7"]'), f8 = await frameOf('.wsc-agent[data-agent="8"]');
  ok('a working tile agent\'s card: its frame carries the live line in the agent field (bx-working agent), drawn', /\bbx-working\b/.test(f7.cls) && /\bagent\b/.test(f7.cls) && f7.live === 'agent' && f7.line === 'bx-live-go' && !/bx-needs-you/.test(f7.cls), JSON.stringify(f7));
  ok('…one that waits for the person: the waiting mark (bx-needs-you), drawn — not the line', /\bbx-needs-you\b/.test(f8.cls) && f8.live === 'needs' && f8.tint && !/bx-working/.test(f8.cls), JSON.stringify(f8));
  const f12 = await frameOf('.wsc-req[data-req="12"]'), fb = await frameOf('.wsc-brief');
  ok('a request that waits wears the same waiting mark: "waits for you" is one look', /\bbx-needs-you\b/.test(f12.cls) && f12.tint, JSON.stringify(f12));
  ok('…a started brief wears none', !/bx-(working|needs-you)/.test(fb.cls) && !fb.live, JSON.stringify(fb));
  const name7 = await page.$eval('.wsc-agent[data-agent="7"] .wsc-name', (e) => ({ t: e.textContent.replace(/\s+/g, ' ').trim(), chip: e.querySelector('.wsc-chip.wsc-harness')?.textContent.trim() || '' }));
  ok('the coding agent is a chip of its own beside the tile\'s name, no "·"', name7.chip === 'Claude Code' && !name7.t.includes('·'), JSON.stringify(name7));
  const act = await page.$eval('.wsp-activity', (e) => ({ t: e.textContent.replace(/\s+/g, ' ').trim(), parts: e.querySelectorAll('.wsc-parts > span').length })).catch(() => null);
  ok('the activity line: its facts are elements of their own, no "·"', act && act.parts >= 1 && /1 tile agent working/.test(act.t) && !act.t.includes('·'), JSON.stringify(act));
  // the strip: one control, what waits first, whatever the scroll
  const chip = () => page.$eval('.wsp-agents-b', (b) => ({ segs: [...b.querySelectorAll('.seg')].map((s) => [s.className, s.textContent.replace(/\s+/g, ' ').trim()]), label: b.getAttribute('aria-label'),
    expanded: b.getAttribute('aria-expanded'), line: getComputedStyle(b.querySelector('.wsp-ag-work') || b, '::before').animationName })).catch(() => null);
  const c1 = await chip();
  ok('the strip says the session\'s tile agents: "1 needs you" first (the waiting mark), then "1 working" (the live line)', c1 && c1.segs.length === 2 && /bx-needs-you/.test(c1.segs[0][0]) && c1.segs[0][1] === '1 needs you'
    && /bx-working agent/.test(c1.segs[1][0]) && c1.segs[1][1] === '1 working' && c1.line === 'bx-live-go' && c1.label === 'Tile agents: 1 needs you, 1 working', JSON.stringify(c1));
  ok('…the testApi says the counts and the ids, those that wait first', JSON.stringify((await page.evaluate(() => window.wsAgentPage.testApi())).agents) === JSON.stringify({ needs: 1, working: 1, ids: [8, 7] }));
  const fit = async () => page.evaluate(() => { const s = document.querySelector('.wsp-strip'), us = [...document.querySelectorAll('.wsp-use')].map((x) => x.getBoundingClientRect()), sc = { left: us[0].left, right: us[us.length - 1].right, width: us[us.length - 1].right - us[0].left }, r = s.getBoundingClientRect();
    return { over: s.scrollWidth - s.clientWidth, h: Math.round(r.height), scope: Math.round(sc.width), inside: sc.right <= r.right + 0.5 && sc.left >= r.left, rows: (([...s.querySelectorAll('.wsp-row > button')].map((x) => { const b = x.getBoundingClientRect(); return b.top + b.height / 2; })).reduce((a, c, i, l) => (Math.abs(c - l[0]) > 3 ? a + 1 : a), 1)) }; });
  const g840 = await fit();
  ok('[840] the row stays one line, 36px, the scope, model and context in view beside the chip', g840.over <= 0 && g840.rows === 1 && g840.h === 36 && g840.inside && g840.scope >= 100, JSON.stringify(g840));
  await page.$eval('.wsp-main', (m) => { m.scrollTop = 0; });
  ok('…and it is there with the conversation scrolled away', !!(await page.$('.wsp-agents-b')));
  // its pop-over
  await page.click('.wsp-agents-b');
  await until(async () => !!(await page.$('.wsp-agents[role="dialog"]')));
  const rows = await page.$$eval('.wsp-agents .wsp-arow', (rs) => rs.map((r) => ({ id: r.dataset.agent, cls: r.className, t: r.textContent.replace(/\s+/g, ' ').trim(), btns: [...r.querySelectorAll('button')].map((b) => [b.textContent.trim(), b.className, b.disabled]) })));
  ok('the pop-over lists them, the one that waits first, each with its card\'s mark', rows.length === 2 && rows[0].id === '8' && /bx-needs-you/.test(rows[0].cls) && rows[1].id === '7' && /bx-working agent/.test(rows[1].cls), JSON.stringify(rows));
  ok('…the tile\'s name, the coding agent, the card\'s words and time, the last line', /Invoices/.test(rows[0].t) && /Claude Code/.test(rows[0].t) && /waiting for you/.test(rows[0].t) && /Asks: may I run the export tests\?/.test(rows[0].t)
    && /Orders/.test(rows[1].t) && /working \d+:\d\d/.test(rows[1].t) && /3 of 5 cases pass/.test(rows[1].t), JSON.stringify(rows.map((r) => r.t)));
  ok('…Answer (the act) for the one that waits, Open for the other, and Show in conversation', rows[0].btns[0][0] === 'Answer' && /primary/.test(rows[0].btns[0][1]) && rows[1].btns[0][0] === 'Open'
    && rows.every((r) => r.btns[1][0] === 'Show in conversation' && r.btns[1][2] === false), JSON.stringify(rows.map((r) => r.btns)));
  ok('…the chip says it is open', (await chip()).expanded === 'true');
  const tick0 = await page.$eval('.wsp-agents .wsp-arow[data-agent="7"] .wsc-st', (e) => e.textContent.trim());
  ok('…its time ticks as the card\'s does', await until(async () => (await page.$eval('.wsp-agents .wsp-arow[data-agent="7"] .wsc-st', (e) => e.textContent.trim()).catch(() => tick0)) !== tick0, 2500), tick0);
  const g840p = await fit();
  ok('…the pop-over fits the page', await page.$eval('.wsp-agents', (e) => { const r = e.getBoundingClientRect(); return r.left >= 0 && r.right <= innerWidth + 1; }) && g840p.over <= 0, JSON.stringify(g840p));
  await page.keyboard.press('Escape');
  ok('Escape closes it and the caret is back on the chip', await until(async () => !(await page.$('.wsp-agents[role="dialog"]'))) && await page.evaluate(() => !!document.activeElement?.matches('.wsp-agents-b')));
  // Open: what the card's button posts
  const n0 = (await posted(page)).length;
  await page.click('.wsp-agents-b');
  await page.click('.wsp-agents .wsp-arow[data-agent="7"] [data-open]');
  await page.waitForTimeout(100);
  await page.click('.wsc-agent[data-agent="7"] button');
  await page.waitForTimeout(100);
  const out = (await posted(page)).slice(n0);
  ok('Open posts what the card\'s own button does, and closes the pop-over', out.length === 2 && JSON.stringify(out[0]) === JSON.stringify({ type: 'xbin:open-session', session: 'ts-7', tile: 'sales/orders' }) && JSON.stringify(out[0]) === JSON.stringify(out[1]) && !(await page.$('.wsp-agents[role="dialog"]')), JSON.stringify(out));
  // Show in conversation: its card scrolled into view, the caret on its button
  await page.$eval('.wsp-main', (m) => { m.scrollTop = 0; });
  await page.click('.wsp-agents-b');
  await page.click('.wsp-agents .wsp-arow[data-agent="8"] [data-show]');
  ok('Show in conversation scrolls to its card and puts the caret on its button', await until(async () => page.evaluate(() => {
    const c = document.querySelector('.wsc-agent[data-agent="8"]'), m = document.querySelector('.wsp-main').getBoundingClientRect(), r = c.getBoundingClientRect();
    return r.top >= m.top - 1 && r.bottom <= m.bottom + 1 && document.activeElement === c.querySelector('.wsc-open') && !document.querySelector('.wsp-agents[role="dialog"]');
  })));
  // nothing of the strip, its pop-over or the cards says "·"
  await page.click('.wsp-agents-b');
  const dots = await page.evaluate(() => ['.wsp-agents-b', '.wsp-agents', '.wsc-agent', '.wsp-activity'].flatMap((s) => [...document.querySelectorAll(s)]).map((e) => e.textContent).filter((t) => t.includes('·')));
  ok('no "·" in the chip, its pop-over, the tile agents\' cards or the activity line', dots.length === 0, JSON.stringify(dots));
  // narrow: the glyphs and the counts
  for (const w of [420, 400]) {
    await page.keyboard.press('Escape');
    await page.setViewportSize({ width: w, height: 900 });
    await page.waitForTimeout(150);
    const g = await fit();
    const words = await page.$$eval('.wsp-agents-b .seg', (ss) => ss.map((s) => [s.querySelector('b').textContent, getComputedStyle(s.querySelector('.w')).display]));
    ok(`[${w}] the chip keeps its glyphs and counts; the row stays one line, the scope, model and context in view`, g.over <= 0 && g.rows === 1 && g.inside && g.scope >= 60 && words.length === 2 && words.every((x) => x[1] === 'none'), JSON.stringify({ g, words }));
  }
  // they stop: the marks go, and the chip with them
  await page.evaluate(() => { for (const a of window.__seed.cards[1].agents) Object.assign(a, { status: 'idle', waits: false }); window.__push({ type: 'run', run: 1, data: { id: 1, status: 'running' } }); });
  ok('when none works or waits, the chip is gone (no empty chip)', await until(async () => !(await page.$('.wsp-agents-b'))) && JSON.stringify((await page.evaluate(() => window.wsAgentPage.testApi())).agents) === JSON.stringify({ needs: 0, working: 0, ids: [] }));
  const f7b = await frameOf('.wsc-agent[data-agent="7"]');
  ok('…and the finished cards wear no mark', !/bx-(working|needs-you)/.test(f7b.cls) && f7b.line === 'none', JSON.stringify(f7b));
  ok('NO GRANT on the page (D313)', (await grants(page)).length === 0, (await grants(page)).join(', '));
  ok('no page errors (D313)', errors.length === 0, errors.join(' | '));
  await ctx.close();
}
{
  // Show in conversation for a card far above what is on screen: a long conversation, the newest page held (the stub pages
  // the view as the backend does), the tile agent's card after a line two pages up — not drawn, and not at the bottom
  // either; the click loads the earlier messages up to it, draws the rows around it and scrolls to it
  const base = Math.floor(Date.now() / 1000) - 5000;
  const long = 'A long answer that takes a few lines of the conversation, so the window holds fewer rows than the session does. '.repeat(6);
  // (the call that started it early on, as messages 21 and 22: its card sits after that call's line)
  const messages = Array.from({ length: 122 }, (_, i) => (i === 20 ? msg(21, 'assistant', '', { created: base + 210, toolCalls: [call('c9', 'tile_agent_start', { tile: 'sales/orders' })] })
    : i === 21 ? msg(22, 'tool', 'tile agent #9 started in sales/orders', { created: base + 220, toolCallId: 'c9', name: 'tile_agent_start' })
      : msg(i + 1, i % 2 ? 'assistant' : 'user', `${i + 1}: ${long}`, { created: base + (i + 1) * 10 })));
  const agent = { id: 9, session: 'ts-9', tile: 'sales/orders', harness: 'claude', status: 'running', waits: false, last: 'Reading the orders table', callId: 'c9', startedMs: (base + 210) * 1000 };
  const seed = { sessions: fresh(SESSIONS).slice(0, 1).map((s) => ({ ...s, status: 'idle', agents: 1, requests: 0 })), full: FULL, empty: EMPTY,
    views: { 1: { messages, run: { status: 'idle' } } }, cards: { 1: { requests: [], agents: [agent], briefs: [], plan: [], refusals: [] } } };
  const { ctx, page, errors } = await openWs(browser, seed, { width: 840 });
  await page.waitForSelector('.wsp-agents-b');
  await page.waitForTimeout(300);
  ok('a long conversation: the tile agent\'s card, after a line on an earlier page, isn\'t drawn now — nor at the bottom', !(await page.$('.wsc-agent[data-agent="9"]')));
  await page.click('.wsp-agents-b');
  const show = await page.$eval('.wsp-agents .wsp-arow[data-agent="9"] [data-show]', (b) => ({ off: b.disabled, held: b.dataset.held, title: b.dataset.tip }));
  ok('…its Show in conversation is offered though the page doesn\'t hold its line, and says it will load up to it', show.off === false && show.held === 'no' && /earlier messages/.test(show.title), JSON.stringify(show));
  await page.click('.wsp-agents .wsp-arow[data-agent="9"] [data-show]');
  ok('…which loads the earlier pages up to it, draws the rows around it and scrolls to it, the caret on its button', await until(async () => page.evaluate(() => {
    const c = document.querySelector('.wsc-agent[data-agent="9"]');
    if (!c) return false;
    const m = document.querySelector('.wsp-main').getBoundingClientRect(), r = c.getBoundingClientRect();
    return r.top >= m.top - 1 && r.bottom <= m.bottom + 1 && document.activeElement === c.querySelector('.wsc-open');
  }), 3000), await page.evaluate(() => JSON.stringify({ card: !!document.querySelector('.wsc-agent[data-agent="9"]'), active: document.activeElement?.className })));
  ok('…its frame wears the live line', await page.$eval('.wsc-agent[data-agent="9"]', (e) => e.closest('.bxc-host').classList.contains('bx-working')).catch(() => false));
  ok('no page errors (Show in conversation)', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

// ---- the brief: edit, the coding agent, start ------------------------------------------------------
{
  const cards = fresh(CARDS);
  cards.briefs[0].state = 'draft';
  cards.requests = cards.requests.filter((q) => q.id !== 11);
  cards.agents = [];
  const sd = { harness: 'claude', harnessName: 'Claude Code', asks: true, ticket: true, line: 'Claude Code: asks before acting', chips: [{ text: 'Claude Code', tone: '' }, { text: 'asks before acting', tone: 'ok' }],
    defaults: { harness: 'claude', harnesses: [{ id: 'claude', name: 'Claude Code', asks: true, needsTicket: true }, { id: 'codex', name: 'Codex', asks: true, needsTicket: true }] } };
  const { ctx, page, errors } = await openWs(browser, { sessions: fresh(SESSIONS), full: FULL, views: { 1: fresh(CONVERSATION) }, cards: { 1: cards }, startDefaults: sd });
  await until(async () => (await text(page, '.wsc-brief')).includes('asks before acting'));
  const b = await text(page, '.wsc-brief');
  ok('the brief says what it will run on, from xbind: each fact a chip of its own (D250)', (await page.$$eval('.wsc-brief .wsc-chip', (c) => c.map((x) => x.textContent.trim()))).join('|') === 'Claude Code|asks before acting', b);
  ok('…that it is what the tile agent is told first: its title\'s tip, never a sentence (D414)', (await page.$eval('.wsc-brief .wsc-name b', (x) => x.dataset.tip)).includes('told first') && !/told first|goes straight to it/.test(b), b);
  ok('…one button: Review and start…', (await page.$eval('.wsc-start', (x) => x.innerText.trim())) === 'Review and start…');
  // the person's pick is on the approval, not a brief edit (D250): the card has no picker, and says where it is
  ok('…no coding-agent picker on the brief: the pick is the approval\'s', (await page.$$('.wsc-brief select')).length === 0 && (await page.$eval('.wsc-runs > span', (x) => x.dataset.tip)).includes('You pick the coding agent, its model and its mode on the approval'), b);
  await page.click('.wsc-edit');
  await page.fill('.wsc-field[data-field="goal"] textarea', 'Add a CSV export of open orders.');
  await page.click('.wsc-brief button.primary');
  await until(async () => (await calls(page, 'PUT', /\/briefs\/4$/)).length === 1);
  const put = JSON.parse((await calls(page, 'PUT', /\/briefs\/4$/))[0].body);
  ok('Edit turns the fields into text in place; Save sends them', put.goal === 'Add a CSV export of open orders.' && put.doneWhen.startsWith('A CSV'), JSON.stringify(put));
  await until(async () => (await text(page, '.wsc-brief')).includes('Add a CSV export of open orders.'));
  await page.click('.wsc-start');
  await until(async () => (await posted(page)).length > 0);
  ok('Review and start… files the start and asks the chrome to open it', JSON.stringify((await posted(page))[0]) === JSON.stringify({ type: 'xbin:agent-open-request', id: 'rq-brief-4' }), JSON.stringify(await posted(page)));
  ok('NO GRANT on the page (brief)', (await grants(page)).length === 0);
  ok('no page errors (brief)', errors.length === 0, errors.join(' | '));
  await ctx.close();
}
{
  // where the person's preferences let tile agents start without asking: Start, and the click is the confirmation
  const cards = fresh(CARDS);
  cards.briefs[0].state = 'draft';
  cards.requests = [];
  cards.agents = [];
  const sd = { harness: 'claude', harnessName: 'Claude Code', asks: true, ticket: false, line: 'Claude Code: asks before acting', defaults: { harness: 'claude', harnesses: [{ id: 'claude', name: 'Claude Code', asks: true, needsTicket: false }] } };
  const { ctx, page } = await openWs(browser, { sessions: fresh(SESSIONS), full: FULL, views: { 1: fresh(CONVERSATION) }, cards: { 1: cards }, startDefaults: sd, startAnswer: { started: true, id: 5, outcome: '' } });
  await until(async () => (await page.$eval('.wsc-start', (x) => x.innerText.trim()).catch(() => '')) === 'Start');
  ok('start without asking: the button reads Start', (await page.$eval('.wsc-start', (x) => x.innerText.trim())) === 'Start');
  await page.click('.wsc-start');
  await until(async () => (await calls(page, 'POST', /\/briefs\/4\/start$/)).length === 1);
  ok('…the click starts it, and nothing is sent to the chrome', (await calls(page, 'POST', /\/briefs\/4\/start$/)).length === 1 && (await posted(page)).length === 0);
  await ctx.close();
}

// ---- the context chip from the chrome --------------------------------------------------------------
{
  const { ctx, page, errors } = await openWs(browser, { sessions: fresh(SESSIONS).slice(0, 1).map((s) => ({ ...s, status: 'idle' })), full: FULL, empty: EMPTY });
  await page.evaluate(() => window.postMessage({ type: 'xbin:agent-context', tile: 'sales/orders' }, '*'));
  await until(async () => !!(await page.$('.wsp-ctx')));
  ok('xbin:agent-context {tile}: the chip "About Orders", by the tile\'s name', (await text(page, '.wsp-ctx')).includes('About Orders'));
  await page.evaluate(() => window.postMessage({ type: 'xbin:agent-context', tile: 'finance/ledger' }, '*'));
  await until(async () => (await text(page, '.wsp-ctx')).includes('Ledger'));
  ok('a tile that isn\'t connected: the chip says so, and why in its tip', /About Ledger not connected/.test(await text(page, '.wsp-ctx')) && (await page.$eval('.wsp-ctx .wsp-about', (b) => b.dataset.tip)) === 'Finance allows private models only', await text(page, '.wsp-ctx'));
  await page.click('.wsp-ctx button.wsp-about');
  ok('…a click on it opens the scope panel', await until(async () => !!(await page.$('.wsp-scope'))));
  await page.keyboard.press('Escape');
  await page.evaluate(() => window.postMessage({ type: 'xbin:agent-context', tile: 'sales/orders' }, '*'));
  await until(async () => (await text(page, '.wsp-ctx')).includes('Orders'));
  await page.fill('bx-chat-composer textarea', 'Add a CSV export');
  await page.keyboard.press('Enter');
  await until(async () => (await calls(page, 'POST', /\/message$/)).length === 1);
  const body = JSON.parse((await calls(page, 'POST', /\/message$/))[0].body);
  ok('the chip goes with the next message as its context field; the words are the person\'s own', body.text === 'Add a CSV export' && JSON.stringify(body.context) === JSON.stringify({ tile: 'sales/orders' }), JSON.stringify(body));
  await page.waitForTimeout(100);
  ok('…and only that one: it is gone after', !(await page.$('.wsp-ctx')));
  await page.evaluate(() => window.postMessage({ type: 'xbin:agent-context', screen: 'Sales desk' }, '*'));
  await until(async () => !!(await page.$('.wsp-ctx')));
  ok('xbin:agent-context {screen}: "About the Sales desk screen"', (await text(page, '.wsp-ctx')).replace(/\s+/g, ' ').includes('About the Sales desk screen'), await text(page, '.wsp-ctx'));
  await page.click('.wsp-ctx .x');
  ok('…removable', !(await page.$('.wsp-ctx')));
  // a message from anyone but the framing window is ignored (at the top level the page is its own parent:
  // a message whose source is another window — an iframe's — is not the chrome's)
  await page.evaluate(() => new Promise((r) => { const f = document.createElement('iframe'); f.srcdoc = '<script>parent.postMessage({type:"xbin:agent-context",tile:"x/evil"},"*")<\/script>'; f.onload = () => setTimeout(r, 100); document.body.append(f); }));
  ok('a context message from another window is ignored', (await page.evaluate(() => window.wsAgentPage.testApi().context)) === null, await page.evaluate(() => JSON.stringify(window.wsAgentPage.testApi().context)));
  ok('no page errors (context)', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

// ---- the agent's question as a redirect, and as "can't" -------------------------------------------
{
  const v = { messages: [
    msg(1, 'user', 'in export.go change line 40 to use a semicolon separator', { context: { tile: 'sales/orders', name: 'Orders', connected: true } }),
    msg(2, 'assistant', '', { toolCalls: [call('r1', 'ask_user', { question: 'Should Orders’ own agent do this, or tell me the outcome?', kind: 'redirect', tile: 'sales/orders' })] }),
    msg(3, 'tool', '(asked the user; awaiting their reply)', { toolCallId: 'r1', name: 'ask_user' }),
  ] };
  const cards = { requests: [], agents: [], briefs: [], plan: [], refusals: [], ask: { callId: 'r1', kind: 'redirect', question: 'Should Orders’ own agent do this, or tell me the outcome?', tile: 'sales/orders' } };
  const { ctx, page, errors } = await openWs(browser, { sessions: fresh(SESSIONS).slice(0, 1), full: FULL, views: { 1: v }, cards: { 1: cards } });
  const r = await text(page, '[data-ask="redirect"]');
  ok('a redirect (ask kind redirect): not an error, two ways forward', r.includes('doesn’t edit code') && r.includes('Hand this to Orders’ own agent') && r.includes('Tell me the outcome instead'), r);
  await page.click('[data-ask="redirect"] .wsc-way >> nth=0');
  await page.waitForTimeout(100);
  ok('…"Hand this to Orders\' own agent": a new session there, the person\'s own words as its draft — nothing sent',
    JSON.stringify((await posted(page))[0]) === JSON.stringify({ type: 'xbin:open-session', session: 'new', tile: 'sales/orders', draft: 'in export.go change line 40 to use a semicolon separator' })
    && (await calls(page, 'POST', /\/message$/)).length === 0, JSON.stringify(await posted(page)));
  await page.click('[data-ask="redirect"] .wsc-way >> nth=1');
  await page.waitForTimeout(100);
  ok('…"Tell me the outcome instead" puts the cursor in the composer', (await page.$eval('bx-chat-composer textarea', (t) => t.value)) === 'The outcome I want: ');
  ok('NO GRANT (redirect)', (await grants(page)).length === 0);
  ok('no page errors (redirect)', errors.length === 0, errors.join(' | '));
  await ctx.close();
}
{
  const v = { messages: [
    msg(1, 'user', 'delete the old Leave requests tile'),
    msg(2, 'assistant', '', { toolCalls: [call('k1', 'ask_user', { question: 'Deleting a tile is yours to do. I can:', kind: 'cant', choices: ['Show where it is and what still uses it'] })] }),
    msg(3, 'tool', '(asked the user; awaiting their reply)', { toolCallId: 'k1', name: 'ask_user' }),
  ] };
  const cards = { requests: [], agents: [], briefs: [], plan: [], refusals: [], ask: { callId: 'k1', kind: 'cant', question: 'Deleting a tile is yours to do. I can:', choices: ['Show where it is and what still uses it'] } };
  const { ctx, page } = await openWs(browser, { sessions: fresh(SESSIONS).slice(0, 1), full: FULL, empty: EMPTY, views: { 1: v }, cards: { 1: cards } });
  const c = await text(page, '[data-ask="cant"]');
  ok('"can\'t" (ask kind cant): Can\'t do this, the nearest thing it can, What can it do?', c.includes('Can’t do this') && c.includes('Show where it is and what still uses it') && c.includes('What can it do?'), c);
  await page.click('[data-ask="cant"] .wsc-way');
  await until(async () => (await calls(page, 'POST', /\/message$/)).length === 1);
  ok('…the nearest thing, picked, is the person\'s answer', JSON.parse((await calls(page, 'POST', /\/message$/))[0].body).text === 'Show where it is and what still uses it');
  await ctx.close();
}

// ---- a long conversation, opened anew: a decided card stays in its turn — never at the bottom; Dismiss -------------
// The page reads the newest 50 messages first. Two plans decided (one in full, one in part), a tile agent that finished
// and a request that still waits, all filed in the first turn; then a turn of 30 tool calls: the first turn is on the
// earlier page. WS_SHOTS=<dir> draws the cards there, dark and light.
{
  const shots = process.env.WS_SHOTS || '';
  const sec0 = Math.floor(now / 1000) - 3000;
  const m = (id, role, content, extra = {}) => ({ id, runId: 1, seq: id, role, content, created: sec0 + id * 10, ...extra });
  const ms = (id) => (sec0 + id * 10) * 1000 + 500;
  const line = (n, result, error) => ({ n, kind: 'tile.create', line: `Create the tile apps/books${n} from the template Starter (starter) — yours`, result, ...(error ? { error } : {}) });
  const first = [
    m(1, 'user', 'Make me a bookkeeping tile, and set the company name.'),
    m(2, 'assistant', '', { toolCalls: [call('pp1', 'plan_propose', { title: 'Books' })] }),
    m(3, 'tool', 'Proposed as one plan.', { toolCallId: 'pp1', name: 'plan_propose' }),
    m(4, 'assistant', '', { toolCalls: [call('pp2', 'plan_propose', { title: 'Books, part two' })] }),
    m(5, 'tool', 'Proposed as one plan.', { toolCallId: 'pp2', name: 'plan_propose' }),
    m(6, 'assistant', '', { toolCalls: [call('c9', 'tile_call', { tile: 'apps/books1', method: 'PUT', path: '/settings' })] }),
    m(7, 'tool', 'Pending — request 3 waits for your person\'s decision in xbin. Nothing has run.', { toolCallId: 'c9', name: 'tile_call' }),
    m(8, 'assistant', 'Two plans and a change wait for you.'),
    m(9, 'user', '[workspace updates — 20:05 — xbin and tile agents reporting, not your person]\nplan 1 applied; plan 2: 1 of 2 changes applied'),
    m(10, 'assistant', 'One line of the second plan failed: apps/books2 is there already.'),
  ];
  // (the agent says what it looks at as it goes: the newest page is several screens tall, as a real one is — a short one
  // would have the page read the earlier page by itself, as it does to fill the view)
  const later = (n) => {
    const out = [m(11, 'user', 'status?')];
    for (let i = 0; i < n; i++) out.push(m(12 + 2 * i, 'assistant', `Looking at the bookkeeping tile, step ${i + 1}: its invoices, the ZUS view and the yearly totals.\n\nNothing there yet says what you typed is kept.`, { toolCalls: [call('t' + i, 'tile_agents', {})] }),
      m(13 + 2 * i, 'tool', `Bookkeeping: idle (${i})`, { toolCallId: 't' + i, name: 'tile_agents' }));
    out.push(m(12 + 2 * n, 'assistant', 'It is built, and its page looks right.'));
    return out;
  };
  const cards = () => ({ plan: [], briefs: [], refusals: [], requests: [
    { id: 1, kind: 'changeset', ref: 'cs-1', callId: 'pp1', plan: true, title: 'a plan of 1 change(s): Books', state: 'applied', result: '1 of 1 changes applied', createdMs: ms(2), decidedMs: ms(9), lines: [line(1, 'applied')] },
    { id: 2, kind: 'changeset', ref: 'cs-2', callId: 'pp2', plan: true, title: 'a plan of 2 change(s): Books, part two', state: 'partial', result: '1 of 2 changes applied', createdMs: ms(4), decidedMs: ms(9),
      lines: [line(1, 'applied'), line(2, 'failed', 'a tile is at apps/books2 already')] },
    { id: 3, kind: 'call', ref: 'rq-3', callId: 'c9', tile: 'apps/books1', title: 'Set the company name', method: 'PUT', path: '/settings', state: 'pending', createdMs: ms(6), expiresMs: now + 80000e3 },
  ], agents: [{ id: 7, session: 'ts-7', tile: 'apps/books1', harness: 'codex', request: 1, callId: 'pp1', status: 'idle', waits: false, last: 'Built and verified the bookkeeping tile', startedMs: ms(9) }] });
  const keys = (page, sel) => page.$$eval(sel, (els) => els.map((e) => e.dataset.card));
  const shot = async (page, name, sel) => {
    if (!shots) return;
    for (const scheme of ['dark', 'light']) {
      await page.emulateMedia({ colorScheme: scheme });
      await page.waitForTimeout(150);
      if (sel) await page.$eval(sel, (e) => e.scrollIntoView({ block: 'center' }));
      await page.screenshot({ path: `${shots}/${name}-${scheme}.png` });
    }
    await page.emulateMedia({ colorScheme: 'dark' });
  };
  const one = () => fresh(SESSIONS).slice(0, 1).map((s) => ({ ...s, status: 'idle', agents: 0, requests: 1 }));

  const { ctx, page, errors } = await openWs(browser, { sessions: one(), full: FULL, empty: EMPTY, views: { 1: { messages: [...first, ...later(30)] } }, cards: { 1: cards() } }, { width: 840 });
  await page.waitForSelector('.wsc-req[data-req="3"]');
  await page.waitForTimeout(300); // (settled: the page reads an earlier page by itself only to fill a short view)
  ok('opened anew: the newest page, "load earlier" offered', !!(await page.$('.wsp-earlier button')) && !(await page.$('.wsp-main .bxc-row[data-kind="user"]:has-text("Make me a bookkeeping tile")')));
  ok('…what still waits stays in view at the bottom: the pending request whose call is on the earlier page', JSON.stringify(await keys(page, '.wsp-tail [data-card]')) === '["ws:req:3"]', JSON.stringify(await keys(page, '.wsp-tail [data-card]')));
  ok('…the decided plans and the finished tile agent are not at the bottom, nor anywhere yet', !(await page.$('.wsc-req[data-req="1"], .wsc-req[data-req="2"], .wsc-agent[data-agent="7"]')) && !(await page.$('.wsp-head')));
  for (let i = 0; i < 6 && !(await page.$('.wsc-req[data-req="2"]')); i++) { await page.click('.wsp-earlier button'); await page.waitForTimeout(250); }
  const at = await page.evaluate(() => {
    const card = document.querySelector('.wsc-req[data-req="2"]');
    const rows = [...document.querySelectorAll('.wsp-main .bxc-row')];
    const said = rows.find((r) => /Two plans and a change wait for you/.test(r.textContent));
    const next = rows.find((r) => r.dataset.kind === 'user' && /status\?/.test(r.textContent));
    const after = (a, b) => !!(a && b && a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);
    const order = [...document.querySelectorAll('.wsp-main [data-req], .wsp-main [data-agent]')].map((e) => (e.dataset.req ? 'req:' + e.dataset.req : 'agent:' + e.dataset.agent));
    return { inRow: !!(card && card.closest('.bxc-row')), tail: !!(card && card.closest('.wsp-tail, .wsp-head')), afterTurn: after(said, card), beforeNext: after(card, next), order, tail2: document.querySelectorAll('.wsp-tail [data-card]').length };
  });
  ok('load earlier: each card at the end of the turn that filed it — after the agent\'s words, before the next message — the tile agent after its request', at.inRow && !at.tail && at.afterTurn && at.beforeNext
    && JSON.stringify(at.order) === '["req:1","agent:7","req:2","req:3"]' && at.tail2 === 0, JSON.stringify(at));

  // Dismiss: one click, the failure mark goes, the record stays
  const fail = await page.evaluate(() => { const c = document.querySelector('.wsc-req[data-req="2"]'); return { fail: c.classList.contains('wsc-open-fail'), todo: !!c.querySelector('[data-todo]'),
    btns: [...c.querySelectorAll('.wsc-btns button')].map((b) => b.textContent.trim()), rule: getComputedStyle(c.closest('.bxc-host') || c).boxShadow }; });
  ok('a partly applied plan: the red rule, what to do, Open and Dismiss', fail.fail && fail.todo && JSON.stringify(fail.btns) === '["Open","Dismiss"]' && fail.rule !== 'none', JSON.stringify(fail));
  ok('…a plan applied in full, and a request that waits, have nothing to dismiss', !(await page.$('.wsc-req[data-req="1"] [data-dismiss]')) && !(await page.$('.wsc-req[data-req="3"] [data-dismiss]')));
  await shot(page, 'cards-partial-dismiss', '.wsc-req[data-req="2"]');
  await page.click('.wsc-req[data-req="2"] [data-dismiss]');
  await page.waitForSelector('.wsc-req[data-req="2"][data-dismissed]');
  const quiet = await page.evaluate(() => { const c = document.querySelector('.wsc-req[data-req="2"]'); return { fail: c.classList.contains('wsc-open-fail'), todo: !!c.querySelector('[data-todo]'),
    btns: [...c.querySelectorAll('.wsc-btns button')].map((b) => b.textContent.trim()), meta: (c.querySelector('.wsc-dismissed') || {}).textContent || '', head: c.querySelector('.wsc-name').textContent.trim(),
    lines: [...c.querySelectorAll('li[data-n]')].map((l) => l.dataset.result), rule: getComputedStyle(c.closest('.bxc-host') || c).boxShadow }; });
  const posts = await calls(page, 'POST', /\/requests\/2\/dismiss$/);
  ok('Dismiss: the backend keeps it (one POST); the card is its quiet record — head, lines, Open — with "Dismissed" and the time; no red rule, no paragraph, no Dismiss',
    posts.length === 1 && !quiet.fail && !quiet.todo && JSON.stringify(quiet.btns) === '["Open"]' && /^Dismissed \d\d:\d\d$/.test(quiet.meta.replace(/\s+/g, ' ').trim()) && quiet.head === '1 of 2 changes applied'
    && JSON.stringify(quiet.lines) === '["applied","failed"]' && quiet.rule !== fail.rule, JSON.stringify(quiet));
  ok('…the page says it once, politely', /dismissed\.$/.test(await page.evaluate(() => window.wsAgentPage.testApi().said)));
  await shot(page, 'cards-dismissed', '.wsc-req[data-req="2"]');
  ok('no page errors (a long conversation)', errors.length === 0, errors.join(' | '));
  await ctx.close();

  // a compaction summarised the first turn: the page keeps it readable (D322) — its cards at their lines again, dimmed with
  // it; what waits still at the bottom, in full
  const C = await openWs(browser, { sessions: one(), full: FULL, empty: EMPTY,
    views: { 1: { messages: [...first.map((x) => ({ ...x, compacted: true })), ...later(6)], steps: [{ id: 5, runId: 1, kind: 'compaction', detail: '{}', created: sec0 + 105 }] } }, cards: { 1: cards() } }, { width: 840 });
  await C.page.waitForSelector('.wsc-req[data-req="3"]');
  await C.page.waitForTimeout(300);
  const top = await C.page.evaluate(() => {
    const where = (sel) => { const e = document.querySelector(sel); const row = e && e.closest('.bxc-row'); return !e ? 'none' : e.closest('.wsp-tail') ? 'tail' : e.closest('.wsp-head') ? 'head' : row ? `${row.dataset.k}${row.classList.contains('wsp-sum') ? ':dim' : ''}` : '?'; };
    return { r1: where('.wsc-req[data-req="1"]'), a7: where('.wsc-agent[data-agent="7"]'), r2: where('.wsc-req[data-req="2"]'), r3: where('.wsc-req[data-req="3"]'), head: !!document.querySelector('.wsp-head') };
  });
  ok('a compaction summarised their turn: the decided cards at the end of it, dimmed with it; what waits at the bottom, not dimmed', top.r1 === 'm8:dim' && top.a7 === 'm8:dim' && top.r2 === 'm8:dim' && top.r3 === 'tail' && !top.head, JSON.stringify(top));
  ok('…the call of the request that waits draws nothing where it was', !(await C.page.$('.bxc-row[data-k="cc9"] .bxc-tool')));
  await C.page.$eval('.wsp-main', (e) => { e.scrollTop = 0; });
  await shot(C.page, 'cards-head', null);
  ok('no page errors (compaction)', C.errors.length === 0, C.errors.join(' | '));
  await C.ctx.close();
}

// ---- D317: compaction after idleness — the page says it was, and says when a session is opened -----------
{
  const sec = Math.floor(Date.now() / 1000);
  const views = {
    1: { messages: [msg(1, 'user', 'where were we?', { created: sec - 30 }), msg(2, 'assistant', 'On the invoices.', { created: sec - 20 })],
      steps: [{ id: 1, runId: 1, seq: 0, kind: 'compaction', detail: JSON.stringify({ messages: 40, reason: 'idle', idleMs: 9 * 3600e3 + 20 * 60e3, seq: 41 }), created: sec - 40 }] },
    2: { messages: [msg(1, 'user', 'close the month', { runId: 2, created: sec - 30 }), msg(2, 'assistant', 'Done.', { runId: 2, created: sec - 20 })],
      steps: [{ id: 2, runId: 2, seq: 0, kind: 'compaction', detail: JSON.stringify({ messages: 12, budget: 32000 }), created: sec - 40 },
        { id: 3, runId: 2, seq: 1, kind: 'idle', detail: JSON.stringify({ reason: 'small', seq: 3, idleMs: 7 * 3600e3 }), created: sec - 10 },
        // D332: the budget's, saying why with its figures, the budget's sentence folded behind the line
        { id: 4, runId: 2, seq: 2, kind: 'compaction', detail: JSON.stringify({ masked: 3, reason: 'budget', budget: 55000, promptTokens: 56210, window: 0, windowFrom: 'assumed', overheadTokens: 31000,
          budgetFrom: 'an assumed 55000 — flash\'s provider doesn\'t list its window, so it keeps the agent\'s own instructions and tools (31000 tokens) and 24000 of conversation (an admin can set the window in the LLM connector)' }), created: sec - 5 }] },
  };
  const { ctx, page, errors } = await openWs(browser, { sessions: fresh(SESSIONS), full: FULL, empty: EMPTY, views, cards: {} });
  const opened = async () => (await calls(page, 'PUT', /\/ws\/prefs$/)).map((c) => JSON.parse(c.body)).filter((b) => 'lastSession' in b).map((b) => b.lastSession);
  const lines = () => page.$$eval('.wsp-main .bxc-row', (rows) => rows.map((r) => r.innerText.replace(/\s+/g, ' ').trim()).filter((t) => /summarised|small/i.test(t)));
  ok('an idle compaction says after how long, rounded to hours', (await lines()).join('|') === 'Earlier turns were summarised after 9 hours without activity', JSON.stringify(await lines()));
  ok('…what it means for the reader (D322) and where the time is set: its tip (D414)', /works from a summary of the dimmed turns above\. Set when this happens in Preferences/.test(await page.$eval('.wsp-compacted .wsp-cl > span', (e) => e.dataset.tip)));
  ok('…and the session the page opened is said once (PUT /ws/prefs {lastSession})', JSON.stringify(await opened()) === '[1]', JSON.stringify(await opened()));
  await page.click('.wsp-sess');
  await page.click('.wsp-srow[data-session="2"] button');
  await until(async () => (await page.evaluate(() => window.wsAgentPage.testApi().sel)) === 2);
  await until(async () => (await opened()).length === 2);
  ok('picking another session says it once more', JSON.stringify(await opened()) === '[1,2]', JSON.stringify(await opened()));
  ok('a compaction of the budget\'s from before D332 says today\'s line, one of D332 says why, and the journal\'s idle skip draws nothing', await until(async () => (await lines()).join('|') === 'Earlier turns were summarised|Earlier turns were summarised when the conversation reached its context budget 56k / 55k Show the budget'), JSON.stringify(await lines()));
  ok('…its figures as a gauge\'s (D332, D414)', (await page.$$eval('[data-compaction="4"] [data-fig]', (f) => f.map((x) => x.textContent))).join('|') === '56k / 55k');
  await page.click('[data-compaction="4"] .wsp-sumb');
  ok('…and the budget\'s sentence one disclosure away', await until(async () => /^Budget: an assumed 55000 — flash's provider doesn't list its window/.test(await text(page, '[data-compaction="4"] [data-from]'))), await text(page, '[data-compaction="4"] [data-from]'));
  ok('no page errors (idle compaction)', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

// ---- D322: the turns a compaction summarised stay readable, dimmed; the line says what it means --------------------
// A session compacted for idleness: the first turns summarised (a plan, a tile agent's start and its agent, a call that
// still waits, a question answered), the newest ~60 messages kept, the compaction's line, the person's return. The page
// reads the newest 50 (with compacted=1): the line and the recent turns; "load earlier" brings the summarised ones.
// WS_SHOTS=<dir> draws it at 840 and 420 px, dark and light.
{
  const shots = process.env.WS_SHOTS || '';
  const shot = async (page, name, sel) => {
    if (!shots) return;
    for (const scheme of ['dark', 'light']) {
      await page.emulateMedia({ colorScheme: scheme });
      await page.waitForTimeout(150);
      if (sel) await page.$eval(sel, (e) => e.scrollIntoView({ block: 'center' }));
      await page.screenshot({ path: `${shots}/${name}-${scheme}.png` });
    }
    await page.emulateMedia({ colorScheme: 'dark' });
  };
  const sec0 = Math.floor(now / 1000) - 40000;
  const m = (id, role, content, extra = {}) => ({ id, runId: 1, seq: id, role, content, created: sec0 + id * 10, ...extra });
  const ms = (id) => (sec0 + id * 10) * 1000 + 500;
  const said = 'The tile’s settings take a company name, a currency and the first month of the books. Its invoices list reads them, and so does the yearly report.';
  const summarised = [
    m(1, 'user', 'Make me a bookkeeping tile, and set the company name.', { context: { tile: 'apps/books', name: 'Books', connected: true } }),
    m(2, 'assistant', 'Here is the plan.', { toolCalls: [call('p1', 'plan', { steps: [] })] }),
    m(3, 'tool', 'The plan is in front of your person.', { toolCallId: 'p1', name: 'plan' }),
    m(4, 'user', 'Go ahead'),
    m(5, 'assistant', 'Starting the tile’s own agent to build it.', { toolCalls: [call('ts1', 'tile_agent_start', { tile: 'apps/books' })] }),
    m(6, 'tool', 'Pending — request 1 waits for your person.', { toolCallId: 'ts1', name: 'tile_agent_start' }),
    m(7, 'assistant', '', { toolCalls: [call('c9', 'tile_call', { tile: 'apps/books', method: 'PUT', path: '/settings' })] }),
    m(8, 'tool', 'Pending — request 3 waits for your person\'s decision in xbin. Nothing has run.', { toolCallId: 'c9', name: 'tile_call' }),
    m(9, 'assistant', 'Which name should the books show?', { reasoning: 'The person named no legal form.', reasoningMs: 2000, toolCalls: [call('a1', 'ask_user', { question: 'Which name should the books show?', choices: ['Acme Ltd', 'Acme Sp. z o.o.'] })] }),
    m(10, 'tool', '(asked the user; awaiting their reply)', { toolCallId: 'a1', name: 'ask_user' }),
    m(11, 'user', 'Acme Ltd'),
    m(12, 'assistant', `Noted: Acme Ltd. ${said}`, { toolCalls: [call('s1', 'tile_status', { tile: 'apps/books' })] }),
    m(13, 'tool', 'apps/books: running, version 3, no errors in the last hour', { toolCallId: 's1', name: 'tile_status' }),
    m(14, 'user', '[workspace updates — 20:05 — xbin and tile agents reporting, not your person]\ntile agent #7 finished: the tile is built'),
  ].map((x) => ({ ...x, compacted: true }));
  const kept = [m(15, 'user', 'status?')];
  for (let i = 0; i < 30; i++) kept.push(m(16 + 2 * i, 'assistant', `Looking at the bookkeeping tile, step ${i + 1}: its invoices, the ZUS view and the yearly totals.\n\nNothing there yet says what you typed is kept.`, { toolCalls: [call('t' + i, 'tile_agents', {})] }),
    m(17 + 2 * i, 'tool', `Bookkeeping: idle (${i})`, { toolCallId: 't' + i, name: 'tile_agents' }));
  kept.push(m(76, 'assistant', 'It is built, and its page looks right.'));
  const back = Math.floor(now / 1000) - 60;
  const newest = [m(78, 'user', 'where were we?', { created: back }), m(79, 'assistant', 'On the bookkeeping tile: it is built; the company name waits for your approval.', { created: back + 5 })];
  const step = { id: 5, runId: 1, seq: 4, kind: 'compaction', detail: JSON.stringify({ messages: 14, reason: 'idle', idleMs: 9 * 3600e3 + 20 * 60e3, seq: 76 }), created: back - 2 };
  const summary = { step: 5, id: 1, uptoSeq: 14, messages: 14, at: back - 2, text: '**What was asked.** A bookkeeping tile, and its company name set (#1).\n\n- The plan was shown and the person said go ahead (#4).\n- Tile agent #7 built `apps/books` (#13).\n- The name is **Acme Ltd** (#11); setting it waits as request 3.' };
  const cards = { refusals: [], briefs: [],
    plan: [{ text: 'Create the bookkeeping tile', kind: 'asks', state: 'done' }, { text: 'Set the company name', kind: 'asks', state: 'done' }],
    requests: [
      { id: 1, kind: 'session', ref: 'rq-1', callId: 'ts1', tile: 'apps/books', title: 'start a tile agent in apps/books', state: 'used', outcome: 'approved', createdMs: ms(5), decidedMs: ms(6), by: 'person', via: 'session', grant: 'once', result: 'tile agent #7 started in apps/books (Codex)' },
      { id: 3, kind: 'call', ref: 'rq-3', callId: 'c9', tile: 'apps/books', title: 'Set the company name', method: 'PUT', path: '/settings', state: 'pending', createdMs: ms(7), expiresMs: now + 80000e3 }],
    agents: [{ id: 7, session: 'ts-7', tile: 'apps/books', harness: 'codex', request: 1, callId: 'ts1', status: 'idle', waits: false, last: 'Built and verified the bookkeeping tile', startedMs: ms(6) }] };
  const seed = { sessions: fresh(SESSIONS).slice(0, 1).map((s) => ({ ...s, status: 'idle', agents: 0, requests: 1 })), full: FULL, empty: EMPTY,
    views: { 1: { messages: [...summarised, ...kept, ...newest], steps: [step], summaries: [summary] } }, cards: { 1: cards } };
  const { ctx, page, errors } = await openWs(browser, seed, { width: 840, marked: true });
  await page.waitForSelector('.wsp-compacted');
  await page.waitForTimeout(300);
  const reads = await calls(page, 'GET', /\/runs\/1\/view/);
  ok('the page asks for the summarised turns too (compacted=1), a page at a time', reads.length >= 1 && reads.every((c) => /[?&]limit=50/.test(c.url) && /[?&]compacted=1/.test(c.url)), JSON.stringify(reads.map((c) => c.url)));
  const line = await page.$eval('.wsp-compacted', (e) => ({ t: e.querySelector('.wsp-cl > span').textContent, btn: e.querySelector('.wsp-sumb').textContent.trim(), exp: e.querySelector('.wsp-sumb').getAttribute('aria-expanded'), dim: !!e.closest('.wsp-sum') }));
  ok('opened: the line says after how long', line.t === 'Earlier turns were summarised after 9 hours without activity' && !line.dim, JSON.stringify(line));
  ok('…with "Show the summary" beside it, folded', line.btn === 'Show the summary' && line.exp === 'false' && !(await page.$('.wsp-summary')), JSON.stringify(line));
  const atEnd = await page.evaluate(() => { const m = document.querySelector('.wsp-main'); return m.scrollHeight - m.scrollTop - m.clientHeight < 4; });
  ok('…at the bottom, the newest turn after the line; "load earlier" offered; nothing dimmed yet', atEnd && !!(await page.$('.wsp-earlier button')) && !(await page.$('.wsp-sum'))
    && await page.$eval('.wsp-compacted', (l) => { const r = [...document.querySelectorAll('.wsp-main .bxc-row')].find((x) => /where were we/.test(x.textContent)); return !!r && !!(l.compareDocumentPosition(r) & Node.DOCUMENT_POSITION_FOLLOWING); }));
  const waits = await page.evaluate(() => { const c = document.querySelector('.wsc-req[data-req="3"]'); return { tail: !!c?.closest('.wsp-tail'), dim: !!c?.closest('.wsp-sum'), live: c?.closest('.bxc-host')?.dataset.live || '' }; });
  ok('the request that still waits — filed in a summarised turn — is at the bottom, in full, waiting', waits.tail && !waits.dim && waits.live === 'needs', JSON.stringify(waits));
  await shot(page, 'keepturns-end-840', null);
  // the summary the agent works from, folded behind the line
  await page.click('.wsp-sumb');
  const sum = await page.waitForSelector('.wsp-summary').then(() => page.$eval('.wsp-summary', (e) => ({ strong: [...e.querySelectorAll('strong')].map((x) => x.textContent), code: e.querySelector('code')?.textContent || '', li: e.querySelectorAll('li').length,
    btn: document.querySelector('.wsp-sumb').textContent.trim(), exp: document.querySelector('.wsp-sumb').getAttribute('aria-expanded'), msg: !!e.closest('.bxc-msg') }))).catch((e) => ({ err: String(e) }));
  ok('Show the summary: the summary the agent works from, as markdown under the line — not a message', sum.strong && sum.strong.includes('What was asked.') && sum.code === 'apps/books' && sum.li === 3 && !sum.msg, JSON.stringify(sum));
  ok('…the button says Hide the summary', sum.btn === 'Hide the summary' && sum.exp === 'true', JSON.stringify(sum));
  await shot(page, 'keepturns-summary-840', '.wsp-compacted');
  // load earlier: the summarised turns, page by page, dimmed as a whole
  for (let i = 0; i < 6 && !(await page.$('.wsp-main .bxc-row[data-k="m1"]')); i++) { await page.click('.wsp-earlier button'); await page.waitForTimeout(250); }
  const rows = await page.$$eval('.wsp-main .bxc-row', (rs) => rs.map((r) => [r.dataset.k, r.classList.contains('wsp-sum')]));
  const dimmed = rows.filter((r) => r[1]).map((r) => r[0]);
  ok('load earlier reaches the summarised turns: the person\'s first message is back', rows.some((r) => r[0] === 'm1'), JSON.stringify(rows.slice(0, 8)));
  ok('…each of their rows dimmed (one class), and none of the kept or newest ones', ['m1', 'm4', 'm11', 'm12', 'cs1', 'm14', 'r9'].every((k) => dimmed.includes(k)) && !rows.some((r) => r[1] && /^(m|c)(1[5-9]|[2-7]\d)$|^ct\d+$/.test(r[0])), JSON.stringify(dimmed));
  const placed = await page.evaluate(() => {
    const where = (sel) => { const e = document.querySelector(sel); const row = e && e.closest('.bxc-row'); return !e ? 'none' : e.closest('.wsp-tail') ? 'tail' : row ? `${row.dataset.k}${row.classList.contains('wsp-sum') ? ':dim' : ''}` : '?'; };
    return { plan: where('.bxc-plan'), r1: where('.wsc-req[data-req="1"]'), a7: where('.wsc-agent[data-agent="7"]'), r3: where('.wsc-req[data-req="3"]'), head: !!document.querySelector('.wsp-head') };
  });
  // (the start's turn ends at the person's next message, their answer: after the question)
  ok('…the finished plan in place of its call, the start and its tile agent at the end of their turn — dimmed with it; what waits still at the bottom', placed.plan === 'cp1:dim' && placed.r1 === 'ca1:dim' && placed.a7 === 'ca1:dim' && placed.r3 === 'tail' && !placed.head, JSON.stringify(placed));
  const ask = await page.$eval('.bxc-row[data-k="ca1"] .bxc-ask', (e) => ({ t: e.textContent.replace(/\s+/g, ' ').trim(), btns: e.querySelectorAll('button:not([disabled])').length })).catch(() => null);
  ok('…the answered question shows what was answered, and takes nothing more', ask && /answered by you/.test(ask.t) && /Acme Ltd/.test(ask.t) && ask.btns === 0, JSON.stringify(ask));
  const works = await page.evaluate(() => {
    const open = document.querySelector('.wsc-agent[data-agent="7"] .wsc-open'), copy = document.querySelector('.bxc-row[data-k="m12"] .bxc-act');
    return { open: !!open && !open.disabled && getComputedStyle(open).opacity === '1', copy: !!copy && !copy.disabled, tool: !!document.querySelector('.bxc-row.wsp-sum details.bxc-tool > summary') };
  });
  ok('…what still works there keeps working: the tile agent\'s Open, Copy on an answer, a tool row that unfolds', works.open && works.copy && works.tool, JSON.stringify(works));
  await page.click('.bxc-row.wsp-sum[data-k="cs1"] details.bxc-tool > summary');
  ok('…and it does unfold: what the call returned', await until(async () => /no errors in the last hour/.test(await text(page, '.bxc-row[data-k="cs1"]'))), await text(page, '.bxc-row[data-k="cs1"]'));
  // contrast of what is dimmed, measured on what it is drawn on, in both themes
  const contrast = () => page.evaluate(() => {
    const rgb = (c) => { const m = c.match(/[\d.]+/g).map(Number); return { r: m[0], g: m[1], b: m[2], a: m.length > 3 ? m[3] : 1 }; };
    const lum = ({ r, g, b }) => [r, g, b].map((v) => { v /= 255; return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4; }).reduce((s, v, i) => s + v * [0.2126, 0.7152, 0.0722][i], 0);
    const bg = (e) => { for (let x = e; x; x = x.parentElement) { const c = rgb(getComputedStyle(x).backgroundColor); if (c.a > 0.5) return c; } return { r: 255, g: 255, b: 255 }; };
    const ratio = (e) => { const a = lum(rgb(getComputedStyle(e).color)), b = lum(bg(e)); return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05); };
    const pick = { user: '.bxc-row.wsp-sum[data-k="m1"] .bxc-text', answer: '.bxc-row.wsp-sum[data-k="m12"] .bxc-md p', thought: '.bxc-row.wsp-sum[data-k="r9"] .bxc-thought summary',
      plan: '.bxc-row.wsp-sum .bxc-plan .bxc-pt', tool: '.bxc-row.wsp-sum .bxc-tool .bxc-title', agent: '.bxc-row.wsp-sum .wsc-agent .wsc-last', meta: '.bxc-row.wsp-sum .wsc-req[data-req="1"] .wsc-row > .wsc-parts',
      normal: '.bxc-row[data-k="m79"] .bxc-md p' };
    return Object.fromEntries(Object.entries(pick).map(([k, sel]) => { const e = document.querySelector(sel); return [k, e ? { ratio: Math.round(ratio(e) * 100) / 100, color: getComputedStyle(e).color } : null]; }));
  });
  for (const scheme of ['dark', 'light']) {
    await page.emulateMedia({ colorScheme: scheme });
    await page.waitForTimeout(150);
    const c = await contrast();
    const low = Object.entries(c).filter(([, v]) => !v || v.ratio < 4.5);
    ok(`[${scheme}] the dimmed text is 4.5:1 or more on what it is drawn on — the person's words, an answer, a thought, the plan, a tool row, a tile agent's line, a card's meta`, low.length === 0, JSON.stringify(c));
    ok(`[${scheme}] …and visibly quieter than the newest turn's text`, c.answer && c.normal && c.answer.color !== c.normal.color, JSON.stringify({ answer: c.answer, normal: c.normal }));
  }
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.$eval('.wsp-compacted', (e) => e.scrollIntoView({ block: 'end' }));
  await page.waitForTimeout(100);
  await shot(page, 'keepturns-line-840', null);
  await page.$eval('.bxc-plan', (e) => e.scrollIntoView({ block: 'start' }));
  await page.waitForTimeout(100);
  await shot(page, 'keepturns-summarised-840', null);
  if (shots) {
    await page.setViewportSize({ width: 420, height: 900 });
    await page.waitForTimeout(200);
    await page.$eval('.bxc-plan', (e) => e.scrollIntoView({ block: 'start' }));
    await shot(page, 'keepturns-summarised-420', null);
    await page.$eval('.wsp-compacted', (e) => e.scrollIntoView({ block: 'center' }));
    await shot(page, 'keepturns-summary-420', null);
    await page.$eval('.wsp-main', (e) => { e.scrollTop = e.scrollHeight; });
    await page.waitForTimeout(150);
    await shot(page, 'keepturns-end-420', null);
  }
  ok('NO GRANT on the page (D322)', (await grants(page)).length === 0, (await grants(page)).join(', '));
  ok('no page errors (summarised turns)', errors.length === 0, errors.join(' | '));
  await ctx.close();
  if (shots) {
    // (for the look: a compaction that kept little — /compact keeps six messages — the summarised turns right above the line)
    const short = { ...seed, views: { 1: { messages: [...summarised, kept[0], kept[kept.length - 1], ...newest], steps: [step], summaries: [summary] } } };
    for (const width of [840, 420]) {
      const L = await openWs(browser, fresh(short), { width, marked: true });
      await L.page.waitForSelector('.wsp-compacted');
      await L.page.$eval('.wsp-compacted', (e) => e.scrollIntoView({ block: 'end' }));
      await L.page.waitForTimeout(150);
      await shot(L.page, `keepturns-line-summarised-${width}`, null);
      await L.ctx.close();
    }
  }
}
{
  // a question nobody answered, in turns since summarised (the tile agents kept reporting overnight): drawn as asked,
  // its choices inert — no answer is taken for it, nothing says it waits
  const sec0 = Math.floor(now / 1000) - 40000;
  const m = (id, role, content, extra = {}) => ({ id, runId: 1, seq: id, role, content, created: sec0 + id * 10, ...extra });
  const U = '[workspace updates — 03:10 — xbin and tile agents reporting, not your person]\n';
  const msgs = [m(1, 'user', 'Set up invoicing.'),
    m(2, 'assistant', 'Which currency should invoices use?', { toolCalls: [call('q1', 'ask_user', { question: 'Which currency should invoices use?', choices: ['PLN', 'EUR'] })] }),
    m(3, 'tool', '(asked the user; awaiting their reply)', { toolCallId: 'q1', name: 'ask_user' }),
    m(4, 'user', U + 'tile agent #2 reports: tests pass'), m(5, 'assistant', 'Noted the tile agent\'s report.')].map((x) => ({ ...x, compacted: true }))
    .concat([m(6, 'user', U + 'tile agent #2 is idle'), m(7, 'assistant', 'Waiting for your answer on the currency.')]);
  const step = { id: 9, runId: 1, seq: 1, kind: 'compaction', detail: JSON.stringify({ messages: 5, reason: 'idle', idleMs: 7 * 3600e3, seq: 7 }), created: sec0 + 75 };
  const cards = { requests: [], agents: [], briefs: [], plan: [], refusals: [], ask: { callId: 'q1', kind: 'choices', question: 'Which currency should invoices use?', choices: ['PLN', 'EUR'] } };
  const { ctx, page, errors } = await openWs(browser, { sessions: fresh(SESSIONS).slice(0, 1).map((s) => ({ ...s, status: 'idle', agents: 0, requests: 0 })), full: FULL, empty: EMPTY,
    views: { 1: { messages: msgs, steps: [step], summaries: [{ step: 9, id: 1, uptoSeq: 5, messages: 5, at: sec0 + 75, text: 'The currency question is open (#2).' }] } }, cards: { 1: cards } });
  await page.waitForSelector('.bxc-row[data-k="cq1"] .bxc-ask');
  const q = await page.$eval('.bxc-row[data-k="cq1"]', (r) => ({ dim: r.classList.contains('wsp-sum'), live: [...r.querySelectorAll('button, input')].filter((b) => !b.disabled).map((b) => b.textContent.trim() || b.value),
    opts: r.querySelectorAll('.bxc-opt').length, t: r.textContent.replace(/\s+/g, ' ').trim() }));
  ok('a question asked in a summarised turn and never answered: drawn as it was asked, dimmed, every control inert', q.dim && q.opts === 2 && q.live.length === 0 && /Which currency/.test(q.t) && !/cancelled/.test(q.t), JSON.stringify(q));
  ok('…the composer does not take an answer for it, and offers no quick replies', (await page.$eval('bx-chat-composer textarea', (t) => t.placeholder)) !== 'Or type your answer…' && !(await page.$('.wsc-replies')));
  ok('no page errors (an old question)', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

// ---- sessions ----------------------------------------------------------------------------------
{
  const { ctx, page, errors } = await openWs(browser, { sessions: fresh(SESSIONS), full: FULL, empty: EMPTY, views: { 1: fresh(CONVERSATION) }, cards: { 1: fresh(CARDS) } });
  ok('the strip names the session in view', (await text(page, '.wsp-sess')).trim() === 'Main');
  await page.click('.wsp-sess');
  const rows = await page.$$eval('.wsp-sessions > .wsp-slist > .wsp-srow', (r) => r.map((x) => x.innerText.replace(/\s+/g, ' ').trim()));
  const facts = await page.$$eval('.wsp-sessions > .wsp-slist > .wsp-srow', (r) => r.map((x) => [...x.querySelectorAll('.wsc-muted > .facts:not(.line) > .fact')].map((f) => f.textContent)));
  ok('the switcher: Main first and always here, then the others with scope, model and status', rows.length === 2 && /^Main/.test(rows[0]) && rows[0].includes('waiting for you')
    && rows[1].includes('Month-end') && rows[1].includes('waiting for you'), JSON.stringify(rows));
  ok('…the scope and the model each an element of its own', JSON.stringify(facts) === JSON.stringify([['3 tiles', '2 orgs', 'big'], ['5 tiles', '3 orgs', 'llama']]), JSON.stringify(facts));
  ok('…archived ones fold under Older', (await text(page, '.wsp-older summary')).includes('Older (1)'));
  ok('…Main can\'t be archived', await page.$eval('.wsp-sacts button:nth-child(3)', (b) => b.disabled));
  ok('…what a new session is: its button\'s tip', /Starts empty/.test(await page.$eval('.wsp-sacts button:nth-child(1)', (b) => b.dataset.tip)) && !(await text(page, '.wsp-sessions')).includes('tarts empty'));
  ok('…and no Diagnose there: the chrome\'s ⋯ has it (D412)', !(await text(page, '.wsp-sessions')).includes('Diagnose'));
  await page.click('.wsp-sacts button:nth-child(2)');
  await page.fill('.wsp-rename', 'Main desk');
  await page.keyboard.press('Enter');
  await until(async () => (await calls(page, 'PATCH', /\/ws\/sessions\/1$/)).length === 1);
  ok('Rename in place', JSON.parse((await calls(page, 'PATCH', /\/ws\/sessions\/1$/))[0].body).name === 'Main desk');
  await page.click('.wsp-srow[data-session="2"] button');
  await until(async () => (await page.evaluate(() => window.wsAgentPage.testApi().sel)) === 2);
  ok('picking a session shows it', (await page.evaluate(() => window.wsAgentPage.testApi().sel)) === 2 && (await calls(page, 'GET', /\/runs\/2\/view/)).length > 0);
  await page.click('.wsp-sess');
  await page.click('.wsp-sacts button:nth-child(3)');
  await until(async () => (await calls(page, 'PATCH', /\/ws\/sessions\/2$/)).length === 1);
  ok('Archive the one in view: back on Main', JSON.parse((await calls(page, 'PATCH', /\/ws\/sessions\/2$/))[0].body).archived === true
    && await until(async () => (await page.evaluate(() => window.wsAgentPage.testApi().sel)) === 1));
  await page.click('.wsp-sess');
  await page.click('.wsp-sacts button:nth-child(1)');
  await until(async () => (await calls(page, 'POST', /\/ws\/sessions$/)).length >= 1);
  const made = (await calls(page, 'POST', /\/ws\/sessions$/)).map((c) => JSON.parse(c.body)).pop();
  ok('New session… asks nothing up front: it copies the scope and model of the one in view', made.from === 1 && !made.name, JSON.stringify(made));
  ok('…and opens on its empty state', await until(async () => !!(await page.$('.wsp-empty'))));
  ok('no page errors (sessions)', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

// ---- D329: a request that waits, filed in a summarised turn the page holds, is at the bottom as the page opens -----
// A real run: the agent asked which terminal to close (ask_user — the journal's hidden "asked: …" step), the person
// answered, it filed one end request; a later compaction summarised those turns, and the newest page held them, dimmed.
// The card went after that step (no message, never flagged summarised), up among the dimmed turns: as the page opened it
// was nowhere in view. What waits keeps the tail (D318).
{
  const sec0 = Math.floor(now / 1000) - 4000;
  const m = (id, role, content, extra = {}) => ({ id, runId: 1, seq: id, role, content, created: sec0 + id * 10, ...extra });
  const summarised = [
    m(1, 'user', 'Please add a short README to the coin tile.'),
    m(2, 'assistant', 'Your two terminals hold the slots.', { toolCalls: [call('a1', 'ask_user', { question: 'Close which terminal?', choices: ['scratch', 'notes', 'both'] })] }),
    m(3, 'tool', '(asked the user; awaiting their reply)', { toolCallId: 'a1', name: 'ask_user' }),
    m(4, 'user', 'Close both.'),
    m(5, 'assistant', '', { toolCalls: [call('se1', 'session_end', { sessions: ['t-1', 't-2'] })] }),
    m(6, 'tool', 'Your person\'s (not yours to end): … Pending — request 14 waits for your person\'s decision in xbin.', { toolCallId: 'se1', name: 'session_end' }),
    m(7, 'assistant', 'One request asks you to close both.'),
  ].map((x) => ({ ...x, compacted: true }));
  const kept = [m(8, 'user', 'thanks'), m(9, 'assistant', 'You\'re welcome.')];
  const steps = [{ id: 1, runId: 1, seq: 1, kind: 'ask', detail: JSON.stringify({ kind: 'ask_user', question: 'Close which terminal?' }), created: sec0 + 20 },
    { id: 2, runId: 1, seq: 2, kind: 'compaction', detail: JSON.stringify({ messages: 7, seq: 9 }), created: sec0 + 95 }];
  const cards = { refusals: [], briefs: [], plan: [],
    requests: [{ id: 14, kind: 'end', ref: 'rq-14', callId: 'se1', title: 'end 2 sessions: terminal on apps/dice named «scratch»; terminal on apps/dice named «notes»', state: 'pending', createdMs: (sec0 + 60) * 1000 + 500, expiresMs: now + 80000e3 }],
    agents: [] };
  const seed = { sessions: fresh(SESSIONS).slice(0, 1).map((s) => ({ ...s, status: 'idle', agents: 0, requests: 1 })), full: FULL, empty: EMPTY,
    views: { 1: { messages: [...summarised, ...kept], steps, summaries: [{ step: 2, id: 1, uptoSeq: 7, messages: 7, at: sec0 + 95, text: 'Asked to close both terminals: request 14 waits.' }] } }, cards: { 1: cards } };
  const { ctx, page, errors } = await openWs(browser, seed, { width: 840, marked: true });
  await page.waitForSelector('.wsp-compacted');
  await page.waitForTimeout(300);
  const at = await page.evaluate(() => { const c = document.querySelector('.wsc-req[data-req="14"]'); return { drawn: !!c, tail: !!c?.closest('.wsp-tail'), dim: !!c?.closest('.wsp-sum'), live: c?.closest('.bxc-host')?.dataset.live || '' }; });
  ok('a request that waits, filed in a summarised turn the page holds (a question asked before it), is at the bottom as the page opens', at.drawn && at.tail && !at.dim && at.live === 'needs', JSON.stringify(at));
  const turn = await page.evaluate(() => [...document.querySelectorAll('.wsp-main .bxc-row')].filter((r) => r.classList.contains('wsp-sum')).length);
  ok('…the turns that filed it on the page, dimmed', turn > 0, String(turn));
  ok('no page errors (D329)', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

await browser.close();
done('ws-page');
