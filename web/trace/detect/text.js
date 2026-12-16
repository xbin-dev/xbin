/**
 * trace/detect/text.js — the words a detector reads in a person's message
 * (/vendor/trace/detect/text.js, D354): sentences, which of them are
 * instructions, their content words and whether they say "not". Pure,
 * English only (the instruction markers are English words; a message in
 * another language simply has no instruction a detector can name).
 */

/** Words that make a sentence an instruction ("always", "never", "must", …). */
const MARKERS = /\b(?:always|never|don'?t|do not|must(?:n'?t| not)?|should(?:n'?t| not)|make sure|be sure to|ensure|avoid|no longer|stop|from now on|from here on)\b/i;
/** An instruction that starts with "only" ("Only run the upload tests."). */
const ONLY = /^(?:also:?\s*|and\s+|please\s+)?only\b/i;
/** Words that make it a negative one. */
const NEGATIVE = /\b(?:never|don'?t|do not|must(?:n'?t| not)|should(?:n'?t| not)|avoid|no longer|stop|not)\b/i;

/** Words that carry no content of their own (and the markers themselves). */
const STOP = new Set(('a an the and or but if then so to of in on at by for with from into onto as is are was were be been being it its ' +
  'this that these those there here we you your i me my our us they them their he she his her do does did done not no ' +
  'never always must should make sure ensure avoid only also please just any all every each some can could would will ' +
  'shall may might have has had than when where which who whom what why how now instead again once more most very ' +
  'don dont stop longer let lets use using get got').split(' '));

/**
 * A text's sentences: split after . ! ? or a line break, keeping each
 * sentence's place ([start, end) in UTF-16 units).
 * @param {string} text
 * @returns {{text: string, start: number, end: number}[]}
 */
export function sentences(text) {
  const out = [];
  // a simple, predictable split: runs up to a sentence end or a line end
  let start = 0;
  const s = String(text || '');
  for (let i = 0; i <= s.length; i++) {
    const c = s[i];
    const end = i === s.length || c === '\n' || ((c === '.' || c === '!' || c === '?') && (i + 1 === s.length || /\s/.test(s[i + 1])));
    if (!end) continue;
    const stop = c === '\n' || i === s.length ? i : i + 1;
    const raw = s.slice(start, stop);
    const lead = raw.length - raw.trimStart().length;
    const t = raw.trim();
    if (t) out.push({ text: t, start: start + lead, end: start + lead + t.length });
    start = stop;
  }
  return out;
}

/** Whether a sentence reads as an instruction. */
export function isInstruction(sentence) {
  return MARKERS.test(sentence) || ONLY.test(sentence.trim());
}

/** Whether a sentence says "not" (never, don't, avoid, …). */
export const isNegative = (sentence) => NEGATIVE.test(sentence);

/** A word folded for comparing: lower case, a plural's s dropped. */
const fold = (w) => {
  const l = w.toLowerCase();
  return l.length > 3 && l.endsWith('s') && !l.endsWith('ss') ? l.slice(0, -1) : l;
};

/**
 * A text's words (letters, digits, and the marks inside a word: `-race`,
 * `upload/retry.go`), folded.
 * @param {string} text
 * @returns {string[]}
 */
export function words(text) {
  return rawWords(text).map((w) => fold(w.replace(/'s$/, '')));
}

/** A text's words as written. */
const rawWords = (text) => String(text || '').match(/[\p{L}\p{N}][\p{L}\p{N}_./'-]*[\p{L}\p{N}]|[\p{L}\p{N}]|-{1,2}[\p{L}][\p{L}\p{N}_-]*/gu) || [];

/** The content words of a sentence: its words but the stop words and the markers, each once. */
export function contentWords(text) {
  const seen = new Set();
  for (const raw of rawWords(text)) {
    const l = raw.toLowerCase().replace(/'s$/, '');
    if (l.length < 2 || STOP.has(l.replace(/'/g, ''))) continue;
    const w = fold(l);
    if (!seen.has(w)) seen.add(w);
  }
  return [...seen];
}

/** Where a sentence splits into clauses: punctuation, and the words that begin another (and, but, before, when, …). */
const CLAUSE = /[;:,]|\s+(?:and|but|so|because|then|before|after|when|whenever|while|until|unless|if|since|once)\s+/i;

/** A sentence's clauses. */
export const clausesOf = (sentence) => String(sentence || '').split(CLAUSE).map((p) => p.trim()).filter(Boolean);

/**
 * The clause of an instruction that holds its marker — "Never push to the
 * main branch; open a pull request instead." → "Never push to the main
 * branch" — whose content words are its key phrase.
 * @param {string} sentence
 */
export function keyClause(sentence) {
  const parts = clausesOf(sentence);
  return parts.find((p) => MARKERS.test(p) || ONLY.test(p)) || parts[0] || '';
}

/**
 * The share of `need`'s words found in `have` (a Set of folded words).
 * @param {string[]} need
 * @param {Set<string>} have
 */
export function share(need, have) {
  if (!need.length) return 1;
  let n = 0;
  for (const w of need) if (have.has(w)) n++;
  return n / need.length;
}

/** A text's first line, cut to n characters (a finding's words quote it so). */
export function clip(text, n = 120) {
  const t = String(text || '').replace(/\s+/g, ' ').trim();
  return t.length <= n ? t : `${t.slice(0, n - 1)}…`;
}
