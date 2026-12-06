// hack/ui-harness/passes/assistpanel.js — the editor assistant's panel
// (D287: web/assist/panel.js, <bx-assist>) mounted on its own on the shell
// page with a fake host — the tile's files in the page, the proposals the
// pass decides, as the editor's buffers will (web/code-buffers.js) — against
// this xbind's real connector route, whose one upstream is hack/fakeopenai
// (its assist.go turn: read main.go, propose an edit, say so). Before the
// editor is wired to it, this is how the panel is seen and driven:
//   1. the model picker: the workspace's default first and preselected; the
//      empty state's words;
//   2. a turn: the tool cards (Read main.go, Edit main.go +1 −1), the answer
//      streamed in; every call carried X-XBin-LLM-Tile; the fake got the
//      system prompt and the four tools; the host got main.go's whole new
//      text; its row "Waiting for you", then "Accepted" once accepted;
//   3. a tool's error goes back and the turn goes on; a new file proposed;
//   4. Stop: the fake's "slow tool" waits 2.5 s — Stop ends the turn before
//      it answers, said, and the box takes a message again;
//   5. a reload: the conversation comes back from sessionStorage, the
//      proposal still waiting reads "Not decided"; New chat empties it;
//   6. the connector switched off: a call says so and what an admin
//      changes (a link to /xbin/llm); a panel opened then shuts its box;
//   7. no page errors. Screenshots: the conversation and the refusal, in the
//      run's theme (needs.js runs it in both).
// What it set is put back at the end (the upstream, the default, the switch).
const { URL, login, closeCtx, openShell, settle, shot, shotEl, checker, sleep, THEME } = require('../lib');

const FAKE = `http://${process.env.FAKEOPENAI_ADDR || '127.0.0.1:18977'}`;
const UP = 'assist', TILE = 'apps/focusy';
const MAIN = 'package main\n\nfunc main() {\n\tprintln("Hello")\n}\n';
const MAIN_HI = MAIN.replace('Hello', 'Hi');

async function until(fn, label, timeout = 20000) {
  const deadline = Date.now() + timeout;
  for (;;) {
    const v = await fn().catch(() => null);
    if (v) return v;
    if (Date.now() > deadline) throw new Error(`timed out: ${label}`);
    await sleep(100);
  }
}

// mount <bx-assist> for the tile on a fake host (window.__host) in a box at the right of the shell
const mount = (page, tile) => page.evaluate(async ([tile, main]) => {
  await import('/vendor/assist/panel.js');
  document.getElementById('as-box')?.remove();
  if (!window.__files) window.__files = { 'main.go': main, 'README.md': '# Greeter\n\nSays hello.\n' };
  const files = window.__files, pending = new Map();
  window.__host = {
    proposals: [],
    list: async () => Object.keys(files).map((p) => ({ path: p, size: files[p].length })),
    read: async (p, o = {}) => (o.proposed && pending.has(p) ? { content: pending.get(p).text, rev: 'p' } : p in files ? { content: files[p], rev: 'r' } : { absent: true }),
    propose: (p, text, o) => { window.__host.proposals.push({ path: p, text, label: o && o.label }); return new Promise((resolve) => pending.set(p, { text, resolve })); },
    decide: (p, accepted) => { const x = pending.get(p); if (!x) return false; pending.delete(p); if (accepted === 'all') files[p] = x.text; x.resolve({ accepted }); return true; },
    active: () => ({ path: 'main.go', selection: { from: 0, to: 0, text: '' }, cursor: { offset: 30, line: 4, col: 2 } }),
    open: (p) => { window.__opened = p; },
  };
  const box = document.createElement('div');
  box.id = 'as-box';
  box.style.cssText = 'position:fixed;top:48px;right:16px;bottom:16px;width:520px;z-index:99999;border:1px solid var(--bx-border);background:var(--bx-panel)';
  const el = document.createElement('bx-assist');
  el.component = tile;
  el.host = window.__host;
  box.appendChild(el);
  document.body.appendChild(box);
}, [tile, MAIN]);

const P = 'bx-assist';
const textOf = (page, sel) => page.locator(`${P} ${sel}`).first().textContent({ timeout: 2000 }).then((t) => t.trim()).catch(() => '');
const count = (page, sel) => page.locator(`${P} ${sel}`).count();
// the text of the last transcript row of a kind
const lastRow = (page, kind) => page.evaluate((k) => [...document.querySelector('bx-assist').shadowRoot.querySelectorAll(`.bxc-row[data-kind="${k}"]`)].pop()?.textContent.replace(/\s+/g, ' ').trim() || '', kind);
const send = async (page, text) => {
  await page.fill(`${P} bx-chat-composer textarea`, text);
  await page.press(`${P} bx-chat-composer textarea`, 'Enter');
};
const idle = (page, label, timeout) => until(async () => (await count(page, 'button.bxc-stop')) === 0 && (await page.locator(`${P} bx-chat-composer textarea`).isEnabled()), label, timeout);

async function assistPanel(browser) {
  const { check, done } = checker(`assist-panel-${THEME}`);
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 900 } });
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  const tiles = [];
  page.on('request', (r) => { if (r.url().includes('/api/xbin/llm/v1/')) tiles.push([r.method(), r.url().replace(/^.*\/llm/, ''), r.headers()['x-xbin-llm-tile'] || '']); });
  const api = (method, p, data) => ctx.request.fetch(`${URL}/api/xbin${p}`, {
    method, headers: { 'Content-Type': 'application/json' }, ...(data === undefined ? {} : { data: JSON.stringify(data) }), failOnStatusCode: false,
  });
  const before = await (await api('GET', '/llm/config')).json().catch(() => ({}));
  try {
    let r = await api('PUT', `/llm/upstreams/${UP}`, { baseURL: `${FAKE}/v1`, key: '' });
    check(r.ok(), `the upstream on the fake (${r.status()})`);
    r = await api('PUT', '/llm/config', { enabled: true, defaults: { model: `${UP}/fake-chat` } });
    check(r.ok(), `its fake-chat the workspace's default (${r.status()})`);
    const fakeReqs = async () => (await (await fetch(`${FAKE}/debug/requests`)).json()) || []; // (none yet: null)
    const seen0 = (await fakeReqs()).length;

    await openShell(page);
    await mount(page, TILE);

    // 1. the picker and the empty state
    await page.waitForSelector(`${P} select[data-model]`, { timeout: 20000 });
    const pick = await page.evaluate(() => { const s = document.querySelector('bx-assist').shadowRoot.querySelector('select[data-model]'); return { value: s.value, first: s.options[0]?.textContent.trim(), n: s.options.length }; });
    check(pick.value === 'xbin/default' && pick.first === `Default (${UP}/fake-chat)`, `the workspace's default first and preselected (${JSON.stringify(pick)})`);
    check(/Ask about this tile’s code, or ask for a change\./.test(await textOf(page, '.empty')) && /proposals: you accept or reject them there/.test(await textOf(page, '.empty')), 'the empty state says what it does and that changes are proposals');
    await shot(page, `assist-panel-empty-${THEME}`, { fullPage: false });

    // 2. a turn: read, edit, the answer
    await send(page, 'Say hi instead of hello in main.go.');
    await until(async () => /I proposed the change in main\.go/.test(await textOf(page, '.bxc-row[data-kind="assistant"]')), 'the answer', 30000);
    await idle(page, 'the turn ends');
    const cards = await page.evaluate(() => [...document.querySelector('bx-assist').shadowRoot.querySelectorAll('.bxc-row[data-kind="tool"]')]
      .map((r) => ({ tool: r.dataset.tool, state: r.dataset.state, line: r.querySelector('summary')?.textContent.replace(/\s+/g, ' ').trim() })));
    check(cards.length === 2 && cards[0].tool === 'read_file' && cards[0].state === 'done' && /Read main\.go/.test(cards[0].line) && /5 lines/.test(cards[0].line)
      && cards[1].tool === 'edit_file' && cards[1].state === 'done' && /Edit main\.go/.test(cards[1].line) && /\+1 −1/.test(cards[1].line), `the tool cards (${JSON.stringify(cards)})`);
    const proposals = await page.evaluate(() => window.__host.proposals);
    check(proposals.length === 1 && proposals[0].path === 'main.go' && proposals[0].text === MAIN_HI && proposals[0].label === 'Assistant',
      `the host got main.go's whole new text (${JSON.stringify(proposals).slice(0, 200)})`);
    const row = async (p) => ({ state: await page.locator(`${P} .file[data-file="${p}"]`).getAttribute('data-state', { timeout: 2000 }).catch(() => ''), text: await textOf(page, `.file[data-file="${p}"]`) });
    let mr = await row('main.go');
    check(mr.state === 'pending' && /main\.go\s*\+1 −1\s*Waiting for you/.test(mr.text), `its row waits for the person (${JSON.stringify(mr)})`);
    const chats = tiles.filter((t) => t[1] === '/v1/chat/completions');
    check(chats.length === 3 && chats.every((t) => t[2] === TILE) && tiles.filter((t) => t[1] === '/v1/models').every((t) => t[2] === TILE),
      `every call named the tile in X-XBin-LLM-Tile (${JSON.stringify(tiles)})`);
    const reqs = (await fakeReqs()).slice(seen0);
    check(reqs.length === 3 && reqs.every((q) => q.model === 'fake-chat' && q.wire === 'chat' && q.system.startsWith('You are the coding assistant in the code editor of an xbin tile.')),
      `the fake answered three chat calls with the system prompt (${JSON.stringify(reqs.map((q) => [q.model, q.wire, q.system.slice(0, 40)]))})`);
    await shotEl(page, '#as-box', `assist-panel-turn-${THEME}`);
    // the edit's card opens to its diff
    await page.locator(`${P} .bxc-row[data-tool="edit_file"] summary`).click();
    await until(async () => (await count(page, '.bxc-row[data-tool="edit_file"] .bxc-diff')) > 0, 'the edit’s diff');
    const diff = await textOf(page, '.bxc-row[data-tool="edit_file"] .bxc-diff');
    check(/println\("Hello"\)/.test(diff) && /println\("Hi"\)/.test(diff), `the edit's card shows its diff (${diff.replace(/\s+/g, ' ').slice(0, 120)})`);
    await shotEl(page, '#as-box', `assist-panel-diff-${THEME}`);
    await page.locator(`${P} .bxc-row[data-tool="edit_file"] summary`).click();
    await page.locator(`${P} .file[data-file="main.go"]`).click();
    check((await page.evaluate(() => window.__opened)) === 'main.go', 'a proposed file’s row opens it through the host');
    await page.evaluate(() => window.__host.decide('main.go', 'all'));
    await until(async () => (await row('main.go')).state === 'all', 'accepted');
    check(/Accepted/.test((await row('main.go')).text), 'accepted in the editor: its row says so');

    // 3. a tool's error goes back and the turn goes on; a new file
    await send(page, 'ws: edit_file {"path":"main.go","old_text":"nothing like this","new_text":"x"} ;; read_file {"path":"README.md"} ;; create_file {"path":"notes.md","content":"# Notes\\n"}');
    await until(async () => /^Done: /.test(await lastRow(page, 'assistant')), 'the scripted turn', 30000);
    await idle(page, 'the scripted turn ends');
    const said = await lastRow(page, 'assistant');
    check(/Done: Error: old_text was not found in main\.go\. .*\| <file path="README\.md" lines="1-3"> \| Proposed a new file notes\.md \(1 line\)/.test(said), `the error went back and the turn went on (${said.slice(0, 220)})`);
    check((await row('notes.md')).state === 'pending', 'the new file waits for the person');

    // 4. Stop
    await send(page, 'slow tool, please');
    await until(async () => (await count(page, 'button.bxc-stop')) === 1, 'the Stop button');
    const t0 = Date.now();
    await page.locator(`${P} button.bxc-stop`).click();
    await idle(page, 'stopped', 5000);
    check(Date.now() - t0 < 2000 && (await lastRow(page, 'notice')) === 'Stopped.', `Stop ends the turn before the model answers (${Date.now() - t0} ms)`);
    check(await page.locator(`${P} bx-chat-composer textarea`).isEnabled(), 'the box takes a message again');
    await settle(page);

    // 5. a reload keeps the conversation; New chat empties it
    const kinds = await page.evaluate(() => [...document.querySelector('bx-assist').shadowRoot.querySelectorAll('.bxc-row')].map((r) => r.dataset.kind).join(','));
    await sleep(500); // the save is debounced (300 ms)
    await page.reload();
    await openShell(page);
    await mount(page, TILE);
    await page.waitForSelector(`${P} .bxc-row`, { timeout: 15000 });
    const back = await page.evaluate(() => [...document.querySelector('bx-assist').shadowRoot.querySelectorAll('.bxc-row')].map((r) => r.dataset.kind).join(','));
    check(back === kinds, `the conversation came back after a reload (${back === kinds ? back.split(',').length + ' rows' : back + ' vs ' + kinds})`);
    check((await row('notes.md')).state === 'lost' && /Not decided/.test((await row('notes.md')).text) && (await row('main.go')).state === 'all',
      `a proposal still waiting reads "Not decided", a decided one keeps its word (${JSON.stringify([await row('notes.md'), await row('main.go')])})`);
    await page.locator(`${P} button[data-new]`).click();
    await settle(page);
    check((await count(page, '.bxc-row')) === 0 && (await count(page, '.empty')) === 1 && (await count(page, '.file')) === 0, 'New chat empties it');
    check((await page.evaluate((t) => sessionStorage.getItem('xbin-assist:' + t), TILE)) === null, 'and forgets it in sessionStorage');

    // 6. the connector switched off
    r = await api('PUT', '/llm/config', { enabled: false });
    check(r.ok(), `the connector switched off (${r.status()})`);
    await send(page, 'Say hi instead of hello in main.go.');
    await until(async () => (await count(page, '.bxc-row[data-kind="notice"]')) > 0, 'the refusal', 15000);
    await idle(page, 'refused');
    const refused = await page.evaluate(() => { const n = document.querySelector('bx-assist').shadowRoot.querySelector('.bxc-row[data-kind="notice"]'); return { code: n?.dataset.code || '', text: n?.textContent.replace(/\s+/g, ' ').trim() || '', link: n?.querySelector('a')?.getAttribute('href') || '' }; });
    check(refused.code === 'xbin_llm_disabled' && /The workspace’s language model is switched off\.\s*An admin turns it on on the LLM page\./.test(refused.text) && refused.link === '/xbin/llm',
      `a call says why in words, what an admin changes, and links the LLM page (${JSON.stringify(refused)})`);
    await shotEl(page, '#as-box', `assist-panel-refused-${THEME}`);
    await mount(page, 'apps/linky');
    await page.waitForSelector(`${P} .blocked`, { timeout: 15000 });
    const blocked = { code: await page.locator(`${P} .blocked`).getAttribute('data-blocked'), text: await textOf(page, '.blocked'), shut: !(await page.locator(`${P} bx-chat-composer textarea`).isEnabled()) };
    check(blocked.code === 'xbin_llm_disabled' && /switched off/.test(blocked.text) && /An admin turns it on on the LLM page/.test(blocked.text) && blocked.shut,
      `a panel opened while it is off says so at once and shuts its box (${JSON.stringify(blocked)})`);
    await shotEl(page, '#as-box', `assist-panel-off-${THEME}`);
    r = await api('PUT', '/llm/config', { enabled: true });
    check(r.ok(), `switched on again (${r.status()})`);

    check(errors.length === 0, `no page errors (${errors.slice(0, 3).join(' | ')})`);
  } finally {
    await api('PUT', '/llm/config', { enabled: before.enabled !== false, defaults: { model: (before.defaults && before.defaults.model) || '' } }).catch(() => {});
    await api('DELETE', `/llm/upstreams/${UP}`).catch(() => {});
    await closeCtx(ctx, page);
  }
  done();
}

module.exports = { assistPanel };
