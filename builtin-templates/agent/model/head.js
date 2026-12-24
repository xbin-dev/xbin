// model/head.js — what an open conversation's head says beside its title
// (D413), for both views: its state when it has one, who sees it, whether
// the task is pinned under it. model/rules.js topBar has the controls; the
// web draws them in head.js. A state is a mark with a word, never a button;
// what needs a word more is a tip. Pure: no DOM, no lit.
import { harnessOf, stateWords, pendingOf } from './harness.js';

const TONE = { working: 'run', waiting: 'warn', failed: 'bad', stopped: 'idle' };
const say = (key, word, tip = '') => ({ key, word, tone: TONE[key], tip });

/**
 * headState(r): the open run's state for its head: {key: working | waiting |
 * failed | stopped, word, tone, tip}, or null: idle and done say nothing. A
 * coding agent's own state shows where the run's says less (starting, needs
 * sign-in, cut off).
 */
export function headState(r) {
  if (!r) return null;
  const h = harnessOf(r);
  const hs = h ? stateWords(h) : null;
  // tips: say()
  switch (r.status) {
    case 'waiting_input': {
      const kind = (r.pendingState || {}).kind || (pendingOf(r) || {}).kind || '';
      return say('waiting', 'waiting', kind === 'approval' ? 'Waiting for your approval.' : kind === 'login' ? 'Waiting for you to sign in.'
        : kind === 'project' ? 'Its workspace isn\'t ready.' : 'Waiting for your answer.');
    }
    case 'running': case 'awaiting': return hs && hs.state === 'starting' ? say('working', 'starting') : say('working', 'working');
    case 'sleeping': return say('working', 'sleeping', 'It goes on by itself at the time it set.');
    case 'queued': return say('working', 'queued', 'Waiting for a free slot.');
    case 'blocked': return say('working', 'blocked', 'Waiting for its sub-agents.');
    case 'error': return say('failed', 'failed', (hs && hs.title) || '');
    case 'canceled': case 'cancelled': return say('stopped', 'stopped');
  }
  if (!hs) return null;
  if (hs.state === 'starting' || hs.state === 'working') return say('working', hs.word);
  if (hs.state === 'login') return say('waiting', 'needs sign-in');
  if (hs.state === 'lost' || hs.state === 'failed') return say('failed', hs.word, hs.title);
  return null;
}

const people = (n) => (n === 1 ? '1 person' : `${n} people`);

/** whoSees({own, talk, team, role, members, owner}): who sees a conversation, as the Share button's tip says it. */
export function whoSees({ own, talk, team, role, members, owner }) {
  if (!own) return `Shared by ${owner || 'the team'}. You can ${talk ? 'read and write' : 'read'}.`;
  const more = members ? ` Also shared with ${people(members)}.` : '';
  if (team) return `Everyone who can open this agent can ${role === 'participant' ? 'read and write' : 'read'} it.${more}`;
  if (members) return `Shared with ${people(members)}.`;
  return 'Only you can see it.';
}

/** classTip(v, cls): the class's mark in words: its name, then what it is for. cls: rules.topBar's. */
export function classTip(v, cls) {
  const d = String((v && v.class && v.class.description) || '').trim().replace(/[.\s]+$/, '');
  return d ? `${cls.name}. ${d}.` : cls.name;
}

/**
 * taskPinned(v, more): is the task pinned under the head? Only when there is
 * more to it than the request on screen: several requests, the first no
 * longer in what is loaded, or what a module adds to it (more: a project's
 * task, delegated agents).
 */
export const taskPinned = (v, task, more = false) => !!task && (task.more > 0 || !!v.hasOlder || !!more);

/** runsBelow(v): how many runs the open conversation started itself (0: none held). */
export const runsBelow = (v) => Math.max(Number(v.linkCount) || 0, (v.links || []).length);
