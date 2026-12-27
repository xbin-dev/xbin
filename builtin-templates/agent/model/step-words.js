// model/step-words.js — what a step is called on one line of 300 points, and
// what a group of them is called while it goes on and afterwards (D425), for
// the app's view of a turn (model/turns.js).
//
// A call's headline (model/tool-heads.js) is an order, as the model wrote it:
// "Run the tests". A line says what happens: "Running the tests" while it
// does, "Ran the tests" once it did. Where the headline is a command or an
// address the line says it in words: "Ran go test ./...", "Called books".
//
//   titleOf(b)       a block's line: the present while it works, else the past
//   detailOf(b)      at the line's end: how long, how much, what it came to
//   nowWords(g, …)   a live group's title: what it is at, by kind, so that it
//                    holds still while one file after another is read
//   doneWords(g)     a finished one's title and detail
//   spanWords(s)     "12 s", "2 min 14 s", "1 h 5 min"
//
// Pure (no DOM): node-tested in hack/agent-template-step-words.test.mjs.
import { parseArgs } from './tool-heads.js';

// verb → [while, after]. A regular verb is made below; these are not.
const IRREGULAR = {
  read: ['Reading', 'Read'], write: ['Writing', 'Wrote'], run: ['Running', 'Ran'], find: ['Finding', 'Found'], send: ['Sending', 'Sent'],
  get: ['Getting', 'Got'], set: ['Setting', 'Set'], put: ['Putting', 'Put'], make: ['Making', 'Made'], take: ['Taking', 'Took'], build: ['Building', 'Built'],
  rebuild: ['Rebuilding', 'Rebuilt'], begin: ['Beginning', 'Began'], start: ['Starting', 'Started'], stop: ['Stopping', 'Stopped'], plan: ['Planning', 'Planned'],
  keep: ['Keeping', 'Kept'], tell: ['Telling', 'Told'], see: ['Looking at', 'Saw'], show: ['Showing', 'Showed'], do: ['Doing', 'Did'], go: ['Going', 'Went'],
  split: ['Splitting', 'Split'], cut: ['Cutting', 'Cut'], commit: ['Committing', 'Committed'], grep: ['Searching', 'Searched'], diff: ['Comparing', 'Compared'],
  drop: ['Dropping', 'Dropped'], swap: ['Swapping', 'Swapped'], map: ['Mapping', 'Mapped'], ship: ['Shipping', 'Shipped'], strip: ['Stripping', 'Stripped'],
  undo: ['Undoing', 'Undid'], redo: ['Redoing', 'Redid'], hold: ['Holding', 'Held'], bring: ['Bringing', 'Brought'], think: ['Thinking', 'Thought'],
  sleep: ['Sleeping', 'Slept'], forget: ['Forgetting', 'Forgot'], reread: ['Rereading', 'Reread'], draw: ['Drawing', 'Drew'], pick: ['Picking', 'Picked'],
  debug: ['Debugging', 'Debugged'], format: ['Formatting', 'Formatted'], submit: ['Submitting', 'Submitted'], refer: ['Referring', 'Referred'], bump: ['Bumping', 'Bumped'],
  scan: ['Scanning', 'Scanned'], trim: ['Trimming', 'Trimmed'], wrap: ['Wrapping', 'Wrapped'], unwrap: ['Unwrapping', 'Unwrapped'], log: ['Logging', 'Logged'],
  tag: ['Tagging', 'Tagged'], reset: ['Resetting', 'Reset'], lay: ['Laying', 'Laid'], teach: ['Teaching', 'Taught'], buy: ['Buying', 'Bought'], pay: ['Paying', 'Paid'], rewrite: ['Rewriting', 'Rewrote'],
};
// a regular one is trusted only when it is a verb a step begins with: another first word ("Invoices", "$", "GET") stays
const REGULAR = new Set((''
  + 'accept|add|adjust|analyse|analyze|answer|append|apply|approve|archive|ask|assert|attach|audit|await|calculate|call|cancel|change|check|clean|clear|'
  + 'click|clone|close|collect|combine|compare|compile|compute|configure|confirm|connect|convert|copy|correct|count|crawl|create|deduplicate|define|delete|'
  + 'deliver|deploy|describe|detect|determine|disable|discard|discover|document|download|draft|edit|email|enable|ensure|enter|estimate|evaluate|examine|'
  + 'execute|expand|explain|explore|export|extend|extract|fetch|fill|filter|finish|fix|flag|gather|generate|group|guess|handle|identify|implement|import|'
  + 'improve|include|increase|index|inline|insert|inspect|install|integrate|investigate|join|jot|label|launch|learn|link|list|listen|load|locate|look|mark|'
  + 'match|measure|merge|message|migrate|mock|modify|monitor|move|name|navigate|note|notify|observe|open|order|parse|patch|pin|poll|preview|print|probe|'
  + 'process|profile|propose|publish|pull|push|query|queue|raise|reach|recall|receive|recheck|record|recover|reduce|refactor|refine|refresh|register|'
  + 'release|reload|remember|remind|remove|rename|render|reorder|repair|replace|reply|report|request|research|resolve|restart|restore|resume|retry|return|'
  + 'reuse|revert|review|revise|rotate|save|schedule|scrape|search|select|separate|serve|share|simplify|sketch|smooth|sort|stage|start|stash|store|stream|'
  + 'summarise|summarize|switch|sync|tail|test|tidy|touch|trace|track|transform|translate|trigger|try|turn|type|uninstall|unschedule|update|upgrade|upload|'
  + 'use|validate|verify|view|visit|wait|walk|warm|watch|wire|work|zip').split('|'));
const VOWEL = /[aeiou]/;
function regular(v) {
  if (/e$/.test(v) && !/(ee|oe|ye)$/.test(v)) return [v.slice(0, -1) + 'ing', v + 'd'];
  if (/[^aeiou]y$/.test(v)) return [v + 'ing', v.slice(0, -1) + 'ied'];
  if (/^[^aeiou]*[aeiou][^aeiouwxy]$/.test(v) && v.length <= 4 && VOWEL.test(v)) return [v + v.at(-1) + 'ing', v + v.at(-1) + 'ed'];
  return [v + 'ing', v + 'ed'];
}
const cap = (s) => s.charAt(0).toUpperCase() + s.slice(1);
/** inflect(headline, live): "Run the tests" → "Running the tests" or "Ran the tests"; words that begin with no verb stay, and so does what begins small: a command ("go vet") is no order. */
export function inflect(headline, live) {
  const t = String(headline || '').trim(), m = /^([A-Z][A-Za-z]*)(?=[\s:]|$)/.exec(t);
  if (!m) return t;
  const v = m[1].toLowerCase(), f = IRREGULAR[v] || (REGULAR.has(v) ? regular(v) : null);
  return f ? cap(f[live ? 0 : 1]) + t.slice(m[1].length) : t;
}

// --- a call ---------------------------------------------------------------------------------

/** shortPath(p): the end of a path that names it: "/work/api/internal/store.go" → "internal/store.go". */
export function shortPath(p) {
  const s = String(p || '').replace(/\/+$/, ''), parts = s.split('/').filter(Boolean);
  return s.startsWith('/') || parts.length > 3 ? parts.slice(-2).join('/') || s : s;
}
const place = (url) => String(url || '').replace(/^https?:\/\/(www\.)?/, '').replace(/[?#].*$/, '').replace(/\/$/, '');
const words = (s) => String(s || '').replace(/[_-]+/g, ' ').trim();
const one = (s) => String(s ?? '').replace(/\s+/g, ' ').trim();

// what a call without the model's own summary is, said as an order: the readings of model/tool-heads.js are commands,
// addresses and names there
function order(b, a) {
  switch (b.name) {
    case 'bash': case 'acp:execute': return a.command ? `Run ${one(a.command)}` : '';
    case 'read': case 'write': case 'file_read': case 'file_write': case 'file_edit': case 'edit': case 'file_view':
      return `${{ read: 'Read', file_read: 'Read', write: 'Write', file_write: 'Write', file_view: 'Look at' }[b.name] || 'Edit'} ${shortPath(a.path || a.name) || 'a file'}`;
    case 'ls': return `List ${shortPath(a.path) || 'the files'}`;
    case 'glob': return `Find ${a.pattern || 'files'}`;
    case 'grep': return `Search for ${one(a.pattern)}`;
    case 'xbin_call': { const m = /^\/api\/(?:[^/]+\/)?([^/?]+)/.exec(a.path || ''); return m ? `Call ${m[1]}` : ''; }
    case 'web_fetch': return a.url ? `Read ${place(a.url)}` : '';
    case 'js_eval': return 'Run a script';
    case 'subagent_wait': { const n = Array.isArray(a.ids) ? a.ids.length : 0; return n > 1 ? `Wait for ${n} subagents` : 'Wait for a subagent'; }
    case 'yield': return a.until_job ? 'Wait for a job' : a.seconds ? `Wait ${spanWords(a.seconds)}` : '';
  }
  if (XBIN[b.name]) return XBIN[b.name](String(a.tile || a.path || '').split('/').pop() || 'a tile', a);
  if (String(b.name).startsWith('mcp:')) { const [, srv, tool] = String(b.name).split(':'); return `Use ${words(srv) || 'a server'}${tool ? `: ${words(tool)}` : ''}`; }
  return '';
}
// a workspace agent's own tools (API.md §Workspace mode), by what they do to which tile
const XBIN = {
  workspace_map: () => 'Look over the workspace', tile_status: (t) => `Check on ${t}`, tile_logs: (t) => `Read ${t}'s logs`, tile_api_doc: (t) => `Look up what ${t} can do`,
  tile_call: (t, a) => (String(a.method || 'GET').toUpperCase() === 'GET' ? `Ask ${t}` : `Call ${t}`), tile_create: () => 'Create a tile', repo_look: () => 'Look through a repository',
  docs_search: (t, a) => (a.query ? `Search the docs for ${one(a.query)}` : 'Search the docs'), docs_read: () => 'Read the docs', web_read: (t, a) => (a.url ? `Read ${place(a.url)}` : 'Read a page'),
  tile_agents: () => 'Check on the tile agents', tile_agent_brief: (t) => `Write a brief for ${t}'s agent`, tile_agent_start: (t) => `Start ${t}'s agent`, tile_agent_message: () => 'Message a tile agent',
  tile_agent_status: () => 'Check on a tile agent', tile_agent_result: () => 'Read a tile agent\'s result', tile_agent_cancel: () => 'Stop a tile agent', tile_agent_nudge: () => 'Nudge a tile agent',
  sessions: () => 'Look at the sessions', session_end: () => 'End a session', pending_requests: () => 'Check what waits for you', request_withdraw: () => 'Withdraw a request', updates: () => 'Check for updates',
  plan: () => 'Plan the steps', plan_propose: () => 'Propose a plan', admin_propose: () => 'Propose changes', admin_changes: () => 'Look at the changes', preview: () => 'Preview the changes', screens: () => 'Look at the screens',
  notebook_read: () => 'Read the notebook', notebook_search: () => 'Search the notebook', notebook_write: () => 'Write the notebook', notebook_edit: () => 'Edit the notebook', notebook_archive: () => 'Archive a notebook page',
  mcp_tools: () => 'Look at the MCP servers', mcp_call: (t, a) => `Use ${words(a.server) || 'a server'}${a.tool ? `: ${words(a.tool)}` : ''}`, import_check: () => 'Check an import', account_lookup: () => 'Look up an account',
};
const orders = new WeakMap(); // block → its order (its arguments parsed once)
function orderOf(b) {
  let t = orders.get(b);
  if (t === undefined) {
    const a = parseArgs(b.args), said = typeof a.summary === 'string' && a.summary.trim();
    // (an adapter's own words for a call are its headline, with `$ cmd` or backticks where they are a command)
    t = (!said && !b.acp && order(b, a)) || String(b.headline || b.name || 'Work').replace(/^\$ /, 'Run ').replace(/^`([^`]+)`$/, 'Run $1');
    if (t === b.name && /^[a-z]+(_[a-z]+)+$/.test(t)) t = cap(words(t)); // (a tool nobody named in words: its own, readable)
    if (b.name === 'acp:execute' && !/^[A-Z]/.test(t)) t = `Run ${t}`; // (the command is what it called itself)
    orders.set(b, t);
  }
  return t;
}
/** isLive(state): the call isn't over (model/fold.js). */
export const isLive = (st) => st === 'running' || st === 'writing' || st === 'waiting' || st === 'approval';

// what the engine's notices are, by their first line; the last as the workspace agent's page has it (ws/words.js updates)
const NOTICES = [[/^\[direct message/, 'A message to a coding agent'], [/^\[results of the runs/, 'Read what the runs before it answered'], [/^\[workspace updates/, 'Updates from xbin and your tile agents']];
/** titleOf(b): a block of the work on one line. */
export function titleOf(b) {
  switch (b.k) {
    case 'tool': return inflect(orderOf(b), isLive(b.state));
    case 'agent': return (b.link && b.link.label) || b.headline || 'Subagent';
    case 'notice': return (NOTICES.find(([re]) => re.test(b.text || '')) || ['', 'Read what the subagents answered'])[1];
    case 'step': return stepWords(b);
  }
  return one(b.text);
}

/** stepWords(b): a journal line of the engine's. */
export function stepWords(b) {
  const d = b.detail || {}, t = one(d.text);
  switch (b.kind) {
    case 'yield': return d.untilJob ? 'Waited for a job' : `Waited ${spanWords(d.seconds)}`;
    case 'compaction': return d.undone ? `Undid the summary of ${d.messages} message${d.messages === 1 ? '' : 's'}` : d.messages ? `Summarised ${d.messages} earlier message${d.messages === 1 ? '' : 's'}` : 'Made room in its context';
    case 'state_changed': return `Changed: ${one(d.summary)}`;
    case 'cancel': return `Stopped${d.reason ? `: ${one(d.reason)}` : ''}`;
    case 'finish': return 'Finished';
  }
  if (/^tool call\(s\) approved/.test(t)) return 'Approved';
  if (/^pending tool call\(s\) denied/.test(t)) return 'Denied';
  if (/^allowed once/.test(t)) return 'Allowed once';
  if (/^interrupted by the owner/.test(t)) return 'Stopped';
  const cap40 = /^stopped after (\d+) steps/.exec(t);
  if (cap40) return `Stopped at ${cap40[1]} steps, the most one turn may take`;
  return cap(t);
}

/** detailOf(b): what stands at its line's end ('' nothing): how it ended when it ended badly, else how long or how much. */
export function detailOf(b) {
  if (b.state === 'approval') return 'waits for you';
  if (b.state === 'waiting') return 'waits';
  const o = b.outcome && b.outcome.text;
  if (!o || o === '1 replacement') return ''; // (an edit is one, unless it says more)
  const sh = /^(exit \w+)(?:, ([^,]+))?/.exec(o);
  return sh ? (b.outcome.tone === 'bad' ? sh[1] : sh[2] || '') : o;
}
/** went(b): a finished call's state as its line shows it: a command that exited with an error failed, whatever its call says. */
export const went = (b) => (b.state === 'done' && b.outcome && b.outcome.tone === 'bad' ? 'error' : b.state);

// --- a group ---------------------------------------------------------------------------------

/** spanWords(s): a length of time in seconds, in words that count. */
export function spanWords(s) {
  const n = Math.max(0, Math.round(Number(s) || 0));
  if (n < 60) return `${Math.max(1, n)} s`;
  if (n < 3600) return `${Math.floor(n / 60)} min${n % 60 ? ` ${n % 60} s` : ''}`;
  return `${Math.floor(n / 3600)} h${Math.floor((n % 3600) / 60) ? ` ${Math.floor((n % 3600) / 60)} min` : ''}`;
}
/** iconOf(b): a call's glyph by what it does — the sandbox's tools are one family (model/tool-heads.js) of five kinds; '' : its family's. */
export const iconOf = (b) => ({ read: 'file', look: 'search', edit: 'pencil', run: 'terminal' }[kindOf(b)] || (XBIN[b.name] ? xbinIcon(b.name) : ''));
const xbinIcon = (n) => (/^docs_/.test(n) ? 'book' : /^notebook_/.test(n) ? 'doc' : /^web_/.test(n) ? 'globe' : /^mcp_/.test(n) ? 'plug' : /^tile_agent/.test(n) ? 'agent' : /^plan/.test(n) ? 'list-checks'
  : /^(admin_|preview)/.test(n) ? 'sliders' : /^(pending_|request_|updates)/.test(n) ? 'bell' : /^session/.test(n) ? 'chat' : /^(repo_|account_)/.test(n) ? 'search' : 'grid');
/** crowdName(items): subagents started together, by their names. */
export const crowdName = (items) => { const names = items.map((x) => titleOf(x.b)); return names.length > 4 ? `${names.slice(0, 3).join(', ')} and ${names.length - 3} more` : names.join(', '); };
const plural = (n, w) => `${n} ${w}${n === 1 ? '' : 's'}`;

// what a call is a kind of, for a line that stays while several of it follow each other: [while one, while n]
const READS = new Set(['file_read', 'read', 'file_view', 'file_info', 'message_get', 'doc_read', 'doc_view', 'acp:read']);
const PRS = new Set(['pr_list', 'pr_read']);
const LOOKS = new Set(['ls', 'glob', 'grep', 'file_list', 'file_diff', 'acp:search', 'recall']);
const EDITS = new Set(['write', 'edit', 'file_write', 'file_edit', 'acp:edit', 'acp:delete', 'acp:move', 'sheet_write', 'doc_write', 'slides_write']);
const RUNS = new Set(['bash', 'bash_output', 'bash_kill', 'js_eval', 'js_run', 'acp:execute']);
const KINDS = {
  read: ['Reading a file', (n) => `Reading ${n} files`], look: ['Looking through files', () => 'Looking through files'], edit: ['Editing a file', (n) => `Editing ${n} files`],
  run: ['Running a command', (n) => `Running ${n} commands`], web: ['Reading the web', () => 'Reading the web'], net: ['Calling a tile', (n) => `Calling tiles, ${n} times`],
  tiles: ['Looking at your tiles', () => 'Looking at your tiles'], prs: ['Reading a pull request', () => 'Reading pull requests'],
  agent: ['Starting a subagent', (n) => `Starting ${n} subagents`], time: ['Setting a time', () => 'Setting times'], mem: ['Looking in its memory', () => 'Looking in its memory'], note: ['Taking a note', () => 'Taking notes'],
  skill: ['Reading a skill', () => 'Reading skills'], thread: ['Reading your conversations', () => 'Reading your conversations'], notify: ['Telling you', () => 'Telling you'],
};
function kindOf(b) {
  const n = b.name;
  if (READS.has(n)) return 'read';
  if (PRS.has(n)) return 'prs';
  if (LOOKS.has(n)) return 'look';
  if (EDITS.has(n)) return 'edit';
  if (RUNS.has(n)) return 'run';
  if (/^(tile_(status|logs|api_doc|call|agents?)|workspace_map|research_tiles)/.test(n || '')) return 'tiles';
  return KINDS[b.fam] ? b.fam : '';
}

const flat = (items) => items.flatMap((x) => (x.k === 'crowd' ? x.items : [x]));

/**
 * nowWords(g, {status, activity, plan, drafting}) → {title, detail} of a
 * group that goes on. status: the run's; plan: a coding agent's own (the
 * entry it is at and how far: {now, done, total}); drafting: 'text' while it
 * writes to the person.
 */
export function nowWords(g, { status = 'running', plan = null, drafting = '' } = {}) {
  const items = flat(g.items), last = items[items.length - 1];
  const detail = plan && plan.total ? `${Math.min(plan.done + 1, plan.total)} of ${plan.total}` : '';
  if (plan && plan.now) return { title: one(plan.now), detail };
  const working = items.filter((x) => x.k === 'agent' && isLive(x.b.state)), asks = working.filter((x) => x.b.state === 'approval');
  if (asks.length) return { title: asks.length === 1 ? `${cap(titleOf(asks[0].b))} needs your approval` : `${asks.length} subagents need your approval`, detail };
  if (status === 'awaiting' && working.length) return { title: agentsWords(working), detail };
  if (status === 'sleeping') return { title: 'Waiting', detail };
  const at = items.filter((x) => (x.k === 'tool' || x.k === 'agent') && isLive(x.b.state)).pop();
  if (!at) {
    if (g.writing) return { title: 'Writing', detail };
    if (working.length && !last) return { title: agentsWords(working), detail };
    return { title: drafting === 'text' || (last && last.b.k === 'draft') ? 'Writing' : 'Thinking', detail };
  }
  if (at.k === 'agent') return { title: agentsWords(working), detail };
  const k = kindOf(at.b);
  if (!k) return { title: 'Working', detail };
  // how many of this kind follow each other up to here, words and thoughts between them aside
  let n = 0;
  for (let i = items.length - 1; i >= 0; i--) { const x = items[i]; if (x.k !== 'tool') { if (x.k === 'agent') break; continue; } if (kindOf(x.b) !== k) break; n++; }
  return { title: n > 1 ? KINDS[k][1](n) : KINDS[k][0], detail };
}
const agentsWords = (list) => (list.length === 1 ? `${cap(titleOf(list[0].b))} is working` : `${list.length} subagents are working`);

/** doneWords(g) → {title, detail} of a group that is over: a lone step says itself; how long the rest took, how many there were, how many failed. */
export function doneWords(g) {
  const items = flat(g.items), took = g.to && g.from && g.to > g.from ? spanWords(g.to - g.from) : '';
  const calls = items.filter((x) => x.k === 'tool' || x.k === 'agent');
  if (!calls.length) {
    const thought = g.ms >= 500 ? spanWords(g.ms / 1000) : '';
    if (items.length && items.every((x) => x.k === 'think')) return { title: thought ? `Thought for ${thought}` : 'Thought', detail: '' };
    if (items.length === 1) return { title: titleOf(items[0].b), detail: '' };
  }
  const n = plural(g.calls, 'step') + (g.cut ? ' and more' : ''), detail = g.calls ? [n, g.failed ? `${g.failed} failed` : ''].filter(Boolean).join(', ') : '';
  if (g.state === 'stopped') return { title: took ? `Stopped after ${took}` : 'Stopped', detail };
  if (g.state === 'error') return { title: took ? `Failed after ${took}` : 'Failed', detail };
  if (calls.length === 1 && !g.cut) return { title: titleOf(calls[0].b), detail: detailOf(calls[0].b) || took };
  return { title: took && !g.cut ? `Worked for ${took}` : 'Worked', detail };
}
