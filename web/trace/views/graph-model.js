/**
 * trace/views/graph-model.js — what the graph draws, made once per change
 * of the data (a page of calls or steps, a mode): the x scale, the lanes
 * (the root run, its sub-runs, sessions, tools, events), tool loops, the
 * turns, folds and every event's place. The frame (graph-draw.js) only
 * walks it. No DOM.
 */
import { XScale, clusterTools } from '../model/lod.js';
import { GROUPS } from '../model/index.js';

const EVENT_LANE = new Set(['approval', 'ask', 'steer', 'cancel', 'error', 'retry', 'hold', 'cap', 'switch', 'memory', 'mode', 'notice', 'plan', 'note', 'idle', 'deliver', 'spawn', 'undo']);

/**
 * @param {object} api   the ViewApi
 * @param {{mode: string}} o
 */
export function buildModel(api, o) {
  const calls = api.calls, steps = api.steps, head = api.head;
  const x = new XScale(calls, steps, { mode: o.mode });
  const runsDict = calls.words('run');
  const runCalls = calls.runCalls();
  // the root: the head's first run, else the run with the most calls
  let root = head.runs?.[0]?.id;
  if (!root || !runCalls.has(root)) root = [...runCalls].sort((a, b) => b[1].length - a[1].length)[0]?.[0] ?? '';
  const rootIx = runsDict.indexOf(root);
  const runInfo = new Map((head.runs || []).map((r) => [r.id, r]));
  const subs = [];
  for (const [id, list] of runCalls) {
    if (id === root) continue;
    const info = runInfo.get(id) || { id, title: id, depth: 1, spawnedBy: '', status: '' };
    let max = 0;
    for (const n of list) max = Math.max(max, calls.num('in', n));
    const spawn = info.spawnedBy ? steps.tools.get(info.spawnedBy) : null;
    const del = steps.of('deliver').find((s) => s.ref === `run:${id}`);
    subs.push({ id, ix: runsDict.indexOf(id), title: info.title || id, cls: info.class || '', status: info.status || '', depth: info.depth || 1, list, max,
      spawnN: spawn?.call || 0, spawnTool: spawn?.id || '', deliverN: del ? deliverCall(del) : 0, outcome: info.outcome || '' });
  }
  subs.sort((a, b) => a.list[0] - b.list[0]);
  /** The first call of the delivering run's parent after the delivery: where the answer came back. */
  function deliverCall(del) {
    const a = steps.anchor(del, calls);
    if (!a.n) return 0;
    return calls.str('run', a.n) === del.run ? calls.stepInRun(a.n, 1) || a.n + 1 : a.n + 1;
  }
  let maxIn = 0;
  const rl = runCalls.get(root);
  if (rl) for (const n of rl) maxIn = Math.max(maxIn, calls.num('in', n));

  // sessions it started: from the tool call that started each to that call's end
  const sessions = [];
  for (const s of head.sessions || []) {
    const ref = `session:${s.id}`;
    const tool = [...steps.tools.values()].find((t) => t.spawned === ref || t.id === s.toolCallId);
    const sp = steps.of('spawn').find((e) => e.ref === ref);
    const t0 = (tool?.at ?? sp?.at ?? head.t0) - head.t0;
    const t1 = t0 + Math.max(0, tool?.ms ?? 0);
    const u0 = tool?.call ? x.u1(tool.call) : x.timeU(t0);
    const u1 = Math.max(u0 + 0.5, x.timeU(t1));
    // a sub-agent's wait for its person, told in this timeline (an `ask` naming the session): drawn on its row
    const waits = steps.of('ask').filter((e) => e.ref === ref).map((e) => {
      const a = x.timeU(e.at - head.t0);
      return { s: e, u0: a, u1: x.mode === 'time' && e.ms > 0 ? Math.max(a, x.timeU(e.at - head.t0 + e.ms)) : a };
    });
    sessions.push({ id: s.id, ref, title: s.title || s.id, provider: s.provider, status: s.status, llm: s.llm, u0, u1: Math.max(u1, ...waits.map((w) => w.u1 + 0.5)), tool: tool?.id || s.toolCallId, waits });
  }

  // tools: their column's middle; loops as clusters
  const toolList = steps.of('tool');
  const clusters = clusterTools(toolList);
  const inCluster = new Map();
  for (const c of clusters) for (const id of c.tools) inCluster.set(id, c);
  const toolU = new Map();
  for (const t of toolList) toolU.set(t.id, t.call > 0 ? (x.u0(t.call) + x.u1(t.call)) / 2 : x.timeU(t.at - head.t0));

  // events: their place on the axis
  const events = [];
  for (const s of steps.list) {
    if (!EVENT_LANE.has(s.kind) && !s.kind.startsWith('x.')) continue;
    if (s.kind === 'ask' && s.ref && s.ref.startsWith('session:')) continue; // drawn on its session's row
    const a = steps.anchor(s, calls);
    let u;
    if (x.mode === 'time' || !calls.count) u = x.timeU(s.at - head.t0);
    else u = a.side === 'on' ? (x.u0(a.n) + x.u1(a.n)) / 2 : a.n ? x.u1(a.n) : 0;
    const wait = (s.kind === 'approval' || s.kind === 'ask' || s.kind === 'hold') && s.ms > 0 ? s.ms : 0;
    const u1 = x.mode === 'time' && wait ? Math.max(u, x.timeU(s.at - head.t0 + wait)) : u;
    events.push({ s, u, u1, wait });
  }
  // the person's messages and turn ends (the turn row), and the context an ACP log reported
  const marks = [];
  for (const s of steps.of('msg')) if (s.role === 'user') marks.push({ s, u: uOf(s) });
  for (const s of steps.of('steer')) marks.push({ s, u: uOf(s) });
  for (const s of steps.of('turnEnd')) marks.push({ s, u: uOf(s) });
  const usage = steps.of('usage').map((s) => ({ s, u: x.timeU(s.at - head.t0) }));
  function uOf(s) {
    if (x.mode === 'time' || !calls.count) return x.timeU(s.at - head.t0);
    const a = steps.anchor(s, calls);
    return a.n ? x.u1(a.n) : 0;
  }

  // the budget compactions kept to, when one is known
  const budgets = steps.compactions.map((c) => c.budget).filter((b) => b > 0);
  const budget = budgets.length ? budgets[budgets.length - 1] : 0;
  const win = head.window?.tokens || 0;
  return {
    calls, steps, head, x, root, rootIx, subs, sessions, clusters, inCluster, toolU, events, marks, usage, maxIn, budget, window: win,
    hasGroups: calls.hasGroups, groups: GROUPS,
    turns: steps.turns(calls, root || undefined),
  };
}

/** The lanes, top to bottom, in a plot of `h` px: [{id, y, h, label}]. */
export function layoutLanes(M, h, o) {
  const lanes = [];
  const fixed = [];
  if (o.overview) fixed.push({ id: 'phases', h: 22, label: 'Phases' });
  fixed.push({ id: 'findings', h: 22, label: 'Findings' });
  fixed.push({ id: 'main', h: 0, label: M.calls.count ? 'Context' : 'Timeline' });
  const shownSubs = M.subs.slice(0, 6);
  for (const s of shownSubs) fixed.push({ id: `run:${s.id}`, h: shownSubs.length > 3 ? 30 : 44, label: s.title, sub: s });
  if (M.sessions.length) fixed.push({ id: 'sessions', h: Math.min(3, M.sessions.length) * 20 + 4, label: 'Sessions' });
  fixed.push({ id: 'turns', h: 14, label: 'Turns' });
  fixed.push({ id: 'tools', h: 36, label: 'Tools' });
  fixed.push({ id: 'events', h: 30, label: 'Events' });
  if (M.calls.count) fixed.push({ id: 'dim', h: 44, label: o.dimLabel || '' });
  fixed.push({ id: 'axis', h: 20, label: '' });
  fixed.push({ id: 'mini', h: 30, label: '' });
  const gaps = 4 * (fixed.length - 1);
  const used = fixed.reduce((s, l) => s + l.h, 0) + gaps;
  const main = fixed.find((l) => l.id === 'main');
  main.h = Math.max(120, h - used);
  let y = 0;
  for (const l of fixed) { lanes.push({ ...l, y }); y += l.h + 4; }
  return lanes;
}

/** The lane at a y, or null. */
export const laneAt = (lanes, y) => lanes.find((l) => y >= l.y && y < l.y + l.h + 4) || null;
