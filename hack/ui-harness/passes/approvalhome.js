// hack/ui-harness/passes/approvalhome.js — a workspace agent's start's
// Home line on xbin's approval sheet (D255; docs/protocol/delegation.md
// "The Home line"), drawn in a browser: on apps/leads — the Sales org's,
// which dev1 and sales1 can change, so not only the person's — the start
// would run on a fresh home, and the sheet asks it as a line of its own.
// The question is xbind's own for the seeded tile (GET
// /agent/signins/home?tile=apps/leads, under HARNESS_ISOLATE=1; without
// sandboxes the same facts, written out); the delegation around it is
// agentchrome.js's fake (fakeDelegation), so nothing is started.
//
// It checks: (a) the Home row — the tile's facts, each its own labelled row
// with its values as chips, no "·"; (b) "Use a fresh home here" is
// preselected and laid out as a choice (its radio beside the words); (c)
// "Trust this tile" sits in a warned box — its radio and label first, as
// the fresh choice's, xbind's risk words under the label — unticked,
// and is not the script's or an early click's to pick — the person's own
// click, once armed, picks it; (d) Allow sends what was picked (home:
// "fresh", or "trust" with what was shown). Dark and light, 1400 and 430
// wide: approval-home-<fresh|trust>-<theme>-<width>.png.
const { URL, OUT, login, closeCtx, checker, log } = require('../lib');
const { fakeDelegation } = require('./agentchrome');

const TILE = 'apps/leads';
const DOCK = 'bx-agent-dock';
const SHEET = `${DOCK} bx-agent-approve`;
const ROW = `${SHEET} [data-row="home"]`;
const NOW = Date.now();
const iso = (ms) => new Date(NOW + ms).toISOString();
// the facts of the seeded tile, as xbind words them (used where the workspace runs without sandboxes: nothing is asked there)
const LEADS = { tile: TILE, name: 'Leads', basis: 'tb2_harness-leads', ownerKind: 'org', owner: 'sales', ownerName: 'Sales', editors: ['dev1', 'sales1'], allowed: true };

const startReq = (id, trust) => ({ id, user: 'admin', agent: 'system/agent', kind: 'session', method: 'POST', target: '/api/xbin/term/sessions', tile: TILE,
  body: JSON.stringify({ cwd: TILE, kind: 'agent', prompt: 'Tidy the README.' }), bodyShown: 60, bodySize: 60, summary: 'I will tidy the README', state: 'pending',
  created: iso(-60000), expires: iso(86340000),
  preview: { class: 'session', tile: TILE, session: { tile: TILE, provider: 'fake', providerName: 'Fake agent', mode: 'default', asks: true, net: 'none', api: true,
    prompt: 'Tidy the README.', home: { mode: 'fresh', trust } } } });

async function approvalHome(browser) {
  const { check, done } = checker('approval-home');
  let n = 0;
  for (const theme of ['dark', 'light']) {
    for (const width of [1400, 430]) {
      const at = `[${theme} ${width}]`;
      const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width, height: 1000 }, colorScheme: theme });
      const real = (await (await ctx.request.get(`${URL}/api/xbin/agent/signins/home?tile=${encodeURIComponent(TILE)}`)).json()).home || {};
      const q = real.mode === 'fresh' && real.trust ? real.trust : LEADS;
      if (theme === 'dark' && width === 1400) log(`the question: ${real.mode === 'fresh' ? "xbind's own" : 'written out (no sandboxes)'}`);
      const S = await fakeDelegation(ctx);
      const sentTo = (re) => S.sent.filter((c) => re.test(`${c.m} ${c.p}`));
      const armed = (sel) => page.waitForFunction((s) => { const r = (root, parts) => parts.reduce((x, p) => x && (x.shadowRoot || x).querySelector(p), root);
        const el = r(document, s); return el && el.getAttribute('aria-disabled') === 'false'; }, sel, { timeout: 5000 });
      const text = (sel) => page.textContent(sel).then((t) => (t || '').replace(/\s+/g, ' ').trim());
      const review = (id) => page.evaluate((i) => { document.querySelector('bx-agent-dock').review('request', i); }, id);
      const refresh = () => page.evaluate(() => import('/vendor/agent-chrome-store.js').then((m) => m.agentStore().refresh()));
      await page.goto(`${URL}/xbin/agent`);
      await page.waitForSelector(`${DOCK} header`);
      for (const pick of ['fresh', 'trust']) {
        const id = `h${++n}`;
        S.requests.push(startReq(id, q)); await refresh();
        await review(id);
        await page.waitForSelector(ROW);
        // (a) the facts: a row each, the values chips
        const facts = await page.$$eval(`${ROW} [data-home-facts] .fact`, (els) => els.map((e) => {
          const [label, chips] = e.children;
          return { key: e.dataset.fact, label: label.textContent.trim(), chips: [...chips.querySelectorAll('.chip')].map((c) => c.textContent.trim()), top: [label, chips].map((x) => Math.round(x.getBoundingClientRect().top)) };
        }));
        const grid = await page.$eval(`${ROW} [data-home-facts]`, (e) => getComputedStyle(e).display);
        const byKey = Object.fromEntries(facts.map((f) => [f.key, f]));
        check(grid === 'grid' && byKey.tile && byKey.tile.chips.includes(TILE) && byKey.owner && /org sales/.test(byKey.owner.chips[0]) && byKey.editors
          && byKey.editors.chips.some((c) => /^dev1/.test(c)) && byKey.editors.chips.some((c) => /^sales1/.test(c)) && facts.every((f) => Math.abs(f.top[0] - f.top[1]) <= 4),
        `${at} the Home line: the tile's facts, a labelled row each, every value a chip (${JSON.stringify(facts.map((f) => [f.label, f.chips]))})`);
        check(!/·/.test(await text(ROW)), `${at} no "·" anywhere in the Home line`);
        // (b) the fresh home: preselected, its radio beside its words
        const fresh = await page.$eval(`${ROW} input[data-home-choice="fresh"]`, (e) => { const l = e.closest('label'); const s = getComputedStyle(l);
          return { checked: e.checked, display: s.display, beside: Math.abs(e.getBoundingClientRect().top - l.querySelector('b').getBoundingClientRect().top) < 12 && e.getBoundingClientRect().right <= l.querySelector('b').getBoundingClientRect().left }; });
        check(fresh.checked && fresh.display === 'flex' && fresh.beside, `${at} "Use a fresh home here" is preselected, its radio beside its words (${JSON.stringify(fresh)})`);
        // (c) trust: warned, unticked, the person's own click
        const box = await page.$eval(`${ROW} [data-home-trust]`, (e) => ({ border: getComputedStyle(e).borderTopColor, text: e.textContent.replace(/\s+/g, ' ').trim() }));
        // read like the fresh choice: its radio and label first, the warning under the label (the review's polish: it sat above the radio)
        const t0 = await page.$eval(`${ROW} input[data-home-choice="trust"]`, (e) => { const l = e.closest('label'), b = l.querySelector('b'), warn = l.querySelector('[data-home-warning]');
          return { checked: e.checked, armed: e.getAttribute('aria-disabled'), display: getComputedStyle(l).display,
            order: !!warn && e.getBoundingClientRect().top <= warn.getBoundingClientRect().top && b.getBoundingClientRect().bottom <= warn.getBoundingClientRect().top + 1
              && Math.abs(warn.getBoundingClientRect().left - b.getBoundingClientRect().left) < 2 }; });
        check(/NOT ONLY YOURS/.test(box.text) && /can read and change your home/.test(box.text) && /Trust this tile/.test(box.text) && box.border !== 'rgba(0, 0, 0, 0)' && !t0.checked && t0.display === 'flex' && t0.order,
          `${at} "Trust this tile": a warned box — its radio and label first, xbind's risk words under the label — unticked (${box.text.slice(0, 160)}; ${JSON.stringify(t0)})`);
        if (pick === 'fresh') {
          await page.screenshot({ path: `${OUT}/approval-home-fresh-${theme}-${width}.png` });
          log('wrote', `approval-home-fresh-${theme}-${width}.png`);
        } else {
          await page.$eval(`${ROW} input[data-home-choice="trust"]`, (e) => e.click()); // a script's click
          check(!(await page.$eval(`${ROW} input[data-home-choice="trust"]`, (e) => e.checked)) && (await page.$eval(`${ROW}`, (e) => e.dataset.home)) === 'fresh', `${at} a scripted click picks nothing`);
          await armed([DOCK, 'bx-agent-approve', '[data-row="home"] input[data-home-choice="trust"]']);
          await page.click(`${ROW} input[data-home-choice="trust"]`); // the person's
          check((await page.$eval(`${ROW} input[data-home-choice="trust"]`, (e) => e.checked)) && (await page.$eval(`${ROW}`, (e) => e.dataset.home)) === 'trust', `${at} the person's own click picks "Trust this tile"`);
          await page.screenshot({ path: `${OUT}/approval-home-trust-${theme}-${width}.png` });
          log('wrote', `approval-home-trust-${theme}-${width}.png`);
        }
        // (d) Allow sends what was picked
        await armed([DOCK, 'bx-agent-approve', 'button[data-allow]']);
        await page.click(`${SHEET} button[data-allow]`);
        await page.waitForFunction((x) => { const sh = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-approve'); return !sh || !sh.request || sh.request.id !== x; }, id);
        if (await page.$(`${SHEET} [role="dialog"]`)) { await page.keyboard.press('Escape'); await page.waitForFunction(() => !document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-approve')); }
        const sent = sentTo(new RegExp(`${id}/approve$`)).map((c) => c.body);
        check(sent.length === 1 && sent[0].home === pick && (pick === 'trust' ? !!sent[0].shown : !sent[0].trust), `${at} Allow sends the Home line's pick (${JSON.stringify(sent)})`);
        S.requests = S.requests.filter((r) => r.id !== id); await refresh();
      }
      await closeCtx(ctx, page);
    }
  }
  done();
}

module.exports = { approvalHome };
