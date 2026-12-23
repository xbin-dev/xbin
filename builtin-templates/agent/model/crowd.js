// model/crowd.js — subagents started together (D409): three or more in a row,
// with nothing but the agent's own words between them, are a line each while
// they work — not an open card each, which nobody reads eight of and each of
// which reads its child's whole view. The web's rows take the rule from
// xbind's chat kit (/vendor/chat/blocks.js markCrowd, revision 13), over the
// kit's blocks; this is the same rule over the fold's (model/fold.js), for
// the native views, which draw those.
export const CROWD = 3;

const isAgent = (b) => b.k === 'agent' || (b.k === 'tool' && !!b.kids);
const between = (b) => b.k === 'think' || b.k === 'assistant' || b.k === 'draft';
const crowds = new WeakSet();

/** markCrowd(blocks): find them among a conversation's blocks (as they are now: a group only grows). */
export function markCrowd(blocks) {
  let run = [];
  const close = () => { for (const b of run) if (run.length >= CROWD) crowds.add(b); else crowds.delete(b); run = []; };
  for (const b of blocks || []) { if (isAgent(b)) run.push(b); else if (!between(b)) close(); }
  close();
  return blocks;
}

/** crowded(b): this subagent is one of several started together, as the last markCrowd found. */
export const crowded = (b) => crowds.has(b);
