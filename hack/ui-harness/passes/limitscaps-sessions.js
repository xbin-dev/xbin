// hack/ui-harness/passes/limitscaps-sessions.js — limitsCaps' part 7 (D320):
// the limits on open sessions per person, end to end against the real API
// (GET/PUT /api/xbin/limits/sessions…) with real sessions — the harness
// xbind runs terminals as plain shells, so dev1 opens them over /ws/term
// for nothing:
//   a. dev1 has 2 terminals open on apps/lim-mine; the admin console's
//      runtime → limits tab lists dev1 under the workspace's Sessions with
//      2 open, 32 (the default) — and the default and the total with the
//      use beside them;
//   b. the admin gives dev1 a limit of their own, 2, in the row's inline
//      edit (shot: sesslimits-edit-<theme>): the row says 2, own, at limit
//      (shot: sesslimits-workspace-<theme>), the API agrees;
//   c. dev1 opens a terminal on apps/lim-mine in their shell: refused, and
//      the terminal says which limit, whose and what to do (shot:
//      sesslimits-refusal-<theme>); an agent session's start is 409 with
//      the same words;
//   d. "Back to the default": 32 again, from the default;
//   e. dev1, org devs' admin, on /xbin/limits: devs' scope alone, settable;
//      they set 1 for each person on its tiles, open a session on
//      apps/lim-org, and the row says 1 open, 1, org, at limit (shot:
//      sesslimits-org-<theme>); mine?tile= gives the refusal in devs' words;
//   f. the admin's page shows both scopes (shot: sesslimits-page-<theme>);
//      at 480 px nothing scrolls sideways (shots: sesslimits-*-narrow-<theme>).
// The limits and dev1's sessions are put back at the end.
const { URL, fr, openShell, usePersonalScreen, openTile, settle, shotEl, sleep, THEME, gotoTab } = require('../lib');

const enc = encodeURIComponent;

async function sessionLimits({ A, D, api, dev1, check, until, TMINE, TORG }) {
  const wide = { width: 1600, height: 1000 }, narrow = { width: 480, height: 1000 };
  const json = async (r) => r.json().catch(() => ({}));
  const view = async (as = api) => json(await as('GET', '/limits/sessions'));
  const row = (v, scope, user) => (scope === 'workspace' ? v.workspace : (v.orgs ?? []).find((o) => o.org === scope))?.people?.find((p) => p.user === user);
  const reset = async () => {
    await api('PUT', '/limits/sessions', { perPerson: null, total: null });
    await api('PUT', '/limits/sessions', { org: 'devs', perPerson: null });
    await api('PUT', '/limits/sessions/people/dev1', { limit: null });
    await api('PUT', '/limits/sessions/people/dev1', { org: 'devs', limit: null });
  };
  const purge = async () => { // dev1's sessions on the two tiles
    for (const t of [TMINE, TORG]) {
      for (const s of await json(await dev1('GET', `/term/sessions?cwd=${enc(t)}`))) {
        if (s?.id) await D.ctx.request.delete(`${URL}/ws/term?session=${enc(s.id)}`);
      }
    }
  };
  // a session over the socket, left open when the socket closes (a session outlives it)
  const openSession = (page, cwd) => page.evaluate((c) => new Promise((res) => {
    const ws = new WebSocket(`${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/ws/term?cwd=${encodeURIComponent(c)}&gpu=none&api=1`);
    let opened = false;
    ws.onopen = () => { opened = true; setTimeout(() => ws.close(), 100); };
    ws.onclose = () => res(opened);
  }), cwd);
  try {
    await reset();
    await purge();
    await D.page.goto(`${URL}/xbin/limits`);
    for (let i = 0; i < 2; i++) check(await openSession(D.page, TMINE), `dev1's terminal ${i + 1} on ${TMINE} opens`);

    // ---- a. the admin console's limits tab ----
    await A.page.setViewportSize(wide);
    await gotoTab(A.page, 'limits', 'in force');
    const sec = A.page.locator('bx-admin-limits bx-session-limits');
    const ws = sec.locator('[data-scope=workspace]');
    const r1 = ws.locator('tr.row[data-person=dev1]');
    await until(async () => { await sec.locator('[data-refresh]').click(); return (await r1.locator('[data-open]').innerText()) === '2'; }, 'dev1\'s 2 sessions in the workspace\'s table');
    check(await r1.locator('[data-limit]').innerText() === '32' && await r1.locator('[data-source]').innerText() === 'default',
      'dev1: 2 open, 32, the default');
    const per = ws.locator('[data-setting="workspace|perPerson"]');
    check(/^32$/.test((await per.locator('[data-value]').innerText()).trim()) && /xbin’s default/.test(await per.innerText()) && /most open now: \d+/.test(await per.innerText()),
      `the default for each person with the use beside it (${(await per.innerText()).replace(/\s+/g, ' ')})`);
    const tot = ws.locator('[data-setting="workspace|total"]');
    check(/^64$/.test((await tot.locator('[data-value]').innerText()).trim()) && /open now: \d+/.test(await tot.innerText()), `the total with the use beside it (${(await tot.innerText()).replace(/\s+/g, ' ')})`);

    // ---- b. dev1's own limit, in the row's inline edit ----
    await r1.locator('[data-edit]').click();
    const ed = ws.locator('[data-editor="workspace|person|dev1"]');
    await ed.locator('input').fill('2');
    await settle(A.page);
    await shotEl(A.page, 'bx-admin-limits bx-session-limits', `sesslimits-edit-${THEME}`);
    await ed.locator('[data-save]').click();
    await until(async () => (await r1.locator('[data-source]').innerText()) === 'own', 'dev1\'s own limit in the row');
    check(await r1.locator('[data-limit]').innerText() === '2' && await r1.locator('[data-at]').count() === 1 && /at limit/i.test(await r1.locator('[data-at]').innerText()),
      'the row: 2 open, 2, own, at limit (a glyph, a word, a colour)');
    let v = await view();
    let rr = row(v, 'workspace', 'dev1');
    check(rr?.limit?.value === 2 && rr.limit.source === 'own' && rr.limit.by === 'user:admin' && rr.open === 2, `the API agrees (${JSON.stringify(rr)})`);
    await shotEl(A.page, 'bx-admin-limits bx-session-limits', `sesslimits-workspace-${THEME}`);
    await A.page.setViewportSize(narrow);
    await settle(A.page);
    await r1.locator('[data-edit]').click();
    await settle(A.page);
    await shotEl(A.page, 'bx-admin-limits bx-session-limits', `sesslimits-edit-narrow-${THEME}`);
    const sideA = await A.page.evaluate(() => document.documentElement.scrollWidth);
    check(sideA <= 480, `the admin tab at 480 px: no sideways scroll (${sideA}px)`);
    await ws.locator('[data-editor="workspace|person|dev1"] button.quiet').click(); // Cancel
    await A.page.setViewportSize(wide);

    // ---- c. dev1's next terminal is refused, and says why ----
    await D.page.setViewportSize(wide);
    await openShell(D.page);
    await usePersonalScreen(D.page);
    await openTile(D.page, TMINE);
    await fr(D.page, TMINE, (f) => f.open('term'));
    await fr(D.page, TMINE, (f) => f.newTerm());
    await fr(D.page, TMINE, (f) => { const p = f.pop; if (p && p.x + p.w > innerWidth - 8) f.setPop({ ...p, x: Math.max(8, innerWidth - p.w - 16) }); });
    const term = D.page.locator(`bx-frame[src="${TMINE}"] bx-terminal:not([session])`).first(); // the new tab's: no session
    const said = await until(async () => {
      const t = (await term.evaluate((el) => el.testApi().text()).catch(() => '')).replace(/\s+/g, ' ');
      return /not started:/.test(t) ? t : null;
    }, 'the refusal in dev1\'s terminal', 20000);
    check(/\[not started: you have 2 terminals and agent sessions open, your own limit in this workspace \(set by a workspace admin\): close some, or ask a workspace admin to raise it\]/.test(said),
      `the terminal says which limit, whose and what to do (${said.slice(-260)})`);
    await shotEl(D.page, `bx-frame[src="${TMINE}"] .pop`, `sesslimits-refusal-${THEME}`);
    const provs = await json(await dev1('GET', `/agent/providers?cwd=${enc(TMINE)}`));
    const prov = (Array.isArray(provs) ? provs : []).find((p) => !p.unavailable)?.id;
    if (prov) {
      const ag = await dev1('POST', '/term/sessions', { cwd: TMINE, kind: 'agent', provider: prov });
      const aj = await json(ag);
      check(ag.status() === 409 && /your own limit in this workspace/.test(aj.error ?? ''), `an agent session's start: 409 with the same words (${ag.status()} ${aj.error})`);
    } else check(false, `a coding agent to start on ${TMINE} (${JSON.stringify(provs).slice(0, 200)})`);
    await fr(D.page, TMINE, (f) => f.closeTab(f.tabs.length - 1)).catch(() => {});

    // ---- d. back to the default ----
    await r1.locator('[data-back]').click();
    await until(async () => (await r1.locator('[data-source]').innerText()) === 'default', 'dev1 back to the default');
    check(await r1.locator('[data-limit]').innerText() === '32' && await r1.locator('[data-at]').count() === 0, 'Back to the default: 32, from the default, not at limit');
    v = await view();
    check(row(v, 'workspace', 'dev1')?.limit?.source === 'default', 'the API agrees');

    // ---- e. dev1, org devs' admin, on /xbin/limits ----
    await D.page.goto(`${URL}/xbin/limits`);
    const dsec = D.page.locator('bx-limits-page bx-session-limits');
    const devs = dsec.locator('[data-scope="org:devs"]');
    await until(async () => (await devs.count()) === 1, 'devs\' scope on dev1\'s page');
    check(await dsec.locator('[data-scope=workspace]').count() === 0 && await dsec.locator('[data-scope]').count() === 1, 'dev1 governs devs\' scope alone (no workspace scope)');
    const dper = devs.locator('[data-setting="org:devs|perPerson"]');
    check(/no limit here: the workspace’s holds/.test(await dper.locator('[data-value]').innerText()), 'devs sets no limit for each person yet (one line: its scope is folded)');
    await dper.locator('[data-edit]').click();
    await devs.locator('[data-editor="org:devs|perPerson"] input').fill('1');
    await devs.locator('[data-editor="org:devs|perPerson"] [data-save]').click();
    await until(async () => (await dper.locator('[data-value]').innerText()).trim() === '1', 'devs\' 1 for each person');
    check(await openSession(D.page, TORG), `dev1's session on ${TORG} (devs') opens under 1`);
    const r2 = devs.locator('tr.row[data-person=dev1]');
    await until(async () => { await dsec.locator('[data-refresh]').click(); return (await r2.count()) === 1 && (await r2.locator('[data-open]').innerText()) === '1'; }, 'dev1\'s row on devs\' tiles');
    check(await r2.locator('[data-limit]').innerText() === '1' && await r2.locator('[data-source]').innerText() === 'org' && await r2.locator('[data-at]').count() === 1,
      'dev1 on devs\' tiles: 1 open, 1, org, at limit — the 2 elsewhere count for the workspace only');
    const mine = await json(await dev1('GET', `/limits/sessions/mine?tile=${enc(TORG)}`));
    check(/you have 1 terminal or agent session open on Devs's tiles, Devs's limit for each person \(set by an admin of Devs\)/.test(mine.tile?.refusal ?? ''),
      `mine?tile= gives the refusal in devs' words (${mine.tile?.refusal})`);
    const cant = await dev1('PUT', '/limits/sessions', { perPerson: 5 });
    check(cant.status() === 403, `dev1 can't set the workspace's (${cant.status()})`);
    await shotEl(D.page, 'bx-limits-page bx-session-limits', `sesslimits-org-${THEME}`);
    await D.page.setViewportSize(narrow);
    await settle(D.page);
    await shotEl(D.page, 'bx-limits-page bx-session-limits', `sesslimits-org-narrow-${THEME}`);
    const sideD = await D.page.evaluate(() => document.documentElement.scrollWidth);
    check(sideD <= 480, `dev1's page at 480 px: no sideways scroll (${sideD}px)`);
    await D.page.setViewportSize(wide);

    // ---- f. the admin's page: both scopes ----
    await A.page.goto(`${URL}/xbin/limits`);
    const asec = A.page.locator('bx-limits-page bx-session-limits');
    await until(async () => (await asec.locator('[data-scope]').count()) >= 2, 'the admin\'s scopes on the page');
    check(await asec.locator('[data-scope=workspace]').count() === 1 && await asec.locator('[data-scope="org:devs"] tr.row[data-person=dev1]').count() === 1,
      'the admin sees the workspace\'s scope and devs\' (dev1 in it)');
    await shotEl(A.page, 'bx-limits-page bx-session-limits', `sesslimits-page-${THEME}`);
    await A.page.setViewportSize(narrow);
    await settle(A.page);
    await shotEl(A.page, 'bx-limits-page bx-session-limits', `sesslimits-page-narrow-${THEME}`);
    const sideP = await A.page.evaluate(() => document.documentElement.scrollWidth);
    check(sideP <= 480, `the admin's page at 480 px: no sideways scroll (${sideP}px)`);
    await A.page.setViewportSize({ width: 1400, height: 900 });
    await D.page.setViewportSize({ width: 1400, height: 900 });
  } finally {
    await reset().catch(() => {});
    await purge().catch(() => {});
    await sleep(0);
  }
}

module.exports = { sessionLimits };
