# Protocol: terminal and agent sessions

Part of the [protocol reference](/docs/protocol.md), which holds the
conventions every route shares (authentication, tokens, headers) and the
index of these topic pages. This page:
the session directory (`/term/sessions`: terminals and coding
agent sessions), agent providers and their sign-in, prompts, queues,
permissions, diffs, agent history, the door (xbind's MCP server for every
agent session), sessions on several tiles, and the agent session event log.

Rows are paths below `/api/xbin/`; the words before the first full stop
of a row say who may call it.

## Sessions, agent providers and history

```
GET    /term/sessions             authenticated. the caller's live terminal
                                   sessions — the session directory (D73):
                                   [{id,cwd,net,label,scopes,gpu,api,name,
                                   created,lastActive,clients,envHeld,vm}], oldest
                                   first (agent rows add kind:"agent",
                                   provider, mode, model?, status, pending
                                   — unanswered permission requests —
                                   questions — unanswered elicitations —
                                   origin:"agent" when the person's
                                   workspace agent opened the session for
                                   them — set by xbind only, absent when
                                   they opened it themselves
                                   (protocol/delegation.md) — and, where
                                   the workspace's LLM connector is
                                   offered to agent sessions, llm:
                                   "connector" | "own" — who serves its
                                   model calls, once its sandbox settled
                                   it (llm.md §Coding agents and
                                   terminals; absent otherwise) — with
                                   llmOffered: true beside "connector"
                                   when nothing holds the CLI to it: no
                                   rule gives it the connector alone and
                                   the harness keeps the person's and the
                                   project's own providers (OpenCode),
                                   whose config can leave the connector
                                   out — say "offered", not "on" — and,
                                   where xbind keeps sign-ins, signin:
                                   {source: "saved" | "home" |
                                   "connector" | "none", id?, name?,
                                   why?, trust?} once the sandbox settled
                                   it: the person's saved sign-in, the
                                   tile's own login, neither; why a
                                   saved sign-in they have isn't used —
                                   trust: it waits for "I trust this
                                   tile's source" (agent-signins.md).
                                   A session the person's workspace
                                   agent started names no sign-in: no
                                   id, name or trust — and, when its
                                   coding agent says it is signed out,
                                   needsSignin: true: it waits for its
                                   person to sign in, its brief held
                                   until they do (agent-signins.md
                                   §When a session comes up signed out));
                                   ?cwd=<p> one tile only. ?origin=agent:
                                   only the sessions the person's
                                   workspace agent opened. ?compact=1: a
                                   short row each — {id, cwd, kind,
                                   provider, mode, status, origin} and,
                                   for an agent session, asks (its
                                   mode asks its person before it acts:
                                   D251), pending,
                                   questions, needsSignin (as above),
                                   turn (the turn it is on; 0
                                   before its first prompt) and last
                                   (the last line it wrote: in the
                                   caller's own listing only); with
                                   ?ids=a,b an id that isn't live any
                                   more answers {id, status: "ended",
                                   endedBy: "exit" | "restart", ended?,
                                   last?}: exit when xbind recorded the
                                   end — its history entry, or, for a
                                   session that ended since xbind started
                                   leaving no transcript (it never took a
                                   prompt: its start failed), when, and
                                   last, the line it ended on (its error;
                                   the caller's own listing only);
                                   restart when xbind has no record of it
                                   (protocol/delegation.md); to, the
                                   session it was opened again as (§A
                                   session opened again), where it was. []
                                   without
                                   terminal rights; a tile the caller may no
                                   longer open a terminal on is omitted.
                                   ?user=<id> admin: another user's. Every
                                   browser the user signs into sees the same
                                   tabs (the shell's <bx-frame> lists them here,
                                   not in the browser). A row whose session
                                   targets a named deployment carries
                                   deployment. A row of a session on a
                                   partitioned tile carries partition
                                   ("user:<id>" | "global": what it acts
                                   in); in an admin's ?user= listing, and
                                   in an admin's view as its person, a
                                   person's session there has an empty
                                   name. A row with purpose:"signin" (set
                                   by xbind only, on a shell opened with
                                   /ws/term?purpose=signin; absent on
                                   every other row) is the Agent tab's
                                   guided sign-in running a CLI's login
                                   (D178): it is no tab — a client that
                                   makes tabs of this list skips a shell
                                   row with that purpose (never an agent
                                   row, and never by its name). Such a
                                   session is named xbin:sign-in and ends
                                   15 minutes after it opened. A row with
                                   origin:"agent" (set by xbind only;
                                   absent on a session its person opened)
                                   is one the person's workspace agent
                                   started for them (D229). It is the
                                   person's session in every other way.
                                   A row with parent (set by xbind only;
                                   absent otherwise — the compact row
                                   carries it too) is a sub-agent: a session
                                   xbin Agent's session <parent> started for
                                   the same person through the door's
                                   agent_spawn (D345, agent-tools.md
                                   §Sub-agents); a client nests it under
                                   that session
                                   A row with job:"<id>" (set by xbind
                                   only) is a run of the person's
                                   scheduled job <id>, which xbind started
                                   with nobody connected
                                   (protocol/agent-jobs.md, D346)
GET    /term/sessions/tiles       a person's own (not a tile's credential's,
                                   nor their workspace agent's: 403), with
                                   terminal level on ?cwd=<p>. What a picker
                                   of a session on several tiles shows
                                   (§Sessions on several tiles): {tiles:
                                   [{tile, name, can, why?, calls?,
                                   calledBy?, near?, others?, trusted?}],
                                   last}. tiles: the tiles the caller can
                                   read, cwd's left out; those that may call
                                   it (calls) or that it may call (calledBy)
                                   first, then those in its folder (near),
                                   then the rest by name. can: a session of
                                   theirs may have it; why: why not. others:
                                   who else can change its code, account ids,
                                   its owner first; trusted: the caller
                                   trusts it all the same. last: the tiles of
                                   the last such session they started from
                                   cwd's, cwd's first ([]: none)
PATCH  /term/sessions/<id>        creator or admin (on a partitioned tile
                                   the creator only: 403 for an admin on
                                   another person's session). {name}: name
                                   the tab (empty clears; lives on the
                                   session → follows the user) → ok. 400
                                   the name xbin:sign-in (any case:
                                   xbind's, for a guided sign-in); 409 a
                                   session with purpose signin
GET    /agent/providers?cwd=<tile>
                                   authenticated. cwd is optional. the coding agents this daemon
                                   runs: [{id,name,modes:[{id,name,explicit?}],
                                   defaultMode,login,signin?,device?,llm?,
                                   version?,hidden?}] — device (codex
                                   today): the device-code sign-in the
                                   coding agent's adapter runs itself, its
                                   login landing in the session's home —
                                   {method, label, page, ttl, warn, enable,
                                   refused}: label the button ("Sign in
                                   with ChatGPT"), page the provider's own
                                   device page (the only page a client
                                   shows as a link: https, that host
                                   exactly, that path, no user part, query
                                   or fragment), ttl a code's lifetime in
                                   seconds, warn the CLI's own warning to
                                   show beside the code, enable what to
                                   say when the provider refuses device
                                   codes (refused: the words, lower case,
                                   in its refusal); started on a session by
                                   POST /term/sessions/<id>/signin/device.
                                   version (D339): what a new
                                   session of it runs, as people read it (its
                                   CLI's version: the workspace's managed
                                   release, else the base image's —
                                   protocol/harnesses.md), absent when
                                   unknown; hidden (D340): the caller, a
                                   person in their own session, doesn't want
                                   it offered (agent/prefs
                                   harnesses.<id>.hidden) — a launcher leaves
                                   it out, a start that names it still works;
                                   a row with neither is as before. With
                                   ?cwd=<tile> (one the caller can read),
                                   only the harnesses that tile's orgs and
                                   the workspace allow (D229,
                                   protocol/orgs.md §Agent constraints):
                                   what a launcher offers there; [] when
                                   none is. A harness is left out when a
                                   harness list excludes it, or when the
                                   tile's sessions must run on the LLM
                                   connector (a models rule on the tile, or
                                   the workspace's connector-only) and it
                                   can't. &all=1 keeps those rows, each
                                   with unavailable: the reason to show.
                                   &tiles=<p>, repeated: the tiles beside
                                   it (§Sessions on several tiles) — what
                                   each of them allows, and unavailable
                                   leads with the one that doesn't
                                   ("apps/shop: …").
                                   Without cwd, or for a tile the
                                   caller can't read, the whole catalog
                                   (D74; explicit
                                   modes are never defaults; login is the
                                   shell command that signs the CLI in — the
                                   agent uses the session's $HOME, no vault
                                   key). signin (D178; claude only, today) is
                                   a sign-in a client drives for a person
                                   without showing a terminal: {command,
                                   argv, env?, tty, fallback?, url, hosts,
                                   code, invalid?, retry?, done, fail,
                                   invalidMore?, failMore?} — run
                                   command
                                   in a terminal session on the tile (or
                                   argv+env over pipes when tty is false),
                                   offer the first https URL with no user
                                   part on one of hosts exactly (no
                                   subdomain) matching the regular
                                   expression url whole (anchored at its
                                   host and path: claude's is
                                   https://(claude.com/cai|claude.ai)/oauth/
                                   authorize?…) — an OSC 8 link's target
                                   first, else the text, rejoined where the
                                   CLI broke it over full-width lines —
                                   write the person's code and Enter once a
                                   line holds code (on a terminal: the code,
                                   then Enter in a write of its own, the
                                   code as a bracketed paste where the CLI
                                   turned that on — a full-screen CLI takes
                                   a long chunk, its Enter included, as a
                                   paste), and read invalid (code refused as
                                   malformed, asked again — after an Enter
                                   where a line holds retry; such a line is
                                   never the fail line), done
                                   (signed in), fail (gave up; that line
                                   says why); invalidMore and failMore are
                                   more wordings of invalid and fail, as
                                   another version of the CLI says them
                                   (after an invalidMore line it asks
                                   again at once, retry or not: Claude
                                   Code 2.1.347). A run that ends without a URL
                                   is a CLI too old for command: fallback is
                                   the interactive sign-in to run in a
                                   terminal instead. Nothing is saved but
                                   what the CLI keeps in $HOME. llm (D226;
                                   only while the workspace's LLM connector
                                   is offered to agent sessions — without
                                   one the rows are exactly the catalog's)
                                   says what a session of the caller's
                                   would run on: {use, connector, note?,
                                   forced?, reason?, signedIn?} — use: "connector" (the
                                   workspace's LLM connector), "own" (the
                                   person's own sign-in), "own-first"
                                   (their own sign-in when the session
                                   finds one, else the connector: no
                                   session has looked at their home since
                                   xbind started), "signin" (it needs a
                                   sign-in: the connector can't serve it and
                                   they have none) or "unavailable" (the
                                   rule in force gives it the connector
                                   alone, which can't serve it: a session
                                   is refused); connector: whether the
                                   connector can serve this harness (note:
                                   why not, when it could in principle);
                                   forced: the agents policy gives sessions
                                   here the connector alone (the
                                   workspace's connector-only, or a model
                                   rule of one of the tile's orgs — reason
                                   says which: "Finance allows private
                                   models only"); signedIn: whether the person's home held
                                   a sign-in of it when an agent session
                                   last looked (absent before any did). A
                                   hint for a launcher: the session itself
                                   decides (SessionInfo llm). cwd: the tile
                                   the session would open on.
                                   default (D342): true on the one row a
                                   start that names no coding agent opens
                                   on for the caller there — their saved
                                   default coding agent (agent/prefs
                                   harness) where it can start, else xbin
                                   Agent where it can start and they
                                   haven't hidden it, else the first that
                                   can start and isn't hidden (catalog
                                   order), else the first that can start;
                                   absent on every row when none can.
                                   Clients take it, never decide it.
                                   xbin Agent (id xbin, first in the
                                   catalog) is the row with hostProgram:
                                   true (its program is xbind's own, bound
                                   into the session's sandbox) and
                                   connectorOnly: true (no sign-in of any
                                   kind: no login, signin, keys; it runs on
                                   the workspace's LLM connector alone).
                                   Where the connector can't serve the
                                   caller — none set up, off for coding
                                   agents, no model they may use there —
                                   or its program can't be had, it is
                                   unavailable: with cwd, like a harness
                                   the tile's rules keep out (&all=1:
                                   unavailable, one sentence with what an
                                   admin does); without cwd its row
                                   carries unavailable. Its version is
                                   xbind's.
POST   /term/sessions             terminal-level on the tile (a shell's own
                                   terminal token counts; an agent
                                   sandbox's never — 403). {cwd, kind:"agent",
                                   provider?, mode?, model?, options?, net?,
                                   api?, gpu?, name?, resume?, llm?,
                                   tiles?} → SessionInfo (tiles: §Sessions
                                   on several tiles)
                                   (kind agent, status starting): an AGENT
                                   SESSION — the tile's sandbox runs the
                                   provider's ACP adapter instead of a shell.
                                   No provider (and no resume): the one GET
                                   /agent/providers?cwd= marks default
                                   (D342; an xbind before it: 400). xbin
                                   Agent: 409 with the providers route's
                                   sentence where it is unavailable, and
                                   for llm: "own" (it has none); it runs
                                   xbind's own program alone in argv, with
                                   XBIN_AGENT_MODE=tile, XBIN_LLM_URL,
                                   XBIN_LLM_KEY, XBIN_LLM_MODEL and
                                   XBIN_LLM_MODELS (JSON
                                   [{id,name?,context?,output?}]); a
                                   development xbind compiling it says so
                                   in the session (a notice) and starts it
                                   when built.
                                   resume: a past session id (GET
                                   /agent/history) to reopen — provider, mode
                                   and name carry over, the agent replays the
                                   earlier turns (session/load); 409 when it
                                   cannot (start a new one) — the agent
                                   can't reopen sessions, or its own copy
                                   of the conversation isn't in the home a
                                   session gets now (the entry's
                                   resumeGone, below, says why). llm:
                                   "connector" | "own" — who serves its
                                   model calls where the workspace has an
                                   LLM connector (absent: the person's
                                   saved default for the harness, then the
                                   workspace's credentials default); 409
                                   with the reason when the connector is
                                   asked for and can't serve (not
                                   configured, a harness it has no wire
                                   for, no model to start on), 403 when the
                                   rule in force is the connector alone and
                                   the session asks for its own sign-in,
                                   names a model that isn't the
                                   connector's (model, options), or can't
                                   be given the connector at all — no key,
                                   nothing to reach it at: such a session
                                   never opens on something else — 400
                                   another word. A session with net: none
                                   reaches the connector through the
                                   LLM-only door of its sandbox's gateway
                                   (llm.md §The network path). 400 unknown
                                   provider/mode, 403, 409 a limit on open
                                   sessions (D320: the person's, their
                                   org's on this tile, the workspace's —
                                   the error says which, whose and what
                                   to do, and the answer carries
                                   `refusal: "limit"` and `cap`: person |
                                   org | total, for a caller that must not
                                   read the words; isolation.md §Sessions
                                   per person), 503 vault sealed / no bx. 403 with the
                                   reason when the tile's orgs or the
                                   workspace don't allow the harness
                                   ("Finance allows these coding agents
                                   only: claude, codex (not gemini)", D229)
                                   — a resume of a past session of such a
                                   harness too; its transcript stays
                                   readable. net/api/gpu:
                                   the sandbox pickers a shell's socket
                                   takes (api false = code-only, no
                                   terminal token). Shells still open on
                                   /ws/term.
                                   Opened with a shell's own token (bx
                                   agent run in a terminal), the session
                                   gets no more than that terminal has:
                                   no net named, the terminal's scope
                                   (not the person's default, which may
                                   be wider); a scope the terminal
                                   doesn't reach, the terminal's own
                                   instead (offline when its person may
                                   no longer have that one) — within it
                                   are the same scope, none, one of the
                                   tile owner's sets under the owner's
                                   scope, and anything under host
                                   networking (which a token itself is
                                   never given); no GPU the terminal
                                   hasn't (dropped, not refused); the
                                   person's real home only where the
                                   terminal has it; always the
                                   restricted tier, an admin's terminal
                                   too. The row's net/gpu say what it
                                   got. 403 when that terminal has ended.
                                   One terminal's token has at most L − 1
                                   of the sessions it opened open at a
                                   time and opens at most L a minute — L
                                   its person's session limit in the
                                   workspace, 32 by default (D320) (every
                                   open past this request's own checks
                                   counts, started or not; …/restart
                                   too): one more is 429 {error, docs}
                                   saying which limit — with Retry-After
                                   for the per-minute one; end a session
                                   (DELETE /term/sessions/<id>, bx agent
                                   stop) for the other. A person's own
                                   credential has neither limit.
                                   ?deployment=<name>: the session's target,
                                   fixed for its life (the primary's name
                                   follows the primary; a protected primary
                                   403, an unknown one 404, not a name 400).
                                   SessionInfo echoes deployment; no echo
                                   means this xbind can't target deployments.
                                   Without it the session follows the
                                   primary — or, while the primary is
                                   protected, targets the live reload target,
                                   and has no tile API (api false) when
                                   there is none (protocol/terminals.md)
GET    /term/sessions/<id>        creator or admin → {session, permissions:
                                   [{pid,toolCall,options,meta?}], elicitations:
                                   [{eid,toolCallId?,message,schema}]}
                                   (either kind; the unanswered permission
                                   requests and questions, oldest first —
                                   the elicitation.request payloads)
DELETE /term/sessions/<id>        its person or an admin (the admin console
                                   too: a tile granted xbin:admin) → 204
                                   (either kind; the API twin of
                                   DELETE /ws/term?session=). Ended by
                                   somebody else than its person, it says who:
                                   its last status carries why ("Ada, an
                                   admin, ended this session."), a terminal
                                   prints it; a person who isn't watching it
                                   gets a notification (notifications.md)
POST   /term/sessions/<id>/prompt creator or admin. {text, attachments?:
                                   [{name, mime?, data}]} → {ok, turn};
                                   409 while a turn runs or another prompt
                                   is being taken (before this body is
                                   read), and when a cancel lands while its
                                   files are handed over (no turn starts).
                                   attachments (optional; text may then be
                                   empty): files, data standard base64 — at
                                   most 10, each ≤ 10 MiB, 20 MiB together
                                   (413 past a limit; the body is capped at
                                   32 MiB). Each is written inside the
                                   agent's sandbox (its private /tmp; with
                                   isolation off a directory xbind makes
                                   and removes with the session — the
                                   newest 64 MiB kept) and handed to the
                                   agent by that path. A png/jpeg/gif/webp
                                   (the bytes decide, not mime) also goes
                                   inline as an image the model sees —
                                   400 when the agent does not take images
                                   (it did not advertise
                                   promptCapabilities.image) — when it is
                                   ≤ 3.75 MiB (5 MiB as base64, the
                                   strictest model API's limit) and the
                                   prompt's inline images stay ≤ 4 MiB
                                   together; past either it is only a file
                                   the agent opens with its tools. The
                                   agent keeps inline images in its
                                   conversation and resends them every
                                   turn, so downscale photos (≤ 2576 px
                                   on the long edge is all a model reads)
                                   and convert HEIC to JPEG (other image
                                   types are files). A text file ≤ 128 KiB
                                   also goes inline as an embedded
                                   resource when the agent takes embedded
                                   context. The log records the names,
                                   types, sizes and whether each went
                                   inline, never the bytes. (To send
                                   while a turn runs, use …/queue.)
POST   /term/sessions/<id>/queue  creator or admin (not an agent sandbox's
                                   token). A message whatever the agent is
                                   doing (D197): {text, attachments?,
                                   interrupt?} → {outcome, turn?, id?}.
                                   Idle: it starts a turn, as /prompt does
                                   (outcome "prompted", turn). While a turn
                                   runs it goes to that turn where the
                                   agent takes messages mid-turn (the
                                   adapters' _session/steering — claude,
                                   codex — at the agent's next step;
                                   outcome "steered"; the log's user
                                   message.delta carries steered:true),
                                   else it is held and sent as the next
                                   prompt when the turn ends (outcome
                                   "queued", id). Held messages go in
                                   together, in order, as one prompt (text
                                   one paragraph each, as many as one
                                   prompt's attachment limits allow), and
                                   once one is held later ones queue behind
                                   it, also while it is on its way in.
                                   interrupt: hold it and cancel the
                                   running turn — it goes in once that turn
                                   has ended. A steer the agent answers by
                                   starting a turn of its own (codex-acp,
                                   when the turn had just ended) is
                                   "steered" too, and the session is
                                   running until that turn ends (see
                                   `turn.end` `detached` below): a message
                                   meanwhile is held. The held messages are the
                                   session's (every client sees them: a
                                   `queue` event after each change, the tail
                                   page's state.queue now); a cancel keeps
                                   them, the session's end drops them (a
                                   notice says so). 409 while another
                                   message for the session is being taken
                                   (before this body is read) or 16 are
                                   held; 413 past one prompt's attachment
                                   limits, or past 40 MiB of held files.
                                   Attachments as for /prompt
DELETE /term/sessions/<id>/queue  creator or admin (not an agent sandbox's
                                   token). Take every held message back →
                                   {items:[{id, text, files?, at}]}, whole
                                   (their files are not returned): a client
                                   puts the text back where it was typed
DELETE /term/sessions/<id>/queue/<qid>
                                   the same for the one held message <qid>;
                                   404 when it is no longer held (sent, or
                                   taken back elsewhere)
POST   /term/sessions/<id>/restart
                                   the creator. {net?, api?, gpu?, tiles?,
                                   home?, when?} →
                                   {session, resumed}: the sandbox pickers
                                   are fixed at start, so the session ends
                                   and a new one opens — same tile,
                                   provider, mode, settings, name —
                                   resuming the conversation where the
                                   agent can (session/load; resumed true,
                                   its history entry superseded), else
                                   fresh, told what was said (the
                                   transcript stays in /agent/history).
                                   when: "idle": not before the turn that
                                   runs has ended, 202 {session, waits:
                                   true} — both, and what clients that
                                   show the old session do: §A session
                                   opened again. Its saved sign-in is
                                   what it was started with, never more
                                   (none stays none) — unless {signin}
                                   names what it runs on next, its
                                   person's own choice for THIS session
                                   (D267's card, D361's switch): a saved
                                   sign-in's id, "home" (the CLI's own
                                   login in the $HOME it mounts) or
                                   "connector" (the workspace's models).
                                   Nothing else changes — not the
                                   default, not their other sessions.
                                   Checked FIRST: only the person
                                   themselves (their own signed-in
                                   session, app or device — never their
                                   workspace agent, a session's or a
                                   tile's token, view-as, the root token:
                                   403 with the same words whatever the
                                   id), then a session of their own (404
                                   for another's, as for none); then
                                   one of theirs for its coding agent
                                   (404), judged by the sign-in rule (409
                                   with why — the tile needs their trust,
                                   it expired, its coding agent refused
                                   it, the connector can't serve it — and
                                   the session keeps running); a later
                                   restart keeps it. What it may switch
                                   to: GET /agent/signins?session=<id>
                                   (signins.md). An xbind before D361
                                   answers "home" and "connector" 404 (no
                                   such saved sign-in), the session
                                   running. A brief the session
                                   held for its person's sign-in goes
                                   into the new session. 403 with the reason,
                                   and the session keeps running, when its
                                   harness is no longer allowed on the tile
                                   (D229): a restart would end it and could
                                   not open it again. With a shell's own
                                   token, the new session is that
                                   terminal's like a new one (POST
                                   /term/sessions), and the restart counts
                                   against its limits: 429 past them, the
                                   session still running.
                                   ?deployment=<name>: restart onto that
                                   target (the primary's name follows the
                                   primary; 403 a protected primary, 404
                                   unknown, 400 not a name — a refused
                                   target leaves the session running); the
                                   new SessionInfo echoes deployment
DELETE /term/sessions/<id>/restart
                                   the creator → ok: the restart that waits
                                   for the turn's end is taken back. 404
                                   when none waits (any more)
POST   /term/sessions/<id>/cancel creator or admin → ok (the turn ends
                                   cancelled; pending permissions cancelled;
                                   a prompt still handing its files over
                                   gets 409 and never starts; a turn the
                                   agent runs on its own ends for xbind —
                                   `turn.end` with detached — the agent is
                                   not asked: it has no prompt to cancel)
POST   /term/sessions/<id>/permissions/<pid>
                                   creator or admin. {optionId} | {decision:
                                   allow_once|allow_always|reject_once|
                                   reject_always} → ok; the first answer
                                   wins (404 after); allow_always records a
                                   session rule (nothing in xbin.json) —
                                   never for kind switch_mode (a plan
                                   approval: its allow_always options are
                                   modes), which is always asked. The
                                   rule then answers every other request
                                   of the session still waiting that it
                                   covers, before the reply: oldest first,
                                   each a permission.resolved by "auto"
                                   with the rule (below)
POST   /term/sessions/<id>/elicitations/<eid>
                                   creator or admin. {action: accept|
                                   decline|cancel, content?} → ok: answer
                                   a question the agent asked
                                   (elicitation.request); content = the
                                   form's values (an object keyed by the
                                   schema's properties) with accept; the
                                   first answer wins (404 after)
POST   /term/sessions/<id>/signin/device
                                   the session's own person, as themselves
                                   (403 for an admin, view-as, their
                                   workspace agent, a session's or a tile's
                                   token, the root token). The coding
                                   agent's device-code sign-in (Codex: Sign
                                   in with ChatGPT; the provider's `device`
                                   on GET /agent/providers, and the
                                   status's login.device while this session
                                   can run it): its adapter signs the CLI
                                   in, the login lands in the session's
                                   home → 202 {state: "waiting", device:
                                   {url, code, message, link}, until} —
                                   the page, the one-time code and whether
                                   the page is the provider's own (show it
                                   as a link only when link is true) are in
                                   this answer alone: never in the
                                   session's events, history, row or log.
                                   Asked again while it waits, the same
                                   code. 200 {state: "done"} (signed in
                                   already) or {state: "failed", error,
                                   refused} (refused: the provider has
                                   device codes switched off — the
                                   provider's device.enable says what to
                                   do). Ends after the code's lifetime
                                   (until), on DELETE, or with the session;
                                   done, a session its agent refused to
                                   open signed out opens (its status goes
                                   idle, without the login) and says so in
                                   a notice (info) — no page, no code
GET    /term/sessions/<id>/signin/device
                                   the session's own person. {state: none|
                                   waiting|done|failed, device? (the person
                                   who started it, while it waits), until?,
                                   error?, refused?}
DELETE /term/sessions/<id>/signin/device
                                   the session's own person → ok: the
                                   adapter cancels the login it started
                                   (none under way: ok)
GET    /term/sessions/<id>/events creator or admin. ?since=<seq> → {events,
                                   next, truncated}; ?follow=1 streams NDJSON
                                   from the cursor until the client or the
                                   session goes (§Agent session events); its
                                   head is sent at once, before any event.
                                   While one of the session's person's own
                                   clients follows it, they watch it: a turn
                                   that ends then is born read in their
                                   notification inbox
                                   (protocol/notifications.md).
                                   ?before=<seq>&limit=<n> (either one) → a
                                   page instead: {events, hasOlder,
                                   nextBefore, truncated, next, last, state}
                                   — the tail (no before) or the events
                                   before a seq, cut where a fold may start
                                   (§Agent session events → Pages);
                                   &bytes=<n> bounds what its events weigh.
                                   ?images=ref, on every form: pictures by
                                   reference (§Images a call answered with)
GET    /term/sessions/<id>/image  who may read the session's events: creator
                                   or admin. ?ref=<seq>.<i>[&w=<px>] → a
                                   picture one of them names, or a copy of
                                   it at most w wide (§Images a call
                                   answered with → Fetching one)
POST   /term/sessions/<id>/options
                                   creator or admin. {id, value}: change a
                                   setting the agent advertised (model,
                                   effort, mode, … — the `options` list on
                                   the session's idle status event); applied
                                   to the next turn, the refreshed list rides
                                   the next status event → ok. 403 where
                                   the connector alone may serve the
                                   session and the value is a model that
                                   isn't one of its (llm.md)
GET    /term/sessions/<id>/log    creator or admin. text/plain: the adapter's
                                   stderr + driver notes (debugging); LLM
                                   keys in it are masked (xbl_[redacted])
GET    /term/sessions/<id>/diff   creator or admin. ?toolCallId=<id> |
                                   ?turn=<n>, ?path=<file>?, ?tile=<p>? (a
                                   session on several tiles) → text/x-diff:
                                   the complete git patch behind a
                                   files.changed event (whose own patch is
                                   capped), or one file of it — up to 16
                                   MiB (X-Truncated: true when cut). Edit
                                   calls (which report their own diff) have
                                   one too; calls of that kind whose
                                   snapshots waited together (a burst)
                                   share one, what they changed together.
                                   404 when the session keeps no
                                   snapshot for it (nothing changed, not a
                                   git tile, or the session ended). One
                                   diff runs at a time per session and two
                                   across xbind: a request past that waits
                                  (prompt, queue, permissions, elicitations,
                                   options, restart and diff answer 403 to
                                   any agent session's own terminal token —
                                   an agent sandbox's XBIN_TOKEN, on every
                                   session, its own or another's: an agent
                                   never answers its own requests or drives
                                   itself, not through a sibling either; a
                                   shell's token on the tile still does,
                                   as `bx agent` there)
                                  (on a partitioned tile — docs/partitions.md
                                   §Terminals and agent sessions — "or
                                   admin" holds for the admin's own
                                   sessions only: on another person's
                                   session every route above but DELETE
                                   answers 403 `session belongs to another
                                   user: <tile> keeps each person's data
                                   apart, so an admin can't open other
                                   people's sessions there (ending one is
                                   allowed)`, and an admin viewing as a
                                   person gets 403 `viewing as someone
                                   opens no session on <tile>: it keeps
                                   each person's data apart` on every GET
                                   above, the person's own sessions
                                   included. A new session there acts in
                                   its opener's partition — SessionInfo
                                   carries partition — or, without a
                                   person, in global (api false when the
                                   tile has none); 409 while the tile's
                                   partition mode switches or the
                                   opener's partition of it is being
                                   reset or removed. resume answers 409
                                   for a past session of the other store:
                                   a partition's entry continues only in
                                   its person's session on the
                                   partitioned tile, a person's own entry
                                   only outside one. A person's terminal
                                   on the tile may open and drive its own
                                   agent sessions)
GET    /agent/history             terminal-level. Your past agent sessions,
                                   newest first: [{id, cwd, provider, mode,
                                   name, created, ended, turns, preview,
                                   loadable, origin?, parent?, job?}] (origin "agent":
                                   your workspace agent started it; parent:
                                   the session that started it as a
                                   sub-agent, D345; job: a run of your
                                   scheduled job, D346) — the
                                   transcripts kept when a
                                   session ended or the daemon stopped (per
                                   user × tile, the newest 20 per tile, and
                                   apart from them the newest 10 runs of
                                   each scheduled job; never-prompted
                                   sessions are not kept).
                                   ?cwd= narrows to a tile. loadable: the
                                   agent can reopen it (resume).
                                   resumeGone (D271): why a resume would
                                   find nothing now — a coding agent keeps
                                   its own copy of a conversation in the
                                   home the session ran on (Claude Code
                                   ~/.claude/projects, Codex
                                   ~/.codex/sessions), and reopens it from
                                   there alone; the home a session gets
                                   now is another one: the unencrypted
                                   home a new, encrypted one replaced (or
                                   this start would replace), the
                                   encrypted one while encrypting homes is
                                   switched off, the person's own on a
                                   tile they don't trust now (its fresh
                                   home). A resume of it is refused with
                                   those words (409); the transcript stays
                                   readable here. An entry of
                                   a session the person's workspace agent
                                   opened carries origin:"agent". An entry of
                                   a session that had a named target carries
                                   deployment. A session on a partitioned
                                   tile's entry is kept with its person's
                                   partition, and listed, read and deleted
                                   here the same way — never by a person
                                   recreated under the same id, nor by an
                                   admin viewing as the person (404). An
                                   entry of a session that ran on its
                                   person's saved sign-in carries
                                   signin:true; an admin viewing as them
                                   gets it without preview. Each entry
                                   carries the home it ran on (home:
                                   "own" | "fresh" | "copy"; none before
                                   D245: the real home). A session's own
                                   token (a terminal's, an agent
                                   session's) lists, reads, deletes and
                                   resumes only entries of its own kind
                                   of home: one from a session on a
                                   tile's fresh home never an entry with
                                   the real home or none (404, as not
                                   yours; D255); a token whose session
                                   is gone, none
GET    /agent/history/<id>/events terminal-level (own). {meta, events} — the
                                   persisted transcript in the live /events
                                   shape (the ring's events as the session
                                   ended); 404 when not yours or gone; 403
                                   for an admin viewing as the person when
                                   the session ran on their saved sign-in
                                   (DELETE too).
                                   ?before=&limit= → {meta, …a page} as on a
                                   live session — from the session's kept
                                   log, the whole conversation (an entry
                                   an xbind before the kept log saved: its
                                   events, truncatedBy "ring"); &bytes=
                                   and images=ref as there. meta carries
                                   resumeGone as the listing does
GET    /agent/history/<id>/image  who may read the entry's events, and with
                                   their refusals. ?ref=<seq>.<i>[&w=<px>]
                                   → a picture of one of them, as on a live
                                   session
DELETE /agent/history/<id>        terminal-level (own) → 204 (forget it,
                                   its kept log with it)
GET    /agent/prefs               a person's own session, app or device
                                   (403 a tile's credentials, a terminal's
                                   or an agent session's token, view-as,
                                   the root token). your agent preferences
                                   (D229; §Agent preferences below),
                                   defaults filled in
PUT    /agent/prefs               the same callers. a JSON merge patch (RFC
                                   7386) of them → the preferences now;
                                   400 says what was refused
DELETE /agent/requests            the same callers. every model request the
                                   LLM connector kept of your agent
                                   sessions for Diagnose context (D354;
                                   §Model requests kept for Diagnose
                                   context below) is deleted — running
                                   sessions' and ended ones'; their
                                   transcripts stay → 204
GET    /agents/connection?session=<id>[&whatIf=<model>]
                                   the page of a person's workspace agent
                                   (the holder's own frame, on its
                                   primary), for the person driving it and
                                   for their agent session <id>: the full
                                   view below — blocked and no-access tiles
                                   named — read-only. 403 for every other
                                   caller, the person's own session and the
                                   agent included (the agent reads the
                                   redacted GET /delegate/sessions/<id>/
                                   connection); 404 for a session that
                                   isn't the driver's (D228)
GET    /agents/connection         a person, for themselves — their session,
                                   app, device or workspace agent; 403 a
                                   tile's credentials. what a workspace
                                   agent session is connected to (D229;
                                   §The connection view below).
                                   ?model=<upstream/model>&orgs=&tiles=
                                   &whatIf=<upstream/model>
```

## Sessions on several tiles

A session — an agent session or a terminal — may have more tiles than the one
it is started from (D441): the source of each is writable at its usual path,
the session holds a token for each, and everything else is what a session on
one tile does. The **first** tile is `cwd`'s; the **others** are named beside
it. The set is fixed while the session's process runs.

**Asking for it.** `POST /term/sessions` and `POST /term/sessions/<id>/restart`
take `tiles: ["apps/orders", …]`, all tiles of the session (`cwd`'s belongs to
it, named or not); a terminal's `/ws/term?cwd=<p>&tiles=<p>&tiles=<p>` the
same. At most 50. Each entry is a registered tile (one that names a directory
inside a tile is that tile), named once however often. Names that add up to
the one tile are an ordinary session. The answer's row echoes `tiles`: no echo
means an xbind from before this, which opened a session on `cwd`'s tile alone. A
person's workspace agent starts one with its person's approval of every tile
([delegation.md](/docs/protocol/delegation.md) §A start on several tiles). A `resume` that names no `tiles` opens on the ones the past
session had; those no longer there are left out, and the session's first
notice says which (`notice` `{text, tiles}`). Whichever tiles it names, it is
refused (403, by the tile) while its person may not open a session on one the
past session had that is still there: its conversation is about all of them,
and reading it is refused then too. A restart without `tiles` keeps
the set the same way, and one with them gives the session that set, resuming
its conversation as every restart does — all of it asked before the session
ends, so a refusal leaves it running. While its turn runs, `when: "idle"` keeps
the restart for the turn's end (§A session opened again).

**Refusals** name the tile and open nothing: `403 {"error": "apps/shop: your
account doesn't have terminal access to this tile", "tile": "apps/shop"}` — the
level, the orgs' coding agents, a partition (409 while its mode switches), a
protected target. A tile that isn't there and one the caller may not know of
read alike. A terminal's dial is answered with the same body.

Every gate a session on one tile meets is asked of each of them. What a
session on several gets:

| | |
|---|---|
| its home, and a saved sign-in | the person's own where each tile's source is theirs alone or trusted, else the first tile's fresh home. `home: "ask"` with an answer missing is `409 {needsHome}` with `needsHome.tiles`: the question for each tile that needs one, the first of them also at the top. The answer is given for each (`PUT /agent/signins/home`, [signins.md](/docs/protocol/signins.md)). A restart takes `home: "ask"` too |
| its network | a scope where each tile's owner allows what it reaches; the note of one that was asked for and isn't given names the tile that keeps it out |
| its models and coding agents | what the orgs of each tile allow; its model use is counted on the first |
| the limits on open sessions | one session for its person and the workspace, and one on the tiles of each org that owns one of them |
| its memory cap (a member's) | one tile's times the number of tiles, four at most |
| `?deployment=` | the first tile's target; the others get their default. One without the tile API (its primary is protected, no partition to act in) leaves the others theirs |

**In its sandbox**: `XBIN_TILES`, a JSON object from each tile to its token
(`""` without the tile API), absent in an ordinary session. `XBIN_COMPONENT`,
`XBIN_TOKEN`, `XBIN_DEPLOYMENT` and `XBIN_PARTITION` are the first tile's. Git
fetches each tile's checkpoint repository with that tile's token, and the remote
`xbin-deploy` is there in a tile's own repository alone.

**Who may.** It is its person's. Only they, signed in as themselves, see,
attach to, prompt, answer, read and resume it, and only while they have
terminal level on each of its tiles that is still there — and their workspace
agent, as far as its conversation may know every one of the tiles. No admin and
nobody viewing as them does; an admin sees that it runs, whose it is and on what
(`GET /term/sessions?user=`, `GET /status`, `GET /sandboxes`: no name), and may
end it, as its person may whatever levels they have left. No tile's credential
reaches it: not another session's token on any of its tiles, not a page's, not
a backend's. Its own tokens do with it what an ordinary session's does with
itself; an agent's, whichever tile's, drives and opens nothing. A session's
token opens sessions on the tiles of its own session, by the level its person
has there now, and drives what it opened.

**What names it.** A session's row, a past session's, a `/ws/term` session
frame, and the data of `term` and `session` events carry `tiles`: the first,
then the others sorted. Absent for one tile. `kind`, `cwd` and an event's
`component` are the first tile's. `GET /term/sessions?cwd=<p>` and `GET
/agent/history?cwd=<p>` answer as ever, the sessions whose first tile it is
among them; `&several=1` adds those that have it among their others.

**What it changed.** In `files.changed` each change carries `tile`, and its
`path` is relative to that tile; the patch names each file under its tile's path
(`a/apps/orders/main.go`). `GET /term/sessions/<id>/diff?…&tile=<p>` is one
tile's patch, its paths that tile's own; without `tile` it is all of them, and
`path=` needs one (400). After a tool call only the tiles that were written are
looked at, at a turn's end all.

**What ends it**: whatever ends a session on any one of its tiles — the tile
deleted, its partition switched, wiped or reset, its layer replaced by a restore
or an offload, the trust in its source gone while the session has the person's
home or sign-in. A primary that is protected or reassigned restarts it. Its
last `notice`, or a terminal's last line, says which tile and why, and whether a
resume goes on.

**Its history** is kept apart from each tile's
(`data/agent-history/<user>/.several/`, the newest 40; with the person's
partitions when one of its tiles keeps each person's data apart, and gone when
the partition of any of them is wiped). Deleting one of its tiles leaves it.

### A session opened again

A restart ends a session and opens another in its place: the tile, the coding
agent, the mode, the settings and the name go on, and so does what it held.

**When its turn ends.** `POST …/restart {when: "idle", …}` while a turn runs
answers `202 {session, waits: true}`: xbind keeps the restart with the session,
which runs on. It is judged when it is asked for (every refusal, `409
{needsHome}` too, comes then) and again when it happens, for its person, or the
terminal whose token asked, as they are then. It happens once the turn is over,
however it ended, and waits for nobody. Refused then, the session goes on as it
is, a `notice` says why, and what waited goes in. Where no turn runs it happens
at once, and the answer is that of a restart.

One waits at a time. A later one takes its place; what that one doesn't name
of `tiles` and `signin` stays as it was asked for, and a restart at once takes
the same from the one that waits. `DELETE …/restart` takes it back, and the end
of the session ends it. A primary that is protected meanwhile restarts the
session at once; what waited goes on waiting in the new one.

Every client sees it: `restart` in the session's row and in the tail page's
`state`, and a `restart` event `{waits?}` at each change: `{at, tiles?,
signin?: {use, name?}}`, with `tiles` every tile the session has then, `use` as
`signin` was given, `name` a saved sign-in's (left out in a session the
person's workspace agent started).

An xbind from before this doesn't read `when` and restarts at once: ask only
where `GET /whoami` lists `restart-waits/1`.

**Messages.** While a restart waits, a message (`POST …/queue`) is held, never
steered into the running turn. What is held when a session is opened again,
for any reason, goes into the new one, in its order, with its files and ids,
before anything else: a `prompt` there answers 409 until it went. Held for a
workspace agent, a message is judged as it goes in, as ever.

**Who shows the old session goes on with the new one.** The old one's last
event is `restart {to: <id>}`; the new one's row has `was`, the sessions it
goes on from, the newest first (at most 8), so a listing alone says it. The new
one is there a moment after the event. So a past session whose log ends in `restart
{to}` didn't fail, whatever the status before it says: its conversation is in that
one. If it can't be opened after all, an empty `restart` event and an `exited` status with `why` follow. A message, a
cancel, a `DELETE` of held messages or of the session that names the old one is
the new one's; any other route answers `404 {error, to}`. All of it as long as
this xbind runs. (A person's workspace agent has to name the new session
itself: its approvals are for the one they name.)

**The conversation.** An agent that can reopen it has it. One that can't,
because the session's home changed or it reopens none, is told: its first
prompt carries, before the person's words and marked as xbin's, what the person
and the agent said, without tool output, the newest 40,000 characters. The log
shows the person's words alone, and a `notice` `{text, from}` names the past
session (`from`) the conversation is in. (Not where that conversation belongs
to a partition the new session isn't in: the notice says so.)

### Agent preferences

What a person's agent sessions start with, kept by xbind per person
(before D229 the tile window kept its part in the browser):

```jsonc
{"harness": "claude",                 // the harness a new agent session starts with ("" none yet)
 "lastKind": "agent",                 // the launcher's last choice: "shell" | "agent" | ""
 "harnesses": {                       // per harness id, what a session of it starts with
   "claude": {"mode": "acceptEdits",  //   a mode of the harness, never an explicit (bypass) one
              "model": "opus",        //   the model option's value
              "options": {"effort": "high"},   // the agent's other settings, by option id
              "credentials": "own"},  //   "own" | "connector"; absent: the workspace's default ("own" is refused
                                      //   for xbin Agent, which has no sign-in: D342)
   "gemini": {"hidden": true}},       //   not offered to me (D340): launchers leave it out
 "agentSessions": {                   // sessions your workspace agent starts on tiles
   "start": "ask",                    //   "ask" (default): it asks you first | "allow"
   "harness": "codex",                //   the coding agent they start on where the tile allows it;
                                      //   absent: the workspace's default (D250)
   "modes": {"claude": "plan"},       //   per harness; absent: the harness's work mode, which acts
                                      //   without asking (D251). Any of its modes but an explicit
                                      //   (bypass) one
   "net": "none",                     //   the network picker's value; absent: the default network
   "api": true,                       //   tile-API access; absent: yes
   "tiles": {"apps/eui":              //   per tile, what the person CHANGED on the approval with
     {"harness": "opencode",          //   "Remember for this tile" (D250): the coding agent, its
      "model": "", "mode": "",        //   model, its mode — any but a bypass one (D251); at most 200,
      "at": 1795000000}}},            //   the oldest go first
 "idleCompact": "1d",                 // after how long at rest the workspace agent summarises a
                                      //   conversation (D327); absent: six hours
 "nudge": false,                      // whether it may send its tile agents on with xbin's presets (D334);
                                      //   absent: yes
 "subagents": {"on": true,            // "Let xbin Agent start other coding agents" (D345); false: off, the default
               "harness": "codex",    //   the coding agent a sub-agent starts on when none is named; absent: the
                                      //   first that can run (the catalog's order, xbin Agent last, never a hidden one)
               "use": {"claude": "signin"}},  // per harness: "signin" (my sign-in) | "connector" (the workspace's
                                      //   models, the default — a write of it removes the key)
 "keepRequests": false,                // "Keep my agent sessions' model requests for Diagnose context" (D354);
                                      //   absent: yes
 "screens": false,                    // "Let my agent see and arrange my screens" (D362); absent: yes
 "workflows": "off",                  // "Let xbin Agent run workflows" (D411): "on" | "off"; always said
 "workflowTokens": {"warn": 5000000,  // past how many tokens one is marked as large (D418); absent: 3,000,000
                    "max": 20000000}} //   and past how many it starts no more agents; absent: no limit
```

**`hidden`** (D340) is *Shown to me* off in the person's coding agents
settings: the harness isn't offered to them — `GET /agent/providers`
marks its row `hidden` for them, and their launchers leave it out (folded
under "Hidden by you", one step away: [harnesses.md](/docs/harnesses.md#your-coding-agents)). It is
presentation only: a start that names it still works, and the workspace's
bound (`GET/PUT /agents/policy`) is what keeps a harness from people. The
default harness is never a hidden one: hiding the default clears
`harness`, and a write that names a hidden harness as the default leaves
none (no error: the launcher writes its last pick on every start). An
entry that holds only `hidden` is kept; keys inside an entry that this
xbind doesn't know (a newer xbind's) are kept as they are, as unknown
top-level keys always were. An xbind before D340 ignores `hidden`, and
drops it when it writes the file: the harness is offered again.

**`subagents`** (D345) is the person's sub-agent switches
([harnesses.md](/docs/harnesses.md#sub-agents)): xbin Agent's sessions of
theirs are offered the door's sub-agent tools only while `on` is true
(and the workspace's `GET/PUT /agents/policy` `subagents` isn't `"off"`).
`use.<harness>` is `"signin"` or `"connector"`; `"signin"` is refused
(400) for a coding agent that runs on the workspace's models only (xbin
Agent). A `GET` always carries the object, `{"on": false}` when never
set; an xbind before D345 keeps it as it was and ignores it. A write that
switches `on` off, or moves a harness to `"connector"`, ends that
person's running sub-agents of it that carry their saved sign-in
([agent-signins.md](/docs/agent-signins.md#sub-agents-of-xbin-agent)).

**`idleCompact`** (D327) is *Summarise a conversation after it has rested*
in the workspace agent's Preferences: the dock's choices are `"1h"`,
`"6h"`, `"1d"`, `"7d"` and `"off"` (never); a `PUT` may also say any
duration the agent's engine takes, from a minute to a year (`"90m"`,
`"12h"`, `"1.5d"`; `"never"` and `"0"` are kept as `"off"`), and the
dock shows such a value as it is ("90 minutes (set through the API)").
Anything else is 400, naming the choices. Absent (never set, or `null` in
a `PUT`) means six hours. The person's agent reads it as `idleCompact` of
its `GET /delegate/state` ([delegation.md](/docs/protocol/delegation.md)
§The switches), never these routes, and can't change it.

**`nudge`** (D334) is *Let my agent send its tile agents on after a
failure* in the workspace agent's Preferences: whether the agent may send
a tile agent it started xbin's own preset words — `resume` after a turn
that stopped with an error, `report` to say where it stands — with no
approval ([delegation.md](/docs/protocol/delegation.md) §Sending a tile
agent on with xbin's words). Absent (never set, or `null` in a `PUT`) and
`true` are yes; `false` is no: xbind refuses every preset (`403 {refusal:
"nudge-off"}`) and says `nudge: false` in the agent's `GET /delegate/state`.
Only the person sets it, as every key here.

**`screens`** (D362) is *Let my agent see and arrange my screens* in the
workspace agent's Preferences: absent (never set, or `null` in a `PUT`) and
`true` are yes; `false` is no — the person's own screens are left out of
the agent's `GET /delegate/map` (which says `ownScreensOff: true`), a plan's
line on one is refused when it is proposed (and when it is applied), and the
agent's `GET /delegate/state` says `screens: false`. The workspace's shared
screens (an org's, the default) are not the person's to hide
([delegation.md](/docs/protocol/delegation.md) §Screens).

**`workflows`** (D411) is *Let xbin Agent run workflows*
([harnesses.md](/docs/harnesses.md)): `"off"` — the `workflow` tool isn't
offered to xbin Agent in the person's tile sessions started from then on
(told at their start: `XBIN_AGENT_WORKFLOWS=off` in its environment), nor to
their workspace agent, whose `GET /delegate/state` says `workflows: "off"`.
Its sub-agents and forks stay. Never set, or `null` in a `PUT`, is `"on"`,
and so is a word a newer xbind left there, which is kept; a `PUT` of anything
else is 400. The answers always say it, so a client can tell an xbind that
doesn't know the switch.

**`workflowTokens`** (D418) are *Warn past* and *Stop past* under that
switch: tokens of output and uncached input that all agents of one workflow
spend together, each from 1,000 to 1,000,000,000. Past `warn` (3,000,000
where it isn't set) its card and log say it is a large workflow, and it goes
on; past `max` (no limit where it isn't set) it starts no more agents. `null`
for one of them, or for the whole, takes it back; the key is absent while
neither is set. Tile sessions started from then on are told in their
environment (`XBIN_AGENT_WORKFLOW_WARN_TOKENS`,
`XBIN_AGENT_WORKFLOW_MAX_TOKENS`, only what is set), the workspace agent by
`workflowTokens` of `GET /delegate/state`. A workflow keeps the figures it
started with.

**`keepRequests`** (D354) is *Keep my agent sessions' model requests for
Diagnose context* (Settings, You, Coding agents): absent (never set, or
`null` in a `PUT`) and `true` are yes; `false` is no — an agent session
started then keeps none of its model requests, the person's running ones
stop keeping at once, and the settings offer to delete what was kept
(`DELETE /agent/requests`). §Model requests kept for Diagnose context.

**What a start opens with** (D250, [delegation.md](/docs/protocol/delegation.md)
→ "The person's pick"): per field, this tile's remembered choice
(`agentSessions.tiles`), then the person's preference (`agentSessions.
harness`; the model of `harnesses.<id>.model`; `agentSessions.modes`), then
the workspace's default — preselected on the approval, which says where
each came from. A coding agent or a model the agent's start names comes
first (D380; the model where it is offered; a mode it names after the
person's), a coding agent it names never in a mode that asks less than
theirs would. The default mode is the coding
agent's work mode — its ordinary mode for a task, which acts without asking
(D251): Claude Code `auto`, Codex `agent`, Gemini CLI `autoEdit`, OpenCode
its own. Both stores keep any of a harness's modes, asking or not, but an
explicit (bypass) one: a write of one is 400, and a read ignores one found
there; what v0.3.83 and v0.3.84 wrote loads as it is and never blocks a
later write. A start without asking (`"start": "allow"`) starts unasked
only in a mode that asks the person named in `modes`, and only on their own
coding agent and model — one that names another, or a mode, goes to the
approval (D380); otherwise each start goes to the approval. The agent reads the result, never these routes:
`GET /delegate/start-defaults` → `chosen`.

`PUT` merges: `{"harnesses": {"claude": {"options": {"effort": null}}}}`
removes one option and leaves the rest. A client applies `harnesses` itself
when it opens a session (`POST /term/sessions {mode, model, options}`);
xbind never starts a person's own session in a saved mode by itself.
`agentSessions` is read by xbind when the person's workspace agent starts a
session — the agent can't read or write these routes (what they come to
for a tile it reads as start-defaults' `chosen`) — and checked again
on every read: a stored mode this xbind doesn't know, or a bypass one, is
replaced by the harness's work mode. `credentials` follows the
precedence rule: the session's own choice, then this saved choice, then
the workspace's mode (`GET /agents/policy`): `own-first` honours either
choice, `connector-first` uses the connector unless one of them says
`own`, `connector-only` ignores both — as does a tile whose orgs set a
`models` rule, where every session is connector-only. A user id given to a new person keeps the launcher's
conveniences and resets `agentSessions` and `subagents`.

### Model requests kept for Diagnose context

An agent session whose coding agent runs on the workspace's LLM connector
keeps its model requests for its person's "Diagnose context" (D354;
[llm.md](/docs/llm.md#what-is-kept-of-an-agent-sessions-calls) for what is
kept, [trace.md](/docs/protocol/trace.md) for how it is read):

- **Attribution.** A session's id is made before its LLM key, and the key
  names it: every call made with the key is that session's, never
  another's — two sessions of one coding agent on one tile stay apart, and
  a sub-agent session holds a key, and keeps requests, of its own.
- **Decided at the start.** A session keeps them unless the workspace's
  switch (`PUT /llm/config {"sessions": {"keep": false}}`, `bx llm
  sessions keep=off`) or the person's (`keepRequests`) is off, or it is an
  xbin Agent session (its engine keeps its own calls). Its first notice
  says which: "Its model requests are kept, sealed, for your Diagnose
  context (yours alone; Settings, Coding agents)." or "Its model requests
  are not kept for Diagnose context: …". A switch turned off later stops a
  running session's keeping at once.
- **Who reads.** The session's own person, in their own session, app or
  device (the root token, its own sessions'). Never an admin through the
  pass they have into other people's sessions elsewhere, never someone
  viewing as the person, never a tile's credentials, a terminal's or an
  agent session's token, an LLM key or the person's workspace agent. The
  trace routes of a session (`/api/xbin/term/sessions/<id>/trace/…`) and of
  a history entry (`/api/xbin/agent/history/<id>/trace/…`) admit by this
  rule for what the connector kept — not by who may drive the session or
  follow its events.
- **Kept and deleted with the history entry** (the newest 20 per person
  and tile; 64 MiB a session at most), and by `DELETE /agent/requests`.

### The connection view

`GET /agents/connection` lists every org the caller has to do with and
every tile they can read, as one workspace agent session would see them:

```jsonc
{"model": {"upstream": "hosted", "model": "big", "private": false},
 "scope": {"orgs": [], "tiles": []},
 "bounds": {"workspaceAgent": "on", "harnesses": "any", "models": "any"},
 "orgs": [{"id": "finance", "name": "Finance", "kind": "org",        // kind "workspace": the tiles in no org (id "workspace")
           "state": "blocked", "reason": "Finance allows private models only (pinned by a workspace admin)",
           "rule": "models", "pinned": true,                         // the blocking rule is a workspace admin's pin
           "tiles": 2, "connected": 0,                               // connected < tiles: partly connected
           "rules": {"workspaceAgent": "on", "harnesses": ["claude", "gemini"], "models": "any"},   // its own
           "pin": {"workspaceAgent": "on", "harnesses": "any", "models": "private"}}],             // pinned on it
 "tiles": [{"tile": "apps/ledger", "name": "Ledger", "org": "finance",   // org: the group it is listed under
            "orgs": ["eng", "finance"],                              // every org whose rules apply, when more than one
            "state": "blocked", "reason": "Finance allows private models only (pinned by a workspace admin)",
            "by": "finance", "rule": "models", "pinned": true,
            "via": "apps/*",                                         // the share that put it under `by`, when not owned by it
            "harnesses": ["claude", "gemini"],                       // the harness lists together: "any" | [ids]
            "credentials": "connector-only",                         // what an agent session there runs on
            "credentialsReason": "Finance allows private models only (pinned by a workspace admin)",
            "unavailable": {"gemini": "… and gemini can't: its CLI speaks Google's wire only"}}],   // listed, but can't start
 "counts": {"tiles": 14, "orgs": 3, "notConnected": 6, "hidden": 2, "blocked": 4, "noAccess": 0,
            "summary": "14 tiles in 3 orgs connected, 6 not connected"},
 "whatIf": {"model": {…}, "connect": [/* tile rows */], "disconnect": [/* tile rows, with the reason */], "counts": {…}}}
```

| `state` | Means |
|---|---|
| `connected` | in the scope, and every rule allows it with this model |
| `hidden` | the person left it out of the scope |
| `blocked` | a rule of the workspace or of one of the tile's orgs refuses it — `reason` says which and why, `by` names the org (`workspace` for the bounds), `rule` is `workspaceAgent`, `models` or `harnesses`. Blocked wins over hidden: choosing it would not connect it |
| `no-access` | the scope names it and the caller can't see it — or it doesn't exist (not told apart) |

- `model` is the session's model. xbind asks the LLM connector whether its
  upstream is private; nothing the caller sends can say so. With no model,
  only a `models` rule of `any` is satisfied.
- `orgs` and `tiles` are the scope: comma-separated or repeated; `orgs`
  takes `workspace` for the tiles in no org. Neither: everything the
  caller can see. An org in the scope takes in every tile under it; a tile
  can be named alone.
- `whatIf` names another model and adds what changing to it would connect
  and disconnect, before anything changes.
- A tile under several orgs is listed once, under the org that owns it
  (else the first it is shared into), and blocked by the strictest of them.
  `reason` names a pin (`pinned by a workspace admin`) and the share that
  put the tile under the org (`this tile is under Finance by its share
  apps/*`).
- `credentials` is what an agent session on the tile runs on: the
  workspace's mode, or `connector-only` wherever a `models` rule applies
  (`credentialsReason` is that rule). `unavailable` names the harnesses a
  list allows that still can't start there, each with why.
- The route answers the person its credential names: their own session, or
  their workspace agent's. An org the caller is no member of and none of
  whose tiles they read is never named.

## The door: xbind's MCP server for every agent session

Every agent session's coding agent is given one MCP server by xbind, for
every provider, in `session/new` and `session/load` (so in every new,
resumed and restarted session) — the tools it offers are
[agent-tools.md](/docs/agent-tools.md) (D343):

```json
{"name": "xbin", "command": "/opt/xbin/bin/bx",
 "args": ["__agent-mcp", "--sock", "/tmp/xbin-door-<session>/mcp.sock"], "env": []}
```

`command` is the daemon's own `bx`, bound read-only into the sandbox as
the agent host is (with isolation off: xbind's `bx` beside it, and the
socket in a fresh `xbin-door-*` directory of xbind's temporary directory,
removed with the session). It needs no token and no network: it works in
every network scope, `none` included. What an agent needs in its
environment to start the servers it is given comes with it: Gemini CLI,
which starts none in a folder it doesn't trust, gets
`GEMINI_CLI_TRUST_WORKSPACE=true` (its consequences:
[agent-tools.md](/docs/agent-tools.md#how-an-agent-sees-it)).

A call travels: the agent's MCP client (stdio, JSON-RPC 2.0, a message a
line) → `bx __agent-mcp`, which relays `initialize`, `tools/list` and
`tools/call`, answers `ping` itself, drops notifications but one and
answers any other method "method not found" (a 2026 client's
`server/discover` probe among them: it then initializes) → the session's
agent host, over a unix
socket (`0600`, in a `0700` directory under the sandbox's own `/tmp` that
the host makes, the peer's uid checked) → the daemon, as a request of the
host's own on the session's ACP pipe:

| Frame | Direction | |
|---|---|---|
| `_xbin/spawn` `{…, mcpSock}` | daemon → host | where the host listens; it listens before it starts the agent |
| `_xbin/mcp` `{method, params}` | host → daemon, request | one MCP call; `method` is `initialize`, `tools/list` or `tools/call`; its id is the host's own (`"_xbin/mcp/<n>"`); the answer is the MCP result, or a JSON-RPC error |
| `_xbin/mcp-cancel` `{id}` | host → daemon | that call's client went away or cancelled it, or its time ran out: what runs for it is cancelled |

Who can call what:

- **The daemon answers as the session the frame arrived on** — its tile,
  person, provider, network scope, tile API, target deployment and, for a
  sub-agent, the session that started it (its row's `parent`, D345) —
  never as anything the frame says. A tool acts with exactly the rights
  the session's own `bx` has: the principal of its terminal token, resolved
  at each call. A session without the tile API (`api: false`) has no
  principal, so a tool that needs one is not offered to it.
- **Only the host speaks for the door.** An `_xbin/*` frame from the agent
  is dropped (a request answered "method not found"), and a request of the
  agent's under an id starting `_xbin/` is refused: the daemon's answers to
  the host's ids are taken by the host and never reach the agent.
- **Nothing else passes.** Only the three methods reach the daemon; a
  frame on the socket is at most 4 MiB and the daemon's answer 2 MiB (a
  tool's text is cut at 512 KiB, saying so); 8 calls run at once per
  session (16 at the daemon) and one runs at most 15 minutes, cancelled
  when its client disconnects.
- **A client may cancel one call.** The one notification that passes is
  MCP's `notifications/cancelled`: the relay rebuilds it from its
  `requestId` alone (a string or a number; anything else names no
  request), and the host cancels that call of the same client — sending
  `_xbin/mcp-cancel`, as when its client goes away — and sends no answer
  for it. A client's second call under an id that still runs is refused.
- **A tool's failure is its answer.** An unknown tool, one the session
  isn't offered, bad arguments, the tool's error or crash: an MCP result
  with `isError`, never a protocol error, and the session goes on.
- **Logged.** Each `initialize` (the client's name and asked revision),
  `tools/list` and tool call is in xbind's log with the session's id and
  the tool's name, never the arguments.

The server is `xbin` (`serverInfo.version` is xbind's), with the `tools`
capability and `instructions` written for the session: what the server is,
then the rules of each tool it is offered. It answers `initialize` with the
client's revision when it is one of `2024-11-05`, `2025-03-26`,
`2025-06-18` and `2025-11-25`, else `2025-11-25`. When the socket can't be
set up the session runs without it, and its log says why ("xbin's tools are
not available in this session: …").

### The analysis session

An analysis of a tile agent session's trace — "Summarise this trajectory",
"Ask why" ([protocol/trace.md](/docs/protocol/trace.md) §analyses, D356) —
runs in a **hidden session** xbind opens for it and nothing else can open:
no route, flag, option or provider of a session's start reaches it; the
analysis's start does, after the trace's own gate admitted its person, as
themselves. It is xbin Agent's program started with
`XBIN_AGENT_MODE=analyst`:

- **What it is.** No session: never in `/term/sessions`, the sessions
  directory, the status bar or history; it holds no build (D344), says
  nothing to anyone and counts against no person's session limit (3 per
  person, 2 per session analysed, 8 on the workspace, of its own). It ends
  when its analysis ends, and at 15 minutes.
- **Its sandbox** holds nothing of the workspace — the base image with an
  ephemeral upper, xbind's `bx` and the program read-only; no tile, no home
  — and its network is `none` but the LLM connector's door, with a key
  minted for it and metered to the asker on the session's tile. No tile API
  token, no xbind URL, no MCP server of the tile's, no instruction file. Its
  conversation is kept in the program's memory only.
- **Its handshake.** `session/new` `{cwd: "/tmp", mcpServers: [the door],
  _meta: {xbinAnalyst: {kind, nonce, model, calls}, tokens}}` (sdk/acp
  `TraceAnalystStart`), then one `session/prompt`: its task. The program
  answers `initialize` with `_meta.analyst: {v: 1}` and serves
  `session/new` and `session/prompt` alone (anything else "method not
  found"); it reports each model call as `usage_update`, its prompt tokens
  in `_meta.xbinAnalyst.in`, before it acts on the call's answer: xbind
  counts the calls reported while the analysis runs, and its emit ends it
  (one reported after the end is not the analysis's). A permission or a
  question it would ask is refused by xbind.
- **Its tools** are the door's analyst tools and nothing else: the read
  tools `traj_overview`, `traj_calls`, `traj_call`, `traj_part`,
  `traj_search`, `traj_steps`, `traj_diff`, `traj_compaction`,
  `traj_findings`, and the emit — `answer_emit` for a "why",
  `overview_emit` for an overview (their words: sdk/acp
  `TraceAnalystReads`, `TraceAnalystEmits`). The door offers them **only**
  to the session it opened for a running analysis — known by the analysis's
  id and the session's own id that xbind put on the session's door, never
  by anything the session says — and an analysis session is offered no
  other door tool (agenttools' `Session.Analysis`, `Tool.Analysis`). Each
  reads only the one trajectory the analysis's start was admitted to (no
  argument names a target); what it quotes of it is data between markers
  of the analysis's nonce. The emit's check — every citation verified
  against that trajectory, one repair round — runs in xbind, which keeps
  the result (protocol/trace.md §analyses); from the analysis's end on, the
  tools answer nothing.

## Agent session events

**A working session holds its tile** (D344). From the moment a session
takes a prompt (or its agent runs a turn of its own: a detached turn) until
the turn's `turn.end`, a `waiting_permission` status (a permission request
or a question; the answer holds again) or the session's end, the tile's
saves neither reload its frames nor rebuild its backend: they wait for the
end of the turn, and a turn that ends with messages queued keeps holding
into the next. Nothing in the session's own events changes; the tile's
`hold` event, `GET /api/xbin/tile-build` and `/tile-status`'s `hold` say it
([runtime.md](/docs/protocol/runtime.md) §Build now and the turn hold).

An agent session's log (`GET /term/sessions/<id>/events`) and its live
`session` events carry the same entries: `{seq, ts, type, data}` — `seq`
from 1 per session, `ts` unix milliseconds. A client renders from the
replay and applies live events by `seq`; on a skipped `seq`, a socket
reconnect, or a tab becoming visible it re-fetches `?since=<last>` (the
hub drops a slow subscriber rather than queue for it).

A resumed session's replay (the agent's `session/load` streams the earlier
turns back while the session is `starting`) is logged like any events but
not published one by one: when it is over, the hub carries one `session`
event `{seq:0, type:"replayed", data:{first, last}}` (the replayed seqs),
then the status that ended it. Re-read the tail (a page, or `?since=`) on
it. A client that ignores it still catches up: the status after it skips
`seq`s (xbind before 2026-09-28 published each replayed entry).

**Pages** (D130). A client need not replay the whole log: `?limit=<n>`
(default 200, at most 5000) is the tail page,
`?before=<seq>&limit=<n>` the page before a seq — pass the previous page's
`nextBefore`. Either parameter selects a page; without both the replay
above is unchanged. A page is cut where a fold may start: never inside a
message or thought run, a tool call and its updates (and a subagent's
calls and text under it), a request and its answer, a turn's plan, or a
turn's end and its `files.changed` — nor after anything that may still
change (the running turn's unfinished calls and unanswered requests, the
text being written, a snapshot not yet reported — one that may report: an
edit, delete, move, read or search call's snapshot sends no `files.changed`,
so it holds no cut). So folding the pages one by one gives the blocks the
whole log gives; a card longer than `limit` makes its page longer, and so
does a snapshot still to be reported: until it is, the page starts at or
before its call (a sandboxed xbind takes tens of milliseconds a snapshot:
after a burst of such calls, seconds). One exception: a card longer than what
is read of the kept log for a page (about 16 MiB) is cut all the same, so a
page can start in the middle of a sub-agent's work. Events whose `parent` a
client never saw begin belong in a card for that call, named once the page
with it is loaded, not in the conversation. `{events, hasOlder, nextBefore,
truncated, truncatedBy?, next, last, state}`: `hasOlder` events before the page can be
read (the ring holds them, or the session's kept log — below), `nextBefore`
its first seq (0 when none), `truncated` the oldest page, and events before
it are not there — `truncatedBy` says why: `ring` (the ring's limit, and
nothing kept them: an entry an xbind before the kept log saved, a session
whose kept log began after its ring had trimmed), `cap` (the kept log
passed 64 MiB and its oldest part went), `reader` (they are kept, for
whoever may read the session's history entry, and that is not you: an admin
following it through their pass) or `disk` (the disk refused them); absent from an xbind before
the kept log (read it as `ring`). `next` its newest seq (the tail page's
is the follow cursor), `last` the log's newest. `state` is what a fold
holds before the page: `status` (a status event's data — the last status
before the page, with `status`, `detail`, `currentMode`, `options`,
`modes` and `commands` each from the latest status that carried it: fold
it first, as a status event), `usage` and `turn` of the last `turn.end`
before it, and on the tail page of a live session the `permissions` and
`elicitations` waiting now (they are in its events too) and `queue`, the
messages held for the turn's end now (a `queue` event's `items`; take it
before the page's events, whose `queue` events are newer), and `llm` —
`"connector"` or `"own"`: who serves the session's model calls (D226;
absent where the workspace's LLM connector isn't offered to it), with
`llmOffered: true` when the connector is only offered (SessionInfo
`llmOffered`), and `restart`, the restart that waits for the turn's end
(a `restart` event's `waits`; taken as `queue` is). An older xbind
ignores both parameters and answers the whole replay — a client tells
them apart by `hasOlder`.

`&bytes=<n>` beside them bounds the page's weight too (D416): the page is as
long as `limit` says or until its events, as they are sent, weigh `n` bytes,
whichever is first — cut at the same safe cuts, so the pages fold as before.
`n` is held to 16 KiB–8 MiB. A card that weighs more by itself is sent whole,
in a page of its own, and the page after it can be a single event: read
`hasOlder`, not how much came. With `images=ref` (below) a picture weighs
what its reference does. On a slow link a client asks for its first page with
`limit=60&bytes=131072&images=ref`. `bytes` alone selects no page, and an xbind
before D416 ignores it.

**The kept log.** The live log is a ring in memory (8 MiB, an event
counted as its data and 256 bytes; at most 40 000 events). From a
session's first prompt (a resumed session's: its start — its replay is the
conversation) xbind also writes the log to disk as it goes, beside the
session's history entry and under exactly its rules (below): kept only
for a session history keeps, deleted with its entry (deleted, pruned,
superseded by its resume, its partition wiped, its tile deleted),
readable by whoever may read that entry — the session's person, in their
own session, app or device, or a session's own token of the same kind of
home; never an admin through their pass into the session, never someone
viewing as the person on a session that ran on their saved sign-in or a
partition's. For them a page older than the ring comes from it, by seq,
through this same read: scrolling up ends at the session's first event,
not at the ring's (an older page may take a little longer: it is read from
disk). Anyone else who may follow the session gets the ring as before,
its oldest page `truncatedBy: "reader"`. Writing never holds up the
session: when the disk falls behind, the ring keeps what is not written
yet, up to four times its size, then lets it go — a page across that hole
carries one `gap` event `{from, to}` (its `seq` is `from`) where the
events are missing. Past 64 MiB a session's oldest part goes
(`truncatedBy: "cap"`).

| type | data |
|---|---|
| `message.delta` | `{role:"user"\|"agent", text, messageId?, parent?, attachments?, steered?, from?, preset?, child?}` — a prompt is logged as one `user` delta, so every client sees it (`steered: true` on a message the running turn took mid-turn — POST …/queue, D197; `from: "agent"` on one the person's workspace agent sent — its brief, a message, a follow-up — and `preset` (`"resume"`, `"report"`) where those were xbin's own preset words it sent, D334; `from: "subagent"` with `child` on xbind's own message in a parent's conversation about its sub-agent `child` — its result, its wait for the person — and `from: "parent"` on a sub-agent's task and follow-ups, which the session that started it sent, D345; `from: "xbin"` on a message xbind sent by itself: what of a turn's changes doesn't build or start, in a session on several tiles, D441 ([runtime.md](/docs/protocol/runtime.md) §Several tiles go live together): xbind sets these from who called, never from a body; such a message is never merged with another), with `attachments:[{name, mime, size, inline?}]` when it carried files (their bytes are not logged; `inline` true when the model got it with the prompt — an image block, an embedded text — else it is a file the agent was pointed at); agent text arrives in runs (a burst of tokens is coalesced into a few events); `parent` is the subagent tool call (`tool.call` with `subagent`) the text came from |
| `thought.delta` | `{text, parent?}` — the agent's reasoning, when it shares it |
| `plan` | `{entries:[{content, priority, status}]}` — the whole list, replacing the last |
| `tool.call` | `{id, title, kind, status, content?, locations?, rawInput?, rawOutput?, name?, label?, parent?, subagent?, fork?, planReview?, output?, outputDelta?, exitCode?, stats?, workflow?}` — kind: read \| edit \| delete \| move \| search \| execute \| think \| fetch \| switch_mode \| other; content items are `{type:"content", content:{type:"text", text}}` (often markdown — the adapters fence command output), `{type:"diff", path, oldText, newText}` or `{type:"terminal", terminalId}`. The rest is lifted from the adapter's `_meta` so a client needs no per-agent code: `name` the tool's own name (`Bash`, `ExitPlanMode`, …); `label` a human headline for the call when the harness wrote one (Claude's description of a shell command — the `title` is the command); `parent` the subagent call this one runs under; `subagent` true on a subagent (Claude's Task/Agent, xbin Agent's `subagent_spawn`) call itself — `pending` again while that sub-agent waits for the person, its end the last event of it; `fork` true where that sub-agent started with the whole conversation (D410); `stats` `{steps, tokens}` on such a call: the model calls its sub-agent made so far and the tokens it wrote and read uncached (D409; each replaces the one before); `workflow` on the call that started a workflow of xbin Agent's: its whole view as it stands (D411; the shape: [frontend-kit.md](/docs/frontend-kit.md), "A workflow"), at most once a second and at each change of its state, the same in words as `content` — of a call's views the log keeps the newest alone: an earlier event of it stays, without `workflow` and `content`; `planReview` true on Codex's plan approval; `outputDelta` a chunk of a shell command's output (append), `output` its whole output (replace), `exitCode` its exit status |
| `tool.update` | `{id, …}` — a partial update of that call (`status`: pending \| in_progress \| completed \| failed \| cancelled); `content`/`locations` replace, `outputDelta` appends to the output, `output` replaces it; a command's output chunks arrive in runs (`{id, outputDelta, parent?}` updates of one call are coalesced like the agent's text) |
| `permission.request` | `{pid, toolCall:{id, title, kind, rawInput?, content?, parent?}, options:[{optionId, name, kind, explicit?}], rule:{kind, title, scoped}, meta?}` — kind: allow_once \| allow_always \| reject_once \| reject_always; answer on `POST …/permissions/<pid>`. `explicit: true` (absent otherwise) marks an option that raises the session's mode past the agent's own asks — a plan approval's "yes, and bypass permissions", or its "yes, and switch to ‹mode›" for a mode the provider catalog doesn't know as safe — unless that is the mode the session was opened with (`sdk/acp` `Provider.OptionRaises`). It is a hint for the client, which asks twice before sending such an answer; xbind answers the option like any other. The same options, flag included, are in `GET /term/sessions/<id>`'s `permissions` and the tail page's `state.permissions` — with `meta` too, from this release (a warned request lists as warned). A client that doesn't know the field ignores it. `rule` is what "allow for the session" would remember (`scoped:false` = no session rule is possible and the clients hide that choice: the call has neither kind nor title, or it is a `switch_mode` — a plan approval, whose allow_always options are modes, never remembered); `meta` is the adapter's presentation hint when it sends one (`{title, description, defaultToNo}`) | `rule` is what an "always" would record: the call's kind and title — or the kind alone (`title` "") when the request declares its "always" kind-wide with `_meta.permission.rule: "kind"`, which xbind honours only for `edit`, `delete` and `move` (file changes, reviewed as a diff; `sdk/acp` `RuleFor`): a command, a fetch or any other kind is allowed by its own words only, whatever a request declares. For the same three kinds a request may name its rule instead, `_meta.permission: {"rule": "named", "ruleTitle": "edits in apps/shop"}`: `title` is then those words, and the rule answers every request that names the same. xbin Agent declares the first for its writes and edits ("Always allow edits in this session"), and on several tiles the second, for the tile the edit is in ("Always allow edits in apps/shop in this session"), and offers no "always" for a command its title does not show whole.
| `files.changed` | `{toolCallId?, turn?, changes:[{path, oldPath?, status, add, del, binary?}], patch:{format:"git_patch", text, truncated}, error?}` — what a finished tool call (`toolCallId`) or a whole turn (`turn`, after its `turn.end`) changed in the tile, from snapshots of the work tree (tiles that are git repos; the tile's own repo, index and HEAD are never touched). A call that ran while another sub-agent's (or, for a sub-agent's, the agent's own) command or edit did has none: whose the changes are can't be told, and the turn's say them all (D409). status: added \| modified \| deleted \| renamed \| typechange; `patch` is a git patch capped at 64 KiB per call, 192 KiB per turn (`truncated`) — `GET …/diff?toolCallId=|turn=` serves the whole of it (and one file of it) while the session lives. `truncated` also when the patch or the line counts could not be made (a slow or failed git run: `add`/`del` are 0 then), and a list that could not be made is sent as `changes: []` with `error` saying so — never as nothing changed. Not sent for edit/delete/move/read/search calls (an edit reports its own diff) nor when nothing changed. A turn's is always taken, however many calls it made. A snapshot is of the work tree when it runs: while the snapshots are behind a burst of calls (tens of milliseconds each on a sandboxed xbind), a call's may lack what it changed (in the call's before it) or hold what the calls that ended meanwhile changed; the turn's holds it all. Past 128 calls' snapshots waiting to report, a further call's is taken without its event (its changes in the turn's); past 1024 snapshots waiting (turns ending faster than one runs) the session's diffs go off, as when a snapshot fails |
| `elicitation.request` | `{eid, toolCallId?, message, schema}` — the agent asks the user a question (ACP `elicitation/create`, form mode — Claude's AskUserQuestion, an MCP server's form); the session is `waiting_permission` until one client answers on `POST …/elicitations/<eid>`. `schema` is a flat JSON Schema object: a `oneOf`/`enum` string is a single choice (options `{const, title, description?}`), an array of `anyOf`/`enum` items is a multi-choice, plus plain string/number/integer/boolean fields; a string field whose `_meta._askUserQuestionCustomAnswer.questionId` names another field is that question's free-text "Other" answer. Cancelling the turn answers `cancel` |
| `elicitation.resolved` | `{eid, action, by, content?}` — action: accept \| decline \| cancel (by `agent`: withdrawn); `content` the submitted values (with accept) |
| `permission.resolved` | `{pid, optionId, by, rule?}` — by: `user:<id>`, `owner`, `auto` (a session rule), `cancel`. `rule: {kind, title}` (no `title`: every request of the kind) is the session rule that answered it (with `by: "auto"`): a request filed after the rule was recorded, or one that was **waiting when a person's "always" recorded it** — that answer settles every waiting request the new rule covers, by the same matching a later request gets (the same `kind`, and the same `title` when the rule has one; never a `switch_mode`, never with an `explicit` option, never one whose options offer no other allow — those keep waiting), each answered with its own allow_always option (else allow_once), oldest first, logged right after the person's own `permission.resolved`. A request is either waiting when the rule is recorded or filed after it: none falls between. The agent hears each answer as it would a person's. |
| `turn.end` | `{turn, stopReason, usage?:{used, size, cost?}, error?, errorKind?}` — stopReason: end_turn \| max_tokens \| max_turn_requests \| refusal \| cancelled \| error. `errorKind: "quota_exceeded"` (D360): the agent answered the turn -32003, its plan's usage limit reached — `error` is then always the same sentence, and when the limit resets is its person's alone (`GET /agent/usage`, [signins.md](/docs/protocol/signins.md#plan-usage-and-the-account)), never in the session's events. `{stopReason, detached: true}` (no `turn`) is xbind's, not the agent's: the end of a turn the agent ran on its own — codex-acp answers a steer that lands just after its turn ended by starting one (`sdk/acp` `SteerStartedNewTurn`), and no prompt's answer reports its end. xbind follows it as a running turn (a `status` `running` after the steer; a status the agent's client restates as idle meanwhile is served as `running`, or `waiting_permission` while a request waits) and ends it once the agent has sent nothing for 5 s with no request waiting (`end_turn`), or at a cancel (`cancelled`); an idle `status` follows and the held messages go in |
| `status` | `{status, detail?, modes?, currentMode?, options?, commands?, agent?, login?, usage?, title?, why?}` — status: starting \| idle \| running \| waiting_permission \| cancelling \| error \| exited; the last status, `exited`, has a `detail` where the coding agent ended by itself, and none where somebody ended the session; `why` rides it where that was somebody else than its person: who did (D441); and (D329) of one whose coding agent ended before it answered xbin: xbind's sentence of how its process ended (an exit status, a signal, an OOM kill) and what it wrote — its first line, then its last lines, `…` between, each line stripped of terminal escapes and invisible characters, about 600 bytes — the words a prompt's refusal gives (`the agent did not start: …`), for the person who opened the session and sent nothing yet; never on any other end, and the tail page's `state.status` keeps it; `title` is the agent's own name for the session (ACP `session_info_update` — most adapters generate one after the first turn); it names a session that has no name yet (SessionInfo `name`, announced by a `term` `rename` event) — a name the user gave is kept; `modes` (the agent's available modes), `options` (its settings: `[{id, name, category, type, currentValue, options:[{value, name}]}]` — model, effort, …, in the agent's priority order) and `agent` (`{name, version}`) ride every `idle`; `options` also rides a status whenever a setting changes; `commands` (the agent's slash commands, `[{name, description?, hint?}]` — `hint` says what to type after the name; a command is sent as ordinary prompt text, `/name args`) rides a status when the agent advertises them and every `idle` after; `login` (`{needed:true, provider, command, device?}`) rides every status while the agent reports it is signed out (an `_auth/status_update{kind:none}`) or a turn hit auth-required — the frontend shows a sign-in: the provider's guided one when `GET /agent/providers` gives it a `signin` (D178: a link to open and a code to paste, the CLI running in a terminal session no tab shows), else — and on request — `command` run in a shell terminal sharing the agent's home; `device` (the provider's `device`, as on `GET /agent/providers`) while this session's adapter can run its device-code sign-in now — the client offers it first (`POST /term/sessions/<id>/signin/device`: the page and the code reach the person who asked in that answer alone, never an event); a session whose agent refused to open signed out stays up for it then (its status `error` with the login) instead of ending; an `error` names what to do (no login → the command to sign the CLI in from a terminal) `detail` says something of the status it came with (a failed turn's error on `error`, how the process ended on `exited`): a reader keeps it while that status stands — the same status again without one, a partial update, leaves it — and drops it when a status that differs arrives without one, so a failed turn's error is not shown beside the turn that runs next. |
| `subagent` | `{id, toolCallId?, label, task?, harness, harnessName, state, needs?, turn, runsOn, why?, stop?, error?, answer?, files?, filesKnown}` — xbin's, not the agent's (D345): a sub-agent of this session, logged when it is started and each time it moves. `id` its session; `toolCallId` the `agent_spawn` call of this log that started it, when xbind could tell (a client draws that call as the sub-agent's card; without it, a card of its own where the first event is); `state`: `starting` \| `working` \| `needs` (it waits for its person: `needs` `question` \| `approval` \| `signin`) \| `idle` (its turn is over: the result is there) \| `error` \| `ended`; `runsOn`: `signin` (its person's saved sign-in) \| `connector` (the workspace's models), `why` why the sign-in isn't used where it was chosen; with a result, `stop` (the turn's stopReason; `ended`: the session ended first), `error`, `answer` (its first 600 characters), `files` (how many changed, with `filesKnown`). Later events of a sub-agent replace the earlier one's fields. A client that doesn't know the type skips it |
| `gap` | `{before}` — on a `?follow=1` stream: the cursor predated the log's ring; earlier events were dropped. `{from, to}` (its `seq` is `from`) — in a page: the kept log lacks those events (the disk fell behind; §The kept log) |
| `queue` | `{items:[{id, text, files?, at}], sent?, dropped?, returned?, reason?}` — xbin's, not the agent's (D197): the messages held for the running turn's end after a change (`POST`/`DELETE …/queue`) — the whole list, replacing the last; `text` is a preview (200 characters), `files` the attachments' names. `sent` lists the ids that just went in as a prompt (its user `message.delta` follows); `dropped` counts held messages that went without being sent, with `reason` (the session ended; a prompt refused for good — a `notice` says so too); `returned` lists held messages of the person's workspace agent that were not delivered because the session was switched meanwhile to a mode that acts without asking — the one it reports, or one a client asked for that the agent hasn't answered yet (D250; `reason` says so, and a `notice`; that agent's compact read of its sessions carries them too) — the person's own held messages go in as ever. A client that doesn't know the type skips it |
| `restart` | `{waits?, to?}` — xbin's, not the agent's: the restart that waits for the running turn's end after a change, `{at, tiles?, signin?}`, none when absent; `to`, on the session's last event, the session it was opened again as ([A session opened again](#a-session-opened-again)). A client that doesn't know the type skips it |
| `notice` | `{text, info?, llm?, offered?, signin?, from?}` — a line xbin itself says in the session, not the agent; a client shows it muted, as its own row (the Agent tab does; a client that doesn't know the type skips it). `info: true` marks a line that is information alone — it asks nothing of the person and says nothing went wrong: who serves the session's model calls and why the connector doesn't, the saved sign-in it uses or why one isn't used (by a choice or a rule), a base image that moved, a new home that is encrypted — which a client may let its person hide: the Agent tab's × ("Don't show this again") hides the line by its words for the person, in every later session too (their `dismissed` pref, kind `notices`; [protocol/workspace.md](/docs/protocol/workspace.md) `/prefs`). A line without it — a trust question, a saved sign-in that failed or expired, a refusal, why a session ended, held messages not sent, a home that isn't encrypted, and every line of a log written before the mark — is never hidden. Today: the session's start moved the tile's terminal layer to a new base image, resetting everything outside the workspace files and `$HOME` (base auto-update, D175; the event is the session's first); held messages that were not sent (D197); who serves the session's model calls, when that needs saying (D226): the workspace's LLM connector serves it (`llm: "connector"`, among the session's first events — a client may show it in its header; `offered: true` when the connector is only the CLI's default, which its own or the project's configuration can leave out, as SessionInfo `llmOffered`), it can't have the connector it otherwise would (a session without network or on a non-primary deployment, no model), or the connector refused one of its model calls — the status, the error's code and its message, once per kind while the CLI retries (a CLI often shows nothing of a `429`); what the session signs in with, when the person has a saved sign-in (D230: `signin: {source, id?, name?, why?}`, among the session's first events — "Using your saved sign-in ‹name›", or why it isn't used here), and why a session on a saved sign-in was ended (the sign-in removed or replaced, someone else gaining terminal access to the tile, the account signed out); in a session opened again without its agent's memory, that its conversation goes on from an earlier one, the past session `from` (a client opens it at a press); why a restart that waited for the turn's end didn't happen; and, as a session ends, that the kernel ended one of its processes at the session's memory limit (D306: "This session ran out of memory…" — the agent itself, usually, which is then why it ended) |

### Images a call answered with (D398)

A picture an agent looked at is a content item of the call's event:
`{type:"content", content:{type:"image", data:"<base64>", mimeType}}`, in
order with the other items. Which calls have one is the adapter's:

| agent | an image read's `tool.update` |
|---|---|
| Claude Code | `content`: the image item. Its tool's own answer, `rawOutput`, held the same base64 again: xbind (`sdk/acp`) logs it with that string replaced by `(the bytes in content)`, everything else of `rawOutput` as sent (here and for OpenCode). A picture that is only in `rawOutput` stays there |
| OpenCode | `content`: a text item ("Image read successfully") and the image item; `rawOutput.attachments[].url`, a `data:` URL of it, logged as `data:image/png;base64,(the bytes in content)` |
| Codex | one `tool.call`, already completed (`name: "view_image"`): kind `read`, `content`: a `resource_link` to the file; `locations` and `rawInput.path` name it. **No picture** |
| xbin Agent | `content`: a text item (`Showing <file> (…) — …; the image follows.`), `rawInput.path`. **No picture** |

A call of a Claude sub-agent's carries `parent` as any other; a sub-agent
that is a session of its own (`subagent` events) has its images in its own
log (`GET …/term/sessions/<id>/events`, or its history entry's).

**A client reads them so** (the Agent tab does, `/vendor/chat/media-model.js`;
a native client follows the same rules):

- the tool record has `images`: a list of `{mime, bytes, w, h, data}` in the
  items' order. `data` is the base64; `bytes` its decoded size. `mime`, `w`
  and `h` are read from the **bytes**, never from `mimeType`: PNG, JPEG, GIF
  and WebP are images; anything else — an SVG first of all — is **not**, is
  never drawn, and is counted in `otherImages` (absent: none). `w` and `h`
  are as the picture is shown: a JPEG whose EXIF orientation is 5–8 has them
  swapped; 0 when the header doesn't say;
- a later `content` list with images replaces them; one without keeps the
  ones there were (the rule for text and diffs);
- a `read` that completed without a picture (`images` empty, `otherImages`
  absent) and names a file ending in .png, .jpg, .jpeg, .gif or .webp — the
  first of `locations[0].path`, `rawInput.file_path`, `.path`, `.filePath`,
  `.abs_path`, the record's files — is **a path alone**. A client says so
  ("Only the path was reported, not the picture.") and never presents a file
  it fetched since as what the agent saw. The Agent tab offers "Open the file
  as it is now" where the path lies in the session's tile — a relative path,
  or an absolute one that holds `/<tile>/`, no segment of it empty or
  starting with a dot — and fetches it, when asked, from `GET
  /c/<tile>/<path>` ([core.md](/docs/protocol/core.md)), whose own rule
  decides who may;
- a picture is never put into markdown, and is drawn from a `data:` URL: the
  pages' `img-src` allows `'self' data:`.

**By reference** (D416). With `images=ref` a client gets the events without
the pictures' bytes: on every form of `GET /term/sessions/<id>/events` (a
page, `since=`, `follow=1`) and of `GET /agent/history/<id>/events`, and on
`/ws/events` for its `session` events. The image item is then

```
{type:"content", content:{type:"image", mimeType, ref:"<seq>.<i>", bytes, w, h}}
```

without `data`: `mimeType`, `w` and `h` are what a client would read from the
bytes by the rules above (0 and 0: not known), `bytes` the picture's size, so
its box can be drawn before it is there. An item that is no picture is
`{type:"image", mimeType:"", other:true}`: it counts in `otherImages`, and
there is nothing to fetch. `ref` is taken as it is, never put together: `i`
is the item's place among all of the event's image items. What else is
different in such an event: a run of base64 of more than 16 KiB in `rawInput`
or `rawOutput` is `(<n> bytes not sent)`, `n` its length there. Everything
else is the same, byte for byte, in every event; so are its `seq` and its
place. A `permission.request` is never changed. The log itself keeps the
pictures: another client gets them in `data` as ever, and so does this one
from an xbind before D416, which ignores the parameter. A client reads both
forms.

**Fetching one.** `GET /term/sessions/<id>/image?ref=<ref>` and `GET
/agent/history/<id>/image?ref=<ref>` answer the picture; with `&w=<px>` a copy
of it at most that wide, for a preview. Whoever may read the event through
that session's or that entry's `events` may read its picture there, and nobody
else: an admin following a session gets the pictures of the events the ring
holds, its person those of the kept log too. A session that ended has the same
refs at its history entry.

- A copy is never enlarged. `w` goes up to the next of 64, 128, 256, 512,
  1024 and 2048 (more is 2048). It is a JPEG of quality 70 where every pixel is
  opaque, else a PNG; turned as a photo's EXIF says, without the EXIF; of a
  GIF, its first frame.
- The picture itself is the answer where it is narrow enough and at most
  32 KiB, or lighter than its copy would be.
- Of some none is made: a WebP, a broken file, one of more than 50 million
  pixels, or whose decoding takes more than 144 MiB (a screenshot of an 8K
  screen takes less) or ten seconds. Such a picture is sent as it is up to
  256 KiB; a heavier one is **422** `{error}` with `w`, and still there
  without it.
- **400** a `ref` or a `w` that is none; **404** no such event, or no picture
  there; **410** the event was there and is not kept any more, or not for the
  caller (what a page says with `truncated`). A refusal of the session or the
  entry is what its `events` answer.
- `Content-Type` is what the bytes are, one of the four types; the answer has
  `nosniff` and a `Content-Security-Policy` that loads and runs nothing.
  `Cache-Control: private, no-cache` with an `ETag`: a client that kept it
  asks again and gets a 304, once xbind has judged again that it may.

Two copies are made at a time across xbind (one takes about 50 ms of a
2880 × 1800 screenshot), and the last 24 MiB of them are kept in memory. A
client asks for what is near the view, two or three at a time.

**What they weigh.** A 2 MB screenshot is one event of about 2.8 MB. The
ring (8 MiB) then holds two or three of them, and a session's kept log
(64 MiB) about 23 — its oldest part, words included, goes when it is full.
Without `bytes` a page has no limit on its weight: `limit=200` answers what
the ring holds, or up to about 16 MiB (and what one card spans) read back
from the kept log. By reference a picture is some 130 bytes of its page, and a
copy of a 1.4 MB screenshot 10 KB at 256 px, 35 KB at 512 and 110 KB at 1024.

The live log is in memory; an `exited` or `error` status is final and the
session leaves the directory (`term` event `close`). Its transcript does not
die with it: when a session ends — or the daemon stops — the log and a little
metadata are written to `data/agent-history/` (per user × tile, the newest 20
per tile — on a partitioned tile per person's partition × tile, deleted by a
partition mode switch; a session that never took a prompt is not kept), and
the whole log, kept there as the session went, stays beside it (`<id>.events/`,
§The kept log: its pages read from it). `GET
/agent/history` lists them and `GET /agent/history/<id>/events` serves one in
this same shape, read-only; where the agent advertised `loadSession`, `POST
/term/sessions {resume:<id>}` reopens it (the agent replays the earlier turns
as events, then continues) and the continuation supersedes the entry. The
agent reopens it from its own copy of the conversation, kept in the home the
session ran on, never from xbind's transcript: where that home is not the one
a session gets now, the entry says so (`resumeGone`) and the resume is
refused with it; where xbind can't tell and the agent's `session/load` fails,
the session ends in `error` saying the agent couldn't reopen the
conversation — start a new one (D271).
