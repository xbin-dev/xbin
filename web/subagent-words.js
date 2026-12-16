/**
 * subagent-words.js — the words and rows of a person's sub-agent settings
 * (D345; docs/harnesses.md §Sub-agents): "Let xbin Agent start other
 * coding agents" and, per coding agent, what its sub-agents run on — your
 * saved sign-in or the workspace's models — beside the default coding
 * agent a sub-agent starts on. Pure: <bx-harness-prefs> draws it, node
 * tests it (hack/subagent-words.test.mjs); the iOS app is to say the same.
 */

/** The switch, as Settings shows it. */
export const SUB = Object.freeze({
  name: 'Let xbin Agent start other coding agents',
  about: 'xbin Agent can start Claude Code, Codex and the others as sub-agents on the tile it works on: sessions of their own, for you, that show beside it. Their questions come to you, never to xbin Agent.',
  off: 'Your workspace doesn\'t let coding agents start sub-agents. A workspace admin can change that.',
  signinWord: 'My sign-in',
  modelsWord: 'Workspace models',
  firstWord: 'The first that can run',
});

/**
 * subPrefsOf(prefs): the person's sub-agent preferences, defaults filled
 * in — {on, harness, use: {id: 'signin'}} (absent in an xbind before D345).
 */
export function subPrefsOf(prefs) {
  const s = (prefs && prefs.subagents) || {};
  return { on: !!s.on, harness: typeof s.harness === 'string' ? s.harness : '', use: s.use && typeof s.use === 'object' ? s.use : {} };
}

/** savedOf(signins, id): whether the person has a saved sign-in for a coding agent that would serve (neither refused nor expired). */
export function savedOf(signins, id, now = Date.now()) {
  const h = signins && (signins.harnesses || []).find((x) => x.id === id);
  return !!h && (h.signins || []).some((s) => !s.refusedAt && !(s.expiresAt && s.expiresAt < now));
}

/**
 * subRows({rows, prefs, signins}): a row per coding agent a sub-agent may
 * run (the person's rows from harness-words.js personRows, neither switched
 * off for the workspace nor hidden from them): {id, name, use: 'signin' |
 * 'connector', fixed — it has no sign-in to use (xbin Agent: the
 * workspace's models only), isDefault, note — what to know beside the
 * choice ('' none)}.
 */
export function subRows({ rows, prefs, signins }) {
  const sp = subPrefsOf(prefs);
  return (rows || []).filter((r) => !r.off && !r.hidden).map((r) => {
    const fixed = !!(r.row && (r.row.connectorOnly || r.row.hostProgram));
    const use = !fixed && sp.use[r.id] === 'signin' ? 'signin' : 'connector';
    const connector = !(r.row && r.row.llm && r.row.llm.connector === false);
    let note = '';
    if (fixed) note = 'Runs on the workspace\'s models only.';
    else if (use === 'signin' && !savedOf(signins, r.id)) note = connector ? 'No saved sign-in: it runs on the workspace\'s models until you save one.' : 'No saved sign-in, and the workspace\'s models can\'t serve it: save one.';
    else if (use === 'connector' && !connector) note = 'The workspace\'s models can\'t serve it here: it starts only on your sign-in.';
    return { id: r.id, name: r.name, use, fixed, isDefault: sp.harness === r.id, note };
  });
}
