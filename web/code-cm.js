/**
 * code-cm.js — CodeMirror 6 as the tile window's editor wears it (D286):
 * its look on the workspace's tokens, the syntax colours, the languages
 * (each loaded when a file of it opens), the editing setup, the words other
 * open files lend autocomplete, and the gutter of lines changed against git.
 * The library is vendored under /vendor/cm/ (hack/vendor.sh: each package's
 * own ESM file, its imports rewritten to those URLs — no build step); this
 * module is imported only when a file tab opens (code-editor.js).
 *
 * The look: every colour, font and corner of the library's own chrome is
 * set here from a token (`--bx-*`, the code face, `--bx-syn-*`), so the
 * editor follows the theme with the rest of the window and the themeCanary
 * pass finds nothing of the library's defaults.
 */
import { EditorState, StateField, StateEffect, RangeSetBuilder } from '/vendor/cm/state.js';
import {
  EditorView, keymap, lineNumbers, highlightActiveLineGutter, highlightSpecialChars, drawSelection, dropCursor,
  rectangularSelection, crosshairCursor, highlightActiveLine, gutter, GutterMarker, Decoration, WidgetType, ViewPlugin,
} from '/vendor/cm/view.js';
import { indentOnInput, bracketMatching, syntaxHighlighting, StreamLanguage, indentUnit, HighlightStyle, language } from '/vendor/cm/language.js';
import { defaultKeymap, history, historyKeymap, indentWithTab } from '/vendor/cm/commands.js';
import { searchKeymap, highlightSelectionMatches, search } from '/vendor/cm/search.js';
import { autocompletion, completionKeymap, closeBrackets, closeBracketsKeymap, completeAnyWord } from '/vendor/cm/autocomplete.js';
import { tags as t, highlightTree } from '/vendor/cm/lezer-highlight.js';
import { diffLines, lineMarks, hunkAt, editOf } from '/vendor/code-lines.js';

const UI = 'var(--bx-font-ui, 450 14.5px/18px "Atkinson Hyperlegible Next", system-ui, sans-serif)';
const CODE = 'var(--bx-font-code, 500 13px/18px "Atkinson Hyperlegible Mono", ui-monospace, monospace)';
// each role's tracking, set wherever its font is (the font shorthand carries none)
const UI_T = 'var(--bx-tracking-ui, 0.04em)';
const CODE_T = 'var(--bx-tracking-code, -0.025em)';
const TEXT = 'var(--bx-text, #E9EAF0)', MUTED = 'var(--bx-muted, #A3A6B6)', SUBTLE = 'var(--bx-subtle, #8E91A2)';
const CODE_BG = 'var(--bx-code-bg, #16171D)', PANEL = 'var(--bx-panel, #1F2028)', PANEL2 = 'var(--bx-panel-2, #262730)';
const BORDER = 'var(--bx-border, #33353F)', STRONG = 'var(--bx-border-strong, #666A7E)';
const SEL = 'var(--bx-selection, #262C5C)', HOVER = 'var(--bx-hover, #2A2B34)', RADIUS = 'var(--bx-radius, 2px)';

// The library's chrome on the tokens. Selectors match the base themes'
// (view, search, autocomplete, language) at their specificity, so these win.
export const editorTheme = EditorView.theme({
  '&': { height: '100%', color: TEXT, backgroundColor: CODE_BG, font: CODE, letterSpacing: CODE_T },
  '&.cm-focused': { outline: 'none' },
  '.cm-scroller': { fontFamily: 'inherit', lineHeight: 'inherit', fontVariantLigatures: 'none', fontFeatureSettings: '"liga" 0, "calt" 0' },
  '.cm-content': { caretColor: TEXT, padding: '8px 0' },
  '.cm-line': { padding: '0 12px 0 6px' },
  '.cm-cursor, .cm-dropCursor': { borderLeft: `2px solid ${TEXT}` },
  '.cm-selectionBackground, &.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground': { background: SEL },
  '.cm-activeLine': { backgroundColor: `color-mix(in srgb, ${HOVER} 55%, transparent)` },
  '.cm-specialChar': { color: 'var(--bx-danger, #FF7A7A)' },
  '.cm-gutters': { backgroundColor: CODE_BG, color: SUBTLE, border: 'none', borderRight: `1px solid ${BORDER}` },
  '.cm-gutters.cm-gutters-before': { borderRight: `1px solid ${BORDER}` },
  '.cm-lineNumbers .cm-gutterElement': { padding: '0 6px 0 12px', fontVariantNumeric: 'tabular-nums' },
  '.cm-activeLineGutter': { backgroundColor: 'transparent', color: TEXT },
  '&.cm-focused .cm-matchingBracket': { backgroundColor: HOVER, outline: `1px solid ${STRONG}` },
  '&.cm-focused .cm-nonmatchingBracket': { backgroundColor: 'var(--bx-danger-bg, #3A2B32)' },
  '.cm-searchMatch': { backgroundColor: 'var(--bx-warn-bg, #382F2C)', outline: '1px solid var(--bx-warn, #F2994A)' },
  '.cm-searchMatch.cm-searchMatch-selected': { backgroundColor: SEL },
  '.cm-selectionMatch': { backgroundColor: HOVER },
  '.cm-placeholder': { color: SUBTLE },
  '.cm-panels': { backgroundColor: PANEL, color: TEXT, font: UI, letterSpacing: UI_T },
  '.cm-panels.cm-panels-top': { borderBottom: `1px solid ${BORDER}` },
  '.cm-panels.cm-panels-bottom': { borderTop: `1px solid ${BORDER}` },
  '.cm-textfield': { color: TEXT, backgroundColor: PANEL2, border: `1px solid ${STRONG}`, borderRadius: RADIUS, padding: '2px 6px', font: CODE, letterSpacing: CODE_T },
  '.cm-button': { color: TEXT, backgroundColor: PANEL, backgroundImage: 'none', border: `1px solid ${STRONG}`, borderRadius: RADIUS, padding: '2px 10px', font: UI, letterSpacing: UI_T },
  'button.cm-button': { fontWeight: '600' },
  '.cm-button:hover': { backgroundColor: HOVER },
  '.cm-button:active': { backgroundImage: 'none', backgroundColor: HOVER },
  '.cm-panel.cm-search': { padding: '4px 8px 6px', font: UI, letterSpacing: UI_T },
  '.cm-panel.cm-search label': { color: MUTED, font: UI, letterSpacing: UI_T },
  '.cm-panel.cm-search input[type=checkbox]': { accentColor: 'var(--bx-accent, #8C9BFF)', color: TEXT, font: UI, letterSpacing: UI_T },
  '.cm-textfield::placeholder': { color: SUBTLE, opacity: '1' },
  '.cm-panel.cm-search [name=close]': { color: MUTED, cursor: 'pointer', font: UI, letterSpacing: UI_T },
  '.cm-panel.cm-search button[name=close]': { fontSize: '16px' },
  '.cm-tooltip': { backgroundColor: PANEL, color: TEXT, border: `1px solid ${STRONG}`, borderRadius: RADIUS, boxShadow: 'var(--bx-shadow-pop, 0 12px 32px rgba(0, 0, 0, 0.6))', font: UI, letterSpacing: UI_T },
  '.cm-tooltip.cm-tooltip-autocomplete > ul': { fontFamily: 'var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace)', letterSpacing: CODE_T, maxHeight: '14em' },
  '.cm-tooltip.cm-tooltip-autocomplete > ul > li': { padding: '1px 8px', lineHeight: '20px' },
  '.cm-tooltip-autocomplete ul li[aria-selected], .cm-tooltip-autocomplete-disabled ul li[aria-selected]': { background: SEL, color: 'var(--bx-selection-text, #E9EAF0)' },
  '.cm-completionDetail': { color: MUTED, fontStyle: 'normal' },
  '.cm-completionMatchedText': { textDecoration: 'none', fontWeight: '600' },
  '.cm-snippetField': { backgroundColor: HOVER },
  '.cm-snippetFieldPosition': { borderLeft: `1.4px dotted ${MUTED}` },
  // the syntax colours: the classes highlighter (below) gives tokens
  '.tk-kw': { color: 'var(--bx-syn-keyword, #FF8CC8)' },
  '.tk-str': { color: 'var(--bx-syn-string, #7BE0B0)' },
  '.tk-num': { color: 'var(--bx-syn-number, #FFD54A)' },
  '.tk-com': { color: 'var(--bx-syn-comment, #9598A9)', fontStyle: 'italic' },
  '.tk-fn': { color: 'var(--bx-syn-function, #96A6FF)' },
  '.tk-type': { color: 'var(--bx-syn-type, #5CCBE3)' },
  '.tk-attr': { color: 'var(--bx-syn-attr, #F5B07A)' },
  '.tk-bi': { color: 'var(--bx-syn-builtin, #C6A8FF)' },
  '.tk-add': { color: 'var(--bx-syn-addition, #7BE0B0)' },
  '.tk-del': { color: 'var(--bx-syn-deletion, #FF8F8F)' },
  '.tk-head': { fontWeight: '600' },
  '.tk-em': { fontStyle: 'italic' },
  '.tk-strong': { fontWeight: '600' },
  '.tk-link': { color: 'var(--bx-link, #8C9BFF)', textDecoration: 'underline' },
  '.tk-bad': { color: 'var(--bx-danger, #FF7A7A)' },
  // the changed-lines gutter and its look back (changesGutter below)
  '.cm-chg-gutter': { width: '4px', paddingLeft: '1px' },
  '.cm-chg-gutter .cm-gutterElement': { cursor: 'pointer' },
  '.cm-chg': { width: '3px', height: '100%', boxSizing: 'border-box' },
  '.cm-chg.add': { backgroundColor: 'var(--bx-diff-add, #5EDBA5)' },
  '.cm-chg.mod': { backgroundColor: 'var(--bx-diff-hunk, #5CCBE3)' },
  '.cm-chg.del': { height: '0', borderTop: '3px solid var(--bx-diff-del, #FF8F8F)', borderRight: '3px solid transparent' },
  '.cm-chg.del.below': { marginTop: 'auto' },
  '.cm-peek': { margin: '2px 0', borderTop: `1px solid ${BORDER}`, borderBottom: `1px solid ${BORDER}`, backgroundColor: PANEL, font: UI, letterSpacing: UI_T },
  '.cm-peek-old': { margin: '0', padding: '4px 12px', whiteSpace: 'pre', overflowX: 'auto', color: TEXT, backgroundColor: 'var(--bx-diff-del-bg, #342429)', font: CODE, letterSpacing: CODE_T },
  '.cm-peek-old.blank': { color: MUTED, fontStyle: 'italic' },
  '.cm-peek-bar': { display: 'flex', alignItems: 'center', gap: '8px', padding: '4px 8px', flexWrap: 'wrap' },
  '.cm-peek-bar .what': { color: MUTED, marginRight: 'auto' },
}, { dark: true });

// Tokens to classes, on the --bx-syn-* palette above: the roles
// highlight.js used for the read-only view, so a file looks the same.
export const highlighter = HighlightStyle.define([
  { tag: [t.keyword, t.tagName, t.self, t.null], class: 'tk-kw' },
  { tag: [t.string, t.special(t.string), t.regexp, t.escape, t.character], class: 'tk-str' },
  { tag: [t.number, t.bool, t.atom, t.literal, t.unit, t.color], class: 'tk-num' },
  { tag: t.comment, class: 'tk-com' },
  { tag: [t.function(t.variableName), t.function(t.propertyName), t.function(t.definition(t.variableName)), t.macroName], class: 'tk-fn' },
  { tag: [t.typeName, t.className, t.namespace, t.standard(t.typeName)], class: 'tk-type' },
  { tag: [t.propertyName, t.attributeName, t.definition(t.propertyName), t.labelName], class: 'tk-attr' },
  { tag: [t.standard(t.variableName), t.special(t.variableName), t.meta, t.annotation, t.processingInstruction, t.documentMeta], class: 'tk-bi' },
  { tag: t.inserted, class: 'tk-add' },
  { tag: t.deleted, class: 'tk-del' },
  { tag: t.heading, class: 'tk-head' },
  { tag: t.emphasis, class: 'tk-em' },
  { tag: t.strong, class: 'tk-strong' },
  { tag: [t.link, t.url], class: 'tk-link' },
  { tag: t.invalid, class: 'tk-bad' },
]);

/**
 * highlightInto(el, text, state): text that isn't in the document — a
 * proposal's lines, what HEAD had — into el, highlighted in the file's
 * language as the document is (plain past 20 000 characters, or without one).
 */
export function highlightInto(el, text, state) {
  el.textContent = '';
  const lang = state.facet(language);
  let tree = null;
  if (lang && text.length <= 20000) { try { tree = lang.parser.parse(text); } catch { tree = null; } }
  if (!tree) { el.textContent = text; return; }
  let at = 0;
  highlightTree(tree, highlighter, (from, to, cls) => {
    if (from > at) el.append(text.slice(at, from));
    const span = document.createElement('span');
    span.className = cls;
    span.textContent = text.slice(from, to);
    el.append(span);
    at = to;
  });
  if (at < text.length) el.append(text.slice(at));
}

// ---- languages: lezer packs for the common ones, stream modes for the rest ----
const lang = (url, fn, ...args) => async () => (await import(url))[fn](...args);
const legacy = (file, name) => async () => StreamLanguage.define((await import(`/vendor/cm/legacy/${file}.js`))[name]);
const JS = '/vendor/cm/lang-javascript.js';
const BY_EXT = {
  go: lang('/vendor/cm/lang-go.js', 'go'),
  js: lang(JS, 'javascript'), mjs: lang(JS, 'javascript'), cjs: lang(JS, 'javascript'), jsx: lang(JS, 'javascript', { jsx: true }),
  ts: lang(JS, 'javascript', { typescript: true }), mts: lang(JS, 'javascript', { typescript: true }), cts: lang(JS, 'javascript', { typescript: true }),
  tsx: lang(JS, 'javascript', { jsx: true, typescript: true }),
  json: lang('/vendor/cm/lang-json.js', 'json'), jsonc: lang('/vendor/cm/lang-json.js', 'json'),
  html: lang('/vendor/cm/lang-html.js', 'html'), htm: lang('/vendor/cm/lang-html.js', 'html'), vue: lang('/vendor/cm/lang-html.js', 'html'),
  css: lang('/vendor/cm/lang-css.js', 'css'), scss: legacy('css', 'sCSS'), less: legacy('css', 'less'),
  md: lang('/vendor/cm/lang-markdown.js', 'markdown'), markdown: lang('/vendor/cm/lang-markdown.js', 'markdown'),
  py: lang('/vendor/cm/lang-python.js', 'python'), rs: lang('/vendor/cm/lang-rust.js', 'rust'),
  yml: lang('/vendor/cm/lang-yaml.js', 'yaml'), yaml: lang('/vendor/cm/lang-yaml.js', 'yaml'),
  sh: legacy('shell', 'shell'), bash: legacy('shell', 'shell'), zsh: legacy('shell', 'shell'),
  toml: legacy('toml', 'toml'), ini: legacy('properties', 'properties'), cfg: legacy('properties', 'properties'),
  conf: legacy('properties', 'properties'), properties: legacy('properties', 'properties'), env: legacy('properties', 'properties'),
  diff: legacy('diff', 'diff'), patch: legacy('diff', 'diff'), lua: legacy('lua', 'lua'), rb: legacy('ruby', 'ruby'),
  pl: legacy('perl', 'perl'), pm: legacy('perl', 'perl'), r: legacy('r', 'r'), swift: legacy('swift', 'swift'),
  c: legacy('clike', 'c'), h: legacy('clike', 'c'), cpp: legacy('clike', 'cpp'), cc: legacy('clike', 'cpp'), cxx: legacy('clike', 'cpp'),
  hpp: legacy('clike', 'cpp'), hh: legacy('clike', 'cpp'), java: legacy('clike', 'java'), kt: legacy('clike', 'kotlin'),
  kts: legacy('clike', 'kotlin'), cs: legacy('clike', 'csharp'), m: legacy('clike', 'objectiveC'), scala: legacy('clike', 'scala'),
  dart: legacy('clike', 'dart'), xml: legacy('xml', 'xml'), svg: legacy('xml', 'xml'), plist: legacy('xml', 'xml'),
  sql: legacy('sql', 'standardSQL'), proto: legacy('protobuf', 'protobuf'), cmake: legacy('cmake', 'cmake'),
  ps1: legacy('powershell', 'powerShell'), vb: legacy('vb', 'vb'), wat: legacy('wast', 'wast'), wast: legacy('wast', 'wast'),
  groovy: legacy('groovy', 'groovy'), gradle: legacy('groovy', 'groovy'), dockerfile: legacy('dockerfile', 'dockerFile'),
};
const BY_NAME = {
  Dockerfile: 'dockerfile', Containerfile: 'dockerfile', Makefile: 'sh', makefile: 'sh', GNUmakefile: 'sh',
  'CMakeLists.txt': 'cmake', '.bashrc': 'sh', '.zshrc': 'sh', '.profile': 'sh', '.env': 'env', 'nginx.conf': 'nginx',
};
BY_EXT.nginx = legacy('nginx', 'nginx');

/** languageKey(path): the language a file opens in (a key of the table), or ''. */
export function languageKey(path) {
  const base = String(path || '').split('/').pop();
  if (BY_NAME[base]) return BY_NAME[base];
  if (/^\.env\./.test(base)) return 'env';
  const ext = base.includes('.') ? base.split('.').pop().toLowerCase() : '';
  return BY_EXT[ext] ? ext : '';
}
/** cmLanguage(path): the language's extension, loaded, or null (plain text). */
export async function cmLanguage(path) {
  const k = languageKey(path);
  if (!k) return null;
  try { return await BY_EXT[k](); } catch { return null; }
}

/** guessIndent(text): the file's indent unit — a tab, or the spaces its first indented line uses. */
export function guessIndent(text) {
  const m = /^([ \t]+)\S/m.exec(String(text).slice(0, 65536));
  if (!m) return null;
  if (m[1][0] === '\t') return '\t';
  const n = m[1].length;
  return ' '.repeat(n % 4 === 0 ? 4 : n % 2 === 0 ? 2 : Math.min(n, 8));
}

// ---- words the other open files lend autocomplete ----
const WORD = /[A-Za-z_$][\w$]{2,}/g;
const wordsCache = new WeakMap(); // a Text → its words
function wordsOf(text) {
  let w = wordsCache.get(text);
  if (w) return w;
  w = new Set();
  const s = text.length > 400000 ? text.sliceString(0, 400000) : text.toString();
  for (const m of s.matchAll(WORD)) { w.add(m[0]); if (w.size > 4000) break; }
  wordsCache.set(text, w);
  return w;
}
/** otherWords(others): a completion source of the words in other open files (others() → [Text]). */
export function otherWords(others) {
  return (ctx) => {
    const word = ctx.matchBefore(/[\w$]+/);
    if (!word || (word.from === word.to && !ctx.explicit)) return null;
    const seen = new Set(), options = [];
    const prefix = word.text.toLowerCase();
    for (const text of others()) {
      for (const w of wordsOf(text)) {
        if (seen.has(w) || w === word.text || !w.toLowerCase().startsWith(prefix)) continue;
        seen.add(w); options.push({ label: w, type: 'text', boost: -1 });
        if (options.length >= 200) break;
      }
    }
    return options.length ? { from: word.from, options, validFor: /^[\w$]*$/ } : null;
  };
}

// the library's words, in the workspace's sentence case
const PHRASES = {
  next: 'Next', previous: 'Previous', all: 'All', 'match case': 'Match case', 'by word': 'By word', regexp: 'Regexp',
  replace: 'Replace', 'replace all': 'Replace all', close: 'Close', 'Go to line': 'Go to line', go: 'Go',
};

/** setup({readOnly, others, indent}): the editing setup every file tab has. */
export function setup({ readOnly = false, others = () => [], indent = null } = {}) {
  // one source for the editor's life: autocomplete matches a running query to its source by identity
  const words = otherWords(others);
  return [
    lineNumbers(), highlightActiveLineGutter(), highlightSpecialChars(), history(), drawSelection(), dropCursor(),
    EditorState.allowMultipleSelections.of(true), indentOnInput(), syntaxHighlighting(highlighter), bracketMatching(),
    closeBrackets(), rectangularSelection(), crosshairCursor(), highlightActiveLine(), highlightSelectionMatches(),
    search({ top: true }),
    autocompletion({ icons: false, activateOnTypingDelay: 150 }),
    EditorState.languageData.of(() => [{ autocomplete: completeAnyWord }, { autocomplete: words }]),
    keymap.of([...closeBracketsKeymap, ...defaultKeymap, ...searchKeymap, ...historyKeymap, ...completionKeymap, indentWithTab]),
    EditorState.tabSize.of(4),
    EditorState.phrases.of(PHRASES),
    ...(indent ? [indentUnit.of(indent)] : []),
    EditorState.readOnly.of(readOnly),
    editorTheme,
  ];
}

// ---- the lines changed against git ----
// setHead: what HEAD holds — {text} (a file in HEAD), {text: '', absent: true}
// (new, untracked: every line added) or {text: null} (no repository, or no
// way to tell: no marks)
export const setHead = StateEffect.define();
const setHunks = StateEffect.define();
const setPeek = StateEffect.define();

export const headField = StateField.define({
  create: () => ({ head: null, absent: false, hunks: [], peek: null, gen: 0 }),
  update(v, tr) {
    for (const e of tr.effects) {
      if (e.is(setHead)) v = { ...v, head: e.value.text ?? null, absent: !!e.value.absent, gen: v.gen + 1, hunks: e.value.text == null ? [] : v.hunks };
      else if (e.is(setHunks)) v = { ...v, hunks: e.value };
      else if (e.is(setPeek)) v = { ...v, peek: e.value };
    }
    if (tr.docChanged && v.peek) v = { ...v, peek: null };
    return v;
  },
});

/** hunksFor(state): the hunks of the text against the head it holds. */
export function hunksFor(state) {
  const f = state.field(headField, false);
  if (!f || f.head == null) return [];
  const lines = state.doc.toJSON();
  if (f.absent) return [{ a0: 0, a1: 0, b0: 0, b1: lines.length }];
  return diffLines(f.head.split(sep(state)), lines);
}
const sep = (state) => state.facet(EditorState.lineSeparator) || '\n';

// recomputes the hunks a moment after the text (or the head) changes
const hunkPlugin = ViewPlugin.fromClass(class {
  constructor(view) { this.view = view; this.t = 0; this.schedule(0); }
  update(u) {
    const a = u.startState.field(headField, false), b = u.state.field(headField, false);
    if (u.docChanged || a?.gen !== b?.gen) this.schedule(u.docChanged ? 120 : 0);
  }
  schedule(ms) {
    clearTimeout(this.t);
    this.t = setTimeout(() => { this.t = 0; this.view.dispatch({ effects: setHunks.of(hunksFor(this.view.state)) }); }, ms);
  }
  destroy() { clearTimeout(this.t); }
});

class ChangeMark extends GutterMarker {
  constructor(kind, below) { super(); this.kind = kind; this.below = below; }
  eq(o) { return o.kind === this.kind && o.below === this.below; }
  toDOM() {
    const d = document.createElement('div');
    d.className = `cm-chg ${this.kind}${this.below ? ' below' : ''}`;
    d.title = { add: 'added', mod: 'changed', del: 'lines deleted here' }[this.kind] + ' since the last commit: click to see';
    return d;
  }
}
const MARKS = { add: new ChangeMark('add'), mod: new ChangeMark('mod'), del: new ChangeMark('del'), delBelow: new ChangeMark('del', true) };

// the look back at a hunk: what HEAD had, and Revert. kind: 'new' (an
// untracked file: no Revert), 'add', 'mod' or 'del'
class PeekWidget extends WidgetType {
  constructor(h, kind, old, writable) { super(); this.h = h; this.kind = kind; this.old = old; this.writable = writable; }
  eq(o) { return o.kind === this.kind && o.old === this.old && o.writable === this.writable && o.h.a0 === this.h.a0 && o.h.b0 === this.h.b0; }
  toDOM(view) {
    const box = document.createElement('div');
    box.className = 'cm-peek';
    box.dataset.peek = String(this.h.b0);
    if (this.old != null) {
      const pre = document.createElement('pre');
      pre.className = 'cm-peek-old';
      if (/^\s*$/.test(this.old) && !this.old.includes('\n')) { pre.classList.add('blank'); pre.textContent = 'an empty line'; } else highlightInto(pre, this.old, view.state);
      box.append(pre);
    }
    const bar = document.createElement('div');
    bar.className = 'cm-peek-bar';
    const what = document.createElement('span');
    what.className = 'what';
    what.textContent = { new: 'A new file: not in the last commit', add: 'Added since the last commit', mod: 'Before: as in the last commit', del: 'Deleted since the last commit' }[this.kind];
    bar.append(what);
    const btn = (label, act, fn) => { const b = document.createElement('button'); b.className = 'cm-button'; b.textContent = label; b.dataset.act = act; b.onclick = (e) => { e.preventDefault(); fn(); }; bar.append(b); };
    if (this.writable && this.kind !== 'new') btn('Revert this change', 'revert', () => revertHunk(view, this.h));
    btn('Close', 'close', () => view.dispatch({ effects: setPeek.of(null) }));
    box.prepend(bar); // the words first, then what HEAD had
    return box;
  }
  ignoreEvent() { return true; }
}

/** revertHunk(view, h): put the hunk's lines back as HEAD has them (an ordinary, undoable edit). */
export function revertHunk(view, h) {
  const f = view.state.field(headField);
  if (f.head == null || f.absent) return;
  const lines = view.state.doc.toJSON(), s = sep(view.state);
  // the edit from the new lines back to the old: the hunk seen the other way
  const e = editOf(lines, f.head.split(s), { a0: h.b0, a1: h.b1, b0: h.a0, b1: h.a1 }, s, starts1(lines));
  view.dispatch({ changes: { from: e.from, to: e.to, insert: e.insert }, effects: setPeek.of(null), userEvent: 'input.revert' });
}
// each line's start counting one position a line break, as CodeMirror does
function starts1(lines) { const st = new Array(lines.length + 1); let at = 0; for (let i = 0; i < lines.length; i++) { st[i] = at; at += lines[i].length + 1; } st[lines.length] = at - 1; return st; }

const peekDecos = EditorView.decorations.compute([headField, EditorState.readOnly], (state) => {
  const f = state.field(headField);
  if (!f.peek || f.head == null) return Decoration.none;
  const h = f.hunks.find((x) => x.b0 === f.peek.b0 && x.a0 === f.peek.a0);
  if (!h) return Decoration.none;
  const doc = state.doc;
  const kind = f.absent ? 'new' : h.a1 === h.a0 ? 'add' : h.b1 === h.b0 ? 'del' : 'mod';
  const old = kind === 'mod' || kind === 'del' ? f.head.split(sep(state)).slice(h.a0, h.a1).join('\n') : null;
  const w = new PeekWidget(h, kind, old, !state.readOnly);
  // under the hunk's last line; a deletion's under the line before it (or above the first)
  const after = h.b1 > h.b0 ? doc.line(h.b1).to : h.b0 > 0 ? doc.line(Math.min(h.b0, doc.lines)).to : null;
  const b = new RangeSetBuilder();
  if (after == null) b.add(0, 0, Decoration.widget({ widget: w, block: true, side: -1 }));
  else b.add(after, after, Decoration.widget({ widget: w, block: true, side: 1 }));
  return b.finish();
});

/** changesGutter(): the marks, live as the text changes, and their look back on a click. */
export function changesGutter() {
  return [
    headField, hunkPlugin, peekDecos,
    gutter({
      class: 'cm-chg-gutter',
      markers: (view) => {
        const f = view.state.field(headField), doc = view.state.doc;
        const b = new RangeSetBuilder();
        let last = -1;
        for (const m of lineMarks(f.hunks, doc.lines)) {
          if (m.line >= doc.lines || m.line === last) continue;
          last = m.line;
          const at = doc.line(m.line + 1).from;
          b.add(at, at, m.kind === 'del' ? (m.below ? MARKS.delBelow : MARKS.del) : MARKS[m.kind]);
        }
        return b.finish();
      },
      domEventHandlers: {
        mousedown(view, block) {
          const f = view.state.field(headField);
          const line = view.state.doc.lineAt(block.from).number - 1;
          const h = hunkAt(f.hunks, line, view.state.doc.lines);
          if (!h) return false;
          const open = f.peek && f.peek.b0 === h.b0 && f.peek.a0 === h.a0;
          view.dispatch({ effects: setPeek.of(open ? null : { a0: h.a0, b0: h.b0 }) });
          return true;
        },
      },
    }),
  ];
}

/** peekAt(view, line): open the look back at the hunk marked on a line (0-based); false when none. */
export function peekAt(view, line) {
  const f = view.state.field(headField);
  const h = hunkAt(f.hunks, line, view.state.doc.lines);
  if (!h) return false;
  view.dispatch({ effects: setPeek.of({ a0: h.a0, b0: h.b0 }) });
  return true;
}
