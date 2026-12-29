# XbinAgent

The native client's model of **ACP agent sessions** (plans/native.md §13; D74,
D75, D77; docs/protocol.md "Agent session events" and the
`/api/xbin/term/sessions` + `/agent/*` routes). Foundation only — it builds and
tests on Linux; the SwiftUI agent screen (shell surface) binds to it.

```sh
export PATH="$HOME/.local/share/swiftly/bin:$PATH"
cd native/ios/Packages/XbinAgent && swift build && swift test
```

## What is here

| File | What |
|---|---|
| `JSON.swift` | `JSONValue` (order-preserving objects, bools never numbers) and its parser/serializer; `JSONBacked` = Codable through the wire form |
| `Models.swift` | REST models: `AgentProvider`, `SessionInfo`, `SessionSnapshot`, `PendingPermission`, `EventsPage`, `HistoryEntry`, `HistoryTranscript`; request bodies `CreateAgentSession`, `RestartOptions`, `PermissionAnswer`, `QuestionAction` |
| `Events.swift`, `EventEnums.swift`, `EventPayloads.swift` | `AgentEvent {seq, ts, type, data}` and its typed `payload` for every event type; open enums (unknown values kept); `SessionHubEvent` (a `/ws/events` `session` frame) |
| `Transcript.swift`, `TranscriptItems.swift` | `AgentTranscript` — the reducer (the web's `_blocks()`, incremental) and the items it produces; seq discipline (`receiveLive`, `receiveStream`, `apply(page:since:)` → `SyncAction.refetch(since:)`) |
| `Workflow.swift`, `WorkflowFigures.swift` | a workflow as its call's updates carry it (D411), and what a card says of it in words and figures: the port of `web/chat/workflow-model.js`. Of a workflow's views the log keeps the newest alone (`keepView`), as xbind's does |
| `SubagentCall.swift` | the agent's own sub-agents (D409, D410): which were started together (`SubagentCrowd`, web `markCrowd`), a fork, steps and tokens, what waits for the person, which cards start open |
| `Pictures.swift` | the pictures a call answered with: a `ToolImage` is a picture's facts and either where xbind has it (`PictureRef`, D416: `images=ref`) or its bytes — an older xbind's event carries them, and `AgentEvent.lifted` (D398) takes them out as it is folded, into a file (`PictureStore`, 256 MB at most) that goes with its last reference; what an image is by its bytes (`PictureHead`) |
| `PictureLoader.swift`, `PictureClient.swift` | fetching what is drawn of them (D416): `PictureLoader.need` (the copy a box asks for, 512 pixels at most), `copy` (three at a time, dropped when the box leaves), `whole` (the picture itself, its progress), `kept`/`best` (what is here); all of it goes with the loader, which a screen holds |
| `TileFile.swift` | which tile of a session on several a path is in |
| `TilePlace.swift` | which of them a permission request is about |
| `TileTally.swift` | what such a session changed in each tile, from its `files.changed` events |
| `Media.swift` | the web's `web/chat/media-model.js`: its words, the path a read reported alone, a transcript's images as gallery items (`Media.items`), `MediaShelf` |
| `SessionState.swift` | `AgentSessionState` — status, modes, settings pickers, slash commands, sign-in, usage, title |
| `Headline.swift` | D77 headlines: `ToolReading.headline/command/describeCommand/rawText/…` (port of web/agent-tools.js) |
| `Permissions.swift` | D77 permission-card rules: `PermissionRules` (order, scope, heading, plan card, settlement) |
| `Elicitation.swift` | question forms: `FormField.fields/content/missingRequired` |
| `Slash.swift` | slash completion: `SlashCompletion.query/matches/menu/hint` |
| `Commands.swift` | xbin's own slash commands (D316, D326), the port of web/chat/commands.js: `XbinCommands.table`, `Say`, `menu`, `parse` (commandOf), `runner`, `typed`, `slashMenu`, `pick`, `help`, `helpText`, `step` (the composer's part) |
| `AgentTabCommands.swift` | the Agent tab's offer and handlers (web/agent-commands.js): `AgentTabCommands.offer`, `picker`, `decide` → an `Outcome` the screen carries out |
| `ANSI.swift` | shell output: `ANSIText.parse` (styled spans), `OutputView` (tail + full), `stripANSI` (the web's) |
| `Diff.swift` | `LineDiff` (the web's LCS, hunks with context, unified text, stats), `GitPatch.parse` |
| `Client.swift` | `AgentClient` over an injected `AgentTransport`; `NDJSONLines`; `AgentAPIError`; `PromptAttachment` (a prompt's files: xbind's limits, the byte-built body, image sniffing and `imagePlan` for photos) |
| `Window.swift` | `AgentWindow` — the part of the log the app holds (D130, the port of web/agent-pages.js): segments (pages, each folded from its state header), prepend older, unload far segments either way, fetch them back, the live tail detached with a "N new" count, a split of a long live tail; the session digest (`state`, pending requests) |
| `Rows.swift` | `AgentRows` (main actor, `@Observable`) — a window diffed into one observable `AgentRow` per item (by id, by value), plus the session facts a few views read; open cards remembered by id |
| `Feed.swift` | `AgentSessionFeed` — one session kept current, or a past one read (`past:`): a small tail page, then its own follow stream, the one source of its events (D416): opened anew on a drop, when the app is in front again (`reconnect`) or when the directory tells of a status it didn't bring (`told`), given up for the tail page when it brings more than a page of what was missed (`Flood`); an older xbind's socket frames (`receive`), older/newer pages and unloading for the screen, actions, plan-feedback follow-up; publishes only on a change |

## How the screen uses it

```swift
let client = AgentClient(transport: workspaceTransport)          // URLSession + device session, the app's
let info = try await client.create(CreateAgentSession(cwd: tile, provider: "claude"))  // eager: pickers load
let feed = AgentSessionFeed(client: client, sessionID: info.id)
Task { await feed.run() }                                         // tail page, follow + reconnect until the session ends
let rows = AgentRows()                                            // @MainActor, observed per row
for await w in await feed.updates() { rows.apply(w) }             // AgentWindow → rows.rows, rows.status, rows.state…
// the list: at the top await feed.loadOlder(); at the bottom await feed.loadNewer();
// what the reader sees: await feed.keep(visible: firstID, lastID); await feed.setAtBottom(b); the pill: await feed.jumpToLatest()
// foreground / socket reconnect: await feed.reconnect(); the directory's `term` status: await feed.told(status: s)
// its pictures: PictureLoader(client:), a box's copy try await loader.copy(image, width:), the large view's try await loader.whole(image)
// actions: feed.send(text), feed.send(text, attachments: [PromptAttachment]), feed.cancel(), feed.answer(card, choice:), feed.keepPlanning(card, choice:, feedback:),
//          feed.answer(questionCard, action:, values:), feed.set(picker.id, to: value)
```

## Tests and fixtures

- `Fixtures/<scenario>.json` are **real session logs**: the scripted agent
  (hack/fakeacp) driven through a real `internal/term` session — seq
  numbering, delta coalescing, permission rules, snapshot diffs, history.
  Regenerate:
  `XBIN_AGENT_CAPTURE=$PWD/native/ios/Packages/XbinAgent/Tests/XbinAgentTests/Fixtures go test ./internal/term -run TestAgentCaptureFixtures -count=1`
- `Fixtures/js-parity.json` is **the web's own output** (web/agent-tools.js,
  web/agent-slash.js, bx-agent.js `_blocks()` over every captured
  session, and xbin's own slash commands: web/chat/commands.js and
  web/agent-commands.js) — `ParityTests`, `CommandsParityTests` and
  `AgentTabParityTests` hold the port to it, and `hack/agent-parity.test.mjs`
  (`make js-test`) fails while it isn't what the generator writes. Regenerate
  after the fixtures or those modules change:
  `node native/tools/agent-parity.mjs . native/ios/Packages/XbinAgent/Tests/XbinAgentTests/Fixtures`
- `Fixtures/workflow.json` (a session with sub-agents' figures and a
  workflow in it) and `Fixtures/workflow-views.json` (every workflow of the
  agent template's fixtures, as events and as the detail say them, with what
  web/chat/workflow-model.js says of each, its words and the switch's) are
  written by the same script.

## Where it differs from the web (on purpose)

- **Sign-in prompt is sticky across partial statuses.** The driver's partial
  status updates (`commands`, `usage`, `title`, `options` alone) never carry
  `login`; the web reads only the last status, so its banner can vanish right
  after a failed turn. Here a partial update keeps it; a full status without
  `login`, or a turn that ends other than `error`, clears it.
- **Gaps sit where they happened.** A truncated page (`?since=N`) or a follow
  stream's `gap` line puts a `GapMarker` after seq N, not a banner at the top.
- **Pages merge out of order.** An unseen seq older than the cursor re-folds
  the log (the web re-folds on every render anyway).
- **Turn dividers read humanly** (`StopReason.label`: "done", "cancelled", …)
  where the web prints the raw stop reason.
- **ANSI is rendered**, not stripped: SGR → styled spans; a lone `\r`
  overwrites its line; other escapes are dropped. `stripANSI` is the web's,
  exactly, for plain-text uses.
