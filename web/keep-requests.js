/**
 * keep-requests.js — the words and the state of "Keep my agent sessions'
 * model requests for Diagnose context" (D354; docs/llm.md §What is kept):
 * the person's switch in Settings › You › Coding agents (agent prefs
 * `keepRequests`, on by default) and the workspace's in Settings ›
 * Workspace › Coding agents (the LLM connector's `sessions.keep`, on by
 * default). Pure: <bx-harness-prefs> and <bx-harness-admin> draw it, node
 * tests it (hack/keep-requests.test.mjs); the iOS app is to say the same.
 */

/** The person's switch. */
export const KEEP = Object.freeze({
  name: 'Keep my agent sessions\' model requests for Diagnose context',
  about: 'What Codex, OpenCode and the other coding agents on the workspace\'s models send their model, kept exactly as sent with each session: sealed, for you alone, deleted with the session. xbin Agent keeps its own.',
  offWorkspace: 'This workspace keeps no agent session\'s model requests: a workspace admin switched it off.',
  ask: 'Delete the model requests kept so far? The sessions and their transcripts stay.',
  deleteWord: 'Delete them',
  leaveWord: 'Keep them',
  deleted: 'Deleted. Nothing your agent sessions sent their models is kept now.',
  offSaid: 'New sessions keep nothing, and running ones stop keeping.',
});

/** The workspace's switch (admins). */
export const KEEP_WS = Object.freeze({
  name: 'Model requests of agent sessions',
  about: 'Keep: what each coding agent on the workspace\'s models sends its model is kept, sealed, with its session, for that session\'s person alone — no admin reads it — and deleted with the session. People can switch it off for their own. Off: nobody\'s is kept from now on.',
  label: 'Keep for Diagnose context',
  host: 'Set by your host',
});

/** keepOn(prefs): the person's switch: absent (never set) and true are on. */
export const keepOn = (p) => p?.keepRequests !== false;

/** keepPatch(prefs, on): the merge patch that saves the switch, or null when it already says so. */
export function keepPatch(p, on) {
  if (!!on === keepOn(p)) return null;
  return { keepRequests: on ? null : false };
}

/** wsKeep(status): the workspace's switch from GET /llm or GET /llm/config: true, false, or null (not said: an xbind before D354). */
export function wsKeep(st) {
  const k = st && st.sessions && st.sessions.keep;
  return typeof k === 'boolean' ? k : null;
}
