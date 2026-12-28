// model/tool-heads.js — what a tool call is, in a few words, for the chat.
// (tool-heads.js at the tile's root re-exports it.)
//
// Pure (no DOM): node-tested in hack/agent-template-chat.test.mjs.
// A call's headline is the one-line `summary` the model wrote for it (every
// tool schema asks for one), else a reading of its arguments, else its name.
// A coding harness's calls (`acp:<kind>`) are harness-heads.js's.
import { isAcp, acpFamily, acpReading, acpHeadline, acpSubline, acpOutcome, ACP_ICON } from './harness-heads.js';

// The families a tool belongs to — the card's glyph.
const FAMILY = {
  xbin_call: 'net', web_search: 'web', web_fetch: 'web',
  file_write: 'file', file_read: 'file', file_edit: 'file', file_list: 'file', file_view: 'file', render_html: 'file',
  file_info: 'file', file_diff: 'file',
  js_eval: 'code', js_run: 'code', js_reset: 'code',
  memory_set: 'mem', memory_get: 'mem', memory_delete: 'mem', recall: 'mem', message_get: 'mem', note: 'note',
  skills_list: 'skill', skill_view: 'skill', skill_manage: 'skill',
  schedule: 'time', unschedule: 'time', yield: 'time', schedules_list: 'time', schedule_inspect: 'time',
  threads_list: 'thread', thread_inspect: 'thread',
  subagent_spawn: 'agent', spawn_subagent: 'agent', workflow_spawn: 'agent', subagent_wait: 'agent',
  subagent_status: 'agent', workflow_status: 'agent', subagent_result: 'agent', workflow_result: 'agent',
  subagent_message: 'agent', subagent_cancel: 'agent', workflow_cancel: 'agent', workflow: 'agent', research: 'agent',
  finish: 'done', ask_user: 'ask', state_changed: 'note', notify_user: 'notify',
  // the coding sandbox (D115): commands, its files, moving files in and out
  bash: 'box', bash_output: 'box', bash_kill: 'box', jobs: 'box', read: 'box', write: 'box', edit: 'box', ls: 'box', glob: 'box', grep: 'box',
  pr_list: 'box', pr_read: 'box', // a research subagent's: the pull requests open to its tile (D431)
  sandbox_upload: 'box', sandbox_download: 'box', sandbox_copy: 'box', sandbox_info: 'box', sandbox_create: 'box',
  browser_check: 'box', // a page in a headless Chromium in the sandbox (D136)
};

// ICON: each family's glyph on the web — a /vendor/bx-icons.js name (D184;
// the native view's are native/ui.js FAMILY_ICON). 'other' draws none.
export const ICON = {
  net: 'network', web: 'globe', file: 'file', code: 'code', mem: 'database', note: 'pencil', skill: 'bolt', time: 'clock',
  agent: 'agent', done: 'check', ask: 'question', mcp: 'plug', thread: 'chat', box: 'box', notify: 'bell', other: '', ...ACP_ICON,
};

export function family(name) {
  if (String(name || '').startsWith('mcp:')) return 'mcp';
  if (isAcp(name)) return acpFamily(name);
  return FAMILY[name] || 'other';
}

// (`workflow_spawn` is an old name of subagent_spawn, not a workflow's; research starts one reader: a workspace
// agent's, a project coordinator's)
const SPAWN = new Set(['subagent_spawn', 'spawn_subagent', 'workflow_spawn', 'research']);
export const isSpawn = (name) => SPAWN.has(name);

/** isFlow(name): the call starts a workflow — a script that runs many agents (D411). */
export const isFlow = (name) => name === 'workflow';

// scriptName: the name in a script's `export const meta = {name: '…'}`, '' when it has none yet (it is still being written)
function scriptName(script) {
  const s = String(script || ''), at = s.search(/\bmeta\s*=\s*\{/);
  const m = at < 0 ? null : /\bname\s*:\s*(['"`])((?:\\.|(?!\1)[^\\\n])*)\1/.exec(s.slice(at, at + 4000));
  return m ? m[2].replace(/\\(.)/g, '$1').trim() : '';
}

// parseArgs reads a call's JSON arguments; a stream in flight hands us a
// PREFIX of the JSON, so a failed parse falls back to picking out the string
// fields that are already complete.
export function parseArgs(raw) {
  if (raw && typeof raw === 'object') return raw;
  const s = String(raw || '');
  try { const v = JSON.parse(s); return v && typeof v === 'object' ? v : {}; } catch { /* partial */ }
  const out = {};
  for (const m of s.matchAll(/"([A-Za-z_][A-Za-z0-9_]*)"\s*:\s*"((?:[^"\\]|\\.)*)"/g)) {
    try { out[m[1]] = JSON.parse(`"${m[2]}"`); } catch { out[m[1]] = m[2]; }
  }
  return out;
}

const one = (s, n = 90) => {
  const t = String(s ?? '').replace(/\s+/g, ' ').trim();
  return t.length > n ? t.slice(0, n - 1) + '…' : t;
};
const ids = (v) => (Array.isArray(v) ? v : v != null ? [v] : []).map((i) => '#' + i).join(', ');

// reading describes a call from its arguments when it carries no summary.
function reading(name, a) {
  switch (name) {
    case 'xbin_call': return `${String(a.method || 'GET').toUpperCase()} ${a.path || ''}`;
    case 'web_search': return `Search the web: ${one(a.query, 70)}`;
    case 'web_fetch': return `Fetch ${one(a.url, 80)}`;
    // (a workspace agent's session files name a file by name, D379)
    case 'file_write': return `Write ${a.path || a.name || 'a file'}`;
    case 'file_read': return `Read ${a.path || a.name || 'a file'}`;
    case 'file_edit': return `Edit ${a.path || a.name || 'a file'}`;
    case 'file_list': return 'List session files';
    case 'file_view': return `Look at ${a.path || 'an image'}`;
    case 'render_html': return `Render ${a.path || 'a page'}`;
    case 'file_info': return `Describe ${a.path || 'a file'}`;
    case 'file_diff': return `Diff ${a.a || '?'} → ${a.b || 'its previous version'}`;
    case 'js_eval': {
      const n = String(a.code || '').split('\n').length;
      return n > 1 ? `Run JavaScript (${n} lines)` : `Run ${one(a.code, 60)}`;
    }
    case 'js_run': return `Run ${a.path || 'a script'}`;
    case 'js_reset': return 'Reset the JavaScript sandbox';
    case 'memory_set': return `Remember ${a.key || ''}`.trim();
    case 'memory_get': return `Recall memory ${a.key || ''}`.trim();
    case 'memory_delete': return `Forget ${a.key || ''}`.trim();
    case 'recall': return `Search history: ${one(a.query, 60)}${a.order === 'oldest' ? ' (oldest first)' : ''}`;
    case 'message_get': return `Reread message #${a.seq ?? '?'}`;
    case 'note': return `Note: ${one(a.text, 80)}`;
    case 'state_changed': return `Changed: ${one(a.summary, 80)}`;
    case 'skills_list': return 'List skills';
    case 'skill_view': return `Load skill ${a.name || ''}`.trim();
    case 'skill_manage': return `${a.action === 'remove' ? 'Remove' : 'Save'} skill ${a.name || ''}`.trim();
    case 'schedule': return `Schedule: ${one(a.goal, 60)} (${a.cron || '?'})`;
    case 'unschedule': return `Remove schedule #${a.id ?? '?'}`;
    case 'schedules_list': return a.scope === 'all' ? 'List all your schedules' : 'List this conversation\'s schedules';
    case 'schedule_inspect': return `Look at schedule #${a.id ?? '?'}`;
    case 'threads_list': return (a.scope === 'all' ? 'List your conversations' : 'List this conversation\'s threads') + (a.q ? `: ${one(a.q, 50)}` : '');
    case 'thread_inspect': return `Read thread #${a.id ?? '?'}`;
    case 'yield': return `Sleep ${a.seconds ?? '?'}s`;
    case 'finish': return 'Finish';
    case 'ask_user': return `Ask: ${one(a.question, 80)}`;
    case 'notify_user': return a.done === true || a.done === 'true' ? `Settled: ${one(a.key || a.title, 80)}` : `Notify${a.level && a.level !== 'normal' ? ` (${a.level})` : ''}: ${one(a.title, 80)}`;
    case 'subagent_spawn': case 'spawn_subagent': case 'workflow_spawn':
      return one(a.label || a.task, 80) || 'Start a subagent';
    case 'workflow': return [a.resume ? 'Resume workflow' : 'Run workflow', scriptName(a.script) || a.path || (a.resume ? '#' + String(a.resume).replace(/^#/, '') : '')].filter(Boolean).join(' ');
    case 'subagent_wait': return `Wait for ${ids(a.ids)}${a.mode === 'any' ? ' (first)' : ''}`;
    case 'subagent_status': case 'workflow_status': return a.ids ? `Check on ${ids(a.ids)}` : 'Check on subagents';
    case 'subagent_result': case 'workflow_result': return `Read #${a.id ?? '?'}'s answer`;
    case 'subagent_message': return `Message #${a.id ?? '?'}: ${one(a.text, 60)}`;
    case 'subagent_cancel': case 'workflow_cancel': return `Stop ${ids(a.ids)}`;
    // a project's wiki and the coordinator's research (D222)
    case 'research': return `Research: ${one(a.label || a.question, 80)}`;
    case 'git': return `git ${one(Array.isArray(a.args) ? a.args.join(' ') : '', 80)}`;
    case 'wiki_search': return `Search the wiki: ${one(a.query, 60)}`;
    case 'wiki_read': return `Read the wiki's ${a.slug || 'page'}`;
    case 'wiki_list': return 'List the wiki\'s pages';
    case 'wiki_history': return `History of the wiki's ${a.slug || 'page'}${a.version ? ` (v${a.version})` : ''}`;
    case 'wiki_write': return `Write the wiki's ${a.slug || 'page'}${a.note ? `: ${one(a.note, 60)}` : ''}`;
    case 'wiki_edit': return `Edit the wiki's ${a.slug || 'page'}${a.note ? `: ${one(a.note, 60)}` : ''}`;
    case 'wiki_archive': return `Archive the wiki's ${a.slug || 'page'}`;
  }
  if (FAMILY[name] === 'box') return boxReading(name, a);
  if (isAcp(name)) return acpReading(name, a);
  if (String(name).startsWith('mcp:')) {
    const [, srv, tool] = String(name).split(':');
    return `${tool || name} (${srv || 'mcp'})`;
  }
  return name || 'tool';
}

// --- the coding sandbox (D115) ------------------------------------------------------

const spot = (x) => (x && typeof x === 'object' ? `${x.sandbox ? x.sandbox + ':' : ''}${x.path || '?'}` : '?');

// boxReading: a sandbox call from its arguments — the command, the path, the
// pattern, what moves where.
function boxReading(name, a) {
  switch (name) {
    case 'bash': return `$ ${one(a.command, 90)}${a.background ? ' &' : ''}`;
    case 'bash_output': return `Output of job ${a.job ?? '?'}${Number(a.wait_s) > 0 ? ` (waits ${a.wait_s}s)` : ''}`;
    case 'bash_kill': return `Stop job ${a.job ?? '?'}${a.signal ? ` (${a.signal})` : ''}`;
    case 'jobs': return 'List the jobs';
    case 'read': return `Read ${a.path || 'a file'}${a.offset ? ` from line ${a.offset}` : ''}`;
    case 'write': return `Write ${a.path || 'a file'}`;
    case 'edit': return `Edit ${a.path || 'a file'}: ${one(a.old_string, 28) || '…'} → ${one(a.new_string, 28) || '∅'}${a.replace_all ? ' (all)' : ''}`;
    case 'ls': return `List ${a.path || 'the working directory'}`;
    case 'glob': return `Find ${a.pattern || '?'}${a.path ? ` in ${a.path}` : ''}`;
    case 'pr_list': return a.state && a.state !== 'open' ? `List ${a.state} pull requests` : 'List the open pull requests';
    case 'pr_read': return `Read pull request #${String(a.n ?? '?').replace(/^#/, '')}${a.file ? `: ${a.file}` : a.part ? `: its ${a.part}` : ''}`;
    case 'grep': return `Search /${one(a.pattern, 50)}/${a.glob ? ` in ${a.glob}` : ''}${a.path ? ` under ${a.path}` : ''}`;
    case 'sandbox_upload': return `Upload ${a.file || 'a file'} → ${a.path || 'the working directory'}`;
    case 'sandbox_download': return `Download ${a.path || 'a file'}${a.name ? ` as ${a.name}` : ''}`;
    case 'sandbox_copy': return `Copy ${spot(a.from)} → ${spot(a.to)}`;
    case 'sandbox_info': return 'Look at the sandboxes';
    case 'sandbox_create': return `Create sandbox ${a.name || ''}`.trim();
    case 'browser_check': return `Check ${one(a.target, 70) || 'a page'} in a browser${a.script ? ' (+ script)' : ''}`;
  }
  return name;
}

// subline: the sandbox call's own words (the command, old → new, the
// pattern) under a headline that is the model's summary; '' otherwise — the
// headline already says them. A harness call's: its command under a
// headline (`said`, when the caller has it) that says something else.
export function subline(name, rawArgs, said = undefined) {
  if (isAcp(name)) return acpSubline(name, parseArgs(rawArgs), said);
  if (FAMILY[name] !== 'box') return '';
  const a = parseArgs(rawArgs);
  return typeof a.summary === 'string' && a.summary.trim() ? boxReading(name, a) : '';
}

// outcome: what a finished sandbox call came to, read from its result —
// bash's footer ([exit 1 · 14s · job 3], still running · job 3), a command
// that went on as a job across a restart, how many matches, entries or
// files, a size. {text, tone: ok | bad | run | ''} or null (none to say, or
// not a sandbox call). A harness call's is read from its tool row's acp.
// notify_user's: what was sent, to whom, at what level (notifyOutcome).
export function outcome(name, content, acp = null) {
  if (isAcp(name)) return acpOutcome(name, content, acp);
  if (name === 'notify_user') return notifyOutcome(content);
  if (FAMILY[name] !== 'box') return null;
  const c = String(content ?? '');
  const st = resultState(c);
  if (st !== 'done') return null;
  const lines = c.replace(/\n+$/, '').split('\n');
  const first = lines[0] || '';
  const last = lines[lines.length - 1] || '';
  const paren = (s) => { const m = /\(([^()]+)\)\s*$/.exec(s); return m ? { text: m[1], tone: '' } : null; };
  switch (name) {
    case 'bash': case 'bash_output': {
      if (/^not run: /.test(first)) return { text: 'not run: kills by name', tone: 'bad' };
      const moved = MOVED.exec(c);
      if (moved) return { text: `went on as job ${moved[1]}`, tone: 'run' };
      const started = /^started job (\d+)/.exec(first);
      if (started) return { text: `job ${started[1]} started`, tone: 'run' };
      const m = /^\[(.*)\]$/.exec(last);
      if (!m) return null;
      // the backend's footer says its facts with a middle dot (text the model reads too): parsed here, said with commas
      const f = m[1].split(' — ')[0].replace(/ · read to byte \d+$/, '').replace(/^still running after /, 'still running, ').split(' · ').join(', '); // theme-ok: matches the backend's tool text (_backend/sandbox_jobs.go)
      const tone = /^exit 0\b/.test(f) ? 'ok' : /^(still )?running\b/.test(f) ? 'run' : 'bad';
      return { text: f, tone };
    }
    case 'bash_kill': {
      // D134: the job's last output, then [job 3 stopped · killed by TERM]
      const m = /^\[(job \d+ stopped[^\]]*)\]$/.exec(last);
      if (m) return { text: m[1].split(' · ').join(', '), tone: '' }; // theme-ok: splits the backend's footer (_backend/sandbox_jobs.go), said with commas
      return { text: one(first, 48), tone: /still running/.test(first) ? 'run' : '' };
    }
    case 'jobs': {
      const n = lines.filter((l) => /^job \d+ · running/.test(l)).length; // theme-ok: matches the backend's tool text (_backend/sandbox_jobs.go)
      return /^no jobs/.test(first) ? { text: 'none', tone: '' } : { text: `${n} running`, tone: n ? 'run' : '' };
    }
    case 'grep': {
      if (/^no matches /.test(first)) return { text: 'no matches', tone: '' };
      const n = lines.filter((l) => /^[^\s:][^:]*:\d+: /.test(l)).length;
      const more = /… \[(\d+)(\+)? (more )?matching lines/.exec(c);
      const total = more ? (more[3] ? n + +more[1] : +more[1]) : n;
      return { text: `${total}${more && more[2] ? '+' : ''} match${total === 1 && !(more && more[2]) ? '' : 'es'}`, tone: '' };
    }
    case 'glob': {
      if (/^no files match /.test(first)) return { text: 'no files', tone: '' };
      const more = /… and (\d+) more/.exec(c);
      const n = lines.filter((l) => l && !l.startsWith('… ')).length + (more ? +more[1] : 0);
      return { text: `${n} file${n === 1 ? '' : 's'}`, tone: '' };
    }
    case 'ls': {
      if (/: \(empty\)$/.test(first)) return { text: 'empty', tone: '' };
      const n = lines.slice(1).filter((l) => l && !l.startsWith('… ')).length;
      return { text: `${n}${/… \[more entries/.test(c) ? '+' : ''} entr${n === 1 ? 'y' : 'ies'}`, tone: '' };
    }
    case 'read': {
      const n = lines.filter((l) => /^\s*\d+\t/.test(l)).length;
      return n ? { text: `${n} line${n === 1 ? '' : 's'}`, tone: '' } : null;
    }
    case 'sandbox_info': return null;
    case 'browser_check': return browserOutcome(first);
    case 'sandbox_download': {
      if (/^unchanged: /.test(first)) return { text: 'unchanged', tone: '' };
      const v = /— v(\d+), replacing v(\d+)/.exec(first);
      if (v) return { text: `v${v[1]} (was v${v[2]})`, tone: '' };
      return paren(first.split(' — ')[0]);
    }
  }
  return paren(first);
}

// notifyOutcome reads notify_user's answer's first words (_backend/notify.go
// notifyAnswer): "Ended <key>: …" / "Listed in <person>'s notifications as <level>." / "Kept in
// <person>'s inbox as quiet…" / "Handed to xbin for <person>…" (an xbind
// with no inbox) / "Not sent: <why>" — and the "Sent to <person> as …" of a
// conversation kept from before D391.
function notifyOutcome(content) {
  const c = String(content ?? '');
  if (resultState(c) !== 'done') return null;
  let m = /^Listed in (\S+)'s notifications as (quiet|normal|important)\./.exec(c) || /^Sent to (\S+) as (quiet|normal|important)\./.exec(c);
  if (m) return { text: `${m[2]} → ${m[1]}`, tone: /\. You asked /.test(c) ? '' : 'ok' };
  m = /^Kept in (\S+)'s inbox as quiet/.exec(c);
  if (m) return { text: `quiet → ${m[1]}`, tone: '' };
  m = /^Handed to xbin for (\S+):/.exec(c) || /^Sent to (\S+) as a push/.exec(c);
  if (m) return { text: `push → ${m[1]}`, tone: 'ok' };
  if (/^Not sent: /.test(c)) return { text: 'not sent', tone: 'bad' };
  if (/^Ended \S+: /.test(c)) return { text: 'done', tone: 'ok' };
  if (/^Nothing (stands|to end)/.test(c)) return { text: 'nothing stood', tone: '' };
  return null;
}

// browserOutcome reads browser_check's headline (_backend/browser_check.go
// browserText): errors are bad news, a clean page is good news.
function browserOutcome(first) {
  if (/ — did not load: /.test(first)) return { text: 'did not load', tone: 'bad' };
  const n = (re) => { const m = re.exec(first); return m ? +m[1] : 0; };
  const ce = n(/, (\d+) error\(s\)/), pe = n(/ (\d+) page error\(s\)/), rf = n(/ (\d+) failed request\(s\)/);
  const parts = [];
  if (ce) parts.push(`${ce} console error${ce === 1 ? '' : 's'}`);
  if (pe) parts.push(`${pe} page error${pe === 1 ? '' : 's'}`);
  if (rf) parts.push(`${rf} failed request${rf === 1 ? '' : 's'}`);
  if (!/^browser_check /.test(first)) return null;
  return parts.length ? { text: parts.join(', '), tone: ce || pe ? 'bad' : '' } : { text: 'no errors', tone: 'ok' };
}

// headline is a call's one-line description. A harness call with its tool
// row's `acp` is said by harness-heads.js (xbind's chat kit's headline).
export function headline(name, rawArgs, acp = null) {
  const a = parseArgs(rawArgs);
  if (acp && isAcp(name)) return acpHeadline(name, a, acp);
  const s = typeof a.summary === 'string' && name !== 'state_changed' ? a.summary.trim() : '';
  return s ? one(s, 100) : reading(name, a);
}

// argsShown is what the expanded card lists: the arguments minus the
// summary (already the headline).
export function argsShown(rawArgs) {
  const a = { ...parseArgs(rawArgs) };
  delete a.summary;
  return a;
}

// MOVED: a bash command a backend restart cut off, which went on in the
// sandbox as a job (_backend/sandbox_jobs.go lostResultText) — answered, like
// one that outlived its timeout, not stopped.
const MOVED = /^\(no result: the backend restarted while this command ran\. It went on in the sandbox as job (\d+)/;

// resultState reads a tool result's content: the engine's placeholders
// and error prefix mean the call is still going, parked, or failed.
export function resultState(content) {
  const c = String(content ?? '');
  if (c === '' || c === '(running…)') return 'running';
  if (c === '(awaiting your approval)') return 'approval';
  if (c.startsWith('(waiting for ')) return 'waiting';
  if (c.startsWith('error:')) return 'error';
  if (MOVED.test(c)) return 'done';
  if (/^\((interrupted|cancelled|not executed|denied|no result:)/.test(c)) return 'stopped';
  // an interrupted bash keeps its output, then [interrupted by the owner · job 3 …] (D134)
  if (/\n\[(interrupted by the owner|cancelled|stopped) · job \d+ [^\n]*\]$/.test(c)) return 'stopped'; // theme-ok: matches the backend's tool text (_backend/sandbox_jobs.go)
  return 'done';
}
