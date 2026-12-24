// hack/ui-harness-standroute.test.mjs — a page a pass routes is never left
// without a route (hack/ui-harness/standroute.js), without a browser.
import assert from 'node:assert/strict';
import { createRequire } from 'node:module';
import { test } from 'node:test';

const { routesStand, NOTHING } = createRequire(import.meta.url)('./ui-harness/standroute.js');

// a stand-in with Playwright's shape: what is routed now, in the order it came
const target = () => {
  const t = { routes: [], on(ev, f) { t[`on${ev}`] = f; },
    route: async (p) => { await null; t.routes.push(p); }, unroute: async (p) => { t.routes = t.routes.filter((x) => x !== p); }, unrouteAll: async () => { t.routes = []; } };
  return t;
};

test('the first route brings one that stays when the pass takes its own off', async () => {
  const ctx = target(), browser = routesStand({ newContext: async () => ctx, newPage: async () => target() });
  assert.equal(await browser.newContext(), ctx);
  const page = target();
  ctx.onpage(page);
  assert.deepEqual(page.routes, [], 'a page nobody routes is left as it is');
  await Promise.all([page.route('**/a'), page.route('**/b')]);
  assert.deepEqual(page.routes, [NOTHING, '**/a', '**/b'], 'one, before the pass\'s own, however many come at once');
  await page.unroute('**/a'); await page.unroute('**/b');
  assert.deepEqual(page.routes, [NOTHING]);
  await page.unrouteAll();
  assert.deepEqual(page.routes, [], 'a close takes it off too');
  await page.route('**/c');
  assert.deepEqual(page.routes, [NOTHING, '**/c'], 'and a route after that brings it again');
  await ctx.route('**/d'); await ctx.unroute('**/d');
  assert.deepEqual(ctx.routes, [NOTHING], 'a context\'s too');
});
