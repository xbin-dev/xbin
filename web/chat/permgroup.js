/**
 * chat/permgroup.js — the permission requests of one session that wait at
 * once, as ONE approval (/vendor/chat/permgroup.js; KIT 10): which go in
 * it, what each line says, what starts ticked, what one click answers, the
 * standing choices it offers, and when each control may answer. Pure — no
 * lit, no DOM — so a native view and node tests load it; the drawing is
 * /vendor/chat/asks.js permGroupView.
 *
 * It is a permission gate with a misclick guard (the chrome's, ARM_MS):
 *   - a line is ARMED once it has been on screen ARM_MS — and the person's
 *     attention has been on the page that long (the host's `settledAt`);
 *     one that joined once the group had been on screen ARM_MS — when its
 *     first lines could be answered — is `late`, marked new (the tail of
 *     the burst the group came with, drawn a frame or two after its first
 *     lines, is not: the person could not have acted on the group yet);
 *   - Allow answers exactly the lines ticked and armed when it is clicked,
 *     each with its plain "allow once" — never an "always", never an
 *     option that raises the mode; it waits again (ARM_MS) whenever what it
 *     would allow changes, so a click already on its way never takes a line
 *     that just arrived; a line left unticked keeps waiting;
 *   - Deny answers only armed lines: nothing a person has not seen;
 *   - an "Always allow ‹what›" is the agent's own allow_always of the
 *     first line it covers (xbind's rule then answers the others it covers,
 *     docs/protocol/agents.md), armed like Allow.
 * What a single approval treats specially stays out (a plan approval or
 * mode switch; a request whose only allow is an "always" or one that
 * raises the mode) or starts unticked with its warning (the agent says it
 * defaults to no).
 */
import { PERM_VERB } from './ask.js';

/** ARM_MS: how long a control that allows something answers nothing after it appears (the chrome's, /vendor/agent-armed.js). */
export const ARM_MS = 600;

const opts = (b) => ((b && b.options) || []).filter((o) => o && o.optionId);

/** allowAnswer(b): what the group's Allow answers b with — {optionId} of its plain allow_once, or {decision: 'allow_once'} when the agent sent no options; null when it has none the group may send. */
export function allowAnswer(b) {
  const os = opts(b);
  if (!os.length) return { decision: 'allow_once' };
  const o = os.find((x) => x.kind === 'allow_once' && !x.explicit);
  return o ? { optionId: o.optionId } : null;
}

/** denyAnswer(b): what a line's Deny answers — its reject_once (else any rejection), or {decision: 'reject_once'} when the agent sent no options; null when it offers none. */
export function denyAnswer(b) {
  const os = opts(b);
  if (!os.length) return { decision: 'reject_once' };
  const o = os.find((x) => x.kind === 'reject_once') || os.find((x) => /^reject/.test(x.kind || ''));
  return o ? { optionId: o.optionId } : null;
}

/** alwaysOf(b): b's "always" a group may offer — its allow_always that raises nothing, when xbind scopes it to a session rule (b.rule) — {optionId, name}; null otherwise. */
export function alwaysOf(b) {
  if (!b || !b.rule || b.plan) return null;
  const o = opts(b).find((x) => x.kind === 'allow_always' && !x.explicit);
  return o ? { optionId: o.optionId, name: o.name || 'Always allow' } : null;
}

/** isPlan(b): a plan approval or a mode switch — always its own card. */
const isPlan = (b) => !!b.plan || (b.tool || {}).kind === 'switch_mode';

/** groupable(b): b may be a line of a group — a waiting perm block, no plan approval, with an allow the group may send. */
export const groupable = (b) => !!b && b.kind === 'perm' && !b.by && !isPlan(b) && !!allowAnswer(b);

/** caution(b): why a line starts unticked — the agent marks the request as one to refuse by default (defaultToNo): its description, else words that say so; '' none. */
export const caution = (b) => (b && b.defaultToNo ? String(b.description || '').trim() || 'The agent marks this request as one to refuse unless you are sure.' : '');

/**
 * permGroup(waiting): the session's waiting perm blocks (oldest first) →
 * {lines, out}: `lines` the requests one approval holds, oldest first —
 * when two or more may be grouped, else none; `out` the ones drawn as
 * cards of their own.
 */
export function permGroup(waiting) {
  const list = (waiting || []).filter((b) => b && b.kind === 'perm' && !b.by);
  const lines = list.filter(groupable);
  if (lines.length < 2) return { lines: [], out: list };
  return { lines, out: list.filter((b) => !lines.includes(b)) };
}

/** lineWords(b): a line in a single approval's words — {verb, what} (ask.js PERM_VERB; the request's own title, else its call's). */
export function lineWords(b) {
  const tool = (b && b.tool) || {};
  const what = String((b && b.title) || tool.title || tool.command || tool.name || '').trim();
  return { verb: PERM_VERB[tool.kind] || PERM_VERB.other, what };
}

const ruleKey = (r) => (r ? `${r.kind || ''}:${r.title || ''}` : ''); // (an ACP kind holds no ':')

/** A rule of a whole kind, without a title — the width a request declared for its "always" (xbind's RuleFor: file changes only). */
const RULE_EVERY = Object.freeze({ edit: 'every edit', delete: 'every deletion', move: 'every move' });

/** ruleWords(rule): what an "always" covers, in words — "‘npm test’" (that call's own words), "every edit" (a rule of the whole kind), "every request to run a command". Never a title for a rule wider than it. */
export function ruleWords(rule) {
  if (!rule) return '';
  const verb = PERM_VERB[rule.kind] || (rule.kind ? PERM_VERB.other : 'call');
  return rule.title ? `‘${rule.title}’` : RULE_EVERY[rule.kind] || `every request to ${verb}`;
}

/**
 * groupState(lines, st, now): the group as drawn at `now` (a monotonic ms
 * clock), from what the host keeps for it — st, updated in place:
 *   seen {pid: t}       when each line was first drawn
 *   first               when the group was first drawn
 *   ticks {pid: bool}   the person's own ticks (a line whose block carries
 *                       `hold` — why it can't be allowed yet — is unticked
 *                       whatever they are, until the hold goes)
 *   settledAt           when the person's attention last came back (the
 *                       host sets it: the window focused, the tab shown)
 *   allowKey, allowAt   what Allow stood for, since when
 *   standing {key: {pids, at}}  the same for each "always"
 * → {rows, allow, deny, unticked, standing, armsAt}:
 *   rows      [{b, pid, ticked, held, armed, late, caution, verb, what, always}]
 *   allow     {pids, count, armed}  the lines ticked and armed now
 *   deny      {pids, count}         the lines armed now
 *   unticked  how many lines are not ticked (they keep waiting)
 *   standing  [{key, rule, words, pids, count, via: {pid, optionId, name}, armed}]
 *             one per rule two or more lines share whose first line offers
 *             an "always"
 *   armsAt    the next moment something arms (null: nothing waits)
 */
export function groupState(lines, st, now) {
  st.seen ||= {}; st.ticks ||= {}; st.standing ||= {};
  if (st.first == null) st.first = now;
  const settled = st.settledAt || 0;
  let armsAt = null;
  const due = (t) => { if (t > now && (armsAt == null || t < armsAt)) armsAt = t; };
  const rows = lines.map((b) => {
    const pid = b.pid;
    if (st.seen[pid] == null) st.seen[pid] = now;
    const from = Math.max(st.seen[pid], settled) + ARM_MS;
    due(from);
    const c = caution(b), held = b.hold ? String(b.hold) : '';
    // a held line (b.hold: why it can't be allowed yet — its text not read) is never ticked until the hold goes
    const ticked = !held && (pid in st.ticks ? !!st.ticks[pid] : !c);
    return { b, pid, ticked, held, armed: now >= from, late: st.seen[pid] >= st.first + ARM_MS, caution: c, ...lineWords(b), always: alwaysOf(b) };
  });
  // Allow: the ticked lines — armed only when every one of them is, and what it stands for has not changed for ARM_MS
  const ticked = rows.filter((r) => r.ticked);
  const key = ticked.map((r) => r.pid).join(',');
  if (key !== st.allowKey) { st.allowKey = key; st.allowAt = now; }
  const allowFrom = Math.max(st.allowAt, settled) + ARM_MS;
  due(allowFrom);
  const allowArmed = ticked.length > 0 && now >= allowFrom && ticked.every((r) => r.armed);
  const armed = rows.filter((r) => r.armed);
  // the standing choices: a rule two or more lines share, offered once for them
  const byRule = new Map();
  for (const r of rows) {
    if (!r.b.rule) continue;
    const k = ruleKey(r.b.rule);
    if (!byRule.has(k)) byRule.set(k, []);
    byRule.get(k).push(r);
  }
  const standing = [];
  for (const [k, rs] of byRule) {
    const via = rs.find((r) => r.always && !r.held);
    if (rs.length < 2 || !via) continue;
    const pids = rs.map((r) => r.pid).join(',');
    const s = st.standing[k];
    if (!s || s.pids !== pids) st.standing[k] = { pids, at: now };
    const from = Math.max(st.standing[k].at, settled) + ARM_MS;
    due(from);
    standing.push({ key: k, rule: via.b.rule, words: ruleWords(via.b.rule), pids: rs.map((r) => r.pid), count: rs.length,
      via: { pid: via.pid, optionId: via.always.optionId, name: via.always.name }, armed: now >= from && rs.every((r) => r.armed) });
  }
  return {
    rows,
    allow: { pids: allowArmed ? ticked.map((r) => r.pid) : [], count: ticked.length, armed: allowArmed },
    deny: { pids: armed.map((r) => r.pid), count: armed.length },
    unticked: rows.length - ticked.length,
    standing,
    armsAt,
  };
}

/** groupWords(n, name, where): the group's heading — "Claude Code asks for 10 things in apps/notes". */
export const groupWords = (n, name = 'the agent', where = '') => `${name} asks for ${n} things${where ? ` in ${where}` : ''}`;

/** allowLabel(allow): the Allow button's words — "Allow 10", "Allow 1"; "Tick one to allow" with none ticked. */
export const allowLabel = (allow) => (allow.count ? `Allow ${allow.count}` : 'Tick one to allow');

/** settledWords(b): who answered a settled request, in the transcript's words — a rule's answer names the rule ("your ‘Always allow’ for ‘npm test’"), else '' (the host's own words: who clicked). */
export function settledWords(b) {
  if (!b || b.by !== 'auto' || !b.byRule) return '';
  return `your ‘Always allow’ for ${ruleWords(b.byRule)}`;
}
