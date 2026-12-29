/**
 * build-why.js — the one line that says why a tile doesn't build or start,
 * for a tooltip or a chip (frame-hold.js, several-live.js; the app's
 * TileHoldWords.firstLine, xbind's own `failed` of GET /tile-build).
 *
 * What a build failed with begins with headings: xbind's "build failed:",
 * the go tool's "# <package>", what it downloaded. The line is the first one
 * under them, at most 200 characters.
 */
const HEADING = /^(build failed:$|# |go: downloading )/;

/** whyLine(text) → that line; nothing but headings: the first of them; '' for none. */
export function whyLine(text) {
  const lines = String(text || '').split('\n').map((l) => l.trim()).filter(Boolean);
  return [...(lines.find((l) => !HEADING.test(l)) ?? lines[0] ?? '')].slice(0, 200).join(''); // (whole characters)
}
