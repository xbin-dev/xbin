// ws/head-words.js — what the page's row says (docs/workspace-agent.md
// §The one row; D412, D414): the session's scope, its model and its context,
// each a control of its own with a tip, and the values their pop-overs show.
// Labels, values and states; what needs a word more is a tip, what needs a
// picture a page of the docs (DOCS). No lit, no DOM: node-tested
// (hack/agent-template-ws-head.test.mjs).
import { amount, figures } from '/vendor/chat/gauge-model.js';
import { modelName } from '/vendor/chat/model-name.js';

/** DOCS: the section of the docs behind each tip's Learn more. */
export const DOCS = Object.freeze({
  scope: '/docs/workspace-agent.md#scope', model: '/docs/workspace-agent.md#model', context: '/docs/workspace-agent.md#context',
  sessions: '/docs/workspace-agent.md#sessions', notebook: '/docs/workspace-agent.md#notebook', approvals: '/docs/workspace-agent.md#approvals',
});

/** TIPS: the row's and its pop-overs' tips: at most two short sentences each. */
export const TIPS = Object.freeze({
  scope: 'The tiles this session may use. A blocked one stays blocked.',
  sessions: 'Switch session',
  newSession: 'Starts empty, on this one’s scope and model. All sessions share the notebook.',
  main: 'Main is always here',
  private: 'Private: orgs that take only private models accept it.',
  model: 'What this session runs on. What the conversation holds can rule a model out.',
  context: 'What goes to the model with each message. Past the end of the bar, older turns are summarised.',
  fixed: 'Your agent’s instructions and tools',
  summarise: 'Older turns become a summary. You can still read them here.',
  limit: 'An admin’s limit for every session here.',
  marks: 'It may hold their data, so a session on a model their rules keep out can’t read it. To clear a mark, delete the page and have it written again.',
  notebook: 'What your agent remembers across sessions. A page you delete is forgotten.',
});

const many = (n, one) => `${n} ${one}${n === 1 ? '' : 's'}`;

/** scopeFacts(counts): what isn't connected, each its own fact — [{key, icon, text}], none at zero. */
export function scopeFacts(c) {
  const n = c || {};
  return [['blocked', 'lock', n.blocked, 'blocked'], ['hidden', 'eye-slash', n.hidden, 'hidden by you'], ['noAccess', 'person', n.noAccess, 'no access']]
    .filter(([, , x]) => x > 0).map(([key, icon, x, w]) => ({ key, icon, text: `${x} ${w}` }));
}

/**
 * scopeSaid(counts): the scope's control — {n, mark, title, tip, label}:
 * how many tiles are connected; whether something is left out (a mark, never
 * a second number); the tip's title ("95 tiles in 3 orgs") and what is left
 * out under it; the screen reader's sentence.
 */
export function scopeSaid(counts) {
  const c = counts || {}, t = c.tiles || 0, o = c.orgs || 0;
  const title = `${many(t, 'tile')}${o ? ` in ${many(o, 'org')}` : ''}`; // (in no org: "18 tiles", never "18 tiles in 0 orgs")
  const out = scopeFacts(c).map((f) => f.text).join(', ');
  return { n: t, mark: (c.blocked || 0) + (c.hidden || 0) + (c.noAccess || 0) > 0 || (c.notConnected || 0) > 0, title, tip: out ? `${out[0].toUpperCase()}${out.slice(1)}` : 'Change what this session may use',
    label: `Scope: ${title} connected${c.notConnected ? `, ${c.notConnected} not connected` : ''}` };
}

const NET = { on: 'on', asks: 'asks you each time' };
/** reachFacts(reach): the web and MCP tools of the session (xbind's {web, mcp: {state, listed}}) — [{key, icon, name, value}], none that is off. */
export function reachFacts(reach) {
  const r = reach || {}, on = (x) => !!x && !!NET[x.state];
  const out = on(r.mcp) ? Number(r.mcp.listed) || 0 : 0; // the outside servers it may use (D240)
  return [on(r.web) ? { key: 'web', icon: 'globe', name: 'Web', value: NET[r.web.state] } : null,
    on(r.mcp) ? { key: 'mcp', icon: 'server', name: 'MCP tools', value: `${NET[r.mcp.state]}${out ? `, ${many(out, 'outside server')}` : ''}` } : null].filter(Boolean);
}

/**
 * modelSaid(ref, models, priv): the model's control — {name, title, tip,
 * label, private}: its short name (modelName, told apart from the others
 * offered), the whole reference in the tip's title.
 */
export function modelSaid(ref, models = [], priv = false) {
  const name = modelName(ref, (models || []).map((m) => m.id));
  return { name: name || 'No model', title: ref || 'No model', tip: priv ? TIPS.private : 'Change this session’s model', label: `Model: ${name || 'none'}${priv ? ', private' : ''}`, private: !!priv };
}

const WINDOW = Object.freeze({
  listed: { state: '', tip: 'As its provider lists it.' },
  admin: { state: '', tip: 'Set by an admin.' },
  assumed: { state: 'assumed', word: 'not listed', tip: 'Its provider doesn’t list one, so xbin assumes a small one. An admin can set it in the LLM connector.' },
  unknown: { state: 'unknown', word: 'not known yet', tip: 'Its provider’s model list couldn’t be read just now. Nothing is summarised for size meanwhile.' },
});
/** windowSaid({window, windowFrom}): a model's window as a value and, on demand, where it comes from — {text, state: '' | 'assumed' | 'unknown', tip}, or null when nothing says. */
export function windowSaid(w) {
  const k = WINDOW[w && w.windowFrom];
  if (!k) return null;
  return { text: k.word || amount(w.window), state: k.state, tip: k.tip };
}

/**
 * contextSaid(budget): the conversation's context (the connection's budget
 * {tokens, inUse, window, windowFrom, overheadTokens, setting, known, …};
 * D246, D332) — {gauge: {used, of, marks, label}, tip, state, rows: [{key,
 * name, value, state, tip}]}. The gauge runs to the budget, which is where
 * older turns are summarised; of 0 — the window isn't known yet — draws it
 * dashed. state 'assumed' | 'unknown': the window's, a mark on the control.
 * null without one (no budget, or a backend that doesn't say what is in use).
 */
export function contextSaid(b) {
  if (!b || b.inUse == null) return null;
  const known = b.known !== false && Number(b.tokens) > 0;
  const fixed = Math.min(Number(b.overheadTokens) || 0, b.inUse), win = windowSaid(b);
  const g = { used: b.inUse, of: known ? b.tokens : 0, marks: fixed ? [{ at: fixed, label: `${TIPS.fixed}: ${amount(fixed)}` }] : [], label: 'Context' };
  // the workspace's own limit, where it is what ends the bar
  const limit = known && b.setting > 0 && b.setting === b.tokens;
  return { gauge: g, tip: figures(g), state: win ? win.state : '', rows: [
    fixed ? { key: 'fixed', name: 'Instructions and tools', value: amount(fixed), state: '', tip: '' } : null,
    fixed ? { key: 'turns', name: 'Conversation', value: amount(b.inUse - fixed), state: '', tip: '' } : null,
    win ? { key: 'window', name: 'Window', value: win.text, state: win.state, tip: win.tip } : null,
    limit ? { key: 'limit', name: 'Workspace limit', value: amount(b.setting), state: '', tip: TIPS.limit } : null].filter(Boolean) };
}
