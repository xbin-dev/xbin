// model/home.js — the home view's words (no conversation open) and what the
// "Needs you" list says about each item (GET /needs). An instance that
// specializes the agent (a persona, a domain) changes HOME and nothing else;
// both views (agent.js on the web, a native view) read it from here.
// EXAMPLES: the template's own, for a first visit: a person who has asked before is offered that instead (startersOf).
// An instance's are its own list in HOME.
const EXAMPLES = [
  'What can you do in this workspace?',
  'Every morning at 8, check…',
  'Call apps/… and summarize what it returns',
];
export const HOME = {
  title: 'Agent',
  tagline: '', // a line at the app's list, an instance's own
  hi: 'What do you need?',
  sub: '', // a line under it, an instance's own
  examples: EXAMPLES,
  placeholder: 'Ask anything…',
};

/**
 * startersOf(H, asked): what a new chat offers to ask — {list, asked}: an
 * instance's own examples; else what the person asked last (GET /asks/recent,
 * asked: null not read yet); on a first visit the template's.
 */
export function startersOf(H, asked) {
  const own = H.examples !== EXAMPLES && (H.examples || []).length;
  const before = (asked || []).map((a) => String(a.text || '').trim()).filter(Boolean).slice(0, 3);
  if (own) return { list: H.examples, asked: false };
  if (before.length) return { list: before, asked: true };
  return { list: asked ? H.examples || [] : [], asked: false };
}

// REASON: why a conversation is in "Needs you" (GET /needs items[].reason);
// login: a coding agent in it waits for you to sign in (D147 §4.3.9).
// unfinished: its coding agent's or project's last turn stopped part-way
// (the judge, D198) — the item's run carries the reason. review: a project
// task's pull request passed CI — it waits for you to review and merge it.
// action: a project task's coding agent asked for a permission and its turn
// waits on it — no one else watches a task. handed, blocked: a project's
// task its coordinator (or the platform, when it didn't decide) handed to
// you, or blocked on you (D272) — the item's text says what it needs.
export const REASON = { question: 'has a question for you', approval: 'wants your approval', failed: 'failed', login: 'needs you to sign in',
  unfinished: 'stopped before finishing', review: 'passed CI, ready for your review',
  action: 'its coding agent waits for your approval',
  handed: 'was handed to you', blocked: 'is blocked on you' };

// plainLine: untrusted text as one line — control and format characters out, clipped
const plainLine = (s, max = 240) => {
  const t = String(s ?? '').replace(/[\u0000-\u001f\u007f\u200b-\u200f\u202a-\u202e\u2066-\u2069\ufeff]/g, ' ').replace(/\s+/g, ' ').trim();
  return t.length > max ? t.slice(0, max - 1) + '…' : t;
};

// needWords: an item's reason in words — a sign-in names the coding agent
// when the item says which (its own `harness`, or its conversation's when
// that is the one waiting): "needs you to sign in to Codex".
export function needWords(n) {
  if (n.reason === 'handed' || n.reason === 'blocked') return settleNeedWords(n);
  if (n.reason === 'unfinished') {
    const why = n.run && n.run.unfinished && n.run.unfinished.reason;
    return why ? `${REASON.unfinished}: ${why}` : REASON.unfinished;
  }
  if (n.reason !== 'login') return REASON[n.reason] || n.reason;
  const own = !n.subRun || n.subRun === (n.run && n.run.id);
  const h = n.harness || (own && n.run && n.run.harness) || null;
  const name = h && (h.name || h.provider);
  return name ? `${REASON.login} to ${name}` : `a coding agent ${REASON.login}`;
}

// settleNeedWords: a task handed to you or blocked on you (D272) in whose
// words it is — "handed to you: ‹the coordinator's note›", "blocked on you:
// ‹why›", or the platform's own when the coordinator didn't decide ("the
// coordinator didn't settle it within 30 minutes: …").
export function settleNeedWords(n) {
  const text = plainLine(n.text);
  if (!text) return REASON[n.reason];
  if (n.reason === 'handed' && n.by === 'platform') return text;
  return `${n.reason === 'handed' ? 'handed to you' : 'blocked on you'}: ${text}`;
}
