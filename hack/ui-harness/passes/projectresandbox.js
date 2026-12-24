// hack/ui-harness/passes/projectresandbox.js — D284: a project's Settings →
// Recreate sandbox on the real agent template (apps/agent), in the shell's
// own theme, light and dark: Status shows the sandbox's settings, each on
// its own; Recreate sandbox… opens a form of them — the manager, image, size
// and network the sandbox has now, the wizard's choices (a size with what it
// is) — that says what stays before its one Recreate, which posts the
// settings chosen with force; a workspace that could not be made (#67): the
// notice with Retry, Change settings… and the provider's words behind
// Details, wrapped (no horizontal scroll); the Activity tab's Details of the
// same failure, wrapped too. The project's routes and the sandbox managers
// (two sizes) are stubbed with page.route from the browser tests' seed
// (projects-stub.mjs), as projectsneeds.js does: the Go tests
// (TestRecreateWithAnotherSize, TestRecreateOnAnotherManager,
// TestRecreateRetriesAFailedWorkspace…) pin the backend, the native screens
// hack/agent-template-native-projects.test.mjs.
// Shots: project-resandbox-{status,form,failed,feed}-{light,dark}.
const path = require('path');
const { URL, login, checker, shot, settle, noGocryptfs } = require('../lib');

const STUBS = path.join(__dirname, '../../../builtin-templates/agent/test');
const API = '/api/apps/agent';
const json = (route, body, status = 200) => route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(body) });

const MANAGERS = [{ provider: 'apps/coding-sandbox', title: 'Coding sandboxes', ok: true, caps: ['exec', 'files'], egress: ['none', 'internet', 'open'],
  images: [{ id: 'base', title: 'Debian', default: true }, { id: 'go', title: 'Go' }],
  sizes: [{ id: 'small', memMiB: 2048, vcpus: 2, diskGiB: 20, default: true }, { id: 'large', memMiB: 8192, vcpus: 8, diskGiB: 80 }], limits: {} }];
const DETAIL = 'sandbox manager apps/coding-sandbox: Aurora POST /compute/v1/tenants/acme-production-eu-west-1/instances?size=large&image=go&network=internet: '
  + '429 Too Many Requests: quota_exceeded: the tenant acme-production-eu-west-1 is at its limit of 8 instances of size large (8 vCPU, 8 GiB) — '
  + 'request_id=7f3c9a2e-41b8-4d6e-9a1f-0c2b5e8d7a64;'.repeat(3) + ' (too many sandboxes or running commands — stop some, or wait)';
const FAILED = 'couldn\'t create the project\'s workspace — the sandbox service is at its limit of sandboxes or running commands. Retry to try again';

async function world() {
  const { projSeed } = await import(path.join(STUBS, 'projects-stub.mjs'));
  const seed = projSeed();
  const web = { ...seed.projects[0], level: 'owner', slots: { used: 1, max: 3 } };
  delete web.home;
  return { web, tasks: seed.tasks[7], status: seed.status[7], posts: [] };
}

async function stub(page, w) {
  await page.route((u) => u.pathname.startsWith(`${API}/projects`) || u.pathname === `${API}/sandboxes`, (route) => {
    const req = route.request();
    const p = new globalThis.URL(req.url()).pathname.slice(API.length);
    if (req.method() === 'POST' && p === '/projects/7/sandbox/recreate') {
      const b = JSON.parse(req.postData() || '{}');
      w.posts.push(b);
      const spec = b.new || { provider: w.status.sandbox.provider, image: w.status.sandbox.image, size: w.status.sandbox.size, egress: w.status.sandbox.egress };
      w.status.sandbox = { ref: 'apps/coding-sandbox|sb-web-2', name: 'web', state: 'creating', workdir: '/work', shared: false, ...spec };
      delete w.status.workspace;
      return json(route, { project: w.web, jobs: [{ id: 99, kind: 'sandbox', state: 'queued' }], gone: false, new: spec }, 202);
    }
    if (req.method() !== 'GET') return json(route, { error: 'not in this pass' }, 405);
    if (p === '/sandboxes') return json(route, { sandboxes: [], managers: MANAGERS });
    if (p === '/projects') return json(route, { items: [w.web], next: '' });
    if (p === '/projects/scm') return json(route, { providers: [] });
    if (p === '/projects/7') return json(route, { project: w.web });
    if (p === '/projects/7/tasks') return json(route, { items: w.tasks, next: '' });
    if (p === '/projects/7/status') return json(route, w.status);
    if (p === '/projects/7/members') return json(route, { owner: 'admin', members: [] });
    if (p === '/projects/7/needs') return json(route, { items: [] });
    if (p === '/projects/7/events') {
      return json(route, { items: [{ id: 1, project: 7, n: 0, kind: 'workspace', body: { text: FAILED, detail: DETAIL }, wake: true, created: Date.now() - 60e3 }], next: '' });
    }
    return json(route, { error: 'no such thing in this pass' }, 404);
  });
}

async function projectResandbox(browser) {
  const { check, skip, done } = checker('project-resandbox');
  if (noGocryptfs()) { skip(`apps/agent is held: ${noGocryptfs()}`); return done(); }
  for (const scheme of ['light', 'dark']) {
    const w = await world();
    const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 980 }, colorScheme: scheme });
    const errors = [];
    page.on('pageerror', (e) => errors.push(e.message));
    await ctx.request.delete(`${URL}/api/xbin/prefs/theme`); // the person's theme follows the system: this context's scheme
    await stub(page, w);
    const until = (fn, arg, timeout = 15000) => page.waitForFunction(fn, arg ?? null, { timeout, polling: 50 }).then(() => true, () => false);
    const noHScroll = () => page.evaluate(() => [...document.querySelectorAll('.projs-page, #pset-status, #pfeed')].every((e) => e.scrollWidth <= e.clientWidth + 1)
      && document.documentElement.scrollWidth <= window.innerWidth);
    await page.goto(`${URL}/c/apps/agent/#proj=7`);
    await page.waitForSelector('[data-tab="settings"]', { timeout: 20000 });
    await page.click('[data-tab="settings"]');

    // Status: the sandbox's settings, each on its own
    check(await until(() => document.querySelectorAll('#pset-sbx-settings .psbxs').length === 4), `${scheme}: Status shows the sandbox's four settings`);
    const words = await page.$$eval('#pset-sbx-settings .psbxs', (els) => els.map((e) => e.textContent.replace(/\s+/g, ' ').trim()));
    check(words.join('|') === 'Manager Coding sandboxes|Image Go|Size small (2 vCPU, 2 GiB RAM, 20 GiB disk)|Network internet', `${scheme}: …${words.join(' | ')}`);
    await settle(page);
    await page.$eval('#pset-status', (e) => e.scrollIntoView());
    await shot(page, `project-resandbox-status-${scheme}`, { fullPage: false });

    // Recreate sandbox…: the form, from the settings it has
    await page.click('#pset-recreate');
    check(await until(() => !!document.querySelector('#pset-resbx')), `${scheme}: Recreate sandbox… opens the form`);
    const vals = await page.evaluate(() => ['mgr', 'img', 'size', 'net'].map((k) => document.querySelector(`#pset-resbx-${k}`)?.value));
    check(vals.join(',') === 'apps/coding-sandbox,go,small,internet', `${scheme}: …from the settings the sandbox has (${vals})`);
    await page.selectOption('#pset-resbx-size', 'large');
    const lost = await page.textContent('#pset-resbx-lost');
    check(/ stays, without the project's credentials/.test(lost) && lost.includes('never pushed stays only there'), `${scheme}: …says what stays before the one Recreate`);
    await settle(page);
    await page.$eval('#pset-resbx', (e) => e.scrollIntoView({ block: 'center' }));
    await shot(page, `project-resandbox-form-${scheme}`, { fullPage: false });
    await page.click('#pset-resbx-go');
    check(await until(() => !document.querySelector('#pset-resbx')), `${scheme}: Recreate closes the form`);
    check(JSON.stringify(w.posts) === '[{"force":true,"new":{"provider":"apps/coding-sandbox","image":"go","size":"large","egress":"internet"}}]',
      `${scheme}: …one POST, the size chosen, force (${JSON.stringify(w.posts)})`);

    // a workspace that could not be made: Retry, Change settings…, the provider's words wrapped
    w.status.sandbox = { ref: '', provider: 'apps/coding-sandbox', image: 'go', size: 'large', egress: 'internet' };
    w.status.workspace = { failed: true, text: FAILED, detail: DETAIL };
    await page.click('#pset-status button:has-text("Refresh")');
    check(await until(() => !!document.querySelector('#pset-ws-failed')), `${scheme}: a workspace that could not be made is said`);
    check(!!(await page.$('#pset-ws-retry')) && !!(await page.$('#pset-ws-change')), `${scheme}: …with Retry and Change settings…`);
    await page.click('#pset-ws-failed details.pevd summary');
    check(await noHScroll(), `${scheme}: …the provider's words behind Details wrap: no horizontal scroll`);
    await settle(page);
    await page.$eval('#pset-ws-failed', (e) => e.scrollIntoView({ block: 'center' }));
    await shot(page, `project-resandbox-failed-${scheme}`, { fullPage: false });

    // the Activity tab: the same failure's Details, wrapped
    await page.click('[data-tab="events"]');
    check(await until(() => !!document.querySelector('#pfeed details.pevd')), `${scheme}: the Activity tab has the failure with Details`);
    await page.click('#pfeed details.pevd summary');
    check(await noHScroll(), `${scheme}: …its Details wrap: no horizontal scroll`);
    await settle(page);
    await shot(page, `project-resandbox-feed-${scheme}`, { fullPage: false });

    check(errors.length === 0, `${scheme}: no page errors (${errors.join(' | ')})`);
    await ctx.close();
  }
  done();
}

module.exports = { projectResandbox };
