// model/project-rows.js — a project and its tasks as rows of an inbox, for
// the app's view (native/projects.js, native/project-board.js): what a
// person decides by — who, what last happened, when, and whether it works,
// waits or failed — and what can be done from the row. The web's board has
// columns (model/project-task.js); a phone has one list in the order a
// person goes through it: what needs them, the pull requests, what is under
// way, what comes next, what is done. Pure: hack/agent-template-project-rows.test.mjs.
//
//   taskGroups(tasks, {needs, act, …}) → [{key, title, rows}]
//   taskRow(task, {need, act, agent})  → {key, n, run, title, line, text, at,
//        live, marks, tone, group, opens, lead, trail, menu}
//   projectRow(view, {seen})           → {title, line, text, at, live, marks, unread, waits}
//   feedRow(event, title)              → {title, line, text, at, icon, tone, n, url}
//
// An act is {id, label, icon, tone?, confirm?}: the view runs it by its id
// (native/project-acts.js). Text from the scm provider and from agents is
// untrusted: plain() here, drawn as text.
import { columnOf, settleActions, yoursUnasked, blockChip, settleWords, prChip, safeUrl } from './project-task.js';
import { plain, feedWords } from './project-feed.js';
import { needSplit } from './project-pins.js';
import { nameOf } from './harness.js';
import { wouldRun } from './conv-row.js';

/** GROUPS: the parts of a project's list, in the order a person goes through it. */
export const GROUPS = [
  { key: 'needs', title: 'Needs you' },
  { key: 'pulls', title: 'Pull requests' },
  { key: 'working', title: 'Working' },
  { key: 'next', title: 'Next' },
  { key: 'done', title: 'Done' },
];
const OF_COLUMN = { queued: 'next', working: 'working', 'needs-you': 'needs', pr: 'pulls', done: 'done' };

/** groupOf(task): the part of the list a task stands in. */
export const groupOf = (t) => OF_COLUMN[columnOf(t)] || 'working';

/** hostName(project): what people call the place its repos live at. */
export function hostName(pv) {
  const h = String((pv && pv.host) || '').toLowerCase();
  if (!h || h === 'github.com') return 'GitHub';
  if (h === 'gitlab.com') return 'GitLab';
  return h;
}

/** openPull(task): its pull request that is open, or null. */
export const openPull = (t) => ((t && t.prs) || []).find((p) => p.state === 'open') || null;
/** mergeable(task): its pull request waits for nothing but a person: open, not a draft, its checks passed (or none to wait for). */
export const mergeable = (t) => ['ci-passed', 'awaiting-review'].includes(t && t.state) && !!openPull(t) && !openPull(t).draft;

/** changeWords(change): "+120 −31 in 4 files" ('' unknown or nothing). change: {files, add, del}. */
export function changeWords(c) {
  if (!c || !c.files) return '';
  return `${countsOf(c)} in ${c.files} file${c.files === 1 ? '' : 's'}`;
}
/** countsOf({add, del}): "+120 −31" (what is 0 left out). */
export const countsOf = (c) => [c.add ? `+${c.add}` : '', c.del ? `−${c.del}` : ''].filter(Boolean).join(' ') || 'renamed';

const cap = (s) => (s ? s[0].toUpperCase() + s.slice(1) : '');
const count = (n, one, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;
const place = (n) => (n ? `${n}${n % 100 > 10 && n % 100 < 14 ? 'th' : ['th', 'st', 'nd', 'rd'][n % 10] || 'th'} in line` : 'Waits to start');

// what a need says, as the state's words (model/project-needs.js needRows)
const NEED = { question: 'Asks you', approval: 'Needs your approval', action: 'Needs your approval', failed: 'Failed', unfinished: 'Stopped before the end', handed: 'Handed to you', blocked: 'Blocked on you' };
const WS_NEED = { signin: 'Needs you to sign in', failed: 'Its workspace failed', blocked: 'Has work that isn\'t pushed' };
const ASKS = new Set(['question', 'approval', 'action', 'login', 'project', 'handed', 'blocked']);

function needWordsOf(t, need, host) {
  if (need.reason === 'login') return `Sign in to ${nameOf({ provider: t.harness }) || 'its coding agent'}`;
  if (need.reason === 'project') return t.ws === 'signin' ? `Sign in to ${host}` : WS_NEED[t.ws] || 'Its workspace needs you';
  return NEED[need.reason] || 'Needs you';
}

// ciWords: a task's checks at a glance, from its summary, else from its pull request
function ciWords(t) {
  const j = (t.ci && t.ci.jobs) || {};
  return { of: j.total ? `, ${j.done || 0} of ${j.total}` : '', failed: j.failed && j.total ? `, ${j.failed} of ${j.total}` : '' };
}

// stateLine(t, need, o): the state in words, its tone and the live mark
function stateLine(t, need, o) {
  const host = o.host || 'GitHub';
  const works = t.engine === 'harness' ? 'agent' : 'work';
  if (need) return { text: needWordsOf(t, need, host), tone: need.tone === 'bad' ? 'warn' : 'danger', live: ASKS.has(need.reason) ? 'needs' : '' };
  switch (t.state) {
    case 'queued': return { text: place(t.place), tone: '' };
    case 'preparing': return { text: cap(plain(t.step || '', 80)) || 'Preparing its workspace', tone: '', live: works };
    case 'signin': return { text: `Sign in to ${host}`, tone: 'warn', live: 'needs' };
    case 'agent-signin': return { text: `Sign in to ${nameOf({ provider: t.harness })}`, tone: 'warn', live: 'needs' };
    case 'working': return { text: 'Working', tone: '', live: works };
    case 'to-settle': return { text: 'The coordinator decides', tone: '' };
    case 'needs-you': return yoursUnasked(t) || !t.settle ? { text: t.runStatus === 'waiting_input' ? 'Waits for you' : 'Answered', tone: '', live: t.runStatus === 'waiting_input' ? 'needs' : '' }
      : { text: 'Handed to you', tone: 'warn', live: 'needs' };
    case 'blocked-on': { const b = blockChip(t); return { text: b ? `Waits for ${b.text.replace(/^on /, '')}` : 'Waits', tone: '', live: t.blocked && t.blocked.on === 'person' ? 'needs' : '' }; }
    case 'blocked': return { text: WS_NEED.blocked, tone: 'warn', live: 'needs' };
    case 'failed': return { text: t.ws === 'failed' ? WS_NEED.failed : 'Failed', tone: 'danger' };
    case 'ci': return { text: `Checks running${ciWords(t).of}`, tone: '', live: 'work' };
    case 'ci-failed': return { text: `Checks failed${ciWords(t).failed}`, tone: 'danger' };
    case 'ci-passed': return openPull(t) && openPull(t).draft ? { text: 'Draft, checks passed', tone: '' } : { text: 'Ready to merge', tone: 'ok' };
    case 'awaiting-review': return openPull(t) && openPull(t).draft ? { text: 'Draft', tone: '' } : { text: 'Ready for review', tone: 'ok' };
    case 'merged': return { text: 'Merged', tone: 'ok' };
    case 'closed': return { text: 'Closed', tone: '' };
    case 'done': return { text: 'Done', tone: 'ok' };
    case 'cancelled': return { text: 'Stopped', tone: '' };
    case 'deleted': return { text: 'Deleted', tone: '' };
  }
  return { text: cap(plain(String(t.state || t.ws || ''), 60)), tone: '' }; // a state of a newer backend: its word
}

/** stateOf(task, {need, host}): its state as a person reads it — {text, tone, live}. */
export const stateOf = (t, o = {}) => (t.placeholder ? { text: cap(t.stateText || ''), tone: '', live: '' } : { live: '', ...stateLine(t, o.need || null, o) });

// what stands under the state: what it asks or needs, why it failed, what it delivered, else how its last answer starts
function underneath(t, need) {
  const s = settleWords(t);
  const b = t.state === 'blocked-on' && t.blocked ? plain(t.blocked.why || '', 200) : '';
  return (need && need.text) || s.needs || s.result || b || (t.state === 'failed' && plain(t.error || '', 200)) || (t.state === 'working' && plain(t.now || '', 200)) || oneLine(t.last) || '';
}
// a markdown answer's first words on one line
export const oneLine = (s) => plain(String(s || '').replace(/```[\s\S]*?(```|$)/g, ' ').replace(/^#+\s+/gm, '').replace(/[*_`>]+/g, '').replace(/\[([^\]]*)\]\([^)]*\)/g, '$1').replace(/\s+/g, ' '), 200);

// --- what can be done from a row ------------------------------------------------------------------

const A = {
  settle: { id: 'settle', label: 'Done', icon: 'check', tone: 'ok' },
  open: { id: 'open', label: 'Back to work', icon: 'undo', tone: 'accent' },
  followUp: { id: 'open', label: 'New task from it', icon: 'plus', tone: 'accent' },
  sendBack: { id: 'write', label: 'Send back', icon: 'reply', tone: 'accent' },
  write: { id: 'write', label: 'Write to it', icon: 'reply', tone: 'accent' },
  first: { id: 'first', label: 'First', icon: 'arrow-up', tone: 'accent' },
  retry: { id: 'retry', label: 'Try again', icon: 'refresh', tone: 'accent' },
  pr: { id: 'pr', label: 'Open a pull request', icon: 'upload', confirm: { title: 'Open a pull request?', message: 'People outside xbin will see it.', label: 'Open it' } },
  details: { id: 'details', label: 'Details', icon: 'info' },
  change: { id: 'change', label: 'Change', icon: 'doc' },
  chat: { id: 'chat', label: 'Conversation', icon: 'chat' },
};
const OVER = new Set(['merged', 'closed', 'done', 'deleted']);

/** isOver(task): nothing of it goes on any more. */
export const isOver = (t) => OVER.has(t.phase) || ['cancelled', 'deleted'].includes(t.state);

/**
 * taskActs(task, {act, host, pr}): what a person may do with a task —
 * {lead, trail, menu, main}: the row's two swipes, what its long press (and
 * its own screen's ⋯) has besides, and `main`, the one its own screen fills a
 * button for. act: may they (model/projects.js can); pr: the backend can open
 * a pull request.
 */
export function taskActs(t, { act = true, host = 'GitHub', pr = false } = {}) {
  const pull = openPull(t);
  const url = pull ? safeUrl(pull.url) : '';
  const s = settleActions(t, act);
  const merge = mergeable(t) && url ? { id: 'link', url, label: `Merge on ${host}`, icon: 'external', tone: 'ok' } : null;
  const see = url && !merge ? { id: 'link', url, label: `Open on ${host}`, icon: 'external' } : null;
  const stop = act && !isOver(t) && !t.placeholder ? { id: 'stop', label: groupOf(t) === 'next' ? 'Take off' : 'Stop', icon: 'xmark', tone: 'danger', confirm: { title: `Stop #${t.n}?`,
    message: 'It ends, with everything it started. Its conversation and its branch stay.', label: 'Stop it', destructive: true } } : null;
  const open = s.open ? A.open : s.followUp ? A.followUp : null;
  const talk = act && t.run && !t.placeholder && !s.followUp && t.phase !== 'deleted';
  const rests = groupOf(t) === 'pulls' || s.done;
  const write = talk ? (rests ? A.sendBack : A.write) : null;
  const canPR = pr && act && !pull && t.branch && t.ws === 'ready' && !isOver(t) && t.deliver !== 'answer' ? A.pr : null;
  let lead = null, trail = [];
  switch (groupOf(t)) {
    case 'needs': lead = s.done ? A.settle : t.ws === 'failed' && act ? A.retry : null; trail = [write, stop]; break;
    case 'pulls': lead = merge || see; trail = [write, stop]; break;
    case 'working': lead = s.done ? A.settle : null; trail = [stop, write]; break;
    case 'next': lead = act && !t.placeholder && t.place > 1 ? A.first : null; trail = [stop]; break;
    default: lead = open; trail = []; break;
  }
  trail = trail.filter(Boolean);
  const swiped = new Set([lead, ...trail]);
  const menu = [A.details, t.change && t.change.files ? A.change : null, A.chat, merge, see, s.done ? A.settle : null, open, canPR, write, stop].filter((x) => x && !swiped.has(x));
  // its own screen: one filled button, the next step that is a person's
  const main = merge || (s.done ? A.settle : null) || (t.ws === 'failed' && act ? A.retry : null) || open || (t.state === 'ci-failed' ? write : null) || (groupOf(t) === 'needs' ? null : canPR);
  return { lead, trail, menu, main };
}

/** runOf(need): what an approval that waits would let run (model/conv-row.js wouldRun: {text, whole, allow}), or null. */
export const runOf = (need) => { const n = need && need.item; return n ? wouldRun(n.pendingState || (!n.subRun || n.subRun === n.run.id ? n.run.pendingState : null)) : null; };

/** taskRow(task, {need, act, host, pr, agent}): a task as a row (above); run: its conversation; would: what would run, when that is what waits. */
export function taskRow(t, o = {}) {
  const st = stateOf(t, o), would = o.need && o.act !== false ? runOf(o.need) : null;
  const group = groupOf(t);
  const pull = openPull(t);
  const marks = [];
  const checks = pull && group !== 'done' ? prChip(pr0(t, pull), null) : null;
  if (checks && checks.checksTone && checks.checksTone !== 'run') marks.push({ icon: checks.checksTone === 'ok' ? 'check-circle' : 'error', tone: checks.checksTone === 'ok' ? 'ok' : 'danger', label: checks.checksText });
  if (t.size === 'big') marks.push({ icon: 'box', label: 'in a sandbox of its own' });
  const delta = group === 'pulls' || group === 'done' ? changeWords(t.change) : '';
  return {
    key: `t${t.n}`, n: t.n, run: t.run || 0, group, title: plain(t.title, 200) || `Task ${t.n}`,
    line: [t.placeholder ? '' : `#${t.n}`, st.text + (delta ? `, ${delta}` : '')].filter(Boolean).join(' '),
    state: st, text: would ? would.text : underneath(t, o.need), would, need: o.need || null, at: t.placeholder ? 0 : (o.need && o.need.since) || t.updatedMs || t.createdMs || 0,
    live: st.live || '', marks, tone: st.tone || '',
    // what a tap opens: a pull request and what isn't under way its own screen (the change, the checks, the brief), else its conversation
    opens: t.placeholder ? '' : group === 'pulls' || group === 'next' || group === 'done' ? 'task' : 'chat',
    ...(t.placeholder ? { lead: null, trail: [], menu: [] } : taskActs(t, o)),
  };
}
// a pull request with the checks its task's summary says, once it has one
const pr0 = (t, p) => (t.ci && t.ci.state && t.ci.state !== 'none' ? { ...p, checks: t.ci.state } : p);

const PULLS = { 'ci-passed': 0, 'awaiting-review': 1, 'ci-failed': 2, ci: 3 };
const byNew = (a, b) => (b.updatedMs || 0) - (a.updatedMs || 0) || (b.n || 0) - (a.n || 0);
const ORDER = {
  next: (a, b) => (a.place || 1e9) - (b.place || 1e9) || (a.createdMs || 0) - (b.createdMs || 0) || (a.n || 0) - (b.n || 0),
  pulls: (a, b) => (PULLS[a.state] ?? 4) - (PULLS[b.state] ?? 4) || byNew(a, b),
};

/**
 * taskGroups(tasks, {needs, act, host, pr}): the list — each part that has
 * tasks, with its rows, what waits newest first as in every list of the app.
 * needs: model/project-needs.js needRows: a task's says why it waits; the
 * coordinator's own question is a row of Needs you too.
 */
export function taskGroups(tasks, o = {}) {
  const needs = o.needs || [];
  const by = new Map(needs.filter((r) => r.n).map((r) => [r.n, r]));
  const of = new Map(GROUPS.map((g) => [g.key, []]));
  for (const t of tasks || []) of.get(groupOf(t)).push(t);
  const since = (t) => (by.get(t.n) || {}).since || t.updatedMs || 0, needOrder = (a, b) => since(b) - since(a) || (b.n || 0) - (a.n || 0);
  return GROUPS.map((g) => {
    const list = of.get(g.key).sort(g.key === 'needs' ? needOrder : ORDER[g.key] || byNew);
    const rows = list.map((t) => ({ ...taskRow(t, { ...o, need: g.key === 'needs' ? by.get(t.n) || null : null }), task: t }));
    if (g.key === 'needs') {
      rows.unshift(...needs.filter((r) => !r.n).map((r) => ({ key: r.key, n: 0, run: r.run, group: 'needs', title: 'Coordinator', line: NEED[r.reason] || 'Needs you',
        state: { text: NEED[r.reason] || 'Needs you', tone: 'warn', live: 'needs' }, text: r.text, at: r.since, live: 'needs', marks: [], tone: 'warn', opens: 'chat', lead: null, trail: [], menu: [], task: null })));
    }
    return { ...g, rows };
  }).filter((g) => g.rows.length);
}

/** movedBefore(ns, n, before): the order of the numbers ns with n standing before `before` (null: last). */
export function movedBefore(ns, n, before) {
  const rest = ns.filter((x) => x !== n);
  const i = before == null ? rest.length : rest.indexOf(before);
  if (i < 0) return ns;
  rest.splice(i, 0, n);
  return rest;
}

// --- projects -------------------------------------------------------------------------------------------

/** projectRow(view, {seen}): a project as a row of the list — what waits, what runs, the last thing that happened. seen: the newest event its person has seen. */
export function projectRow(pv, { seen = 0 } = {}) {
  const c = pv.counts || {}, s = needSplit(pv), team = pv.kind === 'team' || pv.kind === 'membership';
  const live = pv.state === 'active';
  const words = [s.asks ? `${s.asks} ${s.asks === 1 ? 'needs' : 'need'} you` : '', s.ready ? `${s.ready} ready to merge` : '',
    c.working ? `${c.working} working` : '', c.queued ? `${c.queued} next` : ''].filter(Boolean);
  const l = pv.last && feedWords({ ...pv.last, body: pv.last.body || { text: pv.last.text, by: pv.last.by } });
  const what = l ? cap([plain(pv.last.title || '', 80), l.label].filter(Boolean).join(': ')) : '';
  const making = pv.workspace && ['queued', 'creating'].includes(pv.workspace.state);
  return {
    key: `p${pv.id}`, title: plain(pv.name, 120) || `Project ${pv.id}`,
    line: !live ? cap(pv.state) : making ? 'Making its workspace' : pv.workspace && pv.workspace.state === 'failed' ? 'Its workspace could not be made' : words.slice(0, 2).join(', ') || 'Nothing at work',
    text: what || (pv.repos || []).map((r) => r.repo).join(', '),
    at: (l && l.when) || pv.updatedMs || 0, unread: !!(live && l && seen && pv.last.id > seen),
    live: !live ? '' : s.asks ? 'needs' : c.working || making ? 'work' : '', waits: s.asks,
    marks: team ? [{ icon: 'people', label: 'team project' }] : [],
  };
}

// --- the feed --------------------------------------------------------------------------------------------

const KIND_ICON = { 'task.created': 'plus', 'task.state': 'chat', 'task.human': 'person', 'task.cancel': 'xmark', 'task.settle': 'check', workspace: 'box', 'pr.opened': 'branch', 'pr.ready': 'check-circle',
  'ci.failed': 'error', 'ci.stuck': 'warning', review: 'eye', comment: 'chat', merged: 'check-circle', closed: 'xmark', push: 'upload', issue: 'flag', note: 'info' };
const KIND_TONE = { ok: 'ok', bad: 'danger', warn: 'warn' };
const KIND_WORDS = { 'task.created': 'New task', 'task.state': 'Turn ended', 'task.human': 'Someone wrote to it', 'task.cancel': 'Stopped', 'task.settle': 'Settled', 'pr.ready': 'Checks passed', comment: 'Comment',
  review: 'Review', issue: 'New issue' };

// kinds whose own words say what happened ("opened PR #61 on acme/web"): they are the line, not a line under a label
const SAYS = new Set(['task.state', 'task.settle', 'note', 'workspace', 'pr.opened', 'merged', 'closed', 'push']);

/** feedRow(event, task's title): what happened, as a letter is listed: from which task, what, how it starts, when. */
export function feedRow(ev, title = '') {
  const w = feedWords(ev), says = SAYS.has(w.kind) && !!w.text;
  return { key: `e${w.id}`, id: w.id, n: w.n, title: plain(title, 160) || (w.n ? `Task ${w.n}` : 'The project'),
    line: [w.n ? `#${w.n}` : '', says ? cap(w.text) : KIND_WORDS[w.kind] || cap(w.label), w.by && !says ? `by ${w.by}` : ''].filter(Boolean).join(' '), text: says ? '' : w.text, at: w.when, icon: KIND_ICON[w.kind] || 'info', tone: KIND_TONE[w.tone] || 'muted', url: w.url, woke: w.wake };
}

/** feedDays(rows, {seen}): the feed with a day before each day's rows, newest first — [{day} | {row}]; a row newer than `seen` is unread. */
export function feedDays(rows, { seen = 0, dayOf = (ms) => new Date(ms).toDateString() } = {}) {
  const out = [];
  let day = '';
  for (const r of rows) {
    const d = dayOf(r.at);
    if (d !== day) { day = d; out.push({ key: `d${d}`, day: r.at }); }
    out.push({ key: r.key, row: { ...r, unread: !!seen && r.id > seen } });
  }
  return out;
}

export { count as countWords };
