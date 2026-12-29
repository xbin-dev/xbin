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

![A conversation's files, its memory and its sandbox](img/agent-files-memory.svg)

**Files**, ⋯ → **Memory**, or a file named in the chat open **This
conversation** at the right edge: beside the chat on a wide page, over it
on a narrow one. It follows the conversation you open and closes with it.

- **Files**: what you attached and what the agent wrote.
  They are a tree of their directories; a directory folds, and picks,
  downloads (one zip) or deletes all it holds. The list button shows one
  list instead, and is kept as your pick. A text file is
  edited in place; if the agent wrote it meanwhile, Save says so and
  **Load the new version** shows its. Tick several for one zip.
- **A file opens as what it is**: an Excel workbook or a CSV as a grid with its
  sheets, a PDF or a scan as its pages, a Word document, PowerPoint slides, pictures,
  sound, film. **Show large** gives it the place of the messages. In a grid the arrow keys go
  from cell to cell, with the cell's formula and exact value over it; Shift or a
  drag selects, and Ctrl/⌘+C copies as a spreadsheet takes it, without the rows a
  filter leaves out. **Edit** and
  **Preview** go between a CSV, an SVG or Markdown and its text. A workbook's
  charts, pictures and comments aren't drawn: a count at its foot says there are some,
  as it does for hidden rows and for what a file is too large to show. Colours
  that a rule gives (conditional formats, table styles) aren't there either. A
  formula whose result the file doesn't have is calculated, or shown as itself.
  Older .xls, .doc and .ppt files, which say so, and OpenDocument's can only be
  downloaded.
- **Memory**: the short notes the agent keeps in its sight for this
  conversation. A value is saved when you leave it.

## Class

A conversation's class says which tools it has, and is fixed when it
starts: **Internal** reaches the workspace's systems and not the web,
**Web** the web and not the workspace, **Coding** works in a coding sandbox.
Managers edit them and add others in Settings → Classes. One that holds
internal reach together with a way out says **can move internal data out**:
what the agent reads there can steer it into sending data outside.

## Sharing

![Private, shared with people, or the team's; and what a copy carries](img/agent-sharing.svg)

A new conversation is private. Its owner shares it with people, as viewers
or participants, or with everybody who can open the agent; a link lets
anybody who can open it join. Whoever can change the agent's own code or
read its data can read every conversation in it.

Where each person has a space of their own
([partitions.md](/docs/partitions.md)), a conversation there can't be shared
in place: a **copy** is, and goes on separately.

## Context

![What is sent with every message, the budget and the model's window](img/ws-context.svg)

Everything the agent knows of a conversation is sent again with each
message. Past the token budget (Settings, Limits), or when you choose
Compact, older turns are folded into a summary it works from. You can still
read them.

The line where it happened says what the context came to, "41.2k tokens →
14.1k tokens". **Undo** there, on the newest one, puts the conversation back:
the agent works from every turn again, and what was said since stays after
them. While the agent works it waits for the turn to end. It is disabled where
the whole conversation is larger than the budget.

## Not private

In a partitioned agent a shared conversation can use one person's private
resources (their sandboxes, their data in other tiles, their vault). The
agent acts with them there, and what it reads or writes with them is in a
transcript everyone in the conversation can read. ⋯ → **Who can read it…**
lists them. Its host takes the resources back in the share dialog.

## Runs

![Sub-agents, a fork and a workflow under a conversation](img/agent-runs.svg)

What the conversation started: its sub-agents, theirs, workflows and coding
agents, as a tree: each with its state, what it waits for and what it
costs. A click opens one; **Stop** stops the conversation and every run
below it.

## Sandbox

A conversation of a class with a coding sandbox works in one that a sandbox
manager made: pick it in the message box, or **New sandbox…** there. The
head's button says which, and where in it the tools work.

- **Working directory** is where the tools start, from the agent's next turn.
- Several can be **attached**; the agent works in one at a time. **Detach**
  takes one off the conversation, and the sandbox stays.
- A private sandbox in a shared conversation is one its people can work in:
  you are asked first. One that held internal data can't be used by a class
  that reaches outside.
- **Ports** lists the pages that programs in it serve (the agent's live
  previews), and what a port answers now. Only people who take part in the
  conversation can open them.
- **Terminal** is a shell in it, as you. It goes on while it is hidden.

A coding agent keeps the sandbox and the directory it started in, and its
sign-in is kept in that sandbox's home. Whoever may use the sandbox, a clone
or a snapshot of it is signed in as you there. A saved sign-in
([agent-settings.md](/docs/agent-settings.md#coding-agents)) is not: it stays
in your vault, and goes only into sandboxes of your own.

## Projects

A project is a coding sandbox, its repos, and a conversation per task, each
on a branch of its own: [agent-projects.md](/docs/agent-projects.md). A
task's conversation has its project before the title, and its branch, pull
requests and settling in the second row.
