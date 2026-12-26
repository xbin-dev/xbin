# agent-messaging-bridge — a chat platform for an agent

Connects an agent (a copy of the AI Agent template) to a chat platform over the
agent-inbox contract (`/docs/agent-inbox.md`, D86).

- **The agent** owns the conversations, who may talk, what they may do and who
  they are.
- **This tile** owns the platform.

It is a **template**. A copy speaks only the built-in *console* (its page plays
the platform) until a coding agent in its terminal adds a platform: one file,
`_backend/platform_<name>.go`. The guide is `AGENTS.md`.

## Setting it up

1. Bind it to an agent: `bx bind <this tile> agent=apps/agent`.
2. On the agent's **Automations** page, claim the new channel (Console, or
   your platform's account) and set its rules.
3. With a real platform:
   - paste its credentials on this page (they go to the vault);
   - run the egress bind the page shows (`bx bind <this tile> net=…`).

To link your chat account to your xbin account, message the bot (a new
person gets a code; `/link` asks for one). Then paste the code on this page
while signed in. The page calls the agent directly, so xbind vouches for who
you are.

**A partitioned agent** (one instance per person, plus a global one — new
copies of the agent template are): this tile talks to its global instance,
which keeps the channels and links. A linked person's DM is answered from
their own partition, once they have opened the agent at least once; until
then it waits there, unanswered, like an unread message. Nothing to
configure here
(`/docs/agent-inbox.md`, "A partitioned agent").

## Routes (the tile's own page; changes need write access)

| Method & path | Body | Purpose |
|---|---|---|
| `GET /status` | — | `{state: {platform, phase, detail, since, accounts: [{id, name, channelId, claimed}]}, info: {name, title, secrets, egress, setup}, secretsSet, events, platforms, agent, keep, write}` — `keep`: whether the last messages are written down; `write`: whether this person may change the bridge |
| `GET /conversations` | — | The conversations of the last messages, the one spoken in last first: `{conversations: [{account, conversation: {id, type, name}, peer?, last: <message>, count, failed, ignored}]}`. Under an ETag. |
| `GET /messages?account=&conversation=` | — | One conversation's, oldest first: `{messages: [{id, at, dir, account, conversation, thread?, who?, kind?, text?, files?: [{name, mime, size}], state, why?, retry?, hidden?}]}`. `at` is unix ms; `dir` is `in` (to the agent) or `out` (its reply); `state` is `ok`, `ignored`, `failed` or `sending`; `why` the agent's reason for an ignored one (`/docs/agent-inbox.md`) or the error of a failed one; `retry`: Try again works; `hidden`: a direct message whose words aren't kept, or aren't this person's to read. Under an ETag. |
| `POST /messages/{id}/retry` | — | 202: a reply that failed is posted again, a message the agent never got is handed over again; what comes of it shows in the message's `state`. 409 when it didn't fail, 404 when it isn't kept any more. |
| `POST /test` | `{account, conversation}` | Posts one fixed sentence in a conversation the bridge has heard from (404 elsewhere), to see that it can: 200, or 502 with what the platform answered. |
| `GET /card` | — | What the app's card shows (`card.js`): `{platform, title, phase, detail, since, accounts, claimed, unclaimed, in, out, failed?, lastIn, lastOut, lastError, agent}` — a moment is `{at, where, who}` (unix ms; never the words, except an error's `text`). Under an ETag (`If-None-Match` → 304); the backend calls xbind's `tile-changed` (keys `status`, `messages`, `channels`) when what it shows changes, at most once a second. |
| `PUT /config` | `{platform?, keep?}` | Which registered platform runs (the console, or one you added); whether the last messages are written down (not unless `true`; `false` deletes what is). A field left out stays as it is. |
| `PUT /config/secrets` | `{<name>: <value>}` | The platform's declared credentials, stored in the vault. `""` removes one. Undeclared names are refused. |
| `POST /reconnect` | — | Restart the platform connection. |
| `POST /console/send` | `{as: {id, name}, conversation: {id, type, name}, thread?, mentioned?, text, command?, files?: [{name, mime, data (base64)}]}` | The console: a pretend person says something. |
| `GET /console/transcript` | — | The console's last 200 lines, both directions. |
| `GET /console/files/{id}` | — | A file the agent sent (the console keeps the last 20). |

## Behaviour

- Every inbound event is stored before the platform is acknowledged, then
  delivered in order: attachments are uploaded first (≤16 MiB each), then the
  message is sent naming them. A restart resumes where it left off.
- Replies are pulled from the agent's outbox:
  - formatted and split for the platform, files on the last piece;
  - rate limits are waited out and transient failures retried;
  - permanent failures are reported to the agent, whose owner can retry them;
  - each reply's platform id is recorded before the ack, so a crash never
    posts twice.
- **The last messages** (`GET /conversations`): at most 200, of the last
  seven days, for the app's view, in memory. With `keep: true` they are written
  to the tile's kv too, a channel's or a group's words up to 2000 characters,
  so a restart doesn't empty the list.
  **A direct message's words are never written down** — the agent forgets a
  person's reply once it is posted, and so does the bridge: who, when and
  what became of it are kept, its first 160 characters stay in memory until
  the bridge restarts, for people with write access alone. Files are names;
  no credential is ever in an answer.
- A reply tried again by hand keeps its `posted` record when the agent had
  settled it as failed: put back in the agent's queue as well, it is acked,
  not posted twice.
- "Working" hints become the platform's typing indicator, where it has one.
- **The app's view** (`native.js`, `native/`, its words in
  `model/bridge.js`): the conversations with what failed and why, one of
  them as a chat (a swipe or Try again sends a failed one again; with the
  console running you speak in it), and the connection: what it still needs
  with the button for it, the credentials, linking your chat account, the
  activity. `#c=<account>|<conversation>`, `#connect` and `#link` are its
  addresses. `card.js` is its card.
- `alwaysOn`: xbind starts it at boot and restarts it after an exit.
