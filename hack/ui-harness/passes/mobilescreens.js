// hack/ui-harness/passes/mobilescreens.js — the xbin app's screens in the web
// shell (D348): a mobile screen the app writes into the layout pref (mode
// "mobile", parked, an icon, each tile's mobile placement, filed as
// #mobile:<id>) reaches the open shell and is no web screen — no tab, no
// row in a folder, not in its screens; the sidebar's Mobile screens group
// (P4) lists it with its emoji — and the shell's next save keeps it, every
// field as written; an org's mobile screen (PUT /screens/org mode "mobile")
// comes in orgMobile, never among the shell's web org screens, so it is no
// tab either (the group lists it); a
// layout of mobile screens alone gets a web Home beside them on the next
// load, and both are saved. The layout as it was comes back at the end.
const { URL, login, closeCtx, sh, waitFor, openShell, usePersonalScreen, sideView, checker, sleep } = require('../lib');

const NAME = 'Phone screen Q7', ORG_NAME = 'Org phone screen Q7';

async function mobileScreens(browser) {
  const { check, done } = checker('mobile-screens');
  const { ctx, page } = await login(browser, 'admin', 'admin');
  await openShell(page);
  await usePersonalScreen(page);
  await sh(page, (t) => t.flushSave());
  const prefs = `${URL}/api/xbin/prefs/layout`;
  const original = await (await ctx.request.get(prefs)).json();
  const phoneWrite = (layout) => ctx.request.put(prefs, { data: layout, headers: { 'X-Prefs-Writer': 'phone-app' } });
  const tile = (original.screens ?? []).flatMap((s) => s.tiles ?? [])[0]?.path ?? 'apps/welcome';
  const mobile = {
    id: 'mq7a', name: NAME, icon: '🚦', mode: 'mobile', parked: true,
    tiles: [{ path: tile, x: 0, y: 0, w: 576, h: 384, mobile: { i: 0, span: 4, rows: 3 } }],
    arrange: { mobile: { v: 1 } },
  };
  // a tab, or a row of the sidebar outside its Mobile screens view, naming text
  const inTabs = async (text) => (await page.locator('.tabs .tab').filter({ hasText: text }).count()) > 0;
  const inTree = async (text) => { let n = 0; for (const v of ['tiles', 'screens']) { await sideView(page, v); n += await page.locator('bx-side .item:not(.mobile)').filter({ hasText: text }).count(); } return n > 0; };
  const inGroup = async (id) => (await sideView(page, 'mobile'), await page.locator(`bx-side .item.mobile[data-mobile="${id}"]`).count()) > 0;

  // the app writes a mobile screen (and files it in a folder of its own kind)
  const side = { ...(original.side ?? {}), folders: [...(original.side?.folders ?? []), { id: 'fq7', name: 'Phone folder Q7', open: true, items: ['#mobile:mq7a'] }] };
  const put = await phoneWrite({ ...original, screens: [...(original.screens ?? []), mobile], side });
  check(put.ok(), `the app's layout write lands (${put.status()})`);
  let followed = true;
  try { await waitFor(page, (t) => (t.folderCtx('top').folders ?? []).some((f) => f.id === 'fq7'), null, { timeout: 6000, label: 'the shell follows the write' }); } catch { followed = false; }
  check(followed, 'the open shell followed the app\'s write (its folder shows)');
  await sleep(300);
  check(!(await sh(page, (t) => t.screens.some((s) => s.mode === 'mobile' || s.id === 'mq7a'))), 'the mobile screen is not among the shell\'s screens');
  check(!(await inTabs(NAME)) && !(await inTree(NAME)), 'no tab and no row of the tree (its folder\'s #mobile: item draws none) names the mobile screen');
  check(await inGroup('mq7a') && await page.locator('bx-side .item.mobile[data-mobile="mq7a"] .emo').textContent() === '🚦', 'the sidebar\'s Mobile screens group lists it, with its emoji');
  check(await sh(page, (t) => t.activeScreen) !== 'mq7a', 'the mobile screen is never the active one');

  // the shell's next save keeps it, as written
  const web = await sh(page, (t) => t.screens.find((s) => !s.parked)?.id);
  await sh(page, (t, id) => t.setScreen(id), web);
  await sh(page, (t) => t.flushSave());
  let saved = await (await ctx.request.get(prefs)).json();
  const kept = (saved.screens ?? []).find((s) => s.id === 'mq7a');
  check(JSON.stringify(kept) === JSON.stringify(mobile), `the shell's save keeps the mobile screen, every field (${JSON.stringify(kept)})`);
  check((saved.side?.folders ?? []).some((f) => (f.items ?? []).includes('#mobile:mq7a')), 'and its #mobile: folder item');

  // an org's mobile screen: in orgMobile, never a tab
  const orgs = await (await ctx.request.get(`${URL}/api/xbin/orgs`)).json().catch(() => null);
  const org = (Array.isArray(orgs) ? orgs : orgs?.orgs ?? [])[0]?.id;
  let orgID = null;
  if (org) {
    const r = await ctx.request.put(`${URL}/api/xbin/screens/org`, { data: { org, name: ORG_NAME, mode: 'mobile', icon: '📦', tiles: [] } });
    check(r.ok(), `an org mobile screen is made (${r.status()})`);
    orgID = (await r.json().catch(() => ({}))).id;
    const scr = await (await ctx.request.get(`${URL}/api/xbin/screens`)).json();
    check(!(scr.org ?? []).some((s) => s.id === orgID) && (scr.orgMobile ?? []).some((s) => s.id === orgID && s.icon === '📦'), 'GET /screens: in orgMobile, not in org');
    await page.reload();
    await openShell(page);
    check(!(await sh(page, (t, id) => t.orgScreens.some((s) => s.id === id), orgID)), 'the shell holds no org mobile screen');
    check(!(await inTabs(ORG_NAME)) && !(await inTree(ORG_NAME)), 'no tab and no tree row names the org mobile screen');
    check(await inGroup(orgID), 'the Mobile screens group lists it');
  } else {
    check(false, 'the harness seeds an org (orgs: none)');
  }

  // a layout of mobile screens alone: the shell seeds a web Home beside them
  const alone = await phoneWrite({ screens: [mobile], side: original.side ?? {} });
  check(alone.ok(), `a layout of the mobile screen alone lands (${alone.status()})`);
  await page.reload();
  await openShell(page);
  await sh(page, (t) => t.flushSave());
  const webNow = await sh(page, (t) => t.screens.map((s) => ({ id: s.id, mode: s.mode ?? '', parked: !!s.parked })));
  check(webNow.length >= 1 && webNow.every((s) => s.mode !== 'mobile'), `the shell shows a web screen of its own (${JSON.stringify(webNow)})`);
  saved = await (await ctx.request.get(prefs)).json();
  check((saved.screens ?? []).some((s) => s.id === 'mq7a') && (saved.screens ?? []).some((s) => s.mode !== 'mobile'),
    `saved: the seeded web screen and the mobile one (${(saved.screens ?? []).map((s) => `${s.id}:${s.mode ?? 'canvas'}`).join(', ')})`);
  check(!(await inTabs(NAME)), 'still no tab for the mobile screen');

  // tidy
  if (orgID) await ctx.request.delete(`${URL}/api/xbin/screens/org`, { data: { id: orgID, org } });
  const back = await phoneWrite(original);
  check(back.ok(), `tidy: the original layout back (${back.status()})`);
  await page.reload();
  await openShell(page);
  await closeCtx(ctx, page);
  done();
}

module.exports = { mobileScreens };
