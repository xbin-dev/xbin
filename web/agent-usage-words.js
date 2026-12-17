/**
 * agent-usage-words.js — the words for a person's coding agents' account
 * and plan usage (D360; docs/agent-signins.md "Plan usage and the
 * account"): what GET /agent/usage's snapshot reads as in Settings → You
 * → Coding agents, the Agent tab's header and the app. Pure (no DOM, no
 * lit): <bx-agent-usage> (agent-usage.js) draws it; XbinCore's
 * AgentUsageWords is its port, held to it by the vectors
 * native/tools/usage-words.mjs writes (hack/agent-usage.test.mjs fails
 * while they are stale).
 *
 * Honest about what can't be shown: a saved Claude token (a setup-token,
 * scope inference only) has no email and no usage until a turn ran — it
 * reads "Claude subscription" and "usage appears after the first turn";
 * an API key has no plan usage; a snapshot says how old it is. Separate
 * elements, never a "·" between them.
 */

export const USAGE = Object.freeze({
  tokenPlan: 'Claude subscription',
  tokenNoUsage: 'usage appears after the first turn',
  keyNoUsage: 'an API key has no plan usage',
  noUsageYet: 'no usage reported yet',
  signedOut: 'not signed in',
  exceeded: 'Plan limit reached',
  showEmail: "Show my account's email",
  showEmailAbout: 'On this device: your coding agents\' sign-ins show the account\'s email (else its name). Off, they show the plan alone — for a shared screen.',
  usageTitle: 'Plan usage, as the coding agent last reported it',
});

/** isKey: a sign-in kind or an account kind that is an API key. */
const isKey = (kind) => kind === 'api-key' || kind === 'api_key';

/** keyAccount(a): an account the agent names as a key (claude-agent-acp's kind api_key; codex-acp's "OpenAI API key", "… personal access token"). */
const keyAccount = (a) => !!a && (isKey(a.kind) || /\b(API key|access token)$/i.test(a.label || ''));

/** spanWords(ms): "45 min", "3 h 10 min", "4 days" — a positive span, coarse past a day. */
export function spanWords(ms) {
  const min = Math.max(1, Math.round(ms / 60000));
  if (min < 60) return `${min} min`;
  const h = Math.floor(min / 60), m = min % 60;
  if (h < 24) return m ? `${h} h ${m} min` : `${h} h`;
  const d = Math.round(h / 24);
  return d === 1 ? '1 day' : `${d} days`;
}

/** resetWords(iso, now): "resets in 2 h 14 min"; "resets now" once past; "" without a time. */
export function resetWords(iso, now) {
  const t = iso ? Date.parse(iso) : NaN;
  if (!Number.isFinite(t)) return '';
  return t <= now ? 'resets now' : `resets in ${spanWords(t - now)}`;
}

/** seenWords(ms, now): "seen just now", "seen 12 min ago", "seen 3 h ago", "seen 2 days ago"; "" without a time. */
export function seenWords(ms, now) {
  if (!ms) return '';
  const d = now - ms;
  if (d < 60000) return 'seen just now';
  return `seen ${spanWords(d)} ago`;
}

/** windowWords(w): an ISO 8601 window as a short name: PT5H → "5h", P7D → "weekly", P1M → "monthly". */
export function windowWords(w) {
  const m = /^P(?:(\d+)([DWMY]))?(?:T(\d+)([HMS]))?$/.exec(w || '');
  if (!m) return '';
  if (m[3]) return `${m[3]}${m[4].toLowerCase()}`;
  if (m[2] === 'D' && m[1] === '7') return 'weekly';
  if (m[2] === 'W' && m[1] === '1') return 'weekly';
  if (m[2] === 'M' && m[1] === '1') return 'monthly';
  return m[2] ? `${m[1]}${m[2].toLowerCase()}` : '';
}

/** meterLabel(m): the adapter's own label, else its window's, else its id. */
export const meterLabel = (m) => (m && (m.label || windowWords(m.window) || m.meterId)) || '';

/** amountWords(m): "64%", or "12.4 / 50 USD", or "380 credits left"; "" when it reports none. */
export function amountWords(m) {
  if (m.usedPercent != null) return `${Math.round(m.usedPercent)}%`;
  const unit = m.unit ? ` ${m.unit}` : '';
  if (m.used != null && m.limit != null) return `${m.used} / ${m.limit}${unit}`;
  if (m.remaining != null) return `${m.remaining}${unit} left`;
  if (m.used != null) return `${m.used}${unit} used`;
  return '';
}

/** tone(m): bad (exceeded, at or over 100%), warn (warning, 80% and up), ok. */
export function tone(m) {
  if (m.status === 'exceeded' || (m.usedPercent != null && m.usedPercent >= 100)) return 'bad';
  if (m.status === 'warning' || (m.usedPercent != null && m.usedPercent >= 80)) return 'warn';
  return 'ok';
}

/** fill(m): 0–100, how full a bar draws (null: no bar — an amount without a limit). */
export function fill(m) {
  if (m.usedPercent != null) return Math.max(0, Math.min(100, m.usedPercent));
  if (m.used != null && m.limit) return Math.max(0, Math.min(100, (m.used / m.limit) * 100));
  return null;
}

/** meters(snap, now): the meters that say something, in the agent's order: {pool, id, label, amount, fill, tone, reset}. */
export function meters(snap, now) {
  const out = [];
  for (const p of (snap && snap.quota && snap.quota.pools) || []) {
    for (const m of p.meters || []) {
      const amount = amountWords(m);
      if (!amount) continue;
      out.push({ pool: p.poolId, id: m.meterId, label: meterLabel(m), amount, fill: fill(m), tone: tone(m), reset: resetWords(m.resetsAt, now) });
    }
  }
  return out;
}

/** binding(snap, now): the meter closest to its limit (an exceeded one first; ties: the first); null without one. */
export function binding(snap, now) {
  const rank = { bad: 2, warn: 1, ok: 0 };
  let best = null;
  for (const m of meters(snap, now)) {
    if (!best || rank[m.tone] > rank[best.tone] || (rank[m.tone] === rank[best.tone] && (m.fill ?? -1) > (best.fill ?? -1))) best = m;
  }
  return best;
}

/** accountWords(snap, showEmail): the account's email (when shown), else its name, else the organisation; "". */
export function accountWords(snap, showEmail) {
  const a = snap && snap.account;
  if (!a) return '';
  if (showEmail && a.email) return a.email;
  return a.name || (showEmail ? a.organization || '' : '');
}

/** planWords(snap, kind): the plan's label as the agent named it — a setup-token's "Claude subscription" before it said. */
export function planWords(snap, kind) {
  if (snap && snap.account && snap.account.label) return snap.account.label;
  if (snap && snap.state === 'unauthenticated') return USAGE.signedOut;
  return kind === 'setup-token' ? USAGE.tokenPlan : '';
}

/** exceededWords(snap, now): {text, reset} while a turn found the plan's limit reached; null otherwise. */
export function exceededWords(snap, now) {
  const e = snap && snap.exceeded;
  if (!e || (e.resetsAt && Date.parse(e.resetsAt) <= now)) return null; // it reset: the next turn may run
  return { text: USAGE.exceeded, reset: resetWords(e.resetsAt, now) };
}

/**
 * usageView(snap, {kind, showEmail, now}): a sign-in's row in Settings —
 * {plan, account, meters, note, seen, exceeded}. kind is the saved
 * sign-in's (setup-token | api-key), "" for a home login; snap may be null
 * (nothing reported since xbind started).
 */
export function usageView(snap, { kind = '', showEmail = true, now = Date.now() } = {}) {
  const ms = meters(snap, now);
  const key = isKey(kind) || keyAccount(snap && snap.account);
  let note = '';
  if (key) note = USAGE.keyNoUsage;
  else if (!ms.length && (kind === 'setup-token' || (snap && snap.account && snap.account.description === 'OAuth token'))) note = USAGE.tokenNoUsage;
  else if (!ms.length && snap && snap.account) note = USAGE.noUsageYet;
  const seen = snap ? seenWords(Math.max(snap.quotaAt || 0, snap.accountAt || 0), now) : '';
  return { plan: planWords(snap, kind), account: accountWords(snap, showEmail), meters: key ? [] : ms, note, seen, exceeded: exceededWords(snap, now) };
}

/** headerView(snap, now): the Agent tab's — {plan, meter (the binding one), exceeded}; null when there is nothing to say. */
export function headerView(snap, now = Date.now()) {
  if (!snap) return null;
  const v = { plan: planWords(snap, ''), meter: binding(snap, now), exceeded: exceededWords(snap, now), seen: seenWords(Math.max(snap.quotaAt || 0, snap.accountAt || 0), now) };
  return v.plan || v.meter || v.exceeded ? v : null;
}
