/**
 * chat/gauge-model.js — a gauge's figures (/vendor/chat/gauge-model.js,
 * revision 14; D414): pure, for /vendor/chat/gauge.js and for a native view
 * that draws its own.
 */

/** From this share a gauge warns; from this one it is nearly full. */
export const WARN = 0.7, BAD = 0.9;

const n = (x) => Math.max(0, Number(x) || 0);

/** share({used, of}): how full, 0 to 1 (0 when `of` isn't known). */
export const share = (g) => (n(g && g.of) > 0 ? Math.min(1, n(g.used) / n(g.of)) : 0);

/** toneOf({used, of, tone?}): '' | 'warn' | 'bad', or the tone the caller gave. */
export const toneOf = (g) => { if (g && g.tone != null) return g.tone; const p = share(g); return p >= BAD ? 'bad' : p >= WARN ? 'warn' : ''; };

/** amount(n): a figure in short: 980, 1.2k, 16k, 985k, 1.05M. */
export function amount(x) {
  const v = Math.round(n(x));
  if (v < 1000) return String(v);
  if (v < 9950) return `${Math.round(v / 100) / 10}k`;
  if (v < 999500) return `${Math.round(v / 1000)}k`;
  const m = v / 1e6;
  return `${m >= 10 ? Math.round(m) : Math.round(m * 100) / 100}M`;
}

/** figures({used, of}): "16k / 985k", or "16k" when `of` isn't known. */
export const figures = (g) => (n(g && g.of) > 0 ? `${amount(g.used)} / ${amount(g.of)}` : amount(g && g.used));
