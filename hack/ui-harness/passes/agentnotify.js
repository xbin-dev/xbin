// hack/ui-harness/passes/agentnotify.js — covers D347: the agent template's
// notify_user through the real stack — xbind, llm-gw on hack/fakeopenai,
// the seeded apps/agent — and xbind's notification inbox:
//   1. a scheduled check whose condition is met: its run calls notify_user
//      (the scripted model calls it only when the run's prompt says nobody
//      watches the run) — one row in admin's inbox, important, opening the
//      run, under the automation's key; its answer under Automations;
//   2. one whose condition is not met: no row, its answer under
//      Automations all the same;
//   3. a triggered check likewise (POST /triggers/{id}/test);
//   4. admin opening the run: the card says what was sent, to whom, at what
//      level — and the row is read in the inbox (POST /runs/{id}/read →
//      xbin.ResolveNotification);
//   5. a conversation open in a window put aside (the tile pinned in the
//      top bar, hidden: D437) isn't looked at: what comes stays unread, and
//      is read once the window is back.
// Screenshot: agent-notify-card.png.
const { URL, login, sleep, sh, openShell, shot, checker, noGocryptfs } = require('../lib');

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
  const answerOf = async (run) => {
    const v = await api(`/runs/${run}/view?limit=50`);
    return ((v.body && v.body.messages) || []).filter((m) => m.role === 'assistant' && m.content).map((m) => m.content).join('\n');
  };
  const made = { schedules: [], triggers: [] };
  try {
    const before = (await rows()).length;
    // ---- 1. a scheduled check whose condition is met ----
    const sched = async (name, goal) => {
      const s = await api('/schedules', json('POST', { name, cron: '0 3 * * *', goal, mode: 'isolated' }));
      if (s.status !== 200) throw new Error(`POST /schedules: ${s.status} ${JSON.stringify(s.body)}`);
      made.schedules.push(s.body.id);
      const t = await api(`/schedules/${s.body.id}/trigger`, { method: 'POST' });
      if (t.status !== 200) throw new Error(`trigger: ${t.status} ${JSON.stringify(t.body)}`);
      // its run, under Automations, with its answer
      let seen = 'no run listed';
      return until(async () => {
        const p = await api(`/automations/schedule/${s.body.id}/runs`);
        const it = ((p.body && p.body.items) || [])[0];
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
      check(row.level === 'important' && row.sender === 'tile' && row.tile === 'apps/agent', `important, the tile's (${row.level}, ${row.sender}, ${row.tile})`);
      check(row.link === `c/apps/agent/#c=${met.run}` && row.group && row.group.key === `c=${met.run}`, `it opens the run and is grouped by it (${row.link}, ${row.group && row.group.key})`);
      check(row.ref === `notify:schedule:${met.sid}:acme-below-100` && row.state === 'unread', `under the automation's key, unread (${row.ref}, ${row.state})`);
    }
    // ---- 2. one whose condition is not met ----
    const unmet = await sched('Price watch (not met)', 'Check ACME\'s price; tell me if it is below 100. notify check: not met');
    check(unmet.said.includes('nothing to tell') && unmet.runs === 1, 'the unmet check\'s answer is under Automations');
    await sleep(1500);
    check((await rows()).length === before + 1, 'the unmet check notified nobody');
    // ---- 3. a triggered check likewise ----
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
      const after2 = await until(async () => { const r = await rows(); return r.length === before + 2 ? r : null; }, 'the triggered check\'s row');
      const trow = after2.find((r) => r.ref === `notify:trigger:${tr.body.id}:acme-below-100`);
      check(!!trow && trow.link === `c/apps/agent/#c=${t1.run}` && trow.level === 'important', `the met trigger's row opens its run (${trow && trow.link})`);
      await fire('notify check: not met');
      await sleep(1500);
      check((await rows()).length === before + 2, 'the unmet trigger notified nobody');
    }
    // ---- 4. admin opens the met run: the card says what was sent; the row is read ----
    await page.goto(`${URL}/c/apps/agent/#c=${met.run}`);
    await page.waitForSelector('.tcard[data-tool="notify_user"]', { timeout: 30000 });
    const card = await page.$eval('.tcard[data-tool="notify_user"]', (e) => e.textContent);
    check(card.includes('important → admin'), `the card says it went to admin, as important (${card.replace(/\s+/g, ' ').slice(0, 160)})`);
    await shot(page, 'agent-notify-card', { fullPage: false });
    const read = await until(async () => {
      const r = (await rows()).find((x) => x.ref === `notify:schedule:${met.sid}:acme-below-100`);
      return r && r.state === 'read' ? r : null;
    }, 'the row read once admin opened the run', 20000).catch(() => null);
    check(!!read, 'opening the run read its notification in the inbox');
    // ---- 5. a conversation in a window put aside ----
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
    for (const id of made.schedules) await api(`/schedules/${id}`, { method: 'DELETE' }).catch(() => {});
    for (const id of made.triggers) await api(`/triggers/${id}`, { method: 'DELETE' }).catch(() => {});
    await ctx.close();
  }
  return done();
}

module.exports = { agentNotify };
