// hack/ui-harness/passes/docspage.js — a tip that points at the docs, from a
// tile to the page (D414): a planted tile shows a tip with a docs link; the
// click on it opens that page of /docs/ in a tab of its own, at its section,
// with its picture. The shell opens a page of the docs alone, for the
// person alone: a message no click sent, an address elsewhere, a dot
// segment, a scheme or a query open nothing. Then every section of the docs
// that has a picture, in both of the person's themes and at a phone's width:
// the picture is there, as wide as its place, in the page's theme.
// Shots: docs-tip, docs-<page>-<section>-<theme>, docs-<page>-phone.
const path = require('path');
const { URL, fs, sleep, login, openShell, usePersonalScreen, openTile, shot, settle, checker } = require('../lib');

const WS = process.env.WS || '', REPO = path.join(__dirname, '../../..');
const TILE = 'apps/docsprobe', TO = '/docs/workspace-agent.md#scope';
const PAGE = `<!doctype html><html lang="en" data-bx-theme="auto"><head><meta charset="utf-8"><title>docs probe</title><link rel="stylesheet" href="/vendor/theme.css"></head>
<body class="bx" style="padding:40px"><button id="b" data-tip="Tiles this session may use. Blocked ones stay blocked." data-tip-doc="${TO}">Scope</button><button id="any">any</button>
<script type="module">import { tipDocs } from "/vendor/chat/tip.js"; tipDocs(window.xbin.openDocs); window.ready = true;</script></body></html>
`;
const PAGES = ["workspace-agent", "agent-settings", "agent-chat"];

async function until(fn, label, timeout = 20000) {
  const end = Date.now() + timeout;
  for (;;) {
    const v = await fn().catch(() => null);
    if (v) return v;
    if (Date.now() > end) throw new Error(`timed out: ${label}`);
    await sleep(50);
  }
}
/** the sections of a page with a picture: [{id, src}] — the anchor is the last heading before it */
function pictures(name) {
  let id = "";
  const out = [];
  for (const l of fs.readFileSync(path.join(REPO, "docs", `${name}.md`), "utf8").split("\n")) {
    const h = /^#{1,6} (.+)$/.exec(l), p = /^!\[[^\]]+\]\((img\/[a-z0-9-]+\.svg)\)$/.exec(l);
    if (h) id = h[1].toLowerCase().replace(/[^a-z0-9 _-]/g, "").replace(/[ _]/g, "-");
    if (p) out.push({ id, src: p[1] });
  }
  return out;
}

async function docsPage(browser) {
  const { check, done } = checker("docspage");
  check(!!WS, "WS is set (run.sh exports it)");
  fs.mkdirSync(path.join(WS, TILE), { recursive: true });
  fs.writeFileSync(path.join(WS, TILE, "xbin.json"), `${JSON.stringify({ title: "Docs probe" })}\n`);
  fs.writeFileSync(path.join(WS, TILE, "index.html"), PAGE);
  const A = await login(browser, "admin", "admin", { viewport: { width: 1280, height: 860 } });
  const { page, ctx } = A;
  const api = (method, p, data) => ctx.request.fetch(`${URL}/api/xbin${p}`, { method, headers: { "Content-Type": "application/json" }, ...(data === undefined ? {} : { data: JSON.stringify(data) }) });
  try {
    await until(async () => (await (await api("GET", "/components")).json()).some((c) => c.path === TILE), "the probe is registered");
    await openShell(page); await usePersonalScreen(page); await openTile(page, TILE);
    const f = await until(async () => { const x = page.frames().find((y) => y.url().includes(`/c/${TILE}/`)); return x && (await x.evaluate(() => window.ready === true)) && x; }, "the probe is on screen");
    const tabs = []; ctx.on("page", (p) => tabs.push(p));
    const ask = (href) => f.evaluate((h) => window.parent.postMessage({ type: "xbin:open-docs", href: h }, "*"), href);

    await ask(TO); await sleep(400); // (a negative: no click of the person's in the tile yet)
    check(tabs.length === 0, "a page that asks without a click opens nothing");

    await f.locator("#b").hover();
    const link = f.locator(".bxtip.on a");
    await link.waitFor({ timeout: 5000 });
    await shot(page, "docs-tip", { fullPage: false });
    await link.click();
    const tab = await until(async () => tabs[0], "the docs page opens in a tab");
    await tab.waitForLoadState("load");
    check(tab.url() === `${URL}${TO}` && (await tab.evaluate(() => window.opener === null)), `the tip’s Learn more opens the page at its section, in a tab of its own (${tab.url()})`);
    const at = await until(() => tab.evaluate(() => { const h = document.getElementById("scope"); const y = h && h.getBoundingClientRect().top; return h && y >= -2 && y < innerHeight / 2 ? { y } : null; }), "the section is on screen");
    check(!!at, `…scrolled to it (${Math.round(at.y)} px from the top)`);
    await tab.close(); tabs.length = 0;

    await sleep(1100); // (one a second)
    await f.locator("#any").click(); // the person's click: the frame has the focus and the activation
    for (const bad of ["https://example.com/docs/a.md", "//example.com/docs/a.md", "/docs/../login.md", "/docs/a.md?x=1", "/docs/a.md#a b", "/docs/", "/login", "javascript:alert(1)//docs/a.md", { toString: "x" }]) await ask(bad);
    await sleep(500);
    check(tabs.length === 0, `anything but a page of the docs opens nothing, clicked or not (${tabs.map((t) => t.url())})`);
    await ask("/docs/index.md");
    check(!!(await until(async () => tabs[0], "…a page of the docs, in the same click")), "…and a page of the docs does");
    await ask("/docs/index.md"); await sleep(300);
    check(tabs.length === 1, "one a second at most");
    await tabs[0].close();

    // the sections with pictures, in the person's theme — the other one than the system's too
    for (const theme of ["dark", "light"]) {
      await api("PUT", "/prefs/theme", theme);
      const d = await ctx.newPage();
      for (const name of PAGES) {
        const want = pictures(name);
        await d.goto(`${URL}/docs/${name}.md`);
        const got = await until(() => d.evaluate(() => { const im = [...document.querySelectorAll("img")]; return im.length && im.every((i) => i.complete) && im.map((i) => ({ src: i.getAttribute("src"), w: i.naturalWidth, shown: i.getBoundingClientRect().width, alt: i.alt })); }), `${name}: its pictures`);
        check(want.length === got.length && got.every((g) => g.w > 100 && g.alt && Math.abs(g.shown - g.w) < 1), `${theme}: ${name}’s ${want.length} pictures are drawn, at their own size (${JSON.stringify(got.filter((g) => !(g.w > 100 && g.alt && Math.abs(g.shown - g.w) < 1)))})`);
        const scheme = await d.evaluate(() => getComputedStyle(document.documentElement).colorScheme);
        check(scheme.trim() === theme, `${theme}: the page is in the person’s theme, which its pictures follow (${scheme})`);
        for (const s of want) {
          await d.goto("about:blank"); await d.goto(`${URL}/docs/${name}.md#${s.id}`);
          const y = await until(() => d.evaluate((id) => { const h = document.getElementById(id); if (![...document.images].every((i) => i.complete)) return null; return h ? { y: h.getBoundingClientRect().top, end: scrollY + innerHeight >= document.documentElement.scrollHeight - 2 } : { y: -1 }; }, s.id), `${name}#${s.id}`);
          check(y.y >= -2 && (y.y < 80 || y.end), `${theme}: /docs/${name}.md#${s.id} is at the top (${Math.round(y.y)} px)`);
          await settle(d); await shot(d, `docs-${name}-${s.id}-${theme}`, { fullPage: false });
        }
      }
      await d.close();
    }
    const phone = await ctx.newPage(); await phone.setViewportSize({ width: 430, height: 860 });
    for (const name of PAGES) {
      const [s] = pictures(name);
      await phone.goto("about:blank"); await phone.goto(`${URL}/docs/${name}.md#${s.id}`);
      await until(() => phone.evaluate(() => document.images.length && [...document.images].every((i) => i.complete)), "the pictures");
      check(await phone.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `430 px: ${name} doesn’t scroll sideways, a picture does in its own place`);
      await settle(phone); await shot(phone, `docs-${name}-phone`, { fullPage: false });
    }
  } finally {
    await api("PUT", "/prefs/theme", null).catch(() => {});
    fs.rmSync(path.join(WS, TILE), { recursive: true, force: true });
    await ctx.close();
  }
  done();
}
module.exports = { docsPage };
