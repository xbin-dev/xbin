// shell/modes.js — how a screen is arranged (D187, D193): its display mode
// and the screen-level layout the modes keep beside the tiles. Pure, so
// hack/modes.test.mjs runs it under node (`make js-test`).
//
// A screen's `mode` (a personal screen's in the layout pref, an org
// screen's on the server, admin-plane):
//   absent  Canvas — the grid, open to the right (every screen before D187)
//   fixed   Fixed width — the grid cut to 48 columns that stretch with the
//           window; each tile and block keeps its place there in `fixed`
//           (fixed-layout.js, D193)
//   doc     Document — rows that grow with their content (D187)
//   tiled   Tiled — one tile fills the screen, each next one splits a tile's
//           space in two (bspwm-like, D193); the tree is arrange.tiling
//           (tiling.js), the view shell-tiled.js
//   mobile  a screen of the xbin app's (D348), not a web screen at all: the
//           shell keeps it aside — never a tab, a tree row or a canvas —
//           and writes it back untouched on every save (splitScreens /
//           joinScreens below). It carries parked: true, so a shell from
//           before D348, which reads it as a canvas, shows it nowhere and
//           keeps it. Org mobile screens come in GET /screens' orgMobile,
//           which this shell doesn't read. Its editor is not this view's.
// Any other value reads as the canvas, so a screen saved by a newer shell
// still shows. Switching never rewrites the tiles: each mode reads its own
// fields, so switching back shows that mode exactly as it was.
//
// `arrange` (D193) is the screen-level part of the layout: {docWidth?: px —
// Document mode's column limit; tiling?: the Tiled mode's split tree}. It is
// content like the tiles: an org screen's travels in its draft and is
// published with them, under the same revision.

export const MODES = ['canvas', 'fixed', 'doc', 'tiled'];

// screenMode(screen) → one of MODES.
export const screenMode = (s) => (MODES.includes(s?.mode) ? s.mode : 'canvas');
// gridMode(mode): a mode drawn on the grid (Canvas or Fixed width).
export const gridMode = (m) => m === 'canvas' || m === 'fixed';

// arrangeOf(screen) → its arrange object, or {} — never anything but an object.
export const arrangeOf = (s) => (s?.arrange && typeof s.arrange === 'object' && !Array.isArray(s.arrange) ? s.arrange : {});

// layoutFields(screen): what a copy of a screen carries beside its tiles and
// blocks — its mode (absent for the canvas) and its arrange (when any).
export function layoutFields(s) {
  const m = screenMode(s), a = arrangeOf(s);
  return { ...(m !== 'canvas' ? { mode: m } : {}), ...(Object.keys(a).length ? { arrange: a } : {}) };
}

// The Layout menu's lines and the tab's glyph, in menu order.
export const MODE_INFO = {
  canvas: { label: 'Canvas', icon: 'grid', title: 'tiles anywhere on a grid, each its own size; the page grows to the right' },
  fixed: { label: 'Fixed width', icon: 'columns', title: 'the grid cut to 48 columns that stretch to the window: no sideways scrolling' },
  doc: { label: 'Document', icon: 'doc', title: 'a scrolling page of rows (1, 2 or 4 tiles wide); each tile grows to its content' },
  tiled: { label: 'Tiled', icon: 'tiling', title: 'one tile fills the screen; each next one splits a tile\'s space in two' },
};

// ---- Document mode's column limit (arrange.docWidth) ----
export const DOC_MIN_W = 480;
// docWidth(arrange) → the limit in px, or 0 (none: the full pane).
export const docWidth = (a) => (Number(a?.docWidth) >= DOC_MIN_W ? Math.round(Number(a.docWidth)) : 0);
// withDocWidth(arrange, w, pane) → arrange with the limit set — none when w
// reaches the pane's width (within 16px) or w is falsy.
export function withDocWidth(a, w, pane = Infinity) {
  const n = { ...(a ?? {}) };
  delete n.docWidth;
  if (w > 0 && w < pane - 16) n.docWidth = Math.max(DOC_MIN_W, Math.round(w));
  return n;
}

// ---- the xbin app's screens (D348) ----
export const MOBILE = 'mobile';
// isMobileScreen(screen): a screen of the xbin app's, never drawn here.
export const isMobileScreen = (s) => s?.mode === MOBILE;
// splitScreens(list) → {web, mobile}: the layout pref's screens as the shell
// holds them — the web ones it shows, the app's it keeps aside — each in
// its order.
export function splitScreens(list) {
  const all = Array.isArray(list) ? list : [];
  return { web: all.filter((s) => !isMobileScreen(s)), mobile: all.filter(isMobileScreen) };
}
// joinScreens(web, mobile): what a save writes — every web screen, then
// every one of the app's, untouched.
export const joinScreens = (web, mobile) => [...(web ?? []), ...(mobile ?? [])];

// screenIcon(screen) → its emoji, or '' when it has none or a value that
// isn't one emoji (at most SCREEN_ICON_MAX bytes): a pictograph with its
// presentation selector, skin tone, tags and joined pictographs, a flag, a
// keycap — the rule xbind applies to org screens (broker ValidScreenIcon).
export const SCREEN_ICON_MAX = 32;
const ICON_PART = '\\p{Extended_Pictographic}[\\uFE0E\\uFE0F]?[\\u{1F3FB}-\\u{1F3FF}]?(?:[\\u{E0020}-\\u{E007E}]+\\u{E007F})?'; // theme-ok: code points of the emoji rule (skin tones, tags), never an emoji in the UI
const ICON_RE = new RegExp(`^(?:\\p{Regional_Indicator}{2}|[#*0-9]\\uFE0F?\\u20E3|${ICON_PART}(?:\\u200D${ICON_PART})*)$`, 'u');
export function screenIcon(s) {
  const i = s?.icon;
  return typeof i === 'string' && i !== '' && new TextEncoder().encode(i).length <= SCREEN_ICON_MAX && ICON_RE.test(i) ? i : '';
}

/**
 * iconText(emoji) → how the chrome writes it, for the one-colour font it draws emoji in (--bx-emoji-font): without
 * U+FE0F, which has a browser take the system's colour font instead, and without a skin tone, which that font draws
 * alike. A flag that U+FE0F is part of keeps it: flags are the system's (hack/emoji-font.py).
 */
export const iconText = (e) => (/^[\u{1F3F3}\u{1F3F4}]\uFE0F?\u200D/u.test(e) ? e : String(e ?? '').replace(/[\uFE0E\uFE0F\u{1F3FB}-\u{1F3FF}]/gu, '')); // theme-ok: code points (flags, skin tones), never an emoji in the UI
