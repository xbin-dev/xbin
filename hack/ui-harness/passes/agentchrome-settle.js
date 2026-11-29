// hack/ui-harness/passes/agentchrome-settle.js — what the agentChrome
// passes (and those drawn on its fake: agentsigninrows.js) wait on after a
// decision on xbin's approval sheet.
//
// After an Allow or a Deny the dock shows the next request that waits
// (bx-agent-dock.js _sheetDone: the first other pending one of the list it
// held) — once it has READ that request (store.request, a fetch). For that
// moment there is no sheet at all, and then the next one's. The passes used
// to look for a sheet in a loop and stop at the first look that saw none:
// on a loaded machine that look fell into the gap, the next sheet came up
// after it and stayed, and the wait for "no sheet" that followed ran out
// (agentChrome[1280]/[430] at agentchrome-sheets.js's `decided`, twice in
// heavy batches; a GET of a request held back 300 ms makes it every time).
// afterDecision waits on what the dock does instead: the decided request's
// sheet gone; where the fake holds another pending request (the dock's list
// is the fake's, read again after every change), that one's sheet, put off
// with its × ("Close — decide later": the dock then shows none); then no
// sheet.
'use strict';

const SHEET = 'bx-agent-dock bx-agent-approve';

/** afterDecision(page, S, id): the dock settled after request id was decided on its sheet — its next sheet, if one comes, put off. */
async function afterDecision(page, S, id) {
  await page.waitForFunction((i) => document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-approve')?.request?.id !== i, id);
  if (S.requests.some((r) => r.state === 'pending' && r.id !== id)) {
    await page.waitForFunction((i) => { const s = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-approve');
      return !!s && !!s.request && s.request.id !== i && !!s.shadowRoot.querySelector('[role="dialog"] [data-close]'); }, id, { timeout: 15000 });
    await page.click(`${SHEET} [data-close]`);
  }
  await page.waitForFunction(() => !document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-approve'), null, { timeout: 5000 });
}

module.exports = { afterDecision };
