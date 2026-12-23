/**
 * workflow-words.js — the words of a person's switch for workflows (D411;
 * docs/harnesses.md §Workflows): whether xbin Agent, in a tile and as their
 * workspace agent, may write a script that runs many agents of its own.
 * On unless they turned it off; `workflows` of GET/PUT /agent/prefs, "on" |
 * "off", absent: on. Its limits are the engine's (docs/agent-tools.md), said
 * here so that a person knows what the switch may cost. Pure:
 * <bx-harness-prefs> draws it, node tests it (hack/workflow-words.test.mjs);
 * the iOS app says the same (native/tools/agent-parity.mjs).
 */
export const WORKFLOWS = Object.freeze({
  name: 'Let xbin Agent run workflows',
  about: 'For a large task it can write a script that runs many agents of its own, 8 at a time and at most 200, and combines their answers. That spends more tokens than one agent does alone, up to 3M a workflow. You see every agent and can stop them all. Your workspace agent follows this too.',
  off: 'Off: they work alone or with a few sub-agents.',
});

/** workflowsOn(prefs): on, unless the person turned them off (an xbind before D411 says nothing: on). */
export const workflowsOn = (prefs) => { const w = prefs && prefs.workflows; return w !== 'off' && w !== false; };

/** workflowsPatch(prefs, on): the merge patch that saves it, or null when it stands so already: off is kept as "off", on as never set (null). */
export const workflowsPatch = (prefs, on) => (workflowsOn(prefs) === !!on ? null : { workflows: on ? null : 'off' });
