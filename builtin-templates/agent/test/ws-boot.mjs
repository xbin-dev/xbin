// ws-boot.mjs — how the workspace agent's page opens (D415): boot.js and
// ws/store.js boot against the stubbed backend (test/ws-stub.mjs) with the
// one route that answers everything the page opens with, POST /ws/boot,
// made of the stub's own answers as the backend makes it of its routes'
// (_backend/ws_boot.go). What it pins:
//
//   - one answer is enough: nothing it holds is asked for again, the live
//     stream opens once, on the conversation in view;
//   - the page takes text and sends while which tiles and models are
//     connected is still being asked: xbin's connector holds nobody up;
//     models the answer left out are asked for after;
//   - a part it left out is asked for by itself; a conversation the chrome
//     names is shown in place of the answer's;
//   - every module of the page is fetched once: what ws/modules.js has
//     fetched ahead is what the imports then use;
//   - framed in a closed dock (display: none) it draws its loading state,
//     fetches its modules and asks its backend nothing; shown, it is the
//     page, by that one answer, with what was typed meanwhile.
//
//   node test/ws-boot.mjs        (needs playwright + a chromium build)
import { launch, checker } from './backend.mjs';
import { serveWs, WS_STUB, ORIGIN, fresh, SESSIONS, FULL, EMPTY, CONVERSATION, CARDS } from './ws-stub.mjs';

const { ok, done } = checker();
const browser = await launch();
const IDLE = fresh(SESSIONS).map((s) => ({ ...s, status: 'idle', agents: 0, requests: 0 }));
const SEED = (more = {}) => ({ sessions: IDLE, full: FULL, empty: EMPTY, views: { 1: CONVERSATION }, cards: { 1: CARDS }, ...more });

// BOOT(o): POST /ws/boot over the stub's routes. o.drop: parts it leaves out; o.noModels: the state's models are not known yet;
// o.hold: requests whose URL matches wait until window.__let()
const BOOT = (o) => {
  const raw = window.xbin.fetch;
  let let_; const gate = new Promise((r) => { let_ = r; }); window.__let = () => let_();
  window.xbin.fetch = async (u, opt = {}) => {
    if (o.hold && new RegExp(o.hold).test(u)) { window.__calls.push({ method: opt.method || 'GET', url: u, held: true }); await gate; }
    if (!(opt.method === 'POST' && /\/ws\/boot$/.test(u))) return raw(u, opt);
    const calls = window.__calls;
    window.__calls = []; // (its parts are the backend's own)
    const part = async (path) => { const r = await raw('/api/xbin/wsagent' + path); return r.ok ? r.json() : null; };
    const b = { state: await part('/ws/state'), sessions: await part('/ws/sessions'), prefs: await part('/ws/prefs') };
    b.session = (b.prefs && b.prefs.lastSession) || b.sessions.sessions.find((s) => s.main).id;
    b.view = await part(`/runs/${b.session}/view?limit=60&bytes=131072&compacted=1`);
    b.cards = await part(`/ws/sessions/${b.session}/cards`);
    if (!b.view.messages.length) b.empty = await part(`/ws/empty?session=${b.session}`);
    if (o.noModels) delete b.state.models;
    for (const k of o.drop || []) delete b[k];
    window.__calls = [...calls, { method: 'POST', url: u }];
    return new Response(JSON.stringify(b), { status: 200, headers: { 'Content-Type': 'application/json' } });
  };
};

async function open({ seed = SEED(), boot = {}, framed = false, clock = false, before } = {}) {
  const ctx = await browser.newContext({ viewport: { width: 840, height: 900 }, colorScheme: 'dark' });
  await serveWs(ctx);
  await ctx.route('http://dock.test/', (r) => r.fulfill({ contentType: 'text/html', body: `<!doctype html><title>dock</title><iframe style="display:none;width:480px;height:700px;border:0" src="${ORIGIN}/"></iframe>` }));
  await ctx.addInitScript(WS_STUB, seed);
  await ctx.addInitScript(BOOT, boot);
  if (before) await ctx.addInitScript(before);
  const page = await ctx.newPage();
  const errors = [], got = [];
  page.on('pageerror', (e) => errors.push(e.message));
  page.on('request', (r) => { if (r.url().endsWith('.js')) got.push(new URL(r.url()).pathname); });
  if (clock) await page.clock.install();
  await page.goto(framed ? 'http://dock.test/' : `${ORIGIN}/`);
  const f = framed ? await until(async () => page.frames().find((x) => x.url().startsWith(ORIGIN))) : page.mainFrame();
  return { ctx, page, f, errors, got };
}
const until = async (g, ms = 8000) => { for (const t0 = Date.now(); Date.now() - t0 < ms;) { const v = await Promise.resolve(g()).catch(() => null); if (v) return v; await new Promise((r) => setTimeout(r, 15)); } return null; };
const calls = (f) => f.evaluate(() => window.__calls.map((c) => `${c.method} ${c.url.replace('/api/xbin/wsagent', '')}`));
const up = (f) => until(() => f.evaluate(() => { const ta = document.querySelector('#ws-page bx-chat-composer textarea'); return !!ta && !ta.disabled && window.wsAgentPage.testApi().sel; }));

// ---- one answer; the connector holds nobody up ---------------------------------------------------------
{
  const { ctx, page, f, errors, got } = await open({ boot: { hold: '/connection' } });
  const sel = await up(f);
  ok('the page is up on the conversation of the answer while what is connected is still being asked', sel === 1, String(sel));
  const main = await f.evaluate(() => ({ text: document.querySelector('.wsp-main').textContent.replace(/\s+/g, ' ') }));
  ok('…with its transcript and its cards', /CSV export/.test(main.text) && /Rebuild the links/.test(main.text), JSON.stringify(main));
  await page.fill('#ws-page textarea', 'and a total');
  await page.press('#ws-page textarea', 'Enter');
  ok('…and sends', !!(await until(async () => (await calls(f)).some((c) => /^POST \/runs\/1\/message$/.test(c)))));
  await f.evaluate(() => window.__let());
  await until(async () => (await calls(f)).filter((c) => /connection/.test(c)).length >= 2);
  const c = (await calls(f)).slice(0, (await calls(f)).findIndex((x) => /\/message$/.test(x)));
  ok('the first call is the one answer', c[0] === 'POST /ws/boot', c.join('\n'));
  ok('…and nothing it holds is asked for again', !c.some((x) => /^GET \/ws\/(state|sessions$|prefs|empty|sessions\/1\/cards)|^GET \/runs\/1\/view/.test(x) && !/empty/.test(x)), c.join('\n'));
  ok('…the live stream opens once, on it', c.filter((x) => /\/stream/.test(x)).length === 1 && c.some((x) => /\/stream\?run=1&/.test(x)), c.join('\n'));
  const twice = got.filter((u, i) => got.indexOf(u) !== i);
  ok('every module is fetched once', got.length > 60 && twice.length === 0, twice.join(' '));
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

// ---- models nobody knows yet; parts left out ---------------------------------------------------------------
{
  const { ctx, f } = await open({ boot: { noModels: true } });
  await up(f);
  ok('models the answer left out are asked for once the page is up', !!(await until(async () => (await calls(f)).filter((c) => c === 'GET /ws/state').length === 1)));
  await ctx.close();
}
{
  const { ctx, f, errors } = await open({ boot: { drop: ['sessions', 'prefs', 'view', 'cards', 'session'] } });
  const sel = await up(f), c = await calls(f);
  ok('parts left out are asked for by themselves', sel === 1 && ['GET /ws/sessions', 'GET /ws/prefs', 'GET /runs/1/view?limit=60&bytes=131072&compacted=1', 'GET /ws/sessions/1/cards'].every((x) => c.includes(x)), c.join('\n'));
  ok('no page errors (parts)', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

// ---- a conversation the chrome names (a notification's) ------------------------------------------------------
{
  const other = IDLE.find((s) => !s.main).id;
  const { ctx, f } = await open({ before: `window.addEventListener('DOMContentLoaded', () => window.postMessage({ type: 'xbin:agent-conversation', id: ${other} }, '*'))` });
  const sel = await up(f);
  ok('a conversation the chrome names is the one shown', sel === other && (await calls(f)).some((x) => x.startsWith(`GET /runs/${other}/view`)), String(sel));
  await ctx.close();
}

// ---- framed in a closed dock --------------------------------------------------------------------------------------
{
  const { ctx, page, f, errors, got } = await open({ framed: true });
  ok('closed: its loading state is drawn and its modules are there', !!(await until(async () => got.includes('/ws/page.js') && got.includes('/vendor/chat/composer.js') && f.evaluate(() => !!document.querySelector('#ws-loading')))));
  await page.waitForLoadState('networkidle');
  ok('…and nothing was asked of the backend, no stream opened', (await calls(f)).length === 0 && (await f.evaluate(() => window.__streams())) === 0, (await calls(f)).join('\n'));
  const n = got.length;
  await page.evaluate(() => { document.querySelector('iframe').style.display = 'block'; });
  const sel = await up(f), c = await calls(f);
  ok('shown: the page, by one answer', sel === 1 && c[0] === 'POST /ws/boot' && c.filter((x) => x === 'POST /ws/boot').length === 1, c.join('\n'));
  ok('…with no module left to fetch', got.length === n, got.slice(n).join(' '));
  // closed and shown again: it is the page still, nothing asked anew
  await page.evaluate(() => { document.querySelector('iframe').style.display = 'none'; });
  await page.evaluate(() => { document.querySelector('iframe').style.display = 'block'; });
  ok('…closed and shown again: the same page', (await up(f)) === 1 && (await calls(f)).filter((x) => x === 'POST /ws/boot').length === 1);
  ok('no page errors (framed)', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

// …for as long as it likes: the wait that is said to be long begins when the backend is asked
{
  const { ctx, page, f } = await open({ framed: true, clock: true, boot: { hold: '/ws/boot' } });
  await until(() => f.evaluate(() => !!document.querySelector('#ws-loading')));
  await page.clock.fastForward(60000);
  await page.evaluate(() => { document.querySelector('iframe').style.display = 'block'; });
  await until(() => f.evaluate(() => window.__calls.some((c) => c.held)));
  const said = () => f.evaluate(() => document.querySelector('#ws-loading .wsp-bt').textContent.trim());
  ok('shown after a minute in a closed dock: starting, not "still starting"', (await said()) === 'Starting your workspace agent…', await said());
  await page.clock.fastForward(21000);
  ok('…and 20 s after it asked, that it takes longer', /^Still starting/.test(await said()), await said());
  await ctx.close();
}

await browser.close();
done('ws-boot');
