// hack/ui-harness/passes/apphelp.js — the iOS app's help screenshots ("where
// do I find the QR code?"): the settings window (the top bar's settings
// chip, D341) with Devices and "Add a device" ringed, and the add flow's
// QR code and address field in it. Phone-friendly crops (about 1200 px wide at 2×) in the
// shell's dark theme, as dev1 of the seeded workspace; the enrollment answer
// is stubbed to a fixed code at https://xbin.example.com, so no harness
// address shows and the PNGs change only when the shell does.
// hack/ui-harness/app-help-shots.sh runs this pass on a fresh seed and
// copies the two PNGs into native/ios/App/Resources/Help/ (native/AGENTS.md
// → "The help screenshots").
const { execFileSync } = require('child_process');
const { OUT, login, closeCtx, settle, sh, waitSel, openShell, usePersonalScreen, checker, log } = require('../lib');

const ORIGIN = 'https://xbin.example.com';
const CODE = 'XBINHELPSCREENSHOTXBINHELP'; // 26 × [A-Z2-7], like a real code
const LINK = `xbin://enroll?u=${encodeURIComponent(ORIGIN)}&c=${CODE}`;
const W = 1280, H = 800, CROP = 600; // CSS px; the crop is the window's left part: its navigation and the section

// ring: numbered accent rings around page rects (help-screen callouts),
// drawn over the page for the screenshot and removed after — in the
// shell's own accent and accent ink, square like the rest of it (D184).
function ring(page, rects) {
  return page.evaluate((rs) => {
    for (const [i, r] of rs.entries()) {
      const d = document.createElement('div');
      d.className = 'help-ring';
      d.style.cssText = `position:fixed; z-index:99999; pointer-events:none; left:${r.x - 4}px; top:${r.y - 4}px;
        width:${r.width + 8}px; height:${r.height + 8}px; border:2px solid var(--bx-accent); border-radius:var(--bx-radius);
        box-shadow:0 0 0 4px color-mix(in srgb, var(--bx-accent) 28%, transparent); box-sizing:border-box`;
      const n = document.createElement('div');
      n.className = 'help-ring';
      n.textContent = String(i + 1);
      n.style.cssText = `position:fixed; z-index:99999; pointer-events:none; left:${r.x - 34}px; top:${r.y + r.height / 2 - 11}px;
        width:22px; height:22px; border-radius:var(--bx-radius); background:var(--bx-accent); color:var(--bx-accent-ink);
        font:var(--bx-font-number); line-height:22px; text-align:center; box-shadow:var(--bx-shadow-pop)`;
      document.body.append(d, n);
    }
  }, rects);
}

async function appHelp(browser) {
  const { check, done } = checker('appHelp');
  const { ctx, page } = await login(browser, 'dev1', 'devpass123', { viewport: { width: W, height: H }, deviceScaleFactor: 2, colorScheme: 'dark' });
  await page.evaluate(() => { try { localStorage.removeItem('xbin-phone-address'); } catch { /* none */ } });
  await openShell(page);
  await usePersonalScreen(page);
  // a bare canvas behind the menu and the panel (dev1's layout comes back after)
  const saved = await sh(page, (t) => t.openTiles.map((o) => ({ ...o })));
  await sh(page, (t) => { t.setGeom(() => []); return t.flushSave(); });
  await settle(page);

  // 1. the settings chip → the window; Devices, "Add a device"
  const chip = page.locator('bx-shell .top button.chip.settings');
  check((await chip.textContent()).trim() === 'settings', 'the top bar has the settings chip');
  await chip.click();
  await waitSel(page, 'bx-shell bx-settings nav button.item[data-id="devices"]');
  await page.locator('bx-shell bx-settings nav button.item[data-id="devices"]').click();
  await waitSel(page, 'bx-shell bx-settings [data-add-device]');
  const rect = (sel) => page.locator(sel).first().boundingBox();
  const [n, a, m] = [await rect('bx-shell bx-settings nav button.item[data-id="devices"]'), await rect('bx-shell bx-settings [data-add-device]'), await rect('bx-shell bx-settings .win')];
  await ring(page, [n, a]);
  await settle(page);
  const x = Math.max(0, m.x - 44), y = Math.max(0, m.y - 8);
  check(n.x - 36 >= x && a.x + a.width + 8 <= x + CROP, `the callouts fit the crop (${JSON.stringify({ n, a, m })})`);
  await page.screenshot({ path: `${OUT}/app-help-1-settings.png`, clip: { x, y, width: CROP, height: Math.ceil(Math.min(H - y, 300)) } });
  log('wrote app-help-1-settings.png');
  await page.evaluate(() => document.querySelectorAll('.help-ring').forEach((e) => e.remove()));

  // 2. "Add a device" shows the add flow in the section (stubbed code)
  await page.route('**/api/xbin/devices/enroll-code', (route) => route.fulfill({ status: 200, contentType: 'application/json',
    body: JSON.stringify({ code: CODE, origin: ORIGIN, url: LINK, expires: Math.floor(Date.now() / 1000) + 300 }) }));
  await page.locator('bx-shell bx-settings [data-add-device]').click();
  await waitSel(page, 'bx-devices [data-enroll] svg');
  check(await page.locator('bx-devices [data-addr]').inputValue() === ORIGIN, 'the address field shows the workspace address');
  const box = await rect('bx-devices [data-enroll]');
  const pad = 10;
  await page.screenshot({ path: `${OUT}/app-help-2-add-device.png`,
    clip: { x: box.x - pad, y: box.y - pad, width: box.width + 2 * pad, height: box.height + 2 * pad } });
  log('wrote app-help-2-add-device.png');
  try {
    const got = execFileSync('zbarimg', ['-q', '--raw', `${OUT}/app-help-2-add-device.png`], { encoding: 'utf8' }).trim();
    check(got === LINK, `the help QR code decodes to the example link (${got})`);
  } catch (e) { log('appHelp: zbarimg unavailable or failed — QR decode not checked:', e.message.split('\n')[0]); }
  await page.unroute('**/api/xbin/devices/enroll-code');
  await sh(page, (t) => t.closeSettings());
  await sh(page, (t, tiles) => { t.setGeom(() => tiles); return t.flushSave(); }, saved);
  await closeCtx(ctx, page);
  done();
}

module.exports = { appHelp };
