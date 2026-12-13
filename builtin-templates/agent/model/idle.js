// model/idle.js — the compaction a spell of idleness did (D317; API.md "The
// task and compaction"): a compaction step whose detail says reason "idle"
// and idleMs, and how long that was in words. Pure and import-free: the
// normal page's journal line (model/rules.js compactionWords) and the
// workspace agent's (ws/words.js compactedLine) both say it.

/** idleCompacted(detail): the compaction step a spell of idleness did. */
export const idleCompacted = (d) => !!d && d.reason === 'idle' && Number(d.idleMs) > 0;

/**
 * idleSpan(ms): how long a conversation sat idle, as an idle compaction's
 * line says it — minutes under an hour, hours under two days, else days,
 * each rounded ("9 hours", "3 days").
 */
export function idleSpan(ms) {
  const min = Math.max(1, Math.round((Number(ms) || 0) / 60000));
  if (min < 60) return `${min} minute${min === 1 ? '' : 's'}`;
  const h = Math.round(min / 60);
  if (h < 48) return `${h} hour${h === 1 ? '' : 's'}`;
  return `${Math.round(h / 24)} days`;
}
