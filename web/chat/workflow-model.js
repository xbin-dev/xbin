/**
 * chat/workflow-model.js — a workflow's view in words and numbers
 * (/vendor/chat/workflow-model.js, revision 13; D411): the pure half of the
 * workflow card (/vendor/chat/workflow.js draws it on the web, the agent
 * template's native view and the iOS app draw their own from the same
 * figures). No lit, no DOM.
 *
 * The view is the one JSON the engine says a workflow in, everywhere:
 *
 *   {id, name, description, state: running | done | failed | canceled,
 *    phases: [{title, detail, agents: [{run, label, state, fork, steps,
 *      tokens, last, started, ended, answer?}]}],
 *    log: [{at, text}], agents, queued, running, done, failed, tokens,
 *    budget, warn, started, ended, result, error, script?, args?}
 *
 * budget: the tokens past which it starts no more agents (0: no limit);
 * warn: those past which it is called large, and goes on (0: never; D418);
 *
 * times in seconds since the epoch (0: not yet); an agent's state one of
 * AGENT_STATES. It comes from another process, and a newer engine may say
 * more: every reader here takes what is missing as its zero value and a
 * state it doesn't know as running while the workflow runs, else stopped.
 */

/** An agent's states, in the order a phase's words name them. */
export const AGENT_STATES = Object.freeze(['waiting', 'running', 'failed', 'done', 'reused', 'queued', 'canceled']);

/** The card's words. */
export const WF = Object.freeze({
  noun: 'workflow',
  state: Object.freeze({ running: 'running', done: 'done', failed: 'failed', canceled: 'stopped' }),
  agent: Object.freeze({ queued: 'queued', running: 'running', waiting: 'waiting for you', done: 'done', failed: 'failed', canceled: 'stopped', reused: 'reused' }),
  reusedTitle: 'taken from the workflow this one resumes: it did not run again',
  noTitle: 'Agents',
  large: 'large workflow',
  notStarted: 'not started',
  notReached: 'not reached',
  stop: 'Stop',
  stopping: 'Stopping…',
  stopTitle: 'Stop this workflow and every agent it runs. What its agents already answered is kept.',
  result: 'result',
  answer: 'answer',
  log: 'log',
  script: 'script',
  args: 'arguments',
  steps: 'steps',
  noAnswer: 'It gave no answer.',
  reading: 'reading its answer…',
  answerElsewhere: 'Its answer went to the workflow; it is not kept here.',
  allRows: (n) => `Show all ${n}`,
  fewRows: 'Show fewer',
  moreFailed: (n) => `${n} more failed`,
});

const num = (v) => { const n = Number(v); return Number.isFinite(n) && n > 0 ? n : 0; };
const str = (v) => (v == null ? '' : String(v));

/** over(view): nothing of it runs any more. */
export const over = (v) => !!v && v.state !== 'running';

/** stateOf(view): one of running | done | failed | canceled. */
export const stateOf = (v) => (v && Object.hasOwn(WF.state, v.state) ? v.state : 'running');

/** agentState(a, view): the agent's state, one this module knows; none is at work in a workflow that is over. */
export function agentState(a, v) {
  const s = a && AGENT_STATES.includes(a.state) ? a.state : 'running';
  return over(v) && LIVE.has(s) ? 'canceled' : s;
}
const LIVE = new Set(['running', 'waiting', 'queued']);

/**
 * agentKey(a, p, i): what an agent's row is remembered by — its run, or,
 * before it has one, its place: phase p, i-th.
 */
export const agentKey = (a, p, i) => (a && a.run ? 'r' + a.run : `p${p}-${i}`);

/** countsOf(agents, view): {total, waiting, running, failed, done, reused, queued, canceled}. */
export function countsOf(agents, v) {
  const c = { total: 0, waiting: 0, running: 0, failed: 0, done: 0, reused: 0, queued: 0, canceled: 0 };
  for (const a of agents || []) { c.total++; c[agentState(a, v)]++; }
  return c;
}

/**
 * phasesOf(view): the phases as a card shows them, in order — {i, title,
 * detail, agents, counts, state, steps, tokens, started, ended}; state:
 * 'none' (no agent of it yet), 'running' (one works, waits or is queued),
 * 'done' (all of them are over). A phase nobody gave a title is named only
 * where it has agents.
 */
export function phasesOf(v) {
  const out = [];
  const ps = (v && Array.isArray(v.phases) && v.phases) || [];
  ps.forEach((p, i) => {
    const agents = (p && Array.isArray(p.agents) && p.agents) || [];
    const title = str(p && p.title).trim();
    if (!title && !agents.length) return;
    const counts = countsOf(agents, v);
    const live = counts.running + counts.waiting + counts.queued;
    const starts = agents.map((a) => num(a.started)).filter(Boolean);
    const ends = agents.map((a) => num(a.ended)).filter(Boolean);
    out.push({
      i, title: title || WF.noTitle, untitled: !title, detail: str(p && p.detail).trim(), agents, counts,
      state: !agents.length ? 'none' : live ? 'running' : 'done',
      steps: agents.reduce((n, a) => n + num(a.steps), 0), tokens: agents.reduce((n, a) => n + num(a.tokens), 0),
      started: starts.length ? Math.min(...starts) : 0,
      ended: live || !ends.length ? 0 : Math.max(...ends),
    });
  });
  return out;
}

/**
 * totalsOf(view): the whole workflow's agents — {total, done, failed,
 * waiting, running, queued}: done is every one with an answer, a reused one
 * included. Counted from the agents where the view lists them all, else what
 * the view says of itself.
 */
export function totalsOf(v) {
  const all = [];
  for (const p of (v && v.phases) || []) all.push(...((p && p.agents) || []));
  const c = countsOf(all, v), said = num(v && v.agents);
  if (c.total >= said) return { total: c.total, done: c.done + c.reused, failed: c.failed, waiting: c.waiting, running: c.running, queued: c.queued };
  return { total: said, done: Math.max(num(v.done), c.done + c.reused), failed: Math.max(num(v.failed), c.failed), waiting: c.waiting,
    running: Math.max(num(v.running), c.running), queued: Math.max(num(v.queued), c.queued) };
}

/** tokenWords(n): "840", "12k", "1.2M" ('' for none). */
export function tokenWords(n) {
  n = num(n);
  if (!n) return '';
  if (n < 1000) return String(Math.round(n));
  if (n < 999500) return `${n < 9950 ? String(Math.round(n / 100) / 10) : Math.round(n / 1000)}k`;
  return `${n < 9.95e6 ? String(Math.round(n / 1e5) / 10) : Math.round(n / 1e6)}M`;
}

/** clock(seconds): a duration as a clock — "0:08", "2:41", "1:02:09". */
export function clock(s) {
  s = Math.max(0, Math.floor(Number(s) || 0));
  const two = (n) => String(n).padStart(2, '0');
  const h = Math.floor(s / 3600), m = Math.floor(s / 60) % 60;
  return h ? `${h}:${two(m)}:${two(s % 60)}` : `${m}:${two(s % 60)}`;
}

/** spent(x, now): how long something took, or has taken by `now` (seconds): null before it started. */
export function spent(x, now) {
  const a = num(x && x.started);
  if (!a) return null;
  return Math.max(0, (num(x.ended) || now) - a);
}

/** stepWords(n): "1 step", "9 steps" ('' for none). */
export const stepWords = (n) => (num(n) ? `${Math.round(n)} step${Math.round(n) === 1 ? '' : 's'}` : '');

/**
 * headFacts(view): what the card's line says beside its name, a fact each —
 * {id, text, tone, title}; tone bad | warn | ''. The time is not among them
 * (a view draws it itself: it moves while the workflow runs).
 */
export function headFacts(v) {
  const t = totalsOf(v), out = [];
  if (t.waiting) out.push({ id: 'waiting', text: `${t.waiting} waiting for you`, tone: 'warn', title: 'an agent of it asks for your permission' });
  if (t.total) {
    out.push({ id: 'done', text: over(v) && t.done === t.total ? `${t.total} agent${t.total === 1 ? '' : 's'}` : `${t.done} of ${t.total} agents`, tone: '',
      title: [`${t.done} of ${t.total} agents have answered`, !over(v) && t.running ? `${t.running} running` : '', !over(v) && t.queued ? `${t.queued} queued` : ''].filter(Boolean).join(', ') });
  }
  if (t.failed) out.push({ id: 'failed', text: `${t.failed} failed`, tone: 'bad', title: 'the script went on without what they were asked for' });
  const tok = tokenWords(v && v.tokens), bud = num(v && v.budget), warn = num(v && v.warn);
  if (warn && num(v.tokens) >= warn) out.push({ id: 'large', text: WF.large, tone: over(v) ? '' : 'warn', title: `${group(v.tokens)} tokens: past the ${group(warn)} set for this warning` });
  if (tok) {
    const share = bud ? num(v.tokens) / bud : 0;
    out.push({ id: 'tokens', text: bud ? `${tok} of ${tokenWords(bud)} tokens` : `${tok} tokens`, tone: share >= 0.8 && !over(v) ? 'warn' : '',
      title: bud ? `${group(v.tokens)} tokens of the ${group(bud)} its agents may spend: past that it starts no more` : `${group(v.tokens)} tokens spent by its agents` });
  }
  return out;
}

const group = (n) => String(Math.round(num(n))).replace(/\B(?=(\d{3})+(?!\d))/g, ' ');

/** phaseWords(phase, view): a phase's count — {text, failed, waiting}: "5 of 17", and what needs a look. */
export function phaseWords(p, v) {
  if (p.state === 'none') return { text: over(v) ? WF.notReached : WF.notStarted, failed: '', waiting: '' };
  const c = p.counts;
  return { text: `${c.done + c.reused} of ${c.total}`, failed: c.failed ? `${c.failed} failed` : '', waiting: c.waiting ? WF.agent.waiting : '' };
}

/** phaseTitle(phase, view): the same in full, for a tooltip and a screen reader: "Check: 17 agents, 4 running, 1 failed, 5 done, 7 queued". */
export function phaseTitle(p, v) {
  if (p.state === 'none') return `${p.title}: ${over(v) ? WF.notReached : WF.notStarted}`;
  const c = p.counts;
  return `${p.title}: ${c.total} agent${c.total === 1 ? '' : 's'}, ${AGENT_STATES.filter((s) => c[s]).map((s) => `${c[s]} ${WF.agent[s]}`).join(', ')}`;
}

/** agentWords(a, view): an agent in one line, for a tooltip and a screen reader. */
export function agentWords(a, v) {
  const s = agentState(a, v);
  return [`${str(a.label) || 'agent'}: ${WF.agent[s]}`, a.fork ? 'a fork' : '', s === 'running' || s === 'waiting' ? str(a.last) : '', stepWords(a.steps), num(a.tokens) ? `${tokenWords(a.tokens)} tokens` : ''].filter(Boolean).join(', ');
}

/** How many of a phase's agents are a row each; a phase of more draws them as cells, with rows for those worth one. */
export const ROWS = 12;
/** …and how many failed ones it lists before "n more failed". */
export const FAILED_ROWS = 5;

/**
 * lanes(prev, live): the rows of the agents at work in a phase of many, so
 * that they hold still: an agent keeps the row it had, a new one takes the
 * first row that came free, and only a row nobody takes closes. prev, live:
 * keys (prev as this function answered last), the answer too.
 */
export function lanes(prev, live) {
  const now = new Set(live), out = (prev || []).map((k) => (now.has(k) ? k : null)), held = new Set(out);
  for (const k of live) {
    if (held.has(k)) continue;
    const free = out.indexOf(null);
    if (free >= 0) out[free] = k; else out.push(k);
  }
  return out.filter((k) => k != null);
}

/**
 * scriptName(script): the name in a script's `export const meta = {name:
 * '…'}`, read off its text ('' none) — what its call is headed with before
 * the workflow says its own.
 */
export function scriptName(script) {
  const s = str(script), at = s.search(/\bmeta\s*=\s*\{/);
  if (at < 0) return '';
  const m = /\bname\s*:\s*(['"`])((?:\\.|(?!\1)[^\\\n])*)\1/.exec(s.slice(at, at + 4000));
  return m ? m[2].replace(/\\(.)/g, '$1').trim() : '';
}

/**
 * resultOf(view): what it came to — {text, value, gist}: the result as the
 * view says it, its JSON value where it is one (undefined else), and its
 * first words for the folded card ('' while it runs, or when it returned
 * nothing).
 */
export function resultOf(v) {
  const text = unquoted(str(v && v.result).trim());
  if (!text || text === 'null' || text === 'undefined') return { text: '', value: undefined, gist: '' };
  const value = jsonOf(text);
  return { text, value, gist: gistOf(value === undefined ? text : value) };
}

// a text the engine kept as the JSON string it is ("\"It holds.\""), cut at its limit or not: its words
function unquoted(s) {
  if (s[0] !== '"') return s;
  for (const t of [s, `${s}"`, `${s.replace(/\\(?:u[0-9a-fA-F]{0,3})?$/, '')}"`]) { try { const x = JSON.parse(t); if (typeof x === 'string') return x; } catch { /* the next reading */ } }
  return s;
}

/** answerOf(a): what an agent answered, as it is read: undefined while the view doesn't have it, '' when it gave none. */
export const answerOf = (a) => (a.answer == null ? undefined : unquoted(str(a.answer)));

/** jsonOf(text): the object or list a text is, else undefined (a result cut at its limit is no JSON any more: text). */
export function jsonOf(text) {
  const s = str(text).trim();
  if (!/^[[{]/.test(s)) return undefined;
  try { const x = JSON.parse(s); return x && typeof x === 'object' ? x : undefined; } catch { return undefined; }
}

/** argsText(args): a workflow's arguments to read: laid out where they are JSON (the engine says them as the text they were), else as they are; '' none. */
export function argsText(args) {
  if (args == null || args === '') return '';
  const v = typeof args === 'string' ? jsonOf(args) : args;
  return v === undefined ? String(args) : JSON.stringify(v, null, 2);
}

/**
 * countWords(n): a workflow's counts as a tree's node has them ({agents,
 * done, running, queued, failed}) in one line: "34 of 60 agents, 10 at work".
 */
export function countWords(n) {
  if (!n || !num(n.agents)) return '';
  const bits = [`${num(n.done)} of ${num(n.agents)} agents`, num(n.running) ? `${num(n.running)} at work` : '', num(n.queued) ? `${num(n.queued)} queued` : '', num(n.failed) ? `${num(n.failed)} without an answer` : ''];
  return bits.filter(Boolean).join(', ');
}

const GIST = 220;
const cut = (s, n) => (s.length > n ? s.slice(0, n - 1).trimEnd() + '…' : s);
const plain = (s) => str(s).replace(/```[\s\S]*?(```|$)/g, ' ').replace(/^#{1,6}\s+/gm, '').replace(/\*\*|__|`/g, '').replace(/\s+/g, ' ').trim();

/** gistOf(x): a value or a text in one line: a list's length, an object's members, a text's first words. */
export function gistOf(x) {
  if (typeof x === 'string') return cut(plain(x), GIST);
  if (Array.isArray(x)) {
    if (!x.length) return 'an empty list';
    const first = x.every((i) => typeof i === 'string') ? x.map(plain).join(', ') : '';
    return cut(`${x.length} item${x.length === 1 ? '' : 's'}${first ? `: ${first}` : ''}`, GIST);
  }
  if (!x || typeof x !== 'object') return cut(str(x), GIST);
  const say = (y) => (Array.isArray(y) ? String(y.length) : y && typeof y === 'object' ? `${Object.keys(y).length} fields` : cut(plain(y), 120));
  // what a person reads first: words before counts
  const entries = Object.entries(x).filter(([, y]) => y != null && y !== '');
  return cut(entries.map(([k, y]) => `${k}: ${say(y)}`).join(', '), GIST);
}

/**
 * mergeDetail(had, view): the view to show once `view` came while the
 * detail `had` is held — an event's view carries no answers, no script and
 * no arguments, so those of the detail stay, an agent's answer while its
 * state is the one it was read in.
 */
export function mergeDetail(had, v) {
  if (!had || !v || had.id !== v.id) return v;
  const held = new Map();
  const at = (a, p, i) => `${agentKey(a, p, i)} ${a.label || ''}`;
  (had.phases || []).forEach((p, n) => (p.agents || []).forEach((a, i) => { if (a.answer != null) held.set(at(a, n, i), a); }));
  const out = { ...v };
  for (const k of ['script', 'args']) if (out[k] === undefined && had[k] !== undefined) out[k] = had[k];
  if (held.size) {
    out.phases = (v.phases || []).map((p, n) => ({ ...p, agents: (p.agents || []).map((a, i) => {
      const h = a.answer == null ? held.get(at(a, n, i)) : null;
      return h && h.state === a.state ? { ...a, answer: h.answer } : a;
    }) }));
  }
  return out;
}
