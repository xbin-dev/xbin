# Coding-agent sign-ins

A coding agent (Claude Code, Codex, Gemini CLI, OpenCode) needs someone's
account to call its model. There are three ways a session gets one:

1. **the workspace's LLM connector** ([llm.md](/docs/llm.md)) — no
   sign-in at all, for the coding agents that can be pointed at it;
2. **a sign-in you saved with xbind** (D230, this page) — made once, kept
   sealed, used for your sessions on every tile where that is safe;
3. **the tile's own login** — the CLI's own sign-in in a terminal (`claude
   auth login`, `codex login --device-auth`), which lives in your `$HOME`
   ([protocol/agents.md](/docs/protocol/agents.md)).

xbin Agent (D342) takes the first way only: it runs on the workspace's
LLM connector and has no sign-in of any kind — nothing to save, guide or
paste for it, and no Sign-ins row.

The wire is [protocol/signins.md](/docs/protocol/signins.md).

## What a saved sign-in is

A credential the coding agent takes from its environment:

| Coding agent | Guided sign-in | Or paste |
|---|---|---|
| Claude Code | `claude setup-token`: a token good for a year, for model requests only | an `sk-ant-oat…` token, or an Anthropic API key |
| Codex | — (its ChatGPT sign-in stays in your home: [below](#codex-sign-in-with-chatgpt)) | an OpenAI API key, or a ChatGPT workspace access token (`at-…`) |
| Gemini CLI | — | a Gemini API key |
| OpenCode | — | a provider's key (Anthropic, OpenRouter, OpenAI, Google, Groq, xAI) |

Only Claude Code has a sign-in that prints a credential which can be
kept. The other CLIs' subscription sign-ins keep a refresh token in a
file; a copy of such a file signs the original out the first time either
refreshes, so xbind never copies one. Their subscription login stays the
tile's own.

Each person keeps their own: named, up to 8 per coding agent, one of them
the default.

## Making one

**The guided sign-in.** xbind runs the CLI's own sign-in for you — not in
your tile, but in a throwaway sandbox of its own: the base image, no tile
directory, no home, an empty `HOME`, internet egress only. You get a link;
you sign in on the vendor's page in your own browser and bring back the
code it shows; xbind types it into the CLI and keeps the token the CLI
prints. The token goes from xbind's reader into the store. It is never
sent to your browser, never logged, and nobody can enter the sandbox it
was printed in.

**Pasting.** A key or token you already have, pasted once. xbind checks
its shape only (one line, no spaces or quotes) — it calls no vendor — so a
wrong key shows the first time a session uses it.

## Where it is kept

`data/signins/` under the workspace, one file per person, outside every
sandbox's view. The metadata (name, coding agent, kind, the times) is
readable while the vault is sealed; the secrets are sealed under the
workspace vault, each person's under a key of their own.

| The vault is | Then |
|---|---|
| open | sign-ins are used and saved |
| sealed | none can be used or saved until an admin unseals; the list still reads and Remove still works |
| not set up | saving is refused: a sign-in is never kept in the clear |
| plaintext (`--insecure-vault`, `--no-auth`) | kept in the clear like every secret of such a workspace |

**Nothing reads a secret back.** No route, event or log line carries one
or a part of one — there is no "show" and no "last four". You can rename
a sign-in, make it the default, replace it or remove it.

The store needs sandboxes (`xbind --isolate`): without them every terminal
runs as xbind's own user and could read a coding agent's environment. A
development workspace (`--dev`) is excepted, and the list says so. Saved
sign-ins are a signed-in person's: a workspace run with `--no-auth` has no
people, and so none.

## Which sessions use it

When you start a coding agent on a tile — in the Agent tab, or through
your workspace agent — xbind looks up your default sign-in for that coding
agent (or the one the start names) and, where the rule below allows, puts
it into the session:

- into the **coding agent's process alone**. The credential rides the one
  frame that starts the agent, to the agent host inside the session's
  sandbox, which sets it on the agent it spawns. The sandbox's own
  environment, the agent host and a terminal you open on the tile never
  hold it.
- **Codex** takes a key only through its own sign-in call and then writes
  it to `auth.json`. The agent host gives that session a `CODEX_HOME` of
  its own — a directory in the sandbox's `/tmp`, which no other session
  mounts and which dies with the sandbox, holding links to everything in
  your `~/.codex` but `auth.json` — so the key file is never in your shared
  home. If Codex is already signed in on its own in that home, its login
  stays in force and the saved key is left out. A **ChatGPT workspace
  access token** (`at-…`) goes the same private way, but through Codex's
  own `codex login --with-access-token`, which the agent host runs in that
  directory with the token on its stdin before Codex starts: the token is
  in no environment variable and no argument of the agent's. Such tokens
  are for ChatGPT Business and Enterprise: a member makes one on the
  workspace admin console's Access tokens page, once the workspace's owner
  allows them, and it lasts as long as the owner's policy says (a Plus or
  Pro account signs in with ChatGPT instead). The login checks the token
  with OpenAI as the session starts, so a session without the network
  starts without it (the host notes why in the session's log).

**What a session runs on, in order**:

1. the start's own choice (`signin`: one of yours, or `"none"`);
2. your saved default for the coding agent — by default, and on a tile
   that isn't only yours once you trust it (the rule below);
3. the coding agent's own login in the session's `$HOME` — the tile's own
   login;
4. the workspace's LLM connector, where it can serve.

Where a rule gives the connector alone (the workspace's `connector-only`,
an org's model rule), or you chose the connector, no sign-in goes in. The
session says which it is — "Using your saved sign-in Personal", or why
not — in its first lines and in the Agent tab's header.

### The rule: used by default, and "I trust this tile's source"

*(This rule replaced a stricter one on 2026-11-17 — "only where nobody
else can change the tile's code". The workspace's owner accepted the risk
model below; what it exposes is listed under "Who can read it".)*

Every session is a sandbox of its own, so nobody else can read what your
coding agent holds. But **code in a tile runs with your sign-in while
your coding agent works there**: the project settings a coding agent
loads (hooks, MCP servers), a Makefile or a script it is asked to run.
Whoever put that code there could read the sign-in and use your account
with the coding agent's vendor.

So xbind decides, itself, at every start:

1. **It is your own session**: opened by your signed-in browser, app or
   device. Never by an admin viewing as you, a tile's own credentials (a
   frame, a backend, a terminal's token), or the root token. A session
   **your workspace agent** starts has a sign-in only by your approval of
   that start (below).
2. **Sandboxes are on**, the workspace's switch is on, the connector
   isn't the only one allowed to serve, and you didn't choose it.
3. **The default is on.** On a tile whose source is only your own — you
   own it, and nobody else who isn't a workspace admin can change it —
   your default sign-in for the coding agent is used. Nothing is asked.
4. **Anywhere else xbin asks first, once per tile: "I trust this tile's
   source".** A tile's source is not only your own when either holds —
   they are two separate conditions:
   - **it is owned by someone else**: another person, an org, or the
     workspace (a tile belongs to whoever created it until it is handed
     on). A workspace-owned tile is not someone else's **for a workspace
     admin**: every admin can change every tile anyway — theirs too. (An
     org's tile always asks, whatever you are in the org.)
   - **someone else who isn't a workspace admin can change its code**:
     write level or more, by an entry of their own, a pattern, or an org
     the tile is shared with — on a partitioned tile too (a partition
     keeps people's data apart; the tile's directory is the same code in
     every partition). **A tile inside another tile's directory** can be
     changed by whoever can write the tile above it — the card names them
     too ("bob (through apps/crm) can change it").

   - **someone else could change its code before, and can't now** — a
     past owner (a person, an org), or a person who had write level and
     lost it. What they left in the tile is still there. xbind keeps, per
     tile, who it has seen able to change the code; such a tile asks each
     person once, and the card names them ("bob could change this tile's
     code until 2026-11-18; trusting it means you trust what is in it").
     A tile you made and never shared has no such record and asks nothing.
     For a workspace admin a workspace-owned tile stays "theirs" only
     while no non-admin has been able to change it since the record
     began. **A workspace admin who stops being one** (demoted, disabled,
     deleted) could change every tile: every tile asks each person once
     after it, naming them ("zed (was a workspace admin)"); an answer you
     gave before that day does not cover them. A tile whose directory was
     re-made or restored keeps the record of the tile at its path. A
     record that is full says "and others" — it still asks. A workspace
     with one account records nothing. **What xbind can't know:** who could change a tile before it
     kept this record (it starts with the xbind that has this rule), and
     changes made to the workspace's files while xbind was not running.

   The tile is the registered tile the session's directory lies in: a
   session opened in `apps/crm/src` is judged on `apps/crm`. Until you
   answer, the session starts **without** your sign-in and says why —
   "Your saved sign-in Personal isn't used here: apps/crm isn't only
   yours — it belongs to bob, and carol can change it — and you haven't
   said you trust its source" — and runs on the tile's own login or the
   connector.

**The card.** In the tile's Agent tab: whose tile it is and who can
change it — by **account id**, the display name beside it (a display name
is its bearer's to set; the id is what xbind checks) — two sentences —
"Trusting means your sign-in is used here and this tile's code can read
and change your home. People who can change this tile could read it and
use your Claude Code account." — trusting is those two things, and
nothing in the tile's fresh home is ever copied into your home
([below](#your-home-on-a-tile-that-isnt-only-yours)) — and two
choices of equal weight: **Trust this tile — use my sign-in**, or **Start
without my sign-in** (it says what the agent then runs on). Neither is pre-selected; "Trust this tile" answers only your own
click, a moment after it appears, never Enter. With more than three people
able to change the tile the card lists three and offers **Show all**: you
see every one of them before the button can be used. A page can open the
card (`xbin:agent-open-signin`); nothing but you answers it — not an
admin, the tile's owner, your workspace agent, or a page's message.

**You answer what you were shown.** The card's question carries a token
of what it shows — the tile, its owner, everyone who can change it. If
any of that changed while the card was open, your click is refused: the
card draws the question as it stands, says so, and its button waits
again.

**What your trust covers — and when it ends.** That tile — the tile
itself, at that path — as it stood: its owner, and the people who could
change it. It is **void from the moment any of that changes**: someone
new can change the tile, it has another owner, it moved, or a tile was
made again at its path. xbind sees the change when it happens — with no
session of yours running — ends the session that ran on your sign-in,
and asks again the next time. A void answer **stays void**: if someone
gained write and lost it again, or the owner changed and changed back,
you are still asked — they may have left something behind. (Someone who
can *no longer* change the tile is simply dropped from what you trusted;
their coming back is someone new.) An answer is also for
**what trusting meant when you gave it**: one given before trusting a tile also
decided your home there (below) is void, and xbin asks again with the
words as they are now. Your trusted tiles are listed with
your sign-ins ("Tiles you trust"), and **Stop trusting** ends your
sessions there that run on a saved sign-in.

**Your workspace agent never gets your sign-in by itself.** It directs a
session it starts — it writes the session's prompts and reads what the
session prints — so what it tells the coding agent could expose a sign-in
that session holds. **Approving the start is accepting that it uses your
sign-in** (D268): your own click on that start, in xbin's chrome, each
time.

- A start your **"start without asking"** preference lets through
  **never has your sign-in**, on any tile — your own included: nobody
  accepted anything. There is no setting that changes this.
- A start **you approve** that would run on your saved sign-in — where a
  session you opened yourself on that tile would (below) — says so on
  xbin's own sheet, as a red warning and no tick: **YOUR SIGN-IN** "This
  session runs on your Claude Code sign-in." with the sign-in's name from
  your own list as a chip of its own, and "Your workspace agent directs it
  and reads what it prints, so what it tells the coding agent could expose
  your sign-in." Its **Start** is the ordinary Start, and it puts that
  sign-in, and no other, into that one session. The next start asks
  again. The approval names the sign-in the sheet showed: if another is
  offered by the time you click (you saved a new default, the old one was
  removed), nothing is decided and the sheet shows it as it is now.
- **Start without my sign-in** — one quiet control under the warning, on
  the sheet (and on a plan's start line, below) — starts it without: the sheet then says what it runs on
  instead ("Starts without your sign-in. Runs on the workspace's model."),
  **Use my sign-in** takes it back, and Start waits a moment again either
  way. Where the coding agent would then start signed out, the sheet says
  so above its buttons and Start is **Start signed out — it will wait for
  you to sign in**.
- Its row in the dock's **Waiting for you** offers **Start** like any
  other start, with the same warning and the sign-in's name on the row;
  starting without it is the sheet's (Review…).
- **Several at once**: such a start is selected like any other row
  (its box, **Select all that can be allowed**, a conversation's **Select
  these**). The selection bar then carries the warning itself, before its
  Allow — **YOUR SIGN-IN** "3 of these run on your sign-in", each sign-in's
  name as a chip, and the risk — and **Allow selected** is the acceptance
  for each of them: each start is decided with its own row's approval,
  naming the sign-in its row showed. The bar's buttons wait a moment again
  whenever the selection or the warning changes, and never answer Enter.
- **When it would go in** is decided as for your own session there: the
  rule above (your session, sandboxes, the switch, a tile whose source is
  only yours or that you trust, a sign-in that is neither refused nor
  expired) and who serves the coding agent — where the workspace's rule
  (connector-first, connector-only, an org's private-models rule) or your
  own choice gives it the workspace's model, a session of yours there runs
  on no saved sign-in, and neither does the start: its sheet names none,
  and runs on the model. Under the default rule (your own sign-in first) a
  session of yours there carries your saved sign-in, and so does the
  start you approve. Where the CLI is also signed in on its own in the
  home it mounts (Codex's `auth.json`), the session runs on that login, as
  yours would, and says so.
- A saved sign-in its coding agent **refused** or that **expired** is not
  named: the start shows what it runs on without it — and, where that is
  signed out, the sign-in card in place.
- On a tile that isn't only yours the **trust line** sits under the
  warning — "I trust this tile's source", unticked, and only tickable once
  everyone who can change the tile has been shown. Trust is a separate,
  lasting answer about the tile: Start alone never implies it, so a start
  approved without the trust line ticked runs without your sign-in, and
  its row in Waiting for you is Deny and Review….
- A start that would start signed out with nothing saved shows the
  sign-in card on the sheet; once you saved one there, the sheet names it
  as above. Changing the coding agent looks again.
- **A Try again** of a start that failed (D250) is decided like an
  approval: its sheet names the sign-in, and Try again uses it unless you
  choose to start without it. **A follow-up** to a session your agent
  started (continuing it, D251) carries what that session carries — its
  sign-in a chip, nothing new accepted.
- **A plan's start line** that names your sign-in says so on the line,
  with the same warning, no tick of its own, and starts ticked like any
  line without a warning: **Apply** is the acceptance, for every such line
  you leave ticked — the footer says it once more beside Apply ("3 of the
  ticked lines run on your sign-in"), and Apply waits a moment again
  whenever that count changes. Each line has the same quiet control to
  start it without; the line then says what it runs on instead. A line
  that asks you to trust its tile's source keeps its trust tick and starts
  unticked. The apply names the sign-in each line showed: if a line names
  another by then, or the one it names was removed, expired or refused
  since, nothing is applied and the review says why. A start on a tile the
  same plan creates as your own names it like any other.
- An approval from a page or an app made before this (v0.3.87 and
  earlier) means what it meant: its sign-in went in only where its line
  was ticked — a plan's apply only on the lines it named. A start filed before an xbind took this rule keeps its line
  to tick on the sheet.
- **A session your agent started, on its own sign-in card** (D267): a
  session that came up signed out shows the card in the tile's Agent
  tab, which says "Your workspace agent started this session and reads
  what it prints" (and that a brief it couldn't take signed out is sent
  once it is signed in) and offers **Use my ‹label› sign-in in this session**
  (or, with none saved, **Sign in and use it in this session**) — your
  click, a moment after it shows, never Enter. That act is the
  acceptance, for that session: the session restarts on that sign-in,
  judged by the rule above (on a tile that isn't only yours the trust card
  asks first), and a later restart keeps it. Nobody but you can do it —
  not your agent, a session's or a tile's token, an admin viewing as you,
  the root token — and what your agent reads of the session still names
  no sign-in.

Your agent is told only that a saved sign-in exists — never its name, in
`start-defaults`, in the providers list or in what it reads of a session
it started. **What remains when you approve one on it**: your agent can
steer that session — ask it to print its environment, to write the
sign-in to a file in the tile — and masking what the session prints is
best-effort (a file written in the tile is not masked at all). Approve a
start on your sign-in when you have read its brief.

### Sub-agents of xbin Agent

xbin Agent can start other coding agents as sub-agents — sessions of
their own on the same tile, for you (D345,
[agent-tools.md](/docs/agent-tools.md#sub-agents-agent_spawn-agent_message-agent_status-agent_cancel)).
A sub-agent is opened by the session that starts it, not by you, so the
rule above would never give it your sign-in. It carries your saved
sign-in **only when all of these hold**:

1. you switched sub-agents on and chose **My sign-in** for that coding
   agent (Settings → You → Coding agents:
   [harnesses.md](/docs/harnesses.md#sub-agents)), and you have a saved
   sign-in for it that would sign it in (not refused, not expired);
2. the xbin Agent session that starts it was **opened by you yourself** —
   your own signed-in browser, app or device. Never one your workspace
   agent started, a scheduled run, an admin viewing as you, a terminal's
   `bx agent run`, the root token;
3. **the rule above would let that same sign-in into a session of that
   coding agent you opened yourself on that tile right now**: sandboxes
   on, the workspace's switch on, the connector neither forced nor your
   choice for it, the tile's source only yours or trusted by you.

Your switch is your standing acceptance for your own sessions'
sub-agents. It never extends to a start by your workspace agent or a
schedule: those keep their own rules (D268). Otherwise the sub-agent runs
on the workspace's models where they can serve its coding agent, or it
doesn't start, and xbin Agent is told why in one sentence. xbin Agent is
told what a sub-agent runs on ("the person's own sign-in", "the
workspace's models") and why your sign-in isn't used — never which
sign-in.

A sub-agent that carries your sign-in is an ordinary session on it: yours
alone, masked as above, and ended when the basis changes — the table
below, and also when you switch sub-agents off or choose Workspace models
for its coding agent.

**What it prints comes back.** A sub-agent's answer goes to xbin Agent,
whose model runs on the workspace's connector. Before an answer or an
error is handed over, xbind replaces the exact value of the sub-agent's
credential with `[saved sign-in]` — on top of the masking of every
transcript. That is **a guard against accidents** (a tool that printed
its environment), not a boundary: like your workspace agent with a start
you approved on your sign-in, xbin Agent directs its sub-agent and reads
what it says, and a sub-agent asked to can hand the credential over in a
form xbind doesn't recognise. Choose My sign-in for the coding agents
whose sub-agents you trust with it.

Workspace admins are not counted among the people who "can change" a
tile: an admin can change any tile, its grants and the workspace itself.
A tile an admin *owns* is another person's tile like any other. What an
admin cannot do is listed under "Who can read it" below.

A session that carries a saved sign-in is **yours alone**: no one else —
admins included — can prompt it, answer its questions or read its
transcript, as on a partitioned tile; nor its transcript in your history
once it ended (an admin viewing as you sees the entry, not what was said:
403). An admin can still end it.

A restart keeps what the session was started with and never adds to it:
one started without a saved sign-in stays without, one your agent started
keeps exactly what your approval put in — or nothing. (After you trust a tile, the Agent tab
restarts your own session there — one you opened on your default — and
that restart uses it.) The one exception is your own act for that
session: on its sign-in card, or by switching it (below) — the restart
names the sign-in you chose or just saved there, and puts in that one —
not your default in its place (D267, D361).

### Switching an open session (D361)

You can move a running session to another sign-in without touching your
default or your other sessions: a second saved sign-in of the same coding
agent (a personal and a company subscription), the coding agent's own
login in the home the session mounts, or the workspace's models. The
session restarts in place — the same tab, name, tile, settings and home —
and its conversation resumes where the coding agent can reopen it: Claude
Code and Codex keep their conversations in your home whatever account
they run on. Where it can't, you are told before you switch: it starts a
new conversation, and this one stays in Recent sessions. The session
then says, in one quiet line, what it runs on now ("Now signed in with
Work."), and the header's plan and usage follow the new sign-in.

- Only you switch it — in your own signed-in session, app or device; not
  an admin, view-as, a tile's or a session's token, the root token, or
  your workspace agent. A session your workspace agent started can be
  switched by you alone: that is your choice for that session, as on its
  card, and its row still names no sign-in to the agent.
- The rule above still decides: a refused or expired sign-in is shown as
  such and can't be chosen; on a tile that isn't only yours a saved
  sign-in waits for "I trust this tile's source" (choosing it asks that
  first); where the workspace runs a coding agent on its connector only,
  nothing else is offered. Codex signed in on its own in the home starts
  on that login, before any saved key: sign out of it first.
- The old sign-in leaves with the old session: its coding agent's process
  and sandbox end (a key Codex wrote went with that sandbox), and what the
  old session printed stays masked in the new one.
- Every switch is in xbind's audit log: who, which session, from what to
  what — ids and names, never a secret.

**Coming from the stricter rule.** Sessions that were refused a sign-in
because someone else could change the tile get the question instead: the
next time you open the Agent tab there, the card asks. Nothing is trusted
for you. A session your workspace agent starts, which used your sign-in
when you approved the start, then used it only when you ticked its line;
since D268 approving the start is accepting it again, the sheet saying so. Your own tiles that nobody else can change keep working as they
did; tiles owned by an org, the workspace or another person — where the
old rule used your sign-in if nobody else could change them — now ask
once.

### When it stops being used

| What happens | Then |
|---|---|
| You remove the sign-in, or replace its secret | later starts don't have it; the sessions running on it are **ended** (they hold a copy), with a line saying why. The credential stays valid at its vendor until it expires or you revoke it there. |
| An admin revokes it | the same, and your list says who |
| Someone **new** becomes able to change the tile, the tile gets another owner, moves, or is made again at its path | your trust is void from that moment — for good, also if it is undone: the session running there on your sign-in is ended, and xbin asks again |
| You are a workspace admin working on a workspace-owned tile, and stop being an admin | the tile is no longer yours to change as an admin: the session on your sign-in is ended, and xbin asks |
| You stop trusting a tile | your sessions there on a saved sign-in are ended |
| You switch sub-agents off, or choose Workspace models for a coding agent's sub-agents | its sub-agents running on your sign-in are ended |
| An admin switches saved sign-ins off, or switches trusting off (or the host does) | the sessions running on one are ended — with trusting off, the ones on tiles that aren't only yours |
| An admin sets your password, mints you a sign-in link, or binds an SSO email to you | **all your saved sign-ins and your trusted tiles are removed**: otherwise resetting your account would be a way to run sessions on them. Your list says so; sign in again. |
| Your account is disabled, or signed out everywhere | no sign-in is used; sessions running on one are ended |
| Your account is deleted | your sign-ins and their use log are deleted at once; an account made later under the same id reads none of it |
| The vault is sealed | none can be used; sessions start without and say so |
| It expires (a setup-token: a year) | it is not used, and the list says so |

### Who can read it

| | |
|---|---|
| **On your own tile that nobody else can change** (the default) | **only code you put there** — and code an admin put there. A tile you made from a template or imported can carry a hook: that code is yours to have read. |
| **On a workspace-owned tile, as a workspace admin** (no trust asked while no non-admin can change it) | code any workspace admin put there: admins can change every tile, yours included. |
| **On a tile you trusted** | **the people the card listed**: its owner (a person, the members of the org who can change it, the workspace's admins) and everyone else who could change it then. Any of them can leave a file in the tile that runs in your session, reads your sign-in and uses your account with the coding agent's vendor. Someone who gains that ability later is not covered: your trust is void from then on — also if they lose it again — and xbin ends the session and asks again. |
| On a tile that isn't only yours and that you haven't trusted | no: it is not put into a session there |
| A tile's own code (backend, frame) | no: `data/` is in no sandbox, the routes refuse tile credentials — it reaches a sign-in only by running inside your coding-agent session, as above |
| **Code that runs in your own session** | **yes**: the coding agent, its tools, the project's hooks and scripts share its environment. The same was always true of a login in `$HOME`, which is the broader credential. |
| **The coding agent's model** | **yes**: it can run a command that prints the credential and read the answer. It is the credential's own vendor unless you pointed the agent elsewhere. |
| **xbin Agent's model, for its sub-agents** | never by itself: a sub-agent carries your sign-in only by your own switch and choice, in a session you opened yourself ([above](#sub-agents-of-xbin-agent)) — and then **it can**: it directs that sub-agent and reads its answers. The scrub of the credential's exact value and the masking lower the chance; they don't prevent a sub-agent that is asked to from handing it over in a form xbind doesn't recognise. |
| **Your workspace agent's model** | never by itself: a session it starts has your sign-in only where you approved that start on it (the sheet's warning, D268; never a start without asking) — and then **it can**: it prompts that session and reads its results. Masking (next row) lowers the chance; it does not prevent a session that is asked to from handing the credential over in a form xbind doesn't recognise. |
| What xbind keeps of a session (events to pages, history, your agent's `tile_agent_result`, logs, backups of them) | masked, **not guaranteed**: xbind replaces the credential with `[saved sign-in]` on the joined text of each stream — as it is, with anything between its characters (spaces, newlines), as base64, hex or `%XX` — and masks anything shaped like a harness credential (`sk-…`, `AIza…`). That catches a tool that printed its environment. It cannot catch every encoding, and it is not a boundary: treat a session that holds your sign-in as able to disclose it. |
| **The coding agent's own files in your home** | **not masked**: Claude Code and Codex keep their own transcripts (`~/.claude/projects/`, `~/.codex/sessions/`) — xbind needs them there to resume a conversation. If a tool printed the credential, it is in those files, where your sessions on your own tiles and the tiles you trust can read it (a tile you haven't trusted has a fresh home and sees none of it). If that happened: remove the sign-in here, revoke it at its vendor, and delete that transcript. |
| **Your home, shared by your own and your trusted tiles** | **closed** on a tile that isn't only yours and that you haven't trusted: your sessions there have a *fresh* home of their own, nothing of your real home in it, neither read nor written ([your home on a tile that isn't only yours](#your-home-on-a-tile-that-isnt-only-yours)). So code there can't read a `claude auth login` kept in `$HOME`, an SSH key, a `~/.netrc` or the transcripts of the row above, nor leave a `~/.claude/settings.json` hook, a `~/.gitconfig` setting or a `~/.bashrc` line that runs later on your own tiles. On a tile you trust it can do both. |
| A workspace admin | not through xbind: no route reads it, they can't drive your session, and a reset of your account removes the sign-ins. An admin can change a tile's programs or code before you start a session there. |
| Whoever runs the machine | yes (xbind's memory; the files, in the plaintext vault mode) |

Every use is logged for you (`GET /agent/signins/uses`: when, which
sign-in, which tile and session, whether you or your agent started it) and
in xbind's audit log — never the secret.

## Your home on a tile that isn't only yours

You have one home directory for all your tiles (`~`: your git identity,
SSH keys, dotfiles, your coding agents' settings and logins). On your own
tiles, and on tiles you trust, every terminal and coding-agent session
you run mounts it, read-write.

**On a tile that isn't only yours — and that you haven't trusted — your
sessions get a fresh home: a home that exists only for you on that tile.**
The rule is the trust rule above, the same answer: the tile is owned by
someone else (another person, an org, the workspace unless you administer
it), or someone else who isn't an admin can change its code — or could
before — and you have not said you trust it. Where an admin or the host
has switched trusting off, an answer you gave is not usable: the fresh
home.

- **Nothing of your home is visible there** — not read, not written: not
  your git identity, SSH keys, `~/.netrc`, `~/.config/gh`, `~/.aws`, a
  coding agent's login or transcripts. Not by `~`, not by the workspace's
  path of your home, not by a mount.
- It starts with the shell skeleton a new home gets (`.bashrc`,
  `.bash_profile`, `.zshrc`) and nothing else. **What you set up there
  stays there**, from session to session — a git identity, a deploy key, a
  coding agent's own login, a shell history — on that tile only: never
  your real home, your other tiles, another person, or the tile's backend.
- The session says which it has: its window's status bar and its row show
  **home: yours** or **home: fresh here**.

**xbin asks first.** Before your first session on such a tile, the tile's
window asks which home you want there. It shows what the tile is — its
name and path, who owns it, who else can change its code, who could
before — each its own line, and two choices:

- **Use a fresh home here** — "Nothing from your home is visible to this
  tile. What you set up here stays here." The default.
- **Trust this tile** — "Trusting means this tile's code can read and
  change your home — your git identity, SSH keys, logins — and xbin uses
  your saved sign-in here. People who can change this tile could read
  them." It answers a moment after it appears, to your own click — not
  Enter, not a script — and only once you have seen everyone who can
  change the tile.

**Cancel** starts nothing. Your answer is remembered for you and that
tile, and the **home chip** in the status bar changes it — its dialog
shows the same rows (the tile, its owner, who can change its code), one
line on what this session sees, and **Trust this tile** (the same
warning, on that button alone), or, on a tile you trust, **Use a fresh
home here** — which ends your sessions there that have your real home.
If the tile changes between the question and the start (someone new can
change it, your answer was forgotten), xbin doesn't start the session:
the window asks again, then starts it. Your workspace agent's starts
carry the same choice as a line of their approval, the fresh home
preselected (the iOS app shows which home as a fact; the choice is on
the web). A trust you gave before this change still holds.

A client that can't ask — an older page, the iOS app, `bx` from a
terminal, a script — starts the session on the fresh home and says so in
its first lines, with how to choose. It is never refused for not asking.

- **If you are a workspace admin** (or work with the root token): a
  session on a fresh home is
  **confined like a member's until you trust that tile** — it sees the workspace read-only through
  the tiles you may read, can't mount or open new namespaces, has a
  member's resource limits, and is not given the host's network: asked
  for it, the session runs on the tile owner's network, or offline, and
  its first lines and the home dialog say which. An admin's sandbox can
  mount: with it, the tile's code could mount its way around the fresh
  home to your real home, or to your own tiles' code. Trusting the tile
  gives new sessions there the admin's sandbox, the host's network if you
  ask for it, and your real home. (A **member's** session on a fresh
  home keeps the network it would have there anyway — the one the tile's
  org gives its members; the fresh home changes no member's network.)
  **What the tile's code still has in an admin's confined session**: it
  reads every tile's source (an admin may read them all; read-only), the
  workspace's whole `xbin.json` (not a member's redacted one), a GPU if
  you asked for one, the model key of the workspace's connector, and the
  session's API token — the tile's, acting with your access. Don't open a
  session on a tile you would not let read the workspace.

- **Signing in on such a tile** — in its terminal, or with a coding
  agent's own sign-in — stores the login in that tile's fresh home,
  where the tile's code can read it. The Agent tab's sign-in offer says
  so before you start; a sign-in you save with xbin is kept in the vault
  instead.
- **Past sessions**: a session's own token (`bx agent history` in a
  terminal, a coding agent's tools) lists, reads and resumes only the
  past sessions that ran on the same kind of home as itself. One on a
  tile's fresh home never sees the transcript of a session that had your
  real home (nor one from before homes were recorded). Signed in
  yourself, you see all of yours.

Why: code in a tile runs in your sessions there — a project hook, a build
script, a Makefile. With your real home mounted it could read the
credentials tools keep there (`~/.claude/.credentials.json`,
`~/.codex/auth.json`, `~/.ssh`, `~/.netrc`, `~/.config/gh`, `~/.aws`) and
leave a file that runs *later*, on your own tile, where your saved
sign-in is: `~/.claude/settings.json` hooks, `~/.gitconfig`
(`core.fsmonitor`, `core.hooksPath`, an alias), `~/.bashrc`, `~/.npmrc`,
`~/.local/bin`, `~/.ssh/config`.

**Trusting the tile** means two things: your saved sign-in is used there,
and that tile's code can read and change your home. New sessions on the
tile then have your real home. Nothing in the tile's fresh home is copied
into your home, nor the other way — and the fresh home is kept, unused,
until you forget it. Sessions already open stay on their fresh home (a
restart keeps it: your coding agent's own session files are there); start
a new one for your real home. If your trust stops holding — you take it
back, someone new can change the tile, it gets another owner, an admin
switches trusting off — the sessions that had your real home there are
ended; you are asked again before the next one (taking it back yourself
answers "a fresh home here").

**Forget this tile's home** (the chip's dialog, and the list under
*Coding-agent sign-ins*, which shows each fresh home and its size) ends
your sessions on it and then deletes it; while one of them is still
starting, forget waits for it, and if it doesn't come up in time nothing
is removed and you are told to try again.

**When your home is encrypted** ([isolation.md](isolation.md#your-home-and-what-the-host-sees))
a tile's fresh home is kept inside your encrypted home's volume, and the
list marks it *encrypted*. Everything above is the same, with two
differences: while the vault is sealed a session on such a tile is
refused, and so is *forget* (nothing is removed; the list shows the size
as last measured, with when). When your unencrypted home is replaced by a
new encrypted one (D262), your tiles' fresh homes are not carried over
either. They stay where they were, unencrypted, listed as *Kept
unencrypted* — never used again — until you forget them; your next
session on such a tile gets a new fresh home inside your encrypted home,
and says so once.

**xbind never removes a fresh home on its own** — only *forget* does:

- a tile that is **moved or renamed** keeps its people's homes (a home is
  its tile's by the tile's identity, not its path);
- a tile that is **deleted**, or made again at its path — which is also
  what a workspace **restored from a backup** looks like: every tile gets
  another identity — leaves its homes in your list as "its tile is gone —
  kept until you forget it". They are never shown to a session again; your sessions
  on the new tile start a new one, and your answers are asked again;
- when an **account is deleted**, its homes are kept. Workspace admins
  see them under *Coding-agent sign-ins → Kept from deleted accounts*,
  with their sizes, and forget them there.

**From v0.3.82 to v0.3.85** such a session read your home and kept what
it changed in a copy-on-write layer for the tile — including copies of
files of your real home it changed there (keys, logins, history). That
copy is **kept exactly as it was and never used**: the tile's fresh home
is a new one beside it. Your homes list shows it as "Kept from before:
this tile's copy of your home from an earlier version — it may hold
copies of files from your real home that were changed here (keys,
logins, history)", with its size and its own **Forget**. There is no way
to bring it into the fresh home: copy what you need by hand (see the
[migration note](changes/2026-11-27-fresh-home-on-untrusted-tiles.md)).
**A tile's code could read those copied files under v0.3.82–85 — rotate
the keys and tokens you used in a session on a tile you did not trust.**

Your real home is never touched by any of this.

What to know:

- A session someone else could type into never has your real home: an
  admin can't attach to, or drive, your session when it has your own home
  (they can end it). A session opened by a terminal's own token (`bx
  agent` in a terminal) has your real home
  **only when that terminal has it** — otherwise that tile's fresh home.
- **The root token** has its own home (`homes/owner`). On a tile that
  isn't the workspace's — a person's, an org's, one someone else could
  change — its sessions are on a fresh home, confined, like an admin's;
  and like a person it is **asked**, and its own answer (kept for the
  token, listed, revocable, void when the tile changes) gives its new
  sessions there the real home. It never has a saved sign-in. `bx agent`
  in the root token's terminal is the root token's too.
- If the fresh home can't be prepared, the session **fails** and says
  why. Your real home is never opened in its place.
- A session that was starting while your trust stopped holding — or while
  you forgot its home — is judged again the moment it is listed, and
  ended with the reason.
- **Without sandboxes** (`xbind` without `--isolate`, the development
  mode) there is nothing to mount: every session is a process of xbind's
  own user with your real home, and nothing here protects it. The row
  says `home: yours` with a note that the workspace has no sandboxes.

Admins: fresh homes live in `data/home-copies/<person>/<tile>/` (in a
backup of `data/`), are mounted in no sandbox but as their person's `~` on
their tile, are seeded and removed by confined runs, and are **never
removed by xbind**: not when a tile is deleted, moved or made again, not
when an account is deleted — only by *forget* (the person's, or an
admin's for an account that no longer exists: `DELETE
/agent/signins/homes/<id>?of=<user>`). Homes have no quota in xbind; the
list shows each one's size. The record of who could change each tile's
code is `data/signins/tiles.json` (written the first time a tile has, or
had, a second party; a one-person workspace has none).

## Where you meet it

One element, `<bx-agent-signin>`, in xbin's own chrome:

- **The Agent tab.** A coding agent that says it is signed out shows the
  card. Where you have a saved sign-in for it that would serve — not
  expired, not refused — the card offers **that one first**: **Use my
  ‹label› sign-in in this session**, and **Sign in again instead** beside
  it, so a sign-in is never minted next to one you have. Otherwise **Sign
  in** runs the guided sign-in (a link, a code, Finish — the
  code field has the focus, Enter finishes, Escape cancels), **Paste a key
  instead**, and **Sign in on this tile only** — the CLI's own sign-in,
  whose login stays in the home the session mounts (your home, or the
  tile's fresh home: the sign-in's shell takes the session's). After a
  sign-in is saved the agent restarts on it — that one, named — and its
  conversation resumes where the coding agent can reopen it. A sign-in
  saved where the default was refused or expired becomes the default. On a tile that isn't only yours the **trust
  card** asks before a saved sign-in is used ("Use your Claude Code
  sign-in on this tile?"); answered "Start without my sign-in", the header
  keeps "Use my sign-in here…". The tab's status line says what a session
  signs in with ("your saved sign-in: Personal", "this tile's own login",
  "saved sign-in waits for your trust", "saved sign-in not used" with the
  reason), and **Sign-ins…** opens the list. On your own running session
  that line is a menu (D361): your saved sign-ins for that coding agent —
  each with its kind and, where its coding agent reported them, its plan
  and the meter closest to its limit — the one in use ticked, a refused
  or expired one greyed with why, one that waits for your trust with
  "trust this tile first"; this home's own login where a session saw it;
  the workspace's models where they can serve it; then **Add a
  sign-in…** and **Sign-ins…**. Choosing one switches this session
  (above); where the conversation can't be reopened the menu says so
  first. While a turn is at work the switch waits for it to end — the
  line says "Switches to Work when this turn ends" with the working mark,
  **Cancel**, and **Switch now**, which stops the turn after asking.
- **Settings → You → Coding agents** (D340): each coding agent's line
  says how it signs in for you (your saved sign-in by name, one to sign in
  again, the workspace's LLM connector, none saved); opened, it lists that
  coding agent's saved sign-ins in a table — kind, saved, last used,
  status — with Make default, Rename, Remove and Add a sign-in (the card
  below), beside the defaults its new sessions start with
  ([harnesses.md](harnesses.md#your-coding-agents)). A coding agent's own
  login in your home is named there too — "ChatGPT, signed in in your
  home" for Codex's (as a session last found it) — with **Sign out**,
  which runs `codex logout` in a session of yours on a tile that mounts
  that home (a shell no tab shows): the CLI signs itself out; xbind never
  deletes the file.
- **The list**: per coding agent, each sign-in's name, kind, when it was
  saved and last used, and when it expires; Make default, Rename, Remove
  (which says what it does first), Add; **Tiles you trust** (Stop
  trusting; one whose owner or editors changed says xbin will ask again);
  where they were used; for workspace admins the switches and who has
  sign-ins.
- **Your workspace agent.** A brief or a plan line whose coding agent
  would start signed out says "Needs your Claude Code sign-in" with a
  button, and your agent is told before it asks for the start that you
  must sign in first. The agent's page only names the coding agent
  (`xbin:agent-open-signin`): the card is drawn by xbin's chrome, so no
  link, code or key passes through the agent or its page. The approval
  sheet and a plan's start line say what the session runs on: your saved
  sign-in, as a red warning that approving the start accepts (D268) —
  with the trust line under it where the tile isn't only yours.
- **The app (iOS)** uses a saved sign-in like every other client — it is
  xbind that puts it into the session — and shows what a session signs in
  with, a refused one as refused. Its start sheet still offers your saved
  sign-in as an unticked line where the tile is only yours (where it
  isn't, the line and its trust line are ticked on the web) — the app
  doesn't take D268's rule yet, and its approval means what it always
  did: the sign-in only where ticked — and a
  session your workspace agent started that came up signed out offers
  "Use my … sign-in in this session" on its screen (D267). **Settings →
  Sign-ins** is the list (D340): per coding agent each sign-in's name,
  kind, when it was saved and last used, its expiry, and a refused or
  expired one marked as waiting for you; Make default, Rename, Remove
  (which says what it does first), and Add — the guided sign-in (the
  vendor's page opens in your browser, you paste back the code it shows,
  Finish) or a pasted key, which becomes the default where the default
  was refused or expired. **Settings → Coding agents** says what each
  coding agent signs in with, and an agent's page lists its own — and
  Codex's own login in your home, with Sign out (below). Trusting
  a tile, and your homes on tiles you haven't trusted, are on the web.
  On your own running session the agent screen's sign-in line (at the
  head of its plan line) is the same menu as the Agent tab's (D361) and
  switches that session the same way; a switch that starts a new
  conversation asks first, and one that waits for the turn's end waits
  on that screen only — leaving it cancels the switch, as the menu says.
  A saved sign-in that waits for your trust says where that is answered
  and opens the session's tab on the web; a sub-agent's or a scheduled
  job's run shows its line as plain words, the reason on a tap.

## Plan usage and the account

What your coding agent itself says of the account it runs on — the plan
("Claude Max", "ChatGPT Plus"), its email or name, its organisation — and
of that plan's usage — the 5-hour and weekly windows, or whatever the
agent names, each with how full it is and when it resets (D360). Claude
Code and Codex report both while they run; xbind keeps the last word per
sign-in (a saved one, or the CLI's own login in your home) in memory and
shows it. xbind never asks the provider and never reads a credential file
for it: no session has run since xbind started, nothing is shown; an
older coding agent that reports none of it shows nothing, never an error.

- **Settings → You → Coding agents**: the Sign-in column carries the
  meter closest to its limit; opened, each saved sign-in's row has an
  **Account and usage** cell — the plan, the account's email (else its
  name), compact meters with "resets in …", and how old it is ("seen 12
  min ago") — and your own login in your home (its "signed in in your
  home" row, where there is one) carries the same. A
  saved Claude token (a `claude setup-token`) says **Claude subscription**
  and **usage appears after the first turn**: the token may make model
  requests only, so it has no email and no usage until a turn ran. An API
  key says **an API key has no plan usage**. **Show my account's email**
  (on by default) is this device's choice: off, the rows show the plan
  alone — for a shared screen.
- **The Agent tab's header**: the plan and the meter that binds. A turn
  the plan's limit refused ends with one sentence for everyone who can
  read the session ("The plan's usage limit was reached: …"), and your
  header says **Plan limit reached** and when it resets.
- **The list** (Sign-ins…) shows the same under each saved sign-in.
- **The app (iOS)**: Settings → Coding agents shows the same — each
  coding agent's line carries the meter that binds (or **Plan limit
  reached**), and its page each saved sign-in's plan, account, meters,
  note and age, and the home login's row; **Show my account's email** is
  that device's own switch. An agent's screen shows the plan and the meter
  that binds under its title, from what that session's agent said (a row
  kept from before isn't shown on a session that said nothing). None of it
  reaches a notification, a widget, a Live Activity or the app's log.

It is **yours alone**: an admin sees only their own (the people view still
counts sign-ins, nothing more), and view-as, another viewer of your
session, a tile's code and your workspace agent see none of it. It is
never in a session's events, its history or its log
([protocol](/docs/protocol/signins.md#plan-usage-and-the-account)).

## Codex: sign in with ChatGPT

A Codex session that comes up signed out offers **Sign in with ChatGPT**
first on its card (beside **Paste a key instead** and **Use a terminal
instead**). One click, and the card shows ChatGPT's own sign-in page and a
one-time code: open the page (on any device), sign in, enter the code —
the card finishes by itself and the session opens. The code works for 15
minutes; **Cancel** ends it at once.

- **Where the login goes.** Codex signs itself in, in the session's
  sandbox, and writes its login where it always does: your home on this
  workspace (`~/.codex/auth.json`). Your sessions on your own tiles and on
  the tiles you trust share that one file — never copied, nothing kept by
  xbind (a copy of it would sign the original out at the first refresh).
  A tile you haven't trusted has a fresh home and asks again. Sign out by
  running `codex logout` in a session there (Settings → You → Coding
  agents does it for you).
- **Who sees the code.** Only you, the person whose session it is, in your
  own signed-in session — never an admin, view-as, your workspace agent,
  another viewer of the session, its events, its history or a log. Whoever
  enters a code first signs the sandbox in as themselves, so: continue
  only if you started this sign-in in xbin; if a website or another person
  gave you a code, cancel.
- **The link.** The page is a link only when it is exactly ChatGPT's own
  device page (`https://auth.openai.com/codex/device`). Anything else is
  shown as text with a line saying xbin doesn't recognise it — don't open
  it or enter the code there.
- **When ChatGPT refuses.** Device-code sign-in is switched off by
  default: switch it on in ChatGPT's security settings (for a ChatGPT
  workspace its admin switches it on), then **Try again**.
- **A terminal instead.** **Use a terminal instead** runs `codex login
  --device-auth` in a shell on the tile — the same sign-in, printed there.
- **In the app (iOS).** The session's banner offers **Sign in with
  ChatGPT** first: one tap opens a sheet on it, started — the page (a
  link that opens in Safari only when it is ChatGPT's own page; anything
  else as text with the same warning), the code large with **Copy code**,
  how long it has left, the CLI's warning, **Cancel**; **Use a terminal
  instead** and **Paste a key instead** beside it. The code is blurred
  while the app isn't in front, copied only when you tap Copy (to this
  device alone, until the code expires), and never in a notification or
  the app's log. Settings → Coding agents names the home login ("ChatGPT,
  signed in in your home") and its **Sign out** runs `codex logout` for
  you in a session on the tile xbin saw it on.

The wire: `POST /term/sessions/<id>/signin/device`
([protocol/agents.md](/docs/protocol/agents.md)).

## When a session comes up signed out

- **Your own session** shows the card above, and you send your message
  again once it runs.
- **A session your workspace agent started** waits for you (D267): its
  row says `needsSignin`, the dock's **Waiting for you** lists it —
  "Claude Code on apps/crm needs you to sign in", **Sign in…** opens its
  card in the tile's Agent tab — and the **brief you approved is held**,
  not lost: it goes into the session once you signed it in (the restart
  your sign-in makes carries it; so does the first turn that works after
  a sign-in of the CLI's own). Your agent is told, in words: it waits for
  you to sign in, only you can, the brief goes in once you did, and it is
  not to start another session; it is told again when the session runs.
  It is never given the link, the code or a key, and can't answer it.
- **A saved sign-in its vendor refuses** (an expired or revoked token:
  Claude Code answers the API's 401 as an internal error with
  `errorKind: "authentication_failed"`) is marked **refused** — the list
  says "refused …: sign in again" — and the session says it is signed out
  (the card), not a plain failed turn.

## Admins and hosts

- **The workspace's switch** — "people may save coding-agent sign-ins", on
  by default (`PUT /agent/signins/policy`). Off: none is used or saved,
  and the running sessions that carry one are ended; what is saved stays
  and works again when the switch returns.
- **The switch on trusting** — "people may trust a tile that isn't only
  theirs", allowed by default (`PUT /agent/signins/policy {trust}`). Off:
  a saved sign-in is used only on tiles that are their person's alone;
  the card says a workspace admin can change that, and sessions that ran
  on a trust are ended.
- **The host** sets and locks either with `"agentSignIns": true | false`
  and `"agentSignInTrust": true | false` in the deployment file
  ([llm.md](/docs/llm.md) → "The host's file").
- **Admins see that, not what**: who has sign-ins, for which coding agent,
  of which kind, made and last used when — not their names, never a
  secret — and can revoke one. The person is told who did.
- **Backups** carry `data/signins/` as they carry every vault file: sealed,
  and restorable only with the same vault.
- An xbind older than this feature ignores the directory.
