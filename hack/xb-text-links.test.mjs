// What in plain text is a link (web/xb/text-links.js), held to
// native/spec/text-link-vectors.json, which the app's TextLinks answers too
// (XbinRendererModelTests/TextLinksTests, on a simulator NSDataDetector's own findings).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { textLinks, trim } from '../web/xb/text-links.js';

const { cases } = JSON.parse(readFileSync(new URL('../native/spec/text-link-vectors.json', import.meta.url), 'utf8'));

test('the shared vectors', () => {
  for (const c of cases) assert.deepEqual(textLinks(c.text).map((l) => [c.text.slice(l.start, l.end), l.href]), c.links, c.text);
});

test('a sentence\'s punctuation and an outer bracket stay out', () => {
  assert.equal(trim('https://a.example/x).'), 'https://a.example/x');
  assert.equal(trim('https://a.example/x_(y)'), 'https://a.example/x_(y)');
  assert.equal(trim('https://a.example/x?!'), 'https://a.example/x');
  assert.equal(trim('https://a.example/(x)).)'), 'https://a.example/(x)');
});

test('a phone number abroad without its trunk zero; the schemes are only these', () => {
  assert.deepEqual(textLinks('+44 (0)20 7946 0958').map((l) => l.href), ['tel:+442079460958']);
  assert.deepEqual(textLinks('javascript:alert(1) file:///etc/passwd data:text/html,x xbin://open tel:+420777123456').map((l) => l.href), []);
});

test('a long text of one character is quick', () => {
  for (const ch of ['a', '1', '.', '(', '@', '+', '1 ', 'a.', 'a@', 'http://', 'http://a)', 'a-', '1.', '(1']) {
    const s = ch.repeat(Math.floor(100000 / ch.length)), t = performance.now();
    textLinks(s);
    assert.ok(performance.now() - t < 2000, `${JSON.stringify(ch)}: ${Math.round(performance.now() - t)} ms`);
  }
});
