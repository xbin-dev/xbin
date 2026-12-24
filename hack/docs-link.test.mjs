// xbin:open-docs, the message a tile sends for a page of the docs (web/docs-link.js,
// D414): what is read as one, and when it is answered.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const src = readFileSync(new URL('../web/docs-link.js', import.meta.url), 'utf8');
const at = { active: null, now: 10_000 };
globalThis.__docsAt = at;
const mod = await import(`data:text/javascript,${encodeURIComponent(src.replace(/^import .*bx-kit\.js.*$/m, 'const deepActive = () => globalThis.__docsAt.active;').replace('Date.now()', 'globalThis.__docsAt.now'))}`);
const { docsLink, frameDocs } = mod;

test('a page of the docs: /docs/, folders, a .md file, an anchor or none', () => {
  for (const ok of ['/docs/index.md', '/docs/workspace-agent.md#scope', '/docs/protocol/agents.md#a-b_C-1', '/docs/changes/2026-01-02-x.md']) assert.equal(docsLink(ok), ok);
});

test('nothing else is one', () => {
  for (const bad of ['', null, undefined, 7, {}, { toString: () => '/docs/index.md' }, ['/docs/index.md'], 'docs/index.md', '/docs/', '/docs/index', '/docs/index.html', '/docs/img/ws-scope.svg', '/docs/.md', '/docs/.hidden.md', '/login', '/c/apps/x/',
    '//evil.example/docs/a.md', 'https://evil.example/docs/a.md', 'javascript:alert(1)', '/docs/../login.md', '/docs/a/../b.md', '/docs/./a.md', '/docs//a.md', '/docs/%2e%2e/a.md', '/docs\\\\a.md', '/docs/a.md?x=1', '/docs/a.md#', '/docs/a.md#a b', '/docs/a.md#a#b',
    '/docs/a.md#<b>', ' /docs/a.md', '/docs/a.md\n', '/docs/a.md#x\n', `/docs/${'a'.repeat(400)}.md`, `/docs/a.md#${'x'.repeat(161)}`]) assert.equal(docsLink(bad), '', JSON.stringify(bad));
});

test('answered for the person alone: their click in that frame still active, the frame focused, once a second', () => {
  const opened = [], iframe = {}, host = {};
  const set = (active) => Object.defineProperty(globalThis, 'navigator', { value: { userActivation: { isActive: active } }, configurable: true });
  globalThis.window = { open: (...a) => opened.push(a) };
  const ask = (href = '/docs/index.md') => frameDocs(host, iframe, { href });
  set(false); at.active = iframe;
  assert.equal(ask(), false, 'no click');
  set(true); at.active = {};
  assert.equal(ask(), false, 'the focus is elsewhere');
  at.active = iframe;
  assert.equal(ask('https://evil.example/'), false);
  assert.equal(frameDocs(host, null, { href: '/docs/index.md' }), false);
  assert.equal(frameDocs(host, iframe, null), false);
  assert.deepEqual(opened, []);
  assert.equal(ask(), true);
  assert.deepEqual(opened, [['/docs/index.md', '_blank', 'noopener']]);
  assert.equal(ask(), false, 'again at once');
  at.now += 1000;
  assert.equal(ask(), true);
  // a document that is a tile's itself asks on
  at.now += 1000; const on = [];
  globalThis.window = { open: () => assert.fail('opened here'), xbin: { openDocs: (h) => on.push(h) } };
  assert.equal(ask('/docs/index.md#x'), true);
  assert.deepEqual(on, ['/docs/index.md#x']);
});
