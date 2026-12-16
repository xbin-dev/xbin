// ws-conversation.mjs — the workspace agent's page shown on the
// conversation xbin's chrome names (xbin:agent-conversation {id}: a
// notification's xbin/agent#c=<id>, D347; ws/dock.js, ws/store.js
// showConversation) against the stubbed backend (test/ws-stub.mjs). What it
// pins:
//
//   - said before the page listens (the dock tells a frame once it has
//     loaded; boot.js keeps the word while GET /ws/state is held): the page
//     opens on that conversation, never on the last one first;
//   - said once the page is up: it switches as a pick in the switcher does
//     (an archived one too), and back;
//   - one begun since the page read its list: the list is read again, and
//     the page is on it;
//   - one that isn't the person's, or is gone: the page stays where it is,
//     the switcher opens and says so;
//   - an id that isn't one (letters, a context's shape) changes nothing.
//
//   node test/ws-conversation.mjs        (needs playwright + a chromium build)
import { launch, checker } from './backend.mjs';
import { serveWs, WS_STUB, ORIGIN, fresh, SESSIONS, FULL, EMPTY } from './ws-stub.mjs';

const { ok, done } = checker();
const browser = await launch();
const until = async (f, ms = 5000) => { for (const t0 = Date.now(); Date.now() - t0 < ms;) { const v = await f().catch(() => null); if (v) return v; await new Promise((r) => setTimeout(r, 25)); } return null; };
const viewOf = (page) => page.evaluate(() => window.wsAgentPage && window.wsAgentPage.testApi());
// the chrome's word: at the top level the page is its own parent, as ws-stub.mjs's other scripts post it
const say = (page, data) => page.evaluate((d) => window.postMessage(d, '*'), data);
const conv = (id) => ({ type: 'xbin:agent-conversation', id: String(id) });
const viewsRead = (page) => page.evaluate(() => window.__calls.filter((c) => c.method === 'GET' && /\/runs\/\d+\/view/.test(c.url)).map((c) => +/\/runs\/(\d+)\//.exec(c.url)[1]));
const SEED = () => ({ sessions: fresh(SESSIONS).map((s) => ({ ...s, status: 'idle', agents: 0, requests: 0 })), full: FULL, empty: EMPTY, prefs: { model: '', harness: '', lastSession: 1 } });

// GATE: GET /ws/state held until window.__release() — the page's boot waits on it, as xbind holds it while the backend starts
const GATE = () => {
  let release; const gate = new Promise((r) => { release = r; }); window.__release = () => release();
  const raw = window.xbin.fetch;
  window.xbin.fetch = async (u, o = {}) => { if (/\/ws\/state$/.test(u)) await gate; return raw(u, o); };
};

async function open({ held = false } = {}) {
  const ctx = await browser.newContext({ viewport: { width: 840, height: 900 }, colorScheme: 'dark' });
  await serveWs(ctx);
  await ctx.addInitScript(WS_STUB, SEED());
  if (held) await ctx.addInitScript(GATE);
  const page = await ctx.newPage();
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto(`${ORIGIN}/`);
  return { ctx, page, errors };
}

// ---- said before the page listened: it opens on that conversation ----
{
  const { ctx, page, errors } = await open({ held: true });
  await page.waitForFunction(() => typeof window.__release === 'function');
  await say(page, conv(2));
  ok('held: the page has not listened yet (no page, the word kept by boot.js)', await page.evaluate(() => !window.wsAgentPage && !!globalThis.wsEarlyConversation));
  await page.evaluate(() => window.__release());
  const t = await until(async () => { const a = await viewOf(page); return a && a.sel != null && !a.loading ? a : null; });
  ok('released: the page opens on the conversation the chrome named, not the last one', t && t.sel === 2, JSON.stringify(t));
  const reads = await viewsRead(page);
  ok('…and never read the last one first', reads.length > 0 && reads.every((id) => id === 2), JSON.stringify(reads));
  const prefs = await page.evaluate(() => window.__calls.filter((c) => c.method === 'PUT' && /\/ws\/prefs$/.test(c.url)).map((c) => JSON.parse(c.body)));
  ok('…said to the backend as a pick says it (lastSession)', prefs.some((p) => p.lastSession === 2), JSON.stringify(prefs));
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

// ---- said once the page is up ----
{
  const { ctx, page, errors } = await open();
  const t0 = await until(async () => { const a = await viewOf(page); return a && a.sel != null && !a.loading ? a : null; });
  ok('the page boots on the last conversation (1)', t0 && t0.sel === 1, JSON.stringify(t0));
  await say(page, conv(2));
  ok('a conversation named: the page switches to it', !!(await until(async () => (await viewOf(page)).sel === 2)), JSON.stringify(await viewOf(page)));
  await say(page, conv(3));
  ok('an archived one too', !!(await until(async () => (await viewOf(page)).sel === 3)), JSON.stringify(await viewOf(page)));
  await say(page, { type: 'xbin:agent-conversation', id: 1 });
  ok('and back (a number as an id is taken too)', !!(await until(async () => (await viewOf(page)).sel === 1)), JSON.stringify(await viewOf(page)));

  // one begun since the list was read: read again, then shown
  const lists0 = await page.evaluate(() => window.__calls.filter((c) => c.method === 'GET' && /\/ws\/sessions$/.test(c.url)).length);
  await page.evaluate(() => { window.__seed.sessions.push({ id: 4, name: 'Started from the phone', main: false, model: 'hosted/big', handle: 'h4', status: 'idle', agents: 0, requests: 0, connection: { counts: { tiles: 1, orgs: 1 } }, activityMs: Date.now() }); });
  await say(page, conv(4));
  const t4 = await until(async () => { const a = await viewOf(page); return a.sel === 4 ? a : null; });
  const lists1 = await page.evaluate(() => window.__calls.filter((c) => c.method === 'GET' && /\/ws\/sessions$/.test(c.url)).length);
  ok('one begun since the list was read: the list is read again, and the page is on it', !!t4 && t4.sessions.includes(4) && lists1 > lists0, `${JSON.stringify(t4)} lists ${lists0} → ${lists1}`);

  // gone, or not the person's: it stays, the switcher says so
  await say(page, conv(99));
  const g = await until(async () => { const a = await viewOf(page); return a.pop === 'sessions' ? a : null; });
  ok('a conversation that is gone: the page stays where it was, the switcher opens', !!g && g.sel === 4, JSON.stringify(g));
  const text = await page.$eval('.wsp-sessions .wsc-err', (e) => e.textContent).catch(() => '');
  ok('…saying it is gone, in the switcher', /is gone/.test(text) && g && g.sessionsErr === text, text);
  await page.keyboard.press('Escape');

  // what isn't a conversation's id changes nothing
  for (const bad of [{ type: 'xbin:agent-conversation', id: 'k9' }, { type: 'xbin:agent-conversation' }, { type: 'xbin:agent-context', id: '2' }]) await say(page, bad);
  await page.waitForTimeout(300);
  ok('ids that aren\'t one change nothing', (await viewOf(page)).sel === 4, JSON.stringify(await viewOf(page)));
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

await browser.close();
done('ws-conversation');
