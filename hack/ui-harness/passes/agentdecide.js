// hack/ui-harness/passes/agentdecide.js — the owner's two asks after a real
// task (D269), on agentchrome.js's faked delegation (nothing is started):
//
// (a) "in approvals there is no way to tell the agent what to change, there's
//     just deny": beside Deny, "Ask for changes…" opens one field — "What
//     should change?" — and the quiet "Deny and tell my agent", on the
//     sheet, on a row of Waiting for you, and ("Reject and tell my agent")
//     on a plan's review; Enter in the field is a new line and decides
//     nothing; an empty field sends nothing; what is sent is the denial with
//     the words, trimmed; another person's request to an admin has no field.
// (b) "Group approvals would be quite nice": every row that decides has a
//     select box; requests of one conversation in a row share one header,
//     "n from one conversation", with "Select these"; "Select all that can
//     be allowed (n)"; with two or more selected the bar offers "Allow
//     selected (n)" — only where every one selected offers its own Allow —
//     and "Deny selected (n)"; a row whose text needs Show all can't be
//     selected until it was shown whole; the bar's Allow answers nothing a
//     moment after the selection changed, never Enter; it sends, one by
//     one, exactly what each row's own Allow sends; one refused as changed
//     is said by name, the rest decided. A start on the person's sign-in is
//     selected like any other row — by Select all too — and the bar then
//     carries its warning (YOUR SIGN-IN, the count, the sign-in's name, the
//     risk) before its Allow, which accepts it (D268 as amended; six of them
//     on a real saved sign-in: agentsigninrows.js).
// Light, 1280 and 430: decide-*.png.
'use strict';
const { URL, login, closeCtx, checker, log, shot, shotEl } = require('../lib');
const { fakeDelegation } = require('./agentchrome');
const { afterDecision } = require('./agentchrome-settle');

const DOCK = 'bx-agent-dock', TRAY = `${DOCK} bx-agent-needs`, SHEET = `${DOCK} bx-agent-approve`, DLG = 'bx-agent-changes';
const row = (id) => `${TRAY} li[data-id="${id}"]`;
const bytes = (s) => Buffer.byteLength(s);
const NOW = Date.now();
const iso = (ms) => new Date(NOW + ms).toISOString();
const HARNESSES = [{ id: 'claude', name: 'Claude Code', defaultMode: 'auto', modelsKnown: false, net: 'none', signIn: 'connector',
  modes: [{ id: 'default', name: 'Default', asks: true }, { id: 'auto', name: 'Auto', asks: false }], models: [{ id: '' }, { id: 'sonnet', from: 'connector' }] }];
const LONG = Array.from({ length: 14 }, (_, i) => `Step ${i + 1}: do the next part of the export.`).join('\n');
let n = 0;
const req = (id, kind, body, x) => ({ id, user: 'admin', agent: 'system/agent', kind, method: 'POST', state: 'pending', created: iso(-90000 + 100 * n++), expires: iso(86000000),
  summary: 'the agent\'s own words', body, bodyShown: true, bodySize: bytes(body), bodySha256: 'ab', session: 'h-conv1', ...x });
const call = (id, x = {}, p = {}) => req(id, 'call', `{"invoice":"${id}","paid":true}`, { target: `/api/apps/invoices/paid/${id}`, tile: 'apps/invoices', contentType: 'application/json',
  preview: { class: 'tile-write', reversible: false, tile: 'apps/invoices', owner: 'user:admin', level: 'write', role: 'writer', standing: { call: 'this call', tile: 'every write' }, ...p }, ...x });
const start = (id, brief) => req(id, 'session', JSON.stringify({ cwd: 'apps/crawler', kind: 'agent', prompt: brief }), { target: '/api/xbin/term/sessions', tile: 'apps/crawler',
  preview: { class: 'session', tile: 'apps/crawler', session: { tile: 'apps/crawler', provider: 'claude', providerName: 'Claude Code', mode: 'auto', asks: false, model: 'sonnet', net: 'none', api: true,
    signIn: 'connector', signInWithStart: true, prompt: brief, choices: { harnesses: HARNESSES }, from: { harness: 'default', model: 'default', mode: 'default' } } } });
const pickOfIn = (page, sel) => page.$eval(`${sel} input.pick`, (e) => ({ kind: e.dataset.pick, disabled: e.disabled, checked: e.checked })).catch(() => null);
const plan = (id, x = {}) => ({ id, user: 'admin', agent: 'system/agent', title: 'Dice for the assistant', plan: true, state: 'proposed', created: iso(-60000), expires: iso(6 * 86400000),
  items: [{ n: 1, kind: 'tile.create', args: {}, line: 'Create apps/dice from the empty template, owned by you', before: 'no tile', after: 'apps/dice' }], ...x });

async function agentDecide(browser) {
  const { check, done } = checker('agent-decide');
  for (const width of [1280, 430]) {
    const tag = width < 640 ? '-430' : '';
    const L = `[${width}]`;
    const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width, height: 1000 }, colorScheme: 'light' });
    const S = await fakeDelegation(ctx);
    // the person's own sign-ins, as xbind lists them: the start on one names it from here (bx-agent-signin view="name")
    const mine = { available: true, vault: 'open', policy: { enabled: true }, flows: [], harnesses: [{ id: 'claude', name: 'Claude Code', guided: true, keys: [],
      signins: [{ id: 'si_harness01', harness: 'claude', name: 'Personal', kind: 'setup-token', default: true, createdAt: NOW - 86400000 }] }] };
    await ctx.route('**/api/xbin/agent/signins', (route) => (route.request().method() === 'GET' ? route.fulfill({ contentType: 'application/json', body: JSON.stringify(mine) }) : route.fallback()));
    const refresh = () => page.evaluate(() => import('/vendor/agent-chrome-store.js').then((m) => m.agentStore().refresh()));
    const sentTo = (re) => S.sent.filter((c) => re.test(`${c.m} ${c.p}`));
    const body = (re) => JSON.stringify((sentTo(re)[0] || {}).body);
    const text = (sel) => page.textContent(sel).then((t) => (t || '').replace(/\s+/g, ' ').trim()).catch(() => '');
    const armed = (parts) => page.waitForFunction((p) => { const el = p.reduce((x, s) => x && (x.shadowRoot || x).querySelector(s), document); return el && el.getAttribute('aria-disabled') === 'false'; }, parts, { timeout: 5000 });
    const open = async () => { if (!(await page.$(TRAY))) await page.click(`${DOCK} [data-needs]`); await page.waitForSelector(`${TRAY} .hd`); };
    const close = async () => { if (await page.$(TRAY)) await page.click(`${DOCK} [data-needs]`); await page.waitForFunction(() => !document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-needs')); };
    const settle = () => page.waitForTimeout(700); // CHOICES.armMs, and a little
    const gone = (id) => page.waitForFunction((i) => !document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-needs')?.shadowRoot.querySelector(`li[data-id="${i}"]`), id, { timeout: 5000 }).then(() => true, () => false);
    const review = (kind, id) => page.evaluate(([k, i]) => { document.querySelector('bx-agent-dock').review(k, i); }, [kind, id]);
    const pickOf = (id) => pickOfIn(page, row(id));
    const noDot = async (sel, what) => check(!(await text(sel)).includes('·'), `${L} no "·" in ${what}`);
    await page.goto(`${URL}/xbin/agent`);
    await page.waitForSelector(`${DOCK} header`);

    // ---- (a) the sheet: Ask for changes…, the field, Deny and tell my agent ----
    S.requests = [call('n1')]; await refresh();
    await review('request', 'n1');
    await page.waitForSelector(`${SHEET} [data-ask-changes]`);
    check(!(await page.$(`${SHEET} [data-note-box]`)), `${L} the field is closed until asked for`);
    await page.click(`${SHEET} [data-ask-changes]`);
    await page.waitForSelector(`${SHEET} textarea[data-note]`);
    const focused = await page.evaluate(() => document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-approve').shadowRoot.activeElement?.matches('textarea[data-note]'));
    const dis0 = await page.$eval(`${SHEET} button[data-deny-note]`, (b) => b.disabled);
    check(focused && dis0 && /What should change\?/.test(await text(`${SHEET} [data-note-box]`)) && (await text(`${SHEET} button[data-deny-note]`)) === 'Deny and tell my agent',
      `${L} the sheet: "Ask for changes…" opens "What should change?", focus in it; "Deny and tell my agent" waits for words (${dis0})`);
    await page.type(`${SHEET} textarea[data-note]`, 'Use the staging invoices, not these.');
    await page.keyboard.press('Enter');
    await page.waitForTimeout(150); // (a negative)
    check(S.sent.length === 0 && !!(await page.$(`${SHEET} [role="dialog"]`)), `${L} Enter in the field is a new line: nothing is decided`);
    const lay = await page.$eval(`${SHEET} [data-note-box]`, (b) => { const r = b.getBoundingClientRect(); return { w: r.width, ok: r.right <= window.innerWidth + 1 }; });
    check(lay.ok && (await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1)), `${L} the field fits the sheet (${JSON.stringify(lay)})`);
    await noDot(`${SHEET} [data-note-box]`, 'the field'); await noDot(`${SHEET} .foot`, "the sheet's buttons");
    await shot(page, `decide-sheet-note${tag}`, { fullPage: false });
    await page.click(`${SHEET} button[data-deny-note]`);
    await afterDecision(page, S, 'n1');
    check(body(/\/n1\/deny$/) === JSON.stringify({ note: 'Use the staging invoices, not these.' }) && sentTo(/\/n1\/approve$/).length === 0,
      `${L} the denial carries the words, trimmed — nothing allowed (${body(/\/n1\/deny$/)})`);

    // ---- (a) a row: the field under its text, Deny and tell my agent armed like Deny ----
    S.requests = [call('n2')]; await refresh(); await open(); await page.waitForSelector(row('n2'));
    await page.click(`${row('n2')} [data-ask-changes]`);
    await page.waitForSelector(`${row('n2')} textarea[data-note]`);
    await page.type(`${row('n2')} textarea[data-note]`, 'Only invoice n2 once the customer paid.');
    await shotEl(page, row('n2'), `decide-row-note${tag}`);
    const acts = await page.$$eval(`${row('n2')} .acts button`, (bs) => bs.map((b) => b.textContent.trim()));
    check(JSON.stringify(acts) === '["Deny","Ask for changes…","Review…","Allow once"]', `${L} a row: Deny, Ask for changes…, Review…, its Allow (${acts.join(' | ')})`);
    await noDot(row('n2'), 'a row with its field');
    await settle();
    await page.click(`${row('n2')} button[data-deny-note]`);
    check(await gone('n2') && body(/\/n2\/deny$/) === JSON.stringify({ note: 'Only invoice n2 once the customer paid.' }), `${L} denied from its row with the words (${body(/\/n2\/deny$/)})`);
    await close();

    // ---- (a) a plan's review: Reject and tell my agent; another person's request takes no words ----
    S.changesets = [plan('p1'), plan('p2', { from: 'bob', title: 'bob asks' })]; await refresh();
    await review('changeset', 'p1');
    await page.waitForSelector(`${DLG} [data-ask-changes]`);
    await page.click(`${DLG} [data-ask-changes]`);
    await page.waitForSelector(`${DLG} textarea[data-note]`);
    await page.type(`${DLG} textarea[data-note]`, 'No assistant yet: just the dice tile.');
    check((await text(`${DLG} button[data-deny-note]`)) === 'Reject and tell my agent', `${L} a plan's review: "Reject and tell my agent"`);
    await shot(page, `decide-plan-note${tag}`, { fullPage: false });
    await page.click(`${DLG} button[data-deny-note]`);
    await page.waitForFunction(() => !document.querySelector('bx-agent-changes'), null, { timeout: 5000 }).catch(() => {});
    check(body(/\/changesets\/p1\/reject$/) === JSON.stringify({ note: 'No assistant yet: just the dice tile.' }), `${L} rejected with the words (${body(/\/changesets\/p1\/reject$/)})`);
    await review('changeset', 'p2');
    await page.waitForSelector(`${DLG} [data-reject]`);
    check(!(await page.$(`${DLG} [data-ask-changes]`)), `${L} another person's request to an admin: no words for an agent`);
    await page.keyboard.press('Escape');
    S.changesets = []; await refresh();

    // ---- (b) a selection ----
    const s1 = start('s1', 'Goal: one more export.'); s1.session = 'h-conv3'; s1.preview.session.signInId = 'si_harness01';
    S.requests = [call('g1'), call('g2'), call('g3'), start('g4', LONG), call('w1', { session: 'h-conv2' }, { warnings: ['PUBLIC: anyone can read it'] }), s1];
    await refresh(); await open(); await page.waitForSelector(row('s1'));
    // a start that would put the person's sign-in into its session: a box like any other row's (the bar carries the warning)
    const s1a = await pickOf('s1');
    check(s1a && s1a.kind === 'allow' && !s1a.disabled && (await page.$eval(`${row('s1')} input.pick`, (e) => e.dataset.widen)) === undefined, `${L} a start on the person's sign-in: a box like any other row's (${JSON.stringify(s1a)})`);
    const head = await text(`${TRAY} li.grp`);
    check(/^4 from one conversation/.test(head) && /Select these/.test(head) && (await page.$$(`${TRAY} li.grp`)).length === 1, `${L} the four of one conversation share one header (${head})`);
    check((await pickOf('g4')).disabled && (await pickOf('w1')).kind === 'deny' && !(await pickOf('w1')).disabled && (await pickOf('g1')).kind === 'allow',
      `${L} a text that needs Show all can't be selected yet; a row the sheet must decide is selected to deny (${JSON.stringify([await pickOf('g4'), await pickOf('w1')])})`);
    const all = await text(`${TRAY} [data-select-all]`);
    check(all === 'Select all that can be allowed (4)', `${L} "${all}" — the start on the person's sign-in among them`);
    await page.click(`${TRAY} [data-select-all]`);
    await page.waitForSelector(`${TRAY} [data-bar]`);
    const bar0 = await page.$eval(`${TRAY} [data-bar-allow]`, (b) => ({ label: b.textContent.trim(), armed: b.getAttribute('aria-disabled') === 'false' }));
    await page.click(`${TRAY} [data-bar-allow]`, { force: true });
    await page.waitForTimeout(150); // (a negative)
    check((await pickOf('s1')).checked, `${L} "Select all" selects the start on the person's sign-in too`);
    check(bar0.label === 'Allow selected (4)' && !bar0.armed && sentTo(/\/approve$/).length === 0 && (await text(`${TRAY} [data-bar-deny]`)) === 'Deny selected (4)',
      `${L} four selected: the bar's Allow selected (4) and Deny selected (4) — a click the moment it shows sends nothing (${JSON.stringify(bar0)})`);
    // …and the bar says, before its Allow, that one of them runs on the person's sign-in — named from their own list
    await page.waitForFunction(() => { const n = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-needs').shadowRoot.querySelector('[data-bar-signin] bx-agent-signin[view="name"]');
      return n && n.shadowRoot.querySelector('.label')?.dataset.known === 'true'; }, null, { timeout: 5000 }).catch(() => {});
    const warn0 = await text(`${TRAY} [data-bar-signin]`);
    const name0 = await page.evaluate(() => [...document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-needs').shadowRoot.querySelectorAll('[data-bar-signin] bx-agent-signin[view="name"]')]
      .map((n) => n.shadowRoot.textContent.trim()).join(' | '));
    const before = await page.$eval(`${TRAY} [data-bar]`, (b) => { const w = b.querySelector('[data-bar-signin]'), a = b.querySelector('[data-bar-allow]'); return !!w && !!a && (w.compareDocumentPosition(a) & Node.DOCUMENT_POSITION_FOLLOWING) > 0; });
    check(/^YOUR SIGN-IN/.test(warn0) && warn0.includes('1 of these runs on your sign-in') && name0 === 'Personal'
      && warn0.includes('Your workspace agent directs it and reads what it prints, so what it tells the coding agent could expose your sign-in.') && before,
      `${L} the bar's warning, before its Allow: the count, the sign-in's name, the risk (${warn0} / ${name0})`);
    // Show all: the long brief's row can be selected — the bar waits again
    await page.click(`${row('g4')} [data-inline-all]`);
    await page.waitForFunction(() => { const e = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-needs').shadowRoot.querySelector('li[data-id="g4"] input.pick'); return e && !e.disabled; }, null, { timeout: 5000 })
      .then(() => check(true, `${L} shown whole: the long brief's row can be selected`), async () => {
        // its box may still have to be scrolled to its end (a text that doesn't fit its box on this screen)
        await page.$eval(`${row('g4')} pre[data-inline-text]`, (e) => { e.scrollTop = e.scrollHeight; e.dispatchEvent(new Event('scroll')); });
        await page.waitForFunction(() => !document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-needs').shadowRoot.querySelector('li[data-id="g4"] input.pick').disabled, null, { timeout: 5000 });
        check(true, `${L} shown whole and scrolled to its end: the long brief's row can be selected`);
      });
    await page.click(`${row('g4')} input.pick`);
    await page.click(`${row('w1')} input.pick`);
    const why = await text(`${TRAY} [data-bar-why]`);
    check(!(await page.$(`${TRAY} [data-bar-allow]`)) && why === 'One selected is not allowed from the list: Deny, or Review…' && (await text(`${TRAY} [data-bar-deny]`)) === 'Deny selected (6)'
      && !(await page.$(`${TRAY} [data-bar-signin]`)), `${L} with a row its list can't allow: Deny selected (6), why there is no Allow selected — and no sign-in warning, Deny carries none (${why})`);
    await page.$eval(TRAY, (e) => { e.scrollTop = 0; });
    await shot(page, `decide-selection-mixed${tag}`, { fullPage: false });
    await page.click(`${row('w1')} input.pick`);
    check(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), `${L} no horizontal scroll with the bar`);
    await noDot(`${TRAY} [data-bar]`, 'the bar'); await noDot(`${TRAY} li.grp`, "a conversation's header");
    await page.$eval(TRAY, (e) => { e.scrollTop = 0; });
    await armed(['bx-agent-dock', 'bx-agent-needs', 'button[data-bar-allow]']);
    await shot(page, `decide-selection${tag}`, { fullPage: false });
    // what each row's own Allow sends, for the bar to send the same
    const own = await page.evaluate(() => {
      const n = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-needs');
      return import('/vendor/agent-row-words.js').then((RW) => Object.fromEntries(RW.rows(n.store).filter((r) => r.allow).map((r) => [r.id, r.allow.body])));
    });
    // g2 changed since the list showed it: xbind refuses it, nothing decided — the others are
    const changed = (route) => (/\/g2\/approve$/.test(new globalThis.URL(route.request().url()).pathname)
      ? route.fulfill({ status: 409, contentType: 'application/json', body: JSON.stringify({ error: 'the call this showed changed: look again — nothing was decided', changed: 'text', reload: true }) }) : route.fallback());
    await ctx.route('**/api/xbin/delegate/requests/*/approve', changed);
    await armed(['bx-agent-dock', 'bx-agent-needs', 'button[data-bar-allow]']);
    check((await text(`${TRAY} [data-bar-allow]`)) === 'Allow selected (5)' && /1 of these runs on your sign-in/.test(await text(`${TRAY} [data-bar-signin]`)),
      `${L} five selected, all allowed from the list: Allow selected (5), the warning back with its Allow`);
    await page.click(`${TRAY} [data-bar-allow]`);
    await page.waitForSelector(`${TRAY} [data-group-done]`, { timeout: 10000 });
    await ctx.unroute('**/api/xbin/delegate/requests/*/approve', changed);
    const doneText = await text(`${TRAY} [data-group-done]`);
    const sentIds = sentTo(/\/approve$/).map((c) => c.p.split('/')[2]);
    const same = ['g1', 'g3'].every((id) => { const b = (sentTo(new RegExp(`/${id}/approve$`))[0] || {}).body; return b && b.grant === own[id].grant && JSON.stringify(b.knows) === '["seen-text"]' && b.seen.textLen === bytes(S.requests.find((r) => r.id === id).body); });
    const g4b = (sentTo(/\/g4\/approve$/)[0] || {}).body || {}, s1b = (sentTo(/\/s1\/approve$/)[0] || {}).body || {};
    check(JSON.stringify(sentIds) === '["s1","g1","g3","g4"]' && same && g4b.seen && g4b.seen.textLen === bytes(LONG) && g4b.knows.includes('signin-with-start') && S.requests.find((r) => r.id === 'g2').state === 'pending',
      `${L} Allow selected: one ordinary approval each, in the list's order, each what its row's own Allow sends — the long brief with all of it on screen (${JSON.stringify(sentIds)})`);
    const s1want = { ...own.s1, knows: [...new Set([...(own.s1.knows || []), 'seen-text'])], seen: { ...own.s1.seen, textLen: bytes('Goal: one more export.') } }; // (its row's: withSeenText)
    check(JSON.stringify(s1b) === JSON.stringify(s1want) && s1b.knows.includes('signin-with-start') && s1b.seen.signInId === 'si_harness01' && !('signin' in s1b) && !s1b.remember,
      `${L} …the start on the sign-in with its row's own body: the word, the sign-in its row showed, nothing remembered (${JSON.stringify(s1b)})`);
    check(/4 allowed/.test(doneText) && /Not decided: Approve a change to /.test(doneText) && /look again — nothing was decided/.test(doneText) && !doneText.includes('·'),
      `${L} the outcome: what was allowed, and the one refused as changed, by name, in xbind's words (${doneText})`);
    await page.$eval(TRAY, (e) => { e.scrollTop = 0; });
    await shot(page, `decide-selection-done${tag}`, { fullPage: false });
    // Deny selected: the one left and the one only the sheet could allow
    await page.waitForSelector(row('g2'));
    await page.click(`${row('g2')} input.pick`);
    await page.click(`${row('w1')} input.pick`);
    await armed(['bx-agent-dock', 'bx-agent-needs', 'button[data-bar-deny]']);
    await page.keyboard.press('Enter'); // (focus is on w1's box: Enter decides nothing)
    await page.focus(`${TRAY} [data-bar-deny]`); await page.keyboard.press('Enter');
    await page.waitForTimeout(150);
    check(sentTo(/\/deny$/).filter((c) => /g2|w1/.test(c.p)).length === 0, `${L} Enter decides nothing, on the bar either`);
    await page.click(`${TRAY} [data-bar-deny]`);
    check(await gone('g2') && await gone('w1') && sentTo(/\/(g2|w1)\/deny$/).length === 2 && /2 denied/.test(await text(`${TRAY} [data-group-done]`)), `${L} Deny selected (2): each denied, as its row's Deny`);
    await close();

    S.requests = []; await refresh();
    await closeCtx(ctx, page);
    log(`agentDecide ${L}: done`);
  }
  done();
}

module.exports = { agentDecide };
