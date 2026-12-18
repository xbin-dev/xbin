// model/harness-signins.js — a coding agent's sign-ins in words both views
// draw (D179; API.md "Coding agents" → "Signing in", "Saved sign-ins"):
//
//   - the guided sign-in on a sign-in card (guidedOf, guidedWords): the
//     provider's own CLI runs in the sandbox (Claude Code's `claude auth
//     login`), the page offers its link — Open sign-in page ↗, Copy link —
//     and takes the code it shows (Finish); "Remember for my other
//     sandboxes" runs `claude setup-token` instead and keeps the token as a
//     saved sign-in the backend holds — it never reaches the page;
//   - saved sign-ins (signinsOf, signinGroups, statusOf, keyFor): a
//     person's own, named per coding agent ("Personal", "Work"), one the
//     default; a key or token pasted, renamed, made the default, forgotten
//     — only in a person's own partition (an unpartitioned agent says why;
//     the shared space has none);
//   - a conversation's account (accountOf, sourceOf): the harness chip's
//     "using Work" and the switch menu — the default, another saved
//     sign-in, or the sandbox's own; the one in use marked, the ones that
//     can't be switched to shown with why (D361).
//
// Pure (no DOM, no lit): node-tested in hack/agent-template-harness-signins.test.mjs.
import { partitionState } from './partition.js';
import { nameOf, HARNESSES } from './harness.js';

const DAY = 86400000;
export const WARN_DAYS = 14;

// signinsOf: GET /prefs/harness-signins (null: not read yet) →
// {loaded, available, why, list, harnesses, warnDays}.
export function signinsOf(r) {
  if (!r) return { loaded: false, available: false, why: '', list: [], harnesses: {}, warnDays: WARN_DAYS };
  return {
    loaded: true, available: !!r.available, why: String(r.why || ''),
    list: Array.isArray(r.signins) ? r.signins : [], harnesses: r.harnesses && typeof r.harnesses === 'object' ? r.harnesses : {},
    warnDays: Number(r.warnDays) || WARN_DAYS,
  };
}

const fmtDate = (ms) => new Date(ms).toISOString().slice(0, 10);

// statusOf: a saved sign-in's state — {state: ok | expiring | expired |
// refused, tone: ok | warn | bad, text} (now: ms).
export function statusOf(s, now = Date.now(), warnDays = WARN_DAYS) {
  if (!s) return { state: 'ok', tone: 'ok', text: '' };
  if (s.refusedAt) return { state: 'refused', tone: 'bad', text: 'refused — sign in again' };
  if (s.expiresAt && now >= s.expiresAt) return { state: 'expired', tone: 'bad', text: 'expired — sign in again' };
  if (s.expiresAt && now + warnDays * DAY >= s.expiresAt) {
    const d = Math.max(1, Math.ceil((s.expiresAt - now) / DAY));
    return { state: 'expiring', tone: 'warn', text: `expires in ${d} day${d === 1 ? '' : 's'} — sign in again soon` };
  }
  return { state: 'ok', tone: 'ok', text: s.expiresAt ? `valid until ${fmtDate(s.expiresAt)}` : 'saved' };
}

// usable: a saved sign-in a conversation can start with (not refused or expired).
export const usable = (s, now = Date.now()) => !!s && !s.refusedAt && !(s.expiresAt && now >= s.expiresAt);

// keyLabel: what a saved sign-in is — "Claude subscription token (claude
// setup-token)", "OpenAI API key" — from its harness's keys.
export function keyLabel(st, s) {
  const keys = (st.harnesses[s.harness] || {}).keys || [];
  const k = keys.find((x) => x.env === s.env);
  return (k && k.label) || (s.kind === 'setup-token' ? 'subscription token' : 'API key');
}

const harnessName = (st, id) => (st.harnesses[id] || {}).name || HARNESSES[id]?.name || id;

// signinGroups: the Coding-agent sign-ins section — one group per coding
// agent that takes saved sign-ins: {harness, name, mint, keys, rows: [{id,
// name, what, isDefault, status}]}. Coding agents with none saved come
// after the ones with some.
export function signinGroups(st, now = Date.now()) {
  const ids = Object.keys(st.harnesses);
  const groups = ids.map((id) => ({
    harness: id, name: harnessName(st, id), mint: !!st.harnesses[id].mint, keys: st.harnesses[id].keys || [],
    rows: st.list.filter((s) => s.harness === id).map((s) => ({
      id: s.id, name: s.name, what: keyLabel(st, s), isDefault: !!s.isDefault, status: statusOf(s, now, st.warnDays),
      env: s.env, mintedAt: s.mintedAt || 0,
    })),
  }));
  return [...groups.filter((g) => g.rows.length), ...groups.filter((g) => !g.rows.length)];
}

// keyFor: the key of harness's keys a pasted value goes to (the backend's
// acp.Provider.KeyFor): the first whose prefix it starts with, else one
// with none — null when the person must say which (opencode's keys).
export function keyFor(st, harness, value) {
  const keys = (st.harnesses[harness] || {}).keys || [];
  const v = String(value || '').trim();
  return keys.find((k) => k.prefix && v.startsWith(k.prefix)) || keys.find((k) => !k.prefix) || null;
}

// expiringCount: saved sign-ins that want attention (expiring, expired, refused).
export const attention = (st, now = Date.now()) => st.list.filter((s) => statusOf(s, now, st.warnDays).state !== 'ok').length;

// --- a conversation's account ---------------------------------------------------------

// live: an adapter runs for h — what it uses is what it started with.
const liveOf = (h) => h.state === 'ready' || h.state === 'working' || h.state === 'starting' || h.state === 'login';

// sourceOf: the sign-in a coding agent's summary h runs on — while its
// adapter runs, the saved sign-in it started with — else the one its next
// start takes, as the backend's start judges it (credPick): the pick, the
// default for "default"; one forgotten, refused or expired, or none where
// no saved sign-in may go in (signin.savedWhy, D361), is the sandbox's own.
// {id, name} of a saved sign-in, or null (the sandbox's own); undefined
// when it can't be told (no saved sign-ins read). A summary with no state
// is taken as running (what its snapshot says is what it uses).
export function sourceOf(h, st, now = Date.now()) {
  const sg = (h && h.signin) || {};
  const using = sg.using && sg.using.id ? sg.using : null;
  if (!h || !h.state || liveOf(h)) return using ? { id: using.id, name: using.name || '' } : null;
  const pick = sg.pick || 'default';
  if (pick === 'sandbox' || sg.savedWhy) return null;
  if (!st || !st.loaded) return undefined;
  const mine = st.list.filter((s) => s.harness === h.provider);
  const s = pick === 'default' ? mine.find((x) => x.isDefault) : mine.find((x) => x.id === pick);
  return s && usable(s, now) ? { id: s.id, name: s.name } : null;
}

// accountOf: the harness chip's account for a coding agent's summary h —
// {shown, label, warn, busy, savedWhy, choices: [{value, label, current,
// inUse, disabled, why}]}; shown only in a person's own partition, where h
// carries `signin` and saved sign-ins exist (st: signinsOf). value is what
// PUT /runs/{id}/harness/signin takes: "default", "sandbox" or an id;
// current is the conversation's pick, inUse the account its running adapter
// signed in with (D361). Not selectable: a refused or expired one, every
// saved one where none may go into this conversation's sandbox (savedWhy,
// the backend's word), and all of them while a turn runs (busy: the backend
// refuses a switch then).
export function accountOf(h, st, now = Date.now()) {
  const sg = h && h.signin;
  if (!sg || !st || !st.available) return { shown: false, label: '', warn: '', busy: '', savedWhy: '', choices: [] };
  const mine = st.list.filter((s) => s.harness === h.provider);
  const def = mine.find((s) => s.isDefault) || null;
  const using = sg.using || null;
  const pick = sg.pick || 'default';
  const savedWhy = String(sg.savedWhy || '');
  const live = liveOf(h);
  const busy = h.state === 'working' ? `${h.name || 'it'} is at work — switch once its turn is over` : '';
  let label = '';
  if (using && live) label = using.name ? `using ${using.name}` : 'using a forgotten sign-in';
  else if (live) label = 'this sandbox\'s sign-in';
  else {
    const s = sourceOf(h, st, now);
    label = s ? s.name : (mine.length || pick === 'sandbox' ? 'this sandbox\'s sign-in' : '');
  }
  const warnOf = (s) => (s ? statusOf(s, now, st.warnDays) : null);
  const cur = using && mine.find((s) => s.id === using.id);
  const w = warnOf(cur);
  const inUse = (value) => live && (using ? !!using.id && value === using.id : value === 'sandbox');
  const choices = [
    { value: 'default', label: def ? `Default (${def.name})` : 'Default (none saved: this sandbox\'s)', current: pick === 'default', inUse: false,
      disabled: !!busy, why: def && savedWhy ? 'here: this sandbox\'s own' : '' },
    ...mine.map((s) => {
      const ss = statusOf(s, now, st.warnDays);
      const ok = usable(s, now);
      const why = !ok ? ss.text : savedWhy ? 'not in this sandbox' : ss.state === 'expiring' ? ss.text : '';
      return { value: s.id, label: s.name, current: pick === s.id, inUse: inUse(s.id), disabled: !ok || !!savedWhy || !!busy, why };
    }),
    { value: 'sandbox', label: 'This sandbox\'s own sign-in', current: pick === 'sandbox', inUse: inUse('sandbox'), disabled: !!busy, why: '' },
  ];
  return { shown: true, label, warn: w && w.state !== 'ok' ? `${cur.name}: ${w.text}` : '', busy, savedWhy, choices };
}

// switchWords: what a switch says while it goes, and once the backend took it.
export const switchWords = (name, choice) => `Switched to ${choice ? choice.label : 'it'} — ${name} resumes this conversation with it at your next message.`;

// --- the guided sign-in ------------------------------------------------------------------

// rememberOf: may this card's guided sign-in mint a saved sign-in
// (Remember)? {offered, why}: only in a person's own partition, for a coding
// agent whose CLI can (entry.login.mint: claude's setup-token), in a
// sandbox of theirs no one else uses (the backend's gate says so too).
export function rememberOf(c, { entry = null, row = null, me = '', state = partitionState() } = {}) {
  const who = typeof me === 'string' ? me : (me && me.user) || '';
  if (state !== 'user') return { offered: false, why: '' };
  if (!entry || !entry.login || !entry.login.mint) return { offered: false, why: '' };
  if (c.shared) return { offered: false, why: `Remember works only in a sandbox of your own that no one else uses — ${c.sandbox.name} is shared.` };
  const owner = (row && row.owner && row.owner.user) || '';
  if (row && owner && who && owner !== who) return { offered: false, why: `Remember works only in a sandbox of your own — ${c.sandbox.name} is ${owner}'s.` };
  return { offered: true, why: '' };
}

// The mint each coding agent's Remember runs, as the card names it.
const MINT = { claude: 'setup-token' };

// NO_PARTITIONS: why an agent without a person's partition saves no sign-in, and what changes that.
export const NO_PARTITIONS = 'Saved sign-ins live only in a person\'s own partition, which this agent doesn\'t give — with partitions on, one saved sign-in serves every big task.';

/**
 * taskSigninOf: a project task's sign-in card (D221) — its first offer, where
 * a saved sign-in may go into the task's sandbox (the park's login.save, the
 * partition, the Remember rules): sign in ONCE for every big task — the
 * guided sign-in with Remember, made the default (Claude Code: setup-token),
 * or, for a coding agent with no mint, a key pasted and saved — and the
 * one-off sign-in second, with its caveat; where none may, why, and the
 * one-off alone. {primary: 'mint' | 'paste' | 'once', title, hint, why,
 * keys, once: {title, hint}}. c: signIn(); entry: the catalog's; st: signinsOf.
 */
export function taskSigninOf(c, { entry = null, st = null, state = partitionState() } = {}) {
  const once = { title: 'Sign in for this task only', hint: 'It stays in this task\'s sandbox — the next big task asks again.' };
  const out = { primary: 'once', title: '', hint: '', why: '', keys: [], once };
  if (!c) return out;
  if (state !== 'user') return { ...out, why: NO_PARTITIONS };
  if (c.save && !c.save.ok) return { ...out, why: c.save.why ? `No saved sign-in goes in here: ${c.save.why}.` : '' };
  const mint = !!(entry && entry.login && entry.login.mint);
  if (mint && c.guided) {
    if (!c.remember.offered) return { ...out, why: c.remember.why };
    const how = MINT[c.provider] ? `${c.name}: ${MINT[c.provider]}` : c.name;
    return { ...out, primary: 'mint', title: 'Sign in once for every big task',
      hint: `Saves a long-lived sign-in (${how}) in your partition — this task and every later big task start signed in with it.` };
  }
  const keys = ((st && st.harnesses && st.harnesses[c.provider]) || {}).keys || [];
  if (keys.length && !c.shared) {
    return { ...out, primary: 'paste', keys, title: 'Save a key for every big task',
      hint: `Kept in your partition (never in a sandbox) — this task and every later big task start signed in with it.` };
  }
  return out;
}

// guidedOf: whether the card offers the guided sign-in — the provider has
// one (GET /harnesses' login.guided) and the card talks.
export const guidedOf = (c, entry) => !!(c && c.talk && !c.gone && !c.ask && entry && entry.login && entry.login.guided);

// A guided sign-in's state, per park (the views keep it; never a code or a
// token): {phase: idle | starting | waiting | finishing | done, url, paste,
// remember, name, err, msg}.
export const newGuided = () => ({ phase: 'idle', url: '', paste: false, remember: false, name: '', err: '', msg: '' });

// guidedStarted / guidedFailed / guidedFinished: the transitions, from the
// backend's answers (POST …/authenticate {method: "guided"}).
export function guidedStarted(g, r) {
  const s = (r && r.signin) || {};
  return { ...g, phase: s.url ? 'waiting' : 'idle', url: isHttps(s.url) ? s.url : '', paste: !!s.paste, err: s.url ? '' : 'No sign-in link came.', msg: '' };
}
export function guidedFailed(g, e) {
  const status = e && e.status;
  // a malformed code: the CLI asks again — the link stands
  if (status === 409 && g.phase === 'finishing') return { ...g, phase: 'waiting', err: e.message, msg: '' };
  return { ...g, phase: 'idle', url: '', paste: false, err: (e && e.message) || String(e), msg: '' };
}
export function guidedFinished(g, r, name) {
  const saved = r && r.saved;
  return { ...g, phase: 'done', err: '', url: '',
    msg: saved ? `Signed in to ${name} — saved as ${saved.name} for your other sandboxes. Sending your message again…` : `Signed in to ${name}. Sending your message again…` };
}

// guidedWords: what the card says in a phase — {status, start, finish, busy}.
export function guidedWords(g, c) {
  const name = c.name;
  switch (g.phase) {
    case 'starting': return { status: `Starting ${name}'s sign-in in ${c.sandbox.name}…`, busy: true };
    case 'waiting': return { status: g.err || (g.paste ? 'Open the sign-in page, sign in, then paste the code it shows here.' : 'Open the sign-in page and sign in.'), busy: false };
    case 'finishing': return { status: `Checking the code with ${name}…`, busy: true };
    case 'done': return { status: g.msg, busy: false };
  }
  return { status: g.err || '', busy: false, start: g.remember ? `Sign in and remember` : `Sign in to ${name}` };
}

// shownMethods: a sign-in card's methods as the views draw them — beside the
// guided sign-in one terminal ("Use a terminal instead": they all run the
// session's one sign-in command), else every method.
export const shownMethods = (c) => (c && c.guided
  ? c.methods.filter((m, i) => m.kind !== 'terminal' || c.methods.findIndex((x) => x.kind === 'terminal') === i)
  : (c && c.methods) || []);

// cleanCode: a pasted code as the CLI reads it — one line, nothing but what
// a code is made of (xbind's chat kit's, /vendor/chat/ask.js, D224).
export { cleanCode } from '/vendor/chat/ask.js';

// isHttps: a page the views may open.
export const isHttps = (u) => /^https:\/\/[^\s]+$/i.test(String(u || ''));

// nameFor: the name a Remember starts with (the field's placeholder): the
// harness's first is Personal.
export const nameFor = (st, harness) => (st.list.some((s) => s.harness === harness) ? '' : 'Personal');

export { nameOf };

// usageLine: the account and plan usage the coding agent of h reported for
// what it runs on (GET /prefs/harness-usage, D360 — the backend keeps
// what its adapters say; a person's own partition only) → {shown, plan,
// account, meter: {label, amount, tone, reset} | null, exceeded: {text,
// reset} | null, note}. The words are xbind's (web/agent-usage-words.js):
// a setup-token names no email and has no usage before a turn; a key has
// no plan usage; separate elements, no middle dot. Its source is the
// account line's (sourceOf, st: signinsOf): after a switch, the one the
// next start takes — never the previous account's meters under the new
// one's name (D361).
export function usageLine(h, usage, now = Date.now(), st = null) {
  const none = { shown: false, plan: '', account: '', meter: null, exceeded: null, note: '' };
  if (!h || !Array.isArray(usage)) return none;
  const using = h.signin && h.signin.using;
  const src = sourceOf(h, st, now);
  const key = src === undefined ? (using && using.id ? `saved:${using.id}` : `sandbox:${h.provider}`)
    : src ? `saved:${src.id}` : `sandbox:${h.provider}`;
  const s = usage.find((u) => u && u.key === key);
  if (!s) return none;
  const span = (ms) => { const m = Math.max(1, Math.round(ms / 60000)); if (m < 60) return `${m} min`; const hh = Math.floor(m / 60), mm = m % 60; if (hh < 24) return mm ? `${hh} h ${mm} min` : `${hh} h`; const d = Math.round(hh / 24); return d === 1 ? '1 day' : `${d} days`; };
  const reset = (iso) => { const t = iso ? Date.parse(iso) : NaN; return Number.isFinite(t) ? (t <= now ? 'resets now' : `resets in ${span(t - now)}`) : ''; };
  const a = s.account || null;
  const key_ = !!a && (a.kind === 'api_key' || /\b(API key|access token)$/i.test(a.label || ''));
  let meter = null;
  const rank = { bad: 2, warn: 1, ok: 0 };
  for (const p of (s.quota && s.quota.pools) || []) {
    for (const m of p.meters || []) {
      if (m.usedPercent == null) continue;
      const tone = m.status === 'exceeded' || m.usedPercent >= 100 ? 'bad' : m.status === 'warning' || m.usedPercent >= 80 ? 'warn' : 'ok';
      const c = { label: m.label || m.meterId, amount: `${Math.round(m.usedPercent)}%`, tone, reset: reset(m.resetsAt), fill: m.usedPercent };
      if (!meter || rank[tone] > rank[meter.tone] || (rank[tone] === rank[meter.tone] && c.fill > meter.fill)) meter = c;
    }
  }
  const ex = s.exceeded && !(s.exceeded.resetsAt && Date.parse(s.exceeded.resetsAt) <= now) ? { text: 'Plan limit reached', reset: reset(s.exceeded.resetsAt) } : null;
  const token = !!a && a.description === 'OAuth token';
  const note = key_ ? 'an API key has no plan usage' : !meter && token ? 'usage appears after the first turn' : '';
  return { shown: true, plan: a ? a.label : '', account: a ? a.email || a.name || '' : '', meter: key_ ? null : meter, exceeded: ex, note };
}
