// facts.js — facts shown side by side on one line, each its own element: two
// facts are two elements, never one string with a separator glyph between
// them. index.html's `.fact + .fact` gives the gap (a spacing token); a plain
// space between the spans keeps the text readable as words (copy, a screen
// reader, textContent) and lets a long line wrap where it wrapped before.
//
//   facts(['3 runs', 'last 2 h ago'])  → <span class="fact">3 runs</span> <span class="fact">last 2 h ago</span>
//   facts([a, '', null, b])            → the empty ones left out
//
// A fact may be a string or a lit template (a link, a badge, a mono path).
import { html } from '/vendor/lit-all.min.js';

const shown = (x) => x != null && x !== '' && x !== false;

export const facts = (list) => (list || []).filter(shown).map((x, i) => html`${i ? ' ' : ''}<span class="fact">${x}</span>`);
