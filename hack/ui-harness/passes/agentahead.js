// hack/ui-harness/passes/agentahead.js — the workspace agent is there when
// its person clicks (D415), on an xbind as an install runs one (journey.js
// boot: --isolate, no --dev, the release's builds), a new workspace:
//
//   given     the agent is given to a person by name: xbind starts it at
//             once, before they ever sign in; somebody who has one only
//             because everyone does gets nothing made
//   made      their shell, settled, has the dock made, closed, the agent's
//             page framed in it: drawn, asking its backend nothing. The
//             shell of a person who never opened theirs loads none of it
//   click     the chip shows it: the page takes text at once, by one answer
//             (POST /ws/boot), and a message is answered
//   race      a click at any moment while the shell makes the dock opens it
//             and leaves it open (the dock, made closed, once said so over
//             the click: the chip had to be pressed twice)
//   again     stopped as the idle stop does it, and xbind restarted: the
//             shell's load alone starts it again
//   compile   a stock builtin with a Go backend, imported, runs the
//             release's build: nothing was compiled in this workspace
//
// How long each takes is hack/wsagent-start-bench.mjs's to say: nothing
// here reads a clock. Needs HARNESS_ISOLATE=1 and `make sealed`.
'use strict';
const path = require('path');
const { fs, checker, sleep } = require('../lib');
const J0 = require('./journey');

const AGENT = 'xbin/wsagent', DOCK = 'bx-agent-dock';
const pass = () => require('crypto').randomBytes(12).toString('base64url'); // (made per run, never logged)

async function agentAhead(browser) {
  const { check, skip, done } = checker('agent-ahead');
  const why = J0.noJourney();
  if (why) { skip(`the workspace agent before the click: ${why}`); done(); return; }
  if (!fs.readdirSync(path.join(J0.REPO, 'bin/sealed')).some((n) => n.startsWith('tile-llm-gw-'))) throw new Error('bin/sealed has no build of llm-gw: xbind sealed-build --tiles (make sealed)');
  let X = await J0.boot('ahead', { vault: 'agent-ahead-passphrase' });
  const ctxs = [];
  const until = async (what, f, ms = 60000) => { for (const end = Date.now() + ms; Date.now() < end; await sleep(50)) { const v = await f(); if (v) return v; } check(false, `${what}: not within ${ms / 1000} s`); return null; };
  try {
    const root = async (method, p, body) => {
      const r = await fetch(X.url + p, { method, headers: { Authorization: `Bearer ${X.token}`, 'Content-Type': 'application/json' }, body: body ? JSON.stringify(body) : undefined });
      const t = await r.text();
      if (!r.ok) throw new Error(`${method} ${p}: ${r.status} ${t.slice(0, 300)}`);
      try { return JSON.parse(t); } catch { return t; }
    };
    const people = { ada: pass(), bob: pass() };
    for (const [id, password] of Object.entries(people)) await root('POST', '/api/xbin/users', { id, password, role: id === 'ada' ? 'admin' : 'user' });
    const running = async () => ((await root('GET', '/api/xbin/sandboxes')).sandboxes || []).filter((s) => JSON.stringify(s).includes(AGENT)).map((s) => s.partition || '?');

    // ---- given
    await root('PUT', '/api/xbin/delegate/workspace', { enabled: true });
    await root('PUT', '/api/xbin/access', { tile: AGENT, kind: 'user', id: 'ada', level: 'read' });
    await until('ada, given an agent by name, has it started before she signs in', async () => (await running()).includes('user:ada'));
    await root('PUT', '/api/xbin/delegate/workspace', { who: 'everyone' });

    const signIn = async (who) => {
      const { ctx, page } = await J0.openPage(browser, `agentAhead ${who}`);
      ctxs.push(ctx);
      await page.goto(`${X.url}/login`);
      await page.fill('input[name=username]', who);
      await page.fill('input[name=password]', people[who]);
      await Promise.all([page.waitForNavigation(), page.click('button')]);
      return { ctx, page };
    };
    const theFrame = (page) => page.frames().find((f) => f.url().includes(`/c/${AGENT}/`));
    const asked = (f) => f.evaluate((a) => performance.getEntriesByType('resource').map((e) => new URL(e.name).pathname).filter((p) => p.startsWith(`/api/${a}/`)).map((p) => p.slice(a.length + 5)), AGENT);
    const usable = (f) => f.waitForFunction(() => { const t = document.querySelector('#ws-page textarea'); return !!t && !t.disabled; }, null, { timeout: 60000 });

    // ---- made
    const ada = await signIn('ada');
    const f = await until('ada\'s shell makes the dock', async () => { const x = theFrame(ada.page); return x && (await x.evaluate(() => !!document.querySelector('#ws-loading')).catch(() => false)) ? x : null; });
    await ada.page.waitForLoadState('networkidle');
    check(await ada.page.locator(`${DOCK}[open]`).count() === 0 && await ada.page.locator(DOCK).count() === 1, 'the dock is made, and closed');
    check((await asked(f)).length === 0, `…and the page in it asked its backend nothing (${(await asked(f)).join(' ')})`);

    // ---- click
    await ada.page.click('.chip.agent');
    await usable(f);
    const calls = await asked(f);
    check(calls[0] === '/ws/boot' && calls.filter((c) => c === '/ws/boot').length === 1 && !calls.some((c) => c === '/ws/sessions' || c === '/ws/prefs' || /\/view$/.test(c)), `the chip shows it, by one answer (${calls.join(' ')})`);
    await f.fill('#ws-page textarea', 'hello');
    await f.press('#ws-page textarea', 'Enter');
    await f.getByText('Hello from the fake model.').first().waitFor({ timeout: 60000 });
    check(true, 'a message is answered');

    // ---- race
    const lost = [];
    for (const ms of [0, 0, 0, 5, 10, 20, 40, 80, 160, 320]) {
      const p = await ada.ctx.newPage();
      await p.goto(X.url);
      await p.locator('.chip.agent').waitFor({ timeout: 30000 });
      await sleep(ms);
      await p.click('.chip.agent');
      const x = await until(`clicked ${ms} ms after the chip showed: a page in the dock`, async () => theFrame(p));
      const ok = x && await usable(x).then(() => true, () => false);
      if (!ok || await p.locator(`${DOCK}[open]`).count() !== 1) lost.push(ms);
      await p.close();
    }
    check(lost.length === 0, `one click opens the dock, however early (not: ${lost.map((ms) => `${ms} ms`).join(', ') || 'none'})`);
    // …and its own close button, and the chip again, still do what they say
    await ada.page.locator(`${DOCK} header button`).last().click();
    await until('the dock closes', async () => await ada.page.locator(`${DOCK}[open]`).count() === 0, 5000);
    await ada.page.click('.chip.agent');
    await until('…and opens again', async () => await ada.page.locator(`${DOCK}[open]`).count() === 1, 5000);

    // ---- made: nothing for who never opened theirs
    const bob = await signIn('bob');
    await bob.page.locator('.chip.agent').waitFor({ timeout: 30000 });
    const st = await bob.page.evaluate(() => fetch('/api/xbin/delegate/state').then((r) => r.json()));
    await bob.page.waitForLoadState('networkidle');
    check(st.agent === AGENT && !st.ahead, `bob has an agent, as everyone does, and it isn't one to start ahead (${JSON.stringify({ agent: st.agent, ahead: st.ahead })})`);
    check(await bob.page.locator(DOCK).count() === 0 && !(await running()).includes('user:bob'), 'nothing of it is made or loaded for him');
    await bob.page.click('.chip.agent');
    const bf = await until('bob\'s first click', async () => theFrame(bob.page));
    await usable(bf);
    check((await bob.page.evaluate(() => fetch('/api/xbin/delegate/state').then((r) => r.json()))).ahead === true, '…until he opens it: from then on it is');

    // ---- again
    await ada.ctx.close(); await bob.ctx.close();
    for (const who of ['ada', 'bob']) await root('POST', '/api/xbin/partitions/stop', { tile: AGENT, partition: `user:${who}` });
    await until('both stopped', async () => (await running()).length === 0);
    const again = await signIn('ada');
    await until('ada\'s shell loads: hers is started again', async () => (await running()).includes('user:ada'));
    check(!(await running()).includes('user:bob'), '…hers alone');
    await again.ctx.close();
    await X.stop();
    X = await J0.boot('ahead', { vault: 'agent-ahead-passphrase', keep: true });
    check((await running()).length === 0, 'xbind restarted: it starts nobody\'s by itself');
    const after = await signIn('ada');
    await until('…and hers as her shell loads', async () => (await running()).includes('user:ada'));
    await after.page.click('.chip.agent');
    await usable(await until('the page in the dock', async () => theFrame(after.page)));

    // ---- compile
    await root('POST', '/api/xbin/builtins/import', { name: 'llm-gw' });
    const st1 = await until('llm-gw answers', async () => { const r = await fetch(`${X.url}/api/apps/llm-gw/config`, { headers: { Authorization: `Bearer ${X.token}` } }); return r.ok ? r.status : null; });
    const binaries = fs.readdirSync(path.join(X.ws, '.xbin'), { recursive: true }).filter((p) => /^build\/[^/]+\/bin$|^cache\/tile\/[^/]+\/go-build\/./.test(p));
    check(st1 === 200 && binaries.length === 0, `llm-gw runs, and nothing was compiled in this workspace (${binaries.slice(0, 3).join(' ')})`);
    // one byte of it changed: it is compiled, as any tile
    const main = path.join(X.ws, 'apps/llm-gw/backend/main.go');
    fs.appendFileSync(main, '\n// mine\n');
    const compiled = await until('changed, it is compiled as any tile is', async () => { try { return fs.readdirSync(path.join(X.ws, '.xbin/build'), { recursive: true }).some((p) => /^apps~llm-gw[^/]*\/bin$/.test(p)); } catch { return false; } }, 300000);
    if (compiled) check(true, 'one byte of it changed: compiled, as any tile is');
  } finally {
    for (const c of ctxs) await c.close().catch(() => {});
    await X.stop();
  }
  done();
}

module.exports = { agentAhead };
