#!/usr/bin/env node
// hack/words-lint.mjs — an agent's UI explains nothing in the open (D414,
// plans/agent-ui-declutter.md §2): labels, values, states, errors and
// actions, and a tip or a page of the docs for the rest. This reads the
// strings of the agents' web files and finds the sentences.
//
//   node hack/words-lint.mjs [--all] [path…]     findings; exit 1 on any
//   node hack/words-lint.mjs --lines [path…]     the findings as lines for
//                                                hack/words-allow.txt
//
// A finding is a string a person can read that is
//   long   over 12 words, or over 8 and ending in a full stop
//   tip    a tip (data-tip, a name ending in "tip", what a TIPS = {…}
//          holds) of over two sentences or 30 words: that is a page of the
//          docs. A file whose tips have another name says so in a comment
//          of its own, `// tips: hint, n()` (a key's or a constant's name,
//          a function whose arguments are; several with commas)
//   title  a title= in a template: the browser's own slow tip; data-tip
//
// Read: string literals, template literals (a ${…} is one word, the strings
// in it are read apart) and the text and the visible attributes of html``
// templates and of plain ones that hold tags (an innerHTML's). Not read: css``, comments, aria-* (nobody sees it; what a
// screen reader needs may be longer), and a string that is code.
//
// A sentence that has to stay goes in hack/words-allow.txt, with what it is:
//   approval  what an approval does, to what, on whose data
//   error     why something failed or was refused, and the way on
//   loss      what a destructive act takes
//   state     what stops the agent now, and who can change it
//   data      never drawn as UI (sent to a model, an old log's text)
import { readFileSync, readdirSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';
import { stripJS } from './theme-lint.mjs';

const ROOT = new URL('..', import.meta.url).pathname.replace(/\/$/, '');
export const MAX = 12;       // words of a string
export const MAX_FULL = 8;   // …of one that ends in a full stop
export const TIP_WORDS = 30;
export const TIP_SENTENCES = 2;
export const WHY = ['approval', 'error', 'loss', 'state', 'data'];

// the agents' web files: xbin's chrome for the workspace agent and the
// Agent tab, the settings' agent sections, the agent template's pages
// (its native view, native/, has the app's own habits: a section's footer)
const SCOPE = [/^web\/(bx-)?agent[a-z-]*\.js$/, /^web\/harness-[a-z-]+\.js$/, /^web\/(settings-sections|workflow-words|subagent-words|keep-requests)\.js$/,
  /^builtin-templates\/agent\/(?:model\/|ws\/)?(?!(?:web-|native-)?features\.js)[a-z-]+\.js$/]; // (features.js: the lists that hold the two views together)

const TREES = ['web', 'builtin-templates/agent', 'builtin-templates/agent/model', 'builtin-templates/agent/ws'];

export function inScope(file) { return SCOPE.some((re) => re.test(file)); }

// ---- the strings of a file -------------------------------------------------

const HOLE = '\u0001'; // a ${…}: one word
const unescape = (s) => s.replace(/\\(u\{([0-9a-f]+)\}|u([0-9a-f]{4})|x([0-9a-f]{2})|n|t|r|\n|.)/gi, (m, e, a, b, c) =>
  (a || b || c ? String.fromCodePoint(parseInt(a || b || c, 16)) : e === 'n' || e === 't' || e === 'r' ? ' ' : e === '\n' ? '' : e));

/**
 * literals(src): the string and template literals of a JS source, in order —
 * {at, end, text, tag, before}: text with a HOLE for each ${…}; tag, a
 * template's (html, css; '' none); before, the code up to it on its line.
 */
export function literals(src) {
  const s = stripJS(src), n = s.length, out = [];
  const REGEX = /(?:^|[(,=:[!&|?{};+\-*%<>~^]|\b(?:return|typeof|case|in|of|new))\s*$/;
  const read = (i, stop) => { // code from i to the `stop` that closes it (a ${…}'s brace), or the end
    let depth = 0;
    while (i < n) {
      const c = s[i];
      if (c === '"' || c === "'") {
        let k = i + 1;
        while (k < n && s[k] !== c && s[k] !== '\n') k += s[k] === '\\' ? 2 : 1;
        out.push({ at: i, end: k + 1, text: unescape(s.slice(i + 1, k)), tag: '' });
        i = k + 1;
      } else if (c === '`') i = template(i);
      else if (c === '/' && REGEX.test(s.slice(Math.max(0, i - 40), i))) {
        let k = i + 1, cls = false;
        for (; k < n && s[k] !== '\n'; k++) { if (s[k] === '\\') k++; else if (s[k] === '[') cls = true; else if (s[k] === ']') cls = false; else if (s[k] === '/' && !cls) break; }
        i = k + 1;
      } else if (c === '{') { depth++; i++; }
      else if (c === '}') { if (stop && depth === 0) return i; depth--; i++; }
      else i++;
    }
    return i;
  };
  const template = (at) => {
    const tag = /([A-Za-z_$][\w$]*)$/.exec(s.slice(Math.max(0, at - 24), at));
    const mine = { at, end: at, text: '', tag: tag && !/^(return|case|typeof|in|of)$/.test(tag[1]) ? tag[1] : '' };
    out.push(mine);
    let i = at + 1, from = i;
    for (; i < n && s[i] !== '`';) {
      if (s[i] === '\\') { i += 2; continue; }
      if (s[i] === '$' && s[i + 1] === '{') {
        mine.text += unescape(s.slice(from, i)) + HOLE;
        i = read(i + 2, true) + 1; from = i;
        continue;
      }
      i++;
    }
    mine.text += unescape(s.slice(from, i));
    mine.end = i + 1;
    return mine.end;
  };
  read(0, false);
  // (from the last line that ended a property, a statement or a tag: a condition over lines stays with its name)
  for (const l of out) { const b = s.slice(Math.max(0, l.at - 600), l.at), k = Math.max(...[...b.matchAll(/[,;{[>]\s*\n/g)].map((m) => m.index), -1); l.before = b.slice(k + 1); }
  // 'a' + 'b': one string
  const joined = [];
  for (const l of out) {
    const p = joined.at(-1);
    if (p && !p.tag && !l.tag && l.at > p.end && /^\s*\+\s*$/.test(s.slice(p.end, l.at))) { p.text += l.text; p.end = l.end; } else joined.push(l);
  }
  return joined;
}

const INLINE = /^\/?(b|i|em|strong|code|span\b(?=>)|a|bx-icon)$/i;
const SEEN_ATTR = /^(placeholder|label|title|data-tip|data-tip-title)$/i;
/** pieces(html): what of a template a person reads — [{text, attr, off}]: its text between block tags, and its visible attributes. */
export function pieces(html) {
  const out = [];
  let run = '', off = 0;
  const flush = () => { if (run.trim()) out.push({ text: run, attr: '', off }); run = ''; };
  const re = /<\/?([a-zA-Z][\w-]*)((?:[^<>"']|"[^"]*"|'[^']*')*)>|<!--[\s\S]*?-->/g;
  let i = 0;
  for (let m; (m = re.exec(html));) {
    if (!run.trim()) off = i + (html.slice(i).length - html.slice(i).trimStart().length);
    run += html.slice(i, m.index);
    i = re.lastIndex;
    if (!m[1]) continue;
    if (!INLINE.test(m[1])) flush();
    for (const a of (m[2] || '').matchAll(/([\w-]+)\s*=\s*("([^"]*)"|'([^']*)')/g)) {
      if (SEEN_ATTR.test(a[1]) && m[1] !== 'iframe') out.push({ text: a[3] ?? a[4] ?? '', attr: a[1].toLowerCase(), off: m.index + m[0].indexOf(a[0]) });
    }
    if (m[1] !== 'iframe') for (const a of (m[2] || '').matchAll(/(?<![\w-])title=\u0001/g)) // (a frame's title is its name)
      out.push({ text: HOLE, attr: 'title', off: m.index + m[0].indexOf(a[0]) });
  }
  if (!run.trim()) off = i;
  run += html.slice(i);
  flush();
  return out;
}

export const plain = (text) => text.replaceAll(HOLE, '…').replace(/\s+/g, ' ').trim();
const wordsOf = (text) => plain(text).split(' ').filter((w) => /[\p{L}\p{N}…]/u.test(w));
const FULL = /[.!?]["'”’)]*$/;
const sentences = (text) => (plain(text).match(/[.!?]["'”’)]*(?=\s|$)/g) || []).length + (FULL.test(plain(text)) ? 0 : 1);
// a string that is code and not words: a style, a selector, a query, a path, a MIME type
const CODE = /[{};]\s*$|^\s*[.#[@]|--bx-|^\s*(var|calc|linear-gradient)\(|=>|\bfunction\b|^[a-z-]+:\s*[^ ]+;|^(M|m)-?[\d.]+[ ,]/;

/** judge(text, tip): why a string may not stand in the open ('' it may). */
export function judge(text, tip = false) {
  const w = wordsOf(text).length, t = plain(text);
  if (tip) return w > TIP_WORDS || sentences(text) > TIP_SENTENCES ? 'tip' : '';
  if (CODE.test(t) || t.split(' ').filter((x) => /[\p{L}\p{N}]/u.test(x)).length < 4) return ''; // (code; values beside each other)
  if (w > MAX || (w > MAX_FULL && FULL.test(t))) return 'long';
  return '';
}

// a tip by its name: data-tip=${…'text'…}, tip: 'text', const SCOPE_TIP = 'text'
// (within data-tip=${…}'s own braces: what follows them on the line is another attribute's)
const tippedAs = (names, calls) => new RegExp(`(?:data-tip(?:-title)?=\\$\\{[^}]*|\\b(?:${names.join('|')})\\s*[:=](?!\\$\\{)\\s*(?:\\([^)]*\\)\\s*=>\\s*)?[^,;'"\`]*|\\b(?:${calls.join('|')})\\([^)]*)$`, 'i');
const NAMED = '\\w*tip\\w*', CALLED = '\\w*Tip';
// the other names a file gives its tips: a comment's `// tips: hint, n()`
const declared = (src) => [...src.matchAll(/^\s*\/\/ tips: ([\w, ()]+)$/gm)].flatMap((m) => m[1].split(',')).map((x) => x.trim()).filter(Boolean);
// where a TIPS = {…} (or tips: {…}, Object.freeze({…})) begins and ends
function tipsIn(src, lits) {
  const s = [...stripJS(src)];
  for (const l of lits) for (let i = l.at; i < l.end; i++) s[i] = ' '; // (a brace in a string is no brace)
  const code = s.join(''), out = [];
  for (const m of code.matchAll(/\b\w*TIPS\s*[:=]\s*(?:Object\.freeze\(\s*)?\{/gi)) {
    let k = m.index + m[0].length, depth = 1;
    for (; k < code.length && depth; k++) { if (code[k] === '{') depth++; else if (code[k] === '}') depth--; }
    out.push([m.index, k]);
  }
  return out;
}
// a template that is markup with no html`` before it
const MARKUP = /<\/[a-z][\w-]*>/i;
// what nobody sees: an accessible name, a log, a comparison
const UNSEEN = /(?:\baria-[a-z]+=\$\{[^}]*|\bspoken\w*\s*[:=]\s*[^,;]*|console\.\w+\([^)]*|(?:===|!==|includes\(|startsWith\(|test\()\s*)$/i;

/** findings(file, src): [{file, line, check, words, text}]. */
export function findings(file, src) {
  const out = [];
  const add = (at, check, text) => out.push({ file, line: src.slice(0, at).split('\n').length, check, words: wordsOf(text).length, text: plain(text) });
  const lits = literals(src), tips = tipsIn(src, lits), own = declared(src);
  const TIPPED = tippedAs([NAMED, ...own.filter((x) => !x.endsWith('()'))], [CALLED, ...own.filter((x) => x.endsWith('()')).map((x) => x.slice(0, -2))]);
  for (const l of lits) {
    if (l.tag === 'css') continue;
    if (l.tag === 'html' || l.tag === 'svg' || (!l.tag && MARKUP.test(l.text))) {
      for (const p of pieces(l.text)) {
        // (where it is in the source: the template's start and the lines before it in its own text — near enough to click)
        const at = near(src, l, p);
        if (p.attr === 'title') { add(at, 'title', p.text); continue; }
        const why = judge(p.text, p.attr.startsWith('data-tip'));
        if (why) add(at, why, p.text);
      }
      continue;
    }
    if (UNSEEN.test(l.before)) continue;
    // (a condition's other strings aside; and, for one inside a tip's own template, that template's text)
    const before = l.before.replace(/'(?:[^'\\\n]|\\.)*'|"(?:[^"\\\n]|\\.)*"|`[^`]*`/g, '_');
    const why = judge(l.text, tips.some(([a, z]) => l.at > a && l.at < z) || TIPPED.test(before) || TIPPED.test(before.replace(/`[^`]*\$\{/g, '_')));
    if (why) add(l.at, why, l.text);
  }
  return out;
}
// the first words of a piece, looked for after its template's start
function near(src, l, p) {
  const first = p.text.split(HOLE).map((x) => x.trim()).find((x) => x.length > 3);
  const k = first ? src.slice(l.at, l.end).indexOf(first.split(/\s/).slice(0, 3).join(' ')) : -1;
  return l.at + (k > 0 ? k : 0);
}

// ---- the allow list ----------------------------------------------------------

/** readAllow(text): [{file, why, start, line}] — `<file>  <why>  <the string, or its start and …>`. */
export function readAllow(text) {
  return text.split('\n').map((raw, i) => ({ raw: raw.trim(), line: i + 1 })).filter((x) => x.raw && !x.raw.startsWith('#')).map(({ raw, line }) => {
    const m = /^(\S+)\s+(\S+)\s+(.+)$/.exec(raw);
    if (!m) throw new Error(`hack/words-allow.txt:${line}: "<file>  <why>  <the string>"`);
    if (!WHY.includes(m[2])) throw new Error(`hack/words-allow.txt:${line}: why is one of ${WHY.join(', ')}, not "${m[2]}"`);
    return { file: m[1], why: m[2], start: m[3], line };
  });
}
const START = 60;
/** allowLine(f, why): the finding's line for the allow list. */
export function allowLine(f, why = 'error') {
  const t = f.text;
  return `${f.file}  ${why}  ${t.length > START ? `${t.slice(0, START).replace(/\s+\S*$/, '')} [...]` : t}`;
}
const holds = (r, f) => r.file === f.file && (r.start.endsWith(' [...]') ? f.text.startsWith(r.start.slice(0, -6)) : f.text === r.start);

/** lint({root, paths, allow, all}): {found, unused}: the findings no line of the allow list holds, and the lines that hold none. */
export function lint({ root = ROOT, paths = [], allow = [], all = false } = {}) {
  const files = paths.length ? paths.map((p) => relative(root, resolve(p))) : TREES.flatMap((t) => readdirSync(join(root, t)).map((f) => `${t}/${f}`)).filter(inScope);
  const used = new Set(), found = [];
  for (const file of files.sort()) {
    const src = readFileSync(join(root, file), 'utf8');
    for (const f of findings(file, src)) {
      const r = all || f.check !== 'long' ? null : allow.find((x) => holds(x, f));
      if (r) used.add(r); else found.push(f);
    }
  }
  return { found, unused: allow.filter((r) => !used.has(r) && files.includes(r.file)) };
}

export const RULE = `An agent's UI explains nothing in the open (D414, docs/frontend-kit.md "Tips, gauges, a model's name"): at most ${MAX} words, ${MAX_FULL} with a full stop.
  Shorten it, or say it in a tip (data-tip="…", two short sentences; data-tip-doc="/docs/….md#…" for a page with a picture), and no title=.
  If it says what an approval does, why something failed, what is lost or what stops the agent, add its line to hack/words-allow.txt with that word:`;

function main(argv) {
  const flag = (n) => { const i = argv.indexOf(n); if (i < 0) return false; argv.splice(i, 1); return true; };
  const lines = flag('--lines'), all = flag('--all');
  const { found, unused } = lint({ paths: argv, all, allow: readAllow(readFileSync(join(ROOT, 'hack', 'words-allow.txt'), 'utf8')) });
  if (lines) { for (const f of found) console.log(allowLine(f)); return; }
  for (const f of found) console.error(`${f.file}:${f.line}: ${f.check === 'title' ? 'title= (data-tip)' : `${f.words} words${f.check === 'tip' ? ' in a tip' : ''}`}: ${f.text}`);
  for (const r of unused) console.error(`hack/words-allow.txt:${r.line}: holds nothing now, take it out: ${r.start}`);
  if (found.length) console.error(`words-lint: ${found.length} finding(s)\n  ${RULE}\n${found.filter((f) => f.check === 'long').slice(0, 5).map((f) => `    ${allowLine(f)}`).join('\n')}`);
  if (found.length || unused.length) process.exit(1);
  console.log('words-lint: nothing explains in the open in the agents\' web files');
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) main(process.argv.slice(2));
