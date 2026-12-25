# The agent's settings

An agent made from the agent template has one set of settings: the gear at
the top of its list opens them over the conversation, which goes on behind
them. They are the whole agent's, and its managers' (the people who may
change the tile). What belongs to one conversation (its files, its memory,
its model, who sees it) is on that conversation.

A change is saved as you make it: a pick or a switch at once, a number or a
text when you leave it or press Enter. A mark beside the field says so. A
field that is refused says why and keeps what you typed. Esc takes back what
you typed and have not saved; again, it closes the settings. Two people, or
two windows, changing different settings do not undo each other
(`PATCH /config`, the template's `API.md`).

An empty field is its default, shown in grey.

Someone who is not a manager finds only [MCP](#mcp) here: servers of their
own.

## Models

![The order in which a model is chosen, and what the others do](img/agent-models.svg)

| Field | What runs on it | Empty |
|---|---|---|
| Conversations | new conversations and their subagents | the provider's preferred model |
| Code | coding jobs | the conversations' model where one is picked, else the provider's preferred |
| Memory | summaries of older turns, titles, the check of unfinished turns | the same |
| Vision | reading images when the conversation's model can't | the provider's vision model |

A person's pick in the composer comes first for their conversation, then the
[class's](#classes) model, then these.

**Effort** is what a new conversation asks of a model that reasons. The LLM
connector maps it onto the levels the model has; a model that does not reason
is never sent it. A conversation's pick and its class's come first.

**Providers** are the ones bound to the agent's `llm` interface, each with
whether it answers. One marked *not bound* was found by its name, as agents
older than the interface do: bind it, so that the grant says who may use it
([llm.md](/docs/llm.md)).

## Instructions

The base system prompt: every new conversation starts with it. A class adds
its own after it, and instructions given to one conversation (New chat with
options) replace it. Conversations that exist keep what they started with.

It is saved when you leave the box. **Undo** goes back to the text before the
last save, whoever wrote it.

## Limits

![Each limit, its default, and what happens past it](img/agent-limits.svg)

A changed limit is for conversations started from then on. Two count for
every conversation at once: *Model calls at once*, and how long one rests
before it is summarised. None of them is a spending limit: that is the LLM
connector's quota ([llm.md](/docs/llm.md)).

**Conversation**

- **Token budget**: the size of the prompt at which older turns are
  summarised. *auto* is 60% of the model's context window, at least 32,000.
- **Model calls per turn**: a turn that needs more stops as incomplete.
- **Tool timeout**: seconds one tool call may take.
- **Summarise after it has rested**: a conversation that goes on after this
  long has its older turns folded into a summary first, so its next answer
  does not send them all again. `90m`, `6h`, `2d`.

**Model calls at once** counts the calls to the model of the whole agent. A
subagent never takes the last free one, so a new chat waits for at most one
call. *One person* applies where each person has a space of their own
([partitions.md](/docs/partitions.md)), and is never above the whole
agent's.

**Subagents**: how deep they may start subagents of their own, how many one
conversation may start over its life and in one turn, and how long one is
waited for before it goes on in the background.

**Workflows**: how many agents one workflow may start over its life, how many
of them work at once, and two figures for the tokens they spend together
(output and uncached input). Past *warn past* (3,000,000) the workflow is
marked as a large one on its card and goes on. Past *stop past* it starts no
more agents; there is no such limit until you set one.

## Features

![What needs what, and what asking before side effects does](img/agent-features.svg)

Each switch gives the agent something or takes it away, in conversations
started from then on; one that exists keeps what it started with. Forks, workflows and work in the background need Subagents. *Ask before
side effects* stops the agent before a tool that changes something until a
person allows it. *Mark unfinished turns* needs a Memory model.

## Classes

![Which tools and data each built-in class has](img/agent-classes.svg)

A class says which tools a conversation gets. It is picked when the
conversation starts and stays: that is what keeps a conversation that reads
internal data from also reaching the web.

A class with **Internal systems** and a way out (**Web**, or a **Coding
sandbox** whose network is not only *None*) **can move internal data out**:
something it reads can steer it into sending data to somebody outside. The
list says so beside such a class, and saving one asks first.

- **Sandbox network**: the networks a sandbox bound to its conversations may
  have. *None*, the *Internet* only, or *Open*: whatever the sandbox
  manager's network reaches.
- **Coding agents** need Coding sandbox with a network, because they must
  reach their provider.
- **Sandbox managers**, **MCP servers**, **Coding agents**: all that are
  bound, or only the ones you name.
- **Model** and **Reasoning effort** apply when the person picked none.
- **Instructions** are added to the base system prompt.

The classes that come with the agent can be changed, and Reset brings them
back. The conversations of a deleted class go on in the built-in class that
is closest to it. A class is saved whole, with Save, because its parts are
checked together.

*New chats start as* is the class for a person who has never picked one; the
composer remembers a pick.

## Coding agents

![A coding agent works in a sandbox and answers in the conversation](img/agent-coding.svg)

Claude Code, Codex, Gemini CLI and opencode can answer a conversation in
place of the agent's own model. They run in a coding sandbox. One can be
started when three things hold: the image of a bound sandbox manager has it,
a class the person may use has the Coding agents tool, and that class lets a
sandbox reach a network. The page says for each whether it can be started,
and if not, why. **Check** looks into a running sandbox now.

**Coding-agent sign-ins** are your own. They are kept in your vault, never
copied into a sandbox, and handed to a coding agent only in your own
conversations, in a sandbox of yours that no one else uses, where they win
over the sandbox's own sign-in. New conversations use the default; a
conversation can pick another in its account menu. Forgetting one stops the
coding agents that use it.

## Skills

![A skill learned in one conversation and read by the next](img/agent-skills.svg)

A skill is how to do something, written down: a name, a description the agent
chooses it by, and the text it then reads. *Learn skill* in a conversation
writes one from what was done there. One learned in a person's conversation
is offered in theirs only, and one learned in a conversation with internal
data never reaches a conversation that can reach the web, nor the other way
round.

## MCP

![A bound tile, a server in the config, and one connected by URL](img/agent-mcp.svg)

Tools from MCP servers, which the model sees as `mcp:<server>:<tool>`, in
conversations whose class has Internal systems.

- **Bound tiles** are MCP tiles of this workspace, bound to the agent's `mcp`
  slot in its Interfaces ([mcp.md](/docs/mcp.md)).
- **In the config** are the static servers of a partitioned agent's config.
  One with headers works in shared conversations only: headers can hold a
  token, and the settings people's own spaces read never carry one.
- **Connected by URL** are servers outside the workspace, for you alone or
  (a manager) for everyone. What a conversation sends one of their tools goes
  to that server. A server that wants a sign-in gets it here, and its tokens
  stay in the agent's vault; one that takes a token instead is given it when
  it is added.
