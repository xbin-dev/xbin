// hack/ui-harness/passes/agentdanger.js — a plan's line that deletes or
// disables a tile, on xbin's review (D353; web/agent-danger.js,
// agent-danger-words.js, bx-agent-changes.js). The owner: "very red, danger
// danger danger wrapped around approval dialog". The delegation is faked by
// route interception (agentchrome.js fakeDelegation), with an approve of
// its own that answers as xbind does for such a line: the confirm it
// carries, the stale preview once.
//
// It asserts: the whole review framed — a red border, hazard bands at its
// top and bottom saying DANGER — under the plain headline; xbind's facts as
// a list, the agent's reason as the agent's; the line never ticked (no tick
// of its own: it is chosen by typing the tile's path), the plan's other
// line ticked; the red button disabled — out of the Tab order — until the
// path matches, a typo holding it back, then armed; the red button on the
// line at the left, Decline at the foot's end, the primary; keyboard only:
// focus on the heading, Enter there declines, Tab reaches the field and
// never the red button before the path matches, Enter on the red button
// and in the field does nothing, Space on it (armed) approves; the approve
// names the line and the other ticked one, the tile's path in confirm and
// the kinds in knows; a moved preview shown anew with the path to type
// again; the results saying where the tile is restored, staying open; a
// disable confirmed by its tick, through the step-up; the Needs-you row
// saying what is asked; no animation anywhere (reduced motion or not); the
// review docked at the dock's widths. Screenshots at 1440×900, 2560×1440 at
// 1.5× and 390 px — run it in both themes (HARNESS_THEME=light):
// out/agent-danger-*.png.
const { URL, login, shot, checker, log, THEME } = require('../lib');
const { fakeDelegation } = require('./agentchrome');
const { toggleApprovals } = require('./dockpanel');

const NOW = Date.now();
const iso = (ms) => new Date(NOW + ms).toISOString();
const DOCK = 'bx-agent-dock', DLG = 'bx-agent-changes';
const TILE = 'apps/old-export';

const deleteLine = (n) => ({ n, kind: 'tile.delete', args: { tile: TILE }, line: `Delete the tile ${TILE}`, beforeText: 'a tile, on', afterText: 'deleted: held 7 days, then wiped',
  before: { tile: TILE }, after: { tile: TILE, deleted: true, holdDays: 7 },
  effects: ['its backend stops now, in every deployment (main, dev)', 'its terminals and agent sessions end', `unbinds apps/reports's slot export (bound to ${TILE})`,
    `revokes apps/reports's reader access to ${TILE}`, `2 people and orgs lose their access to it: bob, org:fin`,
    "held 7 days, then its data is wiped: until then a workspace admin or its managers restore it in place (the admin console's Deleted tiles, or bx tile restore)",
    `the path ${TILE} is free at once: a new tile there starts with nothing of this one`, "not touched: people's homes and the fresh homes made for this tile: theirs (removed only by forgetting them)"],
  warnings: ['PUBLIC: its public hosts go offline'], why: 'You asked me to remove the old export tile: the new one replaced it last week.',
  undoByHand: `restoring ${TILE} is a workspace admin's or its managers', within 7 days of the delete: the admin console's Deleted tiles, or bx tile restore` });
const plan = (id, items) => ({ id, user: 'admin', agent: 'xbin/wsagent', plan: true, session: 'h1', title: 'Retire the old export', state: 'proposed', created: iso(-60000), expires: iso(6 * 86400000), items });
const deletePlan = (id) => plan(id, [deleteLine(1),
  { n: 2, kind: 'binding.set', args: {}, line: "Bind apps/reports's export to apps/export", before: { binding: [] }, after: { binding: [{ provider: 'apps/export' }] }, beforeText: TILE, afterText: 'apps/export',
    effects: ["apps/reports's backend restarts"], why: 'Point the reports at the new export.' }]);
const disablePlan = (id) => plan(id, [{ n: 1, kind: 'tile.disable', args: { tile: 'apps/spare' }, line: 'Disable the tile apps/spare', beforeText: 'on, and listed', afterText: 'switched off: not listed, its backend stopped',
  effects: ['its backend stops now', 'it leaves the tile listing and every screen, for everyone (a screen keeps its place)', 'its terminals and agent sessions keep working: that is how it is repaired',
    'nothing is deleted or unbound: a workspace admin turns it back on in the admin console (components, Enable), or bx enable apps/spare'], why: 'Pause it while you are away.' }]);

// the approve, as xbind answers one for a plan with such a line (internal/server/changeset_danger.go): the kinds
// known, the tile's path for each chosen line, the preview as it is now (stale once, when asked), the step-up
async function dangerApprove(ctx, S) {
  const json = (route, v, status = 200) => route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(v) });
  await ctx.route('**/api/xbin/delegate/changesets/*/approve', (route) => {
    const id = new globalThis.URL(route.request().url()).pathname.split('/').slice(-2)[0];
    const c = S.changesets.find((x) => x.id === id);
    if (!c || !c.items.some((it) => /^tile\.(delete|disable)$/.test(it.kind))) return route.fallback();
    const body = route.request().postDataJSON();
    S.sent.push({ m: 'POST', p: `/changesets/${id}/approve`, body, top: true });
    const danger = c.items.filter((it) => /^tile\./.test(it.kind) && body.items.includes(it.n));
    if (c.items.some((it) => /^tile\./.test(it.kind) && !(body.knows || []).includes(it.kind))) return json(route, { error: 'this app or page can\'t show it', kinds: ['tile.delete'] }, 409);
    const want = Object.fromEntries(danger.filter((it) => (body.confirm || {})[it.n] !== it.args.tile).map((it) => [String(it.n), it.args.tile]));
    if (Object.keys(want).length) return json(route, { error: 'type its path', confirm: want }, 409);
    if (danger.length && c.staleOnce) { // a binding came since: the line is described anew, nothing applied
      c.staleOnce = false;
      c.items[0] = { ...c.items[0], effects: [...c.items[0].effects.slice(0, 3), "unbinds apps/new-board's slot data (bound to apps/old-export)", ...c.items[0].effects.slice(3)] };
      return json(route, { error: 'what line 1 does changed since your agent proposed it: read it again, and confirm it again — nothing was applied', changed: [1], danger: true }, 409);
    }
    if (danger.length && S.stepUp && body.password !== 'right') return json(route, { error: body.password ? 'wrong password' : 'a recent sign-in is needed', stepUp: S.stepUp }, 403);
    for (const it of c.items) {
      if (!body.items.includes(it.n)) { it.result = 'rejected'; continue; }
      it.result = 'applied';
      if (it.kind === 'tile.delete') it.out = { id: 'd20261216T210000Z-0a1b2c3d', tile: it.args.tile, wipesAt: '2026-12-23T21:00:00Z' };
    }
    c.state = 'applied';
    return json(route, c);
  });
}

const SIZES = [
  { name: '1440', viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1, full: true },
  { name: '2560x1440@1.5', viewport: { width: 1707, height: 960 }, deviceScaleFactor: 1.5 },
  { name: '390', viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, phone: true },
];

async function agentDanger(browser) {
  const { check, done } = checker('agent-danger');
  for (const size of SIZES) {
    const tag = `-${size.name}-${THEME}`, at = `[${size.name} ${THEME}]`;
    const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: size.viewport, deviceScaleFactor: size.deviceScaleFactor, ...(size.phone ? { isMobile: true, hasTouch: true } : {}) });
    const S = await fakeDelegation(ctx);
    await dangerApprove(ctx, S);
    const refresh = () => page.evaluate(() => import('/vendor/agent-chrome-store.js').then((m) => m.agentStore().refresh()));
    const text = (sel) => page.textContent(sel).then((t) => (t || '').replace(/\s+/g, ' ').trim());
    const sent = () => S.sent.filter((c) => /approve$|reject$/.test(c.p));
    const shadowActive = () => page.evaluate(() => { const d = document.querySelector('bx-agent-changes'); const a = d && d.shadowRoot.activeElement;
      return a ? `${a.localName}${a.dataset && Object.keys(a.dataset).length ? `[${Object.keys(a.dataset).join(',')}]` : ''}` : ''; });
    const goArmed = () => page.waitForFunction(() => { const b = document.querySelector('bx-agent-changes')?.shadowRoot.querySelector('button[data-danger-go]'); return b && !b.disabled && b.getAttribute('aria-disabled') === 'false'; }, null, { timeout: 5000 });
    await page.goto(`${URL}/xbin/agent`);
    await page.waitForSelector(`${DOCK} header`);
    S.changesets = [deletePlan('dg1'), deletePlan('dg2'), disablePlan('dg3')];
    S.changesets[0].staleOnce = true;
    await refresh();

    // ---- the Needs-you row says what is asked, in the danger tone ----
    await page.waitForSelector(`${DOCK} [data-needs] [data-count]`);
    if (size.full) {
      const mark = (await page.getAttribute(`${DOCK} [data-needs]`, 'class') || '').includes('bx-needs-you');
      await toggleApprovals(page);
      await page.waitForSelector(`${DOCK} bx-agent-needs li[data-id="dg1"]`);
      const row = await text(`${DOCK} bx-agent-needs li[data-id="dg1"]`);
      check(/Your agent wants to delete the tile apps\/old-export/.test(row) && (await page.getAttribute(`${DOCK} bx-agent-needs li[data-id="dg1"] [data-row-danger]`, 'data-row-danger')) === 'delete'
        && !(await page.$(`${DOCK} bx-agent-needs li[data-id="dg1"] button[data-allow]`)) && mark,
      `${at} the row: what is asked, the danger tag, no Allow of its own; the header wears the needs-you mark (${row.slice(0, 90)})`);
      await shot(page, `agent-danger-row${tag}`, { fullPage: false });
      await toggleApprovals(page);
    }

    // ---- the review: framed, the headline, the facts, the reason; nothing ticked of the danger line ----
    await page.evaluate(() => document.querySelector('bx-agent-dock').review('changeset', 'dg1'));
    await page.waitForSelector(`${DLG} [role="dialog"][data-danger][data-view="review"]`);
    const frame = await page.evaluate(() => {
      const root = document.querySelector('bx-agent-changes').shadowRoot, dlg = root.querySelector('.dlg'), cs = getComputedStyle(dlg);
      const box = dlg.getBoundingClientRect(), bands = [...root.querySelectorAll('[data-hazard]')];
      const danger = getComputedStyle(document.documentElement).getPropertyValue('--bx-danger').trim();
      const words = bands.map((b) => [...b.querySelectorAll('span')].filter((s) => { const r = s.getBoundingClientRect(); return r.right > box.left && r.left < box.right; }).length);
      const anims = root.getAnimations ? root.getAnimations().length : document.getAnimations().length;
      return { width: cs.borderTopWidth, color: cs.borderTopColor, danger, bands: bands.map((b) => b.dataset.hazard), words, top: bands[0] && bands[0].getBoundingClientRect().top - box.top,
        bottom: bands[1] && box.bottom - bands[1].getBoundingClientRect().bottom, anims, bandAnim: bands[0] && getComputedStyle(bands[0]).animationName };
    });
    check(parseFloat(frame.width) >= 3 && frame.bands.join(' ') === 'top bottom' && frame.words.every((n) => n >= 2) && frame.top < 40 && frame.bottom < 4 && frame.anims === 0 && frame.bandAnim === 'none',
      `${at} the whole review framed: a ${frame.width} red border, hazard bands at its top and its very bottom saying DANGER (${frame.words.join('/')} in view), nothing moving (${JSON.stringify(frame)})`);
    const dl = await text(`${DLG} [role="dialog"]`);
    check(/The workspace agent wants to DELETE the tile apps\/old-export/.test(await text(`${DLG} [data-danger-heading]`)) && /What xbin says this does/.test(dl)
      && (await page.$$(`${DLG} [data-danger="1"] [data-facts] li`)).length === 8 && /The agent’s reason — not checked by xbin/.test(dl) && /PUBLIC/.test(await text(`${DLG} [data-danger="1"]`)),
    `${at} the plain headline, xbind's facts as a list (8), the warning, the agent's reason as the agent's`);
    const ticks = await page.$$eval(`${DLG} .item`, (els) => els.map((e) => `${e.dataset.n}${e.querySelector('input').checked ? '+' : '-'}`).join(' '));
    check(ticks === '2+' && !(await page.$(`${DLG} [data-danger="1"] input[type="checkbox"]`)) && await page.$eval(`${DLG} button[data-danger-go]`, (b) => b.disabled),
      `${at} the danger line has no tick — it is chosen by typing its path; the plan's other line is ticked; the red button is disabled (${ticks})`);
    // where the buttons are: the red one on the line at the left, Decline at the foot's end — the primary, where Apply stands
    const where = await page.evaluate(() => {
      const root = document.querySelector('bx-agent-changes').shadowRoot, dlg = root.querySelector('.dlg').getBoundingClientRect();
      const go = root.querySelector('button[data-danger-go]'), g = go.getBoundingClientRect(), foot = root.querySelector('.foot');
      const btns = [...foot.querySelectorAll('button')].filter((b) => b.offsetParent !== null), last = btns[btns.length - 1], l = last.getBoundingClientRect();
      return { goInFoot: !!go.closest('.foot'), goLeft: g.left - dlg.left, goRight: dlg.right - g.right, mid: dlg.width / 2, lastIs: last.dataset.decline !== undefined, lastPrimary: last.classList.contains('primary'),
        lastRight: dlg.right - l.right, dist: Math.hypot((g.left + g.right) / 2 - (l.left + l.right) / 2, (g.top + g.bottom) / 2 - (l.top + l.bottom) / 2) };
    });
    check(!where.goInFoot && where.lastIs && where.lastPrimary && where.lastRight < 40 && where.goLeft < where.mid && where.dist > 120,
      `${at} Decline at the foot's end, the primary; the red button on the line, at the left, ${Math.round(where.dist)} px from Decline (${JSON.stringify(where)})`);
    await shot(page, `agent-danger-review${tag}`, { fullPage: false });

    // ---- keyboard only: focus on the heading; Tab reaches the field and never the red button before the path matches ----
    check((await shadowActive()) === 'h2[dangerHeading]', `${at} focus lands on the heading (${await shadowActive()})`);
    const order = [];
    for (let i = 0; i < 14; i++) { await page.keyboard.press('Tab'); order.push(await shadowActive()); }
    check(order.includes('input[dangerType]') && !order.some((x) => x.startsWith('button[dangerGo]')) && order.some((x) => x.startsWith('button[') && x.includes('decline')),
      `${at} Tab: the field and Decline, never the red button while the path doesn't match (${order.join(' ')})`);
    await page.focus(`${DLG} input[data-danger-type="1"]`);
    await page.keyboard.type('apps/old-expor');
    await page.keyboard.press('Enter');
    check(await page.$eval(`${DLG} button[data-danger-go]`, (b) => b.disabled) && (await page.getAttribute(`${DLG} input[data-danger-type="1"]`, 'aria-invalid')) === 'true' && sent().length === 0,
      `${at} a typo: the red button stays disabled, the field says so, Enter in it does nothing`);
    await page.keyboard.type('t');
    await goArmed();
    await page.keyboard.press('Tab');
    check((await shadowActive()) === 'button[dangerGo]' && /^Delete apps\/old-export, and apply 1 other change$/.test(await text(`${DLG} button[data-danger-go]`)),
      `${at} the path matches: the red button is next in the Tab order, saying what it does (${await shadowActive()}: ${await text(`${DLG} button[data-danger-go]`)})`);
    await page.keyboard.press('Enter');
    await page.waitForTimeout(200); // (a negative)
    check(sent().length === 0, `${at} Enter on the red button does nothing`);
    await shot(page, `agent-danger-typed${tag}`, { fullPage: false });
    await page.keyboard.press(' ');
    // the first approve: the preview moved — described anew, the path to type again
    await page.waitForSelector(`${DLG} [data-danger-stale]`);
    const first = sent()[0] && sent()[0].body;
    check(!!first && JSON.stringify(first.items) === '[1,2]' && JSON.stringify(first.confirm) === '{"1":"apps/old-export"}' && first.knows.includes('tile.delete') && first.knows.includes('tile.disable'),
      `${at} Space on the armed red button approves: the line and the other ticked one, the tile's path in confirm, the kinds in knows (${JSON.stringify(first)})`);
    check(/unbinds apps\/new-board's slot data/.test(await text(`${DLG} [data-danger="1"] [data-facts]`)) && (await page.inputValue(`${DLG} input[data-danger-type="1"]`)) === ''
      && await page.$eval(`${DLG} button[data-danger-go]`, (b) => b.disabled) && /changed since your agent proposed it/.test(await text(`${DLG} [data-danger-stale]`)),
    `${at} a moved preview: the line as it is now, the path cleared, the red button disabled again, and why`);
    await shot(page, `agent-danger-stale${tag}`, { fullPage: false });
    await page.fill(`${DLG} input[data-danger-type="1"]`, TILE);
    await goArmed();
    await page.click(`${DLG} button[data-danger-go]`);
    await page.waitForSelector(`${DLG} [role="dialog"][data-view="results"]`);
    await page.waitForTimeout(2200); // (a negative: a deleted tile's results don't close themselves)
    check(!!(await page.$(`${DLG} [role="dialog"][data-view="results"]`)) && /held until 2026-12-23 21:00 UTC; until then its managers restore it from Deleted tiles \(\/xbin\/deleted\), a workspace admin also from the admin console, or with bx tile restore d20261216T210000Z-0a1b2c3d/.test(await text(`${DLG} [data-danger-done]`)),
      `${at} the results say where it is restored, and stay open (${await text(`${DLG} [data-danger-done]`).catch(() => '')})`);
    await shot(page, `agent-danger-done${tag}`, { fullPage: false });
    await page.click(`${DLG} button[data-done]`);
    await page.waitForFunction(() => !document.querySelector('bx-agent-changes'));

    // ---- Enter declines: from the heading, at once ----
    await page.evaluate(() => document.querySelector('bx-agent-dock').review('changeset', 'dg2'));
    await page.waitForSelector(`${DLG} [role="dialog"][data-danger]`);
    const before = S.sent.length;
    await page.keyboard.press('Enter');
    await page.waitForFunction(() => !document.querySelector('bx-agent-changes'));
    check(S.sent.slice(before).map((c) => `${c.m} ${c.p}`).join(' ') === 'POST /changesets/dg2/reject', `${at} Enter on the review declines it (${S.sent.slice(before).map((c) => c.p).join(' ')})`);

    // ---- a disable: its tick names the tile; through the step-up ----
    S.stepUp = 'password';
    await page.evaluate(() => document.querySelector('bx-agent-dock').review('changeset', 'dg3'));
    await page.waitForSelector(`${DLG} [role="dialog"][data-danger] input[data-danger-tick="1"]`);
    check(/The workspace agent wants to DISABLE the tile apps\/spare/.test(await text(`${DLG} [data-danger-heading]`)) && /Yes, disable apps\/spare/.test(await text(`${DLG} [data-danger="1"] label.ticked`))
      && await page.$eval(`${DLG} button[data-danger-go]`, (b) => b.disabled) && !(await page.$eval(`${DLG} input[data-danger-tick="1"]`, (e) => e.checked)),
    `${at} a disable: the headline, its tick unticked, naming the tile; the red button disabled`);
    await page.check(`${DLG} input[data-danger-tick="1"]`);
    await goArmed();
    await shot(page, `agent-danger-disable${tag}`, { fullPage: false });
    await page.click(`${DLG} button[data-danger-go]`);
    await page.waitForSelector(`${DLG} [data-stepup="password"]`);
    check(!!(await page.$(`${DLG} [role="dialog"][data-danger] [data-hazard="top"]`)) && await page.$eval(`${DLG} .foot button[data-apply]`, (b) => b.classList.contains('danger')),
      `${at} the step-up keeps the frame; its button is the danger one`);
    await page.fill(`${DLG} #pw`, 'right');
    await page.waitForFunction(() => document.querySelector('bx-agent-changes')?.shadowRoot.querySelector('.foot button[data-apply]')?.getAttribute('aria-disabled') === 'false', null, { timeout: 5000 });
    await page.click(`${DLG} .foot button[data-apply]`);
    await page.waitForSelector(`${DLG} [role="dialog"][data-view="results"]`);
    const dis = sent().filter((c) => c.p === '/changesets/dg3/approve').map((c) => c.body);
    check(dis.length === 2 && JSON.stringify(dis[1].confirm) === '{"1":"apps/spare"}' && dis[1].password === 'right' && /turns it back on in the admin console/.test(await text(`${DLG} [data-danger-done]`)),
      `${at} the disable went with its confirm and the password; the results say how it comes back (${JSON.stringify(dis)})`);
    await page.click(`${DLG} button[data-done]`);
    S.stepUp = '';

    // ---- docked: the same review in the dock's foot, at the dock's widths ----
    if (!size.phone) {
      for (const w of [380, 552, 760]) {
        await page.evaluate(([width, set]) => {
          const box = document.createElement('div'); box.id = 'dangerdock';
          box.style.cssText = `position:fixed;top:0;right:0;width:${width}px;height:100vh;display:flex;flex-direction:column;justify-content:flex-end;background:var(--bx-bg);z-index:2147483001`;
          const el = document.createElement('bx-agent-changes'); el.docked = true; el.set = set; box.append(el); document.body.append(box);
        }, [w, deletePlan(`dock${w}`)]);
        await page.waitForSelector(`#dangerdock ${DLG} [data-danger-heading]`);
        const fit = await page.evaluate(() => { const el = document.querySelector('#dangerdock bx-agent-changes'), dlg = el.shadowRoot.querySelector('.dlg'), r = dlg.getBoundingClientRect();
          return { over: dlg.scrollWidth - dlg.clientWidth, bands: el.shadowRoot.querySelectorAll('[data-hazard]').length, width: Math.round(r.width) }; });
        check(fit.over <= 1 && fit.bands === 2, `${at} docked at ${w} px: framed, nothing wider than the dock (${JSON.stringify(fit)})`);
        await shot(page, `agent-danger-docked-${w}${tag}`, { fullPage: false });
        await page.evaluate(() => document.getElementById('dangerdock').remove());
      }
    }
    // reduced motion: nothing moves — as nothing did before (no flashing in any case)
    await page.emulateMedia({ reducedMotion: 'reduce' });
    S.changesets.push(deletePlan('dg4')); await refresh();
    await page.evaluate(() => document.querySelector('bx-agent-dock').review('changeset', 'dg4'));
    await page.waitForSelector(`${DLG} [role="dialog"][data-danger]`);
    const still = await page.evaluate(() => { const root = document.querySelector('bx-agent-changes').shadowRoot;
      return { anims: document.getAnimations().length + (root.getAnimations ? root.getAnimations().length : 0), band: getComputedStyle(root.querySelector('[data-hazard]')).animationName }; });
    check(still.anims === 0 && still.band === 'none', `${at} reduced motion: nothing moves (${JSON.stringify(still)})`);
    await page.keyboard.press('Escape');
    log(`${at} done`);
    await ctx.close();
  }
  done();
}

module.exports = { agentDanger };
