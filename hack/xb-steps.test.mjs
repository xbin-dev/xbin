// The work behind an answer in the reference renderer (D425, web/xb/
// steps-rules.js, render-steps.js): the rules on the vectors the app holds
// too, and what a person does with it, in Chromium.
// The tile is the app's UI tests' (native/ios/scripts/testdata/e2e-tiles/
// ux-steps, XbinUxStepsTests); its backend's stream is played by the page.
//   node hack/xb-steps.test.mjs   (with PLAYWRIGHT_DIR for the drawn half)
import { test, before, after } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { serve, playwright } from '../native/tools/shots.mjs';
import { cutOf, footOf, lineOf, peekCount, peeked } from '../web/xb/steps-rules.js';

const V = JSON.parse(readFileSync(new URL('../native/spec/steps-vectors.json', import.meta.url)));

test('where a title is cut', () => { for (const [title, is] of V.cut) assert.equal(cutOf(title), is, title); });

test('what each child says on one line', () => {
  for (const { node, is } of V.line) assert.deepEqual(lineOf(node), is, JSON.stringify(node));
});

test('which steps show under a live line, and the room held for them', () => {
  for (const x of V.peek) {
    const n = { t: 'steps', p: x.p, c: x.titles.map((title, i) => ({ k: String(i), t: 'toolcard', p: { title } })) };
    const shown = peeked(n);
    assert.deepEqual(shown.map((c) => c.p.title), x.shown);
    assert.equal(Math.min(peekCount(x.p), Math.max(shown.length, 1)), x.room, JSON.stringify(x));
  }
});

test('which buttons stand under an answer', () => {
  for (const x of V.foot) {
    const a = { t: 'actions', p: { menu: x.menu }, c: x.buttons.map((p) => ({ t: 'button', p })) };
    assert.deepEqual(footOf(a).map((b) => b.p.label), x.is);
  }
});

// ── drawn ───────────────────────────────────────────────────────────────────
let pw = null;
try { pw = playwright(); } catch { /* skipped below */ }
const skip = pw ? false : 'Playwright not found (set PLAYWRIGHT_DIR)';
const TILE = 'native/ios/scripts/testdata/e2e-tiles/ux-steps';
const at = (f) => readFileSync(new URL(`../${f}`, import.meta.url), 'utf8');
const PAGE = `<!doctype html><html><head><meta charset="utf-8">
<meta name="xbin-native-preview" content="1">
<script>
window.xbin = { self: 'apps/ux-steps', fetch: async () => new Response(new ReadableStream({ start(c) {
  const enc = new TextEncoder();
  window.tell = (event, data) => c.enqueue(enc.encode('event: ' + event + '\\ndata: ' + JSON.stringify(data) + '\\n\\n'));
} })) };
</script>
<script type="module">
import '/vendor/xb-native.js';
await import('/vendor/xb/preview-host.js');
await import('/t/native.js');
</script></head><body></body></html>`;

let srv, base, browser;
before(async () => {
  if (skip) return;
  srv = await serve({ '/t/native.js': at(`${TILE}/native.js`), '/t/room.js': at(`${TILE}/room.js`), '/t/tile.html': PAGE });
  base = `http://127.0.0.1:${srv.address().port}`;
  browser = await pw.chromium.launch();
});
after(async () => { await browser?.close(); srv?.close(); });

async function open(hash, ctxOptions = {}) {
  const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, timezoneId: 'UTC', locale: 'en-US', ...ctxOptions });
  const p = await ctx.newPage();
  const errors = [];
  p.on('pageerror', (e) => errors.push(`page error: ${e.message}`));
  await p.goto(`${base}/t/tile.html#${hash}`);
  await p.waitForFunction(() => window.xbnPreview?.tree()?.root, null, { timeout: 5000 });
  p.setDefaultTimeout(5000);
  const view = p.locator('xb-view');
  const tell = (event, data) => p.evaluate(([e, d]) => window.tell(e, d), [event, data]);
  const box = async (l) => { const b = await l.boundingBox(); return { y: Math.round(b.y), h: Math.round(b.height), w: Math.round(b.width) }; };
  const done = async () => { assert.deepEqual(errors, []); assert.deepEqual(await p.evaluate(() => window.xbnPreview.errors), []); await ctx.close(); };
  return { p, view, tell, box, done };
}

test('a live line stays where it is as its words change; ended, it is quiet, and a failure shows on it', { skip }, async () => {
  const { p, view, tell, box, done } = await open('t=chats/c3');
  await view.getByRole('button', { name: 'Twelve steps' }).click();
  await p.waitForFunction(() => typeof window.tell === 'function');
  await view.getByText('Take twelve steps').waitFor(); // (its turn is the last one now)
  const turn = view.locator('xb-steps').last(), head = turn.locator('.ss-head').first();
  await tell('start', { at: Date.now() - 65000 });
  await tell('step', { id: 's1', icon: 'file', title: 'Read a.go', state: 'running' });
  await head.getByText('Reading a.go').waitFor();
  const was = await box(turn);
  assert.match(await head.locator('.ss-time').textContent(), /^1:0\d$/, 'the time since it began');
  assert.equal(await head.locator('.mark').getAttribute('aria-label'), 'working');
  await tell('step', { id: 's1', icon: 'file', title: 'Read a.go', state: 'ok', took: '3 lines' });
  await tell('step', { id: 's2', icon: 'terminal', title: 'go test ./...', state: 'running' });
  await head.getByText('Running go test ./...').waitFor();
  const now = await box(turn);
  assert.equal(now.y, was.y);
  assert.equal(await turn.locator('.ss-p').count(), 2, 'its two newest steps');
  assert.equal(now.h - was.h, 28, 'a second step takes a line of its own, once');
  await tell('step', { id: 's2', icon: 'terminal', title: 'go test ./...', state: 'error', took: 'exit 1' });
  await tell('step', { id: 's3', icon: 'file', title: 'Read b.go', state: 'running' });
  await head.getByText('Reading b.go').waitFor();
  assert.deepEqual(await box(turn), now, 'a third takes the oldest one\'s place');
  await tell('words', { text: 'It is the clock.' });
  await tell('done', { at: Date.now() });
  await head.getByText(/^Worked for/).waitFor();
  assert.equal((await box(turn)).y, now.y);
  assert.equal(await turn.locator('.ss-p, .mark').count(), 0, 'quiet');
  assert.equal(await head.locator('.ss-tone').getAttribute('aria-label'), 'failed');
  await done();
});

test('opened in place, a sub-agent\'s steps step in and leave the words their room; ↗ is its own', { skip }, async () => {
  const { p, view, tell, box, done } = await open('t=chats/c3');
  await view.getByRole('button', { name: 'Twelve steps' }).click();
  await p.waitForFunction(() => typeof window.tell === 'function');
  await tell('start', { at: Date.now() });
  await tell('step', { id: 'a', icon: 'agent', title: 'Look for other readers', state: 'running' });
  await tell('step', { id: 'a-1', in: 'a', icon: 'search', title: 'Searched native/ios/Packages/XbinRenderer/Sources/XbinRenderer/Chat/Transcript.swift', state: 'running' });
  const turn = view.locator('xb-steps', { hasText: 'Look for other readers' }).first(); // (there once the first step is)
  await turn.locator('.ss-head').first().click();
  const agent = view.locator('xb-toolcard', { hasText: 'Look for other readers' });
  await agent.locator('.tl-main').first().click();
  await agent.locator('.ss-head').click();
  const deepest = agent.locator('xb-toolcard .ln-title');
  await deepest.waitFor();
  assert.ok((await box(deepest)).w > 230, 'three levels in, the title has its room');
  assert.ok((await deepest.locator('.ln-b').textContent()).endsWith('Transcript.swift'), 'its end is what one reads');
  for (const l of await agent.locator('.ln').all()) assert.ok((await box(l)).h >= 32 && (await box(l)).h <= 36, 'a line of 32 to 36');
  await agent.locator('.tl-open').click();
  await view.getByText('open a').waitFor();
  assert.equal(await agent.locator('.tl-main').first().getAttribute('aria-expanded'), 'true', '↗ folds nothing');
  await done();
});

test('glyphs under an answer: Copied where it was tapped, the long press has them all; the button back to the end', { skip }, async () => {
  const { p, view, box, done } = await open('t=chats/c1');
  const last = view.locator('xb-message.m-assistant').last();
  assert.deepEqual(await last.locator('.m-glyph').evaluateAll((all) => all.map((b) => b.getAttribute('aria-label'))), ['Copy', 'Share', 'Quote']);
  assert.match(await last.locator('.m-foot').textContent(), /^43 s/);
  await last.locator('.m-glyph').first().click();
  await last.getByText('Copied').waitFor();
  await last.locator('.m-bubble').click({ button: 'right' });
  await view.getByText('Why this answer').click();
  await view.getByText('why o40').waitFor();
  assert.equal(await view.locator('.tr-latest').count(), 0, 'at the end: no way back');
  await view.locator('xb-transcript').evaluate((t) => { t.scrollTop -= 3000; });
  const back = view.locator('.tr-latest');
  await back.waitFor();
  const b = await box(back), composer = await box(view.locator('xb-composer'));
  assert.ok(b.y + b.h <= composer.y, 'above the composer');
  await back.click();
  await back.waitFor({ state: 'detached' });
  assert.ok(await view.locator('xb-transcript').evaluate((t) => t.scrollHeight - t.scrollTop - t.clientHeight < 32));
  await done();
});

test('marks stand still where motion is reduced; a row says its mark in place of the dot', { skip }, async () => {
  const { view, done } = await open('t=chats', { reducedMotion: 'reduce' });
  const row = view.locator('xb-row', { hasText: 'Conversation 5' }).first();
  assert.equal(await row.locator('.mark').getAttribute('aria-label'), 'needs you, unread');
  assert.equal(await row.locator('.row-unread').count(), 0);
  const work = view.locator('xb-row', { hasText: 'Conversation 2' }).first().locator('.mark');
  assert.equal(await work.evaluate((m) => getComputedStyle(m, '::before').animationName), 'none');
  await done();
});
