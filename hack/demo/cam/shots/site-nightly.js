// shots/site-nightly.js — what keeps running: Ruth Achterberg (operations) on one
// screen, the nightly ops report its schedule delivered this morning — the
// verdict, the night's figures, the last fourteen nights — beside the team
// calendar. No code, no terminal: the website's still of an automation's
// result (S-16). The take gives her this screen for the still (two windows
// that fill a 1376 × 860 frame); a reset, or her next seeded sign-in, puts
// her own screens back.
'use strict';
const site = require('../site');

const SCREEN = { id: site.screenId('Ops'), name: 'Ops', tiles: [
  { path: 'apps/ops-report', x: 0, y: 0, w: 768, h: 688 },
  { path: 'apps/calendar', x: 768, y: 0, w: 384, h: 688 },
] };

module.exports = async (cam) => {
  await site.shoot(cam, 'nightly',
    "Ruth Achterberg (Head of Operations) on her Ops screen: last night's report, delivered by its 05:30 schedule, beside the team calendar",
    { settleMs: 1500 });
};

module.exports.description = "an automation's result: the nightly ops report beside the calendar";
module.exports.defaults = { who: 'ruth' };

module.exports.setup = async (cam) => {
  await cam.login(cam.args.who, site.password(cam));
  await site.pref(cam, 'settings', { fontSize: 15 });
  await site.api(cam, 'DELETE', '/api/xbin/prefs/theme');
  await site.pref(cam, 'layout', {
    screens: [SCREEN], active: SCREEN.id, side: { width: 216, collapsed: true, folders: [] },
    tabOrder: [SCREEN.id], hiddenOrg: {}, recent: [], drafts: {},
  });
  await cam.openShell();
  await cam.waitFor((t, id) => t.activeScreen === id, SCREEN.id, { timeout: 15000, label: 'screen Ops' });
  for (const p of SCREEN.tiles) await site.tile(cam, p.path, 'body', { timeout: 120000 });
  await cam.sleep(2500); // the report's chart draws once its page has its night
};
