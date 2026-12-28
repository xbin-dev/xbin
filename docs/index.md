# xbin documentation

xbin is a workspace where people and AI agents build the systems a company
runs on, and where those systems run. Each app is a folder: a page, an
optional backend and its own history. Save a change and it is live. Every
app and every agent works in its own sandbox and reaches only what someone
has granted, and the workspace itself (its shell, its admin console) is
built the same way, so it changes like any other app.

These pages are how to build in it, for people and for the coding agents
that work in its terminals. They call the folder you build a *tile* (or
*component*): a directory with an `index.html` and, if it needs one, a
backend that rebuilds when you save (unless the tile paused live reload:
[tile-deployments.md](/docs/tile-deployments.md); while a coding agent
works on it, once at the end of its turn: [compat.md](/docs/compat.md#held-while-an-agent-works)).
Tiles call each other
through roles they are granted and share storage the workspace provides;
the mental model below has the rest. How a tile should look and read is
[design.md](/docs/design.md).

**New here? Take the guided tour.** [overview/](/docs/overview/00-index.md)
is a top-down walk through the whole system — how the subsystems compose and
why they're shaped the way they are — in 17 short chapters (the model, the
sandbox, identity & authorization, interfaces, egress/ingress, lifecycle,
operations…). The reference docs below stay the field-level truth; the
overview is the map that puts them in context.

**Reading order for builders:**

1. [getting-started.md](/docs/getting-started.md) — run it, first component
   ([install.md](/docs/install.md): the installer, the host requirements,
   the first login, operating it)
2. [elements.md](/docs/elements.md) — the component contract: directories, manifests, views, runtimes
3. [auth.md](/docs/auth.md) — identities, roles, grants, the vault
4. [resources.md](/docs/resources.md) — kv, blob, bus, cron, sqlite
5. [sdk.md](/docs/sdk.md) — the Go SDK, node/python patterns, and the in-frame `xbin` JS API
6. [design.md](/docs/design.md) — how a tile looks and reads: the workspace's
   design rules (Base Two), both themes, components, words
7. [tile-icons.md](/docs/tile-icons.md) — every tile has an icon: the
   design system (plates, grid, checks) and `bx icon`;
   [tile-icon-brief.md](/docs/tile-icon-brief.md) is the brief a building
   agent hands the sub-agent that draws one

**Reference:**

- [overview/](/docs/overview/00-index.md) — the top-down system tour (start at `00-index.md`)
- [protocol.md](/docs/protocol.md) — every HTTP/WS endpoint, header, and event:
  the conventions they share and the index of the topic pages under
  `/docs/protocol/` (one per area: [core.md](/docs/protocol/core.md),
  [agents.md](/docs/protocol/agents.md),
  [events.md](/docs/protocol/events.md), …)
- [isolation.md](/docs/isolation.md) — sandboxes, terminal scoping, the dev layer, egress
- [sealed.md](/docs/sealed.md) — system (sealed) components: parts of xbin that run
  like tiles with the release's own code; what an admin decides, holds, upgrades
- [ingress.md](/docs/ingress.md) — publishing tiles: public HTTP(S) + TCP/UDP endpoints
- [agent-inbox.md](/docs/agent-inbox.md) — the contract between chat adapters
  (Slack, …) and agents built from the agent template
- [mcp.md](/docs/mcp.md) — give an agent a tool: an MCP server tile's
  interface (the manifest's `provides.mcp`, the JSON-RPC wire) with a
  complete Go server inline, the agent template's `mcp` slot and the
  binding as the grant, adding a tool, checking it, and how an assistant
  picks it up (personal and global binds)
- [sandbox-manager.md](/docs/sandbox-manager.md) — the contract between
  sandbox managers (tiles that run coding sandboxes) and the tiles that use
  them, such as the agent template
- [scm.md](/docs/scm.md) — the contract between scm providers (tiles that
  hold a code host's credentials, such as the `scm-github` template) and
  the tiles that use them: repo credentials, pull requests, issues, CI and
  events
- [bx.md](/docs/bx.md) — the `bx` CLI
- [imported-tiles.md](/docs/imported-tiles.md) — a tile whose code comes
  from a git repository, or a folder of one: importing it, what the folder
  must hold, what the lock means
- [tile-deployments.md](/docs/tile-deployments.md) — pausing a tile's live
  reload, Reload now, named deployments (`/c/<tile>+<name>/`), deploying and
  promoting, the deploy log, rolling back, protecting the primary, and
  `git fetch xbin-deploy` (tiles that never opt in keep live reload and no
  deploy step)
- [partitions.md](/docs/partitions.md) — partitioned tiles (in
  development): one backend instance per person, the mode a tile records
  and how it switches, shared resources, global and personal binds, and what
  providers key on
- [app-tunnel.md](/docs/app-tunnel.md) — the xbin app over an iroh tunnel
  (D204): turning it on, pairing with the confirmation code, refusing the
  app outside it, device limits, running your own relay, the threat model
- [llm.md](/docs/llm.md) — the built-in LLM connector (D226): upstreams
  and keys, binding a tile's `llm` slot to `xbin:llm`, model names and
  aliases, usage per person, quotas, and the host's lockable configuration
  file; its routes are in [protocol/llm.md](/docs/protocol/llm.md)
- [harnesses.md](/docs/harnesses.md) — the coding agents' versions (D339):
  what runs (built in, or a release installed here), checking and updating
  to the latest, switching back, auto-update, and what leaves the host;
  its routes are in [protocol/harnesses.md](/docs/protocol/harnesses.md)
- [agent-chat.md](/docs/agent-chat.md) — the Agent tile's conversations:
  the head, files and memory, classes, sandboxes, runs
- [agent-projects.md](/docs/agent-projects.md) — the Agent tile's projects:
  the coordinator, tasks, the sandbox, the wiki, team projects
- [agent-automations.md](/docs/agent-automations.md) — what starts its
  conversations without anyone typing: schedules, watchers, chat channels,
  triggers, and what each may do with internal and outside data
- [several-tiles.md](/docs/several-tiles.md) — a terminal or a coding agent's
  session on several tiles at once: starting one, `bx` in it, when its changes
  go live, what follows from it
- [agent-tools.md](/docs/agent-tools.md) — xbind's tools for coding agents
  (D343): the one MCP server, `xbin`, every agent session on a tile is
  given — what its tools do, as the session, in every network scope
- [agent-jobs.md](/docs/agent-jobs.md) — scheduled jobs (D346): a prompt
  xbin Agent runs on a tile on a schedule, as your session with nobody
  connected — who it runs as, what it touches, the checks at every run, the
  limits, and how an agent proposes one that you enable; its routes are in
  [protocol/agent-jobs.md](/docs/protocol/agent-jobs.md)
- [agent-signins.md](/docs/agent-signins.md) — coding-agent sign-ins held
  by xbind (D230): sign in to Claude Code once (or paste a key for Codex,
  Gemini, OpenCode), which sessions use it, the rule for shared tiles, who
  can read what; its routes are in
  [protocol/signins.md](/docs/protocol/signins.md)
- [agent-settings.md](/docs/agent-settings.md) — the settings of an agent
  made from the agent template (D413): what each of them does, page by page
- [workspace-agent.md](/docs/workspace-agent.md) — the workspace agent
  (D231): one agent per person that plans across tiles and asks before
  anything changes — what it reaches, how its approvals work, what a tile
  declares (`"agent"`, `Caller.Agent`), what the model's provider sees
- [config.md](/docs/config.md) — every `xbind` flag and `XBIN_*` variable,
  generated from the daemon's configuration
- [changelog.md](/docs/changelog.md) — builder-visible changes per xbind
  upgrade; **BREAKING** entries link migration notes under `/docs/changes/`.
  It holds the recent weeks; older months are under `/docs/changelog/`,
  listed at its end
- [frontend-kit.md](/docs/frontend-kit.md) — the `/vendor/` modules a tile
  may import (`bx-kit`, `bx-dialog`, `bx-code`, …), the theme's mechanics
  (opting in, tokens, icons), the URL rules, lit pitfalls
- [theme-tokens.md](/docs/theme-tokens.md) — every `--bx-*` custom property
  `/vendor/theme.css` defines, with its value in Night, in Day and in the
  sheet's other blocks, generated from the sheet
- [design.md](/docs/design.md) — the design guide for tiles: calm surfaces,
  one accent, status as glyph + word + colour, square corners, dialogs that
  show the plan before they ask, the workspace's voice, both themes
- [native.md](/docs/native.md) — a tile's native UI in the xbin mobile app:
  `native.js`, the template API, every primitive of the vocabulary, the
  rules, and checking it with `bx lint --native` / `bx preview --native`
- [native-patterns.md](/docs/native-patterns.md) — how that vocabulary goes
  together: an inbox's rows, a letter to write, files, undo, a chat between
  people
- [compat.md](/docs/compat.md) — what a workspace can rely on across xbind
  upgrades (API additive-only, frozen URLs, additive scaffold layouts, CLI
  superset)
- [maintenance.md](/docs/maintenance.md) — for xbin contributors: the guards
  CI runs and the checklists behind them

All of these are served by xbind at `/docs/` in every workspace and live in
the xbin repo under `docs/`. They are plain markdown — readable with `less`
in a terminal just as well as in the browser.

Additionally, every workspace root contains **`AGENTS.md`** (symlinked as
`CLAUDE.md`) — a self-contained builder reference for humans and coding
agents working in workspace terminals: the manifest schema, recipes, SDK
cheat sheets, and the mistakes to avoid, all in one file on disk.

## The 60-second mental model

```
Workspace  = one directory tree, git-versioned
Scope      = a subtree marked by scope.json = "an app"; owns resources
Component  = any directory with index.html and/or xbin.json = "an element"
```

- `<bx-frame src="apps/thing">` renders a component. The 7×7 px button in
  its corner opens a real shell in that component's directory. Save a file →
  the frame reloads; save backend code → it recompiles and swaps live (while
  the tile's live reload isn't paused).
- Components call each other through xbind only, with verified identity:
  callees declare **roles**, callers request them in `uses`, the owner
  approves once. The same grammar covers shared **resources**.
- Terminals are root (the editing plane). Running components are
  least-privileged tenants (the runtime plane).
