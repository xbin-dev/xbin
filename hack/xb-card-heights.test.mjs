// A card's height is the same in both renderers (D350's second round): the
// reference renderer (web/xb/render.js, headless Chromium) draws every card
// fixture (data.json `card`) in its box on a 390-point phone at the default
// text size (a fixture with a `textScale`: at the large size, in the box the
// card grows to) and measures its content — the card's tree inside the 8-point
// inset — against native/spec/card-heights.json; the iOS renderer's snapshot
// tests (XbinRendererTests, on the Mac) measure theirs against the same file.
// Both within its tolerance, and both agreeing whether the content fits its
// box: a card that fits in one renderer fits in the other, so a budget made
// from either holds in both (rows were 40 pt on iOS, 62 in the reference).
//
//   node --test hack/xb-card-heights.test.mjs                      check
//   UPDATE_CARD_HEIGHTS=1 node --test hack/xb-card-heights.test.mjs   rewrite the file
//
// Needs Playwright with Chromium (PLAYWRIGHT_DIR, default ~/lcad-wasm);
// without it the measuring test skips. That every card fixture HAS a row in
// the file is checked without a browser (make native-check runs this file).
import { test, before, after } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync, writeFileSync, existsSync } from 'node:fs';
import { join, relative } from 'node:path';
import { serve, playwright } from '../native/tools/shots.mjs';
import { installHooks } from './xbn/hooks.mjs';
import { runNative } from './xbn/node.mjs';
import { loadFixture, cardBoxOf } from '../native/tools/fixture-lib.mjs';

const ROOT = new URL('..', import.meta.url).pathname;
const FILE = join(ROOT, 'native/spec/card-heights.json');
const FIX = join(ROOT, 'native/fixtures');
const update = process.env.UPDATE_CARD_HEIGHTS === '1';

let pw = null;
try { pw = playwright(); } catch { /* skipped below */ }
const skip = pw ? false : 'Playwright not found (set PLAYWRIGHT_DIR)';

const cards = () => readdirSync(FIX).filter((n) => existsSync(join(FIX, n, 'data.json'))
  && JSON.parse(readFileSync(join(FIX, n, 'data.json'), 'utf8')).card).sort();
const spec = () => JSON.parse(readFileSync(FILE, 'utf8'));

// within(got, want, tol) — the file's tolerance: points or a share of the height, whichever is more
// (the renderers' type and controls differ a little; rows of 40 pt against 62 is what it catches);
// `edge`: content that close to its box (a few points of the inset), in either renderer, fits or clips alike
export const within = (got, want, tol) => Math.abs(got - want) <= Math.max(tol.pt, tol.share * want);

test('every card fixture has its height in native/spec/card-heights.json', () => {
  if (update) return;
  const have = spec().cards;
  assert.deepEqual(cards().filter((n) => !have[n]), [], 'measure them: UPDATE_CARD_HEIGHTS=1 node --test hack/xb-card-heights.test.mjs');
  assert.deepEqual(Object.keys(have).filter((n) => !cards().includes(n)), [], 'rows for fixtures that are gone');
});

let srv, base, browser;
before(async () => {
  if (skip) return;
  srv = await serve({});
  base = `http://127.0.0.1:${srv.address().port}`;
  browser = await pw.chromium.launch();
});
after(async () => { await browser?.close(); srv?.close(); });

test('the reference renderer\'s card heights are the file\'s (fits or clips alike)', { skip }, async () => {
  const { cardBox } = await import('../web/xb/kit-format.js');
  const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, timezoneId: 'UTC', locale: 'en-US' });
  const p = await ctx.newPage();
  await p.goto(`${base}/vendor/xb/fixture.html`);
  await p.waitForFunction(() => window.xbnFixture);
  const old = existsSync(FILE) ? spec() : { tolerance: { pt: 10, share: 0.15, edge: 4 }, cards: {} };
  const out = {};
  const bad = [];
  for (const name of cards()) {
    const data = JSON.parse(readFileSync(join(FIX, name, 'data.json'), 'utf8'));
    const tree = JSON.parse(readFileSync(join(FIX, name, 'expected.json'), 'utf8'));
    // a fixture at a text size (data.json textScale) is drawn at the large size, in the box it grows to
    const box = cardBox(data.card, 390, data.textScale);
    const limit = data.textScale ? box.grownHeight : box.height;
    await p.evaluate((t) => window.xbnFixture.set({ text: t }), data.textScale ? 'large' : '');
    // an auto card's box is its bound: drawn as tall as the tallest card
    await p.evaluate((b) => window.xbnFixture.card(b), { w: box.width + 16, h: limit + 16 });
    await p.evaluate((ms) => window.xbnFixture.now(ms), Date.parse(data.now ?? '2026-09-21T14:13:20Z'));
    await p.evaluate((t) => window.xbnFixture.load(t), tree);
    const h = await p.evaluate(() => {
      const sr = document.querySelector('xb-view').shadowRoot;
      const root = sr.querySelector('.loose > *') ?? sr.querySelector('.root > *');
      return root ? root.getBoundingClientRect().height : 0;
    });
    const content = Math.round(h);
    const row = { card: data.card, ...(data.textScale ? { textScale: data.textScale } : {}), box: limit, content, fits: content <= limit };
    out[name] = row;
    const want = old.cards[name];
    if (!update && want) {
      if (!within(content, want.content, old.tolerance)) bad.push(`${name}: ${content} pt, the file says ${want.content}`);
      // fits or clips alike — but within a few points of its box either way is the same card
      if (row.fits !== want.fits && Math.abs(content - limit) > old.tolerance.edge) bad.push(`${name}: ${row.fits ? 'fits' : 'clips'} its ${limit} pt box, the file says ${want.fits ? 'fits' : 'clips'}`);
    }
  }
  await ctx.close();
  if (update) {
    const body = { about: 'each card fixture\'s content height in points (its tree inside the 8-point inset) at the default text size on a 390-point phone, and whether it fits its box: the reference renderer (hack/xb-card-heights.test.mjs, UPDATE_CARD_HEIGHTS=1 writes it) and the iOS renderer (XbinRendererTests CardHeightTests) both hold to it within the tolerance (points or a share of the height, whichever is more) — a card that fits in one fits in the other (D350)',
      tolerance: old.tolerance, cards: out };
    const rows = Object.entries(out).map(([n, r]) => `  ${JSON.stringify(n)}: ${JSON.stringify(r)}`).join(',\n');
    writeFileSync(FILE, `{\n "about": ${JSON.stringify(body.about)},\n "tolerance": ${JSON.stringify(body.tolerance)},\n "cards": {\n${rows}\n }\n}\n`);
    return;
  }
  assert.deepEqual(bad, []);
});

// The tiles xbin ships with a card (the scaffold, the templates, the
// examples): each fixture of a shipped card imports the tile's own module,
// so its tile is the one whose files it names.
const shippedTile = (name) => {
  const m = /from '\.\.\/\.\.\/\.\.\/([^']+)'|import '\.\.\/\.\.\/\.\.\/([^']+)'/.exec(readFileSync(join(FIX, name, 'native.js'), 'utf8'));
  const file = m?.[1] ?? m?.[2];
  if (!file) return null;
  let dir = join(ROOT, file, '..');
  while (dir.startsWith(ROOT) && dir !== ROOT && !existsSync(join(dir, 'xbin.json'))) dir = join(dir, '..');
  return existsSync(join(dir, 'xbin.json')) ? dir : null;
};
// jsonc(text) → the manifest's JSON without its comments (xbin.json is JSONC)
const jsonc = (text) => {
  let out = '', i = 0, str = false;
  while (i < text.length) {
    const c = text[i], d = text[i + 1];
    if (str) { out += c; if (c === '\\') { out += d ?? ''; i += 2; continue; } if (c === '"') str = false; i++; continue; }
    if (c === '"') { str = true; out += c; i++; continue; }
    if (c === '/' && d === '/') { while (i < text.length && text[i] !== '\n') i++; continue; }
    if (c === '/' && d === '*') { i = text.indexOf('*/', i + 2); i = i < 0 ? text.length : i + 2; continue; }
    out += c; i++;
  }
  return JSON.parse(out.replace(/,(\s*[}\]])/g, '$1'));
};
const specOf = (b) => (b && b.span ? `${b.span}x${b.rows}` : null);

// What `bx lint --native` checks against a live workspace, here against
// each card's fixture data: every shipped card at its proposed size, its min
// and its max (the manifest's "mobile".card) fits its box at the default
// text size — a card that clips at a size it declares is what the lint
// exists to stop us shipping. Every fixture of the tile (a state of its
// data each) but an older app's or a text size's, run without its
// interactions at each size, drawn by the reference renderer.
// shippedBoxes(name) → [spec] — the sizes a shipped card's manifest declares (its proposal, min, max)
function shippedSpecs(dir) {
  const m = jsonc(readFileSync(join(dir, 'xbin.json'), 'utf8')).mobile?.card;
  return [...new Set([specOf(m) ?? '2x3', specOf(m?.min), specOf(m?.max)].filter(Boolean))];
}
// shippedByTile() → Map(tile dir → [fixture]) — every fixture of a shipped card but an older app's or a text size's
function shippedByTile() {
  const byTile = new Map();
  for (const name of cards()) {
    const data = JSON.parse(readFileSync(join(FIX, name, 'data.json'), 'utf8'));
    const dir = data.textScale || data.caps ? null : shippedTile(name);
    if (dir) byTile.set(dir, [...(byTile.get(dir) ?? []), name]);
  }
  return byTile;
}
// contentOf(p, tree, box, limit, text) — the card's content height, drawn by the reference renderer in a box `limit` tall
async function contentOf(p, tree, box, limit, text, now) {
  await p.evaluate((t) => window.xbnFixture.set({ text: t }), text);
  await p.evaluate((b) => window.xbnFixture.card(b), { w: box.width + 16, h: limit + 16 });
  await p.evaluate((ms) => window.xbnFixture.now(ms), now);
  await p.evaluate((t) => window.xbnFixture.load(t), tree);
  return Math.round(await p.evaluate(() => {
    const sr = document.querySelector('xb-view').shadowRoot;
    const root = sr.querySelector('.loose > *') ?? sr.querySelector('.root > *');
    return root ? root.getBoundingClientRect().height : 0;
  }));
}

// The same at the largest text size before the accessibility ones (xxxLarge, 23/17): told the box it grows to
// (textScale, grownRows, grownHeight — docs/native.md §Cards), every shipped card lays out in grownHeight and
// fits it, drawn at the large size — fewer things rather than clipped ones (A4, 2026-12-17).
test('every shipped card fits the box it grows to at the largest text size', { skip }, async () => {
  installHooks();
  const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, timezoneId: 'UTC', locale: 'en-US' });
  const p = await ctx.newPage();
  await p.goto(`${base}/vendor/xb/fixture.html`);
  await p.waitForFunction(() => window.xbnFixture);
  const clips = [];
  for (const [dir, names] of shippedByTile()) for (const name of names) for (const spec of shippedSpecs(dir)) {
    const fx = loadFixture(name);
    const box = cardBoxOf(spec, 23 / 17);
    const r = await runNative({ ...fx.run, card: box, widget: box.span <= 2 ? 'small' : 'wide', steps: [], timeout: 60000 });
    if (!r.widget?.root) { clips.push(`${name} at ${spec}: no card`); continue; }
    const h = await contentOf(p, r.widget, box, box.grownHeight, 'large', fx.run.now);
    if (h > box.grownHeight + 4) clips.push(`${relative(ROOT, dir)} (${name}) at ${spec}, xxxLarge: ${h} pt of content in a ${box.grownHeight} pt box`);
  }
  await ctx.close();
  assert.deepEqual(clips, [], 'a shipped card clips at the largest text size');
});

test('every shipped card fits each size its manifest declares (as bx lint --native checks)', { skip }, async () => {
  installHooks();
  // every fixture of a shipped card (each is a state its data puts it in) at every size its tile declares
  // (but the ones at a text size: the reference draws the default one here)
  const byTile = new Map();
  for (const name of cards()) {
    const data = JSON.parse(readFileSync(join(FIX, name, 'data.json'), 'utf8'));
    const dir = data.textScale || data.caps ? null : shippedTile(name);
    if (dir) byTile.set(dir, [...(byTile.get(dir) ?? []), name]);
  }
  assert.ok(byTile.size >= 8, `shipped cards found: ${[...byTile.keys()].map((d) => relative(ROOT, d))}`);
  const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, timezoneId: 'UTC', locale: 'en-US' });
  const p = await ctx.newPage();
  await p.goto(`${base}/vendor/xb/fixture.html`);
  await p.waitForFunction(() => window.xbnFixture);
  const clips = [];
  for (const [dir, names] of byTile) for (const name of names) {
    const m = jsonc(readFileSync(join(dir, 'xbin.json'), 'utf8')).mobile?.card;
    const specs = [...new Set([specOf(m) ?? '2x3', specOf(m?.min), specOf(m?.max)].filter(Boolean))];
    for (const spec of specs) {
      const fx = loadFixture(name);
      const box = cardBoxOf(spec);
      const r = await runNative({ ...fx.run, card: box, widget: box.span <= 2 ? 'small' : 'wide', steps: [], timeout: 60000 });
      const tree = r.widget;
      if (!tree?.root) { clips.push(`${name} at ${spec}: no card`); continue; }
      await p.evaluate(() => window.xbnFixture.set({ text: '' }));
      await p.evaluate((b) => window.xbnFixture.card(b), { w: box.width + 16, h: box.height + 16 });
      await p.evaluate((ms) => window.xbnFixture.now(ms), fx.run.now);
      await p.evaluate((t) => window.xbnFixture.load(t), tree);
      const h = Math.round(await p.evaluate(() => {
        const sr = document.querySelector('xb-view').shadowRoot;
        const root = sr.querySelector('.loose > *') ?? sr.querySelector('.root > *');
        return root ? root.getBoundingClientRect().height : 0;
      }));
      if (h > box.height + 4) clips.push(`${relative(ROOT, dir)} (${name}) at ${spec}: ${h} pt of content in a ${box.height} pt box`);
    }
  }
  await ctx.close();
  assert.deepEqual(clips, [], 'a shipped card clips at a size it declares');
});
