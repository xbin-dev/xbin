// hack/ui-harness/passes/planpicture.js — a plan's lines as elements (D471):
// web/agent-plan-picture.js and agent-plan-draw.js in the review
// (bx-agent-changes.js), on a faked delegation. A long plan: its contents at
// the top, a row for each tile, each entry showing its line; every line a
// verb, tiles and targets as elements of their own, with what each is on
// hover; a fact once — xbind's sentence, a warning it says in
// few words and a restart are not written out beside the picture; a warning
// this page doesn't know, whole; a state it can't draw, both sides. Checked
// wide and at 390 px, in both themes (pictures: out/plan-picture-*.png).
const { URL, login, shot, checker, log, THEME } = require('../lib');
const { fakeDelegation } = require('./agentchrome.js');
const DLG = 'bx-agent-changes';
const KEY = 'plan-picture';
const own = (o) => ({ args: {}, ...o });

const items = [
  own({ n: 1, kind: 'tile.create', args: { template: 'starter', path: 'apps/dice' }, line: 'Create the tile apps/dice from the template Starter (starter) — yours', before: { tile: null }, after: { tile: 'apps/dice', owner: 'user:admin' },
    beforeText: 'nothing at apps/dice', afterText: 'a new tile, yours', why: 'The tool the assistant calls.' }),
  own({ n: 2, kind: 'tile.create', args: { template: 'agent', path: 'apps/assistant' }, line: 'Create the tile apps/assistant from the template AI Agent (agent) — yours', before: { tile: null }, after: { tile: 'apps/assistant', owner: 'user:admin' },
    beforeText: 'nothing at apps/assistant', afterText: 'a new tile, yours', effects: ["it keeps each person's data apart (conversations)"] }),
  own({ n: 3, kind: 'binding.set', args: { component: 'apps/assistant', slot: 'llm', provider: 'xbin:llm' }, line: "Bind apps/assistant's llm to xbin:llm", admin: true, deferred: true, needs: [2], before: { binding: [] }, after: { binding: [{ provider: 'xbin:llm' }] },
    beforeText: 'not bound', afterText: "the workspace's LLM connector (xbin:llm)", effects: ["apps/assistant's backend restarts", "apps/assistant's code, and everyone who can change it, can call the workspace's LLM connector"],
    warnings: ["SPEND: apps/assistant's calls to the LLM connector spend the workspace's LLM quota, on the models the connector serves — and send them whatever apps/assistant sends"], why: 'It needs a model.' }),
  own({ n: 4, kind: 'binding.set', args: { component: 'apps/assistant', slot: 'mcp', provider: 'apps/dice' }, line: "Bind apps/assistant's mcp to apps/dice", deferred: true, needs: [1, 2], before: { binding: [] }, after: { binding: [{ provider: 'apps/dice' }] },
    beforeText: 'not bound', afterText: 'apps/dice', effects: ["apps/assistant's backend restarts", "apps/assistant's code, and everyone who can change it, can call apps/dice"] }),
  own({ n: 5, kind: 'binding.set', args: { component: 'apps/news', slot: 'net', provider: 'internet:news.example.com:443,*.cdn.example.net' }, line: "Bind apps/news's net to internet:news.example.com:443,*.cdn.example.net", admin: true,
    before: { binding: [{ provider: 'personal' }] }, after: { binding: [{ provider: 'internet:news.example.com:443,*.cdn.example.net' }] }, beforeText: 'personal', afterText: 'internet:news.example.com:443,*.cdn.example.net', effects: ["apps/news's backend restarts"],
    warnings: ["EGRESS: apps/news's code can reach news.example.com:443,*.cdn.example.net on the internet — and send anything it can read there"], why: 'The headlines come from there; the pictures from its CDN.' }),
  own({ n: 6, kind: 'limits.set', args: { tile: 'apps/news', kind: 'memoryMiB', value: 1024 }, line: "Raise apps/news's memory limit to 1 GiB", admin: true, before: { value: 512, default: 512 }, after: { value: 1024 }, beforeText: '512 MiB (the default)', afterText: '1 GiB',
    effects: ['apps/news may use up to 1 GiB of memory (now 512 MiB)', "it applies when apps/news's backend next starts"] }),
  own({ n: 7, kind: 'org.share', args: { org: 'finance', tile: 'apps/news', level: 'write' }, line: 'Share apps/news with the org finance at write', before: { level: 'read' }, after: { level: 'write' }, beforeText: 'shared at read', afterText: 'shared at write',
    effects: ['the 12 member(s) of finance get write on apps/news'], warnings: ["write level lets them change apps/news's code — and every tile inside it", 'NEWER: a warning this page has no short words for stays as xbind wrote it.'] }),
  own({ n: 8, kind: 'grant.add', args: { from: 'apps/assistant', target: 'apps/calendar', role: 'reader' }, line: 'Let apps/assistant use apps/calendar as reader', needs: [2], deferred: true, before: [], after: ['reader'], beforeText: 'no access', afterText: 'reader',
    effects: ["apps/assistant's code, and everyone who can change it, can use apps/calendar as reader"] }),
  own({ n: 9, kind: 'builtin.update', args: { id: 'tile:gw' }, line: 'Update the builtin tile gw (apps/gw) from v1 to v2: 1 file change — no file here was edited', admin: true, before: { version: 1 }, after: { version: 2 }, beforeText: 'v1', afterText: 'v2', effects: ["apps/gw's backend rebuilds and restarts"] }),
];
const plan = (iso) => ({ id: 'pic', user: 'admin', agent: 'system/agent', plan: true, session: 'h1', title: 'A dice tool, an assistant, and room for the news tile', state: 'proposed', created: iso(-60000), expires: iso(6 * 864e5), items });

async function planPicture(browser) {
  const { check, done } = checker('plan-picture');
  const iso = (ms) => new Date(Date.now() + ms).toISOString();
  await Promise.all([[1280, 900], [390, 844]].map(async ([width, height]) => {
    const theme = THEME;
    const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width, height } });
    const S = await fakeDelegation(ctx);
    S.state.canAdminChanges = true; S.changesets.push(plan(iso));
    await page.goto(`${URL}/xbin/agent`);
    await page.waitForSelector('bx-agent-dock header');
    await page.evaluate(() => document.querySelector('bx-agent-dock').review('changeset', 'pic'));
    await page.waitForSelector(`${DLG} .item[data-n="9"]`);
    const text = (sel) => page.textContent(`${DLG} ${sel}`).then((t) => (t || '').replace(/\s+/g, ' ').trim());
    const names = (sel) => page.$$eval(`${DLG} ${sel}`, (els) => els.map((e) => e.dataset.name));
    const L = (n) => `.item[data-n="${n}"]`;
    await shot(page, `${KEY}-${width}-${theme}`, { fullPage: false });

    const toc = await page.$$eval(`${DLG} [data-toc]`, (rs) => rs.map((r) => `${r.dataset.toc}: ${[...r.querySelectorAll('.st')].map((b) => `${b.dataset.goto}${b.dataset.state === 'on' ? '+' : '-'}`).join(' ')}`));
    check(JSON.stringify(toc) === JSON.stringify(['apps/dice: 1+', 'apps/assistant: 2+ 3- 4+ 8+', 'apps/news: 5- 6- 7-', 'apps/gw: 9-']), `[${width}] the contents: a row for each tile, each line with its tick (${toc.join('; ')})`);
    check(JSON.stringify(await names(`${L(5)} .pic .el`)) === JSON.stringify(['apps/news', 'its owner’s networks', 'news.example.com:443', '*.cdn.example.net']) && (await text(`${L(5)} [data-slot]`)) === 'net',
      `[${width}] a binding: the tile, its slot, what it was bound to, each host an element (${(await names(`${L(5)} .pic .el`)).join(' | ')})`);
    const five = await text(L(5)), said = (s, w) => s.split(w).length - 1;
    check(said(five, 'news.example.com') === 1 && said(five, 'apps/news') === 1 && !/applied as you|Before|After/.test(five) && (await text(`${L(5)} [data-warning="EGRESS"]`)) === 'can send what it reads there' && (await text(`${L(5)} [data-mark="restart"]`)) === 'restarts',
      `[${width}] …and each fact once (${five})`);
    check((await text(`${L(7)} [data-warning="NEWER"]`)).includes('a warning this page has no short words for stays as xbind wrote it.'), `[${width}] a warning without short words is shown whole`);
    check(JSON.stringify(await names(`${L(6)} .pic .el`)) === JSON.stringify(['apps/news', '512 MiB, the default', '1 GiB']) && !!(await page.$(`${DLG} ${L(6)} .grow`)), `[${width}] a limit: then, now, and how much more`);
    // what stands behind an element: xbind's own sentence
    await page.hover(`${DLG} ${L(5)} [data-warning="EGRESS"]`);
    await page.waitForFunction(() => /send anything it can read there/.test(document.getElementById('bx-tip')?.textContent || ''));
    await page.hover(`${DLG} ${L(5)} [data-name="news.example.com:443"]`);
    await page.waitForFunction(() => /port 443 \(HTTPS\) only/.test(document.getElementById('bx-tip')?.textContent || ''));
    await shot(page, `${KEY}-tip-${width}-${theme}`, { fullPage: false });
    const top = await page.evaluate(() => { const b = document.getElementById('bx-tip'), r = b.getBoundingClientRect(); b.style.pointerEvents = 'auto'; const h = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2); return !!h && b.contains(h); });
    check(top, `[${width}] …over the sheet, not behind it`);
    check(true, `[${width}] xbind's whole sentence and what a host is, on hover`);
    // the keyboard: from a line's tick to its verb, which has xbind's sentence, then to its warning — not through every element
    await page.mouse.move(1, 1); await page.focus(`${DLG} ${L(5)} input`);
    const stops = [];
    for (let i = 0; i < 2; i++) { await page.keyboard.press('Tab'); stops.push(await page.evaluate(() => { const a = document.querySelector('bx-agent-changes').shadowRoot.activeElement; return [a.className.split(' ')[0], document.getElementById('bx-tip').textContent].join(': '); })); }
    check(stops[0].startsWith("vb: Bind apps/news's net to internet:") && /^mk: EGRESS: |^mk: .*send anything it can read there/.test(stops[1]), `[${width}] Tab: a line's tick, its verb with xbind's sentence, its warning (${stops.join(' | ')})`);
    // a contents entry shows its line
    await page.click(`${DLG} .toc [data-goto="9"]`);
    await page.waitForFunction(() => { const r = document.querySelector('bx-agent-changes').shadowRoot, b = r.querySelector('.item[data-n="9"]').getBoundingClientRect(), o = r.querySelector('.in').getBoundingClientRect(); return b.top >= o.top - 1 && b.bottom <= o.bottom + 1; });
    await shot(page, `${KEY}-end-${width}-${theme}`, { fullPage: false });
    const wide = await page.$eval(DLG, (e) => { const d = e.shadowRoot.querySelector('.in'); return d.scrollWidth - d.clientWidth; });
    check(wide <= 0, `[${width}] nothing is wider than the sheet (${wide})`);
    await ctx.close();
  }));
  done();
}
module.exports = { planPicture };
