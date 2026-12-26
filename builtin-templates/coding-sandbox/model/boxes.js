// model/boxes.js — the sandboxes as a phone lists them: yours and those
// shared with you (model/mine.js), and for an operator everyone's
// (model/ops.js), as one kind of row — its state in a word, what works in
// it, its memory and disk against their size, what may be done with it — in
// sections by what a person decides (needs a look, runs, stopped). The
// native view's (native/boxes.js, native/box.js); pure functions: no lit,
// no DOM, no calls.
import * as F from './format.js';
import * as O from './ops.js';
import * as M from './mine.js';

// A state as a row says it: a word, or what is under way.
export const WORDS = {
  creating: 'Being made', stopped: 'Stopped', starting: 'Starting', running: 'Running', stopping: 'Stopping',
  archiving: 'Being archived', archived: 'Archived', thawing: 'Being restored', deleting: 'Being deleted', error: 'Failed',
};
const MOVING = new Set(['creating', 'starting', 'stopping', 'archiving', 'thawing', 'deleting']);
export const moving = (state) => MOVING.has(state);

const GIB = 1 << 30;
const plural = (n, one, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;
export const gib = (bytes) => { const g = bytes / GIB; return g >= 10 || Number.isInteger(g) ? String(Math.round(g)) : g.toFixed(1); };

// memory: a running sandbox's memory against its size, for a meter; null
// where the substrate doesn't measure (or hasn't yet).
export function memory(s) {
  const u = s && s.usage;
  if (!u || !u.memBytes) return null;
  const max = u.memMaxBytes || ((s.size && s.size.memMiB) || 0) * (1 << 20);
  if (!max) return null;
  const v = u.memBytes / max;
  return { value: Math.min(1, v), used: gib(u.memBytes), max: gib(max), detail: `${gib(u.memBytes)} of ${gib(max)} GiB`, tone: v >= 0.95 ? 'danger' : v >= 0.8 ? 'warn' : 'accent' };
}
// disk: what it takes of its disk.
export function disk(s) {
  const max = ((s && s.size && s.size.diskGiB) || 0) * GIB;
  if (!s || !s.diskBytes || !max) return null;
  const v = s.diskBytes / max;
  return { value: Math.min(1, v), used: gib(s.diskBytes), max: gib(max), detail: `${gib(s.diskBytes)} of ${gib(max)} GiB`, tone: v >= 0.95 ? 'danger' : v >= 0.8 ? 'warn' : 'accent' };
}
// cpu: its CPU as a share of the cores it has ("0.4 of 4").
export function cpu(s) {
  const u = s && s.usage;
  if (!u || u.cpuPct == null) return null;
  const n = (s.size && s.size.vcpus) || 1;
  const v = u.cpuPct / 100 / n;
  return { value: Math.min(1, v), pct: Math.round(u.cpuPct / n), detail: `${(u.cpuPct / 100).toFixed(1)} of ${plural(n, 'core')}`, tone: v >= 0.9 ? 'warn' : 'accent' };
}

// usageSeries: the last hour as a chart's two lines, both a share (0 to 1): its
// processor of the cores it has, its memory of its size; null without readings.
export function usageSeries(s) {
  const pts = (s && s.usage && s.usage.series) || [];
  const n = (s && s.size && s.size.vcpus) || 1;
  const max = (s && s.usage && s.usage.memMaxBytes) || ((s && s.size && s.size.memMiB) || 0) * (1 << 20);
  if (pts.length < 2 || !max) return null;
  return [{ name: 'Processor', points: pts.map((p) => [p.t, +(p.cpu / n / 100).toFixed(3)]) }, { name: 'Memory', points: pts.map((p) => [p.t, +(p.mem / max).toFixed(3)]) }];
}

// AGENTS: the coding agents known by the command that runs them (an exec's
// argv, or the shell line it is started with).
const AGENTS = [[/claude/, 'Claude Code'], [/codex/, 'Codex'], [/gemini/, 'Gemini CLI'], [/opencode/, 'OpenCode']];
const agentOf = (text) => (AGENTS.find(([re]) => re.test(text)) || [])[1] || '';

// execRows: what runs in a sandbox now, the newest first: a coding agent, a
// terminal, a command — and since when.
export function execRows(execs) {
  return (execs || []).filter((x) => x.state === 'running').map((x) => {
    const cmd = x.cmd || (x.argv || []).join(' ');
    const agent = agentOf((x.argv || [])[0] || x.cmd || '');
    const shell = !!x.tty && !agent;
    return { id: x.id, agent, title: agent || (shell ? 'Terminal' : x.label || cmd || 'A command'), detail: agent || shell || x.label ? cmd : '',
      cwd: x.cwd || '', icon: agent ? 'agent' : shell ? 'terminal' : 'bolt', live: agent ? 'agent' : 'work', started: x.started || 0 };
  }).sort((a, b) => b.started - a.started);
}

// one: a sandbox (raw: as the manager answers it) as a row; mine and op are
// its rows of model/mine.js and model/ops.js, either may be missing.
function one(raw, mine, op) {
  const state = raw.state;
  const execs = raw.execsRunning || 0;
  const r = mine || op;
  const failed = state === 'error';
  const line = failed ? raw.stateDetail || 'Failed'
    : MOVING.has(state) ? [WORDS[state], raw.stateDetail].filter(Boolean).join(': ')
    : state === 'running' ? (execs ? `Running, ${plural(execs, 'command')}` : 'Running, idle')
    : WORDS[state] || state;
  const whose = [op && op.consumer, op && op.owner !== '—' ? op.owner : ''].filter(Boolean).join(', ');
  const size = (raw.size && raw.size.id) || '';
  const acts = new Set((r.actions || []).map((a) => a.id));
  return {
    id: raw.id, name: raw.name, state, word: WORDS[state] || state, line, failed, moving: MOVING.has(state),
    tone: failed ? 'danger' : state === 'running' ? 'ok' : 'muted', live: failed ? '' : MOVING.has(state) || execs ? 'work' : '',
    here: !!mine, owned: !!(mine && mine.mine), op: !!op, execs, at: raw.lastActive || 0,
    about: [r.image, size].filter(Boolean).join(', '), whose, image: r.image, size, sizeText: r.sizeText,
    sizeShort: raw.size && raw.size.memMiB ? `${gib(raw.size.memMiB * (1 << 20))} GiB, ${plural(raw.size.vcpus, 'core')}` : '', diskMax: raw.size && raw.size.diskGiB ? `${raw.size.diskGiB} GiB` : '',
    memory: state === 'running' ? memory(raw) : null, disk: disk(raw), cpu: state === 'running' ? cpu(raw) : null,
    egress: raw.egress || 'none', egressText: F.egressText(raw), isolation: r.isolation, sudo: !!raw.sudo, workdir: raw.workdir || '/',
    owner: r.owner, consumer: op ? op.consumer : '', stateDetail: raw.stateDetail || '', restartNeeded: !!raw.restartNeeded,
    team: raw.visibility === 'team', visibility: raw.visibility || 'private', members: raw.members || [], shares: raw.shares || [],
    shared: raw.visibility === 'team' || (raw.shares || []).length > 0 || (raw.members || []).length > 0,
    canStart: acts.has('start'), canStop: acts.has('stop'), canDelete: acts.has('delete'),
    canFiles: !!(mine && mine.canFiles), filesWhy: mine ? mine.filesWhy : 'only the people who may use it see its files',
    canTerminal: !!(mine && mine.canTerminal), termWhy: mine ? mine.termWhy : 'only the people who may use it open a terminal',
    canShare: !!(mine && mine.canShare), snapshots: !!(op && op.actions.some((a) => a.id === 'snapshots')),
    readOnly: !!(mine && mine.readOnly),
  };
}

// all(state, now): every sandbox the person can see here, once each: theirs
// (state.mine) and, for an operator, everyone's (state.ops). What the
// operators' answer says of one is newer or equal; what the person may do
// with it comes from their own list.
export function all({ mine, ops, me }, now = Date.now()) {
  const m = new Map(M.myRows(mine, me, now).map((r) => [r.id, r]));
  const o = new Map(O.sandboxRows(ops, now).map((r) => [r.id, r]));
  const raw = new Map();
  for (const s of (ops && ops.sandboxes) || []) raw.set(s.id, s);
  for (const s of mine || []) raw.set(s.id, { ...(raw.get(s.id) || {}), ...s });
  return [...raw.values()].map((s) => one(s, m.get(s.id), o.get(s.id))).sort((a, b) => b.at - a.at || a.id.localeCompare(b.id));
}

// FILTERS: whose sandboxes the list shows; an operator's alone has both.
export function filters(rows, operator) {
  const mine = rows.filter((r) => r.here).length;
  return operator ? [{ value: 'mine', label: 'Mine', badge: String(mine) }, { value: 'all', label: 'All', badge: String(rows.length) }] : [];
}

// shown: the rows the list shows: whose, and what the search says.
export function shown(rows, { filter = 'mine', query = '' } = {}) {
  const q = query.trim().toLowerCase();
  return rows.filter((r) => (filter === 'all' || r.here)
    && (!q || `${r.name} ${r.id} ${r.image} ${r.owner} ${r.consumer} ${r.word}`.toLowerCase().includes(q)));
}

// sections: what needs a look, what runs (or is on its way), what is
// stopped; one kind alone needs no header.
export function sections(rows) {
  const out = [
    { id: 'look', title: 'Needs a look', rows: rows.filter((r) => r.failed) },
    { id: 'runs', title: 'Running', rows: rows.filter((r) => !r.failed && (r.state === 'running' || r.moving)) },
    { id: 'rest', title: 'Stopped', rows: rows.filter((r) => !r.failed && r.state !== 'running' && !r.moving) },
  ].filter((s) => s.rows.length);
  return out;
}

// rowWords: a row's two lines: what works in it (or why it failed), then
// what it is — whose, where everyone's are listed. Under a header that says
// Stopped, a stopped one says what it is at once.
export function rowWords(r, { everyone = false, headed = false } = {}) {
  const what = everyone && r.whose ? r.whose : r.about;
  if (headed && r.state === 'stopped') return { line: what, text: '' };
  return { line: r.line, text: r.memory ? `${r.memory.detail}, ${what}` : what };
}
// tight: its memory is near its end: then the row draws it.
export const tight = (r) => !!r.memory && r.memory.value >= 0.75;

// stopAsk: what a stop ends, or null: nothing runs in it, so it stops at once.
export const stopAsk = (r) => (r.execs ? { title: `Stop ${r.name}?`, message: `${plural(r.execs, 'command')} ${r.execs === 1 ? 'runs' : 'run'} in it and ${r.execs === 1 ? 'ends' : 'end'}.`, label: 'Stop', destructive: true } : undefined);
export const deleteAsk = (r) => ({ title: `Delete ${r.name}?`, message: r.owned || !r.op ? 'Its files and snapshots go with it.' : `Its files and snapshots go with it, for everyone who uses it in ${r.consumer}.`, label: 'Delete', destructive: true });

// suggestName: a name no sandbox of theirs has: dev, dev-2, dev-3…
export function suggestName(rows) {
  const has = new Set(rows.map((r) => r.name.toLowerCase()));
  for (let i = 1; ; i++) { const n = i === 1 ? 'dev' : `dev-${i}`; if (!has.has(n)) return n; }
}

// problem: what keeps the manager from working, for a banner: its title,
// its words, and whether a workspace admin has to act (the grant). null: nothing.
export function problem(app) {
  const errs = [app.opsErr, app.mineErr, app.helloErr, ...(app.ops ? O.backendInfo(app.ops).errors : [])].filter(Boolean);
  if (!errs.length) return null;
  if (errs.some((e) => /cap:sandboxes/.test(e))) return { title: 'Waits for a workspace admin', text: 'The grant cap:sandboxes is not approved yet.', grant: true };
  return { title: 'The sandboxes can\'t be reached', text: [...new Set(errs)].join('\n') };
}

// usageMeters: a consumer's or a person's use against the quota that binds
// it: a meter for each limited figure, words for the rest.
const UNITS = { sandboxes: 'Sandboxes', running: 'Running', memMiB: 'Memory', vcpus: 'Cores', diskGiB: 'Disk' };
const figure = (k, v) => (k === 'memMiB' ? `${+(v / 1024).toFixed(1)}` : String(v));
const unit = (k) => (k === 'memMiB' || k === 'diskGiB' ? ' GiB' : '');
export function usageMeters(row) {
  const meters = row.cells.filter((c) => c.limit).map((c) => ({ key: c.key, label: UNITS[c.key], value: Math.min(1, c.used / c.limit),
    detail: `${figure(c.key, c.used)} of ${figure(c.key, c.limit)}${unit(c.key)}`, tone: c.over ? 'danger' : c.full ? 'warn' : 'accent' }));
  const words = row.cells.filter((c) => !c.limit && c.used).map((c) => `${figure(c.key, c.used)}${unit(c.key)} ${UNITS[c.key].toLowerCase()}`);
  return { meters, words: words.join(', ') };
}
