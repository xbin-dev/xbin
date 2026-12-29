// native/tools/switch-words.mjs — the Agent tab's sign-in menu (D361,
// web/agent-switch-words.js) over a corpus of GET /agent/signins?session=
// answers (`switch`), for the Swift port's parity test (XbinCore:
// AgentSigninSwitch.swift, AgentSigninSwitchTests). Run after either
// changes:
//
//   node native/tools/switch-words.mjs > native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/switch-words.json
//
// hack/agent-switch.test.mjs fails while the checked-in file differs.
const W = await import(new URL('../../web/agent-switch-words.js', import.meta.url).href);
const { SNAPS } = await import(new URL('./usage-words.mjs', import.meta.url).href);

const NOW = Date.parse('2026-12-17T12:00:00Z');
const trust = { tile: 'apps/crm', name: 'CRM', basis: 'tb_1', ownerKind: 'person', owner: 'bob', editors: ['carol'], allowed: true };

// the answers a person's session may get: a Claude Code session on a saved
// sign-in among several, a Codex session on its home login while a turn
// runs and the conversation can't be reopened, one signed out, an older
// xbind's (none)
export const CASES = [
  { name: 'claude on a saved sign-in', provider: 'Claude Code', switch: { session: 's1', harness: 'claude', current: 'si_1', conversation: 'resumes', options: [
    { use: 'si_1', source: 'saved', name: 'Personal', kind: 'setup-token', default: true, current: true, ok: false, usage: SNAPS.claudeTokenTurned },
    { use: 'si_2', source: 'saved', name: 'Work', kind: 'api-key', ok: true, usage: SNAPS.claudeKey },
    { use: 'si_3', source: 'saved', name: 'Old', kind: 'setup-token', ok: false, state: 'refused', why: 'Claude Code refused it when a session last used it — sign in again' },
    { use: 'si_4', source: 'saved', name: 'Gone', kind: 'setup-token', ok: false, state: 'expired', why: 'it expired on 2026-11-01 — sign in again' },
    { use: 'si_5', source: 'saved', name: 'Team', kind: 'setup-token', ok: false, state: 'trust', why: "apps/crm isn't only yours", trust },
    { use: 'home', source: 'home', ok: true, usage: SNAPS.claudeMax },
    { use: 'connector', source: 'connector', ok: false, state: 'unavailable', why: 'the workspace has no LLM connector configured' }] } },
  { name: 'codex on its home login, busy, a conversation it cannot reopen', provider: 'Codex', switch: { session: 's2', harness: 'codex', current: 'home', busy: true, conversation: 'new',
    why: "Codex can't reopen this conversation", options: [
      { use: 'si_6', source: 'saved', name: 'Company key', kind: 'api-key', ok: false, state: 'home-first', why: 'Codex is signed in on its own in this home and starts on that login — sign out of it to use a saved key' },
      { use: 'si_7', source: 'saved', name: 'Workspace', kind: 'access-token', ok: true },
      { use: 'home', source: 'home', current: true, ok: false, usage: SNAPS.codexPlus },
      { use: 'connector', source: 'connector', ok: true }] } },
  { name: 'signed out, nothing said yet', provider: 'Gemini CLI', switch: { session: 's3', harness: 'gemini', current: 'none', conversation: 'none', options: [
    { use: 'si_8', source: 'saved', name: 'Key', kind: 'api-key', ok: true }] } },
  { name: 'a sub-agent', provider: 'Claude Code', switch: { session: 's4', harness: 'claude', current: 'connector', conversation: 'resumes',
    fixed: 'a sub-agent runs on what your sub-agent setting gives it (Settings, Coding agents), not a sign-in chosen for it', options: [] } },
  { name: 'an older xbind', provider: 'Claude Code', switch: null },
];

// what waits for the turn's end (a session's `restart`): the tiles' line, or — a sign-in alone — the menu's
const WAITS = [{ tiles: ['apps/a', 'apps/b', 'apps/c'] }, { tiles: ['apps/a'] }, { tiles: ['apps/a', 'apps/b'], signin: { use: 'si_2', name: 'Work' } }, { tiles: ['apps/a', 'apps/b'], signin: { use: 'home' } },
  { signin: { use: 'si_2', name: 'Work' } }, { signin: { use: 'si_9' } }, { signin: { use: 'home' } }, { signin: { use: 'connector' } }];
const saysWait = (w) => { const as = W.waitsWith(w.signin); return w.tiles
  ? { line: W.RESTART.pending(w.tiles.length, as), now: W.RESTART.now, title: W.RESTART.title(w.tiles.length), body: W.RESTART.body, ok: W.RESTART.ok, cancel: W.RESTART.cancel }
  : { line: W.SWITCH.pending(as), now: W.SWITCH.now, title: W.SWITCH.confirmTitle(as), body: W.SWITCH.confirmBody, ok: W.SWITCH.confirmOk, cancel: W.SWITCH.cancel }; };

const switchWords = { now: NOW, states: W.SWITCH.states, fresh: W.SWITCH.fresh, cases: CASES.map((c) => ({ ...c, menu: W.switchMenu(c.switch, { provider: c.provider, now: NOW }) })), waits: WAITS.map((w) => ({ ...w, says: saysWait(w) })) };

export default switchWords;

if (import.meta.url === `file://${process.argv[1]}`) process.stdout.write(`${JSON.stringify(switchWords, null, 1)}\n`);
