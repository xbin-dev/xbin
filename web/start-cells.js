/**
 * start-cells.js — what the tile window's start screen says, as data
 * (frame-start.js draws it; D439): the cells — Bash and the coding agents,
 * one line each on what tells one from its neighbours — why one isn't
 * offered here in a few words, and where an arrow key goes in the grid.
 * Pure: no DOM, no lit.
 *
 * A cell is {key, icon, name, provider, fact (in a few words, or ''), title
 * (all of it), last, off (why it can't start, or '')}: what it does when it is pressed is frame-start.js's. A
 * cell that starts nothing but opens a view of its own is a cell like
 * another.
 */
import { llmHint } from './agent-fold.js';

// what a session of the agent runs on, as short as a narrow cell takes it (llmHint's words are the title's)
const RUNS_ON = { connector: 'workspace connector', 'own-first': 'sign-in or connector', own: 'your sign-in', signin: 'needs a sign-in' };

/** runsOn(p): that, for a row of GET /agent/providers; '' where it says nothing. */
export const runsOn = (p) => RUNS_ON[p?.llm?.use] || '';

// xbind's reasons (internal/agentpolicy, internal/term/agentprog.go), each in a few words; the sentence itself is the title
const WHY = [
  [/ none is connected\b/, () => 'no model connected'],
  [/ connector is switched off for coding agents\b/, () => 'models off for coding agents'],
  [/ has no model to run on\b/, () => 'no model you may use here'],
  [/^(.+?) allows (?:no coding agents|these coding agents only)\b/, (m) => (m[1] === 'This workspace' ? 'not allowed here' : `not allowed by ${m[1]}`)],
  [/^(.+?) allows private models only\b/, (m) => `${m[1]}: private models only`],
  [/^(.+?) allows (?:no models|these models only)\b/, (m) => `${m[1]}: none of its models`],
  [/^This workspace runs coding agents on its LLM connector only\b/, () => 'workspace connector only'],
  [/ isn't available: /, () => 'not available here'],
];

/** whyShort(why): a reason of xbind's in a few words, led by the tile it is of where a start is on several; one it doesn't know stays as it is. */
export function whyShort(why) {
  const s = String(why || '').trim(), on = /^(\S+\/[^\s:]+): (.+)$/s.exec(s);
  if (on) return `${on[1].split('/').pop()}: ${whyShort(on[2])}`;
  for (const [re, say] of WHY) { const m = re.exec(s); if (m) return say(m); }
  return s;
}

/** whyOff(p): why a start of it could only be refused, '' when it can start. */
export const whyOff = (p) => p?.unavailable || (p?.llm?.use === 'unavailable' ? p.llm.note || p.llm.reason || "can't run here" : '');

/** kindKey(k): a cell's key for the launcher's remembered choice ({kind, provider}). */
export const kindKey = (k) => (!k ? '' : k.kind === 'shell' ? 'shell' : k.provider ? `agent:${k.provider}` : '');

const titleOf = (name, facts) => (facts.length ? `${name}: ${facts.join(', ')}` : name);

/**
 * agentCell(p, {vm, target, last}): a coding agent's cell. That a session is
 * in a VM and what it calls (target) is one answer for the whole tile: the
 * screen says it once, beside its heading, and the cell in its title.
 */
export function agentCell(p, { vm = false, target = '', last = '' } = {}) {
  const key = `agent:${p.id}`, off = whyOff(p);
  const base = { key, icon: 'agent', name: p.name || p.id, provider: p.id, last: !off && key === last, off };
  if (off) return { ...base, fact: whyShort(off), title: `${base.name} isn’t offered here: ${off}` };
  return { ...base, fact: runsOn(p), title: titleOf(base.name, [llmHint(p), vm && 'in a VM sandbox', target].filter(Boolean)) };
}

/** shellCell({vm, target, last}): Bash's. */
export function shellCell({ vm = false, target = '', last = '' } = {}) {
  return { key: 'shell', icon: 'terminal', name: 'Bash', provider: '', last: last === 'shell', off: '', fact: '',
    title: titleOf('Bash', [vm ? 'a shell in a VM sandbox' : 'a shell in the sandbox', target].filter(Boolean)) };
}

/**
 * startCells(shown, off, opts) → the grid: Bash (opts.shell, on by default),
 * what can start, then what isn't offered. Bash says "shell" where what can
 * start beside it has a line (opts.lines: it will); where none has, a cell
 * is its name alone.
 */
export function startCells(shown, off, opts = {}) {
  const agents = (shown || []).map((p) => agentCell(p, opts));
  const cells = [...agents.filter((c) => !c.off), ...agents.filter((c) => c.off), ...(off || []).map((p) => agentCell(p, opts))];
  if (opts.shell === false) return cells;
  const sh = shellCell(opts);
  if (opts.lines || cells.some((c) => !c.off && c.fact)) sh.fact = 'shell';
  return [sh, ...cells];
}

/**
 * gridStep(boxes, i, key) → the cell an arrow key (or Home, End) goes to
 * from cell i, -1 for none. boxes: each cell's {x, y} in reading order; a
 * row is the cells of one y. Up and Down go to the nearest of the next row.
 */
export function gridStep(boxes, i, key) {
  const n = boxes.length, at = boxes[i];
  if (!at) return -1;
  if (key === 'ArrowLeft') return i - 1;
  if (key === 'ArrowRight') return i + 1 < n ? i + 1 : -1;
  if (key === 'Home') return i > 0 ? 0 : -1;
  if (key === 'End') return i < n - 1 ? n - 1 : -1;
  if (key !== 'ArrowUp' && key !== 'ArrowDown') return -1;
  const down = key === 'ArrowDown';
  let y = null;
  for (const b of boxes) if (down ? b.y > at.y + 1 && (y === null || b.y < y) : b.y < at.y - 1 && (y === null || b.y > y)) y = b.y;
  if (y === null) return -1;
  let best = -1;
  boxes.forEach((b, j) => { if (Math.abs(b.y - y) <= 1 && (best < 0 || Math.abs(b.x - at.x) < Math.abs(boxes[best].x - at.x))) best = j; });
  return best;
}
