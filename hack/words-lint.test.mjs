// The words guard (hack/words-lint.mjs, D414): what it finds, what it lets
// be, and that the agents' web files and their allow list hold now — and
// that every page of the docs a tip or a link names is there, anchor and all.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync, existsSync } from 'node:fs';
import { allowLine, findings, lint, literals, pieces, readAllow, RULE, TIP_WORDS } from './words-lint.mjs';

const ROOT = new URL('..', import.meta.url).pathname;
const of = (src) => findings('web/agent-x.js', src).map((f) => [f.line, f.check, f.words]);

test('a sentence that explains is found, wherever it is written', () => {
  const S = 'The older turns are folded into a summary your agent works from, so it stays small';
  assert.deepEqual(of(`export const A = { line: '${S}' };`), [[1, 'long', 16]]);
  assert.deepEqual(of(`const a = 'The older turns are folded into a summary' +\n  ' your agent works from, so it stays small';`), [[1, 'long', 16]], 'a string in two halves');
  assert.deepEqual(of(`const v = html\`<div>\n  <p>The older turns are folded into <b>a summary</b> your agent works from, so it stays small</p></div>\`;`), [[2, 'long', 16]], 'the text of a template, through its inline tags');
  assert.deepEqual(of(`const v = html\`<p>\${on ? '${S}' : ''}</p>\`;`), [[1, 'long', 16]], 'a string inside a template');
  assert.deepEqual(of(`const f = (n) => \`\${n} of the older turns were folded into the summary your agent works from\`;`), [[1, 'long', 14]], 'a value put in is a word');
  assert.deepEqual(of(`const s = 'It is kept until you delete it yourself.';`), [], 'eight words with a full stop');
  assert.deepEqual(of(`const s = 'It is kept until you delete it all yourself.';`), [[1, 'long', 9]], 'nine: a sentence');
  assert.deepEqual(of(`const s = 'nine words that end in no stop are fine';`), []);
  assert.deepEqual(of(`const v = html\`<input placeholder="Say everything a session with no memory of this would need to be told first">\`;`).length, 1, 'a placeholder is read too');
});

test('what nobody reads is let be: comments, styles, names for a screen reader, code', () => {
  const S = 'The older turns are folded into a summary your agent works from, so it stays small';
  for (const src of [`// ${S}`, `/* ${S} */`, `const c = css\`.a::after { content: "${S}" }\`;`, `const v = html\`<b aria-label=\${'${S}'}>x</b>\`;`, `const v = html\`<b aria-label="${S}">x</b>\`;`,
    `const v = html\`<div><span>one</span><span>two</span><i>\${a}\${b}\${c}\${d}\${e}\${f}\${g}\${h}\${i}\${j}\${k}\${l}\${m}\${n}</i></div>\`;`, `const st = 'grid-template-columns: minmax(0, 1fr) minmax(0, 1.3fr); column-gap: 32px; row-gap: 8px; align-items: start; padding: 12px 0;';`]) assert.deepEqual(of(src), [], src);
});

test('a tip may explain, in two short sentences; a title= is no tip', () => {
  const two = 'Your agent then works from a summary of the older turns. It happens when you next open the conversation.';
  for (const src of [`const v = html\`<b data-tip="${two}">x</b>\`;`, `const v = html\`<b data-tip=\${on ? '${two}' : nothing}>x</b>\`;`, `export const IDLE = { title: 'x', tip: '${two}' };`, `export const DID_TIP = '${two}';`,
    `const w = {\n  tip: a ? 'one, or two'\n    : b ? '${two}' : '',\n};`]) assert.deepEqual(of(src), [], src);
  assert.deepEqual(of(`export const IDLE = { tip: '${two} And a third sentence here.' };`).map((x) => x[1]), ['tip'], 'three sentences are a page of the docs');
  assert.deepEqual(of(`const X_TIP = '${'word '.repeat(TIP_WORDS + 1).trim()}';`).map((x) => x[1]), ['tip']);
  assert.deepEqual(of('const v = html`<b title="what it is">x</b><b title=${y}>z</b>`;').map((x) => x[1]), ['title', 'title']);
});

test('what is a tip by where it stands: in a TIPS = {…}, by a name the file declares; and what follows a tip on its line is not one', () => {
  const two = 'Your agent then works from a summary of the older turns. It happens when you next open the conversation.';
  assert.deepEqual(of(`export const TIPS = {\n  a: '${two}',\n  b: { c: '${two}' },\n};`), []);
  assert.deepEqual(of(`export const HEAD_TIPS = Object.freeze({ a: '${two}' });\nconst b = '${two}';`), [[2, 'long', 19]], 'to its closing brace');
  assert.deepEqual(of(`const F = [{ hint: '${two}' }];`), [[1, 'long', 19]], 'a hint may be drawn in the open');
  assert.deepEqual(of(`// tips: hint, n()\nconst F = [{ hint: '${two}' }, n('a', 1, '${two}')];\nconst s = say('${two}');`), [[3, 'long', 19]]);
  assert.deepEqual(of(`const v = html\`<b data-tip=\${tip('a')} @click=\${() => confirm('${two}')}>x</b>\`;`), [[1, 'long', 19]]);
});

test('a template of markup is read as markup, with or without html`` before it', () => {
  const S = 'The older turns are folded into a summary your agent works from, so it stays small';
  assert.deepEqual(of('const h = `<div class="a" style="--d:${1}"><span class="b">${a}</span><span class="c">${b}</span><i class="d">${c}</i></div>`;'), []);
  assert.deepEqual(of(`const h = \`<div class="a"><p>${S}</p></div>\`;`), [[1, 'long', 16]]);
  assert.deepEqual(of(`const h = \`Say what you want to know of it, or type /why <name> and nothing else at all \${x}\`;`), [[1, 'long', 18]], 'a <name> is no markup');
});

test('the lexer: regexes, nested templates and escapes do not derail it', () => {
  const src = "const r = /['\"`]/.test(x) ? `a ${b ? `in ${c}` : 'no'} z` : 'it\\'s';";
  assert.deepEqual(literals(src).map((l) => l.text), ['a \u0001 z', 'in \u0001', 'no', "it's"]);
  assert.deepEqual(pieces('<p>one <b>two</b></p><i data-tip="t">x</i>').map((p) => [p.text.trim(), p.attr]), [['one two', ''], ['t', 'data-tip'], ['x', '']]);
});

test('the allow list: a line is a file, why, and the string or its start; the failure prints it and names the rule', () => {
  const [f] = findings('web/agent-x.js', "const s = 'Whoever can change this tile could then use your sign-in, and read and change your home.';");
  const line = allowLine(f, 'approval');
  assert.equal(line, 'web/agent-x.js  approval  Whoever can change this tile could then use your sign-in, [...]');
  assert.deepEqual(readAllow(`# why\n\n${line}\n`).map((x) => [x.file, x.why]), [['web/agent-x.js', 'approval']]);
  assert.throws(() => readAllow('web/agent-x.js  because  Whoever can'), /why is one of approval, error, loss, state, data/);
  assert.match(RULE, /at most 12 words, 8 with a full stop/);
  assert.match(RULE, /data-tip=/);
  assert.match(RULE, /hack\/words-allow\.txt/);
});

test('nothing explains in the open in the agents\' web files now, and the allow list holds nothing spare', () => {
  const { found, unused } = lint({ allow: readAllow(readFileSync(`${ROOT}hack/words-allow.txt`, 'utf8')) });
  assert.deepEqual(found.map((f) => `${f.file}:${f.line}: ${f.text}`), [], RULE);
  assert.deepEqual(unused.map((r) => `hack/words-allow.txt:${r.line}: ${r.start}`), [], 'take these lines out');
});

// the docs viewer's anchors (internal/server/static.go docViewerHTML, docsapi.go slugOf)
const slug = (h) => [...h.toLowerCase()].map((c) => (/[\p{L}\p{Nd}]/u.test(c) ? c : /[ _-]/.test(c) ? '-' : '')).join('').replace(/^-+|-+$/g, '');
const anchors = (md) => new Set(md.replace(/^```[\s\S]*?^```/gm, '').split('\n').filter((l) => /^#{1,6} /.test(l)).map((l) => slug(l.replace(/^#+ /, '').replace(/\[([^\]]*)\]\([^)]*\)/g, '$1'))));

test('every page of the docs the agents\' pages name is there, and its anchor', () => {
  const files = [];
  const walk = (d) => { for (const e of readdirSync(ROOT + d, { withFileTypes: true })) { const p = `${d}/${e.name}`; if (e.isDirectory()) { if (!/^(vendor|test|_backend|node_modules)$/.test(e.name)) walk(p); } else if (/\.m?js$/.test(e.name)) files.push(p); } };
  walk('web'); walk('builtin-templates/agent');
  const bad = [], seen = new Map();
  for (const f of files) {
    // (…and `${DOC}#anchor` with the page in a constant of the file)
    const src = readFileSync(ROOT + f, 'utf8').replace(/\$\{(\w+)\}#/g, (m, name, at, all) => { const c = new RegExp(`const ${name} = '(/docs/[^'#]+)'`).exec(all); return c ? `${c[1]}#` : m; });
    for (const m of src.matchAll(/\/docs\/([A-Za-z0-9_/-]+\.md)#([A-Za-z0-9_-]+)/g)) {
      const [, page, a] = m;
      if (!seen.has(page)) seen.set(page, existsSync(`${ROOT}docs/${page}`) ? anchors(readFileSync(`${ROOT}docs/${page}`, 'utf8')) : null);
      if (!seen.get(page)?.has(a)) bad.push(`${f}: /docs/${page}#${a}`);
    }
  }
  assert.deepEqual([...new Set(bad)], []);
});
