// hack/live-css.test.mjs — the live marks' CSS (D313) lives twice: as
// liveCssText in web/bx-live.js (shadow roots include it) and between the
// bx-live markers in web/theme.css (documents link it). Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { liveCssText } from '../web/bx-live.js';

const norm = (s) => s.replace(/\s+/g, ' ').trim();

test('theme.css carries liveCssText verbatim', () => {
  const t = readFileSync(new URL('../web/theme.css', import.meta.url), 'utf8');
  const m = t.match(/\/\* bx-live:start \*\/([\s\S]*?)\/\* bx-live:end \*\//);
  assert.ok(m, 'theme.css has the bx-live:start/end block');
  assert.equal(norm(m[1]), norm(liveCssText));
});

test('the moving line is a background, stops under reduced motion, and is the only loop', () => {
  // a box that moved would need overflow: hidden on whatever carries the class
  assert.ok(!/transform/.test(liveCssText), 'no transform: the element needs no overflow rule');
  assert.equal((liveCssText.match(/infinite/g) || []).length, 1);
  assert.match(liveCssText, /@media \(prefers-reduced-motion: reduce\) \{\s*\.bx-working::before \{ animation: none;/);
});
