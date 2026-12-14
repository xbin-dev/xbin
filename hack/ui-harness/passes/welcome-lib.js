// hack/ui-harness/passes/welcome-lib.js — what the welcome passes share (welcome, welcomeClicks, welcomeNotes;
// D278, D328): the welcome tile alone on a Tiled screen as a first visit, its tour's testApi, where the tour and
// the page stand (read from the page: the tour's data-mode and data-at, the body's data-view), waits on those, and
// the person's record of the showcase in the tile's own prefs (page.js: {done: 'ended' | 'skipped'}).
const { sleep, sh, openShell, tileFrame } = require('../lib');

// the tour's testApi (intro.js), called in the tile's page
const api = (f, fn, ...a) => f.evaluate(async ([fn, a]) => (await import('./intro.js')).tour.testApi()[fn](...a), [fn, a]);
// its pace: read, or set (the passes play most of the tour at the tempo it was composed at, 1)
const pace = (f, x) => f.evaluate(async (v) => (await import('./intro.js')).tour.testApi().pace(v ?? undefined), x ?? null);

// the record, through the tile's own page (its bucket is the tile's, per person)
const record = {
  clear: (f) => f.evaluate(() => xbin.fetch('/api/xbin/prefs/tour', { method: 'DELETE' }).then((r) => r.status)),
  read: (f) => f.evaluate(async () => (await (await xbin.fetch('/api/xbin/prefs')).json()).tour ?? null),
};

// the page loaded again in its frame (a reload as the person makes one), and decided which view it shows
async function reload(f) {
  await f.evaluate(() => { window.__gone = 1; setTimeout(() => location.reload(), 0); });
  await f.waitForFunction(() => !window.__gone && !!document.body?.dataset.view && !!document.querySelector('.tour.ready'), null, { timeout: 20000 });
}

// alone(page, {own, keep}): a Tiled screen with the welcome tile alone, as a first visit (the record cleared, the
// page loaded again) unless keep; the tour at the composed tempo unless own (its own pace, as a person gets it)
async function alone(page, { own = false, keep = false } = {}) {
  await openShell(page);
  await sh(page, (t) => t.addScreen('tiled'));
  await sh(page, (t) => { for (const o of [...t.openTiles]) t.closeTile(o.path); t.openTile('apps/welcome'); return t.flushSave(); });
  const f = await tileFrame(page, 'apps/welcome');
  await f.waitForFunction(() => !!document.body?.dataset.view && !!document.querySelector('.tour.ready'), null, { timeout: 20000 });
  if (!keep) { await record.clear(f); await reload(f); }
  if (!own) await pace(f, 1);
  return f;
}

// where the page and its tour stand
const tour = (f) => f.evaluate(() => {
  const t = document.querySelector('#tour'), next = t.querySelector('[data-next]'), stage = t.querySelector('.stage');
  return {
    view: document.body.dataset.view ?? '', mode: t.dataset.mode ?? '', at: Number(t.dataset.at ?? -1),
    step: t.querySelector('.tour-cap .step')?.textContent ?? '',
    next: next.querySelector('.now').textContent, off: next.getAttribute('aria-disabled') === 'true', primary: next.classList.contains('primary'),
    breathes: next.getAnimations().filter((a) => a.playState === 'running').length,
    end: !t.querySelector('.tour-end').classList.contains('off'),
    current: t.querySelector('.steps .st[aria-current="step"]')?.dataset.step ?? null,
    phone: stage.classList.contains('phone'), narrow: stage.classList.contains('narrow'),
    running: stage.getAnimations({ subtree: true }).filter((a) => a.playState === 'running').length,
  };
});
async function until(f, pred, ms, label) {
  const end = Date.now() + ms;
  let s;
  while (Date.now() < end) { s = await tour(f); if (pred(s)) return s; await sleep(100); }
  throw new Error(`welcome: ${label} (last: ${JSON.stringify(s)})`);
}
// waiting(f, i): scene i has played and the tour waits for the person (polled: the page's own state)
const waiting = (f, i, ms = 40000) => until(f, (s) => s.mode === 'waiting' && s.at === i, ms, `scene ${i + 1} plays and waits`);

// stays(f, ms, want): every animation frame for ms of the page's clock, the tour stays as want says (idle: nothing
// starts by itself; waiting: it doesn't go on without the person) and nothing moves on the stage — the frames that
// broke it, counted (an observation across the time, not a sleep before one look)
const stays = (f, ms, want) => f.evaluate(([ms, want]) => new Promise((res) => {
  const t = document.querySelector('#tour'), st = t.querySelector('.stage'), at = t.dataset.at, t0 = performance.now();
  let frames = 0, bad = 0, moving = 0;
  const look = () => {
    frames++;
    if (t.dataset.mode !== want || t.dataset.at !== at) bad++;
    if (st.getAnimations({ subtree: true }).some((a) => a.playState === 'running')) moving++;
    if (performance.now() - t0 < ms) requestAnimationFrame(look); else res({ frames, bad, moving, mode: t.dataset.mode, at: Number(t.dataset.at) });
  };
  requestAnimationFrame(look);
}), [ms, want]);

// the number in "Start the N-second showcase" (and in the way back)
const startSeconds = (f) => f.evaluate(() => Number(/(\d+)-second/.exec(document.querySelector('#tour [data-next] .now').textContent)?.[1] ?? NaN));

// the page's own horizontal overflow, scrolled to its end
const sideways = (f) => f.evaluate(async () => {
  scrollTo(0, document.documentElement.scrollHeight);
  await new Promise((r) => requestAnimationFrame(r));
  const el = document.documentElement;
  return el.scrollWidth - el.clientWidth;
});

module.exports = { api, pace, record, reload, alone, tour, until, waiting, stays, startSeconds, sideways };
