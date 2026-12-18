// native/tools/agent-parity.mjs — generates js-parity.json for the XbinAgent
// Swift package: the web's own outputs (web/agent-tools.js,
// web/agent-slash.js, the Agent tab's fold and the status digest its ended
// state reads (D329), xbin's own slash commands — web/chat/commands.js and
// the Agent tab's web/agent-commands.js, D316)
// over a corpus, for the Swift port's parity tests
// (Tests/XbinAgentTests/ParityTests.swift). Run after the captured sessions
// change or the web modules do (hack/agent-parity.test.mjs, in `make
// js-test`, fails until the file is regenerated):
//
//   node native/tools/agent-parity.mjs . native/ios/Packages/XbinAgent/Tests/XbinAgentTests/Fixtures
import fs from 'node:fs';
import path from 'node:path';
import { registerHooks } from 'node:module';
import { pathToFileURL } from 'node:url';

const [repo, fixDir] = process.argv.slice(2);

// the Agent tab's modules import from /vendor/ (xbind serves web/ there); its
// queue module (lit's) is only Stop here: a stand-in that records the call
const web = pathToFileURL(path.resolve(repo, 'web') + '/');
const queueStub = 'data:text/javascript,' + encodeURIComponent('export async function stop(a) { a._calls.stopped = true; }');
registerHooks({
  resolve: (spec, ctx, next) => {
    if (spec === '/vendor/agent-queue.js') return { url: queueStub, shortCircuit: true };
    if (spec.startsWith('/vendor/')) {
      const u = new URL(spec.slice('/vendor/'.length), web);
      if (fs.existsSync(u)) return { url: u.href, shortCircuit: true };
    }
    return next(spec, ctx);
  },
});
const tools = await import(pathToFileURL(path.join(repo, 'web/agent-tools.js')));
// what a card is called: the chat kit's headline over the call's record (the
// Agent tab draws that one; /vendor/agent-tools.js's own `headline` leaves
// the reading by kind out, as it always did)
const kit = await import(pathToFileURL(path.join(repo, 'web/chat/tools.js')));
const slash = await import(pathToFileURL(path.join(repo, 'web/agent-slash.js')));

// the Agent tab's blocks: its fold (web/agent-fold.js — bx-agent renders
// Fold.blocks since D124; a page of the log folds the same, D130)
const { Fold, subBlock } = await import(pathToFileURL(path.join(repo, 'web/agent-fold.js')));
function blocksOf(events) {
  return new Fold([...events].sort((a, b) => a.seq - b.seq)).blocks;
}
// a sub-agent's card (D345): the chat kit's agent block subBlock makes of a `subagent` event's fields
function subSum(v) {
  return { ref: v.ref, title: v.title, provider: v.provider, state: v.state, phase: v.phase, needs: v.needs, task: v.task, answer: v.answer, peek: v.peek };
}
function summarize(b) {
  const o = { kind: b.kind };
  switch (b.kind) {
    case 'msg': Object.assign(o, { role: b.role, text: b.text, mid: b.mid }); if (b.files) o.files = b.files.map((f) => f.name);
      if (b.from) o.from = b.from; if (b.child) o.child = b.child; break; // who sent it, the sub-agent it is about (D334, D345)
    case 'thought': Object.assign(o, { text: b.text, done: b.done, ms: (b.t1 || 0) - (b.t0 || 0) }); break;
    case 'tool': Object.assign(o, { id: b.id, title: b.title, tk: b.tk, status: b.status, name: b.name, label: b.label, parent: b.parent,
      subagent: b.subagent, output: b.output, exitCode: b.exitCode, headline: kit.headline(b.rec), command: tools.commandOf(b),
      plan: tools.isPlanApproval(b), files: b.files ? b.files.changes.map((c) => c.path) : null,
      children: b.children ? b.children.map(summarize) : null });
      if (b.sub) o.sub = subSum(subBlock('', b.sub, b.rawInput && typeof b.rawInput.task === 'string' ? b.rawInput.task : ''));
      break;
    case 'sub': Object.assign(o, subSum(subBlock('', b.d, ''))); break;
    case 'plan': Object.assign(o, { entries: b.entries.map((e) => e.content + ':' + e.status) }); break;
    case 'perm': Object.assign(o, { pid: b.pid, by: b.by, optionId: b.optionId, plan: tools.isPlanApproval(b.tool) }); break;
    case 'ask': Object.assign(o, { eid: b.eid, action: b.action, by: b.by, fields: tools.formFields(b.schema).map((f) => f.key) }); break;
    case 'changes': Object.assign(o, { turn: b.turn, files: b.changes.map((c) => c.path) }); break;
    case 'turn': Object.assign(o, { turn: b.turn, stopReason: b.stopReason, error: b.error || null }); break;
    case 'notice': Object.assign(o, { text: b.text, info: b.info === true }); break; // xbin's own line (the app draws it, its × where info)
  }
  return o;
}

const commands = [
  "python3 - <<'EOF'\np='backend/main.go'\ns=open(p).read()\ndef rep(old,new,count=1):\n    global s\n    s=s.replace(old,new)\nopen(p,'w').write(s)\nEOF",
  "cd /w/apps/x && node - <<EOF\nconst fs=require('fs');fs.writeFileSync('a.json','{}')\nEOF",
  "python3 - <<'PY'\nprint(1)\nPY",
  "sed -i 's/a/b/' src/x.go", "cd /w && perl -pi -e 's/x/y/' a.txt", "cat > notes.md <<'EOF'\nhi\nEOF",
  'echo hi | tee out.txt', 'echo hi > made.txt', 'rm -rf build', 'mv a.txt b.txt', 'go test ./...', "sed -n '1,5p' file.go",
  'ls -la 2>/dev/null', 'make build\nmake test', 'echo x > /dev/null', 'ls 2> err.txt', 'rm -f a b', 'mkdir -p x/y', 'mv -f a b',
  'echo hi | tee -a log.txt', "perl -i.bak -pe 's/a/b/' conf.ini", "sed -e 's/x/y/' -i file.txt", 'cat >> "my notes.md" <<EOF\nx\nEOF',
  "bash <<'SH'\nset -e\necho hi\nSH", "deno run - <<EOF\nawait Deno.writeTextFile('out.txt','x')\nEOF",
  "python3 - <<'EOF'\nopen('a.py'); open('b.py'); open('c.py'); Path('d/e.txt')\nEOF",
  "ruby <<-RB\n  File.write('x.rb', 1)\n  RB", 'cd sub && rm old.log', '  git status  ', 'echo "a > b"', "printf 'x' >> 'log file.txt'",
  'make build\r\nmake test', 'echo héllo > ünï.txt', '', 'mv a b c', 'sed -i.bak s/a/b/ f.go && echo done',
  "python3 - <<'EOF'\r\nprint(1)\r\nEOF", "node <<EOF\nconst target = 'dist/bundle.js'\nEOF", "sh -c 'echo hi' > /tmp/out",
];
const describe = commands.map((c) => ({ in: c, out: tools.describeCommand(c) }));

const toolCases = [
  [{ title: 'npm test', kind: 'execute', status: 'pending', name: 'Bash', rawInput: { command: 'npm test' } }, { status: 'in_progress', outputDelta: 'a' }, { outputDelta: 'b' }, { status: 'completed', output: 'whole', exitCode: 1 }],
  [{ kind: 'execute', title: "python3 - <<'EOF'\nopen('x.py')\nEOF", rawInput: { command: "python3 - <<'EOF'\nopen('x.py')\nEOF" } }],
  [{ kind: 'execute', title: "python3 - <<'EOF'\nopen('x.py')\nEOF", rawInput: { command: "python3 - <<'EOF'\nopen('x.py')\nEOF" } }, { label: 'Rewrite the handler' }],
  [{ kind: 'execute', title: 'ls', rawInput: { command: 'ls', description: 'List files' } }],
  [{ kind: 'execute', status: 'pending', title: 'ls -la', content: [{ type: 'content', content: { type: 'text', text: '[in /w] (List the files)' } }] }],
  [{ kind: 'execute', status: 'completed', title: 'ls -la', content: [{ type: 'content', content: { type: 'text', text: '[in /w] (List the files)' } }] }],
  [{ kind: 'read', title: 'Read src/main.go\n(lines 1-40)' }],
  [{ kind: 'execute', rawInput: { command: ['git', 'status', '--short'] } }],
  [{ kind: 'execute', rawInput: { cmd: 'ls', args: ['-l', 'x'] } }],
  [{ kind: 'execute', rawInput: { script: 'echo 1\necho 2' } }],
  [{ kind: 'other', name: 'WebSearch' }],
  [{ kind: 'other' }],
  [{ kind: 'edit', title: 'Edit main.go', content: [{ type: 'diff', path: 'main.go', oldText: 'a\nb\n', newText: 'a\nc\n' }] }],
  [{ kind: 'think', title: 'Explore', subagent: true, rawInput: { description: 'Explore the repo', prompt: 'Find main', subagent_type: 'Explore' } }],
  [{ kind: 'switch_mode', title: 'Ready to code?', rawInput: { plan: '# P' } }],
  [{ kind: 'execute', title: 'x', rawInput: { command: null, cmd: 'fallback' } }],
  [{ kind: 'execute', title: 'make build', status: 'in_progress', outputDelta: 'compiling\n' }, { output: '$ make build\ncompiling\n', outputDelta: 'done\n' }, { outputDelta: '!' }],
  // a call nothing describes (no label, no command, no title): read from its arguments, by kind
  [{ kind: 'read', name: 'Read', rawInput: { file_path: '/w/a.go', offset: 10, limit: 40 } }],
  [{ kind: 'read', name: 'Read', rawInput: { path: 'b.go', offset: 7 } }],
  [{ kind: 'read', name: 'Read', rawInput: { filePath: 'c.go', limit: '25' } }],
  [{ kind: 'read', rawInput: { file_path: null, notebook_path: 'n.ipynb', offset: 2.5, limit: 2 } }],
  [{ kind: 'read', locations: [{ path: 'from/location.go', line: 3 }] }],
  [{ kind: 'read', title: '  ', rawInput: { file_path: 7 } }],
  [{ kind: 'edit', rawInput: { abs_path: '/w/x.txt' } }, { locations: [{ path: '/other' }] }],
  [{ kind: 'edit', rawInput: 'not an object' }],
  [{ kind: 'delete', rawInput: { path: 'old.log' } }],
  [{ kind: 'move', rawInput: { source: 'a.txt', destination: 'b.txt' } }],
  [{ kind: 'move', rawInput: { from: 'a', to: 'b', path: 'p' } }],
  [{ kind: 'move', rawInput: { path: 'only.txt' } }],
  [{ kind: 'move', rawInput: { source: 0, from: '', destination: 5 } }],
  [{ kind: 'search', rawInput: { pattern: 'func \\w+\\(', path: 'internal/server' } }],
  [{ kind: 'search', rawInput: { pattern: null, query: 'where   is\n\tthe  router' } }],
  [{ kind: 'search', rawInput: { pattern: 'x'.repeat(30) + ' ' + 'y'.repeat(30), path: '' } }],
  [{ kind: 'search', rawInput: { pattern: 12, path: ['a', 'b'] } }],
  [{ kind: 'search' }],
  [{ kind: 'fetch', rawInput: { url: 'https://example.com/a?b=1' } }],
  [{ kind: 'fetch', rawInput: { query: 'xbin  docs' } }],
  [{ kind: 'fetch', name: 'WebFetch' }],
  [{ kind: 'think', rawInput: { prompt: 'no description here' } }],
  [{ kind: 'switch_mode', name: 'ExitPlanMode' }],
  [{ kind: 'execute', name: 'Bash' }],
  [{ kind: 'execute', rawInput: { command: 5 } }],
  [{ kind: 'custom_kind', name: 'A   tool\twith a long name ' + 'z'.repeat(100) }],
  [{ kind: 'custom_kind' }],
  [{ kind: 'fetch', rawInput: { url: 'h\u00a0\u2003t\ufefftp ' + '\u{1F600}'.repeat(50) } }],
];
const headlines = toolCases.map((evs, k) => {
  const t = tools.newTool('t' + k);
  for (const d of evs) tools.foldTool(t, d);
  return { events: evs, headline: kit.headline(t.rec), command: tools.commandOf(t), plan: tools.isPlanApproval(t), planText: tools.planText(t), output: t.output, raw: tools.rawText(t.rawInput) };
});

const rawTexts = [null, 'plain', { command: 'ls' }, { cmd: 'a', args: ['b'] }, { path: 'x', n: 1, deep: { a: [1, 2, true, null] } }, [1, 'two'], 42, true, { command: ['a', 'b'] }]
  .map((r) => ({ in: r, out: tools.rawText(r) }));

const other = (q) => ({ type: 'string', title: 'Other', description: 'Type your own', _meta: { _askUserQuestionCustomAnswer: { questionId: q, isCustomAnswer: true } } });
const schemas = [
  { type: 'object', properties: {
    question_0: { type: 'string', title: 'DB', description: 'Which database?', oneOf: [{ const: 'Postgres', title: 'Postgres', description: 'default' }, { const: 'SQLite', title: 'SQLite' }] },
    question_0_custom: other('question_0'),
    question_1: { type: 'array', title: 'Extras', items: { anyOf: [{ const: 'Metrics', title: 'Metrics' }, { const: 'Tracing', title: 'Tracing' }] } },
    question_1_custom: other('question_1'),
    port: { type: 'integer', title: 'Port' }, tls: { type: 'boolean', title: 'TLS' }, name: { type: 'string', title: 'Name' },
    mode: { type: 'string', enum: ['a', 'b'] },
  }, required: ['name'] },
  null,
  { type: 'object', properties: { orphan: other('nope'), n: { type: 'number' }, e: { enum: [1, 2] }, o: { oneOf: [{ title: 'Only title' }, { value: 'v', title: 'V' }] } }, required: ['orphan', 'n'] },
];
const values = [
  { question_0: 'SQLite', question_0_custom: '  ', question_1: ['Metrics'], question_1_custom: ' Admin UI ', port: '8080', tls: false, name: '' },
  {},
  { orphan: 'x', n: '3.5', e: 2, o: 'v' },
  { n: 'abc', orphan: '   ' },
];
const forms = [];
for (const s of schemas) {
  const f = tools.formFields(s);
  for (const v of values) {
    const c = tools.formContent(f, v);
    forms.push({ schema: s, values: v, fields: f, content: c, missing: tools.missingRequired(f, c) });
  }
}

const diffs = [['a\nb\nc', 'a\nc\nd'], ['', 'x'], ['x', ''], ['same', 'same'], ['a\r\nb', 'a\r\nc'], ['a\nb\n', 'a\nb'],
  [Array.from({ length: 700 }, (_, k) => 'l' + k).join('\n'), Array.from({ length: 700 }, (_, k) => 'm' + k).join('\n')],
  ['one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\nnine\nten', 'one\ntwo\nTHREE\nfour\nfive\nsix\nseven\neight\nnine\nTEN\neleven'], [null, 'new file\n']]
  .map(([o, n]) => ({ old: o, new: n, path: 'f.txt', out: tools.unifiedDiff('f.txt', o, n) }));

const ansi = ['\x1b[31mred\x1b[0m ok\x1b[2K', '\x1b]0;title\x07text', '\x1b[1;2:3mx', 'a\x1b(Bb', '\x1b[?25lhidden\x1b[?25h', 'plain', '\x1b]8;;http://x\x1b\\link\x1b]8;;\x1b\\']
  .map((s) => ({ in: s, out: tools.stripAnsi(s) }));

const cmds = [
  { name: 'review', description: 'Review the pending changes', hint: 'what to focus on' },
  { name: 'compact', description: 'Summarize the conversation' },
  { name: 'init', description: 'Write a CLAUDE.md' },
  { name: 'pr-comments', description: 'Show pull request comments' },
];
const drafts = ['/', '/Rev', '/review ', 'hi /review', '', '/c', '/comm', '/zzz', '/review tests', '/compact ', '/pr-', '/review\n', '/ré'];
const slashOut = drafts.map((d) => {
  const q = slash.slashQuery(d);
  return { draft: d, query: q, menu: q == null ? [] : slash.matchCommands(cmds, q).map((c) => c.name), hint: slash.commandHint(cmds, d) };
});

// ---- xbin's own slash commands (D316): the kit's table and rules, the Agent tab's offer and handlers ----

const C = await import(pathToFileURL(path.join(repo, 'web/chat/commands.js')));
const { matchCommands, slashQuery } = await import(pathToFileURL(path.join(repo, 'web/chat/ask.js')));
const tabCmds = await import(pathToFileURL(path.join(repo, 'web/agent-commands.js')));

// what surfaces offer ([{name, disabled?, description?, hint?}]) and what agents advertise (as xbind's status carries them)
const offers = {
  test: [{ name: 'compact' }, { name: 'clear' }, { name: 'stop', disabled: 'nothing is running' }, { name: 'model' }, { name: 'help' }],
  idle: [{ name: 'compact', disabled: 'Claude Code has no /compact' }, { name: 'clear' }, { name: 'stop', disabled: 'nothing is running' }, { name: 'model' },
    { name: 'mode' }, { name: 'effort', disabled: 'Claude Code offers no effort setting' }, { name: 'help' }],
  busy: [{ name: 'compact', disabled: 'Claude Code has no /compact' }, { name: 'clear', disabled: 'a turn is running: /stop it first' }, { name: 'stop' },
    { name: 'model' }, { name: 'mode' }, { name: 'effort', disabled: 'Claude Code offers no effort setting' }, { name: 'help' }],
  has: [{ name: 'compact' }, { name: 'clear' }, { name: 'stop' }, { name: 'model' }, { name: 'help' }],
  modelOff: [{ name: 'compact' }, { name: 'model', disabled: 'it offers no model choice' }, { name: 'help' }],
  stopOff: [{ name: 'stop', disabled: 'nothing is running' }],
  dupes: [{ name: 'help' }, { name: 'nope' }, { name: 'help', disabled: 'x' }, { name: 'NEW', disabled: 'by alias' }, { name: '/stop' }],
  words: [{ name: 'clear', description: 'Begin a fresh {thing} here', hint: 'nothing' }, { name: 'model', hint: 'which' }],
  every: C.COMMANDS.map((c) => ({ name: c.name })),
  none: [],
};
const agents = {
  none: [],
  claude: [{ name: 'compact', description: 'Clear conversation history but keep a summary' }, { name: 'init', description: 'Write a CLAUDE.md' },
    { name: 'review', description: 'Review a pull request', hint: 'pr number' }],
  fake: [{ name: 'review', description: 'Review the pending changes', hint: 'what to focus on' }, { name: 'compact', description: 'Summarize the conversation to free context' },
    { name: 'init', description: 'Write a CLAUDE.md for this project' }],
  own: [{ name: 'stop', description: 'its own stop' }, { name: 'help', description: 'its own help' }, { name: 'model', description: 'its own model' }, { name: 'compact', description: 'its own compact' }],
  opencode: [{ name: 'new', description: 'start a new session' }],
  slashCase: [{ name: '/Clear', description: 'its clear' }, { name: 'Effort' }],
  dupes: [{ name: 'init', description: 'a' }, { name: 'Init', description: 'b' }, { name: 'compact', description: 'c1' }, { name: 'COMPACT', description: 'c2' }],
  many: Array.from({ length: 14 }, (_, k) => ({ name: `cmd${k}`, description: k % 3 ? 'does a thing' : 'clears the model cache' })),
};
const pairs = [['test', 'none'], ['test', 'claude'], ['idle', 'fake'], ['idle', 'none'], ['busy', 'fake'], ['has', 'own'], ['modelOff', 'own'], ['stopOff', 'own'],
  ['test', 'opencode'], ['test', 'slashCase'], ['dupes', 'none'], ['dupes', 'dupes'], ['words', 'none'], ['every', 'many'], ['none', 'claude'], ['none', 'none'], ['idle', 'slashCase']];
const cmdDrafts = [
  '/clear', '/new', '/CLEAR', '/clear ', '/clear \n', '/clear\t', '/clear  ', '/model gpt-5.1', '/model', '/model ', '/model  gpt', '/model\tgpt', '/model gpt-5.1 ',
  '/model  gpt', '/model g x', '/model gpt', '/stop', '/help', '/compact', '/compact focus on the tests', '/review 12', '/mode yolo', '/effort high',
  '/etc/hosts is broken', '/etc/hosts', '/compactly', '/clear please', '/clear\nand then this', '/model which one is best for this?', '/model gpt 5', ' /clear', '//clear',
  '//compact', 'clear', '', '/', '/ clear', 'hi /clear', '/foo', '/learn', '/stop now', '/model\nsecond line', '/model a b', '/clear ', '/model ' + 'x'.repeat(80),
  '/model ' + 'x'.repeat(81), '/model ' + '\u{1F600}'.repeat(40), '/model ' + '\u{1F600}'.repeat(41), '/Clear', '/NEW', '/init', '/Init', '/cmd3 x', '/effort', '/clear!',
  '/model:x', '/help me', '/stop\r\n', '/resume', '/c', '/cle', '/m', '/mo', '/e', '/sum', '/cache',
];
// (the typed line and the menu while typing: over fewer pairs, every draft)
const fewer = [['test', 'claude'], ['idle', 'fake'], ['busy', 'fake'], ['has', 'own'], ['test', 'opencode'], ['dupes', 'dupes'], ['every', 'many'], ['none', 'claude']];
const menuOf = (o, a, thing = 'session') => C.commandMenu(offers[o], agents[a], { thing });
const menus = [];
for (const [o, a] of pairs) for (const thing of ['session', '']) menus.push({ offer: o, agent: a, thing, rows: C.commandMenu(offers[o], agents[a], thing ? { thing } : {}) });
const parsed = [];
for (const [o, a] of pairs) for (const d of cmdDrafts) parsed.push({ offer: o, agent: a, draft: d, out: C.commandOf(d, offers[o], agents[a]) });
const runners = [];
for (const [o, a] of pairs) for (const n of ['clear', '/clear', 'CLEAR', 'new', 'NEW', 'compact', 'stop', 'help', 'model', 'mode', 'effort', 'learn', 'retry', 'resume', 'init', 'Init', 'review', '/Clear', 'nope', '', '/']) {
  runners.push({ offer: o, agent: a, name: n, out: C.runner(n, offers[o], agents[a]) });
}
const typed = [];
for (const [o, a] of fewer) for (const d of cmdDrafts) { const r = C.typedCommand(menuOf(o, a), d); typed.push({ offer: o, agent: a, draft: d, out: r ? r.name : null }); }
const slashMenus = [];
for (const [o, a] of fewer) for (const d of cmdDrafts) { const q = slashQuery(d); slashMenus.push({ offer: o, agent: a, draft: d, out: q == null ? [] : matchCommands(menuOf(o, a), q, 12).map((r) => r.name) }); }
const choiceSets = {
  models: [{ value: 'anthropic/claude-sonnet-4-5', name: 'Claude Sonnet 4.5' }, { value: 'anthropic/claude-opus-4-5', name: 'Claude Opus 4.5' }, { value: 'openai/gpt-5.1', name: 'gpt-5.1' }],
  modes: [{ value: 'default', name: 'Default' }, { value: 'acceptEdits', name: 'Accept Edits' }, { value: 'plan', name: 'Plan Mode' }, { value: 'bypassPermissions', name: 'Bypass permissions', explicit: true }],
  twice: [{ value: 'x', name: 'Same' }, { value: 'x', name: 'Other words' }, { value: 'y', name: 'Same' }],
  fake: [{ value: 'fake-default', name: 'Fake default' }, { value: 'fake-fast', name: 'Fake fast' }],
  empty: [],
};
const pickNames = ['gpt-5.1', 'GPT_5.1', 'opus', 'claudesonnet4.5', 'claude', 'llama', '', ' ', 'accept-edits', 'plan', 'same', 'other words', 'x', 'fast', 'fake', 'FAKE DEFAULT', 'bypass', 'y', '-', 'é'];
const picks = [];
for (const [k, cs] of Object.entries(choiceSets)) for (const n of pickNames) {
  const r = C.pickName(cs, n);
  picks.push({ choices: k, name: n, out: r.pick ? { pick: r.pick.value, name: r.pick.name } : r.many ? { many: r.many.map((c) => [c.value, c.name]) } : { none: true } });
}
const helps = [];
for (const [o, a] of pairs) for (const who of ['Claude Code', '']) { const h = C.helpOf(menuOf(o, a), who ? { agentName: who } : {}); helps.push({ offer: o, agent: a, agentName: who, help: h, text: C.helpText(h) }); }
const say = {
  compacting: C.SAY.compacting, compactQueued: C.SAY.compactQueued, stopping: C.SAY.stopping, nothingRuns: C.SAY.nothingRuns, files: C.SAY.files,
  offline: C.SAY.offline, escape: C.SAY.escape, title: C.SAY.title,
  noCompact: ['OpenCode', ''].map((n) => [n, C.SAY.noCompact(n)]),
  pickerOpen: ['model', 'mode', 'effort'].map((w) => [w, C.SAY.pickerOpen(w)]),
  noSuch: [['model', 'llama'], ['mode', 'x y']].map(([w, n]) => [w, n, C.SAY.noSuch(w, n)]),
  several: [['model', 'claude', ['A', 'B']], ['mode', 'a', ['1', '2', '3', '4', '5']], ['effort', 'h', ['1', '2', '3', '4']]].map(([w, n, l]) => [w, n, l, C.SAY.several(w, n, l)]),
  picked: [['model', 'Claude Opus 4.5'], ['mode', 'Plan Mode'], ['effort', 'high']].map(([w, n]) => [w, n, C.SAY.picked(w, n)]),
};
const xbinCommands = { table: C.COMMANDS, say, offers, agents, menus, parsed, runners, typed, slashMenus, choiceSets, picks, helps };

// the Agent tab (web/agent-commands.js) over stand-ins of <bx-agent>: what it offers, and what each command comes to
globalThis.CSS ??= { escape: (s) => String(s) };
const optModel = { id: 'model', name: 'Model', category: 'model', type: 'select', currentValue: 'fake-default', options: [{ value: 'fake-default', name: 'Fake default' }, { value: 'fake-fast', name: 'Fake fast' }] };
const optEffort = { id: 'reasoning_effort', name: 'Reasoning effort', category: '', type: 'select', currentValue: 'medium', options: [{ value: 'low', name: 'Low' }, { value: 'medium', name: 'Medium' }, { value: 'high', name: 'High' }] };
const optThought = { id: 'tl', name: 'Level', category: 'thought_level', type: 'select', currentValue: 'a', options: [{ value: 'a', name: 'A' }, { value: 'b', name: 'B' }] };
const optMode = { id: 'approval', name: 'Mode', category: '', type: 'select', currentValue: 'ask', options: [{ value: 'ask', name: 'Ask' }, { value: 'auto', name: 'Auto' }] };
const optEmpty = { id: 'model', name: 'Model', category: 'model', type: 'select', currentValue: '', options: [] };
const optText = { id: 'effort', name: 'Effort', category: '', type: 'text', currentValue: 'x', options: [{ value: 'x', name: 'X' }] };
const modesFake = [{ id: 'ask', name: 'Ask before acting' }, { id: 'auto', name: 'Auto' }, { id: 'yolo', name: 'Yolo', explicit: true }];
const tabFacts = {
  idle: { name: 'Fake agent', provider: 'fake', status: 'idle', options: [optModel], modes: modesFake },
  running: { name: 'Fake agent', provider: 'fake', status: 'running', options: [optModel], modes: modesFake },
  waiting: { name: 'Claude Code', provider: 'claude', status: 'waiting_permission', options: [optModel, optEffort], modes: [] },
  cancelling: { name: 'Codex', provider: 'codex', status: 'cancelling', options: [optThought, optMode], modes: modesFake },
  starting: { name: 'OpenCode', provider: 'opencode', status: '', options: [], modes: [] },
  noSession: { name: 'OpenCode', provider: 'opencode', session: '', status: '', options: [], modes: [] },
  restarting: { name: 'Gemini CLI', provider: 'gemini', restarting: true, status: 'idle', options: [optModel], modes: modesFake },
  ended: { name: 'Fake agent', provider: 'fake', ended: true, status: 'exited', options: [optModel], modes: modesFake },
  history: { name: 'Fake agent', provider: 'fake', history: 'h1', status: 'idle', options: [optModel], modes: modesFake },
  bare: { name: '', provider: '', status: 'idle', options: [optEmpty, optText], modes: [] },
  modeOpt: { name: 'Codex', provider: 'codex', status: 'error', options: [optMode, optThought], modes: modesFake },
};
const tabOf = (f, o = {}) => {
  const calls = { says: [], picker: null, confirm: null, set: null, event: null, stopped: false };
  const a = {
    _calls: calls, history: f.history || '', ended: !!f.ended, session: f.session ?? 's1', restarting: !!f.restarting, provider: f.provider, _tx: { meta: {} },
    _provName: () => f.name || f.provider || 'the agent',
    _status() { return f.status || (this.session ? 'starting' : 'new'); },
    _options: () => f.options, _modes: () => f.modes, _error: o.error || '',
    renderRoot: { querySelector: (sel) => { calls.picker = /data-picker="([^"]*)"/.exec(sel)?.[1] ?? null; return { focus() {}, showPicker() {} }; } },
    chatCtx: { confirm: async (text) => { calls.confirm = text; return o.confirm ?? true; } },
    _setOption: async (id, value) => { calls.set = [id, value]; return o.setOk ?? true; },
    dispatchEvent: (ev) => { calls.event = { ...ev.detail }; ev.preventDefault(); return false; },
  };
  return { a, calls };
};
const factsOut = (f) => ({ providerName: f.name || f.provider || 'the agent', provider: f.provider, session: (f.session ?? 's1') !== '', restarting: !!f.restarting,
  status: f.status, history: !!f.history, ended: !!f.ended, options: f.options, modes: f.modes });
const tabOffers = Object.entries(tabFacts).map(([k, f]) => ({ facts: k, out: tabCmds.xbinOffer(tabOf(f).a) }));
const tabRuns = [];
for (const [k, f] of Object.entries(tabFacts)) {
  for (const [name, args] of [['clear', ''], ['stop', ''], ['model', ''], ['model', 'fast'], ['model', 'fake'], ['model', 'llama'], ['mode', ''], ['mode', 'yolo'], ['mode', 'a'],
    ['mode', 'auto'], ['effort', ''], ['effort', 'high'], ['effort', 'b'], ['effort', 'zzz'], ['compact', ''], ['help', '']]) {
    const { a, calls } = tabOf(f);
    await tabCmds.runXbin(a, { name, args, alias: '', say: (text, tone) => calls.says.push([text, tone || '']) });
    tabRuns.push({ facts: k, name, args, out: calls });
  }
}
const agentTab = { facts: Object.fromEntries(Object.entries(tabFacts).map(([k, f]) => [k, factsOut(f)])), offers: tabOffers, runs: tabRuns };

// the status digest the Agent tab's ended state reads (web/agent-fold.js newStatus/foldStatus, a page's seed): the
// status, its sticky detail, and `why` — xbind's sentence for a start whose coding agent ended before it answered
// (D329), on its last status and on the tail page's state — over sequences of status events
const WHY = "the coding agent's process exited with status 1 before it answered xbin; what it wrote: Error: Config file at /home/agent/.config/opencode/opencode.json is not valid JSON(C): … | Unexpected token } at line 4";
const st = (data, seq) => ({ seq, ts: seq * 100, type: 'status', data });
const statusCases = [
  { name: 'a start that fails, nobody sending', events: [st({ status: 'starting' }, 1), st({ status: 'exited', detail: 'initialize: io: read/write on closed pipe' }, 2), st({ status: 'exited', why: WHY }, 3)] },
  { name: 'why with the final status', events: [st({ status: 'starting' }, 1), st({ status: 'exited', why: WHY, detail: 'the agent process ended' }, 2)] },
  { name: 'kept by a later status without one', events: [st({ status: 'exited', why: WHY }, 1), st({ status: 'exited' }, 2)] },
  { name: 'an empty why is none', events: [st({ status: 'idle', currentMode: 'default' }, 1), st({ status: 'exited', why: '' }, 2)] },
  { name: 'a normal end says no why', events: [st({ status: 'idle', currentMode: 'plan' }, 1), st({ status: 'running' }, 2), st({ status: 'idle' }, 3), st({ status: 'exited' }, 4)] },
  { name: 'the page state carries it', seed: { status: { status: 'exited', why: WHY, detail: 'initialize: io: read/write on closed pipe' }, turn: 0 }, events: [] },
  { name: 'the page state, then the log', seed: { status: { status: 'starting' } }, events: [st({ status: 'exited', why: WHY }, 5)] },
  // a detail goes with the status it came with: a failed turn's error is not the next turn's
  { name: 'a failed turn, then a turn that runs', events: [st({ status: 'idle' }, 1), st({ status: 'running' }, 2), st({ status: 'error', detail: "rpc -32603: Internal error: this demo's request budget (300) is used up" }, 3), st({ status: 'running' }, 4)] },
  { name: 'a failed turn, a partial update of the same status', events: [st({ status: 'error', detail: 'rpc -32603: Internal error' }, 1), st({ status: 'error', commands: [] }, 2)] },
  { name: 'a failed turn, the next one, then the end', events: [st({ status: 'error', detail: 'rpc -32603: Internal error' }, 1), st({ status: 'running' }, 2), st({ status: 'idle' }, 3), st({ status: 'exited' }, 4)] },
  { name: 'a failed turn seeded by the page, then running', seed: { status: { status: 'error', detail: 'rpc -32603: Internal error' } }, events: [st({ status: 'running' }, 7)] },
];
const statuses = statusCases.map((c) => {
  const f = new Fold();
  f.seed(c.seed || null);
  for (const e of c.events) f.push(e);
  return { ...c, out: { status: f.st.status, detail: f.st.detail, why: f.st.why, currentMode: f.st.currentMode } };
});

const transcripts = {};
for (const f of fs.readdirSync(fixDir).filter((f) => f.endsWith('.json') && f !== 'js-parity.json')) {
  const d = JSON.parse(fs.readFileSync(path.join(fixDir, f), 'utf8'));
  if (!d.events) continue;
  transcripts[d.name] = blocksOf(d.events).map(summarize);
}

// The line above a transcript's oldest page, by the page's truncatedBy (D371; web/agent-top.js KEPT_WORDS), and the
// gap row the kit draws where events are missing inside the log (web/chat/views.js gapView). Both modules draw with
// lit, which needs a DOM: their words are read from the source.
const keptSrc = fs.readFileSync(path.join(repo, 'web/agent-top.js'), 'utf8');
const keptLit = keptSrc.match(/export const KEPT_WORDS = Object\.freeze\((\{[\s\S]*?\})\);/);
if (!keptLit) throw new Error('web/agent-top.js: KEPT_WORDS not found');
const gapLit = fs.readFileSync(path.join(repo, 'web/chat/views.js'), 'utf8').match(/export const gapView = \(\) => html`<div class="bxc-gap">([^<`]*)<\/div>`;/);
if (!gapLit) throw new Error('web/chat/views.js: gapView not found');
const keptWords = { ...new Function(`return (${keptLit[1]});`)(), gap: gapLit[1] };

fs.writeFileSync(path.join(fixDir, 'js-parity.json'), JSON.stringify({ about: 'outputs of the web modules over a corpus (generated by the parity script; native/tools/agent-parity.mjs)', describe, headlines, rawTexts, forms, diffs, ansi, slash: { commands: cmds, cases: slashOut }, commands: xbinCommands, agentTab, statuses, transcripts, keptWords }, null, 1) + '\n');
console.log('ok', Object.keys(transcripts));
