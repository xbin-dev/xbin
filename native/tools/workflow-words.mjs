// native/tools/workflow-words.mjs — the person's switch for workflows
// (D411; web/workflow-words.js WORKFLOWS, workflowsOn, workflowsPatch): its
// words and what each stored preference reads and saves as, for the Swift
// port's parity test (XbinCore: AgentWorkflowsWords.swift,
// AgentWorkflowsWordsTests). Run after that module changes:
//
//   node native/tools/workflow-words.mjs > native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/workflow-words.json
//
// hack/workflow-words.test.mjs fails while the checked-in file differs. (A
// workflow's own words are agent-parity.mjs's, workflow-views.json.)
const W = await import(new URL('../../web/workflow-words.js', import.meta.url).href);

const STORED = [{}, { workflows: 'on' }, { workflows: 'off' }, { workflows: null }, { workflows: false }, { workflows: true }, { workflows: 'sometimes' }, { nudge: false }];

export const workflowWords = {
  words: { ...W.WORKFLOWS },
  on: STORED.map((prefs) => ({ prefs, on: W.workflowsOn(prefs) })),
  patches: STORED.flatMap((prefs) => [true, false].map((on) => ({ prefs, on, patch: W.workflowsPatch(prefs, on) }))),
};

export default workflowWords;

if (import.meta.url === `file://${process.argv[1]}`) process.stdout.write(`${JSON.stringify(workflowWords, null, 1)}\n`);
