/**
 * web/agent-switch-words.js — the words and the model of the Agent tab's
 * sign-in menu (D361): what an open session may switch to, as
 * GET /agent/signins?session=<id> answers it (`switch`,
 * docs/protocol/signins.md). Pure: no DOM, no fetch. The server decides
 * what may be chosen (`ok`); this only says it. The app (XbinCore
 * AgentSigninSwitch.swift) answers the same vectors
 * (native/tools/switch-words.mjs → switch-words.json).
 *
 * No "·" separators: a row is separate fields (label, kind, plan, meter,
 * note) that a view lays out as separate elements.
 */
import { binding, planWords } from './agent-usage-words.js';
import { tilesWord } from './several.js';

export const SWITCH = Object.freeze({
  title: 'Sign in with',
  kinds: { 'setup-token': 'token', 'api-key': 'API key', 'access-token': 'access token' }, // (short: a menu's hint column)
  home: (provider) => `${provider}'s own login`,
  homeKind: 'in this home',
  connector: 'Workspace models',
  connectorKind: "the workspace's LLM connector",
  inUse: 'in use',
  states: {
    refused: 'refused: sign in again',
    expired: 'expired: sign in again',
    trust: 'trust this tile first',
    'home-first': 'its own login in this home comes first',
    unavailable: 'not available here',
  },
  fresh: 'Starts a new conversation; this one stays in Recent sessions',
  busy: 'Switches when the running turn ends',
  add: 'Add a sign-in…',
  list: 'Sign-ins…',
  pending: (label) => `Switches to ${label} when this turn ends`,
  cancel: 'Cancel',
  now: 'Switch now',
  confirmTitle: (label) => `Stop the turn and switch to ${label}?`,
  confirmBody: 'What the turn already did stays; the rest of it is lost',
  confirmOk: 'Stop and switch',
});

/** label(o, provider): what a row is called — a saved sign-in's name, the home's login, the workspace's models. */
export function label(o, provider = 'The agent') {
  if (o.source === 'home') return SWITCH.home(provider);
  if (o.source === 'connector') return SWITCH.connector;
  return o.name || o.use;
}

/**
 * switchMenu(sw, {provider, now}): the menu's model — {rows, note, busy}.
 * rows: {use, label, kind, plan, meter: {label, amount, tone}|null, state,
 * note, checked, disabled, trust}; a refused, expired or otherwise
 * unavailable one is disabled with its note; one waiting for the tile's
 * trust is enabled and carries the question (choosing it asks first); the
 * workspace's models are left out where the workspace doesn't offer them.
 * note: what a switch does to the conversation, said before it ("" when it
 * resumes or there is none). fixed: why this session isn't switched here (a
 * sub-agent, a scheduled job's run: no rows). null without a switch (an
 * older xbind).
 */
export function switchMenu(sw, { provider = 'The agent', now = Date.now() } = {}) {
  if (!sw || !Array.isArray(sw.options)) return null;
  const rows = [];
  for (const o of sw.options) {
    if (o.source === 'connector' && !o.ok && !o.current && o.state === 'unavailable') continue; // not offered here: no row
    const head = o.usage ? { plan: planWords(o.usage, o.kind || ''), meter: binding(o.usage, now) } : { plan: '', meter: null };
    const trust = !o.current && !o.ok && o.state === 'trust' && o.trust && o.trust.allowed !== false;
    rows.push({
      use: o.use,
      label: label(o, provider),
      kind: o.source === 'saved' ? SWITCH.kinds[o.kind] || o.kind || '' : o.source === 'home' ? SWITCH.homeKind : SWITCH.connectorKind,
      plan: head.plan,
      meter: head.meter ? { label: head.meter.label, amount: head.meter.amount, tone: head.meter.tone } : null,
      state: o.current ? 'current' : o.ok ? '' : o.state || 'unavailable',
      note: o.current ? SWITCH.inUse : o.ok ? '' : SWITCH.states[o.state] || SWITCH.states.unavailable,
      why: o.ok || o.current ? '' : o.why || '',
      checked: !!o.current,
      disabled: !o.current && !o.ok && !trust,
      trust: trust ? o.trust : null,
    });
  }
  return { rows, note: sw.conversation === 'new' ? SWITCH.fresh : '', busy: !!sw.busy, fixed: sw.fixed || '' };
}

/**
 * waitsWith(signin): what a restart that waits signs in with then (a session's `restart.signin`,
 * docs/protocol/agents.md), after "with" and "to" — a saved sign-in's name, or what it is ('' none).
 */
export const waitsWith = (signin) => (!signin ? '' : signin.name || (signin.use === 'home' ? 'its own login' : signin.use === 'connector' ? 'the workspace’s models' : 'another sign-in'));

/** RESTART: what is said while a session waits to be opened again on n tiles (and with another sign-in), and before "now", which stops the turn. */
export const RESTART = Object.freeze({
  pending: (n, signin = '') => `Restarts on ${tilesWord(n)}${signin ? ` with ${signin}` : ''} when this turn ends`, cancel: 'Cancel', now: 'Restart now',
  title: (n) => `Stop the turn and restart on ${tilesWord(n)}?`, body: 'What the turn already did stays; the rest of it is lost', ok: 'Stop and restart', waits: 'when the turn ends',
});
