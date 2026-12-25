// settings-dialog.mjs — the agent's settings (settings.js, D413): a dialog
// over a conversation at work, which goes on streaming behind it and is
// where it was afterwards; closed by Esc, × and a click beside it; the brake
// in its head; the pages by their icons; every change saved as it is made,
// alone, whatever another window did meanwhile (the calls held and let go in
// a forced order); a class's and a skill's form, kept until saved; nothing
// that explains itself in the open; a phone's list and page.
//
//   node test/settings-dialog.mjs          (needs playwright + a chromium build)
//   SHOTS=<dir> node test/settings-dialog.mjs   also screenshots each page, in xbind's own theme
import { readFileSync } from 'node:fs';
import { ORIGIN, STUB, serveTile, launch, checker } from './backend.mjs';
import { seed, SETTINGS, realTheme } from './settings-seed.mjs';

const { ok, done } = checker();
const browser = await launch();
const errors = [];

async function open(size, scheme = 'dark') {
  const ctx = await browser.newContext({ viewport: size, colorScheme: scheme });
  await serveTile(ctx, { realMarked: true });
  if (process.env.SHOTS) await realTheme(ctx);
  await ctx.addInitScript(STUB, seed());
  await ctx.addInitScript(SETTINGS);
  const page = await ctx.newPage();
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto(`${ORIGIN}/#c=1`);
  await page.waitForFunction(() => !document.getElementById('gear').hidden && document.getElementById('timeline').textContent.includes('Line 40'));
  return { ctx, page };
}
const text = (page, sel) => page.textContent(sel).then((t) => (t || '').replace(/\s+/g, ' ').trim());
const isOpen = (page) => page.$eval('#setdlg', (d) => d.open);
const drawn = (page, id) => page.waitForFunction((p) => { const b = document.querySelector('#setdlg .spage'); return b?.dataset.page === p && !b.querySelector('.sgrey'); }, id);
const to = async (page, id) => { await page.click(`#setdlg nav [data-page="${id}"]`); await drawn(page, id); };
const patches = (page) => page.evaluate(() => window.__calls.filter((c) => c.method === 'PATCH' && /\/config$/.test(c.url)).map((c) => JSON.parse(c.body)));
// a change of key went out and was answered (its mark says "saved" for two seconds only: looked at once, below)
const saved = (page, key) => page.waitForFunction((k) => {
  const has = (o, path) => path.split('.').reduce((v, x) => (v == null ? undefined : v[x]), o) !== undefined;
  const f = document.querySelector(`#setdlg [data-key="${k}"]`);
  return window.__calls.some((c) => c.method === 'PATCH' && has(JSON.parse(c.body), k)) && f && !f.querySelector('.sfm.saving');
}, key);
const cfg = (page) => page.evaluate(() => window.__settings.config);

const { ctx, page } = await open({ width: 1200, height: 800 });
const shot = async (name, p = page) => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/${name}.png` }); };

// --- over the conversation ------------------------------------------------------------
const scroll = (v) => page.$eval('#timeline', (t, y) => { if (y != null) t.scrollTop = y; return t.scrollTop; }, v ?? null);
await scroll(120);
await page.waitForTimeout(100); // (the window's own scroll handling)
const before = await scroll();
// the config the last thing to come: what else the page reads (the models, the rule for their names) waits for it
await page.evaluate(() => { window.__hold = true; });
await page.click('#gear');
await page.waitForFunction(() => window.__waiting.length === 1 && window.__calls.filter((c) => /\/models$/.test(c.url)).length > 1);
await page.evaluate(() => import('/vendor/chat/model-name.js').then(() => new Promise((r) => { setTimeout(r); })));
ok('until the config is here the page is grey', !!(await page.$('#setdlg .sgrey')) && errors.length === 0, errors.join(' | '));
await page.evaluate(() => { window.__hold = false; window.__release(); });
await drawn(page, 'models');
ok('the gear opens a modal dialog over the page', await page.$eval('#setdlg', (d) => d.open && d.matches(':modal')));
ok('the conversation is still drawn behind it', await page.isVisible('#timeline') && (await page.textContent('#top .title')).trim() === 'Reconcile the March export');
await page.evaluate(() => window.__push({ type: 'text', run: 1, root: 1, data: { text: 'The March export balances' } }));
await page.waitForFunction(() => document.getElementById('timeline').textContent.includes('The March export balances'));
ok('…and goes on streaming', await isOpen(page));
await page.keyboard.press('Escape');
ok('Esc closes it', !(await isOpen(page)));
ok('the conversation is where it was', Math.abs((await scroll()) - before) <= 1 && before > 50, `${before} → ${await scroll()}`);
ok('the focus is back on the gear', (await page.evaluate(() => document.activeElement?.id)) === 'gear');
await page.click('#gear');
await page.click('#set-close');
ok('× closes it', !(await isOpen(page)));
await page.click('#gear');
await drawn(page, 'models');
await page.mouse.click(10, 400);
ok('a click beside it closes it', !(await isOpen(page)));
ok('…and does nothing to what lies under it', (await page.textContent('#top .title')).trim() === 'Reconcile the March export');

// --- the list -------------------------------------------------------------------------
await page.click('#gear');
await drawn(page, 'models');
const nav = await page.$$eval('#setdlg nav [data-page]', (bs) => bs.map((b) => [b.dataset.page, b.querySelector('.t').textContent, !!b.querySelector('bx-icon')?.shadowRoot?.querySelector('svg') || !!b.querySelector('bx-icon svg')]));
ok('the pages', nav.map((n) => n[1]).join('|') === 'Models|Instructions|Limits|Features|Classes|Coding agents|Skills|MCP', JSON.stringify(nav));
ok('…each with a drawn icon', nav.every((n) => n[2]), JSON.stringify(nav));
ok('nothing of a conversation among them', !nav.some((n) => /memory|files/i.test(n[1])));

// --- the brake ------------------------------------------------------------------------
await page.evaluate(() => {
  window.__halts = [];
  window.__route('PUT', /\/halt$/, (m, o) => { const b = JSON.parse(o.body); window.__halts.push(b.on); return window.__json(b); });
});
ok('something runs: the brake is in the dialog’s head', (await text(page, '#set-halt')) === 'Stop all');
await page.click('#set-halt');
await page.waitForFunction(() => document.querySelector('#setdlg .shalted'));
ok('one click stops every run; the dialog stays', (await page.evaluate(() => window.__halts.join())) === 'true' && await isOpen(page) && (await text(page, '#set-halt')) === 'Resume');
await page.click('#set-halt');
await page.waitForFunction(() => !document.querySelector('#setdlg .shalted'));
ok('…and the next lets them go on', (await page.evaluate(() => window.__halts.join())) === 'true,false');

// --- Models ---------------------------------------------------------------------------
const opts = await page.$$eval('#sf-models-general option', (os) => os.map((o) => `${o.parentNode.label || ''}:${o.textContent}`));
ok('models by their short names, by provider', opts.join('|') === ':Default (deepseek-v4.1-flash)|llm-gw:deepseek-v4.1-flash|llm-gw:kimi-k3|llm-gw:qwen3.5-vl-32b|openrouter:gpt-5.4-mini|openrouter:gemini-3-flash', opts.join('|'));
ok('the whole reference is in the tip', (await page.getAttribute('#sf-models-code', 'data-tip')) === 'apps/llm-gw | house/moonshot/kimi-k3-0902');
const prov = await page.$$eval('[data-provider]', (els) => els.map((e) => [e.dataset.provider, e.dataset.ok, e.querySelector('bx-icon').getAttribute('name'), e.querySelector('.err:not(bx-icon)')?.textContent || '']));
ok('a provider’s state is a mark, and why one failed', JSON.stringify(prov) === JSON.stringify([['apps/llm-gw', '1', 'ok', ''], ['apps/openrouter', '0', 'error', '401 from openrouter.ai: the key was refused']]), JSON.stringify(prov));
await page.selectOption('#sf-models-general', 'apps/openrouter|openai/gpt-5.4-mini');
await page.waitForSelector('[data-key="models.general"] .sfm.saved');
ok('a pick is saved at once, alone', JSON.stringify(await patches(page)) === JSON.stringify([{ models: { general: 'apps/openrouter|openai/gpt-5.4-mini' } }]), JSON.stringify(await patches(page)));
ok('…the rest of the config stays', (await cfg(page)).models.code === 'apps/llm-gw|house/moonshot/kimi-k3-0902' && (await cfg(page)).mcp.length === 1);
await page.waitForFunction(() => !document.querySelector('#setdlg .sfm.saved'));
ok('its mark goes again', true);
ok('there is no Save on it', !(await page.$$eval('#setdlg button', (bs) => bs.some((b) => /save/i.test(b.textContent)))));
await shot('models');

// --- Limits ---------------------------------------------------------------------------
await to(page, 'limits');
ok('a limit shows its default in grey', (await page.$eval('#sf-maxTurnSteps', (i) => `${i.value}|${i.placeholder}`)) === '|96' && (await page.getAttribute('#sf-tokenBudget', 'placeholder')) === 'auto'
  && (await page.getAttribute('#sf-workflowWarnTokens', 'placeholder')) === '3,000,000'
  && (await page.getAttribute('#sf-maxWorkflowTokens', 'placeholder')) === 'no limit');
ok('summarising a conversation that has rested is off unless set (D317)', (await page.$eval('#sf-idleCompactAfter', (i) => `${i.value}|${i.placeholder}|${i.labels[0].textContent}`)) === '|never|Summarise after it has rested');
// (a tooltips.js of its own, from before xbind's /vendor/chat/tip.js drew them, puts a tip under any modal dialog)
if (readFileSync(new URL('../tooltips.js', import.meta.url), 'utf8').includes('/vendor/chat/tip.js')) {
  await page.hover('[data-key="tokenBudget"] label');
  await page.waitForFunction(() => { const t = document.getElementById('bx-tip'); return t && !t.hidden; });
  ok('a label rested on: its tip, over the dialog', await page.$eval('#bx-tip', (t) => t.closest('dialog')?.id === 'setdlg' && t.textContent.includes('60% of the model’s context window')));
  await page.mouse.move(5, 5);
} else console.log('note  tips over the dialog not looked at: this tooltips.js is not on /vendor/chat/tip.js');
await page.fill('#sf-maxDepth', '5');
ok('nothing is sent while it is typed', (await patches(page)).length === 1);
await page.keyboard.press('Enter');
await saved(page, 'maxDepth');
await page.fill('#sf-maxWorkflowTokens', '5,000,000');
await page.keyboard.press('Tab');
await saved(page, 'maxWorkflowTokens');
ok('a number is saved on Enter, or when it is left', JSON.stringify((await patches(page)).slice(1)) === JSON.stringify([{ maxDepth: 5 }, { maxWorkflowTokens: 5000000 }]), JSON.stringify(await patches(page)));
await page.fill('#sf-maxSpawnPerTurn', '99');
await page.keyboard.press('Tab');
ok('one out of range says so at the field, and is not sent', (await text(page, '[data-key="maxSpawnPerTurn"] .sferr')) === '1 to 32' && (await page.inputValue('#sf-maxSpawnPerTurn')) === '99' && (await patches(page)).length === 3);
await page.fill('#sf-idleCompactAfter', 'soon');
await page.keyboard.press('Tab');
await page.waitForSelector('[data-key="idleCompactAfter"] .sferr');
ok('the backend’s refusal is said there too, what was typed stays', (await text(page, '[data-key="idleCompactAfter"] .sferr')).startsWith('a duration from a minute to a year') && (await page.inputValue('#sf-idleCompactAfter')) === 'soon');
ok('…and the list marks the page', !!(await page.$('#setdlg nav [data-page="limits"] .nm-err')));
await shot('limits');
await page.fill('#sf-idleCompactAfter', ' 6h ');
await page.keyboard.press('Tab');
await saved(page, 'idleCompactAfter');
await page.fill('#sf-maxSpawnPerTurn', '');
await page.keyboard.press('Tab');
await page.waitForFunction(() => !document.querySelector('#setdlg .sferr'));
ok('put right: saved, as it is stored', (await page.inputValue('#sf-idleCompactAfter')) === '6h' && (await cfg(page)).idleCompactAfter === '6h' && !(await page.$('#setdlg nav .nm-err')));
await page.fill('#sf-toolTimeout', '55');
await page.keyboard.press('Escape');
ok('Esc takes back what was typed first', await isOpen(page) && (await page.inputValue('#sf-toolTimeout')) === '');
await page.keyboard.press('Escape');
ok('…then closes, nothing sent', !(await isOpen(page)) && !(await patches(page)).some((p) => 'toolTimeout' in p));

// --- the save race: two quick changes, and another window between them ------------------
await page.click('#gear');
await drawn(page, 'limits');
ok('the gear opens the page that was open last', true);
await to(page, 'features');
await page.evaluate(() => { window.__hold = true; });
const nth = (n) => page.waitForFunction((k) => window.__waiting.length === k, n);
await page.click('#sf-features-judge');
await page.click('#sf-approve');
await nth(1);
await page.waitForTimeout(100); // (a negative: the second must not have gone out)
ok('two quick changes: one call at a time', await page.evaluate(() => window.__waiting.length === 1 && window.__waiting[0].what === 'PATCH {"features":{"judge":true}}'));
ok('…both shown as picked, on their way', await page.$eval('#sf-features-judge', (i) => i.checked) && await page.$eval('#sf-approve', (i) => i.checked) && (await page.$$('#setdlg .sfm.saving')).length === 2);
await page.evaluate(() => { window.__settings.config.features.docs = false; window.__settings.config.models.vlm = 'theirs'; window.__release(); }); // another window's, stored since this one read
await nth(1);
await page.evaluate(() => { window.__hold = false; window.__release(); });
await saved(page, 'approve');
let c = await cfg(page);
ok('none undoes another’s', c.features.judge === true && c.approve === true && c.features.docs === false && c.models.vlm === 'theirs' && c.maxDepth === 5, JSON.stringify(c));
ok('…and the other window’s shows', !(await page.$eval('#sf-features-docs', (i) => i.checked)));
await page.click('#sf-subagents');
await saved(page, 'subagents');
ok('what needs Subagents is off with it, and keeps its own setting', await page.$eval('#sf-features-forks', (i) => i.disabled && i.checked));
await page.click('#sf-subagents');
await shot('features');

// --- Instructions ---------------------------------------------------------------------
await to(page, 'instructions');
const first = await page.inputValue('#sf-system');
ok('nothing to undo yet', await page.isDisabled('#system-undo'));
await page.fill('#sf-system', 'Be very brief.');
await page.click('#setdlg h2');
await page.waitForFunction(() => window.__settings.config.system === 'Be very brief.');
await page.waitForFunction(() => !document.getElementById('system-undo').disabled);
await shot('instructions');
await page.click('#system-undo');
await page.waitForFunction(() => document.getElementById('system-undo').disabled);
ok('Undo: the text as it was before the save', (await page.inputValue('#sf-system')) === first && (await cfg(page)).system === first);
await page.fill('#sf-system', 'Typed, and closed beside it.');
await page.mouse.click(10, 400);
await page.waitForFunction(() => window.__settings.config.system === 'Typed, and closed beside it.');
ok('a text being typed when it is closed is saved, as when it is left', !(await isOpen(page)));

// --- Classes --------------------------------------------------------------------------
await page.evaluate(() => { window.__classes = { classes: [], default: '' }; });
await page.click('#gear');
await to(page, 'classes');
const puts = () => page.evaluate(() => window.__calls.filter((x) => x.method === 'PUT' && /\/classes$/.test(x.url)).map((x) => JSON.parse(x.body)));
const rowIds = () => page.$$eval('.clsrow', (els) => els.map((e) => e.dataset.cls).join());
const stored = (id) => page.waitForFunction((i) => window.__classes.classes.some((x) => x.id === i), id);
ok('classes: the built-ins, nothing to reset', (await rowIds()) === 'internal,web,coding' && !(await page.$('.clsrow [data-del]')), await rowIds());
ok('…their tools by name', (await text(page, '.clsrow[data-cls="web"] .tools')) === 'Files, JavaScript, Web, Subagents, Schedules, Threads, Skills');
await page.click('[data-edit="web"]');
ok('an existing class keeps its id', await page.$eval('#clf-id', (e) => e.disabled && e.value === 'web'));
await page.fill('#clf-description', 'the open web');
await page.mouse.click(10, 400);
await page.click('#gear');
await drawn(page, 'classes');
ok('a form that wasn’t saved is still there when the settings open again', (await page.inputValue('#clf-description')) === 'the open web' && !!(await page.$('#setdlg nav [data-page="classes"] bx-icon[name="pencil"]')));
// another window adds a class meanwhile
await page.evaluate(() => { window.__classes.classes.push({ id: 'theirs', name: 'Theirs', toolsets: ['files'], who: 'everyone' }); });
await page.click('#clf-save');
await stored('web');
let p = (await puts()).pop();
ok('saving sends it beside what is stored now, another window’s class too', p.classes.map((x) => x.id).join() === 'theirs,web' || p.classes.map((x) => x.id).join() === 'web,theirs', JSON.stringify(p));
await page.waitForSelector('.clsrow[data-cls="web"] .sfm.saved');
ok('…marked where it was made; it can be reset now', (await text(page, '[data-del="web"]')) === 'Reset');
await page.click('#cl-new');
await page.fill('#clf-id', 'Bridge');
await page.click('#clf-save');
const sent = (await puts()).length;
ok('a bad id is said, not sent', (await text(page, '#clf-err')).startsWith('An id is a–z') && sent === 1);
await page.fill('#clf-id', 'bridge');
await page.fill('#clf-name', 'Bridge');
await page.fill('#clf-icon', '🌉');
await page.check('[data-ts="internal"]');
ok('no warning yet', !(await page.$('.clsmixed')));
await page.check('[data-ts="web"]');
ok('internal data and a way out: said in the open', (await text(page, '.clsmixed')) === 'This class can move internal data out.');
await shot('class');
await page.evaluate(() => { window.__confirmAnswer = false; });
await page.click('#clf-save');
ok('declined: nothing is saved', (await puts()).length === sent && (await page.evaluate(() => window.__confirms.pop())).startsWith('Save “Bridge”? It can move internal data out'));
await page.evaluate(() => { window.__confirmAnswer = true; });
await page.click('#clf-save');
await page.waitForSelector('.clsrow[data-cls="bridge"]');
p = (await puts()).pop();
ok('confirmed: sent so', p.confirmMixed === true && p.classes.find((x) => x.id === 'bridge').mcp === 'all' && p.classes.find((x) => x.id === 'bridge').icon === '🌉', JSON.stringify(p));
ok('the list says it can move internal data out', (await text(page, '.clsrow[data-cls="bridge"] .clswarn')) === 'can move internal data out');
await page.selectOption('#cl-default', 'bridge');
await page.waitForFunction(() => window.__classes.default === 'bridge');
ok('the default for new chats is saved as it is picked (the mixed one rides along confirmed)', (await puts()).pop().confirmMixed === true);
await shot('classes');
await page.click('[data-del="bridge"]');
await page.waitForFunction(() => !window.__classes.classes.some((x) => x.id === 'bridge'));
ok('Delete asks first, and a deleted default hands over', (await page.evaluate(() => window.__confirms.pop())).startsWith('Delete the Bridge class?') && (await puts()).pop().default === '');

// --- Skills ---------------------------------------------------------------------------
await to(page, 'skills');
ok('skills: the library, a line each', (await page.$$eval('[data-skill]', (els) => els.map((e) => e.dataset.skill).join())) === 'weekly-report,triage-invoices');
await shot('skills');
await page.click('#sk-new');
await page.click('#sk-save');
ok('one without a name isn’t sent', (await text(page, '#sk-err')) === 'It needs a name.');
await page.fill('#sk-name', 'month-end');
await page.fill('#sk-desc', 'closes the month');
await page.fill('#sk-content', 'gather, check, close');
await to(page, 'models');
ok('its form waits while another page is open', !!(await page.$('#setdlg nav [data-page="skills"] bx-icon[name="pencil"]')));
await to(page, 'skills');
await page.click('#sk-save');
await page.waitForSelector('[data-skill="month-end"]');
ok('saved', (await page.evaluate(() => window.__settings.skills.find((s) => s.name === 'month-end').content)) === 'gather, check, close');
await page.click('[data-skdel="month-end"]');
await page.waitForFunction(() => !document.querySelector('[data-skill="month-end"]'));
ok('Delete asks first', (await page.evaluate(() => window.__confirms.pop())) === 'Delete skill "month-end"?');

// --- a page whose reads land late leaves the one opened after it alone --------------------
await to(page, 'mcp');
await page.evaluate(() => { window.__route('GET', /\/skills$/, () => new Promise((r) => { window.__lateSkills = () => r(window.__json([])); })); });
await page.click('#setdlg nav [data-page="skills"]');
await page.waitForFunction(() => !!window.__lateSkills);
ok('a page being read is drawn in grey', !!(await page.$('#setdlg .sgrey')));
await to(page, 'mcp');
const mcp = await text(page, '#setdlg main');
await page.evaluate(() => window.__lateSkills());
await page.waitForTimeout(150); // (a negative: nothing may change)
ok('a late page doesn’t draw over the one opened after it', mcp.includes('apps/ledger-mcp') && (await text(page, '#setdlg main')) === mcp, mcp);
await page.evaluate(() => { window.__route('GET', /\/skills$/, () => window.__json({ error: 'the store is away' }, 500)); });
await page.click('#setdlg nav [data-page="skills"]');
await page.waitForSelector('#setdlg [data-retry]');
ok('a page that can’t be read says why, with Retry', (await text(page, '#setdlg .sfail .err')) === 'the store is away');
await page.evaluate(() => { window.__route('GET', /\/skills$/, () => window.__json(window.__settings.skills)); });
await page.click('#setdlg [data-retry]');
await page.waitForSelector('[data-skill="weekly-report"]');

// --- nothing explains itself in the open (D414) ------------------------------------------
// (Show Pretty's title is pretty-open.js's, the same on every page.) What may be a sentence: a state, an error, what a class can do, an empty list, somebody's own words
const MAY = ['.err', '.sferr', '[role="alert"]', '.clsmixed', '.snone', 'textarea', 'option', '.srow .grow', '.hrow .hfact', '.hrow .sst'];
async function wordy(id) {
  return page.evaluate(([may, where]) => {
    const out = [], dlg = document.getElementById('setdlg');
    const seen = (e) => e.checkVisibility() && !may.some((s) => e.closest(s));
    for (const e of dlg.querySelectorAll('*')) {
      const own = [...e.childNodes].filter((n) => n.nodeType === 3).map((n) => n.textContent).join(' ').replace(/\s+/g, ' ').trim();
      if (own && seen(e) && (own.split(' ').length > 6 || /[.!?]$/.test(own))) out.push(`${where}: “${own}”`);
      if (/[·]/.test(own)) out.push(`${where}: a middle dot in “${own}”`);
      if (e.title && !('pretty' in e.dataset)) out.push(`${where}: a title on ${e.localName}#${e.id}`);
      if (e.placeholder && e.placeholder.split(' ').length > 6) out.push(`${where}: a sentence as placeholder: ${e.placeholder}`);
      if (e.dataset.tip && (e.dataset.tip.match(/[.?!](\s|$)/g) || []).length > 2) out.push(`${where}: a tip of more than two sentences: ${e.dataset.tip}`);
      if (e.localName === 'button' && !e.textContent.trim() && !(e.getAttribute('aria-label') && (e.dataset.tip || e.id === 'set-back'))) out.push(`${where}: an icon button without its action: ${e.outerHTML.slice(0, 90)}`);
      if (e.matches('input, select, textarea') && !e.labels?.length && !e.getAttribute('aria-label')) out.push(`${where}: a control without a label: ${e.id || e.name}`);
    }
    return out;
  }, [MAY, id]);
}
const said = [];
for (const [id] of nav) {
  await to(page, id);
  said.push(...await wordy(id));
  if (id === 'classes') { await page.click('[data-edit="coding"]'); said.push(...await wordy('a class')); await page.click('#clf-cancel'); }
  if (id === 'skills') { await page.click('#sk-new'); said.push(...await wordy('a skill')); await page.click('#sk-cancel'); }
  if (id === 'harnesses') await shot('coding-agents');
  if (id === 'mcp') await shot('mcp');
}
ok('labels, values, states, errors and actions, and nothing that explains', said.length === 0, said.join('\n'));
// each page in a narrow tile's dialog: nothing past its edge
await page.setViewportSize({ width: 700, height: 640 });
const wide = [];
for (const [id] of nav) {
  await to(page, id);
  if (!(await page.$eval('#setdlg .spbody', (m) => m.scrollWidth <= m.clientWidth))) wide.push(id);
}
await page.setViewportSize({ width: 1200, height: 800 });
ok('fits: no page scrolls sideways', !wide.length && await page.$eval('#setdlg main', (m) => m.scrollWidth <= m.clientWidth), wide.join());

// --- home's MCP button, where no server is bound -------------------------------------------
await page.click('#set-close');
await page.evaluate(() => { window.xbin.iface = () => null; });
await page.click('#home');
await page.click('.nomcp');
await drawn(page, 'mcp');
ok('home’s button opens the MCP page', await isOpen(page) && (await page.$eval('#setdlg nav [aria-current]', (b) => b.dataset.page)) === 'mcp');

// --- a link opened behind it ------------------------------------------------------------
await page.evaluate(() => { location.hash = '#c=2'; });
await page.waitForFunction(() => !document.getElementById('setdlg').open);
ok('a conversation opened behind it: the settings go', (await page.textContent('#top .title')).trim() === 'Weekly report');
await ctx.close();

// --- a phone --------------------------------------------------------------------------------
{
  const { ctx: c2, page: ph } = await open({ width: 390, height: 780 }, 'light');
  await ph.click('.navbtn');
  await ph.click('#gear');
  const full = await ph.$eval('#setdlg', (d) => { const r = d.getBoundingClientRect(); return [r.left, r.top, r.width, r.height].join(); });
  ok('a phone: full screen, the list first', full === '0,0,390,780' && await ph.isVisible('#setdlg nav') && !(await ph.isVisible('#setdlg main')), full);
  await shot('phone-list', ph);
  await ph.click('#setdlg nav [data-page="limits"]');
  await drawn(ph, 'limits');
  ok('…then the page, with a way back', !(await ph.isVisible('#setdlg nav')) && (await text(ph, '#setdlg h1')) === 'Limits' && await ph.isVisible('#set-back') && await ph.isVisible('#set-halt'));
  ok('…which fits', await ph.$eval('#setdlg main', (m) => m.scrollWidth <= m.clientWidth) && await ph.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  await shot('phone-limits', ph);
  await ph.click('#set-back');
  ok('Back is the list', await ph.isVisible('#setdlg nav [data-page="mcp"]') && !(await ph.isVisible('#set-back')));
  for (const id of ['classes', 'harnesses', 'mcp']) {
    await ph.click(`#setdlg nav [data-page="${id}"]`);
    await drawn(ph, id);
    ok(`${id} fits a phone`, await ph.$eval('#setdlg .spbody', (m) => m.scrollWidth <= m.clientWidth));
    await shot(`phone-${id}`, ph);
    await ph.click('#set-back');
  }
  await ph.click('#set-close');
  ok('× closes it', !(await isOpen(ph)));
  await c2.close();
}

ok('no page errors', errors.length === 0, errors.join(' | '));
await browser.close();
done('settings-dialog');
