#!/usr/bin/env node
// hack/check-js.mjs — parse-check every shipped JavaScript file, including the
// inline <script type="module"> blocks in component HTML (which node --check
// cannot see on its own, and which hold ~1,000 lines of tile UI). No build
// step, no dependencies: this is `node --check` run over the right inputs —
// ES-module `.js` files checked as modules — with inline blocks reported at
// their original file:line.
//
//   node hack/check-js.mjs            # make js-check
//   node hack/check-js.mjs path…      # only these files/dirs
//
// Exit 1 on the first-found syntax errors (all are printed).
import { readFileSync, readdirSync, statSync, writeFileSync, mkdtempSync, rmSync } from 'node:fs';
import { spawn } from 'node:child_process';
import { join, relative, extname, dirname } from 'node:path';
import { tmpdir, availableParallelism } from 'node:os';

const ROOT = new URL('..', import.meta.url).pathname.replace(/\/$/, '');
const TREES = ['web', 'workspace-template', 'builtin-tiles', 'builtin-templates', 'examples', 'hack', 'website', 'native'];
const SKIP_DIRS = new Set(['vendor', 'node_modules', 'deps', 'data', '.git', 'dist', 'out']);

function* walk(dir) {
  for (const name of readdirSync(dir)) {
    if (SKIP_DIRS.has(name) || name.startsWith('.')) continue;
    const p = join(dir, name);
    const st = statSync(p);
    if (st.isDirectory()) yield* walk(p);
    else if (st.isFile()) yield p;
  }
}

const args = process.argv.slice(2);
const inputs = args.length ? args.map((a) => join(process.cwd(), a)) : TREES.map((t) => join(ROOT, t));
const files = [];
for (const p of inputs) {
  let st;
  try { st = statSync(p); } catch { continue; }
  if (st.isDirectory()) files.push(...walk(p));
  else files.push(p);
}

const tmp = mkdtempSync(join(tmpdir(), 'xbin-js-check-'));
const problems = [];
let checked = 0;

// nodeCheck runs `node --check` on a file and resolves to the error text
// ('' = ok). A `.js` file written as an ES module (import/export at a line
// start) is checked as `.mjs`: node's module detection is lenient on a
// plain `.js` and once passed an unbalanced template expression Chromium
// refused. The checks run as many at a time as the machine has threads
// (one node per file, ~900 of them: serially they were most of make check).
let esmN = 0;
const slots = Math.max(1, availableParallelism());
let running = 0;
const queued = [];
function nodeCheck(file) {
  let target = file;
  if (extname(file) === '.js' && /^(?:import|export)\b/m.test(readFileSync(file, 'utf8'))) {
    target = join(tmp, `esm-${++esmN}.mjs`);
    writeFileSync(target, readFileSync(file));
  }
  return new Promise((resolve) => {
    const start = () => {
      running++;
      const child = spawn(process.execPath, ['--check', target], { stdio: ['ignore', 'pipe', 'pipe'] });
      let out = '', err = '';
      child.stdout.setEncoding('utf8').on('data', (d) => { out += d; });
      child.stderr.setEncoding('utf8').on('data', (d) => { err += d; });
      child.on('error', (e) => { err += String(e); });
      child.on('close', (status) => {
        running--;
        if (queued.length) queued.shift()();
        resolve(status === 0 ? '' : (err || out || 'syntax error').split(target).join(file));
      });
    };
    if (running < slots) start();
    else queued.push(start);
  });
}

// Inline blocks: <script …>…</script> without src=, not importmap/JSON.
// Resolves to the file's problems, in block order.
const SCRIPT = /<script\b([^>]*)>([\s\S]*?)<\/script>/gi;
let blockN = 0;
function checkHTML(file) {
  const src = readFileSync(file, 'utf8');
  const rel = relative(ROOT, file);
  const checks = [];
  let m;
  let n = 0;
  while ((m = SCRIPT.exec(src))) {
    const attrs = m[1];
    if (/\bsrc\s*=/.test(attrs)) continue;
    const type = (attrs.match(/\btype\s*=\s*["']?([^"'\s>]+)/) || [])[1] || '';
    if (type && type !== 'module' && !/javascript/.test(type)) continue; // importmap, JSON, templates
    const startLine = src.slice(0, m.index + m[0].indexOf('>') + 1).split('\n').length;
    const k = ++n;
    const out = join(tmp, `block-${++blockN}${type === 'module' ? '.mjs' : '.cjs'}`);
    writeFileSync(out, m[2]);
    checked++;
    checks.push(nodeCheck(out).then((err) => {
      if (!err) return [];
      // node prints "<path>:<line>" — rebase the line onto the HTML file.
      const fixed = err.replace(new RegExp(out.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + ':(\\d+)', 'g'),
        (_, line) => `${rel}:${startLine + Number(line) - 1}`);
      return [`${rel}: inline <script> #${k} (line ${startLine}):\n${fixed.trim()}`];
    }));
  }
  return Promise.all(checks).then((ps) => ps.flat());
}

// The frontend kit (web/bx-kit.js, docs/frontend-kit.md) is the one home of
// these helpers; a second definition anywhere shipped is the drift this
// check exists to stop. bx-code.js keeps the highlight helpers it exports,
// bx-theme.js a document's appearance and bx-icons.js the drawn glyphs
// (D184: a copy of either is a theme that stops following the person), and
// chat/md.js the markdown renderer for untrusted text (D224: a copy is a
// second sanitizing policy to keep right; `md` itself is too common a name
// to ban, its companions are not). chat/tools.js and chat/ask.js are the one
// model of a tool call and of what an agent asks (D224): the Agent tab and
// the agent template each had these, and the copies had drifted — two
// stripAnsi rules, two form readers (one labelled a plain enum's choices
// "false"), two slash menus. The old modules re-export (`export { x } from`),
// which this does not match; names an adapter keeps for another signature
// (headline, commandOf, slashCommands), or that mean something else
// elsewhere (lineDiff), are not listed.
const KIT = { 'web/bx-kit.js': /^(?:export )?(?:const|function|async function) (api|xbinApi|selfApi|jbody|esc|deepActive|pathHas|clampBox|clampWin)\b/,
  'web/bx-code.js': /^(?:export )?(?:const|function) (escHTML|langFor|hl|diffHTML|LANG_BY_EXT)\b/,
  'web/bx-theme.js': /^(?:export )?(?:const|function) (setAppearance|applyAppearanceMessage|appearanceMessage|onAppearance|rememberTheme)\b/,
  'web/bx-icons.js': /^(?:export )?(?:const|function) (iconSvg|hasIcon)\b/,
  'web/chat/md.js': /^(?:export )?(?:const|function) (mdInto|mdCssText|closedFence|onHighlighter|useHighlighter)\b/,
  'web/chat/tools.js': /^(?:export )?(?:const|function) (mergeTool|stripAnsi|outputTail|describeCommand|unifiedDiff|joinPatches|patchLines|diffFiles|diffTotals|contentPreview|diffsPreview|filesStat|rawText)\b/,
  'web/chat/ask.js': /^(?:export )?(?:const|function) (formFields|formContent|missingRequired|nativeSchema|nativeContent|cleanCode|slashQuery|matchCommands|commandHint|optionConfirm|modeConfirm|composerWords|steerTracker)\b/ };
function checkKitDuplicates(file) {
  const rel = relative(ROOT, file);
  if (rel.startsWith('hack/')) return;
  const src = readFileSync(file, 'utf8');
  src.split('\n').forEach((line, i) => {
    for (const [home, re] of Object.entries(KIT)) {
      const m = line.match(re);
      if (m && rel !== home) problems.push(`${rel}:${i + 1}: defines ${m[1]}() — import it from /vendor/${home.slice(4)} instead (docs/frontend-kit.md)`);
    }
  });
}

// Named imports must exist as exports of the module they name — a relative
// import (./x.js, ../x.js) or a kit URL (/vendor/x.js → web/x.js). `node
// --check` parses each file alone, so a renamed or mislocated export only
// failed in the browser (the harness found one that way). Bare specifiers
// (the import map) and vendored bundles are not this check's business.
const IMPORT = /^import\s+(?:[\w$]+\s*,\s*)?\{([^}]*)\}\s*from\s*['"]([^'"]+)['"]/gm;
const EXPORTS = new Map(); // resolved file → Set of names, or null when unknowable
function exportsOf(file) {
  if (EXPORTS.has(file)) return EXPORTS.get(file);
  let names = null;
  try {
    const src = readFileSync(file, 'utf8');
    names = new Set();
    for (const m of src.matchAll(/^export\s+(?:async\s+)?(?:const|let|var|function\*?|class)\s+([\w$]+)/gm)) names.add(m[1]);
    for (const m of src.matchAll(/^export\s*\{([^}]*)\}/gm)) {
      for (const part of m[1].split(',')) { const p = part.trim().split(/\s+as\s+/); if (p[0]) names.add((p[1] || p[0]).trim()); }
    }
    if (/^export\s+default\b/m.test(src)) names.add('default');
    if (/^export\s+\*\s+from/m.test(src)) names = null; // re-exports everything: not enumerable here
    if (names) names.src = src;
  } catch { names = null; }
  EXPORTS.set(file, names);
  return names;
}
function resolveImport(file, spec) {
  if (spec.startsWith('./') || spec.startsWith('../')) return join(dirname(file), spec);
  if (spec.startsWith('/vendor/') && !spec.includes('.min.')) return join(ROOT, 'web', spec.slice('/vendor/'.length));
  return null;
}
function checkImports(file) {
  const rel = relative(ROOT, file);
  const src = readFileSync(file, 'utf8');
  for (const m of src.matchAll(IMPORT)) {
    const target = resolveImport(file, m[2]);
    if (!target) continue;
    const names = exportsOf(target);
    if (!names) continue;
    for (const part of m[1].split(',')) {
      const name = part.trim().split(/\s+as\s+/)[0].trim();
      if (!name || names.has(name)) continue;
      // `export const a = 1, b = 2` and friends: accept a name any export line mentions
      if (new RegExp('^export\\b[^\\n]*\\b' + name.replace(/\$/g, '\\$') + '\\b', 'm').test(names.src)) continue;
      problems.push(`${rel}: imports ${name} from ${m[2]}, which does not export it`);
    }
  }
}

// Each file's problems in file order, whatever order the checks end in.
const perFile = [];
for (const file of files) {
  const ext = extname(file);
  if (ext === '.js' || ext === '.mjs') {
    checked++;
    const mine = [];
    perFile.push(nodeCheck(file).then((err) => {
      if (err) mine.unshift(`${relative(ROOT, file)}:\n${err.trim()}`);
      return mine;
    }));
    const before = problems.length;
    checkKitDuplicates(file);
    checkImports(file);
    mine.push(...problems.splice(before));
  } else if (ext === '.html') {
    perFile.push(checkHTML(file));
  }
}
for (const ps of await Promise.all(perFile)) problems.push(...ps);
rmSync(tmp, { recursive: true, force: true });

if (problems.length) {
  console.error(problems.join('\n\n'));
  console.error(`\njs-check: ${problems.length} problem(s) (${checked} inputs checked)`);
  process.exit(1);
}
console.log(`js-check: ${checked} scripts parse (files + inline module blocks)`);
