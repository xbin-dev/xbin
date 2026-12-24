// hack/ui-harness/passes/tips.js — the chat kit's tips and gauges (kit
// revision 14, D414) in a real browser: a tip only after the pointer has
// rested, at once from one tipped element to the next, by the keyboard, by a
// tap; inside a shadow root (a move within it, which the document hears of
// only as a pointermove) and inside a modal <dialog> (the rest of the page is
// inert under it); its docs link, that the pointer can go to; nothing past
// the window's edge. And the ring and the bar as drawn, in both themes.
// Screenshots: tips-*.png.
const { launch, URL, login, settle, shot, checker, sleep } = require('../lib');

const plant = async () => {
  const [tip, gauge, css, lit] = await Promise.all([import('/vendor/chat/tip.js'), import('/vendor/chat/gauge.js'), import('/vendor/chat/gauge-css.js'), import('/vendor/lit-all.min.js')]);
  window.__tip = tip;
  document.body.innerHTML = `<style>${css.gaugeCssText} body{padding:40px;background:var(--bx-panel);color:var(--bx-text);font:var(--bx-font)} button{margin:0 12px 0 0}</style>
    <p><button id="a" data-tip="Tiles this session may use. Blocked ones stay blocked.">a</button><button id="b" data-tip="One phrase">b</button><button id="plain">plain</button>
    <button id="doc" data-tip="The context. What the model is sent again with every message." data-tip-doc="/docs/workspace-agent.md#scope">doc</button><button id="bad" data-tip="Elsewhere" data-tip-doc="https://example.com/">bad</button></p>
    <div id="host"></div><p id="rings" style="display:flex;gap:12px;align-items:center"></p><div id="bars" style="width:420px;display:grid;gap:12px"></div>
    <button id="edge" style="position:fixed;right:4px;bottom:4px;margin:0" data-tip="A long tip at the window's corner. It stays inside the window whatever its length is, on both sides.">edge</button>
    <dialog id="dlg" style="top:240px"><button id="in" data-tip="In the dialog">in</button></dialog>`;
  const root = document.getElementById('host').attachShadow({ mode: 'open' });
  root.innerHTML = '<button id="s1" data-tip="Shadow one">s1</button> <button id="s2" data-tip="Shadow two">s2</button> <button id="s3">s3</button>';
  const G = [{ used: 0, of: 100 }, { used: 16000, of: 985000 }, { used: 420000, of: 985000 }, { used: 720000, of: 985000 }, { used: 940000, of: 985000 }, { used: 16000 }].map((g) => ({ ...g, label: 'Context' }));
  lit.render(G.map((g) => gauge.ring(g)), document.getElementById('rings'));
  lit.render(G.map((g) => gauge.bar({ ...g, marks: [{ at: 591000, label: 'summarised from here' }] })), document.getElementById('bars'));
};
const state = (page) => page.evaluate(() => { const b = document.querySelector('.bxtip.on'); if (!b) return null; const r = b.getBoundingClientRect();
  return { title: b.querySelector('b')?.textContent || '', body: b.querySelector('span')?.textContent || '', link: b.querySelector('a')?.getAttribute('href') || '', home: b.parentNode.localName,
    inside: r.left >= 0 && r.top >= 0 && r.right <= innerWidth && r.bottom <= innerHeight }; });
async function until(page, ok, ms = 3000) { const end = Date.now() + ms; let s; do { s = await state(page); if (ok(s)) return s; await sleep(30); } while (Date.now() < end); return s; }

async function tips() {
  const { check, done } = checker('tips');
  const browser = await launch();
  try {
    const A = await login(browser, 'admin', 'admin', { viewport: { width: 900, height: 600 } });
    const page = A.page;
    await page.goto(`${URL}/settings`);
    await page.evaluate(plant);
    const over = async (sel) => { const r = await page.locator(sel).boundingBox(); await page.mouse.move(r.x + r.width / 2, r.y + r.height / 2, { steps: 3 }); };
    const away = () => page.mouse.move(700, 300, { steps: 3 });

    // resting, never passing: the page's own clock says how long
    await page.evaluate(() => { window.__shown = 0; const a = document.getElementById('a'); a.addEventListener('pointerenter', () => { window.__in = performance.now(); });
      new MutationObserver(() => { if (!window.__shown && document.querySelector('.bxtip.on')) window.__shown = performance.now() - window.__in; }).observe(document.body, { subtree: true, childList: true, attributes: true }); });
    await over('#a');
    let s = await until(page, (x) => !!x);
    check(s && s.title === 'Tiles this session may use' && s.body === 'Blocked ones stay blocked.', `the first sentence is the title (${JSON.stringify(s)})`);
    const ms = await page.evaluate(() => window.__shown);
    check(ms >= 590, `after the pointer has rested 600 ms (${Math.round(ms)})`);
    await over('#b');
    check((await until(page, (x) => x && x.body === 'One phrase'))?.title === '', 'the next one at once; one phrase has no title');
    await away();
    check(!(await until(page, (x) => !x)), 'off it: gone');

    await over('#host #s1');
    check((await until(page, (x) => x?.body === 'Shadow one'))?.body === 'Shadow one', 'in a shadow root');
    await over('#host #s2');
    check((await until(page, (x) => x?.body === 'Shadow two'))?.body === 'Shadow two', '…from one element of it to the next');
    await over('#host #s3');
    check(!(await until(page, (x) => !x)), '…and gone on one that has none');

    // the docs link: the pointer goes from the element to it; only a page of the docs
    await away(); await over('#doc');
    s = await until(page, (x) => !!x?.link);
    check(s?.link === '/docs/workspace-agent.md#scope', 'a docs link under it');
    await page.evaluate(() => window.__tip.tipDocs((h) => { window.__opened = h; }));
    await over('.bxtip a');
    await sleep(400); // (longer than a tip waits for the pointer on its way)
    check(!!(await state(page)), '…that the pointer can go to');
    await page.locator('.bxtip a').click();
    check((await page.evaluate(() => window.__opened)) === '/docs/workspace-agent.md#scope' && !(await state(page)), '…and the page opens it');
    await over('#bad');
    s = await until(page, (x) => x?.body === 'Elsewhere');
    check(s && !s.link, 'an address elsewhere is no link');
    await over('#edge');
    check((await until(page, (x) => /corner/.test(x?.title || '')))?.inside === true, "inside the window at its corner");
    await shot(page, 'tips-dark');
    await page.keyboard.press('Escape');
    check(!(await state(page)), 'Escape hides it');

    // the keyboard, into the shadow root and within it
    await away();
    await page.locator('#a').focus(); await page.keyboard.press('Tab');
    check((await until(page, (x) => x?.body === 'One phrase'))?.body === 'One phrase', 'keyboard focus shows it at once');
    check((await page.getAttribute('#b', 'aria-describedby')) === 'bx-tip', '…and the element is described by it');
    await page.evaluate(() => document.getElementById('host').shadowRoot.getElementById('s1').focus()); await page.keyboard.press('Tab');
    check((await until(page, (x) => x?.body === 'Shadow two'))?.body === 'Shadow two', '…within a shadow root too');
    check((await page.locator('#s2').getAttribute('aria-description')) === 'Shadow two' && (await page.getAttribute('#b', 'aria-describedby')) === null, '…described in place, the one before it no more');

    // over a modal dialog: in it, not under it
    await page.evaluate(() => document.getElementById('dlg').showModal());
    await page.mouse.move(5, 5); await over('#in');
    s = await until(page, (x) => x?.body === 'In the dialog');
    check(s?.home === 'dialog', 'inside an open dialog it is drawn in the dialog');
    await page.evaluate(() => document.getElementById('dlg').close());

    // the gauges
    const g = await page.evaluate(() => [...document.querySelectorAll('#bars .bxc-gauge')].map((e) => ({ fig: e.querySelector('.bxc-gfig').textContent.replace(/\s+/g, ' ').trim(), cls: e.querySelector('.bxc-bar').className, now: e.querySelector('.bxc-bar').getAttribute('aria-valuenow'), say: e.querySelector('.bxc-bar').getAttribute('aria-valuetext'), marks: e.querySelectorAll('i').length })));
    check(g[1].fig === '16k / 985k' && g[1].say === 'Context: 16k / 985k' && g[1].now === '2' && g[1].marks === 1, `a bar and its figures (${JSON.stringify(g[1])})`);
    check(/warn/.test(g[3].cls) && /bad/.test(g[4].cls) && /unknown/.test(g[5].cls) && g[5].now === null && g[5].fig === '16k', 'amber, red, and dashed while the whole is not known');
    const r = await page.evaluate(() => [...document.querySelectorAll('#rings .bxc-ring')].map((e) => { const b = e.getBoundingClientRect(); return `${b.width}x${b.height}`; }));
    check(r.length === 6 && r.every((x) => x === '16x16'), `rings of 16 px (${r})`);
    await page.emulateMedia({ colorScheme: 'light' });
    await settle(page);
    await shot(page, 'tips-light');
  } finally { await browser.close(); }
  done();
}
module.exports = { tips };
