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

## More tools

The tools that build and reload a tile, read its status and logs and manage
its deployments are added to this server, and to this page, as they ship.
Until then a session does those through `bx` in its terminal, with the same
rights.
