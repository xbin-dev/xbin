/**
 * agent-shown.js — an agent's text on xbin's own sheets and lists
 * (/vendor/agent-shown.js): drawn as it is, each hidden character (bidi,
 * zero-width, control) a chip that says which, never interpreted. reveal
 * (agent-chrome-words.js) says what is hidden.
 *
 *   shown(text)       the text as parts
 *   quoted(text)      the same between quotation marks: a sentence of the
 *                     agent's where xbin's own stand beside it
 *   hiddenLine(text)  above text that holds any, the line that says so
 */
import { html, nothing } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import { reveal, HIDDEN_NOTE } from '/vendor/agent-chrome-words.js';

/** shown(text): the agent's text as parts — each hidden character (bidi, zero-width, control) a chip, ⟨U+202E⟩, never interpreted. */
export const shown = (text) => reveal(text).parts.map((p) => (p.hidden ? html`<span class="hid" data-tip=${`Hidden character ${p.hidden}`}>⟨${p.hidden}⟩</span>` : p.text));
/** quoted(text): shown, between quotation marks ('' none). */
export const quoted = (text) => (text ? html`“${shown(text)}”` : '');
/** hiddenLine(text): above text that holds a hidden character, the line that says so (nothing for text that holds none). */
export const hiddenLine = (text) => (reveal(text).hidden ? html`<div class="small hidnote" data-hidden><bx-icon name="warning"></bx-icon><span>${HIDDEN_NOTE}</span></div>` : nothing);
