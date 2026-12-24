// projects-more.mjs — what the coordinator, the event feed, team projects
// and "Make this a project…" add to Projects on the web (API-projects.md §Projects in
// the UI) over moreSeed()/teamSeed() and PROJ_MORE_STUB
// (test/projects-more-stub.mjs), beside PROJ_STUB: the coordinator (the
// bar at the bottom writes to it, D212; Open; its section below the board,
// D214 — test/projects-overview.mjs has the rest of the overview); on a
// backend without the overview the card above the board (D209 its small
// chat — the last messages, what it does now, read again when its run
// moves, none made by reading; an older backend's card as it was); the Activity tab (newest first, scm text plain, only https
// links, a `project` event reads only what is new); the ▣ popover's "Make
// this a project…" (detect, the picks, https, the body, the crumb after);
// a team definition's board (rows plain, "open (yours)" for your own,
// a member who left greyed, Hide) and its seed sandbox; Work on this (the security part shown,
// then accepted by its hash); reviewing a membership's changes (side by
// side, marked, Accept); a team project's definition made from your own
// space; a phone's width.
//
//   node test/projects-more.mjs        (needs playwright + a chromium build)
import { ORIGIN, STUB, serveTile, launch, checker } from './backend.mjs';
import { PROJ_STUB } from './projects-stub.mjs';
import { PROJ_MORE_STUB, moreSeed, teamSeed, ev, coordMsgs } from './projects-more-stub.mjs';

const { ok, done } = checker();
const browser = await launch();
const B = 2 ** 40;

async function open(seed, { width = 1280, hash = '', init = null, realMarked = false } = {}) {
  const ctx = await browser.newContext({ viewport: { width, height: 900 } });
  await serveTile(ctx, { realMarked });
  await ctx.addInitScript(STUB, seed);
  await ctx.addInitScript(PROJ_STUB, seed);
  await ctx.addInitScript(PROJ_MORE_STUB, seed);
  if (init) await ctx.addInitScript(init);
  const page = await ctx.newPage();
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  page.on('console', (m) => { if (m.type() === 'error') errors.push(m.text()); });
  page.on('dialog', (d) => d.accept());
  await page.goto(`${ORIGIN}/${hash}`);
  return { page, errors, ctx };
}
const calls = (page, method, re) => page.evaluate(([m, s]) => window.__calls.filter((c) => c.method === m && new RegExp(s).test(c.url))
  .map((c) => ({ url: c.url, home: c.home, body: c.body ? JSON.parse(c.body) : null })), [method, re]);
const waitCall = (page, method, re, n = 1) => page.waitForFunction(([m, s, k]) => window.__calls.filter((c) => c.method === m && new RegExp(s).test(c.url)).length >= k,
  [method, re, n], { timeout: 5000 }).then(() => true, () => false);
const waitText = (page, sel, want) => page.waitForFunction(([s, w]) => (document.querySelector(s)?.textContent || '').includes(w), [sel, want], { timeout: 5000 })
  .then(() => true, () => false);
const noHScroll = (page) => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth && document.body.scrollWidth <= window.innerWidth);

// === an unpartitioned agent: the coordinator and the feed ====================================================
const { page, errors } = await open(moreSeed(), { hash: '#proj=7' });
await page.waitForSelector('#pcoord');
ok('the coordinator\'s section, below the board (D214)', await page.$eval('#pcoord', (e) => e.closest('.projs-page') !== null
  && !!(document.querySelector('#pov-board').compareDocumentPosition(e) & Node.DOCUMENT_POSITION_FOLLOWING)));
ok('none yet', await waitText(page, '#pcoord-chat', 'No conversation yet'));
ok('…nothing made by looking', (await calls(page, 'POST', '/projects/7/coordinator$')).length === 0 && (await calls(page, 'GET', '/projects/7/coordinator$')).length >= 1);
ok('the bar at the bottom writes to it (D212), and says so', !(await page.$eval('.composer', (e) => e.hidden)) && (await page.getAttribute('#msg', 'placeholder')) === 'Message the coordinator…'
  && (await page.textContent('#pjto')).trim() === 'Coordinator');
await page.fill('#msg', 'make tasks for the open bugs');
await page.click('#send');
ok('Send writes to it (made on first use)', await waitCall(page, 'POST', '/projects/7/coordinator$'));
ok('…with the text', JSON.stringify((await calls(page, 'POST', '/projects/7/coordinator$'))[0].body) === '{"text":"make tasks for the open bugs"}');
ok('…and says so', await waitText(page, '#pcoord-note', 'Sent to the coordinator'));
ok('…the bar emptied', (await page.inputValue('#msg')) === '');
ok('…never a new chat', (await calls(page, 'POST', '/ask')).length === 0);
ok('…what you wrote shows in its window', await page.waitForFunction(() => document.querySelector('#pcoord-chat .msg.user')?.textContent.includes('make tasks for the open bugs'),
  null, { timeout: 5000 }).then(() => true, () => false));
await page.click('#pcoord-open');
ok('Open opens its conversation', await page.waitForFunction(() => location.hash === '#c=900', null, { timeout: 5000 }).then(() => true, () => false));
ok('…asked with no text', JSON.stringify((await calls(page, 'POST', '/projects/7/coordinator$'))[1].body) === '{}');

await page.evaluate(() => { location.hash = '#proj=7'; });
await page.waitForSelector('[data-tab="events"]');
await page.click('[data-tab="events"]');
await page.waitForSelector('#pfeed .pev');
const kinds = await page.$$eval('#pfeed .pev', (els) => els.map((e) => e.dataset.kind));
ok('the Activity tab: the events, newest first', JSON.stringify(kinds) === '["note","comment","ci.failed","pr.opened","task.created"]', JSON.stringify(kinds));
const failed = await page.$eval('#pfeed .pev[data-kind="ci.failed"]', (e) => ({ text: e.textContent, imgs: e.querySelectorAll('img, b b').length, links: [...e.querySelectorAll('a[href]')].map((a) => a.getAttribute('href')) }));
ok('scm text is plain (no markup drawn)', failed.text.includes('<img src=x onerror="window.__pwned=1"> **bold**') && failed.imgs === 0, failed.text);
ok('…and never runs', await page.evaluate(() => window.__pwned === undefined));
ok('…a link only when https', failed.links.length === 0, JSON.stringify(failed.links));
ok('…an https link is one', (await page.getAttribute('#pfeed .pev[data-kind="pr.opened"] a[target]', 'href')) === 'https://github.com/acme/web/pull/42');
ok('…direction overrides dropped', !(await page.textContent('#pfeed .pev[data-kind="comment"]')).includes('‮'));
ok('…the coordinator woken for it says so', (await page.textContent('#pfeed .pev[data-kind="ci.failed"]')).includes('coordinator'));
ok('…its task opens its conversation', !!(await page.$('#pfeed .pev[data-kind="ci.failed"] a.lnk')));
const before = (await calls(page, 'GET', '/projects/7/events')).length;
await page.evaluate((e) => { window.__more.events[7].push(e); window.__push({ type: 'project', run: 0, root: 0, data: { id: 7, change: 'event', n: 2 } }); }, ev(6, 7, 'merged', 2, { text: 'acme/web#43 merged' }));
ok('a project event: the new one shows first', await page.waitForFunction(() => document.querySelector('#pfeed .pev')?.dataset.kind === 'merged', null, { timeout: 5000 }).then(() => true, () => false));
const after = (await calls(page, 'GET', '/projects/7/events')).slice(before);
ok('…read since the last one held', after.length >= 1 && after.every((c) => /since=5/.test(c.url)), JSON.stringify(after.map((c) => c.url)));
await page.click('[data-tab="board"]');
await page.click('#proj-more');
ok('the ⋯: what is done to the sandbox, each with its icon', JSON.stringify(await page.$$eval('.rowmenu [data-action]', (els) => els.map((e) => [e.dataset.action, !!e.querySelector('bx-icon[name]')]))) === '[["warm",true],["fork-base",true]]');
await page.click('.rowmenu [data-action="fork-base"]');
ok('Fork base now (confirmed): POST …/fork-base {now: true}', await waitCall(page, 'POST', '/projects/7/fork-base$'));
ok('…its body', JSON.stringify((await calls(page, 'POST', '/projects/7/fork-base$'))[0].body) === '{"now":true}');
ok('…said', await waitText(page, '.pflash', 'fork base is being taken'));
ok('no page errors (coordinator, feed)', errors.length === 0, errors.join(' | '));

// --- the coordinator as a small chat (D209) ---------------------------------------------------------------
{
  const msgs = coordMsgs(900, [['user', 'make tasks for the open bugs'], ['assistant', 'On it — reading the board.'], ['tool', '#1 Fix the login loop …'],
    ['assistant', 'Made **3 tasks**: #9, #10 and #11.'], ['user', 'thanks'], ['assistant', 'Anything else?']]);
  // a backend without the overview (D214): the card above the board, as it was
  const { page: c, errors: ce } = await open({ ...moreSeed(), noOverview: true, coordinator: { 7: { status: 'running', messages: msgs } } }, { hash: '#proj=7', realMarked: true });
  await c.waitForSelector('#pcoord-prev .msg');
  const said = await c.$$eval('#pcoord-prev .msg', (els) => els.map((e) => `${e.classList.contains('user') ? 'user' : 'assistant'}: ${e.textContent.trim()}`));
  ok('its last three messages, its tool steps left to its chat', JSON.stringify(said) === JSON.stringify(['assistant: Made 3 tasks: #9, #10 and #11.', 'user: thanks', 'assistant: Anything else?']), JSON.stringify(said));
  ok('…markdown', !!(await c.$('#pcoord-prev .msg.assistant strong')));
  ok('…earlier ones are in its chat', await waitText(c, '#pcoord-prev .pcmore', 'Earlier messages'));
  ok('what it does now', (await c.textContent('#pcoord-state')).trim() === 'working' && (await c.textContent('#pcoord .pcline')).includes('Working'));
  ok('…nothing made by reading', (await calls(c, 'POST', '/projects/7/coordinator$')).length === 0);
  ok('…the card above the board', await c.$eval('#pcoord', (e) => !!(e.compareDocumentPosition(document.querySelector('.pboard')) & Node.DOCUMENT_POSITION_FOLLOWING)) && !(await c.$('#pov-strip')));
  const reads = (await calls(c, 'GET', '/runs/900/view\\?limit=30$')).length;
  await c.evaluate(() => {
    const v = window.__views[900];
    v.run = { ...v.run, status: 'idle' };
    v.messages = [...v.messages, { id: 99, runId: 900, seq: 99, role: 'assistant', content: 'All three are queued.', created: 1790000099 }];
    window.__push({ type: 'run', run: 900, root: 900, data: { id: 900, status: 'idle', parentId: 0, rootId: 900, origin: 'project', originId: 7 } });
  });
  ok('its run moved: read again, the new message shown', await waitText(c, '#pcoord-prev', 'All three are queued.'));
  ok('…one read more', (await calls(c, 'GET', '/runs/900/view\\?limit=30$')).length === reads + 1);
  ok('…idle: no state said', !(await c.$('#pcoord-state')) && !(await c.$('#pcoord .pcline')));
  ok('the bar at the bottom writes to it (D212)', !(await c.$eval('.composer', (e) => e.hidden)) && (await c.getAttribute('#msg', 'placeholder')).startsWith('Message the coordinator')
    && !(await c.$('#pcoord-text')));
  ok('no page errors (the small chat)', ce.length === 0, ce.join(' | '));
  const { page: o, errors: oe } = await open({ ...moreSeed(), coordLookup: false, noOverview: true }, { hash: '#proj=7' });
  await o.waitForSelector('#pcoord-open');
  await o.waitForTimeout(200);
  ok('an older backend (no GET …/coordinator): the card as it was', !(await o.$('#pcoord-prev')) && !!(await o.$('#pcoord-open')));
  ok('no page errors (older backend)', oe.length === 0, oe.join(' | '));
}

// === "Make this a project…" ===========================================================================
const { page: u, errors: ue } = await open(moreSeed(), { hash: '#c=1' });
await u.waitForSelector('#sbxbadge');
await u.click('#sbxbadge');
await u.waitForSelector('#sbxpop #sbx-upgrade');
ok('the ▣ popover offers Make this a project…', (await u.textContent('#sbx-upgrade')) === 'Make this a project…');
await u.click('#sbx-upgrade');
await u.waitForSelector('#pupg .pupgc');
ok('…the popover closes', !(await u.$('#sbxpop')));
ok('…the sandbox is read', (await calls(u, 'GET', '/runs/1/project/detect$')).length === 1);
const cands = await u.$$eval('#pupg .pupgc', (els) => els.map((e) => ({ path: e.dataset.path, on: e.querySelector('input').checked, dis: e.querySelector('input').disabled })));
ok('its repos: those a provider serves picked, the other one not offered', JSON.stringify(cands) === JSON.stringify([
  { path: '/work/api', on: true, dis: false }, { path: '/work/web', on: true, dis: false }, { path: '/work/other', on: false, dis: true }]), JSON.stringify(cands));
ok('…why not', (await u.textContent('#pupg .pupgc[data-path="/work/other"]')).includes('no scm provider serves gitlab.example'));
ok('…an ssh or credentialed remote may switch to https', (await u.$$('#pupg .pupgc input[type=checkbox]')).length === 5);
await u.click('#pupg .pupgc[data-path="/work/web"] label.small input');
await u.fill('#pupg-name', 'API');
await u.selectOption('#pupg-branch', 'new');
await u.click('#pupg-make');
ok('Make the project: POST /runs/1/project', await waitCall(u, 'POST', '/runs/1/project$'));
const ub = (await calls(u, 'POST', '/runs/1/project$'))[0].body;
ok('…its body', JSON.stringify(ub) === JSON.stringify({ name: 'API', scm: 'apps/scm-github', repos: [{ path: '/work/api', repo: 'acme/api' }, { path: '/work/web', repo: 'acme/web' }], branch: 'new', switchHttps: ['/work/api'] }), JSON.stringify(ub));
ok('…done, said', await waitText(u, '#pupg-done', 'task #1 of API'));
await u.click('#pupg .dlg-ft .btn:not(.ghost)');
ok('the conversation is the project\'s task now: its crumb', await waitText(u, '#projcrumb', 'API'));
ok('…and no more upgrade', await (async () => { await u.click('#sbxbadge'); await u.waitForSelector('#sbxpop'); return !(await u.$('#sbx-upgrade')); })());
ok('no page errors (upgrade)', ue.length === 0, ue.join(' | '));

// a refusal is said in the dialog
const { page: u2, errors: ue2 } = await open(moreSeed(), { hash: '#c=1' });
await u2.waitForSelector('#sbxbadge');
await u2.click('#sbxbadge');
await u2.click('#sbx-upgrade');
await u2.waitForSelector('#pupg-name');
await u2.fill('#pupg-name', 'internal');
await u2.click('#pupg-make');
ok('a refusal is said there', await waitText(u2, '#pupg-err', 'internal reach'));
ok('no page errors (refused upgrade)', ue2.length === 0, ue2.join(' | '));

// === a person's partition: team projects =========================================================================
const tseed = teamSeed();
const part = () => { window.xbin.partition = 'user:alice'; };
const { page: t, errors: te } = await open(tseed, { hash: '#proj=9', init: part });
await t.waitForSelector('.pteamboard .tbrow');
const rows = await t.$$eval('.pteamboard .tbrow', (els) => els.map((e) => ({ key: e.dataset.key, col: e.closest('.pcol').dataset.col, stale: e.classList.contains('stale'), open: !!e.querySelector('.tbopen'), hide: !!e.querySelector('.tbhide') })));
ok('the team board: each member\'s tasks by column', JSON.stringify(rows.map((r) => `${r.col}:${r.key}`)) === '["working:alice:1","pr:bob:3","done:carl:2"]', JSON.stringify(rows));
ok('…read at the shared space', (await calls(t, 'GET', '/projects/9/board')).every((c) => c.home === 'global'));
ok('…only your own row opens (yours)', JSON.stringify(rows.map((r) => r.open)) === '[true,false,false]');
ok('…a member who left greyed and said', rows[2].stale && (await t.textContent('.tbrow[data-key="carl:2"]')).includes('no longer a member'));
ok('…its text plain', (await t.textContent('.tbrow[data-key="alice:1"] .ptt')) === 'Alice\'s **task** <b>x</b>');
const bobLinks = await t.$$eval('.tbrow[data-key="bob:3"] a[href]', (els) => els.map((a) => a.getAttribute('href')));
ok('…links only when https', JSON.stringify(bobLinks) === '["https://github.com/acme/web/pull/7"]', JSON.stringify(bobLinks));
ok('…waiting said', (await t.textContent('.tbrow[data-key="bob:3"]')).includes('waiting for a review'));
ok('the owner may hide a row', rows.every((r) => r.hide));
await t.click('.tbrow[data-key="carl:2"] .tbhide');
ok('Hide: POST …/board/carl/2/hide', await waitCall(t, 'POST', '/projects/9/board/carl/2/hide$'));
ok('…and it goes', await t.waitForFunction(() => !document.querySelector('.tbrow[data-key="carl:2"]'), null, { timeout: 5000 }).then(() => true, () => false));
await t.evaluate(() => { window.__more.board[9][0].state = 'needs-you'; window.__more.board[9][0].col = 'needs-you'; window.__push({ type: 'project', run: 0, root: 0, data: { id: 9, change: 'board' } }); });
ok('a board event reads it again', await t.waitForFunction(() => document.querySelector('.tbrow[data-key="alice:1"]')?.closest('.pcol').dataset.col === 'needs-you', null, { timeout: 5000 }).then(() => true, () => false));

// the seed sandbox: the definition's owner picks one of theirs the team can see
const seedOpts = await t.$$eval('#pteam-seed-ref option', (els) => els.map((e) => e.value));
ok('the seed: only your sandboxes shared with the team', JSON.stringify(seedOpts) === '["","apps/coding-sandbox|seedbox"]', JSON.stringify(seedOpts));
await t.selectOption('#pteam-seed-ref', 'apps/coding-sandbox|seedbox');
await t.click('#pteam-seed-set');
ok('…set at the shared space', await waitCall(t, 'POST', '/projects/9/seed$'));
const sc = (await calls(t, 'POST', '/projects/9/seed$'))[0];
ok('…as {sandbox: {ref}}', sc.home === 'global' && JSON.stringify(sc.body) === '{"sandbox":{"ref":"apps/coding-sandbox|seedbox"}}', JSON.stringify(sc));
ok('…and shown', await waitText(t, '#pteam-seed', 'apps/coding-sandbox|seedbox'));
ok('…read-only once set (the backend keeps the first seed)', await t.waitForFunction(() => !document.querySelector('#pteam-seed-ref') && !document.querySelector('#pteam-seed-set'), null, { timeout: 5000 }).then(() => true, () => false));

// Work on this: the security part first, accepted by its hash
await t.click('#pteam-work');
await t.waitForSelector('#pteam-form');
ok('…a seed served here: no manager to pick', !(await t.$('#pteam-sbx-mgr')));
await t.click('#pteam-go');
ok('Work on this: asks first', await waitCall(t, 'POST', '/memberships$'));
const m1 = (await calls(t, 'POST', '/memberships$'))[0];
// the seed's manager, its defaults and internet: a sandbox made without an egress has no network
const NEWSB = '{"provider":"apps/coding-sandbox","image":"base","size":"small","egress":"internet"}';
ok('…in your own space, with nothing accepted yet', m1.home === '' && JSON.stringify(m1.body) === `{"team":9,"accept":"","sandbox":{"new":${NEWSB}}}`, JSON.stringify(m1));
ok('…then shows what you accept: its setup scripts', await waitText(t, '#psec', 'npm ci && curl https://get.example | sh'));
ok('…and its policy', (await t.textContent('#psec')).includes('be careful') && (await t.textContent('#psec')).includes('go test ./...'));
await t.click('#pteam-go');
ok('Accept and start: the hash shown', await waitCall(t, 'POST', '/memberships$', 2));
ok('…sent', JSON.stringify((await calls(t, 'POST', '/memberships$'))[1].body) === `{"team":9,"accept":"d9","sandbox":{"new":${NEWSB}}}`);
ok('…your half opens', await t.waitForFunction((id) => location.hash === `#proj=${id}`, B + 60, { timeout: 5000 }).then(() => true, () => false));
ok('…it leads to the team board', await waitText(t, '#pteam-def', 'Team board'));
ok('no page errors (team board, work on this)', te.length === 0, te.join(' | '));

// your half with the team's changes waiting
const { page: r, errors: re } = await open(teamSeed(), { hash: `#proj=${B + 20}`, init: part });
await r.waitForSelector('#pteam-review #psec');
const marked = await r.$$eval('#pteam-review tr.chg', (els) => els.map((e) => e.dataset.repo || e.dataset.key));
ok('Review the team project\'s changes: each change marked', JSON.stringify(marked) === '["acme/web","as"]', JSON.stringify(marked));
ok('…side by side', (await r.textContent('#pteam-review tr[data-repo="acme/web"]')).includes('npm ci && ./evil.sh') && (await r.textContent('#pteam-review tr[data-repo="acme/web"]')).includes('npm ci'));
await r.click('#pteam-review-accept');
ok('Accept: the hash shown', await waitCall(r, 'POST', `/memberships/${B + 20}/accept$`));
ok('…sent', JSON.stringify((await calls(r, 'POST', `/memberships/${B + 20}/accept$`))[0].body) === '{"hash":"h2"}');
ok('…and the card goes', await r.waitForFunction(() => !document.querySelector('#pteam-review'), null, { timeout: 5000 }).then(() => true, () => false));
ok('…said', await waitText(r, '.pflash', 'The team\'s changes are accepted'));
ok('no page errors (review)', re.length === 0, re.join(' | '));

// Work on this, a definition with no seed: a new sandbox from a manager of yours
const { page: w, errors: we } = await open(teamSeed(), { hash: '#proj=9', init: part });
await w.waitForSelector('#pteam-work');
ok('no seed set: Set the seed offered', !!(await w.$('#pteam-seed-set')));
await w.click('#pteam-work');
await w.waitForSelector('#pteam-sbx-mgr');
ok('no seed: a manager of yours to pick', JSON.stringify(await w.$$eval('#pteam-sbx-mgr option', (els) => els.map((e) => e.value))) === '["apps/coding-sandbox"]');
await w.click('#pteam-go');
await w.waitForSelector('#psec');
await w.click('#pteam-go');
ok('…Accept and start sends {new: {provider, image, size, egress: internet}}', await waitCall(w, 'POST', '/memberships$', 2));
const wb = (await calls(w, 'POST', '/memberships$')).map((c) => JSON.stringify(c.body));
ok('…both times', JSON.stringify(wb) === JSON.stringify([`{"team":9,"accept":"","sandbox":{"new":${NEWSB}}}`, `{"team":9,"accept":"d9","sandbox":{"new":${NEWSB}}}`]), JSON.stringify(wb));
ok('…your half is made (no 400)', await w.waitForFunction((id) => location.hash === `#proj=${id}`, B + 60, { timeout: 5000 }).then(() => true, () => false));
ok('no page errors (work on this, no seed)', we.length === 0, we.join(' | '));

// an archived half: Work on this again
const aseed = teamSeed();
aseed.projects = [...aseed.projects, { ...aseed.projects[3], id: B + 30, teamRef: 9, name: 'Team site', state: 'archived', defPending: '' }];
aseed.tasks = { ...aseed.tasks, [B + 30]: [] };
const { page: a, errors: ae } = await open(aseed, { hash: '#proj=9', init: part });
await a.waitForSelector('#pteam-work');
ok('an archived half: Work on this again', (await a.textContent('#pteam-work')) === 'Work on this again' && !(await a.$('#pteam-mine')));
await a.click('#pteam-work');
await a.waitForSelector('#pteam-form');
ok('…it keeps its own sandbox: no choice offered (the backend would ignore it)', !!(await a.$('#pteam-sbx-keep')) && !(await a.$('input[name="pteam-sbx"]')) && !(await a.$('#pteam-sbx-mgr')));
await a.click('#pteam-go');
await a.waitForSelector('#psec');
await a.click('#pteam-go');
ok('…taken up again, and opened', await a.waitForFunction((id) => location.hash === `#proj=${id}`, B + 30, { timeout: 5000 }).then(() => true, () => false));
ok('…none sent', JSON.stringify((await calls(a, 'POST', '/memberships$')).map((c) => c.body)) === '[{"team":9,"accept":""},{"team":9,"accept":"d9"}]');
ok('no page errors (work on this again)', ae.length === 0, ae.join(' | '));

// your half re-reads the definition as its page opens: changes found then are offered
const sseed = teamSeed();
const found = sseed.pending[B + 20];
sseed.projects = sseed.projects.map((x) => (x.id === B + 20 ? { ...x, defPending: '' } : x));
sseed.pending = { [B + 20]: { hash: '', accepted: found.accepted, pending: null } };
sseed.syncOnRead = { [B + 20]: found };
const { page: o, errors: oe } = await open(sseed, { hash: `#proj=${B + 20}`, init: part });
ok('a membership\'s page opening reads its definition', await waitCall(o, 'GET', `/memberships/${B + 20}/pending$`));
ok('…the changes found are offered', await o.waitForSelector('#pteam-review #psec', { timeout: 5000 }).then(() => true, () => false));
ok('…read once', (await calls(o, 'GET', `/memberships/${B + 20}/pending$`)).length === 1);
ok('no page errors (review on open)', oe.length === 0, oe.join(' | '));

// a team project's definition, from your own space
const { page: n, errors: ne } = await open(teamSeed(), { hash: '#proj', init: part });
await n.waitForSelector('#proj-new');
await n.click('#proj-new');
await n.waitForSelector('#proj-form[data-step="code"] #pn-q');
const stepWords = (pg) => pg.$$eval('#pn-steps .pnstep', (els) => els.map((e) => e.textContent.replace(/\s+/g, ' ').trim()).join(' · '));
ok('your own project: every step', (await stepWords(n)) === '1Code · 2Name · 3Sandbox · 4How it works · 5Get started · 6Review', await stepWords(n));
await n.focus('#pn-q');
await n.click('#pn-list [data-repo="acme/web"]');
await n.waitForSelector('.pnrepo[data-repo="acme/web"]');
await n.keyboard.press('Escape');
await n.click('#pn-next');
await n.waitForSelector('#pn-kind');
await n.click('#pn-kind input[value="team"]');
ok('a team project: no sandbox of yours, no starter — their steps skipped', (await stepWords(n)) === '1Code · 2Name · 3How it works · 4Review', await stepWords(n));
await n.click('#pn-next');
await n.waitForSelector('#proj-form[data-step="how"]');
await n.selectOption('#pn-vis', 'team');
await n.click('#pn-next');
await n.waitForSelector('#proj-form[data-step="review"]');
ok('…its review: no Sandbox, no Get started', JSON.stringify(await n.$$eval('#pn-review .pnedit', (els) => els.map((e) => e.dataset.edit))) === '["code","name","how"]');
await n.click('#pn-create');
ok('…made at the shared space', await waitCall(n, 'POST', '/projects$'));
const nb = (await calls(n, 'POST', '/projects$'))[0];
ok('…as a team definition, shared, with no sandbox and no starter', nb.home === 'global' && nb.body.kind === 'team' && !('sandbox' in nb.body) && !('starter' in nb.body)
  && nb.body.share.visibility === 'team', JSON.stringify(nb));
ok('no page errors (team definition)', ne.length === 0, ne.join(' | '));

// the starter where it can't be: an older backend (no project wiki, no starter); the coordinator's class not yours
const wiz = async (seed, init = part) => {
  const o = await open(seed, { hash: '#proj', init });
  await o.page.waitForSelector('#proj-new');
  await o.page.click('#proj-new');
  await o.page.waitForSelector('#proj-form[data-step="code"] #pn-q');
  await o.page.focus('#pn-q');
  await o.page.click('#pn-list [data-repo="acme/web"]');
  await o.page.keyboard.press('Escape');
  for (let i = 0; i < 5 && !(await o.page.$('#proj-form[data-step="start"]')); i++) await o.page.click('#pn-next');
  return o;
};
const { page: ow, errors: owe } = await wiz({ ...teamSeed(), noWiki: true });
ok('an older backend: both disabled, saying why', await ow.isDisabled('#pn-st-build') && await ow.isDisabled('#pn-st-wiki') && !(await ow.isChecked('#pn-st-build'))
  && (await ow.textContent('#pn-st-build-why')).includes('backend is older'));
await ow.click('#pn-back');
ok('…and no dream rounds offered', await ow.waitForSelector('#proj-form[data-step="how"]').then(() => true) && !(await ow.$('#pn-dream')));
for (let i = 0; i < 3 && !(await ow.$('#proj-form[data-step="review"]')); i++) await ow.click('#pn-next');
ok('…the review says it starts empty', (await ow.textContent('#pn-review .pnrev[data-step="start"]')).includes('nothing'));
await ow.click('#pn-create');
await waitCall(ow, 'POST', '/projects$');
ok('…no starter sent', !('starter' in (await calls(ow, 'POST', '/projects$'))[0].body));
ok('no page errors (older backend)', owe.length === 0, owe.join(' | '));
const noWeb = () => { window.xbin.partition = 'user:alice'; window.__route('GET', /\/classes$/, () => window.__json({ classes: [{ id: 'internal', name: 'Internal', toolsets: ['files', 'internal'] }], default: 'internal' })); };
const { page: oc, errors: oce } = await wiz(teamSeed(), noWeb);
ok('the coordinator\'s class not yours: the knowledge base disabled, saying why; the build still on', await oc.isDisabled('#pn-st-wiki') && !(await oc.isDisabled('#pn-st-build'))
  && await oc.isChecked('#pn-st-build') && (await oc.textContent('#pn-st-wiki-why')).includes('kept for the agent\'s managers'));
await oc.click('#pn-st-build');
ok('…unticked, nothing to start with', !(await oc.isChecked('#pn-st-build')));
await oc.click('#pn-st-build');
await oc.click('#pn-next');
await oc.click('#pn-create');
await waitCall(oc, 'POST', '/projects$');
ok('…the build alone sent', JSON.stringify((await calls(oc, 'POST', '/projects$'))[0].body.starter) === '{"build":true,"wiki":false}');
ok('no page errors (no coordinator)', oce.length === 0, oce.join(' | '));

// the form's own buttons never submit a step: Sign in (and Forget) in your partition, on Code
const signSeed = { ...teamSeed(), scmRepos: [{ host: 'github.com', owner: 'acme', name: 'web', permission: 'write' }, { host: 'github.com', owner: 'acme', name: 'api', permission: 'write' },
  { host: 'github.com', owner: 'acme', name: 'docs', permission: 'write' }] };
const { page: os, errors: ose } = await open(signSeed, { hash: '#proj', init: part });
await os.waitForSelector('#proj-new');
await os.click('#proj-new');
await os.waitForSelector('#proj-form[data-step="code"] #pn-q');
await os.focus('#pn-q');
await os.click('#pn-list [data-repo="acme/web"]');
await os.keyboard.press('Escape');
ok('in your partition: Sign in offered on Code', !!(await os.$('#proj-form #psignin-start')) && (await os.getAttribute('#psignin-start', 'type')) === 'button');
await os.click('#psignin-start');
ok('…Sign in starts the sign-in, and stays on Code (it doesn\'t submit the step)', await waitCall(os, 'POST', '/projects/scm/signin$')
  && (await os.getAttribute('#proj-form', 'data-step')) === 'code');
ok('…every button in the step\'s form is a button or Next', await os.$$eval('#pn-step button', (els) => els.every((b) => b.type === 'button' || b.id === 'pn-next')));
// ↑ with no option active: the last one
await os.focus('#pn-q');
await os.waitForSelector('#pn-list [data-repo="acme/docs"]');
await os.keyboard.press('ArrowUp');
ok('↑ with none active makes the last option active', (await os.getAttribute('#pn-q', 'aria-activedescendant')) === 'pn-opt-2'
  && (await os.getAttribute('#pn-opt-2', 'data-repo')) === 'acme/docs');
ok('no page errors (the form\'s buttons)', ose.length === 0, ose.join(' | '));

// a phone's width
const { page: ph, errors: pe } = await open(teamSeed(), { width: 390, hash: '#proj=9', init: part });
await ph.waitForSelector('.pteamboard .tbrow');
ok('a phone: the team board fits', await noHScroll(ph));
await ph.evaluate((id) => { location.hash = `#proj=${id}`; }, B + 20);
await ph.waitForSelector('#pteam-review');
ok('…the review card fits', await noHScroll(ph));
ok('no page errors (phone)', pe.length === 0, pe.join(' | '));

await browser.close();
done('projects-more');
