// native/tools/workflow-words.mjs — the person's switch for workflows
// (D411; web/workflow-words.js WORKFLOWS, workflowsOn, workflowsPatch) and
// their two figures for its tokens (D418; tokensSet, tokensRead, tokensPatch):
// the words and what each stored preference reads and saves as, for the Swift
// port's parity test (XbinCore: AgentWorkflowsWords.swift,
// AgentWorkflowsWordsTests). Run after that module changes:
//
//   node native/tools/workflow-words.mjs > native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/workflow-words.json
//
// hack/workflow-words.test.mjs fails while the checked-in file differs. (A
// workflow's own words are agent-parity.mjs's, workflow-views.json.)
const W = await import(new URL('../../web/workflow-words.js', import.meta.url).href);

const STORED = [{}, { workflows: 'on' }, { workflows: 'off' }, { workflows: null }, { workflows: false }, { workflows: true }, { workflows: 'sometimes' }, { nudge: false }];
const TEXTS = ['', '  ', '5000000', '5,000,000', '5 000 000', '5M', '1.5m', '500k', '1.234K', '1000', '1000000000', '999', '0', '1000000001', '2.5', '-5000', '1.2345M', 'many', '5G', '3M tokens', '9999999999999'];
const TOKENS = [{}, { workflowTokens: { warn: 5e6 } }, { workflowTokens: { warn: 5e6, max: 2e7 } }, { workflowTokens: { max: 'x' } }, { workflowTokens: null }];

export const workflowWords = {
  words: { ...W.WORKFLOWS },
  on: STORED.map((prefs) => ({ prefs, on: W.workflowsOn(prefs) })),
  patches: STORED.flatMap((prefs) => [true, false].map((on) => ({ prefs, on, patch: W.workflowsPatch(prefs, on) }))),
  read: TEXTS.map((text) => ({ text, n: W.tokensRead(text) })),
  tokens: TOKENS.flatMap((prefs) => ['warn', 'max'].flatMap((key) => [0, 5e6].map((n) => ({ prefs, key, set: W.tokensSet(prefs, key), n, patch: W.tokensPatch(prefs, key, n) })))),
};

export default workflowWords;

if (import.meta.url === `file://${process.argv[1]}`) process.stdout.write(`${JSON.stringify(workflowWords, null, 1)}\n`);
