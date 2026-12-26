// model/quote.js — words taken from a conversation into the next message
// (the app's Quote and "Ask about this" on a selection, D425): a markdown
// quote at the head of the message, which every view draws and every model
// reads; the app draws it as what the message answers.
//
// Pure: node-tested in hack/agent-template-waits.test.mjs.
const MAX = 2000; // a quote's characters: past them what was meant is said by its start

/** withQuote(quote, text): the message that says `text` about `quote`. */
export function withQuote(quote, text) {
  const q = String(quote || '').trim();
  if (!q) return String(text ?? '');
  const cut = q.length > MAX ? q.slice(0, MAX).trimEnd() + '…' : q;
  return `${cut.split('\n').map((l) => `> ${l}`.trimEnd()).join('\n')}\n\n${String(text ?? '').trim()}`;
}

/** splitQuote(text) → {quote, text}: the quote a message begins with ('' none) and what it says after it. */
export function splitQuote(text) {
  const s = String(text ?? ''), lines = s.split('\n');
  let n = 0;
  while (n < lines.length && /^>( |$)/.test(lines[n])) n++;
  const rest = lines.slice(n).join('\n').trim();
  if (!n || !rest) return { quote: '', text: s }; // (a quote and nothing about it is what was said)
  return { quote: lines.slice(0, n).map((l) => l.replace(/^> ?/, '')).join('\n').trim(), text: rest };
}

/** chipWords(quote): the quote as a chip in the box. */
export const chipWords = (quote, n = 40) => { const t = String(quote || '').replace(/\s+/g, ' ').trim(); return t.length > n ? t.slice(0, n - 1).trimEnd() + '…' : t; };

/**
 * repliesOf(text) → the answers a plain question of the agent's offers, as
 * [{id, label}] ([] when it asks nothing a tap can answer): yes or no to
 * "Should I…?", one of the two of "X or Y?".
 */
export function repliesOf(text) {
  const last = String(text || '').trim().split('\n').pop().trim();
  const q = (/[^.!?\n]*\?$/.exec(last.replace(/[*_`]/g, '')) || [''])[0].trim();
  if (!q || q.length > 200) return [];
  if (/^(shall|should|may|can) (i|we)\b|^(do|would) you (want|like) (me|us)?\b|\b(want|like) me to\b/i.test(q) && !/\bor\b/i.test(q)) {
    return [{ id: 'yes', label: 'Yes' }, { id: 'no', label: 'No' }];
  }
  const m = /(?:^|[,:]\s*|\b(?:in|on|with|use|prefer|want|by|the|for)\s+)((?:[\w.+#-]+ ?){1,3}),? or ((?:[\w.+#-]+ ?){1,3})\?$/i.exec(q);
  if (!m) return [];
  const two = [m[1], m[2]].map((x) => x.replace(/^(the|a|an|to)\s+/i, '').trim());
  return two.every((x) => x && x.length <= 24 && !/^(not|else|something|another|what)\b/i.test(x)) ? two.map((x) => ({ id: x, label: x.charAt(0).toUpperCase() + x.slice(1) })) : [];
}
