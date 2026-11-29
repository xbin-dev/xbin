// hack/ui-harness/passes/agentchrome-rows.js — the agentChrome pass's checks
// of deciding from "Waiting for you" (D266), on its faked delegation
// (agentchrome.js fakeDelegation): for each kind — a tile call, a tile
// agent's start, a new tile, a web page, an MCP tool, a plan — (1) Deny
// (Reject) from the row denies; (2) Allow from the row sends exactly what
// the sheet's Allow sends for the same request; (3) a row that can't show
// all the approval binds has no Allow; (4) the sheet's and the review's ×
// close them, deciding nothing, and a Review all walk moves on; (5) a row's
// Allow answers nothing a moment after the tray shows or the list changes.
// Also: Show all before Allow on a long body, the stop in place of every
// row's Allow, and a 409 {changed} said on its row, nothing decided.

const { shotEl } = require('../lib');

const DOCK = 'bx-agent-dock', TRAY = `${DOCK} bx-agent-needs`, DLG = 'bx-agent-changes';
const row = (id) => `${TRAY} li[data-id="${id}"]`;
const bytes = (s) => Buffer.byteLength(s);
const HARNESSES = [{ id: 'claude', name: 'Claude Code', defaultMode: 'auto', modelsKnown: false, net: 'none', signIn: 'connector',
  modes: [{ id: 'default', name: 'Default', asks: true }, { id: 'auto', name: 'Auto', asks: false }, { id: 'bypassPermissions', name: 'Bypass permissions', asks: false, explicit: true }],
  models: [{ id: '' }, { id: 'sonnet', from: 'connector' }] }];
const BRIEF = 'Goal: export the crawl as CSV.\nDone when: the export test passes.';
const URL1 = 'https://status.example.com/incidents?since=today';

// the requests of each kind, in the shapes xbind files them (docs/protocol/delegation.md): n orders them, oldest first
function fixtures(iso) {
  let n = 0;
  const req = (id, kind, body, x) => ({ id, user: 'admin', agent: 'system/agent', kind, method: 'POST', state: 'pending', created: iso(-90000 + 100 * n++), expires: iso(86000000),
    summary: 'the agent\'s own words', body, bodyShown: true, bodySize: bytes(body), bodySha256: 'ab', ...x });
  const call = (id, body = '{"to":"ana","text":"Lunch at one?"}', x = {}) => req(id, 'call', body, { target: '/api/apps/mail/send', tile: 'apps/mail', contentType: 'application/json',
    preview: { class: 'tile-write', reversible: false, tile: 'apps/mail', owner: 'user:admin', level: 'write', role: 'writer', standing: { call: 'POST to /api/apps/mail/send, whatever it sends', tile: 'EVERY write to apps/mail' } }, ...x });
  const start = (id, s = {}) => req(id, 'session', JSON.stringify({ cwd: 'apps/crawler', kind: 'agent', prompt: BRIEF }), { target: '/api/xbin/term/sessions', tile: 'apps/crawler',
    preview: { class: 'session', tile: 'apps/crawler', session: { tile: 'apps/crawler', provider: 'claude', providerName: 'Claude Code', mode: 'auto', asks: false, model: 'sonnet', net: 'none', api: true,
      signIn: 'connector', prompt: BRIEF, choices: { harnesses: HARNESSES }, from: { harness: 'default', model: 'default', mode: 'default' }, ...s } } });
  const tmpl = (id, body = '{"source":"counter-go","path":"apps/tally"}') => req(id, 'template', body, { target: '/api/xbin/templates/new',
    preview: { class: 'template', reversible: false, create: { template: 'counter-go', path: 'apps/tally', owner: 'user:admin' } } });
  const web = (id, x = {}) => req(id, 'web', JSON.stringify({ url: URL1 }), { target: '/api/xbin/delegate/web/fetch',
    preview: { class: 'web', url: URL1, host: 'status.example.com', orgs: ['sales'], why: 'This conversation holds data of Sales: an address can carry it out, so each page it reads is one you approve', reversible: false, ...x } });
  const mcp = (id, x = {}) => req(id, 'mcp', '{"server":"apps/dice","tool":"wipe","arguments":{"table":"main"}}', { target: '/api/xbin/delegate/mcp/call', tile: 'apps/dice',
    preview: { class: 'mcp', tile: 'apps/dice', server: 'apps/dice', serverName: 'Dice', tool: 'wipe', title: 'Wipe the table', description: 'Clears every die.', readOnly: false,
      arguments: '{\n  "table": "main"\n}', reversible: false, changed: [], standing: { tool: 'wipe on Dice — this tool again' }, ...x } });
  return { call, start, tmpl, web, mcp };
}

async function rowChecks({ page, S, check, refresh, sentTo, armed, text, shot, width, tag, iso, SHEET }) {
  const F = fixtures(iso);
  const L = `[${width}]`;
  const open = async () => { if (!(await page.$(TRAY))) await page.click(`${DOCK} [data-needs]`); await page.waitForSelector(`${TRAY} .hd`); };
  const close = async () => { if (await page.$(TRAY)) await page.click(`${DOCK} [data-needs]`); };
  const acts = (id) => page.$$eval(`${row(id)} .acts button`, (bs) => bs.map((b) => b.textContent.trim())).catch(() => []);
  const gone = (id) => page.waitForFunction((i) => !document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-needs')?.shadowRoot.querySelector(`li[data-id="${i}"]`), id, { timeout: 5000 }).then(() => true, () => false);
  const settle = () => page.waitForTimeout(700); // a row's buttons are armed CHOICES.armMs after they show, and again after the list changed
  const noSheet = () => page.waitForFunction(() => !document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-approve'), null, { timeout: 5000 });
  // the dock shows the next request that waits after a sheet's decision: Escape until none is there
  const dismiss = async () => { for (let i = 0; i < 40 && await page.$(`${SHEET} [role="dialog"]`); i++) { await page.keyboard.press('Escape'); await page.waitForTimeout(80); } await noSheet(); };
  const body = (re) => JSON.stringify((sentTo(re)[0] || {}).body);

  // A: a row Allow; B: its twin, allowed on the sheet; C: one its row can't show whole — denied from its row
  const kinds = [
    ['call', F.call('ca'), F.call('cb'), F.call('cc', '', { bodyBinary: true, bodyShown: false, body: '', bodySize: 9, preview: { class: 'tile-write', tile: 'apps/mail', body: { binary: true, size: 9, sha256: 'ff' } } }), 'Allow once'],
    // (the saved sign-in's line alone is the row's own tick, D267 — agentsigninrows.js: with the trust line it is the sheet's)
    ['start', F.start('sa'), F.start('sb'), F.start('sc', { signInId: 'si_harness01', signInTrust: { tile: 'apps/crawler', basis: 'tb_rows', ownerKind: 'org', owner: 'org:sales', allowed: true } }), 'Start'],
    ['template', F.tmpl('ta'), F.tmpl('tb'), F.tmpl('tc', '{"source":"counter-go","path":"apps/t‮aly"}'), 'Create the tile'],
    ['web', F.web('wa'), F.web('wb'), F.web('wc', { readWeb: true }), 'Read this page'],
    ['mcp', F.mcp('ma'), F.mcp('mb'), F.mcp('mc', { outside: true, host: 'mcp.tracker.example' }), 'Allow once'],
  ];
  const LONG = JSON.stringify({ to: 'ana', lines: Array.from({ length: 16 }, (_, k) => `line ${k + 1} of the note`) }, null, 1);
  S.requests = [...kinds.flatMap(([, a, b, c]) => [a, b, c]), F.call('cl', LONG)];
  const P = { id: 'pr1', user: 'admin', agent: 'system/agent', plan: true, title: 'A plan', state: 'proposed', created: iso(-95000), expires: iso(6 * 86400000),
    items: [{ n: 1, kind: 'grant.add', args: {}, line: 'Give Crawler read access to Orders', before: 'no grant', after: 'read' }] };
  S.changesets = [...S.changesets.filter((c) => c.state !== 'proposed'), P];
  await refresh();
  await open();
  await page.waitForSelector(row('cl'));

  // (3) a row that can't show all the approval binds: Deny (Reject) and Review…, no Allow
  for (const [k, , , c] of kinds) {
    const a = await acts(c.id);
    check(JSON.stringify(a) === '["Deny","Review…"]' && !(await page.$(`${row(c.id)} button[data-send]`)), `${L} ${k}: a row that can't show all it binds — Deny and Review…, no Allow (${a.join(' | ')})`);
  }
  check(JSON.stringify(await acts(P.id)) === '["Reject","Review…"]', `${L} a plan: Reject and Review… — it needs its ticks (${(await acts(P.id)).join(' | ')})`);
  // …and one that shows all of it: Deny on the left, Review…, its kind's own Allow the primary on the right
  for (const [k, a, , , label] of kinds) {
    const got = await acts(a.id), primary = await page.$eval(`${row(a.id)} .acts button:last-child`, (b) => b.classList.contains('primary')).catch(() => false);
    check(JSON.stringify(got) === JSON.stringify(['Deny', 'Review…', label]) && primary, `${L} ${k}: Deny, Review…, ${label} — the primary on the right (${got.join(' | ')})`);
  }
  const callRow = await text(row('ca')), startChips = await page.$$eval(`${row('sa')} [data-chips] .chip`, (cs) => cs.map((c) => c.textContent.trim()));
  check(/POST \/api\/apps\/mail\/send/.test(callRow) && callRow.includes('{"to":"ana","text":"Lunch at one?"}'), `${L} a call's row: its call line and its body, whole (${callRow.slice(0, 120)})`);
  check(JSON.stringify(startChips) === '["Claude Code","model sonnet","mode Auto","acts without asking"]' && /Its model only\. No internet\./.test(await text(row('sa'))) && (await text(row('sa'))).includes('Done when: the export test passes.'),
    `${L} a start's row: the coding agent, model and mode as the sheet preselects them, each a chip; the network; the brief (${startChips.join(' | ')})`);
  check(!(await text(TRAY)).includes('·'), `${L} no "·" in the list`);
  const lay = await page.$eval(row('ca'), (li) => { const t = li.querySelector('.tx').getBoundingClientRect(), a = li.querySelector('.acts').getBoundingClientRect(); return { right: a.left >= t.right - 1, below: a.top >= t.bottom - 1 }; });
  check(width >= 640 ? lay.right : lay.below, `${L} the row's actions: ${width >= 640 ? 'on its line, at its end, on a wide dock' : 'under its text on a narrow one'} (${JSON.stringify(lay)})`);
  check(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), `${L} no horizontal scroll with the rows`);
  await shot(page, `agent-chrome-rows${tag}`, { fullPage: false });
  for (const [k, a] of kinds) await shotEl(page, row(a.id), `agent-chrome-row-${k}${tag}`); // (each kind's row, to look at)
  await shotEl(page, row(P.id), `agent-chrome-row-plan${tag}`); await shotEl(page, row('sc'), `agent-chrome-row-start-signin${tag}`);

  // (5) armed: a click the moment the tray shows, or the moment the list changed under it, allows nothing
  await close(); await open();
  await page.click(`${row('ca')} button[data-send]`, { force: true });
  await page.waitForTimeout(150); // (a negative: nothing may be sent)
  const early = sentTo(/\/ca\/approve$/).length;
  await settle();
  S.requests.push(F.call('x1')); await refresh(); await page.waitForSelector(row('x1'));
  await page.click(`${row('ca')} button[data-send]`, { force: true });
  await page.waitForTimeout(150);
  check(early === 0 && sentTo(/\/ca\/approve$/).length === 0, `${L} a row's Allow answers nothing as the tray shows, nor as the list changes under it`);
  await page.focus(`${row('ca')} button[data-send]`); await settle(); await page.keyboard.press('Enter'); await page.waitForTimeout(150);
  check(sentTo(/\/ca\/approve$/).length === 0, `${L} …and never Enter`);

  // (2) Allow from the row; its twin from the sheet: one body
  for (const [k, a] of kinds) {
    await open(); await settle();
    await page.click(`${row(a.id)} button[data-send]`);
    check(await gone(a.id) && sentTo(new RegExp(`/${a.id}/approve$`)).length === 1, `${L} ${k}: allowed from its row (${body(new RegExp(`/${a.id}/approve$`))})`);
  }
  for (const [k, a, b] of kinds) {
    await open(); await page.click(`${row(b.id)} button[data-act]`);
    await page.waitForSelector(`${SHEET} [role="dialog"]`);
    await armed(['bx-agent-dock', 'bx-agent-approve', 'button[data-allow]']);
    await page.click(`${SHEET} button[data-allow]`);
    await page.waitForFunction((i) => document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-approve')?.request?.id !== i, b.id);
    await dismiss();
    const rb = body(new RegExp(`/${a.id}/approve$`)), sb = body(new RegExp(`/${b.id}/approve$`));
    check(rb === sb && /"knows":\[[^\]]*"seen-text"/.test(rb), `${L} ${k}: the row allows exactly what the sheet allows (${rb}${rb === sb ? '' : ` vs ${sb}`})`);
  }
  // (1) Deny from the row denies; a plan's Reject rejects
  for (const [k, , , c] of kinds) {
    await open(); await settle();
    await page.click(`${row(c.id)} button[data-deny]`);
    check(await gone(c.id) && sentTo(new RegExp(`/${c.id}/deny$`)).length === 1 && sentTo(new RegExp(`/${c.id}/approve$`)).length === 0, `${L} ${k}: Deny from its row denies`);
  }
  await open(); await settle();
  await page.click(`${row(P.id)} button[data-deny]`);
  check(await gone(P.id) && sentTo(/\/changesets\/pr1\/reject$/).length === 1 && sentTo(/\/changesets\/pr1\/approve$/).length === 0, `${L} a plan: Reject from its row rejects it`);

  // a body longer than the row shows: its first lines and Show all; Allow once all of it is on screen
  await open(); await settle();
  check(!(await page.$(`${row('cl')} button[data-send]`)) && !!(await page.$(`${row('cl')} button.primary[data-inline-all]`)), `${L} a long body: Show all first, no Allow`);
  await page.click(`${row('cl')} button[data-inline-all]`);
  await page.waitForSelector(`${row('cl')} button[data-send]`);
  await page.$eval(`${row('cl')} [data-inline-text]`, (e) => { e.scrollTop = e.scrollHeight; });
  await settle();
  await page.click(`${row('cl')} button[data-send]`);
  check(await gone('cl') && body(/\/cl\/approve$/) === JSON.stringify({ grant: 'once', knows: ['seen-text'], seen: { textLen: bytes(LONG) } }), `${L} …after Show all, Allow once with all of it on screen (${body(/\/cl\/approve$/)})`);

  // (4) the sheet's ×: decides nothing, the request waits; in a Review all it moves on
  await open(); await page.click(`${row('x1')} button[data-act]`);
  await page.waitForSelector(`${SHEET} [role="dialog"] [data-close]`);
  const xl = await page.$eval(`${SHEET} [data-close]`, (b) => b.getAttribute('aria-label'));
  await shot(page, `agent-chrome-sheet-close${tag}`, { fullPage: false });
  await page.click(`${SHEET} [data-close]`);
  await noSheet(); await open();
  check(xl === 'Close — decide later' && sentTo(/\/x1\//).length === 0 && !!(await page.$(row('x1'))), `${L} the sheet's × (${xl}) closes it: nothing decided, it still waits`);
  S.requests.push(F.web('x2'), F.mcp('x3')); await refresh();
  await page.waitForSelector(`${TRAY} [data-review-all]`);
  await page.click(`${TRAY} [data-review-all]`);
  const walk = [];
  for (let i = 0; i < 3; i++) {
    await page.waitForSelector(`${SHEET} [data-position]`);
    walk.push(`${await text(`${SHEET} [data-position]`)}:${await page.evaluate(() => document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-approve').request.id)}`);
    await page.click(`${SHEET} [data-close]`);
    await page.waitForFunction((n) => { const s = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-approve'); return !s || s.position !== n; }, walk[i].split(':')[0]);
  }
  await noSheet();
  check(walk.join(' ') === '1 of 3:x1 2 of 3:x2 3 of 3:x3' && sentTo(/\/x[123]\//).length === 0, `${L} in a Review all, × moves on to the next, deciding nothing (${walk.join(' ')})`);
  // …and the review of a plan or admin changes has its × too
  S.changesets.push({ ...P, id: 'pr2', state: 'proposed' }); await refresh();
  await open(); await page.click(`${row('pr2')} button[data-act]`);
  await page.waitForSelector(`${DLG} [role="dialog"] [data-close]`);
  await page.click(`${DLG} [data-close]`);
  await page.waitForFunction(() => !document.querySelector('bx-agent-changes'));
  await open();
  check(sentTo(/\/changesets\/pr2\//).length === 0 && !!(await page.$(row('pr2'))), `${L} the review's × closes it: nothing applied or rejected, it still waits`);

  // stopped: no row offers Allow — why, once, above the list; Deny stays. A row whose Allow xbind refuses so says it too
  S.state.paused = true; S.state.pausedAt = new Date().toISOString(); await refresh();
  await page.waitForSelector(`${TRAY} [data-stopped="paused"]`);
  check(!(await page.$(`${TRAY} button[data-send]`)) && !!(await page.$(`${row('x1')} button[data-deny]`)) && /Can't be allowed now\. Your agent is paused/.test(await text(`${TRAY} [data-stopped]`)),
    `${L} paused: no row offers Allow, the list says why, Deny stays`);
  await shot(page, `agent-chrome-rows-stopped${tag}`, { fullPage: false });
  S.state.paused = false; delete S.state.pausedAt; await refresh();
  await page.waitForSelector(`${row('x1')} button[data-send]`);
  S.refuse = 'workspace-off'; await settle();
  await page.click(`${row('x1')} button[data-send]`);
  await page.waitForSelector(`${TRAY} [data-stopped="workspace-off"]`);
  check(!(await page.$(`${TRAY} button[data-send]`)) && S.requests.find((r) => r.id === 'x1').state === 'pending', `${L} xbind refuses a row's Allow (stopped meanwhile): nothing decided, no Allow on any row, and why`);
  S.refuse = ''; await close();
  // what the row showed changed since (409 {changed, reload}): nothing decided, the list read again, why on the row
  const changed = (route) => (/\/x2\/approve$/.test(new globalThis.URL(route.request().url()).pathname)
    ? route.fulfill({ status: 409, contentType: 'application/json', body: JSON.stringify({ error: 'the network this start shows changed: look again — nothing was decided', changed: 'net', reload: true }) }) : route.fallback());
  await page.context().route('**/api/xbin/delegate/requests/*/approve', changed);
  await open(); await settle();
  await page.click(`${row('x2')} button[data-send]`);
  await page.waitForSelector(`${row('x2')} [data-row-error]`);
  check(/nothing was decided/.test(await text(`${row('x2')} [data-row-error]`)) && S.requests.find((r) => r.id === 'x2').state === 'pending', `${L} a 409 {changed}: said on its row, nothing decided`);
  await page.context().unroute('**/api/xbin/delegate/requests/*/approve', changed);
  await close();
  S.requests = []; S.changesets = S.changesets.filter((c) => !/^pr/.test(c.id)); await refresh();
}

module.exports = { rowChecks };
