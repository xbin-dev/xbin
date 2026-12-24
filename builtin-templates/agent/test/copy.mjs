// copy.mjs — reading and copying an answer (#26, #34; D199), a message's
// Copy as Markdown, and the judge's "not finished" mark (D198), in the real
// tile against the fake backend.
// What it pins: a closed code fence is highlighted once xbind's
// /vendor/highlight.min.js arrives (and stays plain on an xbind without
// it); Ctrl+C on a selection puts text/html without the chat's chrome and
// text/plain written as markdown reads (numbered items, a table as pipes, a
// fence) — the buttons never in it; every message's Copy as Markdown — the
// answer's, the person's, the answer still being written — hands its
// markdown source to xbin.copy as text alone (no HTML), and without
// xbin.copy copies in the frame; the button shows with the pointer, on the
// keyboard's focus and always on a touch screen, never over the text, then
// says "Copied" with a check and goes back; a row the judge marked shows
// "not finished", its menu's "Mark as finished" takes it down, and Needs
// you lists it.
//
//   node test/copy.mjs        (needs playwright + a chromium build)
import { readFileSync, existsSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { ORIGIN, STUB, serveTile, launch, checker } from './backend.mjs';

const { ok, done } = checker();
// xbind's web: BX_WEB (as native.mjs), else the xbin checkout around the template
const WEB = process.env.BX_WEB || fileURLToPath(new URL('../../../web', import.meta.url));
const HLJS = [join(WEB, 'vendor', 'highlight.min.js'), join(WEB, 'highlight.min.js')].find((x) => existsSync(x)) || join(WEB, 'vendor', 'highlight.min.js');
const ANSWER = [
  'Here is the plan:', '', '1. **first** step', '2. second step', '', '| a | b |', '|---|---|', '| 1 | 2 |', '',
  '```js', 'const x = "<b>" + 1; // the sum', '```',
].join('\n');
const ASKED = 'plan it\n  - with *care*';
const DRAFT = 'Half of the `next` answer:\n\n| x |\n|---|';
const seed = {
  runs: [{ id: 1, title: 'the plan', status: 'idle', parentId: 0, rootId: 1, unfinished: { reason: 'it only made a plan', at: 5 } },
    { id: 2, title: 'still writing', status: 'running', parentId: 0, rootId: 2, activityMs: 1 }], // (listed after the plan)
  views: { 1: { run: { id: 1, title: 'the plan', status: 'idle', parentId: 0, rootId: 1 },
    messages: [{ id: 1, runId: 1, seq: 1, role: 'user', content: ASKED, created: 1 },
      { id: 2, runId: 1, seq: 2, role: 'assistant', content: ANSWER, created: 2, reasoning: 'THINKING' }] },
  2: { run: { id: 2, title: 'still writing', status: 'running', parentId: 0, rootId: 2 },
    messages: [{ id: 3, runId: 2, seq: 1, role: 'user', content: 'go on', created: 3 }], drafts: [{ run: 2, text: DRAFT }] } },
};
// the copy button's state: how it looks (shown or not), what it says, whether it covers the message's text
const btnState = (page, row) => page.evaluate((row) => {
  const box = document.querySelector(`${row} .bxc-acts`), b = box && box.querySelector('.bxc-act');
  if (!b) return null;
  const r = b.getBoundingClientRect();
  // the message's text: its lines' boxes, none of which the button may cover
  const text = document.querySelector(`${row} .bxc-md, ${row} .bxc-text`);
  const rg = document.createRange(); rg.selectNodeContents(text);
  const over = [...rg.getClientRects()].some((q) => q.width > 0 && q.left < r.right && q.right > r.left && q.top < r.bottom && q.bottom > r.top);
  return { opacity: getComputedStyle(b).opacity, label: b.getAttribute('aria-label'), title: b.title, icon: b.firstElementChild && b.firstElementChild.getAttribute('name'),
    said: (box.querySelector('.bxc-cpw') || {}).textContent || '', copied: box.dataset.copied || '', over, w: r.width, h: r.height, select: getComputedStyle(box).userSelect };
}, row);

const browser = await launch();
for (const hl of [true, false]) {
  const ctx = await browser.newContext();
  await serveTile(ctx, { realMarked: true });
  if (hl) await ctx.route('**/vendor/highlight.min.js', (r) => r.fulfill({ contentType: 'text/javascript', body: readFileSync(HLJS, 'utf8') }));
  else await ctx.route('**/vendor/highlight.min.js', (r) => r.fulfill({ status: 404, body: '' }));
  await ctx.addInitScript(STUB, seed);
  await ctx.addInitScript((hl) => {
    window.__copied = [];
    window.__dismissed = [];
    window.__route('POST', /\/runs\/(\d+)\/unfinished\/dismiss$/, (m) => { window.__dismissed.push(+m[1]); return window.__json({ ok: true }); });
    window.__route('GET', /\/needs$/, () => window.__json({ items: window.__dismissed.length ? [] : [{ reason: 'unfinished', subRun: 0,
      run: { id: 1, title: 'the plan', unfinished: { reason: 'it only made a plan', at: 5 } } }] }));
    if (hl) window.xbin = { ...window.xbin, copy: async (d) => { window.__copied.push(d); return true; } }; // an xbind with xbin.copy (STUB's ran first)
  }, hl);
  const page = await ctx.newPage();
  await page.goto(`${ORIGIN}/`);
  await page.waitForSelector('#runs .run');
  if (hl) {
    // the judge's mark: the row's glyph, Needs you, and the row menu's Mark as finished
    ok('a marked row says "not finished"', !!(await page.$('#runs .run .gl.unf')),
      await page.$eval('#runs .run', (r) => r.innerHTML.slice(0, 300)).catch(() => ''));
    ok('its title says why', ((await page.getAttribute('#runs .run .gl.unf', 'data-tip')) || '').includes('it only made a plan'));
    await page.waitForSelector('.home .need[data-reason="unfinished"]', { timeout: 5000 }).catch(() => {});
    ok('Needs you lists it, with the reason', ((await page.textContent('.home .need[data-reason="unfinished"]').catch(() => '')) || '').includes('stopped before finishing: it only made a plan'));
  }
  await page.click('#runs .run');
  await page.waitForSelector('.msg.assistant .bxc-md ol');
  if (hl) {
    await page.waitForSelector('.msg.assistant pre code.hljs .hljs-keyword', { timeout: 5000 }).catch(() => {});
    ok('a closed fence is highlighted once the highlighter arrives', !!(await page.$('.msg.assistant pre code.hljs .hljs-keyword')));
    ok('…its text escaped', (await page.textContent('.msg.assistant pre code')).includes('"<b>"') && !(await page.$('.msg.assistant pre code b')));
  } else {
    await page.waitForTimeout(300);
    ok('without the highlighter the code stays plain', !(await page.$('.msg.assistant pre code.hljs')) && !!(await page.$('.msg.assistant pre code.language-js')));
  }
  // Ctrl+C on the answer: both flavours, set in the copy event
  const got = await page.evaluate(() => {
    const md = document.querySelector('.msg.assistant .bxc-md');
    const s = getSelection(); s.removeAllRanges();
    const r = document.createRange(); r.selectNodeContents(md); s.addRange(r);
    const dt = new DataTransfer();
    const e = new ClipboardEvent('copy', { clipboardData: dt, bubbles: true, cancelable: true });
    document.dispatchEvent(e);
    return { prevented: e.defaultPrevented, text: dt.getData('text/plain'), html: dt.getData('text/html') };
  });
  ok('the copy event is ours', got.prevented, JSON.stringify(got).slice(0, 200));
  ok('text/plain keeps the numbers, the table, the fence', got.text.includes('1. **first** step\n2. second step') && got.text.includes('| a | b |\n| --- | --- |\n| 1 | 2 |') &&
    got.text.includes('```\nconst x = "<b>" + 1; // the sum\n```'), got.text);
  ok('text/html keeps the list and the table, without the chrome', /<ol>/.test(got.html) && /<table>/.test(got.html) && !/class=|<button|data-k/.test(got.html), got.html.slice(0, 300));
  // a selection across the person's message and the answer: the buttons and their words are no part of it
  const across = await page.evaluate(() => {
    const tl = document.getElementById('timeline');
    const s = getSelection(); s.removeAllRanges();
    const r = document.createRange(); r.selectNodeContents(tl); s.addRange(r);
    const dt = new DataTransfer();
    document.dispatchEvent(new ClipboardEvent('copy', { clipboardData: dt, bubbles: true, cancelable: true }));
    s.removeAllRanges();
    return dt.getData('text/plain') + '\n' + dt.getData('text/html');
  });
  ok('a selection\'s copy holds no button\'s words', /plan it/.test(across) && !/Copy as Markdown|Copied/.test(across), across.slice(0, 200));
  // the button: unseen until the pointer is on its message, beside the text and never over it, its own words
  await page.mouse.move(1, 1);
  let st = await btnState(page, '.msg.assistant');
  ok('the answer\'s Copy as Markdown is there, unseen until the pointer comes', st && st.opacity === '0' && st.label === 'Copy as Markdown' && st.title === 'Copy as Markdown' && st.icon === 'copy' && st.select === 'none', JSON.stringify(st));
  await page.hover('.msg.assistant .bxc-md');
  st = await btnState(page, '.msg.assistant');
  ok('…shown with the pointer on the message, over none of its text, small', st.opacity === '1' && !st.over && st.w <= 22 && st.h <= 22, JSON.stringify(st));
  const before = await page.$eval('.msg.assistant .bxc-md', (e) => JSON.stringify(e.getBoundingClientRect()));
  await page.mouse.move(1, 1);
  ok('…and its showing moves nothing', before === await page.$eval('.msg.assistant .bxc-md', (e) => JSON.stringify(e.getBoundingClientRect())));
  await page.hover('.msg.assistant .bxc-md');
  await page.click('.msg.assistant .bxc-acts .bxc-act');
  await page.waitForTimeout(100);
  if (hl) {
    const c = await page.evaluate(() => window.__copied);
    ok('Copy as Markdown hands xbin.copy the answer\'s markdown, byte for byte, as text alone: no HTML, no thinking', c.length === 1 && c[0].text === ANSWER && !('html' in c[0]),
      JSON.stringify(c).slice(0, 300));
    st = await btnState(page, '.msg.assistant');
    ok('…and says it took: a check and "Copied", in its place', st.copied === 'done' && st.said === 'Copied' && st.icon === 'check' && st.opacity === '1', JSON.stringify(st));
    await page.mouse.move(1, 1);
    await page.waitForTimeout(1700);
    st = await btnState(page, '.msg.assistant');
    ok('…then, a second and a half on, goes back', st.copied === '' && st.said === '' && st.icon === 'copy' && st.opacity === '0', JSON.stringify(st));
    // the person's own message: their words as they wrote them
    await page.hover('.msg.user .bxc-text');
    st = await btnState(page, '.msg.user');
    ok('the person\'s message has the same button, beside their bubble and over none of its text', st && st.opacity === '1' && st.label === 'Copy as Markdown' && !st.over, JSON.stringify(st));
    await page.click('.msg.user .bxc-acts .bxc-act');
    await page.waitForTimeout(100);
    let c2 = await page.evaluate(() => window.__copied);
    ok('…and it copies what they wrote', c2.length === 2 && c2[1].text === ASKED && !('html' in c2[1]), JSON.stringify(c2[1]));
    // the keyboard: the button after the person's message is the answer's; Enter copies
    await page.click('.msg.user .bxc-text');
    await page.mouse.move(1, 1);
    // (past the thought's fold between them)
    let focused = null;
    for (let i = 0; i < 4 && !focused; i++) {
      await page.keyboard.press('Tab');
      focused = await page.evaluate(() => { const a = document.activeElement; return a && a.closest('.msg.assistant') && a.matches('.bxc-act') ? getComputedStyle(a).opacity : null; });
    }
    ok('Tab from the person\'s message reaches the answer\'s button, shown on its focus', focused === '1', String(focused));
    await page.keyboard.press('Enter');
    await page.waitForTimeout(100);
    c2 = await page.evaluate(() => window.__copied);
    ok('…and Enter copies the answer', c2.length === 3 && c2[2].text === ANSWER, JSON.stringify(c2.map((x) => x.text.slice(0, 20))));
    // Mark as finished, from the row's menu
    await page.click('#runs .run', { button: 'right' });
    await page.click('text=Mark as finished').catch(() => {});
    await page.waitForTimeout(200);
    ok('Mark as finished asks the backend', (await page.evaluate(() => window.__dismissed)).includes(1));
    // the answer still being written: what has arrived so far
    await page.click('#runs .run:has-text("still writing")');
    await page.waitForSelector('.msg.assistant.live .bxc-acts .bxc-act', { state: 'attached' });
    await page.hover('.msg.assistant.live .bxc-md');
    await page.click('.msg.assistant.live .bxc-acts .bxc-act');
    await page.waitForTimeout(100);
    c2 = await page.evaluate(() => window.__copied);
    ok('an answer still being written copies what has arrived', c2.length === 4 && c2[3].text === DRAFT, JSON.stringify(c2[3]));
    // the clipboard refuses (the embedding page says no, and so does the frame's own copy command): it says so in its place
    await page.evaluate(() => { window.xbin.copy = async () => false; document.execCommand = () => false; });
    await page.click('.msg.assistant.live .bxc-acts .bxc-act');
    await page.waitForTimeout(100);
    const no = await btnState(page, '.msg.assistant.live');
    ok('a refused copy says so where the button is', no.copied === 'refused' && no.said === 'Copy refused' && no.icon === 'warning' && /select the text and press Ctrl\+C/.test(no.title), JSON.stringify(no));
  } else {
    const st2 = await btnState(page, '.msg.assistant');
    ok('without xbin.copy the frame copies itself, and says how it went', (st2.copied === 'done' && st2.said === 'Copied') || (st2.copied === 'refused' && st2.said === 'Copy refused'), JSON.stringify(st2));
  }
  await ctx.close();
}
// a touch screen (nothing hovers): every message's button is there to tap, beside the text and over none of it
{
  const ctx = await browser.newContext({ hasTouch: true, viewport: { width: 1000, height: 800 } }); // (a tablet: the list beside the chat)
  await serveTile(ctx, { realMarked: true });
  await ctx.addInitScript(STUB, seed);
  await ctx.addInitScript(() => { window.__copied = []; window.xbin = { ...window.xbin, copy: async (d) => { window.__copied.push(d); return true; } }; });
  const page = await ctx.newPage();
  await page.goto(`${ORIGIN}/`);
  await page.waitForSelector('#runs .run');
  await page.click('#runs .run');
  await page.waitForSelector('.msg.assistant .bxc-md ol');
  const a = await btnState(page, '.msg.assistant'), u = await btnState(page, '.msg.user');
  ok('on a touch screen both buttons show without a hover, and cover no text', a && u && a.opacity === '1' && u.opacity === '1' && !a.over && !u.over, JSON.stringify({ a, u }));
  await page.tap('.msg.assistant .bxc-acts .bxc-act');
  await page.waitForTimeout(100);
  const c = await page.evaluate(() => window.__copied);
  ok('…and a tap copies', c.length === 1 && c[0].text === ANSWER, JSON.stringify(c).slice(0, 120));
  await ctx.close();
}
await browser.close();
done('copy');
