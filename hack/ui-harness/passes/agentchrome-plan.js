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
// what xbind made of it; (importChecks, D291, D294) an imported tile's lines
// — every one ticked, the import's and the follow's CODE: a note, not a
// warning — Apply naming the five newer kinds, what xbind made of each, the
// imported tile handed to the shell. And (planSigninChecks, D268 as amended: "accepting
// 6 times is not great") a plan of starts on the person's saved sign-in:
// each line warned — YOUR SIGN-IN, its fact, the sign-in's name, the risk —
// with no tick of its own, all ticked; the footer says "3 of the ticked
// lines run on your sign-in" beside Apply; Apply answers no click the
// moment it shows and never Enter; one Apply sends every line in signin
// with the sign-in each showed (seen); a refusal as changed applies
// nothing, says why and waits again; one line opted out — the footer says
// 2, Apply waits again — leaves it out; a line that asks for trust starts
// unticked with its trust tick. And (planPickChecks, D280) the person's pick
// of a binding's provider: Change… only on xbind's pickable line, at the end
// of its After row; the list — the proposed tile marked, each row's marks
// separate words; a pick re-describes the line, says "Changed by you — your
// agent proposed …" and makes Apply wait again; a warned pick unticks the
// line, a blocked one can't be ticked; Use the proposed one; a refusal as
// changed describes the pick again; Apply sends {picks}; the results show
// the line as applied. And (createdChecks, D281, in the shell) a tile the
// person's Apply created is on the screen once the review closes — on a
// Tiled screen and at 390 px — never one applied elsewhere, never twice.
// Screenshots: out/agent-plan-*.png (both widths; run it in both themes).

const review = (page, id) => page.evaluate((i) => { document.querySelector('bx-agent-dock').review('changeset', i); }, id);
// what an Apply names as the kinds it draws for what they are (D246, D248, D291): the wire, written out
const KNOWS = JSON.stringify(['access.set', 'builtin.update', 'tile.import', 'import.update', 'import.settings', 'import.attach', 'import.detach', 'tile.disable', 'tile.delete', 'screen.new', 'screen.layout', 'screen.set', 'notes', 'tiles']); // 'notes': the review shows a line's notes (D294; an apply of a line that carries them needs it); 'tiles': every tile of a start on several (D441)

const BRIEF = 'Goal: an MCP tool roll_dice.\nDone when: tools/list names it.\nLeave alone: the manifest\'s provides.';
const start = (asks) => ({ tile: 'apps/dice', provider: 'codex', providerName: 'Codex', mode: asks ? 'default' : 'full-auto', asks, net: 'none', api: true, prompt: BRIEF });
const plan = (id, iso, o = {}) => ({ id, user: 'admin', agent: 'system/agent', plan: true, session: 'h1', title: 'A dice tool and an assistant <b>NOW</b>', state: 'proposed', created: iso(-60000), expires: iso(6 * 86400000), items: [
  { n: 1, kind: 'tile.create', args: { template: 'starter', path: 'apps/dice' }, line: 'Create the tile apps/dice from the template Starter (starter) — yours', before: { tile: null }, after: { tile: 'apps/dice' }, beforeText: 'nothing at apps/dice', afterText: 'a new tile, yours',
    effects: ['it starts with nothing bound'], why: 'The tool', undoByHand: 'xbin doesn\'t delete tiles: deleting apps/dice is yours to do, from the tile\'s own menu' },
  { n: 2, kind: 'tile.create', args: { template: 'agent', path: 'apps/assistant' }, line: 'Create the tile apps/assistant from the template AI Agent (agent) — yours', beforeText: 'nothing at apps/assistant', afterText: 'a new tile, yours', before: {}, after: {}, why: 'The assistant' },
  { n: 3, kind: 'binding.set', args: { component: 'apps/assistant', slot: 'llm', provider: 'xbin:llm' }, line: "Bind apps/assistant's llm to xbin:llm", admin: true, deferred: true, needs: [2], before: { binding: [] }, after: { binding: [{ provider: 'xbin:llm' }] }, beforeText: 'not bound', afterText: "the workspace's LLM connector (xbin:llm)",
    warnings: ["SPEND: apps/assistant's calls to the LLM connector spend the workspace's LLM quota"], why: 'A model' },
  { n: 4, kind: 'binding.set', args: { component: 'apps/assistant', slot: 'mcp', provider: 'apps/dice' }, line: "Bind apps/assistant's mcp to apps/dice", deferred: true, needs: [1, 2], before: { binding: [] }, after: { binding: [{ provider: 'apps/dice' }] }, beforeText: 'not bound', afterText: 'apps/dice', why: 'The tool' },
  { n: 5, kind: 'agent.start', args: { tile: 'apps/dice' }, line: 'Start a tile agent in apps/dice — Codex, in its mode "default"', deferred: true, needs: [1], start: start(true),
    effects: ['It asks you before it edits a file or runs a command: its questions and permission requests come to you, never to your workspace agent.'], why: 'A coding agent builds it' },
], ...o });

async function planChecks({ page, S, check, refresh, sentTo, armed, text, shot, width, tag, iso, DLG }) {
  const ticks = () => page.$$eval(`${DLG} .item`, (els) => els.map((e) => `${e.dataset.n}${e.querySelector('input') && e.querySelector('input').checked ? '+' : '-'}`).join(' '));
  const names = (n) => page.$$eval(`${DLG} .item[data-n="${n}"] .pic :is(.el, [data-slot])`, (els) => els.map((e) => e.dataset.name || e.textContent.trim()).join(' '));
  const said = (n) => page.getAttribute(`${DLG} .item[data-n="${n}"] .pic`, 'data-said');
  const tip = (n, sel) => page.getAttribute(`${DLG} .item[data-n="${n}"] ${sel}`, 'data-tip');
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
  check(/xbin: plan/i.test(dl) && /Your agent proposes 5 changes/.test(dl) && /<b>NOW<\/b>/.test(dl) && !/\[object Object\]/.test(dl) && !/Before|After|not bound/.test(dl)
    && (await names('4')) === 'apps/assistant mcp apps/dice' && (await said('4')) === "Bind apps/assistant's mcp to apps/dice",
    `[${width}] a plan's review: xbin's bar and heading, the agent's title quoted as text, a binding as its tile, its slot and what it is bound to — each once`);
  check((await ticks()) === '1+ 2+ 3- 4+ 5+' && !(await page.$eval(`${DLG} .item[data-n="3"] input`, (e) => e.disabled)) && (await page.getAttribute(`${DLG} .item[data-n="3"]`, 'data-line')) === 'ok'
    && !(await page.$(`${DLG} [data-optin]`)) && !/Let my agent propose admin changes/.test(dl),
  `[${width}] the person's own lines start ticked; the admin's starts unticked and is theirs to tick — the review asks for no switch (${await ticks()})`);
  check((await tip('3', '[data-admin]')) === 'An admin change, applied as you' && (await text(`${DLG} .item[data-n="3"] [data-admin]`)) === 'admin' && (await text(`${DLG} .item[data-n="3"] [data-needs]`)) === 'needs2'
    && /Checked again once that exists/.test(await tip('3', '[data-needs]')) && !(await page.$(`${DLG} .item[data-n="1"] [data-needs]`)),
  `[${width}] the admin's line says whose rights apply it, on its mark; a line says what it needs, once — on the line that hangs on the other`);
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
    && /^Applied$/.test(await text(`${DLG} [data-closing]`)),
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
    { n: 2, kind: 'tile.frobnicate', args: {}, line: 'Frobnicate the tile apps/old' }] });
  await refresh();
  await review(page, 'pl2');
  await page.waitForSelector(`${DLG} [role="dialog"][data-view="review"] .item[data-n="2"]`);
  const hid = await page.$$eval(`${DLG} .item[data-n="1"] .hid`, (els) => els.map((e) => e.textContent).join(' '));
  const tone = await page.$eval(`${DLG} .item[data-n="1"] [data-row="mode"] .tag`, (e) => e.className);
  check((await ticks()) === '1+ 2-' && /acts without asking/i.test(await text(`${DLG} .item[data-n="1"] [data-row="mode"]`)) && !(await page.$(`${DLG} .item[data-n="1"] [data-warning]`)) && !/\bbad\b/.test(tone) && hid === '⟨U+202E⟩ ⟨U+202C⟩',
    `[${width}] a mode that doesn't ask: an ordinary line, ticked, its mode a fact (D251); the brief's hidden characters are escapes (${hid}; ${tone})`);
  check((await page.getAttribute(`${DLG} .item[data-n="2"]`, 'data-line')) === 'unknown' && await page.$eval(`${DLG} .item[data-n="2"] input`, (e) => e.disabled) && /out of date: reload it to review this/.test(await text(`${DLG} .item[data-n="2"] [data-why]`))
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
    && (await text(`${DLG} .item[data-n="1"] .vb`)) === 'Update' && (await names('1')) === 'apps/gw v1 v2' && (await text(`${DLG} .item[data-n="2"] [data-warning="SCAFFOLD"]`)) === 'changes what everyone here sees'
    && /conflicts with changes made here, so nothing is written: it is filed as a proposal on tiles\/apidocs, which the tile's coding agent applies there/.test(bu) && (await tip('1', '[data-admin]')) === 'An admin change, applied as you',
  `[${width}] a builtin's update: an admin's line, unticked; a scaffold page's warned; xbind's verdict in the line (${await ticks()})`);
  await shot(page, `agent-plan-builtin${tag}`, { fullPage: false });
  await page.check(`${DLG} .item[data-n="1"] input`); await page.check(`${DLG} .item[data-n="2"] input`);
  await armed(['bx-agent-changes', 'button[data-apply]']);
  await page.click(`${DLG} button[data-apply]`);
  await page.waitForSelector(`${DLG} [role="dialog"][data-view="results"]`);
  check(/Updated apps\/gw: 1 file, keeping its own changes\./.test(await text(`${DLG} .item[data-n="1"]`))
    && /filed there as change proposal #3 instead/.test(await text(`${DLG} .item[data-n="2"]`))
    && JSON.stringify(sentTo(/pl6\/approve$/).map((c) => c.body.knows)) === `[${KNOWS}]`,
  `[${width}] applied: what xbind made of each — updated, or filed as a proposal on its tile — and the apply named the kind it shows`);
  await shot(page, `agent-plan-builtin-results${tag}`, { fullPage: false });
  if (await page.$(`${DLG} button[data-done]`)) await page.click(`${DLG} button[data-done]`);
  await page.waitForFunction(() => !document.querySelector('bx-agent-changes'), null, { timeout: 6000 });
  S.changesets = S.changesets.filter((c) => c.id !== 'pl6');
  await importChecks({ page, S, check, refresh, sentTo, armed, text, shot, width, tag, iso, DLG, ticks });

  // ---- a person who is no admin: "needs an admin", and Ask an admin once what it needs is applied ----
  S.state.adminChanges = false; S.state.canAdminChanges = false;
  const mine = plan('pl3', iso);
  mine.items[2] = { n: 3, kind: 'binding.set', args: { component: 'apps/assistant', slot: 'llm', provider: 'xbin:llm' }, line: "Bind apps/assistant's llm to xbin:llm", admin: true, needsAdmin: true, needs: [2], why: 'A model' };
  S.changesets.push(mine);
  await refresh();
  await review(page, 'pl3');
  await page.waitForSelector(`${DLG} [role="dialog"][data-view="review"] [data-ask]`);
  const na = await text(`${DLG} .item[data-n="3"]`);
  check((await ticks()) === '1+ 2+ 3- 4+ 5+' && await page.$eval(`${DLG} .item[data-n="3"] input`, (e) => e.disabled) && /needs an admin/.test(na) && (await tip('3', '[data-admin]')) === 'Takes an admin’s rights' && !/Before|SPEND|spends/.test(na),
    `[${width}] a line that needs an admin: marked, not tickable, xbind's sentence and nothing of the state behind it (${await ticks()})`);
  check(/1 line needs an admin\./.test(await text(`${DLG} [data-ask]`)) && /Apply line 2 first/.test(await text(`${DLG} [data-ask]`)) && !(await page.$(`${DLG} [data-ask-admin]`)), `[${width}] asking waits for the line it needs: "${await text(`${DLG} [data-ask]`)}"`);
  await shot(page, `agent-plan-needs-admin${tag}`, { fullPage: false });
  await armed(['bx-agent-changes', 'button[data-apply]']);
  await page.click(`${DLG} button[data-apply]`);
  await page.waitForSelector(`${DLG} [role="dialog"][data-view="results"] [data-ask-admin]`);
  check(/1 line not applied: it needs an admin\./.test(await text(`${DLG} [data-asked]`)) && (await page.$$eval(`${DLG} .item [data-result]`, (els) => els.map((e) => e.dataset.result).join(' '))) === 'applied applied  applied applied',
    `[${width}] the rest applied with no sign-in step; the line that needs an admin waits (${await text(`${DLG} [data-asked]`)})`);
  await armed(['bx-agent-changes', 'button[data-ask-admin]']);
  await page.click(`${DLG} button[data-ask-admin]`);
  await page.waitForFunction(() => /sent to an admin/.test(document.querySelector('bx-agent-changes').shadowRoot.querySelector('.item[data-n="3"]').textContent));
  check(sentTo(/POST \/changesets\/pl3\/ask$/).length === 1 && /1 line sent to the workspace's admins/.test(await text(`${DLG} [data-asked]`)) && !(await page.$(`${DLG} [data-ask-admin]`)), `[${width}] Ask an admin: one request, and the line says it was sent`);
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
  check(/xbin: request from bob/i.test(fr) && /bob asks for 1 admin change/.test(fr) && /Their agent's title, not checked by xbin/i.test(fr) && /bob asks for 1 admin change/.test(row) && (await ticks()) === '1-'
    && !(await page.$(`${DLG} [data-stopped]`)) && (await text(`${DLG} [data-reject]`)) === 'Decline',
  `[${width}] a request from another person: who asks, their agent's words quoted, a warned line unticked, Decline (${row})`);
  await shot(page, `agent-plan-request${tag}`, { fullPage: false });
  await close();
  S.changesets = S.changesets.filter((c) => !/^pl/.test(c.id));
  S.state.paused = false; S.state.adminChanges = admin0; S.state.canAdminChanges = true;
  await refresh();
  await planSigninChecks({ page, S, check, refresh, sentTo, armed, text, shot, width, tag, iso, DLG, ticks, close });
  await planPickChecks({ page, S, check, refresh, sentTo, armed, text, shot, width, tag, iso, DLG, ticks, close });
}

// ---- imported tiles (D291): the five kinds as xbind words them (docs/protocol/delegation.md §Change sets) ----
const importPlan = (id, iso) => ({ ...plan(id, iso), title: 'A calendar from GitHub', items: [
  { n: 1, kind: 'tile.import', args: { source: 'github.com/acme/tiles/calendar' }, line: "Import the tile apps/calendar from github.com/acme/tiles/calendar — it follows the repository's version tags, or its default branch when it has none",
    before: { tile: null }, after: { tile: 'apps/calendar' }, beforeText: 'nothing at apps/calendar', afterText: 'a new tile, yours', why: 'You asked for a calendar',
    notes: ["CODE: it runs that repository's code, and its later versions as they are published"],
    applyOut: { path: 'apps/calendar', pendingGrants: [{ from: 'apps/calendar', target: 'apps/contacts', role: 'reader' }] } },
  { n: 2, kind: 'import.update', args: { tile: 'apps/crm' }, line: 'Update apps/crm to v1.3.0', before: { version: 'v1.2.0' }, after: { version: 'v1.3.0' }, beforeText: 'runs v1.2.0', afterText: 'runs v1.3.0',
    why: 'It fixes the export', applyOut: { tile: 'apps/crm', deploy: 12, version: 'v1.3.0' } },
  { n: 3, kind: 'import.settings', args: { tile: 'apps/crm', mode: 'notify' }, line: 'apps/crm: tell me about updates instead of installing them', why: 'You want to look at each one first',
    applyOut: { tile: 'apps/crm' } },
  { n: 4, kind: 'import.attach', args: { tile: 'apps/notes', source: 'github.com/acme/mono/tiles/notes' }, line: "apps/notes follows github.com/acme/mono/tiles/notes from now on: main runs that repository's code, and updates with it",
    before: { import: null }, after: { import: { source: 'github.com/acme/mono/tiles/notes' } }, beforeText: 'runs its own code', afterText: "runs the code of github.com/acme/mono/tiles/notes: follows the repository's version tags, or its default branch when it has none",
    why: 'Its code lives in the monorepo now', notes: ["CODE: it runs that repository's code, and its later versions as they are published"], applyOut: { tile: 'apps/notes', deploy: 7 } },
  { n: 5, kind: 'import.detach', args: { tile: 'apps/wiki' }, line: 'apps/wiki stops following github.com/acme/wiki; it keeps running v2.0.0', before: { follows: 'github.com/acme/wiki' }, after: { follows: null },
    beforeText: 'follows github.com/acme/wiki, runs v2.0.0', afterText: 'an ordinary tile, runs v2.0.0', why: 'You keep it as it is', applyOut: { tile: 'apps/wiki' } }] });

// every line starts ticked (D294, "one click is sacred"): an import's and a follow's CODE: is a note on the line, not a warning;
// Apply names the seven newer kinds; applied, what xbind made of each, and the imported tile handed to the shell as a created one
// (D281)
async function importChecks({ page, S, check, refresh, sentTo, armed, text, shot, width, tag, iso, DLG, ticks }) {
  const L1 = `${DLG} .item[data-n="1"]`;
  S.changesets.push(importPlan('pl7', iso));
  await refresh();
  await review(page, 'pl7');
  await page.waitForSelector(`${DLG} [role="dialog"][data-view="review"] .item[data-n="5"]`);
  const tags = await page.$$eval(`${DLG} .item .vb`, (els) => els.map((e) => e.textContent.trim()).join(' '));
  const icon = await page.$eval(`${L1} [data-note] bx-icon`, (e) => e.getAttribute('name')).catch(() => '');
  const l1 = await text(L1);
  check((await ticks()) === '1+ 2+ 3+ 4+ 5+' && (await page.getAttribute(L1, 'data-line')) === 'ok' && !(await page.$eval(`${L1} input`, (e) => e.disabled)) && tags === 'Import Update Updates Follow Stop following'
    && (await page.getAttribute(`${L1} [data-note]`, 'data-note')) === 'CODE' && !(await page.$(`${DLG} .item [data-warning]`)) && icon === 'code' && l1.includes("it runs that repository's code, and its later versions as they are published")
    && !/Before|After/.test(l1) && !l1.includes('·'),
  `[${width}] every line ticked; an import's and a follow's CODE: a note on the line, not a warning (${await ticks()}; ${tags}; ${icon})`);
  await page.$eval(L1, (e) => e.scrollIntoView({ block: 'start' }));
  await shot(page, `agent-plan-import${tag}`, { fullPage: false });
  // the dock hands what an Apply here created to the shell (bx-agent-created): listened for on this page, which has no shell
  await page.evaluate(() => { window.importMade = []; window.addEventListener('bx-agent-created', (e) => window.importMade.push(...e.detail.tiles)); });
  await armed(['bx-agent-changes', 'button[data-apply]']); // nothing to tick: Apply is the one click
  await page.click(`${DLG} button[data-apply]`);
  await page.waitForSelector(`${DLG} [role="dialog"][data-view="results"]`);
  const said = await page.$$eval(`${DLG} .item`, (els) => els.map((e) => e.textContent.replace(/\s+/g, ' ')));
  const sent = JSON.stringify(sentTo(/pl7\/approve$/).map((c) => [c.body.items, c.body.knows]));
  check(said[0].includes('Imported as apps/calendar. It asks for apps/contacts as reader, which waits for an approval.')
    && said[1].includes('Installing v1.3.0 in apps/crm (deploy 12): live once it is healthy') && said[2].includes('Changed how apps/crm is updated.')
    && said[3].includes('apps/notes follows the repository now, whose version is deploying (deploy 7)')
    && said[4].includes('apps/wiki stopped following its repository and keeps its version') && sent === `[[[1,2,3,4,5],${KNOWS}]]`,
  `[${width}] applied: what xbind made of each, and the apply named the seven newer kinds (${sent})`);
  await shot(page, `agent-plan-import-results${tag}`, { fullPage: false });
  await page.waitForFunction(() => !document.querySelector('bx-agent-changes'), null, { timeout: 6000 }).catch(async () => { await page.click(`${DLG} button[data-done]`); });
  const made = await page.evaluate(() => window.importMade);
  check(JSON.stringify(made) === '["apps/calendar"]', `[${width}] the review closed itself and handed the imported tile to the shell, as a created one (${JSON.stringify(made)})`);
  S.changesets = S.changesets.filter((c) => c.id !== 'pl7');
}

// ---- the person's pick of a binding's provider (D280) ----
const bind =(to, o = {}) => ({ n: 4, kind: 'binding.set', args: { component: 'apps/assistant', slot: 'mcp', provider: to }, line: `Bind apps/assistant's mcp to ${to}`, deferred: true, needs: [1, 2], pickable: true,
  before: { binding: [] }, after: { binding: [{ provider: to }] }, beforeText: 'not bound', afterText: to, effects: ['apps/assistant\'s backend restarts'], why: 'The tool', ...o });
const pickPlan = (id, iso) => {
  const p = plan(id, iso);
  p.items[3] = bind('apps/dice');
  p.pickFake = { 4: { proposed: 'apps/dice',
    choices: [{ provider: 'apps/dice', line: "Bind apps/assistant's mcp to apps/dice" }, { provider: 'apps/dice2', line: "Bind apps/assistant's mcp to apps/dice2" },
      { provider: 'apps/pw', line: "Bind apps/assistant's mcp to apps/pw", admin: true }, { provider: 'apps/multi', line: "Bind apps/assistant's mcp to apps/multi", blocked: 'apps/multi provides several http services (a, b): a slot that is still to be declared can be bound ahead only to a tile that provides one' }],
    items: { 'apps/dice2': bind('apps/dice2'), 'apps/pw': bind('apps/pw', { admin: true, warnings: ['apps/pw holds xbin: whatever its API does with that, apps/assistant can now ask it to do'] }),
      'apps/multi': bind('apps/multi', { blocked: 'apps/multi provides several http services (a, b): a slot that is still to be declared can be bound ahead only to a tile that provides one', admin: true }) } } };
  return p;
};

async function planPickChecks({ page, S, check, refresh, sentTo, armed, text, shot, width, tag, iso, DLG, ticks }) {
  const ariaApply = () => page.$eval(`${DLG} button[data-apply]`, (b) => b.getAttribute('aria-disabled'));
  const L4 = `${DLG} .item[data-n="4"]`;
  const pickTo = async (to) => {
    if (!(await page.$(`${L4} .picklist`))) await page.click(`${L4} [data-pick-change]`);
    await page.waitForSelector(`${L4} .picklist [data-pick="${to}"]`);
    await page.click(`${L4} .picklist [data-pick="${to}"]`);
    await page.waitForFunction((t) => { const it = document.querySelector('bx-agent-changes').shadowRoot.querySelector('.item[data-n="4"]'); return it && !it.querySelector('.picklist') && it.querySelector('.pic').dataset.said.endsWith(t); }, to);
  };
  S.state.canAdminChanges = true;
  S.changesets.push(pickPlan('pk1', iso));
  await refresh();
  await review(page, 'pk1');
  await page.waitForSelector(`${DLG} [role="dialog"][data-view="review"] ${'.item[data-n="4"]'} .pic [data-pick-change]`);
  const where = await page.$$eval(`${DLG} [data-pick-change]`, (bs) => bs.map((b) => b.closest('.item').dataset.n + (b === b.closest('.pic').lastElementChild ? 'E' : '')).join(' '));
  check(where === '4E' && (await text(`${L4} [data-pick-change]`)) === 'Change…', `[${width}] Change… only on xbind's pickable binding, at the end of its line (${where})`);
  // the list: the proposed tile first and marked, each row with xbind's sentence; marks are separate words
  await armed(['bx-agent-changes', 'button[data-apply]']);
  await page.click(`${L4} [data-pick-change]`);
  await page.waitForSelector(`${L4} .picklist [data-pick="apps/multi"]`);
  const rows = await page.$$eval(`${L4} .picklist [data-pick]`, (bs) => bs.map((b) => [b.dataset.pick, [...b.querySelectorAll('[data-mark]')].map((m) => m.textContent.trim()).join('|'), b.getAttribute('aria-pressed')]));
  const listText = await text(`${L4} .picklist`);
  check(JSON.stringify(rows) === JSON.stringify([['apps/dice', 'proposed', 'true'], ['apps/dice2', '', 'false'], ['apps/pw', 'admin', 'false'], ['apps/multi', 'can’t be applied', 'false']])
    && /Bind it to another tile instead/.test(listText) && !/Bind apps/.test(listText) && (await page.getAttribute(`${L4} .picklist [data-pick="apps/dice2"] .pk`, 'data-tip')) === "Bind apps/assistant's mcp to apps/dice2" && !listText.includes('·'),
  `[${width}] the list: the proposed one marked, each tile an element, xbind's line behind it, its marks apart (${JSON.stringify(rows)})`);
  await shot(page, `agent-plan-pick${tag}`, { fullPage: false });
  await page.keyboard.press('Escape');
  check(!(await page.$(`${L4} .picklist`)) && !!(await page.$('bx-agent-changes')), `[${width}] Escape closes the list first, not the review`);
  // a pick: xbind's line for it in place, said as the person's change; Apply waits again; the tick stays
  await pickTo('apps/dice2');
  const p1 = await text(`${L4}`), a1 = await ariaApply();
  check((await page.getAttribute(`${L4} [data-after] .el`, 'data-name')) === 'apps/dice2' && /dice2/.test(p1) && (await text(`${L4} [data-picked]`)) === 'Changed by you: your agent proposed apps/diceUse the proposed one' && a1 === 'true' && (await ticks()) === '1+ 2+ 3- 4+ 5+',
    `[${width}] a pick: the line as xbind describes it, "Changed by you: your agent proposed apps/dice", Apply waits again, the tick stays (${a1}; ${await ticks()})`);
  // a warned pick unticks the line; a blocked one can't be ticked; Use the proposed one puts the agent's line back
  await pickTo('apps/pw');
  check((await ticks()) === '1+ 2+ 3- 4- 5+' && !!(await page.$(`${L4} [data-warning]`)), `[${width}] a pick with a warning: unticked, the warning shown (${await ticks()})`);
  await pickTo('apps/multi');
  check(await page.$eval(`${L4} input`, (e) => e.disabled) && !!(await page.$(`${L4} [data-blocked]`)), `[${width}] a pick xbind blocks: can't be ticked, its reason shown`);
  await page.click(`${L4} [data-pick-undo]`);
  await page.waitForFunction(() => !document.querySelector('bx-agent-changes').shadowRoot.querySelector('.item[data-n="4"] [data-picked]'));
  check(/to apps\/dice$/.test(await page.getAttribute(`${L4} .pic`, 'data-said')) && !(await page.$eval(`${L4} input`, (e) => e.disabled)), `[${width}] Use the proposed one: the agent's line again, tickable`);
  await page.check(`${L4} input`);
  await pickTo('apps/dice2');
  // refused as changed (the tile changed since): nothing applied, the pick described again, Apply waits again
  const described = () => sentTo(/POST \/changesets\/pk1\/describe$/).length;
  const d0 = described();
  S.changesets.find((c) => c.id === 'pk1').pickStale = [4];
  await armed(['bx-agent-changes', 'button[data-apply]']);
  await page.click(`${DLG} button[data-apply]`);
  await page.waitForSelector(`${DLG} .banner.bad[role="alert"]`);
  check(/not as your review showed it with the tile you picked/.test(await text(`${DLG} .banner.bad`)) && described() === d0 + 1 && (await ariaApply()) === 'true' && (await ticks()) === '1+ 2+ 3- 4+ 5+',
    `[${width}] a pick refused as changed: nothing applied, described again, Apply waits again`);
  await armed(['bx-agent-changes', 'button[data-apply]']);
  await page.click(`${DLG} button[data-apply]`);
  await page.waitForSelector(`${DLG} [role="dialog"][data-view="results"]`);
  const sent = sentTo(/^POST \/changesets\/pk1\/approve$/).map((c) => c.body).pop() || {};
  check(JSON.stringify(sent.picks) === JSON.stringify({ 4: { provider: 'apps/dice2', pin: 'pin:apps/dice2' } }) && JSON.stringify(sent.items) === '[1,2,4,5]',
    `[${width}] Apply sends the pick with the line (${JSON.stringify(sent)})`);
  check(/to apps\/dice2/.test(await page.getAttribute(`${L4} .pic`, 'data-said')) && (await text(`${L4} [data-picked]`)) === 'Changed by you: your agent proposed apps/dice' && !(await page.$(`${L4} [data-pick-change]`)),
    `[${width}] the results: the line as applied, and that the person changed it`);
  await shot(page, `agent-plan-picked${tag}`, { fullPage: false });
  await page.waitForFunction(() => !document.querySelector('bx-agent-changes'), null, { timeout: 6000 }).catch(async () => { await page.click(`${DLG} button[data-done]`); });
  S.changesets = S.changesets.filter((c) => c.id !== 'pk1');
  await refresh();
}

// ---- a tile the person's own Apply created opens on the screen (D281), in the shell ----
async function createdChecks(browser, check, { width, iso, fakeDelegation, lib }) {
  const { URL, login, openShell, usePersonalScreen, sh, waitFor } = lib;
  const tag = `[created ${width}]`;
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width, height: 860 } });
  try {
    const S = await fakeDelegation(ctx);
    await openShell(page);
    await usePersonalScreen(page);
    const comps = ((await (await ctx.request.get(`${URL}/api/xbin/components`)).json()) || []).filter((c) => /^apps\/[a-z0-9-]+$/.test(c.path) && !c.offloaded && !c.hidden).map((c) => c.path).sort();
    const [made, there, other] = comps;
    if (!other) { check(false, `${tag} three tiles of the seed to stand for the created ones (${comps.join(', ')})`); return; }
    if (width > 640) await sh(page, (t) => t.addScreen('tiled'));
    await sh(page, (t, a) => { for (const o of [...t.openTiles]) t.closeTile(o.path); t.openTile(a); return t.flushSave(); }, there);
    const tile = (p) => ({ kind: 'tile.create', args: {}, line: `Create the tile ${p} from the template Starter (starter) — yours`, before: { tile: null }, after: { tile: p }, beforeText: `nothing at ${p}`, afterText: 'a new tile, yours', applyOut: { path: p } });
    S.changesets.push({ ...plan('pc1', iso), title: 'Two tiles', items: [{ n: 1, ...tile(made) }, { n: 2, ...tile(there) }] });
    S.changesets.push({ ...plan('pc2', iso), title: 'Applied elsewhere', state: 'applied', items: [{ n: 1, ...tile(other), result: 'applied', out: { path: other } }] });
    await page.click('bx-shell button.chip.agent');
    await page.waitForSelector('bx-shell bx-agent-dock[open] header');
    const dock = () => page.evaluate(() => !!document.querySelector('bx-shell').shadowRoot.querySelector('bx-agent-dock[open]'));
    // applied in another page: its results opened here and closed open nothing
    await page.evaluate(() => document.querySelector('bx-shell').shadowRoot.querySelector('bx-agent-dock').review('changeset', 'pc2'));
    await page.waitForSelector('bx-agent-changes [role="dialog"][data-view="results"] button[data-done]');
    await page.click('bx-agent-changes button[data-done]');
    await page.waitForFunction(() => !document.querySelector('bx-agent-changes'));
    await page.waitForTimeout(800); // (a negative)
    check(!(await sh(page, (t, a) => t.isOpen(a), other)), `${tag} a plan applied elsewhere opens nothing when its results are closed here`);
    // the person's own Apply here: the tile it created is on the screen once the review has closed — the one already there stays once
    await page.evaluate(() => document.querySelector('bx-shell').shadowRoot.querySelector('bx-agent-dock').review('changeset', 'pc1'));
    await page.waitForSelector('bx-agent-changes [role="dialog"][data-view="review"] .item[data-n="2"]');
    await page.waitForFunction(() => document.querySelector('bx-agent-changes').shadowRoot.querySelector('button[data-apply]')?.getAttribute('aria-disabled') === 'false', null, { timeout: 5000 });
    check(!(await sh(page, (t, a) => t.isOpen(a), made)), `${tag} nothing opens before Apply`);
    await page.click('bx-agent-changes button[data-apply]');
    await page.waitForSelector('bx-agent-changes [role="dialog"][data-view="results"] [data-closing]');
    check(!(await sh(page, (t, a) => t.isOpen(a), made)), `${tag} …nor while the results show`);
    await page.waitForFunction(() => !document.querySelector('bx-agent-changes'), null, { timeout: 6000 });
    await waitFor(page, (t, a) => t.isOpen(a), made, { timeout: 15000, label: 'the created tile on the screen' }).catch(() => {});
    await page.waitForTimeout(400);
    const st = await sh(page, (t, a) => ({ open: t.openTiles.map((o) => o.path), tiled: t.screenMode, tiling: JSON.stringify(t.tiling ? t.tiling() : null),
      active: !!t.query(`.card[data-path="${a.made}"]`)?.classList.contains('active') }), { made });
    const once = (p) => st.open.filter((x) => x === p).length === 1;
    check(once(made) && once(there) && !st.open.includes(other) && st.active && (width < 640 || (st.tiled === 'tiled' && st.tiling.includes(made))) && (await dock()),
      `${tag} the created tile is on the screen — in front${width > 640 ? ', placed by Tiled' : ''} — the one already there once, the dock as it was (${JSON.stringify(st)})`);
  } finally {
    await ctx.close();
  }
}

const SID = 'si_planrows01';
const RISK = 'Your workspace agent directs it and reads what it prints: that could expose your sign-in.'; // (offerWords)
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

// the faked delegation's side of a pick (agentchrome.js fakeDelegation): a set's pickFake {n: {proposed, choices, items: {provider: item}}}
function pickRoute(route, json, c, what, req, body) {
  if (what === 'choices') {
    const n = Number(new globalThis.URL(req.url()).searchParams.get('n')), pc = (c.pickFake || {})[n];
    return pc ? json(route, { n, proposed: pc.proposed, choices: pc.choices }) : json(route, { error: `line ${n} takes no pick` }, 400);
  }
  const pc = (c.pickFake || {})[body.n], it = pc && pc.items[body.provider];
  return it ? json(route, { n: body.n, provider: body.provider, item: { ...it, n: body.n }, pin: `pin:${body.provider}` }) : json(route, { error: 'not one of the line\'s choices' }, 400);
}
// …and at Apply: a pick whose pin isn't the line's now (pickStale: once) refuses the whole Apply, as xbind does → the 409's body;
// else each chosen picked line is rewritten as applied (picked, proposed) → null
function pickApply(c, body) {
  const picks = Object.entries(body.picks || {});
  const stale = picks.filter(([n, p]) => !((c.pickFake || {})[n] || { items: {} }).items[p.provider] || p.pin !== `pin:${p.provider}` || (c.pickStale || []).includes(Number(n))).map(([n]) => Number(n));
  if (stale.length) { c.pickStale = []; return { error: `line ${stale.join(', ')} is not as your review showed it with the tile you picked: nothing was applied — look at it again`, changed: stale }; }
  for (const [n, p] of picks) { const it = c.items[n - 1]; if (body.items.includes(Number(n))) Object.assign(it, c.pickFake[n].items[p.provider], { n: Number(n), picked: true, proposed: it.args }); }
  return null;
}

module.exports = { planChecks, createdChecks, pickRoute, pickApply };
