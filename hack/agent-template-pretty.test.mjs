// hack/agent-template-pretty.test.mjs — the agent template's Show Pretty
// (builtin-templates/agent/pretty-open.js, D364): an instance is a copy that
// may run on an older xbind, so the button shows only once the kit's
// revision says the viewer is served (chat kit revision 9) and the viewer
// loaded — on an older xbind, or where either import fails, no button rather
// than a broken one. Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { existsSync } from 'node:fs';
import { registerHooks } from 'node:module';

const WEB = new URL('../web/', import.meta.url);
registerHooks({
  resolve: (spec, ctx, next) => {
    if (spec.startsWith('/vendor/')) {
      const name = spec.slice('/vendor/'.length);
      for (const u of [new URL(name, WEB), new URL('vendor/' + name, WEB)]) if (existsSync(u)) return { url: u.href, shortCircuit: true };
    }
    return next(spec, ctx);
  },
});
// lit wants a browser's globals as it loads: the least of them, for templates that are read, never rendered
globalThis.window ??= globalThis;
globalThis.HTMLElement ??= class {};
globalThis.customElements ??= { define() {}, get() {} };
globalThis.document ??= { createTreeWalker: () => ({}), createElement: () => ({ content: {} }), createComment: () => ({}), addEventListener() {}, documentElement: {} };
let n = 0;
const fresh = () => import(`../builtin-templates/agent/pretty-open.js?${++n}`); // a page's own module state, each
const viewer = { openPretty: () => ({}), PRETTY_WORDS: { button: 'Show Pretty', buttonTitle: 't' } };

test('an xbind that serves kit revision 9: the button, once known; the page is asked to paint', async () => {
  const P = await fresh();
  assert.equal(P.NEEDS_PRETTY, 9);
  let painted = 0;
  P.onPrettyReady(() => painted++); // asks with the real imports: this checkout's rev.js says 9
  await P.loadPretty();
  assert.equal(painted, 1);
  assert.equal(P.prettyReady(), true);
  const t = P.prettyBtn(() => 'x', 'A title');
  assert.ok(t && t.strings && t.strings.join('').includes('data-pretty'), 'a lit template of the button');
  assert.match(P.prettyOf('cf-system', 'Base system prompt'), /^<button type="button" class="btn ghost btnsm" data-pretty data-pretty-of="cf-system" data-pretty-title="Base system prompt" title="[^"]*">Show Pretty<\/button>$/);
});

for (const [name, rev, view] of [
  ['an older xbind (kit revision 8)', async () => ({ KIT: 8 }), async () => viewer],
  ['an xbind from before the kit (rev.js a 404)', async () => { throw new Error('404'); }, async () => viewer],
  ['the viewer fails to load', async () => ({ KIT: 9 }), async () => { throw new Error('404'); }],
  ['a viewer without openPretty', async () => ({ KIT: 9 }), async () => ({})],
]) {
  test(`${name}: no button, nothing thrown`, async () => {
    const P = await fresh();
    let painted = 0;
    const was = P.loadPretty(rev, view);
    P.onPrettyReady(() => painted++);
    assert.equal(await was, false);
    assert.equal(P.prettyReady(), false);
    assert.equal(painted, 1, 'told: it is known now');
    assert.equal(P.prettyBtn(() => 'x', 't').strings, undefined, 'nothing drawn');
    assert.equal(P.prettyOf('cf-system', 't'), '');
    assert.equal(P.prettyEl(() => 'x', 't'), null);
  });
}

test('before it is known: nothing drawn, and it is asked for once', async () => {
  const P = await fresh();
  let asked = 0;
  const p = P.loadPretty(async () => { asked++; return { KIT: 9 }; }, async () => viewer);
  assert.equal(P.prettyReady(), false);
  assert.equal(P.prettyOf('x', 't'), '');
  await p;
  await P.loadPretty();
  assert.equal(asked, 1);
  assert.equal(P.prettyReady(), true);
});
