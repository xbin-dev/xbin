// hack/ui-harness/passes/agentnotify.js — covers D347, D438: what the agent
// template tells a person, through the real stack — xbind, llm-gw on
// hack/fakeopenai, the seeded apps/agent — and xbind's notification inbox:
//   1. a scheduled check whose condition is met: its run calls notify_user
//      (the scripted model calls it only when the run's prompt says nobody
//      watches the run) — one row in admin's inbox, important, opening the
//      run, under the automation's key; its answer under Automations;
//   2. one whose condition is not met: no row, its answer under
//      Automations all the same;
//   3. a triggered check likewise (POST /triggers/{id}/test);
//   4. admin opening the run and looking at it again: the card says what was
//      sent, to whom, at what level, and that it isn't done; the row is
//      opened, and stands and counts as before; a later run of the same
//      check that finds it settled ends it, and the card, open all the while,
//      says so; the triggered one admin ends on its card;
//   5. an approval: it stands while its conversation is looked at, and goes
//      once it is answered there; a question answered likewise;
//   6. a turn that finished while nobody looked: quiet, not counted, over
//      once it is looked at;
//   7. a conversation open in a window put aside (the tile pinned in the
//      top bar, hidden: D437) isn't looked at: what comes stays unread, and
//      is read once the window is back.
// Screenshots: agent-notify-{card,done,mobile}-<theme>.png.
const { URL, THEME, login, sleep, sh, openShell, shot, checker, noGocryptfs } = require('../lib');

const API = `${URL}/api/xbin`;
const json = (method, body) => ({ method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });

async function until(fn, label, timeout = 30000) {
  const end = Date.now() + timeout;
  for (;;) {
    const v = await fn().catch(() => null);
    if (v) return v;
    if (Date.now() > end) throw new Error(`timed out: ${label}`);
    await sleep(150);
  }
}

async function agentNotify(browser) {
  const { check, skip, done } = checker('agent-notify');
  if (noGocryptfs()) { skip(`apps/agent is held: ${noGocryptfs()}`); return done(); }
  if (!process.env.FAKEOPENAI_ADDR) { skip('no FAKEOPENAI_ADDR (run.sh sets it): the agent has no scripted model'); return done(); }
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1300, height: 900 } });
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto(`${URL}/c/apps/agent/`);
  await page.waitForSelector('#msg', { timeout: 30000 });
  // the agent's own API, as its page calls it (xbin.fetch: the frame's token)
  const api = (path, opt) => page.evaluate(async ([path, opt]) => {
    const r = await xbin.fetch(`/api/apps/agent${path}`, opt || {});
    let body = null;
    try { body = await r.json(); } catch { /* none */ }
    return { status: r.status, body };
  }, [path, opt]);
  // admin's inbox, in their own signed-in session
  const rows = async () => ((await (await ctx.request.get(`${API}/notifications?view=all&tile=apps/agent&limit=500`)).json()).items || [])
    .filter((r) => r.kind === 'tile.notify');
  const rowOf = async (ref) => ((await (await ctx.request.get(`${API}/notifications?view=all&tile=apps/agent&limit=500`)).json()).items || []).find((r) => r.ref === ref) || null;
  const stateOf = (ref, state) => until(async () => { const r = await rowOf(ref); return r && r.state === state ? r : null; }, `${ref} ${state}`, 20000).catch(() => null);
  const counts = async () => (await ctx.request.get(`${API}/notifications/counts`)).json();
  // a conversation asked for, not opened: nobody looks at it
  const asked = async (text) => {
    const r = await api('/ask', json('POST', { text }));
    if (r.status !== 200) throw new Error(`POST /ask: ${r.status} ${JSON.stringify(r.body)}`);
    return r.body.runId ?? r.body.id;
  };
  const open = async (run) => { await page.goto('about:blank'); await page.goto(`${URL}/c/apps/agent/#c=${run}`); await page.waitForSelector('#msg', { timeout: 30000 }); };
  const answerOf = async (run) => {
    const v = await api(`/runs/${run}/view?limit=50`);
    return ((v.body && v.body.messages) || []).filter((m) => m.role === 'assistant' && m.content).map((m) => m.content).join('\n');
  };
  const made = { schedules: [], triggers: [] };
  let config = null; // the agent's own, to put back
  try {
    const before = (await rows()).length;
    // ---- 1. a scheduled check whose condition is met ----
    // sched makes a check and runs it once; again: one that is there, with another goal (not: the run it had)
    const sched = async (name, goal, again = 0, not = 0) => {
      const s = again ? await api(`/schedules/${again}`, json('PUT', { goal })) : await api('/schedules', json('POST', { name, cron: '0 3 * * *', goal, mode: 'isolated' }));
      if (s.status !== 200) throw new Error(`the schedule ${name}: ${s.status} ${JSON.stringify(s.body)}`);
      if (!again) made.schedules.push(s.body.id);
      const t = await api(`/schedules/${s.body.id}/trigger`, { method: 'POST' });
      if (t.status !== 200) throw new Error(`trigger: ${t.status} ${JSON.stringify(t.body)}`);
      // its run, under Automations, with its answer
      let seen = 'no run listed';
      return until(async () => {
        const p = await api(`/automations/schedule/${s.body.id}/runs`);
        const it = ((p.body && p.body.items) || []).find((x) => x.id !== not);
        if (!it) return null;
        const said = await answerOf(it.id);
        const v = await api(`/runs/${it.id}/view?limit=50`);
        seen = `run ${it.id} ${it.status}: ${JSON.stringify(((v.body && v.body.messages) || []).map((m) => [m.role, String(m.content || '').slice(0, 160), m.toolCalls ? String(m.toolCalls).slice(0, 200) : '']))}`;
        return /Told:|nothing to tell/.test(said) ? { sid: s.body.id, run: it.id, said, runs: p.body.items.length } : null;
      }, `the run of ${name}`, 60000).catch(async (e) => {
        // what the model was offered and told (fakeopenai's record of each request)
        const reqs = await (await fetch(`http://${process.env.FAKEOPENAI_ADDR}/debug/requests`)).json().catch(() => []);
        const last = (Array.isArray(reqs) ? reqs : reqs.requests || []).filter((q) => /notify check/.test(q.last || '')).pop() || {};
        throw new Error(`${e.message} — ${seen} — the model was offered ${JSON.stringify(last.tools || [])}, its prompt ${String(last.system || '').length} characters (first 4000)`);
      });
    };
    const met = await sched('Price watch (met)', 'Check ACME\'s price; tell me if it is below 100. notify check: met');
    // notify_user's sentence since D391: what is true — the row is listed; whether a phone got it is the person's
    check(met.said.includes("Told: Listed in admin's notifications as important."), `the met check's run called notify_user and was told what was sent (${met.said.slice(0, 120)})`);
    const after1 = await until(async () => { const r = await rows(); return r.length === before + 1 ? r : null; }, 'the met check\'s row');
    const row = after1.find((r) => r.title === 'ACME is below 100');
    check(!!row, 'one row in admin\'s inbox, titled as the model said');
    if (row) {
      check(row.level === 'important' && row.needs === true && row.sender === 'tile' && row.tile === 'apps/agent', `important, the tile's (${row.level}, ${row.sender}, ${row.tile})`);
      check(row.link === `c/apps/agent/#c=${met.run}` && row.group && row.group.key === `c=${met.run}`, `it opens the run and is grouped by it (${row.link}, ${row.group && row.group.key})`);
      check(row.ref === `notify:schedule:${met.sid}:acme-below-100` && row.state === 'unread', `under the automation's key, unread (${row.ref}, ${row.state})`);
    }
    // ---- 2. one whose condition is not met ----
    const unmet = await sched('Price watch (not met)', 'Check ACME\'s price; tell me if it is below 100. notify check: not met');
    check(unmet.said.includes('nothing to tell') && unmet.runs === 1, 'the unmet check\'s answer is under Automations');
    await sleep(1500);
    check((await rows()).length === before + 1, 'the unmet check notified nobody');
    // ---- 3. a triggered check likewise ----
    let fired = null;
    const tr = await api('/triggers', json('POST', { name: `prices ${Date.now()}`, source: 'push', sourceRef: 'apps/webhooks', match: 'price',
      goal: 'A price moved: {{text}}. Tell me if ACME is below 100.', dataClass: 'private' }));
    check(tr.status === 200 && tr.body && tr.body.id > 0, `a trigger (${tr.status})`);
    if (tr.body && tr.body.id) {
      made.triggers.push(tr.body.id);
      const fire = async (text) => {
        const v = await api(`/triggers/${tr.body.id}/test`, json('POST', { topic: 'price/acme', text }));
        if (!v.body || !v.body.accepted) throw new Error(`test: ${v.status} ${JSON.stringify(v.body)}`);
        return until(async () => { const s = await answerOf(v.body.runId); return /Told:|nothing to tell/.test(s) ? { run: v.body.runId, said: s } : null; }, `the trigger's run (${text})`, 60000);
      };
      const t1 = await fire('notify check: met');
      fired = { ref: `notify:trigger:${tr.body.id}:acme-below-100`, run: t1.run };
      const after2 = await until(async () => { const r = await rows(); return r.length === before + 2 ? r : null; }, 'the triggered check\'s row');
      const trow = after2.find((r) => r.ref === `notify:trigger:${tr.body.id}:acme-below-100`);
      check(!!trow && trow.link === `c/apps/agent/#c=${t1.run}` && trow.level === 'important', `the met trigger's row opens its run (${trow && trow.link})`);
      // (an event that finds it settled is another test's: this one stands until admin says so, below)
    }
    // ---- 4. admin opens the met run, and looks again: it stands; a later run finds it settled ----
    const ref = `notify:schedule:${met.sid}:acme-below-100`;
    const c0 = await counts();
    const line = () => page.$eval('.told', (e) => `${e.dataset.state}: ${e.innerText.replace(/\s+/g, ' ').trim()}`).catch(() => '');
    for (let look = 1; look <= 2; look++) {
      await open(met.run);
      await page.waitForSelector('.tcard[data-tool="notify_user"]', { timeout: 30000 });
      const row = await until(async () => { const r = await rowOf(ref); return r && r.opened ? r : null; }, 'the row opened', 20000).catch(() => null);
      const c = await counts();
      check(row && row.state === 'unread' && row.count === 1 && c.web === c0.web && c.app === c0.app, `look ${look}: the row is opened, and stands, and counts as before (${row && row.state}, ${JSON.stringify(c)} of ${JSON.stringify(c0)})`);
    }
    const card = await page.$eval('.tcard[data-tool="notify_user"]', (e) => e.textContent);
    check(card.includes('important → admin') && (await line()) === 'open: Not done yet Mark as done', `the card says it went to admin, as important, and isn't done (${card.replace(/\s+/g, ' ').slice(0, 160)}; ${await line()})`);
    await shot(page, `agent-notify-card-${THEME}`, { fullPage: false });
    const later = await sched('Price watch (met)', 'Check ACME\'s price; tell me if it is below 100. notify check: not met', met.sid, met.run);
    check(later.said.includes('Told: Ended acme-below-100: it is off their screens.'), `the next run finds it settled, and ends it (${later.said.slice(0, 160)})`);
    const ended = await stateOf(ref, 'resolved');
    const c1 = await counts();
    check(!!ended && ended.count === 1 && c1.web === c0.web - 1 && c1.app === c0.app - 1, `the row is resolved, off the web and the app (${ended && ended.state}, ${JSON.stringify(c1)})`);
    check(!!(await until(async () => (await line()) === 'done: Done', 'the open card done', 10000).catch(() => null)), `the card, open all the while, says so (${await line()})`);
    await shot(page, `agent-notify-done-${THEME}`, { fullPage: false });
    if (fired) { // the triggered one: admin says it is done, on its card, on a phone's width
      await page.setViewportSize({ width: 390, height: 844 });
      await open(fired.run);
      await page.waitForSelector('.told-do', { timeout: 30000 });
      await shot(page, `agent-notify-mobile-${THEME}`, { fullPage: false });
      await page.click('.told-do');
      check(!!(await stateOf(fired.ref, 'resolved')), 'Mark as done on its card resolves the row');
      check((await line()) === 'done: Done, by you', `…and the card says by whom (${await line()})`);
      await page.setViewportSize({ width: 1300, height: 900 });
    }
    // ---- 5. an approval, a question: they stand while looked at, and go with the answer in the chat ----
    config = (await api('/config')).body;
    await api('/config', json('PATCH', { approve: true }));
    for (const [text, kind, answer] of [
      ['call the welcome tile', 'tile.approval', async () => page.locator('.ask.approve button', { hasText: 'Approve' }).first().click()],
      ['ask me a day', 'tile.question', async () => { await page.fill('#msg', 'On Friday.'); await page.press('#msg', 'Enter'); }]]) {
      const run = await asked(text), at = `needs:${run}`;
      const told = await stateOf(at, 'unread');
      check(told && told.kind === kind && told.level === 'important' && told.needs === true, `${text}: ${kind}, important, waiting (${JSON.stringify(told && [told.kind, told.level, told.needs, told.title])})`);
      await open(run);
      const seen = await until(async () => { const r = await rowOf(at); return r && r.opened ? r : null; }, 'opened', 20000).catch(() => null);
      check(seen && seen.state === 'unread', `${text}: looked at, it stands (${seen && seen.state})`);
      await answer();
      check(!!(await stateOf(at, 'resolved')), `${text}: answered in the chat, it is gone`);
    }
    await api('/config', json('PATCH', { approve: !!(config && config.approve) }));
    config = null;
    // ---- 6. a turn that finished while nobody looked ----
    await open(met.run); // (admin looks at another one)
    const c2 = await counts(), quiet = await asked('hello');
    const fin = await stateOf(`done:${quiet}`, 'unread');
    const c3 = await counts();
    check(fin && fin.kind === 'tile.done' && fin.level === 'quiet' && fin.title.startsWith('Finished — ') && fin.body.startsWith('Hello from the fake model') && c3.web === c2.web && c3.app === c2.app,
      `a finished turn is quiet and not counted (${JSON.stringify(fin && [fin.kind, fin.level, fin.title, fin.body])}; ${JSON.stringify(c3)} of ${JSON.stringify(c2)})`);
    await open(quiet);
    check(!!(await stateOf(`done:${quiet}`, 'read')), 'looked at, it is over');
    // ---- 7. a conversation in a window put aside ----
    const P = 'apps/agent', layout = await (await ctx.request.get(`${API}/prefs/layout`)).json();
    await ctx.request.put(`${API}/prefs/layout`, { data: { ...layout, side: { ...layout.side, pins: [{ path: P }] } } });
    const S = await ctx.newPage();
    try {
      const asked = await api('/ask', json('POST', { text: 'hello from the window' }));
      const id = asked.body?.runId ?? asked.body?.id;
      const conv = async () => (await api(`/runs/${id}/view?limit=20`)).body, unread = async () => { const b = (await api('/conversations?limit=100')).body, r = (Array.isArray(b) ? b : b?.items || b?.runs || []).find((x) => x.id === id); return r ? (r.activityMs || 0) > (r.readMs || 0) : null; };
      const quiet = (n) => until(async () => { const v = await conv(); return v?.run?.status === 'idle' && (v.messages || []).filter((m) => m.role === 'assistant').length >= n ? v : null; }, `answer ${n}`, 60000);
      await quiet(1);
      await openShell(S);
      const pin = S.locator(`.pins .pin[data-pin="${P}"]`);
      await pin.click();
      const src = await until(() => sh(S, (t, p) => t.pinFrame(p)?.shadowRoot.querySelector('iframe')?.src, P), 'its window');
      const frame = await until(async () => S.frames().find((f) => f.url().split('#')[0] === src.split('#')[0]), 'its page');
      await frame.waitForSelector('#msg', { timeout: 30000 });
      await frame.evaluate((id) => { location.hash = `#c=${id}`; }, id);
      await until(async () => (await unread()) === false, 'read, open in the window');
      await pin.click();
      await until(async () => !(await sh(S, (t) => t.pinWindows[0].shown)), 'the window hidden');
      check(await S.locator('.pinw').evaluate((e) => e.getBoundingClientRect().right <= 0), 'a hidden window is out of view, not only undrawn');
      const sent = await api(`/runs/${id}/message`, json('POST', { text: 'and again' }));
      await quiet(2);
      await until(() => frame.evaluate(() => /and again/.test(document.body.textContent)), 'the hidden page has the message too');
      await sleep(600); // (what it did wrongly it did at once: the event that says the answer is there)
      check(sent.status < 300 && (await unread()) === true, 'what comes while it is hidden stays unread');
      await pin.click();
      const back = await until(async () => (await unread()) === false, 'read once the window is back', 15000).catch(() => false);
      check(!!back, 'and is read once the window is back');
    } finally { await S.close(); await ctx.request.put(`${API}/prefs/layout`, { data: layout }); }
    check(errors.length === 0, `no page errors (${errors.join(' | ')})`);
  } finally {
    if (config) await api('/config', json('PATCH', { approve: !!config.approve })).catch(() => {});
    for (const id of made.schedules) await api(`/schedules/${id}`, { method: 'DELETE' }).catch(() => {});
    for (const id of made.triggers) await api(`/triggers/${id}`, { method: 'DELETE' }).catch(() => {});
    await ctx.close();
  }
  return done();
}

module.exports = { agentNotify };
