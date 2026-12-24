// hack/ui-harness/standroute.js — a page that a pass routes keeps one route
// until it closes. When a page's last route goes, Playwright switches the
// request interception off, and a request the page sends at that moment is
// lost: it never leaves the browser and its fetch never settles. Measured
// with a bare page and none of xbin (Playwright 1.61.1, 2026-12-24): 240 of
// 3375 requests sent within 6 ms of the last page.unroute, none of 19901
// where another route stayed. A dismissal grantDismiss saved so was "never
// stored" once in some hundred runs. So the first route of a page, or of a
// context, brings one that matches nothing and stays (unrouteAll, before a
// close, takes it too). A page a pass never routes is left as it is: a route
// switches the browser's HTTP cache off.
const NOTHING = '**/__a-route-that-stands__';

// stand(target): target (a page or a context) so. Once.
function stand(target) {
  if (target.__stands) return target;
  target.__stands = true;
  const route = target.route.bind(target), unrouteAll = target.unrouteAll.bind(target);
  let standing = null;
  target.route = async (...a) => { await (standing ||= route(NOTHING, (r) => r.continue())); return route(...a); };
  target.unrouteAll = async (...a) => { standing = null; return unrouteAll(...a); };
  return target;
}

// routesStand(browser): every context and page it makes from here on.
function routesStand(browser) {
  const newContext = browser.newContext.bind(browser), newPage = browser.newPage.bind(browser);
  browser.newContext = async (...a) => { const ctx = stand(await newContext(...a)); ctx.on('page', stand); return ctx; };
  browser.newPage = async (...a) => stand(await newPage(...a));
  return browser;
}

module.exports = { stand, routesStand, NOTHING };
