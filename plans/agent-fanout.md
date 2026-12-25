# Sub-agents, forks and workflows of xbin Agent

> Status: implemented (2026-12-24), D409–D411; what stays open is in §8.

The owner, 2026-12-23, of the tile agent: it "has no subagents it seems […] It should have: subagents, fork agents
and programable workflows (if it's missing any of those add them to the shared agent codebase and enable in AgTT /
workspace agent as well". One engine (`builtin-templates/agent/_backend`), three modes: the agent template, a tile's
coding agent, the workspace agent.

| | was | is |
|---|---|---|
| Agent template | sub-agents; `after:` chains | + forks, workflows |
| Tile agent | none (the door's `agent_spawn`, off by default, starts other coding agents) | sub-agents, forks, workflows, in its own process and sandbox, on |
| Workspace agent | research sub-agents | + general sub-agents that look, forks, workflows |

## 1. Words

- **Sub-agent**: a child run that starts blank. **Fork**: one that starts with the whole conversation. **Workflow**: a
  script that starts and combines many of either.
- Decision numbers: D409 sub-agents in every mode, D410 forks, D411 workflows. They amend D342 (no engine sub-agents
  in tile mode) and D345 (children are xbind sessions: still true of *other coding agents*, which stay behind the
  person's switch).
- **The name `workflow` is taken** inside the engine: the feature key `workflow` means background delegation (`wait`,
  `after`, `subagent_message`), and `workflow_spawn/_status/_result/_cancel` are hidden aliases of `subagent_*`. Both
  stay as they are. The new feature keys are `forks` and `scripts`. The new tool is `workflow`; a workflow has no
  other tool of its own: its id works with `subagent_wait`, `_status`, `_result` and `_cancel`.

## 2. Children (D409)

`childSpec` + `(*Engine).makeChild` (`child_make.go`) make every child. Each limit has one place:

| Limit | Template | Tile | Workspace |
|---|---|---|---|
| depth that may delegate | below `maxDepth` (3) | the conversation only (`maxDepth` 1) | the conversation only |
| children made, lifetime | `maxSpawn` 32 | 500 | 500 |
| model calls at once | `maxActiveRuns` **8** (was 4); a person's partition **6** (was 2) | 8 | 9 |
| workflows running at once | 2 a conversation | 2 | 2 |
| context a child keeps (`child_context.go`) | 100 000 tokens, or its model's budget where that is less; a `tokenBudget` wins; a fork 50 000 above what it began with | same | same, under the workspace's setting |

A stored setting is honoured as it is; only the defaults move.

## 3. Forks (D410)

`subagent_spawn` takes `fork: true`: the child starts with this conversation as it stands, and `task` says what this
fork is to do. Not with `system`, `harness`, `files`, `sandbox` or `cwd`. Its answer comes back as any sub-agent's.

**It is made for the provider's cache**: a fork's first request must repeat the parent's request byte for byte up to
the assistant message that made it. There is no cache key on our wires; only the prefix counts. So:

- *Prompt identity.* `Config.Fork` (`forkOrigin{Run, Parent, Depth, Origin, Key, Seq, Call, Answer}`) says whose prompt to render:
  the system message and the tool list are built as for the parent (its depth, parent, origin). Enforcement uses the
  run's real place: a tool that is offered and not a fork's is refused when called, with a sentence saying why.
- *Transcript.* The live rows are copied with seq, meta (reasoning, via, wire), masks and times; asks, notes and the
  summary too; `last_prompt_tokens` and the compaction state as well. Compacted rows aren't copied: `message_get` and
  `recall` read them from the parent up to the fork's `Seq`. The assistant row that made the fork is included, every
  call of it answered (a finished call's real result; the fork's own call "you are the fork this call started"; any
  other "answered in the conversation this one was forked from"), then the directive as a user message.
- *What a fork may not*: fork again, start a workflow, ask the person, write the plan, schedule, post. It may do what
  the parent does to files and commands: its session files are the parent's (no grant, no holder), not a copy.
- *A workflow's fork* is the workflow's child and a fork of the conversation that called it, at that call (found through
  the conversation's `spawn` step), however late it starts: all of a workflow's forks share one prefix.
- A fork's directive, not the system prompt, carries the sub-agent contract.

The test that decides it: `prompt_cache_test.go`'s helpers comparing a fork's first request with the parent's next,
on both wires, in all three modes.

## 4. Workflows (D411)

### The tool

`workflow {script, args?, path?, resume?, wait?, budget_tokens?}`. Offered to the conversation itself (depth 0), where
sub-agents and the feature `scripts` are on. It answers at once with an id (`wait: true` parks on it); the result
comes as a message, as a background sub-agent's does. `path` (instead of `script`): a file of the tile's directory, or
of the session's files. `resume`: an earlier workflow's id, whose finished `agent()` calls are reused while the script
asks for the same ones in the same order.

### The script

Plain JavaScript, in a goja VM with nothing of the host but this:

```js
export const meta = { name: 'review', description: 'Review the change', phases: [{ title: 'Find' }, { title: 'Check' }] }
phase('Find')
const found = await parallel(FILES.map((f) => () => agent(`Review ${f}…`, { label: f, schema: FINDINGS })))
return pipeline(found.filter(Boolean).flatMap((r) => r.items), (x) => agent(`Refute: ${x.claim}`, { phase: 'Check' }))
```

| | |
|---|---|
| `agent(prompt, {label, phase, schema, fork, model, effort})` | a promise of its answer: text, or with `schema` the object that fits it. `null` when it failed or was stopped (said in the log). `model` only where the mode lets the conversation pick one |
| `parallel(thunks)` | all at once; a thunk that throws is `null`; never rejects |
| `pipeline(items, ...stages)` | each item through all stages by itself, `(previous, item, index)`; one that throws is `null` |
| `phase(title)`, `log(text)` | what the person sees |
| `args`, `budget {total, spent(), remaining()}` | `remaining()` is 0 too once no more agents may start: a loop on it ends |

`meta` is a pure literal, read before anything runs. The body runs as an async function; its return value (JSON, 256
KiB) is the result. 12 KiB of it come with the message, `subagent_result` reads the rest. `Date.now()`, `new Date()` without arguments and `Math.random()` throw: a script is run again
from its top after a restart, and must ask for the same things. No network, no files, no `eval` of the host.

Limits: script 64 KiB, args 256 KiB, 200 agents a workflow (`maxWorkflowAgents`, at most 1000), 8 at once
(`maxWorkflowParallel`, at most 16), 1000 items a call, 5 s of script time between two awaits, the REPL's memory
bound. Tokens (output plus uncached input) have no limit by default (D418): past `workflowWarnTokens` (3,000,000) a
workflow is marked as large; past `budget_tokens` or `maxWorkflowTokens`, where one is set, `agent()` throws.

### How it runs

A workflow is a run of the conversation: `runs.engine = 'workflow'`, child of the caller, linked as a sub-agent is.
Its agents are children of it with `fg` links. So delivery, cancel, the tree, cost and recovery are what they are.

- *Journal* (`workflow_calls`: workflow, call, hash of prompt and options, child run, state, answer), written in the
  transaction that makes the child or reads its link. After a restart the script runs again from the top: a journaled
  call answers at once, a live child is waited for, a different call than the journal's ends the reuse there.
- *The pass* (`workflowPass`) owns the VM: one goroutine; answers are fed to it as children settle; the watchdog
  bounds each stretch of script. Between them nothing runs.
- *Stop*: a Stop of the conversation, `subagent_cancel`, or the page's Stop on it: its agents stop, it is `canceled`.
  A turn's end does not stop it.
- *Schema*: `agent({schema})` gives the child a `finish` whose `result` is that schema; the answer is checked in Go
  (`answer_schema.go`: type, properties, required, enum, const, items, additionalProperties, min/max, length,
  pattern, anyOf); one that doesn't fit is sent back with what is wrong, twice, then the call is `null`. A fork's
  tools must not change, so a fork is asked for JSON in its directive and its text is checked the same way.
- *An older binary* on such a database must leave the run at rest (never a model turn of it).

### What people see: the view

One JSON everywhere (`workflowView`, `workflow_view.go`):

```json
{"id": 12, "name": "review", "description": "Review the change", "state": "running",
 "phases": [{"title": "Find", "detail": "", "agents": [
   {"run": 13, "label": "main.go", "state": "done", "fork": false, "steps": 9, "tokens": 48210,
    "last": "read main.go", "started": 1798060000, "ended": 1798060040, "answer": "…"}]}],
 "log": [{"at": 1798060001, "text": "12 files"}],
 "agents": 14, "queued": 2, "running": 4, "done": 7, "failed": 1,
 "tokens": 512000, "budget": 0, "warn": 3000000, "started": 1798060000, "ended": 0,
 "result": "", "error": ""}
```

`state`: `running | done | failed | canceled`; an agent's: `queued | running | waiting | done | failed | canceled |
reused`. Agents before any `phase()` are under a phase with an empty title. Text is clipped: `last` 120 characters,
`answer` 2 KiB and only in the detail, `log` the last 50 lines, `result` 4 KiB.

- Template and dock: `GET /runs/{id}/workflow` (the detail, with `script` and `args`) and the stream event
  `workflow {run, view}`, at most two a second a workflow, and at each change of state.
- ACP (tile agent): the `workflow` call's card carries it in `_meta.xbin.workflow`, at most one a second, and the same
  in words as its `content`, for a client that doesn't know it. The agents of a workflow are not cards of their own.

## 5. The tile agent

- The class gets the toolset `subagents`; `Subagents`, `workflow` (background), `forks`, `scripts` on.
- **A turn is over when its children are.** `runTurn` holds the prompt open while the conversation has a live child or
  an undelivered answer; the engine's follow-up turns happen inside it. So Stop always reaches them, the hold on
  builds (D344) covers them, and no turn starts without a prompt. The person can write meanwhile, as in any turn.
- **Cards**: a sub-agent's text, thoughts and calls nest under its `subagent_spawn` call, on web and in the app, as
  Claude Code's do: `_meta.xbin.parentToolUseId` and `_meta.xbin.subagent` (`sdk/acp/toolmeta.go` reads them beside
  Claude Code's own). Ids on the wire are the session's: a child's call is `<run>-<id>`. Buffers, diff keys, live
  output and status are per run; a failed child's card is `failed`.
- **Permissions**: in "Ask before changes" a child's writing call asks as the conversation's do, its title starting
  with the sub-agent's name; several may ask at once; a steer withdraws only the conversation's own.
- **Stop, reopen**: the whole tree.
- **Usage**: children's tokens go on their card's `stats {steps, tokens}`, never into the session's context figure.
- **Prompt**: when to use which; the icon is drawn by a sub-agent of its own (`subagent_spawn`), so it needs no switch.
  `agent_spawn` is for another coding agent, when the person asked for one.

## 6. The workspace agent

It holds a person's access, and approvals are the conversation's business. So its children **look and never act**:

- a sub-agent and a workflow's agents hold the reading tools (`workspace_map`, `tile_status`, `tile_logs`, `docs_*`,
  `tile_api_doc`, `updates`, `sessions`, `screens`, `tile_call` for GET, `notebook_read`, research), a fork is offered
  the whole list (the cache) and refused everything that writes, files or starts: "say in your answer what to do; the
  conversation does it";
- what a child may call is an allowlist by what its run is (`wsKidMay`), read at the call: a new tool is refused until
  someone lists it. A fork's is a sub-agent's with `notebook_search` and `file_read`: a look that is no plain read at
  xbind (a preview, a web page, an MCP tool, an account, a repository) is the conversation's, and so is what it follows
  (its requests, its tile agents: reading those carries out what was approved);
- they work through the conversation's session: same access, same record of what was read, same model;
- what a child answers is data to the conversation, framed as such, as is a research sub-agent's.

## 7. Switches

- Person: `workflows: "on" | "off"` in the agent preferences (default on), for the tile agent and the workspace agent:
  Settings → You → Coding agents, and in the app. Off: the `workflow` tool isn't offered; sub-agents and forks are.
- Template: the features `forks` and `scripts`, and the limits, in its settings.

## 8. Not now

Saved workflows with a name of their own; a workflow starting other coding agents; worktrees per agent (two agents of a
tile must not be given the same file at once: the prompt says so); a budget for a whole conversation.
