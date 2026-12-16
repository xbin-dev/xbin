/**
 * trace/detect/stub-reread.js — a masked message read back again and again
 * (the study's finding 13). A compaction masks an old tool result into a
 * stub that names how to read it back (message_get); one read back is what
 * the stub is for, T.stubReads of the same message mean masking keeps
 * hiding what the agent needs (the budget is too small for its working
 * set). Our engine's tool; other agents have none.
 */
import { T, STUB_READ_TOOLS } from './thresholds.js';
import { callOf, span, groupBy } from './util.js';

export const stubReread = {
  id: 'stub-reread',
  title: 'A masked message was read back again and again',
  severity: 'warn',
  needs: ['steps'],
  run(m, emit, t = T) {
    const reads = m.tools.filter((s) => STUB_READ_TOOLS.includes(s.name));
    if (!reads.length) return;
    const masked = new Map(); // message id → the compaction that masked it
    for (const c of m.of('compaction')) for (const id of c.masked || []) if (!masked.has(id)) masked.set(id, c);
    const ids = [...masked.keys()].sort((a, b) => b.length - a.length);
    for (const [, list] of groupBy(reads, (s) => `${s.run}\u0000${s.argsHash}`)) {
      if (list.length < t.stubReads) continue;
      const args = list[0].argsPreview || '';
      const msg = ids.find((id) => new RegExp(`(?:^|[^\\w-])${id.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}(?:$|[^\\w-])`).test(args)) || '';
      const cmp = msg ? masked.get(msg) : null;
      const a = callOf(m, list[0]), b = callOf(m, list.at(-1));
      emit({
        key: list[0].id,
        title: `A masked message was read back ${list.length} times`,
        text: `${list[0].name} ${args} read ${msg ? `message ${msg}` : 'the same message'} back ${list.length} times${cmp ? ` after compaction ${cmp.id} masked it` : ''}: masking keeps hiding what the agent still needs, and each read puts it back in full.`,
        refs: [...list.map((s) => `tool:${s.id}`), ...(msg ? [`msg:${msg}`] : []), ...(cmp ? [`cmp:${cmp.id}`] : [])],
        calls: span(a, b), data: { reads: list.length, msg, compaction: cmp?.id || '', tools: list.map((s) => s.id) },
      });
    }
  },
};
