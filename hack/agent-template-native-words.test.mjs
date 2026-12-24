// hack/agent-template-native-words.test.mjs — the agent template's native
// view explains nothing in the open either (D414): hack/words-lint.mjs's
// reading and its lengths, over builtin-templates/agent/native/, but its
// title= rule (a screen's, a row's title is its words here, no browser tip).
// What may stay is listed with what it is, as in hack/words-allow.txt; a
// line that holds nothing any more fails too. Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { findings, judge, literals, plain, WHY, RULE } from './words-lint.mjs';

const DIR = new URL('../builtin-templates/agent/native/', import.meta.url);

// file → [why, the string's start]
const STAYS = {
  'auto-channels.js': [['loss', 'Its conversations stay; if its adapter'], ['state', '… connected this … account.']],
  'auto-triggers.js': [['state', 'Add to its xbin.json uses:'], ['state', 'Pushes come from …']],
  'auto.js': [['loss', 'Its next run starts a new conversation']],
  'blocks.js': [['error', 'Couldn\'t read its steps:']],
  'ci.js': [['state', 'Sign in to the provider'], ['approval', 'It runs as you, and spends'], ['error', 'Name a repo (owner/name)']],
  'harness-ask.js': [['approval', '… that would stop'], ['state', 'View only: someone who may write']],
  'harness-child.js': [['error', '…. Fold the card']],
  'harness-start.js': [['state', 'No sandbox you may use']],
  'homes.js': [['approval', 'Whoever you choose, and the agent\'s managers,'], ['loss', 'Your original is deleted once'], ['approval', 'The agent will act with your private']],
  'hosted.js': [['approval', 'The agent acts with … here.']],
  'project-new.js': [['state', 'No scm provider is bound.']],
  'project-settings.js': [['state', 'The project\'s sandbox is gone. Recreate'], ['state', 'The project\'s sandbox is gone. Its owner'], ['loss', 'Your projects\' credentials are removed'],
    ['loss', 'Its base clone goes;'], ['loss', 'They lose their access;'], ['loss', 'Its credentials are removed'], ['loss', 'Its task conversations are deleted']],
  'project-task.js': [['approval', 'Only you see this code. The task goes on'], ['approval', 'Only you see this code. Still waiting']],
  'project-team.js': [['approval', 'What you accept runs in your sandbox'], ['state', 'No sandbox manager is bound']],
  'projects.js': [['loss', 'It stops while the snapshot'], ['loss', 'It stops, with everything it started;']],
  'terminal.js': [['state', 'No terminal here (…)'], ['state', 'This finishes by itself'], ['approval', 'Claude Code makes a one-year token.'], ['approval', 'Saved. … starts again with it']],
};

test('the native view: labels, values, states, errors and actions; a sentence only where a person decides by it', () => {
  const used = new Set(), found = [];
  for (const f of readdirSync(DIR).filter((x) => x.endsWith('.js'))) {
    const src = readFileSync(new URL(f, DIR), 'utf8');
    // a control's tip here is {text: '…', doc}: a tip's length, not a line's
    const tips = new Set([...src.matchAll(/\btext: ('(?:[^'\\]|\\.)*'|"(?:[^"\\]|\\.)*"|`[^`]*`)(?=,? ?(?:doc\b|\}))/g)].map((m) => plain(m[1].slice(1, -1).replace(/\\'/g, "'").replace(/\$\{(?:[^{}]|\{[^}]*\})*\}/g, '…'))));
    for (const x of findings(f, src)) {
      if (x.check === 'title' || (tips.has(x.text) && !judge(x.text, true))) continue;
      const line = (STAYS[f] || []).find(([, start]) => x.text.startsWith(start));
      if (line) used.add(line); else found.push(`native/${f}:${x.line}: ${x.words} words: ${x.text}`);
    }
  }
  assert.deepEqual(found, [], RULE);
  const all = Object.entries(STAYS).flatMap(([f, ls]) => ls.map((l) => ({ f, l })));
  assert.deepEqual(all.filter((x) => !used.has(x.l)).map((x) => `${x.f}: ${x.l[1]}`), [], 'holds nothing now: take it out');
  assert.ok(all.every((x) => WHY.includes(x.l[0])));
});

test('…and no " — " aside, no middle dot in what it draws', () => {
  for (const f of readdirSync(DIR).filter((x) => x.endsWith('.js'))) {
    const bad = literals(readFileSync(new URL(f, DIR), 'utf8')).map((l) => plain(l.text)).filter((t) => / — |·/.test(t));
    assert.deepEqual(bad, [], f);
  }
});
