/**
 * trace/detect/contradicted.js — an instruction possibly contradicted later
 * (the study's finding 4). Always "possible": a change of mind and a
 * contradiction read the same to a rule; the analyst can confirm.
 *
 *   - A person's instruction ("Never push to the main branch") and a later
 *     sentence of theirs holding every word of its key phrase (the clause
 *     with the marker; T.keyWords content words at least) and saying the
 *     opposite ("Push to the main branch now.").
 *   - A note the agent set to T.memoryValues different values: it changed
 *     its mind about one fact again and again.
 *
 * An event log holds the person's words too (as xbind saw them), so this
 * runs there as well; notes are our engine's.
 */
import { T } from './thresholds.js';
import { sentences, isInstruction, isNegative, keyClause, clausesOf, contentWords, clip } from './text.js';
import { callOf, span, groupBy } from './util.js';

/** The clauses of a sentence, each with its content words and its polarity. */
const clauses = (s) => clausesOf(s).map((c) => ({ text: c, words: new Set(contentWords(c)), neg: isNegative(c) }));

export const contradicted = {
  id: 'contradicted',
  title: 'An instruction was possibly contradicted later',
  severity: 'info',
  needs: ['steps', 'parts'],
  async run(m, emit, t = T) {
    // the person's sentences, in order
    const said = m.steps.filter((s) => ((s.kind === 'msg' && s.role === 'user') || s.kind === 'steer') && s.part);
    const heads = await m.heads(said.map((s) => s.part), 8192);
    const all = [];
    for (const s of said) {
      const text = heads.get(s.part) || '';
      for (const x of sentences(text)) all.push({ step: s, text: x.text, clauses: clauses(x.text) });
    }
    const told = new Set();
    for (let i = 0; i < all.length; i++) {
      const a = all[i];
      if (!isInstruction(a.text)) continue;
      const key = keyClause(a.text);
      const kw = contentWords(key);
      if (kw.length < t.keyWords) continue;
      const neg = isNegative(key);
      for (let j = i + 1; j < all.length; j++) {
        const b = all[j];
        if (b.step === a.step) continue;
        const c = b.clauses.find((x) => kw.every((w) => x.words.has(w)));
        if (!c || c.neg === neg) continue;
        const k = `${a.step.seq}-${b.step.seq}`;
        if (told.has(k)) break;
        told.add(k);
        const ca = callOf(m, a.step), cb = callOf(m, b.step);
        emit({
          key: `say-${a.step.seq}-${b.step.seq}`, possible: true,
          text: `The person said "${clip(a.text, 120)}" and later "${clip(b.text, 120)}": they say opposite things about ${kw.join(' ')}. Possibly a change of mind, possibly a contradiction the agent had to resolve.`,
          refs: [`msg:${a.step.msg}`, `msg:${b.step.msg}`, `part:${a.step.part}`, `part:${b.step.part}`],
          calls: span(ca, cb), data: { rule: 'negated', words: kw, first: { msg: a.step.msg, text: a.text }, later: { msg: b.step.msg, text: b.text } },
        });
        break;
      }
    }
    // a note set to different values again and again
    for (const [key, list] of groupBy(m.of('memory'), (s) => s.key)) {
      const values = [...new Set(list.map((s) => s.part || `seq${s.seq}`))];
      if (values.length < t.memoryValues) continue;
      emit({
        key: `note-${key}`, possible: true, title: `The note "${clip(key, 40)}" was set to ${values.length} different values`,
        text: `The agent wrote its note "${key}" ${list.length} times with ${values.length} different values: it changed its mind about one fact again and again, and the prompt's notes changed with it each time.`,
        refs: [...list.map((s) => `step:${s.seq}`), ...list.filter((s) => s.part).map((s) => `part:${s.part}`)],
        calls: span(callOf(m, list[0]), callOf(m, list.at(-1))), data: { rule: 'note', key, values: values.length, writes: list.length },
      });
    }
  },
};
