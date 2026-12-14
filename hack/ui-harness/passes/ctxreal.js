// hack/ui-harness/passes/ctxreal.js — D332 against a REAL model: one
// workspace-agent session of twelve messages that make the agent look at
// the workspace (tool calls), with its page open, on an isolated xbind
// whose LLM connector's upstream is the endpoint JOURNEY_REAL_BASE names
// (the journey's boot, journey.js: a configured model list, as the owner's
// relay was set up; the key read by xbind from JOURNEY_REAL_KEYFILE, never
// by this pass). It records what the person sees and what was decided:
// the compaction steps (none expected: the model's window is listed), what
// the strip showed for the context and the window after each turn, the
// scope panel's rows, and the line after one /compact the person types.
// Nothing asserts what the model says. Writes out/ctx-real.json and
// screenshots out/ctx-real-*.png.
//
//   CTX_REAL_BASE, CTX_REAL_MODEL, CTX_REAL_KEYFILE  as journeyreal.js's
//                        JOURNEY_REAL_* (which run.sh --all doesn't pass on;
//                        a --shots run may use those)
//   CTX_REAL_QUOTA       tokens per person and day in the connector (default
//                        600000 here: the run stops there whatever happens)
//   CTX_REAL_KEEP        a folder the record and screenshots are copied to
//
// Needs HARNESS_ISOLATE=1 (the iso profile), bin/sealed; SKIPs without the endpoint.
'use strict';
const path = require('path');
const { fs, OUT, checker, log, shot, sleep } = require('../lib');
const J0 = require('./journey');

const DOCK = 'bx-agent-dock';
const TA = 'bx-chat-composer textarea';
const WSAGENT = 'xbin/wsagent';
const PERSON = { id: 'ada', password: require('crypto').randomBytes(12).toString('base64url') }; // (made per run, never logged)
const redact = (s) => String(s).replace(/\b(xbl_|xbs_|xbt_|sk-)[A-Za-z0-9_-]{8,}/g, '[redacted]').replace(/Bearer [A-Za-z0-9_.-]{12,}/g, 'Bearer [redacted]');

// twelve messages a person might send, each one the agent answers by looking (read-only tools)
const ASKS = [
  'What tiles do I have in this workspace? Look, then list them in one line each.',
  'Which of them are running right now, and is any of them failing? Check their status.',
  'Look at the welcome tile: what kind of tile is it, and what is its status? Don\'t call its API.',
  'What screens does my workspace have, and which tiles are on each?',
  'Do I have any terminals or coding agent sessions open? Check.',
  'Which orgs exist here and which of my tiles belong to them?',
  'Is there anything waiting for my approval? Look it up.',
  'Search the xbin docs: how does a tile get a backend? Answer in three sentences.',
  'Search the docs again: what is a binding, briefly?',
  'Look at the workspace map once more: has anything changed since you first looked?',
  'Check the admin tile\'s status and tell me its version if it says one. Look only, don\'t call its API.',
  'Summarise in four bullet points what you found in this conversation.',
];

async function ctxReal(browser) {
  const { check, skip, done } = checker('ctx-real');
  const env = (k) => process.env[`CTX_REAL_${k}`] || process.env[`JOURNEY_REAL_${k}`];
  const real = { base: env('BASE'), model: env('MODEL'), keyFile: env('KEYFILE'), quota: Number(env('QUOTA')) || 600000 };
  if (!real.base || !real.model || !real.keyFile) { skip('D332 against a real model: no CTX_REAL_BASE/_MODEL/_KEYFILE'); done(); return; }
  const why = J0.noJourney();
  if (why) { skip(`D332 against a real model: ${why}`); done(); return; }
  const X = await J0.boot('ctxreal', { real });
  const out = { turns: [], steps: [], chip: [], panel: {}, compactLine: '', usage: {}, notes: [] };
  const say = (s) => { out.notes.push(redact(s)); log(`ctxReal: ${redact(s)}`); };
  let ctx;
  try {
    const o = await J0.openPage(browser, 'ctxReal');
    ctx = o.ctx;
    const page = o.page;
    const J = J0.journey('real', () => page);
    const call = async (method, p, data) => { const r = await ctx.request.fetch(`${X.url}/api/xbin${p}`, { method, ...(data !== undefined ? { data } : {}), failOnStatusCode: false }); return { status: r.status(), data: await r.json().catch(() => null) }; };
    const agentAPI = async (p) => {
      const tok = await call('GET', `/frame-token?component=${encodeURIComponent(WSAGENT)}`);
      const r = await ctx.request.fetch(`${X.url}/api/${WSAGENT}${p}`, { headers: { 'X-XBin-Frame-Token': (tok.data && tok.data.token) || '' }, failOnStatusCode: false });
      return r.json().catch(() => null);
    };
    await J0.firstLogin(J, page, X);
    await J0.firstRunSheet(J, page, PERSON);
    await page.locator('button.chip.agent').click();
    await page.waitForSelector(`${DOCK}[open]`, { timeout: 30000 });
    const el = await page.waitForSelector(`${DOCK} iframe`, { state: 'attached', timeout: 60000 });
    const f = await el.contentFrame();
    await f.waitForSelector('.wsp-main[aria-busy="false"]', { timeout: 180000 });
    const models = await call('GET', '/llm/v1/models');
    say(`the connector's models: ${JSON.stringify(((models.data || {}).data || []).map((m) => ({ id: m.id, contextWindow: m.contextWindow, from: m.contextWindowFrom, described: m.described })))}; not read: ${JSON.stringify((models.data || {}).upstreams_not_read || [])}`);
    const session = async () => (((await agentAPI('/ws/sessions')) || {}).sessions || [])[0] || null;
    const chip = async () => f.$eval('.wsp-chip [data-context]', (e) => ({ text: e.textContent.trim(), title: e.title })).catch(() => null);

    // an approval the agent asked for docks where the input is (D302): the person sets it aside — nothing is decided
    const aside = async () => {
      if (!(await f.$('.wsp-compose[hidden]'))) return;
      say('an approval waited where the input is: set aside (nothing decided)');
      await page.click(`${DOCK} bx-agent-foot [data-foot-tell]`).catch(() => {});
      await f.waitForSelector('.wsp-compose:not([hidden])', { timeout: 10000 }).catch(() => {});
    };
    for (let i = 0; i < ASKS.length; i++) {
      await aside();
      await f.waitForFunction(() => { const c = document.querySelector('bx-chat-composer'); return c && !c.sending && !c.busy; }, null, { timeout: 300000 });
      await f.fill(TA, ASKS[i]);
      await f.press(TA, 'Enter');
      const t0 = Date.now();
      await sleep(1500);
      let s = null;
      for (let k = 0; k < 300; k++) { // up to 5 minutes a turn
        s = await session();
        if (s && !['running', 'queued'].includes(s.status)) break;
        await sleep(1000);
      }
      await sleep(2500); // (the page reads the connection again 1.5 s after the run's change)
      if (s && s.status === 'error') { // what went wrong, in the backend's words (the newest error step)
        const v = (await agentAPI(`/runs/${s.id}/view?limit=20`)) || {};
        const errs = (v.steps || []).filter((x) => x.kind === 'error');
        say(`turn ${i + 1} ended in an error: ${errs.length ? String(errs[errs.length - 1].detail).slice(0, 600) : '(no error step)'}`);
      }
      const c = await chip();
      out.turns.push({ n: i + 1, status: s && s.status, sec: Math.round((Date.now() - t0) / 1000), chip: c && c.text });
      out.chip.push(c);
      say(`turn ${i + 1}: ${s && s.status} after ${Math.round((Date.now() - t0) / 1000)} s; the strip: ${c ? `${c.text} — ${c.title}` : '(none)'}`);
      if (i === 0 || i === ASKS.length - 1) await shot(page, `ctx-real-turn${i + 1}`, { fullPage: false });
    }
    const s = await session();
    const view = (await agentAPI(`/runs/${s.id}/view?limit=200`)) || {};
    const steps = (view.steps || []).filter((x) => x.kind === 'compaction').map((x) => { try { return JSON.parse(x.detail); } catch { return { raw: x.detail }; } });
    out.steps = steps;
    const calls = (view.messages || []).flatMap((m) => (m.toolCalls || m.tool_calls || []).map((t) => (t.function || {}).name)).filter(Boolean);
    say(`twelve messages: ${calls.length} tool calls (${[...new Set(calls)].join(', ')}); ${steps.length} compaction step(s)`);
    check(steps.length === 0, `no compaction in twelve turns on a listed window (${steps.length}: ${JSON.stringify(steps).slice(0, 400)})`);
    check(calls.length >= 12, `the messages made tool calls (${calls.length})`);
    const failed = out.turns.filter((t) => t.status === 'error').map((t) => t.n);
    check(!failed.length, `every turn ended without an error (${failed.length ? `turns ${failed.join(', ')} did not — a quota? out/ctx-real.json says why` : 'all twelve'})`);

    // the scope panel: the context and the window, each a row, and the budget's sentence
    await f.click('.wsp-chip');
    await f.waitForSelector('.wsp-scope [data-budget]', { timeout: 15000 });
    const txt = (sel) => f.$eval(sel, (e) => e.textContent.replace(/\s+/g, ' ').trim()).catch(() => '');
    out.panel = { ctx: await txt('.wsp-scope [data-ctx]'), window: await txt('.wsp-scope [data-window]'), budget: await txt('.wsp-scope [data-budget]') };
    say(`the scope panel: ${JSON.stringify(out.panel)}`);
    check(/as its provider lists it/.test(out.panel.window), `the window is the provider's (${out.panel.window})`);
    await shot(page, 'ctx-real-scope', { fullPage: false });
    await f.press('.wsp-scope', 'Escape').catch(() => {});
    await f.click('.wsp-chip').catch(() => {}); // (closed, whichever way it was)
    await sleep(500);
    if (await f.$('.wsp-scope')) await f.click('.wsp-chip');

    // the person's /compact: the line says why
    await aside();
    await f.waitForFunction(() => { const c = document.querySelector('bx-chat-composer'); return c && !c.sending && !c.busy; }, null, { timeout: 120000 });
    await f.fill(TA, '/compact');
    await f.focus(TA);
    await f.press(TA, 'Escape');
    await f.press(TA, 'Enter');
    await f.waitForSelector('.wsp-compacted, .bxc-notice', { timeout: 180000 }).catch(() => null);
    for (let k = 0; k < 120 && !out.compactLine; k++) {
      out.compactLine = await f.$$eval('.wsp-main .bxc-row', (rs) => rs.map((r) => r.innerText.replace(/\s+/g, ' ').trim()).filter((t) => /^Earlier turns were summarised/.test(t)).pop() || '');
      if (!out.compactLine) await sleep(1000);
    }
    say(`after /compact the line reads: ${out.compactLine}`);
    check(/^Earlier turns were summarised because you asked/.test(out.compactLine), `the line says why (${out.compactLine})`);
    const sumb = await f.$('.wsp-compacted .wsp-sumb');
    if (sumb) await sumb.click();
    await sleep(800);
    await shot(page, 'ctx-real-compacted', { fullPage: false });
    const usage = (await call('GET', '/llm/usage')).data || {};
    out.usage = usage.totals || {};
    say(`usage: ${JSON.stringify(out.usage)}`);
  } catch (e) {
    say(`stopped: ${String(e.message || e).split('\n').slice(0, 3).join(' ')}`);
    check(false, `the run went to its end (${String(e.message || e).split('\n')[0].slice(0, 200)})`);
  } finally {
    fs.writeFileSync(path.join(OUT, 'ctx-real.json'), redact(JSON.stringify(out, null, 1)) + '\n');
    // CTX_REAL_KEEP: a folder the record and the screenshots are copied to (a green run's tree is removed)
    if (process.env.CTX_REAL_KEEP) {
      fs.mkdirSync(process.env.CTX_REAL_KEEP, { recursive: true });
      for (const n of fs.readdirSync(OUT).filter((x) => x.startsWith('ctx-real'))) fs.copyFileSync(path.join(OUT, n), path.join(process.env.CTX_REAL_KEEP, n));
    }
    if (ctx) await ctx.close().catch(() => {});
    await X.stop();
  }
  done();
}

module.exports = { ctxReal };
