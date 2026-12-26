# The builtin tiles in the app, rebuilt on the new controls — the agent template first

> Status: live (2026-12-26, being built), D424–D428. The contract for the added controls is in `web/xb/vocab.js` (`steps`, `dock`,
> `composer` rev 5, `actions` rev 4, `row` rev 6, `transcript` rev 5, `message` rev 5, `toolcard` rev 3, `approval` rev 2).

The owner, 2026-12-26: "Rebuild builtin tile native ios UX with the new features, especially focus on AgTT, that should be
really really good; If anything more is needed in terms of native ux elements add those too". "AgTT" is the agent template
(`builtin-templates/agent/native/`). Pictures of the app before: `~/buxon-keep/2026-12-26/bt/before/`.

## 1. What is wrong today

- **The list** says a title and a dot. Not when, not what was said last, not what it is doing. A ⋯ on every row; Mine, Shared
  and Archived in a card of their own; Projects, Automations and Coding agents behind a menu.
- **A conversation** draws every step as a framed card and two glyphs under each, so an answer is somewhere between forty
  cards. What waits for the person scrolls away with the rest. "2 new — jump to latest" is a blue slab in the composer.
- **The composer** is two rows on a white band; the model hangs under the box; no way to speak.
- **Automations** are four boxes, three of them empty, and a cron line ("0 3 * * *").
- **Nothing can be done without opening it**: no approval from the notification, none from the list, no undo of an archive.

## 2. Rules for every screen

1. **Edge to edge.** What is a list of things is a `plain` list in a `list` screen. Inset groups are for settings and forms.
2. **A row says what a person decides by**: who or what, when, the last thing that happened, whether it works, waits or
   failed. The state is a mark and a word. Nothing that is true of every row is said on a row.
3. **No ⋯ on a row or a message.** `menu="press"`, swipes for the two things done most, `foot` glyphs under the last answer
   of a turn alone.
4. **Undo over asking.** What can be taken back (archive, unpin, mark, remove from a list) happens at once with
   `native.toast({text, undo})`. What can't (delete with its history, stop work, revoke) asks, in words that name it.
5. **One tap for what waits.** An approval or a question is answered where it is seen: the dock, the list's row, the
   notification. The likely answer is the filled button.
6. **The keyboard belongs to writing.** A new chat opens with the caret in the box. Return keys, `focus`, `caret` and
   `autofill` are set wherever there is a field. Every form saves by one button in its bar, disabled until there is something to save.
7. **Loading is grey shapes** (`skeleton`), at once, in the layout of what comes. No spinner in an empty screen. Content the
   person saw before is drawn from what is kept, then brought up to date.
8. **Words**: labels, values, states. No sentence that explains the interface; a `tip` where a setting needs one. No `·`.
   Moments by `detailAt`/`time` (the app words them), never a formatted string of the tile's. No cron line a person must read:
   "Every day at 03:00", the expression in the form.
9. **Dense.** A phone shows at least seven conversations and an answer of twenty lines. No empty box "None yet": an empty kind
   isn't there; an empty screen is an `empty` with the one button that fills it.
10. **Large text and VoiceOver** are part of each screen, light and dark, an iPhone and an iPad in both widths.
11. **Older apps** keep working: soft props need nothing; `steps`, `dock`, `tokenfield`, `files`… are behind `supports()`, and
    without them the screen is what it is today. One small helper module, not a check at each use.
12. **Parity**: what the native view can do stays held to `model/features.js` and `native-features.js`; logic goes to `model/`
    with tests, the view stays thin. What the web page shows and does must not change (its tests and harness passes hold).

## 3. The agent template, screen by screen

### 3.1 The root (package A)

On a phone `tabs style="bar"`, the tile's whole view: **Chats** (badge: how many wait for you), **Projects**, **Automations**
(badge: new or failed), **Agents** (the coding agents' board; only where one is set up). Each a `nav`; what is pushed covers the
tabs, so a conversation has the whole screen. The route stack stays `native/nav.js`'s: a deep link picks its tab, Back returns
where one came from, a restart restores tab and stack. On a regular width: the split as today, with the same four places as a
row of `chips` atop its first column. Settings, MCP servers and the brake are in the Chats bar's ⋯.

**Chats.** Large title. Top right: the ⋯, then New chat (`compose`, `filled`). Under the title the search field; under it chips:
All, Unread n, Working n, Waiting n, Shared, Archived (a chip that would show nothing isn't there, except the one chosen). What
waits for the person stands first under its own header, whatever chip is chosen.

A row: title (one line, bold when unread), the time at its end; second line the state while there is one ("Working: reading
auth.go", "Needs your approval", "Failed: rate limit", "Stopped before the end"), else who said the last thing and how it starts;
`text` its start where the second line is a state. `live` `agent`/`work` while it works, `needs` while it waits. Marks: pinned,
shared, a coding agent, not private, each with its label. Chips: only for a search hit's place. Swipes: leading Pin and
Read/Unread (full: Read/Unread); trailing Archive (full) and a red Delete. A waiting approval's row swipes Approve from the leading
edge and shows what would run in `text`; a tap opens it at the dock. Long press: everything. Selecting several (from the ⋯ or two
fingers): Archive, Read, Delete in the bottom bar. Search: words, tokens for from (a person), has files, kind; results say where the
hit is, with it marked.

It needs from the backend (documented in API.md, additive): a summary's `last` {role, text (plain, 200 characters), ms} and
`now` (one short line of what it is at, for a root with work under it), both on the list, the search and the stream's run row,
sent at most once a second per run; computed when a message or step is stored, never by reading transcripts for a list.

**New chat.** A screen with the caret in the box. Above it, only what helps to start: who answers (the agent and each coding agent
set up, as chips with their marks; none when there is one), what was asked before that is worth asking again (the instance's
`HOME.examples`, else the person's last three asks), unfinished drafts. Options (title, instructions, share, class, sandbox) in a
sheet that fits, opened from the box's row. What was typed is kept when one leaves.

### 3.2 A conversation (package B)

**The bar**: Back, the title with its state under it, ⋯. A tap on the title opens **Details**, a sheet: rename in place, the model
and effort, the context (a `meter`), files, memory, runs, media, members and sharing, the automation or project it belongs to, tokens
spent, Compact, Diagnose, Archive, Delete. The ⋯ keeps the five things done most; no duplicates of what the sheet has beyond those.

**The transcript reads as an answer with its work folded away.** A turn is: the person's message; one `steps` line; the
answer; under the last answer a line of `meta` (how long, tokens) and glyphs (copy, share, quote, why). While the turn runs the
`steps` line is live: what it is at now, the time counting, the newest step under it; when it is done: "Worked for 2 min 14 s",
"12 steps". Opened, its children are `toolcard style="line"`: icon, what it did in words, at the end how long or how much; each
opens in place to its arguments and result, and a long one full screen. Text said between steps stays outside when it is an answer
to the person (the last one, or one of three lines and more), inside when it is a remark. Thinking is a line among the steps. A
subagent is a line with its own live mark, its state and what it is at; opened, its last answer and its steps; ↗ goes to it.
Subagents started together are one group with a count. A failed step shows on the folded line. What folds is decided in `model/`
(pure, tested on recorded turns, stable while streaming: a line never jumps into or out of the fold under the reader's finger).

Separators for days, and "New" where the person left off. Pictures as `files` in a grid, opened in a `pager` viewer. Diffs, documents and
rendered pages are cards with a preview. Text can be selected across paragraphs, with Quote and "Ask about this" on it. Long press
on a message: Copy as Markdown, Quote, Share…, Why?, Edit and send again (the person's own last message).

**The dock**: an approval (what would run in `code`, Approve filled, Deny; a grant's "once / 1 hour" as its options), a question
(`question style="rows"`, paged), a sign-in, "Stopped before the end" (Go on). More than one: the newest, and "1 of 3".

**The composer**: `style="box"`. At its foot +, the model by its short name, the effort where the model has one, the coding agent's mode,
the context ring once past a half; then the mic (`dictate`), Send, Stop while it works (Send as well: it queues). What is queued is
chips in the box. Quick replies above it when a turn stopped part-way or asked something plain. The slash palette as today. Back to the
end: `transcript latest`.

**The workspace agent's view** (`native/ws*.js`) shares the rows: it takes the `steps` fold, the `line` cards, the `foot` glyphs and the
box; its own cards, requests and dock stay as they are.

### 3.3 Automations and settings (package C)

One list, by when it runs next. A row: kind icon, name, "Every day at 03:00" (words made in `model/`, also for the web to use), at the
end when it runs next; second line what came of the last run and when; `live` while one runs; paused ones quieter, last. Chips by kind
once there are two kinds. Swipes: Run now (leading), Pause/Resume, Delete. New: a `menu` of the four kinds, each with an icon. An
automation: what, when, last result as a `stat` row; Run now filled in the bar; the runs as rows like conversations; Edit a sheet. The
schedule form: presets as chips (every hour, day, weekday, week, month), a time picker, days; the cron field under "Custom".
Settings: as they are (they were redone on 2026-12-24), with `picker style="sheet"` and its search for models, steppers and sliders for
figures, a `hold` on unsaved words, and nothing that explains itself in a sentence.

**Notifications (D423)**: what `/needs` pushes carries buttons: an approval Approve and Deny, a question Reply… (words) or its choices
when there are at most three, "Stopped before the end" Go on. A grant only Open. They call the routes the page calls, as that person;
a press on something already decided says so. Nothing on the lock screen that
wasn't there. Approve is offered only where the notification says all of what is approved (a short command, a named call);
where it doesn't, Open alone.

### 3.4 Projects (package D)

Projects: a row each with what runs, waits and is new, `live` marks, the last thing that happened. A project: chips Tasks, Feed, Wiki,
Team; tasks by state in one list (Needs you, Working, Next, Done folded), rows like conversations; a drag puts them in another order or
state where the model allows it; swipes for the next state. A task: its brief folded, its branch, checks and change as `kv` and `diff`, its
conversation. A new task and a new project are sheets that fit with the caret in the title.
Runs and workflows (`flow.js`, the tree): a timeline of `steps` lines with durations; phases as sections with a `meter`.

### 3.5 Files, media, documents, terminals (package E)

Files: the tree without ⋯, `list selecting` in place of its own boxes, swipes Share and Delete (with undo where the backend can),
`native.preview` for a look, a grid (`files`) for a folder of pictures, search, `attach` for upload with a dropped or pasted file. Recent
media: a grid, then a `pager`. A document: versions in the bar, share, `fill`. A call opened in full: arguments as `kv`, the result as `code`, a
diff as `diff`. Sandboxes and ports: rows with `live` and a `meter` each for memory and disk; a terminal keeps its keys row.

## 4. The other builtin tiles

Package F: `chat` (a conversation between people: avatars, status, reactions, reply by a swipe, day separators, files), `egress-approver`
(what asks is first, Allow and Block by swipe and by notification buttons, undo), `prometheus-viewer` (charts by `pager`, ranges as chips, a value on the
chart by touch), `s3-archiver`, `webhooks` (deliveries as an inbox: state, when, payload as `code`, resend), `sandbox-terminal`; and a first native view
for `llm-gw` and `traefik`, which have none (what they show on their web page, on a phone).
Package G: the templates `coding-sandbox`, `scm-github` (pull requests as an inbox: checks, reviews, diff, merge), `agent-messaging-bridge`, `starter` (what
a new tile begins with: it must teach the current patterns), the examples `calendar` (month, day, event, `addEvent`), `counter-go`, `email` (the patterns' own showcase, from
the acceptance tile `native/ios/scripts/testdata/e2e-tiles/mail`), and the scaffold's admin page for the app.
Each: rules §2, its card (widget) too, its docs, its `tile.json` version, fixtures and a UI test.

## 5. The added controls (package K)

In both renderers, `web/xb/vocab.js` being the rule: `steps`, `dock`, `composer` `style="box"` and `dictate`, `transcript` `latest`, `toolcard` `style="line"`, `message` `meta`,
`actions menu="foot"`, `row` `live`, `approval` `icon` and `code`. The mic: a tile's `dictate` gets the app's on-device dictation (D241's, until now the
workspace agent's alone): the person taps it, sees the words come, and accepts; the tile is given text as if typed. The privacy text and
the App Store notes say so. The bar of tabs on an iPad; a tab whose child is a `nav` restored to a deep stack.

## 6. Left out

- A second app for the agent, a share extension, Siri: they need the owner's Apple account (plans/native-ux.md §2).
- Reading answers aloud: iOS does it for any selected text; ours would be a second player to keep.
- Editing an old message in the middle of a conversation: the engine keeps one line of history (a fork is how to branch).
