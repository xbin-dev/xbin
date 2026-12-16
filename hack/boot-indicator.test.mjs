// hack/boot-indicator.test.mjs — the boot indicator (D298) is drawn by
// web/theme.css on a page's undefined root element and its second line
// comes from web/bx-boot.js: the two name the same elements, and those are
// the shell's and the root elements of xbind's own pages, each of which
// loads bx-boot.js before its own module; xbin-client.js loads it for the
// shell. Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { ROOTS, rootSelector, arrived, sizeText } from '../web/bx-boot.js';

const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8');
const PAGES = ['agent', 'llm', 'system', 'limits', 'partitions', 'devices', 'settings', 'inbox'];

test('theme.css draws the indicator on bx-boot.js\'s elements, and only those', () => {
  const css = read('web/theme.css');
  const at = css.indexOf('the boot indicator (D298)');
  assert.ok(at > 0, 'theme.css has the boot indicator block');
  const block = css.slice(at);
  const lists = [...block.matchAll(/:is\(bx-shell, body > :is\(([^)]*)\)\)/g)].map((m) => m[1]);
  assert.ok(lists.length >= 3, 'the ::before, ::after and reduced-motion rules');
  for (const l of lists) assert.deepEqual(['bx-shell', ...l.split(',').map((s) => s.trim())], ROOTS);
  for (const m of block.matchAll(/^body > :is\(([^)]*)\)/gm)) assert.deepEqual(['bx-shell', ...m[1].split(',').map((s) => s.trim())], ROOTS);
  // the default text for the workspace, the neutral one for xbind's pages
  assert.match(block, /::after \{\s*content: "Loading the workspace…"/);
  assert.match(block, /:not\(:defined\)::after \{ content: "Loading…"; \}/);
  // no motion when the person asked for none
  assert.match(block, /@media \(prefers-reduced-motion: reduce\) \{[^}]*::before \{ animation: none;/);
  assert.equal(rootSelector.split(', ').length, ROOTS.length);
});

test('each xbind page\'s root element is one of them, and the page loads bx-boot.js first', () => {
  for (const p of PAGES) {
    const html = read(`web/${p}.html`);
    const root = html.match(/<body[^>]*>\s*<([a-z][a-z0-9]*-[a-z0-9-]*)/)?.[1];
    assert.ok(ROOTS.includes(root), `${p}.html's root <${root}> is drawn`);
    const boot = html.indexOf('<script type="module" src="/vendor/bx-boot.js"></script>');
    const own = html.indexOf(`<script type="module" src="/vendor/${p === 'partitions' ? 'partitions' : p}-page.js"></script>`);
    assert.ok(boot > 0 && own > boot, `${p}.html loads bx-boot.js before its module`);
  }
  const root = read('workspace-template/root/index.html');
  assert.match(root, /<body[^>]*>\s*<bx-shell\b/, 'the scaffold\'s root holds <bx-shell> as the body\'s child');
  assert.match(read('web/xbin-client.js'), /import\('\/vendor\/bx-boot\.js'\)/, 'xbin-client.js loads bx-boot.js for the shell');
});

test('the second line says how much has arrived, else how many files', () => {
  assert.deepEqual(arrived([{ transferSize: 1000, encodedBodySize: 900 }, { transferSize: 0, encodedBodySize: 500 }, {}]), { bytes: 1500, files: 3 });
  assert.equal(sizeText({ bytes: 1234567, files: 9 }), '1.2 MB so far');
  assert.equal(sizeText({ bytes: 340000, files: 9 }), '340 KB so far');
  assert.equal(sizeText({ bytes: 120, files: 1 }), '1 KB so far');
  assert.equal(sizeText({ bytes: 0, files: 12 }), '12 files so far');
  assert.equal(sizeText({ bytes: 0, files: 1 }), '1 file so far');
});
