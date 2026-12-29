// sheet-letters.mjs — the letters that a sheet's columns and rows are fitted
// by (glyphs in _backend/sheet_fit.go) are as wide as the grid's font has them
// in a browser. A theme with another font, or another cut of this one, would
// cut texts off or leave a quarter of every column blank, and nothing else
// would say so.
//
//   node test/sheet-letters.mjs     (needs playwright + a chromium build)
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { launch, checker } from './backend.mjs';
import { KIT_PATH } from './kit.mjs';

const { ok, done } = checker();
const web = dirname(KIT_PATH), go = readFileSync(new URL('../_backend/sheet_fit.go', import.meta.url), 'utf8');
const table = /var glyphs = \[\.\.\.\]uint8\{([^}]*)\}/.exec(go)[1].replace(/\/\/.*$/gm, '').match(/\d+/g).map((n) => n / 10);
const bolder = +/boldWider = ([\d.]+)/.exec(go)[1];
const LINES = ['The supplier shall store every record for at least ten years', 'Der Auftragnehmer verpflichtet sich, die Daten zu verwahren', 'WYCIAG Z RACHUNKU BANKOWEGO', 'user0@example.com', 'Hanseatische Handels GmbH'];

const browser = await launch();
const page = await browser.newPage();
await page.route('http://tile.test/**', (r) => {
  const p = new URL(r.request().url()).pathname;
  if (p === '/') return r.fulfill({ contentType: 'text/html', body: '<link rel="stylesheet" href="/theme.css"><body class="bx"><span id="s" style="position:absolute;white-space:pre;letter-spacing:0;font-variant-numeric:tabular-nums"></span>' });
  if (p === '/theme.css') return r.fulfill({ contentType: 'text/css', body: readFileSync(join(web, 'theme.css'), 'utf8') });
  if (p.includes('/fonts/')) return r.fulfill({ contentType: 'font/woff2', headers: { 'Access-Control-Allow-Origin': '*' }, body: readFileSync(join(web, 'vendor/fonts', p.split('/').pop())) });
  return r.fulfill({ status: 404, body: '' });
});
await page.goto('http://tile.test/');
const got = await page.evaluate(async ({ n, lines }) => {
  const s = document.getElementById('s');
  // (as sheet-css.js sets them; a digit is 7, by what one takes at that size. k: how much larger, to see what isn't rounded)
  const wide = (text, weight, k) => { s.style.font = 'var(--bx-font-meta)'; s.style.fontVariantNumeric = 'tabular-nums'; s.style.fontSize = `${parseFloat(getComputedStyle(s).fontSize) * k}px`; s.style.fontWeight = weight || ''; s.textContent = text; return s.getBoundingClientRect().width; };
  wide('a', 0, 1); wide('a', 700, 1);
  await Promise.all([document.fonts.load(`450 14px ${getComputedStyle(s).fontFamily}`), document.fonts.load(`700 14px ${getComputedStyle(s).fontFamily}`)]);
  await document.fonts.ready;
  const digit = { 1: wide('0'.repeat(20), 0, 1) / 140, 100: wide('0', 0, 100) / 7 };
  const letters = Array.from({ length: n }, (_, i) => { const c = String.fromCharCode(32 + i); return [wide(c.repeat(20), 0, 1) / 20 / digit[1], wide(c, 0, 100) / digit[100]]; });
  return { letters, lines: lines.map((t) => [wide(t, 0, 1) / digit[1], wide(t, 700, 1) / digit[1]]), faces: [...document.fonts].filter((f) => f.status === 'loaded').map((f) => f.family) };
}, { n: table.length, lines: LINES });

ok('the grid\'s font is here', got.faces.some((f) => /Atkinson Hyperlegible Next/.test(f)), got.faces.join());
// (one browser rounds a letter to whole pixels at this size, which is up to 0.4 here, and another doesn't)
const off = got.letters.map(([set, exact], i) => [String.fromCharCode(32 + i), set, exact, table[i]]).filter(([, set, exact, t]) => t < Math.max(set, exact) - 0.06 || t > exact + 0.5);
ok('each letter has the room it takes, and no more', table.length === 95 && off.length === 0, off.map(([c, set, exact, t]) => `${c} takes ${set.toFixed(2)}, exactly ${exact.toFixed(2)}, has ${t}`).join('; '));
const sum = (t) => [...t].reduce((n, c) => n + table[c.charCodeAt(0) - 32], 0);
for (const [i, [w, b]] of got.lines.entries()) {
  const t = LINES[i], n = sum(t);
  ok(`…and a line: ${t.slice(0, 24)}`, n >= w - 0.5 && n < w * 1.06 && n * bolder >= b - 0.5, `takes ${w.toFixed(1)}, bold ${b.toFixed(1)}; has ${n.toFixed(1)}, bold ${(n * bolder).toFixed(1)}`);
}
await browser.close();
done('letter');
