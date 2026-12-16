/**
 * trace/detect/compaction-lost.js — a compaction lost an instruction (the
 * study's finding 3).
 *
 *   - An instruction-like sentence ("always", "never", "don't", "must", …)
 *     of a person's message the compaction folded, whose words
 *     (T.keptShare of its content words) are neither in the summary it
 *     wrote nor in the pinned task the next call carried: the agent goes on
 *     without it. Bad for a prohibition ("never", "don't", "must not": the
 *     run may now do what it was told not to); a warning for any other
 *     standing instruction.
 *   - A pinned request the task block's caps cut (its "[cut — … more
 *     characters" or "not shown" line): the agent sees only its head.
 *
 * It needs what the compaction folded (exact for our engine; inferred for
 * the connector, said as `possible`); an event log knows no folds, and the
 * detector says nothing there.
 */
import { T } from './thresholds.js';
import { sentences, isInstruction, isNegative, keyClause, contentWords, words, share, clip } from './text.js';
import { span } from './util.js';

const TASK_CUT = /…\s*\[cut — \d+ more characters|characters, not shown:/;

export const compactionLost = {
  id: 'compaction-lost',
  title: 'A compaction dropped an instruction',
  severity: 'bad',
  needs: ['steps', 'parts', 'call'],
  async run(m, emit, t = T) {
    const said = new Map(); // a person's message id → its step
    for (const s of m.steps) {
      if ((s.kind === 'msg' && s.role === 'user') || s.kind === 'steer') if (s.msg && s.part) said.set(s.msg, s);
    }
    const tasksSeen = new Set();
    const taskOf = async (n) => {
      const c = n > 0 ? await m.call(n) : null;
      return c ? [...new Set(c.request.recipe.filter((e) => e.h && e.kind === 'sys.task').map((e) => e.h))] : [];
    };
    const checkTask = async (hashes, cmp) => {
      for (const h of hashes) {
        if (tasksSeen.has(h)) continue;
        tasksSeen.add(h);
        const text = (await m.text(h)) || '';
        const hit = TASK_CUT.exec(text);
        if (!hit) continue;
        const line = text.slice(Math.max(0, text.lastIndexOf('\n', hit.index) + 1), text.indexOf('\n', hit.index) < 0 ? undefined : text.indexOf('\n', hit.index));
        emit({
          key: `task-${h.slice(0, 16)}`, severity: 'warn', title: 'A pinned request was cut by the task block\'s caps',
          text: `The task block the agent carries holds a request only in part ("${clip(line, 140)}"): its caps cut it, and the agent sees its head alone.`,
          refs: [`part:${h}`, ...(cmp ? [`cmp:${cmp.id}`] : [])], calls: cmp ? span(cmp.after) : null, data: { part: h, line: clip(line, 240) },
        });
      }
    };
    for (const c of m.of('compaction')) {
      const tasks = await taskOf(c.after);
      await checkTask(tasks, c);
      const folded = (c.folded || []).map((id) => said.get(id)).filter(Boolean);
      if (!folded.length || !c.summary) continue;
      const keep = new Set(words((await m.text(c.summary)) || ''));
      for (const h of tasks) for (const w of words((await m.text(h)) || '')) keep.add(w);
      const lost = [];
      const heads = await m.heads(folded.map((u) => u.part), 8192);
      for (const u of folded) {
        const text = heads.get(u.part) || '';
        for (const s of sentences(text)) {
          if (!isInstruction(s.text)) continue;
          const cw = contentWords(s.text);
          if (cw.length < t.keyWords || share(cw, keep) >= t.keptShare) continue;
          lost.push({ msg: u.msg, part: u.part, sentence: s.text, start: s.start, end: s.end, kept: Math.round(share(cw, keep) * 100) / 100,
            prohibition: isNegative(keyClause(s.text)) });
        }
      }
      if (!lost.length) continue;
      lost.sort((a, b) => b.prohibition - a.prohibition);
      const one = lost[0];
      const inferred = c.reason === 'inferred' || c.truth === 'inferred';
      emit({
        key: c.id, severity: one.prohibition ? 'bad' : 'warn',
        title: lost.length === 1 ? 'A compaction dropped an instruction' : `A compaction dropped ${lost.length} instructions`,
        text: `Compaction ${c.id} folded the person's message "${clip(one.sentence, 160)}" into a summary that does not say it, and the pinned task does not hold it${lost.length > 1 ? ` (and ${lost.length - 1} more)` : ''}: the agent went on without it.`,
        refs: [`cmp:${c.id}`, ...new Set(lost.flatMap((l) => [`msg:${l.msg}`, `part:${l.part}`])), `part:${c.summary}`],
        calls: span(c.before, c.after || c.before),
        possible: inferred,
        data: { compaction: c.id, summary: c.summary, task: tasks[0] || null, sentences: lost },
      });
    }
  },
};
