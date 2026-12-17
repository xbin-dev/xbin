// hack/ui-harness/passes/copymarkdown.js — a message's Copy as Markdown in
// xbind's agent UIs, through a real xbind (the chat kit's copyView, kit
// revision 7):
//   (a) the tile's Agent tab (bx-agent, the scripted agent: XBIN_AGENT_FAKE):
//       the person's message and the agent's answer each put their markdown
//       source on the clipboard — text/plain alone, byte for byte; the button
//       is unseen until the pointer is on the message, beside the text and
//       over none of it, moves nothing when it shows; a check and "Copied",
//       then back; the keyboard reaches it (shown on its focus) and Enter
//       copies; a selection's Ctrl+C holds none of its words;
//   (b) the agent template in its tile frame (apps/agent on the scripted
//       model): its Copy hands xbin:copy up with the text and an empty HTML,
//       and the shell's frame writes text/plain alone;
//   (c) the workspace agent's dock: a page in its frame that asks xbin:copy
//       is answered true and the clipboard holds its text alone;
//   (d) a touch screen (nothing hovers): the Agent tab's buttons are there
//       without a hover, beside the text, and a tap copies.
// Run in both themes (HARNESS_THEME=light). Screenshots out/copymd-*.png
// (hover, focus, "Copied", touch) — copied to $COPYMD_SHOTS when set.
const { URL, OUT, fs, sleep, login, closeCtx, settle, fr, waitFor, waitSel, openShell, usePersonalScreen, openTile, foldPrompts, closeTile, tileFrame, shotEl, shot, checker, THEME, noGocryptfs } = require('../lib');

const TILE = 'apps/crawler';
const VIEW = { viewport: { width: 1400, height: 1300 } };
const POP = `bx-frame[src="${TILE}"] .pop`;
const AG = `bx-frame[src="${TILE}"] bx-agent`;
// what the person sends: markdown a byte out of place would show — a heading, nested lists, emphasis, a table with an
// escaped pipe, a fence holding table-looking text. (The scripted agent answers "echo: <it>"; no word of its scripts
// may be in it: fail, crash, perm, term, env, write, burst, slow…)
const MD = ['# Steps', '', '1. **first** step', '   - nested *item*', '     - deeper `code`', '2. second step', '',
  '| a | b \\| c |', '|:--|--:|', '| 1 | 2 |', '', '```go', 'func main() { x := "| not | a | table |" }', '```'].join('\n');

// the clipboard as the shell page reads it: every flavour on it
const clipboard = (page) => page.evaluate(async () => {
  const out = {};
  for (const it of await navigator.clipboard.read()) for (const t of it.types) out[t] = await (await it.getType(t)).text();
  return out;
});
const clearClip = (page) => page.evaluate(() => navigator.clipboard.writeText('(cleared)'));
const keep = (name) => { const dir = process.env.COPYMD_SHOTS; if (dir) { fs.mkdirSync(dir, { recursive: true }); fs.copyFileSync(`${OUT}/${name}.png`, `${dir}/${name}.png`); } };

// a message row's button: how it looks, what it says, whether it covers the message's text (in the Agent tab's shadow root)
const btn = (page, row) => page.locator(`${AG} ${row}`).last().evaluate((r) => {
  const box = r.querySelector('.bxc-acts'), b = box && box.querySelector('.bxc-act:not([data-diagnose])');
  if (!b) return null;
  const q = b.getBoundingClientRect();
  const text = r.querySelector('.bxc-md, .bxc-text');
  const rg = document.createRange(); rg.selectNodeContents(text);
  const over = [...rg.getClientRects()].some((t) => t.width > 0 && t.left < q.right && t.right > q.left && t.top < q.bottom && t.bottom > q.top);
  return { opacity: getComputedStyle(b).opacity, label: b.getAttribute('aria-label'), title: b.title, icon: b.firstElementChild && b.firstElementChild.getAttribute('name'),
    said: (box.querySelector('.bxc-cpw') || {}).textContent || '', copied: box.dataset.copied || '', over, w: Math.round(q.width), h: Math.round(q.height),
    // where the text sits in its row (the row may scroll; the text must not move in it)
    select: getComputedStyle(box).userSelect, text: (() => { const a = r.getBoundingClientRect(), t = text.getBoundingClientRect(); return [t.left - a.left, t.top - a.top, t.width, t.height].map(Math.round).join(); })() };
});

async function openAgentTab(page) {
  await openShell(page);
  await usePersonalScreen(page);
  await openTile(page, TILE);
  await page.locator(`.card[data-path="${TILE}"]`).evaluate((el) => el.scrollIntoView({ block: 'start' }));
  await fr(page, TILE, (f) => f.open('term'));
  await fr(page, TILE, (f, t, b) => f.setPop(b), { x: 120, y: 60, w: 900, h: 820 }); // room for a whole answer
  await settle(page);
}

async function copyMarkdown(browser) {
  const { check, skip, done } = checker(`copy-markdown-${THEME}`);
  const tag = THEME;

  // ---- (a) the Agent tab ----
  if (process.env.HARNESS_ISOLATE === '1') skip('the Agent tab\'s part: the scripted agent (XBIN_AGENT_FAKE, a host path) can\'t start inside a tile\'s sandbox under HARNESS_ISOLATE=1');
  else {
    const { ctx, page } = await login(browser, 'admin', 'admin', VIEW);
    await ctx.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: URL });
    for (const s of await (await ctx.request.get(`${URL}/api/xbin/term/sessions?cwd=apps%2Fcrawler`)).json()) await ctx.request.delete(`${URL}/ws/term?session=${encodeURIComponent(s.id)}`);
    await openAgentTab(page);
    await fr(page, TILE, (f) => f.newAgent());
    await waitSel(page, AG, { timeout: 15000 });
    await waitFor(page, (t) => (t.frameFor('apps/crawler')?.testApi().agent()?.provider) !== undefined, null, { timeout: 10000, label: 'providers loaded' });
    await fr(page, TILE, (f) => f.agent().setProvider('fake'));
    await fr(page, TILE, (f, t, md) => f.agent().send(md), MD);
    await waitFor(page, (t) => { const a = t.frameFor('apps/crawler')?.testApi().agent(); return a && a.status === 'idle' && a.blocks.some((b) => b.kind === 'msg' && b.role === 'agent' && /^echo: /.test(b.text || '')); },
      null, { timeout: 20000, label: 'the scripted agent answered' });
    const held = await fr(page, TILE, (f) => f.agent().blocks.filter((b) => b.kind === 'msg').map((b) => [b.role, b.text]));
    const asked = (held.find((m) => m[0] === 'user') || [])[1], answer = (held.find((m) => m[0] === 'agent') || [])[1];
    check(asked === MD && answer === `echo: ${MD}`, `the turn as the fold holds it: the person's markdown, the agent's echo (${JSON.stringify(held).slice(0, 160)})`);
    const U = '.bxc-row[data-kind="user"]', A = '.bxc-row[data-kind="assistant"]';
    await page.mouse.move(2, 2);
    await settle(page);
    let st = await btn(page, A);
    check(st && st.opacity === '0' && st.label === 'Copy as Markdown' && st.title === 'Copy as Markdown' && st.icon === 'copy' && st.select === 'none',
      `the answer's Copy as Markdown is there, unseen until the pointer comes, never selectable (${JSON.stringify(st)})`);
    const textBefore = st.text;
    await page.locator(`${AG} ${A} .bxc-md`).last().hover();
    st = await btn(page, A);
    check(st.opacity === '1' && !st.over && st.w <= 22 && st.h <= 22 && st.text === textBefore, `…shown with the pointer on the message: small, over none of its text, and the text didn't move (${JSON.stringify(st)})`);
    await shotEl(page, POP, `copymd-tab-hover-${tag}`); keep(`copymd-tab-hover-${tag}`);
    await clearClip(page);
    await page.locator(`${AG} ${A} .bxc-act:not([data-diagnose])`).last().click();
    await page.waitForFunction(() => true);
    await sleep(150);
    let c = await clipboard(page);
    check(Object.keys(c).join() === 'text/plain' && c['text/plain'] === `echo: ${MD}`, `Copy: the answer's markdown on the clipboard, byte for byte, text/plain alone (${JSON.stringify(c).slice(0, 200)})`);
    st = await btn(page, A);
    check(st.copied === 'done' && st.said === 'Copied' && st.icon === 'check' && st.text === textBefore, `…the button says "Copied" with a check, in its place, and nothing moved (${JSON.stringify(st)})`);
    await shotEl(page, POP, `copymd-tab-copied-${tag}`); keep(`copymd-tab-copied-${tag}`);
    // a selection over the turn, copied with Ctrl+C while the button says "Copied": none of its words
    const sel = await page.locator(`${AG} ${A}`).last().evaluate((row) => {
      const sc = row.parentElement; const r = document.createRange(); r.setStartBefore(sc.firstElementChild); r.setEndAfter(row);
      const s = getSelection(); s.removeAllRanges(); s.addRange(r); return s.toString().length;
    });
    await page.keyboard.press('Control+c');
    await sleep(150);
    c = await clipboard(page);
    check(sel > 0 && /first/.test(c['text/plain'] || '') && !/Copied|Copy as Markdown/.test(c['text/plain'] || ''), `a selection's own copy holds no word of the button (${JSON.stringify((c['text/plain'] || '').slice(-120))})`);
    await page.evaluate(() => getSelection().removeAllRanges());
    await page.mouse.move(2, 2);
    await sleep(1700);
    st = await btn(page, A);
    check(st.copied === '' && st.said === '' && st.icon === 'copy' && st.opacity === '0', `…a second and a half later it is back, unseen without the pointer (${JSON.stringify(st)})`);
    // the person's own message
    await page.locator(`${AG} ${U} .bxc-text`).last().hover();
    st = await btn(page, U);
    check(st && st.opacity === '1' && !st.over && st.label === 'Copy as Markdown', `the person's message has the same button, beside their bubble, over none of its text (${JSON.stringify(st)})`);
    await clearClip(page);
    await page.locator(`${AG} ${U} .bxc-act:not([data-diagnose])`).last().click();
    await sleep(150);
    c = await clipboard(page);
    check(Object.keys(c).join() === 'text/plain' && c['text/plain'] === MD, `…and copies what they sent, as they wrote it (${JSON.stringify(c).slice(0, 160)})`);
    // the keyboard: from the person's message, Tab reaches the answer's button — shown on its focus — and Enter copies
    await page.locator(`${AG} ${U} .bxc-text`).last().click();
    await page.mouse.move(2, 2);
    let focus = null;
    for (let i = 0; i < 4 && !(focus && focus.on); i++) {
      await page.keyboard.press('Tab');
      focus = await page.evaluate(() => { let a = document.activeElement; while (a && a.shadowRoot && a.shadowRoot.activeElement) a = a.shadowRoot.activeElement;
        return a ? { on: a.matches('.bxc-act:not([data-diagnose])') && !!a.closest('.bxc-row[data-kind="assistant"]'), opacity: getComputedStyle(a).opacity, label: a.getAttribute('aria-label') } : null; });
    }
    check(focus && focus.on && focus.opacity === '1' && focus.label === 'Copy as Markdown', `Tab from the person's message reaches the answer's button, shown on its focus (${JSON.stringify(focus)})`);
    await shotEl(page, POP, `copymd-tab-focus-${tag}`); keep(`copymd-tab-focus-${tag}`);
    await clearClip(page);
    await page.keyboard.press('Enter');
    await sleep(150);
    c = await clipboard(page);
    check(c['text/plain'] === `echo: ${MD}` && Object.keys(c).length === 1, `…and Enter copies the answer (${JSON.stringify(c).slice(0, 80)})`);
    await fr(page, TILE, (f) => f.closeTerminal()); // (the window's open state is saved: the next login would find it over the canvas)
    await closeTile(page, TILE);
    await closeCtx(ctx, page);

    // ---- (d) a touch screen: the same window, nothing hovers ----
    const T = await login(browser, 'admin', 'admin', { ...VIEW, hasTouch: true });
    await T.ctx.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: URL });
    await openAgentTab(T.page);
    await waitFor(T.page, (t) => t.frameFor('apps/crawler')?.testApi().tabs.some((x) => x.kind === 'agent' && x.id), null, { timeout: 15000, label: 'the agent session is listed' });
    await fr(T.page, TILE, (f) => { const i = f.tabs.findIndex((x) => x.kind === 'agent'); f.setActiveTab(i); });
    await waitSel(T.page, `${AG} ${A} .bxc-act:not([data-diagnose])`, { timeout: 15000, state: 'attached' });
    const ta = await btn(T.page, A), tu = await btn(T.page, U);
    check(ta && tu && ta.opacity === '1' && tu.opacity === '1' && !ta.over && !tu.over, `on a touch screen both buttons are there without a hover, over none of the text (${JSON.stringify({ ta, tu })})`);
    await shotEl(T.page, POP, `copymd-tab-touch-${tag}`); keep(`copymd-tab-touch-${tag}`);
    await clearClip(T.page);
    await T.page.locator(`${AG} ${A} .bxc-act:not([data-diagnose])`).last().tap();
    await sleep(150);
    c = await clipboard(T.page);
    check(c['text/plain'] === `echo: ${MD}`, `…and a tap copies (${JSON.stringify(c).slice(0, 80)})`);
    await fr(T.page, TILE, (f) => f.closeTerminal());
    await closeTile(T.page, TILE);
    await closeCtx(T.ctx, T.page);
  }

  // ---- (b) the agent template in its tile frame: xbin:copy carries the text and no HTML ----
  if (noGocryptfs()) skip(`the agent template's part: apps/agent is held: ${noGocryptfs()}`);
  else if (process.env.HARNESS_ISOLATE === '1') skip('the agent template\'s part: the Agent tab\'s run covers it (unisolated)');
  else {
    const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1400, height: 900 } });
    await ctx.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: URL });
    await openShell(page);
    await usePersonalScreen(page);
    await page.evaluate(() => { window.__copyMsgs = []; addEventListener('message', (e) => { if (e.data && e.data.type === 'xbin:copy') window.__copyMsgs.push(e.data); }, true); });
    await openTile(page, 'apps/agent');
    await foldPrompts(page, 'apps/agent');
    const ag = await tileFrame(page, 'apps/agent', { timeout: 30000 });
    // (its first open builds its backend, and the frame loads again when that is done: the page with its client)
    await ag.waitForFunction(() => typeof xbin !== 'undefined' && !!document.querySelector('#msg'), null, { timeout: 60000, polling: 100 });
    await ag.evaluate(async () => {
      const base = `/api/${location.pathname.split('/').slice(2, -1).join('/')}`;
      const c = await (await xbin.fetch(`${base}/config`)).json();
      c.model = 'fake/fake-chat';
      await xbin.fetch(`${base}/config`, { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(c) });
    });
    await ag.waitForSelector('#tset', { timeout: 30000 });
    if (!(await ag.$('.clsmenu'))) await ag.click('#tset');
    await ag.click('.clsmenu .mi[data-class="internal"]');
    await ag.waitForFunction(() => !document.querySelector('.clsmenu'));
    await ag.fill('#msg', 'show markdown please');
    await ag.press('#msg', 'Enter');
    await ag.waitForFunction(() => [...document.querySelectorAll('#timeline .msg.assistant:not(.live)')].some((e) => e.textContent.includes('second step')), null, { timeout: 30000, polling: 100 });
    const msg = ag.locator('#timeline .msg.assistant:not(.live)', { hasText: 'second step' }).last();
    // the answer's source, as the backend holds it: what the copy must be, byte for byte
    const want = await ag.evaluate(async () => {
      const base = `/api/${location.pathname.split('/').slice(2, -1).join('/')}`;
      const runs = await (await xbin.fetch(`${base}/runs?roots=1`)).json();
      const id = Math.max(...runs.map((r) => r.id));
      const v = await (await xbin.fetch(`${base}/runs/${id}/view`)).json();
      return (v.messages || []).filter((m) => m.role === 'assistant' && /second step/.test(m.content || '')).map((m) => m.content).pop() || '';
    });
    await clearClip(page);
    await msg.locator('.bxc-md').hover();
    const size = await msg.locator('.bxc-acts .bxc-act:not([data-diagnose])').evaluate((b) => { const r = b.getBoundingClientRect(); return [Math.round(r.width), Math.round(r.height), getComputedStyle(b).opacity, b.getAttribute('aria-label')]; });
    check(size[0] <= 22 && size[1] <= 22 && size[2] === '1' && size[3] === 'Copy as Markdown', `the template's button is the Agent tab's: the same size and words, shown with the pointer (${JSON.stringify(size)})`);
    await msg.locator('.bxc-acts .bxc-act:not([data-diagnose])').click();
    await ag.waitForFunction(() => [...document.querySelectorAll('#timeline .msg.assistant .bxc-acts')].some((b) => b.dataset.copied === 'done'), null, { timeout: 5000, polling: 100 }).catch(() => {});
    const sent = await page.evaluate(() => window.__copyMsgs);
    check(sent.length === 1 && sent[0].text === want && sent[0].html === '' && /1\. \*\*first\*\* step/.test(want),
      `the template hands xbin:copy up with the answer's markdown, byte for byte, and no HTML (${JSON.stringify(sent.map((m) => ({ text: m.text.slice(0, 40), html: m.html })))})`);
    const c = await clipboard(page);
    check(Object.keys(c).join() === 'text/plain' && c['text/plain'] === want, `…and the shell's frame writes text/plain alone (${JSON.stringify(Object.keys(c))})`);
    await shot(page, `copymd-agtt-copied-${tag}`, { fullPage: false }); keep(`copymd-agtt-copied-${tag}`);
    const user = ag.locator('#timeline .msg.user', { hasText: 'show markdown please' }).last();
    await user.locator('.bxc-text').hover();
    await clearClip(page);
    await user.locator('.bxc-acts .bxc-act:not([data-diagnose])').click();
    await sleep(300);
    const c2 = await clipboard(page);
    check(c2['text/plain'] === 'show markdown please' && Object.keys(c2).length === 1, `the person's message there copies what they wrote (${JSON.stringify(c2)})`);
    await closeTile(page, 'apps/agent');
    await closeCtx(ctx, page);
  }

  // ---- (c) the workspace agent's dock: it answers xbin:copy from its own frame ----
  {
    const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 900 } });
    await ctx.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: URL });
    await ctx.route('**/copy-page.html', (route) => route.fulfill({ contentType: 'text/html', body: `<!doctype html><body style="margin:0"><button id="cp" style="margin:40px">copy</button><script>
      window.got = [];
      addEventListener('message', (e) => { if (e.data && e.data.type === 'xbin:reply') { window.got.push(e.data); parent.postMessage({ type: 'copy-page-reply', reply: e.data }, '*'); } });
      document.getElementById('cp').onclick = () => parent.postMessage({ type: 'xbin:copy', id: 'cp-1', text: ${JSON.stringify(MD)}, html: '' }, '*');
      </script>` }));
    await page.goto(`${URL}/xbin/agent`);
    await page.waitForSelector('bx-agent-dock');
    await page.evaluate(() => { window.replies = []; addEventListener('message', (e) => { if (e.data && e.data.type === 'copy-page-reply') window.replies.push(e.data.reply); });
      const d = document.querySelector('bx-agent-dock'); d.show('chat'); d.page = '/copy-page.html'; });
    const el = await page.waitForSelector('bx-agent-dock iframe', { state: 'attached', timeout: 15000 });
    const f = await el.contentFrame();
    await f.waitForSelector('#cp');
    await clearClip(page);
    await f.click('#cp');
    await page.waitForFunction(() => window.replies.length > 0, null, { timeout: 5000, polling: 100 }).catch(() => {});
    const replies = await page.evaluate(() => window.replies);
    const c = await clipboard(page);
    check(replies.length === 1 && replies[0].id === 'cp-1' && replies[0].result === true, `the dock answers its page's xbin:copy: it took (${JSON.stringify(replies)})`);
    check(Object.keys(c).join() === 'text/plain' && c['text/plain'] === MD, `…and the clipboard holds the text alone, byte for byte (${JSON.stringify(Object.keys(c))})`);
    await ctx.close();
  }
  done();
}

module.exports = { copyMarkdown };
