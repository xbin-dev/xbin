// model/settings.js — the agent's settings as data (D413): the pages, and
// every field of the config with where it is found, what it is called, its
// limits and its tip. Both views draw from it (settings-config.js on the web,
// native/settings.js in the app), so a setting has one name and one place.
// What one is set to comes from GET /config; changing one is model/
// config-store.js. Pure: no DOM, no lit, no calls.
//
// Everything here is the whole agent's. What belongs to a conversation (its
// memory, its files, its model) is on the conversation, never here.
//
// A page explains nothing in the open (D414): a field's tip is at most two
// short sentences and `doc` is the page of the docs it leads to.
import { LADDER, word as effortWord } from './effort.js';

const DOC = '/docs/agent-settings.md';

/** PAGES: the list at the settings' left, in its order. icon: /vendor/bx-icons.js; native: the app's vocabulary where it lacks that one. */
export const PAGES = Object.freeze([
  { id: 'models', title: 'Models', icon: 'cpu' },
  { id: 'instructions', title: 'Instructions', icon: 'doc' },
  { id: 'limits', title: 'Limits', icon: 'gauge', native: 'chart' },
  { id: 'features', title: 'Features', icon: 'bolt' },
  { id: 'classes', title: 'Classes', icon: 'shield' },
  { id: 'harnesses', title: 'Coding agents', icon: 'terminal' },
  { id: 'skills', title: 'Skills', icon: 'list' },
  { id: 'mcp', title: 'MCP', icon: 'plug' },
]);

/** docOf(id): a page's section of the docs, by its title. */
export const docOf = (id) => `${DOC}#${(PAGES.find((p) => p.id === id)?.title || id).toLowerCase().replace(/\s+/g, '-')}`;

// a page's name before D413, where a link or a caller still says it
const WAS = { config: 'models' };

/** pagesFor(me): the pages a person may use: every one for a manager, their own MCP servers for everyone else. */
export const pagesFor = (me) => (me && me.manager ? PAGES : PAGES.filter((p) => p.id === 'mcp'));
/** pageOf(id, me): the page to open: the one asked for where they may use it, else the first they may. */
export function pageOf(id, me) {
  const mine = pagesFor(me);
  return (mine.find((p) => p.id === (WAS[id] || id)) || mine[0]).id;
}

// A field: {key, kind, label, tip} — key: its path in the config; kind:
// model | effort | number | duration | switch | text. A number: unit, max
// (the backend uses no more), def (what empty means, its placeholder: a
// number, or a word). full: its label where its group's title isn't read
// with it (the app's rows).
// tips: n()
const n = (key, label, def, max, tip, x = {}) => ({ key, kind: 'number', label, def, max, tip, ...x });

export const CONFIG = Object.freeze({
  models: [
    { title: 'Model for', fields: [
      { key: 'models.general', kind: 'model', label: 'Conversations', tip: 'New conversations and their subagents. A pick in the composer or a class’s model comes first.' },
      { key: 'models.code', kind: 'model', label: 'Code', tip: 'Coding jobs.' },
      { key: 'models.memory', kind: 'model', label: 'Memory', tip: 'Summaries, titles and the check of unfinished turns. A small, cheap model does.' },
      { key: 'models.vlm', kind: 'model', label: 'Vision', tip: 'Reads images when the conversation’s model can’t.' },
    ] },
    { title: 'Reasoning', fields: [
      { key: 'reasoningEffort', kind: 'effort', label: 'Effort', tip: 'What new conversations ask of a model that reasons. A conversation’s own pick and its class’s come first.' },
    ] },
  ],
  instructions: [
    { title: 'Base system prompt', fields: [
      { key: 'system', kind: 'text', label: 'Base system prompt', tip: 'The system prompt every new conversation starts with. A class adds its own; instructions given to one conversation replace it.' },
    ] },
  ],
  limits: [
    { title: 'Conversation', fields: [
      n('tokenBudget', 'Token budget', 'auto', 0, 'The prompt size at which older turns are summarised. Auto: 60% of the model’s context window, at least 32,000.'),
      n('maxTurnSteps', 'Model calls per turn', 96, 500, 'A turn that needs more stops as incomplete.'),
      n('toolTimeout', 'Tool timeout', 120, 0, 'How long one tool call may take.', { unit: 's' }),
      { key: 'idleCompactAfter', kind: 'duration', label: 'Summarise after it has rested', def: 'never', tip: 'Older turns become a summary when a conversation goes on after this long. For example 90m, 6h or 2d.' },
    ] },
    { title: 'Model calls at once', fields: [
      n('maxActiveRuns', 'Whole agent', 8, 32, 'Subagents never take the last free one, so a new chat waits for at most one call.', { full: 'Model calls at once' }),
      n('maxActiveRunsPerUser', 'One person', 6, 32, 'Where each person has their own space. Never above the whole agent’s.', { full: 'Model calls at once, per person' }),
    ] },
    { title: 'Subagents', fields: [
      n('maxDepth', 'Depth', 3, 8, 'How deep subagents may start subagents. The conversation is 0.', { full: 'Subagent depth' }),
      n('maxSpawn', 'Per conversation', 32, 500, 'How many a conversation may start over its life, theirs included.', { full: 'Subagents per conversation' }),
      n('maxSpawnPerTurn', 'Per turn', 8, 32, 'How many may be started in one turn.', { full: 'Subagents per turn' }),
      n('subagentTimeout', 'Wait for one', 900, 3600, 'After this long a subagent goes on in the background.', { full: 'Subagent wait', unit: 's' }),
    ] },
    { title: 'Workflows', fields: [
      n('maxWorkflowAgents', 'Agents', 200, 1000, 'How many one workflow may start over its life.', { full: 'Agents per workflow' }),
      n('maxWorkflowParallel', 'Agents at once', 8, 16, 'The others wait their turn.', { full: 'Agents at once, per workflow' }),
      n('workflowWarnTokens', 'Tokens: warn past', 3000000, 1000000000, 'A workflow that spends more is marked as large and goes on. Output and uncached input count.', { full: 'Workflow tokens, warn past' }),
      n('maxWorkflowTokens', 'Tokens: stop past', 'no limit', 1000000000, 'A workflow that spends more starts no more agents. Those at work finish.', { full: 'Workflow tokens, stop past' }),
    ] },
  ],
  // a switch's key is the config's own, or features.<key> (absent: on); needs: the switch it does nothing without
  features: [
    { title: 'Subagents', fields: [
      { key: 'subagents', kind: 'switch', label: 'Subagents', tip: 'The agent may give parts of its work to agents of its own.' },
      { key: 'features.workflow', kind: 'switch', label: 'In the background', needs: 'subagents', tip: 'Work on while a subagent works, chain them and message them. Off: it waits for each.', full: 'Background subagents' },
      { key: 'features.forks', kind: 'switch', label: 'Forks', needs: 'subagents', tip: 'A subagent that knows the whole conversation, not only its task.' },
      { key: 'features.scripts', kind: 'switch', label: 'Workflows', needs: 'subagents', tip: 'Scripts that start and combine many subagents, in phases. Each spends tokens of its own, up to the limits.' },
    ] },
    { title: 'Checks', fields: [
      { key: 'approve', kind: 'switch', label: 'Ask before side effects', tip: 'A tool that changes something waits for a person’s Allow.' },
      { key: 'features.judge', kind: 'switch', label: 'Mark unfinished turns', tip: 'Says when a coding agent or a project stopped part-way. One short call to the Memory model after a turn.' },
    ] },
    { title: 'Tools', fields: [
      { key: 'features.files', kind: 'switch', label: 'Files', tip: 'Read and write the conversation’s files, and show HTML reports.' },
      { key: 'features.docs', kind: 'switch', label: 'Documents', tip: 'Read PDF, Word, Excel, PowerPoint and CSV. Write workbooks, documents and slides.' },
      { key: 'features.repl', kind: 'switch', label: 'JavaScript', tip: 'Run JavaScript in a sandbox without a network.' },
      { key: 'features.vision', kind: 'switch', label: 'Images', tip: 'Send pictures to a model that sees.' },
      { key: 'features.recall', kind: 'switch', label: 'Recall', tip: 'Search the turns that were summarised away.' },
      { key: 'features.skills', kind: 'switch', label: 'Skills', tip: 'Use the skills of the library.' },
      { key: 'features.threads', kind: 'switch', label: 'Other conversations', tip: 'Read its automations and threads. A person’s other conversations only with their Allow.' },
      { key: 'features.watcher', kind: 'switch', label: 'Watchers', tip: 'Automations that look again and speak up only when something changed.' },
      { key: 'features.parallelTools', kind: 'switch', label: 'Tools in parallel', tip: 'Run the tool calls of one step at the same time.' },
    ] },
    { title: 'Chat', fields: [
      { key: 'features.streaming', kind: 'switch', label: 'Stream answers', tip: 'Show an answer while it is written.' },
      { key: 'features.titles', kind: 'switch', label: 'Name conversations', tip: 'The Memory model gives a new conversation its title.' },
    ] },
  ],
});

/** FIELDS: every field, by its key. */
export const FIELDS = Object.freeze(Object.fromEntries(Object.values(CONFIG).flat().flatMap((g) => g.fields).map((f) => [f.key, f])));

/**
 * featureGroups(keys): the Features page for a backend that knows keys (GET
 * /features): a switch of its the table lacks (a newer backend's) comes under
 * Other by its key; one the backend doesn't have is left out.
 */
export function featureGroups(keys) {
  const has = new Set(keys || []);
  const known = (f) => !f.key.startsWith('features.') || has.has(f.key.slice(9));
  const other = [...has].filter((k) => !FIELDS[`features.${k}`]).map((k) => ({ key: `features.${k}`, kind: 'switch', label: k, tip: '' }));
  return [...CONFIG.features.map((g) => ({ ...g, fields: g.fields.filter(known) })), ...(other.length ? [{ title: 'Other', fields: other }] : [])];
}

const at = (cfg, key) => key.split('.').reduce((o, k) => (o == null ? undefined : o[k]), cfg);

/** valueOf(cfg, f): what a control shows: a string ('' for the default), or a switch's boolean. */
export function valueOf(cfg, f) {
  const v = at(cfg, f.key);
  if (f.kind === 'switch') return f.key.startsWith('features.') ? v !== false : !!v;
  if (f.kind !== 'number') return v == null ? '' : String(v);
  let num = Number(v) || 0;
  // before D413 the turn's cap was set as `maxIters`, an eighth of it: what is stored that way still counts
  if (f.key === 'maxTurnSteps' && !num) num = Math.min(8 * (Number(cfg && cfg.maxIters) || 0), f.max);
  // 12000 is the budget every config before D133 stored: unset, as the backend reads it
  if (f.key === 'tokenBudget' && num === 12000) num = 0;
  return !num || num === f.def ? '' : String(num);
}

const range = (f) => (f.max ? `1 to ${f.max.toLocaleString('en-US')}` : 'a whole number');
/** checkField(f, raw): {value} to save, or {error}: why it can't be. Empty is the default. */
export function checkField(f, raw) {
  if (f.kind === 'switch') return { value: !!raw };
  const s = String(raw ?? '');
  if (f.kind === 'duration') return { value: s.trim().toLowerCase() }; // the backend says what is wrong with one
  if (f.kind !== 'number') return { value: s };
  const t = s.replace(/[\s,_]/g, '');
  if (!t || (f.def === 'auto' && t.toLowerCase() === 'auto')) return { value: 0 };
  const m = /^(\d+)(?:\.(\d{1,3}))?([km])?$/i.exec(t); // "5M", "1.5M", "500k" where a number may be that large
  if (!m || ((m[2] || m[3]) && !(m[3] && f.max >= 1e6))) return { error: range(f) };
  const v = Number(m[1] + (m[2] || '').padEnd(m[3] ? (m[3].toLowerCase() === 'm' ? 6 : 3) : 0, '0'));
  if (f.max && (v > f.max || v < 1)) return { error: range(f) };
  return { value: v };
}

/** patchOf(f, value): the part of the config a change sends (PATCH /config). */
export function patchOf(f, value) {
  const out = f.key.split('.').reduceRight((v, k) => ({ [k]: v }), value);
  if (f.key === 'maxTurnSteps') out.maxIters = 0; // the old way of saying it goes with the first change
  return out;
}

/** placeholderOf(f): what an empty field stands for. */
export const placeholderOf = (f) => (f.def == null ? '' : typeof f.def === 'number' ? f.def.toLocaleString('en-US') : f.def);

/** effortLabel(w): a level in a menu; '' the model's own; a word of the config that is no level is kept, as "Custom (…)". */
export const effortLabel = (w) => (!w ? 'Model’s default' : LADDER.includes(w) ? effortWord(w) : `Custom (${w})`);
