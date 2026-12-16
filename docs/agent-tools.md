# xbind's tools for coding agents

Every coding agent session on a tile — Claude Code, Codex, Gemini CLI,
OpenCode, whichever you start in the Agent tab, with `bx agent run`, from
the app or from a workspace agent — is given one MCP server by xbind,
named `xbin`. Its tools act on the session's tile **as that session**: with
exactly the rights the `bx` command has in the same session's terminal,
nothing wider. They need no token, no key and no network: they work in a
session whose network scope is `none` too.

This page is the tool list and what each one does. How the server reaches
xbind, and the frames behind it: [protocol/agents.md](/docs/protocol/agents.md#the-door-xbinds-mcp-server-for-every-agent-session).

**Related:** [overview/09-terminals.md](/docs/overview/09-terminals.md)
(agent sessions) · [bx.md](/docs/bx.md) (the same operations from a
terminal) · [mcp.md](/docs/mcp.md) (a different thing: MCP server tiles an
agent made from the agent template binds).

## How an agent sees it

Nothing is configured: xbind names the server in the session's start
(ACP's `session/new` and `session/load`), so it is there in every new,
resumed and restarted session, beside whatever MCP servers the agent's own
settings in your `$HOME` add. Each agent presents the tools to its model
its own way, with the server's instructions (what this server is, and the
rules of each tool offered):

| Agent | The tools, to its model |
|---|---|
| Claude Code | `mcp__xbin__xbin_docs`, … |
| Codex | a tool namespace `mcp__xbin` holding `xbin_docs`, …, described by the instructions — on an upstream with chat completions only, through the connector's translation, the functions `mcp__xbin__xbin_docs`, …, and the instructions in a system message ([llm.md](/docs/llm.md) §Responses on a chat-only upstream) |
| Gemini CLI | its MCP tools, by name |
| OpenCode | behind its Code Mode tool `execute`, as `tools["xbin"].xbin_docs(…)`; the instructions in its system prompt |

Gemini CLI starts no MCP server in a folder it doesn't trust, so xbind
starts it with `GEMINI_CLI_TRUST_WORKSPACE=true`: the tile is trusted, as
the sandbox already bounds it. That also has Gemini read the tile's own
`.gemini/` settings, `GEMINI.md`, hooks and skills, and take the mode it is
given — untrusted, it refuses every mode but `default`.

Which tools a session has follows from the session: a tool that needs the
tile API is offered only to a session that has it (`api` on). The server's
`tools/list` is the authority for a session; this page lists them all.

A call's failure — an unknown tool, one this session isn't offered, bad
arguments, the tool's own error — is the tool's answer, which the model
reads; the session goes on. Each call is in xbind's log with the session's
id and the tool's name, never its arguments.

## xbin_docs

xbin's builder documentation — the pages served at `/docs/` by the xbind
this workspace runs, so the version that matches it — read and searched
from inside the session.

| Argument | |
|---|---|
| (none) | the list of pages, each with its title |
| `query` | the words to search for (case does not matter): the pages holding all of them, best first — a page whose title, path or headings name them ranks above one that merely mentions them, and the changelog's pages count half — each with its six best-matching lines and a line around each, numbered |
| `page` | a page as the list names it (`tile-deployments.md`, `protocol/agents.md`; `bx`, `/docs/bx.md` and `docs/bx.md#section` work too): its text, numbered from `line` |
| `line` | with `page`: the line to start at |
| `page` + `query` | the search within that page |

An answer is at most 50 KiB. A longer page comes in parts: each part ends
with the call that reads the next (`{"page": "changelog.md", "line": 412}`)
and with where the whole page is on xbind (`/docs/<page>`, for a session
that can reach it). A search with more matches than fit names the pages it
left out.

```json
{"query": "deployment rollback"}
{"page": "tile-deployments.md"}
{"page": "tile-deployments.md", "query": "promote"}
```

## Sub-agents: agent_spawn, agent_message, agent_status, agent_cancel

xbin Agent can start other coding agents — Claude Code, Codex, Gemini
CLI, OpenCode, or another xbin Agent — as **sub-agents** (D345): sessions
of their own on the same tile, for the same person, each a sandbox of its
own. They show wherever sessions show: as tabs after their parent's in
the tile window, in the person's history, in the app. A sub-agent's
questions and permission requests go to its person — never to the
session that started it.

**Who is offered them.** Only a session of xbin Agent, and only when all
hold: it is not a sub-agent itself; it holds the tile API (a sub-agent
opens as that session's own `bx agent run` would: a code-only session
starts none); the workspace allows sub-agents (`GET/PUT /agents/policy`
`subagents`, allowed by default:
[protocol/orgs.md](/docs/protocol/orgs.md)); and its person switched them
on — Settings → You → Coding agents, **Let xbin Agent start other coding
agents**, off by default ([harnesses.md](/docs/harnesses.md#sub-agents)).
Other coding agents are never offered them; a sub-agent running xbin
Agent isn't either.

| Tool | Arguments | Does |
|---|---|---|
| `agent_spawn` | `task` (required: the whole task — a sub-agent knows nothing of the conversation), `harness` (`claude`, `codex`, `gemini`, `opencode`, `xbin`; default: the person's choice for sub-agents, else the first that can run for them here — xbin Agent last — never one they hid), `label` (a few words people see; default: the task's first line), `wait` (default `true`), `wait_seconds` | starts it, and answers its id and — when it finished within the wait — its answer and the files its turn changed |
| `agent_message` | `id`, `text`, `wait` (default `true`), `wait_seconds` | a follow-up as its next prompt: taken at its next step where its agent takes messages mid-turn, else held for its turn's end |
| `agent_status` | `id` (absent: all of them), `wait_seconds` (wait for a change first) | its state, the turn it is on, its last answer and changed files |
| `agent_cancel` | `id`, `end` | stops its running turn (it stays, for a follow-up) — or, with `end`, ends it (its transcript stays in the person's history) |

**No call blocks long.** An MCP client may give up on a call after about a
minute: a wait is 45 seconds by default and `wait_seconds` sets it, up to
600 (use more only where the client waits that long — xbin Agent's own
does). A wait ends early when the sub-agent stops for its person.

**A result comes once.** Each finished turn of a sub-agent reaches its
parent exactly once: as the answer of a call that waited for it, or else
as a message in the parent's conversation, from xbin — marked as a
sub-agent's, not the person's (`message.delta` `from: "subagent"`,
`child`: [protocol/agents.md](/docs/protocol/agents.md#agent-session-events)) — which a
working parent sees at its next step (where its agent takes messages
mid-turn; else at its turn's end) and an idle one starts a turn on. A
sub-agent that stops for its person — a question, an approval, a sign-in
— tells its parent so, once a turn; only the person can answer it, in the
sub-agent's own tab. A turn the parent stopped itself (`agent_cancel`) is
no news to it.

**The result** is the sub-agent's last answer — what it wrote after its
last tool call, else in its turn — at most 8 KiB (cut, saying where the
whole transcript is: its session, in the tile's Agent tab), and the files
the turn changed, from xbind's own diff of the turn where the tile is a
git repository (else "not known", with why). Before an answer or an error
reaches the parent, whose model runs on the workspace's connector, the
exact value of the sub-agent's saved sign-in, where it carries one, is
replaced with `[saved sign-in]` — **a guard against accidents** (a tool
that printed its environment), on top of the masking of the transcript
itself: not a boundary
([agent-signins.md](/docs/agent-signins.md#sub-agents-of-xbin-agent)).

**What a sub-agent gets.** The parent's tile and directory, its target
deployment, its network scope and tile API — never wider (no GPU; the
person's real home only where the parent has it; the restricted sandbox
tier, as for `bx agent run`) — in its coding agent's mode that works
without asking in xbin's sandbox. It can't start sub-agents of its own.
What it runs on: the workspace's models (the default), or — where the
person chose "my sign-in" for that coding agent, opened the parent
themselves, and the sign-in rule allows it — their saved sign-in
([agent-signins.md](/docs/agent-signins.md#sub-agents-of-xbin-agent)).
Otherwise the start is refused, in one sentence saying why and what the
person can change.

**Limits.** 3 sub-agents work at once per parent (starting, working or
waiting for the person; a fourth is refused), 8 are open at once; each
counts in the person's session limit. A sub-agent ends when its parent
ends — closed, crashed, or ended with xbind — and 30 minutes after its
last result reached its parent while it rested; its transcript stays in
history, naming its parent.

**The parent never** answers a sub-agent's permission request or
question, changes its mode, reads its environment, or reaches a session
that isn't its own child: no tool does the first three, and every tool
that names a session finds it among the caller's children only — the
person's other sessions, another parent's children and other people's
sessions answer "no sub-agent". (An agent session's token is refused on
the routes that answer requests, as before:
[protocol/agents.md](/docs/protocol/agents.md).)

**While sub-agents work** the tile is held like for any agent turn
(D344): a sub-agent's turn holds it, and one build follows when the last
session working there stops.

## More tools

The tools that build and reload a tile, read its status and logs and manage
its deployments are added to this server, and to this page, as they ship.
Until then a session does those through `bx` in its terminal, with the same
rights.
