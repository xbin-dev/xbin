// hack/ui-harness/passes/journeyreal.js — the owner's UX benchmark with
// nothing scripted (plans/wsagent/real-model-run-2026-11-17.md): the same
// journey as journeyagent.js — a fresh install, the host's LLM, the first
// login, the first-run sheet, ONE prompt — "Make a tool that rolls dice and
// give it to a new assistant I can chat with." — but the model behind the
// workspace agent is a real one (the host file's upstream is the endpoint
// JOURNEY_REAL_BASE names, its key read by xbind from JOURNEY_REAL_KEYFILE)
// and the tile's coding agent is a real one from the rootfs, on the
// workspace's LLM connector. The pass drives what a person would: Review…,
// the ticks, Apply, every permission request in the dock's Needs you, and
// at the end its own roll in the assistant.
//
// Nothing here asserts what the model says; it records what happened —
// every interaction through the same counter (journey.js), each stretch's
// wall time, where it stopped if it did — and writes out/journey-real.md,
// the conversation (out/journey-real-transcript.md) and the connector's
// usage. A place where the person had to do something the journey has no
// row for is a "dead-end" row.
//
//   JOURNEY_REAL_BASE     the upstream's base URL
//   JOURNEY_REAL_MODEL    the model's id at the upstream
//   JOURNEY_REAL_KEYFILE  a file holding the key (never the key)
//   JOURNEY_REAL_BUILD_MIN  how long the tile agent may build (default 25)
//   JOURNEY_REAL_HARNESS  hold the workspace to this coding agent (codex,
//                         opencode) instead of xbind's own pick
//   JOURNEY_REAL_QUOTA    tokens per person and day in the connector (default
//                         6000000): a loop can't run away with the endpoint
//   JOURNEY_REAL_MORE     after the journey, the agent mechanics' scenarios on
//                         the same xbind (journeyrealmore.js: "all" or a list)
//   JOURNEY_REAL_HOLD     keep the xbind up afterwards for the journeyRealMore
//                         pass (journeyrealmore.js)
//
// Needs HARNESS_ISOLATE=1 and `make sealed`; SKIPs without the endpoint.
'use strict';
const path = require('path');
const { fs, OUT, checker, log, sleep } = require('../lib');
const J0 = require('./journey');

const DOCK = 'bx-agent-dock';
const DLG = 'bx-agent-changes';
const TA = 'bx-chat-composer textarea';
const WSAGENT = 'xbin/wsagent';
const SAY = 'Make a tool that rolls dice and give it to a new assistant I can chat with.';
const PERSON = { id: 'ada', password: require('crypto').randomBytes(12).toString('base64url') }; // (made per run, never logged)
const redact = (s) => String(s).replace(/\b(xbl_|xbs_|xbt_|sk-)[A-Za-z0-9_-]{8,}/g, '[redacted]').replace(/Bearer [A-Za-z0-9_.-]{12,}/g, 'Bearer [redacted]').replace(/token=[0-9a-f]+/g, 'token=…');

async function journeyReal(browser) {
  const { check, skip, done } = checker('journey-real');
  const real = { base: process.env.JOURNEY_REAL_BASE, model: process.env.JOURNEY_REAL_MODEL, keyFile: process.env.JOURNEY_REAL_KEYFILE, quota: Number(process.env.JOURNEY_REAL_QUOTA) || undefined };
  if (!real.base || !real.model || !real.keyFile) { skip('the journey against a real model: no JOURNEY_REAL_BASE/_MODEL/_KEYFILE (hack/wsagent-real-run.sh sets them)'); done(); return; }
  const why = J0.noJourney();
  if (why) { skip(`the journey against a real model: ${why}`); done(); return; }
  const buildMs = Number(process.env.JOURNEY_REAL_BUILD_MIN || 25) * 60000;
  const X = await J0.boot('real', { real });
  const note = []; // what happened, for the write-up
  const say = (s) => { note.push(s); log(`journeyReal: ${redact(s)}`); };
  let ctx, keep = async () => {};
  try {
    const o = await J0.openPage(browser, 'journeyReal');
    ctx = o.ctx;
    const page = o.page;
    const J = J0.journey('real', () => page);
    const call = async (method, p, data, headers) => { const r = await ctx.request.fetch(`${X.url}/api/xbin${p}`, { method, ...(data !== undefined ? { data } : {}), ...(headers ? { headers } : {}), failOnStatusCode: false }); return { status: r.status(), data: await r.json().catch(() => null) }; };
    const t0 = Date.now();

    await J0.firstLogin(J, page, X);
    await J0.firstRunSheet(J, page, PERSON);
    const frame = async () => { const el = await page.waitForSelector(`${DOCK} iframe`, { state: 'attached', timeout: 60000 }); const f = await el.contentFrame(); await f.waitForSelector('.wsp-main[aria-busy="false"]', { timeout: 180000 }); return f; };
    await J.click('top bar: the workspace agent chip (opens the dock)', () => page.locator('button.chip.agent').click(), { note: 'the sheet no longer opens it (D276)' });
    const f = await J.wait('the agent\'s page is up', async () => { await page.waitForSelector(`${DOCK}[open]`, { timeout: 30000 }); return frame(); });
    // JOURNEY_REAL_HARNESS: hold the workspace to one coding agent (an admin's setting, made here through the API and
    // not counted: the journey's own default is whatever xbind resolves — the first the connector can serve)
    if (process.env.JOURNEY_REAL_HARNESS) {
      const r = await call('PUT', '/agents/policy', { harnesses: [process.env.JOURNEY_REAL_HARNESS] });
      say(`the workspace's coding agents held to ${process.env.JOURNEY_REAL_HARNESS} (PUT /agents/policy → ${r.status})`);
    }
    const provs = await call('GET', '/agent/providers');
    say(`coding agents here (GET /agent/providers): ${[].concat(provs.data || []).map((h) => `${h.id}${h.llm ? ` [llm ${JSON.stringify(h.llm).slice(0, 120)}]` : ''}`).join(', ')}`);

    // the agent's own API, as its page reads it: the conversation, for the transcript
    const agentAPI = async (p) => {
      const tok = await call('GET', `/frame-token?component=${encodeURIComponent(WSAGENT)}`);
      const r = await ctx.request.fetch(`${X.url}/api/${WSAGENT}${p}`, { headers: { 'X-XBin-Frame-Token': (tok.data && tok.data.token) || '' }, failOnStatusCode: false });
      return r.json().catch(() => null);
    };
    const conversation = async () => {
      const ss = await agentAPI('/ws/sessions');
      const s = ((ss && ss.sessions) || [])[0];
      if (!s) return { status: '', messages: [] };
      const v = await agentAPI(`/runs/${s.id}/view`);
      return { status: s.status, waiting: s.waiting || '', messages: (v && v.messages) || [] };
    };
    const lastSaid = (c) => { const a = c.messages.filter((m) => m.role === 'assistant' && String(m.content || '').trim()); return a.length ? a[a.length - 1].content : ''; };
    const tools = (c) => c.messages.flatMap((m) => (m.toolCalls || m.tool_calls || []).map((t) => (t.function || {}).name)).filter(Boolean);

    // the conversation, as the write-up quotes it — written however the journey ends
    keep = async () => {
      const c = await conversation().catch(() => ({ messages: [] }));
      const out = ['# journey real — the workspace agent\'s conversation', ''];
      for (const m of c.messages) {
        if (m.role === 'system') continue;
        const calls = (m.toolCalls || m.tool_calls || []).map((x) => `  → ${(x.function || {}).name} ${(x.function || {}).arguments}`).join('\n');
        const text = String(m.content || '');
        out.push(`${m.role === 'tool' ? `  ← ${m.name}` : m.role.toUpperCase()}: ${m.role === 'tool' && text.length > 4000 ? `${text.slice(0, 4000)}… [${text.length - 4000} more]` : text}`, calls, '');
      }
      fs.writeFileSync(path.join(OUT, 'journey-real-transcript.md'), redact(out.join('\n')) + '\n');
      const usage = (await call('GET', '/llm/usage')).data || {};
      say(`usage: ${JSON.stringify(usage.totals || {})}; by component: ${JSON.stringify((usage.rows || []).map((r) => ({ component: r.component, requests: r.requests, in: r.inputTokens, out: r.outputTokens })))}`);
      // the tile agent's own transcript, as xbind keeps it (its last lines)
      for (const s of [].concat((await call('GET', '/term/sessions?origin=agent&compact=1')).data || [])) {
        const d = (await call('GET', `/term/sessions/${s.id}`)).data || {};
        say(`tile agent ${s.provider} in ${s.cwd}: status ${s.status}, turn ${s.turn || ''}, last: ${String(s.last || d.last || '').slice(0, 400)}`);
      }
    };

    J.section('the one prompt');
    await J.field(`the agent: the prompt ("${SAY}")`, () => f.fill(TA, SAY));
    await J.key('the agent: Enter', () => f.press(TA, 'Enter'));
    const tPrompt = Date.now();
    let planned = false, asked = 0;
    await J.wait('the agent looks and proposes one plan', async () => {
      for (let i = 0; i < 720 && !planned; i++) { // up to 6 minutes
        planned = (await f.locator('.wsc-req[data-kind="changeset"]').count()) > 0;
        if (planned) break;
        const c = i % 8 === 7 ? await conversation() : null;
        if (c && c.status === 'waiting_input' && asked < 2) { // it asked instead of proposing: the person says go on (counted)
          asked++;
          say(`the agent asked before proposing: ${String(c.waiting).slice(0, 300)}`);
          await J.field('the agent: an answer to its question ("Yes — go ahead.")', () => f.fill(TA, 'Yes — go ahead with what you think is best.'));
          await J.key('the agent: Enter', () => f.press(TA, 'Enter'));
        } else if (c && c.status === 'idle' && lastSaid(c) && i > 40 && (await f.locator('.wsc-req[data-kind="changeset"]').count()) === 0) {
          const single = ((await call('GET', '/delegate/requests')).data || {}).requests || [];
          say(`the agent ended its turn without a plan (${single.length} single request(s) open). It said: ${lastSaid(c).slice(0, 600)}`);
          break;
        }
        await sleep(500);
      }
    });
    const c1 = await conversation();
    say(`first turn: ${((Date.now() - tPrompt) / 1000).toFixed(0)} s; tools called: ${tools(c1).join(' ')}`);
    check(planned, `the agent proposed ONE plan from the one prompt (${asked} question(s) first)`);
    const singles = ((await call('GET', '/delegate/requests')).data || {}).requests || [];
    check(singles.length === 0, `no single request beside the plan (${singles.length})`);
    if (!planned) { J.deadEnd('no plan to review: the journey stops here'); throw new Error('no plan'); }

    J.section('the one review');
    // D302: the turn ended — xbin shows the plan's review where the input is, the dock's foot: nothing to click to see it
    // (a turn still running keeps it a strip: the wait covers the model's closing words)
    await J.wait('the plan\'s review, where the input is', () => page.waitForSelector(`${DLG} [role="dialog"][data-view="review"]`, { timeout: 180000 }));
    const lines = await page.$$eval(`${DLG} .item .line > span:first-child`, (els) => els.map((e) => e.textContent.trim()));
    say(`the plan, in xbind's words: ${JSON.stringify(lines)}`);
    const ticks = await page.$$eval(`${DLG} .item`, (els) => els.map((e) => ({ n: e.dataset.n, on: e.querySelector('input').checked, off: e.querySelector('input').disabled, admin: !!e.querySelector('[data-admin]') })));
    const start = (await page.locator(`${DLG} .item`).allInnerTexts()).map((t) => t.replace(/\s+/g, ' ')).find((t) => /Coding agent/.test(t)) || '';
    say(`the start line: ${start.slice(0, 500)}`);
    say(`the review's ticks as it opens: ${ticks.map((x) => `${x.n}${x.on ? '+' : '-'}${x.off ? '(off)' : ''}`).join(' ')}`);
    // every line the person wants is ticked, one click each: a line that starts unticked (an admin's, a warned one),
    // and a line that needs one of those — it is unticked with it, and ticking it back is the person's
    for (let round = 0; round < 8; round++) {
      const now = await page.$$eval(`${DLG} .item`, (els) => els.map((e) => ({ n: e.dataset.n, on: e.querySelector('input').checked, off: e.querySelector('input').disabled, admin: !!e.querySelector('[data-admin]'), warned: !!e.querySelector('[data-warning], .warn, .warning') })));
      const tk = now.find((x) => !x.on && !x.off);
      if (!tk) break;
      const first = ticks.find((x) => x.n === tk.n) || {};
      const why = tk.admin ? 'an admin\'s line: it starts unticked' : tk.warned ? 'a warned line: it starts unticked' : first.off ? 'it needs a line that started unticked' : 'it starts unticked';
      await J.click(`the review: tick line ${tk.n} (${why})`, () => page.check(`${DLG} .item[data-n="${tk.n}"] input`));
    }
    await page.screenshot({ path: path.join(J0.SHOTS, 'real-review.png') }).catch(() => {});
    await J.click(`the review: "Apply ${lines.length} changes…"`, async () => { await page.click(`${DLG} button[data-apply][aria-disabled="false"]`, { timeout: 20000 }); await page.waitForSelector(`${DLG} [role="dialog"]:is([data-view="results"], [data-view="stepup"])`, { timeout: 240000 }); });
    if ((await page.getAttribute(`${DLG} [role="dialog"]`, 'data-view')) === 'stepup') {
      await J.field('the review: the password (a sign-in older than ten minutes)', () => page.fill(`${DLG} #pw`, PERSON.password));
      await J.click('the review: apply', async () => { await page.click(`${DLG} button[data-apply][aria-disabled="false"]`); await page.waitForSelector(`${DLG} [role="dialog"][data-view="results"]`, { timeout: 240000 }); });
    }
    // the review: in the dock's foot (D302), or xbin's dialog over the workspace
    const results = await page.evaluate(() => { const f = document.querySelector('bx-shell').shadowRoot.querySelector('bx-agent-dock')?.shadowRoot.querySelector('bx-agent-foot');
      const r = ((f && f.shadowRoot.querySelector('bx-agent-changes')) || document.querySelector('bx-agent-changes')).shadowRoot; return [...r.querySelectorAll('.item')].map((e) => `${e.dataset.n}:${(e.querySelector('[data-result]') || { dataset: {} }).dataset.result || '?'}${e.querySelector('[data-error]') ? ` (${e.querySelector('[data-error]').textContent.trim().slice(0, 200)})` : ''}`).join(' '); });
    say(`Apply: ${results}`);
    const applied = !/failed|refused|skipped/.test(results);
    check(applied, `every chosen line applied or waits (${results})`);
    if (!applied) {
      await page.screenshot({ path: path.join(J0.SHOTS, 'real-apply-failed.png') }).catch(() => {});
      J.deadEnd(`a line of the plan was not applied: ${results}`);
      await page.click(`${DLG} button[data-close]`, { timeout: 3000 }).catch(() => {});
    } else {
      await page.waitForFunction(() => { const f = document.querySelector('bx-shell').shadowRoot.querySelector('bx-agent-dock')?.shadowRoot.querySelector('bx-agent-foot');
        return !document.querySelector('bx-agent-changes') && !(f && f.shadowRoot.querySelector('bx-agent-changes')); }, null, { timeout: 15000 }).catch(() => {});
    }
    const tApplied = Date.now();
    // D301: the tile the plan made is on the screen (D281) and says that its coding agent is working on it
    try {
      const note = page.locator('bx-shell bx-frame .agent-note[data-state]').first();
      await note.waitFor({ state: 'visible', timeout: 60000 });
      say(`the new tile says so on itself after ${((Date.now() - tApplied) / 1000).toFixed(0)} s: "${(await note.innerText()).replace(/\s+/g, ' ').trim()}"`);
      await page.screenshot({ path: path.join(J0.SHOTS, 'real-tile-agent-note.png') }).catch(() => {});
    } catch (e) { say(`no agent note on a tile within 60 s of Apply (${String(e.message || e).split('\n')[0]})`); }

    J.section('the tile agent builds (its permission requests are the person\'s)');
    const sessions = async () => [].concat((await call('GET', '/term/sessions?origin=agent&compact=1')).data || []).filter((x) => x && x.kind !== 'shell');
    const bound = async () => { const b = ((await call('GET', '/bindings')).data || {}).bindings || {}; return Object.entries(b).find(([, v]) => v && v.mcp) || null; };
    let answers = 0, trayOpen = false, extra = 0, builtAt = 0, lastState = '';
    const deadline = Date.now() + buildMs;
    let quiet = 0;
    while (Date.now() < deadline) {
      const ss = await sessions();
      const state = ss.map((s) => `${s.provider}:${s.status}${s.pending ? `(${s.pending} waiting)` : ''}`).join(' ');
      if (state !== lastState) { say(`tile agent(s) at ${((Date.now() - tApplied) / 1000).toFixed(0)} s: ${state || 'none'}`); lastState = state; }
      // a permission request: answered in the dock's Needs you, "Allow always" where it is offered
      if (ss.some((s) => s.pending > 0 || s.status === 'waiting_permission')) {
        if (!(await page.locator(`${DOCK} button[data-needs][aria-expanded="true"]`).count())) { // the tray is closed: one click opens it
          await J.click('the dock: "Needs you"', () => page.click(`${DOCK} button[data-needs]`));
          trayOpen = true;
        }
        const card = page.locator(`${DOCK} bx-agent-permits .bxc-perm`).first();
        if (!(await card.count())) { await sleep(500); continue; } // the request is on its way to the tray
        const always = card.locator('button[data-kind="allow_always"]:not([disabled])'), once = card.locator('button.bxc-primary:not([disabled])');
        const btn = (await always.count()) ? always.first() : (await once.count()) ? once.first() : null;
        if (btn) {
          const label = (await btn.innerText()).trim();
          const what = (await card.innerText().catch(() => '')).replace(/\s+/g, ' ').slice(0, 140);
          const pid = await card.getAttribute('data-pid');
          await page.waitForSelector(`${DOCK} bx-agent-permits[armed]`, { timeout: 8000 }).catch(() => {});
          await J.click(`Needs you: "${label}" (${what}…)`, async () => { await btn.click(); await page.locator(`${DOCK} bx-agent-permits .bxc-perm[data-pid="${pid}"]`).waitFor({ state: 'detached', timeout: 20000 }); });
          answers++;
          continue;
        }
      }
      // anything else the agent files on the way (a single request): the person allows it once — a row by hand
      const open = (((await call('GET', '/delegate/requests')).data || {}).requests || []).filter((r) => r.state === 'pending');
      for (const r of open) {
        extra++;
        say(`an extra request beside the plan: ${r.kind} ${r.method || ''} ${r.target || ''} — "${String(r.summary || '').slice(0, 160)}" (allowed once, by API)`);
        await call('POST', `/delegate/requests/${r.id}/approve`, { grant: 'once' });
        J.hand(2, `an extra request the agent filed after the plan (${r.kind} ${r.method || ''} ${r.target || ''}): open it, Allow once`);
      }
      const b = await bound();
      if (b && !builtAt) { builtAt = Date.now(); say(`xbind applied the waiting binding ${((builtAt - tApplied) / 1000).toFixed(0)} s after Apply: ${b[0]}.mcp → ${b[1].mcp}`); }
      const c = await conversation();
      const idle = c.status !== 'running' && c.status !== 'queued' && ss.every((s) => s.status === 'idle' || s.status === 'ended' || s.status === 'exited');
      quiet = idle && (b || ss.length === 0 || ss.every((s) => s.status !== 'running')) ? quiet + 1 : 0;
      if (b && quiet >= 10) break; // bound, and everything at rest for ~20 s: the agent has said what it had to
      if (!b && quiet >= 60) { say('everything is at rest and nothing is bound: the build did not get there'); break; }
      await sleep(2000);
    }
    const tDone = Date.now();
    const cEnd = await conversation();
    const b = await bound();
    say(`the agent's last words: ${lastSaid(cEnd).slice(0, 1500)}`);
    say(`the agent's tools over the whole journey: ${tools(cEnd).join(' ')}`);
    check(!!b, `the assistant's mcp slot was bound by xbind once the tile agent's work declared the provide (${b ? `${b[0]} → ${b[1].mcp}` : 'not bound'})`);
    if (!b) J.deadEnd('the tile was not built into an MCP server the plan\'s waiting line could bind');
    if (trayOpen && answers === 0) say('the tray was opened and nothing was answered');
    const toDone = J.totals();

    let rolled = '';
    if (b) {
      J.section('the chat (the person\'s own try)');
      const assistant = b[0];
      await J.click('top bar: the workspace agent chip (closes the dock: it covers the tile)', () => page.locator('button.chip.agent').click());
      await J0.openFromSidebar(J, page, assistant);
      const pop = page.locator(`.pqpop[data-prompts-for="${assistant}"]`);
      await pop.waitFor({ timeout: 5000 }).catch(() => {});
      if (await pop.count()) await J.click('the popover: fold it (it covers the chat)', () => pop.locator('.pqx').click());
      const tf = await J0.tileFrame(page, assistant);
      await J.wait('the assistant\'s page is up', () => tf.waitForSelector('textarea#msg', { timeout: 600000 }));
      await J.field('the assistant: the message ("Roll a d20 for me.")', () => tf.locator('textarea#msg').fill('Roll a d20 for me.'));
      await J.click('the assistant: "Send"', () => tf.locator('button#send').click());
      rolled = await J.wait('the answer shows a roll made with the tool', async () => {
        // the chat folds the tool's call and the model words the roll as it likes ("Rolled 1d20: 7", "8 (1d20)"): it
        // is over when the assistant made a second model call (the first called the tool), the composer is back,
        // and the answer has stopped changing
        let lastAfter = '', same = 0;
        for (let i = 0; i < 360; i++) {
          const body = await tf.locator('body').innerText();
          const after = body.split('Roll a d20 for me.').pop();
          const waiting = /Waiting for the model|Stop\s+Send\s*$/.test(after);
          if (!waiting && after === lastAfter) same++; else same = 0;
          lastAfter = after;
          if (same >= 6 && i % 2 === 0) {
            const made = (((await call('GET', '/llm/usage')).data || {}).rows || []).filter((r) => r.component === assistant).reduce((a, r) => a + r.requests, 0);
            if (made >= 2) return after.replace(/\s+/g, ' ').slice(0, 400);
          }
          await sleep(500);
        }
        return '';
      }).catch(() => '');
      await page.screenshot({ path: path.join(J0.SHOTS, 'real-roll.png') }).catch(() => {});
      const diceCalls = (((await call('GET', '/llm/usage')).data || {}).rows || []).filter((r) => r.component === assistant).reduce((a, r) => a + r.requests, 0);
      say(`the assistant answered: ${rolled.slice(0, 300)} (${diceCalls} model calls of its own: a tool call makes it more than one)`);
      check(!!rolled && diceCalls >= 2, `the assistant called the tool its coding agent wrote and answered with a roll (${rolled.slice(0, 200)})`);
      if (!rolled) J.deadEnd('the assistant did not answer with a roll from the tool');
    }

    const usage = (await call('GET', '/llm/usage')).data || {};
    const t = J.write();
    const tot = usage.totals || {};
    // D315: the tile agent's first start was in a newborn encrypted home — xbind's journal has home.create … encrypted=true
    // before the session, the session came up (idle before any error or exit) and the start's error path was not taken
    const first = await firstStart(X, call);
    say(`the first start (D315): ${JSON.stringify(first)}`);
    const summary = { interactions: t.interactions, toDone: toDone.interactions, byHand: t.hand, deadEnds: t.deadEnds, questions: asked, permissionAnswers: answers, extraRequests: extra,
      secPromptToPlan: Math.round((tApplied - tPrompt) / 1000), secApplyToBound: builtAt ? Math.round((builtAt - tApplied) / 1000) : null, secApplyToRest: Math.round((tDone - tApplied) / 1000), secTotal: Math.round((Date.now() - t0) / 1000),
      requests: tot.requests, inputTokens: tot.inputTokens, outputTokens: tot.outputTokens, cachedTokens: tot.cachedTokens || 0, rolled: !!rolled, bound: !!b,
      homeCreatedEncrypted: first.homeCreatedEncrypted, firstStartCameUp: first.cameUp, startErrorPath: first.startErrorPath, provider: first.provider };
    say(`summary: ${JSON.stringify(summary)}`);
    say(`usage by component: ${JSON.stringify((usage.rows || []).map((r) => ({ component: r.component, model: r.model, requests: r.requests, in: r.inputTokens, out: r.outputTokens })))}`);
    await keep();
    fs.writeFileSync(path.join(OUT, 'journey-real-notes.md'), redact(note.map((n) => `- ${n}`).join('\n')) + '\n');
    fs.writeFileSync(path.join(OUT, 'journey-real-summary.json'), JSON.stringify(summary, null, 1) + '\n');
    // JOURNEY_REAL_MORE: the agent mechanics of v0.3.95, on this xbind and this person's browser (journeyrealmore.js)
    if (process.env.JOURNEY_REAL_MORE) {
      try {
        await require('./journeyrealmore').more({ url: X.url, dir: X.dir, page, ctx, person: PERSON, say, check, state: { assistant: b && b[0] } });
      } catch (e) { say(`the scenarios after the journey stopped: ${String(e.message || e).split('\n').slice(0, 3).join(' ')}`); check(false, 'the scenarios after the journey ran'); }
      fs.writeFileSync(path.join(OUT, 'journey-real-notes.md'), redact(note.map((n) => `- ${n}`).join('\n')) + '\n');
    }
  } catch (e) {
    say(`stopped: ${String(e.message || e).split('\n').slice(0, 3).join(' ')}`);
    await keep().catch(() => {});
    fs.writeFileSync(path.join(OUT, 'journey-real-notes.md'), redact(note.map((n) => `- ${n}`).join('\n')) + '\n');
    check(false, `the journey ran to its end (${String(e.message || e).split('\n')[0].slice(0, 200)})`);
  } finally {
    if (ctx) await ctx.close().catch(() => {});
    await hold(X);
    await X.stop();
  }
  done();
}

/**
 * firstStart(X, call): the tile agent's first start, as xbind's journal and
 * the session's events tell it (D315) — the home made encrypted before it,
 * the session idle before any error or exit, no start error said.
 */
async function firstStart(X, call) {
  const log = ['xbind.err', 'xbind.log'].map((f) => { try { return fs.readFileSync(path.join(X.dir, f), 'utf8'); } catch { return ''; } }).join('\n').split('\n');
  const homes = log.filter((l) => /home\.create/.test(l));
  const errs = log.filter((l) => /before it answered xbin|the agent did not start/.test(l));
  const out = { homeCreate: homes.slice(0, 3).map((l) => redact(l).slice(0, 300)), homeCreatedEncrypted: homes.some((l) => /encrypted=true/.test(l)), startErrorPath: errs.length > 0, startErrors: errs.slice(0, 3).map((l) => redact(l).slice(0, 400)) };
  // the tile agent's FIRST session, by xbind's own line for it ("agent session created" id=… cwd=… provider=…) — open
  // still, or (the agent ended it once it had reported: D321) in History. (Round two took the first row of the live
  // list, or else a History entry, read neither's id and asked for the events of "undefined": no statuses, and
  // firstStartCameUp read false though the agent had come up and built the tool.)
  const made = log.map((l) => /msg="agent session created" id=([0-9a-f]+) cwd=(\S+) provider=(\S+)/.exec(l)).find(Boolean);
  if (!made) return out;
  const [, id, cwd, provider] = made;
  Object.assign(out, { session: id, cwd, provider });
  const live = await call('GET', `/term/sessions/${encodeURIComponent(id)}/events?since=0`);
  const fromLive = live.status === 200;
  const evs = fromLive ? ((live.data || {}).events || []) : (((await call('GET', `/agent/history/${encodeURIComponent(id)}/events`)).data || {}).events || []);
  out.from = fromLive ? 'live' : 'history';
  const types = evs.map((e) => e.type || e.kind);
  const ev = evs.filter((e) => (e.type || e.kind) === 'status').map((e) => (e.data || {}).status);
  out.statuses = ev.slice(0, 12);
  out.turnsEnded = types.filter((t) => t === 'turn.end').length;
  out.answered = types.some((t) => t === 'message.delta' || t === 'tool.call');
  const iIdle = ev.indexOf('idle'), iBad = ev.findIndex((x) => x === 'error' || x === 'exited');
  // came up: idle before any error or exit, by its statuses (History keeps them too) — or, should a transcript hold no
  // status, a turn it answered and ended, with no start error said for it
  const startErr = log.some((l) => l.includes(id) && /before it answered xbin|the agent did not start/.test(l));
  out.cameUp = ev.length ? iIdle >= 0 && (iBad < 0 || iIdle < iBad) : out.answered && out.turnsEnded > 0 && !startErr;
  return out;
}

/**
 * hold(X): JOURNEY_REAL_HOLD — keep this xbind up for the journeyRealMore
 * pass: out/journey-real-hold.json says where and whose (a password made for
 * this run, mode 600; never the key), and a file journey-real-release beside
 * it lets it go (or JOURNEY_REAL_HOLD_MIN minutes, default 180).
 */
async function hold(X) {
  if (!process.env.JOURNEY_REAL_HOLD) return;
  const file = path.join(OUT, 'journey-real-hold.json'), release = path.join(OUT, 'journey-real-release');
  try { fs.rmSync(release, { force: true }); } catch { /* none */ }
  fs.writeFileSync(file, JSON.stringify({ url: X.url, dir: X.dir, ws: X.ws, person: PERSON }, null, 1) + '\n', { mode: 0o600 });
  log(`journeyReal: holding ${X.url} up (${file}); touch ${release} to let it go`);
  const until = Date.now() + Number(process.env.JOURNEY_REAL_HOLD_MIN || 180) * 60000;
  while (Date.now() < until && !fs.existsSync(release)) await sleep(2000);
  try { fs.rmSync(file, { force: true }); fs.rmSync(release, { force: true }); } catch { /* gone */ }
}

module.exports = { journeyReal };
