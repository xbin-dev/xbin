# The frontend kit — what a tile may import from `/vendor/`

Every shipped frontend module lives under `/vendor/` beside the vendored
libraries (lit, xterm, marked, highlight.js, qrcode-generator — the last at
`/vendor/qrcode.mjs` — and CodeMirror 6 under `/vendor/cm/`, below), served
unauthenticated so a sandboxed tile frame can load it. This page says which of those modules are **for tiles**, which are
**shell chrome**, and the rules that keep the URLs stable across xbind
upgrades ([compat.md](/docs/compat.md) rule 3).

Import by **absolute URL** — never a bare specifier. The import map lives
in each workspace's `xbin.json` and no upgrade rewrites it, so a bare name
that works in a fresh workspace 404s in an older one:

```js
import { xbinApi, jbody, esc } from '/vendor/bx-kit.js';
import '/vendor/bx-frame.js';
```

## Modules tiles may import

| Module | What it is |
|---|---|
| `/vendor/bx-kit.js` | the helper kit: `api(url, opts)` (JSON out, throws the server's `error`; in a sandboxed tile the request carries the frame token — your tile's identity — in chrome the session cookie, i.e. the signed-in human), `xbinApi('/grants')`, `selfApi('/runs')` (your own backend), `cachedApi('/runs')` (`selfApi` through the kept copy: `{data, etag, unchanged}`, If-None-Match with the kept ETag, kept as `{etag, body}` in `xbin.native.store` in a native runtime, else in the page's memory — docs/native.md §The control kit) and `peekCached('/runs')` (the kept copy alone, no request), `jbody(value, method?)`, `esc(text)` (HTML-escapes `&<>"'`: safe in text and in attribute position), `deepActive()`, `pathHas(event, selector)`, `clampBox(box, {minW, minH, margin})`, `anchorBox(rect, {dx, dy, w, h}, bounds?)` / `anchorOffsets(rect, box)` (a window anchored to an element, as a viewport box and back; `bounds` fences its top-left), `followBox(target, box, alive)` (the animation-frame loop that keeps such a window on its anchor), `dragPointer({ev, cursor, onMove, onUp, onCancel})` (a window-level pointer drag: the iframe shield holds the pointer — captured from `ev`, the pointerdown — until the release, then `onUp(e)`; Escape, a cancelled or lost pointer or the window losing focus end it too, through `onCancel()` or else `onUp`; the shield never outlives the drag; a tile page that had the keyboard has it again after the drag, unless a callback focused something else), `dragWindow(ev, el, {bounds, onMove, onUp})` (a title-bar drag of a fixed window, fenced by `bounds`; Escape puts it back), `dragResize(ev, el, edge, {maxW, maxH, onMove, onUp})` (a fixed window's resize grip — `edge` `e`, `s` or `se` — through the same drag: use it instead of CSS `resize`, whose drag a tile iframe under a fast cursor takes), `dragShield(cursor)`, `sandboxed()` |
| `/vendor/bx-frame.js` | `<bx-frame src="apps/x">` — embed another tile (with its terminal pop-up); exports `clampBox` for compatibility. `src` may name a tile deployment, `apps/x+dev`: the frame loads `/c/apps/x+dev/` with a frame token for that deployment, never as chrome, and reloads and paints its build overlay from the tile's `deployments` events ([tile-deployments.md](/docs/tile-deployments.md)). Or keep `src` the tile and set `deployment="dev"`: only the page follows it — its terminal pop-up, code, logs and proposals stay the tile's (the shell's windows do this). `open(layout)` also takes `'deployments'`, the window's Deployments panel (a layout never restored after a reload: the window comes back on the terminal). `open({session: "new", draft?})` opens the window on a **new session's launcher** over its panes — the coding agents the tile allows — with `draft` (plain text, at most 8000 characters, never interpreted) shown beside them; nothing starts until the person picks one, whose composer then holds the words, unsent (resolves `true`; the workspace agent's "Hand this to <tile>'s own agent", reached through the shell — a tile page's `xbin.openSession` can't ask for it) |
| `/vendor/bx-terminal.js` | `<bx-terminal src="…">` — a terminal on any endpoint speaking the terminal wire, dialled with your frame token: a sandbox manager's `tty` through your bound interface, your own pty route ([elements.md](/docs/elements.md) §`<bx-terminal>`). Its `/ws/term` attributes (`cwd`, `net`, …) are the shell's |
| `/vendor/bx-dialog.js` | `<bx-dialog>` — a modal; `xbin.dialog()` falls back to it outside the shell |
| `/vendor/bx-grants.js`, `/vendor/bx-bindings.js` | the owner's grant-approval and interface-binding panels |
| `/vendor/bx-multiselect.js` | `<bx-multiselect>` — a compact multi-pick control |
| `/vendor/bx-netrules.js` | the network-set rule grammar (`RULE_KINDS`, `parseRule`, `fmtRule`, `ruleProblem`, `netOptions`, …) — interpreted client-side exactly as the server defines it (D54) |
| `/vendor/bx-allow.js` | the allowance grammar (`ALLOW_KINDS`, `parseAllow`, `fmtAllow`, `allowProblem`, `describeAllow`, `capInfo`) (D57) |
| `/vendor/bx-grant-row.js` | `grantArrow(g)` — a grant or request's `from → target` with the policy-block / capability tooltip, as rendered by the shell, the admin console and the organisations tile |
| `/vendor/bx-code.js` | `<bx-code>` (file tree + highlighted viewer + diffs); exports `diffHTML(diff, startLang?)`, `diffStats`, `hl`, `langFor`, `buildTree` |
| `/vendor/bx-md.js` | the hardened markdown renderer for **untrusted** text (a model's output, what a person typed): `md(text)` → HTML in which raw HTML is escaped, an image is its text (`<span class="md-img">[image: alt]</span>`, never loaded), a link opens in a new tab with no opener and never on a `javascript:`, `data:` or `vbscript:` URL, and a closed code fence in a language highlight.js knows is coloured (at most 32 KiB; a fence still being written stays plain; the language becomes a `language-…` class only when it is a plain name); a parse error is escaped text. `mdInto(el, text, memo?)` renders into `el` a top-level block at a time (`<div class="md-b">` each, `display: contents`) so text that streams re-parses only its last block and a selection above it survives; `memo`, an object you keep with the text, spares the parse when the element is new. `mdCssText(scope)` is the CSS for the result under a selector, on the theme's tokens with Night's fallbacks (for a shadow root: `unsafeCSS(mdCssText('.md'))`). `closedFence(raw)`, `mdEpoch` and `onHighlighter(fn)` are the chat kit's (next row); here the highlighter is loaded with the module, so the first HTML is coloured and `mdEpoch` never moves afterwards. It has a marked instance of its own: your document's `marked` is not changed by it |
| `/vendor/chat/md.js` | the same renderer — the same functions and state as `/vendor/bx-md.js` in a document — without the highlighter up front: `/vendor/highlight.min.js` is imported on the first fence that could use it, code is plain until it arrives (and stays plain if it never does), then `mdEpoch` goes up by one and every `onHighlighter(fn)` callback runs: HTML you kept from an earlier epoch is stale, so render again (`mdInto` and its `memo` do that themselves at the next call). `useHighlighter(hljs)` hands over one you already loaded. For a page that should paint before 127 KB of highlighter arrives; the agent template's chat uses it |
| `/vendor/chat/rev.js` | `KIT` — the revision of the chat kit this xbind serves (the modules under `/vendor/chat/`), a whole number that only goes up, as the kit only grows; the file lists what each revision brought. A page that ships apart from xbind (a template instance, a builtin tile in a workspace) and needs the kit imports this first, guarded — `try { ({ KIT } = await import('/vendor/chat/rev.js')) } catch {}` — and compares before it imports anything else from the kit: on an xbind from before the kit the URL is a 404. The agent template's `boot.js` is the pattern ([compat.md](/docs/compat.md) §What this does not promise) |
| `/vendor/events-socket.js` | `onEvent(cb)` — every `/ws/events` frame goes to `cb(e)` over the one shared socket; returns an unsubscribe. Filter on `e.type` yourself. After the socket was closed for a while the reloads it missed come first, then a `mark` ([protocol/events.md](/docs/protocol/events.md), "Missed reloads"); `onReconnect(cb)` runs before them, for state you keep from other events |
| `/vendor/theme.css` | the design tokens (§Theme below: Concrete Night and Concrete Day, D184), the self-hosted fonts, opt-in `.bx` base and control styles, and the workspace's thin scrollbars (D123): on a mouse/trackpad a 6px bar whose thumb is drawn 3px and fattens under the pointer, the scroller the next wheel or key would move tinted in the focus colour (`[data-bx-scroll]`); touch keeps its native bars. Link it to take the theme; it is **never injected** into your document, and your document turns light only when it opts in (`<html data-bx-theme="auto">`). A document that links it also gets the focused-scroll tracker (below) from `xbin-client.js`; `<meta name="xbin-scroll-focus" content="off">` opts out |
| `/vendor/bx-theme.js` | a document's appearance, for code that paints or follows the person (§Theme): `appearance()`, `setAppearance()`, `follows()`, `scheme()`, `token(name, el)`, `onAppearance(cb)`. Dependency-free |
| `/vendor/bx-icons.js` | `<bx-icon name="lock">` and `iconSvg(name, {size, label})`: the workspace's drawn glyphs, 16px in `currentColor` (§Theme › Icons). Dependency-free |
| `/vendor/bx-tile-icon.js` | `<bx-tile-icon tile="apps/x" size="16">` — a tile's icon, the plate xbind serves (§Theme › A tile's icon), with a grey square while it loads and its children (your glyph, or nothing) where there is no picture; `feedTileIcons(rows)` hands it the `/components` listing your page already reads |
| `/vendor/fonts/` | Atkinson Hyperlegible Next and Atkinson Hyperlegible Mono (variable woff2, upright and italic) and JetBrains Mono 400 and 700, which the mono stack continues in for what Atkinson Mono, Latin only, has no glyph for: box drawing, arrows, Greek, Cyrillic; and the faces from before D305 (Instrument Sans, Bricolage Grotesque, JetBrains Mono 500), which nothing of the workspace's draws in and which stay for a document that names them (all SIL OFL 1.1, the licences beside them); OpenMoji's black set, which the chrome draws a person's emoji in (CC BY-SA 4.0, §The emoji picker); `theme.css` loads them, each URL with its version, which xbind serves as immutable — a reload draws them from the cache. Use the `--bx-sans`, `--bx-mono` and `--bx-display` tokens rather than naming them |
| `/vendor/bx-scroll.js` | the scrollbar CSS for **shadow roots** (a document stylesheet does not reach them): `scrollCssText`, the same rules `theme.css` carries — a lit element puts `unsafeCSS(scrollCssText)` (or `/vendor/scroll-css.js`'s shared `scrollCss`) in its `static styles`. Importing it installs `installScrollFocus()` once per document: it keeps `data-bx-scroll` on the scroller the next scroll would move — the innermost scrollable under the mouse, the one a wheel actually latches onto (at its end, the next one out), or the focused element's on a scroll key — and hands off to/from framed documents (`xbin:scroll-focus`, [protocol.md](/docs/protocol.md)). Dependency-free |
| `/vendor/bx-facts.js` | the row of facts' CSS for **shadow roots**: `factsCssText`, the same rules `theme.css` carries for documents — `.bx-facts` (an inline flex row on the line it sits on: its children on one baseline, 12px apart, nothing drawn between them, each one line that ellipsizes when the row is short of room) and `.bx-facts.wrap` (a fact that doesn't fit goes to the next line whole). Two facts side by side are two elements in it, never one string with a separator glyph (§Rules). A lit element puts `unsafeCSS(factsCssText)` in its `static styles`; a document that links `theme.css` just uses the classes. Dependency-free |
| `/vendor/bx-live.js` | the live marks' CSS for **shadow roots** (D313): `liveCssText`, the same rules `theme.css` carries for documents — `.bx-working` (a 2px line that keeps moving along the element's top edge: work goes on in the background for what it stands for; `agent` beside it puts the line in the agent field) and `.bx-needs-you` (a warning rule on the left edge over the warning's tint: it waits for the person). A lit element puts `unsafeCSS(liveCssText)` in its `static styles`; a document that links `theme.css` just uses the classes ([design.md](/docs/design.md) §Components, "Live marks"). Dependency-free |
| `/vendor/bx-chart.js` | `<bx-chart>` — a time series (lines, areas, bars, stacked or not; gaps where a value is `null`) in inline SVG, with a heading line of its values, a quiet y axis and time axis, a limit line, shaded bands and marks; **one cursor for every chart of a `group`** in the document (pointer, touch, ← →), each saying its own values at that time, the one under the pointer with a tooltip (D389, [Charts](#charts-bx-chart) below). Exports `formatValue(unit, v)`, `UNITS`, `formatTime(t, step, withDay)`, `nearestTenUnit(avgPerSecond)`, `rescale(values, step, unit)`. Dependency-free; theme tokens only |
| `/vendor/chat/blocks.js`, `/vendor/chat/rev.js` | the **chat kit**'s contract ([The chat kit](#the-chat-kit) below says how the modules fit) — the kit is what xbind's Agent tab draws its transcript with, and what a tile's own chat can. `blocks.js` is pure (no lit, no DOM, no imports): the block model a transcript is a list of — JSDoc typedefs of every kind (`user`, `assistant`, `draft`, `thought`, `tool`, `agent`, `changes`, `plan`, `perm`, `ask`, `signin`, `notice`, `turn`, `gap`, and `host`: a card the host draws itself), each with a key `k` and a version `v`; the one record of a tool call (`ToolRecord`, `newToolRecord(id)`, `toolDone(status)`, `toolState(rec, hint)`); what a view may ask of its host (`ChatCtx`); a reducer's helpers — `block`, `up`, `bump`, `adopt`, `nest`, `inner`, `walk`, `find`, `Versions`, `plain`, `cached(block, slot, fn)` (a value memoized per version); `usageBadge(usage)` (its `text` and `title` as they always were — `ctx 26% · $0.41` — its tone, and from revision 11 `parts`, the facts a view draws an element each, `['ctx 26%', '$0.41']`, and `tip`, the tooltip as a sentence); `KINDS`, `TOOL_KINDS`, `TOOL_STATUS`, `TOOL_STATES`. `rev.js` exports `KIT`, the kit's revision (16: a session on several tiles — a `FileChange`'s `tile`, a change set's files under their tile, `ChatCtx.placeOf`; 11: facts side by side as elements — `css.js` `.bxc-facts`, `usageBadge`'s `parts` and `tip`, `views.js` `thoughtTokenWords`; 10: several permission requests as one approval, `permgroup.js`; 9: Show Pretty, `pretty.js` and `pretty-model.js`, and the button on the kit's cards — a tool call, a subagent, a sub-conversation, a permission request's raw input; 8: the context debugger's entries — a sub-agent card's Diagnose, an agent message's Inspect request and Why? — for a host that sets `ChatCtx.diagnose`; 7: a Copy as Markdown by every message, `copy.js`; 6: xbin's own slash commands, `commands.js` and the composer's `xbinCommands`; 5: a plan's and a question's words in the host's; 3: the views; 2: `tools.js` and `ask.js`): import it with a guarded dynamic `import()` — an xbind without the kit answers 404 — and compare before relying on a newer kit. The shapes only grow: a field or an export is never removed or re-shaped |
| `/vendor/chat/tools.js` | the chat kit's model of **one tool call**, read from its `ToolRecord` — pure (its imports are `blocks.js` and `media-model.js`), so a native view loads it too. The record from an agent's events: `mergeTool(rec, data, {cap})` (one `tool.call` / `tool.update`: fields replace, a content list is read into `text`, `diffs`, `images` (revision 12) and `terminal` and never loses the diffs, text or images a later list leaves out, `output` replaces then `outputDelta` appends, `files` = locations then diffs), `startsNewCall`, `ToolRecords` / `records(events)` (a whole log, the id-reuse rule included), `toolDiff`, `lineCounts`, `textLines`, `changeSet`, `firstText`, `OUTPUT_MAX`. Its words: `headline(rec)` — the harness's label, a `description` argument, a shell command read deterministically (`describeCommand`: "Python script (12 lines) → main.go", "Edit a.txt (sed)"), the title's first line, a reading by kind (`reading`: "Read a.go:10–49"), the tool's name — `subline(rec, said)` (an execute's `$ command` under a headline that says something else), `commandOf`, `inputCommand`, `inputPath`, `rawText`, `taskOf`, `placesOf`, `firstLine`, `oneLine`. What it came to: `outcome(rec)` (`exit 1`, `+3 −1`, `2 files …`, `12 lines`, `4 matches` as `{text, tone}`), `stateChip(rec, state)`, `diffTotals`. Output: `stripAnsi` (the one rule: CSI with any parameter byte, an OSC up to its own terminator — a hyperlink keeps its text — character-set designations, two-byte escapes), `outputTail(rec, n)` → `{text, cut, dropped}`, `OUTPUT_TAIL` (20 000). Diffs, as a patch or as the two texts: `diffFiles`, `diffPatch`, `unifiedDiff`, `joinPatches`, `patchLines` (a patch's lines with `bx-code.js` `diffHTML`'s classes, for drawing one plain), `filesStat`; a request's preview: `lineDiff`, `contentPreview`, `diffsPreview`, `patchOf`, `PREVIEW_LINES`. Plans: `isPlanApproval`, `planText`, `planPath` |
| `/vendor/chat/ask.js` | the chat kit's model of **what an agent asks and what a person types to it** — pure. A permission request (a `perm` block) as its card: `permission(perm, {name, can, diffs, scopedOnly, where})` → `{plan, planText, planPath, lead, title, label, command, raw, preview, description, rule, options, hidden, reject}` — the agent's options in its order (rejections first when it defaults to no), an `explicit` one (it raises what the agent does without asking) only for who may raise, counted in `hidden` otherwise, what "always" will also allow in words; `decisions(perm)` (Allow once / Allow for the session / Deny for a host that takes a bare decision), `permAnswer(option, feedback)` → `{optionId \| decision, verdict, feedback}` (feedback only with a rejection), `optionConfirm`, `modeConfirm`, `isAllow`, `isReject`, `PERM_VERB`. A question (an `ask` block): `question(ask)` → a form (`fields`), a page to open (`mode: 'url'`, a link only when http(s)) or only its message; `formFields(schema)` (a single choice from `oneOf`, `anyOf` or `enum` with `enumNames`, a multiple one, boolean, number, text; each property's `default` as `dflt`; an "Other" box riding on its question), `formContent(fields, values)` (an untouched field answers its default), `missingRequired`, and for the native `question` primitive `nativeSchema` / `nativeContent`. The slash menu's one rule — names that start with what is typed, then names or descriptions containing it, at most `SLASH_MAX` (8): `slashCommands`, `slashQuery`, `matchCommands`, `slashMenu`, `commandHint`, `slashText`. The composer while a turn runs: `composerWords(state)`, `steerTracker(ms)`. `cleanCode(s)` (a pasted sign-in code) |
| `/vendor/chat/commands.js` | xbin's **own slash commands** (kit revision 6, D316) — pure, no imports, so the template's pages and a native view load it too. `COMMANDS`: the table — `compact`, `clear` (also `new`), `stop`, `model`, `mode`, `effort` (each takes nothing or one word naming a choice), `retry` (also `resume`), `learn`, `help` — with one line of words each (`{thing}` the surface's word for a conversation) and `args` `'none'` \| `'name'`. A surface offers the ones it has, `[{name, disabled}]`, each a shortcut to an action it already has; the module says the rest: `commandMenu(offer, agentCommands, {thing})` → the menu's rows `[{name, description, hint, xbin, disabled, aliases}]` (xbin's in the table's order, the agent's own row in xbin's place where it advertises that name — for what is done to its own context the agent's command wins a clash; a control of the surface itself stays xbin's, a command's `over`: `'always'` for `stop` and `help`, `'able'` (while the surface can run it) for `model`, `mode` and `effort` — then the agent's others); `commandOf(draft, offer, agentCommands)` → `null` (a message: send it as typed), `{by: 'agent', name, args}` (the agent's own: sent to it as text, as before) or `{by: 'xbin', name, alias, args, disabled}` — only an exact command is one: `/` and a name offered here at the very start, one line, nothing after a command that takes nothing and one word after one that takes a name; `/etc/hosts is broken`, `/compactly`, a second line, a leading space and `//` are messages; `runner(name, offer, agentCommands)` → `'agent'` \| `'xbin'` \| `''`; `typedCommand(menu, draft)` (the row a draft names in full, for a line that says what Enter does); `pickName(choices, name)` → `{pick}` \| `{many}` \| `{none}` (case, blanks, `-` and `_` aside, else the one that contains it); `helpOf(menu, {agentName})` and `helpText(help)` (what `/help` lists); `SAY`, the words the surfaces say (`Compacting earlier turns…`, `nothing is running`, `<name> has no /compact`, …); `spec(name)` |
| `/vendor/chat/copy.js` | a message's **Copy as Markdown** (kit revision 7) — what it copies and how it gets there; pure but for the writer, no imports. `messageMarkdown(block)` — a `user`, `assistant` or `draft` block's text as it stands, byte for byte (`''` for any other kind: a thought, a call, a notice is no message); `joinParts(texts)` — one message's parts in order, a blank line between two; `copyMarkdown(text)` → `Promise<boolean>` — the text on the clipboard as **text/plain alone**, so a paste anywhere, a rich editor too, is the markdown: in a tile's frame through `xbin.copy({text})` (no HTML is sent, so none is made), and where that doesn't take, or in a page of its own, the document's clipboard, else `execCommand('copy')` (an http LAN deployment, an unfocused document); call it inside the click. `COPY_WORDS` — the button's words. The button is `views.js` `copyView`: one per message with text, the person's and the agent's (one still being written copies what has arrived); beside the text, never over it — the agent's at its top right in room the text flows around, the person's in the margin beside their bubble; unseen until the pointer is on the message or the keyboard on the button, always there where nothing hovers (`@media (hover: none)`), never selectable; labelled and titled "Copy as Markdown"; after a click a check and "Copied" in its place for a second and a half (`data-copied="done"` on its `.bxc-acts`, `.done` on the button), or "Copy refused" for three. Copying a selection with Ctrl/⌘+C is the page's own (the agent template's keeps D199's two flavours) |
| `/vendor/chat/views.js` | the chat kit's **views**: lit template functions of `(block, ctx)`. `rowsView(blocks, ctx)` — a transcript's rows, one keyed `<div class="bxc-row" data-k>` per block, each drawn again only when its block's `v`, the host's `ctx.rev(block)` or a highlighter changed; `rowView`, `blockView(block, ctx, depth)` (the host is asked first, `ctx.other`; then the kit's view of the kind), `innerView(block, ctx, depth)` (a block inside another's card: `<div class="bxc-in" data-k>`); `userView` (the reader's own words on their side; another person's under their name; file chips with a picture or a glyph, the path and a size), `assistantView` (markdown), `draftView`, `copyView(block, ctx)` (revision 7: a message's **Copy as Markdown**, drawn by `userView`, `assistantView` and `draftView` on every message with text — below; revision 8: after it on an agent's message, **Inspect request** and **Why?** where the host sets `ctx.diagnose`), `thoughtView`, `noticeView` (a line; a block's `icon`, `tone`, `md`, `fold` / `title` and `action` make it a journal line, a folded heading (with `md`, markdown under it), a button; a host's `ctx.noticeDismiss` hides a line or gives it a ×), `turnView`, `gapView`, `hostView` (a host block's frame; the block's `live` puts a live mark on it — below); `mdLive(text, block)` (a directive: streaming markdown, a block at a time); `activityView(blocks, ctx)` ("Running …" under a running transcript); `usageView(usage, {short})`. Imports lit by URL (`/vendor/lit-all.min.js`), so it loads on a page with no import map |
| `/vendor/chat/cards.js` | the kit's **cards**: `toolView(block, ctx, depth, child)` (a tool call, folded to one line: its glyph, its headline with the command under a description, what it came to — `exit 1`, `+3 −1`, `12 matches` —, a still mark while it runs, and its state only while that needs a look (needs approval, failed, cancelled); open, the tool's name, its command with a copy button, its terminal output's tail and exit status, its diffs, the places it touched, what it changed on disk a file at a time; a block's own `icon`, `sub`, `outcome`, `args` and `result` word a tool of the host's own; a subagent's call with its blocks nested, under the live line in the agent field while it works — `bx-working agent`, D313), `agentView` (a sub-conversation: a card whose line reads like a call's — what it is called, `#ref`, where it is while it works (with the same live line), its steps, "open" — unfolding to its task, its blocks and its answer; what it waits on a person for is drawn under the card, folded or not; while it waits for its person (state `approval`) the card wears the needs-you mark, `bx-needs-you`, and says the block's `needs` where the host gives one, else "needs approval"; folded, it shows the block's `peek`, a line of its answer, where the host gives one — D345), `changesView` (a turn's change set), `filesView(block, set, ctx, label)`, `planView` (an entry a line; from revision 5 a plan block may carry its `title`, a `meta` line beside it, a `note` under it, `numbered`, and an entry's `tag` — `{text, icon, tone}`, a word with a glyph at the line's end: "reads only", "asks you", "waiting for you"), `commandView`, `contentView`, `diffsView(block, diffs, ctx)`, `textView`, `argsView(args)` (arguments a row each), `clipView(text, block, ctx, slot)` (a plain text, its first 1 200 characters until "show all"), `diffView(text, ctx, lang)`, `KIND_ICON`. Diffs are highlighted by `/vendor/bx-code.js` `diffHTML`, imported on the first diff drawn — `useDiffHighlighter(diffHTML, langFor)` hands it over when the host has it already — and drawn plain with the same line classes until it arrives or where it cannot load; `diffEpoch` moves when it does |
| `/vendor/chat/permgroup.js` | the kit's model of **several permission requests that wait at once as one approval** (revision 10) — pure. `permGroup(waiting)` → `{lines, out}`: two or more requests the group may answer are its lines, oldest first; a plan approval or mode switch, and a request whose only allow is an "always" or one that raises the mode (`explicit`), stay cards of their own. `groupState(lines, st, now)` — what is ticked (every line, but one whose request defaults to no — `defaultToNo` — which starts unticked with its words as the warning), what Allow answers (exactly the ticked lines, each with its plain allow_once, never an "always" or an `explicit` option; an unticked one keeps waiting), what Deny answers (only lines on screen `ARM_MS`), one **Always allow ‹what›** per session rule two or more lines share (the agent's own allow_always of the first of them: xbind's rule answers the rest), and when each is armed: `ARM_MS` (600) after it appears and after the person's attention comes back, again whenever what it stands for changes — so a request that arrives late — once the group has been on screen `ARM_MS`, when its first lines could be answered; the tail of the burst it came with, drawn a frame later, is not — joins ticked, marked `late`, and Allow waits again before it can take it. `allowAnswer`, `denyAnswer`, `alwaysOf`, `groupable`, `caution`, `lineWords`, `ruleWords`, `groupWords`, `allowLabel`, `settledWords` (a request a rule answered: "your ‘Always allow’ for ‘npm test’"; a rule of a whole kind, without a title — "every edit"). A line whose block carries `hold` (why it can't be allowed yet) stays unticked and out of Allow until the hold goes |
| `/vendor/chat/asks.js` | the kit's views of **what an agent asks**: `permView` (a permission request — who asks what ("Fable asks to run a command", or the block's own `lead`), the command or the calls it is for, the diff it would make, the agent's options, a word with a rejection where the host can send one; a plan's approval with a box for what should change; once answered, by whom — a session rule's answer names the rule, from the block's `byRule`; where the host sets `ctx.permGroup` and two or more requests wait at once, `permGroupView`: one approval where the first of them waits — its heading says how many and where (`ctx.where`), a line each with its tick, its own Deny and its detail a click away, one Allow, the shared "Always allow", Deny for what was shown — its Allow and "always" answering only the host's guard (`ctx.mayAllow`, `ctx.settledAt`; `/vendor/agent-armed.js` `guardCtx(host)` gives xbin's), never Enter), `askView` (a question: the form, a page to open with Done / Skip, or its words alone), `signinView` (the agent is signed out; `ctx.signin` fills it), `canOf(ctx)`, `bagOf(ctx, block)`, and the element `<bx-chat-form>` (`BxChatForm`: properties `block`, `ctx`, `fields`, `readonly`; methods `values()`, `submit()`, `skip()`; light DOM; its buttons say the ask block's `submit` and `skip` when it has them — `skip: ''` draws no Skip — from revision 5). An option that raises what the agent does without asking (`explicit`) is drawn as a caution, offered only to who may raise, and confirmed through `ctx.confirm` before `ctx.permit` is called |
| `/vendor/chat/composer.js` | `<bx-chat-composer>` (`BxChatComposer`, light DOM) — the message box: text, files (a button, a paste, a drop; staged as chips until sent), the slash-command menu, pickers (`<select>`s the host describes: the agent, its mode, its model), the messages held while a turn runs with a × that takes one back, Send and Stop. Properties `draft`, `placeholder`, `label` (the box's accessible name; default the placeholder — revision 5), `sendLabel`, `sendTitle`, `stopTitle`, `disabled`, `sending`, `busy`, `commands`, `queue`, `queueHint`, `attach`, `limits`, `pickers`, `unavailable`, `fit`, and (revision 6) `xbinCommands`, `noun`, `agentName`; events `bx-chat-draft {text}`, `bx-chat-send {text, files: [{name, mime, size, data}], interrupt, sent()}` (data is base64; the host calls `sent()` once the message went), `bx-chat-stop`, `bx-chat-take-back {id}`, `bx-chat-pick {id, value}`, `bx-chat-command {name, args, alias, say(text, tone)}` (revision 6); methods `send(interrupt)`, `addFiles(files)`, `removeFile(i)`, `slashItems()`, `pickSlash(command)`, `focus(how)` (`how`: a DOM `focus()`'s own options), `menu()`, `say(text, tone)` (revision 6), and `files`. It sends nothing itself. **xbin's own commands** (revision 6, D316): `xbinCommands` is the list of `/vendor/chat/commands.js` commands this host runs, `[{name, disabled}]` (`disabled`: why it can't run now, `''` it can). The menu then lists them — each with an "xbin" chip, one that can't run now with why in its description's place — before the agent's `commands`; the agent's own command of the same name wins (its row, its text). Sending an exact one (that module's `commandOf`) empties the box, emits `bx-chat-command` and sends no message — the host runs it and says what came of it with `say(text, tone)` (`'ok'`, `'bad'` or `''`), a line over the box in a `role="status"` region; a disabled one is said instead (`/stop: nothing is running`), `/help` is drawn over the box (the commands, whose each is, why one can't run, how to send a line that starts with `/` as it is), a command with files staged is refused with a note and the files kept. `noun` is what the host calls a conversation in those words (`'conversation'`; the Agent tab says `'session'`), `agentName` whose the advertised commands are. Without `xbinCommands` (the default) the menu and Send are as before. Enter or Tab on a menu row puts the command in the box, as it always did; the next Enter runs it |
| `/vendor/chat/window.js` | `ChatWindow` — a long transcript as a window of its rows over `/vendor/scroll-window.js`: `place(blocks)` → `{start, end}` right before a render, `after(scroller)` right after; `fill()`, `older()`, `latest()`, `loadAll()`, `unload()`, `load(fn)`, `keepView()`, `toBottom()`, `pill()` ("3 new — jump to latest"), `reset()`, `detach()`, `atBottom`. The host passes a `source` (`version`, `hasOlder`, `hasNewer`, `fresh`, `loadOlder()`, `loadNewer()`, `latest()`, `keep(lo, hi, dropTail)`, `follow(atBottom)`) and `changed()`; options `keyOf`, `page`, `trim`, `unload`, `minMargin`, `growFirst`, `holdWhileBusy`, `retrim`, `paused`, `onUnload` |
| `/vendor/chat/pretty.js`, `/vendor/chat/pretty-model.js` | **Show Pretty** (kit revision 9, D364): a pop-up that lays a JSON value or a text out for a person — §Show Pretty below. `pretty.js`: `openPretty(src, {title, from, copy, doc})` → `{close(), el}`, `prettyButton(get, {title, className})` (a `<button>` "Show Pretty", no lit needed), `drawPretty(src, doc)` (the laid-out value as an element), `PRETTY_WORDS`, `prettyCssText`, `LIMITS`. `pretty-model.js` is its pure half (no DOM): `inlineCall({kind, args, answers})` (revision 12, D399: what a card lays out in place, or null), `INLINE`, `linesOf`, `bytesOf`, `sourceOf`, `strOf`, `shapeOf`, `headOf`, `partsOf`, `schemaRows`, `typeWords`, `sizeOf`, `sizeWords`, `gist`, `jsonIn`, `jsonText`, `LIMITS` |
| `/vendor/chat/media.js`, `/vendor/chat/media-model.js` | **the images an agent read** (kit revision 12, D398) — [Images](#images-an-agent-read) below. `media-model.js` is pure: `sniff(bytes)`, `imageOf(base64)`, `imagesIn(content)` (what is an image: by its bytes), `pathOf(rec)` (a read that named an image file alone), `mediaOf(blocks, {who, sub, from, tile})` (a transcript's images as gallery items), `Shelf` (keeps them while a page lets its log go), `factsOf`, `sizeOf`, `MEDIA_WORDS`. `media.js`: `<bx-chat-image>` (`.show = {img, load}`), `thumbView`, `imagesView`, `openMedia(src, {large, key, from, onClose})` → `{close(), update(), open}`, `readImage`, `imageFrom` |
| `/vendor/chat/previews.js` | **small copies of pictures** a host keeps (kit revision 15, D417): which width to ask for (`widthFor(img, boxW, boxH, scale)`, one of `STEPS`, at most `PREVIEW` = 512), the copies held in memory by the picture's name (`copyOf(img, load, step)`, `heldCopy(img)`), and `lane(n)`: so many at a time, what scrolled away before its turn never. Pure but for `Blob` |
| `/vendor/chat/css.js` | `chatCssText` — the kit's one stylesheet as text: every class starts with `bxc-`, every colour and size is a theme token with Night's value as its fallback. Put it in a shadow root (`unsafeCSS(chatCssText)`) or in a document's `<style>`; it styles nothing outside its prefix (and the two elements above). Pure text — no lit |
| `/vendor/trace/rev.js`, `/vendor/trace/kit.js`, `/vendor/trace/model/…` | the **debugger kit** for "Diagnose context" (D355) — revision 1 its contract ([protocol/trace.md](/docs/protocol/trace.md)), revision 2 the debugger itself: `createDebugger`, the `<bx-trace>` app and its views, the sources (`sources/index.js`: `HttpSource`, `SynthSource`, `composeSource`, `cachedSource`, `pollWatch`), the model layer's `model/index.js`, `lod.js`, `diff.js`, `attribution.js`, `search.js`, and `link.js`, `defaults.js` ([The debugger kit](#the-debugger-kit) below says how they fit). `rev.js`: `TRACE`, a revision that only grows (a page shipped apart from xbind guards on it, as on the chat kit's `KIT`). `model/schema.js`: the typedefs of every request, answer and node of the trace protocol, re-exporting `model/shapes.js` (the one table they are made from: `SHAPES`, `ENUMS`, `CALL_COLS`, `LIMITS`, …) and `model/validate.js` (`validate(shape, value, {strict})` → problems, `parseType`, `fieldsOf`). `model/sha256.js`: `Sha256` (incremental), `sha256Hex`, `utf8Len` — synchronous, where `crypto.subtle` is missing. `model/synth.js`: `synth({seed, calls, scenarios, flavor, captureFrom})` — a synthetic trajectory serving every read, with seeded scenarios and their ground truth (`planted`), for testing a view, a detector or a source. `kit.js`: the extension points' typedefs (`TraceSource`, `TraceExt`, `ViewDef`, `DetectorDef`, `KindDef`, `ProvDef`, `MenuDef`, `DbgCtx`), `checkExt(ext)`, `VIEW_IDS` and `createDebugger` (revision 1's threw `NOT_BUILT`). The model modules are pure (no lit, no DOM). `open.js` is the only trace module a page loads before a person asks (xbind's chrome: [elements.md](/docs/elements.md) §Diagnose context): `openTrace({kind: 'session' \| 'history', id, at?, view?, range?, title?})` — a full-viewport overlay, its grey layout at once, Esc and × close it, the focus goes back — then `hosts/xbind.js`, imported lazily, reads a tile agent session (its trace routes, else its event log) and mounts the kit; `parseLink`/`linkHash`/`linkFor` (the grammar of `/xbin/trace#s=<session>&call=<n>&part=<hash>&range=a-b&at=<ref>&view=<id>`, `#h=<history id>`), `isTraceKey(e)` (Ctrl/⌘+Shift+D), `WORDS`. A tile's page doesn't import it: an agent template instance opens its own page in debug mode |
| `/vendor/trace/detect/…`, `/vendor/trace/model/cite.js`, `from-acp.js`, `infer.js` | the debugger kit's **pure analysis modules** (D354, D356) — no DOM, no `crypto.subtle`, so a page, a worker, the app's WebKit runtime and node load them alike. `detect/index.js`: `DETECTORS` (the sixteen `DetectorDef`s of [protocol/trace.md](/docs/protocol/trace.md)'s findings, a module each) and `runDetectors(source, defs, emit, {yield, progress, thresholds, model})` → `{rev, findings, skipped, errors, model}` — it pages the trajectory through a `TraceSource`'s reads, reads parts only when a detector asks, yields between pages and detectors, skips a detector whose `needs` the source cannot serve (and says why), and makes each draft a `Finding` whose id holds across revs; an instance's own detectors (`x.<name>`) run beside the kit's. A detector's `run(model, emit, T)` gets a `TrajModel` (`head`, `calls` as columns, `steps`, `tools`, `await parts(hashes)`, `await text(hash)`, `await call(n)`, `prev(n)`: the call before in its conversation, `callAt(ms)`); beside `needs` a def may name `wants` (reads it uses when there) and `cols` (call-index columns). `detect/thresholds.js`: `T`, every number with its reason. `model/cite.js`: `verifyCites(answer, readPart, {request, drop})` → `{answer, rejected, repair}` — the [citation checks](/docs/protocol/trace.md#citation-checks) — with `partReader(source)`, `checkCite`, `normWs`, `WHY`. `model/from-acp.js`: `fromAcpLog(events, meta)` — a tile agent session's event log as a `TraceSource` (the `acp` flavor); `push(...events)` extends a live one. `model/infer.js`: `inferCompaction(prev, next, opts)` → `{compacted, why, step}` — a harness's compaction read from two of its requests |
| `/vendor/scroll-window.js` | `ScrollWindow` — a long list that renders a window of its rows and never moves what the reader is looking at (D124, D130; the Agent tab's, framework-free): `attach(scroller)` (it sets `overflow-anchor: none`), then `before()` right before every render and `after()` right after it, in the same frame — the bottom stays pinned while the reader is there, else the first visible row keeps its place. Rows are the scroller's direct children with a key (`rows`: a selector, default `:scope > [data-k]`; `keyOf(el)`). `wantsAbove()` / `wantsBelow()` say when to render (or fetch) more rows, `trimAbove()` / `trimBelow()` the key of the last row to keep once more than 6 views of rows lie beyond the view (keep 2.5: never ping-pongs with the 1.5-view fill); `onScroll`, `onResize`, `atBottom`, `keepView`, `toBottom()`, `firstVisible()`, `rowsPerView()`. A touch scroll grows the window only once it settles. Dependency-free |
| `/vendor/xb-native.js` | a tile's **native UI** for the xbin mobile app: `html`, `render`, `repeat`, `nothing` (lit-shaped), and `widget` (the tile's card on the app's screens) over the native vocabulary (`/vendor/xb/vocab.js`: `screen`, `section`, `row`, `field`, `button`, …). A tile's `native.js` imports it; the app runs that file in a hidden document with the tile's own identity and draws what it renders with platform UI, re-rendering by patches. Also exports `native` — in the app the same object as `xbin.native` (`caps`, `supports()`, `meta()`, `copy()`, `share()`, `open()`, `state`, `saveState()`, `widgetSize`, `on('widgetsize')`). Outside the app nothing loads `native.js`; browsers keep showing `index.html`. The reference — templates, every primitive, the rules — is [native.md](/docs/native.md). Worked examples: `examples/counter-go/native.js` (one round trip, and a widget) and `examples/calendar/native.js` (a list, a form, a bus refresh, inner screens) — each with its card on the app's mobile screens, `card.js`, as `examples/email` has (D350); every builtin tile ships one too, with a card (the webhooks tile's is an inbox: rows, a detail, sheets, undo) — logic a page and its native view share lives in a plain module both import (chat's `chat-core.js`, the viewer's `prom.js`), and what the native view says in a pure `model.js` beside it |
| `/vendor/xbin-client.js` | injected into every tile document by xbind — do not import it yourself. Besides `xbin.self` (the tile path in every deployment) it sets `xbin.deployment` only in a document of a tile deployment other than the primary (`/c/<tile>+<name>/`): its name; absent means the primary. Likewise `xbin.partition`, only in a partitioned tile's document: the partition the viewer reaches, `user:<id>` or `global` ([partitions.md](/docs/partitions.md)) |

## Charts: `<bx-chart>`

`/vendor/bx-chart.js` draws a time series of buckets — the Runtime view's
charts and the admin tile's are drawn with it (D389). One chart is one
`<svg>` at the width its box has (280 px to a 4K screen, crisp: nothing
is stretched) and one path a series, so thousands of buckets stay cheap.

```js
import '/vendor/bx-chart.js';
const chart = document.createElement('bx-chart');
chart.group = 'runtime';                 // the charts of one group share a cursor
chart.heading = 'Memory';                // the line above the plot
chart.t0 = 1766253600; chart.step = 10;  // unix seconds of values[0]; seconds a bucket
chart.series = [
  { id: 'avg', label: 'avg', unit: 'bytes', kind: 'area', tone: 0, values: [52e6, 54e6, null, 61e6] },
  { id: 'max', label: 'max', unit: 'bytes', kind: 'line', tone: 1, values: [60e6, 70e6, null, 64e6] },
];
chart.ceiling = { value: 512 * 2 ** 20, label: 'limit' };
chart.bands = [{ values: [1, 1, 0, 0.5], label: 'active' }];
chart.marks = [{ t: 1766253612, kind: 'wake', label: 'wake, a request' }];
```

| Property | |
|---|---|
| `series` | `[{id, label, unit, kind, stack?, tone?, values}]`. `kind` `line` (the default), `area` or `bars`; series that name the same `stack` sit on one another in their order. `tone` 0–5 is the series' colour — the six chart tones, the terminal palette's blue, magenta, cyan, green, yellow, red, as in the admin tile — and defaults to the series' place in the list. `values` holds a number or `null` a bucket: `null` is "not known" (a gap: no line is drawn across it, and it is never a zero). One unit a chart: the y axis is the first series' |
| `t0`, `step` | the time of `values[0]` (unix seconds) and the seconds a bucket covers; bucket `i` starts at `t0 + i·step` |
| `marks` | `[{t, kind, label}]` — ticks under the plot at their time (a `wake` taller, a `stop` fainter), the label their title, and listed in the tooltip of their bucket |
| `bands` | `[{values, label}]` — 0..1 a bucket; shaded behind the plot where above 0, and said in the tooltip as a percentage |
| `ceiling` | `{value, label}` — a dashed line with its label, on the series' scale when it is at most four times the largest value; further up it is said ("limit 2 GB, off the scale") and not drawn, so it never flattens what is drawn |
| `group` | the charts of one group in the document share one cursor (also an attribute) |
| `heading` | the heading line's first words (also an attribute) |
| `compact` | (attribute) a sparkline: the heading line and the plot only — no axes, no tooltip — for a table cell; the cursor still follows its group and its values say the cursor's time |
| `cursor` | read-only: the group's cursor time (the start of the bucket it was put on), `null` when there is none. `data-cursor` is on the element while it draws a cursor |

Its height is the plot's, `--bx-chart-height` (default 120px); the heading
line sits above it and the time axis below. Units (`UNITS`), formatted by
`formatValue(unit, v)`: `bytes` ("1.5 GB", in 1024s), `bytes-per-s`
("3.4 MB/s"), `percent` (the number is the percentage: "42%"), `cores`
("0.25 cores", 1 = one core), `count` ("1.2k"), `ms` ("12 ms", "1.5 s",
"2 min"), `per-s`, `per-min`, `per-h` ("12/s"); no value is "—".
`formatTime(t, step, withDay)` is the charts' clock, the one of their axis
and tooltip: a time (unix seconds) as "14:05:10" where buckets are under a
minute, "14:05" from a minute up, "3 Dec, 14:05" with `withDay` — for the
words a page prints beside a chart (a peak's time, "since …"), so the page
has one clock. For a
count of requests a bucket, `rescale(values, step, unit)` gives it as a
rate, and `nearestTenUnit(avgPerSecond)` picks the rate whose average is
nearest 10 (`'per-s'`, `'per-min'` or `'per-h'`; on a log scale, a tie to
the finer).

**The heading line** says the heading, then each series' key, label and
value: the latest value at rest, the value at the cursor while there is
one (each value as wide as the widest it will say: nothing moves). Series
are told apart by their label beside a key in their tone, never by colour
alone. The y axis has two or three gridlines with their values, the time
axis labels that fit its width: HH:MM up to two days (a midnight is its
day), the day and month beyond. Bars have a pixel of air between them from
4 px a bucket; narrower, each run of a series is drawn as one stepped area,
the shape the bars have on a wider screen.

**The cursor.** A pointer over the plot, a touch dragged along it (a
vertical swipe still scrolls), or ← → with the chart focused (Home and End
jump, Escape clears; focusing it by keyboard puts the cursor on the latest
bucket) puts the cursor on the nearest bucket — on **every chart of the
same `group` in the document**, in any shadow root. Each chart draws a
line at its own bucket that holds that time (charts with other `t0` or
`step` line up by time; a chart whose range doesn't reach it draws none
and says "—") and says its own values there; the one under the pointer or
the keyboard also shows a tooltip — the time, then each value, its bands,
its marks — inside its box and clear of the chart's labels. Leaving it clears the cursor on all.
`bx-chart-cursor` (bubbles, composed; `detail: {group, t}`, `t` the start
of the bucket, `null` when cleared) is for a page that follows it.

Accessible: the plot is focusable, `role="img"`, its `aria-label` the
heading, the range and the latest values ("Memory, 1 hour to 19:00, latest
avg 274 MB, max 323 MB, limit 512 MB"); the cursor's readout is text in an
`aria-live="polite"` region, at most every 0.8 s, from the chart the person
moves. Colours, type and corners are the theme's tokens (with Night's
values as fallbacks), so both themes need nothing of yours.

## The chat kit

`/vendor/chat/…` is how xbind's Agent tab draws a conversation with a coding
agent, offered to tiles as the same modules. It has three layers, and a tile
can stop at any of them:

1. **The model** (pure: no lit, no DOM) — `blocks.js` (what a transcript is),
   `tools.js` (one tool call from its record), `ask.js` (a request's card, a
   form, the slash menu), `commands.js` (xbin's own slash commands: the
   table and the rules every surface runs them by). A native view imports
   these too.
2. **The views** — `views.js`, `cards.js`, `asks.js`: lit template functions
   of `(block, ctx)`, with `css.js` their one stylesheet.
3. **The widgets** — `composer.js` (`<bx-chat-composer>`), `asks.js`'s
   `<bx-chat-form>`, `window.js` (`ChatWindow`).

A host is whatever owns the conversation: it makes the blocks (a *reducer*:
the Agent tab folds its session's event log, `/vendor/agent-fold.js`
`blockOf`; a tile folds its own rows), renders them with `rowsView(blocks,
ctx)`, and answers what the views ask through **`ctx`** — the only way a
view reaches it:

```js
import { html, render } from '/vendor/lit-all.min.js';
import { rowsView } from '/vendor/chat/views.js';
import { chatCssText } from '/vendor/chat/css.js';

const open = new Set();
const ctx = {
  running: false, ended: false, agentName: 'Fable', role: 'owner',
  isOpen: (b, slot, dflt) => !!dflt || open.has(b.k + ':' + slot),
  setOpen: (b, slot, o) => { o ? open.add(b.k + ':' + slot) : open.delete(b.k + ':' + slot); paint(); },
  rev: (b) => [...open].filter((k) => k.startsWith(b.k + ':')).length,
  permit: (b, answer) => api(`permissions/${b.pid}`, answer),   // {optionId | decision, verdict, feedback}
  answer: (b, answer) => api(`questions/${b.eid}`, answer),     // {action, content}
  repaint: () => paint(),
};
const paint = () => render(html`<style>${chatCssText}</style><div class="scroller">${rowsView(blocks, ctx)}</div>`, el);
```

**`ChatCtx`** (the typedef in `blocks.js` is the reference; a member a host
leaves out is simply not offered):

| Member | What the views use it for |
|---|---|
| `running`, `ended`, `readonly` | a turn runs (a live thought stays open); the session is over; the reader only looks — requests are then drawn without their answers |
| `agentName` | the agent in a card's words ("Fable asks to run a command") |
| `me`, `role`, `can` | the reader: their id (another person's message carries its sender), `'owner'` \| `'participant'` \| `'viewer'`, or `{answer, raise}` outright. A viewer answers nothing; only who may `raise` is shown an `explicit` option |
| `isOpen(block, slot, dflt)`, `setOpen(block, slot, open, dflt)` | the folds: a card's body (`body`), a change set's files (`files`), one file's diff (`f:<path>`), a diff shown whole (`…:all`), a long result shown whole (`full`). A fold is drawn as `isOpen` says — the default while the host holds nothing — and `setOpen` hears every move of the reader's, closing included (a host may ignore that and keep a body it already drew) |
| `rowAttrs(block, depth)` | the host's own hooks on a block's element (a row, or a block inside a card): `{class: 'a b', 'data-x': …}` beside the kit's `bxc-row` / `bxc-in`, `data-k` and `data-kind` — for its tests and its own styles |
| `rev(block)` | anything that changes when the host's state for the block does (its folds, a diff that loaded): the row is drawn again |
| `state(block)` | a bag for the block's widgets (a form's values, a rejection's feedback) that outlives the row leaving a window |
| `permit(block, answer)`, `answer(block, answer)` | send an answer; a promise keeps the buttons waiting |
| `callOf(block)`, `rejectWord` | a request's card: the `ToolRecord` of the call it is about (its diffs are previewed when the request carries none); the host can send a word with a rejection (the answer's `feedback`), so the card has a box for one |
| `confirm(text)` | confirm an `explicit` option (default: the browser's `confirm`) |
| `note(block)` | why the last answer was refused, under the card |
| `sessionRules` | the host's "always" is its own rule: `allow_always` is offered only when the request says what the rule would cover |
| `fileDiff(block, set, file)`, `openDiff(block, set, file)` | one file's diff of a change set (`{state: 'ok' \| 'loading' \| 'none', text, cut, note}`); show it in the host's own viewer |
| `fileState(block, file)`, `openFile(block, file)` | a message's file: still there? open it |
| `copy(text)` | the clipboard for a tool card's command (default `navigator.clipboard`) |
| `markdownOf(block)`, `copyText(text)` | a message's Copy as Markdown (revision 7): the whole message's markdown where the host's message is more than the block — the Agent tab joins an agent's text a call split, one `messageId`'s parts in order — `''` or left out: the block's own text; and the host's clipboard writer, text/plain alone, resolving whether it took (default `/vendor/chat/copy.js` `copyMarkdown`) |
| `copyMessage(block, event)` | revision 6 and before: copy one of the agent's messages, its Copy drawn only for a host that has this. From revision 7 the kit draws every message's Copy as Markdown itself and doesn't call it; a page written for both keeps it for the older kit |
| `act(block)` | a notice's `action` was pressed |
| `placeOf(block)` | revision 16: where the session has several tiles, the tile a tool call or a permission request is about — `{name, title?}`, a word (`shop`, `3 tiles`) with its path, or all of them, as its tip — drawn beside the headline. `null`, or left out: nothing is |
| `noticeDismiss(block)` | the reader may hide this line of the host's: asked by `noticeView` for every `notice` that is no `action` button and whose `tone` is not `'bad'` (those never get one). `null` — no control; `{hidden: true}` — the line draws nothing, its row stays, keyed and empty, so a window and the reader's view don't move; else `{label?, title?, dismiss()}` — the line carries a small × (label default "Don't show this again", `title` what pressing it does), in the Copy as Markdown button's look and rules: unseen until the pointer is on the line or the keyboard on it, always there where nothing hovers, never selectable, its room kept so nothing moves when it shows. A row is drawn again for a changed answer only when its block's `v` or `rev(block)` moved: a host moves `rev` for its notices when what it hides changes, and puts the focus back where it belongs once the pressed line is gone. Only xbind's Agent tab sets it today: xbin's lines marked `info` (information alone), hidden by their words for the person on every device (their `dismissed` pref, kind `notices`; [elements.md](/docs/elements.md) `<bx-grants>` → Dismiss). It came without a revision: a host that sets it on an older kit gets the lines as ever. A notice block's `info` is the reducer's word that a line is information alone; the kit's views don't read it |
| `diagnose(block, {at})` | revision 8: the context debugger ("Diagnose context", D355; [protocol/trace.md](/docs/protocol/trace.md)) about a block. The kit draws, only for a host that sets it, **Diagnose** on a sub-agent's card (an `agent` block, and a subagent call's card: `at: 'context'` — the conversation the card stands for) and, on each of the agent's messages, **Inspect request** (`at: 'request'`: the model request that wrote it, as sent) and **Why?** (`at: 'why'`: the same, asking why the agent did this there) after its Copy as Markdown, in that button's row and rules. The host opens its own debugger: xbind's Agent tab the overlay (`/vendor/trace/open.js`), an agent template instance its own `debug/` window. Set it only for a reader who may read that trajectory; left out, everything draws as before (an older kit ignores it). `DIAGNOSE_WORDS` (cards.js) are the words |
| `openAgent`, `loadAgent`, `agentError` | a sub-conversation's card: show it on its own, read its blocks, why that failed |
| `stopWorkflow(block)`, `loadWorkflow(block, again)`, `workflowError(block)`, `agentBlocks(run)`, `agentTail(run)` | revision 13: a workflow's card ("A workflow", below) |
| `signin(block)`, `host(block)`, `other(block, depth)` | the host's own drawing: the inside of the sign-in card; a `host` block's card; any block at all (asked first — `null` leaves it to the kit) |
| `feedbackHint` | the plan-feedback box's placeholder (`agentLabel` is no longer drawn: messages carry a name only when another person wrote them) |
| `repaint()` | draw again (a highlighter arrived, a widget's state moved) |

**A tool of the host's own.** A `tool` block draws from its `ToolRecord`
(`tools.js` says its headline, its subline, what it came to). A reducer
that knows a call better than a record can say — a tool of its own, with
its own summary and its own reading of the result — sets the block's own
words and the card uses them: `icon` (a `bx-icons` glyph), `sub`,
`outcome` (`{text, tone}`), `args` (its arguments worth showing, a row
each) and `result` (plain text). One card, whoever made the call.

**A workflow** (revision 13, D411). A `tool` block with `workflow` — the
view of a script that runs many agents, `{id, name, description, state,
phases: [{title, detail, agents: [{run, label, state, fork, steps, tokens,
last, started, ended, answer?}]}], log, tokens, budget, warn, started,
ended, result, error, script?, args?}` (`/vendor/chat/workflow-model.js` says every
field; its record's `workflow` serves too, which `mergeTool` keeps from an
agent's events) — is drawn as that workflow in place of the call: its line
(state and time, agents answered of all, failed, waiting, large past `warn` tokens, tokens), a table
of its phases and agents, its log, result and script. It is no kind of its
own, so a page with an older kit draws the call's words. A phase of up to
12 agents lists them; a larger one draws a cell each, with rows for those
at work, those that failed and any the reader asks for. The host adds what
only it can do, each optional: `stopWorkflow(block)` — a **Stop**, drawn
only with it while the workflow runs; `loadWorkflow(block, again)` — the
detail, asked for once a reader opens an agent whose `answer` the view
lacks (put the detail's view on the block; an agent that answered nothing
has `answer: ''`), `workflowError(block)` why it could not be read;
`agentBlocks(run)` — an agent's transcript as blocks, `null` until read:
with it an opened agent offers its steps (`loadAgent` is asked with an
`agent` block whose `ref` is the run) and, through `openAgent`, its
conversation; `agentTail(run)` — a request one of them waits on, drawn
under its row. `mergeDetail(held, view)` keeps a detail's answers over an
event's view, which has none. What the reader opens inside is kept in
`state(block)`; a time in it moves by itself. The words and figures —
`phasesOf`, `headFacts`, `tokenWords`, `clock`, `gistOf`, … — are pure
functions a native view can draw from (the agent template's
`native/flow.js`), imported guarded by a page that may meet an older xbind
(its `model/flows.js`).

**Sub-agents side by side** (revision 13). A sub-agent's card is open while
it works — but three or more started in a row, with nothing but the agent's
own words between them, are a line each, their last step on it, open only
when pressed. `rowsView` finds them; a host that draws rows one at a time
calls `markCrowd(blocks)` (views.js, blocks.js) with its list before. A
sub-agent's record may carry `stats: {steps, tokens}`, an `agent` block
`tokens`; either is a **fork** — it started with the whole conversation —
by the block's `fork` or its call's `rawInput.fork`, and says so.

**A card of the host's own.** A block of kind `host` (`{kind: 'host', type,
data, title}`) gets a row and a frame from the kit and its inside from
`ctx.host(block)`. Use it for what only the host can say or may do — a
session it started elsewhere, a request that trusted chrome must grant. The
kit never draws an answer for one. A block may say its **live state**,
`live`: `'work'` (work goes on in the background for it), `'agent'` (a
coding agent works on it) or `'needs'` (it waits for the person); the frame
then carries the workspace's live mark — `bx-working`, `bx-working agent`
or `bx-needs-you` ([design.md](/docs/design.md) §Components, "Live
marks") — and `data-live`, beside the words the card says. Take the field
away the moment the state ends. An xbind from before it ignores the field
and draws the card without the mark.

**The stylesheet.** `chatCssText` uses only `bxc-` classes and the theme's
`--bx-*` tokens, and ends with the workspace's live marks (`liveCssText` of
`/vendor/bx-live.js`: the kit puts them on a host block's frame and a
working subagent's card, and a shadow root sees no document's sheet);
`--bxc-gap` (default 12px) is the space under a message, `--bxc-top`
(default 0px) where the line of a workflow longer than the pane stops: minus
your scroller's own top padding.
Rows are block elements: give them a scroller (`ChatWindow` wants
`overflow-anchor: none` on it, which `ScrollWindow` sets). Inside a rendered
diff the classes are `bx-code.js`'s (`fh`, `h`, `d`, `a`, `ctx`), inside
markdown `chat/md.js`'s; both are styled under `.bxc-diff` and `.bxc-md`.
The rule that keeps a host's own CSS safe: the kit never styles an element
it did not write.

**Rows, not elements.** The views are template functions so a selection
spans rows and a host measures them as the scroller's children; only the
widgets with state of their own are elements, and those are light DOM —
they wear the stylesheet of the root they sit in.

### Tips, gauges, a model's name

Revision 14 (D414). An agent's page has labels, values, states, errors and
actions; it explains nothing in the open. What is worth knowing is a tip,
and a tip may lead to a page of these docs with a picture. In xbin's own
agents' pages a test holds it (maintenance.md, the words guard): a string of
over 12 words, or over 8 with a full stop, is a sentence that explains.

- **`/vendor/chat/tip.js`** — import it once. An element with
  `data-tip="…"` shows that text after the pointer has rested on it for
  600 ms, at once when the keyboard reaches it, and on a tap; Escape, a
  click or a scroll hides it. Its first sentence is its title (or
  `data-tip-title`). `data-tip-doc="/docs/…"` puts **Learn more** under it,
  and the pointer can go to such a tip; in a tile's frame, which opens no
  tabs, the link shows once the page has called `tipDocs(open)` with who
  does: `if (xbin.openDocs) tipDocs(xbin.openDocs)`. It works inside
  shadow roots and over an open `<dialog>`. At most two short sentences,
  and no `title` on the same element.
- **`/vendor/chat/gauge.js`** — `ring({used, of, label})`, 16 px, for a
  head or a chip, and `bar({used, of, marks, label})` with its figures
  beside it (`16k / 985k`): lit templates, `role="meter"`, amber from 70 %,
  red from 90 %, dashed while `of` isn't known. Their CSS is in
  `chatCssText`; a page without the kit's takes `gaugeCssText`
  (`gauge-css.js`). `gauge-model.js` has the figures alone, for a native
  view.
- **`/vendor/chat/model-name.js`** — `modelName(ref, among)`:
  `default/deepseek/deepseek-v4.1-flash-1214` is `deepseek-v4.1-flash`,
  unless another of `among` would read the same. The whole reference goes
  in the tip.

### Show Pretty: a value laid out for reading

`/vendor/chat/pretty.js` (kit revision 9, D364) is the pop-up xbind's own
blocks open with **Show Pretty** ([elements.md](/docs/elements.md) §Show
Pretty says what it draws). A tile's page that shows a prompt or a JSON
value can offer the same: `import { openPretty, PRETTY_WORDS } from
'/vendor/chat/pretty.js'`, then on a click `openPretty(text, { title:
'Request body', from: event.currentTarget })` — `text` is a string (JSON
text is laid out as its value, anything else is one markdown text) or a
value, or a function or Promise giving one (the pop-up says it is reading
until it arrives); `from` gets the focus back on close; `copy(text)` is
your own clipboard writer if you have one (default: the kit's
`copyMarkdown`, which uses `xbin.copy` inside a tile's frame). Label the
button `PRETTY_WORDS.button` ("Show Pretty"), or let `prettyButton(get, {
title, className })` make it — no lit needed. The pop-up is a modal
`<dialog>` in a shadow root of its own on the document's body, on the
theme's tokens; it renders markdown only through `/vendor/chat/md.js`, so
untrusted text is safe to hand it. A page that ships apart from xbind (a
template instance) checks `KIT >= 9` (`/vendor/chat/rev.js`, guarded) before
importing it and draws no button on an older xbind — the agent template's
`pretty-open.js` is the pattern.

**In place** (revision 12, D399). `toolView` lays a call's arguments and
answer out in its opened card, with **Raw** beside them in the button's
place, when `inlineCall` says so: its kind is not one whose answer is source
or that has a view of its own (read, search, edit, delete, move, execute,
switch_mode); there are arguments, or an answer that is JSON; and all of it
is at most 4096 bytes and 16 lines, a line of text counting one more for
every 100 characters. A text answer is drawn as ever. Larger calls keep
**Show Pretty**. The reader's choice is the fold `'praw'` of
`ctx.isOpen` / `ctx.setOpen`: a host whose `setOpen` ignores a close must
honour that one's.

### Images an agent read

What the agent was shown is on a call's record, `rec.images` — a list of
`ToolImage` (`blocks.js`): `{mime, bytes, w, h}` and either `data` (base64:
an agent's event carried the picture — [protocol/agents.md](/docs/protocol/agents.md)
§Images a call answered with), `ref` (the same picture by reference,
`images=ref` there: revision 15; `from`, yours to set, says of which session)
or `path` and `version` (a file the host
keeps). `standing` is `'seen'` unless the host says `'now'` — the file as it
is now — or `'unseen'` — the call named it and the model's request did not
carry it —, which the views say beside it (`mediaOf` leaves an unseen one
out). `toolView` then ends the call's line
with the picture and its size, and a `read`'s opened card is the picture (at
most 260px tall), its facts, and "As the agent saw it". **Nothing moves when
a picture comes**: its box is made from `w` and `h` before a byte of it is
here, or is one of a fixed size where they are 0, and stays as it is. Say
them. Optional members of `ChatCtx`:

| member | |
|---|---|
| `loadImage(img, block, {w?, signal?})` → `Promise<Blob \| ArrayBuffer>` | the bytes of an image without `data`. With `w` (64 to 512: the width it is drawn at, on a scale of 2 at most; always, but for the large view since revision 15), a copy about that wide: answer with one, a line's thumbnail is no reason to send megabytes. Without `w`, the picture itself; `signal` ends when the person went on before it came. A refusal: an `Error` with `word` (what the box says), `plate: true` (no copy that small can be had: the box alone, and the large view reads the picture), `again: true` (the network: asked once more while it is in view) |
| `openImage(block, img)` | show it large, among your conversation's others (default: the call's own) |
| `imageNow(block, path)` | for a read that reported a path alone: `null` (no way to the file), or `{state, img?, note?, open()}` — `idle`, `loading`, `ok`, `gone`, or `none` with your own words for why there is no picture |
| `imageRead(block)` | not called since revision 15: a box is made once |

**Recent media** is `openMedia({items, loadImage, now, goTo, older, note},
{from})`: `items()` answers `mediaOf(…)`'s items newest first; `older()` →
`{can, busy, load()}` offers Load older; `goTo(item)` shows the call. Call
the handle's `update()` when the items change. `<bx-chat-image>` asks for
nothing and decodes nothing until it is near the view, a few at a time, off
the main thread and straight to the size it is drawn at, and lets a big one go
again when it is far: hand it as many as you have. Copies are kept (8 MB of
them, by `from` and `ref`, or by run, path and version), so one scrolled back
to is there at once. The large view draws the copy it finds, enlarged, in the
picture's own box, and the picture in its place once it is there, with the
working mark (D313) meanwhile; the ones beside it are asked for as copies. The type is what the bytes say, whatever
`mime` you pass; an SVG is refused. A page that ships apart from xbind asks
`KIT >= 12` first and draws no button without it — the agent template's
`page-media.js` is the pattern.

## The debugger kit

`/vendor/trace/…` is "Diagnose context" (D355): the debugger that shows an
agent's trajectory — every model call's request exactly as it was sent, its
context over time, its compactions, prompts, findings and analyses. One
kit, three hosts: xbind's chrome for tile agent sessions, an agent template
instance's own `debug/` page (AgTT — its builders change it), the workspace
agent's. The wire shapes are [protocol/trace.md](/docs/protocol/trace.md)'s.
Kit revision 2 (`/vendor/trace/rev.js` `TRACE`) builds the debugger,
revision 3 makes its analyses real, revision 4 adds the prompt cache
call by call and the graph's token zoom (below); a page
shipped apart from xbind guards on it as on the chat kit's `KIT`:

```js
let TRACE = 0;
try { ({ TRACE } = await import('/vendor/trace/rev.js')); } catch { /* an xbind from before the kit */ }
if (TRACE < 2) return showNeedsXbind();            // say which xbind this page needs
const { createDebugger } = await import('/vendor/trace/kit.js');
const { HttpSource } = await import('/vendor/trace/sources/index.js');
const dbg = createDebugger({
  el: document.getElementById('debugger'),          // it fills this element
  source: HttpSource(selfApi(`/runs/${run}/trace`), fetch),   // the read interface, over any transport
  host: { id: 'agtt', me, role: 'participant', close: () => xbin.closeWindow?.(),
          link: (ref) => `#${ref}`, onState: (st, text) => history.replaceState(null, '', `#${text}`) },
  extensions: [myExt],
  state: location.hash.slice(1),                    // a deep link: view, call, part, range
});
```

It has three layers, and a page can stop at any of them:

1. **The model** (pure: no lit, no DOM; node and a native view load it) —
   `model/shapes.js` and `model/schema.js` (the contract), `model/synth.js`
   (a synthetic trajectory with planted scenarios), and revision 2's
   `model/index.js` (`CallIndex`: the columnar `calls` answer as typed
   arrays, `num(col, n)`, `str(col, n)`, `group(g, n)`, `runCalls()`,
   `stepInRun(n, ±1)`, `atTime(t)`; `StepIndex`: the timeline, `anchor(step,
   calls)` — where on the call axis a step happened — and `turns(calls,
   run)`; `GROUPS`, the context stack's groups bottom to top, `FLAG`,
   `groupOf(kind)`, `INDEX_FIELDS`), `model/lod.js` (`XScale`: calls or time
   to units — a fold's gap before the first call after a compaction, idle
   gaps over a minute drawn a minute long, each a break —
   `representatives(calls, x, view, width)`: one call a pixel, the largest
   prompt; `clusterTools(toolSteps)`: tool loops as one glyph; the axes'
   ticks), `model/diff.js` (`diffCalls(a, b, {meta, compactions})`: what
   entered, left, was masked, was folded into a summary, was replaced by a
   new version of the same source, with tokens that add up; `need` lists
   the parts whose metadata would refine it; `commonPrefix(a, b)`: the
   stable prefix), `model/attribution.js` (`attribute(call)`: tokens by
   group and by part, estimates scaled to the provider's total, the cached
   prefix as the recipe entries the provider's cached count covers),
   `model/search.js` (`callMask`, `filterCalls`, `findText`).
2. **The sources** (`sources/index.js`): `HttpSource(base, fetch, {poll})`
   — the read interface over any transport's HTTP form (a request object
   becomes its query, a refusal a `TraceFail` with the protocol's `code`,
   or the kit's own `unreachable`, and `old` for a backend whose `head` is a
   plain 404: it predates the debugger); `fetch` may also be an `api`-style
   function that resolves to the answer. `SynthSource(opts)` — `synth()` as
   a source, with `latency`, `fail: {read: code}` and `bump()` for tests.
   `composeSource({trace, log, fromLog, merge})` — the trace routes first,
   and the session's event log under the reads they refuse as
   `unsupported` (the host hands the reducer: the model's `fromAcpLog`); for
   a capture of the LLM connector (`merge`: `'auto'` by its head's
   `source`, or `true`) the log's steps beside the capture's — the
   approvals, questions, plans and turn ends only the log holds, a tool
   call matched by its id (`mergeSteps`), the log's numbered from
   1,000,000. `cachedSource(src)` —
   what the debugger reads through: parts' text kept once a page (they are
   content-addressed), their metadata per source, read in batches of
   `limits.hashes`, a text read on in ranges as a view asks; whole calls
   (`whole(n)`: every page of a recipe merged). `pollWatch(readHead, every,
   cb)` — `watch` for a source with no push: the head again every `every`
   ms, while it runs (`DbgCtx.poll` is the host's hint).
3. **The app** — `<bx-trace>` ([elements.md](/docs/elements.md)
   §`<bx-trace>`), mounted by `createDebugger`, and its views (`views/`):
   Graph, Prompts, Request, Findings, Analyses, each a `ViewDef` loaded when
   first shown.

**Extension points** (the typedefs in `/vendor/trace/kit.js` are the
reference). A builder adds, as data, in its own tree — never by editing
the kit:

| Field of a `TraceExt` | What it adds |
|---|---|
| `views` | a `ViewDef` `{id, title, icon, order, pane, replaces, when(head), load}`: a tab; `load()` imports a module exporting `mount(el, api) → {select(ref), update(), destroy(), focus?()}`. The same `id` as a kit view (`VIEW_IDS`: `graph`, `inspector`, `prompts`, `findings`, `analyses`), or `replaces: '<id>'`, stands in for it. `pane`: `main` or `side` (the person can move it) |
| `detectors` | a `DetectorDef` `{id: 'x.<name>', title, severity, needs, run(trajectory, emit)}`: run in the browser by the detector runner the kit is given (the built-in detectors' own), its findings listed beside the source's |
| `kinds` | a `KindDef` `{kind: 'x.<name>', label, token, lane, detail}`: a step kind of the builder's own journal, drawn in the events lane in its theme token's colour |
| `provenance` | a `ProvDef` `{match(part), label(part), open?(part, host)}`: where a part came from, in the builder's words, and opening it |
| `menus` | a `MenuDef` `{id, where, label, when?(ref), run(ref, host)}`: an item of a node's context menu (`where`: `call`, `part`, `step`, `run`, `session`, `analysis`) |

`checkExt(ext)` says what is wrong with one; `createDebugger` refuses an
extension with problems — the debugger opens without it and names it in a
banner — and throws only when `el`, `source` or `host` (with `close`) is
missing. A wrapped source adds what a builder's own tables hold: a
`TraceSource` whose reads call the real one and add fields (readers ignore
fields they do not know).

**What a view is given** (`ViewApi`; revision 2's members beside the
contract's): `source` (cached), `head`, `ctx` (the host's `DbgCtx`),
`select(ref)`, `selection()`, `on(evt, cb)` (`select`, `head`, `index`,
`steps`, `findings`, `analyses`, `search`, `theme`), `calls` (the
`CallIndex`), `steps` (the `StepIndex`), `parts` (`meta(h)`, `text(h)`,
`ensure(hashes)`, `more(h, end)`, `on(cb)`), `whole(n)`, `findings()`,
`current()` (the call the selection is about), `range()` and
`selectRange(ref, {h, start, end})` (a span of a part's text), `show(id)`,
`menu(ref, event, items)`, `provLabel(part)`, `kind(kind)`, `color(token)`
(a theme token's value now: paint with it, and again on `theme`), `why(target)`.

**The default extensions** are `/vendor/trace/defaults.js`: `EXTENSIONS`
(added before a host's own), `detectors()` (the built-in detectors and
`runDetectors`: the kit runs the built-in ones in the browser only for a
source that runs none itself — its `findings` are theirs — and an
extension's own always; the Findings view lists what a detector could not
know on this source, `skipped`, and what failed) and `citeCheck()` (an
analysis's citations checked again on display, each against the request
it is of: `model/cite.js`) — each a lazy import, so nothing loads before
the debugger opens. It also infers a connector capture's compactions —
its steps hold none of the harness's own — from successive requests where
the prompt shrank (`compactionInference()`: `model/infer.js`), drawn as
dashed folds marked inferred; and imports the 3D views where this xbind has
them (`views3d()`: `views3d/index.js`, an absent module tolerated).

**Analyses** (kit revision 3, D356): the Analyses view starts "Summarise
this trajectory" and "Ask why" through the source's `analyse`, offering the
models the source names (`AnalysesPage.offer.models`, the conversation's
own first) and saying, before anything starts, what each kind may spend
(`offer.overview`, `offer.why`: model calls, prompt tokens, windows — on
the asker's quota); the kit's own findings go with a start as hints
(`AnalyseReq.findings`, at most 64, 64 KiB: `store.js` `hintsOf`). A
running analysis shows what it is doing and what it spent
(`AnalysisSummary.progress`, `.used`) under the one working mark, with Stop
when the source has `stopAnalysis({id})` (optional: `HttpSource`, the
cached and composed sources and xbind's host carry it — POST
`…/analyses/<id>/stop`); one that failed says why. A source whose
`analyses` answers `unsupported` shows the panel's own words and nothing
breaks.

**The prompt cache** (kit revision 4, D366): `model/cache.js` holds the
terms every surface of the kit says (`words.js` `CACHE_WORDS` are the
words):

- **cached** — the provider's count of the prompt's tokens it read from
  its cache (`usage.cached`): exact; null is *not known*, never zero;
- **new input** — `in − cached`: sent and billed in full;
- **could have been cached** — the prefix the call before it in the same
  conversation (its run and purpose) already sent unchanged: the two
  recipes' parts compared **in the order the provider reads them**
  (`model/order.js` `promptChange`), the tokens before the first that
  differs (scaled as `attribute` scales them) — the kit's estimate,
  **bounded by the provider's count**: never below `cached`, and a change
  the provider read past by more than `T.cacheTol` (512) + `T.cacheTolShare`
  (5%) is no break — the verdict says its estimate was contradicted;
- **cache break** — the prefix changed at a part (the system prompt, the
  tool list, a compaction, an edited message, the model) where what came
  after it in the call before was more than the slack: everything after
  it is new input by necessity;
- **cache miss** — the prefix was unchanged but the provider read at
  least `T.cacheSlack` (2,048) tokens and `T.missShare` (25%) less than
  it could have; its likely cause, worded as likely: the gap since the
  call before when longer than `T.cacheTtlMs` (said as the gap, never as
  a provider's rule), the wire or the upstream changed, caching off (the
  conversation read nothing on ≥90% of ≥4 calls), else not known.

**The order a provider reads a request** is not its JSON body's: it
parses the body and renders one prompt with its own template, and caches
a prefix of that. `model/order.js` holds the rule — `promptOrder(recipe)`
(the system prompt, then the tool definitions, then the conversation, each
in the body's order; the JSON around the parts goes with the part after
it and is never itself a change), `promptCum`, `promptChange`, `regionOf`,
`ORDER_RULES` — used by what could have been cached, the first change, the
entries the cached count covers (`attribute`: `mask`, `order`, `pos`,
`cachedCount`) and the graph's columns. On the chat wire it is **known**
for DeepSeek: on a real conversation whose body sent the tools after the
messages, a call read 21,184 of 22,663 tokens from the cache (the tools
come before the conversation), and one whose system prompt changed at its
coordination section, 4.8k tokens in, read 4,608 (they come after the
system prompt); it is **assumed** for the wire's other providers (OpenAI's
rendering agrees; one that renders the tools before the system prompt
differs only when the system prompt changes, and the provider's count
bounds the verdict there) and for the Responses wire (instructions, tools,
input), not yet observed in a capture. The fixture made from that
conversation's numbers (part kinds only, no text) is
`sdk/acp/testdata/trace/cache-s37.json`.

`new CacheLedger(calls, {read})` (or `ledgerOf(dbg)`, one per debugger)
gives every call a row from the call index alone — its conversation's
call before, its new input, the smaller of the two prompts as what could
at most have been cached, and `ok` or `drop` (read much less: a break or
a miss, not yet told apart; a drop right after a compaction is that
compaction's break) — and reads two recipes only for a drop
(`read(n)`, `readSuspects(each)`: at most `T.cacheReads` in the
background) or a call a view shows; `cacheVerdict(prev, call, o)` is the
pure rule; `totals()` the trajectory's cached, new input, missed and
what breaks sent again. The detector `cache-miss` names each miss with
its cause; `cache-collapse` a break after a stable prefix;
`cache-break-repeat` (D373) a part — its kind and provenance — that broke
the cache on two or more calls of one conversation (not at its own tail,
not by a compaction): the breaks, the tokens sent again and their share of
the conversation's input (warn from 10%, bad from 30%), placed at the
first — what a section rewritten before every call costs, which
`cache-collapse` never names (it wants a stable prefix before). The
synthetic source plants that pattern only when asked
(`synth({scenarios: ['cacheChurn']})`, `EXTRA_SCENARIOS`). The graph,
the head's totals and the inspector draw them ([elements.md](/docs/elements.md)
§`<bx-trace>`); a view hears `cache` when more verdicts were read.

**Changing the analyst** (an agent template instance — AgTT stays
modifiable): the analyst runs in the instance's own engine as its
`analyst` class, `_backend/trace_analyst.go`. Its prompts are Go functions
there (`analystSystemWhy`, `analystSystemOverview`, `analystSystemWindow`)
— edit them in your instance; keep the data rule (`analystDataRule`:
everything read of the trajectory is quoted data between the analysis's
nonce markers) and the citation rule. A read tool of your own is one more
`acp.TraceAnalystTool` appended to `analystTools` in an `init` of a file of
yours:

```go
func init() {
	analystTools = append(analystTools, acp.TraceAnalystTool{
		Name: "traj_jobs", Description: "The jobs this conversation ran, with the calls each spent.",
		Parameters: obj(nil, map[string]any{}),
		Run: func(ctx context.Context, read acp.TraceReader, env *acp.TraceAnalystEnv, args map[string]any) (string, error) {
			rows := myJobs(ctx) // your own table
			return "Jobs, quoted from the trajectory:\n" + env.Quote(rows), nil // what came from the trajectory is data
		}})
}
```

`read` is the trajectory's own read interface (`read(ctx, "calls",
map[string]any{"from": 1, "limit": 50})` → the protocol's answer as JSON).
Answer bounded text (8 KiB is the built-in tools' bound). The citation
check, the one repair round, who may start one and the limits are the
contract's and stay as they are.

**What the hosts pass**: `createDebugger({el, source, host, extensions, at,
view, range, state})`. `at` is a ref to select first; one the source does
not hold (a message id of another source) opens the debugger with nothing
selected and no error. `view` is a view's id, or `why`: the Analyses view,
asking about `at`. `range` is `[a, b]` of `at`'s part text (`part:<hash>`),
marked. `state` (a deep link's, `link.js`) wins over the three. A host's
`DbgCtx.truth` (`engine`, `connector`, `acp`) is the truth chip's word
where the trajectory's own says nothing.

### Worked example: a view and a detector of an agent template's own

An AgTT instance keeps a `jobs` table of its own and wants (1) a view
listing each job with the calls it spent, and (2) a finding when a job
outlived its budget. Both live in the instance's tree (`debug/ext.js`), so
a template update merges around them:

```js
// debug/ext.js — this instance's additions to the debugger (kit revision ≥ 2)
import { selfApi } from '/vendor/bx-kit.js';

export const ext = {
  id: 'jobs',
  views: [{
    id: 'x.jobs', title: 'Jobs', icon: 'list', order: 60, pane: 'side',
    when: (head) => head.kind === 'run',                 // only for this engine's runs
    load: () => import('./jobs-view.js'),                // loaded when its tab is first shown
  }],
  detectors: [{
    id: 'x.job-over-budget', title: 'A job outlived its budget', severity: 'warn', needs: ['steps'],
    run(model, emit) {                                    // model: the runner's TrajModel (detect/index.js); may be async
      for (const s of model.steps) {
        if (s.kind !== 'x.job' || s.ms <= 600000) continue;
        emit({ key: `job-${s.seq}`, refs: [`step:${s.seq}`], text: `${s.text} ran ${Math.round(s.ms / 60000)} min (budget 10 min)`, calls: [s.call, s.call] });
      }
    },
  }],
  kinds: [{ kind: 'x.job', label: 'Job', token: '--bx-term-green' }],   // its steps, in the events lane
  menus: [{ id: 'job-log', where: 'step', label: 'Open the job\'s log', when: (ref) => ref.startsWith('step:'),
            run: (ref) => xbin.window({ path: `jobs/?step=${ref.slice(5)}` }) }],
};
```

```js
// debug/jobs-view.js — the view: plain DOM here; lit from /vendor/lit-all.min.js works too
export function mount(el, api) {
  const root = el.attachShadow({ mode: 'open' });   // a view's styles are its own
  const paint = () => {
    const jobs = api.steps.of('x.job');
    const ul = document.createElement('ul');
    for (const s of jobs) {                          // a step's words are data: textContent, never innerHTML
      const li = ul.appendChild(document.createElement('li'));
      li.textContent = `${s.text} (${Math.round(s.ms / 1000)} s)`;
      li.addEventListener('click', () => api.select(`step:${s.seq}`));
    }
    root.replaceChildren(ul);
  };
  const off = api.on('steps', paint);                // more of the timeline arrived
  paint();
  return { select() {}, update: paint, destroy: off };
}
```

Then `createDebugger({…, extensions: [ext]})`. Selecting a job selects its
step in every view (the graph's events lane, the request of its call);
the finding is listed with the built-in ones and marks its calls in the
graph.

## Shell-only modules

`/vendor/bx-menu.js` (the shell's context menus — action closures, not a
tile API; tiles use `xbin.dialog` / `xbin.window`), `/vendor/bx-logs.js`,
`/vendor/bx-prs.js`, and the tile window's side panels and tabs (D202:
`/vendor/code-tree.js` `<bx-code-tree>` and `<bx-code-changes>`,
`/vendor/code-view.js` `<bx-code-view>` — a file in the editor, D286 —
and `<bx-code-diff>`, `/vendor/pr-panels.js` `<bx-pr-list>` and
`<bx-pr-view>`, which ask the window for a tab with `bx-open-tab {ref}`;
`/vendor/code-shared.js` their pure rules; and the editor's modules, loaded
with the first file tab: `/vendor/code-editor.js` (a file's buffer — its
text, undo, saving and following the disk — kept while its tab is open),
`/vendor/code-cm.js` (CodeMirror as the window wears it: the theme on the
tokens, the languages, the gutter of lines changed against HEAD),
`/vendor/code-pending.js` (proposed and inline changes over the text),
and their pure rules `/vendor/code-save.js` (when a write goes:
`SaveMachine`, `saveWords`, `tabNote`) and `/vendor/code-lines.js` (the
line diff: `diffLines`, `lineMarks`, `lineEdits`, `patchOf`)) (the terminal pop-up's panels — reachable through
`<bx-frame>`; `<bx-logs deployment="<name>">` shows a non-primary tile
deployment's log, and nothing unless the server echoes it — on a
partitioned tile `<bx-logs partition="global|user:<id>">` asks for the
global instance's log or a person's shared one under the same echo rule
(`X-XBin-Partition`), and its corner offers what the viewer may read
([partitions.md](/docs/partitions.md) §Operating people's partitions) — and
`<bx-terminal deployment="<name>">` opens sessions targeting one — the
server's echo is what it shows), `/vendor/bx-agent.js` (the pop-up's Agent
tab, D74; its markdown is `/vendor/bx-md.js`, which is a tile's to import —
the table above), `/vendor/agent-fold.js`, `/vendor/agent-pages.js` (the session log folded,
and the pages of it the tab holds, D124/D130), `/vendor/agent-tools.js`
and `/vendor/agent-slash.js` (since D224 re-exports of the chat kit's
`/vendor/chat/tools.js` and `/vendor/chat/ask.js` — the table above — under
the names the tab always used, with the tab's old record of a call:
`newTool`, `foldTool`, `headline`, `commandOf`, `isPlanApproval`,
`planText`, `firstLine`, `describeCommand`, `filesStat`, `stripAnsi`,
`rawText`, `unifiedDiff`, `formFields`, `formContent`, `missingRequired`;
`slashQuery`, `matchCommands`, `commandHint`. New code imports the kit),
`/vendor/agent-cards.js` (since D224 the chat kit's cards under the names
the tab used — `toolCard`, `permCard`, `askCard`, `changesCard`,
`filesBlock`, `diffStat`, `cardsCss`, `mdLive`, `KIND_ICON` — each taking
the `<bx-agent>` element and one of its fold's blocks),
`/vendor/agent-css.js` (the element's own chrome; what the transcript draws
is `/vendor/chat/css.js`), `/vendor/agent-queue.js`, `/vendor/agent-testapi.js` (its test
surface) and
`/vendor/frame-titlebar.js` (the pop-up's title bar: the name, the path and
the close), `/vendor/frame-ide.js` (the pop-up's layout as data — its panes,
their tabs, the tools, the dock — and the window pref's `ide`, D202),
`/vendor/frame-ide-view.js` (the pop-up as an IDE: the tool strip, the side
panel, the panes and their tabs, the sessions' stage, the logs dock),
`/vendor/bx-tile-runtime.js` (`<bx-tile-runtime tile>`, the window's
Runtime tab, D388: a tile's use over time, its processes, its peers and its
limits; `.fetcher`, `.pref`, `bx-runtime-pref`) with
`/vendor/tile-runtime-model.js` (its arithmetic, pure),
`/vendor/tile-runtime-words.js` (its words, pure),
`/vendor/tile-runtime-procs.js` (its process table) and
`/vendor/tile-runtime-css.js`,
`/vendor/frame-assist.js` (what the pop-up hands its Assistant and the
editor's Ctrl/Cmd+K, D287),
`/vendor/frame-status.js` (its status bar: the session in view's pickers and
the tile's controls), `/vendor/frame-hold.js` (the status bar's "Reload
held" chip and Reload now while a coding agent works, D344),
`/vendor/term-predict.js`
(the terminal's prediction engine, D70), `/vendor/term-src.js` (where
`<bx-terminal src>` connects and when it reconnects),
`/vendor/term-chrome.js` (the terminal's own markup and styles, and
xterm's loader), `/vendor/term-palettes.js` (the terminal settings menu's
named palettes, D184), `/vendor/term-sessions.js` (the
frame's view of the terminal session directory, D73),
`/vendor/frame-deploy.js` (the terminal window's live reload controls: the
`deploy` entry, the chip and its menu, Reload now, the launcher's banner, the
grey lines in open terminals —
[tile-deployments.md](/docs/tile-deployments.md)) with
`/vendor/deploy-state.js` (its pure view model: which chip, menu items and
tile API select entries a tile's state and a viewer's permissions yield, and
every string they show, from `GET /api/xbin/deployments`; imports only
`/vendor/deploy-branch.js`, the pure words and offers of branch-assigned
deployments),
`/vendor/bx-deploy.js` (defines `<bx-deployments component="<tile>">`, the
terminal window's Deployments panel: live reload, a tile's deployments,
promotion with the diff first, the deploy log, data, vault, deliveries,
edges and registrations; its host frame, the `frame` property, asks
every question; `target` — `primary`, a deployment's name or `off` — is the
session in view's, whose row it tags `Dev API`) with `/vendor/deploy-panel.js` (the panel's pure view
model, beside `deploy-state.js`), `/vendor/frame-panels.js` (before D202
the terminal window's body; kept for what imports it, its exports now
mapped onto the IDE), `/vendor/frame-css.js` (`<bx-frame>`'s own styles), `/vendor/org-agents.js` (`<bx-org-agents>`: the editor of an org's constraints on agents, its pin and the workspace's bounds, D229 — the admin console and the organisations tile), `/vendor/agent-signin.js` (`<bx-agent-signin>`: xbin's one sign-in for coding agents, D178 and D230 — the card where an agent is signed out or a start needs a sign-in, `view="manage"` the list of a person's saved sign-ins with the admins' switch, `view="button"` a button that opens it; it talks to `/api/xbin/agent/signins`, which answers a person's own session only, so it works in xbin's own documents — the tile window, the workspace agent's chrome, an `/xbin/…` page — and not inside a tile's frame, which asks the chrome instead; with `/vendor/agent-signins.js`, its calls and words, and `/vendor/agent-signin-list.js`, its list and styles; `view="trust"` is the "I trust this tile's source" card — events `bx-signin-trusted`, `bx-signin-declined`; `/vendor/agent-armed.js` is how a widening control is held for a deliberate click: `uncovered`, `ArmedButtons` (a button is armed for its `data-armed` value — change it with the content the button stands for, and it waits again); `/vendor/signin-scan.js` stays served for the tile's own sign-in), `/vendor/agent-prefs.js` (the person's agent preferences as the launcher and the Agent tab use them, D229: `agentPrefs()` over `GET`/`PUT /api/xbin/agent/prefs`, with this browser's older record as the migration source and the fallback), `/vendor/bx-settings.js` (`<bx-settings>`, the settings window, D341 — [elements.md](/docs/elements.md) §The settings window; with `/vendor/settings-registry.js`, xbind's own sections a line each, `/vendor/settings-sections.js`, their elements, `/vendor/settings-css.js`, `settingsCssText` — the rows, switch, segmented control and table its sections draw with — and `frameCssText`, and `/vendor/settings-page.js`, `/xbin/settings`), `/vendor/bx-mobile-screen.js` (`<bx-mobile-screen>`, the editor of the xbin app's mobile screens, D348 — [elements.md](/docs/elements.md) §The mobile screen editor; with `/vendor/mobile-screens.js`, the writer's rules over a screen and the layout pref (pure), `/vendor/mobile-store.js`, `/xbin/mobile`'s store and the org screens' drafts and publish, `/vendor/mobile-picker.js`, its own tile picker, `/vendor/mobile-screen-css.js`, its styles, `/vendor/mobile-page.js`, `/xbin/mobile`, and `/vendor/xb/card-grid.js`, the app's grid — columns, rows, a card's box, the flow — which the preview host's `&card=` uses too, [native.md](/docs/native.md) §The grid and the card), `/vendor/bx-inbox.js` (`<bx-inbox>`, the person's notification inbox, and `<bx-inbox-popups>`, D347 — [elements.md](/docs/elements.md) §The notification inbox; with `/vendor/inbox-client.js`, `inboxStore()`, the page's one store of the person's rows, following the `notifications` event; `/vendor/inbox-model.js`, pure: rows reconciled by `seq`, counts, grouping, filters, where a row's link leads (`targetOf`), popups by level; `/vendor/inbox-seen.js`, `seenWhile(el, () => selector)`, by which xbind's chrome that shows a source reads its rows; `/vendor/inbox-acts.js`, `<bx-inbox-acts>`, a tile's buttons on its notification (D423); `/vendor/inbox-popups.js`, `/vendor/inbox-css.js` with `chipCssText` for a shell's chip, `/vendor/inbox-prefs.js`, `<bx-inbox-prefs>`, Settings › Notifications, and `/vendor/inbox-page.js`, `/xbin/inbox`), `/vendor/harness-admin.js` and `/vendor/harness-prefs.js` (`<bx-harness-admin>` and `<bx-harness-prefs>`, the settings window's two Coding agents sections, D340 — [elements.md](/docs/elements.md) §The Coding agents sections; with `/vendor/harness-words.js`, their words and rules, and `/vendor/harness-css.js`; `/vendor/harness-hidden.js` is how a launcher folds the coding agents a person hid, and `/vendor/harness-hidden-line.js` the Agent tab's line of them), `/vendor/win-resize.js`
(a floating window's resize corner over the kit's `dragResize`, D217),
`/vendor/frame-testapi.js` (`<bx-frame>`'s
test surface for the UI harness), and the shell's own siblings under
`shell/`. They are served, and they will keep being served, but their
shapes follow the shell.

**The tile window's open files** (D286) are `/vendor/code-buffers.js`,
shell-only like the window: one registry per tile on the page, through
which code in the shell — the assistant beside the editor — reads what the
person has open, unsaved text included, and proposes changes the person
accepts in the editor. Nothing of a proposal is written before it is
accepted; an accepted chunk is an ordinary edit of the text (undo takes it
back) and autosave writes it.

```js
import { buffersFor, setInlineProvider } from '/vendor/code-buffers.js';

const b = buffersFor('apps/x');                  // one per component per page
b.active();      // {path, selection: {from, to, text}, cursor: {offset, line, col}} | null
b.open();        // [{path, dirty, pending}]
await b.read('main.go');                 // {content, rev} | {absent} | {binary} | {truncated}
await b.read('main.go', { proposed: true });   // with its pending proposal applied
const p = b.propose('main.go', newText, { label: 'Rename x' });
await p.staged;  // shown in its editor, or waiting for its tab — or refused, in words
const { accepted } = await p;
                 // 'all' | 'some' | 'none' once every chunk is decided; its tab opens
b.openFile('main.go');                   // its tab, opened or brought forward
const off = b.on('change', () => { /* open files, dirty state or proposals changed */ });
setInlineProvider(async function* ({ component, path, before, selected, after, instruction, signal }) {
  yield 'the replacement, ';                    // streamed into a pending change
  yield 'a piece at a time';                    // Ctrl/Cmd+Enter accepts, Esc rejects
});
```

`read` of a file no editor holds asks the server (`GET /code/file`). A
path that doesn't exist is proposed as a new file (its tab opens on it;
Accept creates it). `propose`'s promise carries `staged`, which settles
once the proposal is in the file's editor or waits for its tab, and
rejects — the decision too — with words for the person (and a model) when
it can't be taken: the file is read-only for them (the server's
`writable`; for a new file, the tree's), binary or over 512 KiB, or no
window is open to show it. A second `propose` for a file replaces the
pending one, which resolves `{accepted, replaced: true}`; closing the tab
before every chunk was decided resolves `{accepted, closed: true}`. `active()`'s offsets are the
editor's: a line break counts one, whatever the file's line ends. Without
an inline provider, Ctrl/Cmd+K is not offered. The editor dispatches
`bx-assist-open {component, path, selection}` (bubbling, composed) on
Ctrl/Cmd+L. A tile's frame has none of this: it reads code with
`code`/`code:<comp>` grants ([protocol/code.md](/docs/protocol/code.md)).

**CodeMirror 6** is vendored under `/vendor/cm/` (D286): each npm
package's own ESM file at a pinned version, its bare imports rewritten by
`hack/vendor.sh` to `/vendor/cm/` URLs — `/vendor/cm/state.js`,
`view.js`, `language.js`, `commands.js`, `search.js`, `autocomplete.js`,
`lezer-*.js`, `lang-go.js`, `lang-javascript.js` (and `-html`, `-css`,
`-json`, `-markdown`, `-python`, `-rust`, `-yaml`), the stream modes of
`@codemirror/legacy-modes` under `/vendor/cm/legacy/`. No import map is
needed. A tile may import them by URL; their API is CodeMirror's own, at
the version this xbind ships (the script's pins), and an upgrade moves
it within its major version.

The code editor's assistant (D287) is shell-only too: `/vendor/assist/`
— `panel.js` (`<bx-assist>`, the tile window's Assistant tab) and what it
runs on, pure modules a page could load but never needs to: `stream.js`
(a chat-completions stream read), `connector.js` (its calls to the LLM
connector as the person, for a tile), `tools.js`, `prompt.js`, `loop.js`,
`inline.js` (the editor's Ctrl/Cmd+K), `fold.js` (its conversation as the
chat kit's blocks), `store.js`, `host.js`. The tile window wires them
(`/vendor/frame-assist.js`): the panel's host is `hostFor(buffersFor(tile),
tile)`, one a tile a page, and `inline.js`'s provider is registered with
`setInlineProvider` once the first file tab opens, asking with the model
the person picked for that tile. The panel keeps a tile's conversation for
the page's life, not the element's: a tab moved or closed and opened again
shows it as it is, proposals still waiting included. A host's `canEdit()`
false (the tree's `writable`: the person may only read the tile) offers
the model the reading tools only. A tile that wants a model calls the
connector through an `llm` slot of its own ([llm.md](/docs/llm.md)).

**The workspace agent's chrome** (D232;
[workspace-agent.md](/docs/workspace-agent.md) §Using it,
[protocol/delegation.md](/docs/protocol/delegation.md) §The chrome) is
shell-only in a stricter sense: it sends a person's decisions about their
agent, which xbind takes from the person's own session alone, so it works
only in a document that holds one — the shell, `/xbin/agent` — and does
nothing in a tile's frame.

| Module | What it is |
|---|---|
| `/vendor/bx-agent-dock.js` | `<bx-agent-dock>` — the side panel: the agent's own page in a sandboxed frame from its top edge — or the state that explains why there is none —, xbin's parts of the one row over it (`/vendor/agent-dock-head.js`, D412: **Approvals** with its count while something is pending, one ⋯, close), the views that cover it (Approvals, What my agent did, Preferences) and every trusted overlay; the page's `xbin.copy` is answered here, as a tile's frame answers it (`xbin:copy`, [protocol/delegation.md](/docs/protocol/delegation.md)). Properties `open`, `full` (fill the page), `context` (`{tile}` or `{screen}`: told to the page), `page`; methods `toggle()`, `show(view)` (`chat`, `approvals` — `needs` is its older name —, `activity`, `prefs`), `back()`, `review(kind, id)`, `conversation(id)` (open on one of the person's conversations, a notification's `xbin/agent#c=<id>`: told to the page once its frame has loaded, `xbin:agent-conversation`); events `bx-agent-dock {open, width}` (the shell makes room; 432–720 px, 480 to start, remembered per person, the whole page under 640 px) and `bx-agent-open-session {tile, session}`; `bx-agent-new-session {tile, draft}` (cancelable) when the agent's page asks for a new session of a tile's own agent with the person's words — a shell that opens it (`open({session: "new", draft})`) takes the event, and where none does (an older shell, `/xbin/agent`) the dock shows a plain link to the tile and the words to copy |
| `/vendor/bx-agent-approve.js` | `<bx-agent-approve>` — the approval sheet of one request (a tile call, a tile agent's start, a tile's creation), drawn from xbind's reading of it: properties `request`, `person`; event `bx-agent-done {id, verdict}`. Allow is armed 600 ms after the sheet shows and only while nothing covers it; Enter never allows; the wider grant has a second step |
| `/vendor/bx-agent-changes.js` | `<bx-agent-changes>` — the review of a plan or an admin change set: each line drawn as elements (`agent-plan-picture.js`, `agent-plan-draw.js`, D471), a plan's contents by tile, warnings (a warned item starts unticked), blocked items with xbind's reason, the sign-in step, the results, Undo (which proposes a new set). Properties `set`, `person`; events `bx-agent-done`, `bx-agent-review` A **plan** (`set.plan`) is reviewed in the same dialog: lines that create a tile or start a tile agent (the coding agent, the mode and the brief "sent exactly like this"), what each line needs and what needs it (unticking a line unticks those), an `admin` line (unticked, "applied as you": the admin's own tick is the consent), `needsAdmin` lines with **Ask an admin**, and — for an admin — a request `from` another person. After an Apply in which every chosen line was applied a plan's review closes itself (`bx-agent-done {self: true}`); a failure keeps it open |
| `/vendor/bx-agent-panels.js` | `<bx-agent-needs>` and `<bx-agent-approvals>` (the Approvals panel's two parts, D412: what is pending; the standing approvals, **Take back**), `<bx-agent-activity>` (what the agent did, in sentences), `<bx-agent-prefs>`, `<bx-agent-setup>` (the states shown in place of the page) |
| `/vendor/agent-chrome-store.js` | `agentStore()` — the document's one reading of the person's delegation, kept current by the `delegate` events (no polling), and the only place a decision is sent from |
| `/vendor/agent-chrome-words.js` | pure: every word the chrome shows and every choice of its design in one object (`CHOICES`: the dock's bounds, the arming delay, each grant's default duration, the shortcut), the state the dock is in (`dockState`), the chip (`chip`, `needCount`), and what a message from the agent's page is read as (`pageMessage`, from its sibling `/vendor/agent-page-words.js`, re-exported); a change-set line's outcome (`resultOf`, `waitText`, `builtinText`, `importText` — an imported tile's line, D291) is re-exported from its sibling `/vendor/agent-result-words.js`; the log's small words (a grant's width, what an act ran under, the agent's own record-keeping) come from its sibling `/vendor/agent-log-words.js` |
| `/vendor/bx-agent-group.js`, `/vendor/agent-group-words.js` | `<bx-agent-group>` — two or more of the workspace agent's tile calls that wait in the dock's foot (and on `/xbin/agent`) as ONE approval, drawn from xbind's rows of them: a line each (the tile, the call, its body when it fits on a line — else held until the line is opened), all ticked but a warned one, one Allow, "Always, this exact action" for the same call twice or more, "Always, every change to ‹tile›" through the sheet's second step, Deny all for what was shown; the sheet's guard. Properties `requests`, `person`, `hold` (D381: the agent's turn that filed them still runs — shown, but Allow, Deny all, the standing choices, each line's Deny and tick disabled in their places under one line, `HOLD` of `agent-foot-words.js`, armed anew when it lifts); method `rearm()`; event `bx-agent-group-done {ids, verdict}`. The rules (`groupable`, `lineOf`, `groupOf`, `groupView`, `onceBody`, `standingBody`, `GROUP`) are `agent-group-words.js`'s, over the chat kit's `permgroup.js` |
| `/vendor/bx-agent-permits.js` | `<bx-agent-permits>` — a tile agent's permission requests answered in the dock's Needs you (the chat kit's permission card — two or more waiting at once as its one approval, `/vendor/chat/permgroup.js`; the person's own answer through `POST /term/sessions/<id>/permissions/<pid>`): for sessions the person's workspace agent started. Property `session`; event `bx-agent-permitted` |
| `/vendor/agent-plan-words.js` | pure: the rules and words of a plan's review ([protocol/delegation.md](/docs/protocol/delegation.md) §Plans) — which lines start ticked (`planTicks`: never a warned one, an admin's line of one's own plan other than a binding — `ADMIN_TICKED`: an admin's `binding.set` / `binding.remove` without a warning starts ticked, D279 —, or one whose needed line isn't ticked), a tick and the lines that need it (`setTick`, `neededBy`, `canTick`), what stands between a line and its tick (`lineState`: `ok` \| `blocked` \| `needs-admin` \| `decided` \| `unknown` — a kind the page doesn't know is never tickable), a line's notes (`lineNotes`), the review's words with the Ask an admin row (`planWords`), whether the review closes itself after Apply (`closesItself`, `PLAN_CLOSE_MS`), what waits for xbin (`waitingWords`), a start line as the single start's sheet draws it (`startRows`), and what was sent to an admin (`askedWords`). The app's port is held to it by the same vectors |
| `/vendor/agent-chrome-css.js` | the chrome's one stylesheet (`chromeCss`) |

A shell needs three things of these, and the scaffold's
`shell/shell-agent.js` is the pattern: a chip in its top bar from
`GET /api/xbin/delegate/state` (through `chip()`; import
`agent-chrome-words.js` with a guarded dynamic `import()` — an xbind
without it answers 404 and the shell draws nothing), a lazy
`import('/vendor/bx-agent-dock.js')` on the first open, and room for the
dock beside its canvas.

### The emoji picker: `/vendor/bx-emoji.js`

What a person picks a screen's or a folder's emoji with, in the workspace's
chrome. Not a tile API: it draws in the document that calls it, over a menu
or a dialog that is open there.

```js
import { pickEmoji, emojiCss } from '/vendor/bx-emoji.js';

const e = await pickEmoji({ anchor: button.getBoundingClientRect(), value: screen.icon, title: 'Emoji for Ops', sheet: narrow });
if (e !== null) save(e); // '' is none
```

| `pickEmoji({…})` | |
|---|---|
| `anchor`, or `x` and `y` | a DOMRect the pop-up opens under, or a place in px; it stays inside the window |
| `value` | the emoji there is: marked in the grid, with **Remove emoji** beside its name; `clear: false` leaves Remove out |
| `title` | what the emoji is for: a sheet's head, and the pop-up's accessible name |
| `sheet` | a phone's bottom sheet, as `<bx-menu sheet>`: every target 40 px or more |
| → | the emoji; `''` when removed; `null` when dismissed (Escape, a press outside, a second call: one is open at a time) |

The search has the focus at once and finds by name, by keyword and by the
emoji itself; the arrows, Page Up and Down, Home and End walk the grid, Enter
picks. The recent ones, two rows at most, are this browser's (`localStorage`,
`xbin-emoji-recent`). The focus goes back where it was. An emoji it offers is
one a screen may have ([protocol/workspace.md](/docs/protocol/workspace.md)
§Mobile screens), in its base form: no skin tones, though one pasted into the
search is taken as it is.

`emojiCss` is the `.emo` class, a lit `css` to put among an element's styles:
**whatever draws an emoji in the chrome wears it**, so that its font, its size
and its filter are set in one place. The font, `--bx-emoji-font`, is OpenMoji's
black set: line drawings in the text's colour, beside the drawn glyphs and as
quiet as they are. Write the emoji as `iconText(emoji)` of
`/vendor/mobile-screens.js`: with U+FE0F in it a browser takes the system's
colour font, whatever is asked for. Flags (and 🆕) are the system's: that set has
empty frames for them. What is saved is the emoji as it was picked, so the xbin app
draws it as the phone does. For a colour font in its place set both tokens;
`--bx-emoji-filter` quietens it.

All emojis designed by [OpenMoji](https://openmoji.org), the open-source emoji
and icon project. License: CC BY-SA 4.0; `/vendor/fonts/openmoji-black.woff2` is a
changed copy under the same licence, which is beside it
(`LICENSE-openmoji.txt`).

The list is `/vendor/emoji-data.js` (Unicode's emoji and CLDR's English names
and keywords, under the Unicode licence, `/vendor/LICENSE-unicode.txt`), read
with its search, `/vendor/emoji-model.js`, by the first open and never with
the page.

## Native preview modules

`/vendor/xb/render.js` — `<xb-view>`, the reference renderer of the native
vocabulary: it draws a native tree (or the runtime's `mount`/`patch`
messages) the way the xbin app does, light or dark, default or large text,
and reports the user's taps and typing as the app would.
`/vendor/xb/preview-host.js` puts it to work inside a tile's native runtime
document (`/c/<tile>/?native=1&preview=1`), so a browser shows the tile's
native UI; `/vendor/xb/fixture.html?tree=<url>` draws one tree. They exist
for previews and tests — a tile never imports them, and they follow the
app's look rather than a frozen API.

## Theme

The workspace draws in two themes from the Base Two system (D184): **Concrete
Night** (dark) and **Concrete Day** (light). Every colour, font, corner and
shadow is a custom property in `/vendor/theme.css`; everything else uses
`var(--bx-…)`. A person picks one in the shell's settings — *Theme*: System,
Light or Dark, and *Density*: Compact or Comfortable — and System follows
the device's light or dark setting. This section is the mechanism; how a
tile should look with it (the rules, the components, the words) is
[design.md](/docs/design.md).

### Opting in

```html
<!doctype html>
<html lang="en" data-bx-theme="auto">
<head>
  <meta charset="utf-8">
  <link rel="stylesheet" href="/vendor/theme.css">
</head>
<body class="bx">
```

- `data-bx-theme="auto"` makes the document **follow the person**: their
  choice, or the system's when they chose System. It is right in the first
  painted frame, with no script of yours: xbind's document injection adds
  `<meta name="xbin-theme">` / `<meta name="xbin-density">` when the person
  chose something ([protocol.md](/docs/protocol.md)), and the sheet reads
  them and `prefers-color-scheme`. Later changes reach a framed document as
  `xbin:appearance` from its embedder, which `xbin-client.js` applies; a
  page open in a browser tab of its own picks a change of the setting up on
  reload, and follows the system live. No other value of the attribute is
  defined.
- A document that links the sheet **without** the attribute gets Concrete
  Night — new values under the same names — so a tile written for the old
  dark palette, light text hard-coded, stays legible. It turns light only
  when it opts in. Two things there stay as they were: the old status
  names keep their old values (below), and `button.primary`, `.quiet`,
  `.danger` and the 28 px control size are left to the document (Controls,
  below).
- A document that doesn't link the sheet: the core elements in it render
  from their fallbacks, which are Night.
- `<body class="bx">` takes the base: the panel background, the text colour
  and the UI type (13/18; 14/20 comfortable).

Then look at your tile in both themes (the system setting, or the shell's
settings) and keep every colour on a token.

### Theme precedence

What a document that follows the person shows, first match wins (D188):

1. **The device** — the shell's settings, *This device*: Follow my setting,
   Light or Dark. Light or Dark holds in that browser only (its
   `localStorage`, `xbin-theme-device`), whatever the person's Theme says:
   a dark laptop beside a light office screen. Nothing is synced; Follow my
   setting clears it.
2. **The person** — *Theme*: Light or Dark, synced to all their devices
   (the shell's prefs bucket, `theme`).
3. **The system** — *Theme*: System (or no choice): the device's
   `prefers-color-scheme`.

Density is always the person's. A tile needs nothing for this: the device's
theme arrives the way the person's does — in the injected
`<meta name="xbin-theme">` of its first frame (`<bx-frame>` asks for it with
`?xbin-appearance=light|dark` on the tile's URL,
[protocol.md](/docs/protocol.md)) and as `xbin:appearance` when it changes.
The workspace root page applies it before its first paint with
`/vendor/theme-boot.js` (a root from before D188 gets it when the shell
loads); while it is set, the `xbin_theme` hint cookie holds the device's
theme, so xbind's sign-in pages follow it on that browser too.

### Tokens

The values are in `theme.css` itself (Night is its `:root`, Day the block an
opted-in document gets). Every token, with its value in Night, in Day and
in the sheet's other blocks, is in
[theme-tokens.md](/docs/theme-tokens.md) — generated from the sheet, so a
name that isn't there is not a token. The names and what they are for:

| Group | Tokens | For |
|---|---|---|
| Surfaces | `--bx-bg` (the canvas), `--bx-sidebar`, `--bx-panel` (windows, cards, bars, menus, `body.bx`), `--bx-panel-2` (inset panels, toolbars), `--bx-hover`, `--bx-selection` / `--bx-selection-text`, `--bx-border` (hairlines), `--bx-border-strong` (inputs, secondary buttons), `--bx-code-bg`, `--bx-canvas-dot` | backgrounds and edges |
| Text | `--bx-text`, `--bx-muted` (secondary, icons at rest), `--bx-subtle` (placeholders, tertiary) | |
| Accent | `--bx-accent`, `--bx-accent-hover`, `--bx-accent-ink` (text and icons on the accent), `--bx-link` | primary actions, selection, prose links: nothing else |
| Focus | `--bx-focus`, `--bx-focus-gap`, `--bx-focus-width`, `--bx-focus-offset`, `--bx-focus-outline`, `--bx-focus-halo` | the focus ring |
| Status | `--bx-ok`, `--bx-warn`, `--bx-danger`, `--bx-info`, each with a `-bg` tint | always with an icon and a word; warn says that something waits for a person, never that it runs |
| Old names | `--bx-green`, `--bx-amber`, `--bx-red` | text colours that keep working. In a document that opted in they are ok, warn and danger; in one that didn't they keep their values from before Base Two (`#4CAF50`, `#F2A71B`, `#EF5350`), and `--bx-ok` / `-warn` / `-danger` follow them there (`--bx-info` follows `--bx-muted`). A fill is a `-bg` tint with the status colour or `--bx-text` on it — not an old name, whose Day value is a dark text colour |
| Partition marker | `--bx-part` | yours / shared / global ([partitions.md](/docs/partitions.md)) |
| Window chrome | `--bx-titlebar`, `--bx-titlebar-active`, `--bx-title-text`, `--bx-title-text-inactive`, `--bx-window-border`, `--bx-window-border-active`, `--bx-control-hover`, `--bx-close-hover` / `-ink` | |
| Workspace panes | `--bx-pane-bar`, `-side`, `-nav`, `-menu`, each with a `-to` (the end of its gradient), `--bx-pane-menu-hover`, `--bx-pane-edge`, `--bx-pane-run` | the workspace's own chrome (`web/`, the shell) alone: a tile's surfaces are flat ([design.md](/docs/design.md) rule 8); `make theme-check` refuses them in a shipped tile |
| Parts and fields | `--bx-part-tab-shell` / `-terminal` / `-agent` / `-admin` (3px tabs, `--bx-part-tab-h`), `--bx-field-yellow` / `-green` / `-magenta` / `-cobalt` with `-ink`, `--bx-elevated-bg` / `-ink` | brand colour, sparingly (below) |
| Elevation, shape | `--bx-shadow` (a card), `--bx-shadow-rest` / `-active` (windows), `--bx-shadow-pop` (menus, popovers, dialogs, toasts), `--bx-scrim`, `--bx-radius` (2px) | |
| Code | `--bx-syn-keyword`, `-string`, `-number`, `-comment`, `-function`, `-type`, `-attr`, `-builtin`, `-deletion`, `-addition`; `--bx-diff-add`, `-del`, `-hunk`, `-context`, each with `-bg` | highlighted code and diffs |
| Terminal | `--bx-term-bg`, `-fg`, `-cursor`, `-cursor-ink`, `-selection`, and the 16 ANSI colours `--bx-term-black` … `--bx-term-bright-white` | xterm's theme |
| Type | `--bx-sans` (Atkinson Hyperlegible Next), `--bx-mono` (Atkinson Hyperlegible Mono), `--bx-display` (Atkinson Hyperlegible Next at its heading weights); `--bx-font` (the UI shorthand), `--bx-font-micro`, `-meta`, `-ui`, `-body`, `-title`, `-heading`, `-hero`, `-code`, `-number`; each role's tracking: `--bx-tracking-ui` (with `--bx-font`, `-ui`, `-title`, `-number`), `-micro`, `-meta`, `-body`, `-heading`, `-hero`, `-code` (with `--bx-font-code` and `--bx-mono`) | `font: var(--bx-font-…); letter-spacing: var(--bx-tracking-…)` |
| Density | `--bx-row` (28px; 32px comfortable), `--bx-control-h`, `--bx-pad`, `--bx-grid` (4px), `--bx-text-size` / `-line`, `--bx-term-size` / `-line`, `--bx-mono-size` (mono beside UI text: ids, paths, times; 13px, 14px comfortable), `--bx-density` | compact or comfortable |
| Layout, motion | `--bx-titlebar-h`, `--bx-topbar-h`, `--bx-statusbar-h`, `--bx-sidebar-w`, `--bx-rail-w`, `--bx-dock-w`, `--bx-elevated-h`; `--bx-ease-out`, `--bx-ease-in-out`, `--bx-dur-instant` / `-ui` / `-panel` / `-window` (0 under reduced motion) | |
| The theme in force | `--bx-scheme` (`dark` or `light`) | for code that paints |

Rules of use:

- **The accent** is for primary buttons, the selection (its background plus
  a 2px accent rule), the active tab's underline and links in prose — never
  for identifiers, paths, status, row actions or decoration.
- **Status** is an icon, a word and its colour, never the colour alone; the
  `-bg` tints are for alert and badge backgrounds. A brand field colour
  never signals status, and it belongs to the workspace's own chrome only:
  the part tabs on system windows, the elevated banner and the first-run
  screen. A tile uses none ([design.md](/docs/design.md) rule 9).
- **Corners** are `var(--bx-radius)` or 0: no pills, no circles (a status
  dot is an 8px square, an avatar a square).
- **Type** is the roles' tokens, never a size of your own: UI text
  `var(--bx-font)` (14.5px on an 18px line; `--bx-font-ui`, `-title`,
  `-number`), running text `--bx-font-body` (15.5px), timestamps and meta
  `--bx-font-meta` (14px), the micro caps of section labels
  `--bx-font-micro` (13px, uppercase), and nothing under 13px. Mono for
  paths, commands, hostnames, ids and times; display type for headings and
  empty states; tabular figures (`font-variant-numeric: tabular-nums`) in
  tables and numbers.
- **A role is a font and a tracking.** The `font` shorthand carries no
  letter-spacing, and an em of letter-spacing is fixed where it is declared
  (a child of another size, or in the mono face, inherits the pixels), so
  the rule that sets a role's font sets its tracking beside it:
  `font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta)`,
  `font-family: var(--bx-mono); letter-spacing: var(--bx-tracking-code)`.
  `body.bx` sets the UI tracking and `pre`, `code`, `kbd` and `samp` in a
  `.bx` document the code one, so plain markup needs nothing. Text without
  its tracking still reads; it is spaced as its parent is. The exception
  is an element that lays out its own character grid (xterm): give it the
  face with `letter-spacing: 0`. xterm's cell is the face's advance, and it
  spaces its rows from glyph widths measured in its own elements, which
  inherit a tracking: every glyph is then drawn that much wider than its
  cell and a line runs past the screen's edge. `<bx-terminal>` and
  `<bx-logs>` do this themselves.
- **Weights** are written as always: `font-weight: 400` for text and `600`
  (or `<b>`) for strong. The families are served as the cuts the design
  draws in, so 400 draws Atkinson's 450 and 600 or 700 its 780 (mono: 500
  and 800); headings (`--bx-display`) keep 600 and 800 as they are.
- **Elevation**: windows `--bx-shadow-rest` / `-active`, anything that pops
  over `--bx-shadow-pop`, scrims `--bx-scrim`, cards a border.
- **In a shadow root** the document's rules don't reach: give it
  `button, input, select, textarea { font: inherit; letter-spacing:
  inherit }` (the browser resets both on a control), the code font and its
  tracking on `pre, code`, `::placeholder { color: var(--bx-subtle); opacity: 1 }` and
  `:focus-visible { outline: var(--bx-focus-outline); outline-offset:
  var(--bx-focus-offset); box-shadow: var(--bx-focus-halo) }`.
- **Fallbacks** are `var(--bx-x, <its Night value>)`, or none.
- **Code that paints** (a canvas, SVG built in JS, xterm) reads tokens with
  `token()` and paints again in `onAppearance()` (below).
- Nothing tuned for one theme only. `make theme-check` keeps the
  workspace's own code to these rules ([maintenance.md](/docs/maintenance.md));
  your tiles are yours, and the rules are how they match.

### Controls

In a `.bx` document (or on a `.bx` element): `button` is a secondary button
(the panel, a `--bx-border-strong` edge, 600 weight), and `input`, `select`
and `textarea` are fields with a strong edge; every interactive element
gets the focus ring on `:focus-visible`; tables get tabular figures;
`.bx-label` is the micro caps label. `.bx-facts` (any document that links
the sheet) is a row of facts: two facts side by side, each its own element,
a gap apart and nothing drawn between them; `.bx-facts.wrap` where the line
may wrap; `/vendor/bx-facts.js` has the same rules for a shadow root. In a
document that **opted in**, `button.primary` is the accent fill with the
accent ink, `button.quiet` text
only, `button.danger` the destructive outline (a danger fill only inside a
confirmation), a disabled button fades, and controls are 28 px (32 px
comfortable). Those wait for the opt-in because a document from before Base
Two may give the same class names a meaning — and sizes — of its own; and
they are written at the base rule's specificity (`.bx button`), so your own
later `button.primary { … }` still wins. An opted-in document also gets
`accent-color` for checkboxes, radios and ranges, and themed placeholders
and text selection.

### A palette of your own

A document may set the tokens itself — its own `:root { … }` after the
`theme.css` link wins in both themes. A tile from before Base Two did it
through the old names (`--bx-bg`, `--bx-panel`, `--bx-panel-2`,
`--bx-border`, `--bx-text`, `--bx-muted`, `--bx-accent`, `--bx-green`,
`--bx-amber`, `--bx-red`, `--bx-term-bg`, …), and in Night the roles Base
Two added on top of them are written from them, so they follow:

| Role | Written from (Night) |
|---|---|
| `--bx-hover` | the panel, 8.3% toward `--bx-muted` |
| `--bx-code-bg` | `--bx-bg`, 5% toward `--bx-text` |
| `--bx-accent-hover`, `--bx-accent-ink`, `--bx-link` | the accent 25% toward white; `--bx-bg`; the accent |
| `--bx-ok-bg`, `-warn-bg`, `-danger-bg`, `-info-bg` | 12% of the status colour over the panel |
| `--bx-ok`, `-warn`, `-danger`, `-info` (a document that didn't opt in) | `--bx-green`, `-amber`, `-red`, `--bx-muted` |
| `--bx-titlebar`, `-titlebar-active`, `--bx-title-text`, `-inactive` | the panel 34% toward `--bx-bg`, the panel 12.1% toward `--bx-muted`, the text, `--bx-subtle` |
| `--bx-pane-*` | steps of the panel, the sidebar and `--bx-border` |
| `--bx-window-border`, `--bx-control-hover`, `--bx-close-hover`, `-ink` | `--bx-border-strong`, `--bx-border`, the danger colour, `--bx-bg` |

Each computes to Concrete Night's value exactly when nothing is set. The
rest are values of their own: set them too if your palette needs them —
`--bx-selection` with `--bx-selection-text`, `--bx-focus` with
`--bx-focus-gap`, `--bx-subtle`, `--bx-border-strong`, `--bx-part`, the
syntax (`--bx-syn-*`) and diff (`--bx-diff-*`) palettes a `<bx-code>`
draws code in, and the terminal's (`--bx-term-*`). A document that opts in
gets Concrete Day's own values for those roles in light; set them in your
`:root` rule for both themes if you keep a palette of your own there.

### `/vendor/bx-theme.js`

```js
import { token, onAppearance } from '/vendor/bx-theme.js';

const paint = () => {
  ctx.fillStyle = token('--bx-panel', canvas);
  ctx.strokeStyle = token('--bx-accent', canvas);
  // …
};
paint();
onAppearance(paint); // the person's change, the system's light/dark or contrast
```

| Export | What |
|---|---|
| `appearance(doc?)` | `{theme, density}`: `'system'`, `'light'` or `'dark'`, and `'compact'` or `'comfortable'`, as the document has them |
| `follows(doc?)` | the document opted in (`data-bx-theme="auto"`) |
| `scheme(el?)` | `'light'` or `'dark'`: what `el` renders in now |
| `token(name, el?)` | a token's current value at `el` |
| `onAppearance(cb, win?)` | `cb(appearance)` after a change of the person's choice, the system's scheme or its contrast setting; returns an unsubscribe |
| `setAppearance({theme, density}, doc?)` | change the document's appearance (the shell's settings do; a tile has no reason to) |
| `appearanceMessage()`, `applyAppearanceMessage(data)` | the `xbin:appearance` relay (`<bx-frame>` and `xbin-client.js` use them) |
| `rememberTheme(theme)`, `THEMES`, `DENSITIES`, `MESSAGE`, `EVENT`, `COOKIE` | the hint cookie (the device's theme while it overrides), and the names |
| `deviceTheme(win?)`, `setDeviceTheme(v, doc?)`, `syncDeviceTheme(doc?)` | this browser's override (D188): `'light'`, `'dark'` or `''`; set or clear it and apply; apply what is stored (the shell does, on load and on another tab's change) |
| `personTheme(doc?)`, `personAppearance(doc?)`, `setPersonAppearance(next, doc?)` | the person's own choice under an override (set aside on `<html data-bx-theme-person>` while the page shows the device's), and changing it |
| `effectiveTheme(person, device)`, `deviceUrl(url, doc?)`, `DEVICE_KEY`, `DEVICE_PARAM` | the precedence (§Theme precedence), and a tile URL that asks for the override |

### Icons

`/vendor/bx-icons.js` draws the workspace's glyphs, in place of emoji and of
symbols set in whatever font a button fell back to. An icon is 16px (or
`size="20"`), takes `currentColor` and sits on the text's baseline:

```js
import '/vendor/bx-icons.js';
html`<button title="Close" aria-label="Close"><bx-icon name="xmark"></bx-icon></button>`;
html`<span class="st"><bx-icon name="warning"></bx-icon> 2 warnings</span>`;
```

`<bx-icon name="…">` is decorative (hidden from assistive technology);
`label="…"` makes it an image with that name; an icon-only button needs its
own `aria-label` or `title`. `iconSvg(name, {size, label})` returns the same
SVG as a string, `hasIcon(name)` says whether a name exists, and `ICON_NAMES`
lists them all. A name that doesn't exist draws nothing (and says so once in
the console). `<option>` text can't hold an icon: there the word stands
alone. The names follow the native vocabulary's where the meaning is the
same:

`agent` `archive` `arrow-left` `arrow-right` `bell` `bell-slash` `bolt`
`box` `branch` `calendar` `call` `caret-down` `caret-right` `chart` `chat`
`check` `chevron-down` `chevron-left` `chevron-right` `chevron-up`
`clipboard` `clock` `code` `columns` `compact` `copy` `cpu` `database` `deploy`
`device` `diff` `doc` `download` `ellipsis` `error` `eye` `eye-slash`
`file` `filter` `folder` `gauge` `globe` `grid` `grip` `home` `host` `info` `key`
`link` `list` `live` `lock` `mail` `maximize` `menu` `minimize` `minus`
`network` `ok` `org` `paperclip` `pause` `pencil` `people` `person`
`photo` `pin` `play` `plug` `plus` `popout` `power` `question` `refresh`
`restore` `save` `search` `send` `server` `settings` `shield` `signal`
`split` `tabs` `tag` `terminal` `thought` `tiling` `trash` `undo` `unlock` `upload` `vm` `wait`
`warning` `window` `xmark`, and the aliases `attach` `back` `building`
`channel` `close` `collapse` `danger` `edit` `expand` `external` `forward`
`gear` `gpu` `hourglass` `image` `laptop` `logs` `more` `package` `phone`
`rack` `reload` `stop` `storage` `team` `user` `view-as` `warn` `wrench`.

A person's own emoji (a folder's icon, an agent class's) is their content,
and is shown as they wrote it; the workspace's chrome draws one in the class
of [`/vendor/bx-emoji.js`](#the-emoji-picker-vendorbx-emojijs).

### A tile's icon

Every tile has an icon, a square plate of one colour that xbind serves as
PNG ([tile-icons.md](/docs/tile-icons.md) is how to draw one;
[protocol/tiles.md](/docs/protocol/tiles.md#tile-icons) the route). Where a
page names a tile — its own or another's — the icon stands left of the
name, at the row's text height: 16 px in a 28 px row, 20 or 24 where the
surface is larger. `/vendor/bx-tile-icon.js` draws it:

```js
import { feedTileIcons } from '/vendor/bx-tile-icon.js';
const rows = await xbin.fetch('/api/xbin/components').then((r) => r.json());
feedTileIcons(rows); // optional: the listing your page already has (each time it reads it)
html`<span class="row"><bx-tile-icon tile="apps/crm" size="16"></bx-tile-icon> CRM</span>`;
html`<button title="CRM" aria-label="CRM"><bx-tile-icon tile="apps/crm" size="24"></bx-tile-icon></button>`;
```

- **What it draws.** The row's `iconImage` is the picture's tag: the
  element asks for `/api/xbin/tile-icon?tile=…&size=…&v=<tag>` with a
  1x/2x/3x `srcset` from the sizes xbind serves (the smallest at least the
  drawn size times the screen's density), `&ground=night` on a dark theme,
  and the frame token in a sandboxed page (`xbin.url`). The plate is drawn
  edge to edge: no border, background, rounding or tint of yours on it.
  Dim it with `opacity` (a disabled or sleeping tile); never with a filter
  that changes its colours. A badge may sit on its top-right corner.
- **While it loads** it is a grey square of the same size (the theme's
  `--bx-border`), so nothing moves when the picture arrives.
- **No picture.** A row without `iconImage` (an xbind from before tile
  icons, a tile not in the listing) or a picture that fails to load shows
  the element's children instead — put the glyph you showed before inside
  it — or, with none, nothing at all: the element then takes no room
  (`display: contents`). It never shows a broken image.
- **The listing.** Tags come from `/components`: hand it the listing your
  page reads with `feedTileIcons(rows)` (or the promise of it, before you
  draw), every time you read it again. A page that never does gets one
  read made for it, shared by all its icons, and read again on a tile's
  change event (`reload`, `grants`, `users`): a changed icon file or title
  changes the tag, and the picture follows.
- **Accessible name.** Beside a name it is decorative (hidden from
  assistive technology). Standing alone, `label="…"` makes it an image
  with that name; give its button the name as `title` too.
- **An older xbind.** A page your workspace keeps (its shell, a
  template's page) can be newer than its xbind: import the module with
  `import('/vendor/bx-tile-icon.js').catch(() => null)`, keep the glyph as
  the element's child, and add `bx-tile-icon:not(:defined) { display:
  contents; }` to your styles — an xbind without the module then shows
  exactly what it showed before.

### `/vendor/theme-boot.js`

For a page xbind serves with no document injection (its own partitions
page): a classic script in `<head>`, before the `theme.css` link, that
copies the `xbin_theme` hint cookie the shell keeps into
`<meta name="xbin-theme">`, so the page opens in the person's theme. The
workspace root page runs it too (D188): when the browser has a device
override (§Theme precedence) it replaces the injected meta with the
device's theme, keeping the person's on `<html data-bx-theme-person>`. A
tile never needs it: its documents get the injection.

### The boot indicator

While a page's root element is not yet defined — `<bx-shell>` wherever
it is, or the element of one of xbind's own pages as the body's child —
`theme.css` draws a short accent bar over "Loading the workspace…"
("Loading…" on xbind's pages), centred, from the first paint: on a slow
link the shell's modules take a while, and the page says so instead of
staying blank (D298). The undefined `<bx-shell>` takes the box and canvas
colour its own `:host` gives it (`display: block; height: 100vh`), so
nothing moves when it starts. In a top-level document `/vendor/bx-boot.js`
(loaded by `xbin-client.js` for the shell, by xbind's pages themselves)
adds a line under it 2 s after the navigation began — "Still loading on a
slow connection" and how much has arrived — and, when the page finished
loading and the element never was defined (a module failed or threw),
turns the indicator into "The workspace didn't start" and points at the
browser's console. All of it is gone the moment the element is defined.
The rules match only these elements, so a tile document that links
`theme.css` and uses none of them is untouched; a tile that nests a shell
gets the indicator from CSS alone. A root page of your own needs nothing
for it: keep `<bx-shell>` in the body and link `theme.css`.

## Screen modes: the size your tile is given

A person picks how each screen is arranged (the screen tab's menu or the
canvas menu: Layout; D187, D193), and the screen keeps it — a screen
shared to an org arrives in its mode for every member:

- **Canvas** — tiles anywhere on a grid of 48 px cells, each window the
  size the person dragged it to (down to about 192 × 144 px); the page
  scrolls both ways.
- **Fixed width** — the same grid cut to 48 columns that stretch with the
  browser window (rows stay 48 px): a window's **width follows the
  browser's**, its height is fixed.
- **Document** — rows of one, two or four tiles, each as tall as its
  document (§Document mode, below).
- **Tiled** — one tile fills the screen; each tile opened splits a tile's
  space in two, and the person drags the dividers or drops a tile on half
  of another (or of the screen). A window's width and height both change
  as tiles come and go. A new screen starts Tiled (D205), and so does a
  new workspace's first one, the welcome tile alone (D277).

A tile can't tell which mode it is in, and needn't: reflow to whatever
size the frame is, from about 192 px wide to the whole window, and scroll
inside when the content is taller than a fixed-height window (Canvas,
Fixed width, Tiled). Never scroll sideways.

## Document mode: how a tile grows

A person can switch a screen to **Document mode** (the screen tab's menu:
Layout ▸ Document; D187): the screen becomes a scrolling page of rows, one
tile per row (as wide as the page) or two or four side by side, and each
tile is **as tall as its document** — no fixed window height, no scrolling
inside the tile. The person may limit the page's width (a handle on its
right edge, D193), so a one-tile row can be anything from about 480 px to
the whole window. On the canvas the same tile is a fixed-size window, as before; a tile
can't tell which it is in, so write it to work in both.

- **How it grows.** `xbin-client.js` (which xbind injects into every tile
  document) reports the height of your `<html>` element to the frame
  (`xbin:resize`), and in Document mode the frame takes it (24–20000 px).
  Nothing to call: when your content changes height, the frame follows.
- **Report your height naturally.** Let `html` and `body` be as tall as
  their content. Don't pin them to the viewport — `height: 100%`,
  `height: 100vh` or `min-height: 100vh` on `html`/`body` (or a full-height
  flex column with an inner `overflow: auto` pane) makes your document
  exactly as tall as the frame, so it can never grow: the tile stays at the
  480 px it starts with and scrolls inside, like a window. The person can
  still give such a tile a fixed height (the handle under its card).
- **Apps that scroll inside on purpose** — a terminal, a chat with its
  composer pinned to the bottom, a map — keep the viewport pin: they are
  windows, and the handle is how a person sizes them on a page.
- **Short is fine.** A tile with little to show is a short card; don't pad
  it to a height.
- **Narrow still applies.** A row of four tiles is a quarter of the page
  each, and below 820px every row is one column: reflow, never scroll
  sideways.
- **Growing is safe while the person works.** The focused tile's title
  bar holds its place in the window (D191): a page that grows or shrinks
  under someone's hands — a list expanding, a form showing its errors —
  moves the tiles below it, not what the person is looking at; and when
  another tile grows above the focused one, the page scrolls with it. You
  don't scroll the shell yourself: nothing to call.

## Headings and text on a screen

A person can put **headings** (H1–H3, one line) and **text** (Markdown)
on a screen without making a tile for them (D192): the canvas menu or a
tile's menu → Add heading or text ▸, or the screen tab's menu → Add
heading / Add text. They sit on the canvas's grid
like tiles (dragged by their grip, resized by their corner, pushing tiles
and being pushed), are edited in place with a double-click, and in
Document mode each is a row of its own, as wide as the page. They
are the shell's, not a tile's: no frame, no tile API, nothing a tile can
read or change. What it means for a tile: it may share the page with a
heading that already names the section, so it needn't repeat a page title
of its own in a Document-mode screen.

Text is rendered by `/vendor/bx-md.js`: raw HTML shows as text, images
as their alt text, links only to safe schemes and in a new tab with no
opener. Who may change them is who may change the screen's tiles — the
person on a personal screen; on an org screen, its `edit` level, through
the same draft and **Save and update for everyone**.

**Where they live** (for tools that read or write layouts): a screen's
`blocks` array beside its `tiles` — never inside it —
`[{id, kind: "heading"|"text", text, level?, x, y, w, h, doc?}]`: in the
`layout` pref's `screens[i].blocks` for a personal screen, and the org
screen's `blocks` ([protocol/workspace.md](/docs/protocol/workspace.md) `PUT /screens/org`)
for a shared one. `x, y, w, h` are the canvas geometry in logical px on
the 48 px grid, `doc` the Document-mode place (`{row, col, cols}`, the
same numbering as the tiles'), `level` 1–3 on a heading (default 2). A
reader that knows only `tiles` sees the screen as before; one that
rewrites a layout keeps every field it doesn't know, `blocks` included.

## The debugger's creative views and their renderer

"Diagnose context" (D355, [protocol/trace.md](/docs/protocol/trace.md))
has three views beyond its graph, each a `ViewDef` of the kit
(`/vendor/trace/kit.js`), and the small WebGL2 renderer they are drawn
with — the kit's own, no third-party library. Nothing of either loads
until a view's tab is first opened: a debugger imports only
`/vendor/trace/views3d/index.js` (a few hundred bytes), whose `VIEWS3D`
are the three defs, each `load()` an `import()` of its module. The 3D code
is under 300 KB gzipped in all (about 65 KB today) and draws its first
frame of a 5,000-call trajectory within 400 ms of being opened (the UI
harness's `trace3d` pass checks both).

| View (`id`) | What it shows | Its 2D drawing |
|---|---|---|
| Context volume (`volume`) | x = a run's calls, y = the place in the prompt (token offset), z = a sheet per part group; a part is a ribbon across the calls that hold it in place. A veil in front covers what the provider read from its cache; a red frame marks a request that changed early (everything above was sent anew — a note rewritten near the start kills the cache); compactions, notes written, model switches, holds, sub-runs and the parts findings name are marked where they are. | a heat map, calls × offset |
| Influence (`influence`) | sentences of the prompt (instruction files, system sections, notes, the person's words) between the analyses' explanations that cite them (verified citations only) and the agent's actions that were made while they were in context and share rare words with the action's arguments (found with no model, said as "possible") | the default: a force layout of our own |
| State path (`state`) | each call's state — the recent conversation and the tool calls it answers — as a MinHash signature, projected by PCA in a module worker and joined in order: progress moves on, a loop stands still, a compaction jumps | a recurrence plot, calls × calls: a loop is a bright square on the diagonal — the drawing this view opens on (the projected path is an overview beside it) |

Each view also says, in an element of its own, what its source lacks
(an event-log-only trajectory has no requests: the volume draws the
context size the agent reported, the state path a state per tool call),
lists what stands out without a model beside the drawing, and follows the
selection of the other views (`api.select`). The 2D drawing is the default
under `prefers-reduced-motion` and where there is no WebGL2. Keys: ←/→ move
along the calls, ↑/↓ the layer (a part group, what "alike" means, a kind
of node), `[` `]` the previous or next change, Shift+arrows turn the
camera (and pan a 2D drawing), Ctrl+arrows pan the camera, `+` `−` zoom,
`0` resets, `V` switches the drawing, Enter selects, Escape clears.

### The renderer: `/vendor/trace/gl/`

| Module | Gives |
|---|---|
| `renderer.js` | `hasWebGL2()`; `createRenderer(canvas, {camera, clear, onFrame, onLost, onRestored})` → `null` without WebGL2, else `{set(name, layer), remove(name), show(name, on), draw(), pick(x, y), project(p), ray(x, y), sync(), size(), stats(), setClear(rgba), loseContext(), restoreContext(), destroy()}`; `packer(kind, n)` → `{push(…), count, data()}` |
| `camera.js` | `createCamera({target, distance, yaw, pitch, fov, reduced})` (orbit, pan, zoom, `fit(points, aspect)`, `reset()`, a glide unless `reduced`); `attachControls(el, camera, {change, click, hover})` (drag orbits, Shift-drag or the right button pans, the wheel or a pinch zooms; a click is not a drag); `cameraKey(event, camera, height)` — the shared camera keys |
| `overlay.js` | `createLabels(stage)` → `{set(items), place(project, w, h)}`: DOM labels in the UI's fonts, the most important placed first and none over another, slid inside the stage at its edges |
| `colors.js` | `readPalette(el)` — every colour a view paints with, read from the theme's tokens at runtime (read it again on `onAppearance()`); `GROUPS` (each part group's token and words, for a legend); `rgba8`, `mix`, `css` |
| `math.js` | column-major 4×4 matrices, `project`, `ray`, `hitZ` |

A layer is one kind of instance in one buffer, drawn in `order`:

| `kind` | An instance (`packer(kind).push(…)`) | For |
|---|---|---|
| `trap` | `x0, y0, h0, x1, y1, h1, z, rgba` — a quad in the plane z between the edge (x0, y0…y0+h0) and (x1, y1…y1+h1) | a bar, a ribbon, a fold |
| `line` | `x0, y0, z0, x1, y1, z1, width (CSS px), rgba` | an edge, an axis, a path |
| `point` | `x, y, z, size (CSS px), shape (0 disc, 1 square, 2 ring), rgba` | a node, a mark |

and takes `blend` (premultiplied alpha), `depthTest`, `depthWrite`,
`pickable` (default true) and `pickPad` (CSS px added around lines and
points for picking). `pick(x, y)` renders the ids once, offscreen, and
returns `{layer, index}` of the instance under the point — the index is
the order `push` gave it. The frame loop draws only when asked (`draw()`)
or while the camera glides, then stops. A lost context is said through
`onLost` and restored by itself: the layers are kept on the CPU and
uploaded again before `onRestored`.

### A view of your own with it

An extension's view (`TraceExt.views`, an id the kit does not use) mounts
the same way — keep its module behind `load()`:

```js
// my-view.js — the calls' prompt sizes as bars (a sketch: the kit's views are the full pattern)
import { createRenderer, packer, hasWebGL2 } from '/vendor/trace/gl/renderer.js';
import { createCamera, attachControls, cameraKey } from '/vendor/trace/gl/camera.js';
import { createLabels } from '/vendor/trace/gl/overlay.js';
import { readPalette, rgba8 } from '/vendor/trace/gl/colors.js';
import { onAppearance } from '/vendor/bx-theme.js';

export function mount(el, api) {
  const canvas = el.appendChild(document.createElement('canvas'));
  canvas.style.cssText = 'width: 100%; height: 100%; display: block';
  if (!hasWebGL2() || matchMedia('(prefers-reduced-motion: reduce)').matches) { /* draw a 2D fallback, and say so */ }
  let pal = readPalette(el);
  const camera = createCamera({ target: [1, 0.5, 0], distance: 3 });
  const labels = createLabels(el);
  const r = createRenderer(canvas, { camera, clear: pal.bg, onFrame: () => labels.place((p) => r.project(p), r.size().w, r.size().h) });
  const off = attachControls(canvas, camera, {
    change: () => r.draw(),
    click: (x, y) => { const hit = r.pick(x, y); if (hit) api.select(`call:${hit.index + 1}`); },
  });
  async function paint() {
    const page = await api.source.calls({ fields: ['in'] });
    const max = Math.max(1, ...page.cols.in), bars = packer('trap', page.count);
    page.cols.in.forEach((t, i) => bars.push(i * 0.01, 0, t / max, i * 0.01 + 0.008, 0, t / max, 0, rgba8(pal.blue)));
    r.set('bars', { kind: 'trap', data: bars.data(), count: bars.count });
    labels.set([{ p: [0, 1.05, 0], text: `${Math.round(max / 1000)}k tokens`, cls: 'tick' }]);
  }
  paint();
  const offTheme = onAppearance(() => { pal = readPalette(el); r.setClear(pal.bg); paint(); });
  el.addEventListener('keydown', (e) => { if (cameraKey(e, camera, canvas.clientHeight)) r.draw(); });
  return { select() {}, update: paint, destroy() { offTheme(); off(); r.destroy(); labels.destroy(); canvas.remove(); } };
}
```

What the kit's own views keep to, and a builder's should: every colour
from `readPalette` (no literal colour, `make theme-check`), a 2D drawing
that is the default under reduced motion and without WebGL2, a line that
says what the picture means and how to read it, a note when the source
lacks what the view needs (draw nothing misleading), the keyboard, and a
level of detail that keeps 5,000 calls interactive (the volume reads at
most 400 requests of a lane, coarse to fine, and says so).

## Rules

- **URLs are frozen.** A module served today stays at its path; a helper
  that moves leaves a re-export behind (`clampBox` in `bx-frame.js`).
- **One home per helper.** `make js-check` refuses a second definition of
  a kit helper (`api`, `jbody`, `esc`, `deepActive`, `pathHas`, `clampBox`),
  of the code viewer's highlight helpers, of `bx-theme.js`'s and
  `bx-icons.js`'s, or of the markdown renderer's (`mdInto`, `mdCssText`,
  `closedFence`, …), anywhere in the shipped trees.
- **No middle dot between facts.** Two facts shown side by side are two
  elements (`<span class="bx-facts"><span>ana</span><span>3 min
  ago</span></span>`, or chips where they are states), or one sentence (a
  comma, "and", a colon, parentheses); where only plain text fits — a
  tooltip, an `aria-label`, an `<option>` — a comma, parentheses or a dash.
  Never "·" or another glyph in its place. `make theme-check` enforces it
  for the workspace's own code (the `middot` check).
- **Theme fallbacks stay.** Core elements carry `var(--bx-x, <literal>)`
  fallbacks so a document that never linked `theme.css` still renders;
  `make theme-check` keeps every literal equal to Concrete Night's value in
  `theme.css`. Your own document decides its theme: link the sheet (and opt
  in to follow the person), or set the tokens yourself.

## lit pitfalls met in this codebase

- A plain field (not in `static properties`) never re-renders on its own —
  call `this.requestUpdate()` after changing one that the template reads.
- `?selected` on `<option>` never *resets* a `<select>` back to a value the
  DOM already moved away from; set `.value` on the select after render.
- Re-creating an `<iframe>` (a changed `sandbox` attribute applies only to
  the next navigation) needs lit's `keyed()` — see `bx-frame`.
- `e.target` is retargeted at shadow boundaries: an `<input>` inside a
  nested element never matches `e.target.closest('input')`; use
  `pathHas(e, 'input')` from the kit.
- `<select>` dropdowns never render in headless screenshots; the harness
  dumps their options to text instead.
