// model/places.js — the four places of the app's view (D424): your chats,
// your projects, what runs by itself, the coding agents at work — what each
// is called, whether it is there, and what its badge counts. Pure: node tests
// in hack/agent-template-places.test.mjs; native/places.js draws them.
import { harnessesHere } from './harness-homes.js';

/** PLACES: in the order they stand. root: the stack entry that is the place's first screen (native/nav.js). */
export const PLACES = [
  { key: 'chats', title: 'Chats', icon: 'chat' },
  { key: 'projects', title: 'Projects', icon: 'folder', root: { kind: 'projects' } },
  { key: 'auto', title: 'Automations', icon: 'clock', root: { kind: 'auto' } },
  { key: 'agents', title: 'Agents', icon: 'terminal', root: { kind: 'hboard', root: null } },
];

const count = (n) => (n > 0 ? String(n) : '');

const AUTO = new Set(['schedule', 'watcher', 'channel', 'trigger']);

/** waiting(needs): what waits for the person among their chats (GET /needs), each once — an automation's
 * failed run is on the Automations place, which counts it. */
export function waiting(needs) {
  const seen = new Set();
  return (needs || []).filter((n) => {
    if (!n || !n.run || (n.reason === 'failed' && AUTO.has(n.run.origin))) return false;
    const key = needKey(n);
    return !seen.has(key) && seen.add(key);
  });
}
/** needKey(n): one item of Needs you, by what waits and where. */
export const needKey = (n) => `${n.reason}:${n.run.id}:${n.subRun || ''}`;

/** hasAgents: coding agents have a place: one is set up here, or has work (model/harness-board.js). */
export const hasAgents = (app) => !!((harnessesHere() && ((app.harness?.catalog?.harnesses) || []).some((h) => h.available)) || app.board?.chip(null));

/**
 * placesOf(app, {agents, at}): the places there are — {key, title, icon, badge}.
 * agents: there were coding agents when this view was last open (the catalog
 * takes a moment: the bar doesn't change under a thumb for it); at: the place
 * in front, there whatever it holds.
 */
export function placesOf(app, { agents = false, at = '' } = {}) {
  const sum = app.autos?.summary;
  const projects = app.projects;
  const board = app.board?.chip(null);
  const there = {
    chats: true,
    projects: at === 'projects' || (!!projects && projects.supported !== false),
    auto: true,
    agents: agents || at === 'agents' || hasAgents(app),
  };
  const badge = {
    chats: count(waiting(app.needs).length),
    projects: '', // (what waits in a project heads the chats, like the rest)
    auto: count(sum ? (sum.unread || 0) + (sum.attention || 0) : 0),
    agents: count(board ? board.needs : 0),
  };
  return PLACES.filter((p) => there[p.key]).map((p) => ({ key: p.key, title: p.title, icon: p.icon, badge: badge[p.key] }));
}

/** placeOf(entry): the place whose first screen this stack entry is ('' : none — it is a screen over one). */
export function placeOf(entry) {
  if (!entry) return '';
  if (entry.kind === 'projects') return 'projects';
  if (entry.kind === 'auto') return 'auto';
  if (entry.kind === 'hboard' && entry.root == null) return 'agents';
  return '';
}
