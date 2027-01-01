// hack/ui-harness/passes/wsscreens-kit.js — the plumbing of the wsScreens
// pass (wsscreens.js): a person's workspace agent's own credential, a plan
// filed with it, and the review and the shell as the pass reads them.
//
// asAgent(person) makes calls AS the person's workspace agent: "Authorization:
// XBin-Delegate <the instance token of their partition of xbin/wsagent>" with
// an agent session of its own, on xbind's gateway socket — the one place that
// credential is one. The token is read where it lives, the backend process's
// environment, and never leaves this process (test/isolated's asDelegate does
// the same from Go). It is how a plan with screen lines is filed while the
// agent's backend doesn't propose them itself: POST /delegate/plans exactly as
// its plan_propose sends it.
'use strict';
const fs = require('fs');
const path = require('path');
const http = require('http');
const { sh, settle } = require('../lib');
const W = require('./wsagentpage');

const DLG = 'bx-agent-changes';
const MODEL = 'fake/fake-chat';

/** tokens(person): the instance tokens of the person's partition of the agent, read from its backend processes' environment. */
function tokens(person) {
  const out = new Set();
  for (const pid of fs.readdirSync('/proc')) {
    if (!/^\d+$/.test(pid)) continue;
    let env;
    try { env = fs.readFileSync(`/proc/${pid}/environ`, 'latin1').split('\0'); } catch { continue; }
    if (!env.includes(`XBIN_COMPONENT=${W.AGENT}`) || !env.includes(`XBIN_PARTITION=user:${person}`)) continue;
    const t = env.find((e) => e.startsWith('XBIN_TOKEN='));
    if (t) out.add(t.slice('XBIN_TOKEN='.length));
  }
  return [...out];
}

/** onSocket(sock, headers, method, path, body): one HTTP call on a unix socket → {status, data, text}; path under /api/xbin unless it starts /api/. */
function onSocket(sock, headers, method, p, body) {
  return new Promise((resolve, reject) => {
    const data = body === undefined ? null : Buffer.from(JSON.stringify(body));
    const req = http.request({ socketPath: sock, method, path: p.startsWith('/api/') ? p : `/api/xbin${p}`,
      headers: { Host: 'xbin', ...headers, ...(data ? { 'Content-Type': 'application/json', 'Content-Length': data.length } : {}) } }, (res) => {
      const chunks = [];
      res.on('data', (c) => chunks.push(c));
      res.on('end', () => {
        const text = Buffer.concat(chunks).toString('utf8');
        let json = null;
        try { json = JSON.parse(text); } catch { /* not JSON */ }
        resolve({ status: res.statusCode, data: json, text });
      });
    });
    req.on('error', reject);
    req.setTimeout(120000, () => req.destroy(new Error(`${method} ${p}: no answer in 120 s`)));
    if (data) req.write(data);
    req.end();
  });
}

/** asAgent(person): → call(method, path, body) as the person's workspace agent (its backend must be running: its page was opened). */
async function asAgent(person) {
  const sock = path.join(fs.realpathSync(path.join(process.env.WS || '', '.xbin', 'run')), 'gateway.sock');
  let auth = null;
  await W.until(async () => {
    for (const t of tokens(person)) {
      const h = { Authorization: `XBin-Delegate ${t}` };
      if ((await onSocket(sock, h, 'GET', '/delegate/state').catch(() => ({}))).status === 200) { auth = h; return true; }
    }
    return false;
  }, `${person}'s workspace agent's backend runs and its credential answers`, 180000, 500);
  const s = await onSocket(sock, auth, 'POST', '/delegate/sessions', { scope: null, model: MODEL });
  if (s.status !== 200 || !s.data || !s.data.id) throw new Error(`an agent session as ${person}: ${s.status} ${s.text.slice(0, 200)}`);
  const h = { ...auth, 'X-XBin-Agent-Session': s.data.id };
  return (method, p, body) => onSocket(sock, h, method, p, body);
}

/** propose(agent, title, items): POST /delegate/plans as the agent's plan_propose sends it → {status, set, text}. */
async function propose(agent, title, items) {
  const r = await agent('POST', '/delegate/plans', { title, items });
  const set = r.data && (r.data.id ? r.data : r.data.set || r.data.changeset || null);
  return { status: r.status, set, text: r.text };
}

/** open the person's dock in the shell: their agent's page comes up, so its backend runs. → the page's Frame. */
async function openDock(page) {
  await page.click('bx-shell button.chip.agent');
  await page.waitForSelector('bx-shell bx-agent-dock[open] header');
  return W.agentFrame(page);
}

/** review(page, id): the plan's review, as Needs you's Review… opens it (the dock's own entry). */
async function review(page, id) {
  await page.evaluate((i) => document.querySelector('bx-shell').shadowRoot.querySelector('bx-agent-dock').review('changeset', i), id);
  await page.waitForSelector(`${DLG} [role="dialog"][data-view="review"]`, { timeout: 20000 });
  await settle(page);
}
const ticks = (page) => page.$$eval(`${DLG} .item`, (els) => els.map((e) => `${e.dataset.n}${e.querySelector('input').checked ? '+' : '-'}`).join(' '));
const itemText = (page, n) => page.locator(`${DLG} .item[data-n="${n}"]`).innerText().then((t) => t.replace(/\s+/g, ' ').trim());
const lineOf = (page, n) => page.locator(`${DLG} .item[data-n="${n}"] .line > span:first-child`).innerText().then((t) => t.trim());

/** outline(page, n, which): a line's before or after as drawn — each outline line's text, indent and font. */
const outline = (page, n, which = 'after') => page.$$eval(`${DLG} .item[data-n="${n}"] [data-${which}] .ol`, (els) => els.map((e) => {
  const cs = getComputedStyle(e);
  return { text: e.textContent, pad: parseFloat(cs.paddingLeft), indent: parseFloat(cs.textIndent), font: cs.fontFamily, ws: getComputedStyle(e.parentElement).whiteSpace, block: cs.display === 'block', h: e.getBoundingClientRect().height };
}));

/** apply(page, pw): Apply — the one click — and a step-up when xbind asks for a recent sign-in → {results, text}. */
async function apply(page, pw) {
  await page.click(`${DLG} button[data-apply][aria-disabled="false"]`, { timeout: 20000 });
  await page.waitForSelector(`${DLG} [role="dialog"]:is([data-view="results"], [data-view="stepup"])`, { timeout: 120000 });
  if ((await page.getAttribute(`${DLG} [role="dialog"]`, 'data-view')) === 'stepup') {
    await page.fill(`${DLG} #pw`, pw);
    await page.click(`${DLG} button[data-apply][aria-disabled="false"]`);
    await page.waitForSelector(`${DLG} [role="dialog"][data-view="results"]`, { timeout: 120000 });
  }
  return page.$eval(`${DLG} [role="dialog"]`, (d) => ({ results: [...d.querySelectorAll('.item [data-result]')].map((e) => e.dataset.result).join(' '), text: d.innerText.replace(/\s+/g, ' ') }));
}
/** closed(page): the review has closed itself (an Apply whose lines all applied: D302's moment, PLAN_CLOSE_MS). */
const closed = (page) => page.waitForSelector(`${DLG} [role="dialog"]`, { state: 'detached', timeout: 20000 });

// ---- the shell ----
/**
 * holdSave(page, is): a save of the shell's whole layout that is(body) picks stays on its way until land() — so what a
 * pass does meanwhile comes before it, in every run. → {sent: resolves once one is on its way, land, order: what came,
 * in turn: 'landed' per save, and what the pass adds}.
 */
async function holdSave(page, is) {
  let sent, land;
  const held = { order: [], sent: new Promise((r) => { sent = r; }) }, landing = new Promise((r) => { land = r; });
  await page.route('**/api/xbin/prefs/layout', async (route) => {
    if (route.request().method() !== 'PUT' || !is(route.request().postDataJSON() || {})) return route.fallback();
    sent();
    await landing;
    const response = await route.fetch();
    held.order.push('landed');
    await route.fulfill({ response });
  });
  return Object.assign(held, { land });
}
const active = (page) => sh(page, (t) => t.activeScreen);
const screenOf = (page, id) => sh(page, (t, i) => { const s = t.screens.find((x) => x.id === i); return s ? JSON.parse(JSON.stringify(s)) : null; }, id);
/** boxes(page, paths): each tile's card box on the Tiled screen in view (its pane), rounded. */
const boxes = (page, paths) => sh(page, (t, ps) => Object.fromEntries(ps.map((p) => {
  const r = t.query(`.ttile[data-path="${p}"]`)?.getBoundingClientRect();
  return [p, r ? { x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height) } : null];
})), paths);

/** themes(page, name, shoot): shoot in the dark and the light scheme (name-dark, name-light), then back to the system's. */
async function themes(page, shoot) {
  for (const scheme of ['dark', 'light']) { await page.emulateMedia({ colorScheme: scheme }); await settle(page); await shoot(scheme); }
  await page.emulateMedia({ colorScheme: null });
}

module.exports = { asAgent, propose, openDock, review, ticks, itemText, lineOf, outline, apply, closed, holdSave, active, screenOf, boxes, themes, DLG, tokens };
