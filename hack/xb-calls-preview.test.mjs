// A preview plays the app for a tile's calls (D420–D422; xb/preview-kit.js,
// xb/render-calls.js) in headless Chromium: a toast above the bar at the
// screen's foot whose Undo runs once — the button, ⌘Z after it went — the
// choice's sheet, one toast at a time, a call answered from the script and one
// refused by the app's own check. Needs Playwright (PLAYWRIGHT_DIR); skips
// without it.
import { test, before, after } from 'node:test';
import assert from 'node:assert/strict';
import { serve, playwright } from '../native/tools/shots.mjs';

let pw = null;
try { pw = playwright(); } catch { /* skipped below */ }
const skip = pw ? false : 'Playwright not found (set PLAYWRIGHT_DIR)';

const TILE = `
import { html, render, native } from '/vendor/xb-native.js';
let said = 'nothing', undone = 0;
const paint = () => render(html\`<screen title="Calls" style="form">
  <toolbar place="bottom"><button icon="archive" @tap=\${archive}>Archive</button></toolbar>
  <section>
    <row title="Said" detail=\${said}/><row title="Undone" detail=\${undone}/>
    <button @tap=\${() => say(native.toast({ text: 'Sent', seconds: 2 }))}>Send</button>
    <button @tap=\${() => say(native.choose({ title: 'Snooze until', message: 'It comes back then.', options: [{ id: 'eve', label: 'This evening' }, { id: 'no', label: 'Never', disabled: true }, { id: 'del', label: 'Delete', role: 'destructive' }] }))}>Snooze</button>
    <button @tap=\${() => say(native.contact({ kind: 'tel' }))}>Contact</button>
    <button @tap=\${() => say(native.preview('/c/apps/other/a.pdf'))}>Other</button>
    <button action=\${{ link: 'mailto:ada@example.com' }}>Write</button>
  </section>
</screen>\`);
const say = (p) => p.then((v) => { said = JSON.stringify(v); }, (e) => { said = e.message; }).then(paint);
function archive() { say(native.toast({ text: 'Archived', icon: 'archive', tone: 'ok', undo: () => { undone++; paint(); } })); }
paint();
`;
const PAGE = `<!doctype html><html><head><meta charset="utf-8"><meta name="xbin-native-preview" content="1">
<script>window.xbin = { self: 'apps/t', fetch: (u, o) => fetch(u, o), native: {} }; window.xbnPreviewSeed = { calls: { contact: [{ name: 'Ada', value: '+48221234567' }] } };</script>
<script type="module">
import '/vendor/xb-native.js';
await import('/vendor/xb/preview-host.js');
await import('/t/tile.js');
</script></head><body></body></html>`;

let srv; let browser;
before(async () => {
  if (skip) return;
  srv = await serve({ '/t/tile.js': TILE, '/t/page.html': PAGE, '/api/xbin/components': '[]' });
  browser = await pw.chromium.launch();
});
after(async () => { await browser?.close(); srv?.close(); });

test('a toast, an undo and a choice, drawn and answered', { skip }, async () => {
  const p = await browser.newPage({ viewport: { width: 390, height: 844 }, reducedMotion: 'reduce' });
  const errors = [];
  p.on('pageerror', (e) => errors.push(e.message));
  await p.goto(`http://127.0.0.1:${srv.address().port}/t/page.html`);
  await p.waitForFunction(() => window.xbnPreview);
  await p.evaluate(() => window.xbnPreview.ready);
  const row = (title) => p.evaluate((t) => [...window.xbnPreview.view.renderRoot.querySelectorAll('xb-row')].find((r) => r.querySelector('.row-title').textContent === t).querySelector('.row-detail').textContent, title);
  const until = (title, v) => p.waitForFunction(([t, w]) => [...window.xbnPreview.view.renderRoot.querySelectorAll('xb-row')]
    .find((r) => r.querySelector('.row-title').textContent === t).querySelector('.row-detail')?.textContent === w, [title, v]);
  const btn = (name) => p.locator('xb-view').getByRole('button', { name });
  const toast = p.locator('xb-calls .toast');

  // above the bottom bar; its button undoes, once
  await btn('Archive').click();
  await toast.waitFor();
  const [t, bar] = [await toast.boundingBox(), await p.locator('xb-view .bottombar').boundingBox()];
  assert.ok(t.y + t.height <= bar.y, `the toast (${t.y}+${t.height}) is above the bar (${bar.y})`);
  await toast.getByRole('button', { name: 'Undo' }).click();
  await until('Undone', '1');
  await until('Said', '"action"');
  await p.keyboard.press('Control+z');
  assert.equal(await row('Undone'), '1');

  // the new one takes the old one's place; ⌘Z still undoes the first
  await btn('Archive').click();
  await toast.waitFor();
  await btn('Send').click();
  await p.waitForFunction(() => document.querySelector('xb-calls').shadowRoot.querySelector('.toast-t')?.textContent === 'Sent');
  assert.equal(await toast.count(), 1);
  await until('Said', '"replaced"');
  await p.keyboard.press('Control+z');
  await until('Undone', '2');
  await until('Said', '"gone"'); // 2 s later

  // the choice: a disabled option can't be taken, Cancel answers null
  await btn('Snooze').click();
  const sheet = p.locator('xb-calls [role=dialog]');
  assert.ok(await sheet.getByRole('button', { name: 'Never' }).isDisabled());
  await sheet.getByRole('button', { name: 'This evening' }).click();
  await until('Said', '"eve"');
  await btn('Snooze').click();
  await sheet.getByRole('button', { name: 'Cancel' }).click();
  await until('Said', 'null');

  await btn('Contact').click();
  await until('Said', '[{"name":"Ada","value":"+48221234567"}]');
  await btn('Other').click();
  await until('Said', 'xbin.native.preview: "/c/apps/other/a.pdf" is not a file of this tile');
  assert.equal(await btn('Write, opens Mail').count(), 1, 'the control says where it goes');
  await btn('Write, opens Mail').click();
  await p.waitForFunction(() => document.querySelector('#xbn-strip').textContent.includes('link: opens Mail'));
  assert.deepEqual(errors, []);
  await p.close();
});
