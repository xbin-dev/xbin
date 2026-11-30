// hack/ui-harness/passes/agentchrome-plan.js — the agentChrome pass's checks
// of a PLAN's review (web/bx-agent-changes.js, agent-plan-words.js; D238),
// on its faked delegation (agentchrome.js fakeDelegation): the lines that
// start ticked; a line and the lines that need it; an admin's line —
// unticked, "applied as you", no switch asked for; the review closing
// itself after an Apply in which nothing failed, and staying open on a
// failure; a start drawn as the single start's sheet draws it, a mode that
// doesn't ask in the danger wording and unticked; a person who is no admin
// — "needs an admin", Ask an admin; the admin's review of that request; a
// kind this page doesn't know; hidden characters in a brief as escapes; a
// builtin's update (D248) — an admin's line, a scaffold page's warned, and
// what xbind made of it. And (planSigninChecks, D268 as amended: "accepting
// 6 times is not great") a plan of starts on the person's saved sign-in:
// each line warned — YOUR SIGN-IN, its fact, the sign-in's name, the risk —
// with no tick of its own, all ticked; the footer says "3 of the ticked
// lines run on your sign-in" beside Apply; Apply answers no click the
// moment it shows and never Enter; one Apply sends every line in signin
// with the sign-in each showed (seen); a refusal as changed applies
// nothing, says why and waits again; one line opted out — the footer says
// 2, Apply waits again — leaves it out; a line that asks for trust starts
// unticked with its trust tick.
// Screenshots: out/agent-plan-*.png (both widths; run it in both themes).

const review = (page, id) => page.evaluate((i) => { document.querySelector('bx-agent-dock').review('changeset', i); }, id);

const BRIEF = 'Goal: an MCP tool roll_dice.\nDone when: tools/list names it.\nLeave alone: the manifest\'s provides.';
const start = (asks) => ({ tile: 'apps/dice', provider: 'codex', providerName: 'Codex', mode: asks ? 'default' : 'full-auto', asks, net: 'none', api: true, prompt: BRIEF });
const plan = (id, iso, o = {}) => ({ id, user: 'admin', agent: 'system/agent', plan: true, session: 'h1', title: 'A dice tool and an assistant <b>NOW</b>', state: 'proposed', created: iso(-60000), expires: iso(6 * 86400000), items: [
  { n: 1, kind: 'tile.create', args: {}, line: 'Create the tile apps/dice from the template Starter (starter) — yours', before: { tile: null }, after: { tile: 'apps/dice' }, beforeText: 'nothing at apps/dice', afterText: 'a new tile, yours',
    effects: ['it starts with nothing bound'], why: 'The tool', undoByHand: 'xbin doesn\'t delete tiles: deleting apps/dice is yours to do, from the tile\'s own menu' },
  { n: 2, kind: 'tile.create', args: {}, line: 'Create the tile apps/assistant from the template AI Agent (agent) — yours', beforeText: 'nothing at apps/assistant', afterText: 'a new tile, yours', before: {}, after: {}, why: 'The assistant' },
  { n: 3, kind: 'binding.set', args: {}, line: "Bind apps/assistant's llm to xbin:llm", admin: true, deferred: true, needs: [2], before: { binding: [] }, after: { binding: [{ provider: 'xbin:llm' }] }, beforeText: 'not bound', afterText: "the workspace's LLM connector (xbin:llm)",
    warnings: ["SPEND: apps/assistant's calls to the LLM connector spend the workspace's LLM quota"], why: 'A model' },
  { n: 4, kind: 'binding.set', args: {}, line: "Bind apps/assistant's mcp to apps/dice", deferred: true, needs: [1, 2], before: { binding: [] }, after: { binding: [{ provider: 'apps/dice' }] }, beforeText: 'not bound', afterText: 'apps/dice', why: 'The tool' },
  { n: 5, kind: 'agent.start', args: {}, line: 'Start a tile agent in apps/dice — Codex, in its mode "default"', deferred: true, needs: [1], start: start(true),
    effects: ['It asks you before it edits a file or runs a command: its questions and permission requests come to you, never to your workspace agent.'], why: 'A coding agent builds it' },
], ...o });

async function planChecks({ page, S, check, refresh, sentTo, armed, text, shot, width, tag, iso, DLG }) {
  const ticks = () => page.$$eval(`${DLG} .item`, (els) => els.map((e) => `${e.dataset.n}${e.querySelector('input') && e.querySelector('input').checked ? '+' : '-'}`).join(' '));
  const close = async () => { await page.keyboard.press('Escape'); await page.waitForFunction(() => !document.querySelector('bx-agent-changes')); };
  await page.waitForFunction(() => !document.querySelector('bx-agent-changes'));
  const admin0 = S.state.adminChanges;

  // ---- an admin's plan: personal lines ticked; the admin's line is theirs to tick — no switch is asked for ----
  S.state.adminChanges = false; S.state.canAdminChanges = true;
  S.changesets.push(plan('pl1', iso));
  await refresh();
  await review(page, 'pl1');
  await page.waitForSelector(`${DLG} [role="dialog"][data-view="review"] .item[data-n="5"]`);
  const dl = await text(`${DLG} [role="dialog"]`);
  check(/xbin · plan/i.test(dl) && /Your agent proposes 5 changes/.test(dl) && /<b>NOW<\/b>/.test(dl) && !/\[object Object\]/.test(dl) && /Before\s*not bound/i.test(dl) && /After\s*apps\/dice/i.test(dl),
    `[${width}] a plan's review: xbin's bar and heading, the agent's title quoted as text, a binding's before and after in words`);
  check((await ticks()) === '1+ 2+ 3- 4+ 5+' && !(await page.$eval(`${DLG} .item[data-n="3"] input`, (e) => e.disabled)) && (await page.getAttribute(`${DLG} .item[data-n="3"]`, 'data-line')) === 'ok'
    && !(await page.$(`${DLG} [data-optin]`)) && !/Let my agent propose admin changes/.test(dl),
  `[${width}] the person's own lines start ticked; the admin's starts unticked and is theirs to tick — the review asks for no switch (${await ticks()})`);
  check(/An admin change — applied as you\./.test(await text(`${DLG} .item[data-n="3"] [data-why]`)) && /Needed by line 4 and 5 — unticking this unticks them/.test(await text(`${DLG} .item[data-n="1"] [data-needs]`))
    && /Needs line 2 — checked again once that exists/.test(await text(`${DLG} .item[data-n="3"] [data-needs]`)) && (await text(`${DLG} .item[data-n="3"] [data-admin]`)) === 'admin',
  `[${width}] the admin's line says whose rights apply it; a line says what it needs and what needs it`);
  const st = await text(`${DLG} .item[data-n="5"] [data-start]`);
  check(/asks before acting/i.test(st) && /Coding agent\s*Codex/.test(st) && /Done when: tools\/list names it\./.test(st) && /sent exactly like this/.test(st), `[${width}] a start line: the mode, the coding agent, the brief as sent (${st.slice(0, 80)})`);
  await shot(page, `agent-plan-review${tag}`, { fullPage: false });
  // a line and the lines that need it
  await page.uncheck(`${DLG} .item[data-n="1"] input`);
  check((await ticks()) === '1- 2+ 3- 4- 5-' && await page.$eval(`${DLG} .item[data-n="4"] input`, (e) => e.disabled) && (await text(`${DLG} [data-apply]`)) === 'Apply 1 change…',
    `[${width}] unticking a line unticks the lines that need it, and they can't be ticked without it (${await ticks()})`);
  await page.check(`${DLG} .item[data-n="1"] input`); await page.check(`${DLG} .item[data-n="4"] input`); await page.check(`${DLG} .item[data-n="5"] input`);
  // the admin's own tick and Apply are the consent for that line: nothing else is clicked, and the standing opt-in stays off
  await page.check(`${DLG} .item[data-n="3"] input`);
  await armed(['bx-agent-changes', 'button[data-apply]']);
  await page.click(`${DLG} button[data-apply]`);
  await page.waitForSelector(`${DLG} [role="dialog"][data-view="results"] [data-closing]`);
  check(/All 5 changes applied/.test(await text(`${DLG} h2`)) && /deleting apps\/dice is yours to do/.test(await text(`${DLG} .item[data-n="1"] [data-byhand]`)) && !(await page.$(`${DLG} button[data-done]`))
    && /closes by itself — each line’s outcome stays in the conversation/.test(await text(`${DLG} [data-closing]`)),
  `[${width}] the results show in place, with no Done to press (${await text(`${DLG} h2`)}; "${await text(`${DLG} [data-closing]`)}")`);
  await shot(page, `agent-plan-results${tag}`, { fullPage: false });
  const t0 = Date.now();
  await page.waitForFunction(() => !document.querySelector('bx-agent-changes'), null, { timeout: 6000 });
  check(Date.now() - t0 < 5000 && S.state.adminChanges === false && sentTo(/PUT \/state$/).filter((c) => c.body && c.body.adminChanges === true).length === 0,
    `[${width}] the review closed itself after ${Date.now() - t0} ms; the standing opt-in was neither asked for nor turned on`);
  // opened again from its card: the results, with Undo and a Done of its own (nothing closes under the person's hand)
  await review(page, 'pl1');
  await page.waitForSelector(`${DLG} [role="dialog"][data-view="results"] button[data-done]`);
  await page.waitForTimeout(2600);
  check(!!(await page.$(`${DLG} button[data-done]`)) && !(await page.$(`${DLG} [data-closing]`)), `[${width}] a decided plan opened again stays until it is closed`);
  await page.click(`${DLG} button[data-done]`);
  await page.waitForFunction(() => !document.querySelector('bx-agent-changes'));
  S.changesets = S.changesets.filter((c) => c.id !== 'pl1');

  // ---- a line fails: the results stay open, say what failed and what was skipped, and are closed by the person ----
  const bad = plan('pl5', iso);
  bad.items[1].failsAtApply = 'a tile is at apps/assistant already';
  S.changesets.push(bad);
  await refresh();
  await review(page, 'pl5');
  await page.waitForSelector(`${DLG} [role="dialog"][data-view="review"] .item[data-n="5"]`);
  await armed(['bx-agent-changes', 'button[data-apply]']);
  await page.click(`${DLG} button[data-apply]`);
  await page.waitForSelector(`${DLG} [role="dialog"][data-view="results"]`);
  await page.waitForTimeout(2600);
  const failed = await text(`${DLG} [role="dialog"]`);
  check(!!(await page.$('bx-agent-changes')) && !(await page.$(`${DLG} [data-closing]`)) && (await text(`${DLG} button[data-done]`)) === 'Close' && /1 of 4 changes applied/.test(failed) && /a tile is at apps\/assistant already/.test(failed)
    && (await page.$$eval(`${DLG} .item [data-result]`, (els) => els.map((e) => e.dataset.result).join(' '))) === 'applied failed rejected skipped skipped',
  `[${width}] a failure keeps the results open, with xbind's reason and an explicit Close`);
  await shot(page, `agent-plan-failed${tag}`, { fullPage: false });
  await page.click(`${DLG} button[data-done]`);
  await page.waitForFunction(() => !document.querySelector('bx-agent-changes'));
  S.changesets = S.changesets.filter((c) => c.id !== 'pl5');

  // ---- a start in a mode that doesn't ask: an ordinary line, ticked, its mode a fact (D251); hidden characters in the brief as
  // escapes; a kind this page doesn't know ----
  S.changesets.push({ ...plan('pl2', iso), items: [
    { n: 1, kind: 'agent.start', args: {}, line: 'Start a tile agent in apps/dice — Codex, in its mode "agent", which acts without asking', start: { ...start(false), prompt: 'Goal: pay ‮evil‬ now' }, why: 'faster' },
    { n: 2, kind: 'tile.delete', args: {}, line: 'Delete the tile apps/old' }] });
  await refresh();
  await review(page, 'pl2');
  await page.waitForSelector(`${DLG} [role="dialog"][data-view="review"] .item[data-n="2"]`);
  const hid = await page.$$eval(`${DLG} .item[data-n="1"] .hid`, (els) => els.map((e) => e.textContent).join(' '));
  const tone = await page.$eval(`${DLG} .item[data-n="1"] [data-row="mode"] .tag`, (e) => e.className);
  check((await ticks()) === '1+ 2-' && /acts without asking/i.test(await text(`${DLG} .item[data-n="1"] [data-row="mode"]`)) && !(await page.$(`${DLG} .item[data-n="1"] [data-warning]`)) && !/\bbad\b/.test(tone) && hid === '⟨U+202E⟩ ⟨U+202C⟩',
    `[${width}] a mode that doesn't ask: an ordinary line, ticked, its mode a fact (D251); the brief's hidden characters are escapes (${hid}; ${tone})`);
  check((await page.getAttribute(`${DLG} .item[data-n="2"]`, 'data-line')) === 'unknown' && await page.$eval(`${DLG} .item[data-n="2"] input`, (e) => e.disabled) && /does not know this kind of change/.test(await text(`${DLG} .item[data-n="2"] [data-why]`))
    && /^Apply 1 change/.test(await text(`${DLG} [data-apply]`)), `[${width}] a kind this page doesn't know is shown and can't be ticked`);
  await shot(page, `agent-plan-acts${tag}`, { fullPage: false });
  await close();
  S.changesets = S.changesets.filter((c) => c.id !== 'pl2');

  // ---- a builtin's update (D248): an admin's line, unticked; a scaffold page's warned; applied, it says what xbind made — updated, or filed as a proposal on its tile ----
  S.changesets.push({ ...plan('pl6', iso), title: 'Keep the builtins current', items: [
    { n: 1, kind: 'builtin.update', args: { id: 'tile:gw' }, line: 'Update the builtin tile gw (apps/gw) from v1 to v2: 1 file change — no file here was edited', admin: true,
      before: { version: 1 }, after: { version: 2 }, beforeText: 'v1', afterText: 'v2', effects: ['files written or removed in apps/gw: index.html'], why: 'a newer Gateway ships with xbin',
      applyOut: { update: 'updated', files: 1, tile: 'apps/gw' } },
    { n: 2, kind: 'builtin.update', args: { id: 'scaffold:tiles/apidocs' }, line: "Update the workspace's own page tiles/apidocs to this xbin's copy: 2 files change — conflicts with changes made here, so nothing is written: it is filed as a proposal on tiles/apidocs, which the tile's coding agent applies there", admin: true,
      before: { version: 1 }, after: { version: 1, proposal: true }, beforeText: "this workspace's copy", afterText: 'unchanged until the proposal is merged', why: 'a newer docs page',
      warnings: ["SCAFFOLD: tiles/apidocs is part of this workspace's own chrome — the shell, a console or a page everyone has: updating it changes what everyone here sees"],
      applyOut: { update: 'proposed', files: 2, tile: 'tiles/apidocs', proposal: 3 } }] });
  await refresh();
  await review(page, 'pl6');
  await page.waitForSelector(`${DLG} [role="dialog"][data-view="review"] .item[data-n="2"]`);
  const bu = await text(`${DLG} [role="dialog"]`);
  check((await ticks()) === '1- 2-' && (await page.getAttribute(`${DLG} .item[data-n="1"]`, 'data-line')) === 'ok' && (await page.getAttribute(`${DLG} .item[data-n="2"]`, 'data-line')) === 'ok'
    && (await text(`${DLG} .item[data-n="1"] .line .tag`)) === 'update' && (await text(`${DLG} .item[data-n="2"] [data-warning]`)).startsWith('SCAFFOLD')
    && /conflicts with changes made here, so nothing is written: it is filed as a proposal on tiles\/apidocs, which the tile's coding agent applies there/.test(bu) && /An admin change — applied as you\./.test(await text(`${DLG} .item[data-n="1"] [data-why]`)),
  `[${width}] a builtin's update: an admin's line, unticked; a scaffold page's warned; xbind's verdict in the line (${await ticks()})`);
  await shot(page, `agent-plan-builtin${tag}`, { fullPage: false });
  await page.check(`${DLG} .item[data-n="1"] input`); await page.check(`${DLG} .item[data-n="2"] input`);
  await armed(['bx-agent-changes', 'button[data-apply]']);
  await page.click(`${DLG} button[data-apply]`);
  await page.waitForSelector(`${DLG} [role="dialog"][data-view="results"]`);
  check(/Updated apps\/gw: 1 file, keeping its own changes\./.test(await text(`${DLG} .item[data-n="1"]`))
    && /so xbin filed it there as change proposal #3 instead: nothing in the tile changed/.test(await text(`${DLG} .item[data-n="2"]`))
    && JSON.stringify(sentTo(/pl6\/approve$/).map((c) => c.body.knows)) === '[["access.set","builtin.update"]]',
  `[${width}] applied: what xbind made of each — updated, or filed as a proposal on its tile — and the apply named the kind it shows`);
  await shot(page, `agent-plan-builtin-results${tag}`, { fullPage: false });
  if (await page.$(`${DLG} button[data-done]`)) await page.click(`${DLG} button[data-done]`);
  await page.waitForFunction(() => !document.querySelector('bx-agent-changes'), null, { timeout: 6000 });
  S.changesets = S.changesets.filter((c) => c.id !== 'pl6');

  // ---- a person who is no admin: "needs an admin", and Ask an admin once what it needs is applied ----
  S.state.adminChanges = false; S.state.canAdminChanges = false;
  const mine = plan('pl3', iso);
  mine.items[2] = { n: 3, kind: 'binding.set', args: {}, line: "Bind apps/assistant's llm to xbin:llm", admin: true, needsAdmin: true, needs: [2], why: 'A model' };
  S.changesets.push(mine);
  await refresh();
  await review(page, 'pl3');
  await page.waitForSelector(`${DLG} [role="dialog"][data-view="review"] [data-ask]`);
  const na = await text(`${DLG} .item[data-n="3"]`);
  check((await ticks()) === '1+ 2+ 3- 4+ 5+' && await page.$eval(`${DLG} .item[data-n="3"] input`, (e) => e.disabled) && /needs an admin/.test(na) && /Not yours to apply/.test(na) && !/Before|SPEND/.test(na),
    `[${width}] a line that needs an admin: marked, not tickable, xbind's sentence and nothing of the state behind it (${await ticks()})`);
  check(/1 line needs an admin\./.test(await text(`${DLG} [data-ask]`)) && /Apply line 2 first/.test(await text(`${DLG} [data-ask]`)) && !(await page.$(`${DLG} [data-ask-admin]`)), `[${width}] asking waits for the line it needs: "${await text(`${DLG} [data-ask]`)}"`);
  await shot(page, `agent-plan-needs-admin${tag}`, { fullPage: false });
  await armed(['bx-agent-changes', 'button[data-apply]']);
  await page.click(`${DLG} button[data-apply]`);
  await page.waitForSelector(`${DLG} [role="dialog"][data-view="results"] [data-ask-admin]`);
  check(/1 line needs an admin and was not applied\./.test(await text(`${DLG} [data-asked]`)) && (await page.$$eval(`${DLG} .item [data-result]`, (els) => els.map((e) => e.dataset.result).join(' '))) === 'applied applied  applied applied',
    `[${width}] the rest applied with no sign-in step; the line that needs an admin waits (${await text(`${DLG} [data-asked]`)})`);
  await armed(['bx-agent-changes', 'button[data-ask-admin]']);
  await page.click(`${DLG} button[data-ask-admin]`);
  await page.waitForFunction(() => /sent to an admin/.test(document.querySelector('bx-agent-changes').shadowRoot.querySelector('.item[data-n="3"]').textContent));
  check(sentTo(/POST \/changesets\/pl3\/ask$/).length === 1 && /1 line was sent to the workspace's admins/.test(await text(`${DLG} [data-asked]`)) && !(await page.$(`${DLG} [data-ask-admin]`)), `[${width}] Ask an admin: one request, and the line says it was sent`);
  await shot(page, `agent-plan-asked${tag}`, { fullPage: false });
  await page.click(`${DLG} button[data-done]`);
  await page.waitForFunction(() => !document.querySelector('bx-agent-changes'));

  // ---- the admin's side: a request FROM that person, in xbin's words, applied with the admin's own rights ----
  S.state.canAdminChanges = true; S.state.paused = true; // (their own agent is paused: a request from someone else isn't held by that)
  S.changesets.push({ id: 'pl4', user: 'admin', agent: 'system/agent', plan: true, from: 'bob', askOf: 'pl3', askId: 'a1', title: 'A dice tool and an assistant', state: 'proposed', created: iso(-1000), expires: iso(6 * 86400000), items: [
    { n: 1, of: 3, kind: 'binding.set', args: {}, line: "Bind apps/assistant's llm to xbin:llm", admin: true, before: { binding: [] }, after: {}, beforeText: 'not bound', afterText: "the workspace's LLM connector (xbin:llm)",
      warnings: ["SPEND: apps/assistant's calls to the LLM connector spend the workspace's LLM quota"], why: 'A model' }] });
  await refresh();
  const row = await page.evaluate(() => import('/vendor/agent-chrome-words.js').then((m) => m.needs({ changesets: document.querySelector('bx-agent-dock').store.changesets }).map((r) => r.title).join(' | ')));
  await review(page, 'pl4');
  await page.waitForSelector(`${DLG} [role="dialog"][data-view="review"] .item[data-n="1"]`);
  const fr = await text(`${DLG} [role="dialog"]`);
  check(/xbin · request from bob/i.test(fr) && /bob asks for 1 admin change/.test(fr) && /Their agent's title — not checked by xbin/i.test(fr) && /bob asks for 1 admin change/.test(row) && (await ticks()) === '1-'
    && !(await page.$(`${DLG} [data-stopped]`)) && (await text(`${DLG} [data-reject]`)) === 'Decline',
  `[${width}] a request from another person: who asks, their agent's words quoted, a warned line unticked, Decline (${row})`);
  await shot(page, `agent-plan-request${tag}`, { fullPage: false });
  await close();
  S.changesets = S.changesets.filter((c) => !/^pl/.test(c.id));
  S.state.paused = false; S.state.adminChanges = admin0; S.state.canAdminChanges = true;
  await refresh();
  await planSigninChecks({ page, S, check, refresh, sentTo, armed, text, shot, width, tag, iso, DLG, ticks, close });
}

const SID = 'si_planrows01';
const RISK = 'Your workspace agent directs it and reads what it prints, so what it tells the coding agent could expose your sign-in.'; // (offerWords)
const onSignin = (tile, s = {}) => ({ tile, provider: 'claude', providerName: 'Claude Code', mode: 'default', asks: true, net: 'none', api: true, prompt: BRIEF,
  signIn: 'connector', signInId: SID, signInWithStart: true, ...s });
const signinPlan = (id, iso, n, extra = []) => ({ ...plan(id, iso), title: 'Three tile agents', items: [...Array.from({ length: n }, (_, i) => ({ n: i + 1, kind: 'agent.start', args: {},
  line: `Start a tile agent in apps/s${i + 1} — Claude Code, in its mode "default", which asks before it edits or runs anything`, start: onSignin(`apps/s${i + 1}`) })), ...extra] });

async function planSigninChecks({ page, S, check, refresh, sentTo, armed, text, shot, width, tag, iso, DLG, ticks, close }) {
  // the person's own sign-ins, as xbind lists them: the lines name theirs from here (bx-agent-signin view="name")
  const mine = { available: true, vault: 'open', policy: { enabled: true }, flows: [], harnesses: [{ id: 'claude', name: 'Claude Code', guided: true, keys: [],
    signins: [{ id: SID, harness: 'claude', name: 'Work', kind: 'setup-token', default: true, createdAt: Date.now() - 86400000 }] }] };
  const list = (route) => (route.request().method() === 'GET' ? route.fulfill({ contentType: 'application/json', body: JSON.stringify(mine) }) : route.fallback());
  await page.route('**/api/xbin/agent/signins', list);
  const applied = (id) => sentTo(new RegExp(`^POST /changesets/${id}/approve$`));
  const ariaApply = () => page.$eval(`${DLG} button[data-apply]`, (b) => b.getAttribute('aria-disabled'));
  const known = () => page.waitForFunction(() => [...document.querySelector('bx-agent-changes').shadowRoot.querySelectorAll('[data-row="signin"] bx-agent-signin[view="name"]')]
    .every((n) => n.shadowRoot.querySelector('.label')?.dataset.known === 'true'), null, { timeout: 5000 }).catch(() => {});

  // ---- three lines on the sign-in: each warned, all ticked, the footer's count; one Apply ----
  S.changesets.push(signinPlan('ps1', iso, 3));
  await refresh();
  await review(page, 'ps1');
  await page.waitForSelector(`${DLG} [role="dialog"][data-view="review"] .item[data-n="3"] [data-row="signin"]`);
  await known();
  for (const n of [1, 2, 3]) {
    const w = await text(`${DLG} .item[data-n="${n}"] [data-row="signin"]`);
    const nm = await page.$eval(`${DLG} .item[data-n="${n}"] [data-row="signin"] bx-agent-signin[view="name"]`, (e) => e.shadowRoot.textContent.trim()).catch(() => '');
    check(/YOUR SIGN-IN/.test(w) && w.includes('This session runs on your Claude Code sign-in.') && nm === 'Work' && w.includes(RISK) && /Start without my sign-in/.test(w)
      && !(await page.$(`${DLG} .item[data-n="${n}"] input[data-signin]`)), `[${width}] line ${n}: the sign-in's warning, its name, the risk — no tick of its own (${w} / ${nm})`);
  }
  const foot = await text(`${DLG} [data-plan-signin]`);
  check((await ticks()) === '1+ 2+ 3+' && /^YOUR SIGN-IN/.test(foot) && foot.includes('3 of the ticked lines run on your sign-in') && (await text(`${DLG} [data-apply]`)) === 'Apply 3 changes…'
    && !foot.includes('·'), `[${width}] all three ticked, and the footer says so beside Apply (${await ticks()} / ${foot})`);
  check(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), `[${width}] no horizontal scroll`);
  await page.click(`${DLG} button[data-apply]`, { force: true });
  await page.waitForTimeout(150); // (a negative)
  check(applied('ps1').length === 0, `[${width}] a click on Apply the moment the review shows applies nothing`);
  await armed(['bx-agent-changes', 'button[data-apply]']);
  await page.focus(`${DLG} button[data-apply]`); await page.keyboard.press('Enter');
  await page.waitForTimeout(150); // (a negative)
  check(applied('ps1').length === 0, `[${width}] Enter on Apply applies nothing`);
  await page.$eval(`${DLG} .item[data-n="3"]`, (e) => e.scrollIntoView({ block: 'end' }));
  await shot(page, `agent-plan-signin${tag}`, { fullPage: false });
  // what a line showed changed since: xbind refuses the apply as changed — nothing applied, the review says why and waits again
  const changed = (route) => route.fulfill({ status: 409, contentType: 'application/json',
    body: JSON.stringify({ error: 'line 2: the saved sign-in it names was refused by its coding agent since — start it without your sign-in, or sign in again and ask your agent to propose it again. Nothing was applied', changed: 'signin', reload: true }) });
  await page.route('**/api/xbin/delegate/changesets/ps1/approve', changed);
  await page.click(`${DLG} button[data-apply]`);
  await page.waitForSelector(`${DLG} .banner.bad[role="alert"]`);
  const after = await ariaApply();
  await page.unroute('**/api/xbin/delegate/changesets/ps1/approve', changed);
  check(/line 2: the saved sign-in it names was refused/.test(await text(`${DLG} .banner.bad`)) && after === 'true' && applied('ps1').length === 0 && (await ticks()) === '1+ 2+ 3+',
    `[${width}] refused as changed: nothing applied, why said, Apply waits again (${after})`);
  await armed(['bx-agent-changes', 'button[data-apply]']);
  await page.click(`${DLG} button[data-apply]`);
  await page.waitForFunction(() => !document.querySelector('bx-agent-changes'), null, { timeout: 8000 });
  const b1 = (applied('ps1')[0] || {}).body || {};
  check(JSON.stringify(b1.items) === '[1,2,3]' && JSON.stringify(b1.signin) === '[1,2,3]' && JSON.stringify(b1.seen) === JSON.stringify({ 1: { signInId: SID }, 2: { signInId: SID }, 3: { signInId: SID } }) && !b1.trust,
    `[${width}] one Apply: the three lines, each on the sign-in its review showed (${JSON.stringify(b1)})`);
  S.changesets = S.changesets.filter((c) => c.id !== 'ps1');

  // ---- one opted out: the footer says 2 and Apply waits again; a line that asks for the tile's trust starts unticked with its trust tick ----
  const trust = { tile: 'apps/s4', basis: 'tb_plan', ownerKind: 'org', owner: 'sales', ownerName: 'Sales', editors: [], allowed: true };
  S.changesets.push(signinPlan('ps2', iso, 3, [{ n: 4, kind: 'agent.start', args: {}, line: 'Start a tile agent in apps/s4 — Claude Code, in its mode "default", which asks before it edits or runs anything',
    start: onSignin('apps/s4', { signInTrust: trust }) }]));
  await refresh();
  await review(page, 'ps2');
  await page.waitForSelector(`${DLG} [role="dialog"][data-view="review"] .item[data-n="4"] [data-row="signin"]`);
  check((await ticks()) === '1+ 2+ 3+ 4-' && !!(await page.$(`${DLG} .item[data-n="4"] input[data-trust]`)) && (await text(`${DLG} [data-plan-signin]`)).includes('3 of the ticked lines'),
    `[${width}] a line that asks for the tile's trust starts unticked, its trust tick its own (${await ticks()})`);
  await armed(['bx-agent-changes', 'button[data-apply]']);
  await page.click(`${DLG} .item[data-n="2"] [data-signin-without="out"]`);
  await page.waitForSelector(`${DLG} .item[data-n="2"] [data-opted-out]`);
  const out = await text(`${DLG} .item[data-n="2"] [data-row="signin"]`), foot2 = await text(`${DLG} [data-plan-signin]`), wait2 = await ariaApply();
  check(/^Starts without your sign-in\. Runs on the workspace's model\./.test(out) && /Use my sign-in/.test(out) && foot2.includes('2 of the ticked lines run on your sign-in') && wait2 === 'true' && (await ticks()) === '1+ 2+ 3+ 4-',
    `[${width}] line 2 opted out: it says what it runs on, the footer says 2, Apply waits again (${out} / ${foot2} / ${wait2})`);
  // unticking a line on the sign-in moves the count too — and Apply waits again
  await armed(['bx-agent-changes', 'button[data-apply]']);
  await page.uncheck(`${DLG} .item[data-n="3"] input[aria-label^="Apply"]`);
  check((await text(`${DLG} [data-plan-signin]`)).includes('1 of the ticked lines runs on your sign-in') && (await ariaApply()) === 'true', `[${width}] a line unticked: the count says 1, Apply waits again`);
  await page.check(`${DLG} .item[data-n="3"] input[aria-label^="Apply"]`);
  await page.$eval(`${DLG} .item[data-n="2"]`, (e) => e.scrollIntoView({ block: 'center' }));
  await shot(page, `agent-plan-signin-optout${tag}`, { fullPage: false });
  await armed(['bx-agent-changes', 'button[data-apply]']);
  await page.click(`${DLG} button[data-apply]`);
  await page.waitForFunction(() => !document.querySelector('bx-agent-changes'), null, { timeout: 8000 });
  const b2 = (applied('ps2')[0] || {}).body || {};
  check(JSON.stringify(b2.items) === '[1,2,3]' && JSON.stringify(b2.signin) === '[1,3]' && JSON.stringify(b2.seen) === JSON.stringify({ 1: { signInId: SID }, 3: { signInId: SID } }),
    `[${width}] applied with line 2 opted out: two lines on the sign-in (${JSON.stringify(b2)})`);
  S.changesets = S.changesets.filter((c) => c.id !== 'ps2');
  await page.unroute('**/api/xbin/agent/signins', list);
  await refresh();
  void close;
}

module.exports = { planChecks };
