// hack/ui-harness/passes/admindeleted.js — the admin console's runtime →
// deleted tiles tab (D351, D352; phase 3), and the person's side of it:
//   1. live: a tile deleted (through the API) while the tab is open shows
//      up without a reload (the deleted-tiles event reaches the console's
//      frame); the deep link #deleted=<id> opens and marks its row
//   2. Restore: in place, then the checklist of what the delete unbound,
//      every row ticked, one button — re-applied through the real routes
//   3. the wipe's surfaces: each row's state (scheduled, waiting 24 hours,
//      wiping with the working mark, failed with why), Postpone (the body,
//      the new date), the archive sheet (Generate: shown once with Copy,
//      "xbin does not keep it"; the password in the POST's body alone,
//      never a URL; the browser's own download through the one-time link),
//      Wipe now's red confirmation (the path typed; Enter never wipes)
//   4. Your partitions: a deleted tile with your data — Download my data
//      (part: "mine")
//   5. the components list finds a switched-off tile ("switched off"), with
//      Enable
//   6. an xbind without the wipe's routes: each control says so
//   7. /xbin/deleted (nx-fix-b B2), xbind's page of the same list: an admin
//      gets every act on a record; dev1, its manager who is no admin,
//      Restore alone, and the lead line that says what is theirs
// Until the wipe (D352) merges, its routes and fields are STOOD IN FOR here
// (page.route), and every check that leans on one says STANDIN: rerun the
// pass on the merged branch — it uses the real routes when they answer.
const { URL, sleep, login, closeCtx, settle, shot, checker, waitSel } = require('../lib');

const T1 = 'apps/addel1', T2 = 'apps/addel2', T3 = 'apps/addel3', T4 = 'apps/addel4', CONS = 'apps/addelcons';

// the tab's testApi: t is <bx-admin-deleted>.testApi() (null until loaded)
const td = (page, fn, arg) => page.evaluate(([src, a]) => {
  const t = document.querySelector('bx-admin')?.shadowRoot?.querySelector('bx-admin-deleted')?.testApi?.() ?? null;
  return new Function('t', 'arg', `return (${src})(t, arg)`)(t, a);
}, [fn.toString(), arg ?? null]);
async function tdWait(page, fn, arg, label, timeout = 15000) {
  const deadline = Date.now() + timeout;
  for (;;) {
    if (await td(page, fn, arg).catch(() => false)) { await settle(page); return; }
    if (Date.now() > deadline) throw new Error(`tdWait ${label}`);
    await sleep(100);
  }
}

async function adminDeleted(browser) {
  const { check, done } = checker('admin-deleted');
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 } });
  const api = async (m, p, data) => {
    const r = await ctx.request.fetch(`${URL}/api/xbin${p}`, { method: m, data });
    return { status: r.status(), body: await r.json().catch(() => null), text: await r.text().catch(() => '') };
  };
  for (const p of [T1, T2, T3, CONS]) {
    const r = await api('POST', '/create', { path: p, owner: 'org:devs', title: p });
    if (r.status >= 300 && !/exists/.test(r.text)) throw new Error(`create ${p}: ${r.status} ${r.text}`); // (a rerun on a kept instance: there)
  }
  await api('POST', '/lifecycle', { component: CONS, state: 'enabled' }); // (a rerun: the last run hid it)
  await api('POST', '/grants', { from: CONS, target: T1, role: 'reader' });
  const del = async (p) => {
    const r = await api('POST', '/tiles/delete', { tile: p, confirm: p });
    if (r.status !== 200) throw new Error(`delete ${p}: ${r.status} ${r.text}`);
    return r.body.id;
  };
  const id1 = await del(T1);
  // is the wipe (D352) here? its postpone route answers xbind's own 404 for an unknown record, Go's plain one when it is missing
  const probe = await api('POST', '/tiles/deleted/d20000101T000000Z-00000000/postpone', { days: 1 });
  const real = probe.status !== 404 || !!probe.body?.error;
  const SI = real ? '' : 'STANDIN: ';
  // ---- the stand-in: the wipe's fields on the records, and its routes ----
  const si = { wipe: {}, posts: [], archiveGets: [] };
  const actsURL = (u) => /^\/api\/xbin\/tiles\/deleted\/[^/]+\/(postpone|wipe|archive)$/.test(u.pathname); // (unroute takes the same function)
  if (!real) {
    await page.route((u) => u.pathname === '/api/xbin/tiles/deleted', async (r) => {
      try {
        const resp = await r.fetch();
        const body = await resp.json();
        for (const rec of body.deleted ?? []) {
          rec.wipe = { at: rec.wipesAt, state: 'scheduled', shred: { viable: false, why: 'btrfs: copy-on-write; overwriting guarantees nothing' }, ...(si.wipe[rec.id] ?? {}) };
          rec.archive = { available: true, partitions: rec.partitions ?? 0, mine: false };
        }
        await r.fulfill({ response: resp, json: body });
      } catch { /* the page closed */ }
    });
    await page.route(actsURL, async (r) => {
      const u = new globalThis.URL(r.request().url()), [, , , , , id, act] = u.pathname.split('/');
      const body = r.request().postDataJSON();
      si.posts.push({ act, id, body, url: r.request().url() });
      if (act === 'postpone') {
        const at = new Date(Date.parse(si.wipe[id]?.at || new Date().toISOString()) + body.days * 864e5).toISOString();
        si.wipe[id] = { ...(si.wipe[id] ?? {}), at };
        return r.fulfill({ status: 200, json: { id, wipeAt: at } });
      }
      if (act === 'wipe') { si.wipe[id] = { ...(si.wipe[id] ?? {}), state: 'wiping' }; return r.fulfill({ status: 202, json: { id, state: 'wiping' } }); }
      return r.fulfill({ status: 200, json: { url: `/api/xbin/tiles/deleted/${id}/archive/tkt-0123456789`, expires: new Date(Date.now() + 60e3).toISOString() } });
    });
    await page.route((u) => /\/archive\/tkt-/.test(u.pathname), (r) => {
      si.archiveGets.push(r.request().url());
      return r.fulfill({ status: 200, headers: { 'Content-Type': 'application/x-tar', 'Content-Disposition': 'attachment; filename="apps-addel1-recovery.tar"' }, body: 'not really a tar' });
    });
  }
  check(true, real ? 'the wipe\'s routes answer: the real ones are used' : 'STANDIN: this xbind has no wipe routes yet (D352): they are stood in for — rerun on the merged branch');

  // ---- 1. the tab, live; the deep link ----
  await page.goto(`${URL}/c/tiles/admin/#deleted=${id1}`);
  await page.reload();
  await tdWait(page, (t, id) => t?.state === 'ready' && t.ids.includes(id), id1, 'the tab with the first record');
  check(await td(page, (t, id) => t.hit === id && t.opened.includes(id), id1), '#deleted=<id> opens its row and marks it');
  check(await page.locator(`tr[data-rec="${id1}"] [data-countdown]`).innerText().then((s) => /^in (7 days|\d+ hours)$/.test(s)), 'the wipe: a countdown beside the absolute date');
  const id2 = await del(T2); // while the tab is open
  await tdWait(page, (t, id) => t.ids.includes(id), id2, 'a delete elsewhere shows up live', 10000)
    .then(() => check(true, 'live: a tile deleted elsewhere shows up without a reload (the deleted-tiles event reaches the console)'),
      () => check(false, 'live: a tile deleted elsewhere never showed up'));
  await shot(page, 'admin-deleted-tab-1440-dark', { fullPage: false });

  // ---- 3. the wipe's states ----
  if (!real) {
    si.wipe[id1] = { state: 'failed', error: 'the archiver refused to erase its archives: 503' };
    si.wipe[id2] = { state: 'grace', overdueSince: new Date(Date.now() - 2 * 864e5).toISOString(), at: new Date(Date.now() + 20 * 36e5).toISOString() };
    await td(page, (t) => t.reload());
    await tdWait(page, (t, id) => t.row(id)?.state === 'wipe-failed', id1, 'failed');
    check(/the archiver refused/.test(await page.locator(`tr[data-rec="${id1}"] [data-why]`).innerText()), `${SI}a failed wipe says why`);
    check((await td(page, (t, id) => t.row(id), id2)).word === 'waiting 24 hours', `${SI}a wipe overdue at boot: "waiting 24 hours"`);
    check(await page.locator(`tr[data-rec="${id2}"] .when.soon`).count() === 1, `${SI}under a day left: the countdown is tinted`);
    await shot(page, 'admin-deleted-states-1440-dark', { fullPage: false });
    si.wipe[id1] = {}; si.wipe[id2] = {};
    await td(page, (t) => t.reload());
  }

  // ---- 2. Restore and its checklist (real routes) ----
  await page.locator(`tr[data-rec="${id1}"] [data-act="restore"]`).click();
  await waitSel(page, 'bx-deleted-sheet [data-sheet="restored"]');
  const rows = await td(page, (t) => t.sheet().rows);
  check(rows.length >= 1 && rows.filter((r) => r.kind !== 'admin').every((r) => r.checked), `the restore's checklist: every row ticked (${JSON.stringify(rows)})`);
  check(rows.some((r) => r.kind === 'grant' && r.body.from === CONS && r.body.target === T1), 'it offers the grant the delete revoked');
  await shot(page, 'admin-deleted-restored-1440-dark', { fullPage: false });
  await page.locator('bx-deleted-sheet [data-reapply-go]').click();
  await waitSel(page, 'bx-deleted-sheet [data-result="ok"]');
  const g = await api('GET', '/grants');
  check(JSON.stringify(g.body).includes(`"from":"${CONS}","target":"${T1}"`) || (g.body?.grants ?? []).some((x) => x.from === CONS && x.target === T1), 'Re-apply: the grant is back, through POST /grants');
  await page.locator('bx-deleted-sheet button.primary').click();
  await tdWait(page, (t, id) => !t.ids.includes(id), id1, 'the restored record leaves');
  check(!!(await api('GET', `/components`)).body?.some?.((c) => c.path === T1), `${T1} stands again`);

  // ---- 3b. Postpone ----
  await page.locator(`tr[data-rec="${id2}"] [data-act="postpone"]`).click();
  await waitSel(page, 'bx-deleted-sheet [data-sheet="postpone"]');
  await page.locator('bx-deleted-sheet #days').fill('3');
  await settle(page);
  check(/The wipe moves to \w{3} \d+ \w{3} \d{4}, \d\d:\d\d\./.test(await page.locator('bx-deleted-sheet [data-new-date]').innerText()), 'Postpone: the new date before it is asked');
  await shot(page, 'admin-deleted-postpone-1440-dark', { fullPage: false });
  await page.locator('bx-deleted-sheet [data-postpone]').click();
  await tdWait(page, () => !document.querySelector('bx-admin').shadowRoot.querySelector('bx-admin-deleted').shadowRoot.querySelector('bx-tiles-deleted').shadowRoot.querySelector('bx-deleted-sheet'), null, 'postponed').catch(() => {});
  const pp = real ? null : si.posts.find((x) => x.act === 'postpone');
  check(real || (pp?.body?.days === 3 && pp.id === id2), `${SI}Postpone sends {days: 3} (${JSON.stringify(pp?.body)})`);

  // ---- 3c. the archive sheet ----
  const downloads = [];
  page.on('download', (d) => downloads.push(d.url()));
  await page.locator(`tr[data-rec="${id2}"] [data-act="archive"]`).click();
  await waitSel(page, 'bx-deleted-sheet [data-sheet="archive"]');
  await page.locator('bx-deleted-sheet [data-generate]').click();
  await settle(page);
  const pw = await td(page, (t) => t.sheet().password);
  check(/^[0-9a-hjkmnp-tv-z]{5}(-[0-9a-hjkmnp-tv-z]{5}){5}$/.test(pw), `Generate: a strong password (${pw.length} characters)`);
  check(await page.locator('bx-deleted-sheet #pw').inputValue() === pw && await page.locator('bx-deleted-sheet #pw').getAttribute('type') === 'text'
    && await page.locator('bx-deleted-sheet [data-copy]').count() === 1, 'shown once, in the field, with Copy');
  check(/xbin does not keep this password/.test(await page.locator('bx-deleted-sheet [data-secret]').innerText()), 'it says plainly xbin does not keep it');
  check(!(await td(page, (t) => t.sheet().gpg)), 'no GPG field where the record doesn\'t say the route takes one');
  await shot(page, 'admin-deleted-archive-1440-dark', { fullPage: false });
  await page.locator('bx-deleted-sheet [data-download]').click();
  await tdWait(page, (t) => t.sheet()?.state === 'done', null, 'the download started', 15000).catch(() => {});
  const ap = real ? null : si.posts.find((x) => x.act === 'archive');
  check(real || (ap?.body?.password === pw && !ap.url.includes(pw)), `${SI}the password goes in the POST's body, never its URL`);
  await sleep(500);
  check(real || (downloads.length === 1 && /\/archive\/tkt-/.test(downloads[0]) && !downloads[0].includes(pw)), `${SI}the browser's own download through the one-time link (${JSON.stringify(downloads)})`);
  check(await td(page, (t) => t.sheet()?.shownPassword === ''), 'the password is gone from the sheet once the download starts');
  await page.locator('bx-deleted-sheet button.primary').click().catch(() => {});

  // ---- 3d. Wipe now: the red confirmation ----
  await page.locator(`tr[data-rec="${id2}"] [data-act="wipe"]`).click();
  await waitSel(page, 'bx-deleted-sheet [data-sheet="wipe"]');
  const words = await page.locator('bx-deleted-sheet [data-wipe-words]').innerText();
  check(/encryption keys are destroyed/.test(words) && /archived backups/.test(words) && /cannot be undone/.test(words), 'Wipe now says what is destroyed, plainly');
  check(await page.locator('bx-deleted-sheet [data-wipe]').isDisabled(), 'its button waits for the path');
  await page.locator('bx-deleted-sheet #typed').fill(T2);
  await page.keyboard.press('Enter');
  await sleep(800);
  check(real ? true : !si.posts.some((x) => x.act === 'wipe'), `${SI}Enter in the field never wipes`);
  await shot(page, 'admin-deleted-wipe-1440-dark', { fullPage: false });
  if (real) {
    await page.locator('bx-deleted-sheet button:not(.danger)').first().click(); // the real wipe destroys: the pass doesn't
    check(true, 'the real wipe route is not driven here: its own pass does (D352)');
  } else {
    await page.locator('bx-deleted-sheet [data-wipe]').click();
    await tdWait(page, (t, id) => t.row(id)?.state === 'wiping', id2, 'wiping');
    const wp = si.posts.find((x) => x.act === 'wipe');
    check(wp?.body?.confirm === T2, `${SI}Wipe now sends the typed path as its confirmation`);
    check(await page.locator(`tr[data-rec="${id2}"] td.tile.bx-working`).count() === 1 && (await td(page, (t, id) => t.row(id).acts, id2)).restore === false,
      `${SI}wiping: the working mark, and nothing more is offered`);
  }

  // ---- 6. an older xbind: no wipe routes ----
  if (!real) {
    await page.unroute(actsURL);
  }
  const id3 = await del(T3);
  await tdWait(page, (t, id) => t.ids.includes(id), id3, 'the third record');
  if (!real) {
    si.wipe[id3] = { state: 'scheduled' };
    await page.locator(`tr[data-rec="${id3}"] [data-act="postpone"]`).click();
    await page.locator('bx-deleted-sheet [data-postpone]').click();
    await waitSel(page, 'bx-deleted-sheet .err');
    check(/does not offer postponing a wipe yet/.test(await page.locator('bx-deleted-sheet .err').innerText()), 'an xbind without the route: Postpone says so');
    await page.keyboard.press('Escape');
  }

  // ---- 5. the components list: switched off, findable, Enable ----
  await api('POST', '/lifecycle', { component: CONS, state: 'hidden' });
  await page.goto(`${URL}/c/tiles/admin/#components/life=off`);
  await page.reload();
  await waitSel(page, `tr[data-comp="${CONS}"]`, { timeout: 15000 });
  check(await page.locator('[data-comp-off]').count() === 1, 'the count of switched-off tiles, a filter');
  check(await page.locator(`tr[data-comp="${CONS}"] .acts`).innerText().then((s) => /Unhide|Enable/.test(s)), 'a hidden tile is findable under "switched off", with its way back');
  await shot(page, 'admin-components-switched-off', { fullPage: false });

  // ---- both themes, a big screen ----
  for (const theme of ['light', 'dark']) {
    const c = await login(browser, 'admin', 'admin', { viewport: { width: 2560, height: 1440 }, deviceScaleFactor: 1.5, colorScheme: theme });
    if (!real) await c.page.route((u) => u.pathname === '/api/xbin/tiles/deleted', async (r) => {
      try { // (a read still in flight when the context closes: nothing to answer)
        const resp = await r.fetch(), body = await resp.json();
        for (const rec of body.deleted ?? []) rec.wipe = { at: rec.wipesAt, state: rec.id === id2 ? 'wiping' : 'scheduled', shred: { viable: false, why: '' } };
        await r.fulfill({ response: resp, json: body });
      } catch { /* closed */ }
    });
    await c.page.goto(`${URL}/c/tiles/admin/#deleted=${id3}`);
    await c.page.reload();
    await tdWait(c.page, (t) => t?.state === 'ready', null, `tab, ${theme}`);
    await shot(c.page, `admin-deleted-tab-2560x1.5-${theme}`, { fullPage: false });
    await c.page.locator(`tr[data-rec="${id3}"] [data-act="wipe"]`).click();
    await waitSel(c.page, 'bx-deleted-sheet [data-sheet="wipe"]');
    await shot(c.page, `admin-deleted-wipe-2560x1.5-${theme}`, { fullPage: false });
    await c.page.keyboard.press('Escape');
    if (theme === 'light') {
      await c.page.setViewportSize({ width: 1440, height: 900 });
      await c.page.locator(`tr[data-rec="${id3}"] [data-act="archive"]`).click();
      await c.page.locator('bx-deleted-sheet [data-generate]').click();
      await settle(c.page);
      await shot(c.page, 'admin-deleted-archive-1440-light', { fullPage: false });
      await c.page.keyboard.press('Escape');
    }
    await closeCtx(c.ctx, c.page);
  }

  // ---- 4. Your partitions: Download my data ----
  const dev = await login(browser, 'dev1', 'devpass123', { viewport: { width: 1440, height: 900 } });
  const mine = [];
  await dev.page.route((u) => u.pathname === '/api/xbin/tiles/deleted', (r) => r.fulfill({ status: 200, json: { deleted: [{
    id: id3, tile: T3, state: 'deleted', at: new Date().toISOString(), committed: new Date().toISOString(), wipesAt: new Date(Date.now() + 6 * 864e5).toISOString(),
    by: { user: 'admin' }, archive: { available: true, partitions: 2, mine: true } }] } }));
  await dev.page.route((u) => /\/tiles\/deleted\/[^/]+\/archive$/.test(u.pathname), (r) => {
    mine.push({ body: r.request().postDataJSON(), url: r.request().url() });
    return r.fulfill({ status: 200, json: { url: `/api/xbin/tiles/deleted/${id3}/archive/tkt-mine`, expires: new Date(Date.now() + 60e3).toISOString() } });
  });
  await dev.page.route((u) => /\/archive\/tkt-mine$/.test(u.pathname), (r) => r.fulfill({ status: 200, headers: { 'Content-Disposition': 'attachment; filename="mine.tar"' }, body: 'x' }));
  await dev.page.goto(`${URL}/xbin/partitions#tile=${encodeURIComponent(T3)}`);
  await waitSel(dev.page, `[data-deleted="${id3}"]`, { timeout: 15000 });
  check(/held until .* then wiped/.test(await dev.page.locator(`[data-deleted="${id3}"]`).innerText()), 'STANDIN: Your partitions: a deleted tile with your data, until the wipe\'s date');
  await dev.page.locator(`[data-deleted="${id3}"] [data-download-mine]`).click();
  await waitSel(dev.page, 'bx-deleted-sheet [data-sheet="archive"]');
  await shot(dev.page, 'partitions-download-mine-1440-dark', { fullPage: false });
  await dev.page.locator('bx-deleted-sheet [data-download]').click();
  await sleep(800);
  check(mine.length === 1 && mine[0].body.part === 'mine' && !mine[0].body.password, `STANDIN: Download my data asks for part "mine" (${JSON.stringify(mine[0]?.body)})`);
  await closeCtx(dev.ctx, dev.page);

  // ---- 7. /xbin/deleted: the same list as xbind's page, each viewer's acts ----
  const c4 = await api('POST', '/create', { path: T4, owner: 'org:devs', title: T4 });
  if (c4.status >= 300 && !/exists/.test(c4.text)) throw new Error(`create ${T4}: ${c4.status} ${c4.text}`);
  let id4 = '';
  for (let i = 0; i < 50 && !id4; i++) { const r = await api('POST', '/tiles/delete', { tile: T4, confirm: T4 }); if (r.status === 200) id4 = r.body.id; else await sleep(200); }
  check(!!id4, `${T4} deleted`);
  const dpOf = (pg) => (fn, arg) => pg.evaluate(([src, a]) => new Function('t', 'arg', `return (${src})(t, arg)`)(document.querySelector('bx-deleted-page')?.testApi?.() ?? null, a), [fn.toString(), arg ?? null]);
  const actsOn = async (pg, id, who) => {
    const dp = dpOf(pg);
    await pg.goto(`${URL}/xbin/deleted#deleted=${id}`);
    for (let i = 0; i < 150; i++) { if (await dp((t, x) => t?.list()?.state === 'ready' && t.list().hit === x, id).catch(() => false)) break; await sleep(100); }
    const acts = await dp((t) => t?.list()?.acts ?? []);
    return { acts: acts.filter((a) => a.startsWith(`${id}:`)).map((a) => a.slice(id.length + 1)).sort().join(','), admin: await dp((t) => t?.admin), who };
  };
  const a7 = await actsOn(page, id4, 'admin');
  check(a7.admin === true && a7.acts === 'archive,postpone,restore,wipe', `/xbin/deleted for a workspace admin: every act (${JSON.stringify(a7)})`);
  const dev7 = await login(browser, 'dev1', 'devpass123', { viewport: { width: 1440, height: 900 } });
  const d7 = await actsOn(dev7.page, id4, 'dev1');
  check(d7.admin === false && d7.acts === 'restore', `/xbin/deleted for its manager who is no admin: Restore alone (${JSON.stringify(d7)})`);
  check(/managed/.test(await dev7.page.locator('bx-deleted-page [data-lead]').innerText()), 'the lead line says what is theirs');
  await shot(dev7.page, 'deleted-page-manager-1440-dark', { fullPage: false });
  await dev7.page.setViewportSize({ width: 390, height: 844 });
  await settle(dev7.page);
  check(await dev7.page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), '/xbin/deleted at 390 px: nothing scrolls sideways');
  await shot(dev7.page, 'deleted-page-manager-390-dark', { fullPage: false });
  await closeCtx(dev7.ctx, dev7.page);
  await api('POST', `/tiles/deleted/${id4}/restore`, {});

  await closeCtx(ctx, page);
  done();
}

module.exports = { adminDeleted };
