// hack/ui-harness/passes/welcome-notes.js — the welcome tile's working parts (D328), on the page alone at four
// tile widths (1280, 720, 400 and 320 px, the last two a phone), in both themes:
//   - the mental model is a note now: nothing of it on the page outside that note (no heading, no table — the
//     board's box excepted), its box in "start here" beside "Workspace agent", opening the drawing; the page's old
//     anchor for it (#model-h) lands on the note
//   - the drawing: nothing of it outside the figure, no sideways scroll, no word under 13 px, at every width; a
//     screen reader's words for it (the figure's caption) say every part
//   - the way back from a note: a button at least the control's height, with the words of where it goes, its text
//     in contrast, on screen as the note opens (and on a desk while the note scrolls), first in the keyboard's
//     order; back to the board by click, by Enter and by Escape (a nested note: Escape to its topic first)
// Screenshots of the board, the drawing and a note with its way back: out/welcome-notes-<theme>-<w>-*.png.
const { URL, OUT, login, checker } = require('../lib');
const { record, reload } = require('./welcome-lib');

const where = (f) => f.evaluate(() => {
  const r = document.querySelector('welcome-notes').shadowRoot;
  return { hash: location.hash, view: document.body.dataset.view, here: r.querySelector('nav.crumbs .here')?.textContent.trim() ?? null, board: !!r.querySelector('.board .start'), model: !!r.querySelector('.mm-draw') };
});
// the deepest focused element, through shadow roots: its tag and words
const focused = (f) => f.evaluate(() => { let a = document.activeElement; while (a?.shadowRoot?.activeElement) a = a.shadowRoot.activeElement; return a ? `${a.tagName.toLowerCase()}.${a.className}|${a.textContent.trim()}` : ''; });

// WCAG contrast of two computed colours (rgb or rgba over the second)
const contrast = (fg, bg) => {
  const p = (c) => c.match(/[\d.]+/g).map(Number);
  const [r1, g1, b1, a1 = 1] = p(fg), [r2, g2, b2] = p(bg);
  const mix = [r1, g1, b1].map((v, i) => v * a1 + [r2, g2, b2][i] * (1 - a1));
  const L = (rgb) => { const [r, g, b] = rgb.map((v) => { v /= 255; return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4; }); return 0.2126 * r + 0.7152 * g + 0.0722 * b; };
  const [a, b] = [L(mix), L([r2, g2, b2])].sort((x, y) => y - x);
  return (a + 0.05) / (b + 0.05);
};

async function widthRun(browser, check, theme, w, h, phone) {
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: w, height: h }, colorScheme: theme, ...(phone ? { isMobile: true, hasTouch: true } : {}) });
  const errs = [];
  page.on('pageerror', (e) => errs.push(e.message));
  page.on('console', (m) => { if (m.type() === 'error' && /\/c\/apps\/welcome\//.test(m.location()?.url || '')) errs.push(m.text()); });
  const L = `${theme} ${w}`;
  // the old anchor, with no record: the working parts, on the mental model's note
  await page.goto(`${URL}/c/apps/welcome/`);
  await page.waitForFunction(() => !!document.body.dataset.view && !!document.querySelector('.tour.ready')); // (either view: the runs share one record)
  const f = page.mainFrame();
  await record.clear(f);
  await page.goto(`${URL}/c/apps/welcome/#model-h`);
  await page.waitForFunction(() => !!document.body.dataset.view && !!document.querySelector('welcome-notes')?.shadowRoot?.querySelector('.bar'));
  let at = await where(f);
  check(at.hash === '#model' && at.view === 'parts' && at.model && at.here === 'The mental model', `${L}: the page's old anchor #model-h lands on the mental model's note (${JSON.stringify(at)})`);
  // the drawing: inside its figure, no sideways scroll, no word under 13 px, its caption saying every part
  const fig = await f.evaluate(() => {
    const r = document.querySelector('welcome-notes').shadowRoot, figure = r.querySelector('figure.mm'), fb = figure.getBoundingClientRect(), draw = r.querySelector('.mm-draw');
    const out = [], small = [];
    for (const el of figure.querySelectorAll('*')) {
      const b = el.getBoundingClientRect();
      if (!b.width || !b.height) continue;
      if (b.left < fb.left - 1 || b.right > fb.right + 1) out.push(`${el.className || el.tagName}: ${Math.round(b.left)}–${Math.round(b.right)} of ${Math.round(fb.left)}–${Math.round(fb.right)}`);
      if ([...el.childNodes].some((n) => n.nodeType === 3 && n.textContent.trim()) && parseFloat(getComputedStyle(el).fontSize) < 13) small.push(`${el.textContent.trim().slice(0, 24)} ${getComputedStyle(el).fontSize}`);
    }
    const cap = figure.querySelector('figcaption').textContent.replace(/\s+/g, ' ');
    return { out: out.slice(0, 6), small: small.slice(0, 6), scroll: draw.scrollWidth - draw.clientWidth, page: document.documentElement.scrollWidth - document.documentElement.clientWidth, hidden: draw.getAttribute('aria-hidden'), cap, terms: [...figure.querySelectorAll('.mm-key dt')].map((d) => d.textContent.trim()) };
  });
  const parts = ['you', 'workspace agent', 'workspace', 'shell/', 'scope', 'tile', 'backend', 'data', '>_', 'binding'];
  check(fig.out.length === 0 && fig.scroll <= 0 && fig.page <= 0, `${L}: the drawing stays inside its figure, nothing scrolls sideways (${JSON.stringify(fig.out)}, ${fig.scroll}, ${fig.page})`);
  check(fig.small.length === 0, `${L}: no word of the drawing under 13 px (${JSON.stringify(fig.small)})`);
  check(fig.hidden === 'true' && parts.every((p) => fig.terms.includes(p)) && /What that adds up to/.test(fig.cap), `${L}: the caption says every part in words, and what they add up to — the drawing itself hidden from a screen reader (${JSON.stringify(fig.terms)})`);
  await page.screenshot({ path: `${OUT}/welcome-notes-${theme}-${w}-model.png`, fullPage: true });
  // the way back: its box, its words, its contrast, in sight; first in the keyboard's order
  const back = await f.evaluate(() => {
    const r = document.querySelector('welcome-notes').shadowRoot, b = r.querySelector('button.back'), bb = b.getBoundingClientRect(), cs = getComputedStyle(b);
    let bg = cs.backgroundColor;
    for (let e = b; e && /rgba\(0, 0, 0, 0\)|transparent/.test(bg); e = e.parentElement || e.getRootNode().host) bg = getComputedStyle(e).backgroundColor;
    return { h: bb.height, w: bb.width, top: bb.top, bottom: bb.bottom, vh: innerHeight, left: bb.left, words: b.textContent.trim(), fg: cs.color, bg, control: parseFloat(getComputedStyle(document.documentElement).getPropertyValue('--bx-control-h')) };
  });
  const ratio = contrast(back.fg, back.bg);
  check(back.h >= back.control && back.w >= back.control && back.top >= 0 && back.bottom <= back.vh && back.left < w / 2 && back.words === 'Back to the working parts' && ratio >= 4.5,
    `${L}: the way back is a button at the top left, at least the control's height (${back.control} px): ${Math.round(back.w)} × ${Math.round(back.h)}, "${back.words}", contrast ${ratio.toFixed(1)}:1, on screen as the note opens`);
  await page.keyboard.press('Escape');
  at = await where(f);
  check(at.hash === '' && at.board, `${L}: Escape goes back to the board (${JSON.stringify(at)})`);
  // the board: start here holds the agent and the mental model; nothing of the model on the page outside its note
  const board = await f.evaluate(() => {
    const r = document.querySelector('welcome-notes').shadowRoot;
    const stray = [...r.querySelectorAll('*')].filter((e) => !e.closest('[data-note="model"]') && [...e.childNodes].some((n) => n.nodeType === 3 && /mental model/i.test(n.textContent))).map((e) => e.textContent.trim().slice(0, 40));
    return { start: [...r.querySelectorAll('.start [data-note]')].map((n) => n.dataset.note), label: r.querySelector('.start .ph')?.textContent.trim(), stray,
      light: /mental model/i.test(document.body.innerText), old: !!document.querySelector('.model, #model-h, section.part.model') };
  });
  check(board.start.join(',') === 'agent,model' && /start here/i.test(board.label) && board.stray.length === 0 && !board.light && !board.old,
    `${L}: "start here" holds Workspace agent and The mental model, side by side; nothing of the mental model elsewhere on the page (${JSON.stringify(board)})`);
  await page.screenshot({ path: `${OUT}/welcome-notes-${theme}-${w}-board.png` });
  await f.click('welcome-notes >> [data-note="model"]');
  at = await where(f);
  check(at.model && at.hash === '#model', `${L}: its box opens the drawing (${JSON.stringify(at)})`);
  await f.click('welcome-notes >> button.back');
  check((await where(f)).board, `${L}: a click on the way back: the board`);
  // a nested note opened from its link (a fresh load): Tab reaches the way back first, Enter takes it
  await f.evaluate(() => { location.hash = 'storage/kv'; });
  await reload(f);
  await page.waitForFunction(() => document.querySelector('welcome-notes')?.shadowRoot?.querySelector('nav.crumbs .here')?.textContent.trim() === 'kv');
  await page.screenshot({ path: `${OUT}/welcome-notes-${theme}-${w}-note.png` });
  await page.keyboard.press('Tab');
  const first = await focused(f);
  await page.keyboard.press('Enter');
  at = await where(f);
  check(/^button\.back\|Back to the working parts$/.test(first) && at.board && at.hash === '', `${L}: Tab reaches the way back first (${first}), Enter takes it to the board (${JSON.stringify(at)})`);
  // …and opened from the board: the keyboard is on its way back at once; Escape climbs a level at a time
  await f.click('welcome-notes >> [data-note="storage"]');
  await f.click('welcome-notes >> [data-note="kv"]');
  const landed = await focused(f);
  check(/^button\.back\|/.test(landed), `${L}: a note opened from the board puts the keyboard on its way back (${landed})`);
  await page.keyboard.press('Escape');
  const up = await where(f);
  await page.keyboard.press('Escape');
  at = await where(f);
  check(up.hash === '#storage' && at.board, `${L}: Escape on a nested note goes to its topic (${up.hash}), then to the board`);
  if (!phone) {
    // on a desk the way back stays in sight while a long note scrolls
    await f.evaluate(() => { location.hash = 'model'; });
    await page.waitForFunction(() => !!document.querySelector('welcome-notes').shadowRoot.querySelector('.mm-draw'));
    const kept = await f.evaluate(async () => {
      scrollTo(0, document.documentElement.scrollHeight);
      await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
      const b = document.querySelector('welcome-notes').shadowRoot.querySelector('button.back').getBoundingClientRect();
      return { scrolled: scrollY, top: Math.round(b.top), bottom: Math.round(b.bottom), vh: innerHeight };
    });
    check(kept.scrolled > 0 && kept.top >= 0 && kept.bottom <= kept.vh, `${L}: the way back stays in sight while the note scrolls (${JSON.stringify(kept)})`);
  }
  check(errs.length === 0, `${L}: no console error from the page (${JSON.stringify(errs)})`);
  await ctx.close();
}

async function welcomeNotes(browser) {
  const { check, done } = checker('welcomeNotes');
  const runs = [];
  for (const theme of ['dark', 'light']) for (const [w, h, phone] of [[1280, 800, false], [720, 900, false], [400, 860, true], [320, 640, true]]) runs.push(widthRun(browser, check, theme, w, h, phone));
  await Promise.all(runs);
  done();
}

module.exports = { welcomeNotes };
