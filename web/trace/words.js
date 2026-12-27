/**
 * trace/words.js — the debugger's words and numbers
 * (/vendor/trace/words.js, D355; kit revision 2). Pure: no lit, no DOM —
 * the app's compact sheet on iOS says the same things.
 */
import { DRIFT, ENUMS } from './model/shapes.js';

/** 1234 → "1.2k", 1234567 → "1.23M"; -1 or null → "–". */
export function tok(v) {
  if (v === null || v === undefined || v < 0 || !Number.isFinite(v)) return '–';
  if (v < 1000) return String(Math.round(v));
  if (v < 10000) return `${(v / 1000).toFixed(1)}k`;
  if (v < 999500) return `${Math.round(v / 1000)}k`;
  if (v < 1e7) return `${(v / 1e6).toFixed(2)}M`;
  return `${(v / 1e6).toFixed(1)}M`;
}

/** Bytes: "812 B", "4.1 KB", "1.2 MB". */
export function bytes(v) {
  if (v === null || v === undefined || v < 0) return '–';
  if (v < 1024) return `${v} B`;
  if (v < 1024 * 1024) return `${(v / 1024).toFixed(v < 10240 ? 1 : 0)} KB`;
  return `${(v / 1048576).toFixed(1)} MB`;
}

/** A duration: "840 ms", "4.2 s", "3 min 12 s", "2 h 5 min", "3 d 4 h". */
export function dur(ms) {
  if (ms === null || ms === undefined || ms < 0 || !Number.isFinite(ms)) return '–';
  if (ms < 1000) return `${Math.round(ms)} ms`;
  const s = ms / 1000;
  if (s < 60) return `${s.toFixed(s < 10 ? 1 : 0)} s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m} min${Math.round(s % 60) ? ` ${Math.round(s % 60)} s` : ''}`;
  const h = Math.floor(m / 60);
  if (h < 48) return `${h} h${m % 60 ? ` ${m % 60} min` : ''}`;
  return `${Math.floor(h / 24)} d${h % 24 ? ` ${h % 24} h` : ''}`;
}

/** US dollars: "$0.0123", "$4.21", "$1,204"; null → "–". */
export function usd(v) {
  if (v === null || v === undefined || v < 0 || !Number.isFinite(v)) return '–';
  if (v === 0) return '$0';
  if (v < 0.1) return `$${v.toFixed(4)}`;
  if (v < 100) return `$${v.toFixed(2)}`;
  return `$${Math.round(v).toLocaleString('en-US')}`;
}

/** A share 0…1 as a percentage: "37%", "<1%". */
export function pct(v) {
  if (v === null || v === undefined || v < 0 || !Number.isFinite(v)) return '–';
  if (v > 0 && v < 0.01) return '<1%';
  return `${Math.round(v * 100)}%`;
}

/** A clock time of day, UTC: "09:14:03". */
export function clock(ms) {
  if (!Number.isFinite(ms)) return '–';
  const d = new Date(ms);
  const p = (x) => String(x).padStart(2, '0');
  return `${p(d.getUTCHours())}:${p(d.getUTCMinutes())}:${p(d.getUTCSeconds())}`;
}
/** A date and time, UTC, and saying so: "2026-01-05 09:14 UTC" (an analysis's "asked on" read an hour off in Warsaw without it). */
export function stamp(ms) {
  if (!Number.isFinite(ms)) return '–';
  return new Date(ms).toISOString().slice(0, 16).replace('T', ' ') + ' UTC';
}

/** A ref's kind and id: "call:12" → ['call', '12']. */
export function refParts(ref) {
  const s = String(ref || '');
  const i = s.indexOf(':');
  return i < 0 ? ['', s] : [s.slice(0, i), s.slice(i + 1)];
}
export const refKind = (ref) => refParts(ref)[0];
export const refId = (ref) => refParts(ref)[1];

/** A hash, short: the first 10 digits. */
export const short = (h) => String(h || '').slice(0, 10);

/** The truth chip's words and tone for a Truth. */
export const TRUTH = Object.freeze({
  exact: { label: 'Exact', long: 'Exact: the bytes sent', tone: 'ok' },
  reconstructed: { label: 'Reconstructed', long: 'Reconstructed: may differ from what was sent', tone: 'warn' },
  inferred: { label: 'Inferred', long: 'Inferred: derived by a rule from exact data', tone: 'info' },
  estimated: { label: 'Estimated', long: 'Estimated: computed, not measured', tone: 'info' },
  acp: { label: 'As seen over ACP', long: 'As xbind saw it over ACP: what the agent reported, not the model\'s input', tone: 'info' },
  unknown: { label: 'Unknown', long: 'Not known', tone: 'muted' },
});
/** What a truth chip says, with its drift list: {label, long, tone, notes: [{code, text}]}. */
export function truthOf(truth, drift = []) {
  const t = TRUTH[truth] || TRUTH.unknown;
  const notes = (drift || []).map((d) => ({ code: d.code, text: d.text || DRIFT[d.code] || d.code, part: d.part || null }));
  const label = truth === 'reconstructed' && notes.length ? `Reconstructed: may differ in ${notes.length} way${notes.length === 1 ? '' : 's'}` : t.label;
  return { label, long: t.long, tone: t.tone, notes };
}

/** A part kind in words. */
const KIND_WORDS = {
  'sys.base': 'base prompt', 'sys.class': 'class prompt', 'sys.task': 'task', 'sys.rule': 'rule', 'sys.date': 'date', 'sys.sandbox': 'sandbox',
  'sys.project': 'project', 'sys.coord': 'coordination', 'sys.session': 'session', 'sys.notes': 'notes', 'sys.skills': 'skills',
  'sys.shared': 'shared', 'sys.summary': 'summary', 'instr.file': 'instruction file', 'mcp.instr': 'MCP instructions', 'tool.def': 'tool',
  'msg.user': 'user', 'msg.assistant': 'assistant', 'msg.calls': 'tool calls', 'msg.tool': 'tool result', 'msg.stub': 'masked stub',
  'msg.reminder': 'reminder', 'attach.image': 'image', 'reasoning.text': 'reasoning', 'reasoning.opaque': 'reasoning (opaque)',
  'harness.system': 'harness prompt', 'harness.tools': 'harness tools', 'harness.item': 'harness item', unknown: 'unknown',
};
export const kindWords = (k) => KIND_WORDS[k] || k;

/** A group of the context stack in words. */
export const GROUP_WORDS = Object.freeze({
  tools: 'tool definitions', sys: 'system prompt', instr: 'instructions', summary: 'summaries', stub: 'masked stubs',
  user: 'user messages', asst: 'assistant', result: 'tool results', media: 'images', other: 'JSON and other',
});

/** Where a part came from, in a line (the kit's reading of Prov; a ProvDef's label wins). */
export function provWords(p) {
  if (!p || !p.kind) return 'unknown';
  switch (p.kind) {
    case 'go': return `${p.name || 'constant'} (${p.file || '?'}${p.line ? `:${p.line}` : ''})`;
    case 'config': return `configuration: ${p.name}`;
    case 'class': return `class ${p.id}${p.name ? `: ${p.name}` : ''}`;
    case 'file': return `${p.file}${p.cut ? ' (cut by a cap)' : ''}`;
    case 'mcp': return `MCP server ${p.name}`;
    case 'ask': return `task request ${p.id}`;
    case 'memory': return `note ${p.name}`;
    case 'skill': return `skill ${p.name}`;
    case 'summary': return `summary of compaction ${p.id}`;
    case 'msg': return `${p.name ? `${p.name} ` : ''}message ${p.id}`;
    case 'live': return `live: ${p.name}`;
    case 'tool': return `${p.origin || ''} tool ${p.name}${p.id ? ` (${p.id})` : ''}${p.file ? ` ${p.file}${p.line ? `:${p.line}` : ''}` : ''}`.trim();
    case 'match': return `holds ${p.file}`;
    case 'harness': return `${p.name}'s own`;
    default: return p.kind;
  }
}

/** A step in a line: what the timeline's tooltip and the inspector say. */
export function stepWords(s) {
  if (!s) return '';
  switch (s.kind) {
    case 'compaction': return `Compaction ${s.id}: ${s.reason}${s.savedTokens ? `, saved ${tok(s.savedTokens)}` : ''}${s.tight ? ', tight' : ''}`;
    case 'tool': return `${s.name} ${s.argsPreview || ''}`.trim();
    case 'msg': return `${s.role === 'user' ? 'Person' : s.role === 'thought' ? 'Thought' : 'Agent'}: message ${s.msg}`;
    case 'approval': return `Approval: waited ${dur(s.ms)}, ${s.outcome}${s.by ? ` by ${s.by}` : ''}`;
    case 'ask': return `Question: waited ${dur(s.ms)}${s.outcome ? `, ${s.outcome}` : ''}`;
    case 'steer': return `Steered: message ${s.msg}${s.by ? ` by ${s.by}` : ''}`;
    case 'cancel': return `Cancelled${s.by ? ` by ${s.by}` : ''}`;
    case 'error': return `Error: ${s.text}`;
    case 'retry': return `Retry of call ${s.call}: ${s.reason}${s.ms ? ` after ${dur(s.ms)}` : ''}`;
    case 'hold': return `Held call ${s.call} for ${dur(s.ms)}${s.reason ? `: ${s.reason}` : ''}`;
    case 'note': return `Note: ${s.text}`;
    case 'plan': return 'Plan changed';
    case 'mode': return `Mode: ${s.from} → ${s.to}`;
    case 'notice': return `Notice: ${s.text}`;
    case 'turnEnd': return `Turn ended: ${s.stopReason}`;
    case 'idle': return `Idle ${dur(s.ms)}`;
    case 'usage': return `Context: ${tok(s.used)} of ${tok(s.size)}`;
    case 'cap': return `Stopped by a cap: ${s.reason}`;
    case 'switch': return `Switched ${s.reason}: ${s.from} → ${s.to}`;
    case 'spawn': return `Started ${s.ref}`;
    case 'deliver': return `Delivered ${s.ref}`;
    case 'memory': return `Note written: ${s.key}`;
    case 'undo': return s.text || `Undone: ${s.ref}`;
    default: return s.kind;
  }
}

/** Every severity, worst first. */
export const SEVERITIES = Object.freeze([...ENUMS.Severity[0]].reverse());
export const SEVERITY_WORDS = Object.freeze({ bad: 'Problems', warn: 'Warnings', info: 'Notes' });

/**
 * The prompt cache's terms (model/cache.js; kit revision 4), as every
 * surface says them: the graph's legend and hover, the head's totals, the
 * inspector's Tokens and Parts. The provider's counts are exact; what could
 * have been cached is the kit's estimate from the recipes' entries.
 */
export const CACHE_WORDS = Object.freeze({
  cached: 'cached: read from the provider\'s cache (the provider\'s count)',
  fresh: 'new input: sent and billed in full (in − cached)',
  could: 'could have been cached: what the call before in the conversation sent unchanged (estimated from its parts)',
  missed: 'missed: could have been cached, was not',
  break: 'cache break: the prompt changed at a part, so everything after it is new input',
  miss: 'cache miss: the prompt was unchanged, the provider read much less than it could',
  unknown: 'cached not known: the provider did not say',
});

/** A verdict's cause in words: why a break broke, what likely caused a miss (said as likely). */
export function cacheCause(v, partWords = '') {
  if (!v) return '';
  switch (v.cause) {
    case 'compaction': return 'a compaction rewrote the prompt';
    case 'model': return 'the model changed: a provider caches per model';
    case 'part': return `the prompt changed at ${partWords || kindWords(v.partKind) || 'a part'}${v.at >= 0 ? `, entry ${v.at}` : ''}`;
    case 'envelope': return `the request's JSON around the parts changed${v.at >= 0 ? `, entry ${v.at}` : ''}`;
    case 'gap': return `likely the gap: ${dur(v.gap)} after the call before`;
    case 'upstream': return 'likely the route: the wire or the upstream changed';
    case 'off': return 'likely caching itself: this conversation read nothing from the cache on almost every call';
    case 'unknown': return 'cause not known from the trajectory';
    default: return '';
  }
}
