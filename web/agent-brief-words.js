/**
 * agent-brief-words.js — a text as xbin's approval sheet and rows show it
 * (/vendor/agent-brief-words.js): its first CLIP characters until Show all,
 * and a brief apart from xbin's standing lines where xbind marked them at
 * its end (D270: briefStanding). Pure, no imports — re-exported by
 * agent-chrome-words.js, which the elements and node tests read.
 */

/** CLIP: the most of a body or a message a sheet shows before Show all, in characters (code points) — the app's too. */
export const CLIP = 4000;
/**
 * BRIEF_ROOM: a start's brief up to this long is shown whole at once. Its
 * box scrolls either way, and the start waits for all of it: cut at CLIP,
 * nearly every start on several tiles took two presses (their briefs have
 * 6,000 to 9,000 characters). A longer one shows its first CLIP.
 */
export const BRIEF_ROOM = 16000;

/** clipText(text, all, room): {text, clipped, shown, total} — all of it where the person asked for all or it is no longer than room, else its first CLIP characters. */
export function clipText(text, all = false, room = CLIP) {
  const cps = [...String(text ?? '')];
  if (all || cps.length <= room) return { text: cps.join(''), clipped: false, shown: cps.length, total: cps.length };
  return { text: cps.slice(0, CLIP).join(''), clipped: true, shown: CLIP, total: cps.length };
}

/** clipNote(c): "first 4000 of 9321 characters" for clipped text ('' for text shown whole). */
export const clipNote = (c) => (c.clipped ? `first ${c.shown} of ${c.total} characters` : '');
/** lengthNote(c): what stands under a brief's box — clipNote, or how long a long one is ("6831 characters"); '' under a short one. */
export const lengthNote = (c) => clipNote(c) || (c.total > CLIP ? `${c.total} characters` : '');

/**
 * STANDING: xbin's standing lines as the chrome draws them under a brief's
 * text (D270) — one element, closed until its person opens it: label, its
 * words; note, what the lines are, said when it is open.
 */
export const STANDING = Object.freeze({ label: "xbin's standing lines", tip: "The same lines end every brief. They are xbin's, not your agent's." });

/**
 * briefParts(prompt, mark): a brief as xbind marked it (D270:
 * preview.session.briefStanding, a plan line's start.briefStanding) —
 * {text, standing}: text, what is above xbin's standing lines (the brief's
 * UTF-8 bytes before mark.at), drawn, measured and clipped as the brief;
 * standing, the blank line and the lines themselves (the bytes from at to
 * the end), which the chrome draws as one labelled element. Only by
 * xbind's word, never this chrome's own search for the words: no mark, or
 * one that isn't the brief's own end or cuts a character, is
 * {text: prompt, standing: ''} — the brief one text, as before.
 */
export function briefParts(prompt, mark) {
  const t = String(prompt ?? ''), none = { text: t, standing: '' };
  if (!mark || typeof mark !== 'object' || !Number.isInteger(mark.at) || !Number.isInteger(mark.len) || mark.at < 0 || mark.len <= 0) return none;
  const b = new TextEncoder().encode(t);
  if (mark.at + mark.len !== b.length) return none;
  try {
    const dec = new TextDecoder('utf-8', { fatal: true });
    const text = dec.decode(b.subarray(0, mark.at)), standing = dec.decode(b.subarray(mark.at));
    return text + standing === t ? { text, standing } : none;
  } catch { return none; } // (a cut through a character: no mark)
}

/** standingLines(standing): the standing lines as drawn — briefParts' standing without the blank line before them. */
export const standingLines = (standing) => String(standing ?? '').replace(/^\n+/, '');

/**
 * briefShown(r, all): a start's brief as a sheet shows it (r: sessionRows')
 * — clipText's {clipped, shown, total} of what its box draws, and box: that
 * text (the part above xbin's standing lines where xbind marked them, else
 * all of it; longer than BRIEF_ROOM, its first CLIP characters until all);
 * standing: the lines,
 * drawn under the box as one element ('' none); text: how much of the brief
 * is on screen — all of it once the box shows its text whole (the element
 * is drawn with it, closed or open), else the part shown. withSeenText
 * counts text; xbind allows only all of it (D252, D270).
 */
export function briefShown(r, all = false) {
  const c = clipText(r.standing ? r.briefText : r.brief, all, BRIEF_ROOM);
  return { ...c, box: c.text, text: r.standing && !c.clipped ? r.brief : c.text, standing: r.standing || '' };
}
