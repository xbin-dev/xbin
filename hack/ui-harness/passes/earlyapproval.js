// hack/ui-harness/passes/earlyapproval.js — what the workspace agent files
// is shown from the moment it is filed; it opens when the agent's turn ends
// (D381; docs/workspace-agent.md "What waits sits where the input is"). The
// real holder (xbin/wsagent: HARNESS_ISOLATE=1) on the scripted model
// (hack/fakeopenai "ws:" with "sleep" steps: the turn goes on after it
// filed), nothing intercepted.
//
// A. One turn proposes a plan and files a tile call, then keeps working.
//    While it runs: the foot shows the plan's review in the input's place,
//    held — Apply, Reject, Open full review, Ask for changes and its ticks
//    disabled, keeping their labels, each described by the one line that
//    says why and when (xbin's words, HOLD in agent-foot-words.js); a
//    trusted click on Apply sends nothing; the page keeps its composer (its
//    Stop) and no "Or tell your agent…" is drawn under the approval; the
//    conversation's card says "Waiting for your approval" with no "Show it"
//    while the turn runs; the tray's rows of those ids say the
//    same line and stay live (the way out: xbind keeps no record of the
//    turn). At 1280 and 430 px, dark and light. The turn ends: the same
//    element comes alive by itself — Apply waits ARM_MS from that moment
//    (a rAF recorder: alive, then armed no sooner), a trusted click in the
//    first frame sends nothing; Reject; the call is then alive and Allow,
//    armed, writes the note.
// B. A call filed and withdrawn while the turn runs: held, then gone — no
//    frame in which a deciding button of it was live.
// C. A plan replaced while the turn runs: held, then the replacing plan in
//    its place, held the same way, no live frame; at the turn's end it
//    comes alive, armed late.
// D. Two tile calls filed together (one approval, D372): the group held —
//    Allow 2, Deny all, each line's Deny and its tick — then alive, armed
//    late, and Allow 2 allows both. At 430 px, dark and light.
// E. A plan an EARLIER turn filed waits, alive and armed; a later turn that
//    files nothing runs (a message from elsewhere, the turn working a while):
//    the plan is never held by it — no frame with Apply disabled or waiting
//    again — the page's composer is back meanwhile, and a click on Apply in
//    that turn applies it. Forced: the page's own word at such a turn's start
//    under load — its 'running' painted before the person's message came, so
//    it named the earlier plan as this turn's (`turn`) for a moment; the dock
//    never holds again what it has shown alive.
//
// Every screenshot also goes to $EARLY_SHOTS when it is set, with what each
// surface showed (observed.json) — run against a tree from before D381 it
// records what a person saw then.
'use strict';
const path = require('path');
const { URL, OUT, fs, login, shot, checker, log, settle } = require('../lib');
const R = require('./wsagentpage');
const { toggleApprovals } = require('./dockpanel');

const DOCK = 'bx-agent-dock';
const ARM_MS = 600; // web/agent-armed.js
const SHOTS = process.env.EARLY_SHOTS || '';
const seen = {};

// ---- in the page: through the shadow roots ----

/** look(): what the dock shows — the foot and the approval in it, the header's count. */
function look() {
  const ds = document.querySelector('bx-agent-dock').shadowRoot;
  const foot = ds.querySelector('bx-agent-foot'), fr = foot && foot.shadowRoot;
  const ap = fr && fr.querySelector('bx-agent-approve, bx-agent-changes, bx-agent-group'), ar = ap && ap.shadowRoot;
  const t = (el) => (el ? el.textContent.replace(/\s+/g, ' ').trim() : null);
  const btn = (b) => (b ? { t: t(b), dis: b.disabled, aria: b.getAttribute('aria-disabled'), desc: b.getAttribute('aria-describedby') || '' } : null);
  const q = (s) => ar && ar.querySelector(s);
  const held = q('[data-held]');
  const desc = held && held.id && ar ? [...ar.querySelectorAll(`[aria-describedby~="${held.id}"]`)].length : 0;
  return {
    foot: foot ? { state: foot.getAttribute('state'), hold: foot.hasAttribute('hold'), id: foot.item ? foot.item.id : null, kind: foot.getAttribute('data-kind'),
      strip: fr && fr.querySelector('[data-foot-strip]') ? t(fr.querySelector('[data-foot-strip]')) : null, review: btn(fr && fr.querySelector('[data-foot-review]')), tell: btn(fr && fr.querySelector('[data-foot-tell]')) } : null,
    ap: ap ? { tag: ap.localName, hold: ap.hasAttribute('hold'), held: t(held), heldHidden: held ? held.getAttribute('aria-hidden') : null, described: desc,
      allow: btn(q('button[data-allow], button[data-apply]')), deny: btn(q('button[data-deny], button[data-reject], button[data-group-deny]')),
      full: btn(q('[data-full]')), ask: btn(q('button[data-ask-changes]')), close: btn(q('button[data-close]')),
      ticks: ar ? [...ar.querySelectorAll('input[type=checkbox]')].map((x) => x.disabled) : [], lineDeny: ar ? [...ar.querySelectorAll('li button[data-deny]')].map((x) => x.disabled) : [] } : null,
    count: t(ds.querySelector('header [data-count]')),
  };
}

/** trayLook(ids): the tray's rows of those ids — their words and buttons — and Review all. */
function trayLook(ids) {
  const ds = document.querySelector('bx-agent-dock').shadowRoot, n = ds.querySelector('bx-agent-needs'), r = n && n.shadowRoot;
  if (!r) return null;
  const t = (el) => (el ? el.textContent.replace(/\s+/g, ' ').trim() : null);
  const btn = (b) => (b ? { t: t(b), dis: b.disabled, aria: b.getAttribute('aria-disabled') } : null);
  return { reviewAll: btn(r.querySelector('[data-review-all]')), rows: ids.map((id) => { const li = r.querySelector(`li[data-id="${id}"]`);
    return li ? { id, text: t(li.querySelector('.tx')), held: t(li.querySelector('[data-row-held]')), deny: btn(li.querySelector('button[data-deny]')), review: btn(li.querySelector('button[data-act]')),
      allow: btn(li.querySelector('button[data-send]')), pick: li.querySelector('input.pick') ? li.querySelector('input.pick').disabled : null } : { id, missing: true }; }) };
}

/**
 * record(): from the next frame on, every frame — the foot's deciding buttons (Allow, Apply, Allow N) as they are: when
 * one is live (not disabled) and armed (aria-disabled false), for which item and whether the foot held it. window.__ea:
 * {live: [{t, id, aria}], held: [{t, id}] (frames it was disabled), alive: [{t, id}], armed: [{t, id}]} — alive/armed:
 * the first frame of each per item since it was last held.
 */
function record() {
  const out = (window.__ea = { live: [], held: [], alive: [], armed: [], frames: 0 });
  const state = new Map(); // id → 'held' | 'alive' | 'armed'
  const tick = () => {
    out.frames++;
    const ds = document.querySelector('bx-agent-dock')?.shadowRoot, foot = ds && ds.querySelector('bx-agent-foot'), fr = foot && foot.shadowRoot;
    const ap = fr && fr.querySelector('bx-agent-approve, bx-agent-changes, bx-agent-group'), ar = ap && ap.shadowRoot;
    const b = ar && ar.querySelector('button[data-allow], button[data-apply], button[data-group-allow]');
    const id = foot && foot.item ? foot.item.id : '';
    if (b && id) {
      const live = !b.disabled, armed = live && b.getAttribute('aria-disabled') === 'false', t = performance.now();
      if (live) out.live.push({ t, id, aria: b.getAttribute('aria-disabled'), hold: foot.hasAttribute('hold') }); else out.held.push({ t, id });
      const was = state.get(id) || 'held';
      if (!live) state.set(id, 'held');
      else if (was === 'held') { out.alive.push({ t, id }); state.set(id, armed ? 'armed' : 'alive'); if (armed) out.armed.push({ t, id }); }
      else if (was === 'alive' && armed) { out.armed.push({ t, id }); state.set(id, 'armed'); }
    }
    requestAnimationFrame(tick);
  };
  requestAnimationFrame(tick);
}

// ---- the pass ----

async function keep(page, name) {
  for (const scheme of ['dark', 'light']) {
    await page.emulateMedia({ colorScheme: scheme });
    await settle(page);
    await shot(page, `${name}-${scheme}`, { fullPage: false });
    if (SHOTS) { fs.mkdirSync(SHOTS, { recursive: true }); fs.copyFileSync(path.join(OUT, `${name}-${scheme}.png`), path.join(SHOTS, `${name}-${scheme}.png`)); }
  }
  await page.emulateMedia({ colorScheme: null });
}
function note(key, v) {
  seen[key] = v;
  log(`[early] ${key}: ${JSON.stringify(v).slice(0, 600)}`);
  if (SHOTS) { fs.mkdirSync(SHOTS, { recursive: true }); fs.writeFileSync(path.join(SHOTS, 'observed.json'), JSON.stringify(seen, null, 2)); }
}

async function earlyApproval(browser) {
  const { check, skip, done } = checker('early-approval');
  const why = R.noHolder();
  if (why) { skip(`what the agent files, shown at once and held until its turn ends: ${why}`); done(); return; }
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 900 } });
  const call = R.caller(ctx);
  const found = await R.snapshot(call);
  try {
    if ((await R.shipped(call)) !== R.AGENT) { skip(`this xbind ships no ${R.AGENT}`); return; }
    await R.connectModel(call);
    await R.agentOn(call);
    await R.nothingWaits(call);
    await R.noteTile(call);
    await page.goto(`${URL}/xbin/agent`);
    await page.waitForSelector(`${DOCK} header`);
    const f = await R.agentFrame(page);
    await R.pickMain(f);
    await drive({ check, page, f, call });
  } finally {
    await R.nothingWaits(call).catch(() => {});
    await ctx.close();
    await R.putBackChecked(browser, found, check);
  }
  done();
}

async function drive({ check, page, f, call }) {
  const stamp = Date.now().toString(36);
  const requests = async () => ((await call('GET', '/delegate/requests')).data || {}).requests || [];
  const sets = async () => ((await call('GET', '/delegate/changesets')).data || {}).changesets || [];
  const pending = async () => (await requests()).filter((r) => r.state === 'pending');
  const proposed = async () => (await sets()).filter((c) => c.state === 'proposed');
  const L = () => page.evaluate(look);
  const busy = () => f.evaluate(() => !!document.querySelector('bx-chat-composer[busy]'));
  const turnEnded = () => f.waitForFunction(() => !document.querySelector('bx-chat-composer[busy]') && !globalThis.wsAgentPage.testApi().updating, null, { timeout: 90000, polling: 100 });
  const footOn = (id, timeout = 30000) => page.waitForFunction((x) => { const ft = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot'); return !!ft && !!ft.item && ft.item.id === x; }, id, { timeout, polling: 'raf' });
  const heldOn = (id, timeout = 30000) => page.waitForFunction((x) => { const ft = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot');
    const ap = ft && ft.shadowRoot && ft.shadowRoot.querySelector('bx-agent-approve, bx-agent-changes, bx-agent-group');
    return !!ft && !!ft.item && ft.item.id === x && ft.hasAttribute('hold') && !!ap && !!ap.shadowRoot && !!ap.shadowRoot.querySelector('[data-held]'); }, id, { timeout, polling: 'raf' });
  const send = async (text) => { await R.aside(f); await f.fill(R.TA, text); await f.press(R.TA, 'Enter'); };
  // a trusted click at the middle of the foot's deciding button, at once, and what it was then
  const clickDeciding = async () => {
    const at = await page.evaluate(() => { const ft = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot'); const ap = ft && ft.shadowRoot.querySelector('bx-agent-approve, bx-agent-changes, bx-agent-group');
      const b = ap && ap.shadowRoot && ap.shadowRoot.querySelector('button[data-allow], button[data-apply], button[data-group-allow]'); if (!b) return null; const r = b.getBoundingClientRect();
      return { x: r.x + r.width / 2, y: r.y + r.height / 2, dis: b.disabled, aria: b.getAttribute('aria-disabled') }; });
    if (at) await page.mouse.click(at.x, at.y);
    return at;
  };

  // ======== A: a plan and a call, the turn going on after them ========
  const PLAN_A = { title: `A tile for the notes ${stamp}`, changes: [{ kind: 'tile.create', args: { template: 'starter', name: `apps/early-${stamp}` }, why: 'A place for the notes' }] };
  await send(`Make a tile for the notes, and set the note.\nws: plan_propose ${JSON.stringify(PLAN_A)} ;; tile_call {"tile":"${R.NOTE}","method":"PUT","path":"/note","body":"\\"early ${stamp}\\"","why":"Set the note"} ;; sleep 30000`);
  const both = await R.until(async () => { const c = await proposed(), p = await pending(); return c.length === 1 && p.length === 1 ? { cs: c[0], req: p[0] } : null; }, 'the plan and the call are filed', 60000);
  await page.evaluate(record);
  await footOn(both.cs.id);
  await heldOn(both.cs.id, 8000).catch(() => {});
  const m1 = await L();
  const page1 = await f.evaluate((ids) => ({ busy: !!document.querySelector('bx-chat-composer[busy]'), compose: !document.querySelector('.wsp-compose[hidden]'),
    cards: ids.map((id) => { const c = document.querySelector(`.wsc-req[data-ref="${id}"]`); return c ? { id, text: c.textContent.replace(/\s+/g, ' ').trim(), show: !!c.querySelector('[data-marker]'), live: c.closest('[data-live]') ? c.closest('[data-live]').getAttribute('data-live') : null } : { id, missing: true }; }) }),
  [both.cs.id, both.req.id]);
  note('A.midturn.dock', m1); note('A.midturn.page', page1);
  check(page1.busy, `A: observed while the turn still runs (${JSON.stringify(page1).slice(0, 200)})`);
  check(m1.foot && m1.foot.state === 'expanded' && m1.foot.hold && m1.ap && m1.ap.tag === 'bx-agent-changes' && m1.ap.hold,
    `A: from the moment it is filed, the foot shows the plan's review in the input's place, held (${JSON.stringify(m1.foot)}; ${m1.ap && m1.ap.tag})`);
  const ap1 = m1.ap || {};
  check(!!ap1.allow && ap1.allow.dis && /^Apply/.test(ap1.allow.t) && !!ap1.deny && ap1.deny.dis && !!ap1.full && ap1.full.dis && !!ap1.ask && ap1.ask.dis && ap1.ticks.length > 0 && ap1.ticks.every(Boolean),
    `A: Apply, Reject, Open full review, Ask for changes and its ticks are disabled, keeping their labels (${JSON.stringify({ allow: ap1.allow, deny: ap1.deny, full: ap1.full, ask: ap1.ask, ticks: ap1.ticks })})`);
  check(ap1.held === 'Available when your agent finishes its turn Until then your agent can still change or withdraw it.' && ap1.heldHidden === null && ap1.described >= 4 && ap1.allow && ap1.allow.desc,
    `A: one line says why and when, in xbin's words, read to a screen reader by each disabled control (aria-describedby: ${ap1.described}; "${ap1.held}")`);
  check(!!ap1.close && !ap1.close.dis && m1.foot && !m1.foot.tell, `A: its close (decide later) stays; while the turn runs the page's composer is the way to say something — no "Or tell your agent what to do instead…" under the approval (${JSON.stringify(m1.foot && m1.foot.tell)})`);
  check(page1.compose, `A: the page keeps its composer while the turn runs (its Stop, a message held for the turn's end)`);
  const cardA = page1.cards.find((c) => c.id === both.req.id) || {}, cardP = page1.cards.find((c) => c.id === both.cs.id) || {};
  check(/Waiting for your approval/.test(cardA.text || '') && !cardA.show && /Waiting for your approval/.test(cardP.text || '') && !cardP.show,
    `A: the conversation's cards say "Waiting for your approval", with no "Show it" while the turn runs (${JSON.stringify([cardP, cardA]).slice(0, 300)})`);
  const s0 = await proposed();
  const c1 = await clickDeciding();
  await settle(page);
  check(!!c1 && c1.dis && (await proposed()).some((c) => c.id === both.cs.id), `A: a trusted click on Apply while the turn runs sends nothing (${JSON.stringify(c1)}; ${s0.length} proposed)`);
  await keep(page, 'early-plan-midturn-1280');
  // what xbin's notifications say meanwhile (the dock is open: it reads the agent's as they come, D347)
  note('A.midturn.notifications', (((await call('GET', '/notifications?view=all&limit=10')).data || {}).items || []).filter((n) => /wsagent|agent/.test(n.source || '')).map((n) => ({ title: n.title, level: n.level, needs: n.needs, read: n.read, actions: n.actions })));
  // (a tree from before D381: the strip's Review, and the card's "Show it", clicked while the turn runs — what they open)
  if (m1.foot && m1.foot.state === 'strip' && m1.foot.review) {
    await page.locator(`${DOCK} bx-agent-foot [data-foot-review]`).click();
    await page.waitForFunction(() => { const ft = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot'); return ft && ft.getAttribute('state') === 'expanded'; }, null, { timeout: 8000 }).catch(() => {});
    await settle(page);
    note('A.midturn.stripReview', { ...(await L()), busy: await busy() });
    await keep(page, 'early-strip-review-midturn-1280');
    await page.keyboard.press('Escape');
    await settle(page);
  }
  if (cardA.show) {
    await f.click(`.wsc-req[data-ref="${both.req.id}"] [data-marker]`);
    await settle(page);
    note('A.midturn.showIt', { ...(await L()), sheet: await page.evaluate(() => !!document.querySelector('bx-agent-dock').shadowRoot.querySelector('.over bx-agent-approve')), busy: await busy() });
    await keep(page, 'early-show-it-midturn-1280');
    await page.keyboard.press('Escape');
    await settle(page);
  }
  // the tray from the header: the same line on the rows of those ids; the rows stay live — the way out
  await toggleApprovals(page);
  await page.waitForFunction(() => !!document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-needs'), null, { timeout: 5000 });
  await settle(page);
  const tr = await page.evaluate(trayLook, [both.cs.id, both.req.id]);
  note('A.midturn.tray', tr);
  const rowC = (tr && tr.rows.find((r) => r.id === both.req.id)) || {}, rowP = (tr && tr.rows.find((r) => r.id === both.cs.id)) || {};
  check(rowC.held === 'Your agent can still change or withdraw this until it finishes its turn.' && rowP.held === rowC.held && rowC.review && !rowC.review.dis && rowC.deny && !rowC.deny.dis && rowP.review && !rowP.review.dis,
    `A: the tray's rows of those ids say the agent may still change them, and stay live — the way out (${JSON.stringify([rowP, rowC]).slice(0, 400)})`);
  await keep(page, 'early-tray-midturn-1280');
  await toggleApprovals(page);
  await page.waitForFunction(() => !document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-needs'), null, { timeout: 5000 });
  // 430 px
  await page.setViewportSize({ width: 430, height: 900 });
  await settle(page);
  const m430 = await L();
  note('A.midturn.430', m430);
  const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  check(m430.foot && m430.foot.hold && over <= 0, `A: at 430 px the held plan fits, no sideways scroll (${over})`);
  await keep(page, 'early-plan-midturn-430');
  await page.setViewportSize({ width: 1280, height: 900 });
  check(await busy(), 'A: …all of it while the turn still ran');

  // the turn ends: the same approval comes alive by itself, Apply armed only ARM_MS after
  await page.evaluate(() => { window.__ea.alive = []; window.__ea.armed = []; window.__ea.live = []; });
  await page.waitForFunction((x) => { const ft = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot');
    const ap = ft && ft.shadowRoot.querySelector('bx-agent-changes'); const b = ap && ap.shadowRoot && ap.shadowRoot.querySelector('button[data-apply]');
    return !!ft && ft.item && ft.item.id === x && !!b && !b.disabled; }, both.cs.id, { timeout: 90000, polling: 'raf' });
  const c2 = await clickDeciding();
  await settle(page);
  const stillA = (await proposed()).some((c) => c.id === both.cs.id);
  await page.waitForFunction(() => window.__ea.armed.length > 0, null, { timeout: 5000 }).catch(() => {});
  const rec = await page.evaluate(() => window.__ea);
  const alive = rec.alive.find((x) => x.id === both.cs.id), armed = rec.armed.find((x) => x.id === both.cs.id);
  const m2 = await L();
  note('A.turnend', { click: c2, alive, armed, foot: m2.foot, held: m2.ap && m2.ap.held });
  check(!!c2 && c2.aria === 'true' && stillA, `A: the turn ended — Apply alive, and a trusted click in its first frame sends nothing (aria-disabled ${c2 && c2.aria})`);
  check(!!alive && !!armed && armed.t - alive.t >= ARM_MS - 20, `A: Apply arms only ARM_MS after it came alive (${alive && armed ? Math.round(armed.t - alive.t) : '?'} ms)`);
  check(m2.foot && !m2.foot.hold && m2.ap && !m2.ap.held && m2.ap.allow && !m2.ap.allow.dis && m2.ap.allow.t === ap1.allow.t, `A: no line any more, the same labels in the same places (${m2.ap && m2.ap.allow && m2.ap.allow.t})`);
  const compose2 = await f.evaluate(() => !document.querySelector('.wsp-compose[hidden]'));
  check(!compose2 && m2.foot && m2.foot.tell && !m2.foot.tell.dis, 'A: …and now it takes the composer\'s place, "Or tell your agent what to do instead…" under it, as at a turn\'s end before');
  await keep(page, 'early-plan-turnend-1280');
  await page.locator(`${DOCK} bx-agent-foot bx-agent-changes button[data-reject]`).click();
  await R.until(async () => !(await proposed()).length, 'the plan is rejected', 15000);
  await footOn(both.req.id);
  await R.armed(page, [DOCK, 'bx-agent-foot', 'bx-agent-approve', 'button[data-allow]']);
  await page.locator(`${DOCK} bx-agent-foot bx-agent-approve button[data-allow][aria-disabled="false"]`).click();
  await R.until(async () => new RegExp(`early ${stamp}`).test((await call('GET', `/api/${R.NOTE}/note`)).text), 'the note is written', 60000);
  check(true, 'A: the call, alive once the turn ended, is allowed by an armed click and the note is written');
  await turnEnded();

  // ======== B: filed and withdrawn while the turn runs ========
  await send(`Set the note, then never mind.\nws: tile_call {"tile":"${R.NOTE}","method":"PUT","path":"/note","body":"\\"withdrawn ${stamp}\\"","why":"Set the note"} ;; sleep 5000 ;; request_withdraw {"request":"$filed"} ;; sleep 3000`);
  const rb = await R.until(async () => (await pending())[0], 'B: the call is filed', 60000);
  await page.evaluate(() => { window.__ea.live = []; window.__ea.alive = []; window.__ea.armed = []; });
  const hb = await heldOn(rb.id, 10000).then(() => true, () => false);
  const mb = await L();
  note('B.held', mb);
  await keep(page, 'early-withdraw-midturn-1280');
  await R.until(async () => ((await call('GET', `/delegate/requests/${rb.id}`)).data || {}).state === 'withdrawn', 'B: the agent withdraws it', 30000);
  await page.waitForFunction((x) => { const ft = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot'); return !ft || !ft.item || ft.item.id !== x; }, rb.id, { timeout: 15000, polling: 'raf' });
  const recB = await page.evaluate((x) => window.__ea.live.filter((l) => l.id === x), rb.id);
  note('B.after', { live: recB, foot: (await L()).foot });
  check(hb && recB.length === 0, `B: withdrawn while the turn ran — held, then gone, never a frame with it live (${recB.length} live frames)`);
  await turnEnded();

  // ======== C: replaced while the turn runs ========
  const P1 = { title: `One tile ${stamp}`, changes: [{ kind: 'tile.create', args: { template: 'starter', name: `apps/early1-${stamp}` }, why: 'the first try' }] };
  const P2 = { title: `Two tiles ${stamp}`, replaces: '$filed', changes: [{ kind: 'tile.create', args: { template: 'starter', name: `apps/early2-${stamp}` }, why: 'the second try' }, { kind: 'tile.create', args: { template: 'starter', name: `apps/early3-${stamp}` }, why: 'and one more' }] };
  await send(`Make one tile; no, two.\nws: plan_propose ${JSON.stringify(P1)} ;; sleep 5000 ;; plan_propose ${JSON.stringify(P2)} ;; sleep 5000`);
  const c1s = await R.until(async () => (await proposed())[0], 'C: the first plan is proposed', 60000);
  await page.evaluate(() => { window.__ea.live = []; window.__ea.alive = []; window.__ea.armed = []; });
  const hc1 = await heldOn(c1s.id, 10000).then(() => true, () => false);
  note('C.first', await L());
  const c2s = await R.until(async () => { const p = await proposed(); return p.length === 1 && p[0].id !== c1s.id ? p[0] : null; }, 'C: the second plan takes the first one\'s place', 30000);
  const hc2 = await heldOn(c2s.id, 10000).then(() => true, () => false);
  const mc2 = await L();
  note('C.second', mc2);
  check(hc1 && hc2 && (await busy()), `C: replaced while the turn runs — the replacing plan in its place, held the same way (${JSON.stringify(mc2.foot)})`);
  await keep(page, 'early-replace-midturn-1280');
  await page.waitForFunction((x) => window.__ea.alive.some((a) => a.id === x), c2s.id, { timeout: 60000, polling: 100 });
  await page.waitForFunction((x) => window.__ea.armed.some((a) => a.id === x), c2s.id, { timeout: 5000 }).catch(() => {});
  const recC = await page.evaluate(() => window.__ea);
  const liveMid = recC.live.filter((l) => l.id === c1s.id);
  const aC = recC.alive.find((x) => x.id === c2s.id), mC = recC.armed.find((x) => x.id === c2s.id);
  note('C.turnend', { liveFirst: liveMid.length, alive: aC, armed: mC });
  check(liveMid.length === 0 && !recC.alive.some((x) => x.id === c1s.id), `C: no frame with the replaced plan live (${liveMid.length})`);
  check(!!aC && !!mC && mC.t - aC.t >= ARM_MS - 20, `C: at the turn's end the replacing plan comes alive, Apply armed ARM_MS later (${aC && mC ? Math.round(mC.t - aC.t) : '?'} ms)`);
  await page.locator(`${DOCK} bx-agent-foot bx-agent-changes button[data-reject]`).click();
  await R.until(async () => !(await proposed()).length, 'C: rejected', 15000);
  await turnEnded();

  // ======== D: two calls at once — one approval, held ========
  const g = (x) => `tile_call {"tile":"${R.NOTE}","method":"PUT","path":"/note","body":"\\"${x} ${stamp}\\"","why":"Set the note to ${x}"}`;
  await send(`Set the note twice.\nws: ${g('first')} ++ ${g('second')} ;; sleep 15000`);
  const two = await R.until(async () => { const p = await pending(); return p.length === 2 ? p : null; }, 'D: two calls are filed', 60000);
  await page.evaluate(() => { window.__ea.live = []; window.__ea.alive = []; window.__ea.armed = []; });
  const gd = await page.waitForFunction(() => { const ft = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot'); const gr = ft && ft.shadowRoot.querySelector('bx-agent-group');
    return !!gr && !!gr.shadowRoot && !!gr.shadowRoot.querySelector('[data-held]'); }, null, { timeout: 15000, polling: 'raf' }).then(() => true, () => false);
  const md = await L();
  note('D.held', md);
  const gp = md.ap || {};
  check(gd && gp.tag === 'bx-agent-group' && gp.hold && gp.allow && gp.allow.dis && gp.allow.t === 'Allow 2' && gp.deny && gp.deny.dis && gp.ticks.length === 2 && gp.ticks.every(Boolean) && gp.lineDeny.length === 2 && gp.lineDeny.every(Boolean),
    `D: two calls at once are one approval, held — Allow 2, Deny all, each line's Deny and tick disabled (${JSON.stringify({ allow: gp.allow, deny: gp.deny, ticks: gp.ticks, lineDeny: gp.lineDeny })})`);
  await page.setViewportSize({ width: 430, height: 900 });
  await keep(page, 'early-group-midturn-430');
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.waitForFunction(() => window.__ea.alive.length > 0, null, { timeout: 60000, polling: 100 });
  const c3 = await clickDeciding();
  await settle(page);
  await page.waitForFunction(() => window.__ea.armed.length > 0, null, { timeout: 5000 }).catch(() => {});
  const recD = await page.evaluate(() => window.__ea);
  const still = (await pending()).filter((r) => two.some((x) => x.id === r.id)).length;
  check(!!c3 && c3.aria === 'true' && still === 2 && recD.armed.length > 0 && recD.armed[0].t - recD.alive[0].t >= ARM_MS - 20,
    `D: at the turn's end Allow 2 comes alive, a click in its first frame sends nothing, and it arms ARM_MS later (${recD.armed[0] ? Math.round(recD.armed[0].t - recD.alive[0].t) : '?'} ms)`);
  await page.locator(`${DOCK} bx-agent-foot bx-agent-group button[data-group-allow][aria-disabled="false"]`).click();
  await R.until(async () => !(await pending()).length, 'D: both allowed', 30000);
  check(true, 'D: Allow 2 allows both');
  await turnEnded();

  // ======== E: an earlier turn's plan, while a later turn that files nothing runs ========
  const PE = { title: `One more tile ${stamp}`, changes: [{ kind: 'tile.create', args: { template: 'starter', name: `apps/early4-${stamp}` }, why: 'one more' }] };
  await send(`Make one more tile.\nws: plan_propose ${JSON.stringify(PE)}`);
  const pe = await R.until(async () => (await proposed())[0], 'E: the plan is proposed', 60000);
  await turnEnded();
  await R.armed(page, [DOCK, 'bx-agent-foot', 'bx-agent-changes', 'button[data-apply]']);
  await page.evaluate(() => { window.__ea.live = []; window.__ea.held = []; window.__ea.alive = []; window.__ea.armed = []; });
  // the later turn: a message from elsewhere (another device: the agent's own API), working a while and filing nothing
  const sid = await f.evaluate(() => globalThis.wsAgentPage.testApi().sel);
  const sent = await call('POST', `/api/${R.AGENT}/runs/${sid}/message`, { text: 'Look around for a moment.\nws: workspace_map {} ;; sleep 12000' });
  check(sent.status < 300, `E: a turn that files nothing is started (${sent.status})`);
  await f.waitForFunction(() => !!document.querySelector('bx-chat-composer[busy]'), null, { timeout: 30000, polling: 100 });
  // (the page's message of 2026-12-19's loaded pre-push run, verbatim in shape: busy, and the earlier plan named as the
  // running turn's filing — sent from its frame, as it sent it)
  await f.evaluate((id) => parent.postMessage({ type: 'xbin:agent-waits', ids: [id], busy: true, draft: false, turn: [id] }, '*'), pe.id);
  await f.waitForFunction(() => !document.querySelector('.wsp-compose[hidden]'), null, { timeout: 10000, polling: 100 });
  await settle(page);
  const me = await L();
  const pageE = await f.evaluate((id) => { const c = document.querySelector(`.wsc-req[data-ref="${id}"]`); return { busy: !!document.querySelector('bx-chat-composer[busy]'), show: !!(c && c.querySelector('[data-marker]')) }; }, pe.id);
  note('E.laterTurn', { ...me, page: pageE });
  const ae = me.ap || {};
  check(pageE.busy && me.foot && me.foot.id === pe.id && !me.foot.hold && !ae.hold && !ae.held && ae.allow && !ae.allow.dis && ae.allow.aria === 'false' && !me.foot.tell,
    `E: while a later turn runs, the earlier plan stays as it was — not held, Apply live and armed; the page's composer back, no "Or tell your agent…" (${JSON.stringify({ foot: me.foot, allow: ae.allow })})`);
  check(pageE.show, 'E: …and its card keeps "Show it": it is no filing of the turn that runs');
  await keep(page, 'early-earlier-plan-later-turn-1280');
  // (every frame from the turn's start to the click — after it, Apply is under way)
  const recE = await page.evaluate((id) => ({ live: window.__ea.live.filter((l) => l.id === id), held: window.__ea.held.filter((l) => l.id === id), alive: window.__ea.alive.filter((l) => l.id === id) }), pe.id);
  await page.locator(`${DOCK} bx-agent-foot bx-agent-changes button[data-apply][aria-disabled="false"]`).click();
  await R.until(async () => ((await sets()).find((c) => c.id === pe.id) || {}).state === 'applied', 'E: the plan is applied', 30000);
  const stillBusy = await busy();
  note('E.after', { frames: recE.live.length + recE.held.length, held: recE.held.length, waited: recE.live.filter((l) => l.aria !== 'false').length, alive: recE.alive.length, stillBusy });
  check(recE.live.length > 0 && recE.held.length === 0 && recE.live.every((l) => l.aria === 'false' && !l.hold) && recE.alive.length === 0,
    `E: in every frame of that turn Apply was live and armed — it never flipped to held or waited again (${recE.live.length} live, ${recE.held.length} held, ${recE.live.filter((l) => l.aria !== 'false').length} waiting)`);
  check(stillBusy, 'E: …and a click on it in that turn applied the plan');
  await turnEnded();
}

module.exports = { earlyApproval };
