/**
 * agent-pretty.js — "Show Pretty" in the Agent tab's sheets and rows
 * (D364): the chat kit's viewer (/vendor/chat/pretty.js) on a block that
 * shows a prompt (a brief, a message to an agent, a scheduled job's
 * prompt, a draft) or raw JSON (a request's body, an MCP call's
 * arguments). A link-styled button, at the end of the line under the
 * block — beside its Show all where it has one, beside Copy where it has
 * that.
 *
 * The pop-up is a reading aid: the sheet stays what decides. It renders
 * the text as markdown and does not mark hidden characters the way the
 * sheet's own block does (agent-chrome-words.js shown, hiddenLine).
 */
import { html } from '/vendor/lit-all.min.js';
import { openPretty, PRETTY_WORDS } from '/vendor/chat/pretty.js';

/** prettyLink(get, title, cls): the button; get() the text or value (read when clicked). */
export const prettyLink = (get, title, cls = 'link') => html`<button class=${cls} data-pretty data-tip=${PRETTY_WORDS.buttonTitle}
  @click=${(e) => { e.preventDefault(); e.stopPropagation(); openPretty(get, { title, from: e.currentTarget }); }}>${PRETTY_WORDS.button}</button>`;
