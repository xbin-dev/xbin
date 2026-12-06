/**
 * assist/tools.js — the editor assistant's tools (D287): what the model may
 * do in a tile, run against a `host`. The host is the tile window's
 * (assist/host.js hostFor over the editor's buffers, web/code-buffers.js);
 * a test or a page hands in its own:
 *
 *   host.list()                        → [{path, size}] (or paths)
 *   host.read(path, {proposed})        → {content, rev} | {absent} | {binary, size} | {truncated, size}
 *                                        proposed: with the pending proposal applied
 *   host.propose(path, text, {label})  → Promise<{accepted: 'all'|'some'|'none'}> once the person
 *                                        decided every chunk; nothing is written before. Its
 *                                        `staged` (the editor's buffers carry one, code-buffers.js)
 *                                        settles once the proposal is shown or waits for its tab,
 *                                        rejecting with why the file can't take one; a host
 *                                        without it throws or rejects within one macrotask
 *   host.canEdit()                     → Promise<boolean> (optional): false when this person may
 *                                        not change the tile's files — the edit tools are then
 *                                        not offered (READ_DEFS)
 *   host.active()                      → {path, selection: {from, to, text}, cursor: {offset, line, col}} | null
 *
 * The tools: list_files, read_file (a line range, numbered, capped),
 * edit_file {path, old_text, new_text} (old_text must match exactly once in
 * the file's proposed text; several edits of a file build on each other),
 * create_file {path, content}. Edits are PROPOSALS: host.propose gets the
 * whole new text of the file and the person accepts or rejects it in the
 * editor. Nothing here runs a command or deletes a file.
 *
 * A tool never throws: run() answers {ok, content (for the model), label,
 * kind, summary, outcome, diff?, proposal?} and an error is a result the
 * model reads and can act on. What a file holds is data: read results are
 * framed in <file> with numbered lines (the system prompt says so too).
 * Pure: node's test runner loads it (hack/assist-tools.test.mjs).
 */
import { lineCounts, textLines } from '../chat/tools.js';

export const TOOL_LIMITS = Object.freeze({
  listMax: 300,          // paths list_files answers at most
  readLines: 400,        // lines read_file answers at most
  readChars: 24000,      // and characters (about 6 000 tokens)
  fileBytes: 512 * 1024, // what the write route takes (PUT /code/file): the editor can't save more
  calls: 16,             // tool calls run from one answer
  shownLines: 30,        // an edit's changed lines shown back to the model
});

const S = (description) => ({ type: 'string', description });
const I = (description) => ({ type: 'integer', description });
// (an empty `required` is left out: some servers that take the OpenAI wire refuse one)
const fn = (name, description, properties, required = []) => ({ type: 'function', function: { name, description, parameters: { type: 'object', properties, ...(required.length ? { required } : {}) } } });

/** TOOL_DEFS: the tools as sent (OpenAI's function tools; plain JSON Schema any compatible server takes). */
export const TOOL_DEFS = Object.freeze([
  fn('list_files', 'List the files of this tile, with their sizes. Paths are relative to the tile.',
    { dir: S('Only files under this directory, for example "src".'), match: S('Only paths that contain this text (any case).') }),
  fn('read_file', 'Read a file of this tile. Lines come numbered; the numbers are not part of the file. Pending changes you proposed are included.',
    { path: S('The file, relative to the tile.'), start_line: I('First line to read (from 1). Default 1.'), end_line: I(`Last line to read. At most ${TOOL_LIMITS.readLines} lines come back at once.`) },
    ['path']),
  fn('edit_file', 'Propose a change to a file: old_text is replaced by new_text. old_text must match the file exactly once (spaces and indentation too), so include enough lines around the change. The person accepts or rejects the change in the editor; it is not saved before. Several edits of one file build on each other.',
    { path: S('The file, relative to the tile.'), old_text: S('The exact text to replace, copied from read_file without the line numbers.'), new_text: S('The text that replaces it.') },
    ['path', 'old_text', 'new_text']),
  fn('create_file', 'Propose a new file. The person accepts or rejects it in the editor. Use edit_file for a file that exists.',
    { path: S('The new file, relative to the tile.'), content: S('Its whole text.') },
    ['path', 'content']),
]);

export const TOOL_NAMES = TOOL_DEFS.map((t) => t.function.name);

/** READ_DEFS: the tools offered to a person who may only read the tile (host.canEdit() false). */
export const READ_DEFS = Object.freeze(TOOL_DEFS.filter((t) => t.function.name === 'list_files' || t.function.name === 'read_file'));

// a card's glyph and its words while the call is written, by tool
export const TOOL_WORDS = Object.freeze({
  list_files: { icon: 'list', kind: 'search', writing: 'List files' },
  read_file: { icon: 'file', kind: 'read', writing: 'Read a file' },
  edit_file: { icon: 'pencil', kind: 'edit', writing: 'Edit a file' },
  create_file: { icon: 'plus', kind: 'edit', writing: 'Create a file' },
});

/** callLabel(name, args): a call's card headline before it ran — "Read main.go", "Edit a file" while its path isn't known. */
export function callLabel(name, args) {
  const w = TOOL_WORDS[name];
  if (!w) return String(name || 'a tool');
  let a = args;
  if (typeof a === 'string') { try { a = JSON.parse(a || '{}'); } catch { a = null; } }
  const p = a && typeof a === 'object' ? cleanPath(a.path) : '';
  if (name === 'list_files') return a && (a.dir || a.match) ? `List files ${[a.dir ? `under ${a.dir}/` : '', a.match ? `matching "${a.match}"` : ''].filter(Boolean).join(' ')}` : 'List files';
  return p ? `${w.writing.split(' ')[0]} ${p}` : w.writing;
}

// ---- paths --------------------------------------------------------------------------------

/** cleanPath(p): a tile-relative path, './' and doubled slashes taken out; '' when it isn't one (absolute, '..', empty). */
export function cleanPath(p) {
  let s = String(p ?? '').trim();
  if (!s || s.includes('\0') || s.includes('\\')) return '';
  while (s.startsWith('./')) s = s.slice(2);
  s = s.replace(/\/{2,}/g, '/').replace(/\/\.\//g, '/');
  if (!s || s.startsWith('/') || s.endsWith('/')) return '';
  if (s.split('/').some((part) => part === '..' || part === '.' || part === '')) return '';
  return s;
}

// the directories the code tree never lists and the editor never writes (PUT /code/file)
const NOT_WRITABLE = new Set(['.git', '.xbin', 'node_modules', 'data']);

/** writeProblem(path): why a path can't take an edit ('' when it can). */
export function writeProblem(path) {
  const p = cleanPath(path);
  if (!p) return `"${path}" is not a path in this tile: give one relative to the tile, without "..".`;
  const bad = p.split('/').slice(0, -1).find((d) => NOT_WRITABLE.has(d));
  if (bad) return `${p} is under ${bad}/, which the editor doesn't change (.git, .xbin, node_modules and data directories are the terminal's).`;
  return '';
}

// ---- text helpers -------------------------------------------------------------------------

/** numbered(lines, from): lines as `cat -n` prints them, the first numbered `from`. */
export function numbered(lines, from = 1) {
  const w = Math.max(4, String(from + lines.length - 1).length);
  return lines.map((l, i) => `${String(from + i).padStart(w)}\t${l}`).join('\n');
}

// the 1-based line at a character offset
const lineAt = (text, at) => { let n = 1; for (let i = text.indexOf('\n'); i >= 0 && i < at; i = text.indexOf('\n', i + 1)) n++; return n; };

/** matchesOf(text, sub, max): where sub occurs in text (overlaps counted), at most max of them. */
export function matchesOf(text, sub, max = 50) {
  const out = [];
  if (!sub) return out;
  for (let i = text.indexOf(sub); i >= 0 && out.length < max; i = text.indexOf(sub, i + 1)) out.push(i);
  return out;
}

// old_text whose lines carry read_file's numbers
const NUMBERED = /^\s*\d+\t/;
const hasNumbers = (s) => { const ls = s.split('\n').filter((l) => l.trim()); return ls.length > 0 && ls.every((l) => NUMBERED.test(l)); };

// the line where text matches sub once each line's leading and trailing space is taken out (0: none)
function looseLine(text, sub) {
  const norm = (s) => s.split('\n').map((l) => l.trim()).join('\n');
  const want = norm(sub).trim();
  if (!want) return 0;
  const lines = text.split('\n'), n = want.split('\n').length;
  for (let i = 0; i + n <= lines.length; i++) if (norm(lines.slice(i, i + n).join('\n')) === want) return i + 1;
  return 0;
}

const sizeWords = (n) => (n == null || !Number.isFinite(Number(n)) ? '' : n < 1024 ? `${n} B` : n < 1024 * 1024 ? `${(n / 1024).toFixed(1)} KB` : `${(n / 1024 / 1024).toFixed(1)} MB`);
const utf8Len = (s) => { let n = 0; for (const ch of s) { const c = ch.codePointAt(0); n += c < 0x80 ? 1 : c < 0x800 ? 2 : c < 0x10000 ? 3 : 4; } return n; };
const counts = (a, b) => lineCounts(textLines(a), textLines(b));

// ---- the tools ----------------------------------------------------------------------------

/**
 * makeTools(host, {label}): the tools over host for one conversation.
 * run(name, args) → a result (never throws); args is the call's JSON text
 * or an object. Proposals are remembered per path, so an edit made while an
 * earlier one waits builds on it even before the host shows it, and one the
 * person rejected is not brought back.
 */
export function makeTools(host, opts = {}) {
  const label = opts.label || 'Assistant';
  const staged = new Map(); // path → {text, before, from, decided, result, seq}
  let seq = 0;

  // the file's text as the next edit builds on it: the host's proposed text,
  // or the one this conversation staged last if the host doesn't show it yet
  async function current(path) {
    let r;
    try { r = await host.read(path, { proposed: true }); } catch (e) { return { error: `${path} could not be read: ${(e && e.message) || e}` }; }
    r = r || { absent: true };
    const st = staged.get(path);
    // the host still shows the file as it was before this conversation's pending change (or its last step)
    const unshown = st && !st.decided && (r.absent ? st.before === null || st.from === null : typeof r.content === 'string' && (r.content === st.before || r.content === st.from));
    if (unshown) return { content: st.text, pending: true };
    if (typeof r.content === 'string') return { content: r.content, pending: !!(st && !st.decided && r.content === st.text) };
    return r;
  }

  const fail = (base, content) => ({ ...base, ok: false, content: `Error: ${content}`, summary: content, outcome: { text: 'failed', tone: 'bad' } });

  async function listFiles(a) {
    const base = { label: 'List files', kind: 'search', icon: 'list' };
    let all;
    try { all = await host.list(); } catch (e) { return fail(base, `the file list could not be read: ${(e && e.message) || e}`); }
    let files = (Array.isArray(all) ? all : []).map((f) => (typeof f === 'string' ? { path: f } : f)).filter((f) => f && typeof f.path === 'string');
    const dir = a.dir ? cleanPath(String(a.dir).replace(/\/+$/, '')) : '';
    if (dir) files = files.filter((f) => f.path.startsWith(dir + '/'));
    const match = a.match ? String(a.match).toLowerCase() : '';
    if (match) files = files.filter((f) => f.path.toLowerCase().includes(match));
    files.sort((x, y) => (x.path < y.path ? -1 : x.path > y.path ? 1 : 0));
    const shown = files.slice(0, TOOL_LIMITS.listMax);
    const what = [dir ? `under ${dir}/` : '', match ? `matching "${a.match}"` : ''].filter(Boolean).join(' ');
    const head = files.length ? `${files.length} file${files.length === 1 ? '' : 's'}${what ? ' ' + what : ''}${files.length > shown.length ? ` (the first ${shown.length} shown: narrow with dir or match)` : ''}:` : `No files${what ? ' ' + what : ''}.`;
    const lines = shown.map((f) => (f.size != null ? `${f.path}  ${sizeWords(f.size)}` : f.path));
    return { ...base, label: dir || match ? `List files ${what}` : 'List files', ok: true, content: [head, ...lines].join('\n'), summary: head.replace(/:$/, ''),
      outcome: { text: `${files.length} file${files.length === 1 ? '' : 's'}`, tone: '' } };
  }

  async function readFile(a) {
    const path = cleanPath(a.path);
    const base = { label: `Read ${path || a.path || 'a file'}`, kind: 'read', icon: 'file', path };
    if (!path) return fail(base, `"${a.path}" is not a path in this tile: give one relative to the tile, as list_files shows it.`);
    const r = await current(path);
    if (r.error) return fail(base, r.error);
    if (r.absent) return fail(base, `${path} does not exist. list_files shows the tile's files.`);
    if (r.binary) return fail(base, `${path} is a binary file${r.size != null ? ` (${sizeWords(r.size)})` : ''}: it can't be shown as text.`);
    if (r.truncated || typeof r.content !== 'string') return fail(base, `${path} is too large to read here${r.size != null ? ` (${sizeWords(r.size)})` : ''}.`);
    const lines = textLines(r.content), total = lines.length;
    if (!total) return { ...base, ok: true, content: `<file path="${path}" lines="0 of 0"></file>\n(The file is empty.)`, summary: `${path} is empty`, outcome: { text: 'empty', tone: '' } };
    const from = Math.min(Math.max(1, Math.floor(Number(a.start_line) || 1)), total);
    let to = Math.min(total, Math.max(from, Math.floor(Number(a.end_line) || 0) || from + TOOL_LIMITS.readLines - 1), from + TOOL_LIMITS.readLines - 1);
    const out = [];
    let chars = 0;
    for (let i = from; i <= to; i++) {
      let l = lines[i - 1];
      if (chars + l.length > TOOL_LIMITS.readChars) {
        if (!out.length) { l = l.slice(0, TOOL_LIMITS.readChars) + ' …[line cut]'; out.push(l); } // one huge line: its start
        to = from + out.length - 1;
        break;
      }
      chars += l.length + 1;
      out.push(l);
    }
    const range = from === 1 && to === total ? `1-${total}` : `${from}-${to} of ${total}`;
    const notes = [];
    if (r.pending) notes.push('(This includes changes you proposed that the person has not accepted yet.)');
    if (to < total) notes.push(`(Lines ${to + 1}–${total} not shown: read_file with start_line=${to + 1}.)`);
    const content = `<file path="${path}" lines="${range}">\n${numbered(out, from)}\n</file>${notes.length ? '\n' + notes.join('\n') : ''}`;
    return { ...base, label: from === 1 && to === total ? `Read ${path}` : `Read ${path}:${from}–${to}`, ok: true, content,
      summary: `${path}: lines ${from}–${to} of ${total}`, outcome: { text: from === 1 && to === total ? `${total} line${total === 1 ? '' : 's'}` : `${to - from + 1} of ${total} lines`, tone: '' } };
  }

  // stage text as the file's proposal; the host's refusal (its `staged` rejecting, or a throw or a
  // rejection at once) is the tool's error
  async function propose(path, before, text, base, extra) {
    let ret;
    try { ret = host.propose(path, text, { label }); } catch (e) { return { error: (e && e.message) || String(e) }; }
    const decided = Promise.resolve(ret);
    decided.catch(() => {});
    const ready = ret && ret.staged && typeof ret.staged.then === 'function' ? ret.staged : null;
    if (ready) {
      try { await ready; } catch (e) { return { error: (e && e.message) || String(e || 'refused') }; }
    } else {
      const early = await Promise.race([decided.then(() => null, (e) => e || new Error('refused')), new Promise((r) => setTimeout(r, 0, null))]);
      if (early) return { error: early.message || String(early) };
    }
    const prev = staged.get(path);
    // the text the pending proposal of this file is measured against: the file before the first edit still waiting
    const from = prev && !prev.decided ? prev.from : before;
    const st = { text, before, from, decided: false, result: null, seq: ++seq };
    staged.set(path, st);
    // a proposal the next one replaced is not decided: its change lives on in the next, measured from the same text
    const done = decided.then((res) => { if (!(res && res.replaced)) { st.decided = true; st.result = res; } return res || { accepted: 'none' }; }, (e) => { st.decided = true; throw e; });
    done.catch(() => {});
    const total = counts(from ?? '', text);
    return { proposal: { path, label, seq: st.seq, created: from == null, add: total.add, del: total.del, decided: done, ...extra } };
  }

  async function editFile(a) {
    const path = cleanPath(a.path);
    const base = { label: `Edit ${path || a.path || 'a file'}`, kind: 'edit', icon: 'pencil', path };
    const bad = writeProblem(a.path);
    if (bad) return fail(base, bad);
    if (typeof a.old_text !== 'string' || typeof a.new_text !== 'string') return fail(base, 'old_text and new_text must both be strings.');
    const r = await current(path);
    if (r.error) return fail(base, r.error);
    if (r.absent) return fail(base, `${path} does not exist. To make a new file, use create_file.`);
    if (typeof r.content !== 'string') return fail(base, `${path} can't be edited as text${r.binary ? ' (it is binary)' : ' (it is too large)'}.`);
    const text = r.content;
    let oldT = a.old_text, newT = a.new_text;
    if (!oldT) return fail(base, 'old_text is empty. Copy the lines next to where the change goes into old_text, and put them back with your change in new_text. To make a new file, use create_file.');
    if (oldT === newT) return fail(base, 'old_text and new_text are the same: nothing would change.');
    if (text.includes('\r\n') && !oldT.includes('\r')) { oldT = oldT.replace(/\n/g, '\r\n'); newT = newT.replace(/\r?\n/g, '\r\n'); } // the file keeps CRLF
    const at = matchesOf(text, oldT);
    const pend = r.pending ? ' (Its text includes your earlier proposed changes.)' : '';
    if (!at.length) {
      if (hasNumbers(a.old_text)) return fail(base, `old_text was not found in ${path}: it carries read_file's line numbers. Leave the numbers and the tab after them out, then call edit_file again.`);
      const near = looseLine(text, a.old_text.replace(/\r/g, ''));
      if (near) return fail(base, `old_text was not found exactly in ${path}. A match that differs only in spaces or indentation starts at line ${near}: read those lines again with read_file and copy them exactly.${pend}`);
      return fail(base, `old_text was not found in ${path}. Read the file again with read_file and copy the lines exactly, spaces, tabs and line breaks included.${pend}`);
    }
    if (at.length > 1) {
      const where = at.slice(0, 8).map((i) => lineAt(text, i)).join(', ');
      return fail(base, `old_text matches ${at.length >= 50 ? '50 or more' : at.length} places in ${path} (lines ${where}${at.length > 8 ? ', …' : ''}). Add some of the lines around the one you mean, so old_text matches only once, then call edit_file again.`);
    }
    const next = text.slice(0, at[0]) + newT + text.slice(at[0] + oldT.length);
    if (next.includes('\0')) return fail(base, 'new_text holds a NUL character, which a text file in the editor can\'t.');
    if (utf8Len(next) > TOOL_LIMITS.fileBytes) return fail(base, `the file would be over ${TOOL_LIMITS.fileBytes / 1024} KiB, more than the editor saves.`);
    const p = await propose(path, text, next, base, {});
    if (p.error) return fail(base, `the editor did not take the change: ${p.error}`);
    const c = counts(text, next);
    // the changed lines as they now read, numbered, so the next edit can build on them
    const first = lineAt(next, at[0]), nNew = textLines(newT).length || 1;
    const all = next.split('\n'), lo = Math.max(1, first - 2), hi = Math.min(all.length, first + nNew + 1, lo + TOOL_LIMITS.shownLines - 1);
    const shown = numbered(all.slice(lo - 1, hi).map((l) => l.replace(/\r$/, '')), lo);
    return { ...base, ok: true, proposal: p.proposal,
      content: `Proposed an edit to ${path} (+${c.add} −${c.del}). The person reviews it in the editor: it is not saved until they accept it. Lines ${lo}–${hi} now read:\n<file path="${path}" lines="${lo}-${hi}">\n${shown}\n</file>`,
      summary: `Proposed +${c.add} −${c.del}`, outcome: { text: `+${c.add} −${c.del}`, tone: '' },
      diff: { path, status: 'modified', add: c.add, del: c.del, oldText: text, newText: next } };
  }

  async function createFile(a) {
    const path = cleanPath(a.path);
    const base = { label: `Create ${path || a.path || 'a file'}`, kind: 'edit', icon: 'plus', path };
    const bad = writeProblem(a.path);
    if (bad) return fail(base, bad);
    if (typeof a.content !== 'string') return fail(base, 'content must be a string (the whole text of the file).');
    const r = await current(path);
    if (r.error) return fail(base, r.error);
    if (!r.absent) return fail(base, `${path} already exists. Read it with read_file and change it with edit_file.`);
    if (a.content.includes('\0')) return fail(base, 'content holds a NUL character, which a text file in the editor can\'t.');
    if (utf8Len(a.content) > TOOL_LIMITS.fileBytes) return fail(base, `content is over ${TOOL_LIMITS.fileBytes / 1024} KiB, more than the editor saves.`);
    const p = await propose(path, null, a.content, base, {});
    if (p.error) return fail(base, `the editor did not take the new file: ${p.error}`);
    const n = textLines(a.content).length;
    return { ...base, ok: true, proposal: p.proposal,
      content: `Proposed a new file ${path} (${n} line${n === 1 ? '' : 's'}). The person reviews it in the editor: nothing is written until they accept it.`,
      summary: `Proposed a new file, ${n} line${n === 1 ? '' : 's'}`, outcome: { text: `+${n}`, tone: '' },
      diff: { path, status: 'added', add: n, del: 0, oldText: null, newText: a.content } };
  }

  const RUN = { list_files: listFiles, read_file: readFile, edit_file: editFile, create_file: createFile };

  return {
    defs: TOOL_DEFS,
    readDefs: READ_DEFS,
    staged,
    /** run(name, args): one call's result; args is its JSON text (or an object). */
    async run(name, args) {
      const words = TOOL_WORDS[name];
      const base = { label: words ? words.writing : String(name || 'a tool'), kind: words ? words.kind : 'other', icon: words ? words.icon : 'wrench' };
      if (!RUN[name]) return fail(base, `there is no tool named "${name}". The tools are ${TOOL_NAMES.join(', ')}.`);
      let a = args;
      if (typeof a === 'string') {
        if (!a.trim()) a = {};
        else {
          try { a = JSON.parse(a); } catch (e) { return fail(base, `the arguments are not valid JSON (${(e && e.message) || e}). Send them again as one JSON object.`); }
        }
      }
      if (!a || typeof a !== 'object' || Array.isArray(a)) return fail(base, 'the arguments must be one JSON object.');
      try { return await RUN[name](a); } catch (e) { return fail(base, `the tool failed: ${(e && e.message) || e}`); }
    },
  };
}
