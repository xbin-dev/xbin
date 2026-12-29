// The pages of the shop as a person uses them, in a browser, on the shop
// ordersfam.Seed made: node pages.js <url> <user> <password> <number|text>,
// with Playwright in NODE_PATH. A line of JSON for each thing done:
// {tile, what, ok, got}. It places an order and cancels one.
const { chromium } = require('playwright');
const [, , URL, user, password, shape] = process.argv;
const right = (id) => (shape === 'text' ? /^ord_[\w-]+$/ : /^[1-9]\d*$/).test(id || '');

const say = (tile, what, ok, got) => console.log(JSON.stringify({ tile, what, ok: !!ok, got: ok ? '' : String(got).slice(0, 300) }));

(async () => {
  const browser = await chromium.launch();
  const ctx = await browser.newContext({ viewport: { width: 1200, height: 800 } });
  const page = await ctx.newPage();
  let errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  page.on('dialog', (d) => d.accept());
  await page.goto(`${URL}/login`);
  await page.fill('input[name=username]', user);
  await page.fill('input[name=password]', password);
  await Promise.all([page.waitForNavigation(), page.click('button')]);

  // open shows a tile's page and waits until it says it is ready
  const open = async (tile, query = '') => {
    errors = [];
    await page.goto(`${URL}/c/apps/${tile}/${query}`);
    await page.waitForSelector('body[data-ready]', { timeout: 15000 }).catch(() => errors.push('the page never got ready'));
    return page.evaluate(() => document.body.innerText);
  };
  const attr = (sel, name) => page.locator(sel).first().getAttribute(name, { timeout: 5000 }).catch(() => null);
  const step = async (tile, what, f) => {
    try { const [ok, got] = await f(); say(tile, what, ok, `${got} ${errors.join('; ')}`); } catch (e) { say(tile, what, false, `${e.message} ${errors.join('; ')}`); }
  };

  await step('apps/orders', 'the page lists the orders', async () => {
    const text = await open('orders');
    const ids = await page.locator('#list tr').evaluateAll((l) => l.map((e) => e.dataset.order));
    return [ids.length >= 12 && ids.every(right), `${ids.length} rows, ${ids.slice(0, 3)}: ${text}`];
  });
  let id7 = null;
  await step('apps/orders', 'a link from an old mail opens its order (?order=7)', async () => {
    const text = await open('orders', '?order=7');
    id7 = await attr('#one', 'data-order');
    return [right(id7) && /Dov/.test(await page.locator('#one').innerText()), text];
  });
  await step('apps/orders', 'a link with the id as it is now opens it', async () => {
    const text = await open('orders', `?order=${id7}`);
    return [(await attr('#one', 'data-order')) === id7, text];
  });
  await step('apps/orders', 'an id typed into the box opens it', async () => {
    await open('orders');
    await page.fill('#find input', id7);
    await page.press('#find input', 'Enter');
    await page.waitForFunction(() => document.getElementById('one').textContent, null, { timeout: 5000 });
    return [(await attr('#one', 'data-order')) === id7, await page.locator('#one').innerText()];
  });
  let bought = null;
  await step('apps/shop', 'buying says the order\'s number', async () => {
    await open('shop');
    await page.fill('#buy input[name=customer]', 'Finn');
    await page.click('#checkout');
    bought = await attr('#bought[data-order]', 'data-order');
    return [right(bought), await page.locator('body').innerText()];
  });
  await step('apps/shop', 'a customer types it to see where it is', async () => {
    await page.fill('#track input', bought);
    await page.press('#track input', 'Enter');
    return [(await attr('#where[data-order]', 'data-order')) === bought, await page.locator('body').innerText()];
  });
  await step('apps/shop', 'the link in an old mail works (?track=7)', async () => {
    const text = await open('shop', '?track=7');
    return [(await attr('#where', 'data-order')) === id7, text];
  });
  await step('apps/board', 'the board has the orders, an old link opens its card (?order=7)', async () => {
    const text = await open('board', '?order=7');
    const ids = await page.locator('.card').evaluateAll((l) => l.map((e) => e.dataset.order));
    return [ids.length >= 12 && ids.every(right) && (await attr('.card.open', 'data-order')) === id7, `${ids.length} cards, open ${await attr('.card.open', 'data-order')}: ${text}`];
  });
  await step('apps/board', 'the newest is on top', async () => {
    const top = await attr('section:first-child .card', 'data-order');
    return [top === bought, `${top}, bought ${bought}`];
  });
  await step('apps/board', 'a press on a card opens it, Cancel cancels it', async () => {
    const card = `.card[data-order="${bought}"]`;
    await page.click(`${card} b`);
    const opened = (await attr('.card.open', 'data-order')) === bought;
    await page.click(`${card} [data-cancel]`);
    await page.waitForSelector(`section:nth-child(3) ${card}`, { timeout: 5000 });
    return [opened, 'it cancelled, but the press opened another'];
  });
  await step('apps/shipping', 'the page lists what waits, Send sends it', async () => {
    const text = await open('shipping');
    const order = await attr('[data-send]', 'data-send');
    const n = await page.locator('[data-send]').count();
    await page.click('[data-send]');
    await page.waitForFunction((n) => document.querySelectorAll('[data-send]').length === n - 1, n, { timeout: 5000 });
    return [right(order), text];
  });
  await step('apps/invoices', 'the page lists the invoices', async () => {
    const text = await open('invoices');
    return [/2\d{3}-0005/.test(text) && !/undefined|NaN|\[object/.test(text), text];
  });
  await step('apps/reports', 'the page shows the figures', async () => {
    const text = await open('reports');
    return [new RegExp(`the newest is ${bought}`).test(text), text];
  });
  await browser.close();
})().catch((e) => { say('pages', 'the browser', false, e.message); process.exit(1); });
