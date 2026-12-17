// A card's height is the same in both renderers (D350's second round): the
// reference renderer (web/xb/render.js, headless Chromium) draws every card
// fixture (data.json `card`) in its box on a 390-point phone at the default
// text size and measures its content — the card's tree inside the 8-point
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
import { join } from 'node:path';
import { serve, playwright } from '../native/tools/shots.mjs';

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

// within(got, want, tol) — the file's tolerance: points or a share of the height, whichever is more;
// `edge`: content that close to its box (a few points of the inset) fits or clips alike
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
  const old = existsSync(FILE) ? spec() : { tolerance: { pt: 10, share: 0.08, edge: 4 }, cards: {} };
  const out = {};
  const bad = [];
  for (const name of cards()) {
    const data = JSON.parse(readFileSync(join(FIX, name, 'data.json'), 'utf8'));
    const tree = JSON.parse(readFileSync(join(FIX, name, 'expected.json'), 'utf8'));
    const box = cardBox(data.card, 390);
    // an auto card's box is its bound: drawn as tall as the tallest card
    await p.evaluate((b) => window.xbnFixture.card(b), { w: box.width + 16, h: box.height + 16 });
    await p.evaluate((ms) => window.xbnFixture.now(ms), Date.parse(data.now ?? '2026-09-21T14:13:20Z'));
    await p.evaluate((t) => window.xbnFixture.load(t), tree);
    const h = await p.evaluate(() => {
      const sr = document.querySelector('xb-view').shadowRoot;
      const root = sr.querySelector('.loose > *') ?? sr.querySelector('.root > *');
      return root ? root.getBoundingClientRect().height : 0;
    });
    const content = Math.round(h);
    const row = { card: data.card, box: box.height, content, fits: content <= box.height };
    out[name] = row;
    const want = old.cards[name];
    if (!update && want) {
      if (!within(content, want.content, old.tolerance)) bad.push(`${name}: ${content} pt, the file says ${want.content}`);
      // fits or clips alike — but within a few points of its box either way is the same card
      if (row.fits !== want.fits && Math.abs(content - box.height) > old.tolerance.edge) bad.push(`${name}: ${row.fits ? 'fits' : 'clips'} its ${box.height} pt box, the file says ${want.fits ? 'fits' : 'clips'}`);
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
