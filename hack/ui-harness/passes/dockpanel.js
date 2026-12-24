// hack/ui-harness/passes/dockpanel.js — the workspace agent's Approvals
// panel, opened and closed as a person does it (D412): from the dock's row
// while something is pending, else from its ⋯; back with the row's arrow.
const DOCK = 'bx-agent-dock';
const PANEL = `${DOCK} bx-agent-needs`;

const isOpen = async (page) => !!(await page.$(PANEL));

/** openApprovals(page): the panel, open (nothing to do when it is). */
async function openApprovals(page) {
  if (await isOpen(page)) return;
  const b = await page.$(`${DOCK} [data-needs]`);
  if (b) await b.click();
  else { await page.click(`${DOCK} [data-menu]`); await page.click(`${DOCK} .menu [data-view="approvals"]`); }
  await page.waitForSelector(PANEL);
}

/** closeApprovals(page): back to the conversation (nothing to do when it is there). */
async function closeApprovals(page) {
  if (!(await isOpen(page))) return;
  await page.click(`${DOCK} [data-back]`);
  await page.waitForSelector(PANEL, { state: 'detached' });
}

/** toggleApprovals(page): the one or the other. */
const toggleApprovals = async (page) => ((await isOpen(page)) ? closeApprovals(page) : openApprovals(page));

module.exports = { openApprovals, closeApprovals, toggleApprovals };
