// What `files`, `player` and `map` compute (web/xb/media-format.js, D419),
// held to native/spec/media-vectors.json as the app is (MediaModelTests);
// and, in headless Chromium (as hack/xb-render.test.mjs; without Playwright
// it skips), what a person does with them in the reference renderer: opens a
// file, attaches, pastes and drops, plays, taps a place.
import { test, before, after } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { fileKind, fileIcon, fileWord, fileList, sizeWords, playTime, nextRate, rateWords, mapFit, mapPlace, mapMarkers } from '../web/xb/media-format.js';
import { ICONS } from '../web/xb/vocab.js';
import { serve, playwright } from '../native/tools/shots.mjs';

const v = JSON.parse(readFileSync(new URL('../native/spec/media-vectors.json', import.meta.url)));

test('a file: its kind by the media type, else by the extension; its icon and word', () => {
  for (const x of v.kinds) {
    const k = fileKind(x.name, x.mime);
    assert.deepEqual([k, fileIcon(k), fileWord(k)], [x.kind, x.icon, x.word], `${x.name} ${x.mime}`);
    assert.ok(ICONS[x.icon], x.icon);
  }
});

test('sizes, times and speeds in words', () => {
  for (const x of v.sizes) assert.equal(sizeWords(x.bytes), x.words, String(x.bytes));
  for (const x of v.times) assert.equal(playTime(x.seconds), x.words, String(x.seconds));
  for (const x of v.rates) assert.deepEqual([nextRate(x.rate), rateWords(x.rate)], [x.next, x.words]);
});

test("a map's frame holds every place, with room round them", () => {
  const near = (a, b, e, what) => assert.ok(Math.abs(a - b) <= e, `${what}: ${a} for ${b}`);
  for (const x of v.maps) {
    const fit = mapFit(x.markers);
    if (!x.fit) { assert.equal(fit, null); continue; }
    for (const k of ['x', 'y', 'w', 'h']) near(fit[k], x.fit[k], 1e-8, `${x.about} ${k}`);
    mapMarkers(x.markers).forEach((m, i) => {
      const p = mapPlace(fit, m, 320, 160);
      near(p.x, x.points[i][0], 0.01, x.about); near(p.y, x.points[i][1], 0.01, x.about);
      assert.ok(p.x > 0 && p.x < 320 && p.y > 0 && p.y < 160, `${x.about}: inside`);
    });
  }
});

test('files: what is drawn of each', () => {
  const f = fileList([{ id: '1', name: 'a.pdf', mime: 'application/pdf', src: 'f/1', size: 217088 },
    { name: 'b.jpg', src: 'f/2', size: 9e6 }, { name: 'c.jpg', src: 'f/3', size: 9e6, low: 'f/3?w=256' }, { name: 'd.key', progress: 0.424 },
    { name: 'e.mov', error: 'Over 25 MB', progress: 0.2 }, { src: 'files/a%20b.txt' }, 7, { src: 'raw?path=out%2Freport.pdf' }]);
  assert.deepEqual(f.map((x) => x.facts), [['PDF', '212 KB'], ['Picture', '8.6 MB'], ['Picture', '8.6 MB'], ['Uploading', '42%'], ['Over 25 MB'], ['Text'], ['PDF']]);
  assert.deepEqual(f.map((x) => x.name).slice(5), ['a b.txt', 'report.pdf']);
  assert.deepEqual(f.map((x) => x.thumb), ['', '', 'f/3?w=256', '', '', '', '']);
  assert.deepEqual(f.map((x) => x.there), [true, true, true, false, false, true, true]);
});

// ── in a browser ────────────────────────────────────────────────────────────
let pw = null;
try { pw = playwright(); } catch { /* skipped below */ }
const skip = pw ? false : 'Playwright not found (set PLAYWRIGHT_DIR)';

const TILE = `
import { html, render } from '/vendor/xb-native.js';
const said = [];
const say = (x) => { said.push(x); paint(); };
const up = { path: 'up/{name}' };
const pic = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==';
const paint = () => render(html\`<screen title="Media" style="scroll">
  <files key="own" files=\${[{ id: 'a', name: 'a.pdf', src: 'a.pdf', size: 1024 }, { id: 'p', name: 'p.png', mime: 'image/png', src: pic }, { id: 'u', name: 'u.zip', progress: 0.5 }]}/>
  <files key="told" style="chips" files=\${[{ id: 'x', name: 'x.pdf', src: 'x.pdf' }]} @open=\${(e) => say('open ' + e.id)} @remove=\${(e) => say('remove ' + e.id)}/>
  <button label="Add" attach=\${up} @tap=\${() => say('tap')} @uploaded=\${(e) => say('up ' + e.name + ' ' + e.response.at)}/>
  <field label="Note" kind="multiline" value="" @input=\${(e) => say('typed ' + e.value)}/>
  <player title="Bell" src="bell.wav" @ended=\${() => say('ended')}/>
  <player kind="video" title="Tour" src="tour.webm" poster=\${pic} @ended=\${() => say('over')}/>
  <map markers=\${[{ id: 'here', lat: 52, lon: 21, title: 'Here' }]} @tap=\${(e) => say('place ' + e.id)}/>
  <composer upload=\${{ path: 'chat/{name}' }} @uploaded=\${(e) => say('chat ' + e.name + ' ' + e.response.at)} @send=\${() => {}}/>
  <text key="said">\${said.join('; ')}</text></screen>\`);
paint();
`;
// a workspace in the page: an upload answers where it went, a .wav is half a second of silence
const PAGE = `<!doctype html><html><head><meta charset="utf-8"><meta name="xbin-native-preview" content="1">
<script>
const wav = () => { const n = 4000, b = new DataView(new ArrayBuffer(44 + n)); const s = (o, t) => [...t].forEach((c, i) => b.setUint8(o + i, c.charCodeAt(0)));
  s(0, 'RIFF'); b.setUint32(4, 36 + n, true); s(8, 'WAVEfmt '); b.setUint32(16, 16, true); b.setUint16(20, 1, true); b.setUint16(22, 1, true); b.setUint32(24, 8000, true);
  b.setUint32(28, 8000, true); b.setUint16(32, 1, true); b.setUint16(34, 8, true); s(36, 'data'); b.setUint32(40, n, true); for (let i = 0; i < n; i++) b.setUint8(44 + i, 128); return b.buffer; };
window.xbin = { self: 'apps/t', fetch: async (u, o) => (o?.method === 'PUT' ? Response.json({ at: String(u) }) : String(u).endsWith('.wav') ? new Response(new Blob([wav()], { type: 'audio/wav' })) : new Response('[]')) };
</script>
<script type="module">
import '/vendor/xb-native.js';
await import('/vendor/xb/preview-host.js');
await import('/t/tile.js');
</script></head><body></body></html>`;

let srv, browser, page;
before(async () => {
  if (skip) return;
  srv = await serve({ '/t/page.html': PAGE, '/t/tile.js': TILE });
  browser = await pw.chromium.launch();
  page = await browser.newPage({ viewport: { width: 390, height: 1100 } });
  await page.goto(`http://127.0.0.1:${srv.address().port}/t/page.html`);
  await page.waitForFunction(() => window.xbnPreview?.tree());
});
after(async () => { await browser?.close(); srv?.close(); });

const said = (words) => page.waitForFunction((w) => document.querySelector('xb-view').shadowRoot.querySelector('xb-text').textContent.includes(w), words);

test('a file opens in the viewer, the next beside it; a tile that listens answers itself', { skip }, async () => {
  await page.getByRole('button', { name: 'a.pdf, PDF, 1 KB' }).click();
  const viewer = page.getByRole('dialog');
  assert.match(await viewer.textContent(), /a\.pdf\s*PDF\s*1 KB/);
  await viewer.getByRole('button', { name: 'Next' }).click();
  assert.equal(await page.getByRole('dialog', { name: 'p.png' }).locator('img').count(), 1);
  assert.ok(await viewer.getByRole('button', { name: 'Next' }).isDisabled(), 'the one on its way is not there');
  await viewer.getByRole('button', { name: 'Done' }).click();
  assert.equal(await viewer.count(), 0);
  assert.ok(await page.getByRole('button', { name: 'u.zip, Uploading, 50%' }).isDisabled());
  await page.getByRole('button', { name: 'x.pdf, PDF' }).click();
  await said('open x');
  await page.getByRole('button', { name: 'Remove x.pdf' }).click();
  await said('remove x');
});

test('attach, a paste and a drop end as uploads; text stays text', { skip }, async () => {
  await page.locator('xb-button input[type=file]').setInputFiles([{ name: 'one.txt', mimeType: 'text/plain', buffer: Buffer.from('1') }, { name: 'two.txt', mimeType: 'text/plain', buffer: Buffer.from('2') }]);
  await said('up one.txt /api/apps/t/up/one.txt; up two.txt /api/apps/t/up/two.txt');
  const give = (sel, type, words) => page.evaluate(([q, t, w]) => {
    const d = new DataTransfer();
    d.items.add(new File(['x'], 'shot.png', { type: 'image/png' }));
    if (w) d.setData('text/plain', w);
    const init = { bubbles: true, cancelable: true, composed: true };
    const e = t === 'paste' ? new ClipboardEvent('paste', { ...init, clipboardData: d }) : new DragEvent('drop', { ...init, dataTransfer: d });
    document.querySelector('xb-view').shadowRoot.querySelector(q).dispatchEvent(e);
    return e.defaultPrevented;
  }, [sel, type, words]);
  assert.equal(await give('xb-field textarea', 'paste'), true);
  await said('up shot.png /api/apps/t/up/shot.png');
  assert.equal(await give('xb-composer textarea', 'drop'), true);
  await said('chat shot.png /api/apps/t/chat/shot.png');
  assert.equal(await give('xb-field textarea', 'paste', 'a sentence'), false, 'text with a picture of itself');
  assert.doesNotMatch(await page.locator('xb-text').textContent(), /tap/, "the button's tap is the chooser's");
});

test('a player plays to its end; a place answers a tap', { skip }, async () => {
  const p = page.locator('xb-player:not(.video)');
  await p.getByRole('button', { name: 'Speed, 1×' }).click();
  assert.equal(await p.getByRole('button', { name: 'Speed, 1.5×' }).count(), 1);
  await p.getByRole('button', { name: 'Play' }).click();
  await said('ended');
  await page.getByRole('button', { name: 'Here' }).click();
  await said('place here');
});

test('a film: its poster until it plays, and again at its end, with a way to play it again', { skip }, async () => {
  const box = page.getByRole('group', { name: 'Tour' });
  assert.equal(await box.locator('img').count(), 1);
  await box.getByRole('button', { name: 'Play Tour' }).click();
  await box.locator('video').waitFor();
  assert.equal(await box.locator('img').count(), 0, 'the film alone');
  await box.locator('video').dispatchEvent('ended');
  await said('over');
  assert.equal(await box.locator('img').count(), 1, 'its poster over the last picture');
  await box.getByRole('button', { name: 'Play again Tour' }).click();
  assert.equal(await box.locator('img').count(), 0);
});
