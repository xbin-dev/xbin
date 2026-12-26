// How tall a letter's island is (web/xb/fit-page.js, canvas `fit`, D419),
// against a page made of numbers: what an engine does in between — WebKit
// tells the page of the island's new height before it lays out for it — is
// here as an order of steps, not as luck. In browsers:
// hack/xb-canvas-letter.test.mjs (Chromium), native/ios/SnapshotTests/
// LetterTests.swift (WebKit).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { fitPage } from '../web/xb/fit-page.js';

// play({tall(view), wide?, width?, lazy?}): the page is `tall` at an island of
// `view`; lazy: it is laid out for a new height only at the second look.
function play({ tall, wide = 0, width = 390, lazy = false }) {
  const timers = [], on = {}, heights = [];
  let view = 160, laid = 160, looked = false, observe = () => {}, told = null;
  const style = { setProperty() {}, removeProperty() {} };
  const at = () => { if (lazy && laid !== view && !looked) { looked = true; return tall(laid); } laid = view; looked = false; return tall(view); };
  const root = { style, appendChild() {}, get scrollWidth() { return told?.cw ?? Math.max(wide, width); }, get clientWidth() { return told?.cw ?? width; }, get clientHeight() { return told?.ch ?? view; }, get scrollHeight() { return told?.sh ?? 0; },
    getBoundingClientRect: () => ({ bottom: told ? told.own * told.across / told.w : at() }) };
  const doc = { documentElement: root, body: { style }, styleSheets: [], querySelectorAll: () => [], addEventListener: (t, f) => { on[t] = f; },
    createElement: () => ({ setAttribute() {}, remove() {}, getBoundingClientRect: () => ({ width: told?.across ?? width }) }) };
  const win = { document: doc, scrollY: 0, get innerWidth() { return told?.w ?? width; }, get innerHeight() { return told?.h ?? view; }, addEventListener: (t, f) => { on[`win ${t}`] = f; }, getComputedStyle: () => ({ direction: 'ltr' }) };
  const real = { setTimeout: globalThis.setTimeout, ResizeObserver: globalThis.ResizeObserver, MutationObserver: globalThis.MutationObserver };
  globalThis.setTimeout = (f) => { timers.push(f); return timers.length; };
  globalThis.ResizeObserver = class { constructor(f) { observe = f; } observe() {} disconnect() {} };
  globalThis.MutationObserver = class { observe() {} };
  let last = null;
  const run = (f) => { f(); while (timers.length) timers.shift()(); };
  const api = {
    heights, get last() { return last; },
    // the island takes the height asked for; the page is told, then lays out
    settle(turns = 80) {
      for (let i = 0; i < turns; i++) {
        const before = view;
        view = last.height;
        if (view !== before) run(() => on['win resize']());
        run(observe);
        if (view === last.height && laid === view) { run(observe); if (view === last.height) break; }
      }
      return last;
    },
    look: () => run(observe), event: (t, e) => run(() => on[t](e)), turn(w) { width = w; run(() => on['win resize']()); },
    // one look at numbers as an engine said them; null: its own again
    say(numbers) { told = numbers; observe(); },
    later: () => { while (timers.length) timers.shift()(); },
  };
  run(() => fitPage(win, 160, (m) => { last = m; if (heights.at(-1) !== m.height) heights.push(m.height); }));
  api.done = () => Object.assign(globalThis, real);
  return api;
}

for (const lazy of [false, true]) {
  test(`a page that grows with its island is left after three steps${lazy ? ', by an engine that lays out late too' : ''}`, () => {
    const p = play({ tall: (view) => view + 50, lazy });
    p.settle();
    assert.deepEqual(p.heights, [210, 260, 310, 360]);
    assert.equal(p.last.scroll, true, 'nothing of it is out of reach');
    // a style sheet of its own says it loaded: nothing came, and it stays
    p.event('load', { target: { nodeName: 'STYLE' } }); p.settle();
    assert.deepEqual(p.heights, [210, 260, 310, 360]);
    // its pictures come in, each a reason to look again: some steps more, never without end
    for (let i = 0; i < 40; i++) { p.event('load'); p.settle(); }
    p.event('win load'); p.settle();
    assert.ok(p.last.height < 1500 && p.heights.length < 26, `${p.heights}`);
    assert.equal(p.last.scroll, true);
    p.done();
  });

  test(`a page that is short in a tall island and tall in a short one does not swing${lazy ? ' (late layout)' : ''}`, () => {
    const p = play({ tall: (view) => (view > 300 ? 120 : 500), lazy });
    p.settle();
    for (let i = 0; i < 10; i++) p.look();
    assert.deepEqual(p.heights, [500]);
    p.done();
  });

  test(`a picture is followed though it is laid out before it says that it came${lazy ? ' (late layout)' : ''}`, () => {
    let pictures = 0;
    const p = play({ tall: () => 300 + 100 * pictures, lazy });
    p.settle();
    assert.equal(p.last.height, 300);
    for (let i = 1; i <= 20; i++) { pictures = i; p.look(); p.look(); p.settle(); p.event('load'); p.settle(); assert.equal(p.last.height, 300 + 100 * i); }
    assert.equal(p.last.scroll, false);
    // many at once, before any says so: at the latest when all are there
    for (let i = 21; i <= 60; i++) { pictures = i; p.look(); p.look(); p.settle(); if (i % 8 === 0) { p.event('load'); p.settle(); } }
    p.event('win load'); p.settle();
    assert.deepEqual([p.last.height, p.last.scroll], [300 + 100 * 60, false]);
    // and one that could not be had: shorter again
    pictures = 0; p.look(); p.event('error'); p.settle();
    assert.equal(p.last.height, 300);
    p.done();
  });
}

test('a wide page is scaled down, a third at most; another width begins anew', () => {
  const p = play({ tall: () => 600, wide: 780 });
  p.settle();
  assert.deepEqual([p.last.height, p.last.scale, p.last.scroll], [300, 0.5, false]);
  p.turn(780); p.settle();
  assert.deepEqual([p.last.height, p.last.scale], [600, 1]);
  p.done();
  const w = play({ tall: () => 600, wide: 4000 });
  w.settle();
  assert.deepEqual([w.last.height, w.last.scroll], [200, true]);
  w.done();
});

test('a height that swings by itself stays at its tallest after a few turns', () => {
  let h = 100;
  const p = play({ tall: () => h });
  p.settle();
  for (let i = 0; i < 60; i++) { h = i % 2 ? 100 : 400; p.look(); p.settle(); }
  assert.ok(p.heights.length < 20, `${p.heights}`);
  assert.equal(p.last.height, 400);
  p.done();
});

// What WebKit says while the island goes from 390 to 800 and back (a phone turned twice on a busy machine): the window's
// width and height, how far a fixed box reaches, the page's own width and height, what it scrolls and where it ends.
// Recorded on a simulator, 2026-12-26: 672 and 689 stayed for good, under a letter of 336.
const TURNS = {
  'the page is wide still, then its height is the old one': [[390, 336, 390, 800, 336, 336, 168], [390, 336, 390, 390, 168, 336, 336]],
  'a box that reaches the old width': [[390, 336, 390, 800, 336, 336, 168], [800, 336, 800, 390, 336, 336, 336], [390, 336, 800, 390, 336, 336, 164], [390, 336, 800, 390, 164, 336, 164], [390, 336, 800, 390, 164, 336, 164]],
  'by way of the wide page': [[390, 336, 390, 800, 336, 336, 168], [390, 336, 390, 800, 168, 168, 168], [800, 168, 800, 800, 168, 168, 168], [800, 168, 800, 390, 168, 336, 336],
    [800, 168, 800, 390, 336, 336, 336], [390, 336, 800, 390, 336, 336, 164], [390, 336, 800, 390, 164, 336, 164]],
};
for (const [name, steps] of Object.entries(TURNS)) {
  test(`turned and turned back, a letter is as tall as before: ${name}`, () => {
    const p = play({ tall: () => 336 });
    p.settle();
    assert.equal(p.last.height, 336);
    for (const [w, h, across, cw, ch, sh, own] of steps) p.say({ w, h, across, cw, ch, sh, own });
    p.say(null); p.later(); p.settle();
    assert.equal(p.last.height, 336);
    assert.deepEqual(p.heights.filter((x) => x !== 336 && x !== 168), [], 'no height there never was');
    p.done();
  });
}

test('numbers that never agree are taken as they are after a while', () => {
  const p = play({ tall: () => 336 });
  p.settle();
  p.say({ w: 390, h: 336, across: 390, cw: 375, ch: 300, sh: 0, own: 500 });
  assert.equal(p.last.height, 336);
  p.later();
  assert.equal(p.last.height, 500);
  p.done();
});

test('a page that grows with its island is left, though its numbers disagree in between', () => {
  const p = play({ tall: (view) => view + 50 });
  for (let i = 0; i < 40; i++) {
    const h = p.last.height;
    p.say({ w: 390, h, across: 390, cw: 390, ch: h - 50, sh: 0, own: h }); // the window has its new height, the page not yet
    p.say(null); p.later(); p.settle(1);
  }
  assert.ok(p.last.height < 600, `${p.heights}`);
  assert.equal(p.last.scroll, true);
  p.done();
});
