# An agent, in pictures

What an agent made from the agent template has on its page: a picture and a
few lines each. A tip's **Learn more** opens its part.

## Classes

![Which tools and data each built-in class has](img/agent-classes.svg)

A class says which tools a conversation has. You pick it when the
conversation starts, and it stays: that is what keeps a conversation that
reads your tiles' data from also reaching the web. What a page or a file says
can steer an agent, so one that reads the outside must not hold what may not
leave.

A manager can edit the classes and add others. One with both your tiles'
data and a way out **can move internal data out**; saving it asks first, and
its conversations carry that warning.

## Models

![The order in which a model is chosen, and what the others do](img/agent-models.svg)

A name with a path (`local/qwen3-coder`) is the provider, then its model. The
providers are those bound to the agent, set up by an admin in the LLM
connector ([llm.md](/docs/llm.md)).

## Limits

![Each limit, its default, and what happens past it](img/agent-limits.svg)

A limit keeps one conversation from taking everything: none of them is a
spending limit, which is the LLM connector's quota. A turn that stopped as
incomplete goes on when you write again. A changed limit is for
conversations started from then on; two count for every conversation at
once: *Model calls at once*, and how long one rests before it is summarised.

## Features

![What needs what, and what asking before side effects does](img/agent-features.svg)

Each switch is for conversations started from then on; one that exists keeps
what it started with.

## Coding agents

![A coding agent works in a sandbox and answers in the conversation](img/agent-coding.svg)

Claude Code, Codex, Gemini CLI or OpenCode can answer a conversation instead
of the agent's own model. Its questions and permission requests come to the
conversation. A sign-in you save is handed only to your own conversations'
coding agents ([agent-signins.md](/docs/agent-signins.md)).

## Skills

![A skill learned in one conversation and read by the next](img/agent-skills.svg)

A skill is how to do something, written down once: a name, when to use it,
and the steps. The agent sees every skill's name and description, and reads
the steps when it needs them. One learned with internal data stays out of
conversations that can reach the web, and the other way round.

## MCP

![A bound tile, a server in the config, and one connected by URL](img/agent-mcp.svg)

Tools that come from MCP servers: tiles of this workspace
([mcp.md](/docs/mcp.md)), or servers anywhere, by URL. What a conversation
sends a tool of a server outside goes to that server. A server that wants a
sign-in gets yours, and its tokens stay with the agent.

## Sharing

![Private, shared with people, or the team's; and what a copy carries](img/agent-sharing.svg)

A new conversation is private. Its owner shares it with people, as viewers
or participants, or with everybody who can open the agent; a link lets
anybody who can open it join. Whoever can change the agent's own code or read its
data can read every conversation in it.

Where each person has a space of their own ([partitions.md](/docs/partitions.md)),
a conversation there can't be shared in place: a **copy** is, and goes on
separately. Made private again with nobody else in it, a shared conversation
moves back to its owner's space.

## Files

![A conversation's files, its memory and its sandbox](img/agent-files-memory.svg)

What you attached and what the agent made, for this conversation alone. Each
save is a version, so an earlier one can be opened or compared. A coding
sandbox has files of its own, and a file is copied from there to be kept.

## Memory

The notes a conversation keeps under a name each, and sends its model every
time, also once its older turns are summarised: a goal, a decision, how you
want the answer. You can edit and delete them. Another conversation doesn't
see them; for that there are [skills](#skills).

## Context

![What is sent with every message, the budget and the model's window](img/ws-context.svg)

Everything the agent knows of a conversation is sent again with each message.
Past the token budget (Settings, Limits), or when you choose Compact, older
turns are folded into a summary it works from. You can still read them.

## Runs

![Sub-agents, a fork and a workflow under a conversation](img/agent-runs.svg)

A conversation can hand work to runs of its own, each with its own context,
so that it holds the answer and not the way there. A **sub-agent** starts
with its task alone, a **fork** with all that was said, and a **workflow** is
a script that starts many and combines their answers. Open one to see what it
does; one that waits for your approval says so in the conversation. Stop ends
the turn and everything it started.
