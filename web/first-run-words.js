/**
 * first-run-words.js — the first-run sheet's words and rules
 * (/vendor/first-run-words.js, D237, D276): pure, for /vendor/bx-first-run.js,
 * the shell's hook (shell-first-run.js) and hack/first-run.test.mjs.
 *
 *   plan({vault, llm, ws, cfg})      what page 1 asks, whether page 2 (a model) follows
 *   agentPlan(llm, ws)               what the flow's last step does with the workspace agent
 *   modelOwed(llm, cfg)              page 2 is owed: no model in force, and the host doesn't hold the setting
 *   check(fields, plan, only?)       page 1's errors, by field, before anything is sent
 *   checkModel(fields, page2, only?) page 2's, likewise
 *   newPassphrase(random?)           a vault passphrase: five groups of four, unambiguous letters and digits
 *   providerOf(id) / PROVIDERS       page 2's presets: name, base URL, the models to prefer
 *   upstreamName(baseURL)            the upstream name an address gives ("Other")
 *   modelsOf(list, name)             GET /llm/v1/models → one upstream's models, its own ids
 *   pickModel(models, prefer)        the model to preselect
 *   connectError(step, answer, who)  a refusal on page 2 → {field, text}, in words a person can act on
 *   fieldOf(step, status, message)   which field a refusal of page 1 is shown next to
 *   lostAccount({status, bootstrap, ids, id})   after a lost answer to POST /users: swap, nothing, taken, unknown
 *   owes(value, id)                  this browser owes account id its page 2 (OWED_KEY's value)
 *   DONE_KEY, OWED_KEY, SKIP_KEY     this browser's marks
 */
import { validBaseURL } from './llm-kit.js';

/** sessionStorage: the sheet finished (the reload's mark; "done"). */
export const DONE_KEY = 'xbin-first-run';
/** localStorage: the account id whose page 2 — a language model — this browser still owes (D276). */
export const OWED_KEY = 'xbin-first-run-model';
/** localStorage: "Not now", from before D276 — read only by shells of then (their hook skips the sheet on it). */
export const SKIP_KEY = 'xbin-first-run-skipped';

export const MIN_PASSWORD = 8; // POST /users's rule (docs/protocol/users.md)
/** The username the sheet starts with. */
export const DEFAULT_ID = 'admin';
const ID = /^[a-z0-9][a-z0-9._-]{0,31}$/;
// what POST /users refuses beyond the pattern: "owner" (the token's home,
// internal/users validID) and "root" (the token's preferences, NewIDRefusal)
const RESERVED = new Set(['owner', 'root']);

/** The sheet's words. */
export const WORDS = Object.freeze({
  bar: 'xbin · first run',
  title: 'Welcome to your workspace',
  lead: 'Make your account: this browser signs in with it now, and you use it from here on.',
  username: 'Username',
  password: 'Password',
  passwordHint: `At least ${MIN_PASSWORD} characters.`,
  vault: 'The vault',
  vaultNew: 'A passphrase for the vault',
  vaultRepeat: 'The passphrase again',
  vaultLine: "It encrypts this workspace's secrets and data, and you type it again after each restart. The passphrase cannot be recovered — losing it loses the data.",
  generate: 'Generate',
  copy: 'Copy',
  copied: 'Copied',
  copyBy: "Your browser didn't let xbin copy it: it is selected in the field, copy it from there.",
  keepIt: 'Keep this passphrase somewhere safe: you type it again each time xbin restarts.',
  vaultUnlock: "The vault's passphrase",
  vaultUnlockLine: 'The vault is locked since xbin last started: its passphrase opens it again.',
  agentHostOn: 'Your host has turned on your workspace agent: it is in the top bar once you are in.',
  agentHostOff: 'Your host has turned workspace agents off in this workspace.',
  agentSet: 'An admin has set workspace agents up already: they are in the top bar once you are in.',
  primary: 'Create my account',
  token: 'The sign-in link with the token keeps working until you turn it off: admin console, user management → sign-in.',
  // page 2 (D276)
  modelTitle: 'Connect a language model',
  modelLead: 'Your workspace agent and the coding agents in your tiles work through it. Choose your provider and give xbin its API key.',
  provider: 'Provider',
  baseURL: 'Base URL',
  baseURLHint: "The provider's OpenAI-compatible API, often ending in /v1.",
  baseURLExample: 'https://api.example.com/v1',
  callsGoTo: (url) => `xbin calls ${url}.`,
  key: 'API key',
  keyHint: "Kept in the workspace's vault and never shown again.",
  keyHintOther: "Kept in the workspace's vault and never shown again. Leave it empty for a server that needs none.",
  keyPlain: "This workspace runs without a vault: the key is kept unencrypted in xbin's data on this server.",
  vaultForKey: 'The key is kept in the vault, which isn\'t set up yet: choose its passphrase here.',
  connect: 'Connect',
  connected: (who, n) => `${who} answered: it lists ${n} ${n === 1 ? 'model' : 'models'}.`,
  model: 'Default model',
  modelHint: 'The model a tile or an agent gets when it names none. An admin changes it later in the admin console: workspace → LLM.',
  continue: 'Continue',
  // a temporary demo (XBIN_TEMP_DEMO, D304): the sheet asks nothing
  demoTitle: 'Setting up your demo workspace',
  demoLead: 'This is a temporary demo: xbin makes its account and signs this browser in. There is nothing to fill in.',
  demoFailed: (why) => `The demo couldn't be set up (${why}).`,
  demoRetry: 'Try again',
  vaultLockedLeft: 'The vault is locked. Open it in the admin console, under vault.',
  noPassphrase: 'it has no passphrase yet',
  busy: {
    demo: "Making the demo's account…",
    account: 'Making your account…', signin: 'Signing this browser in…', vault: 'Setting up the vault…', agent: 'Turning on your workspace agent…', done: 'Opening your workspace…',
    key: 'Saving the key…', models: (who) => `Asking ${who} for its models…`, trying: (m) => `Trying ${m}…`, model: 'Setting the default model…', loading: 'Reading what is set up…',
  },
  leftTitle: 'Your account is ready',
  leftText: (id) => `This browser is signed in as ${id}. Left to do:`,
  vaultLeft: (why) => `The vault isn't set up (${why}). Set it up in the admin console: vault.`,
  agentLeft: (why) => `Your workspace agent isn't on (${why}). Use “set up workspace agent” in the top bar.`,
  continueLeft: 'Continue',
  madeTitle: 'Your account is made',
  madeText: (id, why) => `This browser couldn't switch to it (${why}). Sign in as ${id} with the password you chose.`,
  signIn: 'Sign in',
  errors: {
    id: 'A username is letters a–z, digits, dot, dash or underscore, starting with a letter or digit; up to 32.',
    reserved: 'That username is taken by xbin itself: choose another.',
    password: `At least ${MIN_PASSWORD} characters, please.`,
    vault: 'A passphrase, please.',
    repeat: "The two passphrases don't match.",
    unlock: "The vault's passphrase, please.",
    wrongUnlock: "That isn't the vault's passphrase.",
    offline: "xbin can't be reached. Try again in a moment.",
    unknownMade: "xbin can't be reached, so it isn't known whether your account was made. Try again: the sheet picks up where it left off.",
    nothingMade: "xbin couldn't be reached, and nothing was made. Try again.",
    taken: 'That username is taken: choose another.',
    // page 2
    key: 'The API key, please.',
    refused: (who) => `${who} refused this key. Check it, paste it again and connect.`,
    unreachable: (who, why) => `xbin couldn't reach ${who} (${why}). Check the address, and that this server can reach it.`,
    noList: (who, why) => `${who} didn't answer with a list of models (${why}). Check the address: it is the OpenAI-compatible API, often ending in /v1.`,
    empty: (who) => `${who} lists no models. Check the address, or choose another provider.`,
    model: (m, why) => `${m} didn't answer (${why}). Choose another model, or check your account with the provider.`,
    noModel: 'Choose a model, please.',
    stored: (why) => `The key can't be stored (${why}).`,
    vaultFailed: (why) => `The vault couldn't be set up (${why}). Try again here: the key is kept in it.`,
    held: (why) => `This workspace's model settings are held elsewhere (${why}): an admin sets them in the admin console, workspace → LLM.`,
  },
});

const zeroTime = (t) => !t || /^0001-01-01/.test(String(t));

/**
 * modelOwed(llm, cfg) — from GET /llm and GET /llm/config (null where
 * unread): page 2 follows page 1. Only when xbind knows of no model in
 * force (an admin's upstream, or the host's file, XBIN_LLM_CONFIG: what a
 * hosted workspace starts with) and the host's file doesn't hold the
 * connector's settings (all of them, or the connector switched off) —
 * never on what couldn't be read.
 */
export function modelOwed(llm, cfg) {
  if (!llm || llm.configured !== false) return false;
  if (cfg && cfg.configured) return false;
  const locks = (cfg && cfg.locks) || {};
  if (cfg && ((cfg.host && cfg.host.lockAll) || (locks['*'] && locks['*'].locked) || (locks.enabled && locks.enabled.locked && cfg.enabled === false))) return false;
  return true;
}

/**
 * plan({vault, llm, ws, cfg}) — from GET /vault-status, GET /llm, GET
 * /delegate/workspace and GET /llm/config (null where unread) — what page
 * 1 asks and what follows it:
 *   vault  'new' (a passphrase and its repeat) | 'unlock' (one) | ''
 *   plain  the vault runs in plaintext mode (no vault: secrets in the clear)
 *   model  page 2 follows (modelOwed)
 *   agent  {kind, body?} as the flow's last step does it (agentPlan), with
 *          the model page 2 brings counted in
 *   line   the sentence page 1 says of the workspace agent ('' none): only
 *          what the host or an admin decided
 */
export function plan({ vault = null, llm = null, ws = null, cfg = null } = {}) {
  const mode = vault && vault.mode;
  const v = mode === 'unconfigured' ? 'new' : mode === 'sealed' ? 'unlock' : '';
  const model = modelOwed(llm, cfg);
  const agent = agentPlan(model ? { configured: true } : llm, ws);
  const line = { 'host-on': WORDS.agentHostOn, 'host-off': WORDS.agentHostOff, set: WORDS.agentSet }[agent.kind] || '';
  return { vault: v, plain: mode === 'plaintext', model, agent, line, primary: WORDS.primary };
}

/**
 * agentPlan(llm, ws): the workspace agent at the end of the flow —
 *   offer     PUT /delegate/workspace body: never switched ({enabled: true,
 *             who: "me"}), or on with nobody given one ({who: "me"}) —
 *             "everyone" is never chosen here
 *   host-on   the host's file gives admins (or everyone) one: nothing to do
 *   host-off  the host's file turns agents off
 *   no-model  no model: nothing (an xbind whose page 2 couldn't run)
 *   set       an admin switched it already: left as they set it
 *   none      this xbind ships no workspace agent (or it couldn't be read)
 */
export function agentPlan(llm, ws) {
  if (!ws || !ws.agent) return { kind: 'none' };
  const locks = ws.locks || {};
  if (locks.enabled && !ws.enabled) return { kind: 'host-off' };
  if (!(llm && llm.configured)) return { kind: 'no-model' };
  const who = ws.who || {};
  if (locks.enabled) return locks.who ? { kind: 'host-on' } : { kind: 'offer', body: { who: 'me' } }; // on by the host; who is ours to say
  if (zeroTime(ws.at)) return { kind: 'offer', body: { enabled: true, who: 'me' } }; // never switched: the one state this turns it on in
  if (ws.enabled && !who.chosen) return { kind: 'offer', body: { who: 'me' } };
  return { kind: 'set' };
}

/** idError(id): '' or why it can't be a username — exactly what POST /users refuses of a new account's id. */
export function idError(id) {
  const s = String(id || '');
  if (RESERVED.has(s)) return WORDS.errors.reserved;
  if (!ID.test(s)) return WORDS.errors.id;
  return '';
}

/**
 * check(fields, plan, only): {field: message} for what can be told before
 * anything is sent — fields {id, password, vault, repeat}; only, a field
 * name, checks that one alone (Enter in it, or the username as it is typed).
 */
export function check(f, p, only = '') {
  const e = {};
  const want = (k) => !only || only === k;
  if (want('id')) { const why = idError(String(f.id || '').trim()); if (why) e.id = why; }
  if (want('password') && [...String(f.password || '')].length < MIN_PASSWORD) e.password = WORDS.errors.password;
  Object.assign(e, vaultCheck(f, p && p.vault, only));
  return e;
}

function vaultCheck(f, vault, only) {
  const e = {};
  const want = (k) => !only || only === k;
  if (vault === 'new') {
    if (want('vault') && !f.vault) e.vault = WORDS.errors.vault;
    if (want('repeat') && f.vault && f.repeat !== f.vault) e.repeat = WORDS.errors.repeat;
  }
  if (vault === 'unlock' && want('vault') && !f.vault) e.vault = WORDS.errors.unlock;
  return e;
}

/**
 * checkModel(fields, p2, only): page 2's — fields {provider, url, key,
 * vault, repeat}; p2 {vault}: the base URL "Other" names, a key where the
 * provider needs one, the vault's fields when it must be set up or opened
 * first.
 */
export function checkModel(f, p2, only = '') {
  const e = {};
  const want = (k) => !only || only === k;
  const pv = providerOf(f.provider);
  if (want('url') && pv.id === 'other') { const why = validBaseURL(f.url); if (why) e.url = `${why[0].toUpperCase()}${why.slice(1)}.`; }
  if (want('key') && pv.needsKey && !String(f.key || '').trim()) e.key = WORDS.errors.key;
  Object.assign(e, vaultCheck(f, p2 && p2.vault, only));
  return e;
}

// ---- the vault's passphrase ----

/** The passphrase's letters: lowercase a–z and digits without 0/o and 1/l/i — 31, each read one way. */
export const PASS_ALPHABET = 'abcdefghjkmnpqrstuvwxyz23456789';
/** The bits a generated passphrase holds: 20 letters of 31 (≈ 99.1). */
export const PASS_BITS = 20 * Math.log2(PASS_ALPHABET.length);

/**
 * newPassphrase(random): five groups of four letters of PASS_ALPHABET,
 * dash-separated ("k7m2-…"), each letter uniform — random(n) gives n
 * random bytes (crypto.getRandomValues by default); a byte past the last
 * whole multiple of 31 is dropped, never folded.
 */
export function newPassphrase(random = (n) => globalThis.crypto.getRandomValues(new Uint8Array(n))) {
  const n = PASS_ALPHABET.length, top = 256 - (256 % n);
  const out = [];
  while (out.length < 20) {
    for (const b of random(32)) if (b < top && out.length < 20) out.push(PASS_ALPHABET[b % n]);
  }
  return [0, 4, 8, 12, 16].map((i) => out.slice(i, i + 4).join('')).join('-');
}

// ---- page 2: the provider ----

/**
 * PROVIDERS — page 2's presets: only providers xbin's LLM connector is
 * documented to work with (docs/llm.md: OpenAI's API is its example
 * upstream; OpenRouter's cost and reasoning reports are read; the SDK's and
 * the connector's tests use both addresses), then "Other" — any
 * OpenAI-compatible base URL. prefer: models to preselect, in order, when
 * listed.
 */
export const PROVIDERS = Object.freeze([
  Object.freeze({ id: 'openai', label: 'OpenAI', name: 'openai', baseURL: 'https://api.openai.com/v1', needsKey: true, prefer: Object.freeze(['gpt-5', 'gpt-5-mini']) }),
  Object.freeze({ id: 'openrouter', label: 'OpenRouter', name: 'openrouter', baseURL: 'https://openrouter.ai/api/v1', needsKey: true, prefer: Object.freeze(['openai/gpt-5', 'openai/gpt-5-mini']) }),
  Object.freeze({ id: 'other', label: 'Other', name: '', baseURL: '', needsKey: false, prefer: Object.freeze([]) }),
]);
/** providerOf(id) → the preset (OpenAI for an unknown id). */
export const providerOf = (id) => PROVIDERS.find((p) => p.id === id) || PROVIDERS[0];

/**
 * upstreamName(baseURL): the upstream's name an address gives — the
 * host's first label without "api."/"www." (api.deepseek.com → deepseek),
 * "local" for an IP address or localhost; "provider" when nothing of it
 * makes a name (internal/llm's rule: a–z, 0–9, . _ -, at most 40, not xbin).
 */
export function upstreamName(baseURL) {
  let host = '';
  try { host = new URL(String(baseURL || '').trim()).hostname.toLowerCase(); } catch { return 'provider'; }
  if (!host) return 'provider';
  if (host === 'localhost' || /^[\d.]+$/.test(host) || host.includes(':') || host.startsWith('[')) return 'local';
  const labels = host.split('.').filter(Boolean);
  while (labels.length > 1 && (labels[0] === 'api' || labels[0] === 'www')) labels.shift();
  const name = (labels[0] || '').replace(/[^a-z0-9._-]/g, '').replace(/^[^a-z0-9]+/, '').slice(0, 40);
  return !name || name === 'xbin' ? 'provider' : name;
}

/** modelsOf(list, name): GET /llm/v1/models' models of upstream `name` → [{id (its own), created}], in the list's order. */
export function modelsOf(list, name) {
  const pre = `${name}/`;
  return ((list && list.data) || []).filter((m) => m && typeof m.id === 'string' && m.id.startsWith(pre) && m.owned_by !== 'alias')
    .map((m) => ({ id: m.id.slice(pre.length), created: Number(m.created) || 0 }));
}

// models a person doesn't chat with: embeddings, speech, images, moderation, search
const NOT_CHAT = /embed|whisper|tts|transcribe|dall-e|image|audio|realtime|moderation|search|speech|sora|computer-use|davinci|babbage|instruct|rerank/;
// a dated snapshot of a model listed under its own name too (gpt-5-2025-08-07, gpt-4-0613)
const SNAPSHOT = /-\d{4}-?\d{2}-?\d{2}$|-\d{4}$/;

/**
 * pickModel(models, prefer): the model to preselect, from modelsOf() —
 * the first of prefer that is listed; else, of the models one chats with
 * (no embeddings, speech, images…) and no dated snapshots, the newest by
 * `created`, the list's order breaking ties; else the list's first. ''
 * for none.
 */
export function pickModel(models, prefer = []) {
  const ms = (models || []).filter((m) => m && m.id);
  if (!ms.length) return '';
  for (const p of prefer || []) if (ms.some((m) => m.id === p)) return p;
  const chat = ms.filter((m) => !NOT_CHAT.test(m.id.toLowerCase()) && !SNAPSHOT.test(m.id));
  const pool = chat.length ? chat : ms;
  let best = pool[0];
  for (const m of pool) if ((m.created || 0) > (best.created || 0)) best = m;
  return best.id;
}

/**
 * connectError(step, answer, who, other): where page 2 says a refusal, and
 * how — {field: 'key' | 'url' | 'vault' | 'model' | 'form', text}.
 *   step 'upstream'  PUT /llm/upstreams/{name}: answer {status, error}
 *   step 'models'    GET /llm/v1/models: {status, error} when xbind
 *                    refused the call; {listError} — the provider's own
 *                    failure as xbind read it ("401 Unauthorized: …", a
 *                    transport error); {empty: true} — it lists none
 *   step 'test'      POST /llm/upstreams/{name}/test {model}: {status,
 *                    error, model} when xbind refused the call; {result}
 *                    — its TestResult {ok, status, error, model}: the
 *                    provider's answer to a one-token call
 * who: the provider's label, or the address's host for "Other"; other:
 * the provider is "Other" — what is about the address goes under its field.
 */
export function connectError(step, a = {}, who = '', other = false) {
  const where = other ? 'url' : 'form', E = WORDS.errors;
  if (step === 'models' && a.empty) return { field: where, text: E.empty(who) };
  if (step === 'models' && a.listError) {
    const why = String(a.listError), st = /^(\d{3})\b/.exec(why);
    if (st && (st[1] === '401' || st[1] === '403')) return { field: 'key', text: E.refused(who) };
    if (st || /not a model list/.test(why)) return { field: where, text: E.noList(who, why) };
    return { field: where, text: E.unreachable(who, why) }; // no HTTP answer at all: the address, the network
  }
  if (step === 'test' && a.result) {
    const t = a.result, why = t.error || `error ${t.status}`;
    if (t.status === 401 || t.status === 403) return { field: 'key', text: E.refused(who) };
    if (!t.status) return { field: 'model', text: E.unreachable(who, why) };
    return { field: 'model', text: E.model(t.model || a.model || 'The model', why) };
  }
  // xbind refused the call itself
  const why = a.error || `error ${a.status}`;
  if (!a.status) return { field: 'form', text: E.offline };
  if (a.status === 409 && /vault/i.test(why)) return { field: 'vault', text: E.stored(why) };
  if (step === 'test') return { field: 'model', text: E.model(a.model || 'The model', why) };
  if (a.status === 409) return { field: 'form', text: E.held(why) };
  if (step === 'upstream' && a.status === 400 && /url|address|scheme|host/i.test(why)) return { field: where, text: why };
  if (step === 'upstream' && a.status === 400 && /\bkey\b/i.test(why)) return { field: 'key', text: why };
  return { field: 'form', text: why };
}

/** owes(value, id): OWED_KEY's value says this browser owes account `id` its page 2. */
export const owes = (value, id) => !!value && !!id && String(value) === String(id);

// ---- page 1's refusals ----

/**
 * lostAccount({status, bootstrap, ids, id}): what to do when POST /users
 * didn't answer (status 0) or answered 409 on the id — a retry after a
 * lost answer — read again before anything is said: bootstrap from GET
 * /first-run, ids from GET /users (null where unread). → 'swap' (the
 * account is there: on to the swap with the password just typed, which
 * tells whether it is this attempt's), 'nothing' (known: nothing was made),
 * 'taken' (the 409 stands), 'unknown' (xbind still can't be reached).
 */
export function lostAccount({ status = 0, bootstrap = null, ids = null, id = '' } = {}) {
  const there = Array.isArray(ids) ? ids.includes(id) : bootstrap === true ? false : null;
  if (there === true) return 'swap';
  if (there === null) return 'unknown';
  return status === 409 ? 'taken' : 'nothing';
}

/**
 * fieldOf(step, status, message): where a refusal goes — 'id',
 * 'password', 'vault' or 'form'. step: account (POST /users), vault.
 */
export function fieldOf(step, status, message) {
  const m = String(message || '').toLowerCase();
  if (step === 'vault') return 'vault';
  if (step !== 'account') return 'form';
  if (status === 409 || /already exists|reserved|invalid id|\bid\b/.test(m)) return 'id';
  if (/password/.test(m)) return 'password';
  return 'form';
}
