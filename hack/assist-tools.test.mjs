// hack/assist-tools.test.mjs — the editor assistant's tools (D287), run by
// `make js-test`: web/assist/tools.js over a fake host — list_files (dir,
// match, the cap), read_file (numbered lines, a range, the caps, binary,
// absent, a pending proposal), edit_file (exactly one match in the
// proposed text; no match, several, line numbers, whitespace — each error
// saying what to do; CRLF kept; edits of one file building on each other;
// a rejected proposal not brought back; the writable paths; the editor's
// refusal, at once or through `staged` however late), create_file, the
// read-only set, and bad arguments: a tool never throws.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { makeTools, TOOL_DEFS, READ_DEFS, TOOL_LIMITS, cleanPath, writeProblem, numbered, callLabel } from '../web/assist/tools.js';
import { fakeHost } from './assist-fake.mjs';

const GO = 'package main\n\nimport "fmt"\n\nfunc main() {\n\tfmt.Println("Hello")\n\tfmt.Println("Hello")\n}\n';

test('the tools as sent: four functions with plain JSON Schema parameters', () => {
  assert.deepEqual(TOOL_DEFS.map((t) => t.function.name), ['list_files', 'read_file', 'edit_file', 'create_file']);
  for (const t of TOOL_DEFS) {
    assert.equal(t.type, 'function');
    assert.equal(t.function.parameters.type, 'object');
    assert.ok(t.function.description.length > 20);
    assert.ok(!JSON.stringify(t).includes('additionalProperties'), 'nothing a strict server may refuse');
  }
  assert.deepEqual(TOOL_DEFS[2].function.parameters.required, ['path', 'old_text', 'new_text']);
  assert.ok(!('required' in TOOL_DEFS[0].function.parameters), 'no empty required list');
});

test('list_files: sorted, sizes, dir and match, the cap said', async () => {
  const files = { 'b.go': 'x', 'a/x.go': 'yy', 'a/y.md': 'z', 'README.md': '' };
  const t = makeTools(fakeHost(files));
  let r = await t.run('list_files', '{}');
  assert.equal(r.ok, true);
  assert.equal(r.content.split('\n')[0], '4 files:');
  assert.deepEqual(r.content.split('\n').slice(1).map((l) => l.split('  ')[0]), ['README.md', 'a/x.go', 'a/y.md', 'b.go']);
  r = await t.run('list_files', { dir: 'a/' });
  assert.match(r.content, /^2 files under a\/:/);
  r = await t.run('list_files', { match: 'MD' });
  assert.match(r.content, /^2 files matching "MD":/);
  const many = {};
  for (let i = 0; i < 400; i++) many[`f${String(i).padStart(3, '0')}.txt`] = '';
  r = await makeTools(fakeHost(many)).run('list_files', '');
  assert.match(r.content.split('\n')[0], /400 files \(the first 300 shown: narrow with dir or match\):/);
  assert.equal(r.content.split('\n').length, 1 + TOOL_LIMITS.listMax);
});

test('read_file: numbered lines framed as a file, a range, what is left said, binary and absent', async () => {
  const lines = Array.from({ length: 1000 }, (_, i) => `line ${i + 1}`).join('\n') + '\n';
  const t = makeTools(fakeHost({ 'main.go': GO, 'big.txt': lines, 'img.png': '' }, { binary: ['img.png'] }));
  let r = await t.run('read_file', { path: './main.go' });
  assert.equal(r.ok, true);
  assert.equal(r.label, 'Read main.go');
  assert.equal(r.content.split('\n')[0], '<file path="main.go" lines="1-8">');
  assert.equal(r.content.split('\n')[6], '   6\t\tfmt.Println("Hello")');
  assert.ok(r.content.endsWith('</file>'));
  r = await t.run('read_file', { path: 'big.txt' });
  assert.match(r.content, /^<file path="big.txt" lines="1-400 of 1000">/);
  assert.match(r.content, /\(Lines 401–1000 not shown: read_file with start_line=401\.\)$/);
  r = await t.run('read_file', { path: 'big.txt', start_line: 990, end_line: 2000 });
  assert.match(r.content, /^<file path="big.txt" lines="990-1000 of 1000">\n 990\tline 990/);
  assert.equal(r.label, 'Read big.txt:990–1000');
  r = await t.run('read_file', { path: 'img.png' });
  assert.equal(r.ok, false);
  assert.match(r.content, /^Error: img.png is a binary file \(2.0 KB\)/);
  r = await t.run('read_file', { path: 'nope.go' });
  assert.match(r.content, /^Error: nope.go does not exist\. list_files shows/);
  r = await t.run('read_file', { path: '../etc/passwd' });
  assert.match(r.content, /^Error: "..\/etc\/passwd" is not a path in this tile/);
});

test('read_file: at most readChars characters; a single huge line is cut, not refused', async () => {
  const wide = Array.from({ length: 100 }, () => 'x'.repeat(1000)).join('\n');
  const t = makeTools(fakeHost({ 'w.txt': wide, 'min.js': 'y'.repeat(100000) }));
  let r = await t.run('read_file', { path: 'w.txt' });
  assert.match(r.content, /lines="1-23 of 100"/);
  assert.match(r.content, /Lines 24–100 not shown/);
  r = await t.run('read_file', { path: 'min.js' });
  assert.match(r.content, /\[line cut\]/);
  assert.ok(r.content.length < TOOL_LIMITS.readChars + 200);
});

test('edit_file: exactly one match → the whole new text proposed, the changed lines shown back numbered', async () => {
  const host = fakeHost({ 'main.go': GO });
  const t = makeTools(host);
  const r = await t.run('edit_file', JSON.stringify({ path: 'main.go', old_text: 'import "fmt"', new_text: 'import (\n\t"fmt"\n\t"os"\n)' }));
  assert.equal(r.ok, true, r.content);
  assert.equal(host.proposals.length, 1);
  assert.equal(host.proposals[0].text, GO.replace('import "fmt"', 'import (\n\t"fmt"\n\t"os"\n)'));
  assert.equal(host.proposals[0].label, 'Assistant');
  assert.equal(r.outcome.text, '+4 −1');
  assert.match(r.content, /^Proposed an edit to main\.go \(\+4 −1\)\. The person reviews it in the editor: it is not saved until they accept it\./);
  // two lines either side of the new text: 1–2, the four new lines 3–6, then 7–8
  assert.match(r.content, /Lines 1–8 now read:\n<file path="main.go" lines="1-8">\n {3}1\tpackage main\n {3}2\t\n {3}3\timport \(\n {3}4\t\t"fmt"\n {3}5\t\t"os"\n {3}6\t\)\n {3}7\t\n {3}8\tfunc main\(\) \{\n<\/file>$/);
  assert.equal(r.proposal.path, 'main.go');
  assert.equal(r.proposal.created, false);
  assert.equal(r.diff.oldText, GO);
});

test('edit_file: errors that say what to do next — none, several, line numbers, whitespace, empty, same, absent', async () => {
  const t = makeTools(fakeHost({ 'main.go': GO }));
  const e = async (a) => (await t.run('edit_file', a)).content;
  assert.match(await e({ path: 'main.go', old_text: 'fmt.Println("Hello")', new_text: 'x' }), /old_text matches 2 places in main\.go \(lines 6, 7\)\. Add some of the lines around/);
  assert.match(await e({ path: 'main.go', old_text: 'func Main()', new_text: 'x' }), /old_text was not found in main\.go\. Read the file again with read_file and copy the lines exactly/);
  assert.match(await e({ path: 'main.go', old_text: '   5\tfunc main() {', new_text: 'x' }), /carries read_file's line numbers\. Leave the numbers/);
  assert.match(await e({ path: 'main.go', old_text: 'func main() {\n    fmt.Println("Hello")\n    fmt.Println("Hello")', new_text: 'x' }), /differs only in spaces or indentation starts at line 5/);
  assert.match(await e({ path: 'main.go', old_text: '', new_text: 'x' }), /old_text is empty/);
  assert.match(await e({ path: 'main.go', old_text: 'main', new_text: 'main' }), /the same: nothing would change/);
  assert.match(await e({ path: 'other.go', old_text: 'a', new_text: 'b' }), /other\.go does not exist\. To make a new file, use create_file/);
  assert.match(await e({ path: 'main.go', old_text: 1, new_text: 'b' }), /must both be strings/);
});

test('edit_file: several edits of one file build on each other, whether or not the host shows the pending one yet', async () => {
  for (const lagging of [false, true]) {
    const host = fakeHost({ 'main.go': GO }, { lagging });
    const t = makeTools(host);
    assert.equal((await t.run('edit_file', { path: 'main.go', old_text: 'func main() {\n\tfmt.Println("Hello")', new_text: 'func main() {\n\tfmt.Println("Hi")' })).ok, true);
    const r2 = await t.run('edit_file', { path: 'main.go', old_text: 'fmt.Println("Hello")', new_text: 'fmt.Println("Bye")' });
    assert.equal(r2.ok, true, `lagging=${lagging}: ${r2.content}`);
    assert.equal(host.proposals[1].text, GO.replace('"Hello"', '"Hi"').replace('"Hello"', '"Bye"'));
    assert.equal(r2.proposal.add, 2, 'the pending change counted from the file before the first edit');
    // read_file sees the pending text and says so
    const r = await t.run('read_file', { path: 'main.go' });
    assert.match(r.content, /"Bye"/);
    assert.match(r.content, /includes changes you proposed that the person has not accepted yet/);
  }
});

test('edit_file: a proposal the person rejected is not brought back by the next edit', async () => {
  const host = fakeHost({ 'main.go': GO }, { lagging: true });
  const t = makeTools(host);
  const r1 = await t.run('edit_file', { path: 'main.go', old_text: 'package main', new_text: 'package app' });
  host.decide('main.go', 'none');
  assert.deepEqual(await r1.proposal.decided, { accepted: 'none' });
  await t.run('edit_file', { path: 'main.go', old_text: 'import "fmt"', new_text: 'import "os"' });
  assert.equal(host.proposals[1].text, GO.replace('import "fmt"', 'import "os"'), 'built on the file, without the rejected edit');
  const r3 = await t.run('read_file', { path: 'main.go' });
  assert.doesNotMatch(r3.content, /package app/);
});

test('edit_file: a CRLF file keeps its line ends when old_text comes with LF', async () => {
  const crlf = 'a\r\nb\r\nc\r\n';
  const host = fakeHost({ 'w.txt': crlf });
  const r = await makeTools(host).run('edit_file', { path: 'w.txt', old_text: 'a\nb', new_text: 'a\nB\nb2' });
  assert.equal(r.ok, true, r.content);
  assert.equal(host.proposals[0].text, 'a\r\nB\r\nb2\r\nc\r\n');
});

test('create_file: a new file proposed whole; an existing one refused toward edit_file', async () => {
  const host = fakeHost({ 'main.go': GO });
  const t = makeTools(host);
  const r = await t.run('create_file', { path: 'pkg/util.go', content: 'package pkg\n\nfunc A() {}\n' });
  assert.equal(r.ok, true, r.content);
  assert.equal(r.proposal.created, true);
  assert.equal(r.outcome.text, '+3');
  assert.deepEqual(host.proposals[0], { path: 'pkg/util.go', text: 'package pkg\n\nfunc A() {}\n', label: 'Assistant' });
  assert.match(r.content, /Proposed a new file pkg\/util\.go \(3 lines\)/);
  const again = await t.run('create_file', { path: 'main.go', content: 'x' });
  assert.match(again.content, /main\.go already exists\. Read it with read_file and change it with edit_file\./);
  // a new file still waiting is the file the next edit works on
  const e = await t.run('edit_file', { path: 'pkg/util.go', old_text: 'func A() {}', new_text: 'func A() int { return 1 }' });
  assert.equal(e.ok, true, e.content);
  assert.equal(host.proposals[1].text, 'package pkg\n\nfunc A() int { return 1 }\n');
});

test('the editor refusing a proposal is the tool’s error, not a throw', async () => {
  const t = makeTools(fakeHost({ 'main.go': GO }, { refuse: true }));
  const r = await t.run('edit_file', { path: 'main.go', old_text: 'package main', new_text: 'package x' });
  assert.equal(r.ok, false);
  assert.match(r.content, /the editor did not take the change: this file is read-only for you/);
  const rejecting = fakeHost({ 'main.go': GO });
  rejecting.propose = () => Promise.reject(new Error('not writable'));
  const r2 = await makeTools(rejecting).run('create_file', { path: 'n.go', content: 'x' });
  assert.match(r2.content, /the editor did not take the new file: not writable/);
});

test('the editor\'s buffers say a refusal through `staged`, however late: the tool\'s error; staged taken, the proposal waits', async () => {
  const late = fakeHost({ 'main.go': GO });
  late.propose = () => {
    const p = new Promise(() => {});
    p.staged = new Promise((_, reject) => setTimeout(() => reject(new Error('main.go is read-only for you: changing this tile\'s files needs terminal level on the tile')), 30));
    return p;
  };
  const r = await makeTools(late).run('edit_file', { path: 'main.go', old_text: 'package main', new_text: 'package x' });
  assert.equal(r.ok, false);
  assert.match(r.content, /^Error: the editor did not take the change: main\.go is read-only for you: changing this tile's files needs terminal level on the tile/);
  let decide;
  const taken = fakeHost({ 'main.go': GO });
  taken.propose = () => {
    const p = new Promise((res) => { decide = res; });
    p.staged = new Promise((res) => setTimeout(res, 30));
    return p;
  };
  const t = makeTools(taken);
  const ok = await t.run('edit_file', { path: 'main.go', old_text: 'package main', new_text: 'package x' });
  assert.equal(ok.ok, true, ok.content);
  decide({ accepted: 'all' });
  assert.deepEqual(await ok.proposal.decided, { accepted: 'all' });
  assert.deepEqual(READ_DEFS.map((d) => d.function.name), ['list_files', 'read_file'], 'a reader is offered the reading tools only');
  assert.equal(t.readDefs, READ_DEFS);
});

test('the editor replacing a waiting proposal with the next: the next is measured from the text before both', async () => {
  // as code-buffers.js does: the next proposal of a file resolves the waiting one {replaced} at once
  const files = { 'main.go': 'a\nb\nc\nd\ne\n' };
  const host = fakeHost(files);
  let waiting = null;
  host.propose = (p, text) => {
    if (waiting) waiting({ accepted: 'none', replaced: true });
    const d = new Promise((res) => { waiting = res; });
    d.staged = Promise.resolve();
    host.shown = text;
    return d;
  };
  host.read = async (p, o = {}) => ({ content: o.proposed && host.shown ? host.shown : files[p], rev: 'r' });
  const t = makeTools(host);
  const one = await t.run('edit_file', { path: 'main.go', old_text: 'a\n', new_text: 'A\n' });
  const two = await t.run('edit_file', { path: 'main.go', old_text: 'e\n', new_text: 'E\n' });
  assert.deepEqual([one.proposal.add, one.proposal.del], [1, 1]);
  assert.deepEqual([two.proposal.add, two.proposal.del], [2, 2], 'both changes, from the file before the first');
  assert.equal(host.shown, 'A\nb\nc\nd\nE\n');
});

test('writable paths: never under .git, .xbin, node_modules or a data directory; no ..', () => {
  assert.equal(writeProblem('src/a.go'), '');
  assert.match(writeProblem('.git/config'), /under \.git\//);
  assert.match(writeProblem('web/node_modules/x/index.js'), /under node_modules\//);
  assert.match(writeProblem('data/db.json'), /under data\//);
  assert.match(writeProblem('a/../b'), /not a path in this tile/);
  assert.equal(writeProblem('.gitignore'), '', 'a file named like one is fine');
  assert.equal(cleanPath('./a//b.go'), 'a/b.go');
  assert.equal(cleanPath('/etc/x'), '');
  assert.equal(cleanPath('a\\b'), '');
});

test('bad calls: an unknown tool, arguments that are not JSON or not an object — results, never throws', async () => {
  const t = makeTools(fakeHost({}));
  assert.match((await t.run('run_shell', '{}')).content, /there is no tool named "run_shell"\. The tools are list_files, read_file, edit_file, create_file\./);
  assert.match((await t.run('read_file', '{"path": ')).content, /the arguments are not valid JSON .*Send them again as one JSON object/);
  assert.match((await t.run('read_file', '[1]')).content, /must be one JSON object/);
  const broken = makeTools({ list: () => { throw new Error('boom'); }, read: async () => { throw new Error('disk'); } });
  assert.match((await broken.run('list_files', '{}')).content, /the file list could not be read: boom/);
  assert.match((await broken.run('read_file', { path: 'a' })).content, /a could not be read: disk/);
});

test('callLabel and numbered', () => {
  assert.equal(callLabel('read_file', '{"path":"a/b.go"}'), 'Read a/b.go');
  assert.equal(callLabel('edit_file', '{"path":'), 'Edit a file');
  assert.equal(callLabel('create_file', { path: 'x.md' }), 'Create x.md');
  assert.equal(callLabel('list_files', { dir: 'src' }), 'List files under src/');
  assert.equal(numbered(['a', 'b'], 9), '   9\ta\n  10\tb');
});
