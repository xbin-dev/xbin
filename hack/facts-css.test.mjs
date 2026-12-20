// hack/facts-css.test.mjs — the row of facts (the middle-dot sweep) lives
// twice: as factsCssText in web/bx-facts.js (shadow roots include it) and
// between the bx-facts markers in web/theme.css (documents link it). Run by
// `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { factsCssText } from '../web/bx-facts.js';

const norm = (s) => s.replace(/\s+/g, ' ').trim();

test('theme.css carries factsCssText verbatim', () => {
  const t = readFileSync(new URL('../web/theme.css', import.meta.url), 'utf8');
  const m = t.match(/\/\* bx-facts:start \*\/([\s\S]*?)\/\* bx-facts:end \*\//);
  assert.ok(m, 'theme.css has the bx-facts:start/end block');
  assert.equal(norm(m[1]), norm(factsCssText));
});

test('the row draws nothing between its facts, and a fact ellipsizes', () => {
  assert.ok(!/::before|::after|content:/.test(factsCssText), 'no pseudo-element: no glyph or bar between facts');
  assert.match(factsCssText, /\.bx-facts \{ display: inline-flex; align-items: baseline;/);
  assert.match(factsCssText, /\.bx-facts > \* \{[^}]*min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; \}/);
  assert.match(factsCssText, /\.bx-facts > \* \+ \* \{ flex-shrink: 1000; \}/, 'the later facts give way first, as the end of one string did');
});
