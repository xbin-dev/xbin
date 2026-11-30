// model/home.js — the home view's words (no conversation open) and what the
// "Needs you" list says about each item (GET /needs). An instance that
// specializes the agent (a persona, a domain) changes HOME and nothing else;
// both views (agent.js on the web, a native view) read it from here.
export const HOME = {
  title: 'Agent',
  tagline: 'conversations · cron-agents',
  hi: 'What do you need?',
  sub: 'Ask below — every question starts a conversation of its own (yours, until you share it); recurring work becomes a cron-agent.',
  examples: [
    'What can you do in this workspace?',
    'Every morning at 8, check…',
    'Call apps/… and summarize what it returns',
  ],
  placeholder: 'ask anything…',
};

// REASON: why a conversation is in "Needs you" (GET /needs items[].reason);
// login: a coding agent in it waits for you to sign in (D147 §4.3.9).
// unfinished: its coding agent's or project's last turn stopped part-way
// (the judge, D198) — the item's run carries the reason. review: a project
// task's pull request passed CI — it waits for you to review and merge it.
// action: a project task's coding agent asked for a permission and its turn
// waits on it — no one else watches a task.
export const REASON = { question: 'has a question for you', approval: 'wants your approval', failed: 'failed', login: 'needs you to sign in',
  unfinished: 'stopped before finishing', review: 'passed CI — its pull request is ready for your review',
  action: 'action required — its coding agent waits for your approval',
  handed: 'was handed to you', blocked: 'is blocked on you' }; // a project's task (D272: GET /projects/{pid}/needs)

// needWords: an item's reason in words — a sign-in names the coding agent
// when the item says which (its own `harness`, or its conversation's when
// that is the one waiting): "needs you to sign in to Codex".
export function needWords(n) {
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
