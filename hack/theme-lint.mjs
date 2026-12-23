#!/usr/bin/env node
// hack/theme-lint.mjs — the light theme stays unbroken (D184): no colour,
// radius, font stack, small type or emoji written outside the tokens, a
// role's font never without its tracking (D305), and the tokens' own
// contrast pairs hold, in both themes. With
// hack/theme-fallbacks.mjs it is `make theme-check` (docs/maintenance.md).
//
//   node hack/theme-lint.mjs [--checks colour,radius,…] [--theme file.css] [path…]
//
// Paths (files or directories) limit the scan; none = every tree below.
// Output: `file:line: check: literal`, then a count per check; exit 1 on any
// finding.
//
// Scope: web/ (not web/vendor/), workspace-template/, builtin-tiles/,
// builtin-templates/, examples/, hack/demo/tiles/ (.js .mjs .html .css) and
// the string literals of internal/server/*.go. Skipped: test/, testdata/,
// _backend/, node_modules/, deps/, data/, *_test.go, *.test.mjs. Comments
// are stripped first (CSS, JS, HTML, Go, Swift), so a colour or emoji in a
// comment is not a finding. The middot check alone also reads the string
// literals of the Go that writes UI text (internal/agentpolicy, internal/term,
// internal/broker, the agent template's builtin-templates/agent/_backend —
// its text a model reads is excepted: theme-ok on the line, or the allowlist
// for a file of it) and of the app's Swift, native/ios/**/*.swift (not its
// tests: Tests/, *Tests/, testdata/, fixtures/).
//
// The checks:
//   colour   a hex colour, rgb()/rgba()/hsl()/hsla()/hwb()/lab()/lch()/
//            oklab()/oklch()/color(), on a line that styles (a
//            colour-bearing declaration — filter: drop-shadow() and
//            -webkit-text-fill-color included — style=, .style, setProperty,
//            fill/stroke, fillStyle/strokeStyle, light-dark(), color-mix(),
//            a gradient), or a string that is nothing but a colour (a data
//            table, an xterm theme); a CSS named colour (red, lightgray, …:
//            every one but transparent, currentColor and the system colours)
//            as the value of a colour-bearing declaration, a .style
//            assignment, setProperty, fillStyle/strokeStyle or a fill/stroke/
//            color attribute; a colour in an SVG data: URI (%23-escaped hex
//            included). Not a finding: the fallback inside var(--bx-x, …)
//            when theme.css defines --bx-x (theme-fallbacks checks its
//            value); transparent, currentColor, inherit; a colour in a mask
//            declaration's value (alpha only). A fallback of a token
//            theme.css doesn't define IS a finding: a hard-coded colour in a
//            var().
//   radius   a border-*radius (or borderRadius) other than 0 or
//            var(--bx-radius…); an SVG rx/ry other than 0.
//   font     a font / font-family (fontFamily, ctx.font) naming a family
//            outside var(--bx-…).
//   small    a font size under 13px (font-size, the font shorthand,
//            fontSize, an SVG font-size): px, pt (under 9.75pt), a
//            relative size under 0.9em/rem/% of the text it sits in (under
//            12px at the 13px UI size) and x-small, xx-small, smaller —
//            including a var() fallback of a token theme.css doesn't
//            define. The smallest type is 13px: the --bx-font-micro caps
//            and the mono beside UI text (D305).
//   tracking a rule that sets a role's font — a --bx-font* token, the
//            --bx-mono / --bx-sans / --bx-display stack, or `font: inherit`
//            (a control: the browser resets its letter-spacing) — without a
//            letter-spacing in the same rule, or the same inline style
//            (D305). The font shorthand carries no tracking, and an em of
//            letter-spacing is fixed where it is declared, so a role's
//            tracking is written beside its font: var(--bx-tracking-ui)
//            with --bx-font, -ui, -title and -number, -micro, -meta, -body,
//            -heading and -hero with theirs, -code with --bx-font-code and
//            the mono stack, `inherit` with `font: inherit`.
//   emoji    a pictographic emoji (the audit's ranges, an emoji presentation
//            selector, a \u{1F…} escape) or one of the text glyphs plans'
//            §1.6 replaces with a drawn one (✕ ⋯ ☰ ⚙ ✉ ✏ ★ ⏸ ▣ …) in UI
//            source; a data table mapping them says so with theme-ok.
//   middot   a middle dot (·, &middot;, \u00B7 …) in UI text: the owner's
//            rule (2026-12) — two facts are two elements (spans in a row
//            with a gap, chips; the app's FactsRow), or one sentence; never
//            a dot between them. The only check over the Go that writes UI
//            text and the app's Swift (Scope above).
//   pane     a --bx-pane-* token outside the workspace's chrome (web/ and
//            workspace-template/shell/): the shades and the soft gradients of
//            the workspace's own big panes are not a tile's (docs/design.md
//            rule 8). The native renderer (web/xb/), whose views are tiles',
//            is outside too.
//   contrast the pairs of plans' §1.4 recomputed from theme.css's Night and
//            Day values against WCAG thresholds (4.5 text, 3 UI parts), and
//            the not-opted-in document's status colours (its old values).
//
// Exceptions, each with a reason: hack/theme-allow.txt (`<path-glob>
// <checks> <reason>`), or `theme-ok: <reason>` in a comment on the line —
// or on the line before, when that line is the comment and nothing else
// (the `// exec-ok:` precedent).
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, relative, extname, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';
import { readTheme, dayTokens as themeDay, compatTokens } from './theme-fallbacks.mjs';

const ROOT = new URL('..', import.meta.url).pathname.replace(/\/$/, '');
export const TREES = ['web', 'workspace-template', 'builtin-tiles', 'builtin-templates', 'examples', 'hack/demo/tiles', 'internal/server',
  'internal/agentpolicy', 'internal/term', 'internal/broker', 'builtin-templates/agent/_backend', 'native/ios'];
// Go packages whose string literals are read (a package each: no recursion); all checks for internal/server's pages,
// the middot check alone for the rest (UI text written by Go: a summary, a terminal's note, a card's line)
const GO_DIRS = /(^|\/)(internal\/(server|agentpolicy|term|broker)|builtin-templates\/agent\/_backend)\/[^/]+\.go$/;
const MIDDOT_ONLY = /(^|\/)(internal\/(agentpolicy|term|broker)|builtin-templates\/agent\/_backend)\/[^/]+\.go$|\.swift$/;
// the app's tests and fixtures: a directory named Tests, UITests or *Tests (XbinCoreTests, …), testdata, fixtures
const SWIFT_SKIP = /(^|\/)([A-Za-z]*Tests|testdata|fixtures)(\/|$)/;
const SKIP_DIRS = new Set(['vendor', 'node_modules', 'deps', 'data', 'test', 'testdata', '_backend', '.git']);
export const CHECKS = ['colour', 'radius', 'font', 'small', 'tracking', 'emoji', 'middot', 'pane', 'contrast'];

// ---- comment stripping: comments become spaces, newlines stay ----------

const blank = (s) => s.replace(/[^\n]/g, ' ');

export function stripCSS(src) { return src.replace(/\/\*[\s\S]*?\*\//g, blank); }

// Inside a string or template's text: CSS and HTML comments (lit css``,
// html`` templates; a Go raw string holding a page).
const stripEmbedded = (s) => s.replace(/\/\*[\s\S]*?\*\//g, blank).replace(/<!--[\s\S]*?-->/g, blank);

const REGEX_AFTER_WORD = new Set(['return', 'typeof', 'case', 'do', 'else', 'in', 'of', 'new', 'delete', 'void', 'throw', 'instanceof', 'yield', 'await']);

// stripJS blanks JS comments, tracking strings, template literals (with
// ${} nesting) and regex literals, and strips CSS/HTML comments inside
// template text.
export function stripJS(src) {
  const out = src.split('');
  const n = src.length;
  const put = (from, to, text) => { for (let k = from; k < to; k++) out[k] = text[k - from]; };
  const tpl = []; // the brace depth each open ${ … } returns to
  let braces = 0, i = 0, prev = '', prevWord = '';
  const regexOK = () => prev === '' || /[(,=:[!&|?{};+\-*%<>~^]/.test(prev) || REGEX_AFTER_WORD.has(prevWord);
  const templateText = (from) => {
    // from: just after ` or after the } closing a ${…}; returns the index after the closing ` or the ${
    let k = from;
    while (k < n) {
      const c = src[k];
      if (c === '\\') { k += 2; continue; }
      if (c === '`') { put(from, k, stripEmbedded(src.slice(from, k))); return { at: k + 1, open: false }; }
      if (c === '$' && src[k + 1] === '{') { put(from, k, stripEmbedded(src.slice(from, k))); return { at: k + 2, open: true }; }
      k++;
    }
    put(from, n, stripEmbedded(src.slice(from, n)));
    return { at: n, open: false };
  };
  const enterTemplate = (from) => {
    const r = templateText(from);
    if (r.open) { tpl.push(braces); braces++; prev = '{'; prevWord = ''; } else { prev = '`'; prevWord = ''; }
    return r.at;
  };
  while (i < n) {
    const c = src[i], d = src[i + 1];
    if (c === '/' && d === '/') { let e = src.indexOf('\n', i); if (e < 0) e = n; put(i, e, blank(src.slice(i, e))); i = e; continue; }
    if (c === '/' && d === '*') { let e = src.indexOf('*/', i + 2); e = e < 0 ? n : e + 2; put(i, e, blank(src.slice(i, e))); i = e; continue; }
    if (c === '"' || c === "'") {
      let k = i + 1;
      while (k < n && src[k] !== c && src[k] !== '\n') k += src[k] === '\\' ? 2 : 1;
      i = k + 1; prev = c; prevWord = '';
      continue;
    }
    if (c === '`') { i = enterTemplate(i + 1); continue; }
    if (c === '/' && regexOK()) {
      let k = i + 1, cls = false;
      while (k < n && src[k] !== '\n') {
        if (src[k] === '\\') { k += 2; continue; }
        if (src[k] === '[') cls = true;
        else if (src[k] === ']') cls = false;
        else if (src[k] === '/' && !cls) break;
        k++;
      }
      k++;
      while (k < n && /[a-z]/i.test(src[k])) k++;
      i = k; prev = 'r'; prevWord = '';
      continue;
    }
    if (c === '{') braces++;
    else if (c === '}') {
      braces--;
      if (tpl.length && tpl.at(-1) === braces) { tpl.pop(); i = enterTemplate(i + 1); continue; }
    }
    if (/[A-Za-z_$0-9]/.test(c)) {
      let k = i;
      while (k < n && /[A-Za-z_$0-9]/.test(src[k])) k++;
      prevWord = src.slice(i, k); prev = 'w';
      i = k;
      continue;
    }
    if (!/\s/.test(c)) { prev = c; prevWord = ''; }
    i++;
  }
  return out.join('');
}

// stripHTML: HTML comments; <script> bodies as JS; <style> bodies as CSS.
export function stripHTML(src) {
  let out = '', i = 0;
  const re = /<!--|<script\b[^>]*>|<style\b[^>]*>/gi;
  for (;;) {
    re.lastIndex = i;
    const m = re.exec(src);
    if (!m) return out + src.slice(i);
    out += src.slice(i, m.index);
    if (m[0] === '<!--') {
      let e = src.indexOf('-->', m.index + 4);
      e = e < 0 ? src.length : e + 3;
      out += blank(src.slice(m.index, e));
      i = e;
      continue;
    }
    const tag = /^<script/i.test(m[0]) ? 'script' : 'style';
    const bodyStart = m.index + m[0].length;
    let e = src.toLowerCase().indexOf(`</${tag}`, bodyStart);
    if (e < 0) e = src.length;
    const body = src.slice(bodyStart, e);
    const json = tag === 'script' && /type\s*=\s*["']?(importmap|application\/(ld\+)?json)/i.test(m[0]);
    out += m[0] + (json ? body : tag === 'script' ? stripJS(body) : stripCSS(body));
    i = e;
  }
}

// stripGo keeps only string literals' text (CSS/HTML comments inside them
// stripped); Go code and comments become spaces.
export function stripGo(src) {
  const out = blank(src).split('');
  const n = src.length;
  let i = 0;
  while (i < n) {
    const c = src[i];
    if (c === '/' && src[i + 1] === '/') { const e = src.indexOf('\n', i); i = e < 0 ? n : e; continue; }
    if (c === '/' && src[i + 1] === '*') { const e = src.indexOf('*/', i + 2); i = e < 0 ? n : e + 2; continue; }
    if (c === '`' || c === '"') {
      let k = i + 1;
      if (c === '`') { while (k < n && src[k] !== '`') k++; } else { while (k < n && src[k] !== '"' && src[k] !== '\n') k += src[k] === '\\' ? 2 : 1; }
      const text = stripEmbedded(src.slice(i + 1, k));
      for (let j = 0; j < text.length; j++) out[i + 1 + j] = text[j];
      i = k + 1;
      continue;
    }
    if (c === "'") { let k = i + 1; while (k < n && src[k] !== "'" && src[k] !== '\n') k += src[k] === '\\' ? 2 : 1; i = k + 1; continue; }
    i++;
  }
  return out.join('');
}

// stripSwift keeps only string literals' text — "…", """…""" and raw
// #"…"# strings, an interpolation \( … ) with the strings inside it kept
// too — and blanks code and comments (//, ///, /* */, which nest).
export function stripSwift(src) {
  const out = blank(src).split('');
  const n = src.length;
  const keep = (from, to) => { for (let k = from; k < to; k++) out[k] = src[k]; };
  // a string from its opening quote run at i: returns the index after its closing delimiter
  const str = (i) => {
    let h = 0;
    while (src[i + h] === '#') h++;
    const multi = src.startsWith('"""', i + h);
    const q = multi ? '"""' : '"';
    const close = q + '#'.repeat(h);
    let k = i + h + q.length;
    while (k < n) {
      if (!multi && src[k] === '\n') return k;
      if (src.startsWith(close, k)) { keep(i, k + close.length); return k + close.length; }
      if (src[k] === '\\' && src.startsWith('#'.repeat(h), k + 1)) {
        const after = k + 1 + h;
        if (src[after] === '(') { // an interpolation: to its matching ), strings inside it read as strings
          let depth = 1, j = after + 1;
          while (j < n && depth > 0) {
            if (src[j] === '"' || (src[j] === '#' && /^#+"/.test(src.slice(j, j + 8)))) { j = str(j); continue; }
            if (src[j] === '(') depth++;
            else if (src[j] === ')') depth--;
            j++;
          }
          keep(k, j);
          k = j;
          continue;
        }
        k = after + 1;
        continue;
      }
      k++;
    }
    keep(i, n);
    return n;
  };
  let i = 0;
  while (i < n) {
    const c = src[i];
    if (c === '/' && src[i + 1] === '/') { const e = src.indexOf('\n', i); i = e < 0 ? n : e; continue; }
    if (c === '/' && src[i + 1] === '*') {
      let depth = 1, k = i + 2;
      while (k < n && depth > 0) { if (src.startsWith('/*', k)) { depth++; k += 2; } else if (src.startsWith('*/', k)) { depth--; k += 2; } else k++; }
      i = k;
      continue;
    }
    if (c === '"' || (c === '#' && /^#+"/.test(src.slice(i, i + 8)))) { i = str(i); continue; }
    i++;
  }
  return out.join('');
}

export function strip(file, src) {
  switch (extname(file)) {
    case '.css': return stripCSS(src);
    case '.html': return stripHTML(src);
    case '.go': return stripGo(src);
    case '.swift': return stripSwift(src);
    default: return stripJS(src);
  }
}

// ---- the line checks -----------------------------------------------------

const HEX = /(?<![&\w#])#(?:[0-9a-fA-F]{8}|[0-9a-fA-F]{6}|[0-9a-fA-F]{4}|[0-9a-fA-F]{3})(?![\w-])/g;
const FUNC = /\b(?:rgba?|hsla?|hwb|lab|lch|oklab|oklch)\(|\bcolor\(\s*(?:srgb|srgb-linear|display-p3|a98-rgb|prophoto-rgb|rec2020|xyz)/gi;
// The CSS named colours (CSS Color 4), every one: transparent, currentColor
// and the system colours (Canvas, CanvasText, …) aren't among them.
export const NAMED_COLOURS = new Set(`aliceblue antiquewhite aqua aquamarine azure beige bisque black blanchedalmond blue
  blueviolet brown burlywood cadetblue chartreuse chocolate coral cornflowerblue cornsilk crimson cyan darkblue darkcyan
  darkgoldenrod darkgray darkgreen darkgrey darkkhaki darkmagenta darkolivegreen darkorange darkorchid darkred darksalmon
  darkseagreen darkslateblue darkslategray darkslategrey darkturquoise darkviolet deeppink deepskyblue dimgray dimgrey
  dodgerblue firebrick floralwhite forestgreen fuchsia gainsboro ghostwhite gold goldenrod gray green greenyellow grey
  honeydew hotpink indianred indigo ivory khaki lavender lavenderblush lawngreen lemonchiffon lightblue lightcoral
  lightcyan lightgoldenrodyellow lightgray lightgreen lightgrey lightpink lightsalmon lightseagreen lightskyblue
  lightslategray lightslategrey lightsteelblue lightyellow lime limegreen linen magenta maroon mediumaquamarine
  mediumblue mediumorchid mediumpurple mediumseagreen mediumslateblue mediumspringgreen mediumturquoise
  mediumvioletred midnightblue mintcream mistyrose moccasin navajowhite navy oldlace olive olivedrab orange orangered
  orchid palegoldenrod palegreen paleturquoise palevioletred papayawhip peachpuff peru pink plum powderblue purple
  rebeccapurple red rosybrown royalblue saddlebrown salmon sandybrown seagreen seashell sienna silver skyblue
  slateblue slategray slategrey snow springgreen steelblue tan teal thistle tomato turquoise violet wheat white
  whitesmoke yellow yellowgreen`.split(/\s+/));
// A property whose value is, or holds, a colour (a custom property may).
const COLOUR_PROPS = String.raw`color|background(?:-color|-image)?|border(?:-(?:top|right|bottom|left|block|inline)(?:-(?:start|end))?)?(?:-color)?|outline(?:-color)?|fill|stroke|(?:box-|text-)?shadow|stop-color|flood-color|lighting-color|caret-color|accent-color|column-rule(?:-color)?|text-decoration(?:-color)?|scrollbar-color|(?:backdrop-)?filter|-webkit-text-fill-color|-webkit-text-stroke(?:-color)?|--[\w-]+`;
const COLOUR_PROP = new RegExp(`^(?:${COLOUR_PROPS})$`, 'i');
const CTX = new RegExp([
  String.raw`(?:^|[^\w-])(?:${COLOUR_PROPS})\s*:`,
  String.raw`\bstyle\s*=|\.style\b|setProperty\(|\b(?:fill|stroke)(?:Style)?\s*=|shadowColor|\bstop-color\s*=|\bcolor\s*=|light-dark\(|color-mix\(|gradient\(|drop-shadow\(`,
].join('|'), 'i');
const kebab = (s) => s.replace(/[A-Z]/g, (c) => `-${c.toLowerCase()}`);

// the extent of every var( … ) on a line: [{start, end, token, comma}]
function varsOf(line) {
  const out = [];
  for (let i = line.indexOf('var('); i >= 0; i = line.indexOf('var(', i + 4)) {
    let depth = 0, end = -1, comma = -1;
    for (let k = i + 3; k < line.length; k++) {
      if (line[k] === '(') depth++;
      else if (line[k] === ')') { if (--depth === 0) { end = k; break; } } else if (line[k] === ',' && depth === 1 && comma < 0) comma = k;
    }
    if (end < 0) end = line.length;
    out.push({ start: i, end, comma, token: line.slice(i + 4, comma < 0 ? end : comma).trim() });
  }
  return out;
}

// inFallback: the literal at p sits in the fallback of a var() — of a
// token theme.css defines (ok), or of anything else (a finding).
function fallbackOf(vars, p, tokens) {
  let best = null;
  for (const v of vars) if (v.comma >= 0 && p > v.comma && p < v.end && (!best || v.start > best.start)) best = v;
  if (!best) return 'none';
  return best.token in tokens ? 'known' : 'unknown';
}

// a string that holds nothing but the colour at [s, e)
const wholeString = (line, s, e) => {
  const q = line[s - 1];
  return (q === "'" || q === '"' || q === '`') && line[e] === q;
};

// spans(line, re, group): [start, end) of a regex group in each match
function spansOf(line, re, group) {
  const out = [];
  for (const m of line.matchAll(re)) {
    const v = m[group];
    if (v === undefined) continue;
    const s = m.index + m[0].lastIndexOf(v);
    out.push([s, s + v.length]);
  }
  return out;
}
const inSpans = (spans, p) => spans.some(([s, e]) => p >= s && p < e);

// A mask declaration's value: alpha only, never a colour anyone sees.
const maskSpans = (line) => [
  ...spansOf(line, /(?:^|[^\w-])(?:-webkit-)?mask(?:-[a-z-]+)?\s*:\s*([^;}]*)/gi, 1),
  ...spansOf(line, /\b(?:[Ww]ebkitMask|mask)[A-Za-z]*\s*[:=]\s*(['"`])((?:(?!\1).)*)\1/g, 2),
];

// The SVG data: URIs on a line, %-escaped (a hex colour as %23…): each one's
// payload [start, end) and text, up to the quote it opened with (or the
// url( … )'s close). A base64 one can't be read and isn't listed.
function dataSvgs(line) {
  const out = [];
  for (let at = line.indexOf('data:image/svg+xml'); at >= 0; at = line.indexOf('data:image/svg+xml', at + 1)) {
    const comma = line.indexOf(',', at);
    if (comma < 0) break;
    if (/base64/i.test(line.slice(at, comma))) continue;
    const q = line[at - 1];
    let end = line.indexOf(q === '"' || q === "'" || q === '`' ? q : ')', comma + 1);
    if (end < 0) end = line.length;
    out.push({ start: comma + 1, end, text: line.slice(comma + 1, end) });
  }
  return out;
}

// The values a line gives to colour-bearing properties, by where they
// stand: a declaration (CSS, style="", a lit css`` template, a JS style
// object's 'value'), a .style assignment, setProperty, a canvas's
// fillStyle/strokeStyle/shadowColor, an SVG or HTML colour attribute.
// [{start, end}] in the line.
function colourValueSpans(line) {
  const out = [];
  for (const m of line.matchAll(/(?:^|[\s;{"'`(,])(-{0,2}[a-zA-Z][\w-]*)\s*:\s*(['"`]?)([^;{}"'`]*)/g)) {
    if (!COLOUR_PROP.test(kebab(m[1]))) continue;
    const s = m.index + m[0].length - m[3].length;
    out.push([s, s + m[3].length]);
  }
  for (const m of line.matchAll(/\.style\.([a-zA-Z]+)\s*=\s*(['"`])((?:(?!\2).)*)\2/g)) {
    if (!COLOUR_PROP.test(kebab(m[1]))) continue;
    const s = m.index + m[0].length - 1 - m[3].length;
    out.push([s, s + m[3].length]);
  }
  for (const m of line.matchAll(/setProperty\(\s*(['"`])([\w-]+)\1\s*,\s*(['"`])((?:(?!\3).)*)\3/g)) {
    if (!COLOUR_PROP.test(m[2])) continue;
    const s = m.index + m[0].length - 1 - m[4].length;
    out.push([s, s + m[4].length]);
  }
  out.push(...spansOf(line, /\b(?:fillStyle|strokeStyle|shadowColor)\s*=\s*(['"`])((?:(?!\1).)*)\1/g, 2));
  out.push(...spansOf(line, /(?:^|[\s<])(?:fill|stroke|color|stop-color|flood-color|lighting-color|bgcolor)\s*=\s*(['"])((?:(?!\1).)*)\1/gi, 2));
  return out;
}

function colourFindings(line, tokens) {
  const ctx = CTX.test(line);
  const vars = varsOf(line);
  const masks = maskSpans(line);
  const svgs = dataSvgs(line);
  const dataSpans = svgs.map((d) => [d.start, d.end]);
  const out = [];
  const consider = (lit, s, e, named) => {
    if (inSpans(masks, s) || inSpans(dataSpans, s)) return; // a mask's alpha; a data: URI's, below
    const fb = fallbackOf(vars, s, tokens);
    if (fb === 'known') return;
    if (fb === 'unknown' || named || ctx || wholeString(line, s, e)) out.push(lit);
  };
  for (const m of line.matchAll(HEX)) {
    if (/querySelector|getElementById|location\.hash|href\s*=|\bid\s*=/.test(line) && !ctx) continue;
    consider(m[0], m.index, m.index + m[0].length, false);
  }
  for (const m of line.matchAll(FUNC)) {
    const open = line.indexOf('(', m.index);
    let depth = 0, end = open;
    for (; end < line.length; end++) { if (line[end] === '(') depth++; else if (line[end] === ')' && --depth === 0) break; }
    const lit = line.slice(m.index, end + 1);
    if (/var\(/.test(lit) && !/\d/.test(lit.replace(/var\([^)]*\)/g, ''))) continue; // rgb(var(--x)) and friends
    consider(lit, m.index, end + 1, false);
  }
  // a named colour, where a colour-bearing property's value stands
  for (const [s, e] of colourValueSpans(line)) {
    for (const m of line.slice(s, e).matchAll(/(?<![\w.#$/-])[A-Za-z]+(?![\w-])/g)) {
      if (NAMED_COLOURS.has(m[0].toLowerCase())) consider(m[0], s + m.index, s + m.index + m[0].length, true);
    }
  }
  // what an SVG data: URI draws (a mask's draws alpha only)
  for (const d of svgs) {
    if (inSpans(masks, d.start)) continue;
    let svg = d.text;
    try { svg = decodeURIComponent(svg); } catch { svg = svg.replace(/%23/gi, '#'); }
    for (const h of svg.matchAll(HEX)) out.push(`${h[0]} (in a data: URI)`);
    for (const f of svg.matchAll(FUNC)) out.push(`${f[0]}… (in a data: URI)`);
    for (const a of svg.matchAll(/(?:fill|stroke|stop-color|color)\s*[=:]\s*['"]?([A-Za-z]+)/g)) {
      if (NAMED_COLOURS.has(a[1].toLowerCase())) out.push(`${a[1]} (in a data: URI)`);
    }
  }
  return out;
}

// top-level (paren-aware) whitespace split
function splitTop(v) {
  const parts = [];
  let depth = 0, cur = '';
  for (const c of v) {
    if (c === '(') depth++;
    if (c === ')') depth--;
    if (/[\s/]/.test(c) && depth === 0) { if (cur) parts.push(cur); cur = ''; } else cur += c;
  }
  if (cur) parts.push(cur);
  return parts;
}

const radiusOK = (v) => {
  if (v.includes('${')) return true; // a template expression: not a literal
  const parts = splitTop(v.replace(/!important/, '').trim());
  return parts.length > 0 && parts.every((p) => /^0(?:\.0+)?(?:px|%|em|rem)?$/.test(p) || /^var\(--bx-radius\b/.test(p) || /^(inherit|initial|unset|revert)$/.test(p));
};

function radiusFindings(line) {
  const out = [];
  for (const m of line.matchAll(/(?:^|[^\w-])border(?:-[a-z]+)*-radius\s*:\s*([^;}"'`\n]+)/gi)) if (!radiusOK(m[1].trim())) out.push(m[1].trim());
  for (const m of line.matchAll(/\bborderRadius\s*[:=]\s*(['"`])([^'"`]*)\1/g)) if (!radiusOK(m[2].trim())) out.push(m[2].trim());
  for (const m of line.matchAll(/\bborderRadius\s*[:=]\s*(\d+(?:\.\d+)?)\b/g)) if (Number(m[1]) !== 0) out.push(m[1]);
  // an SVG rect's corners (rx/ry, attribute or property)
  for (const m of line.matchAll(/(?:^|[\s<;{"'`])(rx|ry)\s*=\s*(['"])\s*([^'"]*?)\s*\2/g)) if (!/^0(?:\.0+)?(?:px)?$/.test(m[3])) out.push(`${m[1]}=${m[3]}`);
  for (const m of line.matchAll(/(?:^|[\s;{"'`])(rx|ry)\s*:\s*([^;}"'`\n]+)/g)) if (!radiusOK(m[2].trim())) out.push(`${m[1]}: ${m[2].trim()}`);
  return out;
}

// without every var(…) (a token, or a token with its fallback)
function withoutVars(v) {
  let out = '';
  for (let i = 0; ;) {
    const at = v.indexOf('var(', i);
    if (at < 0) return out + v.slice(i);
    let depth = 0, k = at + 3;
    for (; k < v.length; k++) { if (v[k] === '(') depth++; else if (v[k] === ')' && --depth === 0) break; }
    out += v.slice(i, at) + ' ';
    i = k + 1;
  }
}

const FAMILY = /["'][^"']*["']|\b(?:system-ui|-apple-system|BlinkMacSystemFont|sans-serif|serif|monospace|cursive|fantasy|ui-monospace|ui-sans-serif|ui-serif|ui-rounded|Menlo|Monaco|Consolas|Courier(?: New)?|Arial|Helvetica(?: Neue)?|Segoe UI|Segoe|Roboto|Inter|SF ?Mono|SFMono-Regular|Ubuntu|Cantarell|Noto Sans|Georgia|Times(?: New Roman)?|Verdana|Tahoma|Liberation Mono|DejaVu Sans(?: Mono)?|Fira (?:Code|Mono|Sans))\b/;

function fontValues(line) {
  const vals = [];
  for (const m of line.matchAll(/(?:^|[^\w-])font(?:-family)?\s*:\s*([^;}`\n]*)/gi)) vals.push(m[1]);
  for (const m of line.matchAll(/\b(?:fontFamily|\.font)\s*[:=]\s*(['"`])((?:(?!\1).)*)\1/g)) vals.push(m[2]);
  return vals;
}

function fontFindings(line) {
  const out = [];
  for (const v of fontValues(line)) {
    const rest = withoutVars(v);
    const m = FAMILY.exec(rest);
    if (m && !/^\s*(inherit|initial|unset)\s*$/.test(rest)) out.push(m[0]);
  }
  return out;
}

// tooSmall(size) → the size as written when it is under 13px ('' when it
// isn't, or isn't a size): px (or unitless: an SVG attribute, fontSize),
// pt, a size relative to the text it sits in under 0.9 (under 12px at the
// 13px UI size; 12px meta is the --bx-font-meta token), and the small
// keywords.
const SMALL_WORDS = new Set(['xx-small', 'x-small', 'smaller']);
export function tooSmall(size) {
  const t = String(size).trim().toLowerCase();
  if (SMALL_WORDS.has(t)) return t;
  const m = /^(\d*\.?\d+)(px|pt|em|rem|%)?$/.exec(t);
  if (!m || Number(m[1]) === 0) return '';
  const n = Number(m[1]);
  switch (m[2]) {
    case 'pt': return (n * 4) / 3 < 13 ? t : '';
    case 'em': case 'rem': return n < 0.9 ? t : '';
    case '%': return n < 90 ? t : '';
    default: return n < 13 ? (m[2] ? t : `${t}px`) : '';
  }
}

// sizeParts(value, tokens) → a size value's parts, a var() of a token
// theme.css doesn't define replaced by its fallback's (a var() of one it
// does define is left out: theme-fallbacks keeps its fallback Night's)
function sizeParts(v, tokens) {
  const out = [];
  for (const p of splitTop(v)) {
    const vm = /^var\(\s*(--[\w-]+)\s*(?:,([\s\S]*))?\)$/.exec(p);
    if (vm) { if (!(vm[1] in tokens) && vm[2] !== undefined) out.push(...sizeParts(vm[2], tokens)); continue; }
    out.push(p);
  }
  return out;
}
const SIZE = /^(?:\d*\.?\d+(?:px|pt|em|rem|%)|xx-small|x-small|small|medium|large|x-large|xx-large|xxx-large|smaller|larger)$/i;

function smallFindings(line, tokens = {}) {
  const out = [];
  const add = (s) => { const t = tooSmall(s); if (t) out.push(t); };
  for (const m of line.matchAll(/(?:^|[^\w-])font-size\s*:\s*([^;}"'`\n]+)/gi)) for (const p of sizeParts(m[1].replace(/!important/, ''), tokens)) add(p);
  for (const m of line.matchAll(/\bfont-size\s*=\s*["']?(\d*\.?\d+(?:px|pt|em|%)?)/gi)) add(m[1]);
  // the font shorthand: its size is the first part that is a size
  for (const m of line.matchAll(/(?:^|[^\w-])font\s*:\s*([^;}`\n]*)|\.font\s*=\s*(['"`])((?:(?!\2).)*)\2/gi)) {
    const v = m[1] ?? m[3] ?? '';
    const size = sizeParts(v.replace(/['"]/g, ' '), tokens).find((p) => SIZE.test(p));
    if (size) add(size);
  }
  for (const m of line.matchAll(/\bfontSize\s*[:=]\s*['"`]?(\d*\.?\d+(?:px|pt|em|rem|%)?)/g)) add(m[1]);
  return out;
}

// the audit's pictographs (emoji.py), an emoji presentation selector, and
// \u{1F…} / surrogate escapes in source
const EMOJI = /.\uFE0F|[\u{1F300}-\u{1FAFF}\u2614\u2615\u26A0\u26A1\u26D4\u2705\u274C\u2B50\u23F3\u231B]|\\u\{1F[0-9A-Fa-f]{3}\}|\\uD83[C-E]\\uD[C-F][0-9A-Fa-f]{2}/gu;
// The text glyphs plans' §1.6 replaces with drawn ones: an icon set in
// whatever font has the character (✕ ✖ ⋯ ☰ ⚙ ✉ ✎ ✏ ★ ☆ ⏵ ⏸ ⏹ ▣ □ ⧉ ▤ ⇄ ⇋ ⇈
// ⟲ ↻ ⎇ ● ▸ ▾ ✓ ✔ ℹ). Typography (– − « » ‹ › → ×) is not among them.
export const GLYPHS = /[✕✖⋯☰⚙✉✎✏★☆⏵⏸⏹▣□⧉▤⇄⇋⇈⟲↻⎇●▸▾✓✔ℹ]/gu;
function emojiFindings(line) {
  const out = [], taken = [];
  for (const m of line.matchAll(EMOJI)) { out.push(m[0]); taken.push([m.index, m.index + m[0].length]); }
  for (const m of line.matchAll(GLYPHS)) if (!inSpans(taken, m.index)) out.push(`${m[0]} (a text glyph: draw <bx-icon>)`);
  return out;
}

// a middle dot as a separator in UI text, however it is written: the
// character, an HTML entity, a JS/CSS escape
const MIDDOT = /\u00B7|&middot;|&#183;|&#x0*b7;|\\u00b7|\\u\{0*b7\}|\\xb7|\\0*b7(?![0-9a-f])/gi;
function middotFindings(line) {
  return [...line.matchAll(MIDDOT)].map((m) => `${m[0]} (two facts are two elements, or one sentence)`);
}

// the workspace's own chrome, the only place a pane's shade or gradient is drawn (D400)
const CHROME = /^(web\/(?!xb\/)|workspace-template\/shell\/)/;
export function paneFindings(line, file) {
  if (CHROME.test(file)) return [];
  return [...line.matchAll(/--bx-pane-[\w-]+/g)].map((m) => `${m[0]} (a pane of the workspace's chrome; a tile's surfaces are flat: --bx-panel, --bx-panel-2)`);
}

const LINE_CHECKS = { colour: colourFindings, radius: radiusFindings, font: fontFindings, small: smallFindings, emoji: emojiFindings, middot: middotFindings, pane: (line, tokens, file) => paneFindings(line, file) };

// ---- tracking: a role's font comes with its letter-spacing (D305) ---------

// The role a font / font-family value sets, '' for none: the first token
// that names one (the mono stack over a size token beside it), 'inherit'
// for `font: inherit`.
const ROLE_TOKENS = [
  ['micro', /--bx-font-micro(?![\w-])/], ['meta', /--bx-font-meta(?![\w-])/], ['body', /--bx-font-body(?![\w-])/],
  ['hero', /--bx-font-hero(?![\w-])/], ['heading', /--bx-font-heading(?![\w-])|--bx-display(?![\w-])/],
  ['code', /--bx-font-code(?![\w-])|--bx-mono(?![\w-])/],
  ['ui', /--bx-font(?:-ui|-title|-number)?(?![\w-])|--bx-sans(?![\w-])/],
];
export function roleOf(value) {
  if (/^\s*inherit\s*(?:!important\s*)?$/.test(value)) return 'inherit';
  for (const [role, re] of ROLE_TOKENS) if (re.test(value)) return role;
  return '';
}
export const trackingOf = (role) => (role === 'inherit' ? 'inherit' : `var(--bx-tracking-${role})`);

// The rule around the declaration at s[at]: [from, to) of the innermost
// { … } when what stands between its brace and the declaration reads as
// declarations; else the inline style or the string it is written in.
function ruleAround(s, at) {
  let depth = 0, open = -1;
  for (let k = at - 1; k >= 0; k--) {
    if (s[k] === '}') depth++;
    else if (s[k] === '{') { if (depth === 0) { open = k; break; } depth--; }
  }
  if (open >= 0 && s[open - 1] !== '$') {
    const before = s.slice(open + 1, at).replace(/\$\{[^{}]*\}/g, '').replace(/(["'])(?:\\.|(?!\1)[^\\\n])*\1/g, '').replace(/url\([^)]*\)/g, '');
    if (!/[<=]/.test(before)) {
      let d = 0, close = s.length;
      for (let k = open + 1; k < s.length; k++) {
        if (s[k] === '{') d++;
        else if (s[k] === '}') { if (d === 0) { close = k; break; } d--; }
      }
      return [open + 1, close];
    }
  }
  // not a rule: the style attribute, or the string, the declaration is
  // written in (to its closing quote); its line where there is neither
  const from = s.lastIndexOf('\n', at - 1) + 1;
  const nl = s.indexOf('\n', at);
  const to = nl < 0 ? s.length : nl;
  let q = -1;
  const attr = [...s.slice(from, at).matchAll(/style\s*=\s*(["'`])/g)].at(-1);
  if (attr) {
    const k = from + attr.index + attr[0].length - 1;
    if (s.indexOf(attr[1], k + 1) >= at || s.indexOf(attr[1], k + 1) < 0) q = k;
  }
  if (q < 0) for (let k = at - 1; k >= from; k--) if (s[k] === '"' || s[k] === "'" || s[k] === '`') { q = k; break; }
  if (q < 0) return [from, to];
  const e = s.indexOf(s[q], at);
  return [q + 1, e < 0 || e > to ? to : e];
}

// A rule's own text: nested blocks (and ${…}) blanked.
function ownText(s, from, to) {
  let out = '', depth = 0;
  for (let k = from; k < to; k++) {
    if (s[k] === '{') depth++;
    if (depth === 0) out += s[k];
    if (s[k] === '}') depth = Math.max(0, depth - 1);
  }
  return out;
}

// roleFonts(stripped) → every declaration that sets a role's font:
// {at, end, prop, value, role, spaced, rule: [from, to), tracked}. `end` is
// where the declaration ends (after its `;` when it has one, `semi`);
// `tracked` is whether its rule declares a letter-spacing.
export function roleFonts(s) {
  const out = [];
  for (const m of s.matchAll(/(^|[^\w-])(font(?:-family)?)(\s*):(\s*)/g)) {
    const at = m.index + m[1].length;
    const vStart = m.index + m[0].length;
    let k = vStart, paren = 0;
    for (; k < s.length; k++) {
      const c = s[k];
      if (c === '(') paren++;
      else if (c === ')') { if (paren === 0) break; paren--; }
      else if (paren === 0 && (c === ';' || c === '}' || c === '"' || c === "'" || c === '`' || c === '<' || c === '\n')) break;
    }
    const value = s.slice(vStart, k);
    const role = roleOf(value);
    if (!role) continue;
    const semi = s[k] === ';';
    const rule = ruleAround(s, at);
    out.push({ at, end: semi ? k + 1 : vStart + value.trimEnd().length, semi, prop: m[2], value: value.trim(), role, spaced: m[4] !== '', rule,
      tracked: /(^|[^\w-])letter-spacing\s*:/.test(ownText(s, rule[0], rule[1])) });
  }
  return out;
}

// One finding a rule: its first font declaration, and the tracking of the
// role the rule ends up in (the mono stack over a size token's role).
export function trackingFindings(stripped) {
  const lineAt = (i) => stripped.slice(0, i).split('\n').length;
  const rules = new Map();
  for (const d of roleFonts(stripped)) {
    if (d.tracked) continue;
    const key = `${d.rule[0]}:${d.rule[1]}`;
    if (!rules.has(key)) rules.set(key, []);
    rules.get(key).push(d);
  }
  return [...rules.values()].map((ds) => {
    const d = ds[0];
    const named = ds.filter((x) => x.role !== 'inherit');
    const role = named.some((x) => x.role === 'code') ? 'code' : named.length ? named.at(-1).role : 'inherit';
    return {
      line: lineAt(d.at),
      literal: `${d.prop}: ${d.value.length > 48 ? `${d.value.slice(0, 45)}…` : d.value} without a letter-spacing in its rule (letter-spacing: ${trackingOf(role)})`,
    };
  });
}

// ---- contrast (plans' §1.4) ----------------------------------------------

function rgbOf(hex) {
  const h = hex.replace('#', '');
  const full = h.length === 3 ? h.split('').map((c) => c + c).join('') : h.slice(0, 6);
  return [0, 2, 4].map((k) => parseInt(full.slice(k, k + 2), 16) / 255);
}
const lum = (hex) => {
  const [r, g, b] = rgbOf(hex).map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
};
export const ratio = (a, b) => { const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };

// [foreground, background, threshold, themes]: text 4.5, UI parts 3.
const T = 4.5, UI = 3;
const BOTH = ['Night', 'Day'];
export const PAIRS = [
  ...['--bx-panel', '--bx-panel-2'].flatMap((bg) => ['--bx-text', '--bx-muted'].map((fg) => [fg, bg, T, BOTH])),
  ...['--bx-panel', '--bx-panel-2', '--bx-hover'].map((bg) => ['--bx-subtle', bg, T, BOTH]),
  ['--bx-text', '--bx-hover', T, BOTH], ['--bx-text', '--bx-sidebar', T, BOTH], ['--bx-muted', '--bx-sidebar', T, BOTH],
  ['--bx-accent', '--bx-panel', T, BOTH], ['--bx-link', '--bx-panel', T, BOTH], ['--bx-accent-ink', '--bx-accent', T, BOTH],
  ['--bx-accent-ink', '--bx-accent-hover', T, BOTH], ['--bx-selection-text', '--bx-selection', T, BOTH],
  ...['--bx-ok', '--bx-warn', '--bx-danger', '--bx-info'].flatMap((s) => [[s, '--bx-panel', T, BOTH], [s, `${s}-bg`, T, BOTH]]),
  ['--bx-focus', '--bx-panel', UI, BOTH], ['--bx-focus', '--bx-focus-gap', UI, BOTH], ['--bx-border-strong', '--bx-panel', UI, BOTH],
  ['--bx-part', '--bx-panel', UI, BOTH],
  ['--bx-title-text', '--bx-titlebar', T, BOTH], ['--bx-title-text', '--bx-titlebar-active', T, BOTH], ['--bx-title-text-inactive', '--bx-titlebar', T, BOTH],
  ['--bx-muted', '--bx-titlebar', T, BOTH],
  ...['--bx-pane-side', '--bx-pane-side-to', '--bx-control-hover'].map((bg) => ['--bx-pane-side-item', bg, T, BOTH]),
  ...['--bx-pane-side', '--bx-pane-side-to', '--bx-pane-bar', '--bx-pane-bar-to'].map((bg) => ['--bx-pane-side-quiet', bg, T, BOTH]),
  // the workspace's panes (D400): text and muted text at both ends of each gradient, on a menu's hover, and the strip beside them
  ...['bar', 'side', 'nav', 'menu'].flatMap((p) => ['', '-to']
    .flatMap((end) => ['--bx-text', '--bx-muted'].map((fg) => [fg, `--bx-pane-${p}${end}`, T, BOTH]))),
  ['--bx-text', '--bx-pane-menu-hover', T, BOTH], ['--bx-muted', '--bx-pane-menu-hover', T, BOTH], ['--bx-danger', '--bx-pane-menu-hover', T, BOTH],
  ['--bx-danger', '--bx-pane-menu', T, BOTH], ['--bx-danger', '--bx-pane-menu-to', T, BOTH],
  ['--bx-window-border', '--bx-bg', UI, ['Night']], ['--bx-window-border-active', '--bx-bg', UI, BOTH],
  ['--bx-close-hover-ink', '--bx-close-hover', T, BOTH], ['--bx-elevated-ink', '--bx-elevated-bg', T, BOTH],
  // an act that destroys (D353): text on a danger fill, the hazard band's word on its dark, its two stripes told apart
  ['--bx-danger-ink', '--bx-danger', T, BOTH], ['--bx-hazard-ink', '--bx-hazard-dark', T, BOTH], ['--bx-danger', '--bx-hazard-dark', UI, BOTH],
  ...['keyword', 'string', 'number', 'comment', 'function', 'type', 'attr', 'builtin', 'deletion', 'addition'].flatMap((s) =>
    ['--bx-code-bg', '--bx-panel-2', '--bx-selection', '--bx-diff-add-bg', '--bx-diff-del-bg', '--bx-diff-hunk-bg'].map((bg) => [`--bx-syn-${s}`, bg, T, BOTH])),
  ['--bx-diff-add', '--bx-diff-add-bg', T, BOTH], ['--bx-diff-del', '--bx-diff-del-bg', T, BOTH], ['--bx-diff-hunk', '--bx-diff-hunk-bg', T, BOTH],
  ['--bx-diff-context', '--bx-code-bg', T, BOTH],
  ['--bx-term-fg', '--bx-term-bg', T, BOTH], ['--bx-term-cursor', '--bx-term-bg', UI, BOTH], ['--bx-term-cursor-ink', '--bx-term-cursor', T, BOTH],
  ...['red', 'green', 'yellow', 'blue', 'magenta', 'cyan'].map((c) => [`--bx-term-${c}`, '--bx-term-bg', T, BOTH]),
  ['--bx-term-white', '--bx-term-bg', T, ['Night']], ['--bx-term-black', '--bx-term-bg', T, ['Day']],
];

// A document that didn't opt in: Night with the old names' old values,
// which its status colours follow (theme.css's bx-compat block). They are
// the colours such a document had before Base Two, kept so white text in
// a fill of one reads as it did: as text on the panel they hold 4.5:1; on
// panel-2 and on their own tints the old red reads 4.26:1 and 4.06:1 (3.80
// and 3.77 on the old panels, before Base Two), so those are held to 3:1 —
// the floor those pairs have always had, never lower.
export const COMPAT_PAIRS = [
  ...['--bx-ok', '--bx-warn', '--bx-danger', '--bx-info'].flatMap((s) => [[s, '--bx-panel', T, ['Compat']], [s, '--bx-panel-2', UI, ['Compat']], [s, `${s}-bg`, UI, ['Compat']]]),
  ['--bx-close-hover-ink', '--bx-close-hover', T, ['Compat']],
];

// the theme's Day values (theme-fallbacks' dayTokens: Night with the first
// Day block over it, resolved together); kept for callers of the old name
export const dayTokens = (css) => themeDay(css);

export function contrastFindings(css) {
  const night = readTheme(css).tokens;
  const themes = { Night: night, Day: themeDay(css), Compat: compatTokens(css) };
  const lineOf = (name) => { const i = css.indexOf(`${name}:`); return i < 0 ? 1 : css.slice(0, i).split('\n').length; };
  const out = [];
  for (const [fg, bg, min, which] of [...PAIRS, ...COMPAT_PAIRS]) {
    for (const t of which) {
      const a = themes[t][fg], b = themes[t][bg];
      if (!/^#[0-9a-f]{3,8}$/i.test(a ?? '') || !/^#[0-9a-f]{3,8}$/i.test(b ?? '')) {
        out.push({ line: lineOf(fg), literal: `${fg} on ${bg} (${t}): not two opaque colours (${a} / ${b})` });
        continue;
      }
      const r = ratio(a, b);
      if (r < min) out.push({ line: lineOf(fg), literal: `${fg} on ${bg} (${t}) ${r.toFixed(2)} < ${min}` });
    }
  }
  return out;
}

// ---- the allowlist and theme-ok ------------------------------------------

const globRe = (g) => new RegExp(`^${g.split('**').map((s) => s.split('*').map((t) => t.replace(/[.+?^${}()|[\]\\]/g, '\\$&')).join('[^/]*')).join('.*')}$`);

export function readAllow(text) {
  const rules = [];
  text.split('\n').forEach((raw, i) => {
    const line = raw.trim();
    if (!line || line.startsWith('#')) return;
    const m = /^(\S+)\s+(\S+)\s+(\S.*)$/.exec(line);
    if (!m) throw new Error(`hack/theme-allow.txt:${i + 1}: want '<path-glob>  <checks>  <reason>'`);
    const checks = m[2] === '*' ? CHECKS : m[2].split(',');
    for (const c of checks) if (!CHECKS.includes(c)) throw new Error(`hack/theme-allow.txt:${i + 1}: unknown check ${c} (${CHECKS.join(', ')})`);
    rules.push({ glob: m[1], re: globRe(m[1]), checks: new Set(checks), reason: m[3] });
  });
  return rules;
}

const THEME_OK = /theme-ok:\s*\S/;

// ---- files ----------------------------------------------------------------

function* walk(dir, isGo, swift) {
  let names;
  try { names = readdirSync(dir); } catch { return; }
  for (const name of names) {
    if (name.startsWith('.') || (swift ? SWIFT_SKIP.test(name) || name === 'node_modules' : SKIP_DIRS.has(name))) continue;
    const p = join(dir, name);
    const st = statSync(p);
    if (st.isDirectory()) { if (!isGo) yield* walk(p, isGo, swift); continue; }
    if (wanted(p)) yield p;
  }
}
const wanted = (p) => {
  if (p.endsWith('.test.mjs') || p.endsWith('_test.go')) return false;
  if (extname(p) === '.go') return GO_DIRS.test(p);
  if (extname(p) === '.swift') return /(^|\/)native\/ios\//.test(p) && !SWIFT_SKIP.test(p.replace(/^.*?native\/ios\//, ''));
  return ['.js', '.mjs', '.html', '.css'].includes(extname(p)) && !/(^|\/)native\/ios\//.test(p);
};

export function* lintFiles(root, paths = []) {
  const inputs = paths.length ? paths.map((p) => resolve(p)) : TREES.map((t) => join(root, t));
  const seen = new Set();
  for (const p of inputs) {
    let st;
    try { st = statSync(p); } catch { continue; }
    const rel = relative(root, p);
    const files = st.isDirectory() ? walk(p, GO_DIRS.test(`${rel}/x.go`), rel === 'native/ios' || rel.startsWith('native/ios/')) : wanted(p) ? [p] : [];
    for (const f of files) if (!seen.has(f)) { seen.add(f); yield f; }
  }
}

// ---- the run ---------------------------------------------------------------

// lint({root, paths, checks, css, allow}) → [{file, line, check, literal}]
export function lint({ root = ROOT, paths = [], checks = CHECKS, css, allow = [] } = {}) {
  css ??= readFileSync(join(root, 'web', 'theme.css'), 'utf8');
  const tokens = readTheme(css).tokens;
  const findings = [];
  const allowed = (file, check) => allow.some((r) => r.re.test(file) && r.checks.has(check));
  for (const abs of lintFiles(root, paths)) {
    const file = relative(root, abs);
    const src = readFileSync(abs, 'utf8');
    const raw = src.split('\n');
    const lines = strip(abs, src).split('\n');
    // theme-ok on the line itself; on the line before only when that line
    // is the comment alone (else it is that line's reason, not this one's)
    const ok = (i) => THEME_OK.test(raw[i]) || (i > 0 && THEME_OK.test(raw[i - 1]) && !lines[i - 1].trim());
    const only = MIDDOT_ONLY.test(file); // UI text in Go and the app's Swift: the middot check alone
    lines.forEach((line, i) => {
      if (!line.trim()) return;
      if (ok(i)) return;
      for (const check of checks) {
        if (!LINE_CHECKS[check] || allowed(file, check) || (only && check !== 'middot')) continue;
        for (const literal of LINE_CHECKS[check](line, tokens, file)) findings.push({ file, line: i + 1, check, literal });
      }
    });
    if (checks.includes('tracking') && !allowed(file, 'tracking') && !only) {
      for (const f of trackingFindings(lines.join('\n'))) if (!ok(f.line - 1)) findings.push({ file, check: 'tracking', ...f });
    }
  }
  if (checks.includes('contrast') && !allowed('web/theme.css', 'contrast')) {
    for (const f of contrastFindings(css)) findings.push({ file: 'web/theme.css', check: 'contrast', ...f });
  }
  return findings;
}

function main(argv) {
  const opt = (name) => { const i = argv.indexOf(name); return i >= 0 ? argv.splice(i, 2)[1] : undefined; };
  const checksArg = opt('--checks');
  const themeArg = opt('--theme');
  const checks = checksArg ? checksArg.split(',') : CHECKS;
  for (const c of checks) if (!CHECKS.includes(c)) { console.error(`theme-lint: unknown check ${c} (${CHECKS.join(', ')})`); process.exit(2); }
  const allow = readAllow(readFileSync(join(ROOT, 'hack', 'theme-allow.txt'), 'utf8'));
  const css = themeArg ? readFileSync(themeArg, 'utf8') : undefined;
  const findings = lint({ paths: argv.filter((a) => !a.startsWith('--')), checks, css, allow });
  for (const f of findings) console.error(`${f.file}:${f.line}: ${f.check}: ${f.literal}`);
  const by = Object.fromEntries(CHECKS.map((c) => [c, findings.filter((f) => f.check === c).length]));
  const counts = CHECKS.filter((c) => checks.includes(c)).map((c) => `${c} ${by[c]}`).join(', ');
  if (findings.length) {
    console.error(`theme-lint: ${findings.length} finding(s) (${counts}) — use the tokens (docs/frontend-kit.md §Theme), or give the line a reason: \`theme-ok: <why>\` or hack/theme-allow.txt (docs/maintenance.md)`);
    process.exit(1);
  }
  console.log(`theme-lint: no colour, radius, font, small type or emoji outside the tokens; no middle dot in UI text; no pane shade outside the workspace's chrome; every role's font has its tracking; the contrast pairs hold (${counts})`);
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) main(process.argv.slice(2));
