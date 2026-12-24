// cut-turn.mjs — a turn that stopped before the agent had answered, on the
// template's page and the workspace agent's: the reason in words, the
// provider's own answer folded under it, and the line that says which
// sub-agents had answered, their answers a click away (the journal's `more`,
// _backend/answered.go and llm_refused.go).
//
//   node test/cut-turn.mjs        (needs playwright + a chromium build)
//   SHOTS=<dir> also draws both pages there, dark and light, narrow and wide
import { ORIGIN, STUB, serveTile, launch, checker } from './backend.mjs';
import { openWs, fresh, SESSIONS, FULL, EMPTY, msg, now } from './ws-stub.mjs';

const { ok, done } = checker();
const browser = await launch();
const shots = process.env.SHOTS || '';
const WORDS = "The allowance of the account at the model's provider is used up. The provider says: the test allowance of 18000000 tokens is used up. It is raised at the provider; an admin can set another provider or key on /xbin/llm. Nothing is lost: write again then, or pick another model.";
const RAW = '402 Payment Required\n{\n  "error": {\n    "code": "insufficient_quota"\n  }\n}';
const LINE = 'Answered before it stopped: stores, helpers';
const ANSWERS = '### stores\n\n1. dismissals.js:116: boundNotices keeps the oldest, not the newest.\n2. dismissals.js:231: a late load() undoes a newer dismissal.\n\n### helpers\n\nNothing found.';
const steps = (at) => [
  { id: 71, seq: 71, runId: 1, kind: 'error', detail: JSON.stringify({ error: WORDS, more: RAW }), created: at },
  { id: 72, seq: 72, runId: 1, kind: 'note', detail: JSON.stringify({ text: LINE, more: ANSWERS }), created: at },
];

// what each page draws of the two lines
async function check(page, who) {
  const line = (t) => page.locator('details.bxc-nfold', { hasText: t }).first();
  await line(LINE).waitFor({ timeout: 6000 });
  const err = line('The allowance of the account');
  ok(`${who}: the reason in words, as something that went wrong`, (await err.locator('summary').innerText()).trim() === WORDS && (await err.getAttribute('class')).includes('bxc-bad'), await err.locator('summary').innerText());
  ok(`${who}: the provider's own answer is not in the open`, !(await page.locator('body').innerText()).includes('insufficient_quota'));
  ok(`${who}: nor are the answers, but the line says whose there are`, !(await page.locator('body').innerText()).includes('boundNotices') && (await line(LINE).locator('summary').innerText()).trim() === LINE);
  await line(LINE).locator('summary').click();
  await page.getByText('a late load() undoes a newer dismissal').waitFor({ timeout: 3000 });
  ok(`${who}: one click and they are there, laid out`, (await line(LINE).locator('h3').allInnerTexts()).join() === 'stores,helpers' && (await line(LINE).locator('li').count()) === 2);
  await err.locator('summary').click();
  await page.getByText('insufficient_quota').waitFor({ timeout: 3000 });
  ok(`${who}: …and what the provider said`, true);
}

for (const [width, height] of [[1200, 800], [400, 800]]) {
  for (const scheme of ['dark', 'light']) {
    const at = `${width}.${scheme}`;
    {
      const ctx = await browser.newContext({ viewport: { width, height }, colorScheme: scheme });
      await serveTile(ctx, { realMarked: true }); // (the answers are markdown)
      await ctx.addInitScript(STUB, { runs: [{ id: 1, title: 'Audit lib', status: 'error', parentId: 0, rootId: 1, kind: '', updated: now }],
        views: { 1: { run: { id: 1, title: 'Audit lib', status: 'error', parentId: 0, rootId: 1 }, messages: [msg(1, 'user', 'Audit all the code in lib/')], steps: steps(now) } } });
      const page = await ctx.newPage();
      await page.goto(`${ORIGIN}/#c=1`);
      if (!shots) { await check(page, `the template, ${at}`); } else { await page.waitForTimeout(700); await page.screenshot({ path: `${shots}/template.${at}.png` }); await check(page, `the template, ${at}`); await page.screenshot({ path: `${shots}/template-open.${at}.png` }); }
      await ctx.close();
    }
    {
      const { ctx, page, errors } = await openWs(browser, { sessions: fresh(SESSIONS), full: FULL, empty: EMPTY, cards: { 1: { requests: [], agents: [], briefs: [], plan: [] } },
        views: { 1: { messages: [msg(1, 'user', 'Audit all the code in lib/')], steps: steps(now) } } }, { width: Math.min(width, 520), height, scheme, marked: true });
      if (shots) await page.screenshot({ path: `${shots}/wsagent.${at}.png` });
      await check(page, `the workspace agent, ${at}`);
      if (shots) await page.screenshot({ path: `${shots}/wsagent-open.${at}.png` });
      ok('no page errors', errors.length === 0, errors.join(' | '));
      await ctx.close();
    }
  }
}

await browser.close();
done();
