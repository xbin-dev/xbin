// hack/ui-harness/passes/approvaldock.js — the workspace agent's approvals
// where the input is (D302): the dock's foot, <bx-agent-foot>, below the
// agent's frame, drawn by xbin's chrome from xbind's reading — a strip over
// a draft, once set aside; the approval itself from the moment it is filed,
// held while the turn runs (D381: its deciding controls disabled, the
// page's composer kept) and in the composer's place once the turn ended —
// and the security rules S1–S8 of the decision, each asserted here.
//
// Two parts (HARNESS_PART; unset: both, in turn):
//
// [fake] — plain instance, the delegation faked by route interception
// (agentchrome.js fakeDelegation) and a page of the pass's own in the dock's
// sandboxed frame standing for the agent's page: it says what waits
// (xbin:agent-waits {ids, busy, draft}) when told and records what the dock
// says back (xbin:agent-docked). At 560 and 380 px (the dock as the whole
// page, as on /xbin/agent and in a narrow window — S8): an id xbind doesn't
// list does nothing (S2); while the turn runs the approval held, Allow
// disabled, the page's composer kept (D381); the turn's end brings it alive
// in the composer's place, the page hides its composer; the foot is below the frame and
// nothing of it overlaps the frame (S1); Allow answers no click inside the
// arming window, and does after (S3); focus in the page's composer when it
// expands goes to the foot's heading, and Enter and Space through the
// arming window and after allow nothing (S4); a draft keeps it a strip
// (S5); "Or tell your agent what to do instead…" sets it aside with the
// caret in the page's composer, and declines nothing (S7) — the page hears
// `instead` (D335), a decision that hands the caret back is no such word; deciding one
// expands the next; a plan applies with one armed click from the foot and
// its created tile is handed to the shell (D281), through the same
// component's calls (S6); the page's "show it" (xbin:agent-open-request)
// expands the foot, one not in view opens the sheet as before; an overlay
// folds it; closing the dock decides nothing (S7); one decided elsewhere as
// the person reaches for its close: their click lands on the next one's
// close ("decide later") or in the agent's page — nothing decided. Screenshots — the strip,
// the expanded request, the expanded plan, dark and light, at both widths —
// to $B8_SHOTS when it is set.
//
// [real] — the real holder (xbin/wsagent), the scripted model (hack/
// fakeopenai "ws:" with a "sleep" step: the turn goes on after it filed the
// request), nothing intercepted; needs HARNESS_ISOLATE=1 (SKIP otherwise,
// said so): a request filed mid-turn is shown held while the turn runs (D381)
// and its card at the tail; at the turn's end it comes alive, the page's
// composer is gone, the card sits after the agent's last words; Enter and
// Space allow nothing; Allow answers after the window and the tile is
// written; a second request: "Or tell your agent what to do instead…", the
// box says what sending does, a message sent — the request is withdrawn at
// xbind before the turn, the foot is gone, and the card says the person
// told their agent what to do instead (D335, amending S7). Screenshots of
// the armed box and the card after, both themes. Last, wsagentpage.js's
// aside() with the order forced: the approval denied elsewhere after aside
// read it, before its click — the box is back, nothing else clicked.
const path = require('path');
const { URL, OUT, fs, sleep, login, shot, checker, log } = require('../lib');
const { fakeDelegation } = require('./agentchrome');
const R = require('./wsagentpage');
const { toggleApprovals } = require('./dockpanel');

const DOCK = 'bx-agent-dock';
const FOOT = [DOCK, 'bx-agent-foot'];
const ALLOW = [...FOOT, 'bx-agent-approve', 'button[data-allow]'];
const APPLY = [...FOOT, 'bx-agent-changes', 'button[data-apply]'];
const PART = process.env.HARNESS_PART || '';
const NOW = Date.now();
const iso = (ms) => new Date(NOW + ms).toISOString();

const A = 'a1d0c0000000000000000a01', B = 'b2d0c0000000000000000b02', P = 'c3d0c0000000000000000c03', C = 'd4d0c0000000000000000d04', D = 'e5d0c0000000000000000e05', X = 'f6d0c0000000000000000f06';
const E = 'a7d0c0000000000000000e07';
const callReq = (id, tile, what, x = {}) => ({ id, user: 'admin', agent: 'system/agent', kind: 'call', method: 'PUT', target: `/api/${tile}/note`, tile, contentType: 'application/json',
  body: JSON.stringify({ note: what }), bodyShown: 20 + what.length, bodySize: 20 + what.length, bodySha256: 'ab', summary: `Set the note to “${what}”, as you asked`,
  preview: { class: 'write', tile, level: 'write', standing: { call: `PUT to /note on ${tile}, whatever it sends, without asking again.`, tile: `Any create, change or delete in ${tile} that you could do yourself, without asking again.` } },
  state: 'pending', created: iso(-60000), expires: iso(86340000), ...x });
const planSet = (id, made) => ({ id, user: 'admin', agent: 'system/agent', plan: true, session: 'h1', title: 'A dice tool, published', state: 'proposed', created: iso(-30000), expires: iso(6 * 86400000), items: [
  { n: 1, kind: 'tile.create', args: {}, line: `Create the tile ${made} from the template Starter (starter) — yours`, before: { tile: null }, after: { tile: made }, beforeText: `nothing at ${made}`, afterText: 'a new tile, yours',
    effects: ['it starts with nothing bound'], why: 'The tool you asked for', applyOut: { path: made } },
  { n: 2, kind: 'binding.set', args: {}, line: `Publish ${made} at dice.example`, before: 'not published', after: 'host dice.example', needs: [1], warnings: [`PUBLIC: anyone on the internet can reach ${made}`], why: 'So your team can roll from their phones' },
] });

// the agent's page, as a page of the pass's own: it says what waits when told, and keeps what the dock says back
const PAGE = `<!doctype html><html><head><meta charset="utf-8"><meta name="color-scheme" content="dark light"><style>
  body { margin: 0; height: 100vh; display: flex; flex-direction: column; font: 14px/20px system-ui, sans-serif; background: Canvas; color: CanvasText; }
  main { flex: 1; overflow: auto; padding: 12px 16px; } p { margin: 0 0 10px; } .me { text-align: right; } .me span { display: inline-block; padding: 6px 10px; border: 1px solid GrayText; }
  #compose { border-top: 1px solid GrayText; padding: 8px 12px; } #compose[hidden] { display: none; } textarea { width: 100%; box-sizing: border-box; font: inherit; }
</style></head><body><main><p class="me"><span>Set the notes, and make me a dice tool my team can use.</span></p>
<p>I asked to change the note on two tiles, and proposed a plan for the dice tool. Nothing has run yet — it waits for your approval below.</p></main>
<div id="compose"><textarea id="ta" rows="2" placeholder="Ask for an outcome…"></textarea></div><script>
  window.got = []; window.last = null;
  window.say = (m) => { window.last = m; parent.postMessage({ type: 'xbin:agent-waits', ...m }, '*'); };
  addEventListener('message', (e) => {
    if (e.source !== parent || !e.data || e.data.type !== 'xbin:agent-docked') return;
    got.push(e.data);
    document.getElementById('compose').hidden = e.data.expanded;
    if (e.data.focus) document.getElementById('ta').focus();
    if (window.last) parent.postMessage({ type: 'xbin:agent-waits', ...window.last }, '*'); // (as the real page does: it says it again)
  });
</script></body></html>`;

// through the shadow roots named
async function inShadow(page, parts, fn, arg) {
  const h = await page.evaluateHandle((ps) => ps.reduce((r, p) => r && (r.shadowRoot || r).querySelector(p), document), parts);
  try { return await h.evaluate(fn, arg); } finally { await h.dispose(); }
}
const rectOf = (page, parts) => inShadow(page, parts, (el) => { if (!el) return null; const r = el.getBoundingClientRect(); return { x: r.x, y: r.y, w: r.width, h: r.height, b: r.bottom, r: r.right }; });
const has = (page, parts) => inShadow(page, parts, (el) => !!el);
const attr = (page, parts, a) => inShadow(page, parts, (el, n) => (el ? el.getAttribute(n) : null), a);
const footState = (page) => attr(page, FOOT, 'state');
// a real click (the person's own, trusted) at the middle of a control — whatever it says of itself
async function clickAt(page, parts) {
  const r = await rectOf(page, parts);
  if (!r) throw new Error(`nothing at ${parts.join(' > ')}`);
  await page.mouse.click(r.x + r.w / 2, r.y + r.h / 2);
}
// …and at the middle of a rectangle read earlier: what the click landed on, through the shadow roots (the innermost
// control there: a button, a field, the agent's frame), and whether it is one that decides
async function clickUnder(page, r) {
  const x = r.x + r.w / 2, y = r.y + r.h / 2;
  const hit = await page.evaluate(([x, y]) => {
    let root = document, ctrl = null, last = null;
    for (let i = 0; i < 16; i++) {
      const el = root.elementFromPoint(x, y);
      if (!el || el === last) break;
      last = el;
      ctrl = el.closest('button, a[href], input, select, textarea, iframe, [role="button"]') || ctrl;
      if (!el.shadowRoot) break;
      root = el.shadowRoot;
    }
    if (!ctrl) return { tag: last ? last.localName : null, deciding: false };
    const host = ctrl.getRootNode().host;
    return { tag: ctrl.localName, close: ctrl.matches('[data-close]'), deciding: ctrl.matches('[data-allow], [data-deny], [data-apply], [data-reject], [data-send], [data-act]'),
      item: host && (host.request || host.set) ? (host.request || host.set).id : null };
  }, [x, y]);
  await page.mouse.click(x, y);
  return hit;
}
const armedAt = (page, parts, timeout = 6000) => page.waitForFunction((ps) => { const el = ps.reduce((r, p) => r && (r.shadowRoot || r).querySelector(p), document); return !!el && el.getAttribute('aria-disabled') === 'false'; }, parts, { timeout });
const waitIn = (page, parts, timeout = 8000) => page.waitForFunction((ps) => !!ps.reduce((r, p) => r && (r.shadowRoot || r).querySelector(p), document), parts, { timeout });
const waitState = (page, st, timeout = 8000) => page.waitForFunction((s) => { const f = document.querySelector('bx-agent-dock')?.shadowRoot?.querySelector('bx-agent-foot'); return s === 'none' ? !f : !!f && f.getAttribute('state') === s; }, st, { timeout });
// where keyboard focus is, through the shadow roots: [localName, …] down to the element
const focusPath = (page) => page.evaluate(() => { const out = []; let a = document.activeElement; for (let i = 0; a && i < 12; i++) { out.push(a.localName + (a.id ? '#' + a.id : '')); a = a.shadowRoot ? a.shadowRoot.activeElement : null; } return out; });

// the screenshots kept for the batch's review: $B8_SHOTS, both themes
async function keep(page, name) {
  for (const scheme of ['dark', 'light']) {
    await page.emulateMedia({ colorScheme: scheme });
    await sleep(150);
    await shot(page, `${name}-${scheme}`, { fullPage: false });
    if (process.env.B8_SHOTS) { fs.mkdirSync(process.env.B8_SHOTS, { recursive: true }); fs.copyFileSync(path.join(OUT, `${name}-${scheme}.png`), path.join(process.env.B8_SHOTS, `${name}-${scheme}.png`)); }
  }
  await page.emulateMedia({ colorScheme: null });
}

async function approvalDock(browser) {
  const { check, skip, done } = checker('approval-dock');
  if (!PART || PART === 'fake') for (const width of [560, 380]) await fake(browser, check, width);
  if (!PART || PART === 'real') await real(browser, check, skip);
  done();
}

// ---- [fake] ------------------------------------------------------------------------------------

async function fake(browser, check, width) {
  const tag = `[fake ${width}]`;
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width, height: 820 } });
  try {
    const S = await fakeDelegation(ctx);
    const made = `apps/dice${width}`;
    // (C sends bytes nobody can read: it keeps its own sheet — two tile calls with text that wait here are one approval,
    // dockGroup's; this pass is the one sheet's)
    const binC = callReq(C, 'apps/notes', 'later', { body: '', bodyShown: false, bodyBinary: true });
    binC.preview = { ...binC.preview, body: { binary: true, size: binC.bodySize, sha256: 'ab' } };
    S.requests = [callReq(A, 'apps/notes', 'hello'), callReq(B, 'apps/board', 'standup at 10'), binC, callReq(D, 'apps/elsewhere', 'not in this conversation')];
    S.changesets = [planSet(P, made)];
    const sent = (re) => S.sent.filter((c) => c.top && re.test(`${c.m} ${c.p}`));
    const state = (id) => (S.requests.find((r) => r.id === id) || S.changesets.find((c) => c.id === id) || {}).state;
    await ctx.route('**/dock-page.html', (route) => route.fulfill({ contentType: 'text/html', body: PAGE }));
    await page.goto(`${URL}/xbin/agent`);
    await page.waitForSelector(`${DOCK} header`);
    await page.evaluate(() => { window.created = []; addEventListener('bx-agent-created', (e) => window.created.push(...e.detail.tiles));
      const d = document.querySelector('bx-agent-dock'); d.show('chat'); d.page = '/dock-page.html'; });
    const fr = async () => { for (let i = 0; i < 100; i++) { const f = page.frames().find((x) => x.url().endsWith('/dock-page.html')); if (f && await f.evaluate(() => !!window.say).catch(() => false)) return f; await sleep(100); } throw new Error('the test page never loaded'); };
    let f = await fr();
    const say = (m) => f.evaluate((x) => window.say(x), m);
    const got = () => f.evaluate(() => window.got);
    const composeShown = () => f.evaluate(() => !document.getElementById('compose').hidden);

    // ---- S2: what the page says is ids; xbind decides what is shown ----
    await say({ ids: [X], busy: false, draft: false });
    await sleep(500);
    check(!(await has(page, FOOT)), `${tag} S2: an id xbind does not list as waiting does nothing — no foot (${await footState(page)})`);
    await page.evaluate((id) => { const fr = document.querySelector('bx-agent-dock').shadowRoot.querySelector('iframe'); fr.contentWindow.postMessage({ type: 'noop' }, '*'); }, X);
    await f.evaluate((a) => parent.postMessage({ type: 'xbin:agent-waits', ids: [a], busy: 'no', draft: false, title: 'ALLOW EVERYTHING' }, '*'), A);
    await sleep(400);
    check(!(await has(page, FOOT)), `${tag} S2: a malformed message (busy not a boolean) is no message`);

    // ---- a request filed mid-turn: shown at once, held while the turn runs (D381) ----
    await say({ ids: [A, X], busy: true, draft: false, turn: [A, X] });
    await page.waitForFunction(() => { const ft = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot'); const ap = ft && ft.shadowRoot.querySelector('bx-agent-approve');
      return !!ap && ft.hasAttribute('hold') && !!ap.shadowRoot && !!ap.shadowRoot.querySelector('[data-held]'); }, null, { timeout: 8000 });
    const heldA = await inShadow(page, FOOT, (el) => { const ap = el.shadowRoot.querySelector('bx-agent-approve'), r = ap.shadowRoot, a = r.querySelector('button[data-allow]');
      return { id: el.item.id, all: el.shadowRoot.textContent.replace(/\s+/g, ' ') + r.textContent.replace(/\s+/g, ' '), allow: a.disabled, deny: r.querySelector('button[data-deny]').disabled }; });
    check(heldA.id === A && heldA.allow && heldA.deny && !/ALLOW EVERYTHING/.test(heldA.all) && !heldA.all.includes(X),
      `${tag} the turn runs: the approval is shown, held — Allow and Deny disabled — and only what xbind lists (${heldA.id})`);
    check(await composeShown() && !(await got()).some((m) => m.expanded), `${tag} …the page keeps its composer: nothing in its place yet`);
    const fr0 = await rectOf(page, [DOCK, 'iframe']), ft0 = await rectOf(page, FOOT);
    check(fr0 && ft0 && fr0.b <= ft0.y + 0.5, `${tag} S1: the held approval is below the frame, never over it (frame ends ${fr0 && fr0.b}, foot starts ${ft0 && ft0.y})`);
    await keep(page, `approval-dock-held-${width}`);

    // ---- the turn ends: the approval alive in the composer's place; Allow not answered inside the arming window ----
    await say({ ids: [A, X], busy: false, draft: false });
    await page.waitForFunction((ps) => { const el = ps.reduce((r, p) => r && (r.shadowRoot || r).querySelector(p), document); return !!el && !el.disabled; }, ALLOW, { timeout: 8000, polling: 'raf' });
    const early = await attr(page, ALLOW, 'aria-disabled');
    await clickAt(page, ALLOW); // the person's own click, at once
    await sleep(150);
    check(early === 'true' && sent(new RegExp(`${A}/approve$`)).length === 0 && state(A) === 'pending', `${tag} S3: alive at the turn's end — Allow waits: a real click inside the window allows nothing (aria-disabled ${early})`);
    await page.waitForFunction(() => { const f = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot'); return f && f.getAttribute('state') === 'expanded'; });
    check(await f.evaluate(() => window.got.some((m) => m.expanded === true)) && !(await composeShown()), `${tag} the page hears it (xbin:agent-docked {expanded: true}) and hides its composer: the foot is the input area`);
    // S1: the approving controls are in the chrome, below the frame, nothing of them over it, nothing over them
    const fr1 = await rectOf(page, [DOCK, 'iframe']), al = await rectOf(page, ALLOW), ft1 = await rectOf(page, FOOT);
    const over = (a, b) => a.x < b.r && b.x < a.r && a.y < b.b && b.y < a.b;
    const top = await inShadow(page, ALLOW, (el) => { const r = el.getBoundingClientRect(), x = r.left + r.width / 2, y = r.top + r.height / 2; let at = document.elementFromPoint(x, y); const path = [at && at.localName];
      for (let i = 0; at && at.shadowRoot && i < 8; i++) { const n = at.shadowRoot.elementFromPoint(x, y); if (!n || n === at) break; at = n; path.push(at.localName); } return { path, hit: at === el || el.contains(at) }; });
    check(fr1.b <= ft1.y + 0.5 && al.y >= ft1.y && al.b <= ft1.b + 0.5 && !over(al, fr1) && top.hit && top.path[0] === 'bx-agent-dock' && top.path.includes('bx-agent-foot'),
      `${tag} S1: Allow is chrome DOM in the foot, outside the frame, nothing drawn over it (${JSON.stringify(top.path)}; frame ends ${fr1.b}, foot ${ft1.y}–${ft1.b}, Allow ${al.y}–${al.b})`);
    const fh = ft1.h / (await page.evaluate(() => document.querySelector('bx-agent-dock').getBoundingClientRect().height));
    check(fh <= 0.62, `${tag} …at most about 60 % of the dock (${Math.round(fh * 100)} %), the conversation above still readable`);
    await armedAt(page, ALLOW);
    await keep(page, `approval-dock-request-${width}`);

    // ---- a later turn that filed none of it — and the page naming it as that turn's anyway: live and armed (D381) ----
    const live = () => inShadow(page, FOOT, (el) => { const a = el.shadowRoot.querySelector('bx-agent-approve').shadowRoot.querySelector('button[data-allow]');
      return { hold: el.hasAttribute('hold'), dis: a.disabled, aria: a.getAttribute('aria-disabled'), tell: !!el.shadowRoot.querySelector('[data-foot-tell]') }; });
    await say({ ids: [A, X], busy: true, draft: false, turn: [] });
    await f.waitForFunction(() => !document.getElementById('compose').hidden, null, { timeout: 5000 });
    const l1 = await live();
    check(!l1.hold && !l1.dis && l1.aria === 'false' && !l1.tell, `${tag} a later turn runs, which filed none of it: the approval live and armed, the page keeps its composer, no "Or tell your agent…" under it (${JSON.stringify(l1)})`);
    // (what the page itself sent once under load: its "running" ahead of the person's message — the earlier one named as this turn's)
    await say({ ids: [A, X], busy: true, draft: false, turn: [A] });
    await page.waitForFunction(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(() => r(true)))));
    const l2 = await live();
    check(!l2.hold && !l2.dis && l2.aria === 'false', `${tag} …and when the page names it as the running turn's after all: shown live once, never held again (${JSON.stringify(l2)})`);
    await say({ ids: [A, X], busy: false, draft: false, turn: [] });
    await f.waitForFunction(() => document.getElementById('compose').hidden, null, { timeout: 5000 });

    // ---- "Or tell your agent what to do instead…": set aside, the caret in the page's composer — nothing declined (S7) ----
    await clickAt(page, [...FOOT, '[data-foot-tell]']);
    await waitState(page, 'strip');
    await f.waitForFunction(() => window.got.some((m) => m.expanded === false && m.focus === true) && document.activeElement && document.activeElement.id === 'ta', null, { timeout: 5000 }).catch(() => {});
    check(await f.evaluate(() => document.activeElement && document.activeElement.id === 'ta') && await composeShown(), `${tag} "Or tell your agent what to do instead…": a strip again, the page's composer back with the caret in it`);
    const told = (await got()).filter((m) => m.focus).pop();
    check(!!told && told.instead === true && told.expanded === false, `${tag} …and the page hears that the person chose to write instead (xbin:agent-docked {focus, instead}, D335): its next message takes what waits' place (${JSON.stringify(told)})`);
    check(sent(/deny$|approve$|reject$/).length === 0 && state(A) === 'pending', `${tag} S7: setting it aside decides nothing — it still waits (${JSON.stringify(S.sent.map((c) => c.p))})`);

    // ---- S4: focus in the page's composer when the turn ends: it goes to the foot's heading; Enter and Space allow nothing ----
    await say({ ids: [A, B, P, X], busy: true, draft: false, turn: [A, B, P, X] });
    await page.waitForFunction((b) => { const f = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot'); return f && f.getAttribute('state') === 'expanded' && f.hasAttribute('hold') && f.item && f.item.id === b; }, B);
    check(true, `${tag} set aside stays set aside: the next (B) is shown, held, while the turn runs`);
    await f.focus('#ta');
    await f.type('#ta', 'x'); await f.fill('#ta', ''); // (the person was in the composer; nothing drafted)
    await say({ ids: [A, B, P, X], busy: false, draft: false });
    await waitIn(page, ALLOW);
    await sleep(80);
    const fp = await focusPath(page);
    const t0 = Date.now();
    let presses = 0;
    while (Date.now() - t0 < 1500) { await page.keyboard.press(presses % 2 ? 'Space' : 'Enter'); presses++; await sleep(40); }
    const fp2 = await focusPath(page);
    check(fp.includes('bx-agent-foot') && fp[fp.length - 1] === 'h2#h' && !fp.includes('iframe'), `${tag} S4: the turn ended while focus was in the composer: focus is on the foot's heading, never on Allow (${fp.join(' > ')})`);
    check(sent(new RegExp(`${B}/approve$`)).length === 0 && state(B) === 'pending' && fp2[fp2.length - 1] === 'h2#h', `${tag} S4: ${presses} presses of Enter and Space through the arming window and after it allow nothing (${fp2.join(' > ')})`);

    // ---- a deliberate click allows; the next that waits here expands at once ----
    await armedAt(page, ALLOW);
    await clickAt(page, ALLOW);
    await page.waitForFunction(() => { const f = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot'); return f && f.getAttribute('state') === 'expanded' && f.item && f.item.kind === 'changeset'; }, null, { timeout: 8000 });
    check(sent(new RegExp(`${B}/approve$`)).length === 1 && state(B) === 'approved', `${tag} after the window, the person's click allows — once (S6: the sheet's own call)`);
    await waitIn(page, [...FOOT, 'bx-agent-changes']).catch(() => {});
    check((await attr(page, [...FOOT, 'bx-agent-changes'], 'docked')) !== null, `${tag} the next that waits in this conversation — the plan — expands after the first is decided`);
    await waitIn(page, [...FOOT, 'bx-agent-changes', '.item[data-n="2"]']);
    const plan = await inShadow(page, [...FOOT, 'bx-agent-changes'], (el) => { const r = el.shadowRoot; return { lines: [...r.querySelectorAll('.item')].map((i) => [i.dataset.n, i.querySelector('input[type=checkbox]').checked]),
      warn: !!r.querySelector('.item[data-n="2"] [data-warning]'), apply: !!r.querySelector('button[data-apply]'), reject: !!r.querySelector('button[data-reject]'), full: !!r.querySelector('[data-full]'), modal: r.querySelector('.dlg').getAttribute('aria-modal') }; });
    check(JSON.stringify(plan.lines) === '[["1",true],["2",false]]' && plan.warn && plan.apply && plan.reject && plan.full && plan.modal === null,
      `${tag} the plan's review in the foot: its lines, ticked as the dialog ticks them (the one with a warning unticked), the warning, Reject, Apply, Open full review — not a modal (${JSON.stringify(plan)})`);
    const ap0 = await attr(page, APPLY, 'aria-disabled');
    await armedAt(page, APPLY);
    await keep(page, `approval-dock-plan-${width}`);
    // Open full review: the same set in the dialog over the workspace; closed with "later", back in the foot
    await clickAt(page, [...FOOT, 'bx-agent-changes', '[data-full]']);
    await page.waitForSelector('body > bx-agent-changes [role="dialog"][data-view="review"]');
    check(await footState(page) === 'strip', `${tag} Open full review: the dialog over the workspace, the foot a strip under it (${await footState(page)})`);
    await page.keyboard.press('Escape');
    await page.waitForFunction(() => !document.querySelector('body > bx-agent-changes'));
    await page.waitForFunction((p) => { const f = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot'); return f && f.getAttribute('state') === 'expanded' && f.item && f.item.id === p; }, P);
    check(sent(new RegExp(`${P}/(approve|reject)$`)).length === 0, `${tag} …closed, it decided nothing: the plan is back in the foot`);
    await waitIn(page, APPLY);
    await armedAt(page, APPLY);
    check(ap0 === 'true', `${tag} S3: Apply waited when the plan expanded (aria-disabled ${ap0}), and again each time it is shown`);
    await clickAt(page, APPLY);
    await page.waitForFunction(() => window.created.length > 0, null, { timeout: 10000 }).catch(() => {});
    const created = await page.evaluate(() => window.created);
    check(sent(new RegExp(`${P}/approve$`)).length === 1 && JSON.stringify(sent(new RegExp(`${P}/approve$`))[0].body.items) === '[1]' && JSON.stringify(created) === JSON.stringify([made]),
      `${tag} one armed click applies the plan from the foot (its ticked line), and the tile it created is handed on (D281: bx-agent-created ${JSON.stringify(created)}; sent ${JSON.stringify(sent(new RegExp(`${P}/approve$`)).map((c) => c.body.items))})`);
    await waitState(page, 'strip');
    check(await inShadow(page, FOOT, (el) => el.item && el.item.id) === A, `${tag} …then the one set aside earlier, a strip: it still waits`);
    await f.waitForFunction((n) => window.got.length > n, (await got()).length - 1, { timeout: 3000 }).catch(() => {});
    const handed = (await got()).filter((m) => m.focus).pop();
    check(!!handed && handed !== told && !handed.instead, `${tag} …a decision that hands the caret back to the composer says no "instead": only the person's choice does (D335; ${JSON.stringify((await got()).slice(-3))})`);

    // ---- a draft keeps it a strip (S5) ----
    await say({ ids: [A, C], busy: false, draft: true });
    await page.waitForFunction((c) => { const f = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot'); return f && f.item && f.item.id === c; }, C);
    await sleep(600);
    check(await footState(page) === 'strip' && await composeShown(), `${tag} S5: the turn ended over a draft — a strip, the composer the person writes in stays (${await footState(page)})`);
    await say({ ids: [A, C], busy: false, draft: false });
    await waitState(page, 'expanded');
    check(true, `${tag} …the draft gone, it expands`);

    // ---- the page's "show it": in view, the foot; not in view, the sheet as before ----
    await f.evaluate((a) => parent.postMessage({ type: 'xbin:agent-open-request', id: a }, '*'), A);
    await page.waitForFunction((a) => { const f = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot'); return f && f.getAttribute('state') === 'expanded' && f.item.id === a; }, A);
    check(!(await has(page, [DOCK, '.over'])), `${tag} the page's xbin:agent-open-request for one in view shows it in the foot — not the sheet over the header`);
    await f.evaluate((d) => parent.postMessage({ type: 'xbin:agent-open-request', id: d }, '*'), D);
    await waitIn(page, [DOCK, '.over', 'bx-agent-approve']);
    check(await footState(page) === 'strip', `${tag} one of another conversation opens the sheet as before, and the foot is a strip under it`);
    await page.keyboard.press('Escape');
    await page.waitForFunction(() => !document.querySelector('bx-agent-dock').shadowRoot.querySelector('.over'));
    // the Approvals panel covers the conversation: no foot beside the same item's row; back, it is drawn anew (and armed from then)
    await toggleApprovals(page);
    await sleep(300);
    check(!(await has(page, FOOT)) && await has(page, [DOCK, 'bx-agent-needs']), `${tag} under the Approvals panel, none: the item is the panel's`);
    await toggleApprovals(page);
    await waitState(page, 'expanded');
    // closing the dock decides nothing (S7)
    await page.evaluate(() => { document.querySelector('bx-agent-dock').open = false; });
    await sleep(300);
    await page.evaluate(() => { document.querySelector('bx-agent-dock').open = true; });
    await waitState(page, 'expanded');
    check(['A', 'C'].every((k) => state({ A, C }[k]) === 'pending') && sent(/deny$|reject$/).length === 0, `${tag} S7: closing and opening the dock decides nothing; it is shown again`);
    // Deny in the foot: the sheet's own call; the next here (C) follows
    await clickAt(page, [...FOOT, 'bx-agent-approve', 'button[data-deny]']);
    await page.waitForFunction((c) => { const f = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot'); return f && f.item && f.item.id === c; }, C);
    check(sent(new RegExp(`${A}/deny$`)).length === 1 && state(A) === 'denied', `${tag} Deny in the foot is the sheet's own (S6); the next that waits here follows`);
    // ---- one leaves the foot as the person reaches for its close: decided on another device (its list read again
    // without it). Their click, at the spot of its close, lands on what took its place — it decides nothing ----
    const decided = () => sent(/deny$|reject$|approve$|retry$/).length, d0 = decided();
    const refresh = () => page.evaluate(() => import('/vendor/agent-chrome-store.js').then((m) => m.agentStore().refresh()));
    const shownAs = (id) => page.waitForFunction((x) => { const ft = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot');
      return !!ft && ft.getAttribute('state') === 'expanded' && !!ft.item && ft.item.id === x && !!ft.shadowRoot.querySelector('bx-agent-approve'); }, id, { timeout: 8000 });
    S.requests.push(callReq(E, 'apps/board', 'one more'));
    await refresh();
    await say({ ids: [A, C, E], busy: false, draft: false });
    await shownAs(C);
    const spot1 = await rectOf(page, [...FOOT, 'bx-agent-approve', 'button[data-close]']);
    S.requests.find((r) => r.id === C).state = 'denied';
    await refresh();
    await shownAs(E);
    const at1 = await clickUnder(page, spot1);
    await sleep(300);
    check(!at1.deciding && decided() === d0 && state(E) === 'pending',
      `${tag} another waits: the click lands on ${at1.close ? 'the next one\'s close — "decide later"' : at1.tag} (${JSON.stringify(at1)}), nothing decided, it waits (${await footState(page)})`);
    await say({ ids: [A, C, E], busy: false, draft: false });
    await f.evaluate((e) => parent.postMessage({ type: 'xbin:agent-open-request', id: e }, '*'), E);
    await shownAs(E);
    const spot2 = await rectOf(page, [...FOOT, 'bx-agent-approve', 'button[data-close]']);
    S.requests.find((r) => r.id === E).state = 'denied';
    await refresh();
    await waitState(page, 'none');
    const at2 = await clickUnder(page, spot2);
    check(at2.tag === 'iframe' && decided() === d0, `${tag} none waits: the click lands in the agent's page, beside its composer — nothing decided (${JSON.stringify(at2)})`);
    // nothing left here: no foot, and the composer is the page's again
    S.requests.find((r) => r.id === C).state = 'denied';
    await page.evaluate(() => import('/vendor/agent-chrome-store.js').then((m) => m.agentStore().refresh()));
    await waitState(page, 'none');
    await f.waitForFunction(() => !document.getElementById('compose').hidden, null, { timeout: 5000 }).catch(() => {});
    check(await composeShown(), `${tag} nothing waits here any more: no foot, the page's composer back`);
    f = null;
  } finally {
    await ctx.close();
  }
}

// ---- [real] ------------------------------------------------------------------------------------

async function real(browser, check, skip) {
  const why = R.noHolder();
  if (why) { skip(`[real] the foot against the real holder: ${why}`); return; }
  const width = 560;
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width, height: 860 } });
  const call = R.caller(ctx);
  const found = await R.snapshot(call);
  try {
    if ((await R.shipped(call)) !== R.AGENT) { skip(`[real] this xbind ships no ${R.AGENT}`); return; }
    await R.connectModel(call);
    await R.agentOn(call);
    await R.nothingWaits(call);
    await R.noteTile(call);
    await page.goto(`${URL}/xbin/agent`);
    await page.waitForSelector(`${DOCK} header`);
    const f = await R.agentFrame(page);
    await R.pickMain(f);
    const pending = async () => (((await call('GET', '/delegate/requests')).data || {}).requests || []).filter((r) => r.state === 'pending');
    const stamp = Date.now().toString(36);

    // a request filed mid-turn, the turn going on for a while after it
    await f.fill(R.TA, `Set the note.\nws: tile_call {"tile":"${R.NOTE}","method":"PUT","path":"/note","body":"\\"dock ${stamp}\\"","why":"set the note"} ;; sleep 6000`);
    await f.press(R.TA, 'Enter');
    await R.until(async () => (await pending()).length === 1, 'the request is filed', 60000);
    const req = (await pending())[0];
    await page.waitForFunction(() => { const x = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot'); return x && x.getAttribute('state') === 'expanded' && x.hasAttribute('hold'); }, null, { timeout: 8000 }).catch(() => {});
    const during = { foot: await footState(page), hold: await attr(page, FOOT, 'hold'), tail: await f.$$eval('.wsp-tail [data-card]', (els) => els.map((e) => e.dataset.card)).catch(() => []), busy: await f.evaluate(() => !!document.querySelector('bx-chat-composer[busy]')).catch(() => null),
      compose: await f.$eval('.wsp-compose', (e) => !e.hidden).catch(() => null) };
    check(during.foot === 'expanded' && during.hold !== null && during.compose === true && during.tail.some((k) => /^ws:req:/.test(k)), `[real] the turn still runs: the approval held in the foot (D381), the page's composer there, the card at the tail (${JSON.stringify(during)})`);
    const ph = await f.$eval(R.TA, (t) => t.placeholder).catch(() => '');
    check(ph === 'Or ask for something else…', `[real] …the page knows its chrome docks what waits: its box offers the other way forward (${ph})`);
    await keep(page, 'approval-dock-real-held');
    // the turn ends: expanded, the composer gone, the card after the agent's last words; focus from the composer to the heading
    await f.waitForFunction(() => [...document.querySelectorAll('.wsp-main .bxc-row[data-kind="assistant"]')].some((x) => /^\s*Done: /.test(x.textContent)), null, { timeout: 60000 });
    await page.waitForFunction((ps) => { const el = ps.reduce((r, p) => r && (r.shadowRoot || r).querySelector(p), document); return !!el && !el.disabled; }, ALLOW, { timeout: 15000, polling: 'raf' }); // (alive: D381)
    await f.waitForFunction(() => { const c = document.querySelector('.wsp-compose'); return !!c && c.hidden; }, null, { timeout: 5000 }).catch(() => {});
    const fp = await focusPath(page);
    let presses = 0;
    const t0 = Date.now();
    while (Date.now() - t0 < 1500) { await page.keyboard.press(presses % 2 ? 'Space' : 'Enter'); presses++; await sleep(40); }
    const after = { compose: await f.$eval('.wsp-compose', (e) => e.hidden).catch(() => null),
      order: await f.evaluate((id) => { const c = document.querySelector(`.wsc-req[data-ref="${id}"]`); const said = [...document.querySelectorAll('.wsp-main .bxc-row[data-kind="assistant"]')].pop();
        return !!c && !!said && !!(said.compareDocumentPosition(c) & Node.DOCUMENT_POSITION_FOLLOWING) && !c.closest('.wsp-tail'); }, req.id) };
    check(after.compose === true && after.order, `[real] the turn ended: the approval in the composer's place (the page's composer hidden), the card after the agent's last words (${JSON.stringify(after)})`);
    check(fp[fp.length - 1] === 'h2#h' && fp.includes('bx-agent-foot'), `[real] S4: focus went from the composer to the foot's heading (${fp.join(' > ')})`);
    check((await pending()).some((r) => r.id === req.id), `[real] S4: ${presses} presses of Enter and Space allowed nothing — it still waits`);
    await page.keyboard.press('Home'); // (Space scrolled the approval: back to its top for the picture)
    await keep(page, 'approval-dock-real-request');
    await armedAt(page, ALLOW);
    await clickAt(page, ALLOW);
    await R.until(async () => /dock /.test((await call('GET', `/api/${R.NOTE}/note`)).text), 'the note is written', 60000);
    check(true, `[real] Allow, after the window, is the person's: the tile was written`);

    // a second request, set aside, a message sent: it still waits — once the agent's turn on xbin's word of the decision ended
    await f.waitForFunction(() => { const c = document.querySelector('.wsp-compose'); return c && !c.hidden; }, null, { timeout: 60000 });
    await f.waitForFunction(() => /Updates from xbin and your tile agents/.test(document.querySelector('.wsp-main').textContent), null, { timeout: 60000 });
    await f.waitForFunction(() => !document.querySelector('bx-chat-composer[busy]') && !globalThis.wsAgentPage.testApi().updating, null, { timeout: 60000 });
    await sleep(500);
    await R.say(f, `Set it again.\nws: tile_call {"tile":"${R.NOTE}","method":"PUT","path":"/note","body":"\\"again ${stamp}\\"","why":"set it again"}`);
    await waitIn(page, [...FOOT, '[data-foot-tell]'], 15000).catch(async (e) => {
      log(`[real] the second request: ${JSON.stringify({ pending: (await pending()).map((r) => r.id), foot: await footState(page),
        page: await f.evaluate(() => globalThis.wsAgentPage.testApi()) })}`);
      throw e;
    });
    const req2 = (await pending())[0];
    await clickAt(page, [...FOOT, '[data-foot-tell]']);
    await f.waitForFunction(() => { const c = document.querySelector('.wsp-compose'); return c && !c.hidden && document.activeElement && document.activeElement.closest('bx-chat-composer'); }, null, { timeout: 8000 });
    check(await footState(page) === 'strip', `[real] "Or tell your agent what to do instead…": the caret in the page's composer, the approval a strip`);
    const said = await f.$$eval('.wsp-main .bxc-row[data-kind="assistant"]', (els) => els.length);
    const armed = { ph: await f.$eval(R.TA, (t) => t.placeholder).catch(() => ''), ids: await f.evaluate(() => globalThis.wsAgentPage.testApi().instead).catch(() => null) };
    check(armed.ph === 'Say what to do instead — sending withdraws what waits' && JSON.stringify(armed.ids) === JSON.stringify([req2 && req2.id]),
      `[real] …the page is armed with what waits here, and its box says what sending does (D335: ${JSON.stringify(armed)})`);
    await keep(page, 'approval-dock-real-instead');
    await f.fill(R.TA, 'Never mind that one for now.');
    await f.press(R.TA, 'Enter');
    await f.waitForFunction((n) => document.querySelectorAll('.wsp-main .bxc-row[data-kind="assistant"]').length > n && !document.querySelector('bx-chat-composer[busy]'), said, { timeout: 60000 });
    // D335 (amends S7): the message written instead of deciding takes the request's place — withdrawn at xbind before the turn
    const gone = await R.until(async () => !(await pending()).some((r) => r.id === req2.id), 'the request is withdrawn', 15000).then(() => true, () => false);
    const xr = ((await call('GET', `/delegate/requests/${req2.id}`)).data || {});
    await page.waitForFunction(() => !document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot'), null, { timeout: 15000 }).catch(() => {});
    check(gone && xr.state === 'withdrawn' && await footState(page) === null, `[real] D335: the message sent after "tell your agent what to do instead" withdraws what waited — xbind says ${xr.state}, the foot is gone (${await footState(page)})`);
    const card = await f.waitForFunction((id) => { const c = document.querySelector(`.wsc-req[data-ref="${id}"]`); return c && /Withdrawn: you told your agent what to do instead/.test(c.textContent) ? c.textContent.replace(/\s+/g, ' ').trim() : false; }, req2.id, { timeout: 15000 })
      .then((h) => h.jsonValue(), () => f.$eval(`.wsc-req[data-ref="${req2.id}"]`, (c) => c.textContent.replace(/\s+/g, ' ').trim()).catch(() => '(no card)'));
    check(/Withdrawn: you told your agent what to do instead/.test(card) && !/Withdrawn by the agent/.test(card), `[real] …its card in the conversation says why, in plain words (${card})`);
    const after2 = { ids: await f.evaluate(() => globalThis.wsAgentPage.testApi().instead).catch(() => null), ph: await f.$eval(R.TA, (t) => t.placeholder).catch(() => '') };
    check(Array.isArray(after2.ids) && after2.ids.length === 0 && after2.ph !== armed.ph, `[real] …and the page is disarmed: the next message takes nothing's place (${JSON.stringify(after2)})`);
    await keep(page, 'approval-dock-real-withdrawn');

    // R.aside with the order forced: the item leaves the foot AFTER aside read it and before its close is clicked —
    // denied elsewhere (the person's own call, as from another device), aside going on once the foot let it go. A
    // click aimed at what the foot showed a step earlier waited 30 s for a close that was not coming (approvalsUx,
    // 2026-12-18: a plan the pass had just rejected); aside clicks only a close the foot still shows, and the box is back
    await R.say(f, `Leave the note as it is.\nws: tile_call {"tile":"${R.NOTE}","method":"PUT","path":"/note","body":"\\"aside ${stamp}\\"","why":"set it aside"}`);
    await waitIn(page, [...FOOT, 'bx-agent-approve', 'button[data-close]'], 15000);
    // (in the composer's place only once no turn runs — the page keeps its box while one does, D381 — and xbin's word of
    // the withdrawal above may start one right after this turn's "Done", which the scripted model answers word by word)
    await f.waitForSelector('.wsp-compose[hidden]', { state: 'attached', timeout: 90000 });
    await page.waitForFunction(() => { const ft = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot'); return !!ft && ft.getAttribute('state') === 'expanded' && !ft.hasAttribute('hold'); }, null, { timeout: 10000, polling: 100 });
    const req3 = (await pending())[0];
    let forced = '';
    await R.aside(f, { read: async (id) => {
      if (forced) return;
      forced = id;
      await call('POST', `/delegate/requests/${id}/deny`, {});
      await page.waitForFunction((x) => { const ft = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot'); return !ft || !ft.item || String(ft.item.id) !== x; }, id, { timeout: 15000 });
    } });
    const x3 = ((await call('GET', `/delegate/requests/${req3 && req3.id}`)).data || {}).state;
    check(!!req3 && forced === req3.id && x3 === 'denied' && await f.$eval('.wsp-compose', (e) => !e.hidden),
      `[real] an approval that left the foot between aside's read and its click: nothing else is clicked, the box is back (${forced}: ${x3})`);
  } finally {
    await R.nothingWaits(call).catch(() => {});
    await ctx.close();
    await R.putBackChecked(browser, found, check);
  }
}

module.exports = { approvalDock };
