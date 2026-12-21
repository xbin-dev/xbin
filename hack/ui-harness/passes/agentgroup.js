// hack/ui-harness/passes/agentgroup.js — several permission requests that wait
// at once are ONE approval in the Agent tab (chat kit KIT 9: web/chat/
// permgroup.js, asks.js permGroupView; the guard: web/agent-armed.js guardCtx).
// The scripted agent's `permset` (sdk/acp/acptest/permset.go) asks ten at once:
// s1 npm test, s2 Edit src/app.js, s3 npm test, s4 Edit src/style.css, s5 go vet
// ./..., s6 npm test, s7 Edit README.md, s8 rm -rf build (defaultToNo, with a
// warning), s9 Fetch https://example.com/api, s10 npm run lint; with "late
// <file>" an eleventh (git status) asks once <file> exists, with "split <file>" the
// tenth only once <file> exists. The turn ends once
// every one is answered, and the agent says "permset: ‹each option id›".
// What this checks:
//  (1) one approval where the first waits, its ten lines, the nine other rows
//      pointing at it; s8 unticked with its warning; Allow "Allow 9", not armed
//      as it is drawn nor 550 ms later, armed past 600 ms; ticking s8 re-arms
//      it ("Allow 10"); ONE click answers all ten with "once";
//  (2) the second turn's tenth asks 150 ms after the other nine were drawn
//      (forced: "split <file>"), and is not marked new — it came with the
//      burst; unticking s2 and s4 → "Allow 7"; a late eleventh joins ticked, marked
//      new, and Allow ("Allow 8") is not armed: a person's click on it then
//      answers nothing; "Always allow ‘npm test’" answers s1 and xbind's rule
//      s3 and s6 (their rows say so); Allow the ticked rest; Deny all the
//      unticked three; the agent's words name every answer;
//  (3) at 430 px: no sideways overflow, every line's Deny on screen, one Allow
//      (s8 left unticked) answers the nine it names;
//  (4) Enter on a focused, armed Allow answers nothing.
// What the page sent is read off the wire (every POST …/permissions/<pid>, in
// order), so "a click answered nothing" is proved by the next click's POST
// being the first one after it. The group's state is not in bx-agent's
// testApi(): its attributes and words are read from the group's own markup
// (piercing locators), and every answer is a real, trusted click.
// The first browser runs on Playwright's clock (page.clock), flowing as real
// time does except where a check needs "drawn, and not armed yet": there it
// is paused and stepped (runFor), so no check races the 600 ms guard. While
// paused nothing here waits on the page's own timers or frames (polls from
// node; no settle()).
const os = require('os');
const path = require('path');
const { URL, fs, sleep, log, login, closeCtx, fr, waitFor, waitSel, openShell, usePersonalScreen, openTile, shotEl, checker } = require('../lib');

const TILE = 'apps/crawler';
const AGENT = `bx-frame[src="${TILE}"] bx-agent`;
const G = `${AGENT} .bxc-pgroup`;
const ALLOW = `${G} button[data-group-allow]`;
const ALWAYS = `${G} button[data-always]`;
const DENY_ALL = `${G} button[data-group-deny]`;
const TITLES = ['npm test', 'Edit src/app.js', 'npm test', 'Edit src/style.css', 'go vet ./...', 'npm test', 'Edit README.md', 'rm -rf build', 'Fetch https://example.com/api', 'npm run lint'];
const WARN = 'Deletes the build folder and everything in it.';
const RULE_WORDS = 'allowed by your ‘Always allow’ for ‘npm test’';
// as agenttab.js: tall, so the window anchored to its tile is on screen whole
const VIEW = { viewport: { width: 1400, height: 1300 } };

// a bounded wait on a condition read from node (no page timer, no frame: it works on a paused clock)
async function until(fn, label, ms = 20000) {
  const end = Date.now() + ms;
  for (;;) {
    const v = await fn();
    if (v) return v;
    if (Date.now() > end) throw new Error(`agentGroup: timed out waiting for ${label}`);
    await sleep(25);
  }
}

// every answer the page sends, in order: {pid, optionId}
function recordAnswers(page) {
  const list = [];
  page.on('request', (r) => {
    const m = /\/api\/xbin\/term\/sessions\/[^/]+\/permissions\/([^/?]+)/.exec(r.url());
    if (!m || r.method() !== 'POST') return;
    let body = {};
    try { body = r.postDataJSON() || {}; } catch { /* not JSON */ }
    list.push({ pid: decodeURIComponent(m[1]), optionId: body.optionId || body.decision || '' });
  });
  return list;
}

// the group as drawn: its lines and its buttons, from its own markup
const groupNow = (page) => page.locator(G).evaluate((g) => {
  const txt = (el) => (el ? el.textContent.replace(/\s+/g, ' ').trim() : null);
  const btn = (b) => (b ? { text: txt(b), aria: b.getAttribute('aria-disabled'), armed: b.getAttribute('data-armed'), disabled: b.disabled } : null);
  return {
    count: Number(g.getAttribute('data-count')),
    lines: [...g.querySelectorAll('li.bxc-pgline')].map((li) => ({
      pid: li.getAttribute('data-pid'), armed: li.getAttribute('data-armed'), late: li.hasAttribute('data-late'), ticked: li.hasAttribute('data-ticked'),
      caution: li.hasAttribute('data-caution'), checked: !!li.querySelector('input[type=checkbox]')?.checked, what: txt(li.querySelector('.bxc-pgwhat')),
      isNew: txt(li.querySelector('.bxc-pgnew')), warn: txt(li.querySelector('.bxc-pgcaution')), deny: !!li.querySelector('button[data-deny]'),
    })),
    allow: btn(g.querySelector('button[data-group-allow]')),
    deny: btn(g.querySelector('button[data-group-deny]')),
    always: [...g.querySelectorAll('button[data-always]')].map((b) => ({ ...btn(b), label: txt(b).slice(0, txt(b).length - (txt(b.querySelector('.bxc-pgcount')) || '').length).trim(), count: txt(b.querySelector('.bxc-pgcount')) })),
  };
});

async function agentGroup(browser) {
  const { check, skip, done } = checker('agent-group');
  // as agenttab.js: the scripted agent is a host path (XBIN_AGENT_FAKE), which a tile's sandbox can't run
  if (process.env.HARNESS_ISOLATE === '1') { skip('the scripted agent (XBIN_AGENT_FAKE, a host path) can\'t start inside a tile\'s sandbox under HARNESS_ISOLATE=1: run it unisolated'); return done(); }

  const endSessions = async (request) => {
    for (const s of await (await request.get(`${URL}/api/xbin/term/sessions?cwd=${encodeURIComponent(TILE)}`)).json().catch(() => [])) {
      await request.delete(`${URL}/ws/term?session=${encodeURIComponent(s.id)}`).catch(() => {});
    }
  };
  // the window's saved state (size, place, tabs): it would restore over the tile, at the size A gave it, elsewhere
  const forgetWindow = (request) => request.delete(`${URL}/api/xbin/prefs/${encodeURIComponent(`term:${TILE.replace(/\//g, ':')}`)}`).catch(() => {});
  // the tile's window; `box` (the viewport's) gives it room — at its default size ten lines scroll inside the transcript
  const openWindow = async (page, box) => {
    await openShell(page);
    await usePersonalScreen(page);
    await openTile(page, TILE);
    await page.locator(`.card[data-path="${TILE}"]`).evaluate((el) => el.scrollIntoView({ block: 'start' }));
    await fr(page, TILE, (f, t, b) => { f.open('term'); if (b) f.setPop(b); }, box || null);
  };
  // a new agent tab on the scripted agent; `first` its first message
  const startAgent = async (page, first) => {
    await fr(page, TILE, (f) => f.newAgent());
    await waitSel(page, AGENT, { timeout: 15000 });
    await waitFor(page, (t, tile) => (t.frameFor(tile)?.testApi().agent()?.provider) !== undefined, TILE, { timeout: 15000, label: 'providers loaded' });
    await fr(page, TILE, (f) => f.agent().setProvider('fake'));
    await fr(page, TILE, (f, t, text) => f.agent().send(text), first);
  };
  const pending = (page) => fr(page, TILE, (f) => f.agent().pending);
  const agentNow = (page) => fr(page, TILE, (f) => { const a = f.agent(); return { status: a.status, said: a.blocks.filter((b) => b.kind === 'msg' && b.role === 'agent').map((b) => (b.text || '').trim()) }; });
  // the n-th turn's end: idle, and the agent has said "permset: …" n times — the last of them
  const permsetSaid = async (page, n, label) => {
    const a = await until(async () => { const x = await agentNow(page); const said = x.said.filter((t) => /^permset:/.test(t)); return x.status === 'idle' && said.length >= n ? said : null; }, label, 30000);
    return a.length === n ? a.at(-1) : `(said "permset: …" ${a.length} times: ${a.join(' / ')})`;
  };
  // the settled row of a request: who answered it, in the transcript's words
  const settledBy = (page, pid) => page.locator(`${AGENT} .bxc-perm.bxc-settled[data-pid="${pid}"] .bxc-settled-by`).textContent().then((s) => s.replace(/\s+/g, ' ').trim());
  const armedAllow = (page, label) => page.locator(`${ALLOW}[aria-disabled="false"]`, { hasText: new RegExp(`^\\s*${label}\\s*$`) });
  // the clock: paused (jumping a little ahead first — pauseAt can't go back to a moment the page already read), stepped, let go
  const pause = async (page) => { const t = await page.evaluate(() => Date.now()); await page.clock.pauseAt(t + 2000); };
  // (a step's "frame" is the clock's: the approval draws with Lit and arms by performance.now and timers, all on this
  // clock, so runFor runs them and no rendered frame is needed)
  const step = (page, ms) => page.clock.runFor(ms);

  // ---- A: a session on the scripted agent, on Playwright's clock ----
  const A = await login(browser, 'admin', 'admin', VIEW);
  await endSessions(A.ctx.request);
  await forgetWindow(A.ctx.request);
  await A.page.clock.install();
  const sent = recordAnswers(A.page);
  await openWindow(A.page, { x: 40, y: 40, w: 900, h: 1180 });
  await startAgent(A.page, 'hello');
  await until(async () => { const x = await agentNow(A.page); return x.status === 'idle' && x.said.includes('echo: hello'); }, 'the session started and answered hello', 30000);
  // every click the document sees, as it arrives (capture: before the button's own handler)
  await A.page.evaluate(() => {
    window.agentGroupClicks = [];
    document.addEventListener('click', (e) => {
      const t = e.composedPath()[0], b = t && t.closest ? t.closest('button') : null;
      window.agentGroupClicks.push({ trusted: e.isTrusted, allow: !!b && b.hasAttribute('data-group-allow'), aria: b ? b.getAttribute('aria-disabled') : null, text: b ? b.textContent.trim() : '' });
    }, true);
  });

  // ---- (1) ten at once: one approval; Allow not armed as drawn; one click answers all ten ----
  await pause(A.page);
  await fr(A.page, TILE, (f) => f.agent().send('permset'));
  const p1 = await until(async () => { const p = await pending(A.page); return p.length === 10 ? p : null; }, 'the ten requests (paused clock)');
  check(JSON.stringify(p1.map((p) => p.cmd)) === JSON.stringify(TITLES), `ten requests wait, in the order asked (${p1.map((p) => p.cmd).join(' | ')})`);
  const S = Object.fromEntries(p1.map((p, i) => [`s${i + 1}`, p.pid]));
  await step(A.page, 50); // one frame: the group is drawn
  const g0 = await groupNow(A.page);
  check(await A.page.locator(`${AGENT} .bxc-pgroup`).count() === 1 && g0.count === 10 && g0.lines.length === 10 && JSON.stringify(g0.lines.map((l) => l.pid)) === JSON.stringify(p1.map((p) => p.pid)),
    `ONE approval with ten lines, oldest first (${await A.page.locator(`${AGENT} .bxc-pgroup`).count()} group(s), ${g0.lines.length} lines)`);
  check(await A.page.locator(`${AGENT} .bxc-pgroup`).getAttribute('data-pid') === S.s1, 'it is drawn where the first request waits');
  const grouped = await A.page.locator(`${AGENT} [data-grouped]`).evaluateAll((els) => els.map((e) => ({ pid: e.getAttribute('data-pid'), text: e.textContent.trim() })));
  check(grouped.length === 9 && grouped.every((r) => r.text === 'waits in the approval above') && JSON.stringify(grouped.map((r) => r.pid)) === JSON.stringify(p1.slice(1).map((p) => p.pid)),
    `the nine other requests' rows say "waits in the approval above" (${grouped.length}: ${[...new Set(grouped.map((r) => r.text))].join(' / ')})`);
  check(JSON.stringify(g0.lines.map((l) => l.what)) === JSON.stringify(TITLES), `each line says what it would do (${g0.lines.map((l) => l.what).join(' | ')})`);
  const s8 = g0.lines.find((l) => l.pid === S.s8);
  check(!!s8 && !s8.ticked && !s8.checked && s8.caution && s8.warn === WARN, `s8 (rm -rf build) starts unticked, with the agent's warning under it (${JSON.stringify(s8)})`);
  check(g0.lines.filter((l) => l.pid !== S.s8).every((l) => l.ticked && l.checked && !l.caution && !l.warn && !l.late), 'the nine others start ticked, none warned, none new');
  check(g0.allow.text === 'Allow 9' && g0.allow.aria === 'true' && g0.allow.armed === 'no' && g0.lines.every((l) => l.armed === 'no'),
    `as it is drawn: "${g0.allow.text}", aria-disabled ${g0.allow.aria}, every line not armed`);
  log(`agentGroup: as drawn, the group's Deny reads "${g0.deny.text}" (disabled ${g0.deny.disabled})`);
  await step(A.page, 500);
  const g1 = await groupNow(A.page);
  check(g1.allow.aria === 'true' && g1.allow.armed === 'no', `550 ms after it was drawn Allow is still not armed (aria-disabled ${g1.allow.aria})`);
  await step(A.page, 150);
  const g2 = await groupNow(A.page);
  check(g2.allow.text === 'Allow 9' && g2.allow.aria === 'false' && g2.allow.armed === 'yes' && g2.lines.every((l) => l.armed === 'yes') && g2.deny.text === 'Deny all',
    `past 600 ms Allow is armed ("${g2.allow.text}", aria-disabled ${g2.allow.aria}), every line armed, "${g2.deny.text}"`);
  check(g2.always.length === 1 && g2.always[0].label === 'Always allow ‘npm test’' && g2.always[0].count === '3', `one standing choice for the three alike: ${JSON.stringify(g2.always.map((a) => [a.label, a.count]))}`);
  await A.page.clock.resume();
  await shotEl(A.page, G, 'agent-group-ten');
  // tick s8: what Allow stands for changed, so it waits again
  await pause(A.page);
  await A.page.locator(`${G} li.bxc-pgline[data-pid="${S.s8}"] input[type=checkbox]`).click();
  await step(A.page, 50);
  const g3 = await groupNow(A.page);
  check(g3.allow.text === 'Allow 10' && g3.allow.aria === 'true' && g3.lines.find((l) => l.pid === S.s8).ticked, `s8 ticked: "${g3.allow.text}", and not armed again (aria-disabled ${g3.allow.aria})`);
  await A.page.clock.resume();
  await armedAllow(A.page, 'Allow 10').waitFor({ timeout: 10000 });
  const at1 = sent.length;
  await A.page.locator(ALLOW).click();
  await until(async () => (await pending(A.page)).length === 0, 'all ten answered by one click');
  const a1 = sent.slice(at1);
  check(a1.length === 10 && JSON.stringify(a1.map((x) => x.pid)) === JSON.stringify(p1.map((p) => p.pid)) && a1.every((x) => x.optionId === 'once'),
    `ONE click on "Allow 10" answered all ten, oldest first, each "once" (${a1.length} answers: ${[...new Set(a1.map((x) => x.optionId))].join(',')})`);
  const said1 = await permsetSaid(A.page, 1, 'the first turn\'s end');
  check(said1 === 'permset: once once once once once once once once once once', `the agent says each answer (${said1})`);

  // ---- (2) a late arrival, an "always", Allow, Deny all ----
  const trigger = path.join(process.env.HARNESS_DIR || os.tmpdir(), `agentgroup-late-${process.pid}-${Date.now()}`);
  try { fs.unlinkSync(trigger); } catch { /* none */ }
  // the burst's tail a frame late, forced (a loaded machine's order): the tenth asks only once `split` exists — after
  // the page drew the first nine as one approval and its clock moved on 150 ms — and it is not "new": it joined before
  // anything could be answered (it was marked new for good once, and the late eleventh's check saw two)
  const split = `${trigger}-split`;
  try { fs.unlinkSync(split); } catch { /* none */ }
  await pause(A.page);
  await fr(A.page, TILE, (f, t, text) => f.agent().send(text), `permset split ${split} late ${trigger}`);
  await until(async () => (await pending(A.page)).length === 9, 'the second turn\'s first nine (paused clock)');
  await step(A.page, 50);
  const g9 = await groupNow(A.page);
  await step(A.page, 100);
  fs.writeFileSync(split, 'now\n');
  const p2 = await until(async () => { const p = await pending(A.page); return p.length === 10 ? p : null; }, 'the second turn\'s tenth, a frame late (paused clock)');
  await step(A.page, 50);
  const g10 = await groupNow(A.page);
  check(g9.lines.length === 9 && g10.lines.length === 10 && !g10.lines.some((l) => l.late),
    `the tenth, drawn 150 ms after the other nine, joins as one of the burst, not "new" (${g9.lines.length} then ${g10.lines.length} lines; late: ${g10.lines.filter((l) => l.late).map((l) => l.pid).join(',') || 'none'})`);
  await A.page.clock.resume();
  const T = Object.fromEntries(p2.map((p, i) => [`s${i + 1}`, p.pid]));
  await armedAllow(A.page, 'Allow 9').waitFor({ timeout: 10000 });
  for (const s of ['s2', 's4']) await A.page.locator(`${G} li.bxc-pgline[data-pid="${T[s]}"] input[type=checkbox]`).click();
  await armedAllow(A.page, 'Allow 7').waitFor({ timeout: 10000 });
  const g4 = await groupNow(A.page);
  const unticked4 = g4.lines.filter((l) => !l.ticked).map((l) => l.pid);
  check(g4.allow.text === 'Allow 7' && JSON.stringify(unticked4) === JSON.stringify([T.s2, T.s4, T.s8]), `s2 and s4 unticked: "${g4.allow.text}"; s2, s4 and s8 unticked (${unticked4.length})`);
  // the eleventh arrives while Allow is armed; the clock stands still from here until the click is checked
  await pause(A.page);
  fs.writeFileSync(trigger, 'now\n');
  const p11 = await until(async () => { const p = await pending(A.page); return p.length === 11 ? p : null; }, 'the late eleventh request (paused clock)');
  T.s11 = p11[10].pid;
  check(p11[10].cmd === 'git status', `an eleventh request came late (${p11[10].cmd})`);
  await step(A.page, 50);
  const g5 = await groupNow(A.page);
  const late = g5.lines.find((l) => l.pid === T.s11);
  check(g5.lines.length === 11 && !!late && late.late && late.isNew === 'new' && late.ticked && late.checked && g5.lines.filter((l) => l.late).length === 1,
    `it joins the approval: its line is late, chip "${late?.isNew}", ticked (${JSON.stringify(late)}; ${g5.lines.length} lines, late: ${g5.lines.filter((l) => l.late).map((l) => l.pid).join(',')})`);
  check(g5.allow.text === 'Allow 8' && g5.allow.aria === 'true' && g5.allow.armed === 'no', `…and Allow, which now stands for one more, waits again: "${g5.allow.text}", aria-disabled ${g5.allow.aria}`);
  check(g5.deny.text === 'Deny 10', `…Deny leaves the line not on screen long enough: "${g5.deny.text}"`);
  const at2 = sent.length;
  await A.page.evaluate(() => { window.agentGroupClicks = []; });
  await A.page.locator(ALLOW).click({ force: true }); // a person's click at once: it lands while not armed
  await step(A.page, 50);
  const clicks = await A.page.evaluate(() => window.agentGroupClicks);
  const g6 = await groupNow(A.page);
  check(clicks.length === 1 && clicks[0].trusted && clicks[0].allow && clicks[0].aria === 'true' && clicks[0].text === 'Allow 8', `the click reached Allow as a person's, while it said not armed (${JSON.stringify(clicks)})`);
  check(sent.length === at2 && (await pending(A.page)).length === 11 && g6.allow.text === 'Allow 8' && !g6.allow.disabled, `…and nothing was answered (pending ${(await pending(A.page)).length}, ${sent.length - at2} sent)`);
  await shotEl(A.page, G, 'agent-group-late');
  await A.page.clock.resume();
  // (4) Enter on a focused, armed Allow answers nothing
  await armedAllow(A.page, 'Allow 8').waitFor({ timeout: 10000 });
  await A.page.locator(ALLOW).focus();
  check(await A.page.locator(ALLOW).evaluate((b) => b.matches(':focus')), 'Allow is focused and armed');
  await A.page.keyboard.press('Enter');
  check((await pending(A.page)).length === 11 && !(await groupNow(A.page)).allow.disabled, 'Enter on it: nothing answered, nothing under way');
  // "Always allow ‘npm test’": the first it covers answered with its "always", xbind's rule the other two
  const always = A.page.locator(`${ALWAYS}[aria-disabled="false"]`);
  await always.waitFor({ timeout: 10000 });
  const alw = (await groupNow(A.page)).always;
  check(alw.length === 1 && alw[0].label === 'Always allow ‘npm test’' && alw[0].count === '3', `the standing choice: "${alw[0]?.label}" for ${alw[0]?.count}`);
  await always.click();
  await until(async () => sent.length > at2 && (await pending(A.page)).length === 8, '"Always allow" answered three');
  const a2 = sent.slice(at2);
  check(a2.length === 1 && a2[0].pid === T.s1 && a2[0].optionId === 'always',
    `the page's first answer since the unarmed click and Enter is the "always" for s1 alone — they sent nothing (${JSON.stringify(a2)})`);
  const p8 = await pending(A.page);
  check(JSON.stringify(p8.map((p) => p.pid)) === JSON.stringify(['s2', 's4', 's5', 's7', 's8', 's9', 's10', 's11'].map((s) => T[s])), `s1, s3 and s6 settled; the other eight still wait (${p8.map((p) => p.cmd).join(' | ')})`);
  const by1 = await settledBy(A.page, T.s1), by3 = await settledBy(A.page, T.s3), by6 = await settledBy(A.page, T.s6);
  check(by1 === 'allowed by admin' && by3 === RULE_WORDS && by6 === RULE_WORDS, `s1 "${by1}"; s3 "${by3}"; s6 "${by6}"`);
  await shotEl(A.page, `bx-frame[src="${TILE}"] .pop`, 'agent-group-always');
  // Allow: the ticked ones
  await armedAllow(A.page, 'Allow 5').waitFor({ timeout: 10000 });
  const at3 = sent.length;
  await A.page.locator(ALLOW).click();
  await until(async () => (await pending(A.page)).length === 3, 'Allow answered the five ticked');
  const a3 = sent.slice(at3);
  check(a3.length === 5 && JSON.stringify(a3.map((x) => x.pid)) === JSON.stringify(['s5', 's7', 's9', 's10', 's11'].map((s) => T[s])) && a3.every((x) => x.optionId === 'once'),
    `"Allow 5" answered exactly the ticked lines, late one included, each "once" (${a3.length})`);
  // Deny all: the three left unticked
  const denyAll = A.page.locator(DENY_ALL, { hasText: /^\s*Deny all\s*$/ });
  await denyAll.waitFor({ timeout: 10000 });
  const at4 = sent.length;
  await denyAll.click();
  await until(async () => (await pending(A.page)).length === 0, 'Deny all answered the rest');
  const a4 = sent.slice(at4);
  check(a4.length === 3 && JSON.stringify(a4.map((x) => x.pid)) === JSON.stringify(['s2', 's4', 's8'].map((s) => T[s])) && a4.every((x) => x.optionId === 'no'), `"Deny all" denied s2, s4 and s8 (${JSON.stringify(a4.map((x) => x.optionId))})`);
  const said2 = await permsetSaid(A.page, 2, 'the second turn\'s end');
  check(said2 === 'permset: always no always no once always once no once once once', `the agent says each answer: s3 and s6 by the rule's "always" (${said2})`);
  try { fs.unlinkSync(trigger); } catch { /* gone */ }
  await closeCtx(A.ctx, A.page);

  // ---- (3) a phone's width: a fresh session, a fresh turn ----
  const P = await login(browser, 'admin', 'admin', { viewport: { width: 430, height: 900 } });
  await endSessions(P.ctx.request); // (A's session holds the "always" rule for npm test)
  await forgetWindow(P.ctx.request); // (A's room for the window: wider than this screen)
  const sentP = recordAnswers(P.page);
  await openWindow(P.page);
  await startAgent(P.page, 'permset');
  const pp = await until(async () => { const p = await pending(P.page); return p.length === 10 ? p : null; }, 'the ten requests at 430 px');
  const U = Object.fromEntries(pp.map((p, i) => [`s${i + 1}`, p.pid]));
  await armedAllow(P.page, 'Allow 9').waitFor({ timeout: 10000 });
  await P.page.locator(G).scrollIntoViewIfNeeded();
  await shotEl(P.page, G, 'agent-group-430');
  const fit = await P.page.locator(G).evaluate((g) => {
    const r = g.getBoundingClientRect();
    return {
      sw: g.scrollWidth, cw: g.clientWidth, left: Math.round(r.left), right: Math.round(r.right), vw: window.innerWidth,
      rows: [...g.querySelectorAll('.bxc-pgrow')].map((row) => ({ sw: row.scrollWidth, cw: row.clientWidth })),
      denies: [...g.querySelectorAll('li.bxc-pgline button[data-deny]')].map((b) => { const d = b.getBoundingClientRect(); return { l: Math.round(d.left), r: Math.round(d.right), w: Math.round(d.width), h: Math.round(d.height) }; }),
      btns: [...g.querySelectorAll('.bxc-pgbtns button')].map((b) => { const d = b.getBoundingClientRect(); return { t: b.textContent.trim(), l: Math.round(d.left), r: Math.round(d.right) }; }),
    };
  });
  check(fit.sw <= fit.cw && fit.left >= 0 && fit.right <= fit.vw, `430 px: the approval fits its width (scrollWidth ${fit.sw}, clientWidth ${fit.cw}; ${fit.left}–${fit.right} of ${fit.vw})`);
  check(fit.rows.length === 10 && fit.rows.every((r) => r.sw <= r.cw), `…no line runs past its row (${JSON.stringify(fit.rows.filter((r) => r.sw > r.cw))})`);
  check(fit.denies.length === 10 && fit.denies.every((d) => d.w >= 24 && d.h >= 20 && d.l >= fit.left && d.r <= fit.right), `…every line's Deny is whole and inside it (${JSON.stringify(fit.denies.filter((d) => !(d.w >= 24 && d.h >= 20 && d.l >= fit.left && d.r <= fit.right)))})`);
  const denyVisible = [];
  for (let i = 0; i < 10; i++) denyVisible.push(await P.page.locator(`${G} li.bxc-pgline button[data-deny]`).nth(i).isVisible());
  check(denyVisible.every(Boolean), `…and visible (${denyVisible.filter(Boolean).length} of 10)`);
  check(fit.btns.every((b) => b.l >= fit.left && b.r <= fit.right), `…the group's buttons too (${JSON.stringify(fit.btns)})`);
  // one click, s8 left unticked: the nine it names
  const atP = sentP.length;
  await P.page.locator(ALLOW).click();
  await until(async () => (await pending(P.page)).length === 1, 'Allow answered nine at 430 px');
  const aP = sentP.slice(atP);
  check(aP.length === 9 && JSON.stringify(aP.map((x) => x.pid)) === JSON.stringify(['s1', 's2', 's3', 's4', 's5', 's6', 's7', 's9', 's10'].map((s) => U[s])) && aP.every((x) => x.optionId === 'once'),
    `430 px, s8 left unticked: one click on "Allow 9" answered the nine it named, "once" each; s8 still waits (${aP.length})`);
  // s8, alone now, is a card of its own: its Reject
  const reject = P.page.locator(`${AGENT} .bxc-perm[data-pid="${U.s8}"] button[data-option="no"]`);
  await reject.click();
  const saidP = await permsetSaid(P.page, 1, 'the 430 px turn\'s end');
  check(saidP === 'permset: once once once once once once once no once once', `the agent says each answer (${saidP})`);

  // tidy, once no page of this pass is left to save the window again: the sessions ended, the window's saved
  // state gone (it would restore over the tile in the next pass)
  await closeCtx(P.ctx, P.page);
  const Z = await login(browser, 'admin', 'admin');
  await endSessions(Z.ctx.request);
  await forgetWindow(Z.ctx.request);
  await Z.ctx.close();
  done();
}

module.exports = { agentGroup };
