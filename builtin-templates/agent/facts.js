// facts.js — facts shown side by side, each its own element: two facts are
// two elements, never one string with a separator glyph between them.
//
//   facts(list)      a row that may wrap: each fact moves to the next line
//                    whole (only a fact longer than the line wraps inside
//                    itself), and a wrapped line starts flush with the one
//                    above
//   factsLine(list)  a row held to one line that ellipsizes (a badge, a
//                    chip, a segment, a line with text-overflow): the facts
//                    run inline, so the line's own ellipsis still ends it
//                    and shows as much as it did
//
//   facts(['3 runs', 'last 2 h ago']) →
//     <span class="facts"><span class="fact">3 runs</span><span class="fsep"> </span><span class="fact">last 2 h ago</span></span>
//
// Empty facts ('', null, undefined, false) are left out; none left: nothing.
// A fact may be a string or a lit template (a link, a badge, a mono path).
// index.html's .facts rules give the gap after every fact but the last (a
// spacing token); the space between facts is there to be read — copied,
// spoken, textContent — and takes no room of its own.
import { html, nothing } from '/vendor/lit-all.min.js';

const shown = (x) => x != null && x !== '' && x !== false;
const row = (cls, list) => {
  const xs = (list || []).filter(shown);
  return xs.length ? html`<span class=${cls}>${xs.map((x, i) => html`${i ? html`<span class="fsep"> </span>` : nothing}<span class="fact">${x}</span>`)}</span>` : nothing;
};

export const facts = (list) => row('facts', list);
export const factsLine = (list) => row('facts line', list);
