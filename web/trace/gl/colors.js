/**
 * trace/gl/colors.js — the theme's tokens as numbers a renderer can paint
 * with (/vendor/trace/gl/colors.js). Every colour is read at runtime from
 * /vendor/theme.css's custom properties, through a probe element (so a token
 * that is a var() or a color-mix() resolves too), and read again when the
 * appearance changes: nothing here holds a colour of its own.
 *
 * The part groups (shapes.js PART_GROUP) take the terminal's colours in the
 * documented order (docs/design.md: blue, magenta, cyan, green, yellow, …);
 * red is kept for what went wrong (a request re-sent from early on). Every
 * view pairs a colour with words in its legend: nothing depends on colour
 * alone.
 */

/** Each part group's token, and the words its legend gives it. */
export const GROUPS = Object.freeze([
  ['tools', '--bx-term-cyan', 'tool definitions'],
  ['sys', '--bx-term-blue', 'system prompt sections'],
  ['instr', '--bx-term-magenta', 'instruction files, MCP instructions'],
  ['summary', '--bx-term-bright-magenta', 'compaction summaries'],
  ['user', '--bx-term-green', 'the person\'s messages'],
  ['asst', '--bx-term-yellow', 'the agent\'s answers and tool calls'],
  ['result', '--bx-term-white', 'tool results'],
  ['stub', '--bx-term-bright-black', 'masked results (stubs)'],
  ['media', '--bx-term-bright-cyan', 'images'],
  ['other', '--bx-muted', 'other'],
]);
export const GROUP_INDEX = Object.freeze(Object.fromEntries(GROUPS.map((g, i) => [g[0], i])));

/** The surface and mark tokens a view paints with, by role. */
const ROLES = {
  bg: '--bx-panel', panel2: '--bx-panel-2', text: '--bx-text', muted: '--bx-muted', subtle: '--bx-subtle',
  border: '--bx-border', strong: '--bx-border-strong', accent: '--bx-accent', focus: '--bx-focus',
  bad: '--bx-danger', warn: '--bx-warn', ok: '--bx-term-green', blue: '--bx-term-blue',
  magenta: '--bx-term-magenta', cyan: '--bx-term-cyan', green: '--bx-term-green', yellow: '--bx-term-yellow',
};

/** "rgb(1, 2, 3)" / "rgba(1, 2, 3, 0.5)" / "color(srgb 0.1 0.2 0.3 / 0.5)" → [r, g, b, a] in 0..1, or null. */
export function parseColor(s) {
  s = String(s || '').trim();
  let m = /^rgba?\(\s*([\d.]+)[\s,]+([\d.]+)[\s,]+([\d.]+)(?:\s*[,/]\s*([\d.]+%?))?\s*\)$/.exec(s);
  if (m) return [m[1] / 255, m[2] / 255, m[3] / 255, alpha(m[4])];
  m = /^color\(srgb\s+([\d.]+)\s+([\d.]+)\s+([\d.]+)(?:\s*\/\s*([\d.]+%?))?\s*\)$/.exec(s);
  if (m) return [+m[1], +m[2], +m[3], alpha(m[4])];
  m = /^#([0-9a-f]{3,8})$/i.exec(s);
  if (m) {
    let h = m[1];
    if (h.length <= 4) h = [...h].map((c) => c + c).join('');
    const n = (i) => parseInt(h.slice(i, i + 2), 16) / 255;
    return [n(0), n(2), n(4), h.length === 8 ? n(6) : 1];
  }
  return null;
}
const alpha = (a) => (a === undefined ? 1 : a.endsWith('%') ? parseFloat(a) / 100 : +a);

/**
 * The palette as the element sees it: {role: [r, g, b, a]}, `groups` in
 * GROUPS' order, and `css` the same as CSS strings (for a canvas 2D).
 */
export function readPalette(el) {
  const doc = el.ownerDocument;
  const probe = doc.createElement('span');
  probe.style.position = 'absolute';
  probe.style.visibility = 'hidden';
  el.appendChild(probe);
  const read = (tok) => {
    probe.style.color = `var(${tok})`;
    return getComputedStyle(probe).color;
  };
  const out = { css: {}, groups: [], groupCss: [] };
  try {
    for (const [role, tok] of Object.entries(ROLES)) {
      const css = read(tok);
      out.css[role] = css;
      out[role] = parseColor(css) || [0.5, 0.5, 0.5, 1];
    }
    for (const [, tok] of GROUPS) {
      const css = read(tok);
      out.groupCss.push(css);
      out.groups.push(parseColor(css) || out.muted);
    }
  } finally { probe.remove(); }
  out.dark = luminance(out.bg) < 0.4;
  return out;
}

export const luminance = (c) => 0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2];

/** a toward b by t (0: a, 1: b). */
export const mix = (a, b, t) => [a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t, a[2] + (b[2] - a[2]) * t, a[3] + (b[3] - a[3]) * t];

/** A colour as four bytes in one uint32 (little-endian RGBA), for an instance buffer. */
export function rgba8(c, a = c[3] ?? 1) {
  const b = (v) => Math.max(0, Math.min(255, Math.round(v * 255)));
  return (b(c[0]) | (b(c[1]) << 8) | (b(c[2]) << 16) | (b(a) << 24)) >>> 0;
}

/** A colour as a CSS string (for a canvas 2D: the value came from a token). */
// theme-ok: re-spells a colour read from a theme token (readPalette), with an alpha; no colour of its own
export const css = (c, a = c[3] ?? 1) => `rgb(${Math.round(c[0] * 255)} ${Math.round(c[1] * 255)} ${Math.round(c[2] * 255)} / ${a})`;
