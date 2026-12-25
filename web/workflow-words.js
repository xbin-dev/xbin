/**
 * workflow-words.js — the words of a person's settings for workflows (D411,
 * D418; docs/harnesses.md §Workflows): whether xbin Agent, in a tile and as
 * their workspace agent, may write a script that runs many agents of its
 * own, on unless they turned it off (`workflows` of GET/PUT /agent/prefs,
 * "on" | "off", absent: on); past how many tokens one is marked as large,
 * and past how many it starts no more agents (`workflowTokens`: {warn, max};
 * absent: three million, and no limit). Pure: <bx-harness-prefs> draws it,
 * node tests it (hack/workflow-words.test.mjs); the iOS app says the same
 * (native/tools/workflow-words.mjs).
 */
export const WORKFLOWS = Object.freeze({
  name: 'Let xbin Agent run workflows',
  about: 'Up to 200 agents a workflow',
  tip: 'For a large task it writes a script that runs many agents, 8 at a time. Your workspace agent follows this too.',
  warnName: 'Warn past',
  warnNone: '3,000,000',
  warnTip: 'A workflow that spends more is marked as large and goes on. Output and uncached input count.',
  maxName: 'Stop past',
  maxNone: 'no limit',
  maxTip: 'A workflow that spends more starts no more agents. Those at work finish.',
  unit: 'tokens',
  range: 'From 1,000 to 1,000,000,000 tokens',
});

/** workflowsOn(prefs): on, unless the person turned them off (an xbind before D411 says nothing: on). */
export const workflowsOn = (prefs) => { const w = prefs && prefs.workflows; return w !== 'off' && w !== false; };

/** workflowsPatch(prefs, on): the merge patch that saves it, or null when it stands so already: off is kept as "off", on as never set (null). */
export const workflowsPatch = (prefs, on) => (workflowsOn(prefs) === !!on ? null : { workflows: on ? null : 'off' });

/** tokensSet(prefs, key): what the person set ('warn' | 'max'), as its field shows it: "5,000,000", '' for nothing. */
export function tokensSet(prefs, key) {
  const n = prefs && prefs.workflowTokens && prefs.workflowTokens[key];
  return Number.isInteger(n) && n > 0 ? grouped(n) : '';
}
const grouped = (n) => String(n).replace(/\B(?=(\d{3})+$)/g, ',');

/** tokensRead(text): a field's text as a number of tokens: 5000000, "5,000,000", "5M", "500k"; 0 for an empty one (nothing set), null for what is none or out of range. */
export function tokensRead(text) {
  const m = /^(\d{1,12})(?:\.(\d{1,3}))?([km])?$/i.exec(String(text ?? '').replace(/[\s,_]/g, ''));
  if (!m) return String(text ?? '').trim() ? null : 0;
  if (m[2] && !m[3]) return null;
  const zeros = m[3] ? (m[3].toLowerCase() === 'm' ? 6 : 3) : 0;
  const n = Number(m[1] + (m[2] || '').padEnd(zeros, '0')); // (in digits: no rounding)
  return n >= 1000 && n <= 1e9 ? n : null;
}

/** tokensPatch(prefs, key, n): the merge patch that saves n (0: never set), or null when it stands so already. */
export const tokensPatch = (prefs, key, n) => (tokensSet(prefs, key) === (n ? grouped(n) : '') ? null : { workflowTokens: { [key]: n || null } });
