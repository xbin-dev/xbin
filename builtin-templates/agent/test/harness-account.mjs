// harness-account.mjs — switching the sign-in of an open coding agent's
// conversation on the web (D179's switch, D361): in a person's partition,
// over the fixtures (run 21 as her own: Claude Code at rest on its default, Personal)
// and backend.mjs's routes — #hctl names the account in an element of its
// own (no "·"); its popover's Account section marks the one in use, shows a
// refused one not selectable with why, and the usage line of the account in
// use; a pick is PUT for THIS conversation (the default untouched), said,
// and — the adapter at rest stopped for it — the label and the usage line
// follow the pick; where no saved sign-in may go in (the summary's
// savedWhy) the saved ones are not selectable and why is said; a turn at
// work: nothing selectable, said.
//
//   node test/harness-account.mjs        (needs playwright + a chromium build)
import { ORIGIN, STUB, serveTile, launch, checker } from './backend.mjs';
import { harnessSeed } from './harness-fixtures.mjs';

const { ok, done } = checker();
const NOW = Date.now();
const seed = harnessSeed();
seed.signins = [
  { id: 'hs1', harness: 'claude', name: 'Personal', kind: 'setup-token', env: 'CLAUDE_CODE_OAUTH_TOKEN', isDefault: true },
  { id: 'hs2', harness: 'claude', name: 'Work', kind: 'setup-token', env: 'CLAUDE_CODE_OAUTH_TOKEN', isDefault: false },
  { id: 'hs3', harness: 'claude', name: 'Old', kind: 'api-key', env: 'ANTHROPIC_API_KEY', refusedAt: NOW - 86400000, refused: 'revoked', isDefault: false },
];
const meter = (label, pct) => ({ pools: [{ poolId: 'plan', meters: [{ meterId: 'five_hour', label, usedPercent: pct }] }] });
seed.harnessUsage = [
  { key: 'saved:hs1', harness: 'claude', source: 'saved', signin: 'hs1', account: { label: 'Claude Max' }, quota: meter('5-hour limit', 91) },
  { key: 'saved:hs2', harness: 'claude', source: 'saved', signin: 'hs2', account: { label: 'Claude Team' }, quota: meter('5-hour limit', 12) },
];
// run 21 as one of her own conversations (ids from 2^40 in a person's partition: a lower one is the shared space's, not driven here)
const MINE = 2 ** 40 + 21;
const v21 = seed.views[21];
const mine = { ...v21.run, id: MINE, rootId: MINE, harness: { ...v21.run.harness, signin: { pick: 'default', using: { id: 'hs1', name: 'Personal' } } } };
seed.views[MINE] = { ...v21, run: mine, messages: v21.messages.map((m) => ({ ...m, runId: MINE })) };
seed.runs = [mine, ...seed.runs];

const browser = await launch();
const ctx = await browser.newContext();
await serveTile(ctx);
await ctx.addInitScript(STUB, seed);
await ctx.addInitScript(() => { window.xbin.partition = 'user:alice'; }); // a person's own partition: saved sign-ins exist
const page = await ctx.newPage();
const errors = [];
page.on('pageerror', (e) => errors.push(e.message));
page.on('console', (m) => { if (m.type() === 'error') errors.push(m.text()); });
const calls = (method, re) => page.evaluate(([m, s]) => window.__calls.filter((c) => c.method === m && new RegExp(s).test(c.url))
  .map((c) => ({ url: c.url, body: c.body ? JSON.parse(c.body) : null })), [method, re]);
const text = (sel) => page.$eval(sel, (e) => e.textContent.replace(/\s+/g, ' ').trim());
const row = (v) => page.$eval(`#hctl-pop [data-signin="${v}"]`, (e) => ({ checked: e.querySelector('input').checked, disabled: e.querySelector('input').disabled,
  use: !!e.querySelector('.hacct-use'), text: e.textContent.replace(/\s+/g, ' ').trim() }));
// rehome: the conversation's summary as the backend would publish it (the stub's run and its event)
const rehome = (patch) => page.evaluate((p) => {
  const r = window.__views[p.id].run;
  r.harness = { ...r.harness, ...p.h, signin: { ...r.harness.signin, ...(p.h.signin || {}) } };
  window.__push({ type: 'harness', run: p.id, root: p.id, data: r.harness });
}, { id: MINE, h: patch });

await page.goto(`${ORIGIN}/#c=${MINE}`);
await page.waitForSelector('#hctl:not([hidden]) #hctl-acct');
ok('#hctl: the account an element of its own', (await text('#hctl-acct')) === 'using Personal' && !(await text('#hctl .hctlt')).includes('using'),
  await text('#hctl'));
ok('…whole beside a long mode label (the label gives way)', await page.$eval('#hctl-acct', (e) => e.scrollWidth <= e.clientWidth + 1));
await page.click('#hctl .hctlb');
await page.waitForSelector('#hctl-pop [data-signin="hs2"]');
let p = await row('hs1');
ok('the one in use marked (Personal: the default it started with)', p.use && !p.checked && p.text.endsWith('in use'), JSON.stringify(p));
ok('…the pick is the default', (await row('default')).checked && !(await row('default')).use);
p = await row('hs3');
ok('a refused one: shown, not selectable, why', p.disabled && p.text.includes('refused — sign in again') && !p.use, JSON.stringify(p));
ok('the usage line: Personal\'s', (await text('#hctl-usage')).includes('Claude Max') && (await text('#hctl-usage')).includes('5-hour limit 91%'), await text('#hctl-usage'));
const pop = await text('#hctl-pop');
ok('no middle dot in the Account section', !pop.slice(pop.indexOf('Account')).includes('·'), pop);

// the switch: THIS conversation's pick, said; the default untouched
await page.click('#hctl-pop [data-signin="hs2"] input');
await page.waitForFunction((id) => window.__calls.some((c) => c.method === 'PUT' && c.url.endsWith(`/runs/${id}/harness/signin`)), MINE);
const put = (await calls('PUT', `/runs/${MINE}/harness/signin$`))[0];
ok('PUT {signin: "hs2"}', put.body.signin === 'hs2', JSON.stringify(put));
await page.waitForSelector('#hctl-note');
ok('said: switched, resumed at the next message', (await text('#hctl-note')).startsWith('Switched to Work — Claude Code resumes this conversation'), await text('#hctl-note'));
ok('the default untouched', (await calls('PUT', '/prefs/harness-signins/')).length === 0);
await page.waitForFunction(() => document.getElementById('hctl-acct')?.textContent.trim() === 'Work');
ok('the adapter at rest stopped for it: #hctl names what its next start takes', true);
p = await row('hs2');
ok('…Work picked, nothing in use (nothing runs)', p.checked && !p.use && !(await row('hs1')).use, JSON.stringify(p));
await page.waitForFunction(() => document.getElementById('hctl-usage')?.textContent.includes('Claude Team'));
ok('the usage line follows the new source (never Personal\'s meters under Work\'s name)', (await text('#hctl-usage')).includes('5-hour limit 12%') &&
  !(await text('#hctl-usage')).includes('91%'), await text('#hctl-usage'));

// where no saved sign-in may go in: shown, not selectable, why
await rehome({ state: 'ready', signin: { pick: 'default', using: null, savedWhy: 'a saved sign-in goes only into a sandbox of your own that no one else uses' } });
await page.waitForSelector('#hctl-savedwhy');
ok('savedWhy said once', (await text('#hctl-savedwhy')).startsWith('No saved sign-in goes in here: a saved sign-in goes only into a sandbox of your own'));
ok('…the saved ones not selectable', (await row('hs1')).disabled && (await row('hs2')).disabled && (await row('hs2')).text.includes('not in this sandbox'));
ok('…the sandbox\'s own (in use) and the default still are', !(await row('sandbox')).disabled && (await row('sandbox')).use && !(await row('default')).disabled);

// a turn at work: nothing switches until it is over
await rehome({ state: 'working', signin: { savedWhy: '' } });
await page.waitForSelector('#hctl-acctbusy');
ok('at work: said', (await text('#hctl-acctbusy')) === 'Claude Code is at work — switch once its turn is over');
ok('…no choice selectable', (await page.$$eval('#hctl-pop input[name="hctl-acct"]', (els) => els.every((e) => e.disabled))));

ok('no page errors', errors.length === 0, errors.join(' | '));
await browser.close();
done('harness-account');
