// hack/ui-harness/passes/welcome-clicks.js — the pointer's word in the welcome tile's showcase (D328): for every
// click of every scene, in the desktop's drawing at three widths and the phone's at three, the word ("Click",
// "Tap", "Right-click", "Press and hold") is never over the text being typed, its caret, or the control pressed.
// The tour plays as a person takes it — Next as each scene waits, at the tempo it was composed at (where the word
// goes doesn't depend on the pace) — on the page alone at each width, the six at once. An init script (TAGS)
// records each word as it shows, with the pressed part's box, and until the next word every box of typed text (each
// line of it) and every caret that shows: the word's box is checked against all of them, and the smallest gap is
// logged. It also checks it saw every click the scenes make (the tour's own count). Each word in place lands in
// out/welcome-clicks-<drawing>-<stage width>-<n>.png.
const { URL, OUT, sleep, login, checker, log } = require('../lib');
const { api, pace, tour } = require('./welcome-lib');

const TAGS = () => {
  if (!/\/c\/apps\/welcome\//.test(location.pathname)) return;
  const R = window.__tags = [];
  let key = '';
  const rel = (q, r0) => ({ l: q.left - r0.left, t: q.top - r0.top, r: q.right - r0.left, b: q.bottom - r0.top });
  const shown = (e) => (e.checkVisibility ? e.checkVisibility({ opacityProperty: true, visibilityProperty: true }) : e.offsetParent !== null);
  const add = (list, b) => { if (b.r - b.l > 0 && b.b - b.t > 0 && !list.some((x) => x.l === b.l && x.t === b.t && x.r === b.r && x.b === b.b)) list.push(b); };
  const tick = () => {
    const st = document.querySelector('.stage'), tag = st?.querySelector('.s-tag');
    if (tag) {
      const r0 = st.getBoundingClientRect();
      if (tag.classList.contains('on')) {
        const k = `${tag.textContent}|${tag.style.left}|${tag.style.top}`;
        if (k !== key) {
          key = k;
          R.push({ at: Number(document.querySelector('#tour').dataset.at), text: tag.textContent, tag: rel(tag.getBoundingClientRect(), r0), press: null, pbox: null, typed: [], caret: [] });
        }
      } else key = ''; // (gone: the next one is another word, even in the same place)
      const cur = R.at(-1);
      if (cur) {
        const pr = st.querySelector('.press');
        if (pr && !cur.pbox) { cur.press = pr.dataset.k; cur.pbox = rel(pr.getBoundingClientRect(), r0); }
        for (const el of st.querySelectorAll('.s-comp .typed, .fld .v')) if (el.textContent && shown(el)) for (const q of el.getClientRects()) add(cur.typed, rel(q, r0));
        for (const el of st.querySelectorAll('.s-comp.typing .caret, .fld.on .caret')) if (shown(el)) add(cur.caret, rel(el.getBoundingClientRect(), r0));
      }
    }
    requestAnimationFrame(tick);
  };
  requestAnimationFrame(tick);
};

// the gap between two boxes (negative: they overlap, by as much)
const gap = (a, b) => {
  const dx = Math.max(b.l - a.r, a.l - b.r), dy = Math.max(b.t - a.b, a.t - b.b);
  return dx < 0 && dy < 0 ? Math.max(dx, dy) : Math.hypot(Math.max(dx, 0), Math.max(dy, 0));
};

// one drawing at one width: the whole tour, every word watched
async function run(browser, check, { label, viewport, phone }) {
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport, ...(phone ? { isMobile: true, hasTouch: true } : {}) });
  await ctx.addInitScript(TAGS);
  await page.goto(`${URL}/c/apps/welcome/`);
  await page.waitForFunction(() => !!document.body.dataset.view && !!document.querySelector('.tour.ready'));
  const f = page.mainFrame();
  await pace(f, 1);
  // the showcase from its first scene, by the control the page offers (the six runs share one person's record of it:
  // one that ends makes the next load open on the working parts)
  if ((await tour(f)).view === 'parts') await f.click('[data-again]'); else await f.click('#tour [data-next]');
  await page.waitForSelector('#tour .stage');
  const s = await tour(f), stageW = await f.evaluate(() => Math.round(document.querySelector('.stage').getBoundingClientRect().width));
  const name = `${s.phone ? 'phone' : s.narrow ? 'narrow' : 'desktop'}-${stageW}`;
  check(s.phone === phone && s.mode === 'playing' && s.at === 0, `${label}: the ${phone ? 'phone' : 'desktop'}'s drawing, scene 1 playing (${name})`);
  const want = await api(f, 'clicks');
  let shots = 0;
  for (let i = 0; i < 12; i++) {
    // each word in place, as it shows (it stays 900 ms at this tempo)
    for (;;) {
      const n = await f.evaluate(() => window.__tags.length);
      if (n > shots) { shots = n; await f.locator('.stage').screenshot({ path: `${OUT}/welcome-clicks-${name}-${String(n).padStart(2, '0')}.png` }); }
      const x = await tour(f);
      if (x.mode === 'waiting' && x.at === i) break;
      await sleep(60);
    }
    if (i < 11) await f.click('#tour [data-next]');
  }
  const R = await f.evaluate(() => window.__tags);
  const per = want.map((_, i) => R.filter((r) => r.at === i).length);
  check(R.length === want.reduce((a, b) => a + b, 0) && per.every((n, i) => n === want[i]) && R.every((r) => r.pbox),
    `${label} (${name}): every click of every scene seen, each with the part it pressed (${JSON.stringify(per)} of ${JSON.stringify(want)})`);
  const bad = [], kind = {};
  let min = Infinity, at = '';
  for (const r of R) {
    const parts = [['the control', r.pbox], ...r.typed.map((b) => ['the typed text', b]), ...r.caret.map((b) => ['the caret', b])].filter(([, b]) => b);
    for (const [what, b] of parts) {
      const g = gap(r.tag, b);
      if (g < min) { min = g; at = `scene ${r.at + 1} ${r.press} (${what})`; }
      if (!(g >= (kind[what] ?? Infinity))) kind[what] = g;
      if (g < 0) bad.push(`scene ${r.at + 1} ${r.text} on ${r.press}: over ${what} by ${-g.toFixed(1)} px`);
    }
  }
  const each = Object.entries(kind).map(([k, g]) => `${k} ${g.toFixed(1)} px`).join(', ');
  check(bad.length === 0, `${label} (${name}): no word over the typed text, its caret or the control pressed, in ${R.length} clicks — the smallest gap ${min.toFixed(1)} px, at ${at}; by kind: ${each} (${JSON.stringify(bad)})`);
  log('clicks', `${name}: ${R.length} clicks, smallest gap ${min.toFixed(1)} px at ${at}; by kind: ${each}`);
  await ctx.close();
  return { name, min, at, n: R.length, kind };
}

async function welcomeClicks(browser) {
  const { check, done } = checker('welcomeClicks');
  const runs = [
    { label: 'desktop, the widest stage', viewport: { width: 1600, height: 1000 }, phone: false },
    { label: 'desktop, a mid stage', viewport: { width: 900, height: 700 }, phone: false },
    { label: 'desktop, a small card (its sidebar folded)', viewport: { width: 600, height: 760 }, phone: false },
    { label: 'phone, 320', viewport: { width: 320, height: 640 }, phone: true },
    { label: 'phone, 360', viewport: { width: 360, height: 740 }, phone: true },
    { label: 'phone, 414', viewport: { width: 414, height: 896 }, phone: true },
  ];
  const out = await Promise.all(runs.map((r) => run(browser, check, r)));
  const desk = out.slice(0, 3).map((x) => x.name), ph = out.slice(3).map((x) => x.name);
  check(new Set(desk).size === 3 && new Set(ph).size === 3, `three widths of each drawing (${JSON.stringify(desk)}, ${JSON.stringify(ph)})`);
  log('clicks', `smallest gap of all: ${Math.min(...out.map((x) => x.min)).toFixed(1)} px`);
  done();
}

module.exports = { welcomeClicks };
