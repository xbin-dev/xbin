// settings.mjs — the ⚙ panel's tabs (managers): Config (model tiers, the
// system prompt, limits; Save sends the whole config back), Features (a
// switch merges into the config), Skills (list, edit, save, delete), Classes (D116: edit a built-in, add one, a mixed one asks
// first, the default, delete) and MCP — the calls model/actions.js makes for
// both views.
//
//   node test/settings.mjs     (needs playwright + a chromium build)
//   SHOTS=<dir> node test/settings.mjs   also screenshots each tab
import { ORIGIN, STUB, serveTile, launch, checker } from './backend.mjs';

const { ok, done } = checker();
const seed = {
  runs: [{ id: 1, title: 'plan the quarter', status: 'idle', parentId: 0, rootId: 1, activityMs: 1000 }],
  views: { 1: { access: 'owner', run: { id: 1, title: 'plan the quarter', status: 'idle', parentId: 0, rootId: 1 },
    memory: { goal: 'ship it' }, files: [{ path: 'notes.md', bytes: 5, version: 3, mime: 'text/markdown' }] } },
  me: { kind: 'user', user: 'admin', level: 'terminal', manager: true, epochMs: 0 },
};

const browser = await launch();
const ctx = await browser.newContext({ viewport: { width: 1100, height: 760 } });
await serveTile(ctx);
await ctx.addInitScript(STUB, seed);
await ctx.addInitScript(() => {
  const S = window.__settings = {
    config: { models: { general: 'm-big' }, system: 'be brief', tokenBudget: 1000, maxIters: 5, toolTimeout: 30, subagents: true,
      approve: false, features: { recall: true }, mcp: [{ name: 'x' }] },
    skills: [{ name: 'triage', description: 'sort the inbox', content: 'step 1', updated: 1700000000 }],
  };
  const j = window.__json;
  window.__route('GET', /\/config$/, () => j(JSON.parse(JSON.stringify(S.config))));
  window.__route('PUT', /\/config$/, (m, o) => { S.config = JSON.parse(o.body); return j({ ok: 'true' }); });
  window.__route('GET', /\/models$/, () => j({ data: [{ id: 'm-big' }, { id: 'm-small' }] }));
  window.__route('GET', /\/features$/, () => j({ keys: ['recall', 'skills', 'vision'], features: S.config.features }));
  window.__route('GET', /\/skills$/, () => j(S.skills));
  window.__route('PUT', /\/skills$/, (m, o) => {
    const b = JSON.parse(o.body);
    S.skills = [...S.skills.filter((s) => s.name !== b.name), { ...b, updated: 1700000000 }];
    return j({ ok: 'true' });
  });
  window.__route('DELETE', /\/skills\/(.*)$/, (m) => { S.skills = S.skills.filter((s) => s.name !== decodeURIComponent(m[1])); return j({ ok: 'true' }); });
  window.alert = (msg) => { window.__alerted = msg; };
  window.__confirms = [];
  window.confirm = (msg) => { window.__confirms.push(msg); return window.__confirmAnswer ?? true; };
});
const page = await ctx.newPage();
const errors = [];
page.on('pageerror', (e) => errors.push(e.message));
await page.goto(`${ORIGIN}/#c=1`);
await page.waitForFunction(() => document.querySelector('#top .title')?.textContent === 'plan the quarter');
const S = () => page.evaluate(() => window.__settings);
const shot = async (name) => { if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/settings-${name}.png` }); };
// redrawn: do something that re-renders the tab, and wait until it has
const redrawn = async (fn) => {
  await page.evaluate(() => { document.querySelector('#sbd > .tabbox').firstElementChild.dataset.old = '1'; });
  await fn();
  await page.waitForFunction(() => { const e = document.querySelector('#sbd > .tabbox')?.firstElementChild; return e && !e.dataset.old && !e.classList.contains('empty'); });
};
const tab = async (name, sel) => {
  await page.click(`#tabs .tab[data-tab="${name}"]`);
  await page.waitForSelector(sel);
};

// Config: the tiers list llm-gw's models; Save sends the whole config back
await page.click('#gear');
await page.waitForSelector('#cf-save');
ok('config: the tiers offer the listed models', (await page.$$eval('#cf-general option', (os) => os.map((o) => o.textContent))).join('|') === "— the provider's default —|m-big|m-small");
ok('config: the current tier is chosen', (await page.$eval('#cf-general', (s) => s.value)) === 'm-big');
await shot('config');
ok('config: summarising a conversation that has rested is off unless set (D317), in the words of the workspace agent\'s preference (D327)',
  (await page.$eval('#cf-idle', (i) => [i.value, i.placeholder, i.labels[0]?.textContent].join('|'))) === '|never|Summarise after it has rested');
await page.selectOption('#cf-code', 'm-small');
await page.fill('#cf-system', 'be very brief');
await page.fill('#cf-idle', ' 6h ');
await page.click('#cf-save');
await page.waitForFunction(() => document.getElementById('cf-msg')?.textContent === 'saved');
let s = await S();
ok('config: Save sends the whole config, untouched parts included', s.config.models.code === 'm-small' && s.config.system === 'be very brief' &&
  s.config.features.recall === true && s.config.mcp.length === 1 && s.config.subagents === true && s.config.idleCompactAfter === '6h', JSON.stringify(s.config));

// Features: a switch merges into the config
await tab('features', '[data-f="vision"]');
await shot('features');
ok('features: the switches say what is on', await page.$eval('[data-f="recall"]', (c) => c.checked) && !(await page.$eval('[data-f="vision"]', (c) => c.checked)));
await page.click('[data-f="vision"]');
await page.waitForFunction(() => window.__settings.config.features.vision === true);
s = await S();
ok('settings: nothing of one conversation in them (D413)', !(await page.$$eval('#tabs .tab[data-tab]', (bs) => bs.map((b) => b.dataset.tab))).some((t) => ['memory', 'files'].includes(t)));
ok('features: one switch merges, the rest stays', s.config.features.recall === true && s.config.system === 'be very brief', JSON.stringify(s.config));

// Skills: list, new, save, delete
await tab('skills', '#sk-save');
await shot('skills');
ok('skills: the library is listed', (await page.textContent('#sbd')).includes('sort the inbox'));
await page.fill('#sk-name', 'weekly');
await page.fill('#sk-desc', 'the weekly report');
await page.fill('#sk-content', 'gather, write, send');
await redrawn(() => page.click('#sk-save'));
ok('skills: saved', (await S()).skills.some((k) => k.name === 'weekly') && (await page.$$('[data-skdel]')).length === 2);
await page.click('[data-skdel="0"]');
await page.waitForFunction(() => !window.__settings.skills.some((k) => k.name === 'triage'));
ok('skills: saved and deleted', (await S()).skills.map((k) => k.name).join() === 'weekly');

// Classes (D116): the built-ins; editing one saves only it (the others stay
// at their defaults); a new one that mixes internal reach with egress asks
// first; the default for new chats; delete.
const puts = () => page.evaluate(() => window.__calls.filter((c) => c.method === 'PUT' && /\/classes$/.test(c.url)).map((c) => JSON.parse(c.body)));
const rowIds = () => page.$$eval('.clsrow', (els) => els.map((e) => e.dataset.cls).join());
await tab('classes', '.clsrow');
await shot('classes');
ok('classes: the built-ins are listed', (await rowIds()) === 'internal,web,coding', await rowIds());
ok('classes: a built-in at its default has nothing to reset', !(await page.$('.clsrow [data-del]')));
await page.click('[data-edit="web"]');
await page.waitForSelector('#clf-save');
ok('classes: an existing class keeps its id', await page.$eval('#clf-id', (e) => e.disabled && e.value === 'web'));
ok('classes: its toolsets are checked', (await page.$$eval('[data-ts]', (els) => els.filter((e) => e.checked).map((e) => e.dataset.ts).join())) ===
  'files,repl,web,subagents,schedule,threads,skills');
await page.fill('#clf-desc', 'the open web');
await page.click('#clf-save');
await page.waitForFunction(() => document.getElementById('cl-msg')?.textContent === 'saved');
let p = (await puts()).pop();
ok('classes: saving a built-in sends it alone', p.classes.length === 1 && p.classes[0].id === 'web' && p.classes[0].description === 'the open web' &&
  p.default === 'internal' && !p.confirmMixed && !('mcp' in p.classes[0]), JSON.stringify(p));
ok('classes: …which can now be reset', await page.$eval('[data-del="web"]', (e) => e.textContent === 'Reset to default'));
// a new class: a bad id is refused here
await page.click('#cl-new');
await page.fill('#clf-id', 'Bridge');
await page.click('#clf-save');
ok('classes: a bad id is said, not sent', (await page.textContent('.clsform .err')).startsWith('The id is a–z') && (await puts()).length === 1);
await page.fill('#clf-id', 'bridge');
await page.fill('#clf-name', 'Bridge');
await page.fill('#clf-icon', '🌉');
await page.check('[data-ts="internal"]');
await page.check('[data-ts="web"]');
ok('classes: a mixed class warns in the form', (await page.textContent('.clsmixed')).includes('can move internal data out'));
await shot('classes-form');
ok('classes: internal reach offers the MCP servers', !!(await page.$('#clf-mcpMode')));
await page.evaluate(() => { window.__confirmAnswer = false; });
await page.click('#clf-save');
ok('classes: a declined confirmation saves nothing', (await puts()).length === 1 && (await page.evaluate(() => window.__confirms.pop())).startsWith('Save “Bridge”? It can move internal data out'));
await page.evaluate(() => { window.__confirmAnswer = true; });
await page.click('#clf-save');
await page.waitForFunction(() => [...document.querySelectorAll('.clsrow')].some((e) => e.dataset.cls === 'bridge'));
p = (await puts()).pop();
ok('classes: a confirmed mixed class is sent confirmed, after the stored ones', p.confirmMixed === true && p.classes.map((c) => c.id).join() === 'web,bridge' &&
  p.classes[1].mcp === 'all' && p.classes[1].icon === '🌉', JSON.stringify(p));
ok('classes: the list says it can move internal data out', (await page.textContent('.clsrow[data-cls="bridge"]')).includes('can move internal data out')
  && !!(await page.$('.clsrow[data-cls="bridge"] .clswarn bx-icon[name="warning"]')));
await shot('classes-mixed');
// the default, then deleting it
await page.selectOption('#cl-default', 'bridge');
await page.waitForFunction(() => window.__classes.default === 'bridge');
p = (await puts()).pop();
ok('classes: the default is saved (the stored mixed one rides along confirmed)', p.default === 'bridge' && p.confirmMixed === true, JSON.stringify(p));
await page.click('[data-del="bridge"]');
await page.waitForFunction(() => !window.__classes.classes.some((c) => c.id === 'bridge'));
p = (await puts()).pop();
ok('classes: delete sends the rest, and a deleted default hands over', p.classes.map((c) => c.id).join() === 'web' && p.default === '', JSON.stringify(p));
ok('classes: delete asked first', (await page.evaluate(() => window.__confirms.pop())).startsWith('Delete the Bridge class?'));

await tab('mcp', '.sec h4');
ok('mcp: says none are bound', (await page.textContent('#sbd')).includes('No MCP servers bound'));

// A tab whose loads land late does not draw over the tab opened after it: Config waits for its
// config while Features is opened and drawn; then the config arrives.
await page.evaluate(() => {
  window.__holdConfig = new Promise((r) => { window.__releaseConfig = r; });
  window.__route('GET', /\/config$/, async () => { await window.__holdConfig; return window.__json(JSON.parse(JSON.stringify(window.__settings.config))); });
});
await page.click('#tabs .tab[data-tab="config"]');
const asked = await page.evaluate(() => window.__calls.filter((c) => c.method === 'GET' && /\/config$/.test(c.url)).length);
await page.waitForFunction((n) => window.__calls.filter((c) => c.method === 'GET' && /\/config$/.test(c.url)).length > n - 1, asked);
await tab('features', '.sec h4');
const before = await page.textContent('#sbd');
await page.evaluate(() => window.__releaseConfig());
await page.waitForTimeout(300); // (a negative: nothing may change)
const after = await page.textContent('#sbd');
ok('a tab that finishes loading late leaves the tab opened after it alone', before.includes('Features') && after === before && !after.includes('Model tiers'), after.slice(0, 120));
await page.evaluate(() => { window.__holdConfig = Promise.resolve(); });
ok('no page errors', errors.length === 0, errors.join('; '));
ok('nothing alerted', !(await page.evaluate(() => window.__alerted)), await page.evaluate(() => window.__alerted));
await browser.close();
done('settings');
