// model/conv-row.js — a conversation as a row of a list says it (D427): what
// it is, when, the last thing said in it, and what it is at now — in the
// words the app's rows draw (native/conv-row.js). One reading for every list
// of conversations: your chats, what waits for you, an automation's runs, a
// project's tasks.
//
// A row is a summary (GET /conversations, /needs, the stream's run row) with
//   last  {role: user | assistant, text, ms, who?}  the last thing said
//   now   one short line: what it is at, while it works
// Pure, no DOM: node tests in hack/agent-template-conv-row.test.mjs.
import { parseArgs } from './tool-heads.js';
import { rowGlyph, rowShared } from './rules.js';
import { kindOf } from './harness-start.js';
import { kidsWords } from './harness-child.js';
import { HARNESSES } from './harness.js';
import { settleNeedWords } from './home.js';
import { askOf } from './waits.js';

const line = (s) => String(s ?? '').replace(/[\u0000-\u001f\u007f\u200b-\u200f\u202a-\u202e\u2066-\u2069\ufeff]/g, ' ').replace(/\s+/g, ' ').trim();
const cut = (s, n) => (s.length > n ? s.slice(0, n - 1).trimEnd() + '…' : s);
const cap = (s) => (s ? s[0].toUpperCase() + s.slice(1) : s);
// a sentence that goes on after "Working: " — a name or an abbreviation keeps its capital
const low = (s) => (/^[A-Z][a-z]+ing\b/.test(s) ? s[0].toLowerCase() + s.slice(1) : s);

/** saying(last, me): who said the last thing and how it starts — a person by "You" or their name, the agent's words as they are. */
export function saying(last, me = null) {
  const text = line(last && last.text);
  if (!text) return '';
  if (last.role !== 'user') return text;
  const who = last.who && !(me && me.user === last.who) ? last.who : 'You';
  return `${who}: ${text}`;
}

// --- what waits, in words ------------------------------------------------------------------------

const APPROVE_MAX = 160; // what would run, said whole on a row: longer is read in the conversation
const lines = (s) => String(s ?? '').split('\n').map(line).filter(Boolean).join('\n');

/** callLine(name, args): one call as what would run: a command as it is typed ("$ make"), a request as method and path, else what it is about. */
export function callLine(name, args) {
  const a = parseArgs(args);
  if (typeof a.command === 'string' && a.command.trim()) return `$ ${a.command.trim()}`;
  if (name === 'xbin_call' && a.path) {
    const body = a.body == null || a.body === '' ? '' : ' ' + (typeof a.body === 'string' ? a.body : JSON.stringify(a.body));
    return `${String(a.method || 'GET').toUpperCase()} ${a.path}${body}`;
  }
  return askOf([{ function: { name, arguments: args } }]).title; // (the model's own word for it, maybe: never "all of it", wouldRun)
}

/**
 * wouldRun(ps): what an approval would let run — {title, text, whole, allow}:
 * title: what it is about, in the plain words the conversation's dock gives it
 * (model/waits.js askOf); text: the call itself on one line, as it is typed or
 * sent; whole: that is all of it (so it may be approved from where it is
 * read); allow: how (a coding agent's own option; undefined: approve). null:
 * no approval, or one only given in the conversation (a grant, a plan, a mode).
 */
export function wouldRun(ps) {
  if (!ps || ps.kind !== 'approval') return null;
  if (ps.grant) return null;
  const hs = ps.harness;
  if (hs) {
    if (hs.planApproval) return null;
    const t = hs.tool || {};
    const once = (hs.options || []).find((o) => o && o.kind === 'allow_once' && !o.explicit);
    const command = String(t.command || '').trim();
    const text = line(command || t.title || t.label || t.name || '');
    if (!text) return null;
    const about = [t.title, hs.description].map(line).find((s) => s && !s.includes(command || '\n') && !(command && command.includes(s.replace(/[`…]/g, '').trim())));
    return { title: cut(about || (command ? 'Run a command' : text), 100), text: cut((command ? '$ ' : '') + text, APPROVE_MAX), whole: !!(once && command) && whole(command, text), allow: once ? once.optionId : undefined };
  }
  const calls = (ps.toolCalls || []).map((c) => (c && c.function) || {}).filter((f) => f.name);
  if (!calls.length) return null;
  const each = new Map(); // the same twice is said once
  for (const f of calls) { const l = line(callLine(f.name, f.arguments)); each.set(l, (each.get(l) || 0) + 1); }
  const text = [...each].map(([l, n]) => (n > 1 ? `${l}, ${n} times` : l)).join('; ');
  const one = calls.length === 1 && calls[0]; // (several are read one under the other, in the conversation)
  const said = one ? callLine(one.name, one.arguments) : '';
  return { title: cut(line(askOf(ps.toolCalls).title), 100), text: cut(text, APPROVE_MAX), whole: !!one && saysAll(one) && whole(said, text), allow: undefined };
}

// whole: the row's one line is the very words of it: not cut, no line break or hidden character taken out
const whole = (raw, text) => text.length <= APPROVE_MAX && text === String(raw).trim();
// saysAll: callLine leaves nothing out of a call: a command and no more, or a request with its body
function saysAll(f) {
  const a = parseArgs(f.arguments);
  const keys = Object.keys(a).filter((k) => k !== 'summary' && a[k] != null && a[k] !== '');
  if (typeof a.command === 'string') return keys.every((k) => k === 'command' || k === 'timeout');
  if (f.name === 'xbin_call') return keys.every((k) => ['method', 'path', 'body'].includes(k));
  return false;
}

// mayApprove: an item of Needs you as wouldRun says it — by the backend's own rule, one for the notification, the card
// and the row (_backend/needs_acts.go): approve {run, park, title, says} where its words are all of what would run (a
// call or where it runs a line), null where they aren't. A backend that says neither: what its park says here.
function mayApprove(need, ps) {
  const run = wouldRun(need.pendingState || ps);
  if (need.approve === undefined) return run;
  if (need.approve) return { ...run, title: line(need.approve.title) || (run && run.title) || '', text: lines(need.approve.says), whole: true, run: need.approve.run, park: need.approve.park };
  return run && { ...run, whole: false };
}

const WAITS = { approval: 'Needs your approval', action: 'Needs your approval', question: 'Asks you', login: 'Needs you to sign in', project: 'Its workspace needs you',
  unfinished: 'Stopped before the end', failed: 'Failed', review: 'Passed CI, ready for your review', handed: 'Handed to you', blocked: 'Blocked on you' };

// signs: "Needs you to sign in to Codex", when it says which
function waits(reason, h) {
  const name = reason === 'login' && h && (h.name || h.provider);
  return name ? `${WAITS.login} to ${name}` : WAITS[reason] || 'Needs you';
}

// --- the row ----------------------------------------------------------------------------------------

/** stateOf(r): needs | failed | works | stopped | '' — what a row's mark says (model/rules.js rowGlyph). */
export function stateOf(r) {
  switch (rowGlyph(r)) {
    case 'ask': return 'needs';
    case 'error': return 'failed';
    case 'spin': return 'works';
    case 'unfinished': return 'stopped';
  }
  return '';
}

/** working(r), waitingFor(r): for the counts of a list's filters. */
export const working = (r) => stateOf(r) === 'works';

/** marksOf(r): the small marks after its title, each with its word: pinned, a coding agent, shared, not private. */
export function marksOf(r) {
  const kind = kindOf(r);
  const shared = rowShared(r);
  return [
    r.pinnedAt ? { icon: 'pin', label: 'pinned' } : null,
    kind ? { icon: (HARNESSES[kind.provider] || {}).icon || 'terminal', label: kind.name } : null,
    shared ? { icon: 'people', label: shared.title } : null,
    r.hosted ? { icon: 'unlock', tone: 'warn', label: 'not private' } : null,
  ].filter(Boolean);
}

/**
 * rowView(r, {me, need}): the row —
 *   {title, unread, at, state, live, sub, text, tone, marks, chips, run}
 * sub: its state in a word while it has one, else who said the last thing and
 * how it starts; text: how that starts where sub is a state (what would run,
 * what it asks, where it waits). An approval is what it is about, then the
 * call: where the row says all of it, both in sub, which a row shows to its
 * end. tone: sub's. need: its item of GET /needs
 * (why it waits, in whose words, since when). brief: under a header that says it waits: what for, at once, on two lines.
 */
export function rowView(r, { me = null, need = null, brief = false } = {}) {
  const state = need ? (need.reason === 'unfinished' ? 'stopped' : need.reason === 'failed' ? 'failed' : 'needs') : stateOf(r);
  const said = saying(r.last, me);
  const out = { title: line(r.title) || 'New chat', unread: !!r.unread, at: (need && need.since) || r.activityMs || 0, state, live: '',
    sub: said, text: '', tone: '', marks: marksOf(r), chips: [], run: null };
  const ps = r.pendingState || {};
  if (state === 'needs') {
    const reason = need ? need.reason : r.status === 'waiting_input' ? (WAITS[ps.kind] ? ps.kind : 'question') : '';
    const run = need ? mayApprove(need, !need.subRun || need.subRun === r.id ? ps : null) : wouldRun(ps);
    out.live = 'needs';
    out.run = run;
    out.sub = waits(reason, (need && need.harness) || r.harness);
    out.text = run ? (run.text === run.title ? '' : run.text) : line(need && need.text) || (reason === 'question' ? line(r.result) : '') || said;
    if (run) {
      out.sub = brief ? run.title || run.text : [out.sub, run.title].filter(Boolean).join(': ');
      if (run.whole) { out.sub = [out.sub, out.text].filter(Boolean).join('\n'); out.text = ''; }
    }
    if (reason === 'handed' || reason === 'blocked') { // a project's task: in whose words it is (D272)
      out.sub = cap(settleNeedWords(need));
      out.text = brief ? '' : said;
    } else if (brief && !run && out.text) { // what is asked is all that is new here
      out.sub = reason === 'question' ? out.text : `${out.sub}: ${out.text}`;
      out.text = '';
    }
    if (need && need.project && need.project.name) out.chips = [{ text: need.project.n ? `${need.project.name} #${need.project.n}` : need.project.name }];
  } else if (state === 'works') {
    const kids = kidsWords(r);
    out.live = kindOf(r) || kids ? 'agent' : 'work';
    const now = line(r.now);
    out.sub = r.status === 'queued' ? 'Queued' : r.status === 'sleeping' ? 'Sleeping' : now ? `Working: ${low(now)}` : kids ? `Working: ${kids.label}` : 'Working';
    out.text = said;
  } else if (state === 'failed') {
    const why = line((need && need.text) || r.result);
    out.sub = why ? `Failed: ${cut(why, 120)}` : 'Failed';
    out.tone = 'danger';
    out.text = said === why ? '' : said;
    out.marks.unshift({ icon: 'warning', tone: 'danger', label: 'failed' });
  } else if (state === 'stopped') {
    out.sub = WAITS.unfinished;
    out.tone = 'warn';
    const why = line((r.unfinished || {}).reason);
    out.text = cap(why) || said;
    if (brief) { out.sub = why ? `${WAITS.unfinished}: ${why}` : WAITS.unfinished; out.text = ''; }
    else out.marks.unshift({ icon: 'pause', tone: 'warn', label: 'stopped before the end' });
  } else if (r.status === 'canceled' || r.status === 'cancelled') {
    out.sub = said || 'Stopped';
    if (said) out.marks.unshift({ icon: 'stop', label: 'stopped' });
  }
  if (!out.sub) out.sub = line(r.result);
  return out;
}

// --- a search hit ------------------------------------------------------------------------------------

/** hitText(snippet): a hit as markdown, what was searched for in bold («…» in the backend's snippet), its own marks taken as text. */
export function hitText(snippet) {
  // (a snippet is a piece of markdown cut anywhere: its marks go, the words stay)
  const esc = (s) => s.replace(/[*_`~]{1,3}|^#+ /g, '').replace(/([\\`*_{}[\]()#+\-.!|<>~])/g, '\\$1');
  return line(snippet).split(/(«[^»]*»)/).map((p) => (/^«[^»]*»$/.test(p) ? `**${esc(p.slice(1, -1).trim())}**` : esc(p))).join('');
}

/** placeOf(r): where a hit's conversation lives when it isn't among your chats: a chip's word ('' : it is). */
export function placeOf(r) {
  if (r.origin === 'project') return 'Project';
  if (['schedule', 'watcher', 'trigger', 'channel'].includes(r.origin)) return 'Automation';
  return r.archivedAt ? 'Archived' : '';
}
