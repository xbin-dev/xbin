/**
 * xb/steps-rules.js — the rules `steps`, a toolcard's `line` and
 * `actions menu="foot"` are drawn by (docs/native-patterns.md "An agent's
 * conversation"), pure: what a child says on one line, which of them show
 * while the work goes on, where a title is cut, which buttons stand under an
 * answer. The reference renderer (render-steps.js, render-chat.js) and the
 * app (XbinRendererModel Steps.swift) hold the same rules, tested on the same
 * vectors (native/spec/steps-vectors.json).
 */
const str = (v) => (v == null ? '' : String(v));
const P = (n) => n?.p || {};
const LIVE = new Set(['work', 'agent', 'needs']);

/** liveOf(v) → a `live` prop as drawn: 'work' | 'agent' | 'needs' | ''. */
export const liveOf = (v) => (LIVE.has(v) ? v : '');
/** liveWords(v) → what is read out for a live mark: "working", "needs you" ('' for none). */
export const liveWords = (v) => (v === 'needs' ? 'needs you' : liveOf(v) ? 'working' : '');

/** secondsWords(s) → "12s", "2m 14s": how long a thought took. */
export const secondsWords = (s) => { const n = Math.max(0, Math.round(Number(s) || 0)); return n < 60 ? `${n}s` : `${Math.floor(n / 60)}m ${n % 60}s`; };
/** thinkingWords(p) → a `thinking`'s line. */
export const thinkingWords = (p) => (p.live ? 'Thinking…' : p.seconds != null ? `Thought for ${secondsWords(p.seconds)}` : 'Thought');

// firstLine(text): the first line with words
const firstLine = (text) => str(text).split('\n').map((l) => l.trim()).find(Boolean) ?? '';
// tokenWords(t): the words of a markdown token (tree.md §11), whatever it holds
const tokenWords = (t) => (Array.isArray(t) ? t.map(tokenWords).join('') : !t || typeof t !== 'object' ? ''
  : t.t === 'br' ? '\n' : typeof t.text === 'string' ? t.text : tokenWords(t.c ?? t.items ?? t.header));
// said(p): the first line of a text, or of markdown as it is read
const said = (p) => (Array.isArray(p.tokens) && p.tokens.length ? p.tokens.map((t) => firstLine(tokenWords(t))).find(Boolean) ?? '' : firstLine(p.text));

/**
 * lineOf(n) → what a child of `steps` says on one line: {icon, title,
 * detail, state, live}. `state` as a toolcard's; `glyph` in place of an icon
 * for a `step`.
 */
export function lineOf(n) {
  const p = P(n);
  const chip = (Array.isArray(p.chips) ? p.chips : []).find((c) => c && c.text != null);
  switch (n?.t) {
    case 'toolcard': return { icon: str(p.icon) || 'wrench', title: str(p.title), detail: str(p.detail) || str(chip?.text), state: str(p.state), live: liveOf(p.live) };
    case 'steps': return { icon: 'list', title: str(p.title), detail: str(p.detail), state: p.tone === 'danger' ? 'error' : p.tone === 'warn' ? 'canceled' : '', live: liveOf(p.live) };
    case 'thinking': return { icon: 'bulb', title: thinkingWords(p), detail: '', state: '', live: '' };
    case 'step': return { icon: '', glyph: str(p.glyph) || '•', title: str(p.text), detail: '', state: p.tone === 'danger' ? 'error' : '', live: '' };
    case 'image': return { icon: 'photo', title: str(p.alt) || 'Picture', detail: '', state: '', live: '' };
    case 'files': {
      const files = (Array.isArray(p.files) ? p.files : []).filter((f) => f && typeof f === 'object');
      return { icon: 'paperclip', title: str(files[0]?.name) || 'Files', detail: files.length > 1 ? `${files.length} files` : '', state: '', live: '' };
    }
    case 'card': return { icon: str(p.icon) || 'doc', title: str(p.title), detail: str(p.badge), state: '', live: liveOf(p.live) };
    case 'notice': return { icon: 'info', title: firstLine(p.title || p.text), detail: '', state: p.tone === 'danger' ? 'error' : '', live: '' };
    default: return { icon: 'chat', title: said(p), detail: '', state: '', live: '' };
  }
}

/** peekCount(p) → how many of its newest children show while it is live and folded: 0 to 3, 1 when it says nothing. */
export const peekCount = (p) => (typeof p?.peek === 'number' && Number.isFinite(p.peek) ? Math.min(3, Math.max(0, Math.round(p.peek))) : 1);

/** peeked(n) → the children that show under a live, folded line, the newest last; ones that say nothing are passed over. */
export function peeked(n) {
  const k = peekCount(P(n));
  return k ? (n.c || []).filter((c) => lineOf(c).title).slice(-k) : [];
}

/**
 * cutOf(title) → where a title that doesn't fit is cut: `middle` for one that
 * names a path or a file (its end says which), else `end`. A word names one
 * when it has a slash after its first character, or ends in a dot and one to
 * six letters or digits, a letter first.
 */
export function cutOf(title) {
  const names = str(title).split(/\s+/).some((raw) => {
    const w = raw.replace(/^["'`([]+|["'`)\],:;]+$/g, '');
    return w.slice(1).includes('/') || /^[^.].*\.[A-Za-z][A-Za-z0-9]{0,5}$/.test(w);
  });
  return names ? 'middle' : 'end';
}

/** FOOT: how many buttons stand under an answer at most. */
export const FOOT = 4;
/** footOf(actions) → the buttons of an `actions menu="foot"` that stand under the message: its first four with a glyph, without those kept for the menu (`place="menu"`). */
export const footOf = (a) => (P(a).menu === 'foot' ? (a.c || []).filter((c) => c.t === 'button' && (P(c).icon || P(c).copy != null) && P(c).place !== 'menu').slice(0, FOOT) : []);
