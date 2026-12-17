/**
 * trace/sources/watch.js — following a live trajectory without a push
 * channel (/vendor/trace/sources/watch.js, D355; kit revision 2): read
 * `head` every `every` ms and call back when its `rev` moved. The host
 * gives the pace (a running session: a few seconds) and may nudge it on
 * its own events (a turn's end, a usage update) through the debugger's
 * `refresh()`. The first head read calls back too (the reader compares its
 * `rev` with the one it holds). Polling stops once the trajectory has ended
 * (`t1` set and no longer running) and backs off on errors, up to a minute.
 *
 *   const stop = pollWatch(() => src.head(), 4000, (head) => …);
 */

/** @returns {function(): void} stop */
export function pollWatch(readHead, every, cb, { max = 60000 } = {}) {
  let stopped = false, timer = 0, rev = null, wait = every;
  const tick = async () => {
    if (stopped) return;
    try {
      const h = await readHead();
      if (stopped) return;
      wait = every;
      if (h.rev !== rev) cb(h); // the first too: the reader compares it with the head it read
      rev = h.rev;
      if (h.t1 !== null && h.status !== 'running') return; // ended: nothing more will come
    } catch {
      wait = Math.min(max, wait * 2);
    }
    if (!stopped) timer = setTimeout(tick, wait);
  };
  timer = setTimeout(tick, every);
  return () => { stopped = true; clearTimeout(timer); };
}
