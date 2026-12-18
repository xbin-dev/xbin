# Show Pretty — a prompt or a JSON value laid out for reading

> Status: implemented (branch nx/dbg-pretty, 2026-12-18)

The owner, 2026-12-18: "All places that show prompts/tool descriptions etc
- add a button on those code blocks 'Show Pretty' that opens a popup with a
json formatted such that eg strings are printed rendered markdown blocks
which are actually human readable".

## D364 — one viewer in the chat kit, a "Show Pretty" button on every block that shows a prompt, a tool description or raw JSON

**Decided.** `/vendor/chat/pretty.js` (with its pure half
`pretty-model.js`; chat kit revision 9) is the one viewer: `openPretty(src,
{title, from, copy})` opens a modal `<dialog>` in a shadow root of its own
on the document's body. A text that parses as JSON is laid out as its value,
any other text is one markdown text. Objects are key and value rows (nested
ones collapsible), arrays numbered items, numbers/booleans/null inline, a
string long (> 120) or multi-line is a markdown block, a short one inline, a
string that is itself JSON is parsed in place and marked "JSON in a string"
(four levels deep, then its text). Known shapes read without special
knowledge: a message under its role (content blocks in order, tool calls
with their arguments), a tool as its name, its description as markdown and
its parameters' JSON schema as a table (name, type, required, description;
nested a.b and a[].b), a tool call, a response's choice, a typed content
block; a system prompt alone is its markdown. Pretty/Raw, Copy (the raw
text), Esc / Close / the scrim, focus back to the opener.

Every block in the inventory gets a button labelled exactly "Show Pretty",
beside Copy (or Show all) where the block has one, else in its heading or
action row: the debugger kit's part, prompt section, Wire body, answer
text and reasoning, parameters, a version diff's two sides; the chat kit's
card (one per card, at the end of its first row: the call's arguments and
what came back), a subagent's and a sub-conversation's card, a permission
request's raw input; the Agent tab's approval sheets and rows; the workspace
agent's MCP Test; the agent template's prompts.

**Why.** Every host already reaches `/vendor/chat/*` (xbind's chrome, a
tile's page, the sealed workspace agent, an AgTT instance through its served
path), so one module serves them all. Plain DOM, not lit: a page drawn as
HTML text (the template's Settings) and a node test can use it. The modal in
its own shadow root sits in the top layer above any host's stacking and
takes no host style; the theme's tokens and fonts inherit into it.

**Untrusted text.** Every string reaches the DOM as textContent; innerHTML
is set in one place, to `/vendor/chat/md.js`'s output (D224). Feeding it
hostile strings found a hole in md.js — a tab inside `<java\tscript:…>`
passed the scheme check and a browser's URL parser drops it — closed there
(the scheme is judged on the address as the browser reads it).

**Big values.** The root's sections open; below them a block opens by
itself only while it is ≤ 16 KB and the open has drawn < 64 KB; the rest
start closed and draw when opened (a person's open gets its own 64 KB), 100
items at a time; a string's first 256 KB are markdown, the rest text on
request; Raw shows 1 MB, the rest on request; nesting past 64 levels is its
JSON text. The largest synthetic request (860 KB) opens painted in ~100 ms.

**An instance on an older xbind.** The agent template's pages ask
`/vendor/chat/rev.js` for `KIT >= 9` before importing the viewer
(`pretty-open.js`) and draw no button otherwise. `NEEDS.kit` is not raised:
an optional button must not turn a whole page into "needs xbind".

**Rejected.** A viewer per host, or one under `/vendor/trace/` (the Agent
tab and the template's pages would load the debugger's tree); a button per
argument/result inside a tool card (one per card, in one place, is fewer
and consistent); rendering keys or short values as markdown; parsing every
string that starts with `{` (only `{…}`/`[…]` that parse, as an object or
array); NEEDS.kit 9 for the template.

**Not given.** The native app's views (its vocabulary has no such pop-up;
the iOS app's debugger is the web kit, which has the buttons); editors of a
person's own text being written (a new conversation's instructions, an
automation's extra instructions, a project's policy form, the session-files
editor) — Settings' base prompt, a skill's content and a class's addendum
do get it, reading the field as it stands; the template's pinned task (kept
read-only; the child's card has the button).

**Open.** The pop-up renders markdown and does not mark hidden characters
the way the Agent tab's approval sheet does — the sheet stays what decides.
