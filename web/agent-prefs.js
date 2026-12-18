// web/agent-prefs.js — a person's agent preferences, as the tile window's
// launcher and the Agent tab use them (D229): the session kind and harness
// they last started, and per harness the mode, model and settings a new
// session starts with — and the words of the workspace agent's Preferences
// for when it summarises a conversation that has rested (IDLE, D327), for
// whether it sends a failed tile agent on (NUDGE, D334) and for the modes of
// the tile agents it starts (sessionModes, re-exported by
// agent-chrome-words.js, where it was before). They
// live on the server (GET/PUT
// /api/xbin/agent/prefs, docs/protocol/agents.md), so every browser the
// person signs into starts a session the same way.
//
// Before D229 the launcher kept its last choice in this browser
// (`localStorage['bx-term-lastkind']`). That value is still read and
// written: it is what a first load moves to the server, and what answers
// when the server can't — an xbind without the route, or a credential the
// route refuses (the root token, --no-auth). Nothing here throws: a failed
// read is "no preferences", a failed write is dropped.
//
// Imports nothing and takes its fetch/storage as arguments (makeAgentPrefs),
// so hack/agent-prefs.test.mjs runs it under node (`make js-test`).

export const LAST_KIND = 'bx-term-lastkind';
const URL_ = '/api/xbin/agent/prefs';
const JSON_HDR = { 'Content-Type': 'application/json' };

// kindOf(prefs) → the launcher's last choice, {kind:'shell'} |
// {kind:'agent', provider}, or null.
export function kindOf(p) {
  if (p?.lastKind === 'shell') return { kind: 'shell' };
  if (p?.lastKind === 'agent' && p.harness) return { kind: 'agent', provider: p.harness };
  return null;
}

// startWith(prefs, provider) → what a new session of `provider` (a row of
// GET /agent/providers) starts with: {mode?, model?, options?} — the saved
// mode only while the provider still lists it and it isn't an explicit
// (bypass) one, which is never a default.
export function startWith(p, provider) {
  const h = p?.harnesses?.[provider?.id];
  if (!h) return {};
  const out = {};
  const modes = provider.modes || [];
  if (h.mode && (!modes.length || modes.some((m) => m.id === h.mode && !m.explicit))) out.mode = h.mode;
  if (h.model) out.model = h.model;
  if (h.options && Object.keys(h.options).length) out.options = { ...h.options };
  return out;
}

// optionPatch(provider, option, value) → the merge patch that remembers one
// setting the person changed in a session of `provider`, or null when it
// isn't one to keep: `option` is {id, category?, name?} as the agent
// reported it ('mode' for the permission mode). An explicit mode is never
// remembered.
export function optionPatch(provider, option, value) {
  if (!provider?.id || !option?.id || typeof value !== 'string' || !value || value.length > 256) return null;
  const isMode = option.id === 'mode' || option.category === 'mode' || (option.name || '').toLowerCase() === 'mode';
  if (isMode) {
    const m = (provider.modes || []).find((x) => x.id === value);
    if ((provider.modes || []).length && (!m || m.explicit)) return null;
    return { harnesses: { [provider.id]: { mode: value } } };
  }
  if (option.id === 'model' || option.category === 'model') return { harnesses: { [provider.id]: { model: value } } };
  if (option.id.length > 64) return null;
  return { harnesses: { [provider.id]: { options: { [option.id]: value } } } };
}

// credentialsChoice(prefs, provider) → the launcher's control for what a new
// session of `provider` runs its model calls on, or null when there is
// nothing to choose: it shows only where both can serve — the row's `llm`
// (GET /agent/providers, D226) says the workspace's LLM connector can and no
// rule forces it — and the server keeps this person's preferences. value is
// their saved choice ('' = none: the workspace's default decides).
export function credentialsChoice(p, provider) {
  const l = provider?.llm;
  if (!p || !provider?.id || !l || !l.connector || l.forced || l.use === 'unavailable') return null;
  const saved = p.harnesses?.[provider.id]?.credentials;
  return {
    value: saved === 'own' || saved === 'connector' ? saved : '',
    options: [{ value: '', name: 'workspace default' }, { value: 'own', name: 'your sign-in' }, { value: 'connector', name: 'LLM by xbin' }],
  };
}

// credentialsPatch(provider, value) → the merge patch that saves that choice
// ('' takes it back), or null for anything else.
export function credentialsPatch(provider, value) {
  if (!provider?.id || !['', 'own', 'connector'].includes(value)) return null;
  return { harnesses: { [provider.id]: { credentials: value || null } } };
}

// ---- when the workspace agent summarises a conversation that has rested (D317, D327) ----
// One preference, `idleCompact` of these: after how long at rest the
// person's workspace agent folds a conversation's older turns into the
// summary it works from (absent: six hours). Its words and choices are the
// app's too — XbinCore's AgentIdleWords, held to these by vectors
// (native/tools/idle-words.mjs; hack/agent-prefs.test.mjs fails while they
// are stale).

export const IDLE = {
  title: 'Summarise a conversation after it has rested',
  line: 'The older turns are folded into a summary your agent works from. They stay readable on the page, dimmed. It happens when you next open or message the conversation.',
  // in this order, everywhere
  choices: [
    { value: '1h', name: '1 hour' },
    { value: '6h', name: '6 hours (default)' },
    { value: '1d', name: '1 day' },
    { value: '7d', name: '1 week' },
    { value: 'off', name: 'Never' },
  ],
  unset: '6h', // what an absent preference means
  custom: (span) => `${span} — set through the API`,
};

const MIN = 60000, HOUR = 60 * MIN, DAY = 24 * HOUR;
const UNITS = { ns: 1e-6, us: 1e-3, 'µs': 1e-3, ms: 1, s: 1000, m: MIN, h: HOUR };

// idleMs(v) → what the engine reads v as (its parseIdleAfter: "6h", "90m",
// "1h30m", "2d", "1.5d"; "off", "0" or "never" → 0), in milliseconds, or
// null for what it wouldn't take (and for "": unset).
export function idleMs(v) {
  const s = String(v ?? '').trim().toLowerCase().replace(/^\+/, '');
  if (s === 'off' || s === '0' || s === 'never') return 0;
  let ms;
  if (/^[0-9.]+d$/.test(s)) {
    const n = Number(s.slice(0, -1));
    if (!Number.isFinite(n)) return null;
    ms = n * DAY;
  } else {
    const parts = s.match(/[0-9.]+(?:ns|us|µs|ms|s|m|h)/g);
    if (!s || !parts || parts.join('') !== s) return null;
    ms = 0;
    for (const p of parts) {
      const [, n, u] = /^([0-9.]+)(.*)$/.exec(p);
      if (!/^(?:[0-9]+\.?[0-9]*|\.[0-9]+)$/.test(n)) return null;
      ms += Number(n) * UNITS[u];
    }
  }
  return ms >= MIN && ms <= 366 * DAY ? Math.round(ms) : null;
}

// idleSpan(ms) → a duration in words: whole days, else whole hours, else
// minutes ("1 day", "36 hours", "90 minutes").
export function idleSpan(ms) {
  const say = (n, w) => `${n} ${w}${n === 1 ? '' : 's'}`;
  if (ms % DAY === 0) return say(ms / DAY, 'day');
  if (ms % HOUR === 0) return say(ms / HOUR, 'hour');
  return say(Math.round(ms / MIN), 'minute');
}

// idleChoice(prefs) → the control: {value, options: [{value, name, custom?}],
// custom}. An absent preference is "6 hours (default)"; a value of the same
// length as a choice is that choice ("24h": 1 day); any other is one more
// option, in its place by length — "90 minutes — set through the API" —
// kept until the person picks another.
export function idleChoice(p) {
  const raw = String(p?.idleCompact ?? '').trim().toLowerCase();
  const options = IDLE.choices.map((c) => ({ ...c }));
  if (!raw) return { value: IDLE.unset, options, custom: false };
  const ms = idleMs(raw);
  const same = ms == null ? null : options.find((c) => idleMs(c.value) === ms);
  if (same) return { value: same.value, options, custom: false };
  const mine = { value: raw, name: IDLE.custom(ms == null ? raw : idleSpan(ms)), custom: true };
  const at = ms == null ? options.length - 1 : options.findIndex((c) => c.value !== 'off' && idleMs(c.value) > ms);
  options.splice(at < 0 ? options.length - 1 : at, 0, mine);
  return { value: raw, options, custom: true };
}

// idlePatch(prefs, value) → the merge patch that saves a pick, or null when
// it changes nothing (or isn't one of the control's options).
export function idlePatch(p, value) {
  const c = idleChoice(p);
  if (value === c.value || !c.options.some((o) => o.value === value)) return null;
  return { idleCompact: value };
}

// NUDGE: whether the workspace agent may send a tile agent it started on
// after a failure with xbin's own preset words, unasked (D334) — the
// Preferences' switch, on by default; the app's AgentNudgeWords holds the
// same words by vectors (native/tools/nudge-words.mjs).
export const NUDGE = {
  title: 'Tile agents after a failure',
  label: 'Let my agent send its tile agents on after a failure',
  line: 'With xbin’s own words, never its own: continue after an error that passed, or say where it stands. At most twice in a row; if the error comes back, it tells you.',
};

// nudgeOn(prefs) → whether the switch is on: absent (never set) and true are on.
export const nudgeOn = (p) => p?.nudge !== false;

// nudgePatch(prefs, on) → the merge patch that saves the switch, or null
// when it changes nothing: off is kept as false, on as never set (null).
export function nudgePatch(p, on) {
  if (!!on === nudgeOn(p)) return null;
  return { nudge: on ? null : false };
}

// SCREENS: whether the workspace agent sees the person's own screens and
// may propose lines on them (D362; agentprefs `screens`) — on by default.
// Off, their own screens are not in its map and a line on one is refused
// when it is proposed; the shared ones (an org's, the workspace default)
// are not the person's to hide.
export const SCREENS = {
  title: 'Screens',
  label: 'Let my agent see and arrange my screens',
  line: 'It reads which tiles are on your own screens and how they are arranged, and proposes new screens and arrangements as plan lines you approve. Off, it sees only the shared ones: your orgs’ and the workspace’s.',
};

// screensOn(prefs) → whether the switch is on: absent (never set) and true are on.
export const screensOn = (p) => p?.screens !== false;

// screensPatch(prefs, on) → the merge patch that saves the switch, or null
// when it changes nothing: off is kept as false, on as never set (null).
export function screensPatch(p, on) {
  if (!!on === screensOn(p)) return null;
  return { screens: on ? null : false };
}

// merge(target, patch): RFC 7386, as the server applies a PUT.
function merge(t, p) {
  const out = t && typeof t === 'object' && !Array.isArray(t) ? { ...t } : {};
  for (const [k, v] of Object.entries(p)) {
    if (v === null) delete out[k];
    else if (typeof v === 'object' && !Array.isArray(v)) out[k] = merge(out[k], v);
    else out[k] = v;
  }
  return out;
}

export function makeAgentPrefs({ fetch: f = globalThis.fetch, storage = globalThis.localStorage } = {}) {
  let cur = null; // the server's preferences once read (null: not read, or it can't say)
  let loading = null;
  const local = () => { try { return JSON.parse(storage?.getItem(LAST_KIND) || 'null'); } catch { return null; } };
  const setLocal = (k) => { try { storage?.setItem(LAST_KIND, JSON.stringify(k)); } catch { /* storage off */ } };
  // writes go one at a time, in order; the server's answer replaces what is
  // held here only once nothing newer waits (a late answer must not undo a
  // choice made since)
  let chain = Promise.resolve(), waiting = 0;
  const put = (patch) => {
    waiting++;
    chain = chain.then(async () => {
      try {
        const r = await f(URL_, { method: 'PUT', headers: JSON_HDR, body: JSON.stringify(patch) });
        const j = r.ok ? await r.json() : null;
        if (--waiting === 0 && j) cur = j;
      } catch { waiting--; /* offline: the next load reads what the server has */ }
    });
    return chain;
  };
  const api = {
    // load() → the preferences (null when the server can't say). The first
    // load moves this browser's last choice to a server that has none.
    load(force = false) {
      if (loading && !force) return loading;
      loading = (async () => {
        try {
          const r = await f(URL_);
          if (!r.ok) { cur = null; return null; }
          cur = await r.json();
        } catch { cur = null; return null; }
        const was = local();
        if (!cur.lastKind && !cur.harness && was && (was.kind === 'shell' || (was.kind === 'agent' && was.provider))) {
          await put(was.kind === 'shell' ? { lastKind: 'shell' } : { lastKind: 'agent', harness: was.provider });
        }
        return cur;
      })();
      return loading;
    },
    get current() { return cur; },
    // lastKind() → the launcher's last choice: the server's, else this browser's
    lastKind: () => kindOf(cur) ?? local(),
    // rememberKind(k): here at once (the menu reads it synchronously), in
    // this browser, and on the server
    rememberKind(k) {
      if (!k || (k.kind !== 'shell' && !(k.kind === 'agent' && k.provider))) return;
      setLocal(k);
      const patch = k.kind === 'shell' ? { lastKind: 'shell' } : { lastKind: 'agent', harness: k.provider };
      if (cur) cur = merge(cur, patch);
      put(patch);
    },
    // harness: the harness a new agent session starts with, when one was picked
    get harness() { return cur?.harness || (local()?.kind === 'agent' ? local().provider : '') || ''; },
    startWith: (provider) => startWith(cur, provider),
    // whose credentials a new session of `provider` runs on: the control
    // (null: nothing to choose), and saving a choice — resolved once the
    // server has it, so the caller can ask again what a session would run on
    credentialsChoice: (provider) => credentialsChoice(cur, provider),
    rememberCredentials(provider, value) {
      const patch = credentialsPatch(provider, value);
      if (!patch || !cur) return Promise.resolve();
      cur = merge(cur, patch);
      return put(patch);
    },
    // rememberOption(provider, option, value): a setting changed in a session
    rememberOption(provider, option, value) {
      const patch = optionPatch(provider, option, value);
      if (!patch || !cur) return; // a server that keeps none: nothing to remember it in
      cur = merge(cur, patch);
      put(patch);
    },
  };
  return api;
}

// The page's one store: the frames and Agent tabs of a shell share it.
let shared = null;
export const agentPrefs = () => (shared ||= makeAgentPrefs());

// ---- the workspace agent's Preferences: the mode a tile agent your agent starts gets -------------------------------

/**
 * sessionModes(providers, modes): the Preferences picker for the modes of
 * tile agents the agent starts (agentSessions.modes of GET /agent/prefs),
 * one row per coding agent of GET /agent/providers that lists modes —
 * {id, name, value, options: [{id, name}], never: [name]}. options are the
 * catalog's non-explicit modes, asking or not (D251: the ones xbind saves
 * there); never names its bypass (explicit) ones, which xbind refuses
 * there — shown with why, picked only on an approval. value '' is the
 * coding agent's default (MODE_DEFAULT; also for a stored mode that isn't
 * offered).
 */
export function sessionModes(providers, modes) {
  const saved = modes && typeof modes === 'object' ? modes : {};
  return (Array.isArray(providers) ? providers : []).filter((p) => p && p.id && Array.isArray(p.modes) && p.modes.length).map((p) => {
    const ms = p.modes.filter((m) => m && m.id);
    const options = ms.filter((m) => !m.explicit).map((m) => ({ id: m.id, name: m.name || m.id }));
    const cur = typeof saved[p.id] === 'string' ? saved[p.id] : '';
    return { id: p.id, name: p.name || p.id, value: options.some((o) => o.id === cur) ? cur : '', options, never: ms.filter((m) => m.explicit).map((m) => m.name || m.id) };
  });
}

/** notOffered(names): why those modes (a coding agent's bypass ones) aren't a preference for tile agents the agent starts. */
export const notOffered = (names) => `Not offered here: ${names.join(', ')} — ${names.length === 1 ? 'it skips' : 'they skip'} every check of the coding agent's own. You can pick ${names.length === 1 ? 'it' : 'one'} on an approval, for that start.`;
/** MODE_DEFAULT: the Preferences mode picker's "" — each coding agent's ordinary mode for a task, which acts without asking (D251). */
export const MODE_DEFAULT = 'Its default, which acts without asking';
