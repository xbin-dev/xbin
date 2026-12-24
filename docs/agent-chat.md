# The agent: a conversation

The **Agent** tile (a template: `bx template`, or Add tile) holds
conversations with an agent of your workspace. This page says what is
around one: the head over it, its class, what it started, its files and
memory. How the tile is built is the instance's own `API.md`.

## The head

One row, whatever the conversation and however narrow the page:

| In it | |
|---|---|
| the title | cut short first when there is little room: the whole of it is in its tip. A right-click opens the ⋯ |
| marks | the class's icon; the coding agent that answers, and how full its context is; **not private**; **can move internal data out**; **view only**; what you let the agent read for now, with Revoke |
| its state | working, waiting (for your answer or approval), failed with **Retry**, stopped. Nothing at rest |
| buttons | **Files**, **Runs**, and what else there is: its sandbox, Coding agents, CI, terminals you hid |
| **Share** | who sees it now is in its tip, and the button is tinted when others do. In a partitioned agent your own conversation can only be shared as a copy: ⋯ → **Share a copy…** |
| **⋯** | Memory, Compact, Learn skill, Recent media, Terminal, Diagnose context, Delete — and on a phone whatever the row has no room for |

The model and its effort are the message box's: the picker says the short
name, its tip the whole reference.

A second row is there while something is pinned: the task, once there is
more to it than the request on screen; a coding agent's plan; a project
task's branch, pull requests and what it waits for.

## Files and memory

**Files**, ⋯ → **Memory**, or a file named in the chat open **This
conversation** at the right edge: beside the chat on a wide page, over it
on a narrow one. It follows the conversation you open and closes with it.

- **Files**: what you attached and what the agent wrote.
  They are a tree of their directories; a directory folds, and picks,
  downloads (one zip) or deletes all it holds. The list button shows one
  list instead, and is kept as your pick. A text file is
  edited in place; if the agent wrote it meanwhile, Save says so and
  **Load the new version** shows its. Tick several for one zip.
- **Memory**: the short notes the agent keeps in its sight for this
  conversation. A value is saved when you leave it.

## Class

A conversation's class says which tools it has, and is fixed when it
starts: **Internal** reaches the workspace's systems and not the web,
**Web** the web and not the workspace, **Coding** works in a coding sandbox.
Managers edit them and add others in Settings → Classes. One that holds
internal reach together with a way out says **can move internal data out**:
what the agent reads there can steer it into sending data outside.

## Not private

In a partitioned agent a shared conversation can use one person's private
resources (their sandboxes, their data in other tiles, their vault). The
agent acts with them there, and what it reads or writes with them is in a
transcript everyone in the conversation can read. ⋯ → **Who can read it…**
lists them. Its host takes the resources back in the share dialog.

## Runs

What the conversation started: its sub-agents, theirs, workflows and coding
agents, as a tree: each with its state, what it waits for and what it
costs. A click opens one; **Stop** stops the conversation and every run
below it.

## Projects

A project is a coding sandbox, its repos, and a conversation per task, each
on a branch of its own. A task's conversation has its project before the
title, and its branch, pull requests and settling in the second row.
